package analysis

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

type annotationContextKind int

const (
	annotationCtxNone annotationContextKind = iota
	annotationCtxTag
	annotationCtxParamName
	annotationCtxFieldName
	annotationCtxCastName
	annotationCtxType
	annotationCtxDiagnosticKind
	annotationCtxDiagnosticCodes
)

type annotationLineContext struct {
	kind            annotationContextKind
	tagName         string
	replStart       int
	replEnd         int
	prefix          string
	followedBySpace bool
	priorCodes      bool
}

type annotationDocBlock struct {
	doc         *luacats.DocBlock
	currentLine int
	targetNode  *parser.Node
}

var supportedAnnotationTagSet = func() map[string]bool {
	m := map[string]bool{}
	for _, tag := range luacats.SupportedTags() {
		m[tag.Name] = true
	}
	return m
}()

// completeAnnotationAt attempts annotation-aware completion for a position
// inside a `---` doc comment. The boolean result reports whether the position
// was recognized as an annotation slot, allowing empty completion lists to
// suppress generic comment/glyph completion.
func (u *Unit) completeAnnotationAt(uri string, offset int, flatOffsets []int, afterFinalNewline bool) (*CompletionResult, bool) {
	if u == nil || u.Assembled == nil || u.Tree == nil || afterFinalNewline {
		return nil, false
	}
	handled := false
	var merged []CompletionItem
	seen := map[string]bool{}
	for _, flatOff := range flatOffsets {
		if flatOff < 0 || flatOff > len(u.Assembled.Text) || u.isFlatSuppressed(flatOff) {
			continue
		}
		items, ok := u.annotationCompletionAtFlat(uri, offset, flatOff)
		if !ok {
			continue
		}
		handled = true
		for _, item := range items {
			key := item.Label + "\x00" + item.Kind + "\x00" + item.SortText + "\x00" + item.Detail
			if seen[key] {
				continue
			}
			seen[key] = true
			merged = append(merged, item)
		}
	}
	if !handled {
		return nil, false
	}
	sortCompletionItems(merged)
	return &CompletionResult{IsIncomplete: false, Items: merged, Annotation: true}, true
}

func (u *Unit) annotationCompletionAtFlat(uri string, originOffset, flatOff int) ([]CompletionItem, bool) {
	tokens := u.Tree.Tokens
	tokIdx := lineCommentTokenIndexAt(tokens, flatOff)
	if tokIdx < 0 {
		return nil, false
	}
	tok := tokens[tokIdx]
	if tok.Kind != lexer.TokenLineComment || !tok.Doc || !annotationDocCommentStartsLine(tokens, tokIdx) {
		return nil, false
	}
	if u.Assembled.Map == nil {
		return nil, false
	}
	originURI, originTokSpan, ok := u.Assembled.Map.MapSpan(tok.Span)
	if !ok || originURI != uri {
		return nil, false
	}
	src := u.OriginSources[uri]
	if originTokSpan.Start < 0 || originTokSpan.End > len(src) ||
		originOffset < originTokSpan.Start || originOffset > originTokSpan.End {
		return nil, false
	}
	raw := string(src[originTokSpan.Start:originTokSpan.End])
	if !strings.HasPrefix(raw, "---") || strings.HasPrefix(raw, "----") {
		return nil, false
	}
	docLine := luacats.NewDocLine(raw, 0)
	cursorText := originOffset - originTokSpan.Start - docLine.TextStart
	if cursorText < 0 || cursorText > len(docLine.Text) {
		return nil, false
	}
	ctx, handled := scanAnnotationLine(docLine.Text, cursorText)
	if !handled {
		return nil, false
	}
	block := collectAnnotationDocBlock(u, tokens, tokIdx)
	items := u.buildAnnotationItems(ctx, block, flatOff)
	replStart := originTokSpan.Start + docLine.TextStart + ctx.replStart
	replEnd := originTokSpan.Start + docLine.TextStart + ctx.replEnd
	if replStart < originTokSpan.Start || replEnd > originTokSpan.End || replStart > replEnd {
		replStart, replEnd = originOffset, originOffset
	}
	replaceSpan := source.Span{Start: replStart, End: replEnd}
	for i := range items {
		items[i].ReplaceURI = uri
		items[i].ReplaceSpan = replaceSpan
	}
	return items, true
}

