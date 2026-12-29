package analysis

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func (u *Unit) flatOffsetsForOrigin(uri string, offset int) []int {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil || u.Symbols == nil {
		return nil
	}
	origin := u.OriginSources[uri]
	originLen := len(origin)
	if offset < 0 || offset > originLen {
		return nil
	}
	if uri == u.RootURI && offset == originLen && u.rootEOFIsCodeEnd(origin) {
		// Root EOF is the end of the assembled program even when the final
		// line ending/NUL/bare-CR tail was stripped or truncated by loader
		// normalization, or the root contains only include directives.
		return []int{len(u.Assembled.Text)}
	}
	segs := u.Assembled.Map.SegmentsForOrigin(uri)
	if len(segs) == 0 {
		if offset == 0 || offset == originLen {
			if uri == u.RootURI && u.Kind == UnitStandalone && (originLen == 0 || onlyLineEndings(origin)) {
				return []int{0}
			}
			if uri == u.RootURI && u.Kind == UnitCart && u.Cart != nil {
				for _, region := range u.Cart.CodeRegions {
					if region.PayloadSpan.Start == region.PayloadSpan.End && offset == region.PayloadSpan.Start {
						return []int{len(u.Assembled.Text)}
					}
				}
			}
			if uri != u.RootURI && originLen == 0 && offset == 0 {
				for _, contributor := range u.Assembled.Contributors {
					if contributor.URI == uri && len(contributor.Spans) > 0 {
						return []int{contributor.Spans[0].Start}
					}
				}
			}
		}
		return nil
	}
	var out []int
	seen := map[int]bool{}
	add := func(off int) {
		if !seen[off] {
			seen[off] = true
			out = append(out, off)
		}
	}
	for i := range segs {
		seg := &segs[i]
		if offset >= seg.OriginStart && offset < seg.OriginEnd {
			add(seg.FlatStart + (offset - seg.OriginStart))
			continue
		}
		if offset == seg.OriginEnd {
			atEOF := offset == originLen
			atNewline := offset < originLen && (origin[offset] == '\n' || origin[offset] == '\r')
			if atEOF || atNewline {
				add(seg.FlatEnd)
			}
		}
	}
	if len(out) == 0 && leadingBlankOffset(u, uri, offset, origin) {
		for i := range segs {
			if segs[i].OriginStart > offset {
				add(segs[i].FlatStart)
				break
			}
		}
	}
	// Included origins can also end in loader-dropped NUL/bare-CR tails.
	if len(out) == 0 && uri != u.RootURI && offset == originLen {
		last := segs[len(segs)-1]
		if last.OriginEnd >= 0 && last.OriginEnd < originLen {
			tail := origin[last.OriginEnd:originLen]
			hasNUL := false
			for _, c := range tail {
				if c == 0 {
					hasNUL = true
					break
				}
			}
			if hasNUL || (len(tail) > 0 && tail[len(tail)-1] == '\r') {
				add(last.FlatEnd)
			}
		}
	}
	sort.Ints(out)
	return out
}

func (u *Unit) rootEOFIsCodeEnd(origin []byte) bool {
	if u == nil || u.Assembled == nil || u.Symbols == nil {
		return false
	}
	lastByteIsLineEnd := len(origin) > 0 && (origin[len(origin)-1] == '\n' || origin[len(origin)-1] == '\r')
	lastLineDirective := false
	if len(origin) > 0 && !lastByteIsLineEnd {
		start := len(origin)
		for start > 0 && origin[start-1] != '\n' && origin[start-1] != '\r' {
			start--
		}
		line := strings.TrimLeft(string(origin[start:]), " \t")
		lastLineDirective = strings.HasPrefix(line, "#include")
	}
	if lastLineDirective {
		return false
	}
	switch u.Kind {
	case UnitStandalone:
		return true
	case UnitCart:
		if u.Cart == nil || len(u.Cart.CodeRegions) == 0 {
			return false
		}
		last := u.Cart.CodeRegions[len(u.Cart.CodeRegions)-1]
		return last.PayloadSpan.End == len(origin)
	}
	return false
}

func leadingBlankOffset(u *Unit, uri string, offset int, origin []byte) bool {
	if u == nil || offset < 0 || offset >= len(origin) {
		return false
	}
	if u.Kind == UnitCart && uri == u.RootURI {
		if u.Cart == nil {
			return false
		}
		for _, region := range u.Cart.CodeRegions {
			if offset == region.PayloadSpan.Start {
				return origin[offset] == '\r' || origin[offset] == 0
			}
		}
		return false
	}
	if offset != 0 {
		return false
	}
	return origin[0] == '\r' || origin[0] == 0
}

func onlyLineEndings(src []byte) bool {
	for _, c := range src {
		if c != '\n' && c != '\r' {
			return false
		}
	}
	return true
}

func (u *Unit) afterStrippedFinalNewline(uri string, offset int) bool {
	if u == nil {
		return false
	}
	origin := u.OriginSources[uri]
	if offset <= 0 || offset != len(origin) {
		return false
	}
	if origin[offset-1] == '\n' || origin[offset-1] == '\r' {
		return true
	}
	lineStart := offset
	for lineStart > 0 && origin[lineStart-1] != '\n' && origin[lineStart-1] != '\r' {
		lineStart--
	}
	return lineStart < offset && origin[lineStart] == 0
}

func (u *Unit) isFlatSuppressed(offset int) bool {
	if u == nil || u.Assembled == nil {
		return false
	}
	for _, sp := range u.Assembled.SuppressedSyntaxSpans {
		if offset >= sp.Start && offset < sp.End {
			return true
		}
		if offset == sp.End {
			if offset >= len(u.Assembled.Text) {
				return true
			}
			if c := u.Assembled.Text[offset]; c == '\n' || c == '\r' {
				return true
			}
		}
	}
	return false
}

// HoverSuppressedAt reports whether an origin position lies on a token kind
// that must not fall back to budget hover (comments, strings, numbers,
// identifiers, or keywords).
func (u *Unit) HoverSuppressedAt(uri string, offset int) bool {
	if u == nil || u.Tree == nil {
		return false
	}
	for _, flatOff := range u.flatOffsetsForOrigin(uri, offset) {
		tok := tokenContaining(u.Tree.Tokens, flatOff)
		if tok == nil {
			continue
		}
		switch tok.Kind {
		case lexer.TokenLineComment, lexer.TokenLongComment, lexer.TokenString, lexer.TokenLongString,
			lexer.TokenNumber, lexer.TokenIdentifier, lexer.TokenKeyword:
			return true
		}
	}
	return false
}

func (u *Unit) originSpanForFlat(flat source.Span) (string, source.Span, bool) {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return "", source.Span{}, false
	}
	return u.Assembled.Map.MapSpan(flat)
}

