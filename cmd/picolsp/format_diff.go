package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/asimmons91/picolsp/internal/format"
)

type textDiffLine struct {
	full    string
	content string
}

func splitDiffTextLines(data []byte) []textDiffLine {
	if len(data) == 0 {
		return nil
	}
	raw := format.SplitLines(data)
	if len(raw) > 1 {
		last := raw[len(raw)-1]
		if last.Start == len(data) && last.End == len(data) {
			raw = raw[:len(raw)-1]
		}
	}
	out := make([]textDiffLine, 0, len(raw))
	for _, l := range raw {
		out = append(out, textDiffLine{
			full:    string(data[l.Start:l.End]),
			content: string(data[l.Start:l.ContentEnd]),
		})
	}
	return out
}

type lineDiffOp struct {
	kind byte // ' ', '-', '+'
	line textDiffLine
}

func diffTextLines(a, b []textDiffLine) []lineDiffOp {
	return diffTextRange(a, b)
}

func appendDeletes(ops []lineDiffOp, a []textDiffLine) []lineDiffOp {
	for _, line := range a {
		ops = append(ops, lineDiffOp{kind: '-', line: line})
	}
	return ops
}

func appendInserts(ops []lineDiffOp, b []textDiffLine) []lineDiffOp {
	for _, line := range b {
		ops = append(ops, lineDiffOp{kind: '+', line: line})
	}
	return ops
}

func appendReplace(ops []lineDiffOp, a, b []textDiffLine) []lineDiffOp {
	ops = appendDeletes(ops, a)
	return appendInserts(ops, b)
}

// diffTextRange computes a linear-space Myers diff: common prefixes/suffixes
// are trimmed, then a middle snake bisect splits the remaining ranges. The
// maximum retained state is O(n+m), avoiding the quadratic trace allocations
// of a classic-table Myers implementation on large changed files.
func diffTextRange(a, b []textDiffLine) []lineDiffOp {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 {
		return appendInserts(nil, b)
	}
	if len(b) == 0 {
		return appendDeletes(nil, a)
	}
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix].full == b[prefix].full {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix &&
		a[len(a)-1-suffix].full == b[len(b)-1-suffix].full {
		suffix++
	}
	if prefix > 0 || suffix > 0 {
		ops := make([]lineDiffOp, 0, len(a)+len(b))
		for i := 0; i < prefix; i++ {
			ops = append(ops, lineDiffOp{kind: ' ', line: a[i]})
		}
		ops = append(ops, diffTextRange(a[prefix:len(a)-suffix], b[prefix:len(b)-suffix])...)
		for i := len(a) - suffix; i < len(a); i++ {
			ops = append(ops, lineDiffOp{kind: ' ', line: a[i]})
		}
		return ops
	}
	x, y, ok := diffBisect(a, b)
	if !ok || (x == 0 && y == 0) || (x == len(a) && y == len(b)) {
		return appendReplace(nil, a, b)
	}
	ops := diffTextRange(a[:x], b[:y])
	return append(ops, diffTextRange(a[x:], b[y:])...)
}

