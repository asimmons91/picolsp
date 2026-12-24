package format

import (
	"bytes"
	"strings"

	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

type lineParts struct {
	lines   []string
	endings []string
	finalNL bool
}

func splitLineParts(src []byte) lineParts {
	var res lineParts
	start := 0
	for i := 0; i < len(src); {
		if src[i] == '\r' || src[i] == '\n' {
			end := i
			var ending string
			if src[i] == '\r' && i+1 < len(src) && src[i+1] == '\n' {
				ending = "\r\n"
				i += 2
			} else {
				ending = string(src[i])
				i++
			}
			res.lines = append(res.lines, string(src[start:end]))
			res.endings = append(res.endings, ending)
			start = i
			continue
		}
		i++
	}
	if start < len(src) {
		res.lines = append(res.lines, string(src[start:]))
		res.endings = append(res.endings, "")
	} else if len(src) > 0 && len(res.endings) > 0 {
		res.finalNL = true
	}
	if len(res.endings) > 0 && res.endings[len(res.endings)-1] != "" {
		res.finalNL = true
	}
	return res
}

func dominantEOL(p lineParts) string {
	counts := map[string]int{}
	var order []string
	for _, e := range p.endings {
		if e == "" {
			continue
		}
		if counts[e] == 0 {
			order = append(order, e)
		}
		counts[e]++
	}
	best := ""
	bestCount := 0
	for _, e := range order {
		if counts[e] > bestCount {
			best, bestCount = e, counts[e]
		}
	}
	if best == "" {
		return "\n"
	}
	return best
}

func chosenEOL(opts Options, orig lineParts) string {
	if opts.LineEndings == LineEndingsUnix {
		return "\n"
	}
	if opts.LineEndings == LineEndingsWindows {
		return "\r\n"
	}
	if len(orig.endings) > 0 && orig.endings[len(orig.endings)-1] != "" {
		return orig.endings[len(orig.endings)-1]
	}
	return dominantEOL(orig)
}

// applyLineEndings applies the configured line-ending policy only at generated
// layout breaks. Raw newlines inside long strings, long comments, and other
// token bytes are never rewritten.
func applyLineEndings(rendered string, breaks []renderBreak, original []byte, opts Options) string {
	orig := splitLineParts(original)
	fallback := dominantEOL(orig)
	unixOrWindows := opts.LineEndings == LineEndingsUnix || opts.LineEndings == LineEndingsWindows
	forcedEOL := ""
	if opts.LineEndings == LineEndingsUnix {
		forcedEOL = "\n"
	} else if opts.LineEndings == LineEndingsWindows {
		forcedEOL = "\r\n"
	}

	// Drop trailing generated breaks; final-newline state is restored from the
	// original source exactly once below.
	end := len(rendered)
	keptBreaks := breaks
	for len(keptBreaks) > 0 && keptBreaks[len(keptBreaks)-1].offset == end-1 {
		end--
		keptBreaks = keptBreaks[:len(keptBreaks)-1]
	}
	body := rendered[:end]

	segments := make([]string, 0, len(keptBreaks)+1)
	anchors := make([]int, 0, len(keptBreaks))
	start := 0
	for _, br := range keptBreaks {
		if br.offset < start || br.offset > len(body) {
			continue
		}
		segments = append(segments, body[start:br.offset])
		anchors = append(anchors, br.anchor)
		start = br.offset + 1
	}
	segments = append(segments, body[start:])

	var b strings.Builder
	lastEOL := ""
	for i, seg := range segments {
		b.WriteString(seg)
		if i >= len(segments)-1 {
			continue
		}
		eol := fallback
		if unixOrWindows {
			eol = forcedEOL
		} else {
			anchor := anchors[i]
			if anchor >= 0 && anchor < len(orig.endings) && orig.endings[anchor] != "" {
				eol = orig.endings[anchor]
			} else if lastEOL != "" {
				eol = lastEOL
			}
		}
		b.WriteString(eol)
		lastEOL = eol
	}
	if orig.finalNL && !(len(segments) > 0 && endsWithLineEnding(segments[len(segments)-1])) {
		eol := chosenEOL(opts, orig)
		if unixOrWindows {
			eol = forcedEOL
		}
		b.WriteString(eol)
	}
	return b.String()
}

func endsWithLineEnding(s string) bool {
	if s == "" {
		return false
	}
	last := s[len(s)-1]
	return last == '\n' || last == '\r'
}

func formatCode(src []byte, opts Options) ([]byte, error) {
	norm := opts.normalized()
	bom := []byte(nil)
	content := src
	if bytes.HasPrefix(content, utf8BOM) {
		bom = append([]byte(nil), utf8BOM...)
		content = content[len(utf8BOM):]
	}
	out, err := formatCodeRaw(content, norm)
	if err != nil {
		return nil, err
	}
	if len(bom) > 0 {
		out = append(bom, out...)
	}
	return out, nil
}

func formatWhitespaceOnly(content []byte, opts Options) []byte {
	if len(content) == 0 {
		return []byte{}
	}
	orig := splitLineParts(content)
	if !orig.finalNL {
		return []byte{}
	}
	return []byte(chosenEOL(opts, orig))
}

func formatCodeRawSourceAtDepth(content []byte, opts Options, baseIndent int) ([]byte, []renderBreak) {
	tree := parser.Parse(content)
	p := newPrinter(tree, opts)
	root := p.printNode(tree.Root, exprCtx{})
	tail := p.emitCommentsBefore(len(content))
	if !isEmptyDoc(tail) {
		if !p.atLine {
			root = dconcat(root, p.newline())
		}
		root = dconcat(root, tail)
	}
	r := renderer{width: opts.ColumnWidth, tabSize: opts.TabSize, insertSpaces: opts.InsertSpaces, eol: "\n", baseIndent: baseIndent}
	rendered := r.render(root)
	return []byte(rendered), r.breaks
}

func formatCodeRawSource(content []byte, opts Options) ([]byte, []renderBreak) {
	return formatCodeRawSourceAtDepth(content, opts, 0)
}

func formatCodeRaw(content []byte, opts Options) ([]byte, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return formatWhitespaceOnly(content, opts), nil
	}
	formatSource := content
	if opts.SortRequires {
		formatSource = sortRequiresSource(content)
	}
	raw, breaks := formatCodeRawSource(formatSource, opts)
	rendered := applyLineEndings(string(raw), breaks, formatSource, opts)
	// Verification: reparse output (without BOM), compare canonical tokens and
	// comments, preserve original error structure, and require idempotence.
	if err := verifyFormattedOutput(formatSource, []byte(rendered), opts); err != nil {
		return nil, err
	}
	if opts.SortRequires {
		if err := verifyRequireSort(content, formatSource); err != nil {
			return nil, err
		}
	}
	return []byte(rendered), nil
}

