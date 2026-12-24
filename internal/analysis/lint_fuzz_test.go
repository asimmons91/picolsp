package analysis

import (
	"sort"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/parser"
)

func applyFuzzEdits(src []byte, edits []lint.Edit) ([]byte, bool) {
	if len(edits) == 0 {
		return src, false
	}
	sorted := append([]lint.Edit(nil), edits...)
	for _, e := range sorted {
		if e.Span.Start < 0 || e.Span.End < e.Span.Start || e.Span.End > len(src) {
			return nil, false
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Span.Start < sorted[j].Span.Start })
	pos := 0
	for _, e := range sorted {
		if e.Span.Start < pos {
			return nil, false
		}
		pos = e.Span.End
	}
	out := make([]byte, 0, len(src))
	pos = 0
	for _, e := range sorted {
		out = append(out, src[pos:e.Span.Start]...)
		out = append(out, e.NewText...)
		pos = e.Span.End
	}
	out = append(out, src[pos:]...)
	return out, true
}

func FuzzLintQuickFixes(f *testing.F) {
	seeds := []string{
		"local x=1\nprint(x)\n",
		"local x=1\nx=x+1\nprint(x)\n",
		"local t={}\nlocal v=1\nt[#t+1]=v\nprint(t,v)\n",
		"local s='a\\\"b'\nprint(s)\n",
		"function _update() end\nfunction _update60() end\n",
		"local a,b,c=1\nprint(a,b,c)\n",
		"local t={a=1,['a']=2,[-1]=1,[- 1]=2}\nprint(t)\n",
		"local x=1\nif (x) print(1)\nif x then return end print(2)\n",
		"---@diagnostic disable-next-line: print-shorthand\nprint(1)\n",
		"local function f(x)\nx = function() return 1 end\nend\nprint(f)\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s), false)
		f.Add([]byte(s), true)
	}
	f.Fuzz(func(t *testing.T, src []byte, strict bool) {
		if len(src) > 16*1024 {
			t.Skip()
		}
		cfg := config.Default()
		if strict {
			cfg.Lint.Preset = "strict"
		} else {
			cfg.Lint.Preset = "recommended"
		}
		uri := "file:///tmp/fuzz_lint.lua"
		unit := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: "/tmp/fuzz_lint.lua", Data: src}, nil, cfg)
		origTree := parser.Parse(src)
		for _, d := range unit.Diagnostics {
			if d.Span.Start < 0 || d.Span.End < d.Span.Start || d.Span.End > len(src) {
				t.Fatalf("diagnostic %s span out of bounds: %+v (len=%d)", d.Code, d.Span, len(src))
			}
			if d.Fix == nil {
				continue
			}
			if d.Fix.Title == "" || len(d.Fix.Edits) == 0 {
				t.Fatalf("diagnostic %s has invalid fix: %+v", d.Code, d.Fix)
			}
			var edits []lint.Edit
			for _, e := range d.Fix.Edits {
				if e.URI == uri {
					edits = append(edits, e)
				}
			}
			if len(edits) != len(d.Fix.Edits) {
				continue
			}
			rewritten, ok := applyFuzzEdits(src, edits)
			if !ok {
				t.Fatalf("diagnostic %s fix edits are out of bounds or overlap: %+v", d.Code, d.Fix.Edits)
			}
			if len(origTree.Diagnostics) == 0 {
				if after := parser.Parse(rewritten); len(after.Diagnostics) > 0 {
					t.Fatalf("diagnostic %s fix introduced syntax errors: %v\nsource=%q", d.Code, after.Diagnostics, src)
				}
			}
		}
		for fixURI, fix := range unit.LintFixAll {
			if fix == nil || len(fix.Edits) == 0 {
				continue
			}
			if len(fix.EditDeltas) != len(fix.Edits) {
				t.Fatalf("fixAll %s edit delta count = %d, edits = %d", fixURI, len(fix.EditDeltas), len(fix.Edits))
			}
			if _, ok := applyFuzzEdits(src, fix.Edits); !ok {
				t.Fatalf("fixAll %s edits are invalid: %+v", fixURI, fix.Edits)
			}
		}
	})
}
