package types

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func (c *checker) evalExpr(expr *parser.Node, lexScope *scopeNode) *Type {
	return c.inferExpr(expr, lexScope, nil)
}

func (c *checker) evalExprExpected(expr *parser.Node, lexScope *scopeNode, expected *Type) *Type {
	return c.inferExpr(expr, lexScope, expected)
}

func (c *checker) evalList(nodes []*parser.Node, lexScope *scopeNode, expected []*Type, want int, doc *DocInfo) []valueSlot {
	return c.evalListWithSelf(nodes, lexScope, expected, nil, want, doc)
}

func (c *checker) evalListWithSelf(nodes []*parser.Node, lexScope *scopeNode, expected, selfTypes []*Type, want int, doc *DocInfo) []valueSlot {
	var out []valueSlot
	for i, n := range nodes {
		var exp *Type
		if i < len(expected) {
			exp = expected[i]
		}
		if i == len(nodes)-1 {
			if n != nil && (n.Kind == parser.NodeCallExpr || n.Kind == parser.NodeMethodCallExpr || n.Kind == parser.NodeVarargExpr) {
				slots, tail := c.evalMultiValues(n, lexScope)
				if tail && len(slots) > 0 {
					// Fill remaining expected/wanted positions with the tail type.
					for len(slots) < want {
						cp := slots[len(slots)-1]
						slots = append(slots, cp)
					}
				}
				out = append(out, slots...)
				continue
			}
		}
		var selfType *Type
		if i < len(selfTypes) {
			selfType = selfTypes[i]
		}
		typ := c.inferExprDocWithSelf(n, lexScope, exp, doc, selfType)
		out = append(out, valueSlot{typ: typ, node: n, span: nodeSpan(n)})
	}
	if len(out) < want {
		for len(out) < want {
			if len(nodes) > 0 && len(out) > 0 && out[len(out)-1].unknownTail {
				cp := out[len(out)-1]
				out = append(out, cp)
				continue
			}
			out = append(out, valueSlot{typ: Nil()})
		}
	}
	return out
}

func nodeSpan(n *parser.Node) source.Span {
	if n == nil {
		return source.Span{}
	}
	return n.Span
}

func (c *checker) evalMultiValues(expr *parser.Node, lexScope *scopeNode) ([]valueSlot, bool) {
	if expr == nil {
		return nil, false
	}
	switch expr.Kind {
	case parser.NodeCallExpr:
		out := c.evalCallExpr(expr, lexScope)
		c.res.ExprTypes[expr] = firstOrNil(out.types)
		return out.slots, out.unknownTail
	case parser.NodeMethodCallExpr:
		out := c.evalMethodCallExpr(expr, lexScope)
		c.res.ExprTypes[expr] = firstOrNil(out.types)
		return out.slots, out.unknownTail
	case parser.NodeVarargExpr:
		vt := Any()
		if c.curFunc != nil && c.curFunc.varargType != nil {
			vt = c.curFunc.varargType
		}
		c.res.ExprTypes[expr] = vt
		return []valueSlot{{typ: vt, node: expr, span: expr.Span, unknownTail: true}}, true
	case parser.NodeParenExpr:
		t := c.inferExpr(expr, lexScope, nil)
		return []valueSlot{{typ: t, node: expr, span: expr.Span}}, false
	default:
		t := c.inferExpr(expr, lexScope, nil)
		return []valueSlot{{typ: t, node: expr, span: expr.Span}}, false
	}
}

func firstOrNil(types []*Type) *Type {
	if len(types) == 0 {
		return Nil()
	}
	return types[0]
}

func (c *checker) exprDocForNode(n *parser.Node) *DocInfo {
	if n == nil {
		return nil
	}
	idx := FirstTokenIdx(c.tree, n)
	return DocForTokenIdx(c.tree, c.attached, c.docInfos, idx)
}

func (c *checker) inferExpr(expr *parser.Node, lexScope *scopeNode, expected *Type) *Type {
	return c.inferExprDoc(expr, lexScope, expected, nil)
}

// inferExprDoc infers an expression type. doc applies only when expr is a
// directly declared function expression (or a parenthesized one); nested
// subexpressions are evaluated without inheriting it.
func (c *checker) inferExprDoc(expr *parser.Node, lexScope *scopeNode, expected *Type, doc *DocInfo) *Type {
	return c.inferExprDocWithSelf(expr, lexScope, expected, doc, nil)
}

// inferExprDocWithSelf additionally supplies a receiver type for a directly
// declared function expression (or a parenthesized one), used to infer an
// unannotated explicit self parameter for table methods.
func (c *checker) inferExprDocWithSelf(expr *parser.Node, lexScope *scopeNode, expected *Type, doc *DocInfo, selfType *Type) *Type {
	if expr == nil {
		return Any()
	}
	var typ *Type
	switch expr.Kind {
	case parser.NodeNilExpr:
		typ = Nil()
	case parser.NodeTrueExpr:
		typ = LiteralBool(true)
	case parser.NodeFalseExpr:
		typ = LiteralBool(false)
	case parser.NodeNumberExpr:
		typ = c.literalExprType(expr)
	case parser.NodeStringExpr, parser.NodeLongStringExpr:
		typ = c.literalExprType(expr)
	case parser.NodeVarargExpr:
		typ = Any()
		if c.curFunc != nil && c.curFunc.varargType != nil {
			typ = c.curFunc.varargType
		}
	case parser.NodeNameExpr:
		typ, _, _ = c.evalNameExpr(expr, lexScope)
	case parser.NodeParenExpr:
		ch := expr.Children()
		if len(ch) > 0 {
			typ = c.inferExprDocWithSelf(ch[0], lexScope, expected, doc, selfType)
		} else {
			typ = Any()
		}
	case parser.NodeUnaryExpr:
		typ = c.evalUnaryExpr(expr, lexScope)
	case parser.NodeBinaryExpr:
		typ = c.evalBinaryExpr(expr, lexScope)
	case parser.NodeTableExpr:
		typ = c.evalTableExpr(expr, lexScope, expected)
	case parser.NodeFunctionExpr:
		typ = c.evalFunctionExpr(expr, lexScope, doc, selfType)
	case parser.NodeFieldExpr:
		typ = c.evalFieldExpr(expr, lexScope)
	case parser.NodeIndexExpr:
		typ = c.evalIndexExpr(expr, lexScope)
	case parser.NodeCallExpr:
		typ = firstOrNil(c.evalCallExpr(expr, lexScope).types)
	case parser.NodeMethodCallExpr:
		typ = firstOrNil(c.evalMethodCallExpr(expr, lexScope).types)
	case parser.NodePrintShorthandExpr:
		for _, ch := range expr.Children() {
			c.inferExpr(ch, lexScope, nil)
		}
		typ = Any()
	case parser.NodeError:
		for _, ch := range expr.Children() {
			c.inferExpr(ch, lexScope, nil)
		}
		typ = Error()
	default:
		typ = Any()
	}
	if typ == nil {
		typ = Any()
	}
	c.res.ExprTypes[expr] = typ
	return typ
}

func (c *checker) literalExprType(n *parser.Node) *Type {
	if n == nil {
		return Any()
	}
	switch n.Kind {
	case parser.NodeNilExpr:
		return Nil()
	case parser.NodeTrueExpr:
		return LiteralBool(true)
	case parser.NodeFalseExpr:
		return LiteralBool(false)
	case parser.NodeNumberExpr:
		toks := n.Tokens()
		if len(toks) > 0 {
			raw := c.tree.Tokens[toks[0]].Text
			if norm, ok := ParseNumberNormalized(raw); ok {
				return LiteralNumber(raw, norm)
			}
			return Number()
		}
	case parser.NodeStringExpr, parser.NodeLongStringExpr:
		toks := n.Tokens()
		if len(toks) > 0 {
			raw := c.tree.Tokens[toks[0]].Text
			if s, ok := DecodeStringLiteral(raw); ok {
				return LiteralString(raw, s)
			}
			return LiteralString(raw, raw)
		}
	}
	return Any()
}

// --- names ---

func (c *checker) evalNameExpr(expr *parser.Node, lexScope *scopeNode) (*Type, *VarSymbol, bool) {
	idx := FirstTokenIdx(c.tree, expr)
	if idx < 0 {
		return Any(), nil, false
	}
	tok := c.tree.Tokens[idx]
	if tok.Kind != lexer.TokenIdentifier {
		return Any(), nil, false
	}
	return c.evalNameToken(idx, lexScope, true)
}

func (c *checker) evalNameToken(tokIdx int, lexScope *scopeNode, emitUndefined bool) (*Type, *VarSymbol, bool) {
	tok := c.tree.Tokens[tokIdx]
	if tok.Kind != lexer.TokenIdentifier {
		return Any(), nil, false
	}
	if lexScope != nil {
		if sym := lexScope.lookup(tok.Text, tok.Span.Start); sym != nil {
			typ := sym.effectiveType()
			c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, typ))
			if sym.Deprecated {
				c.emitDeprecated(sym.Name, tok.Span, sym.DeprecatedText, c.symRelated(sym, "Declaration"))
			}
			return typ, sym, sym.IsFunction
		}
	}
	if sym := c.lookupGlobal(tok.Text); sym != nil {
		typ := sym.effectiveType()
		c.setTokenInfo(tok.Span.Start, c.tokenInfoForSymbol(sym, typ))
		if sym.Deprecated {
			c.emitDeprecated(sym.Name, tok.Span, sym.DeprecatedText, c.symRelated(sym, "Declaration"))
		}
		return typ, sym, sym.IsFunction
	}
	if gd := c.lookupEnvGlobal(tok.Text); gd != nil {
		typ := gd.Type
		if typ == nil {
			typ = Any()
		}
		info := c.tokenInfoForGlobalDef(gd)
		if cast := c.metaCasts[tok.Text]; cast != nil {
			typ = cast
			if info != nil {
				info.Type = cast
				if cast.Kind == KindFunction && cast.Func != nil && len(cast.Func.Sigs) > 0 {
					info.Signature = cast.Func.Sigs[0]
					info.Signatures = cast.Func.Sigs
				}
			}
		}
		c.setTokenInfo(tok.Span.Start, info)
		if gd.Deprecated {
			var rel []Related
			if gd.OriginURI != "" || gd.Origin.Start != gd.Origin.End {
				rel = []Related{{URI: gd.OriginURI, Span: gd.Origin, Message: "Declaration"}}
			}
			c.emitDeprecated(gd.Name, tok.Span, gd.DeprecatedText, rel)
		}
		return typ, nil, gd.Kind == "function" || gd.Kind == "callback"
	}
	if emitUndefined {
		c.addDiag("undefined-global", "Undefined global '"+tok.Text+"'", tok.Span)
	}
	return Any(), nil, false
}

