package analysis

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func (u *Unit) buildAnnotationItems(ctx annotationLineContext, block annotationDocBlock, flatOffset int) []CompletionItem {
	switch ctx.kind {
	case annotationCtxTag:
		return u.annotationTagItems(ctx, block)
	case annotationCtxParamName:
		return u.annotationParamItems(ctx, block)
	case annotationCtxFieldName:
		return u.annotationFieldItems(ctx, block)
	case annotationCtxCastName:
		return u.annotationCastItems(ctx, block, flatOffset)
	case annotationCtxType:
		return u.annotationTypeItems(ctx, block)
	case annotationCtxDiagnosticKind, annotationCtxDiagnosticCodes:
		return u.annotationDiagnosticItems(ctx)
	}
	return nil
}

func (u *Unit) annotationTagItems(ctx annotationLineContext, block annotationDocBlock) []CompletionItem {
	defs := luacats.SupportedTags()
	baseOrder := make(map[string]int, len(defs))
	for i, d := range defs {
		baseOrder[d.Name] = i
	}
	hasTag := map[string]bool{}
	if block.doc != nil {
		for _, tag := range block.doc.Tags {
			hasTag[tag.Name] = true
		}
	}
	isClassBlock := hasTag["class"] || hasTag["enum"]
	_, fnExpr := annotationFunctionTarget(u.Tree, block.targetNode)
	isFunctionTarget := fnExpr != nil ||
		(block.targetNode != nil && (block.targetNode.Kind == parser.NodeFunctionStmt || block.targetNode.Kind == parser.NodeLocalFunctionStmt))
	rank := func(name string) int {
		if isClassBlock {
			switch name {
			case "field":
				return 0
			case "class":
				return 1
			}
		} else if isFunctionTarget {
			switch name {
			case "param":
				return 0
			case "return":
				return 1
			case "overload":
				return 2
			case "generic":
				return 3
			case "vararg":
				return 4
			case "type":
				return 5
			}
		} else if block.targetNode == nil {
			switch name {
			case "cast":
				return 0
			case "diagnostic":
				return 1
			case "deprecated":
				return 2
			case "class":
				return 3
			case "alias":
				return 4
			case "enum":
				return 5
			case "type":
				return 6
			case "field":
				return 7
			}
		}
		return 20 + baseOrder[name]
	}
	var filtered []luacats.TagDefinition
	for _, d := range defs {
		if strings.HasPrefix(d.Name, ctx.prefix) {
			filtered = append(filtered, d)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		ri, rj := rank(filtered[i].Name), rank(filtered[j].Name)
		if ri != rj {
			return ri < rj
		}
		if baseOrder[filtered[i].Name] != baseOrder[filtered[j].Name] {
			return baseOrder[filtered[i].Name] < baseOrder[filtered[j].Name]
		}
		return filtered[i].Name < filtered[j].Name
	})
	items := make([]CompletionItem, 0, len(filtered))
	for i, d := range filtered {
		insert := "@" + d.Name
		if d.AcceptsArgs && !ctx.followedBySpace {
			insert += " "
		}
		doc := strings.TrimSpace(d.Summary)
		if doc != "" {
			doc += "\n\nSee [LuaCATS and Type System Specification](docs/specs/types.md) §3.2."
		}
		items = append(items, CompletionItem{
			Label: "@" + d.Name, Kind: "keyword", Detail: d.Syntax, Documentation: doc,
			SortText: fmt.Sprintf("01:%03d:%s", i, d.Name), FilterText: d.Name,
			InsertText: insert, InsertTextFormat: "plaintext",
		})
	}
	return items
}

func annotationDirectChild(n *parser.Node, kind parser.NodeKind) *parser.Node {
	if n == nil {
		return nil
	}
	for _, ch := range n.Children() {
		if ch.Kind == kind {
			return ch
		}
	}
	return nil
}

func annotationUnwrapParens(n *parser.Node) *parser.Node {
	for n != nil && n.Kind == parser.NodeParenExpr {
		ch := n.Children()
		if len(ch) == 0 {
			return nil
		}
		n = ch[0]
	}
	return n
}

