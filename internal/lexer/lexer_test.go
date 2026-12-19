package lexer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLexLossless(t *testing.T) {
	inputs := [][]byte{
		nil,
		[]byte(""),
		[]byte("a=1"),
		[]byte("-- comment\r\nlocal x = 0x11.4000 --[[ long ]]\nprint(\"hi\")\n"),
		[]byte("// c++ comment\n?1\n-->8\n-- doc\n"),
		[]byte("a \xff\x80b = \"é♥\"\x00"),
		[]byte("if (a!=b) a+=1 while(false);"),
	}
	for _, src := range inputs {
		res := Lex(src)
		var got []byte
		last := 0
		for _, tok := range res.Tokens {
			if tok.Span.Start != last {
				t.Fatalf("Lex(%q): token gap/overlap at %d (last %d, token %+v)", src, tok.Span.Start, last, tok)
			}
			if tok.Span.End < tok.Span.Start {
				t.Fatalf("Lex(%q): reversed span %+v", src, tok.Span)
			}
			if tok.Text != string(src[tok.Span.Start:tok.Span.End]) {
				t.Fatalf("Lex(%q): token text %q != slice %q", src, tok.Text, src[tok.Span.Start:tok.Span.End])
			}
			got = append(got, src[tok.Span.Start:tok.Span.End]...)
			last = tok.Span.End
		}
		if last != len(src) {
			t.Fatalf("Lex(%q): last token end = %d, want %d", src, last, len(src))
		}
		if !bytes.Equal(got, src) {
			t.Fatalf("Lex(%q): reconstructed %q", src, got)
		}
	}
}

func TestLexTokens(t *testing.T) {
	src := []byte("local x = 0x11.4000 -- hi\r\n--- doc\n// c\n?1\n-->8\n")
	res := Lex(src)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
	}
	var sig []Token
	for _, tok := range res.Tokens {
		if !tok.IsTrivia() {
			sig = append(sig, tok)
		}
	}
	var texts []string
	for _, tok := range sig {
		texts = append(texts, tok.Text)
	}
	want := []string{"local", "x", "=", "0x11.4000", "?", "1"}
	if strings.Join(texts, " ") != strings.Join(want, " ") {
		t.Fatalf("significant tokens = %v, want %v", texts, want)
	}
	var docs int
	for _, tok := range res.Tokens {
		if tok.Doc {
			docs++
		}
	}
	if docs != 1 {
		t.Fatalf("doc comments = %d, want 1", docs)
	}
}

func TestLexMaximalMunchOperators(t *testing.T) {
	src := []byte("+= -= *= /= %= \\= ^= ..= &= |= ^^= <<= >>= >>>= <<>= >><= == ~= != <= >= < > << >> >>> <<> >>< ^^ # ... :: .. // x")
	res := Lex(src)
	var got []string
	for _, tok := range res.Tokens {
		if tok.Kind == TokenOperator || tok.Kind == TokenLineComment {
			got = append(got, tok.Text)
		}
	}
	// // starts a line comment and consumes the rest of the line.
	want := []string{"+=", "-=", "*=", "/=", "%=", "\\=", "^=", "..=", "&=", "|=", "^^=", "<<=", ">>=", ">>>=", "<<>=", ">><=", "==", "~=", "!=", "<=", ">=", "<", ">", "<<", ">>", ">>>", "<<>", ">><", "^^", "#", "...", "::", "..", "// x"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("operators = %v, want %v", got, want)
	}
}

func TestLexDocCommentRule(t *testing.T) {
	src := []byte("---- separator\n--- doc comment\n-- normal\n")
	res := Lex(src)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", res.Diagnostics)
	}
	var docs []string
	for _, tok := range res.Tokens {
		if tok.Kind == TokenLineComment && tok.Doc {
			docs = append(docs, tok.Text)
		}
	}
	if len(docs) != 1 || docs[0] != "--- doc comment" {
		t.Fatalf("doc comments = %q, want only '--- doc comment'", docs)
	}
}

func TestLexBareCRNewlines(t *testing.T) {
	src := []byte("a=1\rb=2\r")
	res := Lex(src)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", res.Diagnostics)
	}
	var newlines []string
	var joined []byte
	for _, tok := range res.Tokens {
		if tok.Kind == TokenNewline {
			newlines = append(newlines, tok.Text)
		}
		joined = append(joined, tok.Text...)
	}
	if strings.Join(newlines, "|") != "\r|\r" {
		t.Fatalf("newline tokens = %q, want two bare CRs", newlines)
	}
	if !bytes.Equal(joined, src) {
		t.Fatalf("reconstructed %q, want %q", joined, src)
	}
}

