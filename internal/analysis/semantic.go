package analysis

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

// SemanticToken is one single-line semantic token in origin coordinates.
type SemanticToken struct {
	URI       string
	Span      source.Span
	Type      string
	Modifiers []string
}

// SemanticTokenTypes is the fixed semantic-token legend order.
var SemanticTokenTypes = []string{
	"keyword", "comment", "string", "number", "operator", "function", "method",
	"variable", "parameter", "property", "type", "class", "enum", "enumMember",
	"typeParameter", "label", "macro",
}

// SemanticTokenModifiers is the fixed semantic-token modifier order.
var SemanticTokenModifiers = []string{
	"declaration", "defaultLibrary", "deprecated", "documentation",
}

func (u *Unit) exactFlatOrigin(span source.Span) (string, source.Span, bool) {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil || span.Start < 0 || span.End < span.Start {
		return "", source.Span{}, false
	}
	m := u.Assembled.Map
	if span.Start >= m.FlatLen {
		if pos, ok := m.FlatToOrigin(span.Start); ok && span.Start == span.End {
			return pos.URI, source.Span{Start: pos.Offset, End: pos.Offset}, true
		}
		return "", source.Span{}, false
	}
	segs := m.Segments
	i := sort.Search(len(segs), func(k int) bool { return segs[k].FlatEnd > span.Start })
	if i >= len(segs) {
		return "", source.Span{}, false
	}
	first := segs[i]
	if first.FlatStart > span.Start || first.Kind == assembly.SegmentSynthetic {
		return "", source.Span{}, false
	}
	uri := first.OriginURI
	start := first.OriginStart + (span.Start - first.FlatStart)
	if span.Start == span.End {
		return uri, source.Span{Start: start, End: start}, true
	}
	raw := u.OriginSources[uri]
	originGapOK := func(start, end int) bool {
		if start == end {
			return true
		}
		// Only a dropped CR from CRLF normalization may create a one-byte
		// gap; NUL truncation, section gaps, and stripped markers must not
		// let a token span into bytes absent from the token stream.
		return raw != nil && start >= 0 && end >= start && end <= len(raw) &&
			end-start == 1 && raw[start] == '\r'
	}
	last := first
	if span.End > first.FlatEnd {
		for k := i + 1; k < len(segs); k++ {
			seg := segs[k]
			if seg.FlatStart != last.FlatEnd || seg.Kind == assembly.SegmentSynthetic ||
				seg.OriginURI != uri || !originGapOK(last.OriginEnd, seg.OriginStart) {
				return "", source.Span{}, false
			}
			last = seg
			if span.End <= seg.FlatEnd {
				break
			}
		}
	}
	if span.End > last.FlatEnd {
		return "", source.Span{}, false
	}
	end := last.OriginStart + (span.End - last.FlatStart)
	if end < start {
		return "", source.Span{}, false
	}
	return uri, source.Span{Start: start, End: end}, true
}

func mapCatalogSemanticKind(k catalog.Kind) string {
	switch k {
	case catalog.KindFunction, catalog.KindCallback:
		return "function"
	case catalog.KindMethod:
		return "method"
	case catalog.KindClass:
		return "class"
	case catalog.KindEnum:
		return "enum"
	case catalog.KindAlias:
		return "type"
	default:
		return "variable"
	}
}

func (u *Unit) tokenInfoAt(tokenStart int) *types.TokenInfo {
	if u == nil || u.TypeInfo == nil {
		return nil
	}
	return u.TypeInfo.TypeAt(tokenStart)
}

func (u *Unit) bindingDeprecated(bind *Binding) bool {
	if bind == nil || bind.Doc == nil {
		return false
	}
	return len(bind.Doc.TagsNamed("deprecated")) > 0
}