func annotationRHSNodes(tree *parser.Tree, stmt *parser.Node) []*parser.Node {
	if stmt == nil || tree == nil {
		return nil
	}
	var out []*parser.Node
	seenEq := false
	for _, part := range stmt.Parts {
		if part.Node != nil {
			if seenEq {
				out = append(out, part.Node)
			}
			continue
		}
		if part.Token >= 0 && part.Token < len(tree.Tokens) {
			tok := tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenOperator && tok.Text == "=" {
				seenEq = true
			}
		}
	}
	return out
}

func annotationTableFieldValue(field *parser.Node) *parser.Node {
	if field == nil {
		return nil
	}
	for i := len(field.Parts) - 1; i >= 0; i-- {
		if field.Parts[i].Node != nil {
			return field.Parts[i].Node
		}
	}
	return nil
}

func annotationParamsFromNode(paramsNode *parser.Node, tree *parser.Tree) []string {
	if paramsNode == nil || tree == nil {
		return nil
	}
	var out []string
	for _, child := range paramsNode.Children() {
		if child.Kind != parser.NodeParam {
			continue
		}
		toks := child.Tokens()
		if len(toks) == 0 || toks[0] < 0 || toks[0] >= len(tree.Tokens) {
			continue
		}
		tok := tree.Tokens[toks[0]]
		if tok.Kind == lexer.TokenOperator && tok.Text == "..." {
			out = append(out, "...")
			continue
		}
		if tok.Text != "" {
			out = append(out, tok.Text)
		}
	}
	return out
}

func annotationFunctionTarget(tree *parser.Tree, node *parser.Node) ([]string, *parser.Node) {
	if tree == nil || node == nil {
		return nil, nil
	}
	switch node.Kind {
	case parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt:
		paramsNode := annotationDirectChild(node, parser.NodeFunctionParams)
		return annotationParamsFromNode(paramsNode, tree), nil
	case parser.NodeFunctionExpr:
		paramsNode := annotationDirectChild(node, parser.NodeFunctionParams)
		return annotationParamsFromNode(paramsNode, tree), node
	case parser.NodeAssignStmt, parser.NodeLocalDeclStmt:
		for _, rhs := range annotationRHSNodes(tree, node) {
			fn := annotationUnwrapParens(rhs)
			if fn != nil && fn.Kind == parser.NodeFunctionExpr {
				paramsNode := annotationDirectChild(fn, parser.NodeFunctionParams)
				return annotationParamsFromNode(paramsNode, tree), fn
			}
		}
	case parser.NodeTableField:
		fn := annotationUnwrapParens(annotationTableFieldValue(node))
		if fn != nil && fn.Kind == parser.NodeFunctionExpr {
			paramsNode := annotationDirectChild(fn, parser.NodeFunctionParams)
			return annotationParamsFromNode(paramsNode, tree), fn
		}
	case parser.NodeReturnStmt:
		for _, ch := range node.Children() {
			fn := annotationUnwrapParens(ch)
			if fn != nil && fn.Kind == parser.NodeFunctionExpr {
				paramsNode := annotationDirectChild(fn, parser.NodeFunctionParams)
				return annotationParamsFromNode(paramsNode, tree), fn
			}
		}
	}
	return nil, nil
}

