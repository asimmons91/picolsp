package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound2MetaAnyReceiverCompletionSuppression(t *testing.T) {
	uri := source.FileURI("/cart/anycomp.lua")
	for _, code := range []string{
		"---@type any\nlocal t = {a = 1}\nt.\n",
		"---@type unknown\nlocal t = {a = 1}\nt.\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code)-1)
		if len(r.Items) != 0 {
			t.Fatalf("explicit any/unknown receiver suggested members for %q: %+v", code, r.Items)
		}
	}
}

func TestRound2CyclicMetatableCompletionTerminates(t *testing.T) {
	uri := source.FileURI("/cart/cyclecomp.lua")
	code := "local mt = {}\nlocal t = setmetatable({}, mt)\nmt.__index = t\nt."
	u := analyzeSource(t, uri, []byte(code), nil)
	_ = u.CompleteAt(uri, len(code))
}

func TestRound2UnionAndMetaIndexCompletion(t *testing.T) {
	uri := source.FileURI("/cart/unioncomp.lua")
	code := "---@type {a: number}|{b: string}\nlocal u = {a = 1}\nu."
	u := analyzeSource(t, uri, []byte(code), nil)
	r := u.CompleteAt(uri, len(code))
	a := findSymbolCompletion(r.Items, "a")
	b := findSymbolCompletion(r.Items, "b")
	if a == nil || b == nil {
		t.Fatalf("union completion items = %+v", r.Items)
	}
	if !strings.Contains(a.Detail, "number") || !strings.Contains(b.Detail, "string") {
		t.Fatalf("union completion details a=%+v b=%+v", a, b)
	}
	code2 := "local mt = {__index = {foo = 1}}\nlocal m = setmetatable({}, mt)\nm."
	u2 := analyzeSource(t, uri, []byte(code2), nil)
	r2 := u2.CompleteAt(uri, len(code2))
	if findSymbolCompletion(r2.Items, "foo") == nil {
		t.Fatalf("__index table completion missing foo: %+v", r2.Items)
	}
}

func TestRound2HoverDeprecatedAndIndexerSymbols(t *testing.T) {
	uri := source.FileURI("/cart/hover2.lua")
	code := "---@type number\nlocal x = 1\nprint(x)\n---@deprecated old\nlocal old = 2\nprint(old)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	xOff := strings.LastIndex(code, "print(x)") + len("print(")
	h := u.HoverAt(uri, xOff)
	if h == nil || !strings.Contains(h.Markdown, "x: number") {
		t.Fatalf("typed local hover = %+v", h)
	}
	oldOff := strings.LastIndex(code, "print(old)") + len("print(")
	oh := u.HoverAt(uri, oldOff)
	if oh == nil || !strings.Contains(strings.ToLower(oh.Markdown), "deprecated") {
		t.Fatalf("deprecated local hover = %+v", oh)
	}
	paramCode := "---@param p number\nlocal function f(p)\n  print(p)\nend\n"
	pu := analyzeSource(t, uri, []byte(paramCode), nil)
	pOff := strings.Index(paramCode, "print(p)") + len("print(")
	ph := pu.HoverAt(uri, pOff)
	if ph == nil || !strings.Contains(ph.Markdown, "p: number") || !strings.Contains(ph.Markdown, "Parameter") {
		t.Fatalf("typed parameter hover = %+v", ph)
	}
	// Deprecated meta global and method completion flags.
	metaURI := source.FileURI("/proj/dep.meta.lua")
	metaSrc := `---@meta
---@deprecated use NewOld
function Old() end
---@class DepC
---@deprecated old method
function DepC:old() end
`
	compCode := "Ol"
	cu, curi, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, compCode)
	cr := cu.CompleteAt(curi, len(compCode))
	item := findSymbolCompletion(cr.Items, "Old")
	if item == nil || !item.Deprecated || !strings.Contains(item.Documentation, "Deprecated") {
		t.Fatalf("deprecated meta global completion = %+v", item)
	}
	memberCode := "---@type DepC\nlocal c = {}\nc:o"
	mu, muri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, memberCode)
	mr := mu.CompleteAt(muri, len(memberCode))
	mitem := findSymbolCompletion(mr.Items, "old")
	if mitem == nil || !mitem.Deprecated {
		t.Fatalf("deprecated meta method completion = %+v (all=%+v)", mitem, mr.Items)
	}
	// Indexer @field must not create an empty-name symbol child.
	symCode := "---@class Idx\n---@field [string] number\n---@field name string\nlocal I = {}\n"
	su := analyzeSource(t, uri, []byte(symCode), nil)
	syms := su.DocumentSymbolsFor(uri)
	idx := findDocumentSymbol(syms, "Idx")
	if idx == nil {
		t.Fatalf("Idx symbol missing: %+v", syms)
	}
	for _, ch := range idx.Children {
		if ch.Name == "" {
			t.Fatalf("indexer field created empty symbol child: %+v", idx.Children)
		}
	}
	if !hasChildName(idx.Children, "name") {
		t.Fatalf("named field missing after indexer: %+v", idx.Children)
	}
}

func TestRound2SuppressedIncludeSyntaxDoesNotSuppressTypes(t *testing.T) {
	unit, uri := analyzeCartWithFiles(t, "#include lib.lua\nlocal x = 1\nx = \"bad\"\n", map[string][]byte{
		"/cart/lib.lua": []byte("#include other.lua\n"),
	})
	if !hasAnalysisDiag(unit, "include-nested", "") {
		t.Fatalf("include-nested diagnostic missing: %+v", unit.Diagnostics)
	}
	if !hasAnalysisDiag(unit, "assign-type-mismatch", "x") {
		t.Fatalf("suppressed include syntax error hid type diagnostics on %s: %+v", uri, unit.Diagnostics)
	}
}

func TestRound2MetaTableFieldHoverDoesNotUseCartOffsetZero(t *testing.T) {
	metaURI := source.FileURI("/proj/table.meta.lua")
	metaSrc := "---@meta\n---@type {x: number}\ng = {x = 1}\n"
	code := "local y = g.x\n"
	unit, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	off := strings.Index(code, "g.x") + len("g.")
	h := unit.HoverAt(uri, off)
	if h == nil || !strings.Contains(h.Markdown, "x: number") {
		t.Fatalf("meta table field hover = %+v", h)
	}
	if strings.Contains(h.Markdown, "main.lua:1") {
		t.Fatalf("meta table field hover used cart offset zero: %s", h.Markdown)
	}
}
