package lsp

import (
	"testing"

	"go.lsp.dev/protocol"
)

func TestPositionCodecLineEndingsAndEOF(t *testing.T) {
	text := []byte("ab\r\ncd\ref\n")
	for _, enc := range []Encoding{EncodingUTF8, EncodingUTF16} {
		c := NewPositionCodec(text, enc)
		if c.LineCount() != 4 {
			t.Fatalf("%s line count = %d, want 4", enc, c.LineCount())
		}
		cases := []struct {
			off  int
			line uint32
			col  uint32
		}{
			{0, 0, 0}, {1, 0, 1}, {2, 0, 2}, // content "ab"
			{4, 1, 0}, // after CRLF, content "cd"
			{5, 1, 1}, {6, 1, 2},
			{7, 2, 0}, // after CR, "ef"
			{8, 2, 1},
			{9, 2, 2},
			{10, 3, 0}, // after final LF -> empty final line
		}
		for _, tc := range cases {
			got := c.OffsetToPosition(tc.off)
			if got.Line != tc.line || got.Character != tc.col {
				t.Errorf("%s OffsetToPosition(%d) = %+v, want %d:%d", enc, tc.off, got, tc.line, tc.col)
			}
		}
		// Offsets inside line-ending bytes clamp to line content end.
		if got := c.OffsetToPosition(3); got.Line != 0 || got.Character != 2 {
			t.Errorf("%s CR byte position = %+v", enc, got)
		}
		// Position-to-offset round trips on content offsets.
		for _, off := range []int{0, 1, 2, 4, 5, 6, 7, 8, 9, 10} {
			pos := c.OffsetToPosition(off)
			back, ok := c.PositionToOffset(pos)
			if !ok || back != off {
				t.Errorf("%s roundtrip %d -> %+v -> %d ok=%v", enc, off, pos, back, ok)
			}
		}
		for _, pos := range []protocol.Position{{Line: 4, Character: 0}, {Line: 0, Character: 99}, {Line: 0, Character: 1 << 30}} {
			if _, ok := c.PositionToOffset(pos); ok {
				t.Errorf("%s invalid position %+v accepted", enc, pos)
			}
		}
	}
}

func TestPositionCodecUTF8UTF16UnicodeAndInvalidBytes(t *testing.T) {
	// "a♥b" heart is 3 UTF-8 bytes / 1 UTF-16 unit; emoji is 4 bytes / 2 units.
	text := []byte("a♥b𐐀c\xffd\n")
	u8 := NewPositionCodec(text, EncodingUTF8)
	u16 := NewPositionCodec(text, EncodingUTF16)
	if got := u8.OffsetToPosition(0); got.Character != 0 {
		t.Fatalf("utf8 offset0 = %+v", got)
	}
	if got := u8.OffsetToPosition(4); got.Character != 4 { // after a+♥ 4 bytes
		t.Errorf("utf8 offset4 char = %d, want 4", got.Character)
	}
	if got := u16.OffsetToPosition(4); got.Character != 2 { // a + ♥ = 2 UTF-16 units
		t.Errorf("utf16 offset4 char = %d, want 2", got.Character)
	}
	// b at byte4? Actually bytes: a(1) ♥(3) b(1) starts 4, 𐐀 starts 5 (4 bytes), c starts 9, invalid starts10, d starts11, newline12, EOF13.
	emojiStart := 5
	if got := u16.OffsetToPosition(emojiStart); got.Character != 3 {
		t.Errorf("utf16 emoji start char = %d, want 3", got.Character)
	}
	if got := u16.OffsetToPosition(emojiStart + 4); got.Character != 5 {
		t.Errorf("utf16 after emoji char = %d, want 5", got.Character)
	}
	if got := u16.OffsetToPosition(emojiStart + 4); got.Character != 5 {
		t.Errorf("utf16 after emoji char = %d", got.Character)
	}
	// Invalid byte counts one UTF-16 unit; following d one more.
	if got := u16.OffsetToPosition(10); got.Character != 6 {
		t.Errorf("utf16 before invalid byte = %d, want 6", got.Character)
	}
	if got := u16.OffsetToPosition(11); got.Character != 7 {
		t.Errorf("utf16 after invalid byte = %d, want 7", got.Character)
	}
	// UTF-16 inside surrogate pair is rejected.
	if _, ok := u16.PositionToOffset(protocol.Position{Line: 0, Character: 4}); ok {
		t.Error("utf16 inside surrogate pair accepted")
	}
	// UTF-8 byte offset inside multibyte char is allowed as raw byte column.
	if off, ok := u8.PositionToOffset(protocol.Position{Line: 0, Character: 2}); !ok || off != 2 {
		t.Errorf("utf8 byte position = %d,%v", off, ok)
	}
	if pos := u8.RangeForSpan(1, 4); pos.Start.Character != 1 || pos.End.Character != 4 {
		t.Errorf("utf8 range = %+v", pos)
	}
	// Invalid UTF-8 byte as one unit and EOF.
	c16 := NewPositionCodec([]byte("\xff"), EncodingUTF16)
	if got := c16.OffsetToPosition(0); got.Character != 0 {
		t.Errorf("invalid start = %+v", got)
	}
	if off, ok := c16.PositionToOffset(protocol.Position{Line: 0, Character: 1}); !ok || off != 1 {
		t.Errorf("invalid byte end = %d,%v", off, ok)
	}
}