func (u *Unit) annotationParamItems(ctx annotationLineContext, block annotationDocBlock) []CompletionItem {
	params, fnExpr := annotationFunctionTarget(u.Tree, block.targetNode)
	if len(params) == 0 {
		return nil
	}
	existing := map[string]bool{}
	if block.doc != nil {
		for _, tag := range block.doc.Tags {
			if tag.Line == block.currentLine || tag.Name != "param" {
				continue
			}
			if ann, err := luacats.ParseParamTag(tag); err == nil && ann.Name != "" {
				existing[ann.Name] = true
			}
		}
	}
	var paramTypes []*types.Type
	if fnExpr != nil && u.TypeInfo != nil {
		if ft := u.TypeInfo.ExprType(fnExpr); ft != nil && ft.Kind == types.KindFunction && ft.Func != nil && len(ft.Func.Sigs) > 0 {
			sig := ft.Func.Sigs[0]
			if len(sig.Params) >= len(params) {
				for i := range params {
					paramTypes = append(paramTypes, sig.Params[i].Type)
				}
			}
		}
	}
	items := make([]CompletionItem, 0, len(params))
	for i, name := range params {
		if existing[name] || !strings.HasPrefix(name, ctx.prefix) {
			continue
		}
		detail := "parameter"
		if i < len(paramTypes) && paramTypes[i] != nil && !paramTypes[i].IsAnyLike() {
			detail += ": " + paramTypes[i].String()
		}
		items = append(items, CompletionItem{
			Label: name, Kind: "variable", Detail: detail,
			SortText: fmt.Sprintf("01:%03d:%s", i, name), FilterText: name,
			InsertText: name, InsertTextFormat: "plaintext",
		})
	}
	return items
}

type annotationTableKey struct {
	name  string
	value *parser.Node
}

func annotationTableTarget(tree *parser.Tree, node *parser.Node) *parser.Node {
	if tree == nil || node == nil {
		return nil
	}
	switch node.Kind {
	case parser.NodeTableExpr:
		return node
	case parser.NodeAssignStmt, parser.NodeLocalDeclStmt:
		for _, rhs := range annotationRHSNodes(tree, node) {
			tab := annotationUnwrapParens(rhs)
			if tab != nil && tab.Kind == parser.NodeTableExpr {
				return tab
			}
		}
	case parser.NodeReturnStmt:
		for _, ch := range node.Children() {
			tab := annotationUnwrapParens(ch)
			if tab != nil && tab.Kind == parser.NodeTableExpr {
				return tab
			}
		}
	}
	return nil
}

func annotationTableKeys(u *Unit, tableNode *parser.Node) []annotationTableKey {
	if u == nil || u.Tree == nil || tableNode == nil {
		return nil
	}
	tokens := u.Tree.Tokens
	seen := map[string]bool{}
	var out []annotationTableKey
	add := func(name string, value *parser.Node) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, annotationTableKey{name: name, value: value})
	}
	for _, field := range tableNode.Children() {
		if field.Kind != parser.NodeTableField {
			continue
		}
		if len(field.Parts) >= 3 && field.Parts[0].Token >= 0 && field.Parts[1].Token >= 0 {
			t0 := tokens[field.Parts[0].Token]
			t1 := tokens[field.Parts[1].Token]
			if t0.Kind == lexer.TokenIdentifier && t1.Kind == lexer.TokenOperator && t1.Text == "=" {
				add(t0.Text, annotationTableFieldValue(field))
				continue
			}
		}
		if len(field.Parts) >= 5 && field.Parts[0].Token >= 0 && field.Parts[1].Node != nil {
			if tokens[field.Parts[0].Token].Text != "[" {
				continue
			}
			keyNode := field.Parts[1].Node
			if keyNode.Kind != parser.NodeStringExpr && keyNode.Kind != parser.NodeLongStringExpr {
				continue
			}
			ktoks := keyNode.Tokens()
			if len(ktoks) == 0 || ktoks[0] < 0 || ktoks[0] >= len(tokens) {
				continue
			}
			if name, ok := types.DecodeStringLiteral(tokens[ktoks[0]].Text); ok {
				add(name, annotationTableFieldValue(field))
			}
		}
	}
	return out
}

