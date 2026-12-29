package types

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

type valueSlot struct {
	typ         *Type
	node        *parser.Node
	span        source.Span
	unknownTail bool
	isReceiver  bool
}

type chainPart struct {
	nameTok int
	sep     string
}

type resolveChainResult struct {
	typ    *Type
	sym    *VarSymbol
	isFunc bool
}

func (c *checker) walkBlock(block *parser.Node, lexScope *scopeNode) {
	if block == nil {
		return
	}
	for _, stmt := range block.Children() {
		c.walkStmt(stmt, lexScope)
	}
	limit := block.Span.End
	if c.tree != nil {
		// Trailing doc comments after the last statement are not part of the
		// parser block span; apply casts up to the next non-trivia token (the
		// block's closing keyword or EOF).
		for _, tok := range c.tree.Tokens {
			if tok.Span.Start >= block.Span.End && !tok.Kind.IsTrivia() {
				limit = tok.Span.Start
				break
			}
		}
		if limit < block.Span.End {
			limit = block.Span.End
		}
	}
	c.applyPendingCasts(limit, lexScope)
}

func (c *checker) applyPendingCasts(offset int, lexScope *scopeNode) {
	for c.castIdx < len(c.casts) && c.casts[c.castIdx].Offset <= offset {
		c.applyCast(c.casts[c.castIdx], lexScope)
		c.castIdx++
	}
}

func (c *checker) applyCast(cs CastSpec, lexScope *scopeNode) {
	if cs.Ann.Type == nil {
		return
	}
	typ, unresolved := resolveTypeExprDiag(cs.Ann.Type, c.env, c.activeTypeParams())
	c.ownTypeShapes(typ)
	for _, u := range unresolved {
		c.addDiag("malformed-annotation", "Unresolved type name '"+u+"' in @cast annotation", cs.Span)
	}
	var sym *VarSymbol
	if lexScope != nil {
		sym = lexScope.lookup(cs.Ann.Name, cs.Offset)
		if sym == nil {
			sym = c.lookupGlobal(cs.Ann.Name)
		}
	}
	if sym == nil {
		if gd := c.lookupEnvGlobal(cs.Ann.Name); gd != nil {
			cur := gd.Type
			if cur == nil {
				cur = Any()
			}
			if prev, ok := c.metaCasts[cs.Ann.Name]; ok {
				cur = prev
			}
			if !cur.ContainsAnyLike() && !typ.ContainsAnyLike() && !Assignable(cur, typ) && !Assignable(typ, cur) {
				c.addDiag("cast-type-mismatch",
					"Cannot cast '"+cs.Ann.Name+"' from "+cur.String()+" to "+typ.String(), cs.Span)
			}
			c.metaCasts[cs.Ann.Name] = typ
			return
		}
		c.addDiag("malformed-annotation", "Malformed @cast annotation: unknown variable '"+cs.Ann.Name+"'", cs.Span)
		return
	}
	cur := sym.effectiveType()
	if !cur.ContainsAnyLike() && !typ.ContainsAnyLike() && !Assignable(cur, typ) && !Assignable(typ, cur) {
		c.addDiag("cast-type-mismatch",
			"Cannot cast '"+cs.Ann.Name+"' from "+cur.String()+" to "+typ.String(), cs.Span, c.symRelated(sym, "Variable declared here")...)
	}
	sym.setCast(typ)
	c.recordBinding(sym)
}

func (c *checker) walkStmt(stmt *parser.Node, lexScope *scopeNode) {
	if stmt == nil {
		return
	}
	c.applyPendingCasts(stmt.Span.Start, lexScope)
	doc := DocForNode(c.tree, c.attached, c.docInfos, stmt)
	switch stmt.Kind {
	case parser.NodeLocalDeclStmt:
		c.walkLocalDecl(stmt, doc, lexScope)
	case parser.NodeLocalFunctionStmt:
		c.walkLocalFunction(stmt, doc, lexScope)
	case parser.NodeFunctionStmt:
		c.walkFunctionStmt(stmt, doc, lexScope)
	case parser.NodeAssignStmt:
		c.walkAssign(stmt, doc, lexScope)
	case parser.NodeCompoundAssignStmt:
		c.walkCompoundAssign(stmt, doc, lexScope)
	case parser.NodeCallStmt:
		for _, ch := range stmt.Children() {
			c.evalExpr(ch, lexScope)
		}
	case parser.NodeReturnStmt:
		c.walkReturn(stmt, lexScope)
	case parser.NodeIfStmt, parser.NodeShorthandIfStmt:
		c.walkIf(stmt, lexScope)
	case parser.NodeWhileStmt, parser.NodeShorthandWhileStmt:
		c.walkWhile(stmt, lexScope)
	case parser.NodeNumericForStmt:
		c.walkNumericFor(stmt, lexScope)
	case parser.NodeGenericForStmt:
		c.walkGenericFor(stmt, lexScope)
	case parser.NodeRepeatStmt:
		c.walkRepeat(stmt, lexScope)
	case parser.NodeDoStmt:
		body := firstChildOfKind(stmt, parser.NodeBlock)
		child := &scopeNode{parent: lexScope, span: stmt.Span}
		c.walkBlock(body, child)
	case parser.NodePrintShorthandStmt:
		for _, ch := range stmt.Children() {
			c.evalExpr(ch, lexScope)
		}
	case parser.NodeError:
		for _, ch := range stmt.Children() {
			if ch.Kind == parser.NodeBlock {
				child := &scopeNode{parent: lexScope, span: ch.Span}
				c.walkBlock(ch, child)
			} else {
				c.evalExpr(ch, lexScope)
			}
		}
	}
}

func firstChildOfKind(n *parser.Node, kind parser.NodeKind) *parser.Node {
	for _, ch := range n.Children() {
		if ch.Kind == kind {
			return ch
		}
	}
	return nil
}

// --- declarations ---

func (c *checker) walkLocalDecl(stmt *parser.Node, doc *DocInfo, lexScope *scopeNode) {
	names, rhs := plainDeclTargets(c.tree, stmt)
	var explicitType *Type
	explicit := false
	classDef := (*ClassDef)(nil)
	enumDef := (*EnumDef)(nil)
	if doc != nil {
		if doc.HasType {
			explicit = true
			t, unresolved := resolveTypeExprDiag(doc.TypeExpr, c.env, c.activeTypeParams())
			c.ownTypeShapes(t)
			span := doc.Span
			if doc.TypeSpan.Start != 0 || doc.TypeSpan.End != 0 {
				span = doc.TypeSpan
			}
			for _, u := range unresolved {
				c.addDiag("malformed-annotation", "Unresolved type name '"+u+"' in @type annotation", span)
			}
			explicitType = t
		} else if len(doc.Classes) > 0 {
			explicit = true
			classDef = c.env.Classes[doc.Classes[0].Name]
			if classDef != nil {
				explicitType = NamedClass(classDef)
			}
		} else if len(doc.Enums) > 0 {
			explicit = true
			enumDef = c.env.Enums[doc.Enums[0].Name]
			if enumDef != nil {
				explicitType = c.enumTableType(enumDef, rhs, 0, doc.Span)
				c.ownTypeShapes(explicitType)
			}
		}
	}
	expected := make([]*Type, len(names))
	for i := range names {
		if explicit && explicitType != nil {
			expected[i] = explicitType
		}
	}
	slots := c.evalList(rhs, lexScope, expected, len(names), doc)
	for i, ni := range names {
		if ni.name == "" {
			continue
		}
		val := valueSlot{typ: Nil()}
		if i < len(slots) {
			val = slots[i]
		}
		typ := Nil()
		uninitialized := false
		if explicit && explicitType != nil {
			typ = explicitType
			// @class declarations on class-table definitions are lenient about
			// unpopulated fields; non-table values still report a mismatch.
			// An explicit annotation without an initializer is a valid forward
			// declaration (no nil mismatch is reported).
			if (val.node != nil || val.unknownTail) && (classDef == nil || !isTableLike(val.typ)) {
				if DefiniteMismatch(val.typ, typ) {
					c.addDiag("assign-type-mismatch",
						"Cannot assign "+val.typ.String()+" to variable '"+ni.name+"' of type "+typ.String(),
						ni.span, c.diagRelatedForDoc(doc, "Type annotation")...)
				}
			}
		} else {
			if val.node == nil && !val.unknownTail {
				uninitialized = true
				typ = Nil()
			} else {
				typ = Widen(val.typ)
			}
		}
		bind := &VarSymbol{
			Name: ni.name, Type: typ, IsLocal: true, Kind: "local",
			NameSpan: ni.span, FullSpan: stmt.Span, VisibleFrom: stmt.Span.End,
			Doc: doc, ExplicitType: explicit, Inferred: !explicit,
			Uninitialized: uninitialized, BindingStart: ni.span.Start,
		}
		if doc != nil && doc.Deprecated {
			bind.Deprecated = true
			bind.DeprecatedText = doc.DeprecatedText
		}
		bind.Order = c.order
		c.order++
		lexScope.addLocal(bind)
		c.recordBinding(bind)
		c.setTokenInfo(ni.span.Start, c.tokenInfoForSymbol(bind, nil))
	}
}

func (c *checker) diagRelatedForDoc(doc *DocInfo, msg string) []Related {
	if doc == nil || (doc.Span.Start == 0 && doc.Span.End == 0) {
		return nil
	}
	return []Related{{Span: doc.Span, Message: msg}}
}

func (c *checker) walkLocalFunction(stmt *parser.Node, doc *DocInfo, lexScope *scopeNode) {
	names, paramsNode := functionStmtHeader(c.tree, stmt)
	body := firstChildOfKind(stmt, parser.NodeBlock)
	if len(names) == 0 || names[0] == "" {
		if body != nil {
			child := &scopeNode{parent: lexScope, span: body.Span}
			c.walkBlock(body, child)
		}
		return
	}
	nameSpan := stmtNameSpan(c.tree, stmt)
	sig := BuildSignature(doc, fnParamsFromNode(c.tree, paramsNode), c.env, stmt.Span, "", func(code, msg string, span source.Span) {
		c.addDiag(code, msg, span)
	})
	c.ownSignatureTypes(sig)
	if doc != nil && doc.Deprecated {
		sig.Deprecated = true
		sig.DeprecatedText = doc.DeprecatedText
	}
	sigs := sigWithOverloads(sig)
	fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigs}}
	sym := &VarSymbol{
		Name: names[0], Type: fnType, IsLocal: true, IsFunction: true, Kind: "function",
		NameSpan: nameSpan, FullSpan: stmt.Span, VisibleFrom: nameSpan.End,
		Doc: doc, Signature: sig, Signatures: sigs, BindingStart: nameSpan.Start,
		Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
		Inferred: true,
	}
	sym.Order = c.order
	c.order++
	lexScope.addLocal(sym)
	c.recordBinding(sym)
	c.setTokenInfo(nameSpan.Start, c.tokenInfoForSymbol(sym, nil))
	c.walkFunctionBody(body, lexScope, sym, sig, doc, paramsNode)
	c.recordBinding(sym)
}