// CompleteAt computes completions for an origin document position.
func (u *Unit) CompleteAt(uri string, offset int) *CompletionResult {
	empty := &CompletionResult{IsIncomplete: false, Items: []CompletionItem{}}
	if u == nil || u.Symbols == nil {
		return empty
	}
	origin := u.OriginSources[uri]
	if offset < 0 || offset > len(origin) {
		return empty
	}
	flatOffsets := u.flatOffsetsForOrigin(uri, offset)
	if len(flatOffsets) == 0 {
		return empty
	}
	afterFinalNewline := u.afterStrippedFinalNewline(uri, offset)
	if res, ok := u.completeAnnotationAt(uri, offset, flatOffsets, afterFinalNewline); ok {
		return res
	}
	if trigger, ok := findGlyphTrigger(origin, offset); ok {
		return u.completeGlyphAlias(uri, trigger, flatOffsets, afterFinalNewline)
	}
	prefixStart := offset
	for prefixStart > 0 && isIdentifierByte(origin[prefixStart-1]) {
		prefixStart--
	}
	if prefixStart == offset && prefixStart > 0 && origin[prefixStart-1] == '?' {
		prefixStart--
	}
	prefix := string(origin[prefixStart:offset])
	incomplete := isGlyphAliasProperPrefix(prefix)
	replaceSpan := source.Span{Start: prefixStart, End: offset}
	var merged []CompletionItem
	seen := map[string]bool{}
	for _, flatOff := range flatOffsets {
		res := u.Symbols.completeAt(flatOff, uri, prefix, replaceSpan, afterFinalNewline)
		for _, item := range res.Items {
			key := item.Label + "\x00" + item.Kind + "\x00" + item.SortText + "\x00" + item.Detail
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
	}
	if len(merged) == 0 {
		return &CompletionResult{IsIncomplete: incomplete, Items: []CompletionItem{}}
	}
	sortCompletionItems(merged)
	return &CompletionResult{IsIncomplete: incomplete, Items: merged}
}

func (idx *SymbolIndex) completeAt(flatOffset int, uri, prefix string, replaceSpan source.Span, afterFinalNewline bool) *CompletionResult {
	res := &CompletionResult{IsIncomplete: false, Items: []CompletionItem{}}
	if idx == nil || idx.Unit == nil || idx.Unit.Tree == nil {
		return res
	}
	flat := idx.Unit.Assembled.Text
	if flatOffset < 0 || flatOffset > len(flat) {
		return res
	}
	if idx.Unit.isFlatSuppressed(flatOffset) {
		return res
	}
	tokens := idx.Unit.Tree.Tokens
	if codeSuppressedAt(flat, tokens, flatOffset, afterFinalNewline) {
		return res
	}
	replaceURI := uri
	isMember, triggerChar, triggerFlatPos := memberContextAt(flat, tokens, flatOffset, prefix, afterFinalNewline)
	if isMember {
		items := idx.memberCompletions(flat, triggerFlatPos, triggerChar, prefix, replaceURI, replaceSpan)
		sortCompletionItems(items)
		res.Items = items
		return res
	}
	items := idx.nameCompletions(flatOffset, prefix, replaceURI, replaceSpan)
	sortCompletionItems(items)
	res.Items = items
	return res
}

func memberContextAt(flat []byte, tokens []lexer.Token, flatOffset int, prefix string, afterFinalNewline bool) (bool, byte, int) {
	if afterFinalNewline {
		return false, 0, 0
	}
	prefixStart := flatOffset - len(prefix)
	if prefixStart < 0 || prefixStart > len(flat) {
		return false, 0, 0
	}
	triggerIdx := prevSigTokenIdx(tokens, prefixStart)
	if triggerIdx < 0 {
		return false, 0, 0
	}
	tok := tokens[triggerIdx]
	if tok.Kind != lexer.TokenOperator || (tok.Text != "." && tok.Text != ":") {
		return false, 0, 0
	}
	for i := triggerIdx + 1; i < len(tokens); i++ {
		mid := tokens[i]
		if mid.Span.Start >= prefixStart {
			break
		}
		if mid.Kind == lexer.TokenLongComment {
			continue
		}
		if mid.Kind.IsTrivia() {
			if mid.Kind == lexer.TokenNewline {
				return false, 0, 0
			}
			continue
		}
		return false, 0, 0
	}
	return true, tok.Text[0], tok.Span.Start
}

func codeSuppressedAt(flat []byte, tokens []lexer.Token, offset int, afterFinalNewline bool) bool {
	if offset < 0 || offset > len(flat) {
		return true
	}
	tok := tokenContaining(tokens, offset)
	if tok != nil {
		switch tok.Kind {
		case lexer.TokenLineComment, lexer.TokenLongComment, lexer.TokenString, lexer.TokenLongString, lexer.TokenNumber:
			return true
		}
	}
	if offset > 0 {
		prev := tokenContaining(tokens, offset-1)
		if prev != nil && prev.Span.End == offset {
			if prev.Kind == lexer.TokenLineComment && !afterFinalNewline {
				return true
			}
			if prev.Kind == lexer.TokenNumber && strings.HasSuffix(prev.Text, ".") && !afterFinalNewline {
				return true
			}
			if prev.Invalid && !afterFinalNewline && (prev.Kind == lexer.TokenString || prev.Kind == lexer.TokenLongComment) {
				return true
			}
			if prev.Invalid && prev.Kind == lexer.TokenLongString {
				return true
			}
		}
	}
	return false
}

func inCommentAt(flat []byte, tokens []lexer.Token, offset int, afterFinalNewline bool) bool {
	if tok := tokenContaining(tokens, offset); tok != nil {
		if tok.Kind == lexer.TokenLineComment || tok.Kind == lexer.TokenLongComment {
			return true
		}
	}
	if offset > 0 {
		prev := tokenContaining(tokens, offset-1)
		if prev != nil && prev.Span.End == offset {
			if prev.Kind == lexer.TokenLineComment && !afterFinalNewline {
				return true
			}
			if prev.Kind == lexer.TokenLongComment && prev.Invalid && !afterFinalNewline {
				return true
			}
		}
	}
	return false
}

func tokenContaining(tokens []lexer.Token, offset int) *lexer.Token {
	if offset < 0 || len(tokens) == 0 {
		return nil
	}
	i := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.End > offset })
	if i >= len(tokens) {
		return nil
	}
	if tokens[i].Span.Start <= offset && offset < tokens[i].Span.End {
		return &tokens[i]
	}
	return nil
}

func isIdentifierByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
		(c >= '0' && c <= '9') || c >= 0x80
}

func (idx *SymbolIndex) nameCompletions(flatOffset int, prefix, replaceURI string, replaceSpan source.Span) []CompletionItem {
	cat := catalog.Default()
	scope := idx.scopeAtOffset(flatOffset)
	visibleLocals := idx.visibleLocals(scope, flatOffset)
	nameTaken := map[string]bool{}
	var items []CompletionItem
	for name, bind := range visibleLocals {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		nameTaken[name] = true
		items = append(items, idx.userCompletionItem(bind, name, 1, replaceURI, replaceSpan, flatOffset))
	}
	// Cart globals (including forward declarations), excluding local shadows.
	for name, bind := range idx.Globals {
		if nameTaken[name] || !strings.HasPrefix(name, prefix) {
			continue
		}
		nameTaken[name] = true
		items = append(items, idx.userCompletionItem(bind, name, 3, replaceURI, replaceSpan, flatOffset))
	}
	// Meta-defined globals participate in value-position completion and
	// override built-ins of the same name.
	if idx.Unit != nil && idx.Unit.TypeEnv != nil {
		for _, g := range idx.Unit.TypeEnv.GlobalSymbols() {
			if nameTaken[g.Name] || !strings.HasPrefix(g.Name, prefix) {
				continue
			}
			nameTaken[g.Name] = true
			items = append(items, idx.Unit.metaGlobalCompletionItem(g, 4, replaceURI, replaceSpan))
		}
	}
	// Built-in API functions and callbacks, excluding user/meta shadows.
	for _, e := range cat.RuntimeEntries() {
		if nameTaken[e.Name] || !strings.HasPrefix(e.Name, prefix) {
			continue
		}
		nameTaken[e.Name] = true
		items = append(items, apiCompletionItem(e, 4, replaceURI, replaceSpan))
	}
	for _, kw := range lexer.Keywords() {
		if !strings.HasPrefix(kw, prefix) {
			continue
		}
		items = append(items, CompletionItem{
			Label: kw, Kind: "keyword", SortText: "5:" + kw, FilterText: kw,
			InsertText: kw, InsertTextFormat: "plaintext",
			ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
		})
	}
	for _, sn := range curatedSnippets() {
		match := strings.HasPrefix(sn.Label, prefix) ||
			(sn.FilterText != "" && strings.HasPrefix(sn.FilterText, prefix))
		if !match {
			continue
		}
		items = append(items, CompletionItem{
			Label: sn.Label, Kind: "snippet", Detail: sn.Detail, Documentation: sn.Documentation,
			SortText: "6:" + strings.ToLower(sn.Label) + ":" + sn.Label,
			FilterText: func() string {
				if sn.FilterText != "" {
					return sn.FilterText
				}
				return sn.Label
			}(),
			InsertText: sn.InsertText, InsertTextFormat: "snippet",
			ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
		})
	}
	return items
}

func (idx *SymbolIndex) visibleLocals(scope *Scope, offset int) map[string]*Binding {
	out := map[string]*Binding{}
	if scope == nil {
		return out
	}
	for s := scope; s != nil; s = s.Parent {
		// Latest visible binding in the same scope wins.
		localBest := map[string]*Binding{}
		for _, bind := range s.Bindings {
			if !bind.IsLocal || bind.ImplicitSelf || bind.VisibleFrom < 0 || bind.VisibleFrom > offset {
				continue
			}
			if prev := localBest[bind.Name]; prev == nil || bind.Order > prev.Order {
				localBest[bind.Name] = bind
			}
		}
		for name, bind := range localBest {
			if _, exists := out[name]; !exists {
				out[name] = bind
			}
		}
	}
	return out
}

func (idx *SymbolIndex) userCompletionItem(bind *Binding, name string, group int, replaceURI string, replaceSpan source.Span, offset int) CompletionItem {
	state := bind.functionStateAt(offset)
	kind := "variable"
	isMethod, isFunction := bind.IsMethod, bind.IsFunction
	bindKind := bind.Kind
	if state != nil {
		isMethod, isFunction, bindKind = state.IsMethod, state.IsFunction, state.Kind
	}
	if isMethod {
		kind = "method"
	} else if isFunction {
		kind = "function"
	} else if bindKind == BindTableMember {
		kind = "field"
	}
	sortText := fmt.Sprintf("%d:%s:%s", group, strings.ToLower(name), name)
	detail := idx.bindingDetailAt(bind, offset)
	if idx.Unit != nil {
		detail = idx.Unit.typeAwareCompletionDetail(bind, offset, detail)
	}
	deprecated := false
	if bind.Doc != nil {
		if _, ok := bind.Doc.Tag("deprecated"); ok {
			deprecated = true
		}
	}
	return CompletionItem{
		Label: name, Kind: kind, Detail: detail,
		Documentation: idx.userCompletionMarkdown(bind),
		SortText:      sortText, FilterText: name, InsertText: name,
		InsertTextFormat: "plaintext", ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
		Deprecated: deprecated,
	}
}

func apiCompletionItem(e *catalog.Entry, group int, replaceURI string, replaceSpan source.Span) CompletionItem {
	kind := "function"
	if e.Kind == catalog.KindMethod {
		kind = "method"
	}
	return CompletionItem{
		Label: e.Name, Kind: kind, Detail: e.PrimaryDetail(),
		Documentation: e.SummaryMarkdown(), Deprecated: e.Deprecated,
		SortText:   fmt.Sprintf("%d:%s:%s", group, strings.ToLower(e.Name), e.Name),
		FilterText: e.Name, InsertText: e.Name, InsertTextFormat: "plaintext",
		ReplaceURI: replaceURI, ReplaceSpan: replaceSpan,
	}
}

type snippetDef struct {
	Label, Detail, Documentation, FilterText, InsertText string
}

func curatedSnippets() []snippetDef {
	return []snippetDef{
		{Label: "if", InsertText: "if $1 then\n\t$0\nend"},
		{Label: "if-else", InsertText: "if $1 then\n\t$2\nelse\n\t$0\nend"},
		{Label: "for", InsertText: "for $1 = $2, $3 do\n\t$0\nend"},
		{Label: "while", InsertText: "while $1 do\n\t$0\nend"},
		{Label: "repeat", InsertText: "repeat\n\t$1\nuntil $0"},
		{Label: "function", InsertText: "function $1($2)\n\t$0\nend"},
		{Label: "local function", InsertText: "local function $1($2)\n\t$0\nend"},
		{Label: "? print", FilterText: "?", Detail: "print shorthand", InsertText: "?$1"},
	}
}

