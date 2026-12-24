package analysis

import (
	"fmt"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
)

func lintBenchSource() []byte {
	var b strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&b, "local function f%03d(a)\nlocal x=a+%d\nx=x+1\nprint(x)\nreturn x\nend\nf%03d(1)\n", i, i%7, i)
	}
	if b.Len() < 30000 {
		b.WriteString("--")
		b.WriteString(strings.Repeat("x", 30000-b.Len()-3))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func runLintBenchmark(b *testing.B, preset string) {
	data := lintBenchSource()
	cfg := config.Default()
	cfg.Lint.Preset = preset
	root := assembly.Root{Kind: assembly.RootStandalone, URI: "file:///tmp/lint_bench.lua", Path: "/tmp/lint_bench.lua", Data: data}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		unit := Analyze(root, nil, cfg)
		if unit == nil {
			b.Fatal("nil unit")
		}
		if preset != "off" && len(unit.Diagnostics) == 0 {
			b.Fatal("expected lint diagnostics")
		}
	}
}

func BenchmarkLintRecommendedMaxCart(b *testing.B) { runLintBenchmark(b, "recommended") }
func BenchmarkLintStrictMaxCart(b *testing.B)      { runLintBenchmark(b, "strict") }
func BenchmarkLintDisabled(b *testing.B)           { runLintBenchmark(b, "off") }
