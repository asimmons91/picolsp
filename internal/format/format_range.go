package format

import (
	"bytes"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func isStmtKind(k parser.NodeKind) bool {
	switch k {
	case parser.NodeEmptyStmt, parser.NodeLocalDeclStmt, parser.NodeLocalFunctionStmt,
		parser.NodeAssignStmt, parser.NodeCompoundAssignStmt, parser.NodeCallStmt,
		parser.NodeIfStmt, parser.NodeShorthandIfStmt, parser.NodeWhileStmt,
		parser.NodeShorthandWhileStmt, parser.NodeNumericForStmt, parser.NodeGenericForStmt,
		parser.NodeRepeatStmt, parser.NodeDoStmt, parser.NodeReturnStmt,
		parser.NodeBreakStmt, parser.NodeGotoStmt, parser.NodeLabelStmt,
		parser.NodeFunctionStmt, parser.NodePrintShorthandStmt:
		return true
	}
	return false
}

type rangeStmtInfo struct {
	node      *parser.Node
	depth     int
	parent    int
	startLine int
	endLine   int
}

func collectBlockRangeStmts(block *parser.Node, depth, parent int, lines source.LineIndex, out *[]rangeStmtInfo) {
	if block == nil {
		return
	}
	for _, ch := range block.Children() {
		collectStmtRange(ch, depth, parent, lines, out)
	}
}

func collectStmtRange(n *parser.Node, depth, parent int, lines source.LineIndex, out *[]rangeStmtInfo) {
	if n == nil {
		return
	}
	if !isStmtKind(n.Kind) {
		// Walk expression containers looking for function bodies.
		for _, part := range n.Parts {
			if part.Node == nil {
				continue
			}
			if part.Node.Kind == parser.NodeBlock {
				collectBlockRangeStmts(part.Node, depth+1, parent, lines, out)
			} else {
				collectStmtRange(part.Node, depth, parent, lines, out)
			}
		}
		return
	}
	idx := len(*out)
	endOff := n.Span.End
	if endOff > n.Span.Start {
		endOff--
	}
	info := rangeStmtInfo{
		node: n, depth: depth, parent: parent,
		startLine: lines.Line(n.Span.Start), endLine: lines.Line(endOff),
	}
	*out = append(*out, info)
	for _, part := range n.Parts {
		if part.Node == nil {
			continue
		}
		if part.Node.Kind == parser.NodeBlock {
			collectBlockRangeStmts(part.Node, depth+1, idx, lines, out)
		} else {
			collectStmtRange(part.Node, depth, idx, lines, out)
		}
	}
}

func spansOverlap(a, b source.Span) bool {
	return a.Start < b.End && b.Start < a.End
}

// ignoredStatementSpans computes ignore-directive byte ranges in tree source
// coordinates: single "ignore" directives before a statement (covering that
// statement's full subtree) and "ignore start"/"ignore end" ranges.
func ignoredStatementSpans(tree *parser.Tree, infos []rangeStmtInfo) []source.Span {
	var spans []source.Span
	if tree == nil {
		return spans
	}
	// Statement nodes whose leading trivia contains a single ignore directive.
	for _, info := range infos {
		firstTok := -1
		for i, tok := range tree.Tokens {
			if tok.Kind.IsTrivia() || tok.Kind == lexer.TokenEOF {
				continue
			}
			if tok.Span.Start == info.node.Span.Start {
				firstTok = i
				break
			}
			if tok.Span.Start > info.node.Span.Start {
				break
			}
		}
		if firstTok < 0 {
			continue
		}
		ignored := false
		for i := firstTok - 1; i >= 0; i-- {
			tok := tree.Tokens[i]
			if tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline {
				continue
			}
			if tok.Kind == lexer.TokenLineComment || tok.Kind == lexer.TokenLongComment {
				if directiveKind(tok.Text) == "ignore" {
					ignored = true
				}
				continue
			}
			break
		}
		if ignored {
			spans = append(spans, info.node.Span)
		}
	}
	// Ignore-start/end comment ranges.
	disabled := false
	rangeStart := 0
	for _, tok := range tree.Tokens {
		if tok.Kind != lexer.TokenLineComment && tok.Kind != lexer.TokenLongComment {
			continue
		}
		switch directiveKind(tok.Text) {
		case "start":
			if !disabled {
				disabled = true
				rangeStart = tok.Span.Start
			}
		case "end":
			if disabled {
				disabled = false
				spans = append(spans, source.Span{Start: rangeStart, End: tok.Span.End})
			}
		}
	}
	if disabled {
		spans = append(spans, source.Span{Start: rangeStart, End: len(tree.Source)})
	}
	return spans
}

func formatRangeSnippet(parseText []byte, opts Options, info rangeStmtInfo, prefixFirst bool) (string, error) {
	n := info.node
	if n == nil || n.Span.End <= n.Span.Start || n.Span.End > len(parseText) {
		return "", nil
	}
	snippet := parseText[n.Span.Start:n.Span.End]
	// Verify the snippet with the normal formatter first; then render the
	// identical token layout with the surrounding statement depth applied only
	// to generated line starts, preserving long-token interior bytes.
	if _, err := formatCode(snippet, opts); err != nil {
		return "", err
	}
	raw, breaks := formatCodeRawSourceAtDepth(snippet, opts, info.depth)
	out := applyLineEndings(string(raw), breaks, snippet, opts)
	if prefixFirst {
		out = indentString(opts.InsertSpaces, opts.TabSize, info.depth) + out
	}
	return out, nil
}

func verifyRangeUnit(original, formatted []byte) error {
	bomLen := 0
	if bytes.HasPrefix(original, utf8BOM) {
		bomLen = len(utf8BOM)
	}
	if !bytes.Equal(original[:bomLen], formatted[:minInt(len(formatted), bomLen)]) || bytes.HasPrefix(formatted, utf8BOM) != bytes.HasPrefix(original, utf8BOM) {
		return &FormatError{Message: "formatting verification failed: BOM changed"}
	}
	origParse := original[bomLen:]
	newBomLen := 0
	if bytes.HasPrefix(formatted, utf8BOM) {
		newBomLen = len(utf8BOM)
	}
	newParse := formatted[newBomLen:]
	origTree := parser.Parse(origParse)
	newTree := parser.Parse(newParse)
	if len(origTree.Diagnostics) == 0 {
		if len(newTree.Diagnostics) > 0 {
			return &FormatError{Message: "formatting verification failed: range output has syntax errors"}
		}
	} else if !equalStrings(diagnosticKeys(origTree), diagnosticKeys(newTree)) {
		return &FormatError{Message: "formatting verification failed: range output changed syntax errors"}
	}
	if !equalStrings(tokenTextsByKind(origTree.Tokens, lexer.TokenNumber), tokenTextsByKind(newTree.Tokens, lexer.TokenNumber)) ||
		!equalStrings(tokenTextsByKind(origTree.Tokens, lexer.TokenLongString), tokenTextsByKind(newTree.Tokens, lexer.TokenLongString)) {
		return &FormatError{Message: "formatting verification failed: range output changed literal bytes"}
	}
	origComments := commentTexts(origTree.Tokens)
	newComments := commentTexts(newTree.Tokens)
	if !equalStrings(origComments, newComments) {
		return &FormatError{Message: "formatting verification failed: range output changed comments"}
	}
	if len(origTree.Diagnostics) == 0 && canonicalTreeSig(origTree) != canonicalTreeSig(newTree) {
		return &FormatError{Message: "formatting verification failed: range output changed canonical AST"}
	}
	if splitLineParts(origParse).finalNL != splitLineParts(newParse).finalNL {
		return &FormatError{Message: "formatting verification failed: range output changed final newline"}
	}
	return nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func formatRangeUnit(unit []byte, opts Options, startByte, endByte int) ([]Edit, error) {
	bomLen := 0
	parseText := unit
	if bytes.HasPrefix(parseText, utf8BOM) {
		bomLen = len(utf8BOM)
		parseText = unit[bomLen:]
	}
	tree := parser.Parse(parseText)
	lines := source.NewLineIndex(parseText)
	rootBlock := (*parser.Node)(nil)
	if tree.Root != nil && len(tree.Root.Children()) > 0 {
		rootBlock = tree.Root.Children()[0]
	}
	var infos []rangeStmtInfo
	if rootBlock != nil {
		collectBlockRangeStmts(rootBlock, 0, -1, lines, &infos)
	}
	ignoredSpans := ignoredStatementSpans(tree, infos)
	candidate := make([]bool, len(infos))
	for i, info := range infos {
		nodeStart := info.node.Span.Start + bomLen
		nodeEnd := info.node.Span.End + bomLen
		if nodeStart < startByte || nodeEnd > endByte {
			continue
		}
		if info.node.Kind == parser.NodeEmptyStmt || nodeHasError(tree, info.node) {
			continue
		}
		ignored := false
		for _, sp := range ignoredSpans {
			if spansOverlap(info.node.Span, sp) {
				ignored = true
				break
			}
		}
		if ignored {
			continue
		}
		candidate[i] = true
	}
	selected := make([]bool, len(infos))
	for i := range infos {
		if !candidate[i] {
			continue
		}
		hasAncestor := false
		for a := infos[i].parent; a >= 0; a = infos[a].parent {
			if candidate[a] {
				hasAncestor = true
				break
			}
		}
		if !hasAncestor {
			selected[i] = true
		}
	}
	unitLines := SplitLines(unit)
	var edits []Edit
	for i, info := range infos {
		if !selected[i] {
			continue
		}
		nodeStart := info.node.Span.Start + bomLen
		nodeEnd := info.node.Span.End + bomLen
		if nodeStart < bomLen || nodeEnd > len(unit) || nodeEnd <= nodeStart {
			continue
		}
		relStartLine := info.startLine
		if relStartLine < 0 || relStartLine >= len(unitLines) {
			continue
		}
		lineStart := unitLines[relStartLine].Start
		if relStartLine == 0 && bomLen > 0 && lineStart < bomLen {
			lineStart = bomLen
		}
		prefixFirst := true
		for j := lineStart; j < nodeStart; j++ {
			if unit[j] != ' ' && unit[j] != '\t' {
				prefixFirst = false
				break
			}
		}
		editStart := nodeStart
		if prefixFirst {
			editStart = lineStart
		}
		formatted, err := formatRangeSnippet(parseText, opts, info, prefixFirst)
		if err != nil {
			return nil, err
		}
		if editStart < startByte {
			// Preserve leading bytes outside the requested range and replace
			// only the suffix from startByte onward.
			prefix := string(unit[editStart:startByte])
			indentEnd := 0
			for indentEnd < len(formatted) && (formatted[indentEnd] == ' ' || formatted[indentEnd] == '\t') {
				indentEnd++
			}
			indent, rest := formatted[:indentEnd], formatted[indentEnd:]
			if len(indent) >= len(prefix) && indent[:len(prefix)] == prefix {
				formatted = indent[len(prefix):] + rest
			} else {
				formatted = rest
			}
			editStart = startByte
		}
		if string(unit[editStart:nodeEnd]) != formatted {
			edits = append(edits, Edit{Span: source.Span{Start: editStart, End: nodeEnd}, NewText: formatted})
		}
	}
	sortEdits(edits)
	newUnit := applySpanEdits(unit, edits)
	if err := verifyRangeUnit(unit, newUnit); err != nil {
		return nil, err
	}
	return edits, nil
}

// FormatRange formats every complete statement whose origin byte
// span lies fully inside [startByte, endByte).
func FormatRange(text []byte, isCart bool, opts Options, startByte, endByte int) (*Result, error) {
	opts = opts.normalized()
	if startByte > endByte {
		startByte, endByte = endByte, startByte
	}
	if startByte < 0 {
		startByte = 0
	}
	if endByte > len(text) {
		endByte = len(text)
	}
	if startByte >= endByte || endByte <= 0 || startByte >= len(text) {
		return &Result{Edits: []Edit{}, NewText: append([]byte(nil), text...)}, nil
	}
	units := formattableUnits(text, isCart)
	var allEdits []Edit
	for _, u := range units {
		if u.End <= startByte || u.Start >= endByte {
			continue
		}
		unit := text[u.Start:u.End]
		localStart := startByte - u.Start
		localEnd := endByte - u.Start
		if localStart < 0 {
			localStart = 0
		}
		if localEnd > len(unit) {
			localEnd = len(unit)
		}
		if localStart >= localEnd {
			continue
		}
		edits, err := formatRangeUnit(unit, opts, localStart, localEnd)
		if err != nil {
			return nil, err
		}
		for _, e := range edits {
			allEdits = append(allEdits, Edit{
				Span:    source.Span{Start: u.Start + e.Span.Start, End: u.Start + e.Span.End},
				NewText: e.NewText,
			})
		}
	}
	sortEdits(allEdits)
	newText := applySpanEdits(text, allEdits)
	return &Result{Edits: allEdits, NewText: newText}, nil
}

// FormatRangeLines formats complete statements fully inside startLine..endLine
// (origin line numbers, inclusive). It is the line-oriented wrapper around
// FormatRange retained for callers that select whole lines.
func FormatRangeLines(text []byte, isCart bool, opts Options, startLine, endLine int) (*Result, error) {
	opts = opts.normalized()
	if startLine > endLine {
		startLine, endLine = endLine, startLine
	}
	if startLine < 0 {
		startLine = 0
	}
	lines := SplitLines(text)
	if endLine < 0 || len(lines) == 0 || startLine >= len(lines) {
		return &Result{Edits: []Edit{}, NewText: append([]byte(nil), text...)}, nil
	}
	if endLine >= len(lines) {
		endLine = len(lines) - 1
	}
	startByte := lines[startLine].Start
	endByte := lines[endLine].End
	return FormatRange(text, isCart, opts, startByte, endByte)
}
