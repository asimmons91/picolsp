package format

import (
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func (p *p9Printer) printBlock(n *parser.Node) doc {
	body, has := p.blockDoc(n, -1)
	if !has {
		return dtext("")
	}
	return body
}

func (p *p9Printer) printStmt(n *parser.Node) doc {
	switch n.Kind {
	case parser.NodeLocalDeclStmt:
		return p.printLocalDecl(n)
	case parser.NodeAssignStmt:
		return p.printAssign(n)
	case parser.NodeCompoundAssignStmt:
		return p.printCompoundAssign(n)
	case parser.NodeCallStmt:
		if ch := n.Children(); len(ch) > 0 {
			return p.printExpr(ch[0], exprCtx{})
		}
	case parser.NodeReturnStmt:
		return p.printReturn(n)
	case parser.NodeBreakStmt:
		if toks := n.Tokens(); len(toks) > 0 {
			return p.emitToken(toks[0], "break")
		}
	case parser.NodeGotoStmt:
		toks := n.Tokens()
		var out []doc
		if len(toks) > 0 {
			out = append(out, p.emitToken(toks[0], "goto"))
			if len(toks) > 1 {
				out = append(out, dtext(" "), p.emitToken(toks[1], p.tokens[toks[1]].Text))
			}
		}
		return dconcat(out...)
	case parser.NodeLabelStmt:
		toks := n.Tokens()
		var out []doc
		for _, tok := range toks {
			out = append(out, p.emitToken(tok, p.tokens[tok].Text))
		}
		return dconcat(out...)
	case parser.NodeIfStmt:
		return p.printIf(n)
	case parser.NodeShorthandIfStmt:
		return p.printShorthandIf(n)
	case parser.NodeWhileStmt:
		return p.printWhile(n)
	case parser.NodeShorthandWhileStmt:
		return p.printShorthandWhile(n)
	case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
		return p.printFor(n)
	case parser.NodeRepeatStmt:
		return p.printRepeat(n)
	case parser.NodeDoStmt:
		return p.printDo(n)
	case parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt:
		return p.printFunction(n, true)
	case parser.NodePrintShorthandStmt:
		return p.printPrintShorthand(n)
	case parser.NodeEmptyStmt:
		if toks := n.Tokens(); len(toks) > 0 {
			return p.emitToken(toks[0], ";")
		}
	}
	return p.rawSpan(n.Span)
}

func (p *p9Printer) printLocalDecl(n *parser.Node) doc {
	parts := n.Parts
	if len(parts) == 0 {
		return dtext("")
	}
	var left []doc
	var right []doc
	inRight := false
	rhsOwnLayout := false
	first := true
	for i, part := range parts {
		if part.Node != nil {
			d := p.printExpr(part.Node, exprCtx{})
			if inRight {
				right = append(right, d)
				if part.Node.Kind == parser.NodeTableExpr || part.Node.Kind == parser.NodeFunctionExpr || part.Node.Kind == parser.NodeLongStringExpr {
					rhsOwnLayout = true
				}
			} else {
				left = append(left, d)
			}
			first = false
			continue
		}
		if part.Token < 0 {
			continue
		}
		tok := p.tokens[part.Token]
		switch tok.Text {
		case "local":
			left = append(left, p.emitToken(part.Token, "local"))
			if i+1 < len(parts) {
				left = append(left, dtext(" "))
			}
		case ",":
			d := dconcat(p.emitToken(part.Token, ","), dtext(" "))
			if inRight {
				right = append(right, d)
			} else {
				left = append(left, d)
			}
		case "=":
			eq := p.emitToken(part.Token, "=")
			left = append(left, dtext(" "), eq)
			inRight = true
		case ";":
			// Semicolon removed; comments remain handled by following tokens.
		default:
			d := p.emitToken(part.Token, tok.Text)
			if inRight {
				right = append(right, d)
			} else {
				left = append(left, d)
			}
		}
		_ = first
	}
	leftDoc := dconcat(left...)
	if len(right) == 0 {
		return leftDoc
	}
	rightDoc := dconcat(right...)
	if rhsOwnLayout {
		return dconcat(leftDoc, dtext(" "), rightDoc)
	}
	return dgroup(dconcat(leftDoc, difbreak(dindent(dconcat(dline(), rightDoc)), dconcat(dtext(" "), rightDoc))))
}

func (p *p9Printer) printAssign(n *parser.Node) doc {
	parts := n.Parts
	var left, right []doc
	inRight := false
	rhsOwnLayout := false
	for i, part := range parts {
		if part.Node != nil {
			d := p.printExpr(part.Node, exprCtx{})
			if inRight {
				right = append(right, d)
				if part.Node.Kind == parser.NodeTableExpr || part.Node.Kind == parser.NodeFunctionExpr || part.Node.Kind == parser.NodeLongStringExpr {
					rhsOwnLayout = true
				}
			} else {
				left = append(left, d)
			}
			continue
		}
		if part.Token < 0 {
			continue
		}
		tok := p.tokens[part.Token]
		switch tok.Text {
		case ",":
			d := dconcat(p.emitToken(part.Token, ","), dtext(" "))
			if inRight {
				right = append(right, d)
			} else {
				left = append(left, d)
			}
		case "=":
			left = append(left, dtext(" "), p.emitToken(part.Token, "="))
			inRight = true
		case ";":
		default:
			d := p.emitToken(part.Token, tok.Text)
			if inRight {
				right = append(right, d)
			} else {
				left = append(left, d)
			}
		}
		_ = i
	}
	leftDoc := dconcat(left...)
	if len(right) == 0 {
		return leftDoc
	}
	rightDoc := dconcat(right...)
	if rhsOwnLayout {
		return dconcat(leftDoc, dtext(" "), rightDoc)
	}
	return dgroup(dconcat(leftDoc, difbreak(dindent(dconcat(dline(), rightDoc)), dconcat(dtext(" "), rightDoc))))
}

func (p *p9Printer) printCompoundAssign(n *parser.Node) doc {
	parts := n.Parts
	if len(parts) == 0 {
		return dtext("")
	}
	var left doc
	var op doc
	var right doc
	for i, part := range parts {
		if i == 0 && part.Node != nil {
			left = p.printExpr(part.Node, exprCtx{})
		} else if i == 1 && part.Token >= 0 {
			op = p.emitToken(part.Token, p.tokens[part.Token].Text)
		} else if part.Node != nil {
			right = p.printExpr(part.Node, exprCtx{})
		}
	}
	if right.kind == 0 && right.text == "" && len(right.children) == 0 {
		return dconcat(left, dtext(" "), op)
	}
	return dgroup(dconcat(left, dtext(" "), op, difbreak(dindent(dconcat(dline(), right)), dconcat(dtext(" "), right))))
}

func (p *p9Printer) printReturn(n *parser.Node) doc {
	parts := n.Parts
	var out []doc
	var exprs []doc
	sawReturn := false
	for _, part := range parts {
		if part.Node != nil {
			exprs = append(exprs, p.printExpr(part.Node, exprCtx{}))
			continue
		}
		if part.Token < 0 {
			continue
		}
		tok := p.tokens[part.Token]
		switch tok.Text {
		case "return":
			out = append(out, p.emitToken(part.Token, "return"))
			sawReturn = true
		case ",":
			if len(exprs) > 0 {
				exprs = append(exprs, dconcat(p.emitToken(part.Token, ","), dtext(" ")))
			}
		case ";":
			// optional trailing semicolon removed
		default:
			if sawReturn {
				exprs = append(exprs, p.emitToken(part.Token, tok.Text))
			}
		}
	}
	if len(exprs) == 0 || !sawReturn {
		return dconcat(out...)
	}
	// Commas were appended as separator docs after previous expression; putting
	// them into exprs preserves order.
	exprDoc := dconcat(exprs...)
	own := false
	for _, part := range parts {
		if part.Node != nil && (part.Node.Kind == parser.NodeTableExpr || part.Node.Kind == parser.NodeFunctionExpr) {
			own = true
		}
	}
	if own {
		return dconcat(dconcat(out...), dtext(" "), exprDoc)
	}
	return dgroup(dconcat(dconcat(out...), difbreak(dindent(dconcat(dline(), exprDoc)), dconcat(dtext(" "), exprDoc))))
}

func (p *p9Printer) requireName(n *parser.Node) (string, bool) {
	if n == nil || n.Kind != parser.NodeLocalDeclStmt || len(n.Parts) != 4 {
		return "", false
	}
	if n.Parts[0].Token < 0 || p.tokens[n.Parts[0].Token].Text != "local" {
		return "", false
	}
	if n.Parts[1].Node == nil || n.Parts[1].Node.Kind != parser.NodeNameExpr {
		return "", false
	}
	nameToks := n.Parts[1].Node.Tokens()
	if len(nameToks) != 1 || p.tokens[nameToks[0]].Kind != lexer.TokenIdentifier {
		return "", false
	}
	if n.Parts[2].Token < 0 || p.tokens[n.Parts[2].Token].Text != "=" {
		return "", false
	}
	if n.Parts[3].Node == nil || n.Parts[3].Node.Kind != parser.NodeCallExpr {
		return "", false
	}
	info := p.parseCall(n.Parts[3].Node)
	if info.base == nil || info.base.Kind != parser.NodeNameExpr || info.methodPart {
		return "", false
	}
	baseToks := info.base.Tokens()
	if len(baseToks) != 1 || p.tokens[baseToks[0]].Text != "require" {
		return "", false
	}
	if !info.hasParens && info.sugarArg == nil {
		return "", false
	}
	if info.hasParens && len(info.args) != 1 {
		return "", false
	}
	return p.tokens[nameToks[0]].Text, true
}

func (p *p9Printer) sortedBlockChildren(block *parser.Node) []*parser.Node {
	var children []*parser.Node
	for _, ch := range block.Children() {
		if ch.Kind == parser.NodeEmptyStmt {
			continue
		}
		children = append(children, ch)
	}
	if !p.opts.SortRequires || p.blockDepth != 0 {
		return children
	}
	type reqEntry struct {
		node *parser.Node
		name string
	}
	var out []*parser.Node
	for i := 0; i < len(children); {
		name, ok := p.requireName(children[i])
		if !ok {
			out = append(out, children[i])
			i++
			continue
		}
		group := []reqEntry{{node: children[i], name: name}}
		j := i + 1
		for j < len(children) {
			name2, ok2 := p.requireName(children[j])
			if !ok2 {
				break
			}
			prev, next := children[j-1], children[j]
			if p.hasCommentIn(prev.Span.End, next.Span.Start) {
				break
			}
			if countNewlines(p.src[prev.Span.End:next.Span.Start]) > 1 {
				break
			}
			group = append(group, reqEntry{node: next, name: name2})
			j++
		}
		sort.SliceStable(group, func(a, b int) bool { return group[a].name < group[b].name })
		for _, e := range group {
			out = append(out, e.node)
		}
		i = j
	}
	return out
}

func (p *p9Printer) unconsumedCommentsIn(start, end int) []p9Comment {
	if start < 0 {
		start = 0
	}
	var out []p9Comment
	for i := p.nextComm; i < len(p.comments); i++ {
		c := p.comments[i]
		if c.Span.Start >= end {
			break
		}
		if c.Span.Start >= start {
			out = append(out, c)
		}
	}
	return out
}

func (p *p9Printer) blockDoc(block *parser.Node, closerStart int) (doc, bool) {
	if block == nil {
		return dtext(""), false
	}
	p.atLine = true
	children := p.sortedBlockChildren(block)
	if len(children) == 0 {
		return dtext(""), false
	}
	p.blockDepth++
	defer func() { p.blockDepth-- }()
	var parts []doc
	sawAny := false
	disordered := false
	prevEnd := -1
	for _, ch := range children {
		if ch.Span.Start < prevEnd {
			disordered = true
		}
		if ch.Span.End > prevEnd {
			prevEnd = ch.Span.End
		}
	}
	disabled := false
	rawStart, rawEnd := -1, -1
	flushRaw := func() {
		if rawStart < 0 || rawEnd <= rawStart {
			rawStart, rawEnd = -1, -1
			return
		}
		if sawAny {
			parts = append(parts, p.newline())
		}
		parts = append(parts, p.rawSpan(source.Span{Start: rawStart, End: rawEnd}))
		sawAny = true
		rawStart, rawEnd = -1, -1
	}
	var lastEnd = -1
	for _, ch := range children {
		var ignoreNext bool
		var endComment *p9Comment
		for _, c := range p.unconsumedCommentsIn(p.lastEnd, ch.Span.Start) {
			switch directiveKind(c.Text) {
			case "ignore":
				ignoreNext = true
				if rawStart < 0 {
					rawStart = p.lineStart(c.Span.Start)
				}
			case "start":
				disabled = true
				if rawStart < 0 {
					rawStart = p.lineStart(c.Span.Start)
				}
			case "end":
				if disabled {
					disabled = false
					cc := c
					endComment = &cc
				}
			}
		}
		if rawStart < 0 && (disabled || ignoreNext) {
			rawStart = p.lineStart(ch.Span.Start)
		}
		if rawStart >= 0 && disabled {
			rawEnd = p.lineEnd(ch.Span.End)
			continue
		}
		if rawStart >= 0 && endComment != nil {
			rawEnd = p.lineEnd(endComment.Span.End)
			flushRaw()
			if ignoreNext {
				rawStart = p.lineStart(ch.Span.Start)
				rawEnd = p.lineEnd(ch.Span.End)
				flushRaw()
				continue
			}
		} else if rawStart >= 0 && ignoreNext {
			rawEnd = p.lineEnd(ch.Span.End)
			flushRaw()
			continue
		}
		if sawAny {
			gapStart := lastEnd
			if gapStart < 0 {
				gapStart = p.lastEnd
			}
			parts = append(parts, p.newline())
			if !disordered && gapStart >= 0 && ch.Span.Start > gapStart {
				gap := p.src[gapStart:ch.Span.Start]
				if countNewlines(gap) >= 2 && !p.hasCommentIn(gapStart, ch.Span.Start) {
					parts = append(parts, dhardline())
				}
			}
		} else if p.opts.BlockNewlineGaps == BlockGapsPreserve && p.lastEnd > 0 &&
			ch.Span.Start > p.lastEnd && countNewlines(p.src[p.lastEnd:ch.Span.Start]) >= 2 &&
			!p.hasCommentIn(p.lastEnd, ch.Span.Start) {
			parts = append(parts, dhardline())
		}
		var sd doc
		if nodeHasError(p.tree, ch) {
			sd = p.rawSpan(ch.Span)
		} else {
			sd = p.printStmt(ch)
			if tr := p.flushTrailing(ch.Span.End); !isEmptyDoc(tr) {
				sd = dconcat(sd, tr)
			}
		}
		parts = append(parts, sd)
		lastEnd = p.lastEnd
		if lastEnd < ch.Span.End {
			lastEnd = ch.Span.End
		}
		sawAny = true
	}
	if rawStart >= 0 {
		rawEnd = p.lineEnd(p.lastEnd)
		flushRaw()
	}
	if !sawAny {
		return dtext(""), false
	}
	if closerStart >= 0 && p.opts.BlockNewlineGaps == BlockGapsPreserve &&
		p.lastEnd < closerStart && countNewlines(p.src[p.lastEnd:closerStart]) >= 2 &&
		!p.hasCommentIn(p.lastEnd, closerStart) {
		parts = append(parts, p.newline())
	}
	return dconcat(parts...), true
}

func isEmptyDoc(d doc) bool {
	return d.kind == docText && d.text == "" && len(d.children) == 0
}

func (p *p9Printer) printIf(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	needNewline := false
	hi := 0
	// Collapse a simple standard if (no elseif/else) when configured.
	if len(parts) == 5 && parts[0].Token >= 0 && p.tokens[parts[0].Token].Text == "if" &&
		parts[1].Node != nil && parts[2].Token >= 0 && parts[3].Node != nil &&
		parts[3].Node.Kind == parser.NodeBlock && parts[4].Token >= 0 &&
		p.tokens[parts[4].Token].Text == "end" && p.allowsConditionalCollapse(n) &&
		!p.hasCommentIn(n.Span.Start, n.Span.End) {
		if stmt, ok := p.simpleBlockStmt(parts[3].Node); ok {
			ifTok := p.emitToken(parts[0].Token, "if")
			condDoc := flattenDoc(p.printExpr(parts[1].Node, exprCtx{}))
			thenTok := p.emitToken(parts[2].Token, p.tokens[parts[2].Token].Text)
			stmtRaw := p.printStmt(stmt)
			stmtDoc := flattenDoc(stmtRaw)
			endTok := p.emitToken(parts[4].Token, "end")
			candidate := flatString(dconcat(ifTok, dtext(" "), condDoc, dtext(" "), thenTok, dtext(" "), stmtDoc, dtext(" "), endTok))
			if p.fitsWidth(candidate) {
				return dconcat(ifTok, dtext(" "), condDoc, dtext(" "), thenTok, dtext(" "), stmtDoc, dtext(" "), endTok)
			}
			return dconcat(ifTok, dtext(" "), condDoc, dtext(" "), thenTok,
				dindent(dconcat(dhardline(), stmtRaw)), p.newline(), endTok)
		}
	}
	if hi < len(parts) && parts[hi].Token >= 0 && p.tokens[parts[hi].Token].Text == "if" {
		out = append(out, p.emitToken(parts[hi].Token, "if"), dtext(" "))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil {
		out = append(out, p.printExpr(parts[hi].Node, exprCtx{}))
		hi++
	}
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, dtext(" "), p.emitToken(parts[hi].Token, p.tokens[parts[hi].Token].Text))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		closer := -1
		if hi+1 < len(parts) && parts[hi+1].Token >= 0 {
			closer = p.tokens[parts[hi+1].Token].Span.Start
		}
		body, has := p.blockDoc(parts[hi].Node, closer)
		if has {
			out = append(out, dindent(dconcat(dhardline(), body)))
		}
		needNewline = true
		hi++
	}
	for hi < len(parts) {
		part := parts[hi]
		if part.Token >= 0 {
			txt := p.tokens[part.Token].Text
			switch txt {
			case "elseif":
				if needNewline {
					out = append(out, p.newline())
					needNewline = false
				}
				out = append(out, p.emitToken(part.Token, "elseif"), dtext(" "))
				hi++
				if hi < len(parts) && parts[hi].Node != nil {
					out = append(out, p.printExpr(parts[hi].Node, exprCtx{}))
					hi++
				}
				if hi < len(parts) && parts[hi].Token >= 0 {
					out = append(out, dtext(" "), p.emitToken(parts[hi].Token, p.tokens[parts[hi].Token].Text))
					hi++
				}
				if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
					closer := -1
					if hi+1 < len(parts) && parts[hi+1].Token >= 0 {
						closer = p.tokens[parts[hi+1].Token].Span.Start
					}
					body, has := p.blockDoc(parts[hi].Node, closer)
					if has {
						out = append(out, dindent(dconcat(dhardline(), body)))
					}
					needNewline = true
					hi++
				}
			case "else":
				if needNewline {
					out = append(out, p.newline())
					needNewline = false
				}
				out = append(out, p.emitToken(part.Token, "else"))
				hi++
				if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
					closer := -1
					if hi+1 < len(parts) && parts[hi+1].Token >= 0 {
						closer = p.tokens[parts[hi+1].Token].Span.Start
					}
					body, has := p.blockDoc(parts[hi].Node, closer)
					if has {
						out = append(out, dindent(dconcat(dhardline(), body)))
					}
					needNewline = true
					hi++
				}
			case "end":
				if needNewline {
					out = append(out, p.newline())
					needNewline = false
				}
				out = append(out, p.emitToken(part.Token, "end"))
				hi++
			default:
				out = append(out, p.emitToken(part.Token, txt))
				hi++
			}
		} else if part.Node != nil {
			out = append(out, p.printExpr(part.Node, exprCtx{}))
			hi++
		} else {
			hi++
		}
	}
	return dconcat(out...)
}

