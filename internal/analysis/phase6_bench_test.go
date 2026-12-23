package analysis

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func phase6BenchUnit(b *testing.B) (*Unit, string) {
	b.Helper()
	var code strings.Builder
	code.WriteString("---@class BenchObj\n---@field hp number\n")
	code.WriteString("-- #region generated\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&code, "local function f%03d(x)\n  local y = x + %d\n  return y\nend\nlocal v%03d = f%03d(%d)\n", i, i%7, i, i, i)
	}
	code.WriteString("-- #endregion\n")
	if rem := 65000 - code.Len(); rem > 8 {
		code.WriteString("--[[")
		code.WriteString(strings.Repeat("z", rem-8))
		code.WriteString("]]\n")
	}
	dir := b.TempDir()
	path := filepath.Join(dir, "bench.p8")
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code.String()
	uri := source.FileURI(path)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: path, Data: []byte(cart)}, assembly.OSResolver{}, config.Default())
	if u == nil || u.Tree == nil {
		b.Fatal("failed to analyze max cart")
	}
	return u, uri
}

func BenchmarkSemanticTokensMaxCart(b *testing.B) {
	u, uri := phase6BenchUnit(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		toks := u.SemanticTokensFor(uri)
		if len(toks) == 0 {
			b.Fatal("no semantic tokens")
		}
	}
}

func BenchmarkInlayHintsMaxCart(b *testing.B) {
	u, uri := phase6BenchUnit(b)
	cfg := config.Default().InlayHints
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hints := u.InlayHintsFor(uri, cfg)
		if len(hints) == 0 {
			b.Fatal("no inlay hints")
		}
	}
}

func BenchmarkPhase6FoldingRanges(b *testing.B) {
	u, uri := phase6BenchUnit(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ranges := u.FoldingRangesFor(uri)
		if len(ranges) == 0 {
			b.Fatal("no folding ranges")
		}
	}
}
