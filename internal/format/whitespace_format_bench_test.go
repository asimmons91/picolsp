package format

import (
	"fmt"
	"strings"
	"testing"
)

func maxCartFixture() []byte {
	var b strings.Builder
	b.WriteString("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&b, "local function f%03d(x)\nlocal y=x+%d\nreturn y\nend\nf%03d(1)\n", i, i%7, i)
	}
	// Fill toward the character limit with a comment (no token cost).
	if rem := 65000 - b.Len(); rem > 8 {
		b.WriteString("--")
		b.WriteString(strings.Repeat("x", rem-3))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func BenchmarkFormattingMaxCart(b *testing.B) {
	data := maxCartFixture()
	opts := Options{TabSize: 2, InsertSpaces: true}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := FormatWhitespaceDocument(data, true, opts)
		if err != nil || len(res.Edits) == 0 {
			b.Fatalf("FormatWhitespaceDocument: edits=%d err=%v", len(res.Edits), err)
		}
	}
}