func (p *p9Printer) printWhile(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "while"), dtext(" "))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil {
		out = append(out, p.printExpr(parts[hi].Node, exprCtx{}))
		hi++
	}
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, dtext(" "), p.emitToken(parts[hi].Token, p.tokens[parts[hi].Token].Text))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		body, has := p.blockDoc(parts[hi].Node, -1)
		if has {
			out = append(out, dindent(dconcat(dhardline(), body)))
		}
		hi++
	}
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.newline(), p.emitToken(parts[hi].Token, "end"))
	}
	return dconcat(out...)
}

func (p *p9Printer) printFor(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "for"), dtext(" "))
		hi++
	}
	for hi < len(parts) {
		part := parts[hi]
		if part.Node != nil {
			if part.Node.Kind == parser.NodeBlock {
				body, has := p.blockDoc(part.Node, -1)
				if has {
					out = append(out, dindent(dconcat(dhardline(), body)))
				}
				hi++
				if hi < len(parts) && parts[hi].Token >= 0 {
					out = append(out, p.newline(), p.emitToken(parts[hi].Token, "end"))
					hi++
				}
				continue
			}
			out = append(out, p.printExpr(part.Node, exprCtx{}))
			hi++
			continue
		}
		if part.Token < 0 {
			hi++
			continue
		}
		txt := p.tokens[part.Token].Text
		switch txt {
		case ",":
			out = append(out, p.emitToken(part.Token, ","), dtext(" "))
		case "=", "in":
			out = append(out, dtext(" "), p.emitToken(part.Token, txt), dtext(" "))
		case "do":
			out = append(out, dtext(" "), p.emitToken(part.Token, "do"))
		case "end":
			out = append(out, p.newline(), p.emitToken(part.Token, "end"))
		default:
			out = append(out, p.emitToken(part.Token, txt))
		}
		hi++
	}
	return dconcat(out...)
}