func (u *Unit) declarationAt(uri string, originSpan source.Span, flatSpan source.Span, bind *Binding, info *types.TokenInfo) bool {
	if bind != nil {
		for _, loc := range bind.DefinitionSites {
			if loc.URI == uri && loc.Span.Start == originSpan.Start && loc.Span.End == originSpan.End {
				return true
			}
		}
		if bind.NameSpan.Start == flatSpan.Start && bind.NameSpan.End == flatSpan.End {
			return true
		}
	}
	if info != nil {
		if info.DeclURI == uri && info.DeclSpan.Start == originSpan.Start && info.DeclSpan.End == originSpan.End {
			return true
		}
		if info.DeclURI == "" && info.DeclSpan.Start == flatSpan.Start && info.DeclSpan.End == flatSpan.End && info.DeclSpan.Start != info.DeclSpan.End {
			return true
		}
	}
	return false
}

type semanticContext struct {
	callCallee map[int]bool
	methodCall map[int]bool
	tableKey   map[int]bool
	enumMember map[int]bool
}

func (c *semanticContext) isCallCallee(idx int) bool { return c != nil && c.callCallee[idx] }
func (c *semanticContext) isMethodCall(idx int) bool { return c != nil && c.methodCall[idx] }
func (c *semanticContext) isTableKey(idx int) bool   { return c != nil && c.tableKey[idx] }
func (c *semanticContext) isEnumMember(idx int) bool { return c != nil && c.enumMember[idx] }

func firstTokenIdxOf(n *parser.Node) int {
	if n == nil {
		return -1
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if idx := firstTokenIdxOf(part.Node); idx >= 0 {
				return idx
			}
		} else if part.Token >= 0 {
			return part.Token
		}
	}
	return -1
}

func directFieldTokenIndex(tokens []lexer.Token, n *parser.Node) int {
	if n == nil {
		return -1
	}
	idx := -1
	for _, part := range n.Parts {
		if part.Node != nil || part.Token < 0 || part.Token >= len(tokens) {
			continue
		}
		if tokens[part.Token].Kind == lexer.TokenIdentifier {
			idx = part.Token
		}
	}
	return idx
}

func (u *Unit) typeIsEnum(t *types.Type) bool {
	for i := 0; t != nil && i < 8; i++ {
		switch t.Kind {
		case types.KindEnum:
			return true
		case types.KindAlias:
			if t.Alias == nil || t.Alias.Target == nil {
				return false
			}
			t = t.Alias.Target
		default:
			return false
		}
	}
	return false
}

func (u *Unit) bindingIsEnumMember(bind *Binding) bool {
	if bind == nil || bind.Owner == nil {
		return false
	}
	checkType := func(b *Binding) bool {
		return b != nil && b.IsType && b.TypeTag == "enum"
	}
	seen := map[*Binding]bool{}
	for cur := bind.Owner; cur != nil && !seen[cur]; cur = cur.Owner {
		seen[cur] = true
		if checkType(cur) || checkType(cur.OutlineAnchor) {
			return true
		}
	}
	return false
}

func (u *Unit) exprIsEnumType(n *parser.Node) bool {
	if u == nil || u.TypeInfo == nil || n == nil {
		return false
	}
	if t := u.TypeInfo.ExprType(n); u.typeIsEnum(t) {
		return true
	}
	if idx := firstTokenIdxOf(n); idx >= 0 && idx < len(u.Tree.Tokens) {
		tok := u.Tree.Tokens[idx]
		if info := u.TypeInfo.TypeAt(tok.Span.Start); info != nil && u.typeIsEnum(info.Type) {
			return true
		}
		if u.Symbols != nil {
			if ref := u.Symbols.refAt(tok.Span.Start); ref != nil && u.bindingIsEnumMember(ref.Binding) {
				return true
			}
		}
	}
	return false
}

