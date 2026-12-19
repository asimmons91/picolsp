package parser

import (
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

func (p *parser) parseStatement() *Node {
	t := p.cur()
	if t == nil {
		return nil
	}
	if t.Kind == lexer.TokenError {
		idx := p.take()
		return p.buildNode(NodeError, []Part{{Token: idx}}, t.Span.Start)
	}
	if p.isQuestion() {
		return p.parsePrintShorthandStmt()
	}
	if t.Kind == lexer.TokenOperator && t.Text == "::" {
		return p.parseLabelStmt()
	}
	if t.Kind == lexer.TokenKeyword {
		switch t.Text {
		case "if":
			return p.parseIfStmt()
		case "while":
			return p.parseWhileStmt()
		case "for":
			return p.parseForStmt()
		case "repeat":
			return p.parseRepeatStmt()
		case "do":
			return p.parseDoStmt()
		case "function":
			return p.parseFunctionStmt()
		case "local":
			return p.parseLocalStmt()
		case "return":
			return p.parseReturnStmt()
		case "break":
			return p.parseBreakStmt()
		case "goto":
			return p.parseGotoStmt()
		}
	}
	return p.parseExprStmt()
}

func (p *parser) parseBreakStmt() *Node {
	idx := p.take()
	if p.loopDepth == 0 {
		p.report(p.tokens[idx].Span, "<break> not inside a loop")
	}
	return p.buildNode(NodeBreakStmt, []Part{{Token: idx}}, p.tokens[idx].Span.Start)
}

func (p *parser) parseLoopBlock(stops map[string]bool) *Node {
	p.loopDepth++
	block := p.parseBlock(stops, false)
	p.loopDepth--
	return block
}

func (p *parser) parseDoStmt() *Node {
	doTok := p.take()
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	var parts []Part
	parts = append(parts, Part{Token: doTok})
	block := p.parseBlock(map[string]bool{"end": true}, false)
	parts = append(parts, Part{Node: block})
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeDoStmt, parts, p.tokens[doTok].Span.Start)
}

func (p *parser) parseRepeatStmt() *Node {
	repeatTok := p.take()
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	var parts []Part
	parts = append(parts, Part{Token: repeatTok})
	block := p.parseLoopBlock(map[string]bool{"until": true})
	parts = append(parts, Part{Node: block})
	if p.isKeyword("until") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'until' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	cond := p.parseExpression(1)
	parts = append(parts, Part{Node: cond})
	return p.buildNode(NodeRepeatStmt, parts, p.tokens[repeatTok].Span.Start)
}

func (p *parser) lastTokenLine(n *Node) int {
	if n == nil || n.Span.End <= n.Span.Start {
		return p.curLine()
	}
	return p.lines.Line(n.Span.End - 1)
}

func (p *parser) parseWhileStmt() *Node {
	whileTok := p.take()
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	whileLine := p.tokenLine(whileTok)
	condStartsParen := p.isOperator("(")
	cond := p.parseExpression(1)
	condLine := p.lastTokenLine(cond)
	var parts []Part
	parts = append(parts, Part{Token: whileTok}, Part{Node: cond})

	if p.isKeyword("do") {
		parts = append(parts, Part{Token: p.take()})
		block := p.parseLoopBlock(map[string]bool{"end": true})
		parts = append(parts, Part{Node: block})
		if p.isKeyword("end") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		return p.buildNode(NodeWhileStmt, parts, p.tokens[whileTok].Span.Start)
	}

	if condStartsParen && p.canUseShorthand(cond, condLine, whileLine) {
		p.loopDepth++
		body := p.parseShorthandBody(condLine, false)
		p.loopDepth--
		parts = append(parts, Part{Node: body})
		return p.buildNode(NodeShorthandWhileStmt, parts, p.tokens[whileTok].Span.Start)
	}

	p.reportAtCurrent("expected 'do' near '%s'", p.foundText())
	parts = append(parts, Part{Node: p.missingNode()})
	block := p.parseLoopBlock(map[string]bool{"end": true})
	parts = append(parts, Part{Node: block})
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeWhileStmt, parts, p.tokens[whileTok].Span.Start)
}

