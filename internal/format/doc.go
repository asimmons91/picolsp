package format

import (
	"strings"
	"unicode/utf8"
)

type docKind int

const (
	docText docKind = iota
	docConcat
	docGroup
	docIndent
	docLine
	docSoftLine
	docHardLine
	docIfBreak
)

type doc struct {
	kind     docKind
	text     string
	children []doc
	// anchor is the zero-based source line of a raw source token/comment.
	// Generated breaks inherit the most recent anchor so line-ending
	// preservation follows surviving source lines without touching raw token
	// interiors.
	anchor int
}

func dtext(s string) doc { return doc{kind: docText, text: s, anchor: -1} }

func dtextAt(s string, anchor int) doc {
	return doc{kind: docText, text: s, anchor: anchor}
}

func dconcat(parts ...doc) doc {
	out := make([]doc, 0, len(parts))
	for _, p := range parts {
		if p.kind == docConcat {
			out = append(out, p.children...)
		} else {
			out = append(out, p)
		}
	}
	if len(out) == 1 {
		return out[0]
	}
	return doc{kind: docConcat, children: out}
}

func dgroup(d doc) doc         { return doc{kind: docGroup, children: []doc{d}} }
func dindent(d doc) doc        { return doc{kind: docIndent, children: []doc{d}} }
func dline() doc               { return doc{kind: docLine} }
func dsoftline() doc           { return doc{kind: docSoftLine} }
func dhardline() doc           { return doc{kind: docHardLine} }
func difbreak(b, flat doc) doc { return doc{kind: docIfBreak, children: []doc{b, flat}} }

type renderer struct {
	width        int
	tabSize      int
	insertSpaces bool
	eol          string
	baseIndent   int
	curAnchor    int
	hasAnchor    bool
	breaks       []renderBreak
}

type renderBreak struct {
	offset int
	anchor int
}

type renderCmd struct {
	indent int
	flat   bool
	d      doc
}

func indentString(insertSpaces bool, tabSize, level int) string {
	if level <= 0 {
		return ""
	}
	if insertSpaces {
		return strings.Repeat(" ", level*tabSize)
	}
	return strings.Repeat("\t", level)
}

func displayWidth(s string, tabSize int, startCol int) int {
	col := startCol
	for i := 0; i < len(s); {
		if s[i] == '\t' {
			step := tabSize - (col % tabSize)
			if step <= 0 {
				step = tabSize
			}
			col += step
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			col++
			i++
			continue
		}
		col++
		i += size
	}
	return col - startCol
}

func visualWidth(s string, tabSize int) int {
	col := 0
	for i := 0; i < len(s); {
		if s[i] == '\t' {
			step := tabSize - (col % tabSize)
			if step <= 0 {
				step = tabSize
			}
			col += step
			i++
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		col++
		i += size
	}
	return col
}

func (r *renderer) indentText(level int) string {
	return indentString(r.insertSpaces, r.tabSize, level)
}

func (r *renderer) render(d doc) string {
	var out strings.Builder
	col := 0
	stack := []renderCmd{{indent: 0, flat: false, d: d}}
	pendingIndent := 0
	hasPendingIndent := false
	flushIndent := func() {
		if !hasPendingIndent {
			return
		}
		level := pendingIndent + r.baseIndent
		ind := r.indentText(level)
		out.WriteString(ind)
		col = level * r.tabSize
		hasPendingIndent = false
	}
	newline := func(level int) {
		anchor := -1
		if r.hasAnchor {
			anchor = r.curAnchor
		}
		r.breaks = append(r.breaks, renderBreak{offset: out.Len(), anchor: anchor})
		out.WriteString(r.eol)
		col = 0
		pendingIndent = level
		hasPendingIndent = true
	}
	for len(stack) > 0 {
		cmd := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		cur := cmd.d
		switch cur.kind {
		case docText:
			if cur.text == "" {
				break
			}
			if cur.anchor >= 0 {
				r.curAnchor = cur.anchor
				r.hasAnchor = true
			}
			flushIndent()
			if !strings.ContainsAny(cur.text, "\r\n") {
				out.WriteString(cur.text)
				col += displayWidth(cur.text, r.tabSize, col)
				break
			}
			out.WriteString(cur.text)
			// Multiline raw token/comment text is emitted byte-exact; update
			// column based on the final line.
			last := cur.text
			if idx := strings.LastIndexAny(last, "\r\n"); idx >= 0 {
				last = last[idx+1:]
			}
			col = displayWidth(last, r.tabSize, 0)
		case docConcat:
			for i := len(cur.children) - 1; i >= 0; i-- {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: cmd.flat, d: cur.children[i]})
			}
		case docIndent:
			stack = append(stack, renderCmd{indent: cmd.indent + 1, flat: cmd.flat, d: cur.children[0]})
		case docGroup:
			child := cur.children[0]
			if cmd.flat || r.width <= 0 {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: true, d: child})
				break
			}
			remaining := r.width - col
			candidate := append([]renderCmd{}, stack...)
			candidate = append(candidate, renderCmd{indent: cmd.indent, flat: true, d: child})
			if r.fits(remaining, candidate) {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: true, d: child})
			} else {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: false, d: child})
			}
		case docLine:
			if cmd.flat {
				flushIndent()
				out.WriteByte(' ')
				col++
			} else {
				newline(cmd.indent)
			}
		case docSoftLine:
			if !cmd.flat {
				newline(cmd.indent)
			}
		case docHardLine:
			newline(cmd.indent)
		case docIfBreak:
			if cmd.flat {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: cmd.flat, d: cur.children[1]})
			} else {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: cmd.flat, d: cur.children[0]})
			}
		}
	}
	return out.String()
}

func (r *renderer) fits(remaining int, stack []renderCmd) bool {
	for len(stack) > 0 && remaining >= 0 {
		cmd := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		cur := cmd.d
		switch cur.kind {
		case docText:
			if strings.ContainsAny(cur.text, "\r\n") {
				return false
			}
			remaining -= visualWidth(cur.text, r.tabSize)
		case docConcat:
			for i := len(cur.children) - 1; i >= 0; i-- {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: cmd.flat, d: cur.children[i]})
			}
		case docIndent:
			stack = append(stack, renderCmd{indent: cmd.indent + 1, flat: cmd.flat, d: cur.children[0]})
		case docGroup:
			stack = append(stack, renderCmd{indent: cmd.indent, flat: true, d: cur.children[0]})
		case docLine:
			if cmd.flat {
				remaining--
			} else {
				return true
			}
		case docSoftLine:
			if !cmd.flat {
				return true
			}
		case docHardLine:
			return true
		case docIfBreak:
			if cmd.flat {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: true, d: cur.children[1]})
			} else {
				stack = append(stack, renderCmd{indent: cmd.indent, flat: false, d: cur.children[0]})
			}
		}
	}
	return remaining >= 0
}