func (u *Unit) buildSemanticContext() *semanticContext {
	ctx := &semanticContext{
		callCallee: map[int]bool{}, methodCall: map[int]bool{},
		tableKey: map[int]bool{}, enumMember: map[int]bool{},
	}
	if u == nil || u.Tree == nil {
		return ctx
	}
	tokens := u.Tree.Tokens
	u.Tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		switch n.Kind {
		case parser.NodeCallExpr:
			ch := n.Children()
			if len(ch) > 0 {
				callee := ch[0]
				for callee != nil && callee.Kind == parser.NodeParenExpr {
					inner := callee.Children()
					if len(inner) == 0 {
						break
					}
					callee = inner[0]
				}
				if callee != nil {
					switch callee.Kind {
					case parser.NodeNameExpr:
						if idx := firstTokenIdxOf(callee); idx >= 0 {
							ctx.callCallee[idx] = true
						}
					case parser.NodeFieldExpr:
						if idx := directFieldTokenIndex(tokens, callee); idx >= 0 {
							ctx.callCallee[idx] = true
						}
					}
				}
			}
		case parser.NodeMethodCallExpr:
			seenColon := false
			for _, part := range n.Parts {
				if part.Node != nil || part.Token < 0 {
					continue
				}
				tok := tokens[part.Token]
				if tok.Kind == lexer.TokenOperator && tok.Text == ":" {
					seenColon = true
					continue
				}
				if seenColon && tok.Kind == lexer.TokenIdentifier {
					ctx.methodCall[part.Token] = true
					break
				}
			}
		case parser.NodeTableField:
			if len(n.Parts) >= 2 && n.Parts[0].Token >= 0 && n.Parts[1].Token >= 0 {
				t0 := tokens[n.Parts[0].Token]
				t1 := tokens[n.Parts[1].Token]
				if t0.Kind == lexer.TokenIdentifier && t1.Kind == lexer.TokenOperator && t1.Text == "=" {
					ctx.tableKey[n.Parts[0].Token] = true
				}
			}
		case parser.NodeFieldExpr:
			idx := directFieldTokenIndex(tokens, n)
			if idx >= 0 {
				ch := n.Children()
				if len(ch) > 0 && u.exprIsEnumType(ch[0]) {
					ctx.enumMember[idx] = true
				}
			}
		}
		return true
	})
	return ctx
}

func (u *Unit) classifyIdentifierToken(tok lexer.Token, tokIdx int, ref *Ref, info *types.TokenInfo, uri string, originSpan source.Span, labelTokens map[int]bool, ctx *semanticContext) (string, []string) {
	if labelTokens[tokIdx] {
		return "label", nil
	}
	mods := []string{}
	addMod := func(m string) {
		for _, existing := range mods {
			if existing == m {
				return
			}
		}
		mods = append(mods, m)
	}
	callCallee := ctx.isCallCallee(tokIdx)
	// Builtin first.
	if ref != nil && ref.Builtin != nil {
		typ := mapCatalogSemanticKind(ref.Builtin.Kind)
		addMod("defaultLibrary")
		if ref.Builtin.Deprecated || (info != nil && info.Deprecated) {
			addMod("deprecated")
		}
		return typ, mods
	}
	if ref != nil && ref.Binding != nil {
		bind := ref.Binding
		typ := "variable"
		switch {
		case ctx.isTableKey(tokIdx):
			// Static table constructor keys are field definitions even when
			// their value is a function.
			typ = "property"
		case bind.IsType:
			switch bind.TypeTag {
			case "class":
				typ = "class"
			case "enum":
				typ = "enum"
			default:
				typ = "type"
			}
		case bind.Kind == BindAnnotationParam:
			typ = "typeParameter"
		case bind.Kind == BindParameter:
			typ = "parameter"
		case u.bindingIsEnumMember(bind):
			if ctx.isTableKey(tokIdx) {
				typ = "property"
			} else {
				typ = "enumMember"
			}
		case (bind.IsMethod || bind.Kind == BindMethod || ref.Kind == RefMethod) &&
			!(ref.Kind == RefField && !callCallee):
			typ = "method"
		case (bind.IsFunction || bind.Kind == BindFunction) &&
			(ref.Kind != RefField || callCallee):
			typ = "function"
		case bind.Owner != nil || bind.Kind == BindTableMember:
			typ = "property"
		case bind.IsFunction || bind.Kind == BindFunction:
			typ = "function"
		case ref.Kind == RefField:
			typ = "property"
		case ref.Kind == RefMethod:
			typ = "method"
		case bind.IsLocal || bind.Kind == BindLoopVariable || bind.IsGlobal || bind.Kind == BindGlobal:
			typ = "variable"
		}
		isDecl := false
		if ref.Write {
			isDecl = bind.NameSpan == tok.Span
		} else {
			isDecl = u.declarationAt(uri, originSpan, tok.Span, bind, info)
		}
		if isDecl {
			addMod("declaration")
		}
		if u.bindingDeprecated(bind) || (info != nil && info.Deprecated) {
			addMod("deprecated")
		}
		return typ, mods
	}
	if info != nil && (info.Builtin || info.CatalogEntry != "") {
		entry := catalog.Default().Lookup(info.CatalogEntry)
		if entry == nil {
			entry = catalog.Default().Lookup(info.Name)
		}
		typ := "function"
		if entry != nil {
			typ = mapCatalogSemanticKind(entry.Kind)
		}
		addMod("defaultLibrary")
		if (entry != nil && entry.Deprecated) || info.Deprecated {
			addMod("deprecated")
		}
		return typ, mods
	}
	if info != nil {
		typ := "variable"
		switch {
		case ctx.isEnumMember(tokIdx):
			typ = "enumMember"
		case ctx.isTableKey(tokIdx):
			typ = "property"
		default:
			switch info.Kind {
			case "parameter":
				typ = "parameter"
			case "function", "callback":
				typ = "function"
			case "method":
				typ = "method"
			case "field":
				if ctx.isMethodCall(tokIdx) {
					typ = "method"
				} else if callCallee && info.Type != nil && info.Type.Kind == types.KindFunction {
					typ = "function"
				} else {
					typ = "property"
				}
			case "class":
				typ = "class"
			case "alias", "type":
				typ = "type"
			case "enum":
				typ = "enum"
			case "type-parameter", "generic":
				typ = "typeParameter"
			case "local", "loop-variable", "global", "variable":
				typ = "variable"
			}
		}
		if ctx.isTableKey(tokIdx) {
			addMod("declaration")
		}
		if !ctx.isTableKey(tokIdx) && u.declarationAt(uri, originSpan, tok.Span, nil, info) {
			addMod("declaration")
		}
		if info.Deprecated {
			addMod("deprecated")
		}
		return typ, mods
	}
	if ctx.isEnumMember(tokIdx) {
		return "enumMember", nil
	}
	if ctx.isTableKey(tokIdx) {
		return "property", []string{"declaration"}
	}
	return "variable", nil
}