func (p *parser) parseIfStmt() *Node {
	ifTok := p.take()
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	ifLine := p.tokenLine(ifTok)
	condStartsParen := p.isOperator("(")
	cond := p.parseExpression(1)
	condLine := p.lastTokenLine(cond)
	var parts []Part
	parts = append(parts, Part{Token: ifTok}, Part{Node: cond})

	if p.isKeyword("then") || p.isKeyword("do") {
		parts = append(parts, Part{Token: p.take()})
		parts = p.parseIfTail(parts)
		return p.buildNode(NodeIfStmt, parts, p.tokens[ifTok].Span.Start)
	}

	if condStartsParen && p.canUseShorthand(cond, condLine, ifLine) {
		body := p.parseShorthandBody(condLine, true)
		parts = append(parts, Part{Node: body})
		if p.isKeyword("else") && p.curLine() == condLine {
			parts = append(parts, Part{Token: p.take()})
			elseBody := p.parseShorthandBody(condLine, false)
			parts = append(parts, Part{Node: elseBody})
		}
		return p.buildNode(NodeShorthandIfStmt, parts, p.tokens[ifTok].Span.Start)
	}

	p.reportAtCurrent("expected 'then' near '%s'", p.foundText())
	parts = append(parts, Part{Node: p.missingNode()})
	parts = p.parseIfTail(parts)
	return p.buildNode(NodeIfStmt, parts, p.tokens[ifTok].Span.Start)
}

func (p *parser) parseIfTail(parts []Part) []Part {
	stops := map[string]bool{"end": true, "else": true, "elseif": true}
	block := p.parseBlock(stops, false)
	parts = append(parts, Part{Node: block})
	for p.isKeyword("elseif") {
		parts = append(parts, Part{Token: p.take()})
		cond := p.parseExpression(1)
		parts = append(parts, Part{Node: cond})
		if p.isKeyword("then") || p.isKeyword("do") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected 'then' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		block := p.parseBlock(stops, false)
		parts = append(parts, Part{Node: block})
	}
	if p.isKeyword("else") {
		parts = append(parts, Part{Token: p.take()})
		block := p.parseBlock(map[string]bool{"end": true}, false)
		parts = append(parts, Part{Node: block})
	}
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return parts
}