func (u *Unit) annotationFieldItems(ctx annotationLineContext, block annotationDocBlock) []CompletionItem {
	tableNode := annotationTableTarget(u.Tree, block.targetNode)
	if tableNode == nil {
		return nil
	}
	keys := annotationTableKeys(u, tableNode)
	if len(keys) == 0 {
		return nil
	}
	existing := map[string]bool{}
	if block.doc != nil {
		for _, tag := range block.doc.Tags {
			if tag.Line == block.currentLine || tag.Name != "field" {
				continue
			}
			if ann, err := luacats.ParseFieldTag(tag); err == nil && !ann.Indexer && ann.Name != "" {
				existing[ann.Name] = true
			}
		}
	}
	items := make([]CompletionItem, 0, len(keys))
	for i, key := range keys {
		if existing[key.name] || !strings.HasPrefix(key.name, ctx.prefix) {
			continue
		}
		detail := "table field"
		if u.TypeInfo != nil && key.value != nil {
			if t := u.TypeInfo.ExprType(key.value); t != nil && !t.IsAnyLike() {
				detail += ": " + types.Widen(t).String()
			}
		}
		items = append(items, CompletionItem{
			Label: key.name, Kind: "field", Detail: detail,
			SortText: fmt.Sprintf("01:%03d:%s", i, key.name), FilterText: key.name,
			InsertText: key.name, InsertTextFormat: "plaintext",
		})
	}
	return items
}

func annotationCastKindLabel(bind *Binding) string {
	if bind == nil {
		return "variable"
	}
	if bind.IsFunction || bind.IsMethod {
		return "function"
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
	default:
		return string(bind.Kind)
	}
}

func annotationBindingType(u *Unit, bind *Binding) string {
	if u == nil || u.TypeInfo == nil || bind == nil || bind.ImplicitSelf {
		return ""
	}
	if t := u.TypeInfo.BindingType(bind.NameSpan.Start); t != nil && !t.IsAnyLike() {
		return t.String()
	}
	if info := u.TypeInfo.TypeAt(bind.NameSpan.Start); info != nil && info.Type != nil && !info.Type.IsAnyLike() {
		return info.Type.String()
	}
	if bind.IsGlobal || bind.Kind == BindGlobal || bind.Kind == BindFunction {
		if t := u.TypeInfo.GlobalType(bind.Name); t != nil && !t.IsAnyLike() {
			return t.String()
		}
	}
	return ""
}

