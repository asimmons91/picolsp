package parser

import (
	"fmt"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

func (p *parser) parseStatement() *Node {
	t := p.cur()
	if t == nil {
		return nil
	}
	if !p.enterNesting() {
		return p.nestingLimitNode()
	}
	defer p.leaveNesting()
	if t.Kind == lexer.TokenError {
		return p.invalidTokenErrorNode()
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
	var parts []Part
	parts = append(parts, Part{Token: doTok})
	block := p.parseBlock(map[string]bool{"end": true}, false)
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return p.buildNode(NodeDoStmt, parts, p.tokens[doTok].Span.Start)
}

func (p *parser) parseRepeatStmt() *Node {
	repeatTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: repeatTok})
	block := p.parseLoopBlock(map[string]bool{"until": true})
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("until") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'until' near '%s'", p.foundText()))})
	}
	if p.beyondLineLimit() {
		pos := p.lineLimitEndOffset()
		span := source.Span{Start: pos, End: pos}
		p.report(span, "expected expression near '"+p.foundText()+"'")
		parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: span}})
	} else {
		cond := p.parseExpression(1)
		parts = append(parts, Part{Node: cond})
	}
	return p.buildNode(NodeRepeatStmt, parts, p.tokens[repeatTok].Span.Start)
}

func (p *parser) lastTokenLine(n *Node) int {
	if n == nil {
		return p.curLine()
	}
	if n.Span.End <= n.Span.Start {
		return p.lastConsumedLine()
	}
	return p.lineAtOffset(n.Span.End - 1)
}

func (p *parser) parseWhileStmt() *Node {
	whileTok := p.take()
	whileLine := p.tokenLine(whileTok)
	whilePhysLine := p.lines.Line(p.tokens[whileTok].Span.Start)
	condStartsParen := p.isOperator("(")
	cond := p.parseExpression(1)
	condLine := p.lastTokenLine(cond)
	var parts []Part
	parts = append(parts, Part{Token: whileTok}, Part{Node: cond})

	if p.isKeywordHere("do") {
		parts = append(parts, Part{Token: p.take()})
		block := p.parseLoopBlock(map[string]bool{"end": true})
		parts = append(parts, Part{Node: block})
		if p.isKeywordHere("end") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
		}
		return p.buildNode(NodeWhileStmt, parts, p.tokens[whileTok].Span.Start)
	}

	if condStartsParen && p.canUseShorthand(cond, condLine, whileLine, whilePhysLine) {
		p.loopDepth++
		body := p.parseShorthandBody(condLine, false)
		p.loopDepth--
		parts = append(parts, Part{Node: body})
		return p.buildNode(NodeShorthandWhileStmt, parts, p.tokens[whileTok].Span.Start)
	}

	parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'do' near '%s'", p.foundText()))})
	block := p.parseLoopBlock(map[string]bool{"end": true})
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return p.buildNode(NodeWhileStmt, parts, p.tokens[whileTok].Span.Start)
}

func (p *parser) parseIfStmt() *Node {
	ifTok := p.take()
	ifLine := p.tokenLine(ifTok)
	ifPhysLine := p.lines.Line(p.tokens[ifTok].Span.Start)
	condStartsParen := p.isOperator("(")
	cond := p.parseExpression(1)
	condLine := p.lastTokenLine(cond)
	var parts []Part
	parts = append(parts, Part{Token: ifTok}, Part{Node: cond})

	if p.isKeywordHere("then") || p.isKeywordHere("do") {
		parts = append(parts, Part{Token: p.take()})
		parts = p.parseIfTail(parts)
		return p.buildNode(NodeIfStmt, parts, p.tokens[ifTok].Span.Start)
	}

	if condStartsParen && p.canUseShorthand(cond, condLine, ifLine, ifPhysLine) {
		prevLineLimit := p.lineLimit
		p.lineLimit = condLine + 1
		body := p.parseShorthandBody(condLine, true)
		parts = append(parts, Part{Node: body})
		hadError := p.suppress
		for p.isKeywordHere("elseif") {
			p.suppress = false
			parts = append(parts, Part{Token: p.take()})
			elseifCond := p.parseExpression(1)
			parts = append(parts, Part{Node: elseifCond})
			if p.isKeywordHere("then") || p.isKeywordHere("do") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'then' near '%s'", p.foundText()))})
			}
			elseifBody := p.parseShorthandBody(condLine, true)
			parts = append(parts, Part{Node: elseifBody})
			if p.suppress {
				hadError = true
			}
		}
		if p.isKeywordHere("else") {
			p.suppress = false
			parts = append(parts, Part{Token: p.take()})
			elseBody := p.parseShorthandBody(condLine, false)
			parts = append(parts, Part{Node: elseBody})
			if p.suppress {
				hadError = true
			}
		}
		p.suppress = hadError
		p.lineLimit = prevLineLimit
		return p.buildNode(NodeShorthandIfStmt, parts, p.tokens[ifTok].Span.Start)
	}

	parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'then' near '%s'", p.foundText()))})
	parts = p.parseIfTail(parts)
	return p.buildNode(NodeIfStmt, parts, p.tokens[ifTok].Span.Start)
}