func (c *checker) resolveNameForChain(tokIdx int, lexScope *scopeNode) (*Type, *VarSymbol) {
	typ, sym, _ := c.evalNameToken(tokIdx, lexScope, false)
	return typ, sym
}

func (c *checker) emitDeprecated(name string, span source.Span, note string, related []Related) {
	msg := "'" + name + "' is deprecated"
	if note != "" {
		msg += ": " + note
	}
	c.addDiag("deprecated", msg, span, related...)
}

// --- literals/tables/functions ---

func expectsLiteral(t *Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		return expectsLiteral(expandType(t, map[*Type]bool{}))
	}
	switch t.Kind {
	case KindLiteral:
		return true
	case KindUnion:
		for _, m := range t.Members {
			if m.Kind == KindNil {
				continue
			}
			if !expectsLiteral(m) {
				return false
			}
		}
		return true
	}
	return false
}

func expectedFieldType(expected *Type, name string) *Type {
	if expected == nil {
		return nil
	}
	exp := expected
	if exp.Kind == KindAlias || exp.Kind == KindEnum || exp.Kind == KindTypeParam {
		exp = expandType(exp, map[*Type]bool{})
	}
	if exp.Kind == KindUnion {
		var ms []*Type
		for _, m := range exp.Members {
			if m.Kind == KindNil {
				continue
			}
			if ft := expectedFieldType(m, name); ft != nil {
				ms = append(ms, ft)
			}
		}
		if len(ms) == 0 {
			return nil
		}
		return Union(ms...)
	}
	if exp.Kind == KindTable || exp.Kind == KindClass {
		if f := directFieldOf(exp, name); f != nil {
			ft := f.Type
			if f.Optional {
				ft = Optional(ft)
			}
			return ft
		}
		if idx := indexerOf(exp); idx != nil {
			return idx.Value
		}
	}
	return nil
}

func expectedArrayElem(expected *Type) *Type {
	if expected == nil {
		return nil
	}
	exp := expected
	if exp.Kind == KindAlias || exp.Kind == KindEnum || exp.Kind == KindTypeParam {
		exp = expandType(exp, map[*Type]bool{})
	}
	if exp.Kind == KindUnion {
		var ms []*Type
		for _, m := range exp.Members {
			if m.Kind == KindNil {
				continue
			}
			if et := expectedArrayElem(m); et != nil {
				ms = append(ms, et)
			}
		}
		if len(ms) == 0 {
			return nil
		}
		return Union(ms...)
	}
	if exp.Kind == KindTable {
		if exp.Shape != nil && exp.Shape.Array {
			return exp.Shape.Elem
		}
		if idx := indexerOf(exp); idx != nil {
			return idx.Value
		}
	}
	return nil
}

func (c *checker) evalTableExpr(expr *parser.Node, lexScope *scopeNode, expected *Type) *Type {
	shape := &Shape{Fields: map[string]*Field{}, Open: true}
	c.ownShape(shape)
	tableType := NewShapeType(shape)
	var arrayTypes []*Type
	onlyArray := true
	dynamic := false
	for _, field := range expr.Children() {
		if field.Kind != parser.NodeTableField {
			continue
		}
		fieldDoc := c.exprDocForNode(field)
		var keyName string
		var keySpan source.Span
		var valueNode *parser.Node
		staticKey := false
		dynamicKey := false
		arrayKey := false
		if len(field.Parts) >= 3 && field.Parts[0].Token >= 0 && field.Parts[1].Token >= 0 {
			t0 := c.tree.Tokens[field.Parts[0].Token]
			t1 := c.tree.Tokens[field.Parts[1].Token]
			if t0.Kind == lexer.TokenIdentifier && t1.Kind == lexer.TokenOperator && t1.Text == "=" {
				keyName = t0.Text
				keySpan = t0.Span
				staticKey = true
				for _, part := range field.Parts[2:] {
					if part.Node != nil {
						valueNode = part.Node
						break
					}
				}
			}
		}
		if !staticKey && len(field.Parts) >= 5 {
			var keyNode *parser.Node
			for _, part := range field.Parts {
				if part.Node != nil {
					if keyNode == nil {
						keyNode = part.Node
					} else {
						valueNode = part.Node
						break
					}
				}
			}
			if keyNode != nil {
				decodedStringKey := false
				if keyNode.Kind == parser.NodeStringExpr || keyNode.Kind == parser.NodeLongStringExpr {
					toks := keyNode.Tokens()
					if len(toks) > 0 {
						if s, ok := DecodeStringLiteral(c.tree.Tokens[toks[0]].Text); ok {
							keyName = s
							staticKey = true
							decodedStringKey = true
							tok := c.tree.Tokens[toks[0]]
							if openLen, closeLen, ok := StringLiteralContentBounds(tok.Text); ok {
								keySpan = source.Span{Start: tok.Span.Start + openLen, End: tok.Span.End - closeLen}
							} else {
								keySpan = tok.Span
							}
						}
					}
				}
				if !decodedStringKey {
					c.inferExpr(keyNode, lexScope, nil)
					onlyArray = false
					if keyNode.Kind == parser.NodeNumberExpr {
						// Numeric constant table keys remain array-like.
						arrayKey = true
					} else {
						dynamic = true
						dynamicKey = true
					}
				}
			}
		}
		if !staticKey && !dynamicKey && !arrayKey && valueNode == nil {
			// Array-style value field.
			arrayKey = true
			for _, part := range field.Parts {
				if part.Node != nil {
					valueNode = part.Node
					break
				}
			}
		}
		if valueNode == nil {
			continue
		}
		var fieldExpected *Type
		if staticKey {
			fieldExpected = expectedFieldType(expected, keyName)
		} else if arrayKey {
			fieldExpected = expectedArrayElem(expected)
		}
		if fieldDoc != nil && fieldDoc.HasType {
			ft, unresolved := resolveTypeExprDiag(fieldDoc.TypeExpr, c.env, c.activeTypeParams())
			c.ownTypeShapes(ft)
			for _, u := range unresolved {
				c.addDiag("malformed-annotation", "Unresolved type name '"+u+"' in @type annotation", fieldDoc.Span)
			}
			fieldExpected = ft
		}
		var selfType *Type
		if staticKey && !isMetamethodFieldName(keyName) {
			selfType = tableFieldSelfType(fieldExpected, tableType, expected)
		}
		valType := c.inferExprDocWithSelf(valueNode, lexScope, fieldExpected, fieldDoc, selfType)
		fieldMismatch := fieldExpected != nil && !fieldExpected.ContainsAnyLike() && DefiniteMismatch(valType, fieldExpected)
		if fieldMismatch {
			label := "field"
			if keyName != "" {
				label = "field '" + keyName + "'"
			} else {
				label = "array element"
			}
			c.addDiag("assign-type-mismatch",
				"Cannot assign "+valType.String()+" to "+label+" of type "+fieldExpected.String(),
				valueNode.Span, c.diagRelatedForDoc(fieldDoc, "Type annotation")...)
		}
		stored := valType
		if fieldMismatch {
			// Bind the reported mismatch to internal error so enclosing array
			// or table assignment checks do not emit a duplicate cascade.
			stored = Error()
		} else if fieldDoc != nil && fieldDoc.HasType {
			// Explicit annotation keeps its declared type (including literals).
			if fieldDoc.TypeExpr != nil && !fieldExpected.ContainsAnyLike() {
				stored = fieldExpected
			}
		} else if fieldExpected != nil && expectsLiteral(fieldExpected) {
			// Keep literals when the expected type is a literal union/enum.
		} else {
			stored = Widen(stored)
		}
		if staticKey {
			onlyArray = false
			optional := fieldDoc != nil && fieldDoc.HasType && fieldDoc.Deprecated
			_ = optional
			f := &Field{Name: keyName, Type: stored, Origin: keySpan, Doc: docSummary(fieldDoc)}
			if fieldDoc != nil && fieldDoc.Deprecated {
				f.Deprecated = true
				f.DeprecatedText = fieldDoc.DeprecatedText
			}
			if existing := shape.Fields[keyName]; existing != nil {
				existing.Type = Union(existing.Type, stored)
			} else {
				shape.Fields[keyName] = f
				shape.FieldOrder = append(shape.FieldOrder, keyName)
			}
			if keySpan.Start != keySpan.End {
				c.setTokenInfo(keySpan.Start, &TokenInfo{Type: stored, Kind: "field", Name: keyName, Env: c.env})
			}
		} else if arrayKey {
			arrayTypes = append(arrayTypes, stored)
		}
	}
	if dynamic {
		shape.Open = true
		shape.Indexer = &Indexer{Key: Any(), Value: Any()}
		shape.Array = false
	}
	if len(arrayTypes) > 0 && !dynamic {
		elem := Union(arrayTypes...)
		if onlyArray && len(shape.Fields) == 0 {
			shape.Array = true
			shape.Elem = elem
		} else {
			shape.Indexer = &Indexer{Key: Number(), Value: elem}
		}
	}
	return tableType
}

func isMetamethodFieldName(name string) bool {
	return strings.HasPrefix(name, "__")
}

func hasExplicitSelfAnnotation(doc *DocInfo, name string) bool {
	if doc == nil {
		return false
	}
	for _, ps := range doc.Params {
		if ps.Ann.Name == name && !ps.Ann.Vararg {
			return true
		}
	}
	return false
}

