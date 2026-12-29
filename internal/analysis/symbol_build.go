package analysis

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

type chainPart struct {
	nameTok int
	sep     string // separator before this segment ("" for base)
}

func buildSymbolIndex(u *Unit) *SymbolIndex {
	if u == nil || u.Tree == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return nil
	}
	capHint := len(u.Tree.Tokens)/4 + 8
	b := &builder{
		u: u, tree: u.Tree, flat: u.Tree.Source,
		catalog: catalog.Default(), attachedDoc: map[int]*luacats.DocBlock{},
		pending: make([]pendingRef, 0, capHint),
	}
	b.idx = &SymbolIndex{
		Unit: u, Globals: map[string]*Binding{}, Types: map[string]*Binding{},
	}
	b.userGlobals = map[string]bool{}
	b.sigTokens = make([]int, 0, len(b.tree.Tokens))
	for i, tok := range b.tree.Tokens {
		if !tok.Kind.IsTrivia() {
			b.sigTokens = append(b.sigTokens, i)
		}
	}
	if u.Tree.Root != nil {
		b.collectUserGlobals(u.Tree.Root)
	}
	b.idx.RootScope = b.addScope(nil, source.Span{Start: 0, End: len(b.flat)})
	b.scanDocsAndTypes()
	if u.Tree.Root != nil {
		for _, child := range u.Tree.Root.Children() {
			if child.Kind == parser.NodeBlock {
				b.buildBlock(child, b.idx.RootScope, nil)
				break
			}
		}
	}
	b.resolvePending()
	b.buildOutline()
	sort.SliceStable(b.idx.Refs, func(i, j int) bool {
		a, c := b.idx.Refs[i], b.idx.Refs[j]
		if a.FlatSpan.Start != c.FlatSpan.Start {
			return a.FlatSpan.Start < c.FlatSpan.Start
		}
		if a.FlatSpan.End != c.FlatSpan.End {
			return a.FlatSpan.End < c.FlatSpan.End
		}
		return a.Kind < c.Kind
	})
	b.idx.refPrefixMaxEnd = make([]int, len(b.idx.Refs))
	maxEnd := 0
	for i, r := range b.idx.Refs {
		if r.FlatSpan.End > maxEnd {
			maxEnd = r.FlatSpan.End
		}
		b.idx.refPrefixMaxEnd[i] = maxEnd
	}
	return b.idx
}

// --- docs and type declarations ---

func (b *builder) scanDocsAndTypes() {
	tokens := b.tree.Tokens
	for i := 0; i < len(tokens); {
		tok := tokens[i]
		if tok.Kind != lexer.TokenLineComment || !tok.Doc || !symbolDocStartsLine(tokens, i) {
			i++
			continue
		}
		lines := []luacats.DocLine{luacats.NewDocLine(tok.Text, tok.Span.Start)}
		lastIdx := i
		for {
			j := lastIdx + 1
			if j >= len(tokens) || tokens[j].Kind != lexer.TokenNewline {
				break
			}
			j++
			for j < len(tokens) && tokens[j].Kind == lexer.TokenWhitespace {
				j++
			}
			if j < len(tokens) && tokens[j].Kind == lexer.TokenLineComment && tokens[j].Doc {
				lines = append(lines, luacats.NewDocLine(tokens[j].Text, tokens[j].Span.Start))
				lastIdx = j
				continue
			}
			break
		}
		span := source.Span{Start: tokens[i].Span.Start, End: tokens[lastIdx].Span.End}
		doc := luacats.ParseDocLines(lines, span)
		attach := -1
		j := lastIdx + 1
		if j < len(tokens) && tokens[j].Kind == lexer.TokenNewline {
			j++
			for j < len(tokens) && tokens[j].Kind == lexer.TokenWhitespace {
				j++
			}
			if j < len(tokens) && !tokens[j].Kind.IsTrivia() {
				attach = j
			}
		}
		if attach >= 0 {
			b.attachedDoc[attach] = doc
		}
		b.processDocBlock(doc)
		i = lastIdx + 1
	}
}

func symbolDocStartsLine(tokens []lexer.Token, i int) bool {
	for j := i - 1; j >= 0; j-- {
		switch tokens[j].Kind {
		case lexer.TokenWhitespace:
			continue
		case lexer.TokenNewline:
			return true
		default:
			return false
		}
	}
	return true
}

func (b *builder) collectUserGlobals(n *parser.Node) {
	if n == nil {
		return
	}
	b.collectGlobalsBlock(n, map[string]bool{})
}

func cloneLocalSet(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (b *builder) collectGlobalsBlock(block *parser.Node, locals map[string]bool) {
	if block == nil {
		return
	}
	for _, child := range block.Children() {
		b.collectGlobalsStmt(child, locals)
	}
}

func (b *builder) collectGlobalsParams(paramsNode *parser.Node, locals map[string]bool) {
	for _, pd := range b.paramDecls(paramsNode) {
		if !pd.vararg {
			locals[pd.name] = true
		}
	}
}

func (b *builder) collectGlobalsStmt(stmt *parser.Node, locals map[string]bool) {
	if stmt == nil {
		return
	}
	switch stmt.Kind {
	case parser.NodeChunk, parser.NodeBlock:
		b.collectGlobalsBlock(stmt, locals)
	case parser.NodeLocalDeclStmt:
		seenEq := false
		var names []string
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if !seenEq && part.Node.Kind == parser.NodeNameExpr {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier {
							names = append(names, tok.Text)
						}
					}
					continue
				}
				b.collectGlobalsExpr(part.Node, locals)
				continue
			}
			if part.Token >= 0 {
				if tok := b.token(part.Token); tok.Kind == lexer.TokenOperator && tok.Text == "=" {
					seenEq = true
				}
			}
		}
		for _, name := range names {
			locals[name] = true
		}
	case parser.NodeLocalFunctionStmt:
		var paramsNode, body *parser.Node
		var name string
		for _, part := range stmt.Parts {
			if part.Node == nil {
				continue
			}
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				if name == "" {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier {
							name = tok.Text
						}
					}
				}
			case parser.NodeFunctionParams:
				paramsNode = part.Node
			case parser.NodeBlock:
				if body == nil {
					body = part.Node
				}
			}
		}
		if name != "" {
			locals[name] = true
		}
		child := cloneLocalSet(locals)
		b.collectGlobalsParams(paramsNode, child)
		b.collectGlobalsBlock(body, child)
	case parser.NodeFunctionStmt:
		var names []string
		var paramsNode, body *parser.Node
		for _, part := range stmt.Parts {
			if part.Node != nil {
				switch part.Node.Kind {
				case parser.NodeNameExpr:
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier {
							names = append(names, tok.Text)
						}
					}
				case parser.NodeFunctionParams:
					paramsNode = part.Node
				case parser.NodeBlock:
					if body == nil {
						body = part.Node
					}
				}
			}
		}
		if len(names) == 1 && !locals[names[0]] {
			b.userGlobals[names[0]] = true
		}
		child := cloneLocalSet(locals)
		b.collectGlobalsParams(paramsNode, child)
		b.collectGlobalsBlock(body, child)
	case parser.NodeAssignStmt:
		seenEq := false
		for _, part := range stmt.Parts {
			if part.Node != nil {
				if !seenEq && part.Node.Kind == parser.NodeNameExpr {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier && !locals[tok.Text] {
							b.userGlobals[tok.Text] = true
						}
					}
				}
				b.collectGlobalsExpr(part.Node, locals)
				continue
			}
			if part.Token >= 0 {
				if tok := b.token(part.Token); tok.Kind == lexer.TokenOperator && tok.Text == "=" {
					seenEq = true
				}
			}
		}
	case parser.NodeIfStmt, parser.NodeShorthandIfStmt, parser.NodeWhileStmt, parser.NodeShorthandWhileStmt:
		for _, part := range stmt.Parts {
			if part.Node == nil {
				continue
			}
			if part.Node.Kind == parser.NodeBlock {
				b.collectGlobalsBlock(part.Node, cloneLocalSet(locals))
			} else {
				b.collectGlobalsExpr(part.Node, locals)
			}
		}
	case parser.NodeNumericForStmt:
		seenEquals := false
		var body *parser.Node
		child := cloneLocalSet(locals)
		for _, part := range stmt.Parts {
			if part.Node != nil {
				switch part.Node.Kind {
				case parser.NodeNameExpr:
					toks := part.Node.Tokens()
					if !seenEquals && len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier {
							child[tok.Text] = true
						}
					} else {
						b.collectGlobalsExpr(part.Node, locals)
					}
				case parser.NodeBlock:
					if body == nil {
						body = part.Node
					}
				default:
					b.collectGlobalsExpr(part.Node, locals)
				}
				continue
			}
			if part.Token >= 0 {
				if tok := b.token(part.Token); tok.Kind == lexer.TokenOperator && tok.Text == "=" {
					seenEquals = true
				}
			}
		}
		b.collectGlobalsBlock(body, child)
	case parser.NodeGenericForStmt:
		seenIn := false
		var body *parser.Node
		child := cloneLocalSet(locals)
		for _, part := range stmt.Parts {
			if part.Node != nil {
				switch {
				case part.Node.Kind == parser.NodeBlock && body == nil:
					body = part.Node
				case part.Node.Kind == parser.NodeNameExpr && !seenIn:
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						if tok := b.token(toks[0]); tok.Kind == lexer.TokenIdentifier {
							child[tok.Text] = true
						}
					}
				default:
					b.collectGlobalsExpr(part.Node, locals)
				}
				continue
			}
			if part.Token >= 0 {
				if tok := b.token(part.Token); tok.Kind == lexer.TokenKeyword && tok.Text == "in" {
					seenIn = true
				}
			}
		}
		b.collectGlobalsBlock(body, child)
	case parser.NodeRepeatStmt:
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
			if part.Token >= 0 {
				if tok := b.token(part.Token); tok.Kind == lexer.TokenKeyword && tok.Text == "until" {
					seenUntil = true
				}
			}
		}
		child := cloneLocalSet(locals)
		b.collectGlobalsBlock(body, child)
		b.collectGlobalsExpr(cond, child)
	case parser.NodeDoStmt:
		for _, child := range stmt.Children() {
			if child.Kind == parser.NodeBlock {
				b.collectGlobalsBlock(child, cloneLocalSet(locals))
			} else {
				b.collectGlobalsExpr(child, locals)
			}
		}
	default:
		for _, child := range stmt.Children() {
			if child.Kind == parser.NodeBlock {
				b.collectGlobalsBlock(child, cloneLocalSet(locals))
			} else {
				b.collectGlobalsExpr(child, locals)
			}
		}
	}
}

