package analysis

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func tokenByText(t *testing.T, toks []SemanticToken, code, text string, nth int) SemanticToken {
	t.Helper()
	n := 0
	for _, tok := range toks {
		if tok.Span.Start >= 0 && tok.Span.End <= len(code) && code[tok.Span.Start:tok.Span.End] == text {
			if n == nth {
				return tok
			}
			n++
		}
	}
	t.Fatalf("token %q[%d] not found in %+v", text, nth, toks)
	return SemanticToken{}
}

func TestSemanticLegendAndClassificationTable(t *testing.T) {
	wantTypes := []string{"keyword", "comment", "string", "number", "operator", "function", "method", "variable", "parameter", "property", "type", "class", "enum", "enumMember", "typeParameter", "label", "macro"}
	wantMods := []string{"declaration", "defaultLibrary", "deprecated", "documentation"}
	if !reflect.DeepEqual(SemanticTokenTypes, wantTypes) {
		t.Fatalf("types = %v", SemanticTokenTypes)
	}
	if !reflect.DeepEqual(SemanticTokenModifiers, wantMods) {
		t.Fatalf("mods = %v", SemanticTokenModifiers)
	}
	code := `---@generic T: Base
---@param x T
---@return T
local function id(x) return x end
---@class Base
---@field hp number
---@class Child : Base
---@field item Child
---@alias Mode "a"|"b"
---@enum State
---@field idle number
State = {idle = 0}
---@type State
local s
local cur = State.idle
local v = s.idle
local q = {anon = 2}
local f = function() end
---@deprecated old
local function old() end
print(id(cur), old())
local t = {hp = 1}
local h = t.hp
function Base:heal(amount)
  self.hp = self.hp + amount
end
local b = t
b:heal(1)
?cur
::again::
goto again
--- plain doc
---- not doc
--[[ long comment ]]
// slash comment
local st = 0x1.8
`
	u, uri := analyzeLua(t, code)
	toks := u.SemanticTokensFor(uri)
	if len(toks) == 0 {
		t.Fatal("no semantic tokens")
	}
	check := func(text string, nth int, typ string, mods ...string) {
		t.Helper()
		tok := tokenByText(t, toks, code, text, nth)
		if tok.Type != typ {
			t.Errorf("%q[%d] type = %q, want %q (token %+v)", text, nth, tok.Type, typ, tok)
		}
		if len(mods) == 0 {
			if len(tok.Modifiers) != 0 {
				t.Errorf("%q[%d] mods = %v, want none", text, nth, tok.Modifiers)
			}
			return
		}
		if !reflect.DeepEqual(tok.Modifiers, mods) {
			t.Errorf("%q[%d] mods = %v, want %v", text, nth, tok.Modifiers, mods)
		}
	}
	check("---", 0, "comment", "documentation")
	check("@generic", 0, "keyword", "documentation")
	check("T", 0, "typeParameter", "declaration", "documentation")
	check("Base", 0, "class", "documentation") // generic constraint use
	check("@param", 0, "keyword", "documentation")
	check("T", 1, "typeParameter", "documentation")
	check("@return", 0, "keyword", "documentation")
	check("T", 2, "typeParameter", "documentation")
	check("id", 0, "function", "declaration")
	check("local", 0, "keyword")
	check("x", 0, "parameter", "declaration")
	check("Base", 1, "class", "declaration", "documentation")
	check("Child", 0, "class", "declaration", "documentation")
	check("Base", 2, "class", "documentation")
	check("Child", 1, "class", "documentation")
	check("Mode", 0, "type", "declaration", "documentation")
	check("State", 0, "enum", "declaration", "documentation")
	check("State", 1, "variable", "declaration")
	check("idle", 0, "property", "declaration")
	check("s", 0, "variable", "declaration")
	check("cur", 0, "variable", "declaration")
	check("State", 2, "enum", "documentation")
	check("State", 3, "variable")
	check("idle", 1, "enumMember")
	check("v", 0, "variable", "declaration")
	check("s", 1, "variable")
	check("idle", 2, "enumMember")
	check("q", 0, "variable", "declaration")
	check("anon", 0, "property", "declaration")
	check("f", 0, "function", "declaration")
	check("old", 0, "function", "declaration", "deprecated")
	check("print", 0, "function", "defaultLibrary")
	check("id", 1, "function")
	check("old", 1, "function", "deprecated")
	check("t", 0, "variable", "declaration")
	check("hp", 0, "property", "declaration")
	check("h", 0, "variable", "declaration")
	check("hp", 1, "property")
	check("heal", 0, "method", "declaration")
	check("amount", 0, "parameter", "declaration")
	check("self", 0, "parameter")
	if tok := tokenByText(t, toks, code, "hp", 2); tok.Type != "property" {
		t.Errorf("hp[2] type = %q", tok.Type)
	}
	check("b", 0, "variable", "declaration")
	check("heal", 1, "method")
	check("?", 0, "keyword")
	check("::", 0, "operator")
	check("again", 0, "label")
	check("again", 1, "label")
	commentLine := func(lineText string) SemanticToken {
		t.Helper()
		idx := strings.Index(code, lineText)
		if idx < 0 {
			t.Fatalf("comment line %q missing", lineText)
		}
		for _, tok := range toks {
			if tok.Span.Start == idx {
				return tok
			}
		}
		t.Fatalf("no token starts comment line %q (all=%+v)", lineText, toks)
		return SemanticToken{}
	}
	if tok := commentLine("--- plain doc"); tok.Type != "comment" || !reflect.DeepEqual(tok.Modifiers, []string{"documentation"}) {
		t.Errorf("plain doc token = %+v", tok)
	}
	if tok := commentLine("---- not doc"); tok.Type != "comment" || len(tok.Modifiers) != 0 {
		t.Errorf("four-dash comment token = %+v", tok)
	}
	if tok := commentLine("--[[ long comment ]]"); tok.Type != "comment" || len(tok.Modifiers) != 0 {
		t.Errorf("long comment token = %+v", tok)
	}
	if tok := commentLine("// slash comment"); tok.Type != "comment" || len(tok.Modifiers) != 0 {
		t.Errorf("slash comment token = %+v", tok)
	}
	check("0x1.8", 0, "number")

	// Sorted, non-overlapping, non-empty, and modifier order fixed.
	lastEnd := -1
	for i, tok := range toks {
		if tok.Span.Start >= tok.Span.End {
			t.Fatalf("empty token %+v", tok)
		}
		if tok.Span.Start < lastEnd {
			t.Fatalf("overlapping token %d %+v after end %d", i, tok, lastEnd)
		}
		lastEnd = tok.Span.End
		if tok.URI != uri {
			t.Fatalf("token URI = %q, want %q", tok.URI, uri)
		}
	}
}

