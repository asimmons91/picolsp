package format

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/asimmons91/picolsp/internal/cart"
	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

func detectEOL(src []byte) string {
	for i := 0; i < len(src); i++ {
		if src[i] == '\r' {
			if i+1 < len(src) && src[i+1] == '\n' {
				return "\r\n"
			}
			return "\r"
		}
		if src[i] == '\n' {
			return "\n"
		}
	}
	return "\n"
}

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

func applyLineEndings(rendered string, original []byte, opts Options) string {
	// Normalize any embedded raw line endings before mapping output lines;
	// preserving mode restores original per-line endings where line counts match.
	rendered = strings.ReplaceAll(rendered, "\r\n", "\n")
	rendered = strings.ReplaceAll(rendered, "\r", "\n")
	// Rendered uses LF for generated breaks; split into logical lines without
	// trailing generated blank final line.
	trimmed := rendered
	for strings.HasSuffix(trimmed, "\n") {
		trimmed = strings.TrimSuffix(trimmed, "\n")
	}
	outLines := strings.Split(trimmed, "\n")
	if trimmed == "" && len(outLines) == 1 && outLines[0] == "" {
		outLines = nil
	}
	orig := splitLineParts(original)
	if opts.LineEndings == LineEndingsUnix || opts.LineEndings == LineEndingsWindows {
		eol := "\n"
		if opts.LineEndings == LineEndingsWindows {
			eol = "\r\n"
		}
		var b strings.Builder
		for i, ln := range outLines {
			b.WriteString(ln)
			if i < len(outLines)-1 || orig.finalNL {
				b.WriteString(eol)
			}
		}
		return b.String()
	}
	// Preserve: if line count matches original content lines, keep each line's
	// original ending; otherwise use the detected ending for generated lines.
	fallback := detectEOL(original)
	var b strings.Builder
	for i, ln := range outLines {
		b.WriteString(ln)
		isLast := i == len(outLines)-1
		if isLast {
			if orig.finalNL {
				e := fallback
				if len(orig.endings) > 0 && orig.endings[len(orig.endings)-1] != "" {
					e = orig.endings[len(orig.endings)-1]
				}
				b.WriteString(e)
			}
			continue
		}
		if len(outLines) == len(orig.lines) && i < len(orig.endings) && orig.endings[i] != "" {
			b.WriteString(orig.endings[i])
		} else {
			b.WriteString(fallback)
		}
	}
	return b.String()
}

func formatP9Code(src []byte, opts Options) ([]byte, error) {
	norm := opts.normalized()
	bom := []byte(nil)
	content := src
	if bytes.HasPrefix(content, utf8BOM) {
		bom = append([]byte(nil), utf8BOM...)
		content = content[len(utf8BOM):]
	}
	out, err := formatP9CodeRaw(content, norm)
	if err != nil {
		return nil, err
	}
	if len(bom) > 0 {
		out = append(bom, out...)
	}
	return out, nil
}

func formatP9CodeRaw(content []byte, opts Options) ([]byte, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		// Preserve whitespace-only/BOM-only inputs? Phase 9 collapses blank
		// lines; empty code region formats to its final-newline shape.
		if len(content) == 0 {
			return []byte{}, nil
		}
		if opts.LineEndings == LineEndingsUnix || opts.LineEndings == LineEndingsWindows {
			eol := "\n"
			if opts.LineEndings == LineEndingsWindows {
				eol = "\r\n"
			}
			if bytes.HasSuffix(content, []byte("\n")) || bytes.HasSuffix(content, []byte("\r")) {
				return []byte(eol), nil
			}
		}
		return []byte{}, nil
	}
	tree := parser.Parse(content)
	p := newP9Printer(tree, opts)
	root := p.printNode(tree.Root, exprCtx{})
	tail := p.emitCommentsBefore(len(content))
	if !isEmptyDoc(tail) {
		if !p.atLine {
			root = dconcat(root, p.newline())
		}
		root = dconcat(root, tail)
	}
	r := renderer{width: opts.ColumnWidth, tabSize: opts.TabSize, insertSpaces: opts.InsertSpaces, eol: "\n"}
	rendered := r.render(root)
	rendered = applyLineEndings(rendered, content, opts)
	// Verification: reparse output (without BOM) and require no new syntax
	// errors for valid inputs, comment text preservation, and idempotence.
	if err := verifyP9Output(content, []byte(rendered), opts); err != nil {
		return nil, err
	}
	return []byte(rendered), nil
}

func verifyP9Output(original, formatted []byte, opts Options) error {
	origTree := parser.Parse(original)
	newTree := parser.Parse(formatted)
	if len(origTree.Diagnostics) == 0 && len(newTree.Diagnostics) > 0 {
		return &FormatError{Message: fmt.Sprintf("formatting verification failed: output has syntax errors: %s", newTree.Diagnostics[0].Message)}
	}
	// Comment text preservation (order and bytes).
	origComments := commentTexts(origTree.Tokens)
	newComments := commentTexts(newTree.Tokens)
	if len(origComments) != len(newComments) {
		return &FormatError{Message: "formatting verification failed: comment count changed"}
	}
	for i := range origComments {
		if origComments[i] != newComments[i] {
			return &FormatError{Message: "formatting verification failed: comment text changed"}
		}
	}
	// Idempotence.
	rendered2, err := formatP9CodeRawNoVerify(formatted, opts)
	if err != nil {
		return err
	}
	if string(rendered2) != string(formatted) {
		return &FormatError{Message: "formatting verification failed: output is not idempotent"}
	}
	return nil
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

func formatP9CodeRawNoVerify(content []byte, opts Options) ([]byte, error) {
	tree := parser.Parse(content)
	p := newP9Printer(tree, opts)
	root := p.printNode(tree.Root, exprCtx{})
	tail := p.emitCommentsBefore(len(content))
	if !isEmptyDoc(tail) {
		if !p.atLine {
			root = dconcat(root, p.newline())
		}
		root = dconcat(root, tail)
	}
	r := renderer{width: opts.ColumnWidth, tabSize: opts.TabSize, insertSpaces: opts.InsertSpaces, eol: "\n"}
	rendered := r.render(root)
	return []byte(applyLineEndings(rendered, content, opts)), nil
}

func p9DocUnits(text []byte, isCart bool) []source.Span {
	if len(text) == 0 {
		return nil
	}
	if !isCart {
		return []source.Span{{Start: 0, End: len(text)}}
	}
	c := cart.Parse(text)
	if c == nil || len(c.CodeRegions) == 0 {
		return nil
	}
	layout := NewLayout(text, true)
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

func p9UnitEdits(span source.Span, orig, formatted []byte) []Edit {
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

func FormatDocumentPhase9(text []byte, isCart bool, opts Options) (*Result, error) {
	opts = opts.normalized()
	units := p9DocUnits(text, isCart)
	var edits []Edit
	for _, sp := range units {
		if sp.End <= sp.Start || sp.Start < 0 || sp.End > len(text) {
			continue
		}
		orig := text[sp.Start:sp.End]
		formatted, err := formatP9Code(orig, opts)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(orig, formatted) {
			edits = append(edits, p9UnitEdits(sp, orig, formatted)...)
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
