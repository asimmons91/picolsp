package format

import (
	"strings"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

type p9Comment struct {
	Span source.Span
	Text string
	Kind lexer.TokenKind
}

type p9Printer struct {
	tree       *parser.Tree
	tokens     []lexer.Token
	src        []byte
	opts       Options
	lines      source.LineIndex
	comments   []p9Comment
	nextComm   int
	lastEnd    int
	atLine     bool
	forceFlat  int
	blockDepth int
}

func newP9Printer(tree *parser.Tree, opts Options) *p9Printer {
	p := &p9Printer{
		tree: tree, tokens: tree.Tokens, src: tree.Source, opts: opts,
		lines: source.NewLineIndex(tree.Source), atLine: true,
	}
	for _, tok := range tree.Tokens {
		if tok.Kind == lexer.TokenLineComment || tok.Kind == lexer.TokenLongComment {
			p.comments = append(p.comments, p9Comment{Span: tok.Span, Text: tok.Text, Kind: tok.Kind})
		}
	}
	return p
}

func (p *p9Printer) lineEnd(off int) int {
	if off < 0 {
		off = 0
	}
	for i := off; i < len(p.src); i++ {
		if p.src[i] == '\n' || p.src[i] == '\r' {
			return i
		}
	}
	return len(p.src)
}

func (p *p9Printer) lineStart(off int) int {
	if off <= 0 {
		return 0
	}
	ln := p.lines.Line(off)
	if ln >= 0 && ln < len(p.lines.Starts) {
		return p.lines.Starts[ln]
	}
	return 0
}

func directiveKind(text string) string {
	if !strings.HasPrefix(text, "--") {
		return ""
	}
	body := strings.TrimSpace(strings.TrimPrefix(text, "--"))
	switch body {
	case "picolsp: ignore":
		return "ignore"
	case "picolsp: ignore start":
		return "start"
	case "picolsp: ignore end":
		return "end"
	}
	return ""
}

func (p *p9Printer) directiveInRange(start, end int) (string, p9Comment) {
	for _, c := range p.comments {
		if c.Span.Start < start || c.Span.Start >= end {
			continue
		}
		if k := directiveKind(c.Text); k != "" {
			return k, c
		}
	}
	return "", p9Comment{}
}

func flatString(d doc) string {
	r := renderer{width: 0, tabSize: 2, insertSpaces: true, eol: "\n"}
	return r.render(d)
}

func countNewlines(b []byte) int {
	n := 0
	for i := 0; i < len(b); i++ {
		if b[i] == '\r' {
			if i+1 < len(b) && b[i+1] == '\n' {
				i++
			}
			n++
		} else if b[i] == '\n' {
			n++
		}
	}
	return n
}

func (p *p9Printer) commentDoc(c p9Comment) doc {
	return dtext(c.Text)
}

func (p *p9Printer) emitCommentsBefore(offset int) doc {
	var parts []doc
	for p.nextComm < len(p.comments) && p.comments[p.nextComm].Span.Start < offset {
		c := p.comments[p.nextComm]
		p.nextComm++
		gap := p.src[p.lastEnd:c.Span.Start]
		if p.lastEnd > c.Span.Start {
			gap = nil
		}
		newlines := countNewlines(gap)
		trailing := p.lastEnd > 0 && !p.atLine && newlines == 0
		if trailing {
			parts = append(parts, dtext(" "), p.commentDoc(c))
			p.atLine = false
			if c.Kind == lexer.TokenLineComment {
				parts = append(parts, dhardline())
				p.atLine = true
			} else {
				parts = append(parts, dtext(" "))
				p.atLine = false
			}
		} else {
			if !p.atLine {
				parts = append(parts, dhardline())
				p.atLine = true
			}
			if p.lastEnd > 0 && newlines >= 2 {
				parts = append(parts, dhardline())
			}
			parts = append(parts, p.commentDoc(c))
			p.atLine = false
			parts = append(parts, dhardline())
			p.atLine = true
		}
		p.lastEnd = c.Span.End
	}
	if len(parts) == 0 {
		return dtext("")
	}
	return dconcat(parts...)
}

func (p *p9Printer) emitToken(idx int, text string) doc {
	if idx < 0 || idx >= len(p.tokens) {
		return dtext(text)
	}
	tok := p.tokens[idx]
	lead := p.emitCommentsBefore(tok.Span.Start)
	p.lastEnd = tok.Span.End
	p.atLine = false
	return dconcat(lead, dtext(text))
}

func (p *p9Printer) emitTokText(idx int, text string) doc {
	if idx < 0 || idx >= len(p.tokens) {
		return dtext(text)
	}
	tok := p.tokens[idx]
	lead := p.emitCommentsBefore(tok.Span.Start)
	p.lastEnd = tok.Span.End
	p.atLine = strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\r")
	return dconcat(lead, dtext(text))
}

func (p *p9Printer) rawSpan(span source.Span) doc {
	for p.nextComm < len(p.comments) && p.comments[p.nextComm].Span.Start < span.End {
		p.nextComm++
	}
	if span.End > len(p.src) {
		span.End = len(p.src)
	}
	if span.Start < 0 {
		span.Start = 0
	}
	if span.End < span.Start {
		span.End = span.Start
	}
	raw := string(p.src[span.Start:span.End])
	p.lastEnd = span.End
	p.atLine = strings.HasSuffix(raw, "\n") || strings.HasSuffix(raw, "\r")
	return dtext(raw)
}

func (p *p9Printer) flushTrailing(offset int) doc {
	lineEnd := p.lineEnd(offset)
	if lineEnd <= offset {
		return dtext("")
	}
	var parts []doc
	for p.nextComm < len(p.comments) && p.comments[p.nextComm].Span.Start < lineEnd {
		c := p.comments[p.nextComm]
		if c.Span.Start < offset {
			p.nextComm++
			continue
		}
		parts = append(parts, dtext(" "), dtext(c.Text))
		p.lastEnd = c.Span.End
		p.atLine = false
		p.nextComm++
	}
	if len(parts) == 0 {
		return dtext("")
	}
	return dconcat(parts...)
}

func (p *p9Printer) newline() doc {
	p.atLine = true
	return dhardline()
}

func (p *p9Printer) hasCommentIn(start, end int) bool {
	for _, c := range p.comments {
		if c.Span.Start >= start && c.Span.Start < end {
			return true
		}
	}
	return false
}

func nodeHasError(tree *parser.Tree, n *parser.Node) bool {
	if n == nil {
		return true
	}
	bad := false
	var visit func(*parser.Node)
	visit = func(x *parser.Node) {
		if x == nil || bad {
			return
		}
		if x.Kind == parser.NodeError || x.Kind == parser.NodeMissingToken {
			bad = true
			return
		}
		for _, part := range x.Parts {
			if part.Node != nil {
				visit(part.Node)
			} else if part.Token >= 0 && part.Token < len(tree.Tokens) && tree.Tokens[part.Token].Invalid {
				bad = true
				return
			}
		}
	}
	visit(n)
	return bad
}

func (p *p9Printer) printNode(n *parser.Node, ctx exprCtx) doc {
	if n == nil {
		return dtext("")
	}
	switch n.Kind {
	case parser.NodeChunk:
		if len(n.Children()) > 0 {
			return p.printBlock(n.Children()[0])
		}
		return dtext("")
	case parser.NodeBlock:
		return p.printBlock(n)
	case parser.NodeNameExpr, parser.NodeNilExpr, parser.NodeTrueExpr, parser.NodeFalseExpr,
		parser.NodeNumberExpr, parser.NodeLongStringExpr, parser.NodeVarargExpr:
		if t := n.Tokens(); len(t) > 0 {
			return p.emitToken(t[0], p.tokens[t[0]].Text)
		}
	case parser.NodeStringExpr:
		if t := n.Tokens(); len(t) > 0 {
			return p.emitToken(t[0], p.normalizeString(p.tokens[t[0]].Text, t[0]))
		}
	case parser.NodeParenExpr:
		children := n.Children()
		if len(children) == 1 && children[0].Kind == parser.NodeParenExpr {
			// Nested redundant parentheses: drop the outer pair.
			return p.printExpr(children[0], ctx)
		}
		if len(children) == 1 && ctx.dropParens {
			return p.printExpr(children[0], ctx)
		}
		toks := n.Tokens()
		var parts []doc
		if len(toks) >= 1 {
			parts = append(parts, p.emitToken(toks[0], "("))
		}
		for _, ch := range children {
			parts = append(parts, p.printExpr(ch, exprCtx{}))
		}
		if len(toks) >= 2 {
			parts = append(parts, p.emitToken(toks[len(toks)-1], ")"))
		}
		return dconcat(parts...)
	case parser.NodeUnaryExpr:
		parts := n.Parts
		var out []doc
		for _, part := range parts {
			if part.Node != nil {
				out = append(out, p.printExpr(part.Node, exprCtx{unaryOperand: true}))
			} else {
				tok := p.tokens[part.Token]
				out = append(out, p.emitToken(part.Token, tok.Text))
				if tok.Kind == lexer.TokenKeyword && tok.Text == "not" {
					out = append(out, dtext(" "))
				}
			}
		}
		return dconcat(out...)
	case parser.NodeBinaryExpr:
		children := n.Children()
		toks := n.Tokens()
		if len(children) == 2 && len(toks) >= 1 {
			left := p.printExpr(children[0], exprCtx{suffix: ctx.suffix})
			tok := toks[0]
			op := p.emitToken(tok, p.tokens[tok].Text)
			right := p.printExpr(children[1], exprCtx{})
			return dgroup(dconcat(left, dindent(dconcat(dline(), op, dtext(" "), right))))
		}
	case parser.NodeTableExpr:
		return p.printTable(n)
	case parser.NodeTableField:
		return p.printTableField(n)
	case parser.NodeIndexExpr:
		children := n.Children()
		toks := n.Tokens()
		var out []doc
		if len(children) >= 1 {
			out = append(out, p.printExpr(children[0], exprCtx{suffix: true}))
		}
		if len(toks) >= 2 {
			out = append(out, p.emitToken(toks[0], "["))
			if len(children) >= 2 {
				out = append(out, p.printExpr(children[1], exprCtx{}))
			}
			out = append(out, p.emitToken(toks[len(toks)-1], "]"))
		}
		return dconcat(out...)
	case parser.NodeFieldExpr:
		children := n.Children()
		toks := n.Tokens()
		var out []doc
		if len(children) >= 1 {
			out = append(out, p.printExpr(children[0], exprCtx{suffix: true}))
		}
		for i, tok := range toks {
			if i == 0 {
				out = append(out, p.emitToken(tok, "."))
			} else {
				out = append(out, p.emitToken(tok, p.tokens[tok].Text))
			}
		}
		return dconcat(out...)
	case parser.NodeCallExpr:
		return p.printCall(n, ctx)
	case parser.NodeMethodCallExpr:
		return p.printMethodCall(n, ctx)
	case parser.NodeFunctionExpr:
		return p.printFunction(n, false)
	case parser.NodeFunctionParams:
		return p.printParams(n)
	case parser.NodeParam:
		if t := n.Tokens(); len(t) > 0 {
			return p.emitToken(t[0], p.tokens[t[0]].Text)
		}
	case parser.NodePrintShorthandExpr:
		return p.printPrintShorthand(n)
	}
	// Statement kinds.
	switch n.Kind {
	case parser.NodeLocalDeclStmt, parser.NodeAssignStmt, parser.NodeCompoundAssignStmt,
		parser.NodeCallStmt, parser.NodeIfStmt, parser.NodeShorthandIfStmt,
		parser.NodeWhileStmt, parser.NodeShorthandWhileStmt,
		parser.NodeNumericForStmt, parser.NodeGenericForStmt,
		parser.NodeRepeatStmt, parser.NodeDoStmt, parser.NodeReturnStmt,
		parser.NodeBreakStmt, parser.NodeGotoStmt, parser.NodeLabelStmt,
		parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt, parser.NodePrintShorthandStmt,
		parser.NodeEmptyStmt:
		return p.printStmt(n)
	}
	if n.Kind == parser.NodeError || n.Kind == parser.NodeMissingToken {
		return p.rawSpan(n.Span)
	}
	// Fallback: emit direct tokens and children in source order.
	var out []doc
	for _, part := range n.Parts {
		if part.Node != nil {
			out = append(out, p.printNode(part.Node, exprCtx{}))
		} else if part.Token >= 0 {
			tok := p.tokens[part.Token]
			out = append(out, p.emitToken(part.Token, tok.Text))
		}
	}
	return dconcat(out...)
}

type exprCtx struct {
	suffix       bool
	unaryOperand bool
	dropParens   bool
}

func (p *p9Printer) printExpr(n *parser.Node, ctx exprCtx) doc {
	return p.printNode(n, ctx)
}

func (p *p9Printer) tableForcedMultiline(n *parser.Node, openTok, closeTok int, children []*parser.Node) bool {
	if p.hasCommentIn(p.tokens[openTok].Span.End, p.tokens[closeTok].Span.Start) {
		return true
	}
	if len(children) > 0 && countNewlines(p.src[p.tokens[openTok].Span.End:children[0].Span.Start]) > 0 {
		return true
	}
	for _, ch := range children {
		hasFunc := false
		var walk func(*parser.Node)
		walk = func(x *parser.Node) {
			if x == nil || hasFunc {
				return
			}
			if x.Kind == parser.NodeFunctionExpr {
				hasFunc = true
				return
			}
			for _, p2 := range x.Parts {
				if p2.Node != nil {
					walk(p2.Node)
				}
			}
		}
		walk(ch)
		if hasFunc {
			return true
		}
	}
	return false
}

func (p *p9Printer) printTable(n *parser.Node) doc {
	children := n.Children()
	toks := n.Tokens()
	if len(toks) == 0 {
		return dtext("{}")
	}
	open, close := toks[0], toks[len(toks)-1]
	forced := p.tableForcedMultiline(n, open, close, children)
	openDoc := p.emitToken(open, "{")
	if len(children) == 0 {
		closeDoc := p.emitToken(close, "}")
		return dconcat(openDoc, closeDoc)
	}
	if !forced {
		var fieldDocs []doc
		fieldIter := 0
		for _, part := range n.Parts {
			if part.Node != nil && part.Node.Kind == parser.NodeTableField {
				fieldDocs = append(fieldDocs, p.printTableField(part.Node))
				fieldIter++
			}
		}
		_ = fieldIter
		closeDoc := p.emitToken(close, "}")
		body := joinDocs(dconcat(dtext(","), dline()), fieldDocs)
		return dgroup(dconcat(
			openDoc,
			dindent(dconcat(dline(), body)),
			difbreak(dtext(","), dtext("")),
			dline(),
			closeDoc,
		))
	}
	p.atLine = true
	var entries []doc
	lastWasField := false
	fieldCount := 0
	for i := 1; i < len(n.Parts)-1; i++ {
		part := n.Parts[i]
		if part.Node != nil && part.Node.Kind == parser.NodeTableField {
			if fieldCount > 0 {
				entries = append(entries, dhardline())
				p.atLine = true
			}
			entries = append(entries, p.printTableField(part.Node))
			fieldCount++
			lastWasField = true
			continue
		}
		if part.Token >= 0 {
			txt := p.tokens[part.Token].Text
			if txt == "," || txt == ";" {
				comma := p.emitToken(part.Token, ",")
				entries = append(entries, comma)
				if tr := p.flushTrailing(p.tokens[part.Token].Span.End); !isEmptyDoc(tr) {
					entries = append(entries, tr)
				}
				lastWasField = false
				p.atLine = false
			}
		}
	}
	_ = lastWasField
	// Ensure trailing comma after the last field when no separator existed.
	// Separators were already emitted above when present.
	lastPart := n.Parts[len(n.Parts)-2]
	if lastPart.Node != nil && lastPart.Node.Kind == parser.NodeTableField {
		entries = append(entries, dtext(","))
	}
	p.atLine = true
	closeDoc := p.emitToken(close, "}")
	body := dconcat(entries...)
	return dconcat(
		openDoc,
		dindent(dconcat(dhardline(), body)),
		dhardline(),
		closeDoc,
	)
}

func joinDocs(sep doc, docs []doc) doc {
	if len(docs) == 0 {
		return dtext("")
	}
	parts := make([]doc, 0, len(docs)*2-1)
	for i, d := range docs {
		if i > 0 {
			parts = append(parts, sep)
		}
		parts = append(parts, d)
	}
	return dconcat(parts...)
}

func (p *p9Printer) printTableField(n *parser.Node) doc {
	parts := n.Parts
	// Field forms: [key] = value, name = value, or value.
	var children []*parser.Node
	seenEq := false
	var keyToken int = -1
	for _, part := range parts {
		if part.Node != nil {
			children = append(children, part.Node)
			continue
		}
		tok := p.tokens[part.Token]
		if tok.Text == "=" {
			seenEq = true
		} else if !seenEq && tok.Kind == lexer.TokenIdentifier {
			keyToken = part.Token
		}
	}
	if len(children) == 0 {
		return dtext("")
	}
	if len(parts) > 0 && parts[0].Token >= 0 && p.tokens[parts[0].Token].Text == "[" {
		// [expr] = value
		toks := n.Tokens()
		var out []doc
		out = append(out, p.emitToken(toks[0], "["))
		if len(children) >= 1 {
			key := children[0]
			if key.Kind == parser.NodeStringExpr || key.Kind == parser.NodeLongStringExpr {
				out = append(out, dtext(" "), p.printExpr(key, exprCtx{}), dtext(" "))
			} else {
				out = append(out, p.printExpr(key, exprCtx{}))
			}
		}
		if len(toks) >= 2 {
			out = append(out, p.emitToken(toks[1], "]"))
		}
		// find equal token
		for i, part := range parts {
			if part.Token >= 0 && p.tokens[part.Token].Text == "=" {
				_ = i
				out = append(out, dtext(" "), p.emitToken(part.Token, "="), dtext(" "))
				break
			}
		}
		if len(children) >= 2 {
			out = append(out, p.printExpr(children[1], exprCtx{}))
		}
		return dconcat(out...)
	}
	if keyToken >= 0 {
		// name = value
		var out []doc
		for _, part := range parts {
			if part.Node != nil {
				out = append(out, p.printExpr(part.Node, exprCtx{}))
			} else if part.Token == keyToken {
				out = append(out, p.emitToken(part.Token, p.tokens[part.Token].Text))
			} else if p.tokens[part.Token].Text == "=" {
				out = append(out, dtext(" "), p.emitToken(part.Token, "="), dtext(" "))
			}
		}
		return dconcat(out...)
	}
	// value-only field
	return p.printExpr(children[0], exprCtx{})
}

type callArgsParse struct {
	base       *parser.Node
	colonTok   int
	nameTok    int
	openTok    int
	closeTok   int
	args       []*parser.Node
	hasParens  bool
	sugarArg   *parser.Node
	methodPart bool
}

func (p *p9Printer) parseCall(n *parser.Node) callArgsParse {
	res := callArgsParse{colonTok: -1, nameTok: -1, openTok: -1, closeTok: -1}
	start := 0
	if len(n.Parts) == 0 {
		return res
	}
	if n.Parts[0].Node != nil {
		res.base = n.Parts[0].Node
		start = 1
	}
	if n.Kind == parser.NodeMethodCallExpr && len(n.Parts) >= 3 &&
		n.Parts[start].Node == nil && n.Parts[start+1].Node == nil {
		res.methodPart = true
		res.colonTok = n.Parts[start].Token
		res.nameTok = n.Parts[start+1].Token
		start += 2
	}
	seenOpen := false
	for i := start; i < len(n.Parts); i++ {
		part := n.Parts[i]
		if part.Token >= 0 {
			txt := p.tokens[part.Token].Text
			if txt == "(" {
				res.hasParens = true
				res.openTok = part.Token
				seenOpen = true
				continue
			}
			if txt == ")" && seenOpen {
				res.closeTok = part.Token
				continue
			}
		}
		if part.Node != nil {
			if seenOpen {
				res.args = append(res.args, part.Node)
			} else {
				res.sugarArg = part.Node
			}
		}
	}
	return res
}

func (p *p9Printer) shouldSpaceCallName() bool {
	return p.opts.SpaceAfterFunctionNames == SpaceAfterCalls || p.opts.SpaceAfterFunctionNames == SpaceAfterAlways
}

func (p *p9Printer) shouldSpaceDefName() bool {
	return p.opts.SpaceAfterFunctionNames == SpaceAfterDefinitions || p.opts.SpaceAfterFunctionNames == SpaceAfterAlways
}

func calleeHasName(n *parser.Node) bool {
	switch n.Kind {
	case parser.NodeNameExpr, parser.NodeFieldExpr:
		return true
	}
	return false
}

func isStringArg(n *parser.Node) bool {
	return n != nil && (n.Kind == parser.NodeStringExpr || n.Kind == parser.NodeLongStringExpr)
}

func isTableArg(n *parser.Node) bool {
	return n != nil && n.Kind == parser.NodeTableExpr
}

func (p *p9Printer) wantParens(mode CallParentheses, inputParens bool, argKind string, callSuffix bool) bool {
	if callSuffix && !inputParens {
		return false
	}
	want := inputParens
	switch mode {
	case CallParensAlways:
		want = true
	case CallParensNoSingleString:
		want = argKind == "table"
	case CallParensNoSingleTable:
		want = argKind == "string"
	case CallParensNone:
		want = false
	case CallParensInput, "":
		want = inputParens
	}
	if callSuffix && inputParens {
		// Removing parens on a call result that is indexed/called can change parse.
		return true
	}
	return want
}

func (p *p9Printer) printCall(n *parser.Node, ctx exprCtx) doc {
	info := p.parseCall(n)
	var baseDoc doc
	if info.base != nil {
		baseDoc = p.printExpr(info.base, exprCtx{suffix: true})
	}
	return p.printCallWithArgs(baseDoc, info, ctx, info.base)
}

func (p *p9Printer) printMethodCall(n *parser.Node, ctx exprCtx) doc {
	info := p.parseCall(n)
	var baseDoc doc
	if info.base != nil {
		baseDoc = p.printExpr(info.base, exprCtx{suffix: true})
	}
	colon := p.emitToken(info.colonTok, ":")
	nameText := ""
	if info.nameTok >= 0 {
		nameText = p.tokens[info.nameTok].Text
	}
	name := p.emitToken(info.nameTok, nameText)
	pre := dconcat(baseDoc, colon, name)
	return p.printCallWithArgs(pre, info, ctx, nil)
}

func (p *p9Printer) printCallWithArgs(pre doc, info callArgsParse, ctx exprCtx, base *parser.Node) doc {
	var out []doc
	out = append(out, pre)
	if !info.hasParens {
		// Sugar call.
		arg := info.sugarArg
		if arg == nil {
			return dconcat(out...)
		}
		kind := "string"
		if isTableArg(arg) {
			kind = "table"
		}
		useParens := p.wantParens(p.opts.CallParentheses, false, kind, ctx.suffix)
		if useParens {
			if p.shouldSpaceCallName() {
				out = append(out, dtext(" "))
			}
			out = append(out, dtext("("))
			out = append(out, p.printExpr(arg, exprCtx{}))
			out = append(out, dtext(")"))
			return dconcat(out...)
		}
		out = append(out, dtext(" "), p.printExpr(arg, exprCtx{}))
		return dconcat(out...)
	}
	argKind := ""
	if len(info.args) == 1 {
		if isStringArg(info.args[0]) {
			argKind = "string"
		} else if isTableArg(info.args[0]) {
			argKind = "table"
		}
	}
	useParens := true
	if argKind != "" {
		useParens = p.wantParens(p.opts.CallParentheses, true, argKind, ctx.suffix)
		// Keep parens when comments exist inside the argument list.
		if !useParens && p.hasCommentIn(p.tokens[info.openTok].Span.End, p.tokens[info.closeTok].Span.Start) {
			useParens = true
		}
	}
	if !useParens && len(info.args) == 1 {
		out = append(out, dtext(" "), p.printExpr(info.args[0], exprCtx{}))
		return dconcat(out...)
	}
	if p.shouldSpaceCallName() && (info.methodPart || calleeHasName(base)) {
		out = append(out, dtext(" "))
	}
	var openDoc doc
	if info.openTok >= 0 {
		openDoc = p.emitToken(info.openTok, "(")
	} else {
		openDoc = dtext("(")
	}
	argDocs := make([]doc, 0, len(info.args))
	for _, a := range info.args {
		argDocs = append(argDocs, p.printExpr(a, exprCtx{}))
	}
	var closeDoc doc
	if info.closeTok >= 0 {
		closeDoc = p.emitToken(info.closeTok, ")")
	} else {
		closeDoc = dtext(")")
	}
	if len(argDocs) == 0 {
		out = append(out, openDoc, closeDoc)
		return dconcat(out...)
	}
	body := joinDocs(dconcat(dtext(","), dline()), argDocs)
	callDoc := dgroup(dconcat(openDoc, dindent(dconcat(dsoftline(), body)), dsoftline(), closeDoc))
	out = append(out, callDoc)
	return dconcat(out...)
}

func (p *p9Printer) printParams(n *parser.Node) doc {
	toks := n.Tokens()
	children := n.Children()
	if len(toks) < 2 {
		var out []doc
		for _, part := range n.Parts {
			if part.Node != nil {
				out = append(out, p.printExpr(part.Node, exprCtx{}))
			} else if part.Token >= 0 {
				out = append(out, p.emitToken(part.Token, p.tokens[part.Token].Text))
			}
		}
		return dconcat(out...)
	}
	open := p.emitToken(toks[0], "(")
	var params []doc
	for _, ch := range children {
		params = append(params, p.printExpr(ch, exprCtx{}))
	}
	close := p.emitToken(toks[len(toks)-1], ")")
	if len(params) == 0 {
		return dconcat(open, close)
	}
	body := joinDocs(dconcat(dtext(","), dline()), params)
	return dgroup(dconcat(open, dindent(dconcat(dsoftline(), body)), dsoftline(), close))
}

func simpleCollapsibleStmtKind(k parser.NodeKind) bool {
	switch k {
	case parser.NodeLocalDeclStmt, parser.NodeAssignStmt, parser.NodeCompoundAssignStmt,
		parser.NodeCallStmt, parser.NodeReturnStmt, parser.NodeBreakStmt,
		parser.NodeGotoStmt, parser.NodeLabelStmt, parser.NodePrintShorthandStmt:
		return true
	}
	return false
}

func nodeContainsFunction(n *parser.Node) bool {
	found := false
	var walk func(*parser.Node)
	walk = func(x *parser.Node) {
		if x == nil || found {
			return
		}
		switch x.Kind {
		case parser.NodeFunctionExpr, parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt:
			found = true
			return
		}
		for _, part := range x.Parts {
			if part.Node != nil {
				walk(part.Node)
			}
		}
	}
	walk(n)
	return found
}

func (p *p9Printer) simpleBlockStmt(block *parser.Node) (*parser.Node, bool) {
	if block == nil {
		return nil, false
	}
	var stmt *parser.Node
	for _, ch := range block.Children() {
		if ch.Kind == parser.NodeEmptyStmt {
			continue
		}
		if stmt != nil {
			return nil, false
		}
		stmt = ch
	}
	if stmt == nil || !simpleCollapsibleStmtKind(stmt.Kind) || nodeContainsFunction(stmt) {
		return nil, false
	}
	return stmt, true
}

func (p *p9Printer) allowsFunctionCollapse(n *parser.Node) bool {
	switch p.opts.CollapseSimpleStatement {
	case CollapseFunctionOnly, CollapseAlways:
		return true
	case CollapseInput:
		return p.lines.Line(n.Span.Start) == p.lines.Line(maxInt(n.Span.End-1, n.Span.Start))
	}
	return false
}

func (p *p9Printer) allowsConditionalCollapse(n *parser.Node) bool {
	switch p.opts.CollapseSimpleStatement {
	case CollapseConditionalOnly, CollapseAlways:
		return true
	case CollapseInput:
		return p.lines.Line(n.Span.Start) == p.lines.Line(maxInt(n.Span.End-1, n.Span.Start))
	}
	return false
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (p *p9Printer) fitsWidth(s string) bool {
	if p.opts.ColumnWidth <= 0 {
		return true
	}
	return visualWidth(s, p.opts.TabSize) <= p.opts.ColumnWidth
}

func (p *p9Printer) printFunction(n *parser.Node, named bool) doc {
	var out []doc
	var block *parser.Node
	endTok := -1
	for i, part := range n.Parts {
		if part.Node != nil {
			switch part.Node.Kind {
			case parser.NodeFunctionParams:
				if p.shouldSpaceDefName() && named {
					out = append(out, dtext(" "))
				}
				out = append(out, p.printParams(part.Node))
			case parser.NodeBlock:
				block = part.Node
			default:
				out = append(out, p.printExpr(part.Node, exprCtx{}))
			}
			continue
		}
		if part.Token < 0 {
			continue
		}
		txt := p.tokens[part.Token].Text
		switch txt {
		case "local":
			out = append(out, p.emitToken(part.Token, "local"), dtext(" "))
		case "function":
			out = append(out, p.emitToken(part.Token, "function"))
			if named {
				out = append(out, dtext(" "))
			}
		case "end":
			endTok = part.Token
		default:
			out = append(out, p.emitToken(part.Token, txt))
		}
		_ = i
	}
	if block != nil {
		hasComments := p.hasCommentIn(n.Span.Start, n.Span.End)
		if !hasComments && len(block.Children()) == 0 && endTok >= 0 {
			// Empty functions collapse unless Input preserves a multiline shape.
			if p.opts.CollapseSimpleStatement != CollapseInput ||
				p.lines.Line(n.Span.Start) == p.lines.Line(maxInt(n.Span.End-1, n.Span.Start)) {
				out = append(out, dtext(" "), p.emitToken(endTok, "end"))
				return dconcat(out...)
			}
		}
		if !hasComments && p.allowsFunctionCollapse(n) && endTok >= 0 {
			if stmt, ok := p.simpleBlockStmt(block); ok {
				stmtDoc := p.printStmt(stmt)
				flatStmt := flattenDoc(stmtDoc)
				candidate := flatString(dconcat(dconcat(out...), dtext(" "), flatStmt, dtext(" end")))
				if p.fitsWidth(candidate) {
					out = append(out, dtext(" "), flatStmt, dtext(" "), p.emitToken(endTok, "end"))
					return dconcat(out...)
				}
				out = append(out, dindent(dconcat(dhardline(), stmtDoc)), p.newline(), p.emitToken(endTok, "end"))
				return dconcat(out...)
			}
		}
		closer := -1
		if endTok >= 0 {
			closer = p.tokens[endTok].Span.Start
		}
		bodyDoc, hasContent := p.blockDoc(block, closer)
		if hasContent {
			out = append(out, dindent(dconcat(dhardline(), bodyDoc)))
		}
	}
	if endTok >= 0 {
		out = append(out, p.newline(), p.emitToken(endTok, "end"))
	}
	return dconcat(out...)
}

func (p *p9Printer) printPrintShorthand(n *parser.Node) doc {
	var out []doc
	for _, part := range n.Parts {
		if part.Node != nil {
			out = append(out, p.printExpr(part.Node, exprCtx{}))
		} else if part.Token >= 0 {
			tok := p.tokens[part.Token]
			if tok.Kind == lexer.TokenQuestion {
				out = append(out, p.emitToken(part.Token, "?"))
			} else if tok.Text == "," {
				out = append(out, p.emitToken(part.Token, ","), dtext(" "))
			} else {
				out = append(out, p.emitToken(part.Token, tok.Text))
			}
		}
	}
	return flattenDoc(dconcat(out...))
}

func flattenDoc(d doc) doc {
	switch d.kind {
	case docText:
		return d
	case docConcat:
		parts := make([]doc, len(d.children))
		for i, c := range d.children {
			parts[i] = flattenDoc(c)
		}
		return dconcat(parts...)
	case docGroup:
		return flattenDoc(d.children[0])
	case docIndent:
		return flattenDoc(d.children[0])
	case docLine:
		return dtext(" ")
	case docSoftLine:
		return dtext("")
	case docHardLine:
		return dtext(" ")
	case docIfBreak:
		return flattenDoc(d.children[1])
	}
	return d
}