func TestSemanticDirectivesMultilineAndCartMapping(t *testing.T) {
	dir := t.TempDir()
	libPath := filepath.Join(dir, "lib.lua")
	libCode := "  #include nested.lua\nlocal nested = {x = 1}\n"
	write := func(p, c string) {
		t.Helper()
		if err := writeFileBytes(p, []byte(c)); err != nil {
			t.Fatal(err)
		}
	}
	write(libPath, libCode)
	write(filepath.Join(dir, "nested.lua"), "local n = 2\n")
	cartPath := filepath.Join(dir, "main.p8")
	cartCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal s = [[a\r\nb]]\r\nlocal z = 1\r\n__gfx__\n00\n"
	write(cartPath, cartCode)
	cartURI := source.FileURI(cartPath)
	cu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: cartPath, Data: []byte(cartCode)}, assembly.OSResolver{}, config.Default())

	ctoks := cu.SemanticTokensFor(cartURI)
	macro := tokenByText(t, ctoks, cartCode, "#include", 0)
	wantKwStart := strings.Index(cartCode, "#include")
	if macro.Type != "macro" || macro.Span.Start != wantKwStart || macro.Span.End != wantKwStart+len("#include") {
		t.Fatalf("directive macro = %+v", macro)
	}
	fn := tokenByText(t, ctoks, cartCode, "lib.lua", 0)
	if fn.Type != "string" {
		t.Fatalf("directive filename = %+v", fn)
	}
	if strings.Contains(cartCode[:len(cartCode)], "__gfx__") {
		for _, tok := range ctoks {
			if tok.Span.Start >= strings.Index(cartCode, "__gfx__") {
				t.Fatalf("non-code section tokenized: %+v", tok)
			}
		}
	}
	// Multiline long string split per line; CRLF not included in token spans.
	parts := 0
	for _, tok := range ctoks {
		if tok.Type == "string" && tok.Span.Start >= strings.Index(cartCode, "[[a") && tok.Span.End <= strings.Index(cartCode, "b]]")+3 {
			parts++
			if strings.ContainsAny(cartCode[tok.Span.Start:tok.Span.End], "\r\n") {
				t.Fatalf("multiline split token contains line ending: %+v", tok)
			}
		}
	}
	if parts < 2 {
		t.Fatalf("long string line tokens = %d (all=%+v)", parts, ctoks)
	}
	// Included .lua gets its own origin-level directive tokens (nested include).
	libURI := source.FileURI(libPath)
	ltoks := cu.SemanticTokensFor(libURI)
	lm := tokenByText(t, ltoks, libCode, "#include", 0)
	if lm.Type != "macro" || lm.Span.Start != 2 {
		t.Fatalf("nested directive macro = %+v", lm)
	}
	ln := tokenByText(t, ltoks, libCode, "nested.lua", 0)
	if ln.Type != "string" {
		t.Fatalf("nested directive filename = %+v", ln)
	}
	// No token duplicates from the flat lexical stream on directive lines.
	for _, tok := range ltoks {
		if tok.Span.Start < 22 {
			if tok.Type != "macro" && tok.Type != "string" {
				t.Fatalf("lexical token leaked on directive line: %+v", tok)
			}
		}
	}
}

