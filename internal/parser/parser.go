package parser

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

type parser struct {
	src           []byte
	tokens        []lexer.Token
	lines         source.LineIndex
	logicalLines  source.LineIndex
	logicalEnds   []int
	diagnostics   []source.Diagnostic
	pos           int
	suppress      bool
	gotoScopes    []*gotoScope
	lineLimit     int
	loopDepth     int
	atChunkTop    bool
	varargAllowed bool
	depth         int
	allowEOFDot   bool
	eofDotUsed    bool
	blockStops    map[string]bool
}

func newParser(src []byte, tokens []lexer.Token, lexical []source.Diagnostic) *parser {
	logicalStarts := []int{0}
	logicalEnds := make([]int, 0, 8)
	for _, tok := range tokens {
		if tok.Kind == lexer.TokenNewline {
			logicalEnds = append(logicalEnds, tok.Span.Start)
			logicalStarts = append(logicalStarts, tok.Span.End)
		}
	}
	logicalEnds = append(logicalEnds, len(src))
	p := &parser{
		src:           src,
		tokens:        tokens,
		lines:         source.NewLineIndex(src),
		logicalLines:  source.LineIndex{Starts: logicalStarts},
		logicalEnds:   logicalEnds,
		diagnostics:   append([]source.Diagnostic(nil), lexical...),
		varargAllowed: true,
	}
	p.skipTrivia()
	return p
}

const maxNestingDepth = 512

func (p *parser) enterNesting() bool {
	if p.depth >= maxNestingDepth {
		return false
	}
	p.depth++
	return true
}

func (p *parser) leaveNesting() { p.depth-- }

func (p *parser) nestingLimitNode() *Node {
	start := p.curPos()
	p.reportAtCurrent("nesting too deep")
	var parts []Part
	if p.cur() != nil {
		line := p.curLine()
		for p.cur() != nil && p.curLine() == line && !p.beyondLineLimit() {
			parts = append(parts, Part{Token: p.take()})
		}
	}
	if len(parts) > 0 {
		return p.buildNode(NodeError, parts, start)
	}
	return &Node{Kind: NodeError, Span: source.Span{Start: start, End: start}}
}

func (p *parser) skipTrivia() {
	for p.pos < len(p.tokens) && p.tokens[p.pos].Kind.IsTrivia() {
		p.pos++
	}
}

func (p *parser) atEOF() bool { return p.pos >= len(p.tokens) }

func (p *parser) cur() *lexer.Token {
	if p.pos >= len(p.tokens) {
		return nil
	}
	return &p.tokens[p.pos]
}

func (p *parser) curIndex() int {
	if p.pos >= len(p.tokens) {
		return -1
	}
	return p.pos
}

func (p *parser) curPos() int {
	if t := p.cur(); t != nil {
		return t.Span.Start
	}
	return len(p.src)
}

func (p *parser) lineAtOffset(offset int) int { return p.logicalLines.Line(offset) }

func (p *parser) curLine() int { return p.lineAtOffset(p.curPos()) }

func (p *parser) peekIndex(offset int) int {
	i := p.pos
	for {
		for i < len(p.tokens) && p.tokens[i].Kind.IsTrivia() {
			i++
		}
		if offset == 0 || i >= len(p.tokens) {
			return i
		}
		i++
		offset--
	}
}

func (p *parser) peek(offset int) *lexer.Token {
	i := p.peekIndex(offset)
	if i < 0 || i >= len(p.tokens) {
		return nil
	}
	return &p.tokens[i]
}

func (p *parser) tokenLine(i int) int {
	if i < 0 || i >= len(p.tokens) {
		return p.lineAtOffset(len(p.src))
	}
	return p.lineAtOffset(p.tokens[i].Span.Start)
}