func sortCompletionItems(items []CompletionItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.SortText != b.SortText {
			return a.SortText < b.SortText
		}
		if a.Label != b.Label {
			return a.Label < b.Label
		}
		return a.Kind < b.Kind
	})
}

func (idx *SymbolIndex) memberCompletions(flat []byte, triggerPos int, triggerChar byte, prefix, replaceURI string, replaceSpan source.Span) []CompletionItem {
	tokens := idx.Unit.Tree.Tokens
	// Typed/annotated receivers (classes, closed table shapes, string, meta
	// definitions) use member resolution directly.
	var typedReceiver *types.Type
	if idx.Unit != nil && idx.Unit.TypeInfo != nil {
		typedReceiver = idx.Unit.TypeInfo.ReceiverType(triggerPos)
		if typedReceiver != nil && typedReceiver.Dynamic {
			return nil
		}
		if typedReceiver == nil {
			typedReceiver = idx.typedReceiverTypeBefore(tokens, triggerPos)
		}
		if typedReceiver != nil {
			if typedReceiver.IsAnyLike() {
				if idx.receiverHasExplicitAny(tokens, triggerPos) {
					return nil
				}
				// Dynamic escape on a static table prefix still falls back to
				// source-order member snapshots.
			} else if !receiverIsOpenInferredTable(typedReceiver) {
				members, known := types.EnumerateMembers(typedReceiver, idx.Unit.TypeEnv)
				if !known {
					return nil
				}
				var typedItems []CompletionItem
				for _, mem := range members {
					if !strings.HasPrefix(mem.Name, prefix) {
						continue
					}
					typedItems = append(typedItems, idx.Unit.typedMemberCompletionItem(mem, prefix, replaceURI, replaceSpan, 2))
				}
				return typedItems
			}
		}
	}
	// Static member resolution is source-order aware for inferred/open
	// tables and string receivers.
	receiver, isString, ok := idx.resolveReceiverBefore(tokens, triggerPos)
	if !ok {
		if idx.receiverHasMetaGlobalBase(tokens, triggerPos) || idx.receiverIsSelfParamBefore(tokens, triggerPos) {
			if items, found := idx.typedOpenMemberFallback(typedReceiver, prefix, replaceURI, replaceSpan); found {
				return items
			}
		}
		return nil
	}
	if isString {
		if triggerChar != ':' {
			return nil
		}
		cat := catalog.Default()
		names := make([]string, 0, len(cat.StringMethods))
		for name := range cat.StringMethods {
			names = append(names, name)
		}
		sort.Strings(names)
		var items []CompletionItem
		for _, name := range names {
			if !strings.HasPrefix(name, prefix) {
				continue
			}
			e := cat.StringMethods[name]
			items = append(items, apiCompletionItem(e, 4, replaceURI, replaceSpan))
		}
		return items
	}
	if receiver == nil {
		if idx.receiverHasMetaGlobalBase(tokens, triggerPos) {
			if items, found := idx.typedOpenMemberFallback(typedReceiver, prefix, replaceURI, replaceSpan); found {
				return items
			}
		}
		return nil
	}
	mset := receiver.memberSetAt(triggerPos)
	if mset == nil {
		return nil
	}
	typedByName := map[string]types.Member{}
	if idx.Unit.TypeInfo != nil {
		if typed, known := idx.Unit.TypeInfo.ReceiverMembers(triggerPos); known {
			for _, m := range typed {
				typedByName[m.Name] = m
			}
		}
	}
	var items []CompletionItem
	for name, member := range mset.Members {
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		item := idx.userCompletionItem(member, name, 2, replaceURI, replaceSpan, triggerPos)
		if tm, exists := typedByName[name]; exists && idx.Unit.TypeInfo != nil {
			typedItem := idx.Unit.typedMemberCompletionItem(tm, prefix, replaceURI, replaceSpan, 2)
			typedDetail := strings.TrimPrefix(typedItem.Detail, typedItem.Kind+": ")
			if item.Detail == "" {
				item.Detail = typedItem.Detail
			} else if typedDetail != "" && !strings.Contains(item.Detail, typedDetail) {
				item.Detail = item.Detail + " — " + typedDetail
			}
		}
		items = append(items, item)
	}
	return items
}

func (idx *SymbolIndex) receiverHasMetaGlobalBase(tokens []lexer.Token, triggerPos int) bool {
	if idx == nil || idx.Unit == nil || idx.Unit.TypeEnv == nil {
		return false
	}
	i := len(tokens) - 1
	for i >= 0 && tokens[i].Span.End > triggerPos {
		i--
	}
	skipBack := func(j int) int {
		for j >= 0 && tokens[j].Kind.IsTrivia() {
			j--
		}
		return j
	}
	i = skipBack(i)
	if i >= 0 && tokens[i].Kind == lexer.TokenOperator && (tokens[i].Text == "." || tokens[i].Text == ":") {
		i = skipBack(i - 1)
	}
	for i >= 0 {
		tok := tokens[i]
		if tok.Kind != lexer.TokenIdentifier {
			return false
		}
		if gd := idx.Unit.TypeEnv.LookupGlobal(tok.Text); gd != nil && gd.Layer == types.LayerMeta {
			return true
		}
		j := skipBack(i - 1)
		if j >= 0 && tokens[j].Kind == lexer.TokenOperator && (tokens[j].Text == "." || tokens[j].Text == ":") {
			i = skipBack(j - 1)
			continue
		}
		return false
	}
	return false
}

func (idx *SymbolIndex) typedOpenMemberFallback(receiver *types.Type, prefix, replaceURI string, replaceSpan source.Span) ([]CompletionItem, bool) {
	if idx == nil || idx.Unit == nil || receiver == nil || receiver.IsAnyLike() || receiver.Dynamic {
		return nil, false
	}
	members, known := types.EnumerateMembers(receiver, idx.Unit.TypeEnv)
	if !known || len(members) == 0 {
		return nil, false
	}
	var items []CompletionItem
	for _, mem := range members {
		if !strings.HasPrefix(mem.Name, prefix) {
			continue
		}
		items = append(items, idx.Unit.typedMemberCompletionItem(mem, prefix, replaceURI, replaceSpan, 2))
	}
	return items, true
}

// receiverIsSelfParamBefore reports whether the static receiver ending at
// receiverEnd is rooted at an explicit self parameter whose member history is
// not tracked by the symbol builder (for example a method inside an anonymous
// table constructor). Typed member fallback for those receivers is safe.
func (idx *SymbolIndex) receiverIsSelfParamBefore(tokens []lexer.Token, receiverEnd int) bool {
	tokIdx := prevSigTokenIdx(tokens, receiverEnd)
	if tokIdx < 0 {
		return false
	}
	tok := tokens[tokIdx]
	var baseIdx int
	if tok.Kind == lexer.TokenOperator && tok.Text == ")" {
		openIdx := matchOpenParen(tokens, tokIdx)
		if openIdx < 0 || isCallParen(tokens, openIdx) {
			return false
		}
		inner := sigTokenIndices(tokens, openIdx+1, tokIdx)
		if len(inner) == 0 {
			return false
		}
		if len(inner) == 1 {
			return idx.receiverIsSelfParamBefore(tokens, tokens[inner[0]].Span.End)
		}
		base, startIdx, _, ok := parseChainEndingAt(tokens, inner[len(inner)-1])
		if !ok || startIdx != inner[0] {
			return false
		}
		baseIdx = base
	} else {
		base, _, _, ok := parseChainEndingAt(tokens, tokIdx)
		if !ok {
			return false
		}
		baseIdx = base
	}
	if baseIdx < 0 || baseIdx >= len(tokens) {
		return false
	}
	bt := tokens[baseIdx]
	if bt.Kind != lexer.TokenIdentifier || bt.Text != "self" {
		return false
	}
	scope := idx.scopeAtOffset(bt.Span.Start)
	bind := idx.resolveLocalAt(scope, "self", bt.Span.Start)
	return bind != nil && bind.IsLocal && bind.BaseKind == BindParameter && !bind.ImplicitSelf
}

// resolveReceiverBefore parses the static receiver expression immediately
// before receiverEnd (a trigger position) using tokens.
func (idx *SymbolIndex) resolveReceiverBefore(tokens []lexer.Token, receiverEnd int) (*Binding, bool, bool) {
	tokIdx := prevSigTokenIdx(tokens, receiverEnd)
	if tokIdx < 0 {
		return nil, false, false
	}
	tok := tokens[tokIdx]
	if tok.Kind == lexer.TokenString || tok.Kind == lexer.TokenLongString {
		return nil, true, true
	}
	if tok.Kind == lexer.TokenOperator && tok.Text == ")" {
		openIdx := matchOpenParen(tokens, tokIdx)
		if openIdx < 0 {
			return nil, false, false
		}
		if isCallParen(tokens, openIdx) {
			return nil, false, false
		}
		inner := sigTokenIndices(tokens, openIdx+1, tokIdx)
		if len(inner) == 0 {
			return nil, false, false
		}
		if len(inner) == 1 {
			return idx.resolveReceiverBefore(tokens, tokens[inner[0]].Span.End)
		}
		baseIdx, startIdx, keys, ok := parseChainEndingAt(tokens, inner[len(inner)-1])
		if !ok || startIdx != inner[0] {
			return nil, false, false
		}
		return idx.resolveChainBase(tokens, baseIdx, keys, receiverEnd)
	}
	baseIdx, _, keys, ok := parseChainEndingAt(tokens, tokIdx)
	if !ok {
		return nil, false, false
	}
	return idx.resolveChainBase(tokens, baseIdx, keys, receiverEnd)
}