func (p *p9Printer) printRepeat(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "repeat"))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		body, has := p.blockDoc(parts[hi].Node, -1)
		if has {
			out = append(out, dindent(dconcat(dhardline(), body)))
		}
		hi++
	}
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.newline(), p.emitToken(parts[hi].Token, "until"), dtext(" "))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil {
		out = append(out, p.printExpr(parts[hi].Node, exprCtx{}))
	}
	return dconcat(out...)
}

func (p *p9Printer) printDo(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "do"))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		body, has := p.blockDoc(parts[hi].Node, -1)
		if has {
			out = append(out, dindent(dconcat(dhardline(), body)))
		}
		hi++
	}
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.newline(), p.emitToken(parts[hi].Token, "end"))
	}
	return dconcat(out...)
}

func (p *p9Printer) flattenBlockStatements(block *parser.Node, stopAtElse bool) doc {
	if block == nil {
		return dtext("")
	}
	var out []doc
	for _, ch := range block.Children() {
		if stopAtElse {
			// kept for clarity; block children exclude else tokens.
		}
		var d doc
		if nodeHasError(p.tree, ch) {
			d = p.rawSpan(ch.Span)
		} else {
			d = p.printStmt(ch)
		}
		if !isEmptyDoc(d) {
			if len(out) > 0 {
				out = append(out, dtext(" "))
			}
			out = append(out, flattenDoc(d))
		}
	}
	return dconcat(out...)
}