func TestSemanticCartTabsAndSourceMapFiltering(t *testing.T) {
	cartCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a = 1\n-->8\nlocal b = 2\n"
	p := filepath.Join(t.TempDir(), "tabs.p8")
	uri := source.FileURI(p)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: p, Data: []byte(cartCode)}, assembly.OSResolver{}, config.Default())
	toks := u.SemanticTokensFor(uri)
	tokB := tokenByText(t, toks, cartCode, "b", 0)
	if tokB.Type != "variable" || tokB.Span.Start != strings.LastIndex(cartCode, "b") {
		t.Fatalf("tab1 token = %+v", tokB)
	}
	for _, tok := range toks {
		if tok.Span.Start < len("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n") {
			t.Fatalf("header token emitted: %+v", tok)
		}
	}
	// "-->8" marker line is a plain comment, not documentation.
	for _, tok := range toks {
		if cartCode[tok.Span.Start:tok.Span.End] == "-->8" && (tok.Type != "comment" || len(tok.Modifiers) != 0) {
			t.Fatalf("marker token = %+v", tok)
		}
	}
}

func TestFoldingRangesBlocksRegionsAndLongTokens(t *testing.T) {
	code := `-- #region top
function f(a)
  if a then
    return {
      x = 1,
      y = {
        z = 2,
      },
    }
  elseif a == nil then
    print("no")
  else
    do
      local x = 1
    end
  end
end
-- #endregion
// #region slash
local a = 1
-- #endregion
-- #region unmatched
local b = 2
local s = [[multi
line]]
single = 1
`
	u, uri := analyzeLua(t, code)
	got := u.FoldingRangesFor(uri)
	want := []FoldingRange{
		{0, 16, "region"},
		{1, 15, "region"},
		{2, 14, "region"},
		{3, 7, "region"},
		{5, 6, "region"},
		{12, 13, "region"},
		{18, 19, "region"},
		{21, 25, "region"},
		{23, 24, "comment"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folding ranges = %+v, want %+v", got, want)
	}
}

func TestFoldingCartSectionsTabsAndRegionBoundaries(t *testing.T) {
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n-- #region r1\nlocal a=1\n-->8\n-- #region r2\nlocal b=2\n-- #endregion\n__gfx__\n00\n__map__\n\n__lua__\nlocal c=3\n"
	p := filepath.Join(t.TempDir(), "folds.p8")
	uri := source.FileURI(p)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: p, Data: []byte(cart)}, assembly.OSResolver{}, config.Default())
	got := u.FoldingRangesFor(uri)
	contains := func(r FoldingRange) bool {
		for _, g := range got {
			if g == r {
				return true
			}
		}
		return false
	}
	for _, r := range []FoldingRange{
		{2, 8, "region"},   // __lua__ section 1
		{3, 4, "region"},   // tab0 and unmatched #region r1
		{5, 8, "region"},   // tab1 clipped at next section
		{6, 7, "region"},   // matched #region r2
		{9, 10, "region"},  // __gfx__ section
		{13, 13, "region"}, // duplicate __lua__ single-line section? omitted
	} {
		if r == (FoldingRange{13, 13, "region"}) {
			if contains(r) {
				t.Fatalf("single-line section should be omitted: %+v", got)
			}
			continue
		}
		if !contains(r) {
			t.Errorf("missing fold %+v in %+v", r, got)
		}
	}
	// Empty __map__ section (line 11 delimiter, line 12 blank body: non-empty
	// line counts as a line before next section? next delimiter line13 -> end 12)
	// The marker does not pair across tabs/sections; unmatched #region r1
	// folded to end of tab0 rather than pairing with an endregion in tab1.
	if contains(FoldingRange{3, 7, "region"}) {
		t.Fatalf("region paired across tab boundary: %+v", got)
	}
}

func indexIdentifierInLine(line, ident string) int {
	for start := 0; start < len(line); {
		idx := strings.Index(line[start:], ident)
		if idx < 0 {
			return -1
		}
		abs := start + idx
		beforeOK := abs == 0 || !isIdentChar(line[abs-1])
		after := abs + len(ident)
		afterOK := after >= len(line) || !isIdentChar(line[after])
		if beforeOK && afterOK {
			return abs
		}
		start = abs + 1
	}
	return -1
}