func TestLexNumbersAndStrings(t *testing.T) {
	src := []byte("0x11.4000 0b1001.1 .5 1. 1..2 0b2 0x a=1b=2 \"a\\\"b\" [[x]]")
	res := Lex(src)
	var nums []Token
	for _, tok := range res.Tokens {
		if tok.Kind == TokenNumber {
			nums = append(nums, tok)
		}
	}
	wantTexts := []string{"0x11.4000", "0b1001.1", ".5", "1.", "1..2", "0b", "2", "0x", "1", "2"}
	if len(nums) != len(wantTexts) {
		t.Fatalf("number tokens = %+v, want texts %v", nums, wantTexts)
	}
	for i, tok := range nums {
		if tok.Text != wantTexts[i] {
			t.Errorf("number[%d] = %q, want %q", i, tok.Text, wantTexts[i])
		}
	}
	if len(res.Diagnostics) < 3 {
		t.Fatalf("expected malformed number diagnostics, got %+v", res.Diagnostics)
	}
}

func TestLexUnterminatedAndInvalid(t *testing.T) {
	cases := []string{
		"a=\"abc",
		"a=[[abc",
		"--[[abc",
		"a=\"bad\\q\"",
		"a=\"\\256\"",
		"a=\"\\999\"",
		"a=[=x",
		"a=\x00",
	}
	for _, src := range cases {
		res := Lex([]byte(src))
		if len(res.Diagnostics) == 0 {
			t.Fatalf("Lex(%q): expected diagnostic", src)
		}
		var got []byte
		for _, tok := range res.Tokens {
			got = append(got, tok.Text...)
		}
		if string(got) != src {
			t.Fatalf("Lex(%q): lossless reconstruction %q", src, got)
		}
	}
}

func TestLexUnmatchedLongCommentFallback(t *testing.T) {
	src := []byte("--[[c\na=1")
	res := Lex(src)
	if len(res.Diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want 1 unfinished long comment", res.Diagnostics)
	}
	var sig []Token
	var joined []byte
	for _, tok := range res.Tokens {
		joined = append(joined, tok.Text...)
		if !tok.IsTrivia() {
			sig = append(sig, tok)
		}
	}
	if string(joined) != string(src) {
		t.Fatalf("lossless reconstruction = %q, want %q", joined, src)
	}
	if len(sig) != 3 || sig[0].Text != "a" || sig[1].Text != "=" || sig[2].Text != "1" {
		t.Fatalf("significant tokens = %+v, want a = 1", sig)
	}
	closed := Lex([]byte("--[[c\nx]] y"))
	if len(closed.Diagnostics) != 0 {
		t.Fatalf("closed long comment diagnostics = %+v, want none", closed.Diagnostics)
	}
	foundY := false
	for _, tok := range closed.Tokens {
		if !tok.IsTrivia() && tok.Kind == TokenIdentifier && tok.Text == "y" {
			foundY = true
		}
	}
	if !foundY {
		t.Fatalf("closed long comment lost following token y: %+v", closed.Tokens)
	}
}

func TestLexHexStopsBeforeFollowingIdentifier(t *testing.T) {
	src := []byte("0x11b=2 0x11g=2 a=1b=2")
	res := Lex(src)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", res.Diagnostics)
	}
	var sig []Token
	for _, tok := range res.Tokens {
		if !tok.IsTrivia() {
			sig = append(sig, tok)
		}
	}
	want := []struct {
		kind  TokenKind
		text  string
		start int
		end   int
	}{
		{TokenNumber, "0x11b", 0, 5},
		{TokenOperator, "=", 5, 6},
		{TokenNumber, "2", 6, 7},
		{TokenNumber, "0x11", 8, 12},
		{TokenIdentifier, "g", 12, 13},
		{TokenOperator, "=", 13, 14},
		{TokenNumber, "2", 14, 15},
		{TokenIdentifier, "a", 16, 17},
		{TokenOperator, "=", 17, 18},
		{TokenNumber, "1", 18, 19},
		{TokenIdentifier, "b", 19, 20},
		{TokenOperator, "=", 20, 21},
		{TokenNumber, "2", 21, 22},
	}
	if len(sig) != len(want) {
		t.Fatalf("significant tokens = %+v, want %d tokens", sig, len(want))
	}
	for i, w := range want {
		if sig[i].Kind != w.kind || sig[i].Text != w.text || sig[i].Span.Start != w.start || sig[i].Span.End != w.end {
			t.Errorf("token[%d] = {%s %q %d..%d}, want {%s %q %d..%d}",
				i, sig[i].Kind, sig[i].Text, sig[i].Span.Start, sig[i].Span.End, w.kind, w.text, w.start, w.end)
		}
	}
}

