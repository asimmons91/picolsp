package counting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/lexer"
	"github.com/asimmons91/picolsp/internal/source"
)

func countTokens(src string) int {
	return CountTokens(lexer.Lex([]byte(src)).Tokens).Total
}

func TestCountTokensProbedRules(t *testing.T) {
	cases := []struct {
		src  string
		want int
	}{
		{"a=1", 3},
		{"print(\"hi\")", 3},
		{"a=f()", 4},
		{"a=f(1,2)", 6},
		{"a={1,2}", 5},
		{"a=t[1]", 5},
		{"a=t.x", 4},
		{"a=t:m()", 5},
		{"local a=1", 3},
		{"a=1;b=2", 6},
		{"a+=1", 3},
		{"a-=1", 3},
		{"a..=\"x\"", 3},
		{"a=1&2", 5},
		{"a=1|2", 5},
		{"a=1~2", 5},
		{"a=1^^2", 5},
		{"a=1<<2", 5},
		{"a=1>>2", 5},
		{"a=1>>>2", 5},
		{"a=1<<>2", 5},
		{"a=1>><2", 5},
		{"a=1\\2", 5},
		{"a=@1", 4},
		{"a=%1", 4},
		{"a=$1", 4},
		{"a=-1", 3},
		{"a=-", 3},
		{"a=~", 3},
		{"-", 1},
		{"~", 1},
		{"a=-0x11", 3},
		{"a=- 1", 4},
		{"a=~1", 3},
		{"a=~0x11", 3},
		{"a=~ 1", 4},
		{"a=1+-2", 5},
		{"a=1+- 2", 6},
		{"a=1*-2", 5},
		{"a=- -2", 4},
		{"a=~-2", 4},
		{"a=-~2", 4},
		{"a=2^-2", 5},
		{"a=-(2)", 5},
		{"a=-x", 4},
		{"a=f(1,-2)", 6},
		{"a=t[-1]", 5},
		{"a=-\"x\"", 4},
		{"?1", 2},
		{"? 1", 2},
		{"? -1", 2},
		{"?1+2", 4},
		{"?1,2", 3},
		{"a=\"hello world\"", 3},
		{"a=[[hello world]]", 3},
		{"if (true) a=1", 6},
		{"if (true) ?1", 5},
		{"if (true) a=1 ?2", 8},
		{"a=1 -- hi", 3},
		{"a=1 // hi", 3},
		{"a=1 --[[x]]", 3},
		{"a=1!=2", 5},
		{"a=1~=2", 5},
		{"a=\"x\"..\"y\"", 5},
		{"function f(a,b) return a+b end", 9},
		{"function t:m() return 1 end", 6},
		{"for i=1,2,3 do a=i end", 10},
		{"for k,v in pairs(t) do a=k end", 11},
		{"repeat a=1 until a==1", 8},
		{"a=1; ::l:: ; b=2", 7},
		{"::x:: goto x", 3},
		{"a=1\n-->8\nb=2", 6},
		{"a=\"abc", 3},
		{"a=[[abc", 3},
		{"a=0b2", 4},
		{"a=0x", 3},
		{"a=1e2", 4},
		{"a=1\x00b", 5},
		{"a=x-2", 5},
		{"a=\"x\"-2", 5},
		{"a=true-2", 5},
		{"a=false~2", 5},
		{"a=nil-2", 5},
		{"a=f()-2", 6},
		{"a=(1)-2", 6},
		{"a={1}-2", 6},
		{"a=t[1]-2", 7},
		{"a=t.x-2", 6},
		{"a=x~2", 5},
		{"a=t.x~2", 6},
		{"a=false-2", 5},
		{"a=...-2", 5},
		{"a=...~2", 5},
		{"a=f()~2", 6},
		{"a=\"x\"~2", 5},
		{"a=true~2", 5},
		{"a=nil~2", 5},
		{"a=(1)~2", 6},
		{"a={1}~2", 6},
		{"a=t[1]~2", 7},
		{"a=function() end-2", 6},
		{"a=function() end~2", 6},
		{"-1", 2},
		{"a=#-1", 5},
		{"a=@-1", 5},
		{"a=$-1", 5},
		{"a=%-1", 4},
		{"a=not -2", 4},
		{"a=1 and -2", 5},
		{"a=0 or -2", 5},
		{"a=\"x\"..-2", 6},
		{"for k in -1 do end", 6},
		{"do return -1 end", 3},
		{"f(-1)", 3},
		{"t={-1}", 4},
		{"a=t[-1]", 5},
		{"a=(-1)", 4},
		{"a=1,-2", 4},
		{"a,b=-1,-2", 5},
		{"a=-~2", 4},
		{"a=~-2", 4},
		{"if -1 then a=1 end", 6},
		{"--[[c\na=1", 3},
		{"--[[c\nx", 1},
		{"--[[c\nx]=]", 2},
		{"--[[c\nx]] y", 1},
		{"a=[=x\nb=1", 3},
		{"[=x y", 1},
		{"a=[=x]=] y", 3},
		{"a.local", 2},
		{"a:end", 2},
		{"a:local()", 3},
		{":local", 1},
		{"a>>-=1", 5},
		{"a>>+=1", 5},
		{"a>>*=1", 5},
		{"a>>/=1", 5},
		{"a>>%=1", 5},
		{"a>>\\=1", 5},
		{"a>>^=1", 5},
		{"a>>&=1", 5},
		{"a>>|=1", 5},
		{"a>>~=", 4},
		{"a>>!=", 4},
		{"a<<-=1", 5},
		{"a<<+=1", 5},
		{"a<<!=", 4},
		{"a<<~=", 4},
		{"a>>^^=1", 4},
		{"a>>==1", 4},
		{"a>><=1", 3},
		{"a<<==1", 4},
		{"a<<<=1", 4},
		{"a>>**1", 5},
		{"a>>++1", 5},
		{"a>>-1", 3},
		{"a>>..2", 4},
		{"a>>.5", 3},
		{"a>>)", 2},
		{"a>>b", 3},
		{"a>> -=1", 4},
	}
	for _, tc := range cases {
		if got := countTokens(tc.src); got != tc.want {
			t.Errorf("CountTokens(%q) = %d, want %d", tc.src, got, tc.want)
		}
	}
}