func (idx *SymbolIndex) resolveChainBase(tokens []lexer.Token, baseIdx int, keys []string, atOffset int) (*Binding, bool, bool) {
	if baseIdx < 0 || baseIdx >= len(tokens) || tokens[baseIdx].Kind != lexer.TokenIdentifier {
		return nil, false, false
	}
	scope := idx.scopeAtOffset(tokens[baseIdx].Span.Start)
	base := idx.resolveValueName(scope, tokens[baseIdx].Text, tokens[baseIdx].Span.Start)
	if base == nil {
		return nil, false, false
	}
	bind := base
	for _, key := range keys {
		if bind == nil {
			return nil, false, false
		}
		mset := bind.memberSetAt(atOffset)
		if mset == nil {
			return nil, false, false
		}
		bind = mset.Members[key]
		if bind == nil {
			return nil, false, false
		}
	}
	if bind == nil {
		return nil, false, false
	}
	if bind.isStringAt(atOffset) {
		return bind, true, true
	}
	if bind.memberSetAt(atOffset) != nil {
		return bind, false, true
	}
	return nil, false, false
}

func parseChainEndingAt(tokens []lexer.Token, idx int) (int, int, []string, bool) {
	if idx < 0 || idx >= len(tokens) {
		return -1, -1, nil, false
	}
	var revKeys []string
	cur := idx
	for {
		t := tokens[cur]
		if t.Kind == lexer.TokenOperator && t.Text == "]" {
			openIdx := matchOpenBracket(tokens, cur)
			if openIdx < 0 {
				return -1, -1, nil, false
			}
			inner := sigTokenIndices(tokens, openIdx+1, cur)
			if len(inner) != 1 {
				return -1, -1, nil, false
			}
			key, _, ok := stringTokenContent(tokens[inner[0]])
			if !ok {
				return -1, -1, nil, false
			}
			revKeys = append(revKeys, key)
			prev := prevSigTokenIdx(tokens, tokens[openIdx].Span.Start)
			if prev < 0 {
				return -1, -1, nil, false
			}
			if tokens[prev].Kind == lexer.TokenIdentifier ||
				(tokens[prev].Kind == lexer.TokenOperator && (tokens[prev].Text == "]" || tokens[prev].Text == ")")) {
				cur = prev
				continue
			}
			return -1, -1, nil, false
		}
		if t.Kind == lexer.TokenOperator && t.Text == ")" {
			openIdx := matchOpenParen(tokens, cur)
			if openIdx < 0 || isCallParen(tokens, openIdx) {
				return -1, -1, nil, false
			}
			inner := sigTokenIndices(tokens, openIdx+1, cur)
			if len(inner) == 0 {
				return -1, -1, nil, false
			}
			innerBase, innerStart, innerKeys, ok := parseChainEndingAt(tokens, inner[len(inner)-1])
			if !ok || innerStart != inner[0] {
				return -1, -1, nil, false
			}
			keys := make([]string, 0, len(innerKeys)+len(revKeys))
			keys = append(keys, innerKeys...)
			for i := len(revKeys) - 1; i >= 0; i-- {
				keys = append(keys, revKeys[i])
			}
			return innerBase, openIdx, keys, true
		}
		if t.Kind != lexer.TokenIdentifier {
			return -1, -1, nil, false
		}
		prev := prevSigTokenIdx(tokens, t.Span.Start)
		if prev >= 0 && tokens[prev].Kind == lexer.TokenOperator && tokens[prev].Text == "." &&
			tokensJoinedByTrivia(tokens, prev, cur) {
			prev2 := prevSigTokenIdx(tokens, tokens[prev].Span.Start)
			if prev2 < 0 || !tokensJoinedByTrivia(tokens, prev2, prev) {
				return -1, -1, nil, false
			}
			if tokens[prev2].Kind == lexer.TokenIdentifier ||
				(tokens[prev2].Kind == lexer.TokenOperator && (tokens[prev2].Text == "]" || tokens[prev2].Text == ")")) {
				revKeys = append(revKeys, t.Text)
				cur = prev2
				continue
			}
			return -1, -1, nil, false
		}
		keys := make([]string, len(revKeys))
		for i := range revKeys {
			keys[i] = revKeys[len(revKeys)-1-i]
		}
		return cur, cur, keys, true
	}
}
func matchOpenBracket(tokens []lexer.Token, closeIdx int) int {
	depth := 0
	for i := closeIdx; i >= 0; i-- {
		tok := tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Kind == lexer.TokenOperator && tok.Text == "]" {
			depth++
		} else if tok.Kind == lexer.TokenOperator && tok.Text == "[" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func prevSigTokenIdx(tokens []lexer.Token, beforeOffset int) int {
	for i := len(tokens) - 1; i >= 0; i-- {
		tok := tokens[i]
		if tok.Span.Start >= beforeOffset {
			continue
		}
		if tok.Kind.IsTrivia() {
			continue
		}
		return i
	}
	return -1
}

func tokensJoinedByTrivia(tokens []lexer.Token, leftIdx, rightIdx int) bool {
	if leftIdx < 0 || rightIdx < 0 || leftIdx >= rightIdx || rightIdx >= len(tokens) {
		return false
	}
	for i := leftIdx + 1; i < rightIdx; i++ {
		if !tokens[i].Kind.IsTrivia() {
			return false
		}
	}
	return true
}

func sigTokenIndices(tokens []lexer.Token, from, to int) []int {
	var out []int
	for i := from; i < to && i < len(tokens); i++ {
		if tokens[i].Kind.IsTrivia() {
			continue
		}
		out = append(out, i)
	}
	return out
}

func matchOpenParen(tokens []lexer.Token, closeIdx int) int {
	depth := 0
	for i := closeIdx; i >= 0; i-- {
		tok := tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Kind == lexer.TokenOperator && tok.Text == ")" {
			depth++
		} else if tok.Kind == lexer.TokenOperator && tok.Text == "(" {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (idx *SymbolIndex) resolveValueName(scope *Scope, name string, offset int) *Binding {
	if bind := idx.resolveLocalAt(scope, name, offset); bind != nil {
		return bind
	}
	if g, ok := idx.Globals[name]; ok {
		return g
	}
	return nil
}

func (idx *SymbolIndex) resolveLocalAt(scope *Scope, name string, offset int) *Binding {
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

// --- hover ---

// HoverAt returns the symbol hover for an origin document position.
func (u *Unit) HoverAt(uri string, offset int) *HoverResult {
	if u == nil || u.Symbols == nil {
		return nil
	}
	flatOffsets := u.flatOffsetsForOrigin(uri, offset)
	var result *HoverResult
	seen := false
	for _, flatOff := range flatOffsets {
		h := u.Symbols.hoverAt(flatOff)
		if !seen {
			result = h
			seen = true
			continue
		}
		if !hoverResultsEqual(result, h) {
			return nil
		}
	}
	if !seen {
		return nil
	}
	return result
}

func hoverResultsEqual(a, b *HoverResult) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Markdown == b.Markdown && a.URI == b.URI && a.Span == b.Span && a.HasRange == b.HasRange
}

func (idx *SymbolIndex) hoverAt(flatOffset int) *HoverResult {
	ref := idx.refAt(flatOffset)
	info := idx.Unit.typeInfoAtFlat(flatOffset)
	if ref == nil && info == nil {
		return nil
	}
	var uri string
	var span source.Span
	var hasRange bool
	if ref != nil {
		uri, span, hasRange = idx.Unit.originSpanForFlat(ref.FlatSpan)
	} else if tokSpan, ok := idx.Unit.flatTokenSpanAt(flatOffset); ok {
		uri, span, hasRange = idx.Unit.originSpanForFlat(tokSpan)
	}
	result := &HoverResult{URI: uri, Span: span, HasRange: hasRange && uri != ""}
	if ref != nil && ref.InDoc {
		var md string
		if ref.Binding != nil {
			md = idx.userHoverMarkdownAt(ref.Binding, ref.FlatSpan.Start)
		} else if ref.Builtin != nil {
			md = catalog.Default().HoverMarkdown(ref.Builtin)
		} else if len(ref.Decls) > 0 || idx.Unit.TypeEnv != nil {
			md = idx.Unit.typeDeclMarkdown(idx.Unit.TypeEnv, ref.Name)
		}
		if md == "" {
			return nil
		}
		result.Markdown = md
		return result
	}
	if ref != nil && ref.Binding != nil {
		if info != nil && info.TypedReceiver && info.Kind == "field" && !info.Builtin {
			if md := idx.Unit.typeInfoHoverMarkdown(info, idx.docBlockMarkdown); md != "" {
				result.Markdown = md
				return result
			}
		}
		result.Markdown = idx.userHoverMarkdownAt(ref.Binding, ref.FlatSpan.Start)
		if info != nil {
			result.Markdown = idx.appendResolvedTypeHover(result.Markdown, info)
		} else if idx.Unit.TypeInfo != nil {
			if bindInfo := idx.Unit.typeInfoAtFlat(ref.FlatSpan.Start); bindInfo != nil {
				result.Markdown = idx.appendResolvedTypeHover(result.Markdown, bindInfo)
			}
		}
		if result.Markdown == "" {
			return nil
		}
		return result
	}
	if ref != nil && ref.Builtin != nil {
		if info != nil && (info.DeclURI != "" || info.GlobalDef != nil && info.GlobalDef.Layer > 0) && !info.Builtin {
			if md := idx.Unit.typeInfoHoverMarkdown(info, idx.docBlockMarkdown); md != "" {
				result.Markdown = md
				return result
			}
		}
		result.Markdown = catalog.Default().HoverMarkdown(ref.Builtin)
		if result.Markdown == "" {
			return nil
		}
		return result
	}
	if info != nil && (ref != nil || info.DeclURI != "" || info.Builtin || info.Kind != "field" || info.TypedReceiver) {
		result.Markdown = idx.Unit.typeInfoHoverMarkdown(info, idx.docBlockMarkdown)
		if result.Markdown == "" {
			return nil
		}
		return result
	}
	if ref != nil && len(ref.Decls) > 0 {
		result.Markdown = idx.Unit.typeDeclMarkdown(idx.Unit.TypeEnv, ref.Name)
		if result.Markdown == "" {
			return nil
		}
		return result
	}
	return nil
}

func (idx *SymbolIndex) appendResolvedTypeHover(md string, info *types.TokenInfo) string {
	if md == "" || info == nil {
		return md
	}
	sigs := signatureListForInfo(info)
	var block string
	if len(sigs) > 0 {
		lines := typedFunctionSnippets(info)
		if len(lines) > 0 {
			block = "```lua\n" + strings.Join(lines, "\n") + "\n```"
		}
	} else if info.Type != nil {
		kind := info.Kind
		if kind == "" {
			kind = "value"
		}
		block = "```lua\n(" + kind + ") " + info.Name + ": " + info.Type.String() + "\n```"
	}
	if block == "" || strings.Contains(md, block) {
		return md
	}
	out := strings.TrimSpace(md + "\n\n" + block)
	if info.Deprecated && !strings.Contains(strings.ToLower(md), "deprecated") {
		out += "\n\n**Deprecated.**"
		if strings.TrimSpace(info.DeprecatedText) != "" {
			out += " " + strings.TrimSpace(info.DeprecatedText)
		}
	}
	return out
}

func (idx *SymbolIndex) refAt(flatOffset int) *Ref {
	if idx == nil || idx.Unit != nil && idx.Unit.isFlatSuppressed(flatOffset) {
		return nil
	}
	refs := idx.Refs
	if len(refs) == 0 {
		return nil
	}
	i := sort.Search(len(refs), func(i int) bool { return refs[i].FlatSpan.Start > flatOffset }) - 1
	var best *Ref
	bestLen := 0
	for ; i >= 0; i-- {
		if i < len(idx.refPrefixMaxEnd) && idx.refPrefixMaxEnd[i] <= flatOffset {
			break
		}
		r := &refs[i]
		if r.FlatSpan.Start <= flatOffset && flatOffset < r.FlatSpan.End {
			n := r.FlatSpan.End - r.FlatSpan.Start
			if best == nil || n < bestLen {
				best = r
				bestLen = n
			}
		}
	}
	return best
}

func (idx *SymbolIndex) userHoverMarkdownAt(bind *Binding, offset int) string {
	if bind == nil {
		return ""
	}
	if bind.IsType && idx.Unit != nil && idx.Unit.TypeEnv != nil {
		if extra := idx.Unit.typeDeclMarkdown(idx.Unit.TypeEnv, bind.Name); extra != "" {
			return extra
		}
	}
	state := bind.functionStateAt(offset)
	header := bind.DeclSnippet
	if state != nil {
		header = state.DeclSnippet
	}
	if header == "" && bind.IsType {
		switch bind.TypeTag {
		case "class":
			header = "---@class " + bind.Name
		case "enum":
			header = "---@enum " + bind.Name
		case "alias":
			header = "---@alias " + bind.Name
		default:
			header = bind.Name
		}
	}
	if header == "" {
		header = idx.declarationSnippetAt(bind, state)
	}
	var b strings.Builder
	if header != "" {
		b.WriteString("```lua\n")
		b.WriteString(header)
		b.WriteString("\n```\n\n")
	}
	b.WriteString("**" + userKindLabelAt(bind, state) + "**")
	if loc := idx.primaryDefinitionLabel(bind); loc != "" {
		b.WriteString(" — defined at `" + loc + "`")
	}
	if doc := idx.docBlockMarkdown(bind.Doc); doc != "" {
		b.WriteString("\n\n")
		b.WriteString(doc)
	}
	return b.String()
}

func userKindLabelAt(bind *Binding, state *functionState) string {
	if bind == nil {
		return ""
	}
	if bind.IsType {
		switch bind.TypeTag {
		case "class":
			return "Class"
		case "enum":
			return "Enum"
		default:
			return "Type alias"
		}
	}
	if state != nil {
		if state.IsMethod {
			return "Method"
		}
		if state.IsFunction {
			return "Function"
		}
		switch state.Kind {
		case BindLocal:
			return "Local variable"
		case BindParameter:
			return "Parameter"
		case BindLoopVariable:
			return "Loop variable"
		case BindGlobal:
			return "Global variable"
		case BindTableMember:
			return "Table field"
		default:
			return string(state.Kind)
		}
	}
	if bind.IsMethod {
		return "Method"
	}
	if bind.IsFunction {
		return "Function"
	}
	switch bind.Kind {
	case BindLocal:
		return "Local variable"
	case BindParameter:
		return "Parameter"
	case BindLoopVariable:
		return "Loop variable"
	case BindGlobal:
		return "Global variable"
	case BindTableMember:
		return "Table field"
	default:
		return string(bind.Kind)
	}
}

func (idx *SymbolIndex) declarationSnippetAt(bind *Binding, state *functionState) string {
	if bind == nil {
		return ""
	}
	declSnippet := bind.DeclSnippet
	isFunction, isMethod := bind.IsFunction, bind.IsMethod
	params, vararg := bind.Params, bind.Vararg
	kind := bind.Kind
	fullSpan := bind.FullSpan
	if state != nil {
		declSnippet = state.DeclSnippet
		isFunction, isMethod = state.IsFunction, state.IsMethod
		params, vararg = state.Params, state.Vararg
		kind = state.Kind
		fullSpan = state.FullSpan
	}
	if declSnippet != "" {
		return declSnippet
	}
	if isFunction || isMethod {
		return bind.Name + "(" + paramDisplay(params, vararg) + ")"
	}
	if bind.IsType {
		switch bind.TypeTag {
		case "class":
			return "---@class " + bind.Name
		case "enum":
			return "---@enum " + bind.Name
		case "alias":
			return "---@alias " + bind.Name
		}
	}
	if kind == BindTableMember || kind == BindLocal || kind == BindGlobal {
		if idx != nil && idx.Unit != nil && idx.Unit.Assembled != nil {
			span := fullSpan
			if span.Start >= 0 && span.End <= len(idx.Unit.Assembled.Text) && span.End > span.Start {
				text := strings.TrimSpace(string(idx.Unit.Assembled.Text[span.Start:span.End]))
				if nl := strings.IndexAny(text, "\r\n"); nl >= 0 {
					text = strings.TrimSpace(text[:nl])
				}
				if len(text) > 120 {
					text = text[:117] + "..."
				}
				if text != "" {
					return text
				}
			}
		}
	}
	if kind == BindParameter || kind == BindLoopVariable {
		return bind.Name
	}
	return bind.Name
}

func (idx *SymbolIndex) primaryDefinitionLabel(bind *Binding) string {
	if bind == nil || len(bind.DefinitionSites) == 0 {
		return ""
	}
	loc := bind.DefinitionSites[0]
	path := loc.URI
	if p, ok := source.URIToPath(loc.URI); ok && p != "" {
		path = filepath.ToSlash(p)
	}
	line := 1
	if idx != nil && idx.Unit != nil {
		if raw, ok := idx.Unit.OriginSources[loc.URI]; ok {
			line = source.NewLineIndex(raw).Line(loc.Span.Start) + 1
		}
	}
	return fmt.Sprintf("%s:%d", path, line)
}

func (idx *SymbolIndex) userCompletionMarkdown(bind *Binding) string {
	var parts []string
	if doc := idx.docBlockMarkdown(bind.Doc); doc != "" {
		parts = append(parts, doc)
	}
	if loc := idx.primaryDefinitionLabel(bind); loc != "" {
		parts = append(parts, "Defined at `"+loc+"`")
	}
	return strings.Join(parts, "\n\n")
}

func (idx *SymbolIndex) docBlockMarkdown(doc *luacats.DocBlock) string {
	if doc == nil {
		return ""
	}
	var b strings.Builder
	// Prose paragraphs.
	var para []string
	flush := func() {
		if len(para) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(strings.Join(para, " "))
		para = nil
	}
	for _, line := range doc.Prose {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		para = append(para, line)
	}
	flush()
	var tagLines []string
	for _, tag := range doc.Tags {
		rendered := formatDocTag(tag)
		if rendered != "" {
			tagLines = append(tagLines, rendered)
		}
	}
	if len(tagLines) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		for i, line := range tagLines {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString(line)
		}
	}
	return strings.TrimSpace(b.String())
}

func formatDocTag(tag luacats.DocTag) string {
	rawCode := "`" + strings.ReplaceAll(strings.TrimSpace(tag.Raw), "`", "'") + "`"
	switch tag.Name {
	case "param":
		if ann, err := luacats.ParseParamTag(tag); err == nil {
			opt := ""
			if ann.Optional {
				opt = "?"
			}
			line := fmt.Sprintf("- **@param** `%s%s` (`%s`)", ann.Name, opt, ann.TypeText)
			if ann.Description != "" {
				line += ": " + ann.Description
			}
			return line
		}
	case "return":
		if ann, err := luacats.ParseReturnTag(tag); err == nil {
			typeText := ann.TypeText
			if ann.Variadic {
				typeText = "... " + typeText
			}
			line := fmt.Sprintf("- **@return** `%s`", typeText)
			if ann.Description != "" {
				line += ": " + ann.Description
			}
			return line
		}
	case "type":
		if expr, err := luacats.ParseTypeTag(tag); err == nil {
			return fmt.Sprintf("- **@type** `%s`", expr.Raw)
		}
	case "deprecated":
		line := "- **@deprecated**"
		if strings.TrimSpace(tag.Args) != "" {
			line += " " + strings.TrimSpace(tag.Args)
		}
		return line
	case "class":
		if ann, err := luacats.ParseClassTag(tag); err == nil {
			line := fmt.Sprintf("- **@class** `%s`", ann.Name)
			if ann.Parent != "" {
				line += " : `" + ann.Parent + "`"
			}
			return line
		}
	case "field":
		if ann, err := luacats.ParseFieldTag(tag); err == nil {
			label := ann.Name
			if ann.Indexer {
				label = "[" + ann.KeyText + "]"
			}
			line := fmt.Sprintf("- **@field** `%s` (`%s`)", label, ann.TypeText)
			if ann.Description != "" {
				line += ": " + ann.Description
			}
			return line
		}
	case "alias":
		if ann, err := luacats.ParseAliasTag(tag); err == nil {
			return fmt.Sprintf("- **@alias** `%s` `%s`", ann.Name, ann.TypeText)
		}
	case "enum":
		if ann, err := luacats.ParseEnumTag(tag); err == nil {
			return fmt.Sprintf("- **@enum** `%s`", ann.Name)
		}
	}
	return "- " + rawCode
}

// --- signature help ---

// SignatureHelpAt computes API signature help for an origin document position.
func (u *Unit) SignatureHelpAt(uri string, offset int) *SignatureHelpResult {
	if u == nil || u.Symbols == nil {
		return nil
	}
	afterFinalNewline := u.afterStrippedFinalNewline(uri, offset)
	flatOffsets := u.flatOffsetsForOrigin(uri, offset)
	var first *SignatureHelpResult
	seen := false
	for _, flatOff := range flatOffsets {
		res := u.Symbols.signatureHelpAt(flatOff, afterFinalNewline)
		if !seen {
			first = res
			seen = true
			continue
		}
		if !signatureHelpResultsEqual(first, res) {
			return nil
		}
	}
	if !seen {
		return nil
	}
	return first
}

func signatureHelpResultsEqual(a, b *SignatureHelpResult) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.ActiveSignature != b.ActiveSignature || a.ActiveParameter != b.ActiveParameter || len(a.Signatures) != len(b.Signatures) {
		return false
	}
	for i := range a.Signatures {
		sa, sb := a.Signatures[i], b.Signatures[i]
		if sa.Label != sb.Label || sa.Documentation != sb.Documentation || len(sa.Parameters) != len(sb.Parameters) {
			return false
		}
		for j := range sa.Parameters {
			if sa.Parameters[j] != sb.Parameters[j] {
				return false
			}
		}
	}
	return true
}

type delimFrame struct {
	openIdx int
	kind    byte
	isCall  bool
}

func (idx *SymbolIndex) signatureHelpAt(flatOffset int, afterFinalNewline bool) *SignatureHelpResult {
	if idx == nil || idx.Unit == nil || idx.Unit.Tree == nil {
		return nil
	}
	tokens := idx.Unit.Tree.Tokens
	flat := idx.Unit.Assembled.Text
	if flatOffset < 0 || flatOffset > len(flat) {
		return nil
	}
	// Suppress inside comments (short/long, including the caret at the end of
	// a line comment). Strings are allowed because signature help is useful
	// while typing a string argument.
	if idx.Unit.isFlatSuppressed(flatOffset) || inCommentAt(flat, tokens, flatOffset, afterFinalNewline) {
		return nil
	}
	// String-call sugar (f"x" / f[[x]]) has no delimiter frame; when the caret
	// is inside a string literal directly following a callable prefix, that
	// one-argument call is the innermost call context.
	tok := tokenContaining(tokens, flatOffset)
	if tok == nil {
		tok = unterminatedStringEndingAt(tokens, flatOffset)
	}
	if tok != nil && (tok.Kind == lexer.TokenString || tok.Kind == lexer.TokenLongString) {
		if prev := prevSigTokenIdx(tokens, tok.Span.Start); prev >= 0 && isCallablePrefixToken(tokens, prev) {
			entry, _ := idx.resolveCallTarget(tokens, tokenIndexOf(tokens, tok))
			if entry == nil || len(entry.Signatures) == 0 {
				if res := idx.userSignatureHelpAtToken(tokens, prev, 0, 1, -1); res != nil {
					return res
				}
				return nil
			}
			return buildSignatureHelp(entry, 0, 1)
		}
	}
	var stack []delimFrame
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.Start >= flatOffset {
			break
		}
		if tok.Kind != lexer.TokenOperator {
			continue
		}
		switch tok.Text {
		case "(":
			isCall := isCallParen(tokens, i)
			stack = append(stack, delimFrame{openIdx: i, kind: '(', isCall: isCall})
		case "[":
			stack = append(stack, delimFrame{openIdx: i, kind: '[', isCall: false})
		case "{":
			stack = append(stack, delimFrame{openIdx: i, kind: '{', isCall: isTableCallSugar(tokens, i)})
		case ")", "]", "}":
			want := byte('(')
			if tok.Text == "]" {
				want = '['
			} else if tok.Text == "}" {
				want = '{'
			}
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j].kind == want {
					stack = stack[:j]
					break
				}
			}
		}
	}
	var frame *delimFrame
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].isCall {
			frame = &stack[i]
			break
		}
	}
	if frame == nil {
		return nil
	}
	openTok := tokens[frame.openIdx]
	if openTok.Span.End > flatOffset {
		return nil
	}
	entry, methodName := idx.resolveCallTarget(tokens, frame.openIdx)
	_ = methodName
	// Table-call sugar is always exactly one argument at the value position;
	// do not count commas inside the table constructor as separate arguments.
	activeParam := 0
	argCount := 1
	if frame.kind != '{' {
		// Count top-level commas in this call's active argument list.
		depth := 0
		commas := 0
		anyArgToken := false
		for i := frame.openIdx + 1; i < len(tokens); i++ {
			tok := tokens[i]
			if tok.Kind.IsTrivia() {
				continue
			}
			if tok.Span.Start >= flatOffset {
				break
			}
			if tok.Span.Start == openTok.Span.Start {
				continue
			}
			anyArgToken = true
			if tok.Kind == lexer.TokenOperator {
				switch tok.Text {
				case "(", "[", "{":
					depth++
				case ")", "]", "}":
					if depth > 0 {
						depth--
					}
				case ",":
					if depth == 0 {
						commas++
					}
				}
			}
		}
		activeParam = commas
		argCount = 0
		if anyArgToken {
			argCount = activeParam + 1
		}
	}
	if entry == nil || len(entry.Signatures) == 0 {
		prev := prevSigTokenIdx(tokens, openTok.Span.Start)
		if prev >= 0 {
			return idx.userSignatureHelpAtToken(tokens, prev, activeParam, argCount, openTok.Span.Start)
		}
		return nil
	}
	if frame.kind == '{' {
		// Table-call sugar is one argument at the value position.
		return buildSignatureHelp(entry, 0, 1)
	}
	return buildSignatureHelp(entry, activeParam, argCount)
}

