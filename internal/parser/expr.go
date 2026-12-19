package parser

import (
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

const (
	precOr      = 1
	precAnd     = 2
	precCompare = 3
	precBitOr   = 4
	precBitXor  = 5
	precBitAnd  = 6
	precShift   = 7
	precConcat  = 8
	precAdd     = 9
	precMul     = 10
	precUnary   = 11
	precPower   = 12
)

func binaryInfo(tok *lexer.Token) (prec int, rightAssoc bool, ok bool) {
	if tok == nil {
		return 0, false, false
	}
	if tok.Kind == lexer.TokenKeyword {
		switch tok.Text {
		case "or":
			return precOr, false, true
		case "and":
			return precAnd, false, true
		}
		return 0, false, false
	}
	if tok.Kind != lexer.TokenOperator {
		return 0, false, false
	}
	switch tok.Text {
	case "==", "~=", "!=", "<", "<=", ">", ">=":
		return precCompare, false, true
	case "|":
		return precBitOr, false, true
	case "~", "^^":
		return precBitXor, false, true
	case "&":
		return precBitAnd, false, true
	case "<<", ">>", ">>>", "<<>", ">><":
		return precShift, false, true
	case "..":
		return precConcat, true, true
	case "+", "-":
		return precAdd, false, true
	case "*", "/", "%", "\\":
		return precMul, false, true
	case "^":
		return precPower, true, true
	}
	return 0, false, false
}

func (p *parser) isUnaryStart(tok *lexer.Token) bool {
	if tok == nil {
		return false
	}
	if tok.Kind == lexer.TokenKeyword {
		return tok.Text == "not"
	}
	if tok.Kind != lexer.TokenOperator {
		return false
	}
	switch tok.Text {
	case "#", "-", "~", "@", "%", "$":
		return true
	default:
		return false
	}
}

func (p *parser) canStartExpression() bool {
	t := p.cur()
	if t == nil {
		return false
	}
	if p.isUnaryStart(t) {
		return true
	}
	switch t.Kind {
	case lexer.TokenIdentifier, lexer.TokenNumber, lexer.TokenString, lexer.TokenLongString,
		lexer.TokenQuestion:
		return true
	case lexer.TokenKeyword:
		switch t.Text {
		case "nil", "true", "false", "function":
			return true
		}
	case lexer.TokenOperator:
		if t.Text == "..." || t.Text == "(" || t.Text == "{" {
			return true
		}
	}
	return false
}

func isExprSync(t *lexer.Token) bool {
	if t == nil {
		return true
	}
	if t.Kind == lexer.TokenKeyword {
		switch t.Text {
		case "then", "do", "end", "else", "elseif", "until":
			return true
		}
	}
	if t.Kind == lexer.TokenOperator {
		switch t.Text {
		case ",", ";", ")", "]", "}", "=":
			return true
		}
	}
	return false
}

func (p *parser) invalidTokenRecoveryStop() bool {
	if p.isStatementStarter() {
		return true
	}
	t := p.cur()
	if t == nil || t.Kind != lexer.TokenIdentifier {
		return false
	}
	next := p.peek(1)
	if next == nil || p.tokenLine(p.peekIndex(1)) != p.curLine() {
		return false
	}
	if next.Kind == lexer.TokenString || next.Kind == lexer.TokenLongString {
		return true
	}
	if next.Kind != lexer.TokenOperator {
		return false
	}
	switch next.Text {
	case "=", ",", "(", "{", ".", "[", ":":
		return true
	}
	return isCompoundAssignmentOperator(next)
}

func (p *parser) invalidTokenErrorNode() *Node {
	t := p.cur()
	p.suppress = true
	start := t.Span.Start
	line := p.curLine()
	idx := p.take()
	parts := []Part{{Token: idx}}
	for p.cur() != nil && p.curLine() == line && !p.isBlockTerminator() && !p.isOperator(";") &&
		!p.isOperator(",") && !p.isOperator(")") && !p.isOperator("]") && !p.isOperator("}") &&
		!p.invalidTokenRecoveryStop() {
		next := p.take()
		parts = append(parts, Part{Token: next})
	}
	return p.buildNode(NodeError, parts, start)
}

func (p *parser) expressionErrorNode() *Node {
	if p.lineLimit > 0 && (p.cur() == nil || p.beyondLineLimit()) {
		pos := p.lineLimitEndOffset()
		span := source.Span{Start: pos, End: pos}
		if !p.currentTokenInvalid() {
			p.report(span, "expected expression near '"+p.foundText()+"'")
		}
		return &Node{Kind: NodeError, Span: span}
	}
	t := p.cur()
	if t == nil {
		p.report(source.Span{Start: len(p.src), End: len(p.src)}, "expected expression near <eof>")
		return &Node{Kind: NodeError, Span: source.Span{Start: len(p.src), End: len(p.src)}}
	}
	if t.Invalid {
		// The lexer already emitted the diagnostic for this token. Consume
		// the malformed expression remainder up to a statement boundary so
		// recovery does not report a second generic error.
		return p.invalidTokenErrorNode()
	}
	p.report(t.Span, "expected expression near '"+p.foundText()+"'")
	if isExprSync(t) {
		pos := t.Span.Start
		return &Node{Kind: NodeError, Span: source.Span{Start: pos, End: pos}}
	}
	start := t.Span.Start
	idx := p.take()
	parts := []Part{{Token: idx}}
	if t.Kind == lexer.TokenOperator && p.tokenOnLine() && p.canStartExpression() {
		if operand := p.parseUnaryExpression(); operand != nil {
			parts = append(parts, Part{Node: operand})
		}
	}
	return p.buildNode(NodeError, parts, start)
}

func (p *parser) parseExpression(minPrec int) *Node {
	prevAllowEOFDot := p.allowEOFDot
	p.allowEOFDot = false
	defer func() { p.allowEOFDot = prevAllowEOFDot }()
	if p.beyondLineLimit() {
		return p.lineBoundaryErrorNode()
	}
	if !p.enterNesting() {
		return p.nestingLimitNode()
	}
	defer p.leaveNesting()
	left := p.parseUnaryExpression()
	if left == nil {
		return p.expressionErrorNode()
	}
	for {
		if p.beyondLineLimit() {
			break
		}
		t := p.cur()
		prec, rightAssoc, ok := binaryInfo(t)
		if !ok || prec < minPrec {
			break
		}
		opTok := p.take()
		nextMin := prec + 1
		if rightAssoc {
			nextMin = prec
		}
		right := p.parseExpression(nextMin)
		left = p.buildNode(NodeBinaryExpr, []Part{
			{Node: left},
			{Token: opTok},
			{Node: right},
		}, left.Span.Start)
	}
	return left
}

func (p *parser) parseUnaryExpression() *Node {
	t := p.cur()
	if t == nil {
		return nil
	}
	if p.isUnaryStart(t) {
		opTok := p.take()
		operand := p.parseExpression(precUnary)
		return p.buildNode(NodeUnaryExpr, []Part{
			{Token: opTok},
			{Node: operand},
		}, p.tokens[opTok].Span.Start)
	}
	return p.parsePostfixExpression()
}

func isPrefixExpression(n *Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case NodeNameExpr, NodeParenExpr, NodeCallExpr, NodeMethodCallExpr,
		NodeIndexExpr, NodeFieldExpr:
		return true
	default:
		return false
	}
}