func (b *builder) collectGlobalsExpr(expr *parser.Node, locals map[string]bool) {
	if expr == nil {
		return
	}
	if expr.Kind == parser.NodeFunctionExpr {
		child := cloneLocalSet(locals)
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
		b.collectGlobalsParams(paramsNode, child)
		b.collectGlobalsBlock(body, child)
		return
	}
	for _, child := range expr.Children() {
		if child.Kind == parser.NodeBlock {
			b.collectGlobalsBlock(child, cloneLocalSet(locals))
		} else {
			b.collectGlobalsExpr(child, locals)
		}
	}
}

func (b *builder) processDocBlock(doc *luacats.DocBlock) {
	if doc == nil {
		return
	}
	generics := b.addDocGenerics(doc)
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class", "alias", "enum":
			b.processTypeDeclaration(doc, tag)
		}
	}
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class":
			if ann, err := luacats.ParseClassTag(tag); err == nil {
				if ann.Parent != "" {
					if idx, ok := locateClassParentOffset(tag.Args, ann.Parent); ok {
						start := tag.ArgsOffset + idx
						b.pending = append(b.pending, pendingRef{
							kind: pType, flatSpan: source.Span{Start: start, End: start + len(ann.Parent)},
							name: ann.Parent, inDoc: true,
						})
					}
				}
				for _, gp := range ann.GenericDefs {
					if gp.Constraint != nil && gp.ConstraintStart > 0 {
						b.addDocTypeRefs(tag, gp.Constraint, gp.ConstraintStart, generics)
					}
				}
			}
		case "alias":
			if ann, err := luacats.ParseAliasTag(tag); err == nil && ann.Type != nil {
				restStart := locateAfterFirstToken(tag.Args)
				b.addDocTypeRefs(tag, ann.Type, restStart, generics)
			}
		case "param":
			if ann, err := luacats.ParseParamTag(tag); err == nil && ann.Type != nil {
				b.addDocTypeRefs(tag, ann.Type, locateParamRestStart(tag.Args), generics)
			}
		case "return":
			if ann, err := luacats.ParseReturnTag(tag); err == nil && ann.Type != nil {
				b.addDocTypeRefs(tag, ann.Type, locateReturnRestStart(tag.Args), generics)
			}
		case "field":
			if ann, err := luacats.ParseFieldTag(tag); err == nil {
				if ann.Indexer && ann.Key != nil {
					if idx, ok := locateFieldKeyStart(tag.Args); ok {
						b.addDocTypeRefs(tag, ann.Key, idx, generics)
					}
				}
				if ann.Type != nil {
					b.addDocTypeRefs(tag, ann.Type, locateFieldRestStart(tag.Args), generics)
				}
			}
		case "type":
			if expr, err := luacats.ParseTypeTag(tag); err == nil {
				b.addDocTypeRefs(tag, expr, 0, generics)
			}
		case "overload":
			if expr, err := luacats.ParseOverloadTag(tag); err == nil {
				b.addDocTypeRefs(tag, expr, 0, generics)
			}
		case "cast":
			if ann, err := luacats.ParseCastTag(tag); err == nil && ann.Type != nil {
				b.addDocTypeRefs(tag, ann.Type, locateAfterFirstToken(tag.Args), generics)
			}
		case "enum":
			if ann, err := luacats.ParseEnumTag(tag); err == nil && ann.ValueType != nil {
				b.addDocTypeRefs(tag, ann.ValueType, locateAfterFirstToken(tag.Args), generics)
			}
		case "generic":
			if gps, err := luacats.ParseGenericTag(tag); err == nil {
				for _, gp := range gps {
					if gp.Constraint == nil || gp.ConstraintText == "" {
						continue
					}
					if gp.ConstraintStart > 0 {
						b.addDocTypeRefs(tag, gp.Constraint, gp.ConstraintStart, generics)
					}
				}
			}
		case "vararg":
			if ann, err := luacats.ParseVarargTag(tag); err == nil && ann.Type != nil {
				b.addDocTypeRefs(tag, ann.Type, 0, generics)
			}
		}
	}
}

func (b *builder) addDocGenerics(doc *luacats.DocBlock) map[string]*Binding {
	if doc == nil {
		return nil
	}
	var generics map[string]*Binding
	var scope *Scope
	add := func(tag luacats.DocTag, gp luacats.GenericParam) {
		if gp.Name == "" {
			return
		}
		if _, exists := generics[gp.Name]; exists {
			return
		}
		span := genericParamSpan(tag, gp)
		if span.Start == span.End {
			return
		}
		if generics == nil {
			generics = map[string]*Binding{}
			scope = b.addScope(b.idx.RootScope, doc.Span)
		}
		bind := b.newBinding(scope, BindAnnotationParam, gp.Name, span, source.Span{Start: tag.Offset, End: tag.LineEnd})
		bind.IsLocal = true
		bind.VisibleFrom = -1
		bind.QualifiedName = gp.Name
		b.pending = append(b.pending, pendingRef{
			kind: pDirect, flatSpan: span, name: gp.Name, binding: bind, inDoc: true,
		})
		generics[gp.Name] = bind
	}
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class":
			if ann, err := luacats.ParseClassTag(tag); err == nil {
				for _, gp := range ann.GenericDefs {
					add(tag, gp)
				}
			}
		case "generic":
			if gps, err := luacats.ParseGenericTag(tag); err == nil {
				for _, gp := range gps {
					add(tag, gp)
				}
			}
		}
	}
	return generics
}

func genericParamSpan(tag luacats.DocTag, gp luacats.GenericParam) source.Span {
	start := gp.NameStart
	end := gp.NameEnd
	if start <= 0 || end <= start {
		if idx := strings.Index(tag.Args, gp.Name); idx >= 0 {
			start = idx
			end = idx + len(gp.Name)
		} else {
			return source.Span{}
		}
	}
	return source.Span{Start: tag.ArgsOffset + start, End: tag.ArgsOffset + end}
}

func fieldTagsForTypeTag(doc *luacats.DocBlock, target luacats.DocTag) []luacats.DocTag {
	if doc == nil {
		return nil
	}
	if target.Name != "class" && target.Name != "enum" {
		// @field attaches to @class/@enum blocks only, never aliases.
		return nil
	}
	targetIdx := -1
	for i := range doc.Tags {
		if doc.Tags[i].Offset == target.Offset && doc.Tags[i].Name == target.Name {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return doc.TagsNamed("field")
	}
	prevType := -1
	for i := 0; i < targetIdx; i++ {
		switch doc.Tags[i].Name {
		case "class", "enum":
			prevType = i
		}
	}
	start := targetIdx + 1
	if prevType < 0 {
		// Fields preceding the first class/enum declaration in the block
		// belong to it (LuaCATS tags are order-independent). Aliases never
		// consume fields.
		start = 0
	}
	var out []luacats.DocTag
	for i := start; i < len(doc.Tags); i++ {
		if i > targetIdx {
			switch doc.Tags[i].Name {
			case "class", "enum":
				return out
			}
		}
		if doc.Tags[i].Name == "field" {
			if i < targetIdx && prevType >= 0 {
				continue
			}
			out = append(out, doc.Tags[i])
		}
	}
	return out
}

func (b *builder) processTypeDeclaration(doc *luacats.DocBlock, tag luacats.DocTag) {
	var name, tagKind string
	var typTag string
	switch tag.Name {
	case "class":
		ann, err := luacats.ParseClassTag(tag)
		if err != nil {
			return
		}
		name, tagKind, typTag = ann.Name, "class", "class"
	case "alias":
		ann, err := luacats.ParseAliasTag(tag)
		if err != nil {
			return
		}
		name, tagKind, typTag = ann.Name, "type", "alias"
	case "enum":
		ann, err := luacats.ParseEnumTag(tag)
		if err != nil {
			return
		}
		name, tagKind, typTag = ann.Name, "enum", "enum"
	default:
		return
	}
	nameStart := tag.ArgsOffset
	if idx := strings.Index(tag.Args, name); idx >= 0 {
		nameStart += idx
	}
	nameSpan := source.Span{Start: nameStart, End: nameStart + len(name)}
	blockSpan := doc.Span
	bind := b.idx.Types[name]
	if bind == nil {
		bind = &Binding{
			Kind: BindTypeName, BaseKind: BindTypeName, Name: name, QualifiedName: name, IsType: true,
			TypeTag: typTag, NameSpan: nameSpan, FullSpan: blockSpan, Doc: doc,
			VisibleFrom: -1, ID: b.nextBindID, Order: b.nextOrder,
			Outline: &OutlineDecl{Kind: tagKind, FullSpan: blockSpan, SelectionSpan: nameSpan, AllowTopLevel: true},
		}
		b.nextBindID++
		b.nextOrder++
		b.idx.Types[name] = bind
		b.idx.Bindings = append(b.idx.Bindings, bind)
		b.addDefinitionSite(bind, nameSpan)
	} else {
		b.addDefinitionSite(bind, nameSpan)
		if bind.Doc == nil {
			bind.Doc = doc
		}
		if bind.Outline == nil {
			bind.Outline = &OutlineDecl{Kind: tagKind, FullSpan: blockSpan, SelectionSpan: nameSpan, AllowTopLevel: true}
		} else if bind.Outline.SelectionSpan != nameSpan {
			bind.ExtraDecls = append(bind.ExtraDecls, &OutlineDecl{
				Kind: tagKind, FullSpan: blockSpan, SelectionSpan: nameSpan, AllowTopLevel: true,
			})
		}
	}
	// Fields belong to class/enum type bindings (partitioned per preceding
	// @class/@enum tag inside the block).
	for _, ft := range fieldTagsForTypeTag(doc, tag) {
		ann, err := luacats.ParseFieldTag(ft)
		if err != nil || ann.Indexer || ann.Name == "" {
			continue
		}
		nameStart := ft.ArgsOffset
		_, start, end, ok := locateNameInArgs(ft.Args)
		if !ok {
			continue
		}
		nameStart += start
		fieldSpan := source.Span{Start: nameStart, End: nameStart + (end - start)}
		lineSpan := source.Span{Start: doc.Span.Start, End: doc.Span.End}
		if ft.Line >= 0 && ft.Line < len(doc.Lines) {
			lineSpan = source.Span{Start: doc.Lines[ft.Line].RawStart, End: doc.Lines[ft.Line].RawEnd}
		}
		member := b.mergeMember(bind, ann.Name, fieldSpan, lineSpan, BindTableMember, doc, true)
		if member != nil {
			if member.Outline != nil {
				if typTag == "enum" {
					member.Outline.Kind = "enum-member"
				} else {
					member.Outline.Kind = "field"
				}
			}
			if member.TypeAnnotation == "" {
				member.TypeAnnotation = ann.TypeText
			}
			if typeIsString(ann.Type) {
				member.StringAnnotated = true
			}
		}
	}
}

func (b *builder) addDocTypeRefs(tag luacats.DocTag, expr *luacats.TypeExpr, restStart int, generics map[string]*Binding) {
	for _, ref := range luacats.NamedTypeRefs(expr) {
		if luacats.IsPrimitiveType(ref.Name) {
			continue
		}
		start := tag.ArgsOffset + restStart + ref.Start
		end := tag.ArgsOffset + restStart + ref.End
		if bind := generics[ref.Name]; bind != nil {
			b.pending = append(b.pending, pendingRef{
				kind: pDirect, flatSpan: source.Span{Start: start, End: end}, name: ref.Name, binding: bind, inDoc: true,
			})
			continue
		}
		b.pending = append(b.pending, pendingRef{
			kind: pType, flatSpan: source.Span{Start: start, End: end}, name: ref.Name, inDoc: true,
		})
	}
}

func locateParamRestStart(args string) int {
	_, _, restStart, ok := locateNameAndRest(args)
	if !ok {
		return 0
	}
	return restStart
}

func locateFieldKeyStart(args string) (int, bool) {
	offset := 0
	s := args
	if sp := strings.IndexAny(s, " \t"); sp > 0 {
		first := s[:sp]
		switch first {
		case "public", "private", "protected", "package":
			i := sp
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			offset += i
			s = s[i:]
		}
	}
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	if i >= len(s) || s[i] != '[' {
		return 0, false
	}
	i++
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return offset + i, true
}

func locateFieldRestStart(args string) int {
	s := args
	offset := 0
	if sp := strings.IndexAny(s, " \t"); sp > 0 {
		first := s[:sp]
		switch first {
		case "public", "private", "protected", "package":
			i := sp
			for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
				i++
			}
			offset += i
			s = s[i:]
		}
	}
	if strings.HasPrefix(strings.TrimLeft(s, " \t"), "[") {
		// Indexer field: find the matching ']' with quote/bracket awareness,
		// then skip the optional ':' separator before the value type.
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		depth := 0
		close := -1
		for ; i < len(s); i++ {
			if s[i] == '"' || s[i] == '\'' {
				i = skipAnalysisQuoted(s, i) - 1
				continue
			}
			switch s[i] {
			case '[':
				depth++
			case ']':
				depth--
				if depth == 0 {
					close = i
				}
			}
			if close >= 0 {
				break
			}
		}
		if close < 0 {
			return offset
		}
		j := close + 1
		for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
			j++
		}
		if j < len(s) && s[j] == ':' {
			j++
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') {
				j++
			}
		}
		return offset + j
	}
	_, _, restStart, ok := locateNameAndRest(s)
	if !ok {
		return offset
	}
	return offset + restStart
}

