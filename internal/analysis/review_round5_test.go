package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestReviewRound5MetaNamespaceCompletionAndGlobalVariable(t *testing.T) {
	metaURI := source.FileURI("/proj/api.meta.lua")
	metaSrc := "---@meta\nAPI = {}\n---@param x number\n---@return number\nfunction API.doThing(x) end\n---@type number\nMAX_HP = 100\n"
	code := "API."
	u, uri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, code)
	comp := u.CompleteAt(uri, len(code))
	item := findCompletion(comp.Items, "doThing")
	if item == nil {
		t.Fatalf("meta namespace member completion missing: %+v", comp.Items)
	}
	if !strings.Contains(item.Detail, "doThing") && !strings.Contains(item.Detail, "number") {
		t.Fatalf("meta namespace completion detail = %+v", *item)
	}
	valueCode := "local x = 1\nMA"
	vu, vuri, _ := analyzeReviewWithMeta(t, metaURI, metaSrc, valueCode)
	vcomp := vu.CompleteAt(vuri, len(valueCode))
	vitem := findCompletion(vcomp.Items, "MAX_HP")
	if vitem == nil || vitem.Kind != "variable" || !strings.Contains(vitem.Detail, "number") || vitem.Documentation == "" {
		t.Fatalf("meta global variable completion = %+v", vitem)
	}
}

func TestReviewRound5FieldTagsOnlyClassAndEnum(t *testing.T) {
	uri := source.FileURI("/cart/aliasfield.lua")
	code := "---@field x number\n---@alias Al string\nlocal marker = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	al := findDocumentSymbol(u.DocumentSymbolsFor(uri), "Al")
	if al == nil {
		t.Fatalf("alias symbol missing: %+v", u.DocumentSymbolsFor(uri))
	}
	if hasChildName(al.Children, "x") {
		t.Fatalf("field attached to alias symbol: %+v", al.Children)
	}
	code2 := "---@field x number\n---@alias Al string\n---@class C\nlocal marker = 1\n"
	u2 := analyzeSource(t, uri, []byte(code2), nil)
	syms := u2.DocumentSymbolsFor(uri)
	al2 := findDocumentSymbol(syms, "Al")
	c2 := findDocumentSymbol(syms, "C")
	if al2 == nil || c2 == nil || hasChildName(al2.Children, "x") || !hasChildName(c2.Children, "x") {
		t.Fatalf("field/alias/class symbol partition = %+v", syms)
	}
}

func TestReviewRound5InlineClassFieldDefinitionAndHover(t *testing.T) {
	uri := source.FileURI("/cart/inlinefield.lua")
	code := "---@class C\n---@field x number The x coordinate\n---@type C\nlocal c = {x=1}\nlocal y = c.x\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	useOff := strings.LastIndex(code, "c.x") + len("c.")
	defs := u.DefinitionsAt(uri, useOff)
	if len(defs) != 1 {
		t.Fatalf("inline class field definitions = %+v", defs)
	}
	got := code[defs[0].Span.Start:defs[0].Span.End]
	if !strings.Contains(got, "---@field x number") {
		t.Fatalf("inline class field definition points to %q", got)
	}
	h := u.HoverAt(uri, useOff)
	if h == nil || !strings.Contains(h.Markdown, "The x coordinate") {
		t.Fatalf("inline class field hover lost annotation doc: %+v", h)
	}
}

func TestReviewRound5CastFunctionToolingAndBranchSignatures(t *testing.T) {
	uri := source.FileURI("/cart/castsig.lua")
	code := "local function f(x)\n  return x\nend\n---@cast f fun(x: number): string\nlocal g = f\nf(1)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	useOff := strings.Index(code, "local g = f") + len("local g = ")
	h := u.HoverAt(uri, useOff)
	if h == nil || !strings.Contains(h.Markdown, "number") || !strings.Contains(h.Markdown, "string") || strings.Contains(h.Markdown, "x: any") {
		t.Fatalf("cast function hover = %+v", h)
	}
	sigOff := strings.Index(code, "f(1)")
	sh := u.SignatureHelpAt(uri, sigOff+3)
	if sh == nil || len(sh.Signatures) == 0 || !strings.Contains(sh.Signatures[0].Label, "x: number") || strings.Contains(sh.Signatures[0].Label, "x: any") {
		t.Fatalf("cast function signature help = %+v", sh)
	}
	branchCode := "---@param x number\n---@return number\n---@overload fun(x: string): string\nlocal function f(x) return 1 end\nlocal c = true\nif c then\n  local r = f(\"s\"\nend\n"
	bu := analyzeSource(t, uri, []byte(branchCode), nil)
	callOff := strings.Index(branchCode, "f(\"s\"") + len("f(\"s\"")
	bsh := bu.SignatureHelpAt(uri, callOff)
	if bsh == nil || bsh.ActiveSignature != 1 {
		t.Fatalf("branch overload signature help active = %+v", bsh)
	}
	mergeCode := "---@param x number\n---@return number\nlocal function g(x) return x end\nlocal c = true\nif c then\n  ---@param x string\n  ---@return string\n  g = function(x) return x end\nelse\n  ---@param x string\n  ---@return string\n  g = function(x) return x end\nend\ng(\"x\"\n"
	mu := analyzeSource(t, uri, []byte(mergeCode), nil)
	moff := strings.LastIndex(mergeCode, "g(\"x\"") + len("g(\"x\"")
	msh := mu.SignatureHelpAt(uri, moff)
	if msh == nil || len(msh.Signatures) == 0 || !strings.Contains(msh.Signatures[0].Label, "x: string") || strings.Contains(msh.Signatures[0].Label, "x: number") {
		t.Fatalf("branch-merged signature metadata stale: %+v", msh)
	}
}