func diffBisect(a, b []textDiffLine) (int, int, bool) {
	n, m := len(a), len(b)
	maxD := (n + m + 1) / 2
	vOffset := maxD + 1
	vLength := 2*maxD + 3
	v1 := make([]int, vLength)
	v2 := make([]int, vLength)
	for i := range v1 {
		v1[i] = -1
		v2[i] = -1
	}
	v1[vOffset+1] = 0
	v2[vOffset+1] = 0
	delta := n - m
	front := delta%2 != 0
	k1start, k1end, k2start, k2end := 0, 0, 0, 0
	for d := 0; d < maxD; d++ {
		for k1 := -d + k1start; k1 <= d-k1end; k1 += 2 {
			k1Offset := vOffset + k1
			var x1 int
			if k1 == -d || (k1 != d && v1[k1Offset-1] < v1[k1Offset+1]) {
				x1 = v1[k1Offset+1]
			} else {
				x1 = v1[k1Offset-1] + 1
			}
			y1 := x1 - k1
			for x1 < n && y1 < m && a[x1].full == b[y1].full {
				x1++
				y1++
			}
			v1[k1Offset] = x1
			if x1 > n {
				k1end += 2
			} else if y1 > m {
				k1start += 2
			} else if front {
				k2Offset := vOffset + delta - k1
				if k2Offset >= 0 && k2Offset < vLength && v2[k2Offset] != -1 {
					x2 := n - v2[k2Offset]
					if x1 >= x2 {
						return x1, y1, true
					}
				}
			}
		}
		for k2 := -d + k2start; k2 <= d-k2end; k2 += 2 {
			k2Offset := vOffset + k2
			var x2 int
			if k2 == -d || (k2 != d && v2[k2Offset-1] < v2[k2Offset+1]) {
				x2 = v2[k2Offset+1]
			} else {
				x2 = v2[k2Offset-1] + 1
			}
			y2 := x2 - k2
			for x2 < n && y2 < m && a[n-x2-1].full == b[m-y2-1].full {
				x2++
				y2++
			}
			v2[k2Offset] = x2
			if x2 > n {
				k2end += 2
			} else if y2 > m {
				k2start += 2
			} else if !front {
				k1Offset := vOffset + delta - k2
				if k1Offset >= 0 && k1Offset < vLength && v1[k1Offset] != -1 {
					x1 := v1[k1Offset]
					y1 := vOffset + x1 - k1Offset
					if x1 >= n-x2 {
						return x1, y1, true
					}
				}
			}
		}
	}
	return 0, 0, false
}

type formatMismatch struct {
	OriginalStartLine int    `json:"originalStartLine"`
	OriginalEndLine   int    `json:"originalEndLine"`
	ExpectedStartLine int    `json:"expectedStartLine"`
	ExpectedEndLine   int    `json:"expectedEndLine"`
	Original          string `json:"original"`
	Expected          string `json:"expected"`
}

func mismatchesFromOps(ops []lineDiffOp) []formatMismatch {
	var out []formatMismatch
	oldIdx, newIdx := 0, 0
	for i := 0; i < len(ops); {
		if ops[i].kind == ' ' {
			oldIdx++
			newIdx++
			i++
			continue
		}
		origStart, expStart := oldIdx, newIdx
		var oldLines, newLines []string
		for i < len(ops) && ops[i].kind != ' ' {
			switch ops[i].kind {
			case '-':
				oldLines = append(oldLines, ops[i].line.content)
				oldIdx++
			case '+':
				newLines = append(newLines, ops[i].line.content)
				newIdx++
			}
			i++
		}
		origEnd := origStart + len(oldLines) - 1
		if len(oldLines) == 0 {
			origEnd = origStart
		}
		expEnd := expStart + len(newLines) - 1
		if len(newLines) == 0 {
			expEnd = expStart
		}
		out = append(out, formatMismatch{
			OriginalStartLine: origStart, OriginalEndLine: origEnd,
			ExpectedStartLine: expStart, ExpectedEndLine: expEnd,
			Original: strings.Join(oldLines, "\n"),
			Expected: strings.Join(newLines, "\n"),
		})
	}
	return out
}

type diffHunk struct {
	oldStart, oldCount int
	newStart, newCount int
	ops                []lineDiffOp
}