func TestLexInvalidEscapeMarksTokenInvalid(t *testing.T) {
	for _, src := range []string{"a=\"bad\\q\"", "a=\"\\256\"", "a=\"abc"} {
		res := Lex([]byte(src))
		if len(res.Diagnostics) == 0 {
			t.Fatalf("Lex(%q): no diagnostic", src)
		}
		foundInvalidString := false
		for _, tok := range res.Tokens {
			if tok.Kind == TokenString && tok.Invalid {
				foundInvalidString = true
			}
		}
		if !foundInvalidString {
			t.Errorf("Lex(%q): no Invalid string token: %+v", src, res.Tokens)
		}
	}
}

func TestLexMalformedBasedNumbers(t *testing.T) {
	for _, text := range []string{"0x1.2.3", "0b1.0.1"} {
		src := []byte("x=" + text)
		res := Lex(src)
		if len(res.Diagnostics) != 1 {
			t.Fatalf("Lex(%q) diagnostics = %+v, want 1", src, res.Diagnostics)
		}
		found := false
		for _, tok := range res.Tokens {
			if tok.Kind == TokenNumber {
				found = true
				if !tok.Invalid || tok.Text != text || tok.Span != (source.Span{Start: 2, End: len(src)}) {
					t.Fatalf("Lex(%q) number token = %+v", src, tok)
				}
			}
		}
		if !found {
			t.Fatalf("Lex(%q): no number token", src)
		}
	}
}

func TestLexShortStringEdges(t *testing.T) {
	t.Run("newline terminates", func(t *testing.T) {
		src := []byte("a=\"abc\nb=2")
		res := Lex(src)
		if len(res.Diagnostics) != 1 {
			t.Fatalf("diagnostics = %+v, want 1", res.Diagnostics)
		}
		var str *Token
		for i := range res.Tokens {
			if res.Tokens[i].Kind == TokenString {
				str = &res.Tokens[i]
			}
		}
		if str == nil || str.Text != "\"abc" || !str.Invalid || str.Span != (source.Span{Start: 2, End: 6}) {
			t.Fatalf("string token = %+v", str)
		}
		// The newline must remain a separate token and b=2 must still lex.
		sawNewline, sawB := false, false
		for _, tok := range res.Tokens {
			if tok.Kind == TokenNewline {
				sawNewline = true
			}
			if tok.Kind == TokenIdentifier && tok.Text == "b" {
				sawB = true
			}
		}
		if !sawNewline || !sawB {
			t.Fatalf("tokens = %+v, want newline and b identifier", res.Tokens)
		}
	})
	t.Run("crlf terminates", func(t *testing.T) {
		src := []byte("a=\"abc\r\nb=2")
		res := Lex(src)
		if len(res.Diagnostics) != 1 {
			t.Fatalf("diagnostics = %+v, want 1", res.Diagnostics)
		}
		for _, tok := range res.Tokens {
			if tok.Kind == TokenString && (tok.Text != "\"abc" || tok.Span != (source.Span{Start: 2, End: 6}) || !tok.Invalid) {
				t.Fatalf("string token = %+v", tok)
			}
			if tok.Kind == TokenNewline && tok.Text != "\r\n" {
				t.Fatalf("newline token = %+v, want \r\n", tok)
			}
		}
	})
	t.Run("backslash before eof", func(t *testing.T) {
		src := []byte("a=\"abc\\")
		res := Lex(src)
		if len(res.Diagnostics) != 1 {
			t.Fatalf("diagnostics = %+v, want 1", res.Diagnostics)
		}
		found := false
		for _, tok := range res.Tokens {
			if tok.Kind == TokenString {
				found = true
				if tok.Span != (source.Span{Start: 2, End: len(src)}) || tok.Text != "\"abc\\" || !tok.Invalid {
					t.Fatalf("string token = %+v", tok)
				}
			}
		}
		if !found {
			t.Fatalf("no string token in %+v", res.Tokens)
		}
	})
	t.Run("escaped newline", func(t *testing.T) {
		for _, src := range [][]byte{
			[]byte("a=\"x\\\ny\""),
			[]byte("a=\"x\\\r\ny\""),
		} {
			res := Lex(src)
			if len(res.Diagnostics) != 0 {
				t.Fatalf("Lex(%q) diagnostics = %+v, want none", src, res.Diagnostics)
			}
			found := false
			for _, tok := range res.Tokens {
				if tok.Kind == TokenString {
					found = true
					if tok.Invalid || tok.Span != (source.Span{Start: 2, End: len(src)}) {
						t.Fatalf("Lex(%q) string token = %+v", src, tok)
					}
				}
			}
			if !found {
				t.Fatalf("Lex(%q): no string token", src)
			}
		}
	})
	t.Run("z escape skips whitespace", func(t *testing.T) {
		for _, src := range [][]byte{
			[]byte("a=\"x\\z \t\n\r\n  y\""),
			[]byte("a=\"x\\z\ry\""),
			[]byte("a=\"x\\z\vy\""),
		} {
			res := Lex(src)
			if len(res.Diagnostics) != 0 {
				t.Fatalf("Lex(%q) diagnostics = %+v, want none", src, res.Diagnostics)
			}
			found := false
			for _, tok := range res.Tokens {
				if tok.Kind == TokenString {
					found = true
					if tok.Invalid || tok.Span != (source.Span{Start: 2, End: len(src)}) || tok.Text != string(src[2:]) {
						t.Fatalf("Lex(%q) string token = %+v", src, tok)
					}
				}
			}
			if !found {
				t.Fatalf("Lex(%q): no string token", src)
			}
		}
		src := []byte("a=\"x\\z")
		res := Lex(src)
		if len(res.Diagnostics) != 1 {
			t.Fatalf("Lex(%q) diagnostics = %+v, want 1", src, res.Diagnostics)
		}
		found := false
		for _, tok := range res.Tokens {
			if tok.Kind == TokenString {
				found = true
				if !tok.Invalid || tok.Span != (source.Span{Start: 2, End: len(src)}) {
					t.Fatalf("Lex(%q) string token = %+v", src, tok)
				}
			}
		}
		if !found {
			t.Fatalf("Lex(%q): no string token", src)
		}
	})
	t.Run("malformed hex escape", func(t *testing.T) {
		for _, src := range [][]byte{[]byte("a=\"\\x4\""), []byte("a=\"\\xZZ\"")} {
			res := Lex(src)
			if len(res.Diagnostics) != 1 {
				t.Fatalf("Lex(%q) diagnostics = %+v, want 1", src, res.Diagnostics)
			}
			found := false
			for _, tok := range res.Tokens {
				if tok.Kind == TokenString {
					found = true
					if !tok.Invalid {
						t.Fatalf("Lex(%q) string token not invalid: %+v", src, tok)
					}
				}
			}
			if !found {
				t.Fatalf("Lex(%q): no string token", src)
			}
		}
	})
}