func (u *Unit) docTypeOverrides(uri string) []SemanticToken {
	if u == nil || u.Symbols == nil {
		return nil
	}
	var out []SemanticToken
	add := func(span source.Span, typ string, mods ...string) {
		if span.Start == span.End {
			return
		}
		out = append(out, SemanticToken{URI: uri, Span: span, Type: typ, Modifiers: mods})
	}
	typeClass := func(name string) (string, bool) {
		if u.TypeEnv != nil {
			if kind, _, _, _, ok := u.TypeEnv.LookupTypeDecl(name); ok && kind != "" {
				switch kind {
				case "class":
					return "class", true
				case "enum":
					return "enum", true
				case "alias":
					return "type", true
				}
			}
		}
		if e := catalog.Default().Lookup(name); e != nil {
			switch e.Kind {
			case catalog.KindClass:
				return "class", true
			case catalog.KindEnum:
				return "enum", true
			case catalog.KindAlias:
				return "type", true
			}
		}
		return "", false
	}
	for i := range u.Symbols.Refs {
		ref := &u.Symbols.Refs[i]
		if !ref.InDoc {
			continue
		}
		oURI, oSpan, ok := u.exactFlatOrigin(ref.FlatSpan)
		if !ok || oURI != uri {
			continue
		}
		typ := ""
		if ref.Binding != nil {
			switch {
			case ref.Binding.IsType:
				switch ref.Binding.TypeTag {
				case "class":
					typ = "class"
				case "enum":
					typ = "enum"
				default:
					typ = "type"
				}
			case ref.Binding.Kind == BindAnnotationParam:
				typ = "typeParameter"
			}
		} else if ref.Builtin != nil {
			typ = mapCatalogSemanticKind(ref.Builtin.Kind)
			if typ != "class" && typ != "enum" && typ != "type" {
				typ = ""
			}
			if typ != "" {
				add(oSpan, typ, "defaultLibrary", "documentation")
			}
			continue
		} else {
			if k, found := typeClass(ref.Name); found {
				typ = k
			}
		}
		if typ != "" {
			if ref.Binding != nil && ref.Binding.NameSpan == ref.FlatSpan {
				add(oSpan, typ, "declaration", "documentation")
			} else {
				add(oSpan, typ, "documentation")
			}
		}
	}
	for _, bind := range u.Symbols.Bindings {
		if bind == nil || bind.IsLocal && bind.Kind != BindAnnotationParam {
			continue
		}
		if !bind.IsType && bind.Kind != BindAnnotationParam {
			continue
		}
		typ := "typeParameter"
		if bind.IsType {
			switch bind.TypeTag {
			case "class":
				typ = "class"
			case "enum":
				typ = "enum"
			default:
				typ = "type"
			}
		}
		for _, loc := range bind.DefinitionSites {
			if loc.URI != uri || loc.Span.Start == loc.Span.End {
				continue
			}
			out = append(out, SemanticToken{
				URI: uri, Span: loc.Span, Type: typ,
				Modifiers: []string{"declaration", "documentation"},
			})
		}
	}
	return out
}