func (p *parser) parseIfTail(parts []Part) []Part {
	entrySuppress := p.suppress
	hadError := entrySuppress
	stops := map[string]bool{"end": true, "else": true, "elseif": true}
	block := p.parseBlock(stops, false)
	parts = append(parts, Part{Node: block})
	if p.suppress {
		hadError = true
	}
	for p.isKeywordHere("elseif") {
		p.suppress = false
		parts = append(parts, Part{Token: p.take()})
		cond := p.parseExpression(1)
		parts = append(parts, Part{Node: cond})
		if p.isKeywordHere("then") || p.isKeywordHere("do") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'then' near '%s'", p.foundText()))})
		}
		block := p.parseBlock(stops, false)
		parts = append(parts, Part{Node: block})
		if p.suppress {
			hadError = true
		}
	}
	if p.isKeywordHere("else") {
		p.suppress = false
		parts = append(parts, Part{Token: p.take()})
		block := p.parseBlock(map[string]bool{"end": true}, false)
		parts = append(parts, Part{Node: block})
		if p.suppress {
			hadError = true
		}
	}
	p.suppress = hadError
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return parts
}

func (p *parser) parseShorthandBody(line int, stopAtElse bool) *Node {
	startPos := p.curPos()
	if p.lineLimit > 0 && (p.cur() == nil || p.beyondLineLimit()) {
		startPos = p.lineLimitEndOffset()
	}
	prevLineLimit := p.lineLimit
	prevChunkTop := p.atChunkTop
	prevBlockStops := p.blockStops
	stops := make(map[string]bool, len(prevBlockStops)+4)
	for k, v := range prevBlockStops {
		if v {
			stops[k] = true
		}
	}
	for _, kw := range []string{"end", "else", "elseif", "until"} {
		stops[kw] = true
	}
	p.lineLimit = line + 1
	p.atChunkTop = false
	p.blockStops = stops
	defer func() {
		p.lineLimit = prevLineLimit
		p.atChunkTop = prevChunkTop
		p.blockStops = prevBlockStops
	}()
	entrySuppress := p.suppress
	blockHadError := false
	firstStatement := true
	lastDiagStart := -1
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
				p.report(p.tokens[tok].Span, "unexpected token '"+safeDisplayText(p.tokens[tok].Text)+"'")
				p.suppress = savedSuppress
			}
			hadError = true
			stmt = p.buildNode(NodeError, []Part{{Token: tok}}, p.tokens[tok].Span.Start)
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
	if blockHadError {
		p.suppress = true
	} else {
		p.suppress = entrySuppress
	}
	return p.buildNode(NodeBlock, parts, startPos)
}