func skipAnalysisQuoted(s string, i int) int {
	if i < 0 || i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return i
	}
	quote := s[i]
	i++
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == quote {
			return i + 1
		}
		i++
	}
	return len(s)
}

func locateReturnRestStart(args string) int {
	s := args
	offset := 0
	if strings.HasPrefix(s, "...") {
		offset += 3
		s = s[3:]
		for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
			offset++
			s = s[1:]
		}
	}
	return offset
}

func locateClassParentOffset(args, parent string) (int, bool) {
	depth := 0
	for i := 0; i < len(args); i++ {
		if args[i] == '"' || args[i] == '\'' {
			i = skipAnalysisQuoted(args, i) - 1
			continue
		}
		switch args[i] {
		case '<', '{', '(', '[':
			depth++
		case '>', '}', ')', ']':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth != 0 {
				continue
			}
			j := i + 1
			for j < len(args) && (args[j] == ' ' || args[j] == '\t') {
				j++
			}
			if strings.HasPrefix(args[j:], parent) {
				return j, true
			}
			return 0, false
		}
	}
	return 0, false
}

func locateAfterFirstToken(args string) int {
	i := 0
	for i < len(args) && args[i] != ' ' && args[i] != '\t' {
		i++
	}
	for i < len(args) && (args[i] == ' ' || args[i] == '\t') {
		i++
	}
	return i
}

// locateNameAndRest mirrors parseNameAndRest in luacats and returns name start,
// name end, and rest start offsets in args.
func locateNameAndRest(args string) (nameStart, nameEnd, restStart int, ok bool) {
	s := strings.TrimLeft(args, " \t")
	base := len(args) - len(s)
	if s == "" {
		return 0, 0, 0, false
	}
	if s[0] == '[' {
		close := strings.IndexByte(s, ']')
		if close < 0 {
			return 0, 0, 0, false
		}
		inner := s[1:close]
		trim := len(inner) - len(strings.TrimLeft(inner, " \t"))
		inner = strings.TrimSpace(inner)
		nameStart = base + 1 + trim
		nameEnd = nameStart + len(inner)
		rest := close + 1
		for rest < len(s) && (s[rest] == ' ' || s[rest] == '\t') {
			rest++
		}
		return nameStart, nameEnd, base + rest, true
	}
	sp := strings.IndexAny(s, " \t")
	if sp < 0 {
		return 0, 0, 0, false
	}
	name := s[:sp]
	nameStart = base
	if strings.HasSuffix(name, "?") {
		name = strings.TrimSuffix(name, "?")
	}
	nameEnd = nameStart + len(name)
	rest := sp
	for rest < len(s) && (s[rest] == ' ' || s[rest] == '\t') {
		rest++
	}
	return nameStart, nameEnd, base + rest, true
}

func locateNameInArgs(args string) (name string, start, end int, ok bool) {
	return locateNameInArgsDepth(args, true)
}

func locateNameInArgsDepth(args string, allowVisibility bool) (name string, start, end int, ok bool) {
	s := strings.TrimLeft(args, " \t")
	offset := len(args) - len(s)
	if s == "" {
		return "", 0, 0, false
	}
	if s[0] == '[' {
		close := strings.IndexByte(s, ']')
		if close < 0 {
			return "", 0, 0, false
		}
		inner := strings.TrimSpace(s[1:close])
		trim := strings.Index(s[1:close], inner)
		if trim < 0 {
			trim = 0
		}
		start = offset + 1 + trim
		return inner, start, start + len(inner), true
	}
	// Field args include an optional single visibility prefix for @field.
	if allowVisibility {
		if sp := strings.IndexAny(s, " \t"); sp > 0 {
			first := s[:sp]
			if first == "public" || first == "private" || first == "protected" || first == "package" {
				restStart := sp
				for restStart < len(s) && (s[restStart] == ' ' || s[restStart] == '\t') {
					restStart++
				}
				name, rs, re, ok := locateNameInArgsDepth(s[restStart:], false)
				if !ok {
					return "", 0, 0, false
				}
				return name, offset + restStart + rs, offset + restStart + re, true
			}
		}
	}
	ns, ne, _, ok := locateNameAndRest(s)
	if !ok {
		name := s
		if sp := strings.IndexAny(name, " \t"); sp >= 0 {
			name = name[:sp]
		}
		name = strings.TrimSuffix(name, "?")
		if name == "" {
			return "", 0, 0, false
		}
		return name, offset, offset + len(name), true
	}
	name = strings.TrimSuffix(s[ns:ne], "?")
	return name, offset + ns, offset + ne, true
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (b *builder) docForNode(n *parser.Node) *luacats.DocBlock {
	idx := b.firstTokenIdx(n)
	if idx < 0 {
		return nil
	}
	return b.attachedDoc[idx]
}

func (b *builder) docForTokenIdx(idx int) *luacats.DocBlock {
	if idx < 0 {
		return nil
	}
	return b.attachedDoc[idx]
}

func (b *builder) firstTokenIdx(n *parser.Node) int {
	if n == nil {
		return -1
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if idx := b.firstTokenIdx(part.Node); idx >= 0 {
				return idx
			}
			continue
		}
		if part.Token >= 0 {
			return part.Token
		}
	}
	return -1
}

func (b *builder) token(idx int) lexer.Token {
	if idx < 0 || idx >= len(b.tree.Tokens) {
		return lexer.Token{}
	}
	return b.tree.Tokens[idx]
}

// --- helpers for docs/params ---

func docDeclaresType(doc *luacats.DocBlock, name string) bool {
	if doc == nil || name == "" {
		return false
	}
	for _, tag := range doc.Tags {
		switch tag.Name {
		case "class":
			if ann, err := luacats.ParseClassTag(tag); err == nil && ann.Name == name {
				return true
			}
		case "alias":
			if ann, err := luacats.ParseAliasTag(tag); err == nil && ann.Name == name {
				return true
			}
		case "enum":
			if ann, err := luacats.ParseEnumTag(tag); err == nil && ann.Name == name {
				return true
			}
		}
	}
	return false
}

func typeIsString(expr *luacats.TypeExpr) bool {
	if expr == nil {
		return false
	}
	if expr.Kind == luacats.TypeNamed {
		return expr.Name == "string"
	}
	if expr.Kind == luacats.TypeOptional {
		return typeIsString(expr.Elem)
	}
	return false
}

func (b *builder) applyDoc(bind *Binding, doc *luacats.DocBlock) {
	if bind == nil || doc == nil {
		return
	}
	if bind.Doc == nil {
		bind.Doc = doc
	}
	for _, tag := range doc.TagsNamed("type") {
		if expr, err := luacats.ParseTypeTag(tag); err == nil {
			bind.TypeAnnotation = expr.Raw
			if typeIsString(expr) {
				bind.StringAnnotated = true
			}
		}
	}
	if bind.IsFunction || bind.IsMethod {
		for _, tag := range doc.TagsNamed("return") {
			if ann, err := luacats.ParseReturnTag(tag); err == nil {
				if typeIsString(ann.Type) {
					bind.StringAnnotated = true
				}
			}
		}
	}
}

func (b *builder) applyParamDocs(doc *luacats.DocBlock, params map[string]*Binding) {
	if doc == nil || len(params) == 0 {
		return
	}
	for _, tag := range doc.TagsNamed("param") {
		ann, err := luacats.ParseParamTag(tag)
		if err != nil {
			continue
		}
		if pbind := params[ann.Name]; pbind != nil {
			pbind.ParamDocumented = true
			pbind.TypeAnnotation = ann.TypeText
			if typeIsString(ann.Type) {
				pbind.StringAnnotated = true
			}
		}
	}
}

// --- scope/name resolution helpers ---

func (b *builder) resolveLocal(scope *Scope, name string, offset int) *Binding {
	for s := scope; s != nil; s = s.Parent {
		var best *Binding
		for _, bind := range s.Bindings {
			if bind.Name != name || !bind.IsLocal {
				continue
			}
			if bind.VisibleFrom >= 0 && bind.VisibleFrom > offset {
				continue
			}
			if best == nil || bind.Order > best.Order {
				best = bind
			}
		}
		if best != nil {
			return best
		}
	}
	return nil
}

func (b *builder) prevSignificantTokenBefore(offset int) (int, bool) {
	if len(b.sigTokens) == 0 {
		return -1, false
	}
	// First significant token with Span.Start >= offset; previous one is before.
	lo := sort.Search(len(b.sigTokens), func(i int) bool {
		return b.tree.Tokens[b.sigTokens[i]].Span.Start >= offset
	})
	if lo == 0 {
		return -1, false
	}
	return b.sigTokens[lo-1], true
}

