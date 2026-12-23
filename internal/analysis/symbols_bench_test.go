package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func buildMaxSymbolUnit(b *testing.B) (*Unit, string, int, int) {
	b.Helper()
	var sb strings.Builder
	// Fill near the 65,535-character budget with declarations the symbol pass
	// must scope and index.
	for i := 0; sb.Len() < 54000; i++ {
		sb.WriteString("function f")
		sb.WriteString(itoa(i))
		sb.WriteString("(a, b)\n  local t = {x = a, y = b}\n  return pr")
		sb.WriteString("\nend\n")
	}
	sb.WriteString("-- tail comment to approach max cart size\n")
	code := sb.String()
	uri := source.FileURI("/cart/main.lua")
	u := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: "/cart/main.lua", Data: []byte(code)}, assembly.OSResolver{}, config.Default())
	prefixOff := strings.Index(code, "return pr") + len("return pr")
	declOff := strings.LastIndex(code, "function f")
	if declOff >= 0 {
		declOff += len("function ")
	} else {
		declOff = 0
	}
	return u, uri, prefixOff, declOff
}

func BenchmarkCompletionMaxCart(b *testing.B) {
	u, uri, off, _ := buildMaxSymbolUnit(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := u.CompleteAt(uri, off)
		if res == nil {
			b.Fatal("nil completion")
		}
	}
}

func BenchmarkHoverMaxCart(b *testing.B) {
	u, uri, _, off := buildMaxSymbolUnit(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := u.HoverAt(uri, off)
		if res == nil {
			b.Fatal("nil hover")
		}
	}
}

func BenchmarkDefinitionMaxCart(b *testing.B) {
	u, uri, _, off := buildMaxSymbolUnit(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = u.DefinitionsAt(uri, off)
	}
}
