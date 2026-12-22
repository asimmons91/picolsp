package analysis

import (
	"bytes"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
)

// FoldingRange is a line-based folding range (0-based origin lines).
type FoldingRange struct {
	StartLine int
	EndLine   int
	Kind      string // "region" or "comment"
}

func foldingLineForOffset(lines []format.Line, off int) int {
	if len(lines) == 0 {
		return -1
	}
	i := sort.Search(len(lines), func(i int) bool { return lines[i].End > off })
	if i >= len(lines) {
		i = len(lines) - 1
	}
	if off >= lines[i].Start && off <= lines[i].ContentEnd {
		return i
	}
	if i > 0 && off >= lines[i-1].Start && off <= lines[i-1].ContentEnd {
		return i - 1
	}
	return -1
}

func lastDocumentLine(lines []format.Line, text []byte) int {
	if len(lines) == 0 {
		return -1
	}
	last := len(lines) - 1
	if last > 0 && lines[last].Start == len(text) && lines[last].End == len(text) && lines[last].Start == lines[last].ContentEnd {
		last--
	}
	return last
}

func directPartTokens(n *parser.Node) []int {
	if n == nil {
		return nil
	}
	var out []int
	for _, part := range n.Parts {
		if part.Node == nil && part.Token >= 0 {
			out = append(out, part.Token)
		}
	}
	return out
}

func (u *Unit) foldBlocks(uri string, lines []format.Line, ranges *[]FoldingRange) {
	if u == nil || u.Tree == nil || u.Tree.Root == nil {
		return
	}
	tokens := u.Tree.Tokens
	lineOfToken := func(idx int) (int, bool) {
		if idx < 0 || idx >= len(tokens) {
			return 0, false
		}
		oURI, oSpan, ok := u.exactFlatOrigin(tokens[idx].Span)
		if !ok || oURI != uri || oSpan.Start == oSpan.End {
			return 0, false
		}
		ln := foldingLineForOffset(lines, oSpan.Start)
		if ln < 0 {
			return 0, false
		}
		return ln, true
	}
	addBlock := func(openLine, closeLine int) {
		end := closeLine - 1
		if end <= openLine {
			return
		}
		*ranges = append(*ranges, FoldingRange{StartLine: openLine, EndLine: end, Kind: "region"})
	}
	u.Tree.Walk(func(n *parser.Node) bool {
		if n == nil {
			return true
		}
		dt := directPartTokens(n)
		findText := func(texts ...string) int {
			for _, idx := range dt {
				if idx >= 0 && idx < len(tokens) {
					for _, want := range texts {
						if tokens[idx].Text == want {
							return idx
						}
					}
				}
			}
			return -1
		}
		findLastText := func(texts ...string) int {
			for i := len(dt) - 1; i >= 0; i-- {
				idx := dt[i]
				if idx >= 0 && idx < len(tokens) {
					for _, want := range texts {
						if tokens[idx].Text == want {
							return idx
						}
					}
				}
			}
			return -1
		}
		switch n.Kind {
		case parser.NodeFunctionStmt, parser.NodeLocalFunctionStmt, parser.NodeFunctionExpr:
			o := findText("function")
			c := findLastText("end")
			if o >= 0 && c >= 0 {
				if ol, ok1 := lineOfToken(o); ok1 {
					if cl, ok2 := lineOfToken(c); ok2 {
						addBlock(ol, cl)
					}
				}
			}
		case parser.NodeIfStmt, parser.NodeWhileStmt, parser.NodeNumericForStmt, parser.NodeGenericForStmt, parser.NodeDoStmt:
			openKw := "if"
			switch n.Kind {
			case parser.NodeWhileStmt:
				openKw = "while"
			case parser.NodeNumericForStmt, parser.NodeGenericForStmt:
				openKw = "for"
			case parser.NodeDoStmt:
				openKw = "do"
			}
			o := findText(openKw)
			c := findLastText("end")
			if o >= 0 && c >= 0 {
				if ol, ok1 := lineOfToken(o); ok1 {
					if cl, ok2 := lineOfToken(c); ok2 {
						addBlock(ol, cl)
					}
				}
			}
		case parser.NodeRepeatStmt:
			o := findText("repeat")
			c := findLastText("until")
			if o >= 0 && c >= 0 {
				if ol, ok1 := lineOfToken(o); ok1 {
					if cl, ok2 := lineOfToken(c); ok2 {
						addBlock(ol, cl)
					}
				}
			}
		case parser.NodeTableExpr:
			o := findText("{")
			c := findLastText("}")
			if o >= 0 && c >= 0 {
				if ol, ok1 := lineOfToken(o); ok1 {
					if cl, ok2 := lineOfToken(c); ok2 {
						addBlock(ol, cl)
					}
				}
			}
		}
		return true
	})
}

