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
	if len(p8sciiGlyphUTF8) == 0 {
		t.Fatal("empty glyph table")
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

func TestCountCharsRangeAndContributions(t *testing.T) {
	src := []byte("a=-1 ?2")
	if got := CountCharsRange(src, source.Span{Start: 0, End: 4}); got != 4 {
		t.Fatalf("CountCharsRange = %d, want 4", got)
	}
	if got := CountCharsRange(src, source.Span{Start: 0, End: -1}); got != 0 {
		t.Fatalf("negative-end range = %d, want 0", got)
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
		if got := CountChars(src); got < 0 {
			t.Fatalf("negative char count %d", got)
		}
	})
}

func BenchmarkCountMaxSize(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 1600; i++ {
		sb.WriteString("a=a+1\n")
	}
	sb.WriteString("-- ")
	sb.WriteString(strings.Repeat("x", 60000))
	src := []byte(sb.String())
	tokens := lexer.Lex(src).Tokens
	b.Run("Tokens", func(b *testing.B) {
		b.SetBytes(int64(len(src)))
		for i := 0; i < b.N; i++ {
			_ = CountTokens(tokens)
		}
	})
	b.Run("Chars", func(b *testing.B) {
		b.SetBytes(int64(len(src)))
		for i := 0; i < b.N; i++ {
			_ = CountChars(src)
		}
	})
}