var docTagNames = map[string]bool{
	"class": true, "field": true, "type": true, "alias": true, "enum": true,
	"param": true, "return": true, "overload": true, "generic": true,
	"vararg": true, "deprecated": true, "meta": true, "cast": true, "diagnostic": true,
}

func splitSemanticSpanByLines(lines []format.Line, span source.Span) []source.Span {
	var out []source.Span
	for _, ln := range lines {
		if ln.ContentEnd <= span.Start {
			continue
		}
		if ln.Start >= span.End {
			break
		}
		start := span.Start
		if start < ln.Start {
			start = ln.Start
		}
		end := span.End
		if end > ln.ContentEnd {
			end = ln.ContentEnd
		}
		if end > start {
			out = append(out, source.Span{Start: start, End: end})
		}
	}
	return out
}

func lineIndexForOffset(lines []format.Line, off int) int {
	if len(lines) == 0 {
		return -1
	}
	i := sort.Search(len(lines), func(i int) bool { return lines[i].End > off })
	if i >= len(lines) {
		i = len(lines) - 1
	}
	if off >= lines[i].Start && off <= lines[i].ContentEnd {
		return i
	}
	if i > 0 && off >= lines[i-1].Start && off <= lines[i-1].ContentEnd {
		return i - 1
	}
	return -1
}

func (u *Unit) labelTokenIndices() map[int]bool {
	out := map[int]bool{}
	if u == nil || u.Tree == nil || u.Tree.Root == nil {
		return out
	}
	u.Tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		if n.Kind != parser.NodeGotoStmt && n.Kind != parser.NodeLabelStmt {
			return true
		}
		for _, part := range n.Parts {
			if part.Token < 0 || part.Node != nil {
				continue
			}
			tok := u.Tree.Tokens[part.Token]
			if tok.Kind == lexer.TokenIdentifier {
				out[part.Token] = true
			}
		}
		return true
	})
	return out
}