func unterminatedStringEndingAt(tokens []lexer.Token, offset int) *lexer.Token {
	if offset <= 0 || len(tokens) == 0 {
		return nil
	}
	i := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.End >= offset })
	if i < len(tokens) && tokens[i].Span.End == offset && tokens[i].Invalid &&
		(tokens[i].Kind == lexer.TokenString || tokens[i].Kind == lexer.TokenLongString) {
		return &tokens[i]
	}
	return nil
}

func tokenIndexOf(tokens []lexer.Token, target *lexer.Token) int {
	for i := range tokens {
		if &tokens[i] == target {
			return i
		}
	}
	return -1
}

func buildSignatureHelp(entry *catalog.Entry, activeParam, argCount int) *SignatureHelpResult {
	if entry == nil || len(entry.Signatures) == 0 {
		return nil
	}
	activeSig := 0
	for i, sig := range entry.Signatures {
		if signatureMatchesArity(sig, argCount) {
			activeSig = i
			break
		}
	}
	selected := entry.Signatures[activeSig]
	activeParamClamped := activeParam
	if len(selected.Params) == 0 {
		activeParamClamped = 0
	} else if activeParamClamped >= len(selected.Params) {
		activeParamClamped = len(selected.Params) - 1
	}
	res := &SignatureHelpResult{ActiveSignature: activeSig, ActiveParameter: activeParamClamped}
	for _, sig := range entry.Signatures {
		info := SignatureInfo{
			Label:         catalog.SignatureLabel(entry.Name, sig, entry.VariadicReturns),
			Documentation: entry.SummaryMarkdown(),
		}
		labels := catalog.ParamLabels(sig)
		for i, p := range sig.Params {
			label := ""
			if i < len(labels) {
				label = labels[i]
			}
			info.Parameters = append(info.Parameters, SignatureParam{
				Label: label, Documentation: p.Description,
			})
		}
		res.Signatures = append(res.Signatures, info)
	}
	return res
}