func (p *parser) parseForStmt() *Node {
	forTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: forTok})
	if !p.tokenKindHere(lexer.TokenIdentifier) {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected identifier near '%s'", p.foundText()))})
		// Recover to 'do' or end of line, wrapping skipped tokens as an error region.
		line := p.lastConsumedLine()
		errStart := p.curPos()
		var errParts []Part
		for p.cur() != nil && !p.beyondLineLimit() && !p.isKeywordHere("do") &&
			!p.isBlockTerminator() && !p.isOperator(";") && p.tokenLine(p.curIndex()) == line {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, errStart)})
		}
		if p.isKeywordHere("do") {
			parts = append(parts, Part{Token: p.take()})
			block := p.parseLoopBlock(map[string]bool{"end": true})
			parts = append(parts, Part{Node: block})
			if p.isKeywordHere("end") {
				parts = append(parts, Part{Token: p.take()})
			} else {
				parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
			}
		}
		return p.buildNode(NodeGenericForStmt, parts, p.tokens[forTok].Span.Start)
	}
	firstIdx := p.take()
	first := p.buildNode(NodeNameExpr, []Part{{Token: firstIdx}}, p.tokens[firstIdx].Span.Start)
	parts = append(parts, Part{Node: first})

	if p.isOperatorHere("=") {
		parts = append(parts, Part{Token: p.take()})
		start := p.parseExpression(1)
		parts = append(parts, Part{Node: start})
		if p.isOperatorHere(",") {
			parts = append(parts, Part{Token: p.take()})
			limit := p.parseExpression(1)
			parts = append(parts, Part{Node: limit})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected ',' near '%s'", p.foundText()))})
		}
		if p.isOperatorHere(",") {
			parts = append(parts, Part{Token: p.take()})
			step := p.parseExpression(1)
			parts = append(parts, Part{Node: step})
		}
		if p.isKeywordHere("do") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'do' near '%s'", p.foundText()))})
		}
		block := p.parseLoopBlock(map[string]bool{"end": true})
		parts = append(parts, Part{Node: block})
		if p.isKeywordHere("end") {
			parts = append(parts, Part{Token: p.take()})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
		}
		return p.buildNode(NodeNumericForStmt, parts, p.tokens[forTok].Span.Start)
	}

	// Generic for: more names separated by commas.
	for p.isOperatorHere(",") {
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKindHere(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected identifier near '%s'", p.foundText()))})
		}
	}
	if p.isKeywordHere("in") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'in' near '%s'", p.foundText()))})
	}
	// Expression list.
	if !p.beyondLineLimit() && p.canStartExpression() {
		for {
			expr := p.parseExpression(1)
			parts = append(parts, Part{Node: expr})
			if p.isOperatorHere(",") {
				parts = append(parts, Part{Token: p.take()})
				continue
			}
			break
		}
	} else {
		parts = append(parts, Part{Node: p.expressionErrorNode()})
	}
	if p.isKeywordHere("do") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'do' near '%s'", p.foundText()))})
	}
	block := p.parseLoopBlock(map[string]bool{"end": true})
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return p.buildNode(NodeGenericForStmt, parts, p.tokens[forTok].Span.Start)
}

func (p *parser) parseFunctionStmt() *Node {
	fnTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: fnTok})
	if p.tokenKindHere(lexer.TokenIdentifier) {
		idx := p.take()
		parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected function name near '%s'", p.foundText()))})
	}
	for p.isOperatorHere(".") || p.isOperatorHere(":") {
		op := p.cur().Text
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKindHere(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected name near '%s'", p.foundText()))})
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
	params, hasVararg, headerOK := p.parseFunctionParams()
	parts = append(parts, Part{Node: params})
	if !headerOK {
		pos := p.boundaryAfterParts(p.lastConsumedLine(), parts)
		span := source.Span{Start: pos, End: pos}
		parts = append(parts, Part{Node: &Node{Kind: NodeBlock, Span: span}})
		if p.isKeywordHere("end") {
			parts = append(parts, Part{Token: p.take()})
			return parts
		}
		parts = append(parts, Part{Node: &Node{Kind: NodeMissingToken, Span: span, Missing: true}})
		return parts
	}
	prevLoopDepth := p.loopDepth
	prevVararg := p.varargAllowed
	p.loopDepth = 0
	p.varargAllowed = hasVararg
	block := p.parseBlock(map[string]bool{"end": true}, false)
	p.loopDepth = prevLoopDepth
	p.varargAllowed = prevVararg
	parts = append(parts, Part{Node: block})
	if p.isKeywordHere("end") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected 'end' near '%s'", p.foundText()))})
	}
	return parts
}

