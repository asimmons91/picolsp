package parser

import (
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

func (p *parser) expressionErrorNode() *Node {
	t := p.cur()
	if t == nil {
		p.report(source.Span{Start: len(p.src), End: len(p.src)}, "expected expression near <eof>")
		return &Node{Kind: NodeError, Span: source.Span{Start: len(p.src), End: len(p.src)}}
	}
	if t.Kind == lexer.TokenError {
		// The lexer already emitted the diagnostic for this byte.
		idx := p.take()
		return p.buildNode(NodeError, []Part{{Token: idx}}, t.Span.Start)
	}
	p.report(t.Span, "expected expression near '"+p.foundText()+"'")
	if isExprSync(t) {
		pos := t.Span.Start
		return &Node{Kind: NodeError, Span: source.Span{Start: pos, End: pos}}
	}
	idx := p.take()
	return p.buildNode(NodeError, []Part{{Token: idx}}, t.Span.Start)
}

func (p *parser) parseExpression(minPrec int) *Node {
	if p.beyondLineLimit() {
		return p.lineBoundaryErrorNode()
	}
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

func isPostfixSuffixToken(t *lexer.Token) bool {
	if t == nil {
		return false
	}
	if t.Kind == lexer.TokenString || t.Kind == lexer.TokenLongString {
		return true
	}
	if t.Kind != lexer.TokenOperator {
		return false
	}
	switch t.Text {
	case "(", "[", ".", ":", "{":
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
		if t := p.cur(); isPostfixSuffixToken(t) {
			p.report(t.Span, "unexpected symbol near '"+p.foundText()+"'")
			line := p.tokenLine(p.curIndex())
			parts := []Part{{Node: base}}
			for p.cur() != nil && p.tokenLine(p.curIndex()) == line {
				parts = append(parts, Part{Token: p.take()})
			}
			return p.buildNode(NodeError, parts, base.Span.Start)
		}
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
			if p.isOperator("]") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				p.reportAtCurrent("expected ']' near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
			}
			base = p.buildNode(NodeIndexExpr, parts, base.Span.Start)
		case t.Kind == lexer.TokenOperator && t.Text == ".":
			dot := p.take()
			var parts []Part
			parts = append(parts, Part{Node: base}, Part{Token: dot})
			if p.tokenKind(lexer.TokenIdentifier) {
				parts = append(parts, Part{Token: p.take()})
			} else {
				p.reportAtCurrent("expected field name near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
			}
			base = p.buildNode(NodeFieldExpr, parts, base.Span.Start)
		case t.Kind == lexer.TokenOperator && t.Text == ":":
			colon := p.take()
			var parts []Part
			parts = append(parts, Part{Node: base}, Part{Token: colon})
			if p.tokenKind(lexer.TokenIdentifier) {
				parts = append(parts, Part{Token: p.take()})
			} else {
				p.reportAtCurrent("expected method name near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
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
	if t := p.cur(); t != nil && (t.Kind == lexer.TokenString || t.Kind == lexer.TokenLongString ||
		(t.Kind == lexer.TokenOperator && t.Text == "{")) {
		arg := p.parsePrimaryExpression()
		parts = append(parts, Part{Node: arg})
		return p.buildNode(kind, parts, fallback)
	}
	if !p.isOperator("(") {
		p.reportAtCurrent("expected '(' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
		return p.buildNode(kind, parts, fallback)
	}
	open := p.take()
	parts = append(parts, Part{Token: open})
	if !p.isOperator(")") && !p.atEOF() {
		for {
			arg := p.parseExpression(1)
			parts = append(parts, Part{Node: arg})
			if p.isOperator(",") {
				parts = append(parts, Part{Token: p.take()})
				continue
			}
			break
		}
	}
	if p.isOperator(")") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected ')' near '%s'", p.foundText())
		line := p.curLine()
		var errParts []Part
		for p.cur() != nil && !p.isOperator(")") && p.curLine() == line {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
		}
		if p.isOperator(")") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingNode()})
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
			return p.buildNode(NodeVarargExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
		case "(":
			open := p.take()
			expr := p.parseExpression(1)
			var parts []Part
			parts = append(parts, Part{Token: open}, Part{Node: expr})
			if p.isOperator(")") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				p.reportAtCurrent("expected ')' near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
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
	for !p.atEOF() && !p.isOperator("}") {
		if !expectField {
			if p.isOperator(",") || p.isOperator(";") {
				parts = append(parts, Part{Token: p.take()})
				expectField = true
				continue
			}
			p.reportAtCurrent("expected ',' or '}' near '%s'", p.foundText())
			line := p.curLine()
			var errParts []Part
			for p.cur() != nil && !p.isOperator("}") && p.curLine() == line {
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
	if p.isOperator("}") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected '}' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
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
		if p.isOperator("]") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected ']' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		if p.isOperator("=") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected '=' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		value := p.parseExpression(1)
		parts = append(parts, Part{Node: value})
		return p.buildNode(NodeTableField, parts, p.tokens[open].Span.Start)
	}
	if t.Kind == lexer.TokenIdentifier && p.peek(1) != nil && p.peek(1).Kind == lexer.TokenOperator && p.peek(1).Text == "=" {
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
	params := p.parseFunctionParams()
	parts = append(parts, Part{Node: params})
	stops := map[string]bool{"end": true}
	prevLoopDepth := p.loopDepth
	p.loopDepth = 0
	block := p.parseBlock(stops, false)
	p.loopDepth = prevLoopDepth
	parts = append(parts, Part{Node: block})
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeFunctionExpr, parts, p.tokens[fnTok].Span.Start)
}

func (p *parser) parseFunctionParams() *Node {
	var parts []Part
	fallback := p.curPos()
	if p.isOperator("(") {
		open := p.take()
		fallback = p.tokens[open].Span.Start
		parts = append(parts, Part{Token: open})
	} else {
		p.reportAtCurrent("expected '(' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	if !p.isOperator(")") && !p.atEOF() {
		for {
			if p.isOperator("...") {
				idx := p.take()
				parts = append(parts, Part{Node: &Node{Kind: NodeParam, Span: p.tokens[idx].Span, Parts: []Part{{Token: idx}}}})
				break
			}
			if p.tokenKind(lexer.TokenIdentifier) {
				idx := p.take()
				parts = append(parts, Part{Node: &Node{Kind: NodeParam, Span: p.tokens[idx].Span, Parts: []Part{{Token: idx}}}})
			} else {
				p.reportAtCurrent("expected parameter name near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
				break
			}
			if p.isOperator(",") {
				parts = append(parts, Part{Token: p.take()})
				continue
			}
			break
		}
	}
	if p.isOperator(")") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected ')' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeFunctionParams, parts, fallback)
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