func buildDiffHunks(ops []lineDiffOp, context int) []diffHunk {
	oldAt := make([]int, len(ops)+1)
	newAt := make([]int, len(ops)+1)
	for i, op := range ops {
		oldAt[i+1] = oldAt[i]
		newAt[i+1] = newAt[i]
		switch op.kind {
		case ' ':
			oldAt[i+1]++
			newAt[i+1]++
		case '-':
			oldAt[i+1]++
		case '+':
			newAt[i+1]++
		}
	}
	var ranges [][2]int
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		start := i - context
		if start < 0 {
			start = 0
		}
		end := i + context + 1
		if end > len(ops) {
			end = len(ops)
		}
		if len(ranges) > 0 && start <= ranges[len(ranges)-1][1] {
			if end > ranges[len(ranges)-1][1] {
				ranges[len(ranges)-1][1] = end
			}
		} else {
			ranges = append(ranges, [2]int{start, end})
		}
	}
	var hunks []diffHunk
	for _, r := range ranges {
		start, end := r[0], r[1]
		oldCount := oldAt[end] - oldAt[start]
		newCount := newAt[end] - newAt[start]
		oldStart := oldAt[start] + 1
		newStart := newAt[start] + 1
		if oldCount == 0 {
			oldStart = oldAt[start]
		}
		if newCount == 0 {
			newStart = newAt[start]
		}
		hunks = append(hunks, diffHunk{
			oldStart: oldStart, oldCount: oldCount,
			newStart: newStart, newCount: newCount,
			ops: ops[start:end],
		})
	}
	return hunks
}

func ansiColorEnabled(mode string, w io.Writer) bool {
	switch strings.ToLower(mode) {
	case "always":
		return true
	case "never":
		return false
	default:
		if f, ok := w.(*os.File); ok {
			if fi, err := f.Stat(); err == nil {
				return fi.Mode()&os.ModeCharDevice != 0
			}
		}
		return false
	}
}

func writeStandardDiff(w io.Writer, path string, oldData, newData []byte, color bool) {
	ops := diffTextLines(splitDiffTextLines(oldData), splitDiffTextLines(newData))
	hunks := buildDiffHunks(ops, 3)
	header := fmt.Sprintf("Diff in %s:", path)
	if color {
		fmt.Fprintf(w, "\x1b[36m%s\x1b[0m\n", header)
	} else {
		fmt.Fprintln(w, header)
	}
	for _, h := range hunks {
		hunkHead := fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.oldStart, h.oldCount, h.newStart, h.newCount)
		if color {
			fmt.Fprintf(w, "\x1b[36m%s\x1b[0m\n", hunkHead)
		} else {
			fmt.Fprintln(w, hunkHead)
		}
		for _, op := range h.ops {
			line := op.line.content
			switch op.kind {
			case '-':
				if color {
					fmt.Fprintf(w, "\x1b[31m-%s\x1b[0m\n", line)
				} else {
					fmt.Fprintf(w, "-%s\n", line)
				}
			case '+':
				if color {
					fmt.Fprintf(w, "\x1b[32m+%s\x1b[0m\n", line)
				} else {
					fmt.Fprintf(w, "+%s\n", line)
				}
			default:
				fmt.Fprintf(w, " %s\n", line)
			}
		}
	}
}

func writeUnifiedDiff(w io.Writer, oldData, newData []byte) {
	ops := diffTextLines(splitDiffTextLines(oldData), splitDiffTextLines(newData))
	hunks := buildDiffHunks(ops, 3)
	fmt.Fprintln(w, "--- old")
	fmt.Fprintln(w, "+++ new")
	for _, h := range hunks {
		fmt.Fprintf(w, "@@ -%d,%d +%d,%d @@\n", h.oldStart, h.oldCount, h.newStart, h.newCount)
		for _, op := range h.ops {
			fmt.Fprintf(w, "%c%s\n", op.kind, op.line.content)
		}
	}
}

type formatJSONLine struct {
	File       string           `json:"file"`
	Mismatches []formatMismatch `json:"mismatches"`
}

func writeJSONDiff(w io.Writer, path string, oldData, newData []byte) error {
	ops := diffTextLines(splitDiffTextLines(oldData), splitDiffTextLines(newData))
	mismatches := mismatchesFromOps(ops)
	if mismatches == nil {
		mismatches = []formatMismatch{}
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(formatJSONLine{File: path, Mismatches: mismatches})
}
