// Package format implements the PICO-8 Lua formatter, whitespace/indentation
// compatibility helpers, and document layout utilities shared with editor features.
package format

import (
	"bytes"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

// Line is one origin line with exact byte offsets. Content excludes the line
// ending; End includes it. A trailing line ending yields a final empty line.
type Line struct {
	Start      int
	ContentEnd int
	End        int
}

// Content returns the line bytes without the ending.
func (l Line) Content(text []byte) []byte {
	if l.Start < 0 || l.ContentEnd < l.Start || l.ContentEnd > len(text) {
		return nil
	}
	return text[l.Start:l.ContentEnd]
}

// SplitLines splits text into lines preserving exact line-ending bytes,
// including a final empty line when text ends with a line ending (matching LSP
// line numbering).
func SplitLines(text []byte) []Line {
	var lines []Line
	start := 0
	for i := 0; i < len(text); {
		switch text[i] {
		case '\r':
			contentEnd := i
			if i+1 < len(text) && text[i+1] == '\n' {
				i += 2
			} else {
				i++
			}
			lines = append(lines, Line{Start: start, ContentEnd: contentEnd, End: i})
			start = i
		case '\n':
			contentEnd := i
			i++
			lines = append(lines, Line{Start: start, ContentEnd: contentEnd, End: i})
			start = i
		default:
			i++
		}
	}
	if len(lines) == 0 || start < len(text) || start == len(text) && len(text) > 0 {
		lines = append(lines, Line{Start: start, ContentEnd: len(text), End: len(text)})
	}
	return lines
}

// CodeLine is one line of the root code stream mapped to an origin line.
type CodeLine struct {
	Index      int
	OriginLine int
	Start      int
	ContentEnd int
	End        int
}

// DirectiveLine describes one recognized #include directive in origin
// coordinates.
type DirectiveLine struct {
	LineIndex      int
	KeywordStart   int
	KeywordEnd     int
	FilenameStart  int
	FilenameEnd    int
	LineStart      int
	LineContentEnd int
	// CodeStart and CodeEnd are offsets in the root code stream (used when
	// sanitizing directives before parsing); origin offsets above are used for
	// origin-level semantic token and formatter spans.
	CodeStart int
	CodeEnd   int
}

// CodeView is the root code view of a formatted/classified document.
type CodeView struct {
	Text                []byte // original root code bytes
	ParseText           []byte // root code for lexing/parsing (BOM bytes blanked)
	Lines               []CodeLine
	LineByOrigin        map[int]int // origin line index -> code line index
	Directives          []DirectiveLine
	DirectiveLineSet    map[int]bool // origin line index
	MarkerLines         map[int]bool // origin line index
	MultiLineTokenLines map[int]bool // origin line index
}

// Layout is the origin document layout for a .p8 cart or .lua file.
type Layout struct {
	Text   []byte
	IsCart bool
	Cart   *cart.Cart
	Lines  []Line
	BOM    []byte
	Code   *CodeView
}

// NewLayout builds origin/code line mapping, directive spans, marker lines and
// multi-line token line sets for a document.
func NewLayout(text []byte, isCart bool) *Layout {
	l := &Layout{Text: text, IsCart: isCart, Lines: SplitLines(text)}
	if len(text) >= 3 && bytes.Equal(text[:3], []byte{0xEF, 0xBB, 0xBF}) {
		l.BOM = append([]byte(nil), text[:3]...)
	}
	if isCart {
		l.Cart = cart.Parse(text)
		code := l.Cart.RootCode()
		view := &CodeView{
			Text: code, ParseText: append([]byte(nil), code...),
			LineByOrigin: map[int]int{}, DirectiveLineSet: map[int]bool{},
			MarkerLines: map[int]bool{}, MultiLineTokenLines: map[int]bool{},
		}
		codeLines := SplitLines(code)
		// Drop the synthetic final empty line when the root code ends in a line
		// ending so code line indices map to actual code lines.
		if len(codeLines) > 0 && codeLines[len(codeLines)-1].Start == len(code) &&
			codeLines[len(codeLines)-1].End == len(code) && len(code) > 0 && len(codeLines) > 1 {
			codeLines = codeLines[:len(codeLines)-1]
		}
		for i, cl := range codeLines {
			originOff, ok := codeOffsetToCartOrigin(l.Cart, cl.Start)
			if !ok {
				continue
			}
			originLine := lineIndexContaining(l.Lines, originOff)
			if originLine < 0 {
				continue
			}
			view.Lines = append(view.Lines, CodeLine{
				Index: i, OriginLine: originLine,
				Start: cl.Start, ContentEnd: cl.ContentEnd, End: cl.End,
			})
			view.LineByOrigin[originLine] = len(view.Lines) - 1
		}
		l.Code = view
	} else {
		parseText := append([]byte(nil), text...)
		for i := 0; i < len(l.BOM) && i < len(parseText); i++ {
			parseText[i] = ' '
		}
		view := &CodeView{
			Text: text, ParseText: parseText,
			LineByOrigin: map[int]int{}, DirectiveLineSet: map[int]bool{},
			MarkerLines: map[int]bool{}, MultiLineTokenLines: map[int]bool{},
		}
		for i, ln := range l.Lines {
			view.Lines = append(view.Lines, CodeLine{
				Index: i, OriginLine: i,
				Start: ln.Start, ContentEnd: ln.ContentEnd, End: ln.End,
			})
			view.LineByOrigin[i] = i
		}
		l.Code = view
	}
	if l.Code != nil {
		l.discoverDirectives()
		l.discoverMarkers()
	}
	return l
}

func codeOffsetToCartOrigin(c *cart.Cart, off int) (int, bool) {
	if c == nil {
		return 0, false
	}
	base := 0
	var last *cart.CodeRegion
	for i := range c.CodeRegions {
		r := &c.CodeRegions[i]
		n := r.PayloadSpan.Len()
		if n == 0 {
			continue
		}
		if off >= base && off < base+n {
			return r.PayloadSpan.Start + (off - base), true
		}
		base += n
		last = r
	}
	if last != nil && off == base {
		return last.PayloadSpan.End, true
	}
	return 0, false
}

func lineIndexContaining(lines []Line, off int) int {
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
	// Empty final line / boundary.
	if i < len(lines) && lines[i].Start == off {
		return i
	}
	return -1
}

func (l *Layout) discoverDirectives() {
	cv := l.Code
	if cv == nil || len(cv.Lines) == 0 {
		return
	}
	normData, origins := assembly.NormalizeRootCode(cv.Text)
	if bytes.HasPrefix(normData, []byte{0xEF, 0xBB, 0xBF}) {
		// Ignore a BOM at the start of the root code stream; a cart header BOM
		// is outside root code and must not blank the first code bytes.
		normData[0], normData[1], normData[2] = ' ', ' ', ' '
	}
	originAt := func(rawOff int) (int, bool) {
		return l.OriginForCodeOffset(rawOff)
	}
	for _, site := range assembly.NestedDirectiveSites(normData) {
		lead := 0
		for site.LineStart+lead < site.ContentEnd &&
			(normData[site.LineStart+lead] == ' ' || normData[site.LineStart+lead] == '\t') {
			lead++
		}
		kwNorm := site.LineStart + lead
		if kwNorm < 0 || kwNorm >= len(origins) || origins[kwNorm] < 0 {
			continue
		}
		originKw, ok := originAt(origins[kwNorm])
		if !ok {
			continue
		}
		if site.FilenameStart < 0 || site.FilenameEnd <= site.FilenameStart || site.FilenameEnd > len(origins) {
			continue
		}
		rawFS, rawFE := origins[site.FilenameStart], origins[site.FilenameEnd-1]
		if rawFS < 0 || rawFE < 0 {
			continue
		}
		originFS, ok := originAt(rawFS)
		if !ok {
			continue
		}
		originFEBase, ok := originAt(rawFE)
		if !ok || originFEBase+1 < originFS {
			continue
		}
		lineStartRaw := origins[site.LineStart]
		if lineStartRaw < 0 {
			lineStartRaw = origins[kwNorm]
		}
		originLineOff, ok := originAt(lineStartRaw)
		if !ok {
			continue
		}
		originLine := lineIndexContaining(l.Lines, originLineOff)
		if originLine < 0 {
			continue
		}
		cl, ok := cv.CodeLineByOrigin(originLine)
		if !ok {
			continue
		}
		ol := l.Lines[originLine]
		cv.Directives = append(cv.Directives, DirectiveLine{
			LineIndex:      originLine,
			KeywordStart:   originKw,
			KeywordEnd:     originKw + len("#include"),
			FilenameStart:  originFS,
			FilenameEnd:    originFEBase + 1,
			LineStart:      ol.Start,
			LineContentEnd: ol.ContentEnd,
			CodeStart:      cl.Start,
			CodeEnd:        cl.ContentEnd,
		})
		cv.DirectiveLineSet[originLine] = true
	}
}

func (l *Layout) discoverMarkers() {
	cv := l.Code
	if cv == nil || !l.IsCart || l.Cart == nil {
		return
	}
	// Only markers recognized by the cart tab loader introduce tabs and reset
	// indentation; ordinary "-->8" comment lines remain formatter input.
	for _, tab := range l.Cart.Tabs {
		if tab.Ordinal <= 0 {
			continue
		}
		ln := lineIndexContaining(l.Lines, tab.AnchorSpan.Start)
		if ln >= 0 && ln < len(l.Lines) {
			cv.MarkerLines[ln] = true
		}
	}
}

// MarkMultiLineTokenLines records every origin line touched by a token that
// spans multiple lines (long strings/comments). Callers that need byte-level
// safety for quick fixes call this before inspecting line editability.
func (l *Layout) MarkMultiLineTokenLines() {
	if l == nil || l.Code == nil || len(l.Code.Lines) == 0 {
		return
	}
	cv := l.Code
	parseText := append([]byte(nil), cv.ParseText...)
	for _, dl := range cv.Directives {
		start, end := dl.CodeStart, dl.CodeEnd
		if start < 0 || end > len(parseText) || start > end {
			continue
		}
		for i := start; i < end; i++ {
			parseText[i] = ' '
		}
	}
	l.markMultiLineTokens(lexer.Lex(parseText).Tokens, parseText)
}

func (l *Layout) markMultiLineTokens(tokens []lexer.Token, source []byte) {
	if l == nil || l.Code == nil || len(l.Code.Lines) == 0 {
		return
	}
	cv := l.Code
	lineOfCodeOffset := func(off int) int {
		i := sort.Search(len(cv.Lines), func(i int) bool { return cv.Lines[i].Start > off }) - 1
		if i < 0 {
			i = 0
		}
		if i >= len(cv.Lines) {
			return -1
		}
		return i
	}
	for _, tok := range tokens {
		if tok.Kind == lexer.TokenEOF || tok.Kind == lexer.TokenWhitespace || tok.Kind == lexer.TokenNewline {
			continue
		}
		if tok.Span.End <= tok.Span.Start || tok.Span.End > len(source) {
			continue
		}
		if !bytes.ContainsAny(source[tok.Span.Start:tok.Span.End], "\r\n") {
			continue
		}
		startLine := lineOfCodeOffset(tok.Span.Start)
		endLine := lineOfCodeOffset(tok.Span.End - 1)
		if startLine < 0 || endLine < 0 {
			continue
		}
		for i := startLine; i <= endLine && i < len(cv.Lines); i++ {
			cv.MultiLineTokenLines[cv.Lines[i].OriginLine] = true
		}
	}
}

// OriginForCodeOffset maps a root-code byte offset to origin bytes.
func (l *Layout) OriginForCodeOffset(off int) (int, bool) {
	if l == nil || l.Code == nil || len(l.Code.Lines) == 0 || off < 0 {
		return 0, false
	}
	cv := l.Code
	i := sort.Search(len(cv.Lines), func(i int) bool { return cv.Lines[i].Start > off }) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(cv.Lines) {
		return 0, false
	}
	cl := cv.Lines[i]
	if off < cl.Start || off > cl.End {
		return 0, false
	}
	ol := l.Lines[cl.OriginLine]
	delta := off - cl.Start
	if delta > ol.ContentEnd-ol.Start {
		delta = ol.ContentEnd - ol.Start
	}
	if delta < 0 {
		delta = 0
	}
	return ol.Start + delta, true
}

// OriginForCodeSpan maps a flat/code span to an origin span (best effort for
// tokens crossing lines or tab boundaries).
func (l *Layout) OriginForCodeSpan(span source.Span) (source.Span, bool) {
	if span.End <= span.Start {
		off, ok := l.OriginForCodeOffset(span.Start)
		if !ok {
			return source.Span{}, false
		}
		return source.Span{Start: off, End: off}, true
	}
	start, ok1 := l.OriginForCodeOffset(span.Start)
	endBase, ok2 := l.OriginForCodeOffset(span.End - 1)
	if !ok1 || !ok2 {
		return source.Span{}, false
	}
	end := endBase + 1
	if end < start {
		end = start
	}
	return source.Span{Start: start, End: end}, true
}

// CodeLineByOrigin returns the code line for an origin line.
func (c *CodeView) CodeLineByOrigin(originLine int) (CodeLine, bool) {
	if c == nil {
		return CodeLine{}, false
	}
	idx, ok := c.LineByOrigin[originLine]
	if !ok || idx < 0 || idx >= len(c.Lines) {
		return CodeLine{}, false
	}
	return c.Lines[idx], true
}

// NormalizedLineText returns the line content with CR/LF stripped (already
// content-only) for directive scanning.
func NormalizeDirectiveText(s string) string {
	s = strings.TrimRight(s, "\r\n")
	return s
}