func (p *parser) parsePostfixExpression() *Node {
	base := p.parsePrimaryExpression()
	if base == nil {
		return nil
	}
	if !isPrefixExpression(base) {
		return base
	}
	for {
		if p.beyondLineLimit() {
			break
		}
		t := p.cur()
		if t == nil {
			break
		}
		switch {
		case t.Kind == lexer.TokenOperator && t.Text == "(":
			base = p.parseCallArgs(base)
		case t.Kind == lexer.TokenOperator && t.Text == "[":
			open := p.take()
			index := p.parseExpression(1)
			var parts []Part
			parts = append(parts, Part{Node: base}, Part{Token: open}, Part{Node: index})
			if p.isOperatorHere("]") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				parts = append(parts, Part{Node: p.missingDelimiterRecover(parts, fmt.Sprintf("expected ']' near '%s'", p.foundText()), "]")})
				if p.isOperatorHere("]") {
					parts = append(parts, Part{Token: p.take()})
				}
			}
			base = p.buildNode(NodeIndexExpr, parts, base.Span.Start)
		case t.Kind == lexer.TokenOperator && t.Text == ".":
			dot := p.take()
			var parts []Part
			parts = append(parts, Part{Node: base}, Part{Token: dot})
			if p.tokenKindHere(lexer.TokenIdentifier) {
				parts = append(parts, Part{Token: p.take()})
			} else if p.cur() == nil && p.lineLimit == 0 && p.allowEOFDot {
				// PICO-8 0.2.7 accepts truncated field access at EOF in
				// standalone statement expressions and their assignment
				// targets, not inside larger expressions.
				p.eofDotUsed = true
				parts = append(parts, Part{Node: p.missingNode()})
			} else {
				parts = append(parts, Part{Node: p.missingExpectedRecover(parts, fmt.Sprintf("expected field name near '%s'", p.foundText()))})
			}
			base = p.buildNode(NodeFieldExpr, parts, base.Span.Start)
		case t.Kind == lexer.TokenOperator && t.Text == ":":
			colon := p.take()
			var parts []Part
			parts = append(parts, Part{Node: base}, Part{Token: colon})
			if p.tokenKindHere(lexer.TokenIdentifier) {
				parts = append(parts, Part{Token: p.take()})
			} else {
				parts = append(parts, Part{Node: p.missingExpectedRecover(parts, fmt.Sprintf("expected method name near '%s'", p.foundText()))})
			}
			base = p.parseCallArgsWithParts(NodeMethodCallExpr, parts, base.Span.Start)
		case t.Kind == lexer.TokenString || t.Kind == lexer.TokenLongString:
			arg := p.parsePrimaryExpression()
			base = p.buildNode(NodeCallExpr, []Part{{Node: base}, {Node: arg}}, base.Span.Start)
		case t.Kind == lexer.TokenOperator && t.Text == "{":
			arg := p.parsePrimaryExpression()
			base = p.buildNode(NodeCallExpr, []Part{{Node: base}, {Node: arg}}, base.Span.Start)
		default:
			return base
		}
	}
	return base
}