func applyInferredSelfType(sig *Signature, selfType *Type, doc *DocInfo) {
	if sig == nil || selfType == nil || selfType.IsAnyLike() || selfType.Dynamic {
		return
	}
	if len(sig.Params) == 0 {
		return
	}
	p := &sig.Params[0]
	if p.ImplicitSelf || p.Vararg || p.Name != "self" {
		return
	}
	if hasExplicitSelfAnnotation(doc, "self") {
		return
	}
	p.Type = selfType
}

// concreteSelfType returns t when it can serve as a table/class method
// receiver type (preserving alias/class names for display).
func concreteSelfType(t *Type) *Type {
	if t == nil || t.IsAnyLike() || t.Dynamic {
		return nil
	}
	exp := expandForOp(t)
	if exp == nil || exp.IsAnyLike() || exp.Dynamic {
		return nil
	}
	switch exp.Kind {
	case KindClass:
		return t
	case KindTable:
		if exp.Shape != nil {
			return t
		}
	}
	return nil
}

func functionSelfParamType(t *Type) *Type {
	if t == nil {
		return nil
	}
	exp := expandForOp(t)
	if exp == nil || exp.IsAnyLike() || exp.Dynamic {
		return nil
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if m.Kind == KindNil {
				continue
			}
			if p := functionSelfParamType(m); p != nil {
				return p
			}
		}
		return nil
	}
	if exp.Kind != KindFunction || exp.Func == nil || len(exp.Func.Sigs) == 0 {
		return nil
	}
	sig := exp.Func.Sigs[0]
	if len(sig.Params) == 0 {
		return nil
	}
	p := sig.Params[0]
	if !p.ImplicitSelf && p.Name != "self" {
		return nil
	}
	if p.Type == nil || p.Type.IsAnyLike() || p.Type.Dynamic {
		return nil
	}
	if p.Type.Kind == KindTable && p.Type.Shape == nil {
		return nil
	}
	return p.Type
}

func tableFieldSelfType(fieldExpected, tableType, tableExpected *Type) *Type {
	if t := functionSelfParamType(fieldExpected); t != nil {
		return t
	}
	if t := concreteSelfType(tableExpected); t != nil {
		return t
	}
	return tableType
}

func (c *checker) evalFunctionExpr(expr *parser.Node, lexScope *scopeNode, doc *DocInfo, selfType *Type) *Type {
	if doc == nil {
		doc = c.exprDocForNode(expr)
	}
	var paramsNode, body *parser.Node
	for _, ch := range expr.Children() {
		switch ch.Kind {
		case parser.NodeFunctionParams:
			paramsNode = ch
		case parser.NodeBlock:
			if body == nil {
				body = ch
			}
		}
	}
	sig := BuildSignature(doc, fnParamsFromNode(c.tree, paramsNode), c.env, expr.Span, "", func(code, msg string, span source.Span) {
		c.addDiag(code, msg, span)
	})
	c.ownSignatureTypes(sig)
	applyInferredSelfType(sig, selfType, doc)
	if doc != nil && doc.Deprecated {
		sig.Deprecated = true
		sig.DeprecatedText = doc.DeprecatedText
	}
	sigs := sigWithOverloads(sig)
	fnType := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: sigs}}
	sym := &VarSymbol{
		Name: "function", Type: fnType, IsFunction: true, Kind: "function",
		NameSpan: expr.Span, FullSpan: expr.Span, Doc: doc, Signature: sig, Signatures: sigs,
		Deprecated: sig.Deprecated, DeprecatedText: sig.DeprecatedText, Inferred: true,
	}
	c.walkFunctionBody(body, lexScope, sym, sig, doc, paramsNode)
	return fnType
}

// --- fields/indexing ---

func (c *checker) evalFieldExpr(expr *parser.Node, lexScope *scopeNode) *Type {
	ch := expr.Children()
	if len(ch) == 0 {
		return Any()
	}
	baseNode := ch[0]
	baseType := c.inferExpr(baseNode, lexScope, nil)
	var dotPos = -1
	var fieldTokIdx = -1
	for _, part := range expr.Parts {
		if part.Node != nil || part.Token < 0 {
			continue
		}
		tok := c.tree.Tokens[part.Token]
		if tok.Kind == lexer.TokenOperator && tok.Text == "." && dotPos < 0 {
			dotPos = tok.Span.Start
		}
		if tok.Kind == lexer.TokenIdentifier {
			fieldTokIdx = part.Token
		}
	}
	if dotPos >= 0 {
		c.res.ReceiverTypes[dotPos] = baseType
	}
	if fieldTokIdx < 0 {
		return Any()
	}
	tok := c.tree.Tokens[fieldTokIdx]
	mem, st := LookupMember(baseType, tok.Text)
	switch st {
	case LookupFound:
		minfo := memberTokenInfo(mem, c.env)
		minfo.TypedReceiver = isTypedReceiverType(baseType)
		c.setTokenInfo(tok.Span.Start, minfo)
		if mem.Deprecated {
			var rel []Related
			if mem.OriginURI != "" || mem.Origin.Start != mem.Origin.End {
				rel = []Related{{URI: mem.OriginURI, Span: mem.Origin, Message: "Field declaration"}}
			}
			c.emitDeprecated(mem.Name, tok.Span, mem.DeprecatedText, rel)
		}
		return mem.Type
	case LookupUnknown:
		typ := mem.Type
		if typ == nil {
			typ = Any()
		}
		return typ
	case LookupMissing:
		c.reportUnknownField(baseType, tok.Text, tok.Span)
		c.setTokenInfo(tok.Span.Start, &TokenInfo{Type: Any(), Kind: "field", Name: tok.Text, Env: c.env})
		return Any()
	case LookupNotIndexable:
		c.addDiag("not-indexable", "Cannot index value of type "+baseType.String(), tok.Span)
		return Error()
	}
	return Any()
}

func (c *checker) reportUnknownField(baseType *Type, name string, span source.Span) {
	if c.suppressUnknownFieldRead {
		return
	}
	kind := "table"
	owner := baseType.String()
	if baseType != nil {
		if baseType.Kind == KindClass {
			kind = "class"
			if baseType.Class != nil {
				owner = baseType.Class.Name
			}
		} else if baseType.Kind == KindTable {
			kind = "table"
		}
	}
	c.addDiag("unknown-field", fmt.Sprintf("Field '%s' does not exist on %s '%s'", name, kind, owner), span)
}

func (c *checker) evalIndexExpr(expr *parser.Node, lexScope *scopeNode) *Type {
	ch := expr.Children()
	if len(ch) < 2 {
		return Any()
	}
	baseType := c.inferExpr(ch[0], lexScope, nil)
	keyType := c.inferExpr(ch[1], lexScope, nil)
	if ch[1].Kind == parser.NodeStringExpr || ch[1].Kind == parser.NodeLongStringExpr {
		toks := ch[1].Tokens()
		if len(toks) > 0 {
			if name, ok := DecodeStringLiteral(c.tree.Tokens[toks[0]].Text); ok {
				mem, st, vt := LookupIndex(baseType, keyType, name, true)
				switch st {
				case LookupFound:
					if mem.Name != "" {
						c.setTokenInfo(ch[1].Span.Start, memberTokenInfo(mem, c.env))
					}
					return vt
				case LookupUnknown:
					return vt
				case LookupMissing:
					c.reportUnknownField(baseType, name, ch[1].Span)
					return Any()
				case LookupNotIndexable:
					c.addDiag("not-indexable", "Cannot index value of type "+baseType.String(), expr.Span)
					return Error()
				}
			}
		}
	}
	_, st, vt := LookupIndex(baseType, keyType, "", false)
	switch st {
	case LookupFound, LookupUnknown:
		if vt != nil {
			return vt
		}
		return Any()
	case LookupMissing:
		// Dynamic index on a closed type stays silent and yields any.
		return Any()
	case LookupNotIndexable:
		c.addDiag("not-indexable", "Cannot index value of type "+baseType.String(), expr.Span)
		return Error()
	}
	return Any()
}

// --- operators ---

func (c *checker) evalUnaryExpr(expr *parser.Node, lexScope *scopeNode) *Type {
	var op string
	var operand *parser.Node
	for _, part := range expr.Parts {
		if part.Node != nil {
			operand = part.Node
		} else if part.Token >= 0 {
			op = c.tree.Tokens[part.Token].Text
		}
	}
	ot := c.inferExpr(operand, lexScope, nil)
	switch op {
	case "not":
		return Boolean()
	case "-", "~":
		if isPermissiveOpOperand(ot) {
			return Number()
		}
		if op == "-" && ot != nil && ot.Kind == KindLiteral && ot.LitKind == LitNumber {
			raw := "-" + ot.LitRaw
			if norm, ok := ParseNumberNormalized(raw); ok {
				return LiteralNumber(raw, norm)
			}
		}
		if c.isOperatorMetamethodApplicable(ot, map[string]string{"-": "__unm"}[op], op, expr.Span) {
			return c.metamethodReturn(ot, map[string]string{"-": "__unm"}[op])
		}
		if op == "~" && isNonNumberConcrete(ot) {
			c.addDiag("operator-type-mismatch", "Operator '~' requires a number operand, got "+ot.String(), expr.Span)
			return Error()
		}
		if op == "-" && isNonNumberConcrete(ot) && !isTableLike(ot) {
			c.addDiag("operator-type-mismatch", "Operator '-' requires a number operand, got "+ot.String(), expr.Span)
			return Error()
		}
		if op == "-" && isTableLike(ot) {
			if isMetatableUnknown(ot) {
				return Any()
			}
			if !c.hasMetaField(ot, "__unm") {
				c.addDiag("operator-type-mismatch", "Operator '-' cannot be applied to "+ot.String(), expr.Span)
				return Error()
			}
		}
		return Number()
	case "#":
		if isPermissiveOpOperand(ot) {
			return Number()
		}
		if isNonLengthOperand(ot) {
			if isTableLike(ot) {
				if isMetatableUnknown(ot) {
					return Any()
				}
				if mem, st := c.metaField(ot, "__len"); st == LookupFound {
					if isCallableMetamethodType(mem.Type) {
						return firstSigReturn(mem.Type)
					}
					c.addDiag("operator-type-mismatch", "Operator '#' cannot be applied to "+ot.String(), expr.Span)
					return Error()
				}
				return Number()
			}
			c.addDiag("operator-type-mismatch", "Operator '#' cannot be applied to "+ot.String(), expr.Span)
			return Error()
		}
		if isTableLike(ot) {
			if isMetatableUnknown(ot) {
				return Any()
			}
			if mem, st := c.metaField(ot, "__len"); st == LookupFound {
				if isCallableMetamethodType(mem.Type) {
					return firstSigReturn(mem.Type)
				}
				c.addDiag("operator-type-mismatch", "Operator '#' cannot be applied to "+ot.String(), expr.Span)
				return Error()
			} else if st == LookupUnknown {
				return Any()
			}
		}
		return Number()
	case "@", "%", "$":
		if isPermissiveOpOperand(ot) {
			return Number()
		}
		if isNonNumberConcrete(ot) {
			c.addDiag("operator-type-mismatch", "Operator '"+op+"' requires a number operand, got "+ot.String(), expr.Span)
			return Error()
		}
		return Number()
	}
	return Any()
}

