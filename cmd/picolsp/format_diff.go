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
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	max := n + m
	offset := max
	v := make([]int, 2*max+1)
	var trace [][]int
	foundD := -1
	for d := 0; d <= max; d++ {
		trace = append(trace, append([]int(nil), v...))
		for k := -d; k <= d; k += 2 {
			idx := offset + k
			var x int
			if k == -d || (k != d && v[idx-1] < v[idx+1]) {
				x = v[idx+1]
			} else {
				x = v[idx-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x].full == b[y].full {
				x++
				y++
			}
			v[idx] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		if foundD >= 0 {
			break
		}
	}
	if foundD < 0 {
		// Fallback: report full replacement (should not happen).
		var ops []lineDiffOp
		for _, l := range a {
			ops = append(ops, lineDiffOp{kind: '-', line: l})
		}
		for _, l := range b {
			ops = append(ops, lineDiffOp{kind: '+', line: l})
		}
		return ops
	}
	var rev []lineDiffOp
	x, y := n, m
	for d := len(trace) - 1; d >= 0; d-- {
		v := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := v[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			x--
			y--
			rev = append(rev, lineDiffOp{kind: ' ', line: a[x]})
		}
		if d > 0 {
			if x == prevX {
				y--
				rev = append(rev, lineDiffOp{kind: '+', line: b[y]})
			} else {
				x--
				rev = append(rev, lineDiffOp{kind: '-', line: a[x]})
			}
		}
	}
	ops := make([]lineDiffOp, 0, len(rev))
	for i := len(rev) - 1; i >= 0; i-- {
		ops = append(ops, rev[i])
	}
	return ops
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