func (u *Unit) annotationCastItems(ctx annotationLineContext, block annotationDocBlock, flatOffset int) []CompletionItem {
	if u.Symbols == nil {
		return nil
	}
	idx := u.Symbols
	scope := idx.scopeAtOffset(flatOffset)
	if scope == nil {
		scope = idx.RootScope
	}
	type castCandidate struct {
		name   string
		kind   string
		detail string
		docs   string
		group  int
		seq    int
	}
	var candidates []castCandidate
	seen := map[string]bool{}
	localSeq := 0
	for s := scope; s != nil; s = s.Parent {
		best := map[string]*Binding{}
		for _, bind := range s.Bindings {
			if bind == nil || !bind.IsLocal || bind.IsType ||
				bind.Kind == BindTypeName || bind.Kind == BindAnnotationParam {
				continue
			}
			if bind.VisibleFrom < 0 || bind.VisibleFrom > flatOffset {
				continue
			}
			if prev := best[bind.Name]; prev == nil || bind.Order > prev.Order {
				best[bind.Name] = bind
			}
		}
		names := make([]string, 0, len(best))
		for name := range best {
			names = append(names, name)
		}
		sort.SliceStable(names, func(i, j int) bool {
			bi, bj := best[names[i]], best[names[j]]
			if bi.Order != bj.Order {
				return bi.Order < bj.Order
			}
			return names[i] < names[j]
		})
		for _, name := range names {
			if seen[name] {
				continue
			}
			seen[name] = true
			bind := best[name]
			detail := annotationCastKindLabel(bind)
			if typ := annotationBindingType(u, bind); typ != "" {
				detail += ": " + typ
			}
			candidates = append(candidates, castCandidate{
				name: name, kind: "variable", detail: detail, docs: idx.userCompletionMarkdown(bind),
				group: 1, seq: localSeq,
			})
			localSeq++
		}
	}
	globalNames := make([]string, 0, len(idx.Globals))
	for name, bind := range idx.Globals {
		if bind == nil || seen[name] || bind.IsType || bind.Kind == BindTypeName || bind.Kind == BindAnnotationParam {
			continue
		}
		globalNames = append(globalNames, name)
	}
	sort.SliceStable(globalNames, func(i, j int) bool {
		bi, bj := idx.Globals[globalNames[i]], idx.Globals[globalNames[j]]
		if bi.Order != bj.Order {
			return bi.Order < bj.Order
		}
		return globalNames[i] < globalNames[j]
	})
	globalSeq := 0
	for _, name := range globalNames {
		bind := idx.Globals[name]
		seen[name] = true
		detail := annotationCastKindLabel(bind)
		if typ := annotationBindingType(u, bind); typ != "" {
			detail += ": " + typ
		}
		candidates = append(candidates, castCandidate{
			name: name, kind: "variable", detail: detail, docs: idx.userCompletionMarkdown(bind),
			group: 2, seq: globalSeq,
		})
		globalSeq++
	}
	if u.TypeEnv != nil {
		for i, gd := range u.TypeEnv.GlobalSymbols() {
			if gd == nil || seen[gd.Name] {
				continue
			}
			seen[gd.Name] = true
			kind := "variable"
			if gd.Kind == "constant" {
				kind = "constant"
			}
			detail := gd.Kind
			if detail == "" {
				detail = "global"
			}
			if gd.Type != nil && !gd.Type.IsAnyLike() {
				detail += ": " + gd.Type.String()
			}
			var docs []string
			if gd.Doc != nil {
				if summary := strings.TrimSpace(gd.Doc.Summary()); summary != "" {
					docs = append(docs, summary)
				}
			}
			if loc := u.originLabel(gd.OriginURI, gd.Origin, false); loc != "" {
				docs = append(docs, "Defined at `"+loc+"`")
			}
			candidates = append(candidates, castCandidate{
				name: gd.Name, kind: kind, detail: detail, docs: strings.Join(docs, "\n\n"),
				group: 3, seq: i,
			})
		}
	}
	items := make([]CompletionItem, 0, len(candidates))
	for _, c := range candidates {
		if !strings.HasPrefix(c.name, ctx.prefix) {
			continue
		}
		items = append(items, CompletionItem{
			Label: c.name, Kind: c.kind, Detail: c.detail, Documentation: c.docs,
			SortText:   fmt.Sprintf("%02d:%05d:%s", c.group, c.seq, c.name),
			FilterText: c.name, InsertText: c.name, InsertTextFormat: "plaintext",
		})
	}
	return items
}

type annotationGenericCandidate struct {
	name   string
	detail string
	docs   string
}

func splitTopLevelAnnotationParts(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c == '"' || c == '\'' {
			i = annotationSkipQuoted(s, i)
			continue
		}
		switch c {
		case '{', '(', '[', '<':
			depth++
		case '}', ')', ']', '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
		i++
	}
	out = append(out, s[start:])
	return out
}

func annotationGenericNameFromPart(part string) string {
	depth := 0
	for i := 0; i < len(part); {
		c := part[i]
		if c == '"' || c == '\'' {
			i = annotationSkipQuoted(part, i)
			continue
		}
		switch c {
		case '{', '(', '[', '<':
			depth++
		case '}', ')', ']', '>':
			if depth > 0 {
				depth--
			}
		case ':':
			if depth == 0 {
				return strings.TrimSpace(part[:i])
			}
		}
		i++
	}
	return strings.TrimSpace(part)
}

func annotationGenericNamesFromTag(tag luacats.DocTag) []string {
	args := tag.Args
	switch tag.Name {
	case "class":
		lt := strings.IndexByte(args, '<')
		if lt < 0 {
			return nil
		}
		inner := args[lt+1:]
		depth := 0
		end := -1
		for i := 0; i < len(inner); i++ {
			if inner[i] == '"' || inner[i] == '\'' {
				i = annotationSkipQuoted(inner, i) - 1
				continue
			}
			switch inner[i] {
			case '<':
				depth++
			case '>':
				if depth == 0 {
					end = i
				} else {
					depth--
				}
			}
			if end >= 0 {
				break
			}
		}
		if end >= 0 {
			inner = inner[:end]
		}
		var out []string
		for _, part := range splitTopLevelAnnotationParts(inner) {
			name := annotationGenericNameFromPart(part)
			if isAnnotationIdentifier(name) {
				out = append(out, name)
			}
		}
		return out
	case "generic":
		var out []string
		for _, part := range splitTopLevelAnnotationParts(args) {
			name := annotationGenericNameFromPart(part)
			if isAnnotationIdentifier(name) {
				out = append(out, name)
			}
		}
		return out
	}
	return nil
}