func (c *checker) evalBinaryExpr(expr *parser.Node, lexScope *scopeNode) *Type {
	ch := expr.Children()
	if len(ch) < 2 {
		return Any()
	}
	var op string
	for _, part := range expr.Parts {
		if part.Node != nil || part.Token < 0 {
			continue
		}
		tok := c.tree.Tokens[part.Token]
		if tok.Kind == lexer.TokenOperator || tok.Kind == lexer.TokenKeyword {
			op = tok.Text
		}
	}
	lt := c.inferExpr(ch[0], lexScope, nil)
	rt := c.inferExpr(ch[1], lexScope, nil)
	return c.binaryOpType(op, lt, rt, expr.Span)
}

func (c *checker) binaryOpType(op string, lt, rt *Type, span source.Span) *Type {
	permissive := isPermissiveOpOperand(lt) || isPermissiveOpOperand(rt)
	switch op {
	case "and":
		if lt.ContainsAnyLike() || rt.ContainsAnyLike() {
			return Any()
		}
		if definitelyFalsy(lt) {
			return lt
		}
		if definitelyTruthy(lt) {
			return rt
		}
		return Union(FalsyPart(lt), rt)
	case "or":
		if lt.ContainsAnyLike() || rt.ContainsAnyLike() {
			return Any()
		}
		if definitelyTruthy(lt) {
			return lt
		}
		if definitelyFalsy(lt) {
			return rt
		}
		return Union(TruthyPart(lt), rt)
	case "==", "~=", "!=":
		return Boolean()
	case "<", "<=", ">", ">=":
		if lt.ContainsAnyLike() || rt.ContainsAnyLike() {
			return Boolean()
		}
		if isTableLike(lt) || isTableLike(rt) {
			metaName := "__lt"
			if op == "<=" || op == ">=" {
				metaName = "__le"
			}
			if c.isOperatorMetamethodApplicable(lt, metaName, op, span) ||
				c.isOperatorMetamethodApplicable(rt, metaName, op, span) {
				return Boolean()
			}
			for _, t := range []*Type{lt, rt} {
				if isTableLike(t) && isMetatableUnknown(t) {
					return Boolean()
				}
			}
			c.addDiag("operator-type-mismatch",
				fmt.Sprintf("Operator '%s' cannot be applied to %s and %s", op, lt.String(), rt.String()), span)
			return Error()
		}
		if isNumberOnly(lt) && isNumberOnly(rt) {
			return Boolean()
		}
		if isStringOnly(lt) && isStringOnly(rt) {
			return Boolean()
		}
		c.addDiag("operator-type-mismatch",
			fmt.Sprintf("Operator '%s' cannot compare %s and %s", op, lt.String(), rt.String()), span)
		return Error()
	case "..":
		meta := "__concat"
		if c.isOperatorMetamethodApplicable(lt, meta, op, span) || c.isOperatorMetamethodApplicable(rt, meta, op, span) {
			for _, t := range []*Type{lt, rt} {
				if isTableLike(t) {
					if isMetatableUnknown(t) {
						return Any()
					}
					if c.hasMetaField(t, meta) {
						return c.metamethodReturn(t, meta)
					}
				}
			}
			return String()
		}
		if permissive {
			return String()
		}
		if isTableLike(lt) || isTableLike(rt) {
			for _, t := range []*Type{lt, rt} {
				if !isTableLike(t) {
					continue
				}
				if isMetatableUnknown(t) {
					return Any()
				}
				if c.hasMetaField(t, meta) {
					return c.metamethodReturn(t, meta)
				}
			}
			c.addDiag("operator-type-mismatch",
				fmt.Sprintf("Operator '..' cannot be applied to %s and %s", lt.String(), rt.String()), span)
			return Error()
		}
		if !isStringOrNumber(lt) || !isStringOrNumber(rt) {
			c.addDiag("operator-type-mismatch",
				fmt.Sprintf("Operator '..' requires string or number operands, got %s and %s", lt.String(), rt.String()), span)
			return Error()
		}
		return String()
	case "+", "-", "*", "/", "%", "^", "\\":
		metaNames := map[string]string{"+": "__add", "-": "__sub", "*": "__mul", "/": "__div", "%": "__mod", "^": "__pow"}
		meta := metaNames[op]
		if meta != "" && (c.isOperatorMetamethodApplicable(lt, meta, op, span) || c.isOperatorMetamethodApplicable(rt, meta, op, span)) {
			for _, t := range []*Type{lt, rt} {
				if isTableLike(t) {
					if isMetatableUnknown(t) {
						return Any()
					}
					if c.hasMetaField(t, meta) {
						return c.metamethodReturn(t, meta)
					}
				}
			}
			return Number()
		}
		if permissive {
			return Number()
		}
		if isNonNumberConcrete(lt) || isNonNumberConcrete(rt) {
			if isTableLike(lt) || isTableLike(rt) {
				c.addDiag("operator-type-mismatch",
					fmt.Sprintf("Operator '%s' cannot be applied to %s and %s", op, lt.String(), rt.String()), span)
				return Error()
			}
			c.addDiag("operator-type-mismatch",
				fmt.Sprintf("Operator '%s' requires number operands, got %s and %s", op, lt.String(), rt.String()), span)
			return Error()
		}
		return Number()
	case "&", "|", "^^", "~", "<<", ">>", ">>>", "<<>", ">><":
		metaNames := map[string]string{
			"&": "__and", "|": "__or", "^^": "__xor", "~": "__xor",
			"<<": "__shl", ">>": "__shr", ">>>": "__lshr", "<<>": "__rotl", ">><": "__rotr",
		}
		meta := metaNames[op]
		if c.isOperatorMetamethodApplicable(lt, meta, op, span) || c.isOperatorMetamethodApplicable(rt, meta, op, span) {
			for _, t := range []*Type{lt, rt} {
				if isTableLike(t) {
					if isMetatableUnknown(t) {
						return Any()
					}
					if c.hasMetaField(t, meta) {
						return c.metamethodReturn(t, meta)
					}
				}
			}
			return Number()
		}
		if permissive {
			return Number()
		}
		if isNonNumberConcrete(lt) || isNonNumberConcrete(rt) {
			if isTableLike(lt) || isTableLike(rt) {
				c.addDiag("operator-type-mismatch",
					fmt.Sprintf("Operator '%s' cannot be applied to %s and %s", op, lt.String(), rt.String()), span)
				return Error()
			}
			c.addDiag("operator-type-mismatch",
				fmt.Sprintf("Operator '%s' requires number operands, got %s and %s", op, lt.String(), rt.String()), span)
			return Error()
		}
		return Number()
	}
	return Any()
}

func isNonNumberConcrete(t *Type) bool {
	if t == nil {
		return false
	}
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return false
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if isNonNumberConcrete(m) {
				return true
			}
		}
		return false
	}
	if exp.Kind == KindLiteral && exp.LitKind == LitNumber {
		return false
	}
	return exp.Kind != KindNumber
}

func isPermissiveOpOperand(t *Type) bool {
	exp := expandForOp(t)
	if exp.ContainsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if isPermissiveOpOperand(m) {
				return true
			}
		}
	}
	return false
}

func expandForOp(t *Type) *Type {
	if t == nil {
		return Any()
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		return expandType(t, map[*Type]bool{})
	}
	return t
}

func isTableLike(t *Type) bool {
	if t == nil {
		return false
	}
	exp := expandForOp(t)
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if isTableLike(m) {
				return true
			}
		}
		return false
	}
	return exp.Kind == KindTable || exp.Kind == KindClass
}

func isMetatableUnknown(t *Type) bool {
	exp := expandForOp(t)
	if exp.Dynamic {
		return true
	}
	if exp.Meta == nil {
		return false
	}
	return exp.Meta.IsAnyLike() || exp.Meta.Dynamic
}

func expandedFunctionMember(t *Type) *FunctionType {
	exp := expandForOp(t)
	if exp != nil && exp.Kind == KindFunction {
		return exp.Func
	}
	return nil
}

func isFunctionMemberType(t *Type) bool {
	ft := expandedFunctionMember(t)
	return ft != nil && len(ft.Sigs) > 0
}

func (c *checker) metaField(t *Type, name string) (Member, LookupStatus) {
	exp := expandForOp(t)
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if mem, st := c.metaField(m, name); st == LookupFound {
				return mem, st
			}
		}
		return Member{}, LookupMissing
	}
	if exp.Meta == nil {
		return Member{}, LookupMissing
	}
	if exp.Meta.IsAnyLike() || exp.Meta.Dynamic {
		return Member{Type: Any()}, LookupUnknown
	}
	return LookupMember(exp.Meta, name)
}

// isCallableMetamethodType reports whether a metamethod field can be called.
// Concrete non-callable values (for example __add = 5) must not suppress
// operator diagnostics; any/unknown stay permissive to avoid false positives.
func isCallableMetamethodType(t *Type) bool {
	if t == nil {
		return false
	}
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if isCallableMetamethodType(m) {
				return true
			}
		}
		return false
	}
	return exp.Kind == KindFunction
}