func TestPositionCodecUTF16LaterLinesUseLineStart(t *testing.T) {
	// Line 0 has multi-byte glyphs; line 1 offsets must count only line 1.
	text := []byte("♥=1\nx=\"♥\" =")
	u16 := NewPositionCodec(text, EncodingUTF16)
	line1Start := len("♥=1\n")
	// Line 1 content: x(0) =(1) "(2) ♥(3..5) "(6) space(7) =(8)
	// UTF-16 units before '=' (byte offset line1Start+8): x,=,",♥,",space = 6.
	got := u16.OffsetToPosition(line1Start + 8)
	if got.Line != 1 || got.Character != 6 {
		t.Fatalf("utf16 later-line position = %+v, want line 1 char 6", got)
	}
	if back, ok := u16.PositionToOffset(got); !ok || back != line1Start+8 {
		t.Fatalf("utf16 later-line roundtrip = %d,%v want %d", back, ok, line1Start+8)
	}
	// End of line 0 and beginning of line 1.
	if got := u16.OffsetToPosition(line1Start); got.Line != 1 || got.Character != 0 {
		t.Fatalf("line1 start = %+v", got)
	}
	if got := u16.OffsetToPosition(len(text)); got.Line != 1 || got.Character != 7 {
		t.Fatalf("later EOF = %+v, want line1 char7", got)
	}
	u8 := NewPositionCodec(text, EncodingUTF8)
	if got := u8.OffsetToPosition(line1Start + 8); got.Line != 1 || got.Character != 8 {
		t.Fatalf("utf8 later-line position = %+v, want line 1 char 8", got)
	}
}

func TestPositionCodecP8SCIISequenceAndEmojiCodeUnits(t *testing.T) {
	// P8SCII glyph U+27A1 + VS16 ("➡️") is one PICO character but 6 UTF-8 bytes
	// and 2 UTF-16 code units; an astral emoji with VS16 is 4+3 bytes / 3 units.
	text := []byte("a➡️b😀️c")
	u16 := NewPositionCodec(text, EncodingUTF16)
	u8 := NewPositionCodec(text, EncodingUTF8)
	// Offsets: a(0), ➡ bytes1..3 (end4), VS16 bytes4..6 (end7), b(7, end8),
	// 😀 bytes8..11 (end12), VS16 bytes12..14 (end15), c(15, end16), \n(16, end17).
	if got := u16.OffsetToPosition(7); got.Character != 3 { // a + arrow(1) + VS16(1)
		t.Fatalf("utf16 after VS16 = %+v, want char3", got)
	}
	if got := u8.OffsetToPosition(7); got.Character != 7 {
		t.Fatalf("utf8 after VS16 = %+v, want char7", got)
	}
	if got := u16.OffsetToPosition(15); got.Character != 7 { // a,arrow,VS16,b,emoji(2),VS16
		t.Fatalf("utf16 before c = %+v, want char7", got)
	}
	if got := u16.OffsetToPosition(len(text)); got.Character != 8 {
		t.Fatalf("utf16 EOF = %+v, want char8", got)
	}
	for _, off := range []int{0, 1, 7, 8, 15, len(text)} {
		pos := u16.OffsetToPosition(off)
		back, ok := u16.PositionToOffset(pos)
		if !ok || back != off {
			t.Errorf("roundtrip %d -> %+v -> %d,%v", off, pos, back, ok)
		}
	}
	// Surrogate pair interior is rejected for UTF-16.
	if _, ok := u16.PositionToOffset(protocol.Position{Line: 0, Character: 5}); ok {
		t.Error("UTF-16 position inside astral emoji accepted")
	}
}