func (p *parser) lastConsumedLine() int {
	for i := p.pos - 1; i >= 0; i-- {
		tok := &p.tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.End > tok.Span.Start {
			return p.lineAtOffset(tok.Span.End - 1)
		}
		return p.lineAtOffset(tok.Span.Start)
	}
	return p.curLine()
}

func (p *parser) lastConsumedTokenIs(op string) bool {
	for i := p.pos - 1; i >= 0; i-- {
		tok := &p.tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		return tok.Kind == lexer.TokenOperator && tok.Text == op
	}
	return false
}

func (p *parser) tokenOnLine() bool {
	if p.cur() == nil {
		return false
	}
	return p.lineLimit == 0 || p.tokenLine(p.curIndex()) == p.lineLimit-1
}

func (p *parser) isKeywordHere(kw string) bool {
	return p.tokenOnLine() && p.isKeyword(kw)
}

func (p *parser) isOperatorHere(op string) bool {
	return p.tokenOnLine() && p.isOperator(op)
}

func (p *parser) tokenKindHere(kind lexer.TokenKind) bool {
	return p.tokenOnLine() && p.tokenKind(kind)
}

func (p *parser) peekSameLine(offset int) bool {
	i := p.peekIndex(offset)
	if i < 0 || i >= len(p.tokens) {
		return false
	}
	if p.lineLimit == 0 {
		return true
	}
	return p.tokenLine(i) == p.lineLimit-1
}

func (p *parser) take() int {
	idx := p.pos
	if idx >= len(p.tokens) {
		return -1
	}
	p.pos++
	p.skipTrivia()
	return idx
}

func (p *parser) takePart(parts *[]Part) int {
	idx := p.take()
	if idx >= 0 {
		*parts = append(*parts, Part{Token: idx})
	}
	return idx
}

func (p *parser) isKeyword(kw string) bool {
	t := p.cur()
	return t != nil && t.Kind == lexer.TokenKeyword && t.Text == kw
}

func (p *parser) isOperator(op string) bool {
	t := p.cur()
	return t != nil && t.Kind == lexer.TokenOperator && t.Text == op
}

func (p *parser) isQuestion() bool {
	t := p.cur()
	return t != nil && t.Kind == lexer.TokenQuestion
}

func (p *parser) matchKeyword(kw string) bool {
	if p.isKeyword(kw) {
		p.take()
		return true
	}
	return false
}

func (p *parser) matchOperator(op string) bool {
	if p.isOperator(op) {
		p.take()
		return true
	}
	return false
}

func (p *parser) tokenKind(kind lexer.TokenKind) bool {
	t := p.cur()
	return t != nil && t.Kind == kind
}

func (p *parser) currentTokenInvalid() bool {
	t := p.cur()
	return t != nil && t.Invalid
}

func (p *parser) nodeHasInvalidToken(n *Node) bool {
	if n == nil {
		return false
	}
	for _, part := range n.Parts {
		if part.Node != nil {
			if p.nodeHasInvalidToken(part.Node) {
				return true
			}
			continue
		}
		if part.Token >= 0 && part.Token < len(p.tokens) && p.tokens[part.Token].Invalid {
			return true
		}
	}
	return false
}

func safeDisplayText(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= 24 {
		return s
	}
	prefix := s
	for len(prefix) > 24 {
		_, size := utf8.DecodeLastRuneInString(prefix)
		if size <= 0 {
			break
		}
		prefix = prefix[:len(prefix)-size]
	}
	return prefix + "..."
}

func (p *parser) foundText() string {
	if t := p.cur(); t != nil {
		return safeDisplayText(t.Text)
	}
	return "<eof>"
}

func (p *parser) currentSpan() source.Span {
	if t := p.cur(); t != nil {
		return t.Span
	}
	n := len(p.src)
	return source.Span{Start: n, End: n}
}

func (p *parser) beyondLineLimit() bool {
	return p.lineLimit > 0 && p.cur() != nil && p.tokenLine(p.curIndex()) != p.lineLimit-1
}