func (b *builder) nextSignificantTokenAtOrAfter(offset int) (int, bool) {
	if len(b.sigTokens) == 0 {
		return -1, false
	}
	lo := sort.Search(len(b.sigTokens), func(i int) bool {
		return b.tree.Tokens[b.sigTokens[i]].Span.Start >= offset
	})
	if lo >= len(b.sigTokens) {
		return -1, false
	}
	return b.sigTokens[lo], true
}

// blockInteriorSpan computes the lexical scope span for a block inside a
// control-flow or function statement, including leading/trailing blank or
// whitespace lines up to the enclosing header and delimiter tokens.
func (b *builder) blockInteriorSpan(block, stmt *parser.Node) source.Span {
	if stmt == nil {
		if block == nil {
			return source.Span{}
		}
		return block.Span
	}
	fallback := stmt.Span
	if block == nil {
		return fallback
	}
	firstIdx := b.firstTokenIdx(block)
	searchBefore := block.Span.Start
	if firstIdx >= 0 {
		searchBefore = b.token(firstIdx).Span.Start
	}
	start := fallback.Start
	if prevIdx, ok := b.prevSignificantTokenBefore(searchBefore); ok {
		prev := b.token(prevIdx)
		if prev.Span.Start >= fallback.Start && prev.Span.End <= fallback.End {
			start = prev.Span.End
		}
	}
	searchAfter := block.Span.End
	if searchAfter < block.Span.Start {
		searchAfter = block.Span.Start
	}
	if block.Span.Start == block.Span.End && firstIdx < 0 {
		searchAfter = start
	}
	end := len(b.flat) + 1
	if nextIdx, ok := b.nextSignificantTokenAtOrAfter(searchAfter); ok {
		next := b.token(nextIdx)
		if next.Span.Start <= fallback.End {
			end = next.Span.Start
		}
	}
	if end == len(b.flat)+1 && fallback.End >= start && stmt != nil &&
		(stmt.Kind == parser.NodeShorthandIfStmt || stmt.Kind == parser.NodeShorthandWhileStmt) {
		// Shorthand line-bounded bodies end at the enclosing statement; an
		// incomplete non-shorthand block keeps EOF inside its scope.
		end = fallback.End
	}
	if start > end {
		start = end
	}
	return source.Span{Start: start, End: end}
}

func (b *builder) funcScope(span source.Span, parent *Scope, target *Binding, params *parser.Node, paramsList []paramDecl) *Scope {
	if span.End < span.Start {
		span.End = span.Start
	}
	if span.Start == span.End && target != nil && target.Owner != nil {
		span = target.FullSpan
	}
	scope := b.addScope(parent, span)
	scope.Span = span
	if target != nil {
		target.IsFunction = true
		target.Params = nil
		target.Vararg = false
		if target.IsMethod {
			// Implicit self parameter.
			selfSpan := target.NameSpan
			self := b.newBinding(scope, BindParameter, "self", selfSpan, span)
			self.IsLocal = true
			self.VisibleFrom = scope.Span.Start
			self.DefinitionSites = nil
			b.addDefinitionSite(self, target.NameSpan)
			self.DeclSnippet = "self"
			self.ImplicitSelf = true
			if target.Owner != nil {
				self.MemberSet = b.memberSetFor(target.Owner)
				self.recordMemberSet(scope.Span.Start, self.MemberSet)
			}
			target.Params = append(target.Params, "self")
		}
	}
	var paramBindings = map[string]*Binding{}
	paramNames := make([]string, 0, len(paramsList))
	hasSelfAnnotation := func(doc *luacats.DocBlock) bool {
		if doc == nil {
			return false
		}
		for _, tag := range doc.TagsNamed("param") {
			if ann, err := luacats.ParseParamTag(tag); err == nil && ann.Name == "self" && !ann.Vararg {
				return true
			}
		}
		return false
	}
	for pi, pd := range paramsList {
		if pd.vararg {
			targetVararg := pd.vararg
			if target != nil {
				target.Vararg = targetVararg
			}
			continue
		}
		nameSpan := pd.span
		pbind := b.newBinding(scope, BindParameter, pd.name, nameSpan, pd.span)
		pbind.IsLocal = true
		pbind.VisibleFrom = scope.Span.Start
		if pi == 0 && pd.name == "self" && target != nil && !target.IsMethod &&
			target.Owner != nil && !strings.HasPrefix(target.Name, "__") &&
			!hasSelfAnnotation(target.Doc) {
			pbind.MemberSet = b.memberSetFor(target.Owner)
			pbind.recordMemberSet(scope.Span.Start, pbind.MemberSet)
		}
		b.pending = append(b.pending, pendingRef{
			kind: pDirect, flatSpan: nameSpan, name: pd.name, binding: pbind,
		})
		paramBindings[pd.name] = pbind
		paramNames = append(paramNames, pd.name)
	}
	if target != nil {
		target.Params = append(target.Params, paramNames...)
		if target.DeclSnippet == "" {
			if target.IsMethod {
				target.DeclSnippet = "function " + qualifiedMemberName(target.Owner, target.Name) + "(" + paramDisplay(target.Params, target.Vararg) + ")"
			} else {
				target.DeclSnippet = target.Name + "(" + paramDisplay(target.Params, target.Vararg) + ")"
			}
		}
		b.applyParamDocs(target.Doc, paramBindings)
	}
	_ = params
	_ = b
	return scope
}

type paramDecl struct {
	name   string
	span   source.Span
	vararg bool
}

func paramDisplay(params []string, vararg bool) string {
	parts := append([]string(nil), params...)
	if vararg {
		parts = append(parts, "...")
	}
	return strings.Join(parts, ", ")
}

// --- block/statement traversal ---

func (b *builder) buildBlock(block *parser.Node, scope *Scope, currentFunc *Binding) {
	if block == nil {
		return
	}
	for _, child := range block.Children() {
		b.buildStmt(child, scope, currentFunc)
	}
}

func (b *builder) childScope(block *parser.Node, parent *Scope, stmt *parser.Node) *Scope {
	return b.addScope(parent, b.blockInteriorSpan(block, stmt))
}

func (b *builder) buildFunctionBody(body *parser.Node, scope *Scope, fn *Binding) {
	b.funcDepth++
	b.buildBlock(body, scope, fn)
	b.funcDepth--
}

func (b *builder) buildStmt(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	if stmt == nil {
		return
	}
	switch stmt.Kind {
	case parser.NodeLocalDeclStmt:
		b.buildLocalDecl(stmt, scope, currentFunc)
	case parser.NodeLocalFunctionStmt:
		b.buildLocalFunction(stmt, scope, currentFunc)
	case parser.NodeFunctionStmt:
		b.buildFunctionStmt(stmt, scope, currentFunc)
	case parser.NodeAssignStmt:
		b.buildAssign(stmt, scope, currentFunc)
	case parser.NodeCompoundAssignStmt:
		b.buildCompoundAssign(stmt, scope, currentFunc)
	case parser.NodeCallStmt:
		for _, child := range stmt.Children() {
			b.evalExpr(child, scope, currentFunc)
		}
	case parser.NodeIfStmt, parser.NodeShorthandIfStmt:
		b.buildIf(stmt, scope, currentFunc)
	case parser.NodeWhileStmt, parser.NodeShorthandWhileStmt:
		b.buildWhile(stmt, scope, currentFunc)
	case parser.NodeNumericForStmt:
		b.buildNumericFor(stmt, scope, currentFunc)
	case parser.NodeGenericForStmt:
		b.buildGenericFor(stmt, scope, currentFunc)
	case parser.NodeRepeatStmt:
		b.buildRepeat(stmt, scope, currentFunc)
	case parser.NodeDoStmt:
		for _, child := range stmt.Children() {
			if child.Kind == parser.NodeBlock {
				cs := b.childScope(child, scope, stmt)
				b.buildBlock(child, cs, currentFunc)
			}
		}
	case parser.NodeReturnStmt, parser.NodePrintShorthandStmt:
		for _, child := range stmt.Children() {
			b.evalExpr(child, scope, currentFunc)
		}
	case parser.NodeError:
		b.walkErrorExprs(stmt, scope, currentFunc)
	case parser.NodeEmptyStmt, parser.NodeBreakStmt, parser.NodeGotoStmt, parser.NodeLabelStmt:
	}
}

func (b *builder) walkErrorExprs(n *parser.Node, scope *Scope, currentFunc *Binding) {
	if n == nil {
		return
	}
	for _, child := range n.Children() {
		if isExprNode(child.Kind) {
			b.evalExpr(child, scope, currentFunc)
		} else if child.Kind == parser.NodeBlock {
			cs := b.childScope(child, scope, n)
			b.buildBlock(child, cs, currentFunc)
		} else {
			b.walkErrorExprs(child, scope, currentFunc)
		}
	}
}

func isExprNode(k parser.NodeKind) bool {
	return k >= parser.NodeNilExpr
}

func (b *builder) buildLocalDecl(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	doc := b.docForNode(stmt)
	var names []*parser.Node
	var nameTokens []int
	var rhs []*parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if part.Node.Kind == parser.NodeNameExpr && !seenEq {
				names = append(names, part.Node)
				toks := part.Node.Tokens()
				if len(toks) > 0 {
					nameTokens = append(nameTokens, toks[0])
				}
			} else if seenEq {
				rhs = append(rhs, part.Node)
			}
			continue
		}
		if part.Token >= 0 {
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenOperator && tok.Text == "=" {
				seenEq = true
			}
		}
	}
	var bindings []*Binding
	for i := range names {
		if i >= len(nameTokens) {
			continue
		}
		tok := b.token(nameTokens[i])
		if tok.Kind != lexer.TokenIdentifier {
			continue
		}
		bind := b.newBinding(scope, BindLocal, tok.Text, tok.Span, stmt.Span)
		bind.IsLocal = true
		bind.VisibleFrom = stmt.Span.End
		b.pending = append(b.pending, pendingRef{
			kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: bind,
		})
		b.applyDoc(bind, doc)
		if docDeclaresType(doc, bind.Name) {
			if tb := b.idx.Types[bind.Name]; tb != nil {
				bind.OutlineAnchor = tb
			}
		} else if b.funcDepth == 0 && scope == b.idx.RootScope && bind.Outline == nil {
			bind.Outline = &OutlineDecl{FullSpan: stmt.Span, SelectionSpan: tok.Span, AllowTopLevel: true}
		}
		bindings = append(bindings, bind)
	}
	for i, r := range rhs {
		var target *Binding
		if i < len(bindings) {
			target = bindings[i]
		}
		b.evalAssignedValue(r, target, scope, currentFunc, stmt.Span.End)
	}
	for i, bind := range bindings {
		bind.setStringAt(stmt.Span.End, i < len(rhs) && isStringLiteralNode(rhs[i]))
		bind.recordFunctionState(stmt.Span.End)
	}
}