func TestLexerKeywordAndKindAPIs(t *testing.T) {
	want := []string{
		"and", "break", "do", "else", "elseif", "end", "false", "for",
		"function", "goto", "if", "in", "local", "nil", "not", "or",
		"repeat", "return", "then", "true", "until", "while",
	}
	got := Keywords()
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("Keywords() = %v, want %v", got, want)
	}
	if len(got) != len(want) {
		t.Fatalf("Keywords() len = %d, want %d", len(got), len(want))
	}
	for i, kw := range got {
		if !IsKeyword(kw) {
			t.Errorf("IsKeyword(%q) = false for listed keyword", kw)
		}
		if i > 0 && got[i-1] >= kw {
			t.Errorf("Keywords() not strictly sorted: %q before %q", got[i-1], kw)
		}
	}
	for _, notKw := range []string{"", "IF", "Then", "foo", "end2", "goto "} {
		if IsKeyword(notKw) {
			t.Errorf("IsKeyword(%q) = true", notKw)
		}
	}
	kindNames := []string{
		"eof", "whitespace", "newline", "line_comment", "long_comment",
		"identifier", "keyword", "number", "string", "long_string",
		"operator", "question", "error",
	}
	for i, name := range kindNames {
		if got := TokenKind(i).String(); got != name {
			t.Errorf("TokenKind(%d).String() = %q, want %q", i, got, name)
		}
	}
	if got := TokenKind(999).String(); got != "unknown" {
		t.Errorf("TokenKind(999).String() = %q, want unknown", got)
	}
}

func FuzzLexer(f *testing.F) {
	seeds := []string{"", "a=1", "-- c\nprint(\"hi\")", "if (true) ?1", "0x11.4000", "\xff\x80\x00"}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	for _, pattern := range []string{"../../testdata/counting/*/main.lua", "../../testdata/parser/*/main.lua"} {
		paths, _ := filepath.Glob(pattern)
		for _, path := range paths {
			if data, err := os.ReadFile(path); err == nil {
				f.Add(data)
			}
		}
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		res := Lex(src)
		total := 0
		for _, tok := range res.Tokens {
			if tok.Kind.IsTrivia() && tok.Invalid && tok.Kind == TokenLongComment {
				// invalid long comments are still trivia and may span to EOF
			}
			if tok.Span.Start != total {
				t.Fatalf("token gap at %d (want %d)", tok.Span.Start, total)
			}
			total = tok.Span.End
		}
		if total != len(src) {
			t.Fatalf("coverage ends at %d, want %d", total, len(src))
		}
	})
}

func maxSizeSource() []byte {
	var sb strings.Builder
	for i := 0; i < 1600; i++ {
		sb.WriteString("a=a+1\n")
	}
	sb.WriteString("-- ")
	sb.WriteString(strings.Repeat("x", 60000))
	return []byte(sb.String())
}

func BenchmarkLexMaxSize(b *testing.B) {
	src := maxSizeSource()
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Lex(src)
	}
}