func commentTexts(tokens []lexer.Token) []string {
	var out []string
	for _, tok := range tokens {
		if tok.Kind == lexer.TokenLineComment || tok.Kind == lexer.TokenLongComment {
			out = append(out, tok.Text)
		}
	}
	return out
}

func formatCodeRawNoVerify(content []byte, opts Options) ([]byte, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return formatWhitespaceOnly(content, opts), nil
	}
	raw, breaks := formatCodeRawSource(content, opts)
	return []byte(applyLineEndings(string(raw), breaks, content, opts)), nil
}

func formattableUnits(text []byte, isCart bool) []source.Span {
	if len(text) == 0 {
		return nil
	}
	var layout *Layout
	if isCart {
		c := cart.Parse(text)
		if c == nil || len(c.CodeRegions) == 0 {
			return nil
		}
		layout = NewLayout(text, true)
	} else {
		layout = NewLayout(text, false)
	}
	if layout.Code == nil || len(layout.Code.Lines) == 0 {
		return nil
	}
	var units []source.Span
	startLine, endLine := -1, -1
	flush := func() {
		if startLine < 0 {
			return
		}
		units = append(units, source.Span{Start: layout.Lines[startLine].Start, End: layout.Lines[endLine].End})
		startLine, endLine = -1, -1
	}
	for _, cl := range layout.Code.Lines {
		ln := cl.OriginLine
		if ln < 0 || ln >= len(layout.Lines) {
			flush()
			continue
		}
		if layout.Code.MarkerLines[ln] || layout.Code.DirectiveLineSet[ln] {
			flush()
			continue
		}
		if startLine < 0 {
			startLine, endLine = ln, ln
		} else if ln == endLine+1 {
			endLine = ln
		} else {
			flush()
			startLine, endLine = ln, ln
		}
	}
	flush()
	return units
}