func (b *builder) buildLocalFunction(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	doc := b.docForNode(stmt)
	var nameTokIdx int = -1
	var paramsNode, body *parser.Node
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				if nameTokIdx < 0 {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						nameTokIdx = toks[0]
					}
				}
			case parser.NodeFunctionParams:
				paramsNode = part.Node
			case parser.NodeBlock:
				if body == nil {
					body = part.Node
				}
			}
		}
	}
	if nameTokIdx < 0 || b.token(nameTokIdx).Kind != lexer.TokenIdentifier {
		paramsList := b.paramDecls(paramsNode)
		fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, nil, paramsNode, paramsList)
		b.buildFunctionBody(body, fscope, currentFunc)
		return
	}
	tok := b.token(nameTokIdx)
	bind := b.newBinding(scope, BindFunction, tok.Text, tok.Span, stmt.Span)
	bind.BaseKind = BindLocal
	bind.IsLocal = true
	bind.IsFunction = true
	bind.VisibleFrom = tok.Span.End
	b.pending = append(b.pending, pendingRef{
		kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: bind,
	})
	b.applyDoc(bind, doc)
	if bind.Outline == nil {
		allowTop := b.funcDepth == 0 && scope == b.idx.RootScope
		var parentFunc *Binding
		if currentFunc != nil && currentFunc.Outline != nil {
			parentFunc = currentFunc
		}
		if allowTop || parentFunc != nil {
			bind.Outline = &OutlineDecl{
				FullSpan: stmt.Span, SelectionSpan: tok.Span,
				AllowTopLevel: allowTop, ParentFunc: parentFunc,
			}
		}
	}
	paramsList := b.paramDecls(paramsNode)
	fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, bind, paramsNode, paramsList)
	bind.DeclSnippet = "local function " + bind.Name + "(" + paramDisplay(bind.Params, bind.Vararg) + ")"
	bind.recordFunctionState(stmt.Span.End)
	b.buildFunctionBody(body, fscope, bind)
}

func (b *builder) paramDecls(paramsNode *parser.Node) []paramDecl {
	if paramsNode == nil {
		return nil
	}
	var out []paramDecl
	for _, child := range paramsNode.Children() {
		if child.Kind != parser.NodeParam {
			continue
		}
		toks := child.Tokens()
		if len(toks) == 0 {
			continue
		}
		tok := b.token(toks[0])
		if tok.Kind == lexer.TokenOperator && tok.Text == "..." {
			out = append(out, paramDecl{name: "...", span: tok.Span, vararg: true})
		} else if tok.Kind == lexer.TokenIdentifier {
			out = append(out, paramDecl{name: tok.Text, span: tok.Span})
		}
	}
	return out
}

func (b *builder) buildFunctionStmt(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	doc := b.docForNode(stmt)
	var chain []chainPart
	var paramsNode, body *parser.Node
	var pendingSep string
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				toks := part.Node.Tokens()
				if len(toks) > 0 {
					chain = append(chain, chainPart{nameTok: toks[0], sep: pendingSep})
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
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenOperator && (tok.Text == "." || tok.Text == ":") {
				pendingSep = tok.Text
			}
		}
	}
	paramsList := b.paramDecls(paramsNode)
	if len(chain) == 0 {
		fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, nil, paramsNode, paramsList)
		b.buildFunctionBody(body, fscope, currentFunc)
		return
	}
	var target *Binding
	isMethod := false
	if len(chain) == 1 {
		tok := b.token(chain[0].nameTok)
		if tok.Kind != lexer.TokenIdentifier {
			return
		}
		if local := b.resolveLocal(scope, tok.Text, tok.Span.Start); local != nil {
			target = local
		} else {
			target = b.ensureGlobal(tok.Text)
			target.IsGlobal = true
			b.addDefinitionSite(target, tok.Span)
			target.Kind = BindFunction
			if target.QualifiedName == "" {
				target.QualifiedName = tok.Text
			}
			if target.NameSpan.Start == target.NameSpan.End {
				target.NameSpan = tok.Span
			}
			if target.FullSpan.Start == target.FullSpan.End {
				target.FullSpan = stmt.Span
			}
			if target.Outline == nil && b.funcDepth == 0 {
				target.Outline = &OutlineDecl{FullSpan: stmt.Span, SelectionSpan: tok.Span, AllowTopLevel: true}
			}
		}
		// A simple `function name()` statement assigns to the resolved target
		// just like an assignment; local targets therefore count as writes.
		b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: target, write: true})
	} else {
		// Resolve base component, then create/merge static member chain.
		baseTok := b.token(chain[0].nameTok)
		if baseTok.Kind != lexer.TokenIdentifier {
			return
		}
		base := b.resolveLocal(scope, baseTok.Text, baseTok.Span.Start)
		if base == nil {
			base = b.ensureGlobalForMemberBase(baseTok.Text, baseTok.Span)
		}
		if base == nil {
			// Catalog built-ins cannot own static members, but the declaration
			// body still has lexical parameters and the base token is a reference.
			b.pending = append(b.pending, pendingRef{
				kind: pName, flatSpan: baseTok.Span, name: baseTok.Text, scope: scope, atOffset: baseTok.Span.Start,
			})
			fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, nil, paramsNode, paramsList)
			b.buildFunctionBody(body, fscope, currentFunc)
			return
		}
		if baseTok.Span.Start != baseTok.Span.End && base.QualifiedName == "" {
			base.QualifiedName = baseTok.Text
		}
		if base.NameSpan.Start == base.NameSpan.End {
			base.NameSpan = baseTok.Span
		}
		b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: baseTok.Span, name: baseTok.Text, binding: base, read: true})
		owner := base
		allowTop := b.memberAllowTop(base)
		for i := 1; i < len(chain); i++ {
			seg := chain[i]
			tok := b.token(seg.nameTok)
			if tok.Kind != lexer.TokenIdentifier {
				owner = nil
				break
			}
			if i < len(chain)-1 {
				// Intermediate table segment.
				member := b.mergeMember(owner, tok.Text, tok.Span, stmt.Span, BindTableMember, nil, allowTop)
				if member == nil {
					owner = nil
					break
				}
				b.memberSetFor(member)
				b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: member, read: true})
				owner = member
				continue
			}
			isMethod = seg.sep == ":"
			kind := BindFunction
			if isMethod {
				kind = BindMethod
			}
			member := b.mergeMember(owner, tok.Text, tok.Span, stmt.Span, kind, doc, allowTop)
			if member != nil {
				if isMethod {
					member.Kind = BindMethod
					member.IsMethod = true
				} else {
					member.Kind = BindFunction
					member.IsMethod = false
				}
				member.IsFunction = true
				if member.Doc == nil {
					member.Doc = doc
				}
				b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: member, write: true})
			}
			target = member
		}
	}
	if target == nil {
		fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, nil, paramsNode, paramsList)
		b.buildFunctionBody(body, fscope, currentFunc)
		return
	}
	target.IsFunction = true
	target.MemberSet = nil
	target.recordMemberSet(stmt.Span.End, nil)
	if isMethod {
		target.Kind = BindMethod
		target.IsMethod = true
	} else if len(chain) == 1 {
		b.setFunctionValueKind(target)
		target.IsMethod = false
	}
	if target.Doc == nil {
		target.Doc = doc
	}
	b.applyDoc(target, doc)
	allowTop := b.funcDepth == 0
	if len(chain) > 1 {
		allowTop = b.memberAllowTop(target.Owner)
	}
	parentFunc := currentFunc
	if parentFunc != nil && parentFunc.Outline == nil {
		parentFunc = nil
	}
	if allowTop || parentFunc != nil {
		declSelection := target.NameSpan
		if len(chain) > 0 {
			declSelection = b.token(chain[len(chain)-1].nameTok).Span
		}
		var parentOwner *Binding
		if allowTop && len(chain) > 1 {
			parentOwner = b.outlineOwnerFor(target.Owner)
		}
		decl := &OutlineDecl{
			FullSpan: stmt.Span, SelectionSpan: declSelection,
			ParentFunc: parentFunc, ParentOwner: parentOwner, AllowTopLevel: allowTop,
		}
		b.addExtraOutline(target, decl)
		b.setOutlineDeclParent(target, decl.FullSpan, decl.SelectionSpan, parentFunc, parentOwner)
	}
	if len(chain) == 1 {
		tok := b.token(chain[0].nameTok)
		if target.NameSpan.Start == target.NameSpan.End {
			target.NameSpan = tok.Span
		}
	}
	fscope := b.funcScope(b.blockInteriorSpan(body, stmt), scope, target, paramsNode, paramsList)
	target.DeclSnippet = "function " + chainName(b, chain) + "(" + paramDisplay(target.Params, target.Vararg) + ")"
	target.recordFunctionState(stmt.Span.End)
	b.buildFunctionBody(body, fscope, target)
}

func chainName(b *builder, chain []chainPart) string {
	var sb strings.Builder
	for i, c := range chain {
		if i > 0 {
			sb.WriteString(c.sep)
		}
		sb.WriteString(b.token(c.nameTok).Text)
	}
	return sb.String()
}

func (b *builder) buildAssign(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	doc := b.docForNode(stmt)
	var targets []*parser.Node
	var rhs []*parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if !seenEq {
				targets = append(targets, part.Node)
			} else {
				rhs = append(rhs, part.Node)
			}
			continue
		}
		if part.Token >= 0 {
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenOperator && tok.Text == "=" {
				seenEq = true
			}
		}
	}
	targetBindings := make([]*Binding, len(targets))
	for i, target := range targets {
		targetBindings[i] = b.assignTarget(target, stmt, scope, currentFunc, doc)
	}
	for i, r := range rhs {
		var bind *Binding
		if i < len(targetBindings) {
			bind = targetBindings[i]
		}
		b.evalAssignedValue(r, bind, scope, currentFunc, stmt.Span.End)
		if bind != nil {
			bind.setStringAt(stmt.Span.End, isStringLiteralNode(r))
		}
	}
	for i := len(rhs); i < len(targetBindings); i++ {
		if bind := targetBindings[i]; bind != nil {
			b.markNonTableValue(bind, stmt.Span.End)
			bind.setStringAt(stmt.Span.End, false)
		}
	}
}

func (b *builder) buildCompoundAssign(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	doc := b.docForNode(stmt)
	var target *parser.Node
	var rhs *parser.Node
	children := stmt.Children()
	if len(children) > 0 {
		target = children[0]
	}
	for i := 1; i < len(children); i++ {
		rhs = children[i]
	}
	bind := b.assignTargetMode(target, stmt, scope, currentFunc, doc, true)
	if rhs != nil {
		b.evalExpr(rhs, scope, currentFunc)
	}
	if bind != nil {
		b.markNonTableValue(bind, stmt.Span.End)
		bind.setStringAt(stmt.Span.End, false)
	}
}