func (c *checker) hasMetaField(t *Type, name string) bool {
	mem, st := c.metaField(t, name)
	return st == LookupFound && isCallableMetamethodType(mem.Type)
}

func (c *checker) isOperatorMetamethodApplicable(t *Type, metaName, op string, span source.Span) bool {
	if metaName == "" || !isTableLike(t) {
		return false
	}
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		tableArms := 0
		for _, m := range exp.Members {
			if !isTableLike(m) {
				continue
			}
			tableArms++
			if !c.isOperatorMetamethodApplicable(m, metaName, op, span) {
				return false
			}
		}
		return tableArms > 0
	}
	if exp.Meta == nil {
		return false
	}
	if exp.Meta.IsAnyLike() || exp.Meta.Dynamic {
		return true
	}
	return c.hasMetaField(exp, metaName)
}

func (c *checker) metamethodReturn(t *Type, metaName string) *Type {
	exp := expandForOp(t)
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if r := c.metamethodReturn(m, metaName); r != nil {
				return r
			}
		}
		return Any()
	}
	if exp.Meta == nil || exp.Meta.IsAnyLike() || exp.Meta.Dynamic {
		return Any()
	}
	mem, st := c.metaField(exp, metaName)
	if st == LookupFound && isCallableMetamethodType(mem.Type) {
		return firstSigReturn(mem.Type)
	}
	return Any()
}

func firstSigReturn(ft *Type) *Type {
	if f := expandedFunctionMember(ft); f != nil && len(f.Sigs) > 0 {
		sig := f.Sigs[0]
		if len(sig.Returns) > 0 {
			return sig.Returns[0]
		}
		return Nil()
	}
	return Any()
}

func isNonLengthOperand(t *Type) bool {
	if t == nil {
		return false
	}
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return false
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if isNonLengthOperand(m) {
				return true
			}
		}
		return false
	}
	switch exp.Kind {
	case KindString, KindTable, KindClass:
		return false
	case KindLiteral:
		return exp.LitKind != LitString
	default:
		return true
	}
}

func isNumberOnly(t *Type) bool {
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if !isNumberOnly(m) {
				return false
			}
		}
		return true
	}
	if exp.Kind == KindLiteral {
		return exp.LitKind == LitNumber
	}
	return exp.Kind == KindNumber
}

func isStringOnly(t *Type) bool {
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if !isStringOnly(m) {
				return false
			}
		}
		return true
	}
	if exp.Kind == KindLiteral {
		return exp.LitKind == LitString
	}
	return exp.Kind == KindString
}

func isStringOrNumber(t *Type) bool {
	exp := expandForOp(t)
	if exp.IsAnyLike() || exp.Dynamic {
		return true
	}
	if exp.Kind == KindUnion {
		for _, m := range exp.Members {
			if !isStringOrNumber(m) {
				return false
			}
		}
		return true
	}
	if exp.Kind == KindLiteral {
		return exp.LitKind == LitString || exp.LitKind == LitNumber
	}
	return exp.Kind == KindString || exp.Kind == KindNumber
}

// --- calls ---

type callOutcome struct {
	types       []*Type
	slots       []valueSlot
	unknownTail bool
	sig         *Signature
}

func (c *checker) evalCallExpr(expr *parser.Node, lexScope *scopeNode) callOutcome {
	ch := expr.Children()
	if len(ch) == 0 {
		return callOutcome{types: []*Type{Any()}}
	}
	base := ch[0]
	calleeType := c.inferExpr(base, lexScope, nil)
	argExpressions := ch[1:]
	argSlots := c.evalArgs(argExpressions, lexScope, c.expectedArgTypes(calleeType, 0, len(argExpressions)))
	builtinName := ""
	if base.Kind == parser.NodeNameExpr {
		idx := FirstTokenIdx(c.tree, base)
		if idx >= 0 {
			if info := c.res.TokenInfos[c.tree.Tokens[idx].Span.Start]; info != nil && info.Builtin {
				builtinName = info.CatalogEntry
			}
		}
	}
	callName := builtinName
	if callName == "" {
		callName = calleeExprName(c.tree, base)
	}
	out := c.resolveAndCheckCall(calleeType, argSlots, false, base.Span, callName, lexScope)
	if openStart := openParenTokenStart(c.tree, expr, base); openStart >= 0 && out.sig != nil {
		c.res.CallResolutions[openStart] = out.sig
	}
	if builtinName == "setmetatable" {
		out = c.applySetmetatable(base, argSlots, out, lexScope)
	} else if builtinName == "rawset" {
		out = c.applyRawset(base, argSlots, out, lexScope)
	} else if builtinName == "getmetatable" {
		out = c.applyGetmetatable(argSlots, out)
	}
	slots := make([]valueSlot, len(out.types))
	for i, t := range out.types {
		slots[i] = valueSlot{typ: t, node: expr, span: expr.Span}
	}
	if out.unknownTail && len(slots) > 0 {
		slots[len(slots)-1].unknownTail = true
	}
	out.slots = slots
	return out
}

func (c *checker) evalMethodCallExpr(expr *parser.Node, lexScope *scopeNode) callOutcome {
	ch := expr.Children()
	if len(ch) == 0 {
		return callOutcome{types: []*Type{Any()}}
	}
	baseNode := ch[0]
	baseType := c.inferExpr(baseNode, lexScope, nil)
	var colonPos = -1
	var methodTokIdx = -1
	seenColon := false
	for _, part := range expr.Parts {
		if part.Node != nil || part.Token < 0 {
			continue
		}
		tok := c.tree.Tokens[part.Token]
		if tok.Kind == lexer.TokenOperator && tok.Text == ":" && !seenColon {
			seenColon = true
			colonPos = tok.Span.Start
			continue
		}
		if seenColon && tok.Kind == lexer.TokenIdentifier {
			methodTokIdx = part.Token
			break
		}
	}
	if colonPos >= 0 {
		c.res.ReceiverTypes[colonPos] = baseType
	}
	argExpressions := ch[1:]
	if methodTokIdx < 0 {
		argSlots := c.evalArgs(argExpressions, lexScope, nil)
		return callOutcome{types: []*Type{Any()}, slots: argSlots}
	}
	mtok := c.tree.Tokens[methodTokIdx]
	mem, st := LookupMember(baseType, mtok.Text)
	var calleeType *Type
	switch st {
	case LookupFound:
		calleeType = mem.Type
		info := memberTokenInfo(mem, c.env)
		info.Kind = "method"
		if mem.Method {
			info.Kind = "method"
		}
		c.setTokenInfo(mtok.Span.Start, info)
		if mem.Deprecated {
			var rel []Related
			if mem.OriginURI != "" || mem.Origin.Start != mem.Origin.End {
				rel = []Related{{URI: mem.OriginURI, Span: mem.Origin, Message: "Method declaration"}}
			}
			c.emitDeprecated(mem.Name, mtok.Span, mem.DeprecatedText, rel)
		}
	case LookupUnknown:
		calleeType = mem.Type
		if calleeType == nil {
			calleeType = Any()
		}
		c.setTokenInfo(mtok.Span.Start, &TokenInfo{Type: calleeType, Kind: "method", Name: mtok.Text, Env: c.env})
	case LookupMissing:
		c.reportUnknownField(baseType, mtok.Text, mtok.Span)
		calleeType = Error()
		c.setTokenInfo(mtok.Span.Start, &TokenInfo{Type: Any(), Kind: "method", Name: mtok.Text, Env: c.env})
	case LookupNotIndexable:
		c.addDiag("not-indexable", "Cannot index value of type "+baseType.String(), mtok.Span)
		calleeType = Error()
	}
	argSlots := c.evalArgs(argExpressions, lexScope, c.expectedArgTypes(calleeType, 1, len(argExpressions)))
	receiverSlot := valueSlot{typ: baseType, node: baseNode, span: mtok.Span, isReceiver: true}
	allArgs := append([]valueSlot{receiverSlot}, argSlots...)
	out := c.resolveAndCheckCall(calleeType, allArgs, true, mtok.Span, mtok.Text, lexScope)
	if out.sig != nil {
		if openStart := openParenAfterToken(c.tree, expr, methodTokIdx); openStart >= 0 {
			c.res.CallResolutions[openStart] = out.sig
		}
	}
	var resultSlots []valueSlot
	if len(out.slots) > 0 {
		resultSlots = out.slots
	} else {
		for _, t := range out.types {
			resultSlots = append(resultSlots, valueSlot{typ: t, node: expr, span: expr.Span})
		}
	}
	if out.unknownTail && len(resultSlots) > 0 {
		resultSlots[len(resultSlots)-1].unknownTail = true
	}
	out.slots = resultSlots
	return out
}

func (c *checker) evalArgs(nodes []*parser.Node, lexScope *scopeNode, expected []*Type) []valueSlot {
	var out []valueSlot
	for i, n := range nodes {
		if i == len(nodes)-1 && n != nil &&
			(n.Kind == parser.NodeCallExpr || n.Kind == parser.NodeMethodCallExpr || n.Kind == parser.NodeVarargExpr) {
			slots, tail := c.evalMultiValues(n, lexScope)
			if tail && len(slots) > 0 {
				slots[len(slots)-1].unknownTail = true
			}
			out = append(out, slots...)
			continue
		}
		var exp *Type
		if i < len(expected) {
			exp = expected[i]
		}
		typ := c.inferExpr(n, lexScope, exp)
		out = append(out, valueSlot{typ: typ, node: n, span: nodeSpan(n)})
	}
	return out
}

func (c *checker) expectedArgTypes(calleeType *Type, baseOffset, count int) []*Type {
	if count == 0 || calleeType == nil {
		return nil
	}
	t := expandForOp(calleeType)
	if t.IsAnyLike() || t.Dynamic || t.Kind == KindUnion {
		return nil
	}
	sigs := []*Signature(nil)
	offset := baseOffset
	switch t.Kind {
	case KindFunction:
		if t.Func != nil {
			sigs = t.Func.Sigs
		}
	case KindTable, KindClass:
		if t.Meta != nil && !t.Meta.IsAnyLike() && !t.Meta.Dynamic {
			if mem, st := LookupMember(t.Meta, "__call"); st == LookupFound && isCallableMetamethodType(mem.Type) {
				if ft := expandedFunctionMember(mem.Type); ft != nil {
					sigs = ft.Sigs
				}
				offset++
			}
		}
	}
	if len(sigs) == 0 {
		return nil
	}
	out := make([]*Type, count)
	for i := 0; i < count; i++ {
		var ts []*Type
		for _, sig := range sigs {
			if pt, ok := paramTypeAt(sig, i+offset); ok && pt != nil && !pt.IsAnyLike() {
				ts = append(ts, pt)
			}
		}
		if len(ts) > 0 {
			out[i] = Union(ts...)
		}
	}
	return out
}