func (p *parser) parseLocalStmt() *Node {
	localTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: localTok})
	if p.isKeywordHere("function") {
		parts = append(parts, Part{Token: p.take()})
		if p.tokenKindHere(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected function name near '%s'", p.foundText()))})
		}
		parts = p.parseFunctionBodyParts(parts)
		return p.buildNode(NodeLocalFunctionStmt, parts, p.tokens[localTok].Span.Start)
	}
	for {
		if p.tokenKindHere(lexer.TokenIdentifier) {
			idx := p.take()
			parts = append(parts, Part{Node: p.buildNode(NodeNameExpr, []Part{{Token: idx}}, p.tokens[idx].Span.Start)})
		} else if p.atEOF() && p.lineLimit == 0 {
			// PICO-8 0.2.7 accepts a bare local or trailing comma at top-level EOF.
			parts = append(parts, Part{Node: p.missingNode()})
			break
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected local name near '%s'", p.foundText()))})
		}
		if p.isOperatorHere(",") {
			parts = append(parts, Part{Token: p.take()})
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
				if p.isOperatorHere(",") {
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
	if !p.beyondLineLimit() && p.canStartExpression() {
		for {
			expr := p.parseExpression(1)
			parts = append(parts, Part{Node: expr})
			if expr.Span.End > expr.Span.Start {
				lastLine = p.lastTokenLine(expr)
			}
			if p.isOperatorHere(",") {
				comma := p.take()
				parts = append(parts, Part{Token: comma})
				lastLine = p.tokenLine(comma)
				if p.lineLimit > 0 && (p.beyondLineLimit() || p.cur() == nil) {
					span := source.Span{Start: p.lineLimitEndOffset(), End: p.lineLimitEndOffset()}
					p.report(span, "expected expression after ',' in return statement near '"+p.foundText()+"'")
					parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: span}})
					break
				}
				continue
			}
			break
		}
	}
	if p.isOperatorHere(";") {
		semi := p.take()
		parts = append(parts, Part{Token: semi})
		lastLine = p.tokenLine(semi)
	}
	if p.cur() != nil && !p.isBlockTerminator() && !p.beyondLineLimit() {
		if p.curLine() == lastLine {
			p.reportAtCurrent("unexpected token after return near '%s'", p.foundText())
			var errParts []Part
			for p.cur() != nil && !p.isBlockTerminator() && !p.beyondLineLimit() && p.curLine() == lastLine {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			}
		} else {
			boundary := p.boundaryAfterParts(lastLine, parts)
			span := source.Span{Start: boundary, End: boundary}
			p.report(span, "unexpected token after return near '"+p.foundText()+"'")
			parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: span}})
		}
	}
	return p.buildNode(NodeReturnStmt, parts, p.tokens[retTok].Span.Start)
}

func (p *parser) parseGotoStmt() *Node {
	gotoTok := p.take()
	var parts []Part
	parts = append(parts, Part{Token: gotoTok})
	if p.tokenKindHere(lexer.TokenIdentifier) {
		parts = append(parts, Part{Token: p.take()})
	} else {
		msg := fmt.Sprintf("expected label name near '%s'", p.foundText())
		if p.cur() != nil && p.tokenOnLine() && p.curLine() == p.lastConsumedLine() && !p.isBlockTerminator() && !p.isOperator(";") && !p.isOperatorHere("::") {
			p.reportAtCurrent("%s", msg)
			line := p.lastConsumedLine()
			var errParts []Part
			for p.cur() != nil && p.tokenOnLine() && p.curLine() == line && !p.isBlockTerminator() && !p.isOperator(";") && !p.isOperatorHere("::") {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			} else {
				parts = append(parts, Part{Node: p.missingNode()})
			}
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, msg)})
		}
	}
	return p.buildNode(NodeGotoStmt, parts, p.tokens[gotoTok].Span.Start)
}