func isIdentChar(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func TestInlayHintsTypesHidingLoopsAndPlacement(t *testing.T) {
	code := `---@type number
local annotated = 1
---@class Player
local Player = {}
local a, b = 1, "s"
local n = nil
local u
u = 2
local reassigned = 1
reassigned = 2
for i = 1, 3 do end
---@type number
for j = 1, 3 do end
for k, v in pairs({1, 2}) do end
local t = {field = 1}
t.other = 2
local function f(p) return p end
local missing = unknown_global
---@return number|string
local function pick() end
local union = pick()
local crlf = 1
`
	u, uri := analyzeLua(t, code)
	hints := u.InlayHintsFor(uri, config.Default().InlayHints)
	byOffset := map[int]InlayHint{}
	for _, h := range hints {
		if h.Kind == "type" {
			byOffset[h.Offset] = h
			if h.PaddingLeft || h.PaddingRight {
				t.Errorf("type hint padding = %+v", h)
			}
		}
	}
	lines := strings.Split(code, "\n")
	hasAfter := func(line int, ident string, wantLabel string) {
		t.Helper()
		if line < 0 || line >= len(lines) {
			t.Fatalf("bad line %d", line)
		}
		lineStart := 0
		for i := 0; i < line; i++ {
			lineStart += len(lines[i]) + 1
		}
		pos := indexIdentifierInLine(lines[line], ident)
		if pos < 0 {
			t.Fatalf("identifier %q not in line %d %q", ident, line, lines[line])
		}
		off := lineStart + pos + len(ident)
		h, ok := byOffset[off]
		if !ok {
			t.Errorf("no hint after %q on line %d (all=%+v)", ident, line, hints)
			return
		}
		if h.Label != wantLabel {
			t.Errorf("hint after %q line %d = %q, want %q", ident, line, h.Label, wantLabel)
		}
	}
	hasAfter(4, "a", ": number")
	hasAfter(4, "b", ": string")
	hasAfter(5, "n", ": nil")
	hasAfter(6, "u", ": number")
	hasAfter(8, "reassigned", ": number")
	hasAfter(10, "i", ": number")
	hasAfter(14, "t", ": {field: number, other: number}")
	hasAfter(20, "union", ": number|string")
	hasAfter(21, "crlf", ": number")
	// Hidden lines/tokens: annotated local (1), Player class table (3),
	// annotated for var (12), k/v any (13), table field assignment (15),
	// reassigner (9), function params/local function (16), missing unknown (17).
	for _, h := range hints {
		if h.Kind != "type" {
			continue
		}
		line := strings.Count(code[:h.Offset], "\n")
		switch line {
		case 1, 3, 9, 12, 13, 15, 16, 17:
			t.Errorf("unexpected type hint on hidden line %d: %+v", line, h)
		}
		if h.Label == ": any" || h.Label == ": unknown" || h.Label == ": error" {
			t.Errorf("non-concrete type hint: %+v", h)
		}
	}
	noTypes := u.InlayHintsFor(uri, config.InlayHintsConfig{Types: false, ParameterNames: true})
	for _, h := range noTypes {
		if h.Kind == "type" {
			t.Fatalf("type hint with types toggle off: %+v", h)
		}
	}
	noParams := u.InlayHintsFor(uri, config.InlayHintsConfig{Types: true, ParameterNames: false})
	for _, h := range noParams {
		if h.Kind == "parameter" {
			t.Fatalf("parameter hint with toggle off: %+v", h)
		}
	}
	if len(u.InlayHintsFor(uri, config.InlayHintsConfig{})) != 0 {
		t.Fatal("hints emitted with both toggles off")
	}
}

func TestInlayHintsParametersOverloadsMethodsAndHiding(t *testing.T) {
	code := `---@class Player
---@field hp number
function Player:heal(amount)
  self.hp = self.hp + amount
end
---@type Player
local p
---@param a number
---@param b? string
local function fn(a, b) end
fn(1, "x")
fn(1)
---@overload fun(x: number): number
---@overload fun(x: string): string
local function both(x) return x end
both(1)
both("s")
both(true)
local function var(a, ...) end
var(1, 2, 3)
local function ret() return 1, 2 end
local function take(a, b) end
take(ret())
---@type any
local dyn
dyn(1)
---@type fun(a: number, b: number)
local typed
typed(1, 2)
p:heal(5)
local function nn(n) end
nn(n)
local strcall = fn"x"
local tblcall = fn{1}
`
	u, uri := analyzeLua(t, code)
	hints := u.InlayHintsFor(uri, config.Default().InlayHints)
	lineOf := func(off int) int { return strings.Count(code[:off], "\n") }
	paramLines := map[int][]string{}
	for _, h := range hints {
		if h.Kind == "parameter" {
			if h.PaddingLeft || !h.PaddingRight {
				t.Errorf("parameter hint padding = %+v", h)
			}
			paramLines[lineOf(h.Offset)] = append(paramLines[lineOf(h.Offset)], h.Label)
		}
	}
	expectLine := func(line int, labels ...string) {
		t.Helper()
		if !reflect.DeepEqual(paramLines[line], labels) {
			t.Errorf("line %d param hints = %v, want %v (all=%+v)", line, paramLines[line], labels, paramLines)
		}
	}
	expectLine(10, "a:", "b:")
	expectLine(11, "a:")
	expectLine(15) // ambiguous overload
	expectLine(16) // ambiguous overload
	expectLine(17, "x:")
	expectLine(19, "a:")
	expectLine(22, "a:")
	expectLine(25) // any target
	expectLine(28, "a:", "b:")
	expectLine(29, "amount:")
	// nn(n) has argument text equal to param name; fn"x" and fn{1} are
	// table/string calls and produce no hints.
	expectLine(31)
	expectLine(33)
	expectLine(34)
	for i := 1; i < len(hints); i++ {
		if hints[i].Offset < hints[i-1].Offset {
			t.Fatalf("hints unsorted: %+v", hints)
		}
	}
}

func TestInlayHintsCartIncludesOriginOffsets(t *testing.T) {
	dir := t.TempDir()
	libPath := filepath.Join(dir, "lib.lua")
	libCode := "local function add(a, b) end\nlocal result = 1\n"
	if err := writeFileBytes(libPath, []byte(libCode)); err != nil {
		t.Fatal(err)
	}
	cartPath := filepath.Join(dir, "main.p8")
	cartCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x = 1\n-->8\nadd(1, 2)\n__gfx__\n00\n"
	if err := writeFileBytes(cartPath, []byte(cartCode)); err != nil {
		t.Fatal(err)
	}
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: cartPath, Data: []byte(cartCode)}, assembly.OSResolver{}, config.Default())
	ch := u.InlayHintsFor(cartURI, config.Default().InlayHints)
	if len(ch) == 0 {
		t.Fatal("no cart hints")
	}
	for _, h := range ch {
		if h.URI != cartURI || h.Offset < 0 || h.Offset > len(cartCode) {
			t.Fatalf("bad cart hint %+v", h)
		}
		if h.Offset >= strings.Index(cartCode, "__gfx__") {
			t.Fatalf("hint mapped to non-code region: %+v", h)
		}
	}
	foundParam := false
	for _, h := range ch {
		if h.Kind == "parameter" && h.Label == "a:" || h.Label == "b:" {
			foundParam = true
		}
	}
	if !foundParam {
		t.Fatalf("cart call hints missing: %+v", ch)
	}
	lh := u.InlayHintsFor(libURI, config.Default().InlayHints)
	foundResult := false
	for _, h := range lh {
		if h.URI == libURI && h.Kind == "type" && h.Label == ": number" && h.Offset == strings.Index(libCode, "result")+len("result") {
			foundResult = true
		}
	}
	if !foundResult {
		t.Fatalf("included lua type hint missing: %+v", lh)
	}
}