func (c *checker) walkFunctionStmt(stmt *parser.Node, doc *DocInfo, lexScope *scopeNode) {
	var chain []chainPart
	var pendingSep string
	var paramsNode, body *parser.Node
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				if idx := FirstTokenIdx(c.tree, part.Node); idx >= 0 {
					chain = append(chain, chainPart{nameTok: idx, sep: pendingSep})
					pendingSep = ""
				}
			case parser.NodeFunctionParams:
				paramsNode = part.Node
			case parser.NodeBlock:
				if body == nil {
					body = part.Node
				}
			}
			continue
		}
		if part.Token >= 0 {
			tok := c.tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator && (tok.Text == "." || tok.Text == ":") {
				pendingSep = tok.Text
			}
		}
	}
	if len(chain) == 0 {
		if body != nil {
			child := &scopeNode{parent: lexScope, span: body.Span}
			c.walkBlock(body, child)
		}
		return
	}
	if len(chain) == 1 {
		tokIdx := chain[0].nameTok
		tok := c.tree.Tokens[tokIdx]
		var sym *VarSymbol
		if local := lexScope.lookup(tok.Text, tok.Span.Start); local != nil {
			sym = local
		} else {
			sym = c.ensureGlobal(tok.Text)
			sym.IsGlobal = true
			sym.IsFunction = true
			sym.Kind = "function"
			sym.NameSpan = tok.Span
			sym.BindingStart = tok.Span.Start
		}
		sig := c.stmtSignatures[stmt]
		if sig == nil {
			sig = BuildSignature(doc, fnParamsFromNode(c.tree, paramsNode), c.env, stmt.Span, "", func(code, msg string, span source.Span) {
				c.addDiag(code, msg, span)
			})
			c.ownSignatureTypes(sig)
		}
		if doc != nil {
			sym.Doc = doc
		}
		sym.Signature = sig
		sym.Signatures = sigWithOverloads(sig)
		sym.IsFunction = true
		sym.IsMethod = false
		sym.Kind = "function"
		sym.Type = &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sym.Signatures}}
		sym.Deprecated = sig.Deprecated
		sym.DeprecatedText = sig.DeprecatedText
		c.recordBinding(sym)
		c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
		c.walkFunctionBody(body, lexScope, sym, sym.Signature, sym.Doc, paramsNode)
		c.recordBinding(sym)
		return
	}
	// Table member/method declaration chain.
	baseTokIdx := chain[0].nameTok
	baseType, baseSym := c.resolveNameForChain(baseTokIdx, lexScope)
	if baseSym != nil && !baseSym.ExplicitType && (baseSym.Type == nil || baseSym.Type.Kind == KindUnknown) {
		if cd := c.env.Classes[baseSym.Name]; cd != nil {
			baseSym.Type = NamedClass(cd)
			baseSym.Inferred = true
			baseType = baseSym.Type
			c.recordBinding(baseSym)
		}
	}
	ownerType := baseType
	for i := 1; i < len(chain); i++ {
		seg := chain[i]
		tok := c.tree.Tokens[seg.nameTok]
		isLast := i == len(chain)-1
		if !isLast {
			if ownerType == nil || ownerType.IsAnyLike() || ownerType.Dynamic {
				ownerType = Any()
				c.setTokenInfo(tok.Span.Start, &TokenInfo{Type: Any(), Kind: "field", Name: tok.Text, Env: c.env})
				continue
			}
			mem, st := LookupMember(ownerType, tok.Text)
			var ftype *Type
			if st == LookupFound {
				ftype = mem.Type
				c.setTokenInfo(tok.Span.Start, memberTokenInfo(mem, c.env))
			} else {
				ftype = NewShape(true)
				c.ownTypeShape(ftype)
				c.setFieldOnType(ownerType, tok.Text, ftype, FieldMeta{Origin: tok.Span, Method: false})
				c.setTokenInfo(tok.Span.Start, &TokenInfo{Type: ftype, Kind: "field", Name: tok.Text, Env: c.env})
			}
			ownerType = ftype
			continue
		}
		isMethod := seg.sep == ":"
		sig := BuildSignature(doc, fnParamsFromNode(c.tree, paramsNode), c.env, stmt.Span, "", func(code, msg string, span source.Span) {
			c.addDiag(code, msg, span)
		})
		c.ownSignatureTypes(sig)
		if isMethod {
			prependImplicitSelf(sig, ownerType)
		} else {
			applyInferredSelfType(sig, concreteSelfType(ownerType), doc)
		}
		sigs := sigWithOverloads(sig)
		fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigs}}
		member := &VarSymbol{
			Name: tok.Text, Type: fnType, IsFunction: true, IsMethod: isMethod,
			Kind: "function", NameSpan: tok.Span, FullSpan: stmt.Span, Doc: doc,
			Signature: sig, Signatures: sigs, BindingStart: tok.Span.Start,
			Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText, Inferred: true,
		}
		if isMethod {
			member.Kind = "method"
		}
		c.recordBinding(member)
		c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(member, nil))
		if ownerType != nil && !ownerType.IsAnyLike() && !ownerType.Dynamic {
			c.setFieldOnType(ownerType, tok.Text, fnType, FieldMeta{
				Origin: tok.Span, Method: isMethod, Doc: docSummary(doc),
				Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
			})
		}
		c.walkFunctionBody(body, lexScope, member, sig, doc, paramsNode)
		c.recordBinding(member)
		if ownerType != nil && !ownerType.IsAnyLike() && !ownerType.Dynamic {
			// Signature pointer was updated in place with inferred returns.
			c.setFieldOnType(ownerType, tok.Text, fnType, FieldMeta{
				Origin: tok.Span, Method: isMethod, Doc: docSummary(doc),
				Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText,
			})
		}
	}
	_ = baseSym
}

func prependImplicitSelf(sig *Signature, selfType *Type) {
	if sig == nil || selfType == nil {
		return
	}
	if selfType.Kind != KindTable || selfType.Shape == nil {
		selfType = selfType.CloneValueType()
	}
	selfParam := Param{Name: "self", Type: selfType, ImplicitSelf: true, Optional: false}
	prepend := func(s *Signature) {
		if s == nil || len(s.Params) > 0 && s.Params[0].ImplicitSelf {
			return
		}
		s.Params = append([]Param{selfParam}, s.Params...)
		if len(s.ParamSpans) > 0 {
			s.ParamSpans = append([]source.Span{{}}, s.ParamSpans...)
		}
	}
	prepend(sig)
	for _, ov := range sig.Overloads {
		prepend(ov)
	}
}

func docSummary(doc *DocInfo) string {
	if doc == nil || doc.Doc == nil {
		return ""
	}
	return doc.Doc.Summary()
}

type FieldMeta struct {
	Origin         source.Span
	Method         bool
	Doc            string
	Deprecated     bool
	DeprecatedText string
}

func (c *checker) setFieldOnType(ownerType *Type, name string, fieldType *Type, meta FieldMeta) {
	if ownerType == nil || name == "" || fieldType == nil {
		return
	}
	if ownerType.Kind == KindAlias || ownerType.Kind == KindTypeParam {
		ownerType = expandType(ownerType, map[*Type]bool{}).CloneValueType()
		c.ownTypeShape(ownerType)
	}
	switch ownerType.Kind {
	case KindTable:
		if ownerType.Shape == nil {
			return
		}
		c.guardShape(ownerType.Shape)
		if ownerType.Shape.Fields == nil {
			ownerType.Shape.Fields = map[string]*Field{}
		}
		if existing := ownerType.Shape.Fields[name]; existing != nil {
			existing.Type = fieldType
			existing.Origin = meta.Origin
			existing.OriginURI = ""
			existing.Method = meta.Method
			if meta.Doc != "" {
				existing.Doc = meta.Doc
			}
			existing.Deprecated = meta.Deprecated
			existing.DeprecatedText = meta.DeprecatedText
			return
		}
		ownerType.Shape.Fields[name] = &Field{
			Name: name, Type: fieldType, Origin: meta.Origin, OriginURI: "",
			Method: meta.Method, Doc: meta.Doc, Deprecated: meta.Deprecated, DeprecatedText: meta.DeprecatedText,
		}
		ownerType.Shape.FieldOrder = append(ownerType.Shape.FieldOrder, name)
	case KindClass:
		if ownerType.Class == nil {
			return
		}
		cd := ownerType.Class
		c.guardClass(cd)
		if cd.Fields == nil {
			cd.Fields = map[string]*Field{}
		}
		if existing := cd.Fields[name]; existing != nil {
			existing.Type = fieldType
			existing.Origin = meta.Origin
			existing.OriginURI = ""
			existing.Method = meta.Method
			if meta.Doc != "" {
				existing.Doc = meta.Doc
			}
			existing.Deprecated = meta.Deprecated
			existing.DeprecatedText = meta.DeprecatedText
			return
		}
		cd.Fields[name] = &Field{
			Name: name, Type: fieldType, Origin: meta.Origin, OriginURI: "",
			Method: meta.Method, Doc: meta.Doc, Deprecated: meta.Deprecated, DeprecatedText: meta.DeprecatedText,
		}
		cd.FieldOrder = append(cd.FieldOrder, name)
	}
}

func memberTokenInfo(m Member, env *Env) *TokenInfo {
	return &TokenInfo{
		Type: m.Type, Kind: "field", Name: m.Name, Signature: m.Signature, Signatures: m.Signatures,
		DocSummary: m.Doc, Deprecated: m.Deprecated, DeprecatedText: m.DeprecatedText,
		DeclSpan: m.Origin, DeclURI: m.OriginURI, Env: env,
	}
}