func (b *builder) assignTarget(target *parser.Node, stmt *parser.Node, scope *Scope, currentFunc *Binding, doc *luacats.DocBlock) *Binding {
	return b.assignTargetMode(target, stmt, scope, currentFunc, doc, false)
}

func (b *builder) assignTargetMode(target *parser.Node, stmt *parser.Node, scope *Scope, currentFunc *Binding, doc *luacats.DocBlock, compound bool) *Binding {
	if target == nil {
		return nil
	}
	switch target.Kind {
	case parser.NodeNameExpr:
		toks := target.Tokens()
		if len(toks) == 0 {
			return nil
		}
		tok := b.token(toks[0])
		if tok.Kind != lexer.TokenIdentifier {
			return nil
		}
		var bind *Binding
		if local := b.resolveLocal(scope, tok.Text, tok.Span.Start); local != nil {
			bind = local
		} else {
			bind = b.ensureGlobal(tok.Text)
			bind.IsGlobal = true
			if bind.QualifiedName == "" {
				bind.QualifiedName = tok.Text
			}
			b.addDefinitionSite(bind, tok.Span)
			if bind.NameSpan.Start == bind.NameSpan.End {
				bind.NameSpan = tok.Span
			}
			if docDeclaresType(doc, bind.Name) {
				if tb := b.idx.Types[bind.Name]; tb != nil {
					bind.OutlineAnchor = tb
				}
			} else if b.funcDepth == 0 && bind.OutlineAnchor == nil {
				b.addExtraOutline(bind, &OutlineDecl{FullSpan: stmt.Span, SelectionSpan: tok.Span, AllowTopLevel: true})
			}
		}
		b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: bind, read: compound, write: true})
		if bind.Doc == nil {
			b.applyDoc(bind, doc)
		}
		bind.FullSpan = stmt.Span
		return bind
	case parser.NodeFieldExpr, parser.NodeIndexExpr:
		return b.assignFieldChainTarget(target, stmt, scope, currentFunc, doc, compound)
	default:
		b.evalExpr(target, scope, currentFunc)
		return nil
	}
}

type targetSegment struct {
	name    string
	span    source.Span // selection span
	hasName bool
	dynamic bool
	node    *parser.Node // index expression for dynamic keys
}

func (b *builder) flattenTargetChain(n *parser.Node) (*parser.Node, []targetSegment, bool) {
	if n == nil {
		return nil, nil, false
	}
	switch n.Kind {
	case parser.NodeNameExpr:
		return n, nil, true
	case parser.NodeFieldExpr:
		children := n.Children()
		if len(children) == 0 {
			return nil, nil, false
		}
		base, segs, ok := b.flattenTargetChain(children[0])
		if !ok {
			return nil, nil, false
		}
		var fieldTokIdx = -1
		for _, part := range n.Parts {
			if part.Token >= 0 {
				tok := b.token(part.Token)
				if tok.Kind == lexer.TokenIdentifier {
					fieldTokIdx = part.Token
				}
			}
		}
		if fieldTokIdx < 0 {
			return nil, nil, false
		}
		tok := b.token(fieldTokIdx)
		segs = append(segs, targetSegment{name: tok.Text, span: tok.Span, hasName: true})
		return base, segs, true
	case parser.NodeIndexExpr:
		children := n.Children()
		if len(children) < 2 {
			return nil, nil, false
		}
		base, segs, ok := b.flattenTargetChain(children[0])
		if !ok {
			return nil, nil, false
		}
		keyNode := children[1]
		if name, span, ok := b.resolveStaticStringNode(keyNode); ok {
			segs = append(segs, targetSegment{name: name, span: span, hasName: true})
			return base, segs, true
		}
		segs = append(segs, targetSegment{dynamic: true, node: keyNode})
		return base, segs, true
	default:
		return nil, nil, false
	}
}

func (b *builder) resolveStaticStringNode(n *parser.Node) (string, source.Span, bool) {
	if n == nil || (n.Kind != parser.NodeStringExpr && n.Kind != parser.NodeLongStringExpr) {
		return "", source.Span{}, false
	}
	toks := n.Tokens()
	if len(toks) == 0 {
		return "", source.Span{}, false
	}
	tok := b.token(toks[0])
	return stringTokenContent(tok)
}

func stringTokenContent(tok lexer.Token) (string, source.Span, bool) {
	if tok.Kind == lexer.TokenString && len(tok.Text) >= 2 {
		quote := tok.Text[0]
		if tok.Text[len(tok.Text)-1] != quote || tok.Invalid {
			return "", source.Span{}, false
		}
		inner := tok.Text[1 : len(tok.Text)-1]
		// Decode simple escapes; static member keys in practice are plain.
		inner = strings.ReplaceAll(inner, "\\\"", "\"")
		inner = strings.ReplaceAll(inner, "\\'", "'")
		inner = strings.ReplaceAll(inner, "\\\\", "\\")
		if inner == "" {
			return "", source.Span{}, false
		}
		return inner, source.Span{Start: tok.Span.Start + 1, End: tok.Span.End - 1}, true
	}
	if tok.Kind == lexer.TokenLongString && !tok.Invalid && len(tok.Text) >= 4 {
		i := 1
		for i < len(tok.Text) && tok.Text[i] == '=' {
			i++
		}
		if i < len(tok.Text) && tok.Text[i] == '[' {
			openLen := i + 1
			closeLen := openLen
			if len(tok.Text) >= openLen+closeLen {
				close := "]" + strings.Repeat("=", openLen-2) + "]"
				if strings.HasSuffix(tok.Text, close) {
					inner := tok.Text[openLen : len(tok.Text)-closeLen]
					if inner == "" {
						return "", source.Span{}, false
					}
					return inner, source.Span{Start: tok.Span.Start + openLen, End: tok.Span.End - closeLen}, true
				}
			}
		}
	}
	return "", source.Span{}, false
}

func (b *builder) assignFieldChainTarget(target *parser.Node, stmt *parser.Node, scope *Scope, currentFunc *Binding, doc *luacats.DocBlock, compound bool) *Binding {
	baseNode, segs, ok := b.flattenTargetChain(target)
	if !ok || baseNode == nil || baseNode.Kind != parser.NodeNameExpr {
		b.evalExpr(target, scope, currentFunc)
		return nil
	}
	baseToks := baseNode.Tokens()
	if len(baseToks) == 0 {
		return nil
	}
	baseTok := b.token(baseToks[0])
	if baseTok.Kind != lexer.TokenIdentifier {
		return nil
	}
	base := b.resolveLocal(scope, baseTok.Text, baseTok.Span.Start)
	if base == nil {
		base = b.ensureGlobalForMemberBase(baseTok.Text, baseTok.Span)
	}
	if base == nil {
		b.pending = append(b.pending, pendingRef{
			kind: pName, flatSpan: baseTok.Span, name: baseTok.Text, scope: scope, atOffset: baseTok.Span.Start,
		})
		for _, seg := range segs {
			if seg.dynamic && seg.node != nil {
				b.evalExpr(seg.node, scope, currentFunc)
			}
		}
		return nil
	}
	if base.QualifiedName == "" {
		base.QualifiedName = baseTok.Text
	}
	if base.NameSpan.Start == base.NameSpan.End {
		base.NameSpan = baseTok.Span
	}
	// The base of a field-chain target is always read; only the final field
	// target is written.
	b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: baseTok.Span, name: baseTok.Text, binding: base, read: true})
	owner := base
	var final *Binding
	dynamic := false
	allowTop := b.memberAllowTop(base)
	for i := 0; i < len(segs); i++ {
		seg := segs[i]
		if seg.dynamic {
			if seg.node != nil {
				b.evalExpr(seg.node, scope, currentFunc)
			}
			owner = nil
			final = nil
			dynamic = true
			continue
		}
		if dynamic || owner == nil {
			continue
		}
		if seg.name == "" {
			return nil
		}
		kind := BindTableMember
		var segDoc *luacats.DocBlock
		if i == len(segs)-1 {
			segDoc = doc
		}
		member := b.mergeMember(owner, seg.name, seg.span, stmt.Span, kind, segDoc, allowTop)
		if member == nil {
			return nil
		}
		if i < len(segs)-1 {
			b.memberSetFor(member)
		}
		if seg.span.Start != seg.span.End {
			ref := pendingRef{kind: pDirect, flatSpan: seg.span, name: seg.name, binding: member, read: true}
			if i == len(segs)-1 {
				ref.read = compound
				ref.write = true
			}
			b.pending = append(b.pending, ref)
		}
		if segDoc != nil {
			b.applyDoc(member, segDoc)
		}
		owner = member
		final = member
	}
	if dynamic {
		return nil
	}
	if final != nil {
		final.FullSpan = stmt.Span
	}
	return final
}

func (b *builder) hasNonCatalogGlobal(name string) bool {
	if b == nil || b.u == nil || b.u.TypeEnv == nil {
		return false
	}
	gd := b.u.TypeEnv.LookupGlobal(name)
	return gd != nil && gd.Layer != types.LayerCatalog
}

func (b *builder) isIdentifierSpan(span source.Span) bool {
	if span.Start < 0 || span.End > len(b.flat) || span.Start >= span.End {
		return false
	}
	// Heuristic: a plain identifier has identifier-only bytes (string-key spans
	// are identical content but we only record refs for identifier field tokens
	// separately); check that no quote byte delimits the span in the source.
	if span.Start > 0 {
		prev := b.flat[span.Start-1]
		if prev == '"' || prev == '\'' || prev == '[' {
			return false
		}
	}
	return true
}

// setFunctionValueKind updates the value-kind of target for a function-valued
// assignment without erasing declaration-category kinds (local, parameter,
// loop-variable). BaseKind remains the declaration category in all cases.
func (b *builder) setFunctionValueKind(target *Binding) {
	if target == nil {
		return
	}
	switch target.BaseKind {
	case BindLocal, BindParameter, BindLoopVariable:
		// Preserve declaration category Kind.
	default:
		target.Kind = BindFunction
	}
}

func (b *builder) evalAssignedValue(n *parser.Node, target *Binding, scope *Scope, currentFunc *Binding, offset int) {
	if n == nil {
		return
	}
	switch n.Kind {
	case parser.NodeTableExpr:
		if target != nil {
			b.clearFunctionMetadata(target)
			target.recordFunctionState(offset)
			if target.IsGlobal {
				b.memberSetFor(target)
			} else {
				target.MemberSet = &MemberSet{Known: true, Members: map[string]*Binding{}}
			}
			b.evalTableExpr(n, scope, currentFunc, target)
			target.recordMemberSet(offset, target.MemberSet)
		} else {
			b.evalTableExpr(n, scope, currentFunc, nil)
		}
	case parser.NodeFunctionExpr:
		if target != nil {
			target.MemberSet = nil
			target.recordMemberSet(offset, nil)
			b.evalFunctionExpr(n, scope, currentFunc, target)
			target.recordFunctionState(offset)
		} else {
			b.evalFunctionExpr(n, scope, currentFunc, nil)
		}
	default:
		if target != nil {
			b.markNonTableValue(target, offset)
		}
		b.evalExpr(n, scope, currentFunc)
	}
}