func (u *Unit) foldLongTokens(uri string, lines []format.Line, ranges *[]FoldingRange) {
	if u == nil || u.Tree == nil {
		return
	}
	for _, tok := range u.Tree.Tokens {
		if tok.Kind != lexer.TokenLongString && tok.Kind != lexer.TokenLongComment {
			continue
		}
		if tok.Span.End <= tok.Span.Start {
			continue
		}
		oURI, oSpan, ok := u.exactFlatOrigin(tok.Span)
		if !ok || oURI != uri {
			continue
		}
		startLine := foldingLineForOffset(lines, oSpan.Start)
		endLine := foldingLineForOffset(lines, oSpan.End-1)
		if startLine < 0 || endLine < 0 || endLine <= startLine {
			continue
		}
		*ranges = append(*ranges, FoldingRange{StartLine: startLine, EndLine: endLine, Kind: "comment"})
	}
}

func (u *Unit) foldCart(layout *format.Layout, lines []format.Line, ranges *[]FoldingRange) {
	if layout == nil || layout.Cart == nil {
		return
	}
	raw := layout.Text
	last := lastDocumentLine(lines, raw)
	c := layout.Cart
	// Cart sections.
	for i, sec := range c.Sections {
		delimLine := foldingLineForOffset(lines, sec.DelimiterSpan.Start)
		if delimLine < 0 {
			continue
		}
		endLine := last
		if i+1 < len(c.Sections) {
			nextLine := foldingLineForOffset(lines, c.Sections[i+1].DelimiterSpan.Start)
			if nextLine >= 0 {
				endLine = nextLine - 1
			}
		}
		if endLine > delimLine {
			*ranges = append(*ranges, FoldingRange{StartLine: delimLine, EndLine: endLine, Kind: "region"})
		}
	}
	// Tabs. A tab ends at the next marker, EOF, or the end of the code region
	// containing its first line (sections never join a tab fold).
	for _, tab := range c.Tabs {
		if tab.CodeSpan.End <= tab.CodeSpan.Start {
			continue
		}
		// Find the code region containing the tab start in concatenated root code.
		base := 0
		regionEnd := -1
		for _, r := range c.CodeRegions {
			n := r.PayloadSpan.Len()
			if n == 0 {
				continue
			}
			if tab.CodeSpan.Start >= base && tab.CodeSpan.Start < base+n {
				regionEnd = base + n
				break
			}
			base += n
		}
		if regionEnd < 0 {
			continue
		}
		endCode := tab.CodeSpan.End
		if endCode > regionEnd {
			endCode = regionEnd
		}
		if endCode <= tab.CodeSpan.Start {
			continue
		}
		startOff, ok1 := layout.OriginForCodeOffset(tab.CodeSpan.Start)
		endOff, ok2 := layout.OriginForCodeOffset(endCode - 1)
		if !ok1 || !ok2 {
			continue
		}
		startLine := foldingLineForOffset(lines, startOff)
		endLine := foldingLineForOffset(lines, endOff)
		if startLine >= 0 && endLine > startLine {
			*ranges = append(*ranges, FoldingRange{StartLine: startLine, EndLine: endLine, Kind: "region"})
		}
	}
}

type commentMarkerLine struct {
	line int
	kind string // region, endregion
}

func parseRegionMarker(text string) string {
	rest := ""
	switch {
	case strings.HasPrefix(text, "--"):
		rest = text[2:]
	case strings.HasPrefix(text, "//"):
		rest = text[2:]
	default:
		return ""
	}
	rest = strings.TrimLeft(rest, " \t")
	lower := strings.ToLower(rest)
	matches := func(prefix string) bool {
		if !strings.HasPrefix(lower, prefix) {
			return false
		}
		if len(lower) == len(prefix) {
			return true
		}
		c := lower[len(prefix)]
		return c == ' ' || c == '\t' || c == ':'
	}
	if matches("#endregion") {
		return "endregion"
	}
	if matches("#region") {
		return "region"
	}
	return ""
}