func (p *parser) lineEndOffset(line int) int {
	if line < 0 || line >= len(p.logicalEnds) {
		return len(p.src)
	}
	return p.logicalEnds[line]
}

func (p *parser) lineLimitEndOffset() int {
	if p.lineLimit <= 0 {
		return p.curPos()
	}
	return p.lineEndOffset(p.lineLimit - 1)
}

func (p *parser) boundaryAfterParts(line int, parts []Part) int {
	boundary := p.lineEndOffset(line)
	for _, part := range parts {
		var end int
		if part.Node != nil {
			end = part.Node.Span.End
		} else if part.Token >= 0 && part.Token < len(p.tokens) {
			end = p.tokens[part.Token].Span.End
		}
		if end > boundary {
			boundary = end
		}
	}
	if boundary > len(p.src) {
		boundary = len(p.src)
	}
	return boundary
}

func (p *parser) lineBoundaryErrorNode() *Node {
	boundary := len(p.src)
	if p.lineLimit > 0 {
		boundary = p.lineLimitEndOffset()
	}
	t := p.cur()
	if t == nil {
		p.report(source.Span{Start: boundary, End: boundary}, "unexpected end of line in shorthand expression")
		return &Node{Kind: NodeError, Span: source.Span{Start: boundary, End: boundary}}
	}
	p.report(source.Span{Start: boundary, End: boundary}, "unexpected token across line boundary near '"+p.foundText()+"'")
	// Leave the next line intact for statement recovery; anchor the error
	// marker at the end of the shorthand line instead of consuming it.
	return &Node{Kind: NodeError, Span: source.Span{Start: boundary, End: boundary}}
}

func (p *parser) shorthandConditionOK(cond *Node) bool {
	if cond == nil {
		return false
	}
	depth := 0
	closedFirst := false
	lo := sort.Search(len(p.tokens), func(i int) bool {
		return p.tokens[i].Span.Start >= cond.Span.Start
	})
	for i := lo; i < len(p.tokens); i++ {
		tok := &p.tokens[i]
		if tok.Span.Start >= cond.Span.End {
			break
		}
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.End > cond.Span.End {
			continue
		}
		if tok.Kind == lexer.TokenOperator && tok.Text == "(" {
			if closedFirst {
				return false
			}
			depth++
			continue
		}
		if tok.Kind == lexer.TokenOperator && tok.Text == ")" && depth > 0 {
			depth--
			if depth == 0 {
				closedFirst = true
			}
		}
	}
	return closedFirst
}

func (p *parser) canUseShorthand(cond *Node, condLine, stmtLine, stmtPhysLine int) bool {
	if condLine != stmtLine || p.cur() == nil || p.curLine() != condLine {
		return false
	}
	if p.isOperator("(") {
		return false
	}
	// PICO-8 rejects shorthand if the initial condition (including any long
	// comment/string newline inside or before it) or the first body token is
	// not on the same physical source line as the if/while keyword. Once the
	// body starts, logical newline tokens bound the body.
	if p.lines.Line(cond.Span.Start) != stmtPhysLine {
		return false
	}
	if cond.Span.End > cond.Span.Start && p.lines.Line(cond.Span.End-1) != stmtPhysLine {
		return false
	}
	if p.lines.Line(p.curPos()) != stmtPhysLine {
		return false
	}
	return p.shorthandConditionOK(cond)
}

func (p *parser) report(span source.Span, message string) {
	if p.suppress {
		return
	}
	p.suppress = true
	p.diagnostics = append(p.diagnostics, source.Diagnostic{
		Code:     "syntax-error",
		Severity: source.SeverityError,
		Message:  strings.ToValidUTF8(message, "\uFFFD"),
		Span:     span,
	})
}

