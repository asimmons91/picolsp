package parser

import (
	"fmt"
	"sort"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

type parser struct {
	src           []byte
	tokens        []lexer.Token
	lines         source.LineIndex
	diagnostics   []source.Diagnostic
	pos           int
	suppress      bool
	gotoScopes    []*gotoScope
	lineLimit     int
	loopDepth     int
	atChunkTop    bool
	varargAllowed bool
}

func newParser(src []byte, tokens []lexer.Token, lexical []source.Diagnostic) *parser {
	p := &parser{
		src:           src,
		tokens:        tokens,
		lines:         source.NewLineIndex(src),
		diagnostics:   append([]source.Diagnostic(nil), lexical...),
		varargAllowed: true,
	}
	p.skipTrivia()
	return p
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

func (p *parser) curLine() int { return p.lines.Line(p.curPos()) }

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
		return p.lines.Line(len(p.src))
	}
	return p.lines.Line(p.tokens[i].Span.Start)
}
func (p *parser) lastConsumedLine() int {
	for i := p.pos - 1; i >= 0; i-- {
		tok := &p.tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.End > tok.Span.Start {
			return p.lines.Line(tok.Span.End - 1)
		}
		return p.lines.Line(tok.Span.Start)
	}
	return p.curLine()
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

func (p *parser) foundText() string {
	if t := p.cur(); t != nil {
		if len(t.Text) > 24 {
			return t.Text[:24] + "..."
		}
		return t.Text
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
	if line < 0 || line >= len(p.lines.Starts) {
		return len(p.src)
	}
	if line+1 < len(p.lines.Starts) {
		end := p.lines.Starts[line+1]
		for end > 0 && (p.src[end-1] == '\n' || p.src[end-1] == '\r') {
			end--
		}
		return end
	}
	return len(p.src)
}

func (p *parser) lineBoundaryErrorNode() *Node {
	boundary := len(p.src)
	if p.lineLimit > 0 {
		boundary = p.lineEndOffset(p.lineLimit - 1)
	}
	t := p.cur()
	if t == nil {
		p.report(source.Span{Start: len(p.src), End: len(p.src)}, "unexpected end of line in shorthand expression")
		return &Node{Kind: NodeError, Span: source.Span{Start: len(p.src), End: len(p.src)}}
	}
	p.report(t.Span, "unexpected token across line boundary near '"+p.foundText()+"'")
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
	for i := range p.tokens {
		tok := &p.tokens[i]
		if tok.Kind.IsTrivia() {
			continue
		}
		if tok.Span.Start < cond.Span.Start || tok.Span.End > cond.Span.End {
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

func (p *parser) canUseShorthand(cond *Node, condLine, stmtLine int) bool {
	if condLine != stmtLine || p.cur() == nil || p.curLine() != condLine {
		return false
	}
	if p.isOperator("(") {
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
		Message:  message,
		Span:     span,
	})
}

func (p *parser) reportAtCurrent(format string, args ...any) {
	p.report(p.currentSpan(), fmt.Sprintf(format, args...))
}

func (p *parser) missingNode() *Node {
	pos := p.curPos()
	return &Node{
		Kind:    NodeMissingToken,
		Span:    source.Span{Start: pos, End: pos},
		Missing: true,
	}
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
	entrySuppress := p.suppress
	prevChunkTop := p.atChunkTop
	p.atChunkTop = top
	blockHadError := false
	firstStatement := true
	for !p.atEOF() {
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
		savedSuppress := p.suppress
		if firstStatement && entrySuppress {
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
		if hadError {
			blockHadError = true
		}
		if stmt != nil {
			parts = append(parts, Part{Node: stmt})
		}
	}
	p.atChunkTop = prevChunkTop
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