func (p *p9Printer) printShorthandIf(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "if"), dtext(" "))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil {
		out = append(out, flattenDoc(p.printExpr(parts[hi].Node, exprCtx{})))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		body := p.flattenBlockStatements(parts[hi].Node, false)
		if !isEmptyDoc(body) {
			out = append(out, dtext(" "), body)
		}
		hi++
	}
	for hi < len(parts) {
		part := parts[hi]
		if part.Token >= 0 {
			txt := p.tokens[part.Token].Text
			switch txt {
			case "elseif":
				out = append(out, dtext(" "), p.emitToken(part.Token, "elseif"), dtext(" "))
				hi++
				if hi < len(parts) && parts[hi].Node != nil {
					out = append(out, flattenDoc(p.printExpr(parts[hi].Node, exprCtx{})))
					hi++
				}
				if hi < len(parts) && parts[hi].Token >= 0 {
					out = append(out, dtext(" "), p.emitToken(parts[hi].Token, p.tokens[parts[hi].Token].Text))
					hi++
				}
				if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
					body := p.flattenBlockStatements(parts[hi].Node, true)
					if !isEmptyDoc(body) {
						out = append(out, dtext(" "), body)
					}
					hi++
				}
			case "else":
				out = append(out, dtext(" "), p.emitToken(part.Token, "else"))
				hi++
				if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
					body := p.flattenBlockStatements(parts[hi].Node, false)
					if !isEmptyDoc(body) {
						out = append(out, dtext(" "), body)
					}
					hi++
				}
			default:
				out = append(out, p.emitToken(part.Token, txt))
				hi++
			}
		} else if part.Node != nil {
			out = append(out, flattenDoc(p.printExpr(part.Node, exprCtx{})))
			hi++
		} else {
			hi++
		}
	}
	return dconcat(out...)
}