func (u *Unit) semanticTokensForTokenIdx(uri string, layout *format.Layout, tokIdx int, tok lexer.Token, labelTokens map[int]bool, docOverrides []SemanticToken, directiveRanges [][2]int, ctx *semanticContext) []SemanticToken {
	oURI, oSpan, ok := u.exactFlatOrigin(tok.Span)
	if !ok || oURI != uri || oSpan.Start == oSpan.End {
		return nil
	}
	// Directive lines override flat lexical classification.
	for _, dr := range directiveRanges {
		if oSpan.Start < dr[1] && oSpan.End > dr[0] {
			return nil
		}
	}
	var rawTokens []SemanticToken
	add := func(span source.Span, typ string, mods []string) {
		if span.Start >= span.End {
			return
		}
		for _, part := range splitSemanticSpanByLines(layout.Lines, span) {
			rawTokens = append(rawTokens, SemanticToken{URI: uri, Span: part, Type: typ, Modifiers: append([]string(nil), mods...)})
		}
	}
	switch tok.Kind {
	case lexer.TokenKeyword:
		add(oSpan, "keyword", nil)
	case lexer.TokenQuestion:
		add(oSpan, "keyword", nil)
	case lexer.TokenOperator:
		add(oSpan, "operator", nil)
	case lexer.TokenNumber:
		add(oSpan, "number", nil)
	case lexer.TokenString, lexer.TokenLongString:
		add(oSpan, "string", nil)
	case lexer.TokenError:
		add(oSpan, "variable", nil)
	case lexer.TokenLineComment, lexer.TokenLongComment:
		isDoc := tok.Kind == lexer.TokenLineComment && strings.HasPrefix(tok.Text, "---") && !strings.HasPrefix(tok.Text, "----")
		if !isDoc {
			add(oSpan, "comment", nil)
			break
		}
		// Build doc-comment segments with tag and type-name overrides.
		type override struct {
			start, end int
			typ        string
			mods       []string
		}
		var ovs []override
		addOv := func(span source.Span, typ string, mods ...string) {
			if span.Start < oSpan.Start || span.End > oSpan.End || span.Start >= span.End {
				return
			}
			ovs = append(ovs, override{span.Start, span.End, typ, mods})
		}
		// Recognized @tag names.
		if strings.HasPrefix(tok.Text, "---") {
			textStart := oSpan.Start + 3
			raw := tok.Text
			i := 3
			for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
				i++
			}
			if i < len(raw) && raw[i] == '@' {
				nameStart := i + 1
				nameEnd := nameStart
				for nameEnd < len(raw) && ((raw[nameEnd] >= 'a' && raw[nameEnd] <= 'z') || (raw[nameEnd] >= 'A' && raw[nameEnd] <= 'Z') || raw[nameEnd] == '-') {
					nameEnd++
				}
				name := raw[nameStart:nameEnd]
				if docTagNames[name] {
					ovs = append(ovs, override{
						start: oSpan.Start + i, end: oSpan.Start + nameEnd,
						typ: "keyword", mods: []string{"documentation"},
					})
				}
			}
			_ = textStart
		}
		for _, ov := range docOverrides {
			if ov.Span.Start >= oSpan.Start && ov.Span.End <= oSpan.End {
				addOv(ov.Span, ov.Type, ov.Modifiers...)
			}
		}
		sort.SliceStable(ovs, func(i, j int) bool {
			if ovs[i].start != ovs[j].start {
				return ovs[i].start < ovs[j].start
			}
			return ovs[i].end < ovs[j].end
		})
		cursor := oSpan.Start
		for _, ov := range ovs {
			if ov.start < cursor {
				continue
			}
			if ov.start > cursor {
				add(source.Span{Start: cursor, End: ov.start}, "comment", []string{"documentation"})
			}
			add(source.Span{Start: ov.start, End: ov.end}, ov.typ, ov.mods)
			if ov.end > cursor {
				cursor = ov.end
			}
		}
		if cursor < oSpan.End {
			add(source.Span{Start: cursor, End: oSpan.End}, "comment", []string{"documentation"})
		}
	default:
		// Identifiers.
		if tok.Kind != lexer.TokenIdentifier {
			return nil
		}
		var ref *Ref
		if u.Symbols != nil {
			ref = u.Symbols.refAt(tok.Span.Start)
		}
		info := u.tokenInfoAt(tok.Span.Start)
		typ, mods := u.classifyIdentifierToken(tok, tokIdx, ref, info, uri, oSpan, labelTokens, ctx)
		add(oSpan, typ, mods)
	}
	return rawTokens
}

func (u *Unit) directiveLineMapped(uri string, dl format.DirectiveLine) bool {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return false
	}
	if uri == u.RootURI {
		return true
	}
	for _, seg := range u.Assembled.Map.SegmentsForOrigin(uri) {
		if seg.Kind == assembly.SegmentSynthetic {
			continue
		}
		if seg.OriginStart <= dl.KeywordStart && seg.OriginEnd >= dl.KeywordEnd &&
			seg.OriginStart <= dl.FilenameStart && seg.OriginEnd >= dl.FilenameEnd {
			return true
		}
	}
	return false
}

