package analysis

import (
	"path/filepath"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func analyzeLua(t *testing.T, code string) (*Unit, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.lua")
	uri := source.FileURI(path)
	u := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: path, Data: []byte(code)}, assembly.OSResolver{}, config.Default())
	return u, uri
}

func TestSemanticTokensBasicClassificationAndDirectives(t *testing.T) {
	code := `---@class Player
---@field hp number
local p = {hp = 1}
local x = p.hp
print(x)
::loop::
goto loop
`
	u, uri := analyzeLua(t, code)
	toks := u.SemanticTokensFor(uri)
	if len(toks) == 0 {
		t.Fatal("no semantic tokens")
	}
	find := func(start int) *SemanticToken {
		for i := range toks {
			if toks[i].Span.Start == start {
				return &toks[i]
			}
		}
		return nil
	}
	classOff := len("---@class ")
	if tok := find(classOff); tok == nil || tok.Type != "class" || len(tok.Modifiers) == 0 {
		t.Fatalf("class token = %+v", tok)
	}
	if tok := find(0); tok == nil || tok.Type != "comment" || len(tok.Modifiers) != 1 || tok.Modifiers[0] != "documentation" {
		t.Fatalf("doc base token = %+v", tok)
	}
	printOff := len(code) - len("print(x)\n::loop::\ngoto loop\n")
	if tok := find(printOff); tok == nil || tok.Type != "function" || len(tok.Modifiers) == 0 || tok.Modifiers[0] != "defaultLibrary" {
		t.Fatalf("print token = %+v", tok)
	}
	labelOff := printOff + len("print(x)\n::")
	if tok := find(labelOff); tok == nil || tok.Type != "label" {
		t.Fatalf("label token = %+v", tok)
	}
	gotoLabelOff := printOff + len("print(x)\n::loop::\ngoto ")
	if tok := find(gotoLabelOff); tok == nil || tok.Type != "label" {
		t.Fatalf("goto label token = %+v", tok)
	}

	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x=1\n"
	dir := t.TempDir()
	cartPath := filepath.Join(dir, "main.p8")
	cartURI := source.FileURI(cartPath)
	cu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: cartPath, Data: []byte(cartText)}, assembly.OSResolver{}, config.Default())
	ctoks := cu.SemanticTokensFor(cartURI)
	for _, tok := range ctoks {
		if tok.Type == "macro" || tok.Type == "string" {
			if tok.Span.Start < 0 || tok.Span.End > len(cartText) {
				t.Fatalf("bad directive token span %+v", tok)
			}
		}
	}
	foundMacro := false
	for _, tok := range ctoks {
		if tok.Type == "macro" {
			foundMacro = true
		}
	}
	if !foundMacro {
		t.Fatalf("missing macro directive token: %+v", ctoks)
	}
}

func TestFoldingRangesBlocksLongTokensCartAndRegions(t *testing.T) {
	code := `-- #region sample
function f()
  if true then
    local s = [[a
b]]
  end
end
-- #endregion
-- #region unmatched
local x = 1
`
	u, uri := analyzeLua(t, code)
	ranges := u.FoldingRangesFor(uri)
	has := func(start, end int, kind string) bool {
		for _, r := range ranges {
			if r.StartLine == start && r.EndLine == end && r.Kind == kind {
				return true
			}
		}
		return false
	}
	if !has(1, 5, "region") { // function body lines 2..5? close end line6 -> end5
		t.Fatalf("function fold missing: %+v", ranges)
	}
	if !has(2, 4, "region") {
		t.Fatalf("if fold missing: %+v", ranges)
	}
	if !has(3, 4, "comment") {
		t.Fatalf("long string fold missing: %+v", ranges)
	}
	if !has(0, 6, "region") {
		t.Fatalf("matched #region fold missing: %+v", ranges)
	}
	if !has(8, 9, "region") {
		t.Fatalf("unmatched #region fold missing: %+v", ranges)
	}

	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a=1\nlocal b=2\n-->8\nlocal c=3\n__gfx__\n00\n"
	dir := t.TempDir()
	cartPath := filepath.Join(dir, "main.p8")
	cartURI := source.FileURI(cartPath)
	cu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: cartPath, Data: []byte(cartText)}, assembly.OSResolver{}, config.Default())
	cranges := cu.FoldingRangesFor(cartURI)
	hasRange := func(start, end int, kind string) bool {
		for _, r := range cranges {
			if r.StartLine == start && r.EndLine == end && r.Kind == kind {
				return true
			}
		}
		return false
	}
	if !hasRange(3, 4, "region") || !hasRange(5, 6, "region") {
		t.Fatalf("tab folds = %+v", cranges)
	}
	if !hasRange(2, 6, "region") || !hasRange(7, 8, "region") {
		t.Fatalf("cart section folds missing: %+v", cranges)
	}
}

func TestInlayHintsTypesAndParameters(t *testing.T) {
	code := `local x = 1
local y = "hi"
---@type number
local annotated = 1
local function add(a, b)
  return a + b
end
add(x, 4)
for i = 1, 3 do
end
`
	u, uri := analyzeLua(t, code)
	cfg := config.Default().InlayHints
	hints := u.InlayHintsFor(uri, cfg)
	has := func(label, kind string) bool {
		for _, h := range hints {
			if h.Label == label && h.Kind == kind {
				return true
			}
		}
		return false
	}
	if !has(": number", "type") || !has(": string", "type") {
		t.Fatalf("type hints = %+v", hints)
	}
	if len(hints) < 4 {
		t.Fatalf("too few hints: %+v", hints)
	}
	// Parameter hints for add(x, 4): names a: and b:
	if !has("a:", "parameter") || !has("b:", "parameter") {
		t.Fatalf("parameter hints = %+v", hints)
	}
	// Disable toggles.
	off := config.InlayHintsConfig{Types: false, ParameterNames: false}
	if got := u.InlayHintsFor(uri, off); len(got) != 0 {
		t.Fatalf("disabled hints = %+v", got)
	}
}