func TestReviewRegressionsSemanticTokenAndInlayFixes(t *testing.T) {
	// A multi-line token spanning duplicate __lua__ sections must not emit
	// tokens over non-code cart sections or fold across them.
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal s = [[abc\n__gfx__\n00\n__lua__\ndef]]\n"
	p := filepath.Join(t.TempDir(), "dup.p8")
	uri := source.FileURI(p)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: p, Data: []byte(cart)}, assembly.OSResolver{}, config.Default())
	gfxStart := strings.Index(cart, "__gfx__")
	lastLua := strings.Index(cart, "__lua__\ndef]]")
	for _, tok := range u.SemanticTokensFor(uri) {
		if tok.Span.Start >= gfxStart && tok.Span.End <= lastLua+len("__lua__") {
			t.Fatalf("semantic token leaked into non-code cart bytes: %+v", tok)
		}
	}
	for _, r := range u.FoldingRangesFor(uri) {
		if r.Kind == "comment" && r.StartLine == 3 && r.EndLine > 5 {
			t.Fatalf("long-token fold crossed non-code cart sections: %+v", r)
		}
	}

	// Included .p8 all-tabs marker stripping leaves origin gaps; token mapping
	// must not synthesize a bogus identifier over the stripped marker line.
	incDir := t.TempDir()
	incCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a\n-->8\nlocal b = 2\n"
	incPath := filepath.Join(incDir, "inc.p8")
	if err := writeFileBytes(incPath, []byte(incCode)); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(incDir, "main.p8")
	mainCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include inc.p8\nlocal z = 9\n"
	if err := writeFileBytes(mainPath, []byte(mainCode)); err != nil {
		t.Fatal(err)
	}
	mainURI := source.FileURI(mainPath)
	incURI := source.FileURI(incPath)
	incUnit := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: mainPath, Data: []byte(mainCode)}, assembly.OSResolver{}, config.Default())
	markerLineStart := strings.Index(incCode, "-->8")
	markerLineEnd := markerLineStart + len("-->8")
	for _, tok := range incUnit.SemanticTokensFor(incURI) {
		if tok.Span.Start < markerLineEnd && tok.Span.End > markerLineStart {
			t.Fatalf("token overlaps stripped tab marker: %+v", tok)
		}
	}

	// Colon calls skip their receiver parameter even when spelled explicitly
	// or when the receiver is a LuaCATS method function type.
	colonCode := `local Obj = {}
function Obj.foo(self, x) end
function Obj.bar(x) end
Obj:foo(5)
Obj:bar(7)
---@class C
---@field f fun(self: C, x: number)
---@type C
local c
c:f(1)
`
	cu, curi := analyzeLua(t, colonCode)
	lineOf := func(off int) int { return strings.Count(colonCode[:off], "\n") }
	hintsByLine := map[int][]string{}
	for _, h := range cu.InlayHintsFor(curi, config.Default().InlayHints) {
		if h.Kind == "parameter" {
			hintsByLine[lineOf(h.Offset)] = append(hintsByLine[lineOf(h.Offset)], h.Label)
		}
	}
	if got := hintsByLine[3]; !reflect.DeepEqual(got, []string{"x:"}) {
		t.Fatalf("Obj:foo hints = %v, want [x:]", got)
	}
	if got := hintsByLine[4]; len(got) != 0 {
		t.Fatalf("Obj:bar hints = %v, want none", got)
	}
	if got := hintsByLine[9]; !reflect.DeepEqual(got, []string{"x:"}) {
		t.Fatalf("c:f hints = %v, want [x:]", got)
	}

	// Overload selection accounts for a final call argument that expands to
	// multiple return values.
	multiCode := `---@overload fun(a: number)
---@overload fun(b: number, c: number)
---@param x number
---@param y string
local function f(x, y) end
local function pair() return 1, 2 end
f(pair())
`
	mu, muri := analyzeLua(t, multiCode)
	var multiLabels []string
	for _, h := range mu.InlayHintsFor(muri, config.Default().InlayHints) {
		if h.Kind == "parameter" {
			multiLabels = append(multiLabels, h.Label)
		}
	}
	if !reflect.DeepEqual(multiLabels, []string{"b:"}) {
		t.Fatalf("multi-return overload hints = %v, want [b:]", multiLabels)
	}

	// Function-valued table constructor keys stay properties, and a
	// parenthesized field callee is still a function call.
	semanticCode := `local t = { fn = function(a) return a end, val = 1 }
local x = t.fn
local y = (t.fn)(1)
t.fn(1)
`
	su, suri := analyzeLua(t, semanticCode)
	stoks := su.SemanticTokensFor(suri)
	fnTok := tokenByText(t, stoks, semanticCode, "fn", 0)
	if fnTok.Type != "property" {
		t.Fatalf("table constructor function key type = %q, want property", fnTok.Type)
	}
	fnRef := tokenByText(t, stoks, semanticCode, "fn", 1)
	if fnRef.Type != "property" {
		t.Fatalf("non-call field reference type = %q, want property", fnRef.Type)
	}
	parenCall := tokenByText(t, stoks, semanticCode, "fn", 2)
	if parenCall.Type != "function" {
		t.Fatalf("parenthesized field callee type = %q, want function", parenCall.Type)
	}
	directCall := tokenByText(t, stoks, semanticCode, "fn", 3)
	if directCall.Type != "function" {
		t.Fatalf("direct field callee type = %q, want function", directCall.Type)
	}

	// Alias chains to function types still produce parameter hints.
	aliasCode := `---@alias F2 fun(a: number)
---@alias F1 F2
---@type F1
local f
f(1)
`
	au, auri := analyzeLua(t, aliasCode)
	var aliasLabels []string
	for _, h := range au.InlayHintsFor(auri, config.Default().InlayHints) {
		if h.Kind == "parameter" {
			aliasLabels = append(aliasLabels, h.Label)
		}
	}
	if !reflect.DeepEqual(aliasLabels, []string{"a:"}) {
		t.Fatalf("alias-chain hints = %v, want [a:]", aliasLabels)
	}
}