func TestCountCharsProbedRules(t *testing.T) {
	cases := []struct {
		src  string
		want int
	}{
		{"a=1", 3},
		{"a=1\nb=2", 7},
		{"a=1 -- hi", 9},
		{"a=1 // hi", 9},
		{"a=1 --[[x]]", 11},
		{"a=\"é\"", 6},
		{"a=\"♥\"", 5},
		{"-- é♥\na=1", 10},
		{"a=1\n-->8\nb=2", 12},
		{"a=1   ", 6},
		{"a\t=\t1", 5},
		{"\na=1", 4},
		{"a=1\n", 4},
		{"a=1\r\nb=2", 8},
		{"a=1\x00b", 5},
		{"\xe2\x99", 2},
		{"\xe2\x99\xa5", 1},
		{"\xf0\x9f\x98", 3},
		{"\xf0\x9f\x98\x90", 1},
	}
	for _, tc := range cases {
		if got := CountChars([]byte(tc.src)); got != tc.want {
			t.Errorf("CountChars(%q) = %d, want %d", tc.src, got, tc.want)
		}
	}
	if TokenLimit != 8192 || CharLimit != 65535 {
		t.Fatalf("limits = %d/%d", TokenLimit, CharLimit)
	}
}

func TestP8SCIIGlyphTableCountsOne(t *testing.T) {
	if len(p8sciiGlyphUTF8) != 157 {
		t.Fatalf("glyph table has %d entries, want 157 from PICO-8 chr(0..255)", len(p8sciiGlyphUTF8))
	}
	seen := make(map[string]bool)
	for _, seq := range p8sciiGlyphUTF8 {
		if len(seq) <= 1 {
			t.Errorf("glyph sequence %q is not multibyte", seq)
		}
		if seen[seq] {
			t.Errorf("duplicate glyph sequence %q", seq)
		}
		seen[seq] = true
		if got := CountChars([]byte(seq)); got != 1 {
			t.Errorf("CountChars(%q) = %d, want 1", seq, got)
		}
	}
}

func TestCountCharsTruncatedGlyphs(t *testing.T) {
	// A truncated multi-byte P8SCII prefix must count per byte, not as a glyph.
	cases := []struct {
		src  []byte
		want int
	}{
		{[]byte{0xe2, 0x99}, 2},
		{[]byte{0xe2, 0x99, 0xa5}, 1},
		{[]byte{0xf0, 0x9f, 0x98}, 3},
		{[]byte{0xe2, 0x9e, 0xa1}, 3},
		{[]byte{0xe2, 0x9e, 0xa1, 0xef, 0xb8}, 5},
		{[]byte{0xe2, 0x9e, 0xa1, 0xef, 0xb8, 0x8f}, 1},
	}
	for _, tc := range cases {
		if got := CountChars(tc.src); got != tc.want {
			t.Errorf("CountChars(% x) = %d, want %d", tc.src, got, tc.want)
		}
	}
}

func countCharsReference(src []byte) int {
	total := 0
	for i := 0; i < len(src); {
		matched := 0
		for _, seq := range p8sciiGlyphUTF8 {
			if len(src)-i >= len(seq) && string(src[i:i+len(seq)]) == seq {
				matched = len(seq)
				break
			}
		}
		if matched > 0 {
			i += matched
			total++
			continue
		}
		i++
		total++
	}
	return total
}