func signatureMatchesArity(sig catalog.Signature, argCount int) bool {
	minArgs := 0
	hasVararg := false
	for _, p := range sig.Params {
		if p.Vararg || p.Name == "..." {
			hasVararg = true
			continue
		}
		if !p.Optional {
			minArgs++
		}
	}
	if argCount < minArgs {
		return false
	}
	if hasVararg {
		return true
	}
	return argCount <= len(sig.Params)
}

func isCallParen(tokens []lexer.Token, openIdx int) bool {
	prev := prevSigTokenIdx(tokens, tokens[openIdx].Span.Start)
	if prev < 0 {
		return false
	}
	pt := tokens[prev]
	if pt.Kind == lexer.TokenIdentifier {
		// Exclude function declaration/definition parameter lists, including
		// dotted/colon method chains (function t:m(...)).
		if isFunctionDeclarationNameToken(tokens, prev) {
			return false
		}
		return true
	}
	if pt.Kind == lexer.TokenOperator && (pt.Text == ")" || pt.Text == "]") {
		return true
	}
	return false
}

func isFunctionDeclarationNameToken(tokens []lexer.Token, tokIdx int) bool {
	if tokIdx < 0 || tokIdx >= len(tokens) {
		return false
	}
	cur := tokIdx
	for {
		prev := prevSigTokenIdx(tokens, tokens[cur].Span.Start)
		if prev < 0 {
			return false
		}
		pt := tokens[prev]
		if pt.Kind == lexer.TokenKeyword && pt.Text == "function" {
			return tokensJoinedByTrivia(tokens, prev, cur)
		}
		if pt.Kind == lexer.TokenOperator && (pt.Text == "." || pt.Text == ":") {
			prev2 := prevSigTokenIdx(tokens, pt.Span.Start)
			if prev2 < 0 || tokens[prev2].Kind != lexer.TokenIdentifier {
				return false
			}
			cur = prev2
			continue
		}
		return false
	}
}