func (p *parser) parseShorthandBody(line int, stopAtElse bool) *Node {
	startPos := p.curPos()
	prevLineLimit := p.lineLimit
	prevChunkTop := p.atChunkTop
	p.lineLimit = line + 1
	p.atChunkTop = false
	defer func() {
		p.lineLimit = prevLineLimit
		p.atChunkTop = prevChunkTop
	}()
	entrySuppress := p.suppress
	blockHadError := false
	firstStatement := true
	var parts []Part
	for !p.atEOF() {
		if p.tokenLine(p.curIndex()) != line {
			break
		}
		if p.isBlockTerminator() {
			break
		}
		if stopAtElse && p.isKeyword("else") {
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
		if p.pos == before && !p.atEOF() {
			tok := p.take()
			if !hadError {
				p.suppress = false
				p.report(p.tokens[tok].Span, "unexpected token '"+p.tokens[tok].Text+"'")
			}
			hadError = true
			stmt = p.buildNode(NodeError, []Part{{Token: tok}}, p.tokens[tok].Span.Start)
		}
		p.suppress = savedSuppress
		if hadError {
			blockHadError = true
		}
		if stmt != nil {
			parts = append(parts, Part{Node: stmt})
		}
	}
	if blockHadError {
		p.suppress = true
	} else {
		p.suppress = entrySuppress
	}
	return p.buildNode(NodeBlock, parts, startPos)
}

func (p *parser) parseForStmt() *Node {
	forTok := p.take()
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	var parts []Part
	parts = append(parts, Part{Token: forTok})
	if !p.tokenKind(lexer.TokenIdentifier) {
		p.reportAtCurrent("expected identifier near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
		// Recover to 'do' or end of line.
		line := p.tokenLine(p.curIndex())
		for !p.atEOF() && !p.isKeyword("do") && p.tokenLine(p.curIndex()) == line {
			parts = append(parts, Part{Token: p.take()})
		}
		if p.isKeyword("do") {
			parts = append(parts, Part{Token: p.take()})
			block := p.parseLoopBlock(map[string]bool{"end": true})
			parts = append(parts, Part{Node: block})
			if p.isKeyword("end") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
				parts = append(parts, Part{Node: p.missingNode()})
			}
		}
		return p.buildNode(NodeGenericForStmt, parts, p.tokens[forTok].Span.Start)
	}
	firstIdx := p.take()
	first := p.buildNode(NodeNameExpr, []Part{{Token: firstIdx}}, p.tokens[firstIdx].Span.Start)
	parts = append(parts, Part{Node: first})

	if p.isOperator("=") {
		parts = append(parts, Part{Token: p.take()})
		start := p.parseExpression(1)
		parts = append(parts, Part{Node: start})
		if p.isOperator(",") {
			parts = append(parts, Part{Token: p.take()})
			limit := p.parseExpression(1)
			parts = append(parts, Part{Node: limit})
		} else {
			p.reportAtCurrent("expected ',' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		if p.isOperator(",") {
			parts = append(parts, Part{Token: p.take()})
			step := p.parseExpression(1)
			parts = append(parts, Part{Node: step})
		}
		if p.isKeyword("do") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected 'do' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		block := p.parseLoopBlock(map[string]bool{"end": true})
		parts = append(parts, Part{Node: block})
		if p.isKeyword("end") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		return p.buildNode(NodeNumericForStmt, parts, p.tokens[forTok].Span.Start)
	}

	// Generic for: more names separated by commas.
	for p.isOperator(",") {
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKind(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			p.reportAtCurrent("expected identifier near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
	}
	if p.isKeyword("in") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'in' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	// Expression list.
	if p.canStartExpression() {
		for {
			expr := p.parseExpression(1)
			parts = append(parts, Part{Node: expr})
			if p.isOperator(",") {
				parts = append(parts, Part{Token: p.take()})
				continue
			}
			break
		}
	} else {
		parts = append(parts, Part{Node: p.expressionErrorNode()})
	}
	if p.isKeyword("do") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'do' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	block := p.parseLoopBlock(map[string]bool{"end": true})
	parts = append(parts, Part{Node: block})
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeGenericForStmt, parts, p.tokens[forTok].Span.Start)
}

func (p *parser) parseFunctionStmt() *Node {
	fnTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: fnTok})
	if p.tokenKind(lexer.TokenIdentifier) {
		idx := p.take()
		parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
	} else {
		p.reportAtCurrent("expected function name near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	for p.isOperator(".") || p.isOperator(":") {
		op := p.cur().Text
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKind(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			p.reportAtCurrent("expected name near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		if op == ":" {
			// A method name ends the funcname; a second colon is invalid.
			break
		}
	}
	parts = p.parseFunctionBodyParts(parts)
	return p.buildNode(NodeFunctionStmt, parts, p.tokens[fnTok].Span.Start)
}

func (p *parser) parseFunctionBodyParts(parts []Part) []Part {
	prevLineLimit := p.lineLimit
	p.lineLimit = 0
	defer func() { p.lineLimit = prevLineLimit }()
	params, hasVararg := p.parseFunctionParams()
	parts = append(parts, Part{Node: params})
	prevLoopDepth := p.loopDepth
	prevVararg := p.varargAllowed
	p.loopDepth = 0
	p.varargAllowed = hasVararg
	block := p.parseBlock(map[string]bool{"end": true}, false)
	p.loopDepth = prevLoopDepth
	p.varargAllowed = prevVararg
	parts = append(parts, Part{Node: block})
	if p.isKeyword("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected 'end' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return parts
}

func (p *parser) parseLocalStmt() *Node {
	localTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: localTok})
	if p.isKeyword("function") {
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKind(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			p.reportAtCurrent("expected function name near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		parts = p.parseFunctionBodyParts(parts)
		return p.buildNode(NodeLocalFunctionStmt, parts, p.tokens[localTok].Span.Start)
	}
	for {
		if p.tokenKind(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else if p.atEOF() {
			// PICO-8 0.2.7 accepts a bare local or trailing comma at EOF.
			parts = append(parts, Part{Node: p.missingNode()})
			break
		} else {
			p.reportAtCurrent("expected local name near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		if !p.beyondLineLimit() && p.isOperator(",") {
			parts = append(parts, Part{Token: p.take()})
			if p.beyondLineLimit() {
				parts = append(parts, Part{Node: p.lineBoundaryErrorNode()})
				return p.buildNode(NodeLocalDeclStmt, parts, p.tokens[localTok].Span.Start)
			}
			continue
		}
		break
	}
	if !p.beyondLineLimit() && p.isOperator("=") {
		parts = append(parts, Part{Token: p.take()})
		if p.canStartExpression() {
			for {
				expr := p.parseExpression(1)
				parts = append(parts, Part{Node: expr})
				if !p.beyondLineLimit() && p.isOperator(",") {
					parts = append(parts, Part{Token: p.take()})
					continue
				}
				break
			}
		} else {
			parts = append(parts, Part{Node: p.expressionErrorNode()})
		}
	}
	return p.buildNode(NodeLocalDeclStmt, parts, p.tokens[localTok].Span.Start)
}

func (p *parser) parseReturnStmt() *Node {
	retTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: retTok})
	lastLine := p.tokenLine(retTok)
	if p.atChunkTop {
		p.report(p.tokens[retTok].Span, "unexpected 'return' at top level")
	}
	if p.canStartExpression() {
		for {
			expr := p.parseExpression(1)
			parts = append(parts, Part{Node: expr})
			lastLine = p.lastTokenLine(expr)
			if p.isOperator(",") {
				comma := p.take()
				parts = append(parts, Part{Token: comma})
				lastLine = p.tokenLine(comma)
				continue
			}
			break
		}
	}
	if p.isOperator(";") {
		semi := p.take()
		parts = append(parts, Part{Token: semi})
		lastLine = p.tokenLine(semi)
	}
	if p.cur() != nil && !p.isBlockTerminator() {
		p.reportAtCurrent("unexpected token after return near '%s'", p.foundText())
		if p.curLine() == lastLine {
			var errParts []Part
			for p.cur() != nil && !p.isBlockTerminator() && p.curLine() == lastLine {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			}
		} else {
			boundary := p.lineEndOffset(lastLine)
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
			parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: source.Span{Start: boundary, End: boundary}}})
		}
	}
	return p.buildNode(NodeReturnStmt, parts, p.tokens[retTok].Span.Start)
}

func (p *parser) parseGotoStmt() *Node {
	gotoTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: gotoTok})
	if p.tokenKind(lexer.TokenIdentifier) {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected label name near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeGotoStmt, parts, p.tokens[gotoTok].Span.Start)
}