func (u *Unit) directiveSemanticTokens(uri string, layout *format.Layout) ([]SemanticToken, [][2]int) {
	if layout == nil || layout.Code == nil {
		return nil, nil
	}
	var toks []SemanticToken
	var ranges [][2]int
	seen := map[string]bool{}
	for _, dl := range layout.Code.Directives {
		if !u.directiveLineMapped(uri, dl) {
			continue
		}
		ranges = append(ranges, [2]int{dl.LineStart, dl.LineContentEnd})
		kw := source.Span{Start: dl.KeywordStart, End: dl.KeywordEnd}
		fn := source.Span{Start: dl.FilenameStart, End: dl.FilenameEnd}
		key1 := fmt.Sprintf("macro:%d:%d", kw.Start, kw.End)
		if !seen[key1] {
			seen[key1] = true
			toks = append(toks, SemanticToken{URI: uri, Span: kw, Type: "macro"})
		}
		key2 := fmt.Sprintf("string:%d:%d", fn.Start, fn.End)
		if !seen[key2] {
			seen[key2] = true
			toks = append(toks, SemanticToken{URI: uri, Span: fn, Type: "string"})
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	return toks, ranges
}

// SemanticTokensFor classifies tokens in uri for this compilation context.
func (u *Unit) SemanticTokensFor(uri string) []SemanticToken {
	if u == nil || u.Tree == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return nil
	}
	raw, ok := u.OriginSources[uri]
	if !ok {
		return nil
	}
	isCart := strings.HasSuffix(strings.ToLower(uri), ".p8") || (u.Cart != nil && u.RootURI == uri)
	layout := format.NewLayout(raw, isCart)
	var docOverrides []SemanticToken
	for _, ov := range u.docTypeOverrides(uri) {
		docOverrides = append(docOverrides, ov)
	}
	labelTokens := u.labelTokenIndices()
	ctx := u.buildSemanticContext()
	directiveToks, directiveRanges := u.directiveSemanticTokens(uri, layout)
	var out []SemanticToken
	out = append(out, directiveToks...)
	for idx, tok := range u.Tree.Tokens {
		if tok.Kind == lexer.TokenEOF || tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline {
			continue
		}
		out = append(out, u.semanticTokensForTokenIdx(uri, layout, idx, tok, labelTokens, docOverrides, directiveRanges, ctx)...)
	}
	// Deduplicate by span/type/modifiers.
	type key struct {
		uri        string
		start, end int
		typ        string
		mods       string
	}
	seen := map[key]bool{}
	unique := make([]SemanticToken, 0, len(out))
	for _, t := range out {
		mods := append([]string(nil), t.Modifiers...)
		sort.Strings(mods)
		k := key{t.URI, t.Span.Start, t.Span.End, t.Type, strings.Join(mods, ",")}
		if seen[k] {
			continue
		}
		seen[k] = true
		// Normalize modifier order to legend order.
		var ordered []string
		for _, m := range SemanticTokenModifiers {
			for _, got := range t.Modifiers {
				if got == m {
					ordered = append(ordered, m)
					break
				}
			}
		}
		t.Modifiers = ordered
		unique = append(unique, t)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].Span.Start != unique[j].Span.Start {
			return unique[i].Span.Start < unique[j].Span.Start
		}
		if unique[i].Span.End != unique[j].Span.End {
			return unique[i].Span.End < unique[j].Span.End
		}
		return unique[i].Type < unique[j].Type
	})
	// Ensure non-overlapping: directives/doc segments should already be disjoint;
	// drop any later overlapping token deterministically.
	nonOverlap := unique[:0]
	lastEnd := -1
	for _, t := range unique {
		if t.Span.Start < lastEnd {
			continue
		}
		nonOverlap = append(nonOverlap, t)
		lastEnd = t.Span.End
	}
	return nonOverlap
}

// DocumentIsCart reports whether uri is a .p8 text cart path.
func DocumentIsCart(uri string) bool {
	if strings.HasSuffix(strings.ToLower(uri), ".p8") {
		return true
	}
	if p := uri; strings.HasPrefix(p, "file://") {
		return strings.HasSuffix(strings.ToLower(filepath.Base(p)), ".p8")
	}
	return false
}