func (c *checker) resolveAndCheckCall(calleeType *Type, args []valueSlot, colon bool, calleeSpan source.Span, builtinName string, lexScope *scopeNode) callOutcome {
	calleeType = expandForOp(calleeType)
	if calleeType == nil || calleeType.IsAnyLike() {
		if calleeType != nil && calleeType.Kind == KindError {
			return callOutcome{types: []*Type{Error()}}
		}
		return callOutcome{types: []*Type{Any()}}
	}
	if calleeType.Dynamic {
		return callOutcome{types: []*Type{Any()}}
	}
	if calleeType.Kind == KindUnion {
		return c.resolveUnionCall(calleeType, args, colon, calleeSpan, builtinName, lexScope)
	}
	if calleeType.Kind == KindFunction && calleeType.Func == nil {
		return callOutcome{types: []*Type{Any()}}
	}
	var sigs []*Signature
	if calleeType.Kind == KindFunction && calleeType.Func != nil {
		sigs = calleeType.Func.Sigs
	} else if isTableLike(calleeType) && calleeType.Meta != nil {
		if calleeType.Meta.IsAnyLike() || calleeType.Meta.Dynamic {
			return callOutcome{types: []*Type{Any()}}
		}
		mem, st := LookupMember(calleeType.Meta, "__call")
		if st == LookupFound && isCallableMetamethodType(mem.Type) {
			if ft := expandedFunctionMember(mem.Type); ft != nil {
				sigs = ft.Sigs
			}
			// __call receives the table as its first argument.
			args = append([]valueSlot{{typ: calleeType, node: nil, span: calleeSpan, isReceiver: true}}, args...)
			colon = true
		} else {
			c.addDiag("not-callable", "Cannot call value of type "+calleeType.String(), calleeSpan)
			return callOutcome{types: []*Type{Error()}}
		}
	} else {
		c.addDiag("not-callable", "Cannot call value of type "+calleeType.String(), calleeSpan)
		return callOutcome{types: []*Type{Error()}}
	}
	if len(sigs) == 0 {
		return callOutcome{types: []*Type{Any()}}
	}
	// Instantiate generic signatures and find the first applicable overload.
	instSigs := make([]*Signature, len(sigs))
	violationsBySig := make([][]genericViolation, len(sigs))
	for i, sig := range sigs {
		inst, viol := instantiateSignature(sig, args)
		instSigs[i] = inst
		violationsBySig[i] = viol
	}
	chosen := -1
	for i := range instSigs {
		if len(violationsBySig[i]) > 0 {
			continue
		}
		if signatureApplicable(instSigs[i], args) {
			chosen = i
			break
		}
	}
	if chosen >= 0 {
		sig := instSigs[chosen]
		orig := sigs[chosen]
		types := append([]*Type(nil), sig.Returns...)
		if len(types) == 0 && orig.ReturnsPending {
			// Return inference is not finalized yet (prepass): treat the
			// pending result as one unknown value, but a known zero-result
			// function remains an empty tuple.
			types = []*Type{Any()}
		}
		return callOutcome{types: types, unknownTail: orig.VarargReturns, sig: orig}
	}
	// Choose best candidate for diagnostics.
	best := 0
	bestMismatch := int(^uint(0) >> 1)
	bestArity := int(^uint(0) >> 1)
	for i, sig := range instSigs {
		mm, ae := signatureScore(sig, args)
		mm += len(violationsBySig[i])
		if mm < bestMismatch || (mm == bestMismatch && ae < bestArity) {
			best = i
			bestMismatch = mm
			bestArity = ae
		}
	}
	sig := instSigs[best]
	origSig := sigs[best]
	violations := violationsBySig[best]
	name := callableDisplayName(calleeType, builtinName)
	for _, v := range violations {
		argSpan := calleeSpan
		if v.argIdx >= 0 && v.argIdx < len(args) && (args[v.argIdx].span.Start != 0 || args[v.argIdx].span.End != 0) {
			argSpan = args[v.argIdx].span
		}
		pos := v.argIdx + 1
		if colon && v.argIdx > 0 {
			pos = v.argIdx
		}
		msg := fmt.Sprintf("Argument %d to '%s': expected %s, got %s", pos, name, v.constraint.String(), v.bound.String())
		c.addDiag("param-type-mismatch", msg, argSpan)
	}
	for i, arg := range args {
		ptype, exists := paramTypeAt(sig, i)
		if !exists {
			continue
		}
		if arg.typ == nil || arg.typ.IsAnyLike() || ptype == nil || ptype.IsAnyLike() {
			continue
		}
		if !DefiniteMismatch(arg.typ, ptype) {
			continue
		}
		pos := i + 1
		if colon && i > 0 {
			pos = i
		}
		label := fmt.Sprintf("Argument %d", pos)
		if arg.isReceiver {
			label = "Argument 1 (self)"
		}
		msg := fmt.Sprintf("%s to '%s': expected %s, got %s", label, name, ptype.String(), arg.typ.String())
		rel := c.paramRelated(sig, paramIndexForPos(sig, i))
		span := arg.span
		if span.Start == 0 && span.End == 0 {
			span = calleeSpan
		}
		c.addDiag("param-type-mismatch", msg, span, rel...)
	}
	// Missing required parameters.
	knownArgs := len(args)
	unknownTail := false
	if knownArgs > 0 && args[knownArgs-1].unknownTail {
		unknownTail = true
	}
	if !unknownTail {
		for i := knownArgs; i < len(sig.Params); i++ {
			p := sig.Params[i]
			if !paramRequired(p) {
				continue
			}
			rel := c.paramRelated(sig, i)
			pos := i + 1
			if colon && i > 0 {
				pos = i
			}
			msg := fmt.Sprintf("Missing required argument %d ('%s') to '%s'", pos, p.Name, name)
			c.addDiag("missing-parameter", msg, calleeSpan, rel...)
		}
	}
	// Redundant arguments when no signature accepts the count.
	if !unknownTail {
		maxAccept := 0
		anyVararg := false
		for _, s := range sigs {
			if signatureHasVararg(s) {
				anyVararg = true
				break
			}
			if len(s.Params) > maxAccept {
				maxAccept = len(s.Params)
			}
		}
		if !anyVararg && len(args) > maxAccept {
			for i := maxAccept; i < len(args); i++ {
				arg := args[i]
				span := arg.span
				if span.Start == 0 && span.End == 0 {
					span = calleeSpan
				}
				c.addDiag("redundant-parameter",
					fmt.Sprintf("Too many arguments to '%s': expected at most %d, got %d", name, maxAccept, len(args)), span)
			}
		}
	}
	types := append([]*Type(nil), sig.Returns...)
	if len(types) == 0 && origSig.ReturnsPending {
		types = []*Type{Any()}
	}
	return callOutcome{types: types, unknownTail: origSig.VarargReturns, sig: origSig}
}

type genericViolation struct {
	argIdx     int
	constraint *Type
	bound      *Type
}

func calleeExprName(tree *parser.Tree, base *parser.Node) string {
	if base == nil {
		return ""
	}
	if idx := FirstTokenIdx(tree, base); idx >= 0 && base.Kind == parser.NodeNameExpr {
		return tree.Tokens[idx].Text
	}
	if base.Kind == parser.NodeFieldExpr {
		for _, part := range base.Parts {
			if part.Node == nil && part.Token >= 0 && tree.Tokens[part.Token].Kind == lexer.TokenIdentifier {
				return tree.Tokens[part.Token].Text
			}
		}
	}
	return ""
}

func instantiateSignature(sig *Signature, args []valueSlot) (*Signature, []genericViolation) {
	if sig == nil || len(sig.TypeParams) == 0 {
		return sig, nil
	}
	bindings := map[string]*Type{}
	rawBindings := map[string]*Type{}
	boundArg := map[string]int{}
	for i, arg := range args {
		ptype, exists := paramTypeAt(sig, i)
		if !exists || ptype == nil || arg.typ == nil {
			continue
		}
		unifyTypeParams(ptype, arg.typ, bindings, rawBindings, boundArg, i, map[typePair]bool{})
	}
	var violations []genericViolation
	for _, tp := range sig.TypeParams {
		bound, ok := bindings[tp.Name]
		if !ok {
			if tp.Constraint != nil {
				bindings[tp.Name] = substituteType(tp.Constraint, bindings, map[*Type]bool{})
			} else {
				bindings[tp.Name] = Any()
			}
			continue
		}
		if tp.Constraint != nil {
			cons := substituteType(tp.Constraint, bindings, map[*Type]bool{})
			checkBound := bound
			if raw, ok := rawBindings[tp.Name]; ok && raw != nil {
				checkBound = raw
			}
			if DefiniteMismatch(checkBound, cons) {
				violations = append(violations, genericViolation{
					argIdx: boundArg[tp.Name], constraint: cons, bound: checkBound,
				})
			}
		}
	}
	cp := *sig
	cp.Params = make([]Param, len(sig.Params))
	for i, p := range sig.Params {
		np := p
		if p.Type != nil {
			np.Type = materializeSubstituted(substituteType(p.Type, bindings, map[*Type]bool{}))
		}
		cp.Params[i] = np
	}
	cp.Returns = make([]*Type, len(sig.Returns))
	for i, r := range sig.Returns {
		cp.Returns[i] = materializeSubstituted(substituteType(r, bindings, map[*Type]bool{}))
	}
	cp.TypeParams = nil
	return &cp, violations
}

func materializeSubstituted(t *Type) *Type {
	return materializeSubstitutedSeen(t, map[*Type]*Type{})
}