func (p *parser) parseLabelStmt() *Node {
	open := p.take()
	var parts []Part
	parts = append(parts, Part{Token: open})
	if p.tokenKind(lexer.TokenIdentifier) {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected label name near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	if p.isOperator("::") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		p.reportAtCurrent("expected '::' near '%s'", p.foundText())
		parts = append(parts, Part{Node: p.missingNode()})
	}
	return p.buildNode(NodeLabelStmt, parts, p.tokens[open].Span.Start)
}

func (p *parser) parseExprStmt() *Node {
	first := p.parsePostfixExpression()
	if first == nil {
		return p.parseInvalidStatement()
	}
	if first.Kind == NodeError {
		return first
	}
	if !p.beyondLineLimit() && isCompoundAssignmentOperator(p.cur()) {
		if !isCompoundTarget(first) {
			p.report(first.Span, "invalid assignment target near '"+p.sliceText(first.Span)+"'")
		}
		opTok := p.take()
		rhs := p.parseExpression(1)
		return p.buildNode(NodeCompoundAssignStmt, []Part{
			{Node: first}, {Token: opTok}, {Node: rhs},
		}, first.Span.Start)
	}
	if !p.beyondLineLimit() && (p.isOperator("=") || p.isOperator(",")) {
		parts := []Part{{Node: first}}
		if !isAssignableVar(first) {
			p.report(first.Span, "invalid assignment target near '"+p.sliceText(first.Span)+"'")
		}
		for !p.beyondLineLimit() && p.isOperator(",") {
			parts = append(parts, Part{Token: p.take()})
			if p.beyondLineLimit() {
				parts = append(parts, Part{Node: p.lineBoundaryErrorNode()})
				return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
			}
			target := p.parsePostfixExpression()
			if target == nil {
				target = p.expressionErrorNode()
			} else if target.Kind != NodeError && !isAssignableVar(target) {
				p.report(target.Span, "invalid assignment target near '"+p.sliceText(target.Span)+"'")
			}
			parts = append(parts, Part{Node: target})
		}
		if p.beyondLineLimit() {
			parts = append(parts, Part{Node: p.lineBoundaryErrorNode()})
			return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
		}
		if p.isOperator("=") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			p.reportAtCurrent("expected '=' near '%s'", p.foundText())
			parts = append(parts, Part{Node: p.missingNode()})
		}
		if p.canStartExpression() {
			for {
				expr := p.parseExpression(1)
				parts = append(parts, Part{Node: expr})
				if !p.beyondLineLimit() && p.isOperator(",") {
					parts = append(parts, Part{Token: p.take()})
					continue
				}
				break
			}
		} else {
			parts = append(parts, Part{Node: p.expressionErrorNode()})
		}
		return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
	}
	if first.Kind == NodeCallExpr || first.Kind == NodeMethodCallExpr {
		return p.buildNode(NodeCallStmt, []Part{{Node: first}}, first.Span.Start)
	}
	// Not a valid statement: report once and consume the rest of the offending
	// line as an error region for recovery.
	p.report(first.Span, "syntax error near '"+p.sliceText(first.Span)+"'")
	var errParts []Part
	errParts = append(errParts, Part{Node: first})
	if !p.atEOF() {
		line := p.lines.Line(first.Span.Start)
		if first.Span.End > first.Span.Start {
			line = p.lines.Line(first.Span.End - 1)
		}
		for !p.atEOF() && p.tokenLine(p.curIndex()) == line &&
			!p.isBlockTerminator() && !p.isOperator(";") {
			errParts = append(errParts, Part{Token: p.take()})
		}
	}
	return p.buildNode(NodeError, errParts, first.Span.Start)
}