func isCallablePrefixToken(tokens []lexer.Token, idx int) bool {
	if idx < 0 || idx >= len(tokens) {
		return false
	}
	tok := tokens[idx]
	if tok.Kind == lexer.TokenIdentifier {
		return true
	}
	return tok.Kind == lexer.TokenOperator && (tok.Text == ")" || tok.Text == "]")
}

func isTableCallSugar(tokens []lexer.Token, braceIdx int) bool {
	prev := prevSigTokenIdx(tokens, tokens[braceIdx].Span.Start)
	return prev >= 0 && isCallablePrefixToken(tokens, prev)
}

func (idx *SymbolIndex) resolveCallTarget(tokens []lexer.Token, openIdx int) (*catalog.Entry, string) {
	prev := prevSigTokenIdx(tokens, tokens[openIdx].Span.Start)
	if prev < 0 {
		return nil, ""
	}
	pt := tokens[prev]
	if pt.Kind != lexer.TokenIdentifier {
		return nil, ""
	}
	beforeName := prevSigTokenIdx(tokens, pt.Span.Start)
	joined := beforeName >= 0 && tokensJoinedByTrivia(tokens, beforeName, prev)
	// Method call form: receiver : name (...)
	if joined && tokens[beforeName].Kind == lexer.TokenOperator && tokens[beforeName].Text == ":" {
		colonPos := tokens[beforeName].Span.Start
		receiver, isString, ok := idx.resolveReceiverBefore(tokens, colonPos)
		if !ok {
			return nil, ""
		}
		if isString || receiver == nil {
			if isString {
				return catalog.Default().LookupStringMethod(pt.Text), pt.Text
			}
			return nil, ""
		}
		// User table methods are not API calls (user functions return null).
		_ = receiver
		return nil, ""
	}
	// Field calls t.name(...) are user/unknown and not API catalog entries.
	if joined && tokens[beforeName].Kind == lexer.TokenOperator && tokens[beforeName].Text == "." {
		return nil, ""
	}
	if joined && tokens[beforeName].Kind == lexer.TokenKeyword && tokens[beforeName].Text == "function" {
		return nil, ""
	}
	scope := idx.scopeAtOffset(pt.Span.Start)
	if idx.resolveLocalAt(scope, pt.Text, pt.Span.Start) != nil {
		return nil, ""
	}
	if _, ok := idx.Globals[pt.Text]; ok {
		return nil, ""
	}
	if idx.Unit != nil && idx.Unit.TypeEnv != nil && idx.Unit.TypeEnv.LookupUserGlobal(pt.Text) != nil {
		return nil, ""
	}
	e := catalog.Default().Lookup(pt.Text)
	if e != nil && (e.Kind == catalog.KindFunction || e.Kind == catalog.KindCallback) {
		return e, pt.Text
	}
	return nil, ""
}

// --- go-to-definition ---

// DefinitionsAt returns user-symbol definition locations for an origin
// document position.
func (u *Unit) DefinitionsAt(uri string, offset int) []SourceLocation {
	if u == nil {
		return nil
	}
	// Optional include-filename go-to-definition.
	if u.Assembled != nil && uri == u.RootURI {
		for _, inc := range u.Assembled.Includes {
			if !inc.HasTarget {
				continue
			}
			if offset >= inc.FilenameSpan.Start && offset < inc.FilenameSpan.End {
				return []SourceLocation{{URI: inc.TargetURI, Span: inc.TargetSpan}}
			}
		}
	}
	if u.Symbols == nil {
		return nil
	}
	var out []SourceLocation
	for _, flatOff := range u.flatOffsetsForOrigin(uri, offset) {
		var info *types.TokenInfo
		if u.TypeInfo != nil {
			info = u.typeInfoAtFlat(flatOff)
		}
		if info != nil && info.DeclURI != "" {
			out = append(out, SourceLocation{URI: info.DeclURI, Span: info.DeclSpan})
			continue
		}
		if info != nil && info.TypedReceiver && info.Kind == "field" &&
			(info.DeclSpan.Start != info.DeclSpan.End) && u.Assembled != nil && u.Assembled.Map != nil {
			if declURI, declSpan, ok := u.Assembled.Map.MapSpan(info.DeclSpan); ok && declURI != "" {
				out = append(out, SourceLocation{URI: declURI, Span: declSpan})
				continue
			}
		}
		if ref := u.Symbols.refAt(flatOff); ref != nil {
			if ref.Binding != nil {
				out = append(out, ref.Binding.DefinitionSites...)
			}
			out = append(out, ref.Decls...)
		}
		if info != nil && len(out) == 0 &&
			(info.Builtin || info.Kind != "field" || info.TypedReceiver) {
			if info.DeclSpan.Start != info.DeclSpan.End && u.Assembled != nil && u.Assembled.Map != nil {
				if declURI, declSpan, ok := u.Assembled.Map.MapSpan(info.DeclSpan); ok && declURI != "" {
					out = append(out, SourceLocation{URI: declURI, Span: declSpan})
				}
			}
		}
	}
	return sortDedupeLocations(out)
}

func sortDedupeLocations(in []SourceLocation) []SourceLocation {
	if len(in) == 0 {
		return nil
	}
	sort.SliceStable(in, func(i, j int) bool {
		if in[i].URI != in[j].URI {
			return in[i].URI < in[j].URI
		}
		if in[i].Span.Start != in[j].Span.Start {
			return in[i].Span.Start < in[j].Span.Start
		}
		return in[i].Span.End < in[j].Span.End
	})
	out := in[:1]
	for _, loc := range in[1:] {
		if loc == out[len(out)-1] {
			continue
		}
		out = append(out, loc)
	}
	return out
}

// --- document symbols ---

// DocumentSymbolsFor returns hierarchical document symbols physically in uri.
func (u *Unit) DocumentSymbolsFor(uri string) []DocumentSymbol {
	if u == nil || u.Symbols == nil {
		return nil
	}
	if u.Kind == UnitCart && uri == u.RootURI && u.Cart != nil {
		return u.cartDocumentSymbols(uri)
	}
	var selected []*OutlineSymbol
	for _, sym := range u.Symbols.OutlineAll {
		if sym != nil && sym.URI == uri {
			selected = append(selected, sym)
		}
	}
	return buildDocumentSymbols(selected)
}

func (u *Unit) cartDocumentSymbols(uri string) []DocumentSymbol {
	if u.Cart == nil || len(u.Cart.CodeRegions) == 0 {
		return nil
	}
	var out []DocumentSymbol
	for _, tab := range u.Cart.Tabs {
		rangeStart := cartOriginAtCodeBoundary(u.Cart, tab.CodeSpan.Start, false)
		rangeEnd := cartOriginAtCodeBoundary(u.Cart, tab.CodeSpan.End, true)
		sel := tab.AnchorSpan
		if tab.Ordinal == 0 {
			sel = firstLineSpanIn(u.Cart.Source, rangeStart)
		}
		var selected []*OutlineSymbol
		for _, sym := range u.Symbols.OutlineAll {
			if sym == nil || sym.URI != uri {
				continue
			}
			if sym.Selection.Start >= rangeStart && sym.Selection.Start <= rangeEnd {
				selected = append(selected, sym)
			}
		}
		children := buildDocumentSymbols(selected)
		if len(children) == 0 {
			continue
		}
		clampDocumentSymbolRanges(children, rangeStart, rangeEnd)
		sortDocumentSymbols(children)
		name := tab.Name
		if name == "" {
			name = fmt.Sprintf("Tab %d", tab.Ordinal+1)
		}
		out = append(out, DocumentSymbol{
			Name: name, Kind: "namespace", URI: uri,
			Range: source.Span{Start: rangeStart, End: rangeEnd}, SelectionRange: sel,
			Children: children,
		})
	}
	return out
}

