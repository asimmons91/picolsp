package analysis

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func analyzeReviewWithMeta(t *testing.T, metaURI, metaSrc, code string) (*Unit, string, *types.Env) {
	t.Helper()
	env, metaDiags := types.BuildEnvironment(catalog.Default(), []types.MetaSource{{URI: metaURI, Source: []byte(metaSrc)}})
	if len(metaDiags) != 0 {
		t.Fatalf("meta diagnostics = %+v", metaDiags)
	}
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.lua")
	if err := os.WriteFile(mainPath, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := source.FileURI(mainPath)
	unit := AnalyzeWithOptions(assembly.Root{
		Kind: assembly.RootStandalone, URI: uri, Path: mainPath, Data: []byte(code),
	}, assembly.OSResolver{}, config.Default(), Options{MetaEnv: env})
	return unit, uri, env
}

func hasAnalysisDiag(unit *Unit, code, substr string) bool {
	for _, d := range unit.Diagnostics {
		if d.Code == code && (substr == "" || strings.Contains(d.Message, substr)) {
			return true
		}
	}
	return false
}

func TestReviewMetaPrecedenceOverCatalogTooling(t *testing.T) {
	metaURI := source.FileURI("/proj/game.meta.lua")
	metaSrc := `---@meta
---@param x number
---@return number
function tostr(x) end
`
	code := `local n = tostr(1)
local bad = tostr("x")
`
	unit, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	if !hasAnalysisDiag(unit, "param-type-mismatch", "number") {
		t.Fatalf("meta override did not replace catalog type check: %+v", unit.Diagnostics)
	}
	hoverOff := strings.Index(code, "tostr(1)") + 2
	h := unit.HoverAt(uri, hoverOff)
	if h == nil || !strings.Contains(h.Markdown, "tostr(x: number)") {
		t.Fatalf("meta tostr hover = %+v", h)
	}
	if strings.Contains(h.Markdown, "str:") || strings.Contains(h.Markdown, "any") {
		t.Fatalf("meta tostr hover leaked catalog signature: %+v", h)
	}
	defs := unit.DefinitionsAt(uri, hoverOff)
	if len(defs) != 1 || defs[0].URI != metaURI {
		t.Fatalf("meta tostr definition = %+v", defs)
	}
	sigCode := "tostr("
	sigUnit, sigURI, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, sigCode)
	sh := sigUnit.SignatureHelpAt(sigURI, len(sigCode))
	if sh == nil || len(sh.Signatures) != 1 || !strings.Contains(sh.Signatures[0].Label, "tostr(x: number)") {
		t.Fatalf("meta tostr signature help = %+v", sh)
	}
}

func TestReviewMetaOverloadSignatureHelp(t *testing.T) {
	metaURI := source.FileURI("/proj/over.lua")
	metaSrc := `---@meta
---@param a number
---@param b? string
---@return string
---@overload fun(a: string, b: string): number
function fmt(a, b) end
`
	code := "fmt("
	unit, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	sh := unit.SignatureHelpAt(uri, len(code))
	if sh == nil || len(sh.Signatures) != 2 {
		t.Fatalf("meta overload signature help = %+v", sh)
	}
	if !strings.Contains(sh.Signatures[0].Label, "fmt(a: number, b?: string)") ||
		!strings.Contains(sh.Signatures[1].Label, "fmt(a: string, b: string)") {
		t.Fatalf("overload labels = %+v", sh.Signatures)
	}
	if sh.ActiveSignature != 0 {
		t.Fatalf("initial overload active signature = %d", sh.ActiveSignature)
	}
	prefix := "fmt(1, "
	unit2, uri2, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, prefix)
	sh2 := unit2.SignatureHelpAt(uri2, len(prefix))
	if sh2 == nil || sh2.ActiveSignature != 0 || sh2.ActiveParameter != 1 {
		t.Fatalf("overload active help = %+v", sh2)
	}
	// String arguments select the string overload.
	strPrefix := `fmt("x", `
	unit3, uri3, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, strPrefix)
	sh3 := unit3.SignatureHelpAt(uri3, len(strPrefix))
	if sh3 == nil || sh3.ActiveSignature != 1 || sh3.ActiveParameter != 1 {
		t.Fatalf("overload type-selected help = %+v", sh3)
	}
}