func (p *parser) parseCallArgs(base *Node) *Node {
	return p.parseCallArgsWithParts(NodeCallExpr, []Part{{Node: base}}, base.Span.Start)
}

func (p *parser) parseCallArgsWithParts(kind NodeKind, parts []Part, fallback int) *Node {
	if p.tokenOnLine() {
		if t := p.cur(); t != nil && (t.Kind == lexer.TokenString || t.Kind == lexer.TokenLongString ||
			(t.Kind == lexer.TokenOperator && t.Text == "{")) {
			arg := p.parsePrimaryExpression()
			parts = append(parts, Part{Node: arg})
			return p.buildNode(kind, parts, fallback)
		}
	}
	if !p.isOperatorHere("(") {
		parts = append(parts, Part{Node: p.missingExpectedRecover(parts, fmt.Sprintf("expected '(' near '%s'", p.foundText()))})
		return p.buildNode(kind, parts, fallback)
	}
	open := p.take()
	parts = append(parts, Part{Token: open})
	needExpr := false
	for p.cur() != nil && !p.isOperatorHere(")") && !p.beyondLineLimit() &&
		!p.isBlockTerminator() && !p.isOperator(";") {
		arg := p.parseExpression(1)
		parts = append(parts, Part{Node: arg})
		needExpr = false
		if p.isOperatorHere(",") {
			parts = append(parts, Part{Token: p.take()})
			needExpr = true
			continue
		}
		if p.isOperatorHere(")") {
			break
		}
		if p.cur() == nil || p.beyondLineLimit() || p.curLine() != p.lastConsumedLine() {
			break
		}
		line := p.lastConsumedLine()
		msg := fmt.Sprintf("expected ',' or ')' near '%s'", p.foundText())
		start := p.curPos()
		if !p.currentTokenInvalid() {
			p.report(p.currentSpan(), msg)
		}
		var errParts []Part
		for p.cur() != nil && p.tokenOnLine() && p.curLine() == line && !p.isRecoverySync() {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, start)})
		}
		if p.isOperatorHere(",") {
			parts = append(parts, Part{Token: p.take()})
			needExpr = true
			continue
		}
		break
	}
	if needExpr {
		parts = append(parts, Part{Node: p.expressionErrorNode()})
	}
	if p.isOperatorHere(")") {
		parts = append(parts, Part{Token: p.take()})
	} else if p.cur() == nil || p.beyondLineLimit() || p.tokenLine(p.curIndex()) != p.lastConsumedLine() {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected ')' near '%s'", p.foundText()))})
	} else {
		p.reportAtCurrent("expected ')' near '%s'", p.foundText())
		line := p.lastConsumedLine()
		var errParts []Part
		for p.cur() != nil && !p.isOperatorHere(")") && !p.beyondLineLimit() && p.curLine() == line &&
			!p.isBlockTerminator() && !p.isOperator(";") {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
		}
		if p.isOperatorHere(")") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected ')' near '%s'", p.foundText()))})
		}
	}
	return p.buildNode(kind, parts, fallback)
}

