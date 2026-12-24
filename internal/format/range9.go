package format

import (
	"bytes"
	"strings"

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

func linePrefixIndent(opts Options, depth int) string {
	return indentString(opts.InsertSpaces, opts.TabSize, depth)
}

func formatRangeSnippetInfo(unit []byte, opts Options, info rangeStmtInfo, prefixFirst bool) (string, bool) {
	n := info.node
	if n == nil || n.Span.End <= n.Span.Start {
		return "", false
	}
	snippet := unit[n.Span.Start:n.Span.End]
	formatted, err := formatP9Code(snippet, opts)
	if err != nil {
		return "", false
	}
	text := strings.ReplaceAll(string(formatted), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	prefix := linePrefixIndent(opts, info.depth)
	for i, ln := range lines {
		if ln == "" {
			continue
		}
		if i == 0 && !prefixFirst {
			continue
		}
		lines[i] = prefix + ln
	}
	return strings.Join(lines, "\n"), true
}

func formatRangeUnit(unit []byte, opts Options, startLine, endLine int) ([]Edit, error) {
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
		if info.startLine < startLine || info.endLine > endLine {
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
		for i := lineStart; i < nodeStart; i++ {
			if unit[i] != ' ' && unit[i] != '\t' {
				prefixFirst = false
				break
			}
		}
		editStart := nodeStart
		if prefixFirst {
			editStart = lineStart
		}
		formatted, ok := formatRangeSnippetInfo(parseText, opts, info, prefixFirst)
		if !ok {
			continue
		}
		formattedUnit := convertSnippetNewlines(formatted, unit)
		if string(unit[editStart:nodeEnd]) != formattedUnit {
			edits = append(edits, Edit{Span: source.Span{Start: editStart, End: nodeEnd}, NewText: formattedUnit})
		}
	}
	sortEdits(edits)
	return edits, nil
}

func convertSnippetNewlines(formatted string, unit []byte) string {
	eol := detectEOL(unit)
	if eol == "\n" {
		return formatted
	}
	return strings.ReplaceAll(formatted, "\n", eol)
}

// FormatRangePhase9 formats complete statements fully inside startLine..endLine
// (origin line numbers, inclusive).
func FormatRangePhase9(text []byte, isCart bool, opts Options, startLine, endLine int) (*Result, error) {
	opts = opts.normalized()
	if startLine > endLine {
		startLine, endLine = endLine, startLine
	}
	if startLine < 0 {
		startLine = 0
	}
	if endLine < 0 {
		return &Result{Edits: []Edit{}, NewText: append([]byte(nil), text...)}, nil
	}
	units := p9DocUnits(text, isCart)
	var allEdits []Edit
	docLines := SplitLines(text)
	for _, u := range units {
		unit := text[u.Start:u.End]
		unitLines := SplitLines(unit)
		unitStartLine := lineIndexContaining(docLines, u.Start)
		if unitStartLine < 0 {
			continue
		}
		localStart := startLine - unitStartLine
		localEnd := endLine - unitStartLine
		if localEnd < 0 || localStart >= len(unitLines) {
			continue
		}
		if localStart < 0 {
			localStart = 0
		}
		if localEnd >= len(unitLines) {
			localEnd = len(unitLines) - 1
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