func (p *parser) parseLabelStmt() *Node {
	open := p.take()
	var parts []Part
	parts = append(parts, Part{Token: open})
	if p.tokenKindHere(lexer.TokenIdentifier) {
		parts = append(parts, Part{Token: p.take()})
	} else {
		msg := fmt.Sprintf("expected label name near '%s'", p.foundText())
		if p.cur() != nil && p.tokenOnLine() && p.curLine() == p.lastConsumedLine() && !p.isBlockTerminator() && !p.isOperator(";") {
			p.reportAtCurrent("%s", msg)
			line := p.lastConsumedLine()
			var errParts []Part
			for p.cur() != nil && p.tokenOnLine() && !p.isOperatorHere("::") && !p.isBlockTerminator() && !p.isOperator(";") && p.curLine() == line {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			} else {
				parts = append(parts, Part{Node: p.missingNode()})
			}
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, msg)})
		}
	}
	if p.isOperatorHere("::") {
		parts = append(parts, Part{Token: p.take()})
	} else {
		msg := fmt.Sprintf("expected '::' near '%s'", p.foundText())
		if p.cur() != nil && p.tokenOnLine() && p.curLine() == p.lastConsumedLine() && !p.isBlockTerminator() && !p.isOperator(";") && !p.isOperatorHere("::") {
			p.reportAtCurrent("%s", msg)
			line := p.lastConsumedLine()
			var errParts []Part
			for p.cur() != nil && p.tokenOnLine() && !p.isBlockTerminator() && !p.isOperator(";") && !p.isOperatorHere("::") && p.curLine() == line {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
			} else {
				parts = append(parts, Part{Node: p.missingNode()})
			}
			if p.isOperatorHere("::") && !p.nextTokenStartsLabel() {
				parts = append(parts, Part{Token: p.take()})
			}
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, msg)})
		}
	}
	return p.buildNode(NodeLabelStmt, parts, p.tokens[open].Span.Start)
}

func (p *parser) nextTokenStartsLabel() bool {
	i1 := p.peekIndex(1)
	i2 := p.peekIndex(2)
	if i1 < 0 || i1 >= len(p.tokens) || i2 < 0 || i2 >= len(p.tokens) {
		return false
	}
	line := p.curLine()
	return p.tokenLine(i1) == line && p.tokens[i1].Kind == lexer.TokenIdentifier &&
		p.tokenLine(i2) == line && p.tokens[i2].Kind == lexer.TokenOperator && p.tokens[i2].Text == "::"
}