func (c *checker) walkFunctionBody(body *parser.Node, parent *scopeNode, sym *VarSymbol, sig *Signature, doc *DocInfo, paramsNode *parser.Node) {
	if sig == nil {
		sig = &Signature{}
	}
	ctx := &funcCtx{
		sym: sym, sig: sig, overloads: sigWithOverloads(sig), node: body, doc: doc,
	}
	if len(sig.TypeParams) > 0 {
		ctx.typeParams = map[string]*TypeParam{}
		for _, tp := range sig.TypeParams {
			ctx.typeParams[tp.Name] = tp
		}
	}
	if sig.ReturnAnnotated {
		ctx.returnAnnotated = true
		ctx.expectedReturns = append([]*Type(nil), sig.Returns...)
		ctx.returnSpans = append([]source.Span(nil), sig.ReturnSpans...)
	}
	for _, p := range sig.Params {
		if p.Vararg {
			ctx.varargType = p.Type
			if ctx.varargType == nil {
				ctx.varargType = Any()
			}
		}
	}
	if ctx.varargType == nil {
		ctx.varargType = Any()
	}
	fscope := &scopeNode{parent: parent, span: bodySpan(body, sym), funcCtx: ctx}
	if ctx.typeParams != nil {
		// Type parameters are visible in annotation resolution within the body.
	}
	// Implicit self parameter first.
	paramOffset := 0
	if len(sig.Params) > 0 && sig.Params[0].ImplicitSelf {
		selfParam := sig.Params[0]
		selfType := selfParam.Type
		if selfType == nil {
			selfType = Any()
		}
		selfSym := &VarSymbol{
			Name: "self", Type: selfType, IsLocal: true, Kind: "parameter",
			NameSpan: selfParam.Span, FullSpan: spanOrZero(selfParam.Span),
			VisibleFrom: fscope.span.Start, ImplicitSelf: true, Inferred: true,
			ExplicitType: true, BindingStart: fscope.span.Start,
		}
		if sym != nil {
			selfSym.NameSpan = sym.NameSpan
			selfSym.FullSpan = sym.FullSpan
			selfSym.BindingStart = sym.NameSpan.Start
		}
		fscope.addLocal(selfSym)
		paramOffset = 1
	}
	fnParams := fnParamsFromNode(c.tree, paramsNode)
	for i, p := range fnParams {
		if p.Vararg {
			continue
		}
		pType := Any()
		si := i + paramOffset
		if si < len(sig.Params) && !sig.Params[si].Vararg {
			if sig.Params[si].Type != nil {
				pType = sig.Params[si].Type
			}
		}
		psym := &VarSymbol{
			Name: p.Name, Type: pType, IsLocal: true, Kind: "parameter",
			NameSpan: p.Span, FullSpan: stmtLikeSpan(p.Span), VisibleFrom: fscope.span.Start,
			Inferred: true, ExplicitType: true, BindingStart: p.Span.Start,
		}
		if doc != nil {
			psym.Doc = doc
		}
		fscope.addLocal(psym)
		c.recordBinding(psym)
		c.setTokenInfo(p.Span.Start, c.tokenInfoForSymbol(psym, nil))
	}
	if !sig.ReturnAnnotated && len(sig.Returns) == 0 {
		sig.ReturnsPending = true
	}
	prev := c.curFunc
	c.curFunc = ctx
	c.walkBlock(body, fscope)
	if sym != nil && sym.FullSpan.End > 0 {
		c.applyPendingCasts(sym.FullSpan.End, fscope)
	}
	c.curFunc = prev
	sig.ReturnsPending = false
	if sig.ReturnAnnotated && len(ctx.returnLists) == 0 {
		fixedLen := len(ctx.expectedReturns)
		if sig.VarargReturns && sig.FixedReturnCount < fixedLen {
			fixedLen = sig.FixedReturnCount
		}
		for i := 0; i < fixedLen; i++ {
			exp := ctx.expectedReturns[i]
			if exp == nil || !DefiniteMismatch(Nil(), exp) {
				continue
			}
			var rel []Related
			if i < len(ctx.returnSpans) {
				uri := ""
				if ctx.sig != nil {
					uri = ctx.sig.OriginURI
				}
				rel = append(rel, Related{URI: uri, Span: ctx.returnSpans[i], Message: "Return annotation"})
			}
			msg := fmt.Sprintf("Return value expected %s, got nil", exp.String())
			if len(ctx.expectedReturns) > 1 {
				msg = fmt.Sprintf("Return value %d expected %s, got nil", i+1, exp.String())
			}
			c.addDiag("return-type-mismatch", msg, sig.Origin, rel...)
		}
	}
	// Infer unannotated return positions.
	annotatedCount := 0
	if ctx.returnAnnotated {
		annotatedCount = len(ctx.expectedReturns)
	}
	inferred := inferReturnList(ctx.returnLists)
	if inferred == nil {
		if !sig.ReturnAnnotated {
			// No explicit return statements: signature keeps no results; callers
			// see nil in value position.
		}
	} else if !sig.ReturnAnnotated {
		sig.Returns = inferred
		if ctx.inferredVararg && len(inferred) > 0 {
			sig.VarargReturns = true
			sig.FixedReturnCount = len(inferred) - 1
		}
	} else if len(inferred) > annotatedCount && !sig.VarargReturns {
		// Fewer fixed @return annotations than returned positions: infer the rest.
		sig.Returns = append(append([]*Type(nil), sig.Returns...), inferred[annotatedCount:]...)
	}
	if sym != nil {
		sym.Signature = sig
		sym.Signatures = sigWithOverloads(sig)
		if sym.Type == nil || sym.Type.Kind != KindFunction || sym.Type.Func == nil {
			sym.Type = &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sym.Signatures}}
		} else {
			sym.Type.Func.Sigs = sym.Signatures
		}
	}
}

func spanOrZero(sp source.Span) source.Span   { return sp }
func stmtLikeSpan(sp source.Span) source.Span { return sp }

func bodySpan(body *parser.Node, sym *VarSymbol) source.Span {
	if body != nil && body.Span.Start != body.Span.End {
		return body.Span
	}
	if sym != nil {
		return sym.FullSpan
	}
	if body != nil {
		return body.Span
	}
	return source.Span{}
}

func inferReturnList(lists [][]*Type) []*Type {
	if len(lists) == 0 {
		return nil
	}
	maxLen := 0
	for _, l := range lists {
		if len(l) > maxLen {
			maxLen = len(l)
		}
	}
	if maxLen == 0 {
		return []*Type{}
	}
	out := make([]*Type, maxLen)
	for pos := 0; pos < maxLen; pos++ {
		var vals []*Type
		for _, l := range lists {
			if pos < len(l) {
				vals = append(vals, l[pos])
			} else {
				vals = append(vals, Nil())
			}
		}
		out[pos] = Widen(Union(vals...))
	}
	return out
}

// --- assignments ---

func (c *checker) walkAssign(stmt *parser.Node, doc *DocInfo, lexScope *scopeNode) {
	targets, rhs := assignParts(c.tree, stmt)
	var docType *Type
	if doc != nil && doc.HasType {
		t, unresolved := resolveTypeExprDiag(doc.TypeExpr, c.env, c.activeTypeParams())
		c.ownTypeShapes(t)
		span := doc.Span
		if doc.TypeSpan.Start != 0 || doc.TypeSpan.End != 0 {
			span = doc.TypeSpan
		}
		for _, u := range unresolved {
			c.addDiag("malformed-annotation", "Unresolved type name '"+u+"' in @type annotation", span)
		}
		docType = t
		for _, target := range targets {
			if target != nil && target.Kind == parser.NodeNameExpr {
				if tokIdx := FirstTokenIdx(c.tree, target); tokIdx >= 0 {
					tok := c.tree.Tokens[tokIdx]
					if !c.isLocalName(lexScope, tok.Text, tok.Span.Start) {
						sym := c.ensureGlobal(tok.Text)
						if sym.Doc == nil {
							sym.Doc = doc
						}
						sym.ExplicitType = true
						sym.Type = t
						c.recordBinding(sym)
					}
				}
			}
		}
	}
	expected := make([]*Type, len(targets))
	selfTypes := make([]*Type, len(targets))
	for i, t := range targets {
		if docType != nil {
			expected[i] = docType
			selfTypes[i] = functionSelfParamType(docType)
			continue
		}
		expected[i], selfTypes[i] = c.expectedTargetType(t, lexScope)
	}
	slots := c.evalListWithSelf(rhs, lexScope, expected, selfTypes, len(targets), doc)
	for i, target := range targets {
		if target == nil {
			continue
		}
		val := valueSlot{typ: Nil(), span: target.Span}
		if i < len(slots) {
			val = slots[i]
		}
		c.assignTarget(target, val, doc, docType, lexScope, stmt.Span)
	}
}

func (c *checker) isLocalName(lexScope *scopeNode, name string, offset int) bool {
	return lexScope != nil && lexScope.lookup(name, offset) != nil
}

