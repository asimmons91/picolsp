package lsp

import (
	"unicode/utf8"

	"go.lsp.dev/protocol"
)

// Encoding is the negotiated LSP position encoding.
type Encoding string

const (
	EncodingUTF8  Encoding = "utf-8"
	EncodingUTF16 Encoding = "utf-16"
)

type lineRange struct {
	start      int // content start
	contentEnd int // before line ending
	nextStart  int // after line ending
}

// PositionCodec converts between origin byte offsets and LSP positions.
type PositionCodec struct {
	text  []byte
	lines []lineRange
	enc   Encoding
}

// NewPositionCodec builds a codec for text and encoding (utf-8 or utf-16).
func NewPositionCodec(text []byte, enc Encoding) *PositionCodec {
	if enc != EncodingUTF8 {
		enc = EncodingUTF16
	}
	c := &PositionCodec{text: text, enc: enc}
	c.lines = scanLineRanges(text)
	return c
}

func scanLineRanges(text []byte) []lineRange {
	var lines []lineRange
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
			lines = append(lines, lineRange{start: start, contentEnd: contentEnd, nextStart: i})
			start = i
		case '\n':
			contentEnd := i
			i++
			lines = append(lines, lineRange{start: start, contentEnd: contentEnd, nextStart: i})
			start = i
		default:
			i++
		}
	}
	lines = append(lines, lineRange{start: start, contentEnd: len(text), nextStart: len(text)})
	return lines
}

// LineCount returns the number of LSP lines (a trailing newline creates a
// final empty line).
func (c *PositionCodec) LineCount() int { return len(c.lines) }

// OffsetToPosition converts a byte offset to an LSP position.
func (c *PositionCodec) OffsetToPosition(offset int) protocol.Position {
	if c == nil {
		return protocol.Position{}
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(c.text) {
		offset = len(c.text)
	}
	// Find the last line whose start <= offset.
	lo, hi := 0, len(c.lines)-1
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.lines[mid].start <= offset {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	line := c.lines[lo]
	// Offset in line-ending bytes maps to the end of line content.
	if offset > line.contentEnd {
		offset = line.contentEnd
	}
	col := c.unitsInPrefix(line.start, offset)
	return protocol.Position{Line: uint32(lo), Character: uint32(col)}
}

// PositionToOffset converts an LSP position to a byte offset.
func (c *PositionCodec) PositionToOffset(pos protocol.Position) (int, bool) {
	if c == nil {
		return 0, false
	}
	lineIdx := int(pos.Line)
	if lineIdx < 0 || lineIdx >= len(c.lines) {
		return 0, false
	}
	line := c.lines[lineIdx]
	content := c.text[line.start:line.contentEnd]
	if c.enc == EncodingUTF8 {
		col := int(pos.Character)
		if col < 0 || col > len(content) {
			return 0, false
		}
		return line.start + col, true
	}
	units := 0
	for i := 0; i < len(content); {
		if units == int(pos.Character) {
			return line.start + i, true
		}
		if units > int(pos.Character) {
			return 0, false
		}
		u, n := utf16Units(content[i:])
		if units+u > int(pos.Character) {
			return 0, false
		}
		units += u
		i += n
	}
	if units == int(pos.Character) {
		return line.start + len(content), true
	}
	return 0, false
}

func (c *PositionCodec) unitsInPrefix(start, end int) int {
	if end <= start {
		return 0
	}
	if start < 0 {
		start = 0
	}
	if end > len(c.text) {
		end = len(c.text)
	}
	if start >= end {
		return 0
	}
	if c.enc == EncodingUTF8 {
		return end - start
	}
	units := 0
	for i := start; i < end; {
		u, size := utf16Units(c.text[i:end])
		if size == 0 {
			break
		}
		// Count partial rune deterministically as one unit for invalid/partial bytes.
		if i+size > end {
			units++
			i = end
			break
		}
		units += u
		i += size
	}
	return units
}

// utf16Units returns UTF-16 code units and byte size for the next rune/byte.
func utf16Units(b []byte) (int, int) {
	if len(b) == 0 {
		return 0, 0
	}
	r, size := utf8.DecodeRune(b)
	if r == utf8.RuneError && size == 1 {
		return 1, 1
	}
	if r > 0xFFFF {
		return 2, size
	}
	return 1, size
}

// RangeForSpan converts an origin byte span to an LSP range.
func (c *PositionCodec) RangeForSpan(start, end int) protocol.Range {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	return protocol.Range{
		Start: c.OffsetToPosition(start),
		End:   c.OffsetToPosition(end),
	}
}