func materializeSubstitutedSeen(t *Type, memo map[*Type]*Type) *Type {
	if t == nil {
		return Any()
	}
	if cp, ok := memo[t]; ok {
		return cp
	}
	switch t.Kind {
	case KindTypeParam:
		if t.TypeParam != nil && t.TypeParam.Constraint != nil {
			return materializeSubstitutedSeen(t.TypeParam.Constraint, memo)
		}
		return Any()
	case KindUnion:
		var ms []*Type
		for _, m := range t.Members {
			ms = append(ms, materializeSubstitutedSeen(m, memo))
		}
		out := Union(ms...)
		memo[t] = out
		return out
	case KindTable:
		if t.Shape == nil {
			return t
		}
		cp := t.CloneShape()
		memo[t] = cp
		for k, f := range cp.Shape.Fields {
			nf := *f
			nf.Type = materializeSubstitutedSeen(f.Type, memo)
			cp.Shape.Fields[k] = &nf
		}
		if cp.Shape.Indexer != nil {
			cp.Shape.Indexer = &Indexer{
				Key:   materializeSubstitutedSeen(cp.Shape.Indexer.Key, memo),
				Value: materializeSubstitutedSeen(cp.Shape.Indexer.Value, memo),
			}
		}
		if cp.Shape.Elem != nil {
			cp.Shape.Elem = materializeSubstitutedSeen(cp.Shape.Elem, memo)
		}
		return cp
	case KindFunction:
		if t.Func == nil {
			return t
		}
		cp := *t
		nf := &FunctionType{}
		cp.Func = nf
		memo[t] = &cp
		for _, sig := range t.Func.Sigs {
			ns := *sig
			ns.Params = nil
			for _, p := range sig.Params {
				np := p
				np.Type = materializeSubstitutedSeen(p.Type, memo)
				ns.Params = append(ns.Params, np)
			}
			ns.Returns = nil
			for _, r := range sig.Returns {
				ns.Returns = append(ns.Returns, materializeSubstitutedSeen(r, memo))
			}
			nf.Sigs = append(nf.Sigs, &ns)
		}
		return &cp
	}
	return t
}

func unifyTypeParams(param, arg *Type, bindings, rawBindings map[string]*Type, boundArg map[string]int, argIdx int, seen map[typePair]bool) {
	if param == nil || arg == nil {
		return
	}
	if seen[typePair{param, arg}] {
		return
	}
	seen[typePair{param, arg}] = true
	if param.Kind == KindTypeParam && param.Name != "" {
		bound := Widen(arg)
		if bound.Kind == KindNil || bound.IsAnyLike() {
			return
		}
		if param.TypeParam != nil && param.TypeParam.Constraint != nil {
			cons := substituteType(param.TypeParam.Constraint, bindings, map[*Type]bool{})
			if !Assignable(arg, cons) {
				// The argument does not satisfy this type parameter's
				// constraint; leave it unbound so a union arm or call-site
				// mismatch path can handle it.
				return
			}
		}
		if _, exists := bindings[param.Name]; !exists {
			bindings[param.Name] = bound
			rawBindings[param.Name] = arg
			boundArg[param.Name] = argIdx
		}
		return
	}
	if param.Kind == KindAlias || param.Kind == KindEnum {
		unifyTypeParams(expandType(param, map[*Type]bool{}), arg, bindings, rawBindings, boundArg, argIdx, seen)
		return
	}
	if param.Kind == KindUnion {
		for _, m := range param.Members {
			if m.Kind == KindNil {
				continue
			}
			trial := map[string]*Type{}
			trialRaw := map[string]*Type{}
			trialArg := map[string]int{}
			for k, v := range bindings {
				trial[k] = v
			}
			for k, v := range rawBindings {
				trialRaw[k] = v
			}
			for k, v := range boundArg {
				trialArg[k] = v
			}
			unifyTypeParams(m, arg, trial, trialRaw, trialArg, argIdx, seen)
			pattern := substituteType(m, trial, map[*Type]bool{})
			if Assignable(arg, pattern) {
				for k, v := range trial {
					bindings[k] = v
				}
				for k, v := range trialRaw {
					rawBindings[k] = v
				}
				for k, v := range trialArg {
					boundArg[k] = v
				}
				return
			}
		}
		return
	}
	argExp := arg
	if argExp.Kind == KindAlias || argExp.Kind == KindEnum {
		argExp = expandType(argExp, map[*Type]bool{})
	}
	if param.Kind == KindTable && param.Shape != nil {
		if param.Shape.Array && param.Shape.Elem != nil {
			if argExp.Kind == KindTable && argExp.Shape != nil {
				if argExp.Shape.Array && argExp.Shape.Elem != nil {
					unifyTypeParams(param.Shape.Elem, argExp.Shape.Elem, bindings, rawBindings, boundArg, argIdx, seen)
				} else if idx := indexerOf(argExp); idx != nil {
					unifyTypeParams(param.Shape.Elem, idx.Value, bindings, rawBindings, boundArg, argIdx, seen)
				}
			}
			return
		}
		if param.Shape.Indexer != nil && param.Shape.Indexer.Value != nil {
			if idx := indexerOf(argExp); idx != nil {
				unifyTypeParams(param.Shape.Indexer.Value, idx.Value, bindings, rawBindings, boundArg, argIdx, seen)
			} else if argExp.Kind == KindTable && argExp.Shape != nil {
				for _, name := range orderedFieldNames(argExp.Shape.Fields, argExp.Shape.FieldOrder) {
					if f := argExp.Shape.Fields[name]; f != nil {
						unifyTypeParams(param.Shape.Indexer.Value, f.Type, bindings, rawBindings, boundArg, argIdx, seen)
					}
				}
			}
		}
		for _, name := range orderedFieldNames(param.Shape.Fields, param.Shape.FieldOrder) {
			pf := param.Shape.Fields[name]
			if pf == nil {
				continue
			}
			if field := directFieldOf(argExp, name); field != nil {
				pft := pf.Type
				if pf.Optional {
					pft = Optional(pft)
				}
				unifyTypeParams(pft, field.Type, bindings, rawBindings, boundArg, argIdx, seen)
			}
		}
		return
	}
	if param.Kind == KindFunction && param.Func != nil && len(param.Func.Sigs) > 0 && argExp.Kind == KindFunction && argExp.Func != nil && len(argExp.Func.Sigs) > 0 {
		psig, asig := param.Func.Sigs[0], argExp.Func.Sigs[0]
		for i := 0; i < len(psig.Params) && i < len(asig.Params); i++ {
			unifyTypeParams(psig.Params[i].Type, asig.Params[i].Type, bindings, rawBindings, boundArg, argIdx, seen)
		}
		for i := 0; i < len(psig.Returns) && i < len(asig.Returns); i++ {
			unifyTypeParams(psig.Returns[i], asig.Returns[i], bindings, rawBindings, boundArg, argIdx, seen)
		}
		return
	}
	if param.Kind == KindClass && argExp.Kind == KindClass && param.Name == argExp.Name && len(param.TypeArgs) > 0 && len(argExp.TypeArgs) == len(param.TypeArgs) {
		for i := range param.TypeArgs {
			unifyTypeParams(param.TypeArgs[i], argExp.TypeArgs[i], bindings, rawBindings, boundArg, argIdx, seen)
		}
	}
}

func callableDisplayName(calleeType *Type, builtinName string) string {
	if builtinName != "" {
		return builtinName
	}
	return "function"
}

func (c *checker) paramRelated(sig *Signature, paramIdx int) []Related {
	if sig == nil || paramIdx < 0 || paramIdx >= len(sig.ParamSpans) {
		if sig != nil && (sig.OriginURI != "" || sig.Origin.Start != sig.Origin.End) {
			return []Related{{URI: sig.OriginURI, Span: sig.Origin, Message: "Function declaration"}}
		}
		return nil
	}
	span := sig.ParamSpans[paramIdx]
	if span.Start == 0 && span.End == 0 && (sig.OriginURI != "" || sig.Origin.Start != sig.Origin.End) {
		span = sig.Origin
	}
	if span.Start == 0 && span.End == 0 {
		return nil
	}
	return []Related{{URI: sig.OriginURI, Span: span, Message: "Parameter annotation"}}
}

func paramTypeAt(sig *Signature, pos int) (*Type, bool) {
	if sig == nil {
		return nil, false
	}
	if pos < len(sig.Params) {
		p := sig.Params[pos]
		if p.Vararg {
			return p.Type, true
		}
		return p.Type, true
	}
	if len(sig.Params) > 0 && sig.Params[len(sig.Params)-1].Vararg {
		return sig.Params[len(sig.Params)-1].Type, true
	}
	return nil, false
}

func paramIndexForPos(sig *Signature, pos int) int {
	if sig == nil {
		return -1
	}
	if pos < len(sig.Params) {
		return pos
	}
	if len(sig.Params) > 0 && sig.Params[len(sig.Params)-1].Vararg {
		return len(sig.Params) - 1
	}
	return -1
}

func signatureMissingRequired(sig *Signature, knownArgs int) int {
	n := 0
	for i := knownArgs; i < len(sig.Params); i++ {
		if paramRequired(sig.Params[i]) {
			n++
		}
	}
	return n
}

func signatureHasVararg(sig *Signature) bool {
	for _, p := range sig.Params {
		if p.Vararg {
			return true
		}
	}
	return false
}

func signatureMaxParams(sig *Signature) int {
	if signatureHasVararg(sig) {
		return -1
	}
	return len(sig.Params)
}