func (c *checker) expectedTargetType(target *parser.Node, lexScope *scopeNode) (*Type, *Type) {
	if target == nil {
		return nil, nil
	}
	switch target.Kind {
	case parser.NodeNameExpr:
		idx := FirstTokenIdx(c.tree, target)
		if idx < 0 {
			return nil, nil
		}
		tok := c.tree.Tokens[idx]
		if tok.Kind != lexer.TokenIdentifier {
			return nil, nil
		}
		if sym := lexScope.lookup(tok.Text, tok.Span.Start); sym != nil {
			if sym.Uninitialized && !sym.ExplicitType {
				return nil, nil
			}
			return sym.effectiveType(), nil
		}
		if sym := c.lookupGlobal(tok.Text); sym != nil {
			if sym.Uninitialized && !sym.ExplicitType || sym.Type == nil || sym.Type.Kind == KindUnknown {
				return nil, nil
			}
			return sym.effectiveType(), nil
		}
		if gd := c.lookupEnvGlobal(tok.Text); gd != nil {
			return gd.Type, nil
		}
	case parser.NodeFieldExpr:
		ch := target.Children()
		if len(ch) < 1 {
			return nil, nil
		}
		name := ""
		for i := len(target.Parts) - 1; i >= 0; i-- {
			if target.Parts[i].Token >= 0 {
				tok := c.tree.Tokens[target.Parts[i].Token]
				if tok.Kind == lexer.TokenIdentifier {
					name = tok.Text
					break
				}
			}
		}
		if name == "" {
			return nil, nil
		}
		baseType := c.inferExprSilent(ch[0], lexScope)
		if baseType == nil {
			return nil, nil
		}
		baseType = expandForOp(baseType)
		if baseType.IsAnyLike() || baseType.Dynamic {
			return nil, nil
		}
		var expected *Type
		if mem, st := LookupMember(baseType, name); st == LookupFound {
			expected = mem.Type
		} else if idx := indexerOf(baseType); idx != nil {
			expected = idx.Value
		}
		var selfType *Type
		if !isMetamethodFieldName(name) {
			if t := functionSelfParamType(expected); t != nil {
				selfType = t
			} else {
				selfType = concreteSelfType(baseType)
			}
		}
		return expected, selfType
	case parser.NodeIndexExpr:
		ch := target.Children()
		if len(ch) < 2 {
			return nil, nil
		}
		baseType := c.inferExprSilent(ch[0], lexScope)
		if baseType == nil {
			return nil, nil
		}
		baseType = expandForOp(baseType)
		if baseType.IsAnyLike() || baseType.Dynamic {
			return nil, nil
		}
		selfType := concreteSelfType(baseType)
		if ch[1].Kind == parser.NodeStringExpr || ch[1].Kind == parser.NodeLongStringExpr {
			toks := ch[1].Tokens()
			if len(toks) > 0 {
				if name, ok := DecodeStringLiteral(c.tree.Tokens[toks[0]].Text); ok {
					if isMetamethodFieldName(name) {
						selfType = nil
					}
					keyType := c.inferExprSilent(ch[1], lexScope)
					if mem, st, vt := LookupIndex(baseType, keyType, name, true); st == LookupFound {
						if mem.Name != "" && vt != nil {
							return vt, selfType
						}
						return mem.Type, selfType
					}
					return nil, selfType
				}
			}
		} else {
			keyType := c.inferExprSilent(ch[1], lexScope)
			if idx := indexerOf(baseType); idx != nil {
				if keyType == nil || keyType.IsAnyLike() || Assignable(keyType, idx.Key) || Assignable(idx.Key, keyType) {
					return idx.Value, selfType
				}
			}
		}
		return nil, selfType
	}
	return nil, nil
}

func (c *checker) assignTarget(target *parser.Node, val valueSlot, doc *DocInfo, docType *Type, lexScope *scopeNode, stmtSpan source.Span) {
	if target == nil {
		return
	}
	switch target.Kind {
	case parser.NodeNameExpr:
		idx := FirstTokenIdx(c.tree, target)
		if idx < 0 {
			return
		}
		tok := c.tree.Tokens[idx]
		if tok.Kind != lexer.TokenIdentifier {
			return
		}
		sym := lexScope.lookup(tok.Text, tok.Span.Start)
		isLocal := sym != nil
		if sym == nil {
			sym = c.ensureGlobal(tok.Text)
			sym.IsGlobal = true
			if sym.Kind == "" {
				sym.Kind = "global"
			}
			if sym.NameSpan.Start == sym.NameSpan.End {
				sym.NameSpan = tok.Span
				sym.BindingStart = tok.Span.Start
			}
			if sym.Doc == nil {
				sym.Doc = doc
			}
		}
		if docType != nil {
			sym.ExplicitType = true
			sym.Type = docType
			sym.Uninitialized = false
			if DefiniteMismatch(val.typ, docType) {
				c.addDiag("assign-type-mismatch",
					"Cannot assign "+val.typ.String()+" to variable '"+sym.Name+"' of type "+docType.String(),
					tok.Span, c.diagRelatedForDoc(doc, "Type annotation")...)
			}
			c.recordBinding(sym)
			c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
			return
		}
		if doc != nil && len(doc.Classes) > 0 && !doc.HasType {
			// @class table definitions may be empty even when the class has
			// required fields; non-table values still fall through to the
			// normal mismatch check below.
			if val.typ == nil || isTableLike(val.typ) || val.typ.IsAnyLike() || val.typ.Dynamic {
				c.recordBinding(sym)
				c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
				return
			}
		}
		if !sym.ExplicitType && (sym.Uninitialized || !sym.Inferred && (sym.Type == nil || sym.Type.Kind == KindUnknown)) {
			if val.node != nil || val.unknownTail {
				sym.Type = Widen(val.typ)
				sym.Inferred = true
				sym.Uninitialized = false
			} else {
				sym.Type = Nil()
				sym.Uninitialized = true
				sym.Inferred = false
			}
			c.recordBinding(sym)
			c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
			return
		}
		// Check assignment against existing/inferred type. Branch narrowing
		// affects expression reads, not the declared assignment target type.
		expected := sym.effectiveType()
		if sym.NarrowedBase != nil {
			expected = sym.NarrowedBase
		}
		if val.node == nil && !val.unknownTail {
			val.typ = Nil()
		}
		if !sym.ExplicitType && sym.Inferred && sym.Type != nil && sym.Type.Kind == KindNil && !isNilType(val.typ) {
			// Previously uninitialized local now receives a value.
			sym.Type = Widen(val.typ)
			sym.Uninitialized = false
			c.recordBinding(sym)
			c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
			return
		}
		mismatch := DefiniteMismatch(val.typ, expected)
		if mismatch {
			rel := c.symRelated(sym, "Variable declared here")
			if sym.Doc != nil {
				rel = append(rel, c.diagRelatedForDoc(sym.Doc, "Type annotation")...)
			}
			c.addDiag("assign-type-mismatch",
				"Cannot assign "+val.typ.String()+" to variable '"+sym.Name+"' of type "+expected.String(),
				tok.Span, rel...)
		}
		wasFunction := sym.Type != nil && sym.Type.Kind == KindFunction
		if !sym.ExplicitType && (!mismatch || wasFunction) {
			newType := val.typ
			if newType == nil {
				newType = Nil()
			}
			keepUnion := !mismatch && sym.Type != nil && sym.Type.Kind == KindUnion &&
				newType != nil && Assignable(newType, sym.Type)
			if !keepUnion {
				if !sym.IsFunction || newType.Kind == KindFunction {
					sym.Type = Widen(newType)
				} else {
					sym.Type = Widen(newType)
				}
			}
			sym.Uninitialized = false
			sym.Inferred = true
			if newType.Kind == KindFunction && newType.Func != nil {
				sym.IsFunction = true
				sym.Kind = "function"
				if isLocal {
					sym.IsLocal = true
				}
				if len(newType.Func.Sigs) > 0 {
					sym.Signature = newType.Func.Sigs[0]
					sym.Signatures = newType.Func.Sigs
				}
			} else {
				sym.IsFunction = false
				sym.IsMethod = false
				sym.Signature = nil
				sym.Signatures = nil
				if isLocal {
					sym.Kind = "local"
				} else {
					sym.Kind = "global"
				}
			}
			c.recordBinding(sym)
			if sym.NameSpan.Start != tok.Span.Start {
				c.setTokenInfo(sym.NameSpan.Start, c.tokenInfoForSymbol(sym, nil))
			}
		}
		_ = isLocal
		c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
	case parser.NodeFieldExpr, parser.NodeIndexExpr:
		assignVal := val.typ
		if docType != nil {
			if val.typ != nil && DefiniteMismatch(val.typ, docType) {
				c.addDiag("assign-type-mismatch",
					"Cannot assign "+val.typ.String()+" to target of type "+docType.String(),
					target.Span, c.diagRelatedForDoc(doc, "Type annotation")...)
				// The annotation mismatch is already reported; suppress a
				// contradictory cascade claiming the annotation type was the
				// actual RHS value.
				assignVal = Error()
			} else {
				assignVal = docType
			}
		}
		c.assignComplexTarget(target, assignVal, lexScope, stmtSpan)
	default:
		c.evalExpr(target, lexScope)
	}
}

func isNilType(t *Type) bool {
	return t != nil && t.Kind == KindNil
}