func paramHintLabels(u *Unit, uri string) []string {
	var out []string
	for _, h := range u.InlayHintsFor(uri, config.Default().InlayHints) {
		if h.Kind == "parameter" {
			out = append(out, h.Label)
		}
	}
	return out
}

func TestReviewRound2AnalysisRegressions(t *testing.T) {
	// Table/string-call inner arguments still expand multiple returns.
	callCode := `---@overload fun(a: number)
---@overload fun(b: number, c: number)
---@param x number
---@param y string
local function f(x, y) end
local function g(s) return 1, 2 end
f(g"hi")
f(g{1})
`
	cu, curi := analyzeLua(t, callCode)
	if got := paramHintLabels(cu, curi); !reflect.DeepEqual(got, []string{"b:", "b:"}) {
		t.Fatalf("table/string-call multi-return hints = %v, want [b: b:]", got)
	}

	// Unknown-length vararg tails make overloads ambiguous.
	varargCode := `---@overload fun(a: number)
---@overload fun(b: number, c: number)
---@param x number
---@param y string
local function f(x, y) end
---@vararg number
local function h(...)
  f(...)
end
`
	vu, vuri := analyzeLua(t, varargCode)
	for _, label := range paramHintLabels(vu, vuri) {
		if label == "a:" || label == "b:" {
			t.Fatalf("vararg overload produced misleading hint %q", label)
		}
	}

	// Positional required-count and alias-expanded nilability match the
	// checker's overload applicability.
	posCode := `---@overload fun(a: number)
---@param x number?
---@param y string
local function f(x, y) end
f(1)
`
	pu, puri := analyzeLua(t, posCode)
	if got := paramHintLabels(pu, puri); !reflect.DeepEqual(got, []string{"a:"}) {
		t.Fatalf("positional arity hints = %v, want [a:]", got)
	}
	aliasCode := `---@alias Maybe number|nil
---@overload fun(a: number)
---@param x number
---@param y Maybe
local function f(x, y) end
f(1)
`
	au, auri := analyzeLua(t, aliasCode)
	if got := paramHintLabels(au, auri); len(got) != 0 {
		t.Fatalf("alias-nilable ambiguous overload hints = %v, want none", got)
	}
	ambiguousCode := `---@overload fun(a: number)
---@param x number
local function f(x) end
f(1)
`
	ambu, amburi := analyzeLua(t, ambiguousCode)
	if got := paramHintLabels(ambu, amburi); len(got) != 0 {
		t.Fatalf("concrete ambiguous overload hints = %v, want none", got)
	}
	varargTypedCode := `---@overload fun(x: number, ...: string)
---@overload fun(y: number, ...: number)
---@param a number
---@vararg number
local function f(a, ...) end
f(1, "x")
`
	vu, vuri = analyzeLua(t, varargTypedCode)
	if got := paramHintLabels(vu, vuri); !reflect.DeepEqual(got, []string{"x:"}) {
		t.Fatalf("typed vararg overload hints = %v, want [x:]", got)
	}
	innerOverloadCode := `---@overload fun(s: string): number
local function g(x) return 1, 2 end
---@overload fun(a: number)
---@overload fun(b: number, c: number)
---@param x number
---@param y string
local function f(x, y) end
f(g"hi")
`
	io, iuri := analyzeLua(t, innerOverloadCode)
	for _, label := range paramHintLabels(io, iuri) {
		if label == "a:" {
			t.Fatalf("ambiguous inner overload produced wrong outer hint %q", label)
		}
	}

	// Directives in unselected tabs of an included .p8 are not classified.
	dir := t.TempDir()
	libCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = 1\n-->8\n#include missing.lua\nlocal y = 2\n"
	libPath := filepath.Join(dir, "lib.p8")
	if err := writeFileBytes(libPath, []byte(libCode)); err != nil {
		t.Fatal(err)
	}
	mainCode := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.p8:0\nlocal z = 9\n"
	mainPath := filepath.Join(dir, "main.p8")
	if err := writeFileBytes(mainPath, []byte(mainCode)); err != nil {
		t.Fatal(err)
	}
	mainURI := source.FileURI(mainPath)
	libURI := source.FileURI(libPath)
	du := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: mainPath, Data: []byte(mainCode)}, assembly.OSResolver{}, config.Default())
	tab1 := strings.Index(libCode, "-->8")
	for _, tok := range du.SemanticTokensFor(libURI) {
		if tok.Span.Start >= tab1 {
			t.Fatalf("unselected-tab token leaked: %+v", tok)
		}
	}

	// A NUL-truncated line's dropped byte must not be included in a token span.
	nulCode := "local s = [[abc\x00\ndef]]\n"
	nu, nuri := analyzeLua(t, nulCode)
	nulIdx := strings.IndexByte(nulCode, 0)
	for _, tok := range nu.SemanticTokensFor(nuri) {
		if tok.Span.Start <= nulIdx && tok.Span.End > nulIdx {
			t.Fatalf("token mapped over dropped NUL byte: %+v", tok)
		}
	}

	// A leading BOM does not break doc attachment or become a token.
	bomCode := "\xEF\xBB\xBF---@type number\nlocal x = 1\n"
	bu, buri := analyzeLua(t, bomCode)
	for _, d := range bu.Diagnostics {
		if d.Code == "syntax-error" {
			t.Fatalf("leading BOM produced syntax error: %+v", d)
		}
	}
	for _, h := range bu.InlayHintsFor(buri, config.Default().InlayHints) {
		if h.Kind == "type" {
			t.Fatalf("annotated BOM-doc variable still received type hint: %+v", h)
		}
	}
	for _, tok := range bu.SemanticTokensFor(buri) {
		if tok.Span.Start < 3 {
			t.Fatalf("BOM bytes tokenized: %+v", tok)
		}
	}

	// A root #include after a leading BOM is still recognized by assembly.
	bomIncDir := t.TempDir()
	bomLibPath := filepath.Join(bomIncDir, "lib.lua")
	if err := writeFileBytes(bomLibPath, []byte("local y = 2\n")); err != nil {
		t.Fatal(err)
	}
	bomMainPath := filepath.Join(bomIncDir, "main.lua")
	bomMainCode := "\xEF\xBB\xBF#include lib.lua\nlocal x = 1\n"
	if err := writeFileBytes(bomMainPath, []byte(bomMainCode)); err != nil {
		t.Fatal(err)
	}
	bomMainURI := source.FileURI(bomMainPath)
	bu = Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: bomMainURI, Path: bomMainPath, Data: []byte(bomMainCode)}, assembly.OSResolver{}, config.Default())
	for _, d := range bu.Diagnostics {
		if d.Code == "syntax-error" || d.Code == "include-not-found" {
			t.Fatalf("leading BOM root include diagnostic: %+v", d)
		}
	}
	if _, ok := bu.OriginSources[source.FileURI(bomLibPath)]; !ok {
		t.Fatalf("leading BOM root include did not expand lib.lua")
	}
	foundMacro := false
	for _, tok := range bu.SemanticTokensFor(bomMainURI) {
		if tok.Type == "macro" {
			foundMacro = true
			if tok.Span.Start != 3 {
				t.Fatalf("BOM include macro start = %d, want 3", tok.Span.Start)
			}
		}
	}
	if !foundMacro {
		t.Fatalf("BOM include directive macro token missing")
	}
}