func (p *parser) parseExprStmt() *Node {
	prevAllowEOFDot := p.allowEOFDot
	prevEOFDotUsed := p.eofDotUsed
	defer func() { p.eofDotUsed = prevEOFDotUsed }()
	p.allowEOFDot = true
	p.eofDotUsed = false
	first := p.parsePostfixExpression()
	p.allowEOFDot = prevAllowEOFDot
	eofDotFirst := p.eofDotUsed
	if first == nil {
		return p.parseInvalidStatement()
	}
	if first.Kind == NodeError {
		return first
	}
	if !p.beyondLineLimit() && isCompoundAssignmentOperator(p.cur()) {
		if !isCompoundTarget(first) && !p.nodeHasInvalidToken(first) {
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
		if !isAssignableVar(first) && !p.nodeHasInvalidToken(first) {
			p.report(first.Span, "invalid assignment target near '"+p.sliceText(first.Span)+"'")
		}
		p.eofDotUsed = eofDotFirst
		for !p.beyondLineLimit() && p.isOperator(",") {
			comma := p.take()
			parts = append(parts, Part{Token: comma})
			if p.atEOF() && p.lineLimit == 0 {
				// PICO-8 0.2.7 accepts an assignment target list ending in a
				// trailing comma at top-level EOF without an '='.
				parts = append(parts, Part{Node: p.missingNode()})
				return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
			}
			if p.beyondLineLimit() {
				parts = append(parts, Part{Node: p.lineBoundaryErrorNode()})
				return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
			}
			prevAllow := p.allowEOFDot
			p.allowEOFDot = true
			p.eofDotUsed = false
			target := p.parsePostfixExpression()
			p.allowEOFDot = prevAllow
			if target == nil {
				target = p.expressionErrorNode()
			} else if target.Kind != NodeError && !isAssignableVar(target) && !p.nodeHasInvalidToken(target) {
				p.report(target.Span, "invalid assignment target near '"+p.sliceText(target.Span)+"'")
			}
			parts = append(parts, Part{Node: target})
		}
		if p.beyondLineLimit() {
			parts = append(parts, Part{Node: p.lineBoundaryErrorNode()})
			return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
		}
		missingAssign := false
		if p.isOperator("=") {
			parts = append(parts, Part{Token: p.take()})
		} else if p.eofDotUsed && p.cur() == nil && p.lineLimit == 0 {
			missingAssign = true
		} else {
			parts = append(parts, Part{Node: p.missingExpected(parts, fmt.Sprintf("expected '=' near '%s'", p.foundText()))})
			missingAssign = true
		}
		if !missingAssign {
			if p.canStartExpression() {
				for {
					expr := p.parseExpression(1)
					parts = append(parts, Part{Node: expr})
					if p.isOperatorHere(",") {
						parts = append(parts, Part{Token: p.take()})
						continue
					}
					break
				}
			} else {
				parts = append(parts, Part{Node: p.expressionErrorNode()})
			}
		}
		if p.isOperatorHere("=") && !p.beyondLineLimit() {
			if !p.currentTokenInvalid() {
				p.report(p.currentSpan(), "unexpected '=' near '='")
			}
			start := p.curPos()
			line := p.curLine()
			var errParts []Part
			for p.cur() != nil && p.curLine() == line && !p.isActiveBlockTerminator() && !p.isOperator(";") {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, start)})
			}
		} else if p.suppress && p.cur() != nil && !p.beyondLineLimit() &&
			!p.isActiveBlockTerminator() && !p.isOperator(";") && !p.invalidTokenRecoveryStop() {
			start := p.curPos()
			line := p.curLine()
			var errParts []Part
			for p.cur() != nil && p.curLine() == line && !p.isActiveBlockTerminator() &&
				!p.isOperator(";") && !p.invalidTokenRecoveryStop() {
				errParts = append(errParts, Part{Token: p.take()})
			}
			if len(errParts) > 0 {
				parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, start)})
			}
		}
		return p.buildNode(NodeAssignStmt, parts, first.Span.Start)
	}
	if first.Kind == NodeCallExpr || first.Kind == NodeMethodCallExpr {
		return p.buildNode(NodeCallStmt, []Part{{Node: first}}, first.Span.Start)
	}
	if p.atEOF() && p.lineLimit == 0 && first.Kind == NodeFieldExpr && p.lastConsumedTokenIs(".") {
		// PICO-8 0.2.7 accepts an EOF-truncated prefix expression ending in a
		// trailing dot as a statement without a syntax error.
		return p.buildNode(NodeError, []Part{{Node: first}}, first.Span.Start)
	}
	// Not a valid statement: report once and consume the rest of the offending
	// logical line as an error region for recovery.
	if !p.nodeHasInvalidToken(first) {
		p.report(first.Span, "syntax error near '"+p.sliceText(first.Span)+"'")
	}
	var errParts []Part
	errParts = append(errParts, Part{Node: first})
	if !p.atEOF() {
		line := p.lineAtOffset(first.Span.Start)
		if first.Span.End > first.Span.Start {
			line = p.lineAtOffset(first.Span.End - 1)
		}
		for !p.atEOF() && p.tokenLine(p.curIndex()) == line &&
			!p.isActiveBlockTerminator() && !p.isOperator(";") {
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
	if !t.Invalid {
		p.reportAtCurrent("unexpected symbol near '%s'", p.foundText())
	}
	line := p.curLine()
	for p.cur() != nil && p.curLine() == line && !p.isActiveBlockTerminator() && !p.isOperator(";") {
		parts = append(parts, Part{Token: p.take()})
	}
	if len(parts) == 0 && p.cur() != nil {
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
	return safeDisplayText(string(sp.Slice(p.src)))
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
				if !p.currentTokenInvalid() {
					p.report(source.Span{Start: insertAt, End: insertAt},
						"expected expression after ',' in print shorthand")
				}
				parts = append(parts, Part{Node: &Node{Kind: NodeError, Span: source.Span{Start: insertAt, End: insertAt}}})
			}
			break
		}
	}
	p.lineLimit = prevLineLimit
	if p.cur() != nil && p.curLine() == line {
		p.reportAtCurrent("unexpected token after print shorthand near '%s'", p.foundText())
		var errParts []Part
		for p.cur() != nil && p.curLine() == line && !p.isBlockTerminator() && !p.isOperator(";") {
			errParts = append(errParts, Part{Token: p.take()})
		}
		if len(errParts) > 0 {
			parts = append(parts, Part{Node: p.buildNode(NodeError, errParts, p.curPos())})
		}
	}
	return p.buildNode(kind, parts, p.tokens[qTok].Span.Start)
}