func signatureApplicable(sig *Signature, args []valueSlot) bool {
	if sig == nil {
		return false
	}
	unknownTail := false
	if len(args) > 0 && args[len(args)-1].unknownTail {
		unknownTail = true
	}
	hasVararg := signatureHasVararg(sig)
	if !unknownTail {
		if !hasVararg && len(args) > len(sig.Params) {
			return false
		}
		if signatureMissingRequired(sig, len(args)) > 0 {
			return false
		}
	}
	for i, arg := range args {
		if unknownTail && i == len(args)-1 && arg.unknownTail {
			// Last expression may expand to zero or more values; check known
			// type against available param when present and ignore extras.
			if ptype, exists := paramTypeAt(sig, i); exists && ptype != nil && arg.typ != nil && !arg.typ.IsAnyLike() && !ptype.IsAnyLike() {
				if !Assignable(arg.typ, ptype) {
					return false
				}
			}
			continue
		}
		ptype, exists := paramTypeAt(sig, i)
		if !exists {
			if unknownTail {
				continue
			}
			return false
		}
		if ptype == nil || arg.typ == nil || arg.typ.IsAnyLike() || ptype.IsAnyLike() {
			continue
		}
		if !Assignable(arg.typ, ptype) {
			return false
		}
	}
	return true
}

func signatureScore(sig *Signature, args []valueSlot) (mismatches, arityErrors int) {
	unknownTail := len(args) > 0 && args[len(args)-1].unknownTail
	hasVararg := signatureHasVararg(sig)
	max := len(sig.Params)
	if !unknownTail {
		arityErrors += signatureMissingRequired(sig, len(args))
		if !hasVararg && len(args) > max {
			arityErrors += len(args) - max
		}
	}
	for i, arg := range args {
		ptype, exists := paramTypeAt(sig, i)
		if !exists {
			if !unknownTail {
				mismatches++
			}
			continue
		}
		if ptype == nil || arg.typ == nil || arg.typ.IsAnyLike() || ptype.IsAnyLike() {
			continue
		}
		if !Assignable(arg.typ, ptype) {
			mismatches++
		}
	}
	return mismatches, arityErrors
}

func (c *checker) isCallableType(t *Type) bool {
	if t == nil {
		return false
	}
	t = expandForOp(t)
	if t.IsAnyLike() || t.Dynamic {
		return true
	}
	if t.Kind == KindFunction {
		return true
	}
	if t.Kind == KindTable || t.Kind == KindClass {
		if t.Meta == nil {
			return false
		}
		if t.Meta.IsAnyLike() || t.Meta.Dynamic {
			return true
		}
		mem, st := LookupMember(t.Meta, "__call")
		return st == LookupFound && isCallableMetamethodType(mem.Type)
	}
	return false
}

func (c *checker) resolveUnionCall(calleeType *Type, args []valueSlot, colon bool, calleeSpan source.Span, builtinName string, lexScope *scopeNode) callOutcome {
	outerEmit := c.emit
	var memberResults [][]*Type
	var chosenSig *Signature
	unknownTail := false
	permissive := false
	var fallbackDiags []Diagnostic
	var fallbackOut callOutcome
	hasFallback := false
	for _, rawMember := range calleeType.Members {
		m := expandForOp(rawMember)
		if !c.isCallableType(m) {
			c.addDiag("not-callable", "Cannot call value of type "+calleeType.String(), calleeSpan)
			return callOutcome{types: []*Type{Error()}}
		}
		// Probe the arm with diagnostics captured separately so an applicable
		// union arm does not leak diagnostics from a non-matching sibling.
		savedEmit := c.emit
		savedDiags := c.diags
		c.emit = true
		c.diags = nil
		sub := c.resolveAndCheckCall(m, args, colon, calleeSpan, builtinName, lexScope)
		capture := c.diags
		c.diags = savedDiags
		c.emit = savedEmit
		if len(capture) == 0 {
			if len(sub.types) == 1 && sub.types[0].IsAnyLike() {
				permissive = true
			} else {
				memberResults = append(memberResults, sub.types)
				if chosenSig == nil {
					chosenSig = sub.sig
				}
			}
			if sub.unknownTail {
				unknownTail = true
			}
			continue
		}
		if !hasFallback || len(capture) < len(fallbackDiags) {
			fallbackDiags = append([]Diagnostic(nil), capture...)
			fallbackOut = sub
			hasFallback = true
		}
	}
	if permissive {
		return callOutcome{types: []*Type{Any()}, unknownTail: unknownTail, sig: chosenSig}
	}
	if len(memberResults) > 0 {
		maxLen := 0
		for _, rs := range memberResults {
			if len(rs) > maxLen {
				maxLen = len(rs)
			}
		}
		out := make([]*Type, maxLen)
		for pos := 0; pos < maxLen; pos++ {
			var vals []*Type
			for _, rs := range memberResults {
				if pos < len(rs) {
					vals = append(vals, rs[pos])
				} else {
					vals = append(vals, Nil())
				}
			}
			out[pos] = Union(vals...)
		}
		return callOutcome{types: out, unknownTail: unknownTail, sig: chosenSig}
	}
	if outerEmit && len(fallbackDiags) > 0 {
		c.diags = append(c.diags, fallbackDiags...)
	}
	if hasFallback {
		return callOutcome{types: fallbackOut.types, unknownTail: fallbackOut.unknownTail, sig: fallbackOut.sig}
	}
	return callOutcome{types: []*Type{Any()}}
}

func (c *checker) applySetmetatable(base *parser.Node, args []valueSlot, out callOutcome, lexScope *scopeNode) callOutcome {
	var targetType *Type
	if len(args) > 0 {
		targetType = args[0].typ
	}
	if targetType == nil || targetType.IsAnyLike() {
		targetType = Table()
	}
	resultType := targetType.CloneValueType()
	c.ownTypeShape(resultType)
	if len(args) > 1 {
		mt := args[1].typ
		if mt == nil {
			mt = Unknown()
		}
		resultType.Meta = mt
	} else {
		resultType.Meta = Unknown()
	}
	// Propagate meta to the target variable when it is a simple name.
	if len(args) > 0 && args[0].node != nil && args[0].node.Kind == parser.NodeNameExpr {
		if idx := FirstTokenIdx(c.tree, args[0].node); idx >= 0 {
			tok := c.tree.Tokens[idx]
			if sym := c.scopeLookupNode(args[0].node, tok.Span.Start, lexScope); sym != nil {
				sym.Type = resultType
				c.recordBinding(sym)
			}
		}
	}
	// Evaluate args already checked; setmetatable's first two params are tables
	// so keep catalog-based diagnostics from out.
	return callOutcome{types: []*Type{resultType}, unknownTail: out.unknownTail, sig: out.sig}
}

func (c *checker) scopeLookupNode(n *parser.Node, offset int, lexScope *scopeNode) *VarSymbol {
	if n == nil {
		return nil
	}
	idx := FirstTokenIdx(c.tree, n)
	if idx < 0 {
		return nil
	}
	tok := c.tree.Tokens[idx]
	if lexScope != nil {
		if sym := lexScope.lookup(tok.Text, offset); sym != nil {
			return sym
		}
	}
	if sym := c.lookupGlobal(tok.Text); sym != nil {
		return sym
	}
	return nil
}

func (c *checker) applyRawset(base *parser.Node, args []valueSlot, out callOutcome, lexScope *scopeNode) callOutcome {
	if len(args) == 0 {
		return out
	}
	var target *Type
	if len(args) > 0 {
		target = args[0].typ
	}
	if target == nil || target.IsAnyLike() {
		target = Table()
	}
	resultType := target.CloneValueType()
	c.ownTypeShape(resultType)
	if len(args) > 0 && args[0].node != nil && args[0].node.Kind == parser.NodeNameExpr {
		if idx := FirstTokenIdx(c.tree, args[0].node); idx >= 0 {
			tok := c.tree.Tokens[idx]
			if sym := c.scopeLookupNode(args[0].node, tok.Span.Start, lexScope); sym != nil {
				c.markDynamic(sym, target)
				if sym.Type != nil {
					resultType = sym.Type
				}
			} else {
				markShapeDynamic(resultType)
			}
		} else {
			markShapeDynamic(resultType)
		}
	} else {
		markShapeDynamic(resultType)
	}
	return callOutcome{types: []*Type{resultType}, unknownTail: out.unknownTail, sig: out.sig}
}

var _ = strings.TrimSpace

func openParenTokenStart(tree *parser.Tree, expr, base *parser.Node) int {
	if expr == nil || base == nil {
		return -1
	}
	seenBase := false
	for _, part := range expr.Parts {
		if part.Node != nil {
			if !seenBase && part.Node == base {
				seenBase = true
			}
			continue
		}
		if !seenBase || part.Token < 0 {
			continue
		}
		tok := tree.Tokens[part.Token]
		if tok.Kind == lexer.TokenOperator && tok.Text == "(" {
			return tok.Span.Start
		}
	}
	return -1
}

func openParenAfterToken(tree *parser.Tree, expr *parser.Node, tokIdx int) int {
	if expr == nil || tokIdx < 0 {
		return -1
	}
	seen := false
	for _, part := range expr.Parts {
		if part.Node != nil {
			continue
		}
		if part.Token == tokIdx {
			seen = true
			continue
		}
		if !seen || part.Token < 0 {
			continue
		}
		tok := tree.Tokens[part.Token]
		if tok.Kind == lexer.TokenOperator && tok.Text == "(" {
			return tok.Span.Start
		}
	}
	return -1
}

func isTypedReceiverType(t *Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == KindClass {
		return true
	}
	if t.Kind == KindTable && t.Shape != nil && !t.Shape.Open {
		return true
	}
	if t.Kind == KindUnion {
		for _, m := range t.Members {
			if m.Kind != KindNil && isTypedReceiverType(m) {
				return true
			}
		}
	}
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		return isTypedReceiverType(expandType(t, map[*Type]bool{}))
	}
	return false
}

func (c *checker) applyGetmetatable(args []valueSlot, out callOutcome) callOutcome {
	if len(args) == 0 || args[0].typ == nil {
		return out
	}
	t := args[0].typ
	if t.Kind == KindAlias || t.Kind == KindEnum || t.Kind == KindTypeParam {
		t = expandType(t, map[*Type]bool{})
	}
	if t.IsAnyLike() || t.Dynamic {
		return out
	}
	if t.Meta != nil {
		return callOutcome{types: []*Type{t.Meta}, unknownTail: out.unknownTail, sig: out.sig}
	}
	if t.Kind == KindTable || t.Kind == KindClass {
		return callOutcome{types: []*Type{Nil()}, unknownTail: out.unknownTail, sig: out.sig}
	}
	return out
}