func applySpanEdits(text []byte, edits []Edit) []byte {
	if len(edits) == 0 {
		return append([]byte(nil), text...)
	}
	out := make([]byte, 0, len(text))
	pos := 0
	for _, e := range edits {
		if e.Span.Start < pos || e.Span.End > len(text) {
			continue
		}
		out = append(out, text[pos:e.Span.Start]...)
		out = append(out, e.NewText...)
		pos = e.Span.End
	}
	out = append(out, text[pos:]...)
	return out
}

type diffLine struct {
	start, contentEnd, end int
}

func splitDiffLines(b []byte) []diffLine {
	src := SplitLines(b)
	if len(src) > 0 {
		last := src[len(src)-1]
		if last.Start == last.ContentEnd && last.Start == last.End && len(src) > 1 {
			src = src[:len(src)-1]
		}
	}
	out := make([]diffLine, 0, len(src))
	for _, ln := range src {
		out = append(out, diffLine{start: ln.Start, contentEnd: ln.ContentEnd, end: ln.End})
	}
	return out
}

func unitEdits(span source.Span, orig, formatted []byte) []Edit {
	if bytes.Equal(orig, formatted) {
		return nil
	}
	oldLines := splitDiffLines(orig)
	newLines := splitDiffLines(formatted)
	lineBytes := func(b []byte, l diffLine) []byte { return b[l.start:l.end] }
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) &&
		bytes.Equal(lineBytes(orig, oldLines[prefix]), lineBytes(formatted, newLines[prefix])) {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix {
		oi := len(oldLines) - 1 - suffix
		ni := len(newLines) - 1 - suffix
		if !bytes.Equal(lineBytes(orig, oldLines[oi]), lineBytes(formatted, newLines[ni])) {
			break
		}
		suffix++
	}
	oldHunk := oldLines[prefix : len(oldLines)-suffix]
	newHunk := newLines[prefix : len(newLines)-suffix]
	if len(oldHunk) == 1 && len(newHunk) == 1 {
		o, n := oldHunk[0], newHunk[0]
		oEnding := orig[o.contentEnd:o.end]
		nEnding := formatted[n.contentEnd:n.end]
		if bytes.Equal(oEnding, nEnding) {
			return []Edit{{
				Span:    source.Span{Start: span.Start + o.start, End: span.Start + o.contentEnd},
				NewText: string(formatted[n.start:n.contentEnd]),
			}}
		}
	}
	var editStart, editEnd int
	if len(oldHunk) > 0 {
		editStart = span.Start + oldHunk[0].start
		editEnd = span.Start + oldHunk[len(oldHunk)-1].end
	} else {
		pos := len(orig)
		if prefix < len(oldLines) {
			pos = oldLines[prefix].start
		}
		editStart = span.Start + pos
		editEnd = editStart
	}
	var newText bytes.Buffer
	for _, nl := range newHunk {
		newText.Write(formatted[nl.start:nl.end])
	}
	return []Edit{{Span: source.Span{Start: editStart, End: editEnd}, NewText: newText.String()}}
}

func FormatDocument(text []byte, isCart bool, opts Options) (*Result, error) {
	opts = opts.normalized()
	units := formattableUnits(text, isCart)
	var edits []Edit
	for _, sp := range units {
		if sp.End <= sp.Start || sp.Start < 0 || sp.End > len(text) {
			continue
		}
		orig := text[sp.Start:sp.End]
		formatted, err := formatCode(orig, opts)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(orig, formatted) {
			edits = append(edits, unitEdits(sp, orig, formatted)...)
		}
	}
	sortEdits(edits)
	newText := applySpanEdits(text, edits)
	return &Result{Edits: edits, NewText: newText}, nil
}

func sortEdits(edits []Edit) {
	for i := 1; i < len(edits); i++ {
		for j := i; j > 0 && edits[j-1].Span.Start > edits[j].Span.Start; j-- {
			edits[j-1], edits[j] = edits[j], edits[j-1]
		}
	}
}