func isAnnotationIdentifier(s string) bool {
	if s == "" || !isTypeScanIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isTypeScanIdentContinue(s[i]) {
			return false
		}
	}
	return true
}

func annotationActiveTypeParams(u *Unit, block annotationDocBlock) []annotationGenericCandidate {
	seen := map[string]bool{}
	var out []annotationGenericCandidate
	add := func(name, detail, docs string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, annotationGenericCandidate{name: name, detail: detail, docs: docs})
	}
	if block.doc != nil {
		for _, tag := range block.doc.Tags {
			for _, name := range annotationGenericNamesFromTag(tag) {
				detail := "type parameter"
				docs := "Type parameter declared in this annotation block."
				if tag.Name == "class" {
					docs = "Type parameter of the annotated class."
				}
				add(name, detail, docs)
			}
		}
	}
	if u != nil && u.TypeEnv != nil && u.Tree != nil && block.targetNode != nil {
		if className := annotationTargetClassName(u.Tree, block.targetNode); className != "" {
			if cd := u.TypeEnv.Classes[className]; cd != nil {
				for _, gp := range cd.Generics {
					if gp != nil {
						add(gp.Name, "type parameter", "Type parameter of class '"+className+"'.")
					}
				}
			}
		}
	}
	return out
}

func annotationTargetClassName(tree *parser.Tree, node *parser.Node) string {
	if tree == nil || node == nil {
		return ""
	}
	switch node.Kind {
	case parser.NodeFunctionStmt:
		names := 0
		firstName := ""
		for _, part := range node.Parts {
			if part.Node == nil || part.Node.Kind != parser.NodeNameExpr {
				continue
			}
			toks := part.Node.Tokens()
			if len(toks) == 0 || toks[0] < 0 || toks[0] >= len(tree.Tokens) {
				continue
			}
			if names == 0 {
				firstName = tree.Tokens[toks[0]].Text
			}
			names++
		}
		if names >= 2 {
			return firstName
		}
	case parser.NodeAssignStmt:
		for _, part := range node.Parts {
			if part.Node == nil {
				continue
			}
			if part.Node.Kind == parser.NodeFieldExpr || part.Node.Kind == parser.NodeIndexExpr {
				toks := part.Node.Tokens()
				if len(toks) > 0 && toks[0] >= 0 && toks[0] < len(tree.Tokens) {
					base := tree.Tokens[toks[0]].Text
					if isAnnotationIdentifier(base) {
						return base
					}
				}
			}
			break
		}
	}
	return ""
}

type annotationTypeCandidate struct {
	name      string
	kind      string
	detail    string
	docs      string
	group     int
	layerRank int
	kindRank  int
}

func annotationTypeDocs(u *Unit, layer types.Layer, name, doc, uri string, span source.Span, flat bool) string {
	if layer == types.LayerCatalog {
		if e := catalog.Default().Lookup(name); e != nil {
			if md := e.SummaryMarkdown(); md != "" {
				return md
			}
		}
	}
	var parts []string
	if strings.TrimSpace(doc) != "" {
		parts = append(parts, strings.TrimSpace(doc))
	}
	if layer != types.LayerCatalog && u != nil {
		if loc := u.originLabel(uri, span, flat); loc != "" {
			parts = append(parts, "Defined at `"+loc+"`")
		}
	}
	return strings.Join(parts, "\n\n")
}

func annotationLayerRank(layer types.Layer) int {
	switch layer {
	case types.LayerInline:
		return 0
	case types.LayerMeta:
		return 1
	default:
		return 2
	}
}

func annotationLayerGroup(layer types.Layer) int {
	switch layer {
	case types.LayerInline:
		return 2
	case types.LayerMeta:
		return 3
	default:
		return 4
	}
}