func TestReviewMetaAnnotationTypeRefsAndHovers(t *testing.T) {
	metaURI := source.FileURI("/proj/types.meta.lua")
	metaSrc := `---@meta
---@class Player
---@field hp number
---@alias Mode "on" | "off"
---@enum State
---@field idle 0
---@field run 1
`
	code := `---@type Player
local p = {}
local x = 1
---@cast x Player
---@generic T: Player
local function id(v) return v end
---@type Mode
local m = "on"
---@type State
local s = {idle = 0}
local hoverClass = p.hp
`
	unit, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	for _, ref := range []string{"Player", "Mode", "State"} {
		off := strings.Index(code, "---@type "+ref) + len("---@type ")
		// Hover/definition on annotation type name.
		h := unit.HoverAt(uri, off)
		if h == nil {
			t.Errorf("hover %s = nil", ref)
			continue
		}
		switch ref {
		case "Player":
			if !strings.Contains(h.Markdown, "**Class**") || !strings.Contains(h.Markdown, "hp") || !strings.Contains(h.Markdown, "number") {
				t.Errorf("Player hover = %s", h.Markdown)
			}
		case "Mode":
			if !strings.Contains(h.Markdown, "**Type alias**") || !strings.Contains(h.Markdown, "on") {
				t.Errorf("Mode hover = %s", h.Markdown)
			}
		case "State":
			if !strings.Contains(h.Markdown, "**Enum**") || !strings.Contains(h.Markdown, "idle") || !strings.Contains(h.Markdown, "run") {
				t.Errorf("State hover = %s", h.Markdown)
			}
		}
		defs := unit.DefinitionsAt(uri, off)
		if len(defs) == 0 || defs[0].URI != metaURI {
			t.Errorf("definition %s = %+v", ref, defs)
		}
	}
	// Type references in @cast and @generic constraints.
	castOff := strings.Index(code, "---@cast x Player") + len("---@cast x ")
	if defs := unit.DefinitionsAt(uri, castOff+2); len(defs) == 0 || defs[0].URI != metaURI {
		t.Errorf("@cast type ref definition = %+v", defs)
	}
	genOff := strings.Index(code, "---@generic T: Player") + len("---@generic T: ")
	if defs := unit.DefinitionsAt(uri, genOff+2); len(defs) == 0 || defs[0].URI != metaURI {
		t.Errorf("@generic constraint type ref definition = %+v", defs)
	}
	// Type reference in @enum value type.
	enumCode := "---@enum LocalState Player\nlocal e = {a = 1}\n"
	enumUnit, enumURI, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, enumCode)
	enumRefOff := strings.Index(enumCode, "@enum LocalState ") + len("@enum LocalState ")
	if defs := enumUnit.DefinitionsAt(enumURI, enumRefOff+2); len(defs) == 0 || defs[0].URI != metaURI {
		t.Errorf("@enum value type ref definition = %+v", defs)
	}
}

func TestReviewTableCallSugarSignatureHelp(t *testing.T) {
	code := "---@param t table\n---@param x number?\nlocal function f(t, x) end\nf{a = 1, "
	uri := source.FileURI("/cart/sugar.lua")
	unit := analyzeSource(t, uri, []byte(code), nil)
	sh := unit.SignatureHelpAt(uri, len(code))
	if sh == nil {
		t.Fatal("table-call sugar signature help nil")
	}
	if sh.ActiveParameter != 0 {
		t.Fatalf("table-call sugar active parameter = %d, want 0: %+v", sh.ActiveParameter, sh)
	}
	if len(sh.Signatures) == 0 || !strings.Contains(sh.Signatures[0].Label, "f(t: table, x: number?)") {
		t.Fatalf("table-call sugar signatures = %+v", sh.Signatures)
	}
}

func TestReviewMetaMethodToolingAndFolderScoping(t *testing.T) {
	metaURI := source.FileURI("/proj/methods.meta.lua")
	metaSrc := `---@meta
---@class Sprite
---@field x number
---@param dx number
---@return number
function Sprite:move(dx) end
`
	code := `---@type Sprite
local s = {x = 0}
s:
local y = s:move(1)
`
	unit, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	comp := unit.CompleteAt(uri, strings.Index(code, "s:\n")+2)
	if findSymbolCompletion(comp.Items, "move") == nil {
		t.Fatalf("meta method completion missing move: %+v", comp.Items)
	}
	callOff := strings.Index(code, "s:move(1)") + len("s:")
	h := unit.HoverAt(uri, callOff)
	if h == nil || !strings.Contains(h.Markdown, "move") || !strings.Contains(h.Markdown, "dx: number") {
		t.Fatalf("meta method hover = %+v", h)
	}
	sigCode := "---@type Sprite\nlocal s = {x = 0}\ns:move("
	sigUnit, sigURI, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, sigCode)
	sh := sigUnit.SignatureHelpAt(sigURI, len(sigCode))
	if sh == nil || len(sh.Signatures) == 0 {
		t.Fatalf("meta method signature help = %+v", sh)
	}
	label := sh.Signatures[0].Label
	if strings.Contains(label, "self") {
		t.Fatalf("colon method signature help leaked self: %q", label)
	}
	if !strings.Contains(label, "dx: number") {
		t.Fatalf("colon method signature label = %q", label)
	}
}

func TestReviewDocBlockFieldPartitionSymbols(t *testing.T) {
	uri := source.FileURI("/cart/partition.lua")
	code := "---@class A\n---@field a number\n---@class B\n---@field b string\nlocal marker = 1\n"
	unit := analyzeSource(t, uri, []byte(code), nil)
	syms := unit.DocumentSymbolsFor(uri)
	a := findDocumentSymbol(syms, "A")
	b := findDocumentSymbol(syms, "B")
	if a == nil || b == nil {
		t.Fatalf("type symbols missing: %+v", syms)
	}
	if !hasChildName(a.Children, "a") || hasChildName(a.Children, "b") {
		t.Fatalf("A children = %+v", a.Children)
	}
	if !hasChildName(b.Children, "b") || hasChildName(b.Children, "a") {
		t.Fatalf("B children = %+v", b.Children)
	}
}