func (c *checker) assignComplexTarget(target *parser.Node, valueType *Type, lexScope *scopeNode, stmtSpan source.Span) {
	baseNode, segs, ok := flattenTargetChain(c.tree, target)
	if !ok || baseNode == nil {
		c.evalExpr(target, lexScope)
		return
	}
	baseExpr := baseNode
	var ownerType *Type
	var baseSym *VarSymbol
	if baseExpr.Kind == parser.NodeNameExpr {
		idx := FirstTokenIdx(c.tree, baseExpr)
		if idx < 0 {
			return
		}
		tok := c.tree.Tokens[idx]
		if tok.Kind == lexer.TokenIdentifier {
			if sym := lexScope.lookup(tok.Text, tok.Span.Start); sym != nil {
				baseSym = sym
			} else if sym := c.lookupGlobal(tok.Text); sym != nil {
				baseSym = sym
			} else if gd := c.lookupEnvGlobal(tok.Text); gd != nil {
				ownerType = gd.Type
			} else {
				baseSym = c.ensureGlobal(tok.Text)
			}
			if baseSym != nil {
				ownerType = baseSym.effectiveType()
				c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(baseSym, nil))
			}
		}
	} else {
		ownerType = c.evalExpr(baseExpr, lexScope)
	}
	if ownerType == nil {
		ownerType = Any()
	}
	if baseSym != nil {
		ownerType = baseSym.effectiveType()
	} else {
		ownerType = ownerType.CloneValueType()
		c.ownTypeShape(ownerType)
	}
	for i, seg := range segs {
		isLast := i == len(segs)-1
		if seg.dynamic {
			if seg.node != nil {
				c.evalExpr(seg.node, lexScope)
			}
			if !isLast {
				ownerType = Any()
				continue
			}
			c.assignDynamicIndex(baseSym, ownerType, valueType, seg, lexScope, stmtSpan)
			return
		}
		if ownerType == nil || ownerType.IsAnyLike() || ownerType.Dynamic {
			if isLast {
				return
			}
			ownerType = Any()
			continue
		}
		if ownerType.Kind == KindAlias || ownerType.Kind == KindTypeParam {
			ownerType = expandType(ownerType, map[*Type]bool{}).CloneValueType()
			c.ownTypeShape(ownerType)
		}
		if ownerType.Kind != KindTable && ownerType.Kind != KindClass {
			if !ownerType.IsAnyLike() && !ownerType.Dynamic {
				c.addDiag("not-indexable", "Cannot index value of type "+ownerType.String(), seg.span)
			}
			ownerType = Error()
			continue
		}
		if !isLast {
			mem, st := LookupMember(ownerType, seg.name)
			if st == LookupFound {
				ownerType = mem.Type
				c.setTokenInfo(seg.span.Start, memberTokenInfo(mem, c.env))
			} else if ownerType.Kind == KindTable && ownerType.Shape != nil && ownerType.Shape.Open {
				ft := NewShape(true)
				c.ownTypeShape(ft)
				c.setFieldOnType(ownerType, seg.name, ft, FieldMeta{Origin: seg.span})
				c.setTokenInfo(seg.span.Start, &TokenInfo{Type: ft, Kind: "field", Name: seg.name, Env: c.env})
				ownerType = ft
			} else if st == LookupUnknown {
				// __index/unknown metatable escape: follow the permissive type
				// without opening or mutating the closed owner.
				if mem.Type != nil {
					ownerType = mem.Type
				} else {
					ownerType = Any()
				}
				c.setTokenInfo(seg.span.Start, memberTokenInfo(mem, c.env))
			} else {
				c.reportUnknownField(ownerType, seg.name, seg.span)
				ownerType = Any()
			}
			continue
		}
		// Final static field assignment.
		field := directFieldOf(ownerType, seg.name)
		if field != nil {
			if mem, ok := LookupMember(ownerType, seg.name); ok == LookupFound {
				c.setTokenInfo(seg.span.Start, memberTokenInfo(mem, c.env))
			}
			expectedField := field.Type
			if field.Optional {
				expectedField = Optional(expectedField)
			}
			mismatch := valueType != nil && DefiniteMismatch(valueType, expectedField)
			if mismatch {
				rel := []Related{}
				if field.OriginURI != "" || field.Origin.Start != field.Origin.End {
					rel = append(rel, Related{URI: field.OriginURI, Span: field.Origin, Message: "Field declared here"})
				}
				c.addDiag("assign-type-mismatch",
					"Cannot assign "+valueType.String()+" to field '"+seg.name+"' of type "+expectedField.String(),
					seg.span, rel...)
			}
			wasFunctionField := field.Type != nil && field.Type.Kind == KindFunction
			if (!mismatch || wasFunctionField) && ownerType.Kind == KindTable && ownerType.Shape != nil && ownerType.Shape.Open && valueType != nil {
				c.guardShape(ownerType.Shape)
				field.Type = Widen(valueType)
				field.Optional = false
				if valueType.Kind == KindFunction && valueType.Func != nil {
					field.Method = isMethodSignature(valueType.Func.Sigs[0])
				}
			}
			return
		}
		// A declared indexer covers static keys that are not named fields on
		// closed classes/table shapes.
		if idx := indexerOf(ownerType); idx != nil &&
			(ownerType.Kind == KindClass || (ownerType.Kind == KindTable && ownerType.Shape != nil && !ownerType.Shape.Open)) {
			if valueType != nil && DefiniteMismatch(valueType, idx.Value) {
				c.addDiag("assign-type-mismatch",
					"Cannot assign "+valueType.String()+" to index of type "+idx.Value.String(), seg.span)
			}
			return
		}
		// Missing field.
		if ownerType.Kind == KindTable && ownerType.Shape != nil && ownerType.Shape.Open {
			newType := valueType
			if newType == nil {
				newType = Nil()
			}
			c.setFieldOnType(ownerType, seg.name, Widen(newType), FieldMeta{Origin: seg.span})
			if mem, ok := LookupMember(ownerType, seg.name); ok == LookupFound {
				c.setTokenInfo(seg.span.Start, memberTokenInfo(mem, c.env))
			}
			return
		}
		// Metatable __index/indexer escapes suppress unknown-field; closed
		// classes/table shapes still stay closed and unmodified.
		if _, st := LookupMember(ownerType, seg.name); st == LookupUnknown || st == LookupFound {
			return
		}
		// Closed class/table missing field: warn, keeping the declaration
		// closed and unmodified.
		kindName := "class"
		ownerName := ownerType.String()
		if ownerType.Kind == KindTable {
			kindName = "table"
		}
		if c.env != nil && ownerType.Kind == KindClass && ownerType.Class != nil {
			ownerName = ownerType.Class.Name
		}
		c.addDiag("unknown-field",
			fmt.Sprintf("Field '%s' does not exist on %s '%s'", seg.name, kindName, ownerName), seg.span)
	}
}

func (c *checker) assignDynamicIndex(baseSym *VarSymbol, ownerType *Type, valueType *Type, seg targetSegment, lexScope *scopeNode, stmtSpan source.Span) {
	if ownerType == nil {
		return
	}
	if ownerType.Kind == KindAlias || ownerType.Kind == KindTypeParam {
		ownerType = expandType(ownerType, map[*Type]bool{})
	}
	if ownerType.Kind != KindTable && ownerType.Kind != KindClass {
		if !ownerType.IsAnyLike() && !ownerType.Dynamic {
			c.addDiag("not-indexable", "Cannot index value of type "+ownerType.String(), seg.span)
		}
		return
	}
	if ownerType.Kind == KindTable && ownerType.Shape != nil && ownerType.Shape.Open {
		c.markDynamic(baseSym, ownerType)
		return
	}
	if idx := indexerOf(ownerType); idx != nil {
		if valueType != nil && DefiniteMismatch(valueType, idx.Value) {
			c.addDiag("assign-type-mismatch",
				"Cannot assign "+valueType.String()+" to index of type "+idx.Value.String(), seg.span)
		}
		return
	}
	c.markDynamic(baseSym, ownerType)
}

func (c *checker) markDynamic(baseSym *VarSymbol, ownerType *Type) {
	if baseSym == nil {
		// Avoid mutating shared environment declarations when there is no
		// local/global symbol wrapper to own the dynamic clone.
		return
	}
	baseSym.Dynamic = true
	if baseSym.Type != nil {
		dyn := baseSym.Type.CloneValueType()
		c.ownTypeShape(dyn)
		markShapeDynamic(dyn)
		baseSym.Type = dyn
	} else if ownerType != nil {
		dyn := ownerType.CloneValueType()
		c.ownTypeShape(dyn)
		markShapeDynamic(dyn)
		baseSym.Type = dyn
	}
	c.recordBinding(baseSym)
}

func markShapeDynamic(t *Type) {
	if t == nil {
		return
	}
	if t.Kind == KindTable && t.Shape != nil {
		t.Shape.Open = true
		if t.Shape.Indexer == nil {
			t.Shape.Indexer = &Indexer{Key: Any(), Value: Any()}
		} else {
			t.Shape.Indexer.Value = Any()
		}
	}
	t.Dynamic = true
	if t.Kind == KindTable && t.Shape != nil {
		t.Shape.Open = true
	}
}

func directFieldOf(t *Type, name string) *Field {
	if t == nil {
		return nil
	}
	if t.Kind == KindTable && t.Shape != nil {
		if f := t.Shape.Fields[name]; f != nil {
			return f
		}
		if t.Shape.Class != nil {
			if f, ok := classField(t.Shape.Class, name, map[*ClassDef]bool{}); ok {
				return f
			}
		}
	}
	if t.Kind == KindClass && t.Class != nil {
		if f, ok := classField(t.Class, name, map[*ClassDef]bool{}); ok {
			return classFieldWithSubs(t, f)
		}
	}
	return nil
}

func (c *checker) inferExprSilent(expr *parser.Node, lexScope *scopeNode) *Type {
	savedEmit := c.emit
	c.emit = false
	t := c.inferExpr(expr, lexScope, nil)
	c.emit = savedEmit
	return t
}

type targetSegment struct {
	name    string
	span    source.Span
	hasName bool
	dynamic bool
	node    *parser.Node
}

func flattenTargetChain(tree *parser.Tree, n *parser.Node) (*parser.Node, []targetSegment, bool) {
	if n == nil {
		return nil, nil, false
	}
	switch n.Kind {
	case parser.NodeNameExpr:
		return n, nil, true
	case parser.NodeFieldExpr:
		ch := n.Children()
		if len(ch) == 0 {
			return nil, nil, false
		}
		base, segs, ok := flattenTargetChain(tree, ch[0])
		if !ok {
			return nil, nil, false
		}
		fieldIdx := -1
		for _, part := range n.Parts {
			if part.Node == nil && part.Token >= 0 && tree.Tokens[part.Token].Kind == lexer.TokenIdentifier {
				fieldIdx = part.Token
			}
		}
		if fieldIdx < 0 {
			return nil, nil, false
		}
		tok := tree.Tokens[fieldIdx]
		segs = append(segs, targetSegment{name: tok.Text, span: tok.Span, hasName: true})
		return base, segs, true
	case parser.NodeIndexExpr:
		ch := n.Children()
		if len(ch) < 2 {
			return nil, nil, false
		}
		base, segs, ok := flattenTargetChain(tree, ch[0])
		if !ok {
			return nil, nil, false
		}
		keyNode := ch[1]
		if keyNode.Kind == parser.NodeStringExpr || keyNode.Kind == parser.NodeLongStringExpr {
			toks := keyNode.Tokens()
			if len(toks) > 0 {
				if s, ok := DecodeStringLiteral(tree.Tokens[toks[0]].Text); ok {
					tok := tree.Tokens[toks[0]]
					span := tok.Span
					if openLen, closeLen, ok := StringLiteralContentBounds(tok.Text); ok {
						span = source.Span{Start: tok.Span.Start + openLen, End: tok.Span.End - closeLen}
					}
					segs = append(segs, targetSegment{name: s, span: span, hasName: true})
					return base, segs, true
				}
			}
		}
		segs = append(segs, targetSegment{dynamic: true, node: keyNode, span: n.Span})
		return base, segs, true
	default:
		return nil, nil, false
	}
}