func buildDocumentSymbols(selected []*OutlineSymbol) []DocumentSymbol {
	if len(selected) == 0 {
		return nil
	}
	// Deduplicate repeated include expansions mapping to the same physical
	// declaration in the origin document.
	seenKey := map[string]bool{}
	var unique []*OutlineSymbol
	for _, sym := range selected {
		key := sym.URI + "|" + itoa(sym.Selection.Start) + ":" + itoa(sym.Selection.End) + "|" +
			itoa(sym.FullSpan.Start) + ":" + itoa(sym.FullSpan.End) + "|" + sym.Name + "|" + sym.Kind
		if seenKey[key] {
			continue
		}
		seenKey[key] = true
		unique = append(unique, sym)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		if unique[i].Selection.Start != unique[j].Selection.Start {
			return unique[i].Selection.Start < unique[j].Selection.Start
		}
		if unique[i].Selection.End != unique[j].Selection.End {
			return unique[i].Selection.End < unique[j].Selection.End
		}
		return unique[i].Name < unique[j].Name
	})
	byBinding := map[*Binding][]*OutlineSymbol{}
	for _, sym := range unique {
		if sym.Binding != nil {
			byBinding[sym.Binding] = append(byBinding[sym.Binding], sym)
		}
	}
	nodeFor := map[*OutlineSymbol]*DocumentSymbol{}
	for _, sym := range unique {
		rng := sym.FullSpan
		if rng.Start > sym.Selection.Start || rng.End < sym.Selection.End || (rng.Start == 0 && rng.End == 0) {
			rng = sym.Selection
		}
		ds := &DocumentSymbol{
			Name: sym.Name, Detail: sym.Detail, Kind: sym.Kind, URI: sym.URI,
			Range: rng, SelectionRange: sym.Selection,
		}
		nodeFor[sym] = ds
	}
	parentOf := map[*OutlineSymbol]*OutlineSymbol{}
	childrenOf := map[*OutlineSymbol][]*OutlineSymbol{}
	var roots []*OutlineSymbol
	for _, sym := range unique {
		var parent *OutlineSymbol
		if sym.ParentBinding != nil {
			candidates := byBinding[sym.ParentBinding]
			for _, c := range candidates {
				if c == sym || c.URI != sym.URI {
					continue
				}
				if c.Selection.Start <= sym.Selection.Start {
					if parent == nil || c.Selection.Start > parent.Selection.Start {
						parent = c
					}
				}
			}
			if parent == nil {
				for _, c := range candidates {
					if c != sym && c.URI == sym.URI {
						parent = c
						break
					}
				}
			}
		}
		// Prevent cycles from malformed/self-referential annotations.
		for p := parent; p != nil; p = parentOf[p] {
			if p == sym {
				parent = nil
				break
			}
		}
		if parent != nil {
			parentOf[sym] = parent
			childrenOf[parent] = append(childrenOf[parent], sym)
		} else {
			roots = append(roots, sym)
		}
	}
	// Attach children in source order and expand parent ranges to cover them.
	var attach func(sym *OutlineSymbol, stack map[*OutlineSymbol]bool) *DocumentSymbol
	attach = func(sym *OutlineSymbol, stack map[*OutlineSymbol]bool) *DocumentSymbol {
		ds := nodeFor[sym]
		if ds == nil || stack[sym] {
			return nil
		}
		stack[sym] = true
		for _, candidate := range childrenOf[sym] {
			if child := attach(candidate, stack); child != nil {
				ds.Children = append(ds.Children, *child)
				if child.URI == ds.URI {
					if child.Range.Start < ds.Range.Start {
						ds.Range.Start = child.Range.Start
					}
					if child.Range.End > ds.Range.End {
						ds.Range.End = child.Range.End
					}
				}
			}
		}
		delete(stack, sym)
		sortDocumentSymbols(ds.Children)
		return ds
	}
	var out []DocumentSymbol
	for _, root := range roots {
		if ds := attach(root, map[*OutlineSymbol]bool{}); ds != nil {
			out = append(out, *ds)
		}
	}
	sortDocumentSymbols(out)
	return out
}

func cartOriginAtCodeBoundary(c *cart.Cart, off int, isEnd bool) int {
	if c == nil || len(c.CodeRegions) == 0 {
		return 0
	}
	base := 0
	for _, r := range c.CodeRegions {
		n := r.PayloadSpan.Len()
		if off >= base && off < base+n {
			return r.PayloadSpan.Start + (off - base)
		}
		if isEnd && off == base+n {
			return r.PayloadSpan.End
		}
		base += n
	}
	return c.CodeRegions[len(c.CodeRegions)-1].PayloadSpan.End
}

func firstLineSpanIn(src []byte, start int) source.Span {
	if start < 0 {
		start = 0
	}
	if start > len(src) {
		start = len(src)
	}
	end := start
	for end < len(src) && src[end] != '\n' && src[end] != '\r' {
		end++
	}
	return source.Span{Start: start, End: end}
}

func clampDocumentSymbolRanges(syms []DocumentSymbol, start, end int) {
	for i := range syms {
		if syms[i].Range.Start < start {
			syms[i].Range.Start = start
		}
		if syms[i].Range.End > end {
			syms[i].Range.End = end
		}
		if syms[i].Range.End < syms[i].Range.Start {
			syms[i].Range.End = syms[i].Range.Start
		}
		if syms[i].SelectionRange.Start < start {
			syms[i].SelectionRange.Start = start
		}
		if syms[i].SelectionRange.End > end {
			syms[i].SelectionRange.End = end
		}
		if syms[i].SelectionRange.End < syms[i].SelectionRange.Start {
			syms[i].SelectionRange.End = syms[i].SelectionRange.Start
		}
		clampDocumentSymbolRanges(syms[i].Children, start, end)
	}
}

func sortDocumentSymbols(syms []DocumentSymbol) {
	sort.SliceStable(syms, func(i, j int) bool {
		a, b := syms[i], syms[j]
		if a.SelectionRange.Start != b.SelectionRange.Start {
			return a.SelectionRange.Start < b.SelectionRange.Start
		}
		if a.SelectionRange.End != b.SelectionRange.End {
			return a.SelectionRange.End < b.SelectionRange.End
		}
		return a.Name < b.Name
	})
}

func (idx *SymbolIndex) scopeAtOffset(offset int) *Scope {
	if idx == nil || idx.RootScope == nil {
		return nil
	}
	flatLen := 0
	if idx.Unit != nil && idx.Unit.Assembled != nil {
		flatLen = len(idx.Unit.Assembled.Text)
	}
	scope := idx.RootScope
	for {
		var next *Scope
		for _, child := range scope.Children {
			if offset >= child.Span.Start && (offset < child.Span.End || (offset == child.Span.End && offset < flatLen)) {
				if next == nil || child.Depth > next.Depth ||
					(child.Depth == next.Depth && child.Span.Len() < next.Span.Len()) {
					next = child
				}
			}
		}
		if next == nil {
			return scope
		}
		scope = next
	}
}

func (idx *SymbolIndex) bindingDetailAt(bind *Binding, offset int) string {
	if bind == nil {
		return ""
	}
	state := bind.functionStateAt(offset)
	isFunction, isMethod := bind.IsFunction, bind.IsMethod
	params, vararg := bind.Params, bind.Vararg
	kind := bind.Kind
	if state != nil {
		isFunction, isMethod = state.IsFunction, state.IsMethod
		params, vararg = state.Params, state.Vararg
		kind = state.Kind
	}
	if isFunction || isMethod {
		return bind.Name + "(" + paramDisplay(params, vararg) + ")"
	}
	if bind.TypeAnnotation != "" {
		return bind.TypeAnnotation
	}
	switch kind {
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

// ResolveSymbolAt returns the resolved reference at an origin document offset,
// or nil when the offset is not on a known symbol reference.
func (u *Unit) ResolveSymbolAt(uri string, offset int) *Ref {
	if u == nil || u.Symbols == nil {
		return nil
	}
	for _, flatOff := range u.flatOffsetsForOrigin(uri, offset) {
		if ref := u.Symbols.refAt(flatOff); ref != nil {
			return ref
		}
	}
	return nil
}

// BindingsInScopeAt returns local/parameter/loop bindings visible at an origin
// document offset, ordered from innermost scope outward and by declaration.
func (u *Unit) BindingsInScopeAt(uri string, offset int) []*Binding {
	if u == nil || u.Symbols == nil {
		return nil
	}
	for _, flatOff := range u.flatOffsetsForOrigin(uri, offset) {
		scope := u.Symbols.scopeAtOffset(flatOff)
		seen := map[string]bool{}
		var out []*Binding
		for s := scope; s != nil; s = s.Parent {
			localBest := map[string]*Binding{}
			for _, bind := range s.Bindings {
				if !bind.IsLocal || bind.ImplicitSelf || bind.VisibleFrom < 0 || bind.VisibleFrom > flatOff {
					continue
				}
				if prev := localBest[bind.Name]; prev == nil || bind.Order > prev.Order {
					localBest[bind.Name] = bind
				}
			}
			var group []*Binding
			for name, bind := range localBest {
				if seen[name] {
					continue
				}
				seen[name] = true
				group = append(group, bind)
			}
			sort.SliceStable(group, func(i, j int) bool { return group[i].Order < group[j].Order })
			out = append(out, group...)
		}
		return out
	}
	return nil
}

// MemberBindingsOf returns the statically collected members of a table binding.
func (u *Unit) MemberBindingsOf(b *Binding) []*Binding {
	if b == nil || b.MemberSet == nil {
		return nil
	}
	out := make([]*Binding, 0, len(b.MemberSet.Members))
	for _, member := range b.MemberSet.Members {
		out = append(out, member)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ReferencesOf returns all indexed references to a binding.
func (u *Unit) ReferencesOf(b *Binding) []Ref {
	if u == nil || u.Symbols == nil || b == nil {
		return nil
	}
	var out []Ref
	for _, ref := range u.Symbols.Refs {
		if ref.Binding == b {
			out = append(out, ref)
		}
	}
	return out
}