func (p *p9Printer) printShorthandWhile(n *parser.Node) doc {
	var out []doc
	parts := n.Parts
	hi := 0
	if hi < len(parts) && parts[hi].Token >= 0 {
		out = append(out, p.emitToken(parts[hi].Token, "while"), dtext(" "))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil {
		out = append(out, flattenDoc(p.printExpr(parts[hi].Node, exprCtx{})))
		hi++
	}
	if hi < len(parts) && parts[hi].Node != nil && parts[hi].Node.Kind == parser.NodeBlock {
		body := p.flattenBlockStatements(parts[hi].Node, false)
		if !isEmptyDoc(body) {
			out = append(out, dtext(" "), body)
		}
	}
	return dconcat(out...)
}

// normalizeString applies quoteStyle to a short quoted string token.
func (p *p9Printer) normalizeString(raw string, tokIdx int) string {
	if len(raw) < 2 {
		return raw
	}
	q := raw[0]
	if q != '\'' && q != '"' {
		return raw
	}
	if raw[len(raw)-1] != q {
		return raw
	}
	// If token was flagged invalid, keep verbatim.
	if tokIdx >= 0 && tokIdx < len(p.tokens) && p.tokens[tokIdx].Invalid {
		return raw
	}
	inner := raw[1 : len(raw)-1]
	doubleCost, singleCost := 0, 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c == '\\' && i+1 < len(inner) {
			n := inner[i+1]
			if n == '"' {
				doubleCost++
			} else if n == '\'' {
				singleCost++
			}
			i++
			continue
		}
		if c == '"' {
			doubleCost++
		} else if c == '\'' {
			singleCost++
		}
	}
	var target byte
	switch p.opts.QuoteStyle {
	case QuoteForceSingle:
		target = '\''
	case QuoteForceDouble:
		target = '"'
	case QuoteAutoPreferSingle:
		if singleCost <= doubleCost {
			target = '\''
		} else {
			target = '"'
		}
	default: // autoPreferDouble
		if doubleCost <= singleCost {
			target = '"'
		} else {
			target = '\''
		}
	}
	if target == q {
		// Still normalize unnecessary escapes of the other quote.
	}
	var b strings.Builder
	b.WriteByte(target)
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c == '\\' && i+1 < len(inner) {
			n := inner[i+1]
			switch n {
			case '"', '\'':
				if n == target {
					b.WriteByte('\\')
				}
				b.WriteByte(n)
				i++
				continue
			default:
				b.WriteByte('\\')
				b.WriteByte(n)
				i++
				continue
			}
		}
		if c == target {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	b.WriteByte(target)
	return b.String()
}