func (c *checker) walkCompoundAssign(stmt *parser.Node, doc *DocInfo, lexScope *scopeNode) {
	children := stmt.Children()
	if len(children) < 2 {
		return
	}
	target := children[0]
	rhs := children[len(children)-1]
	opText := ""
	for _, part := range stmt.Parts {
		if part.Node == nil && part.Token >= 0 {
			tok := c.tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator && strings.HasSuffix(tok.Text, "=") &&
				tok.Text != "==" && tok.Text != "~=" && tok.Text != "!=" && tok.Text != "<=" && tok.Text != ">=" {
				opText = tok.Text
				break
			}
		}
	}
	op := strings.TrimSuffix(opText, "=")
	leftType := c.evalTargetRead(target, lexScope)
	rightType := c.evalExpr(rhs, lexScope)
	if leftType == nil {
		leftType = Any()
	}
	if rightType == nil {
		rightType = Any()
	}
	result := c.binaryOpType(op, leftType, rightType, target.Span)
	c.assignTarget(target, valueSlot{typ: result, node: stmt}, doc, nil, lexScope, stmt.Span)
}

func (c *checker) evalTargetRead(target *parser.Node, lexScope *scopeNode) *Type {
	if target == nil {
		return Any()
	}
	// Compound assignment re-checks the target when writing the result; avoid
	// reporting an unknown target field twice from the read pass.
	saved := c.suppressUnknownFieldRead
	c.suppressUnknownFieldRead = true
	defer func() { c.suppressUnknownFieldRead = saved }()
	switch target.Kind {
	case parser.NodeNameExpr:
		typ, _, _ := c.evalNameExpr(target, lexScope)
		return typ
	case parser.NodeFieldExpr, parser.NodeIndexExpr:
		return c.evalExpr(target, lexScope)
	}
	return c.evalExpr(target, lexScope)
}

// --- return statements ---

func (c *checker) walkReturn(stmt *parser.Node, lexScope *scopeNode) {
	var exprs []*parser.Node
	for _, part := range stmt.Parts {
		if part.Node != nil {
			exprs = append(exprs, part.Node)
		}
	}
	ctx := c.curFunc
	var expected []*Type
	fixedLen := 0
	var variadicType *Type
	if ctx != nil && ctx.returnAnnotated {
		expected = ctx.expectedReturns
		fixedLen = len(expected)
		if ctx.sig != nil && ctx.sig.VarargReturns && ctx.sig.FixedReturnCount < fixedLen {
			fixedLen = ctx.sig.FixedReturnCount
			if fixedLen < len(expected) {
				variadicType = expected[fixedLen]
			}
		}
	}
	want := len(expected)
	if variadicType != nil {
		want = fixedLen
	}
	slots := c.evalList(exprs, lexScope, expected, want, nil)
	if ctx == nil {
		return
	}
	if !ctx.returnAnnotated {
		var types []*Type
		for _, s := range slots {
			types = append(types, s.typ)
		}
		if len(slots) > 0 && slots[len(slots)-1].unknownTail {
			ctx.inferredVararg = true
		}
		ctx.returnLists = append(ctx.returnLists, types)
		return
	}
	// Record inferred extra positions as well.
	var allTypes []*Type
	for _, s := range slots {
		allTypes = append(allTypes, s.typ)
	}
	ctx.returnLists = append(ctx.returnLists, allTypes)
	checkReturnAt := func(i int, exp *Type, isVariadic bool) {
		if exp == nil {
			return
		}
		var actual *Type
		var span source.Span
		if i < len(slots) && (slots[i].node != nil || slots[i].unknownTail) {
			actual = slots[i].typ
			span = slots[i].span
			if span.Start == 0 && span.End == 0 {
				span = stmt.Span
			}
		} else {
			actual = Nil()
			span = stmt.Span
		}
		if DefiniteMismatch(actual, exp) {
			var rel []Related
			spanIdx := i
			if isVariadic {
				spanIdx = fixedLen
			}
			if spanIdx >= 0 && spanIdx < len(ctx.returnSpans) {
				uri := ""
				if ctx.sig != nil {
					uri = ctx.sig.OriginURI
				}
				rel = append(rel, Related{URI: uri, Span: ctx.returnSpans[spanIdx], Message: "Return annotation"})
			} else if ctx.sig != nil && (ctx.sig.Origin != (source.Span{}) || ctx.sig.OriginURI != "") {
				rel = append(rel, Related{URI: ctx.sig.OriginURI, Span: ctx.sig.Origin, Message: "Function declaration"})
			}
			pos := i + 1
			var msg string
			if len(expected) == 1 && !isVariadic {
				msg = fmt.Sprintf("Return value expected %s, got %s", exp.String(), actual.String())
			} else {
				msg = fmt.Sprintf("Return value %d expected %s, got %s", pos, exp.String(), actual.String())
			}
			c.addDiag("return-type-mismatch", msg, span, rel...)
		}
	}
	if variadicType != nil {
		for i := 0; i < fixedLen; i++ {
			checkReturnAt(i, expected[i], false)
		}
		for i := fixedLen; i < len(slots); i++ {
			if i < len(slots) && slots[i].node == nil && !slots[i].unknownTail {
				// Padded slot beyond explicit returns in variadic position.
				continue
			}
			checkReturnAt(i, variadicType, true)
		}
		return
	}
	for i, exp := range expected {
		checkReturnAt(i, exp, false)
	}
}

// --- control flow ---

func (c *checker) walkIf(stmt *parser.Node, lexScope *scopeNode) {
	var conds []*parser.Node
	var blocks []*parser.Node
	hasElse := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeBlock {
				blocks = append(blocks, part.Node)
			} else {
				conds = append(conds, part.Node)
			}
			continue
		}
		if part.Token >= 0 {
			tok := c.tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenKeyword && tok.Text == "else" {
				hasElse = true
			}
		}
	}
	base := c.snapshotBranchState(lexScope)
	for _, cond := range conds {
		c.evalExpr(cond, lexScope)
	}
	c.restoreBranchState(base)
	elseBlock := (*parser.Node)(nil)
	if hasElse && len(blocks) == len(conds)+1 {
		elseBlock = blocks[len(blocks)-1]
		blocks = blocks[:len(blocks)-1]
	}
	var finals []map[*VarSymbol]varState
	for i, block := range blocks {
		var cond *parser.Node
		if i < len(conds) {
			cond = conds[i]
		}
		overrides := c.narrowFromCondition(cond, true, lexScope)
		finals = append(finals, c.walkBranchIsolated(block, lexScope, overrides, base))
	}
	includeBase := true
	if elseBlock != nil {
		var overrides map[*VarSymbol]*Type
		if len(conds) == 1 {
			overrides = c.narrowFromCondition(conds[0], false, lexScope)
		}
		finals = append(finals, c.walkBranchIsolated(elseBlock, lexScope, overrides, base))
		includeBase = false
	}
	c.mergeBranchStates(base, finals, includeBase)
}

type varState struct {
	typ            *Type
	cast           *Type
	narrowedBase   *Type
	isGlobal       bool
	isLocal        bool
	isFunction     bool
	isMethod       bool
	kind           string
	signature      *Signature
	signatures     []*Signature
	deprecated     bool
	deprecatedText string
	doc            *DocInfo
	explicitType   bool
	inferred       bool
	uninitialized  bool
	dynamic        bool
}

func captureVarState(sym *VarSymbol) varState {
	if sym == nil {
		return varState{}
	}
	return varState{
		typ: sym.Type, cast: sym.CastType, narrowedBase: sym.NarrowedBase,
		isGlobal: sym.IsGlobal, isLocal: sym.IsLocal, isFunction: sym.IsFunction,
		isMethod: sym.IsMethod, kind: sym.Kind, signature: sym.Signature,
		signatures: append([]*Signature(nil), sym.Signatures...),
		deprecated: sym.Deprecated, deprecatedText: sym.DeprecatedText, doc: sym.Doc,
		explicitType: sym.ExplicitType, inferred: sym.Inferred,
		uninitialized: sym.Uninitialized, dynamic: sym.Dynamic,
	}
}

func applyVarState(sym *VarSymbol, st varState) {
	if sym == nil {
		return
	}
	sym.Type = st.typ
	sym.CastType = st.cast
	sym.NarrowedBase = st.narrowedBase
	sym.IsGlobal = st.isGlobal
	sym.IsLocal = st.isLocal
	sym.IsFunction = st.isFunction
	sym.IsMethod = st.isMethod
	sym.Kind = st.kind
	sym.Signature = st.signature
	sym.Signatures = append([]*Signature(nil), st.signatures...)
	sym.Deprecated = st.deprecated
	sym.DeprecatedText = st.deprecatedText
	sym.Doc = st.doc
	sym.ExplicitType = st.explicitType
	sym.Inferred = st.inferred
	sym.Uninitialized = st.uninitialized
	sym.Dynamic = st.dynamic
}

type bindingSnap struct {
	typ     *Type
	hasType bool
	sigs    []*Signature
	hasSigs bool
}

type tokenSnap struct {
	info *TokenInfo
	has  bool
}

type branchSnapshot struct {
	states       map[*VarSymbol]varState
	bindings     map[int]bindingSnap
	tokenInfos   map[int]tokenSnap
	metaCasts    map[string]*Type
	globalExtras map[string]bool
}

func (c *checker) scopeSymbols(parent *scopeNode) map[*VarSymbol]bool {
	syms := map[*VarSymbol]bool{}
	for sc := parent; sc != nil; sc = sc.parent {
		for _, sym := range sc.vars {
			if sym != nil {
				syms[sym] = true
			}
		}
	}
	for _, sym := range c.globals {
		if sym != nil {
			syms[sym] = true
		}
	}
	return syms
}