type annotationPrimitive struct {
	name string
	docs string
}

var annotationPrimitives = []annotationPrimitive{
	{"nil", "The nil value type."},
	{"boolean", "A true/false value."},
	{"number", "A PICO-8 number (single 16:16 fixed-point type)."},
	{"string", "A string value."},
	{"table", "An untyped table value."},
	{"function", "A function value."},
	{"thread", "A coroutine thread value."},
	{"any", "Permissive type; suppresses type diagnostics."},
	{"unknown", "Opaque unknown type; suppresses definite-mismatch diagnostics."},
}

func annotationFlatOriginURIFlag(uri string, span source.Span) bool {
	return uri == "" && (span.Start != 0 || span.End != 0)
}

func (u *Unit) annotationTypeItems(ctx annotationLineContext, block annotationDocBlock) []CompletionItem {
	typeParams := map[string]bool{}
	candidates := map[string]annotationTypeCandidate{}
	for _, gp := range annotationActiveTypeParams(u, block) {
		typeParams[gp.name] = true
		candidates[gp.name] = annotationTypeCandidate{
			name: gp.name, kind: "type-parameter", detail: gp.detail, docs: gp.docs,
			group: 1, layerRank: -3, kindRank: 0,
		}
	}
	addType := func(c annotationTypeCandidate) {
		if typeParams[c.name] {
			return
		}
		if prev, ok := candidates[c.name]; ok {
			if prev.layerRank < c.layerRank ||
				(prev.layerRank == c.layerRank && prev.kindRank <= c.kindRank) {
				return
			}
		}
		candidates[c.name] = c
	}
	for _, prim := range annotationPrimitives {
		addType(annotationTypeCandidate{
			name: prim.name, kind: "keyword", detail: "primitive type", docs: prim.docs,
			group: 5, layerRank: -4, kindRank: 0,
		})
	}
	if u.TypeEnv != nil {
		for name, cd := range u.TypeEnv.Classes {
			if cd == nil {
				continue
			}
			addType(annotationTypeCandidate{
				name: name, kind: "class", detail: "class",
				docs:  annotationTypeDocs(u, cd.Layer, name, cd.Doc, cd.OriginURI, cd.Origin, annotationFlatOriginURIFlag(cd.OriginURI, cd.Origin)),
				group: annotationLayerGroup(cd.Layer), layerRank: annotationLayerRank(cd.Layer), kindRank: 0,
			})
		}
		for name, ad := range u.TypeEnv.Aliases {
			if ad == nil {
				continue
			}
			addType(annotationTypeCandidate{
				name: name, kind: "class", detail: "alias",
				docs:  annotationTypeDocs(u, ad.Layer, name, ad.Doc, ad.OriginURI, ad.Origin, annotationFlatOriginURIFlag(ad.OriginURI, ad.Origin)),
				group: annotationLayerGroup(ad.Layer), layerRank: annotationLayerRank(ad.Layer), kindRank: 1,
			})
		}
		for name, ed := range u.TypeEnv.Enums {
			if ed == nil {
				continue
			}
			addType(annotationTypeCandidate{
				name: name, kind: "enum", detail: "enum",
				docs:  annotationTypeDocs(u, ed.Layer, name, ed.Doc, ed.OriginURI, ed.Origin, annotationFlatOriginURIFlag(ed.OriginURI, ed.Origin)),
				group: annotationLayerGroup(ed.Layer), layerRank: annotationLayerRank(ed.Layer), kindRank: 2,
			})
		}
	}
	items := make([]CompletionItem, 0, len(candidates)+1)
	for _, c := range candidates {
		if !strings.HasPrefix(c.name, ctx.prefix) {
			continue
		}
		items = append(items, CompletionItem{
			Label: c.name, Kind: c.kind, Detail: c.detail, Documentation: c.docs,
			SortText:   fmt.Sprintf("%02d:%s:%s", c.group, strings.ToLower(c.name), c.name),
			FilterText: c.name, InsertText: c.name, InsertTextFormat: "plaintext",
		})
	}
	if strings.HasPrefix("fun", ctx.prefix) {
		group := 6
		if ctx.tagName == "overload" {
			group = 0
		}
		items = append(items, CompletionItem{
			Label: "fun", Kind: "snippet", Detail: "function type",
			Documentation: "Function type: `fun(params): returns`.",
			SortText:      fmt.Sprintf("%02d:fun:fun", group), FilterText: "fun",
			InsertText: "fun(${1:a: any}): ${2:any}", InsertTextFormat: "snippet",
		})
	}
	return items
}