func (p *parser) reportAtCurrent(format string, args ...any) {
	if p.currentTokenInvalid() {
		return
	}
	if p.lineLimit > 0 && p.cur() != nil && p.beyondLineLimit() {
		pos := p.lineLimitEndOffset()
		p.report(source.Span{Start: pos, End: pos}, fmt.Sprintf(format, args...))
		return
	}
	p.report(p.currentSpan(), fmt.Sprintf(format, args...))
}

func (p *parser) missingNode() *Node {
	pos := p.curPos()
	if p.lineLimit > 0 && (p.cur() == nil || p.beyondLineLimit()) {
		pos = p.lineLimitEndOffset()
	}
	return &Node{
		Kind:    NodeMissingToken,
		Span:    source.Span{Start: pos, End: pos},
		Missing: true,
	}
}

// missingExpected reports a missing expected token/name. When the current
// token is on a later logical line or beyond the active shorthand line limit,
// the diagnostic and missing-token marker are anchored at the end of the
// previous consumed line so the next line's statement is left untouched.
func (p *parser) missingExpected(parts []Part, message string) *Node {
	line := p.lastConsumedLine()
	if p.cur() == nil || p.beyondLineLimit() || p.tokenLine(p.curIndex()) != line {
		pos := p.boundaryAfterParts(line, parts)
		span := source.Span{Start: pos, End: pos}
		if !p.currentTokenInvalid() {
			p.report(span, message)
		}
		return &Node{Kind: NodeMissingToken, Span: span, Missing: true}
	}
	if p.currentTokenInvalid() {
		p.suppress = true
		start := p.curPos()
		idx := p.take()
		return p.buildNode(NodeError, []Part{{Token: idx}}, start)
	}
	p.report(p.currentSpan(), message)
	return p.missingNode()
}

// missingExpectedRecover reports a missing expression token/name and consumes
// stray same-line tokens up to a recovery boundary (`;`, block terminator, or
// end of logical line). It is used by delimiter/name positions where leaving a
// stray token unconsumed would turn it into a duplicate same-span statement
// diagnostic.
func (p *parser) missingExpectedRecover(parts []Part, message string) *Node {
	line := p.lastConsumedLine()
	if p.cur() == nil || p.beyondLineLimit() || p.tokenLine(p.curIndex()) != line {
		return p.missingExpected(parts, message)
	}
	start := p.curPos()
	if p.currentTokenInvalid() {
		p.suppress = true
	} else {
		p.report(p.currentSpan(), message)
	}
	var errParts []Part
	var closers []string
recover:
	for p.cur() != nil && p.tokenOnLine() && p.curLine() == line {
		if p.isBlockTerminator() || p.isOperator(";") {
			break
		}
		t := p.cur()
		if len(closers) == 0 {
			if p.isOperator(",") || p.isOperator(")") || p.isOperator("]") || p.isOperator("}") ||
				p.invalidTokenRecoveryStop() {
				break
			}
		}
		if t.Kind == lexer.TokenOperator {
			switch t.Text {
			case "(":
				closers = append(closers, ")")
			case "[":
				closers = append(closers, "]")
			case "{":
				closers = append(closers, "}")
			case ")", "]", "}":
				if len(closers) == 0 || closers[len(closers)-1] != t.Text {
					break recover
				}
				closers = closers[:len(closers)-1]
			}
		}
		errParts = append(errParts, Part{Token: p.take()})
	}
	if len(errParts) > 0 {
		return p.buildNode(NodeError, errParts, start)
	}
	return p.missingNode()
}

func (p *parser) expectedClosingAhead(closing string) bool {
	line := p.curLine()
	for off := 1; ; off++ {
		idx := p.peekIndex(off)
		if idx < 0 || idx >= len(p.tokens) {
			return false
		}
		tok := &p.tokens[idx]
		if p.tokenLine(idx) != line {
			return false
		}
		if tok.Kind == lexer.TokenKeyword {
			switch tok.Text {
			case "end", "else", "elseif", "until":
				return false
			}
		}
		if tok.Kind == lexer.TokenOperator {
			if tok.Text == closing {
				return true
			}
			switch tok.Text {
			case ";", ")", "]", "}":
				return false
			}
		}
	}
}