func (c *checker) snapshotBranchState(parent *scopeNode) *branchSnapshot {
	bs := &branchSnapshot{
		states: map[*VarSymbol]varState{}, bindings: map[int]bindingSnap{},
		tokenInfos: map[int]tokenSnap{}, metaCasts: map[string]*Type{},
		globalExtras: map[string]bool{},
	}
	for name := range c.globals {
		bs.globalExtras[name] = true
	}
	for name, t := range c.metaCasts {
		bs.metaCasts[name] = t
	}
	for sym := range c.scopeSymbols(parent) {
		bs.states[sym] = captureVarState(sym)
		key := sym.BindingStart
		if key == 0 {
			key = sym.NameSpan.Start
		}
		if key != 0 || sym.NameSpan.Start == 0 && sym.NameSpan.End > 0 {
			bs.bindings[key] = bindingSnap{
				typ: c.res.BindingTypes[key], hasType: func() bool { _, ok := c.res.BindingTypes[key]; return ok }(),
				sigs: c.res.BindingSigs[key], hasSigs: func() bool { _, ok := c.res.BindingSigs[key]; return ok }(),
			}
		}
		if sym.NameSpan.Start != 0 || sym.NameSpan.End != 0 {
			start := sym.NameSpan.Start
			bs.tokenInfos[start] = tokenSnap{info: c.res.TokenInfos[start], has: func() bool { _, ok := c.res.TokenInfos[start]; return ok }()}
		}
	}
	return bs
}

func (c *checker) restoreBranchState(bs *branchSnapshot) {
	if bs == nil {
		return
	}
	for sym, st := range bs.states {
		applyVarState(sym, st)
	}
	for key, b := range bs.bindings {
		if b.hasType {
			c.res.BindingTypes[key] = b.typ
		} else {
			delete(c.res.BindingTypes, key)
		}
		if b.hasSigs {
			c.res.BindingSigs[key] = append([]*Signature(nil), b.sigs...)
		} else {
			delete(c.res.BindingSigs, key)
		}
	}
	for key, t := range bs.tokenInfos {
		if t.has {
			c.res.TokenInfos[key] = t.info
		} else {
			delete(c.res.TokenInfos, key)
		}
	}
	c.metaCasts = map[string]*Type{}
	for name, t := range bs.metaCasts {
		c.metaCasts[name] = t
	}
	for name := range c.globals {
		if !bs.globalExtras[name] {
			delete(c.globals, name)
		}
	}
}

func (c *checker) captureBranchStates(bs *branchSnapshot) map[*VarSymbol]varState {
	out := make(map[*VarSymbol]varState, len(bs.states))
	for sym := range bs.states {
		out[sym] = captureVarState(sym)
	}
	return out
}

func (c *checker) walkBranchIsolated(block *parser.Node, parent *scopeNode, overrides map[*VarSymbol]*Type, base *branchSnapshot) map[*VarSymbol]varState {
	savedEnv := c.env
	savedGuard := c.branch
	guard := newBranchGuard()
	c.branch = guard
	ec := newBranchCloneState(savedEnv, guard)
	savedStmtSigs := c.stmtSignatures
	branchStmtSigs := make(map[*parser.Node]*Signature, len(savedStmtSigs))
	for node, sg := range savedStmtSigs {
		branchStmtSigs[node] = ec.cloneSignature(sg)
	}
	c.stmtSignatures = branchStmtSigs
	c.env = ec.env
	c.restoreBranchState(base)
	for sym, st := range base.states {
		cloned := st
		cloned.typ = ec.cloneType(st.typ)
		cloned.cast = ec.cloneType(st.cast)
		cloned.narrowedBase = ec.cloneType(st.narrowedBase)
		cloned.signature = ec.cloneSignature(st.signature)
		cloned.signatures = ec.cloneSignatures(st.signatures)
		applyVarState(sym, cloned)
	}
	for sym, t := range overrides {
		baseType := sym.Type
		if sym.CastType != nil {
			baseType = sym.CastType
		}
		if sym.NarrowedBase != nil {
			baseType = sym.NarrowedBase
		}
		sym.Type = ec.cloneType(t)
		sym.CastType = nil
		sym.NarrowedBase = baseType
	}
	savedFunc := c.curFunc
	returnListLen := 0
	if savedFunc != nil {
		returnListLen = len(savedFunc.returnLists)
	}
	child := &scopeNode{parent: parent, span: block.Span}
	c.walkBlock(block, child)
	rawFinal := c.captureBranchStates(base)
	mapper := newPrepassRemapState(newPrepassRemap(ec), savedEnv)
	final := make(map[*VarSymbol]varState, len(rawFinal))
	for sym, st := range rawFinal {
		st.typ = mapper.remapType(st.typ)
		st.cast = mapper.remapType(st.cast)
		st.narrowedBase = mapper.remapType(st.narrowedBase)
		st.signature = mapper.remapSignature(st.signature)
		st.signatures = mapper.remapSignatures(st.signatures)
		final[sym] = st
	}
	if savedFunc != nil {
		for i := returnListLen; i < len(savedFunc.returnLists); i++ {
			for j, t := range savedFunc.returnLists[i] {
				savedFunc.returnLists[i][j] = mapper.remapType(t)
			}
		}
	}
	for node, bsig := range branchStmtSigs {
		orig := savedStmtSigs[node]
		if orig == nil {
			continue
		}
		if mapped := mapper.remapSignature(bsig); mapped != nil && mapped != orig {
			*orig = *mapped
		}
	}
	if savedGuard != nil {
		for s := range guard.ownedShapes {
			savedGuard.ownShape(s)
		}
	}
	guard.restore()
	c.branch = savedGuard
	c.stmtSignatures = savedStmtSigs
	c.env = savedEnv
	c.restoreBranchState(base)
	return final
}

func mergeBranchTypes(types []*Type, fallback *Type) *Type {
	seen := map[string]bool{}
	var unique []*Type
	for _, t := range types {
		if t == nil {
			continue
		}
		// A dynamic escape (rawset/dynamic key write) performed only inside
		// one branch must not replace a closed base type after merge. When the
		// branch type is structurally the base type with only Dynamic toggled,
		// keep the base type.
		if t.Dynamic && fallback != nil && !fallback.Dynamic && TypeKey(t) == TypeKey(fallback) {
			t = fallback
		}
		key := TypeKey(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, t)
	}
	if len(unique) == 0 {
		return fallback
	}
	if len(unique) == 1 {
		return unique[0]
	}
	return Union(unique...)
}

func (c *checker) mergeBranchStates(base *branchSnapshot, finals []map[*VarSymbol]varState, includeBase bool) {
	for sym, baseState := range base.states {
		var states []varState
		if includeBase {
			states = append(states, baseState)
		}
		for _, final := range finals {
			if st, ok := final[sym]; ok {
				states = append(states, st)
			}
		}
		if len(states) == 0 {
			continue
		}
		var types []*Type
		sameMeta := true
		first := states[0]
		for _, st := range states {
			types = append(types, st.typ)
			if st.kind != first.kind || st.isGlobal != first.isGlobal || st.isLocal != first.isLocal ||
				st.isFunction != first.isFunction || st.isMethod != first.isMethod ||
				st.signature != first.signature || st.explicitType != first.explicitType ||
				st.inferred != first.inferred || st.uninitialized != first.uninitialized ||
				st.dynamic != first.dynamic || st.cast != first.cast || st.narrowedBase != first.narrowedBase ||
				st.deprecated != first.deprecated || st.doc != first.doc {
				sameMeta = false
			}
			if len(st.signatures) != len(first.signatures) {
				sameMeta = false
			}
		}
		merged := baseState
		if sameMeta {
			merged = first
		}
		merged.typ = mergeBranchTypes(types, baseState.typ)
		if merged.typ != nil && merged.typ.Kind == KindFunction && merged.typ.Func != nil && len(merged.typ.Func.Sigs) > 0 {
			merged.signature = merged.typ.Func.Sigs[0]
			merged.signatures = merged.typ.Func.Sigs
		}
		if baseState.uninitialized {
			assigned := false
			for _, st := range states {
				if !st.uninitialized {
					assigned = true
					break
				}
			}
			if assigned {
				merged.uninitialized = false
				merged.inferred = true
			}
		}
		applyVarState(sym, merged)
		if sym.ImplicitSelf {
			continue
		}
		c.recordBinding(sym)
		if sym.NameSpan.Start != 0 || sym.NameSpan.End != 0 {
			c.setTokenInfo(sym.NameSpan.Start, c.tokenInfoForSymbol(sym, nil))
		}
	}
}

func (c *checker) walkBranch(block *parser.Node, parent *scopeNode, overrides map[*VarSymbol]*Type) {
	base := c.snapshotBranchState(parent)
	final := c.walkBranchIsolated(block, parent, overrides, base)
	c.mergeBranchStates(base, []map[*VarSymbol]varState{final}, true)
}

func (c *checker) narrowFromCondition(cond *parser.Node, truthy bool, lexScope *scopeNode) map[*VarSymbol]*Type {
	out := map[*VarSymbol]*Type{}
	c.narrowInto(cond, truthy, lexScope, out)
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c *checker) narrowInto(cond *parser.Node, truthy bool, lexScope *scopeNode, out map[*VarSymbol]*Type) {
	if cond == nil || lexScope == nil {
		return
	}
	if cond.Kind == parser.NodeParenExpr {
		ch := cond.Children()
		if len(ch) > 0 {
			c.narrowInto(ch[0], truthy, lexScope, out)
		}
		return
	}
	if cond.Kind == parser.NodeUnaryExpr {
		var op string
		var operand *parser.Node
		for _, part := range cond.Parts {
			if part.Node != nil {
				operand = part.Node
			} else if part.Token >= 0 {
				op = c.tree.Tokens[part.Token].Text
			}
		}
		if op == "not" {
			c.narrowInto(operand, !truthy, lexScope, out)
		}
		return
	}
	if cond.Kind == parser.NodeBinaryExpr {
		ch := cond.Children()
		if len(ch) < 2 {
			return
		}
		var op string
		for _, part := range cond.Parts {
			if part.Node != nil || part.Token < 0 {
				continue
			}
			tok := c.tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator {
				op = tok.Text
			}
		}
		left, right := ch[0], ch[1]
		// type(x) == "number"
		if op == "==" || op == "~=" || op == "!=" {
			if sym, typName, ok := extractTypeCall(left, right, c.tree); ok {
				_ = sym
				_ = typName
			}
			if sym, primitive, ok := c.matchTypeComparison(left, right, lexScope); ok {
				wantEq := op == "=="
				if !truthy {
					wantEq = !wantEq
				}
				if wantEq {
					out[sym] = primitive
				} else {
					out[sym] = excludeType(sym.effectiveType(), primitive)
				}
				return
			}
			if sym, lit, ok := c.matchNilOrLiteralComparison(left, right, lexScope); ok {
				wantEq := op == "=="
				if !truthy {
					wantEq = !wantEq
				}
				if lit == nil {
					if wantEq {
						out[sym] = Nil()
					} else {
						out[sym] = removeNil(sym.effectiveType())
					}
				} else if wantEq {
					out[sym] = lit
				} else {
					out[sym] = excludeType(sym.effectiveType(), lit)
				}
				return
			}
			if sym, lit, ok := c.matchNilOrLiteralComparison(right, left, lexScope); ok {
				wantEq := op == "=="
				if !truthy {
					wantEq = !wantEq
				}
				if lit == nil {
					if wantEq {
						out[sym] = Nil()
					} else {
						out[sym] = removeNil(sym.effectiveType())
					}
				} else if wantEq {
					out[sym] = lit
				} else {
					out[sym] = excludeType(sym.effectiveType(), lit)
				}
			}
			return
		}
		return
	}
	if cond.Kind == parser.NodeNameExpr {
		idx := FirstTokenIdx(c.tree, cond)
		if idx < 0 {
			return
		}
		tok := c.tree.Tokens[idx]
		if tok.Kind != lexer.TokenIdentifier {
			return
		}
		sym := lexScope.lookup(tok.Text, tok.Span.Start)
		if sym == nil || !sym.IsLocal {
			return
		}
		cur := sym.effectiveType()
		if cur.ContainsAnyLike() {
			return
		}
		if truthy {
			out[sym] = TruthyPart(cur)
		} else {
			out[sym] = FalsyPart(cur)
		}
	}
}