func (p *parser) parsePrimaryExpression() *Node {
	t := p.cur()
	if t == nil {
		return nil
	}
	switch t.Kind {
	case lexer.TokenKeyword:
		switch t.Text {
		case "nil":
			idx := p.take()
			return p.buildNode(NodeNilExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
		case "true":
			idx := p.take()
			return p.buildNode(NodeTrueExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
		case "false":
			idx := p.take()
			return p.buildNode(NodeFalseExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
		case "function":
			return p.parseFunctionExpression()
		}
		return nil
	case lexer.TokenNumber:
		idx := p.take()
		return p.buildNode(NodeNumberExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
	case lexer.TokenString:
		idx := p.take()
		return p.buildNode(NodeStringExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
	case lexer.TokenLongString:
		idx := p.take()
		return p.buildNode(NodeLongStringExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
	case lexer.TokenIdentifier:
		idx := p.take()
		return p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
	case lexer.TokenQuestion:
		return p.parseQuestionNode(NodePrintShorthandExpr)
	case lexer.TokenOperator:
		switch t.Text {
		case "...":
			idx := p.take()
			if !p.varargAllowed {
				p.report(p.tokens[idx].Span, "cannot use '...' outside a vararg function near '...'")
			}
			return p.buildNode(NodeVarargExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
		case "(":
			open := p.take()
			expr := p.parseExpression(1)
			var parts []Part
			parts = append(parts, Part{Token: open}, Part{Node: expr})
			if p.isOperatorHere(")") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				parts = append(parts, Part{Node: p.missingDelimiterRecover(parts, fmt.Sprintf("expected ')' near '%s'", p.foundText()), ")")})
				if p.isOperatorHere(")") {
					parts = append(parts, Part{Token: p.take()})
				}
			}
			return p.buildNode(NodeParenExpr, parts, p.tokens[open].Span.Start)
		case "{":
			return p.parseTableExpression()
		}
	}
	return nil
}

func (p *parser) parseTableExpression() *Node {
	open := p.take()
	var parts []Part
	parts = append(parts, Part{Token: open})
	fallback := p.tokens[open].Span.Start
	expectField := true
	for !p.atEOF() && !p.isOperatorHere("}") && !p.beyondLineLimit() {
		if !expectField {
			if p.isOperatorHere(",") || p.isOperatorHere(";") {
				parts = append(parts, Part{Token: p.take()})
				expectField = true
				continue
			}
			p.reportAtCurrent("expected ',' or '}' near '%s'", p.foundText())
			line := p.lastConsumedLine()
			var errParts []Part
			for p.cur() != nil && !p.isOperatorHere("}") && !p.beyondLineLimit() && p.curLine() == line &&
				!p.isBlockTerminator() && !p.isOperator(";") {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			}
			break
		}
		field := p.parseTableField()
		parts = append(parts, Part{Node: field})
		expectField = false
	}
	if p.isOperatorHere("}") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected '}' near '%s'", p.foundText()))})
	}
	return p.buildNode(NodeTableExpr, parts, fallback)
}

func (p *parser) parseTableField() *Node {
	t := p.cur()
	if t == nil {
		return p.expressionErrorNode()
	}
	if t.Kind == lexer.TokenOperator && t.Text == "[" {
		open := p.take()
		key := p.parseExpression(1)
		var parts []Part
		parts = append(parts, Part{Token: open}, Part{Node: key})
		if p.isOperatorHere("]") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingDelimiterRecover(parts, fmt.Sprintf("expected ']' near '%s'", p.foundText()), "]")})
			if p.isOperatorHere("]") {
				parts = append(parts, Part{Token: p.take()})
			}
		}
		if p.isOperatorHere("=") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected '=' near '%s'", p.foundText()))})
		}
		value := p.parseExpression(1)
		parts = append(parts, Part{Node: value})
		return p.buildNode(NodeTableField, parts, p.tokens[open].Span.Start)
	}
	if t.Kind == lexer.TokenIdentifier && p.peekSameLine(1) && p.peek(1) != nil &&
		p.peek(1).Kind == lexer.TokenOperator && p.peek(1).Text == "=" {
		name := p.take()
		eq := p.take()
		value := p.parseExpression(1)
		return p.buildNode(NodeTableField, []Part{{Token: name}, {Token: eq}, {Node: value}}, p.tokens[name].Span.Start)
	}
	value := p.parseExpression(1)
	return p.buildNode(NodeTableField, []Part{{Node: value}}, value.Span.Start)
}

func (p *parser) parseFunctionExpression() *Node {
	fnTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: fnTok})
	params, hasVararg, headerOK := p.parseFunctionParams()
	parts = append(parts, Part{Node: params})
	if !headerOK {
		pos := p.boundaryAfterParts(p.lastConsumedLine(), parts)
		span := source.Span{Start: pos, End: pos}
		parts = append(parts, Part{Node: &Node{Kind: NodeBlock, Span: span}})
		if p.isKeywordHere("end") {
			parts = append(parts, Part{Token: p.take()})
			return p.buildNode(NodeFunctionExpr, parts, p.tokens[fnTok].Span.Start)
		}
		parts = append(parts, Part{Node: &Node{Kind: NodeMissingToken, Span: span, Missing: true}})
		return p.buildNode(NodeFunctionExpr, parts, p.tokens[fnTok].Span.Start)
	}
	stops := map[string]bool{"end": true}
	prevLoopDepth := p.loopDepth
	prevVararg := p.varargAllowed
	p.loopDepth = 0
	p.varargAllowed = hasVararg
	block := p.parseBlock(stops, false)
	p.loopDepth = prevLoopDepth
	p.varargAllowed = prevVararg
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return p.buildNode(NodeFunctionExpr, parts, p.tokens[fnTok].Span.Start)
}