func (u *Unit) foldRegionMarkers(uri string, layout *format.Layout, lines []format.Line, ranges *[]FoldingRange) {
	if u == nil || u.Tree == nil || layout == nil {
		return
	}
	var markers []commentMarkerLine
	for _, tok := range u.Tree.Tokens {
		if tok.Kind != lexer.TokenLineComment {
			continue
		}
		oURI, oSpan, ok := u.exactFlatOrigin(tok.Span)
		if !ok || oURI != uri {
			continue
		}
		line := foldingLineForOffset(lines, oSpan.Start)
		if line < 0 || line >= len(lines) {
			continue
		}
		ol := lines[line]
		// Standalone comment-only line: only whitespace before the token.
		if oSpan.Start < ol.Start || oSpan.Start > ol.ContentEnd {
			continue
		}
		before := layout.Text[ol.Start:oSpan.Start]
		if line == 0 && len(layout.BOM) > 0 && bytes.HasPrefix(before, layout.BOM) {
			before = before[len(layout.BOM):]
		}
		if strings.TrimSpace(string(before)) != "" {
			continue
		}
		kind := parseRegionMarker(tok.Text)
		if kind != "" {
			markers = append(markers, commentMarkerLine{line: line, kind: kind})
		}
	}
	if len(markers) == 0 {
		return
	}
	sort.SliceStable(markers, func(i, j int) bool { return markers[i].line < markers[j].line })
	// Determine buckets: each code region + tab independently for carts (so
	// markers never pair across tabs or section boundaries); one bucket for a
	// standalone/included .lua document.
	type bucket struct {
		start int
		end   int
	}
	var buckets []bucket
	markerBucket := map[int]int{}
	if layout.IsCart && layout.Cart != nil && layout.Code != nil {
		c := layout.Cart
		lineKey := func(line int) (int, int, bool) {
			if line < 0 || line >= len(lines) {
				return 0, 0, false
			}
			clIdx, ok := layout.Code.LineByOrigin[line]
			if !ok || clIdx < 0 || clIdx >= len(layout.Code.Lines) {
				return 0, 0, false
			}
			cl := layout.Code.Lines[clIdx]
			originOff, ok := layout.OriginForCodeOffset(cl.Start)
			if !ok {
				return 0, 0, false
			}
			region := -1
			for ri, r := range c.CodeRegions {
				if originOff >= r.PayloadSpan.Start && originOff < r.PayloadSpan.End {
					region = ri
					break
				}
			}
			if region < 0 {
				return 0, 0, false
			}
			tabOrd := -1
			for _, tab := range c.Tabs {
				if cl.Start >= tab.CodeSpan.Start && cl.Start < tab.CodeSpan.End {
					tabOrd = tab.Ordinal
					break
				}
			}
			if tabOrd < 0 {
				return 0, 0, false
			}
			return region, tabOrd, true
		}
		lastRegion, lastTab := -1, -1
		hasCurrent := false
		for line := 0; line < len(lines); line++ {
			if _, ok := layout.Code.LineByOrigin[line]; !ok {
				continue
			}
			region, tabOrd, ok := lineKey(line)
			if !ok {
				continue
			}
			if !hasCurrent || region != lastRegion || tabOrd != lastTab {
				buckets = append(buckets, bucket{start: line, end: line})
				lastRegion, lastTab = region, tabOrd
				hasCurrent = true
			} else {
				buckets[len(buckets)-1].end = line
			}
			markerBucket[line] = len(buckets) - 1
		}
	} else {
		buckets = []bucket{{start: 0, end: lastDocumentLine(lines, layout.Text)}}
		for line := 0; line < len(lines); line++ {
			markerBucket[line] = 0
		}
	}
	lineBucket := func(line int) int {
		if idx, ok := markerBucket[line]; ok {
			return idx
		}
		return -1
	}
	stacks := make([][]int, len(buckets))
	for _, m := range markers {
		bi := lineBucket(m.line)
		if bi < 0 {
			continue
		}
		if m.kind == "region" {
			stacks[bi] = append(stacks[bi], m.line)
			continue
		}
		if len(stacks[bi]) == 0 {
			continue
		}
		startLine := stacks[bi][len(stacks[bi])-1]
		stacks[bi] = stacks[bi][:len(stacks[bi])-1]
		endLine := m.line - 1
		if endLine > startLine {
			*ranges = append(*ranges, FoldingRange{StartLine: startLine, EndLine: endLine, Kind: "region"})
		}
	}
	for bi, stack := range stacks {
		for _, startLine := range stack {
			endLine := buckets[bi].end
			if endLine > startLine {
				*ranges = append(*ranges, FoldingRange{StartLine: startLine, EndLine: endLine, Kind: "region"})
			}
		}
	}
}

// FoldingRangesFor returns sorted line-based folding ranges for uri.
func (u *Unit) FoldingRangesFor(uri string) []FoldingRange {
	if u == nil || u.Assembled == nil || u.Assembled.Map == nil {
		return nil
	}
	raw, ok := u.OriginSources[uri]
	if !ok {
		return nil
	}
	isCart := strings.HasSuffix(strings.ToLower(uri), ".p8") || (u.Cart != nil && u.RootURI == uri)
	if !isCart && u.Tree == nil {
		return nil
	}
	layout := format.NewLayout(raw, isCart)
	lines := layout.Lines
	var ranges []FoldingRange
	u.foldBlocks(uri, lines, &ranges)
	u.foldLongTokens(uri, lines, &ranges)
	if isCart {
		u.foldCart(layout, lines, &ranges)
	}
	u.foldRegionMarkers(uri, layout, lines, &ranges)
	sort.SliceStable(ranges, func(i, j int) bool {
		if ranges[i].StartLine != ranges[j].StartLine {
			return ranges[i].StartLine < ranges[j].StartLine
		}
		if ranges[i].EndLine != ranges[j].EndLine {
			return ranges[i].EndLine < ranges[j].EndLine
		}
		return ranges[i].Kind < ranges[j].Kind
	})
	out := ranges[:0]
	for _, r := range ranges {
		if len(out) > 0 && out[len(out)-1] == r {
			continue
		}
		out = append(out, r)
	}
	return out
}