func (b *builder) evalTableExpr(expr *parser.Node, scope *Scope, currentFunc *Binding, owner *Binding) {
	if expr == nil {
		return
	}
	for _, field := range expr.Children() {
		if field.Kind != parser.NodeTableField {
			continue
		}
		var keyName string
		var keySpan source.Span
		var keyTokenIdx = -1
		var valueNode *parser.Node
		// Identifier-keyed field: [Token identifier, Token '=', Node value].
		if len(field.Parts) >= 3 && field.Parts[0].Token >= 0 && field.Parts[1].Token >= 0 {
			t0 := b.token(field.Parts[0].Token)
			t1 := b.token(field.Parts[1].Token)
			if t0.Kind == lexer.TokenIdentifier && t1.Kind == lexer.TokenOperator && t1.Text == "=" {
				keyName = t0.Text
				keySpan = t0.Span
				keyTokenIdx = field.Parts[0].Token
				for _, part := range field.Parts[2:] {
					if part.Node != nil {
						valueNode = part.Node
						break
					}
				}
			}
		}
		// Bracket string-keyed field: [Token '[', Node key, Token ']', Token '=', Node value].
		if keyName == "" && len(field.Parts) >= 5 {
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
				if name, span, ok := b.resolveStaticStringNode(keyNode); ok {
					keyName = name
					keySpan = span
					// Use first token of field as doc-attachment anchor.
					keyTokenIdx = b.firstTokenIdx(field)
				}
			}
		}
		if keyName == "" {
			// Array-style field value expression.
			for _, part := range field.Parts {
				if part.Node != nil {
					b.evalExpr(part.Node, scope, currentFunc)
				}
			}
			continue
		}
		var doc *luacats.DocBlock
		if keyTokenIdx >= 0 {
			doc = b.docForTokenIdx(keyTokenIdx)
		}
		var member *Binding
		if owner != nil {
			member = b.mergeMember(owner, keyName, keySpan, field.Span, BindTableMember, doc, b.memberAllowTop(owner))
			if member != nil {
				if doc != nil {
					b.applyDoc(member, doc)
				}
				if keySpan.Start != keySpan.End {
					b.pending = append(b.pending, pendingRef{
						kind: pDirect, flatSpan: keySpan, name: keyName, binding: member,
					})
				}
			}
		}
		if valueNode != nil {
			if member != nil {
				b.evalAssignedValue(valueNode, member, scope, currentFunc, field.Span.End)
				member.setStringAt(field.Span.End, isStringLiteralNode(valueNode))
			} else {
				b.evalAssignedValue(valueNode, nil, scope, currentFunc, field.Span.End)
			}
		}
	}
}

func (b *builder) evalFunctionExpr(expr *parser.Node, scope *Scope, currentFunc *Binding, target *Binding) {
	var paramsNode, body *parser.Node
	for _, child := range expr.Children() {
		switch child.Kind {
		case parser.NodeFunctionParams:
			paramsNode = child
		case parser.NodeBlock:
			if body == nil {
				body = child
			}
		}
	}
	if target != nil {
		target.IsFunction = true
		b.setFunctionValueKind(target)
		target.IsMethod = false
	}
	paramsList := b.paramDecls(paramsNode)
	fscope := b.funcScope(b.blockInteriorSpan(body, expr), scope, target, paramsNode, paramsList)
	if target != nil {
		target.DeclSnippet = target.Name + "(" + paramDisplay(target.Params, target.Vararg) + ")"
	}
	nextFunc := currentFunc
	if target != nil && target.Outline != nil {
		nextFunc = target
	}
	b.buildFunctionBody(body, fscope, nextFunc)
}

func isStringLiteralNode(n *parser.Node) bool {
	return n != nil && (n.Kind == parser.NodeStringExpr || n.Kind == parser.NodeLongStringExpr)
}

// --- expression traversal ---

func (b *builder) evalExpr(expr *parser.Node, scope *Scope, currentFunc *Binding) {
	if expr == nil {
		return
	}
	switch expr.Kind {
	case parser.NodeNameExpr:
		toks := expr.Tokens()
		if len(toks) == 0 {
			return
		}
		tok := b.token(toks[0])
		if tok.Kind != lexer.TokenIdentifier {
			return
		}
		b.pending = append(b.pending, pendingRef{
			kind: pName, flatSpan: tok.Span, name: tok.Text, scope: scope, atOffset: tok.Span.Start,
		})
	case parser.NodeStringExpr, parser.NodeLongStringExpr, parser.NodeNumberExpr,
		parser.NodeNilExpr, parser.NodeTrueExpr, parser.NodeFalseExpr, parser.NodeVarargExpr,
		parser.NodeMissingToken:
		// No references.
	case parser.NodeParenExpr:
		for _, child := range expr.Children() {
			b.evalExpr(child, scope, currentFunc)
			break
		}
	case parser.NodeUnaryExpr, parser.NodeBinaryExpr, parser.NodePrintShorthandExpr:
		for _, child := range expr.Children() {
			b.evalExpr(child, scope, currentFunc)
		}
	case parser.NodeTableExpr:
		b.evalTableExpr(expr, scope, currentFunc, nil)
	case parser.NodeFunctionExpr:
		b.evalFunctionExpr(expr, scope, currentFunc, nil)
	case parser.NodeFieldExpr:
		children := expr.Children()
		if len(children) == 0 {
			return
		}
		base := children[0]
		b.evalExpr(base, scope, currentFunc)
		var fieldTokIdx = -1
		for _, part := range expr.Parts {
			if part.Token >= 0 {
				tok := b.token(part.Token)
				if tok.Kind == lexer.TokenIdentifier {
					fieldTokIdx = part.Token
				}
			}
		}
		if fieldTokIdx >= 0 {
			tok := b.token(fieldTokIdx)
			b.pending = append(b.pending, pendingRef{
				kind: pField, flatSpan: tok.Span, name: tok.Text, scope: scope,
				baseNode: base, atOffset: base.Span.Start,
			})
		}
	case parser.NodeIndexExpr:
		children := expr.Children()
		if len(children) > 0 {
			b.evalExpr(children[0], scope, currentFunc)
		}
		if len(children) > 1 {
			b.evalExpr(children[1], scope, currentFunc)
			if name, span, ok := b.resolveStaticStringNode(children[1]); ok && span.Start != span.End {
				b.pending = append(b.pending, pendingRef{
					kind: pField, flatSpan: span, name: name, scope: scope,
					baseNode: children[0], atOffset: children[0].Span.Start,
				})
			}
		}
	case parser.NodeCallExpr:
		for _, child := range expr.Children() {
			b.evalExpr(child, scope, currentFunc)
		}
	case parser.NodeMethodCallExpr:
		children := expr.Children()
		if len(children) == 0 {
			return
		}
		base := children[0]
		b.evalExpr(base, scope, currentFunc)
		var methodTokIdx = -1
		seenColon := false
		for _, part := range expr.Parts {
			if part.Node != nil {
				continue
			}
			if part.Token < 0 {
				continue
			}
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenOperator && tok.Text == ":" {
				seenColon = true
				continue
			}
			if seenColon && tok.Kind == lexer.TokenIdentifier {
				methodTokIdx = part.Token
				break
			}
		}
		if methodTokIdx >= 0 {
			tok := b.token(methodTokIdx)
			b.pending = append(b.pending, pendingRef{
				kind: pMethod, flatSpan: tok.Span, name: tok.Text, scope: scope,
				baseNode: base, atOffset: base.Span.Start,
			})
		}
		// Traverse argument expression nodes (skip base).
		for _, child := range children[1:] {
			b.evalExpr(child, scope, currentFunc)
		}
	case parser.NodeError:
		b.walkErrorExprs(expr, scope, currentFunc)
	}
}

func (b *builder) buildIf(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	parts := stmt.Parts
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeBlock:
				cs := b.childScope(part.Node, scope, stmt)
				b.buildBlock(part.Node, cs, currentFunc)
			default:
				b.evalExpr(part.Node, scope, currentFunc)
			}
		}
	}
}

func (b *builder) buildWhile(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	for _, part := range stmt.Parts {
		if part.Node == nil {
			continue
		}
		if part.Node.Kind == parser.NodeBlock {
			cs := b.childScope(part.Node, scope, stmt)
			b.buildBlock(part.Node, cs, currentFunc)
		} else {
			b.evalExpr(part.Node, scope, currentFunc)
		}
	}
}

func (b *builder) buildNumericFor(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	var varTokIdx = -1
	var body *parser.Node
	seenDo := false
	seenEquals := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeNameExpr:
				if varTokIdx < 0 && !seenEquals {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						varTokIdx = toks[0]
					}
				} else {
					b.evalExpr(part.Node, scope, currentFunc)
				}
			case parser.NodeBlock:
				if body == nil {
					body = part.Node
				}
			default:
				b.evalExpr(part.Node, scope, currentFunc)
			}
			continue
		}
		if part.Token >= 0 {
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenOperator && tok.Text == "=" {
				seenEquals = true
			}
			if tok.Kind == lexer.TokenKeyword && tok.Text == "do" {
				seenDo = true
			}
		}
		_ = seenDo
	}
	loopScope := b.addScope(scope, b.blockInteriorSpan(body, stmt))
	if varTokIdx >= 0 {
		tok := b.token(varTokIdx)
		if tok.Kind == lexer.TokenIdentifier {
			bind := b.newBinding(loopScope, BindLoopVariable, tok.Text, tok.Span, stmt.Span)
			bind.IsLocal = true
			bind.VisibleFrom = loopScope.Span.Start
			b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: bind})
		}
	}
	b.buildBlock(body, loopScope, currentFunc)
}

func (b *builder) buildGenericFor(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
	var vars []int
	var exprs []*parser.Node
	var body *parser.Node
	seenIn := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeBlock:
				if body == nil {
					body = part.Node
				}
			case parser.NodeNameExpr:
				if !seenIn {
					toks := part.Node.Tokens()
					if len(toks) > 0 {
						vars = append(vars, toks[0])
					}
				} else {
					exprs = append(exprs, part.Node)
				}
			default:
				if seenIn {
					exprs = append(exprs, part.Node)
				}
			}
			continue
		}
		if part.Token >= 0 {
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenKeyword && tok.Text == "in" {
				seenIn = true
			}
		}
	}
	for _, e := range exprs {
		b.evalExpr(e, scope, currentFunc)
	}
	loopScope := b.addScope(scope, b.blockInteriorSpan(body, stmt))
	for _, vIdx := range vars {
		tok := b.token(vIdx)
		if tok.Kind == lexer.TokenIdentifier {
			bind := b.newBinding(loopScope, BindLoopVariable, tok.Text, tok.Span, stmt.Span)
			bind.IsLocal = true
			bind.VisibleFrom = loopScope.Span.Start
			b.pending = append(b.pending, pendingRef{kind: pDirect, flatSpan: tok.Span, name: tok.Text, binding: bind})
		}
	}
	b.buildBlock(body, loopScope, currentFunc)
}

