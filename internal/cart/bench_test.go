package cart

import (
	"fmt"
	"strings"
	"testing"
)

func maxCartBenchmarkBytes() []byte {
	var sb strings.Builder
	sb.WriteString("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&sb, "local function f%03d(x)\nlocal y=x+%d\nreturn y\nend\nf%03d(1)\n", i, i%7, i)
	}
	if rem := 65000 - sb.Len(); rem > 8 {
		sb.WriteString("--")
		sb.WriteString(strings.Repeat("x", rem-3))
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

func BenchmarkCartParse(b *testing.B) {
	data := maxCartBenchmarkBytes()
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := Parse(data)
		if len(c.CodeRegions) == 0 {
			b.Fatal("no code regions")
		}
	}
}