func annotationTypeCodeDetail(u *Unit, code string) string {
	sev := types.DefaultSeverity(code)
	if u != nil {
		if ov, ok := u.Config.SeverityOverride(code); ok {
			sev = ov
		}
	}
	if sev == "" {
		sev = "off"
	}
	return "type diagnostic · " + sev
}

func annotationLintCodeDetail(u *Unit, code string) string {
	meta, ok := lint.RuleMetaFor(code)
	if !ok {
		return ""
	}
	preset := "recommended"
	if u != nil && u.Config.Lint.Preset != "" {
		preset = u.Config.Lint.Preset
	}
	sev := "off"
	if (preset == "recommended" && meta.Preset == "recommended") ||
		(preset == "strict" && (meta.Preset == "recommended" || meta.Preset == "strict")) {
		sev = meta.Severity
	}
	if u != nil {
		if ov, ok := u.Config.SeverityOverride(code); ok {
			sev = ov
		}
	}
	return "lint (" + meta.Preset + ") · " + sev
}

func annotationDiagnosticKindDocs(kind string) string {
	switch kind {
	case "disable":
		return "Disable matching diagnostics from this point onward."
	case "enable":
		return "Enable matching diagnostics from this point onward."
	case "disable-next-line":
		return "Disable matching diagnostics on the immediately following line."
	case "disable-line":
		return "Disable matching diagnostics on this directive line."
	}
	return ""
}

func (u *Unit) annotationDiagnosticItems(ctx annotationLineContext) []CompletionItem {
	if ctx.kind == annotationCtxDiagnosticKind {
		kinds := luacats.DiagnosticKinds()
		items := make([]CompletionItem, 0, len(kinds))
		for i, kind := range kinds {
			if !strings.HasPrefix(kind, ctx.prefix) {
				continue
			}
			items = append(items, CompletionItem{
				Label: kind, Kind: "keyword", Detail: "diagnostic directive",
				Documentation: annotationDiagnosticKindDocs(kind),
				SortText:      fmt.Sprintf("01:%02d:%s", i, kind), FilterText: kind,
				InsertText: kind, InsertTextFormat: "plaintext",
			})
		}
		return items
	}
	codeDetails := map[string]string{}
	for _, code := range types.DiagnosticCodes() {
		codeDetails[code] = annotationTypeCodeDetail(u, code)
	}
	for _, rule := range lint.Rules {
		if detail := annotationLintCodeDetail(u, rule.Code); detail != "" {
			codeDetails[rule.Code] = detail
		}
	}
	codes := make([]string, 0, len(codeDetails))
	for code := range codeDetails {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	items := make([]CompletionItem, 0, len(codes)+1)
	if !ctx.priorCodes && strings.HasPrefix("all", ctx.prefix) {
		items = append(items, CompletionItem{
			Label: "all", Kind: "keyword", Detail: "all suppressible diagnostics",
			Documentation: "Match every type/annotation and lint diagnostic code.",
			SortText:      "00:all", FilterText: "all", InsertText: "all", InsertTextFormat: "plaintext",
		})
	}
	for i, code := range codes {
		if !strings.HasPrefix(code, ctx.prefix) {
			continue
		}
		items = append(items, CompletionItem{
			Label: code, Kind: "keyword", Detail: codeDetails[code],
			SortText: fmt.Sprintf("01:%03d:%s", i, code), FilterText: code,
			InsertText: code, InsertTextFormat: "plaintext",
		})
	}
	return items
}