func TestFoldingBOMRegionMarker(t *testing.T) {
	code := "\xEF\xBB\xBF-- #region bom\nlocal x = 1\n-- #endregion\n"
	p := filepath.Join(t.TempDir(), "bom.lua")
	if err := writeFileBytes(p, []byte(code)); err != nil {
		t.Fatal(err)
	}
	uri := source.FileURI(p)
	u := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: p, Data: []byte(code)}, assembly.OSResolver{}, config.Default())
	ranges := u.FoldingRangesFor(uri)
	found := false
	for _, r := range ranges {
		if r.StartLine == 0 && r.EndLine == 1 && r.Kind == "region" {
			found = true
		}
	}
	if !found {
		t.Fatalf("BOM region fold missing: %+v", ranges)
	}
}

func TestSemanticSelfOnlyParameterAndFoldingCartWithoutLua(t *testing.T) {
	code := "local self = 1\nlocal function f(self) return self end\n"
	u, uri := analyzeLua(t, code)
	toks := u.SemanticTokensFor(uri)
	// The first local self is a variable, not a parameter.
	selfTok := tokenByText(t, toks, code, "self", 0)
	if selfTok.Type != "variable" {
		t.Fatalf("local self type = %q", selfTok.Type)
	}
	paramTok := tokenByText(t, toks, code, "self", 1)
	if paramTok.Type != "parameter" {
		t.Fatalf("parameter self type = %q", paramTok.Type)
	}
	// Cart sections still fold when there is no __lua__ code region.
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__gfx__\n00\n11\n"
	p := filepath.Join(t.TempDir(), "nogfx.p8")
	cu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: source.FileURI(p), Path: p, Data: []byte(cart)}, assembly.OSResolver{}, config.Default())
	ranges := cu.FoldingRangesFor(source.FileURI(p))
	found := false
	for _, r := range ranges {
		if r.StartLine == 2 && r.EndLine == 4 && r.Kind == "region" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cart section fold without lua missing: %+v", ranges)
	}
}
