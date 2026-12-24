package format

import (
	"bytes"
	"strings"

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
	startCol  int
	endOffset int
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
		startCol:  lines.Line(n.Span.Start),
		endOffset: n.Span.End,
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

func (p *p9Printer) ignoredRange(n *parser.Node) bool {
	// A statement is ignored if it is preceded by a picolsp ignore directive
	// or lies within an ignore-start/end span in source order.
	disabled := false
	ignoreNext := false
	for _, c := range p.comments {
		if c.Span.Start >= n.Span.Start {
			break
		}
		switch directiveKind(c.Text) {
		case "ignore":
			ignoreNext = true
		case "start":
			disabled = true
		case "end":
			disabled = false
		}
	}
	return disabled || ignoreNext
}

func linePrefixIndent(opts Options, depth int) string {
	return indentString(opts.InsertSpaces, opts.TabSize, depth)
}

func formatRangeSnippetInfo(unit []byte, opts Options, info rangeStmtInfo) (string, bool) {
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
		if ln != "" {
			lines[i] = prefix + ln
		}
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
	p := newP9Printer(tree, opts)
	// Map lines back to unit; if BOM was stripped, line starts are shifted but
	// line numbers match.
	candidate := make([]bool, len(infos))
	for i, info := range infos {
		if info.startLine < startLine || info.endLine > endLine {
			continue
		}
		if nodeHasError(tree, info.node) {
			continue
		}
		if p.ignoredRange(info.node) {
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
		formatted, ok := formatRangeSnippetInfo(parseText, opts, info)
		if !ok {
			continue
		}
		// Replace complete source lines touched by the statement (including
		// existing indentation) with the reindented formatted snippet.
		startLineIdx := info.startLine + (bomLenLineAdjust(unit, info, bomLen))
		endLineIdx := info.endLine + (bomLenLineAdjust(unit, info, bomLen))
		if info.startLine == 0 && bomLen == 0 {
			startLineIdx, endLineIdx = info.startLine, info.endLine
		}
		_ = startLineIdx
		_ = endLineIdx
		relStartLine := info.startLine
		relEndLine := info.endLine
		if bomLen > 0 && relStartLine == 0 {
			// Keep BOM prefix on the first line.
		}
		if relStartLine < 0 || relEndLine >= len(unitLines) || relStartLine > relEndLine {
			continue
		}
		editStart := unitLines[relStartLine].Start
		editEnd := unitLines[relEndLine].ContentEnd
		if relStartLine == 0 && bomLen > 0 {
			editStart += bomLen
		}
		formattedUnit := convertSnippetNewlines(formatted, unit, relStartLine)
		if editStart <= editEnd && string(unit[editStart:editEnd]) != formattedUnit {
			edits = append(edits, Edit{Span: source.Span{Start: editStart, End: editEnd}, NewText: formattedUnit})
		}
	}
	// Offset spans by BOM when necessary.
	if bomLen > 0 {
		for i := range edits {
			edits[i].Span.Start += bomLen
			edits[i].Span.End += bomLen
		}
	}
	sortEdits(edits)
	return edits, nil
}

func bomLenLineAdjust(unit []byte, info rangeStmtInfo, bomLen int) int { return 0 }

func convertSnippetNewlines(formatted string, unit []byte, lineIdx int) string {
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
	for _, u := range units {
		unit := text[u.Start:u.End]
		unitLines := SplitLines(unit)
		unitStartLine := lineIndexContaining(SplitLines(text), u.Start)
		if unitStartLine < 0 {
			continue
		}
		// Determine local line range overlapping requested origin lines.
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