// missingDelimiterRecover recovers from an expected closing delimiter. It
// consumes stray same-line tokens up to the requested delimiter or a
// statement/expression boundary, leaving sync tokens for the caller.
func (p *parser) missingDelimiterRecover(parts []Part, message, closing string) *Node {
	line := p.lastConsumedLine()
	if p.cur() == nil || p.beyondLineLimit() || p.tokenLine(p.curIndex()) != line {
		return p.missingExpected(parts, message)
	}
	start := p.curPos()
	if p.currentTokenInvalid() {
		p.suppress = true
	} else {
		p.report(p.currentSpan(), message)
	}
	var errParts []Part
	for p.cur() != nil && p.tokenOnLine() && p.curLine() == line {
		if p.isBlockTerminator() || p.isOperator(";") || p.isOperatorHere(closing) ||
			p.isOperator(")") || p.isOperator("]") || p.isOperator("}") ||
			p.invalidTokenRecoveryStop() {
			break
		}
		if p.isOperator(",") && (len(errParts) > 0 || !p.expectedClosingAhead(closing)) {
			break
		}
		errParts = append(errParts, Part{Token: p.take()})
	}
	if len(errParts) > 0 {
		return p.buildNode(NodeError, errParts, start)
	}
	return p.missingNode()
}

func (p *parser) isRecoverySync() bool {
	if p.isBlockTerminator() || p.isOperator(";") || p.isOperator(",") ||
		p.isOperator(")") || p.isOperator("]") || p.isOperator("}") {
		return true
	}
	if t := p.cur(); t != nil {
		_, _, ok := binaryInfo(t)
		return ok
	}
	return false
}

func (p *parser) expectKeyword(parts *[]Part, kw string) bool {
	if p.isKeyword(kw) {
		p.takePart(parts)
		return true
	}
	p.reportAtCurrent("expected '%s' near '%s'", kw, p.foundText())
	*parts = append(*parts, Part{Node: p.missingNode()})
	return false
}

func (p *parser) expectOperator(parts *[]Part, op string) bool {
	if p.isOperator(op) {
		p.takePart(parts)
		return true
	}
	p.reportAtCurrent("expected '%s' near '%s'", op, p.foundText())
	*parts = append(*parts, Part{Node: p.missingNode()})
	return false
}

func (p *parser) expectKind(parts *[]Part, kind lexer.TokenKind, what string) bool {
	if p.tokenKind(kind) {
		p.takePart(parts)
		return true
	}
	p.reportAtCurrent("expected %s near '%s'", what, p.foundText())
	*parts = append(*parts, Part{Node: p.missingNode()})
	return false
}

func (p *parser) buildNode(kind NodeKind, parts []Part, fallback int) *Node {
	n := &Node{Kind: kind, Parts: parts}
	min, max := -1, -1
	for _, part := range parts {
		var sp source.Span
		if part.Node != nil {
			sp = part.Node.Span
		} else if part.Token >= 0 && part.Token < len(p.tokens) {
			sp = p.tokens[part.Token].Span
		} else {
			continue
		}
		if min < 0 || sp.Start < min {
			min = sp.Start
		}
		if max < 0 || sp.End > max {
			max = sp.End
		}
	}
	if min < 0 {
		min, max = fallback, fallback
	}
	if max < min {
		max = min
	}
	n.Span = source.Span{Start: min, End: max}
	return n
}