func (p *parser) parseInvalidStatement() *Node {
	startPos := p.curPos()
	var parts []Part
	if p.atEOF() {
		p.reportAtCurrent("expected statement near <eof>")
		return p.buildNode(NodeError, parts, startPos)
	}
	t := p.cur()
	if t.Kind != lexer.TokenError {
		p.reportAtCurrent("unexpected symbol near '%s'", p.foundText())
	}
	line := p.curLine()
	for p.cur() != nil && p.curLine() == line && !p.isBlockTerminator() {
		parts = append(parts, Part{Token: p.take()})
	}
	return p.buildNode(NodeError, parts, startPos)
}

func isAssignableVar(n *Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case NodeNameExpr, NodeIndexExpr, NodeFieldExpr:
		return true
	default:
		return false
	}
}

func isCompoundTarget(n *Node) bool {
	return isPrefixExpression(n)
}

func (p *parser) sliceText(sp source.Span) string {
	b := sp.Slice(p.src)
	if len(b) > 24 {
		b = b[:24]
	}
	return string(b)
}

func (p *parser) parsePrintShorthandStmt() *Node {
	return p.parseQuestionNode(NodePrintShorthandStmt)
}

func (p *parser) parseQuestionNode(kind NodeKind) *Node {
	qTok := p.take()
	line := p.tokenLine(qTok)
	prevLineLimit := p.lineLimit
	p.lineLimit = line + 1
	var parts []Part
	parts = append(parts, Part{Token: qTok})

	if p.cur() != nil && p.curLine() == line && p.canStartExpression() {
		for {
			expr := p.parseExpression(1)
			parts = append(parts, Part{Node: expr})
			if p.isOperator(",") && p.curLine() == line {
				comma := p.take()
				parts = append(parts, Part{Token: comma})
				if p.cur() != nil && p.curLine() == line && p.canStartExpression() {
					continue
				}
				insertAt := p.tokens[comma].Span.End
				if p.cur() != nil && p.curLine() == line {
					insertAt = p.curPos()
				}
				p.report(source.Span{Start: insertAt, End: insertAt},
					"expected expression after ',' in print shorthand")
				parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: source.Span{Start: insertAt, End: insertAt}}})
			}
			break
		}
	}
	p.lineLimit = prevLineLimit
	if p.cur() != nil && p.curLine() == line {
		p.reportAtCurrent("unexpected token after print shorthand near '%s'", p.foundText())
		var errParts []Part
		for p.cur() != nil && p.curLine() == line {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
		}
	}
	return p.buildNode(kind, parts, p.tokens[qTok].Span.Start)
}