func (b *builder) buildRepeat(stmt *parser.Node, scope *Scope, currentFunc *Binding) {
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
		if part.Token >= 0 {
			tok := b.token(part.Token)
			if tok.Kind == lexer.TokenKeyword && tok.Text == "until" {
				seenUntil = true
			}
		}
	}
	scopeSpan := b.blockInteriorSpan(body, stmt)
	if cond != nil && cond.Span.End > scopeSpan.End {
		scopeSpan.End = cond.Span.End
	}
	if stmt.Span.End > scopeSpan.End {
		scopeSpan.End = stmt.Span.End
	}
	repeatScope := b.addScope(scope, scopeSpan)
	b.buildBlock(body, repeatScope, currentFunc)
	if cond != nil {
		b.evalExpr(cond, repeatScope, currentFunc)
	}
}

// --- final resolution ---

func (b *builder) resolvePending() {
	b.idx.Refs = make([]Ref, 0, len(b.pending))
	for _, pr := range b.pending {
		switch pr.kind {
		case pDirect:
			b.idx.Refs = append(b.idx.Refs, Ref{
				FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefName, Binding: pr.binding, Builtin: pr.builtin, InDoc: pr.inDoc, Read: pr.read, Write: pr.write,
			})
		case pName:
			bind := b.resolveLocal(pr.scope, pr.name, pr.atOffset)
			var builtin *catalog.Entry
			if bind == nil {
				if g, ok := b.idx.Globals[pr.name]; ok {
					bind = g
				} else if e := b.catalog.Lookup(pr.name); e != nil && (e.Kind == catalog.KindFunction || e.Kind == catalog.KindCallback) && !b.hasNonCatalogGlobal(pr.name) {
					builtin = e
				}
			}
			if bind != nil || builtin != nil {
				b.idx.Refs = append(b.idx.Refs, Ref{
					FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefName, Binding: bind, Builtin: builtin, Read: true,
				})
			}
		case pField:
			receiver, isString, ok := b.resolveReceiver(pr.baseNode, pr.scope, pr.atOffset)
			if !ok {
				continue
			}
			if isString || receiver == nil {
				continue
			}
			if mset := receiver.memberSetAt(pr.atOffset); mset != nil {
				if member := mset.Members[pr.name]; member != nil {
					b.idx.Refs = append(b.idx.Refs, Ref{
						FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefField, Binding: member, Read: true,
					})
				}
			}
		case pMethod:
			receiver, isString, ok := b.resolveReceiver(pr.baseNode, pr.scope, pr.atOffset)
			if !ok {
				continue
			}
			if isString {
				if e := b.catalog.LookupStringMethod(pr.name); e != nil {
					b.idx.Refs = append(b.idx.Refs, Ref{
						FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefMethod, Builtin: e, Read: true,
					})
				}
				continue
			}
			if receiver != nil {
				if mset := receiver.memberSetAt(pr.atOffset); mset != nil {
					if member := mset.Members[pr.name]; member != nil {
						b.idx.Refs = append(b.idx.Refs, Ref{
							FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefMethod, Binding: member, Read: true,
						})
					}
				}
			}
		case pType:
			var bind *Binding
			var builtin *catalog.Entry
			var decls []SourceLocation
			if t, ok := b.idx.Types[pr.name]; ok {
				bind = t
			} else if b.u.TypeEnv != nil && func() bool {
				kind, _, origin, uri, ok := b.u.TypeEnv.LookupUserTypeDecl(pr.name)
				if !ok || kind == "" {
					return false
				}
				if uri != "" {
					decls = append(decls, SourceLocation{URI: uri, Span: origin})
				} else if origin.Start != 0 || origin.End != 0 {
					if loc, ok := b.locForFlatSpan(origin); ok {
						decls = append(decls, loc)
					}
				}
				return true
			}() {
				bind = nil
			} else if e := b.catalog.Lookup(pr.name); e != nil && (e.Kind == catalog.KindAlias || e.Kind == catalog.KindClass || e.Kind == catalog.KindEnum) {
				builtin = e
			}
			if bind != nil || builtin != nil || len(decls) > 0 {
				b.idx.Refs = append(b.idx.Refs, Ref{
					FlatSpan: pr.flatSpan, Name: pr.name, Kind: RefType, Binding: bind, Builtin: builtin, InDoc: true, Read: true, Decls: decls,
				})
			}
		}
	}
}

func (b *builder) resolveReceiver(node *parser.Node, scope *Scope, atOffset int) (*Binding, bool, bool) {
	if node == nil {
		return nil, false, false
	}
	switch node.Kind {
	case parser.NodeNameExpr:
		toks := node.Tokens()
		if len(toks) == 0 {
			return nil, false, false
		}
		tok := b.token(toks[0])
		if tok.Kind != lexer.TokenIdentifier {
			return nil, false, false
		}
		bind := b.resolveLocal(scope, tok.Text, tok.Span.Start)
		if bind == nil {
			if g, ok := b.idx.Globals[tok.Text]; ok {
				bind = g
			} else if e := b.catalog.Lookup(tok.Text); e != nil && (e.Kind == catalog.KindFunction || e.Kind == catalog.KindCallback) {
				return nil, false, false
			}
		}
		if bind == nil {
			return nil, false, false
		}
		if bind.isStringAt(tok.Span.Start) {
			return bind, true, true
		}
		return bind, false, true
	case parser.NodeParenExpr:
		for _, child := range node.Children() {
			return b.resolveReceiver(child, scope, atOffset)
		}
		return nil, false, false
	case parser.NodeStringExpr, parser.NodeLongStringExpr:
		return nil, true, true
	case parser.NodeFieldExpr:
		children := node.Children()
		if len(children) == 0 {
			return nil, false, false
		}
		base, isString, ok := b.resolveReceiver(children[0], scope, atOffset)
		if !ok || isString || base == nil {
			return nil, isString, ok
		}
		var fieldTokIdx = -1
		for _, part := range node.Parts {
			if part.Token >= 0 {
				tok := b.token(part.Token)
				if tok.Kind == lexer.TokenIdentifier {
					fieldTokIdx = part.Token
				}
			}
		}
		mset := base.memberSetAt(atOffset)
		if fieldTokIdx < 0 || mset == nil {
			return nil, false, false
		}
		member := mset.Members[b.token(fieldTokIdx).Text]
		if member == nil {
			return nil, false, false
		}
		if member.isStringAt(atOffset) {
			return member, true, true
		}
		return member, false, true
	case parser.NodeIndexExpr:
		children := node.Children()
		if len(children) < 2 {
			return nil, false, false
		}
		base, isString, ok := b.resolveReceiver(children[0], scope, atOffset)
		if !ok || isString || base == nil {
			return nil, isString, ok
		}
		mset := base.memberSetAt(atOffset)
		if mset == nil {
			return nil, false, false
		}
		name, _, ok := b.resolveStaticStringNode(children[1])
		if !ok {
			return nil, false, false
		}
		member := mset.Members[name]
		if member == nil {
			return nil, false, false
		}
		if member.isStringAt(atOffset) {
			return member, true, true
		}
		return member, false, true
	default:
		return nil, false, false
	}
}

// --- outline construction ---

func (b *builder) buildOutline() {
	var all []*OutlineSymbol
	for _, bind := range b.idx.Bindings {
		var decls []*OutlineDecl
		if bind.Outline != nil {
			decls = append(decls, bind.Outline)
		}
		decls = append(decls, bind.ExtraDecls...)
		for _, decl := range decls {
			if decl == nil {
				continue
			}
			all = append(all, b.outlineForBindingDecl(bind, decl))
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].FlatStart != all[j].FlatStart {
			return all[i].FlatStart < all[j].FlatStart
		}
		if all[i].Order != all[j].Order {
			return all[i].Order < all[j].Order
		}
		return all[i].Name < all[j].Name
	})
	b.idx.OutlineAll = all
}

func (b *builder) outlineForBindingDecl(bind *Binding, decl *OutlineDecl) *OutlineSymbol {
	selLoc, ok := b.locForFlatSpan(decl.SelectionSpan)
	if !ok {
		selLoc, ok = b.locForFlatSpan(bind.NameSpan)
	}
	if !ok {
		selLoc = SourceLocation{URI: b.u.RootURI, Span: decl.SelectionSpan}
	}
	fullLoc, okFull := b.locForFlatSpan(decl.FullSpan)
	fullSpan := selLoc.Span
	if okFull && fullLoc.URI == selLoc.URI {
		fullSpan = fullLoc.Span
	}
	kind := decl.Kind
	if kind == "" {
		if bind.IsType {
			switch bind.TypeTag {
			case "class":
				kind = "class"
			case "enum":
				kind = "enum"
			case "alias":
				kind = "type"
			default:
				kind = "type"
			}
		} else {
			switch {
			case bind.IsMethod:
				kind = "method"
			case bind.IsFunction:
				kind = "function"
			case bind.Kind == BindTableMember:
				kind = "field"
			default:
				kind = "variable"
			}
		}
	}
	name := bind.Name
	if decl.ParentOwner == nil && decl.ParentFunc == nil {
		if bind.QualifiedName != "" {
			name = bind.QualifiedName
		}
	}
	parentBinding := decl.ParentOwner
	if parentBinding == nil {
		parentBinding = decl.ParentFunc
	}
	return &OutlineSymbol{
		Name: name, Detail: b.bindingDetail(bind), Kind: kind,
		URI: selLoc.URI, FullSpan: fullSpan, Selection: selLoc.Span,
		FlatStart: decl.SelectionSpan.Start, Binding: bind, Order: bind.Order + decl.SelectionSpan.Start,
		ParentBinding: parentBinding,
	}
}

func (b *builder) bindingDetail(bind *Binding) string {
	if bind == nil {
		return ""
	}
	if bind.IsFunction || bind.IsMethod {
		params := append([]string(nil), bind.Params...)
		return bind.Name + "(" + paramDisplay(params, bind.Vararg) + ")"
	}
	if bind.TypeAnnotation != "" {
		return bind.TypeAnnotation
	}
	switch bind.Kind {
	case BindLocal:
		return "local"
	case BindParameter:
		return "parameter"
	case BindLoopVariable:
		return "loop variable"
	case BindGlobal:
		return "global"
	case BindTableMember:
		return "field"
	case BindMethod:
		return "method"
	case BindFunction:
		return "function"
	case BindTypeName:
		return bind.TypeTag
	}
	return ""
}