func (p *parser) parseChunk() *Node {
	block := p.parseBlock(nil, true)
	root := &Node{
		Kind:  NodeChunk,
		Span:  source.Span{Start: 0, End: len(p.src)},
		Parts: []Part{{Node: block}},
	}
	p.validateGotos(root)
	sort.SliceStable(p.diagnostics, func(i, j int) bool {
		a, b := p.diagnostics[i], p.diagnostics[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		return a.Message < b.Message
	})
	return root
}

func (p *parser) parseBlock(stops map[string]bool, top bool) *Node {
	var parts []Part
	startPos := p.curPos()
	if p.lineLimit > 0 && (p.cur() == nil || p.beyondLineLimit()) {
		startPos = p.lineLimitEndOffset()
	}
	entrySuppress := p.suppress
	prevChunkTop := p.atChunkTop
	prevBlockStops := p.blockStops
	p.atChunkTop = top
	p.blockStops = stops
	blockHadError := false
	firstStatement := true
	lastDiagStart := -1
	for !p.atEOF() {
		if p.beyondLineLimit() {
			break
		}
		if !top && p.isKeywordAny(stops) {
			break
		}
		if p.isOperator(";") {
			tok := p.take()
			stmt := &Node{Kind: NodeEmptyStmt, Span: p.tokens[tok].Span, Parts: []Part{{Token: tok}}}
			parts = append(parts, Part{Node: stmt})
			continue
		}
		before := p.pos
		diagStart := len(p.diagnostics)
		savedSuppress := p.suppress
		if (firstStatement && entrySuppress) || (p.cur() != nil && p.curPos() == lastDiagStart) {
			p.suppress = true
		} else {
			p.suppress = false
		}
		firstStatement = false
		stmt := p.parseStatement()
		hadError := p.suppress
		p.suppress = savedSuppress
		if p.pos == before && !p.atEOF() {
			tok := p.take()
			if !hadError {
				p.suppress = false
				p.report(p.tokens[tok].Span, fmt.Sprintf("unexpected token '%s'", p.tokens[tok].Text))
				p.suppress = savedSuppress
			}
			hadError = true
			stmt = &Node{Kind: NodeError, Span: p.tokens[tok].Span, Parts: []Part{{Token: tok}}}
		}
		lastDiagStart = -1
		if p.cur() != nil && len(p.diagnostics) > diagStart {
			for _, d := range p.diagnostics[diagStart:] {
				if d.Span.Start == p.curPos() {
					lastDiagStart = d.Span.Start
				}
			}
		}
		if hadError || p.nodeHasInvalidToken(stmt) {
			blockHadError = true
		}
		if stmt != nil {
			parts = append(parts, Part{Node: stmt})
		}
	}
	p.atChunkTop = prevChunkTop
	p.blockStops = prevBlockStops
	if blockHadError {
		p.suppress = true
	} else {
		p.suppress = entrySuppress
	}
	return p.buildNode(NodeBlock, parts, startPos)
}

func (p *parser) isKeywordAny(set map[string]bool) bool {
	if len(set) == 0 {
		return false
	}
	t := p.cur()
	if t == nil || t.Kind != lexer.TokenKeyword {
		return false
	}
	return set[t.Text]
}

func (p *parser) isActiveBlockTerminator() bool {
	t := p.cur()
	if t == nil || t.Kind != lexer.TokenKeyword {
		return false
	}
	switch t.Text {
	case "end", "else", "elseif", "until":
		return p.blockStops != nil && p.blockStops[t.Text]
	default:
		return false
	}
}

func (p *parser) isBlockTerminator() bool {
	if p.cur() == nil || p.cur().Kind != lexer.TokenKeyword {
		return false
	}
	switch p.cur().Text {
	case "end", "else", "elseif", "until":
		return true
	default:
		return false
	}
}

func (p *parser) isStatementStarter() bool {
	t := p.cur()
	if t == nil {
		return false
	}
	if t.Kind == lexer.TokenQuestion {
		return true
	}
	if t.Kind == lexer.TokenOperator && t.Text == "::" {
		return true
	}
	if t.Kind != lexer.TokenKeyword {
		return false
	}
	switch t.Text {
	case "local", "function", "if", "while", "for", "repeat", "do", "return", "break", "goto":
		return true
	default:
		return false
	}
}