func lineCommentTokenIndexAt(tokens []lexer.Token, offset int) int {
	if len(tokens) == 0 {
		return -1
	}
	if offset >= 0 {
		i := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.End > offset })
		if i < len(tokens) && tokens[i].Kind == lexer.TokenLineComment &&
			tokens[i].Span.Start <= offset && offset < tokens[i].Span.End {
			return i
		}
	}
	if offset > 0 {
		i := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.End > offset-1 })
		if i < len(tokens) && tokens[i].Kind == lexer.TokenLineComment &&
			tokens[i].Span.Start <= offset-1 && offset-1 < tokens[i].Span.End &&
			tokens[i].Span.End == offset {
			return i
		}
	}
	return -1
}

func annotationDocCommentStartsLine(tokens []lexer.Token, idx int) bool {
	for j := idx - 1; j >= 0; j-- {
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

func collectAnnotationDocBlock(u *Unit, tokens []lexer.Token, tokIdx int) annotationDocBlock {
	startIdx := tokIdx
	for {
		j := startIdx - 1
		for j >= 0 && tokens[j].Kind == lexer.TokenWhitespace {
			j--
		}
		if j < 0 || tokens[j].Kind != lexer.TokenNewline {
			break
		}
		j--
		if j >= 0 && tokens[j].Kind == lexer.TokenLineComment && tokens[j].Doc &&
			annotationDocCommentStartsLine(tokens, j) {
			startIdx = j
			continue
		}
		break
	}
	endIdx := tokIdx
	for {
		j := endIdx + 1
		if j >= len(tokens) || tokens[j].Kind != lexer.TokenNewline {
			break
		}
		j++
		for j < len(tokens) && tokens[j].Kind == lexer.TokenWhitespace {
			j++
		}
		if j < len(tokens) && tokens[j].Kind == lexer.TokenLineComment && tokens[j].Doc &&
			annotationDocCommentStartsLine(tokens, j) {
			endIdx = j
			continue
		}
		break
	}
	var lines []luacats.DocLine
	currentLine := -1
	for i := startIdx; i <= endIdx; i++ {
		tok := tokens[i]
		if tok.Kind == lexer.TokenLineComment && tok.Doc && annotationDocCommentStartsLine(tokens, i) {
			if i == tokIdx {
				currentLine = len(lines)
			}
			lines = append(lines, luacats.NewDocLine(tok.Text, tok.Span.Start))
		}
	}
	span := source.Span{Start: tokens[startIdx].Span.Start, End: tokens[endIdx].Span.End}
	block := annotationDocBlock{
		doc: luacats.ParseDocLines(lines, span), currentLine: currentLine,
	}
	j := endIdx + 1
	if j < len(tokens) && tokens[j].Kind == lexer.TokenNewline {
		k := j + 1
		for k < len(tokens) && tokens[k].Kind == lexer.TokenWhitespace {
			k++
		}
		if k < len(tokens) && !tokens[k].Kind.IsTrivia() {
			if u != nil && u.Tree != nil {
				block.targetNode = findAnnotationTargetNode(u.Tree, k)
			}
		}
	}
	return block
}

func findAnnotationTargetNode(tree *parser.Tree, tokenIdx int) *parser.Node {
	if tree == nil || tree.Root == nil || tokenIdx < 0 {
		return nil
	}
	var candidates []*parser.Node
	var walk func(*parser.Node)
	walk = func(n *parser.Node) {
		if n == nil {
			return
		}
		if types.FirstTokenIdx(tree, n) == tokenIdx {
			candidates = append(candidates, n)
		}
		for _, ch := range n.Children() {
			walk(ch)
		}
	}
	walk(tree.Root)
	priority := []parser.NodeKind{
		parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt,
		parser.NodeAssignStmt, parser.NodeLocalDeclStmt, parser.NodeReturnStmt,
		parser.NodeTableField, parser.NodeTableExpr, parser.NodeFunctionExpr,
	}
	for _, kind := range priority {
		for _, c := range candidates {
			if c.Kind == kind {
				return c
			}
		}
	}
	return nil
}

func isHorizSpace(c byte) bool { return c == ' ' || c == '\t' }

func scanAnnotationLine(text string, cursor int) (annotationLineContext, bool) {
	if cursor < 0 || cursor > len(text) {
		return annotationLineContext{}, false
	}
	lead := 0
	for lead < len(text) && isHorizSpace(text[lead]) {
		lead++
	}
	if lead >= len(text) || text[lead] != '@' {
		return annotationLineContext{}, false
	}
	tagNameEnd := lead + 1
	for tagNameEnd < len(text) && !isHorizSpace(text[tagNameEnd]) {
		tagNameEnd++
	}
	if cursor > lead && cursor <= tagNameEnd {
		return annotationLineContext{
			kind: annotationCtxTag, replStart: lead, replEnd: cursor,
			prefix:          text[lead+1 : cursor],
			followedBySpace: cursor < len(text) && isHorizSpace(text[cursor]),
		}, true
	}
	tagName := text[lead+1 : tagNameEnd]
	if !supportedAnnotationTagSet[tagName] {
		return annotationLineContext{}, false
	}
	argsStart := tagNameEnd
	for argsStart < len(text) && isHorizSpace(text[argsStart]) {
		argsStart++
	}
	if cursor <= argsStart {
		return scanAnnotationTagPayload(tagName, "", cursor)
	}
	return scanAnnotationTagPayload(tagName, text[argsStart:cursor], argsStart)
}

func scanAnnotationTagPayload(tagName, payload string, base int) (annotationLineContext, bool) {
	switch tagName {
	case "type", "vararg":
		return scanTypeSubContext(payload, base, 0, tagName)
	case "overload":
		return scanTypeSubContext(payload, base, 0, tagName)
	case "return":
		return scanReturnPayload(payload, base)
	case "param":
		return scanParamPayload(payload, base)
	case "field":
		return scanFieldPayload(payload, base)
	case "cast":
		return scanCastPayload(payload, base)
	case "alias", "enum":
		return scanNameThenTypePayload(payload, base, tagName)
	case "class":
		return scanClassPayload(payload, base)
	case "generic":
		return scanGenericPayload(payload, base)
	case "diagnostic":
		return scanDiagnosticPayload(payload, base)
	default:
		return annotationLineContext{}, false
	}
}

func scanTypeSubContext(payload string, base, typeStart int, tagName string) (annotationLineContext, bool) {
	if typeStart < 0 {
		typeStart = 0
	}
	cursor := base + len(payload)
	i := typeStart
	for i < len(payload) && isHorizSpace(payload[i]) {
		i++
	}
	if i >= len(payload) {
		return annotationLineContext{
			kind: annotationCtxType, tagName: tagName, replStart: cursor, replEnd: cursor,
		}, true
	}
	sub := payload[i:]
	res, ok := scanTypePrefix(sub)
	if !ok {
		if expr, _, err := luacats.ParseTypePrefix(sub); err == nil && expr != nil {
			// A complete valid type ending at the cursor, or followed by
			// whitespace/description text, is not a completable slot.
			if expr.End == len(sub) ||
				(expr.End < len(sub) && isHorizSpace(sub[expr.End])) {
				return annotationLineContext{}, false
			}
		}
		// Malformed/incomplete type text still belongs to a type slot: mark
		// it handled with a non-matching prefix so glyph aliases do not take
		// over inside annotation type positions.
		tokStart := len(sub)
		for tokStart > 0 && !isHorizSpace(sub[tokStart-1]) {
			tokStart--
		}
		rel := i + tokStart
		return annotationLineContext{
			kind: annotationCtxType, tagName: tagName,
			replStart: base + rel, replEnd: cursor, prefix: sub[tokStart:],
		}, true
	}
	rel := i + res.tokenStart
	if rel > len(payload) {
		rel = len(payload)
	}
	return annotationLineContext{
		kind: annotationCtxType, tagName: tagName,
		replStart: base + rel, replEnd: cursor, prefix: payload[rel:],
	}, true
}

func scanNameThenTypePayload(payload string, base int, tagName string) (annotationLineContext, bool) {
	if payload == "" {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	end := 0
	for end < len(payload) && !isHorizSpace(payload[end]) {
		end++
	}
	if end >= len(payload) {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	return scanTypeSubContext(payload, base, end, tagName)
}

func scanReturnPayload(payload string, base int) (annotationLineContext, bool) {
	if strings.HasPrefix(payload, "...") {
		return scanTypeSubContext(payload, base, 3, "return")
	}
	if payload != "" && strings.Trim(payload, ".") == "" {
		return annotationLineContext{}, false
	}
	return scanTypeSubContext(payload, base, 0, "return")
}

func annotationNameTokenEnd(s string, start int, allowDots bool) int {
	if start >= len(s) {
		return start
	}
	end := start
	if allowDots && s[end] == '.' {
		for end < len(s) && s[end] == '.' && end-start < 3 {
			end++
		}
		return end
	}
	for end < len(s) && isIdentifierByte(s[end]) {
		end++
	}
	return end
}

func scanParamPayload(payload string, base int) (annotationLineContext, bool) {
	cursor := base + len(payload)
	if payload == "" {
		return annotationLineContext{
			kind: annotationCtxParamName, replStart: cursor, replEnd: cursor,
		}, true
	}
	pos := 0
	if payload[pos] == '[' {
		closeRel := strings.IndexByte(payload[pos+1:], ']')
		if closeRel < 0 {
			innerStart := pos + 1
			for innerStart < len(payload) && isHorizSpace(payload[innerStart]) {
				innerStart++
			}
			return annotationLineContext{
				kind:      annotationCtxParamName,
				replStart: base + innerStart, replEnd: cursor, prefix: payload[innerStart:],
			}, true
		}
		closeAbs := pos + 1 + closeRel
		return scanTypeSubContext(payload, base, closeAbs+1, "param")
	}
	nameStart := pos
	nameEnd := annotationNameTokenEnd(payload, pos, true)
	if nameEnd == nameStart {
		return annotationLineContext{}, false
	}
	if nameEnd == len(payload) {
		return annotationLineContext{
			kind:      annotationCtxParamName,
			replStart: base + nameStart, replEnd: cursor, prefix: payload[nameStart:],
		}, true
	}
	next := payload[nameEnd]
	if next == '?' {
		after := nameEnd + 1
		if after == len(payload) {
			return annotationLineContext{}, false
		}
		if !isHorizSpace(payload[after]) {
			return annotationLineContext{}, false
		}
		return scanTypeSubContext(payload, base, after, "param")
	}
	if !isHorizSpace(next) {
		return annotationLineContext{}, false
	}
	return scanTypeSubContext(payload, base, nameEnd, "param")
}

func annotationVisibilityPrefixEnd(payload string) int {
	for _, vis := range []string{"public", "private", "protected", "package"} {
		if strings.HasPrefix(payload, vis) && len(payload) > len(vis) && isHorizSpace(payload[len(vis)]) {
			return len(vis)
		}
	}
	return 0
}

func annotationSkipQuoted(s string, i int) int {
	if i >= len(s) || (s[i] != '"' && s[i] != '\'') {
		return i
	}
	quote := s[i]
	i++
	for i < len(s) {
		if s[i] == '\\' {
			if i+1 < len(s) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if s[i] == quote {
			return i + 1
		}
		i++
	}
	return len(s)
}

func scanFieldPayload(payload string, base int) (annotationLineContext, bool) {
	cursor := base + len(payload)
	pos := 0
	if payload == "" {
		return annotationLineContext{
			kind: annotationCtxFieldName, replStart: cursor, replEnd: cursor,
		}, true
	}
	if end := annotationVisibilityPrefixEnd(payload); end > 0 {
		pos = end
		for pos < len(payload) && isHorizSpace(payload[pos]) {
			pos++
		}
		if pos >= len(payload) {
			return annotationLineContext{
				kind: annotationCtxFieldName, replStart: cursor, replEnd: cursor,
			}, true
		}
	}
	if payload[pos] == '[' {
		depth := 1
		closeIdx := -1
		for i := pos + 1; i < len(payload); {
			if payload[i] == '"' || payload[i] == '\'' {
				i = annotationSkipQuoted(payload, i)
				continue
			}
			switch payload[i] {
			case '[':
				depth++
			case ']':
				depth--
				if depth == 0 {
					closeIdx = i
				}
			}
			if closeIdx >= 0 {
				break
			}
			i++
		}
		if closeIdx < 0 {
			return scanTypeSubContext(payload, base, pos+1, "field")
		}
		after := closeIdx + 1
		i := after
		for i < len(payload) && isHorizSpace(payload[i]) {
			i++
		}
		if i < len(payload) && payload[i] == ':' {
			i++
		}
		return scanTypeSubContext(payload, base, i, "field")
	}
	nameStart := pos
	nameEnd := annotationNameTokenEnd(payload, pos, false)
	if nameEnd == nameStart {
		return annotationLineContext{}, false
	}
	if nameEnd == len(payload) {
		return annotationLineContext{
			kind:      annotationCtxFieldName,
			replStart: base + nameStart, replEnd: cursor, prefix: payload[nameStart:],
		}, true
	}
	next := payload[nameEnd]
	if next == '?' {
		after := nameEnd + 1
		if after == len(payload) {
			return annotationLineContext{}, false
		}
		if !isHorizSpace(payload[after]) {
			return annotationLineContext{}, false
		}
		return scanTypeSubContext(payload, base, after, "field")
	}
	if !isHorizSpace(next) {
		return annotationLineContext{}, false
	}
	return scanTypeSubContext(payload, base, nameEnd, "field")
}

func scanCastPayload(payload string, base int) (annotationLineContext, bool) {
	cursor := base + len(payload)
	pos := 0
	for pos < len(payload) && isHorizSpace(payload[pos]) {
		pos++
	}
	if pos >= len(payload) {
		return annotationLineContext{
			kind: annotationCtxCastName, replStart: cursor, replEnd: cursor,
		}, true
	}
	nameStart := pos
	nameEnd := annotationNameTokenEnd(payload, pos, false)
	if nameEnd == nameStart {
		return annotationLineContext{}, false
	}
	if nameEnd == len(payload) {
		return annotationLineContext{
			kind:      annotationCtxCastName,
			replStart: base + nameStart, replEnd: cursor, prefix: payload[nameStart:],
		}, true
	}
	if !isHorizSpace(payload[nameEnd]) {
		return annotationLineContext{}, false
	}
	return scanTypeSubContext(payload, base, nameEnd, "cast")
}

func scanClassPayload(payload string, base int) (annotationLineContext, bool) {
	if payload == "" {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	end := 0
	for end < len(payload) && !isHorizSpace(payload[end]) && payload[end] != ':' && payload[end] != '<' {
		end++
	}
	if end == 0 || end >= len(payload) {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	i := end
	for i < len(payload) && isHorizSpace(payload[i]) {
		i++
	}
	if i >= len(payload) {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	switch payload[i] {
	case ':':
		return scanTypeSubContext(payload, base, i+1, "class")
	case '<':
		return scanClassGenerics(payload, base, i+1, "class")
	default:
		return annotationLineContext{kind: annotationCtxNone}, true
	}
}

func scanClassGenerics(payload string, base, start int, tagName string) (annotationLineContext, bool) {
	colonPos := -1
	angleDepth := 0
	bracketDepth := 0
	for i := start; i < len(payload); {
		c := payload[i]
		if c == '"' || c == '\'' {
			i = annotationSkipQuoted(payload, i)
			continue
		}
		switch c {
		case '{', '(', '[':
			bracketDepth++
		case '}', ')', ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '<':
			angleDepth++
		case '>':
			if angleDepth > 0 {
				angleDepth--
			} else {
				return scanClassAfterGenerics(payload, base, i+1, tagName)
			}
		case ',':
			if angleDepth == 0 && bracketDepth == 0 {
				colonPos = -1
			}
		case ':':
			if angleDepth == 0 && bracketDepth == 0 && colonPos < 0 {
				colonPos = i
			}
		}
		i++
	}
	if colonPos >= 0 {
		return scanTypeSubContext(payload, base, colonPos+1, tagName)
	}
	return annotationLineContext{kind: annotationCtxNone}, true
}

func scanClassAfterGenerics(payload string, base, after int, tagName string) (annotationLineContext, bool) {
	i := after
	for i < len(payload) && isHorizSpace(payload[i]) {
		i++
	}
	if i < len(payload) && payload[i] == ':' {
		return scanTypeSubContext(payload, base, i+1, tagName)
	}
	return annotationLineContext{}, false
}

func scanGenericPayload(payload string, base int) (annotationLineContext, bool) {
	if payload == "" {
		return annotationLineContext{kind: annotationCtxNone}, true
	}
	colonPos := -1
	angleDepth := 0
	bracketDepth := 0
	for i := 0; i < len(payload); {
		c := payload[i]
		if c == '"' || c == '\'' {
			i = annotationSkipQuoted(payload, i)
			continue
		}
		switch c {
		case '{', '(', '[':
			bracketDepth++
		case '}', ')', ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '<':
			angleDepth++
		case '>':
			if angleDepth > 0 {
				angleDepth--
			}
		case ',':
			if angleDepth == 0 && bracketDepth == 0 {
				colonPos = -1
			}
		case ':':
			if angleDepth == 0 && bracketDepth == 0 && colonPos < 0 {
				colonPos = i
			}
		}
		i++
	}
	if colonPos >= 0 {
		return scanTypeSubContext(payload, base, colonPos+1, "generic")
	}
	return annotationLineContext{kind: annotationCtxNone}, true
}

func isDiagnosticToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func scanDiagnosticPayload(payload string, base int) (annotationLineContext, bool) {
	cursor := base + len(payload)
	if payload == "" {
		return annotationLineContext{
			kind: annotationCtxDiagnosticKind, replStart: cursor, replEnd: cursor,
		}, true
	}
	colon := strings.IndexByte(payload, ':')
	if colon < 0 {
		if !isDiagnosticToken(payload) {
			return annotationLineContext{}, false
		}
		return annotationLineContext{
			kind: annotationCtxDiagnosticKind, replStart: base, replEnd: cursor, prefix: payload,
		}, true
	}
	restStart := colon + 1
	i := restStart
	for i < len(payload) && isHorizSpace(payload[i]) {
		i++
	}
	if i >= len(payload) {
		return annotationLineContext{
			kind: annotationCtxDiagnosticCodes, replStart: cursor, replEnd: cursor,
		}, true
	}
	rest := payload[i:]
	if !strings.Contains(rest, ",") {
		if strings.ContainsAny(rest, " \t") || !isDiagnosticToken(rest) {
			return annotationLineContext{}, false
		}
		return annotationLineContext{
			kind: annotationCtxDiagnosticCodes, replStart: base + i, replEnd: cursor, prefix: rest,
		}, true
	}
	lastComma := strings.LastIndexByte(rest, ',')
	tail := rest[lastComma+1:]
	lead := 0
	for lead < len(tail) && isHorizSpace(tail[lead]) {
		lead++
	}
	if lead == len(tail) {
		return annotationLineContext{
			kind: annotationCtxDiagnosticCodes, replStart: cursor, replEnd: cursor, priorCodes: true,
		}, true
	}
	token := tail[lead:]
	if strings.ContainsAny(token, " \t") || !isDiagnosticToken(token) {
		return annotationLineContext{}, false
	}
	return annotationLineContext{
		kind: annotationCtxDiagnosticCodes, priorCodes: true,
		replStart: base + i + lastComma + 1 + lead, replEnd: cursor, prefix: token,
	}, true
}