func extractTypeCall(left, right *parser.Node, tree *parser.Tree) (*parser.Node, string, bool) {
	return nil, "", false
}

func (c *checker) matchTypeComparison(left, right *parser.Node, lexScope *scopeNode) (*VarSymbol, *Type, bool) {
	var call, other *parser.Node
	if left != nil && left.Kind == parser.NodeCallExpr {
		call, other = left, right
	} else if right != nil && right.Kind == parser.NodeCallExpr {
		call, other = right, left
	}
	if call == nil || other == nil {
		return nil, nil, false
	}
	if other.Kind != parser.NodeStringExpr && other.Kind != parser.NodeLongStringExpr {
		return nil, nil, false
	}
	children := call.Children()
	if len(children) < 2 {
		return nil, nil, false
	}
	callee := children[0]
	if callee == nil || callee.Kind != parser.NodeNameExpr {
		return nil, nil, false
	}
	idx := FirstTokenIdx(c.tree, callee)
	if idx < 0 || c.tree.Tokens[idx].Text != "type" {
		return nil, nil, false
	}
	arg := children[1]
	if arg == nil || arg.Kind != parser.NodeNameExpr {
		return nil, nil, false
	}
	aidx := FirstTokenIdx(c.tree, arg)
	if aidx < 0 {
		return nil, nil, false
	}
	atok := c.tree.Tokens[aidx]
	if atok.Kind != lexer.TokenIdentifier || lexScope == nil {
		return nil, nil, false
	}
	sym := lexScope.lookup(atok.Text, atok.Span.Start)
	if sym == nil {
		return nil, nil, false
	}
	// Ensure type is not shadowed before treating it as builtin type().
	typeOffset := c.tree.Tokens[idx].Span.Start
	if sh := lexScope.lookup("type", typeOffset); sh != nil || c.lookupGlobal("type") != nil {
		return nil, nil, false
	}
	if gd := c.lookupEnvGlobal("type"); gd != nil && (gd.Layer != LayerCatalog || gd.Builtin == nil) {
		return nil, nil, false
	}
	oIdx := FirstTokenIdx(c.tree, other)
	if oIdx < 0 {
		return nil, nil, false
	}
	name, ok := DecodeStringLiteral(c.tree.Tokens[oIdx].Text)
	if !ok {
		return nil, nil, false
	}
	var pt *Type
	switch name {
	case "nil":
		pt = Nil()
	case "boolean":
		pt = Boolean()
	case "number":
		pt = Number()
	case "string":
		pt = String()
	case "table":
		pt = Table()
	case "function":
		pt = Function()
	case "thread":
		pt = Thread()
	default:
		return nil, nil, false
	}
	return sym, pt, true
}

func (c *checker) matchNilOrLiteralComparison(left, right *parser.Node, lexScope *scopeNode) (*VarSymbol, *Type, bool) {
	if left == nil || right == nil || left.Kind != parser.NodeNameExpr {
		return nil, nil, false
	}
	idx := FirstTokenIdx(c.tree, left)
	if idx < 0 {
		return nil, nil, false
	}
	tok := c.tree.Tokens[idx]
	if tok.Kind != lexer.TokenIdentifier || lexScope == nil {
		return nil, nil, false
	}
	sym := lexScope.lookup(tok.Text, tok.Span.Start)
	if sym == nil || !sym.IsLocal {
		return nil, nil, false
	}
	switch right.Kind {
	case parser.NodeNilExpr:
		return sym, nil, true
	case parser.NodeNumberExpr, parser.NodeStringExpr, parser.NodeLongStringExpr, parser.NodeTrueExpr, parser.NodeFalseExpr:
		lit := c.literalExprType(right)
		if lit != nil {
			if isNilType(lit) {
				return sym, nil, true
			}
			return sym, lit, true
		}
	}
	return nil, nil, false
}

func excludeType(t *Type, target *Type) *Type {
	if t == nil || target == nil || t.ContainsAnyLike() {
		return t
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		exp := expandType(t, map[*Type]bool{})
		if exp != t {
			return excludeType(exp, target)
		}
	}
	if t.Kind == KindUnion {
		var kept []*Type
		for _, m := range t.Members {
			if TypesEqual(m, target) || (Assignable(m, target) && Assignable(target, m)) {
				continue
			}
			kept = append(kept, m)
		}
		if len(kept) == 0 {
			return Any()
		}
		return Union(kept...)
	}
	if TypesEqual(t, target) || (Assignable(t, target) && Assignable(target, t)) {
		return Any()
	}
	return t
}

func removeNil(t *Type) *Type {
	rest, _ := SplitOptional(t)
	if rest == nil || rest.Kind == KindNil {
		return Any()
	}
	return rest
}

func (c *checker) walkWhile(stmt *parser.Node, lexScope *scopeNode) {
	var cond, body *parser.Node
	for _, part := range stmt.Parts {
		if part.Node == nil {
			continue
		}
		if part.Node.Kind == parser.NodeBlock {
			if body == nil {
				body = part.Node
			}
		} else if cond == nil {
			cond = part.Node
		}
	}
	if cond != nil {
		c.evalExpr(cond, lexScope)
	}
	overrides := c.narrowFromCondition(cond, true, lexScope)
	if body != nil {
		c.walkBranch(body, lexScope, overrides)
	}
}

func (c *checker) walkNumericFor(stmt *parser.Node, lexScope *scopeNode) {
	var varTokIdx = -1
	var body *parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeBlock {
				if body == nil {
					body = part.Node
				}
				continue
			}
			if part.Node.Kind == parser.NodeNameExpr && !seenEq && varTokIdx < 0 {
				if idx := FirstTokenIdx(c.tree, part.Node); idx >= 0 {
					varTokIdx = idx
				}
				continue
			}
			c.evalExpr(part.Node, lexScope)
			continue
		}
		if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "=" {
			seenEq = true
		}
	}
	loopScope := &scopeNode{parent: lexScope, span: stmt.Span}
	if varTokIdx >= 0 {
		tok := c.tree.Tokens[varTokIdx]
		if tok.Kind == lexer.TokenIdentifier {
			sym := &VarSymbol{
				Name: tok.Text, Type: Number(), IsLocal: true, Kind: "loop-variable",
				NameSpan: tok.Span, FullSpan: stmt.Span, VisibleFrom: loopScope.span.Start,
				Inferred: true, BindingStart: tok.Span.Start,
			}
			loopScope.addLocal(sym)
			c.recordBinding(sym)
			c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
		}
	}
	if body != nil {
		c.walkBranch(body, loopScope, nil)
	}
}

func (c *checker) walkGenericFor(stmt *parser.Node, lexScope *scopeNode) {
	var body *parser.Node
	var vars []int
	var exprs []*parser.Node
	seenIn := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeBlock {
				if body == nil {
					body = part.Node
				}
				continue
			}
			if part.Node.Kind == parser.NodeNameExpr && !seenIn {
				if idx := FirstTokenIdx(c.tree, part.Node); idx >= 0 {
					vars = append(vars, idx)
				}
				continue
			}
			if seenIn {
				exprs = append(exprs, part.Node)
			}
			continue
		}
		if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "in" {
			seenIn = true
		}
	}
	for _, e := range exprs {
		c.evalExpr(e, lexScope)
	}
	loopScope := &scopeNode{parent: lexScope, span: stmt.Span}
	for _, vidx := range vars {
		tok := c.tree.Tokens[vidx]
		if tok.Kind != lexer.TokenIdentifier {
			continue
		}
		sym := &VarSymbol{
			Name: tok.Text, Type: Any(), IsLocal: true, Kind: "loop-variable",
			NameSpan: tok.Span, FullSpan: stmt.Span, VisibleFrom: loopScope.span.Start,
			Inferred: true, BindingStart: tok.Span.Start,
		}
		loopScope.addLocal(sym)
		c.recordBinding(sym)
		c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, nil))
	}
	if body != nil {
		c.walkBranch(body, loopScope, nil)
	}
}

func (c *checker) walkRepeat(stmt *parser.Node, lexScope *scopeNode) {
	var body, cond *parser.Node
	seenUntil := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeBlock && !seenUntil {
				body = part.Node
			} else if seenUntil {
				cond = part.Node
			}
			continue
		}
		if part.Token >= 0 && c.tree.Tokens[part.Token].Text == "until" {
			seenUntil = true
		}
	}
	repeatScope := &scopeNode{parent: lexScope, span: stmt.Span}
	if cond != nil {
		repeatScope.span.End = cond.Span.End
	}
	c.walkBlock(body, repeatScope)
	if cond != nil {
		c.evalExpr(cond, repeatScope)
	}
}

var _ = luacats.IsPrimitiveType