func TestCountCharsRangeAndContributions(t *testing.T) {
	src := []byte("a=-1 ?2")
	if got := CountCharsRange(src, source.Span{Start: 0, End: 4}); got != 4 {
		t.Fatalf("CountCharsRange = %d, want 4", got)
	}
	if got := CountCharsRange(src, source.Span{Start: 0, End: -1}); got != 0 {
		t.Fatalf("negative-end range = %d, want 0", got)
	}
	unicodeSrc := []byte("a♥b")
	rangeCases := []struct {
		sp   source.Span
		want int
	}{
		{source.Span{Start: 0, End: 4}, 2},
		{source.Span{Start: 1, End: 4}, 1},
		{source.Span{Start: 1, End: 3}, 2},
		{source.Span{Start: 0, End: 99}, 3},
		{source.Span{Start: 4, End: 1}, 0},
		{source.Span{Start: -3, End: 2}, 2},
	}
	for _, tc := range rangeCases {
		if got := CountCharsRange(unicodeSrc, tc.sp); got != tc.want {
			t.Errorf("CountCharsRange(%q, %+v) = %d, want %d", unicodeSrc, tc.sp, got, tc.want)
		}
	}
	tokens := lexer.Lex(src).Tokens
	res := CountTokens(tokens)
	if res.Total != 5 {
		t.Fatalf("total = %d, want 5", res.Total)
	}
	var sawFolded, sawZero bool
	var lastIdx = -1
	for _, c := range res.Contributions {
		if c.TokenIndex <= lastIdx {
			t.Fatalf("contributions not ordered: %+v", res.Contributions)
		}
		lastIdx = c.TokenIndex
		tok := tokens[c.TokenIndex]
		if tok.IsTrivia() {
			t.Fatalf("trivia included in contributions: %+v", c)
		}
		if c.Span != tok.Span {
			t.Fatalf("contribution span = %+v, want %+v", c.Span, tok.Span)
		}
		if tok.Text == "-" && c.Count == 0 {
			sawFolded = true
		}
		if tok.Text == " " {
			t.Fatalf("whitespace contribution present")
		}
		if c.Count == 0 && !tok.IsTrivia() {
			sawZero = true
		}
	}
	if !sawFolded || !sawZero {
		t.Fatalf("missing folded/zero contribution: folded=%v zero=%v", sawFolded, sawZero)
	}
	if got := CountTokens(lexer.Lex([]byte("--[[abc")).Tokens).Total; got != 0 {
		t.Fatalf("unterminated long comment tokens = %d, want 0", got)
	}
}

func seedCountingFuzz(f *testing.F) {
	f.Add([]byte("a=1"))
	f.Add([]byte("-1 ~2 a+=3 ?x"))
	f.Add([]byte("\xe2\x99"))
	f.Add([]byte("\xe2\x99\xa5"))
	f.Add([]byte("\xf0\x9f\x98"))
	for _, pattern := range []string{"../../testdata/counting/*/main.lua", "../../testdata/parser/*/main.lua"} {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			if data, err := os.ReadFile(path); err == nil {
				f.Add(data)
			}
		}
	}
}

func FuzzCountTokens(f *testing.F) {
	seedCountingFuzz(f)
	f.Fuzz(func(t *testing.T, src []byte) {
		toks := lexer.Lex(src).Tokens
		res := CountTokens(toks)
		if res.Total < 0 {
			t.Fatalf("negative token total %d", res.Total)
		}
		sum := 0
		for _, c := range res.Contributions {
			if c.Count < 0 {
				t.Fatalf("negative contribution %+v", c)
			}
			sum += c.Count
		}
		if sum != res.Total {
			t.Fatalf("contributions sum %d != total %d", sum, res.Total)
		}
	})
}

func FuzzCountChars(f *testing.F) {
	seedCountingFuzz(f)
	f.Fuzz(func(t *testing.T, src []byte) {
		got := CountChars(src)
		if got < 0 || got > len(src) {
			t.Fatalf("char count %d out of range for %d bytes", got, len(src))
		}
		if want := countCharsReference(src); got != want {
			t.Fatalf("CountChars(%q) = %d, want %d", src, got, want)
		}
		asciiOnly := true
		for _, b := range src {
			if b >= 0x80 {
				asciiOnly = false
				break
			}
		}
		if asciiOnly && got != len(src) {
			t.Fatalf("ASCII CountChars(%q) = %d, want %d", src, got, len(src))
		}
	})
}

func maxSizeCountingSource() []byte {
	var sb strings.Builder
	for i := 0; i < 1600; i++ {
		sb.WriteString("a=a+1\n")
	}
	sb.WriteString("-- ")
	sb.WriteString(strings.Repeat("x", 60000))
	return []byte(sb.String())
}

func BenchmarkCountTokensMaxCart(b *testing.B) {
	src := maxSizeCountingSource()
	tokens := lexer.Lex(src).Tokens
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = CountTokens(tokens)
	}
}

func BenchmarkCountCharsMaxCart(b *testing.B) {
	src := maxSizeCountingSource()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = CountChars(src)
	}
}