func (p *parser) parseFunctionParams() (*Node, bool, bool) {
	var parts []Part
	hasVararg := false
	fallback := p.curPos()
	headerOK := true
	if p.isOperatorHere("(") {
		open := p.take()
		fallback = p.tokens[open].Span.Start
		parts = append(parts, Part{Token: open})
	} else {
		parts = append(parts, Part{Node: p.missingExpectedRecover(parts, fmt.Sprintf("expected '(' near '%s'", p.foundText()))})
		if p.cur() == nil || p.beyondLineLimit() || p.curLine() != p.lastConsumedLine() {
			headerOK = false
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected ')' near '%s'", p.foundText()))})
			return p.buildNode(NodeFunctionParams, parts, fallback), hasVararg, headerOK
		}
	}
	if headerOK && p.tokenOnLine() && !p.isOperatorHere(")") {
		for {
			if !p.tokenOnLine() {
				parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected parameter name near '%s'", p.foundText()))})
				break
			}
			if p.isOperatorHere("...") {
				idx := p.take()
				hasVararg = true
				parts = append(parts, Part{Node: &Node{Kind: NodeParam, Span: p.tokens[idx].Span, Parts: []Part{{Token: idx}}}})
				break
			}
			if p.tokenKindHere(lexer.TokenIdentifier) {
				idx := p.take()
				parts = append(parts, Part{Node: &Node{Kind: NodeParam, Span: p.tokens[idx].Span, Parts: []Part{{Token: idx}}}})
			} else {
				parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected parameter name near '%s'", p.foundText()))})
				break
			}
			if p.isOperatorHere(",") {
				parts = append(parts, Part{Token: p.take()})
				continue
			}
			break
		}
	}
	if p.isOperatorHere(")") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingDelimiterRecover(parts, fmt.Sprintf("expected ')' near '%s'", p.foundText()), ")")})
		if p.isOperatorHere(")") {
			parts = append(parts, Part{Token: p.take()})
		}
	}
	return p.buildNode(NodeFunctionParams, parts, fallback), hasVararg, headerOK
}

func isCompoundAssignmentOperator(t *lexer.Token) bool {
	if t == nil || t.Kind != lexer.TokenOperator {
		return false
	}
	if t.Text == "=" || t.Text == "==" || t.Text == "~=" || t.Text == "!=" ||
		t.Text == "<=" || t.Text == ">=" {
		return false
	}
	return strings.HasSuffix(t.Text, "=")
}
