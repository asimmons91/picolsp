package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/source"
)

func findDocumentSymbol(syms []DocumentSymbol, name string) *DocumentSymbol {
	for i := range syms {
		if syms[i].Name == name {
			return &syms[i]
		}
	}
	return nil
}

func TestRegressionRound3IncompleteScopesAndEndBoundary(t *testing.T) {
	uri := source.FileURI("/cart/incomplete.lua")
	for _, code := range []string{
		"local function f(param)\n  local inner = 1\n  ",
		"local function f(param)\n  local inner = 1\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		off := len(code)
		r := u.CompleteAt(uri, off)
		if !hasCompletion(r.Items, "param") || !hasCompletion(r.Items, "inner") {
			t.Errorf("EOF scope completion for %q = %+v", code, r.Items)
		}
		binds := u.BindingsInScopeAt(uri, off)
		found := map[string]bool{}
		for _, b := range binds {
			found[b.Name] = true
		}
		if !found["param"] || !found["inner"] {
			t.Errorf("EOF BindingsInScopeAt for %q = %+v", code, binds)
		}
	}
	for _, tc := range []struct {
		code string
		want string
	}{
		{"if true then\n  local a = 1\n  ", "a"},
		{"while true do\n  local b = 1\n  ", "b"},
		{"for idx = 1, 3 do\n  ", "idx"},
		{"repeat\n  local r = 1\n  ", "r"},
	} {
		u := analyzeSource(t, uri, []byte(tc.code), nil)
		r := u.CompleteAt(uri, len(tc.code))
		if !hasCompletion(r.Items, tc.want) {
			t.Errorf("EOF block completion for %q missing %q: %+v", tc.code, tc.want, r.Items)
		}
	}
	// Cursor at the start of an unindented closing `end` remains in the block.
	closed := "local function f(param)\n  local inner = 1\nend\n"
	u := analyzeSource(t, uri, []byte(closed), nil)
	endOff := strings.Index(closed, "end")
	r := u.CompleteAt(uri, endOff)
	if !hasCompletion(r.Items, "param") || !hasCompletion(r.Items, "inner") {
		t.Fatalf("completion at closing end boundary = %+v", r.Items)
	}
	after := u.CompleteAt(uri, len(closed))
	if hasCompletion(after.Items, "inner") || hasCompletion(after.Items, "param") {
		t.Fatalf("locals leaked after closing end: %+v", after.Items)
	}
}

func TestRegressionRound3EOFQuirksAndIncludeOnlyMapping(t *testing.T) {
	uri := source.FileURI("/cart/eofquirks.lua")
	// NUL-truncated final line and trailing newline.
	nul := "print(1)\x00\n"
	nu := analyzeSource(t, uri, []byte(nul), nil)
	if r := nu.CompleteAt(uri, len(nul)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("NUL EOF completion = %+v", r.Items)
	}
	// Bare-CR loader quirk tails still map to the flat program end.
	for _, code := range []string{"-- note\r", "x=1\ry\n"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		if offs := u.flatOffsetsForOrigin(uri, len(code)); len(offs) == 0 {
			t.Errorf("bare-CR EOF %q did not map to flat offsets", code)
		}
	}
	bare := "x=1\ry\n"
	bu := analyzeSource(t, uri, []byte(bare), nil)
	if r := bu.CompleteAt(uri, len(bare)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("bare-CR EOF completion = %+v", r.Items)
	}
	// Leading blank CRLF / NUL-truncated blank line maps to start of code.
	for _, code := range []string{"\r\nprint(1)\r\n", "\x00abc\nprint(1)\n"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		if r := u.CompleteAt(uri, 0); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
			t.Errorf("leading blank line completion for %q = %+v", code, r.Items)
		}
	}
	// Standalone root containing only an include maps EOF after the include.
	libFiles := map[string][]byte{"/cart/lib.lua": []byte("local helper = 1\n")}
	root := "#include lib.lua\n"
	iu := analyzeSource(t, uri, []byte(root), libFiles)
	if r := iu.CompleteAt(uri, len(root)); !hasCompletion(r.Items, "helper") {
		t.Fatalf("include-only standalone EOF completion = %+v", r.Items)
	}
	// Cart containing only an include maps EOF after the included code.
	cu, cartURI := analyzeCartWithFiles(t, "#include lib.lua\n", libFiles)
	cartText := string(cu.OriginSources[cartURI])
	if r := cu.CompleteAt(cartURI, len(cartText)); !hasCompletion(r.Items, "helper") {
		t.Fatalf("include-only cart EOF completion = %+v", r.Items)
	}
	// Leading CRLF blank line in an included plain file.
	incFiles := map[string][]byte{"/cart/lib.lua": []byte("\r\nlocal visible = 1\n")}
	_, _ = analyzeCartWithFiles(t, "#include lib.lua\n", incFiles)
}

func TestRegressionRound3RepeatedIncludeMemberCompletion(t *testing.T) {
	lib := "print(t."
	files := map[string][]byte{"/cart/lib.lua": []byte(lib)}
	u, _ := analyzeCartWithFiles(t, "#include lib.lua\nlocal t = {speed = 2}\n#include lib.lua\n", files)
	libURI := source.FileURI("/cart/lib.lua")
	r := u.CompleteAt(libURI, len(lib))
	if !hasCompletion(r.Items, "speed") {
		t.Fatalf("repeated-include member completion = %+v", r.Items)
	}
}

func TestRegressionRound3NestedIncludeSuppressionEnd(t *testing.T) {
	// Plain included file without trailing newline: cursor at EOF on nested directive.
	libNoNL := "#include other.lua "
	files := map[string][]byte{"/cart/lib.lua": []byte(libNoNL)}
	u, _ := analyzeCartWithFiles(t, "#include lib.lua\n", files)
	libURI := source.FileURI("/cart/lib.lua")
	if r := u.CompleteAt(libURI, len(libNoNL)); len(r.Items) != 0 {
		t.Fatalf("nested directive EOF completion = %+v", r.Items)
	}
	// Trailing newline: cursor at directive content end suppressed, next line code works.
	libNL := "#include other.lua\nlocal z = 1\nz"
	files2 := map[string][]byte{"/cart/lib.lua": []byte(libNL)}
	u2, _ := analyzeCartWithFiles(t, "#include lib.lua\n", files2)
	lineEnd := strings.Index(libNL, "\n")
	if r := u2.CompleteAt(libURI, lineEnd); len(r.Items) != 0 {
		t.Fatalf("nested directive line end completion = %+v", r.Items)
	}
	if r := u2.CompleteAt(libURI, len(libNL)); !hasCompletion(r.Items, "z") {
		t.Fatalf("code after nested directive completion = %+v", r.Items)
	}
	// All-tabs .p8 include nested directive line end suppressed.
	p8 := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include other.lua \nlocal p = 1\n"
	p8Files := map[string][]byte{"/cart/lib.p8": []byte(p8)}
	u3, _ := analyzeCartWithFiles(t, "#include lib.p8\n", p8Files)
	p8URI := source.FileURI("/cart/lib.p8")
	dirLineEnd := strings.Index(p8, "other.lua ") + len("other.lua ")
	if r := u3.CompleteAt(p8URI, dirLineEnd); len(r.Items) != 0 {
		t.Fatalf("p8 nested directive line end completion = %+v", r.Items)
	}
	nextLine := strings.Index(p8, "local p")
	if r := u3.CompleteAt(p8URI, nextLine); len(r.Items) == 0 {
		t.Fatalf("p8 code after nested directive returned no items")
	}
}

func TestRegressionRound3MalformedFieldVisibilityAndLongStringKeys(t *testing.T) {
	uri := source.FileURI("/cart/edge.lua")
	// Visibility-prefixed fields whose names are themselves visibility words
	// must not panic and should index the fields.
	code := "---@class item\n---@field public public number\n---@field private package string\nlocal item = {}\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	item := findDocumentSymbol(syms, "item")
	if item == nil || len(item.Children) < 2 {
		t.Fatalf("visibility field outline = %+v", syms)
	}
	names := map[string]bool{}
	for _, ch := range item.Children {
		names[ch.Name] = true
	}
	if !names["public"] || !names["package"] {
		t.Fatalf("visibility fields = %+v", item.Children)
	}
	// Arbitrary-level long-string keys work for static member collection and chains.
	longCode := "local t = { [ [=[sub]=] ] = {c = 3} }\nprint(t[ [=[sub]=] ]."
	lu := analyzeSource(t, uri, []byte(longCode), nil)
	r := lu.CompleteAt(uri, len(longCode))
	if !hasCompletion(r.Items, "c") {
		t.Fatalf("long-string key member completion = %+v", r.Items)
	}
	shortCode := "local t = { [ [=[speed]=] ] = 2 }\nprint(t."
	su := analyzeSource(t, uri, []byte(shortCode), nil)
	if r := su.CompleteAt(uri, len(shortCode)); !hasCompletion(r.Items, "speed") {
		t.Fatalf("long-string table literal member completion = %+v", r.Items)
	}
}

func TestRegressionRound3FunctionRedefinitionHover(t *testing.T) {
	uri := source.FileURI("/cart/redef.lua")
	code := "local f = function(a) end\nf = function(b, c) end\nf()\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	callOff := strings.Index(code, "f()")
	h := u.HoverAt(uri, callOff)
	if h == nil || !strings.Contains(h.Markdown, "f(b, c)") || strings.Contains(h.Markdown, "f(a)") {
		t.Fatalf("redefined local function hover = %+v", h)
	}
	methodCode := "local t = {}\nfunction t:m(a) end\nt.m = function(b) end\nt.m()\n"
	mu := analyzeSource(t, uri, []byte(methodCode), nil)
	mCall := strings.Index(methodCode, "t.m()") + len("t.")
	mh := mu.HoverAt(uri, mCall)
	if mh == nil || !strings.Contains(mh.Markdown, "m(b)") || strings.Contains(mh.Markdown, "self") || strings.Contains(mh.Markdown, "t:m") {
		t.Fatalf("dot-redefined table function hover = %+v", mh)
	}
}

func TestRegressionRound3CallResultAndCommentTriviaCompletion(t *testing.T) {
	uri := source.FileURI("/cart/badrecv.lua")
	for _, bad := range []string{
		"local t = {sub = {speed = 2}}\nlocal function f(x) return x end\nprint(f(t).sub.",
		"local t = {sub = {speed = 2}}\nlocal function f(x) return x end\nprint(f(t)[\"sub\"].",
	} {
		u := analyzeSource(t, uri, []byte(bad), nil)
		if r := u.CompleteAt(uri, len(bad)); len(r.Items) != 0 {
			t.Errorf("call-result chain completion for %q = %+v", bad, r.Items)
		}
	}
	for _, code := range []string{
		"local t = {speed = 2}\nt. --[[c]] sp",
		"local t = {speed = 2}\nt. --[[c]] ",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code))
		if !hasCompletion(r.Items, "speed") {
			t.Errorf("comment-trivia member completion for %q = %+v", code, r.Items)
		}
		if code[len(code)-3:] == " sp" {
			for _, item := range r.Items {
				if item.Label == "spr" || item.Label == "split" {
					t.Errorf("comment-trivia member completion leaked globals: %+v", r.Items)
				}
			}
		}
	}
}

func TestRegressionRound3AliasOverloadTypeRefsAndIncludeDefinition(t *testing.T) {
	uri := source.FileURI("/cart/annrefs.lua")
	code := `---@class Foo

---@alias Bar Foo|number

---@overload fun(x: Foo): Foo
local function f(x) end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	classOff := strings.Index(code, "---@class Foo") + len("---@class ")
	aliasIdx := strings.Index(code, "Foo|number")
	if locs := u.DefinitionsAt(uri, aliasIdx); len(locs) != 1 || locs[0].Span.Start != classOff {
		t.Errorf("alias Foo definition = %+v", locs)
	}
	overloadIdx := strings.Index(code, "---@overload fun(x: Foo): Foo")
	paramFoo := overloadIdx + strings.Index(code[overloadIdx:], "x: Foo") + len("x: ")
	if locs := u.DefinitionsAt(uri, paramFoo); len(locs) != 1 || locs[0].Span.Start != classOff {
		t.Errorf("overload param Foo definition = %+v", locs)
	}
	retFoo := overloadIdx + strings.Index(code[overloadIdx:], "): Foo") + len("): ")
	if locs := u.DefinitionsAt(uri, retFoo); len(locs) != 1 || locs[0].Span.Start != classOff {
		t.Errorf("overload return Foo definition = %+v", locs)
	}
	// Standalone include filename definition.
	files := map[string][]byte{"/cart/lib.lua": []byte("local value = 1\n")}
	root := "#include lib.lua\n"
	iu := analyzeSource(t, uri, []byte(root), files)
	locs := iu.DefinitionsAt(uri, strings.Index(root, "lib.lua")+1)
	libURI := source.FileURI("/cart/lib.lua")
	if len(locs) != 1 || locs[0].URI != libURI {
		t.Fatalf("standalone include filename definition = %+v", locs)
	}
}

func TestRegressionRound3CompletionDetailsAndSuppression(t *testing.T) {
	uri := source.FileURI("/cart/details.lua")
	code := "--- Counts things.\n---@type number\nlocal count = 0\nco"
	u := analyzeSource(t, uri, []byte(code), nil)
	r := u.CompleteAt(uri, len(code))
	item := findCompletion(r.Items, "count")
	if item == nil || item.Detail != "number" || !strings.Contains(item.Documentation, "Counts things.") || !strings.Contains(item.Documentation, "Defined at") {
		t.Fatalf("annotated completion item = %+v", item)
	}
	paramCode := "---@param x number Input x.\nlocal function f(x)\n  x\nend\n"
	pu := analyzeSource(t, uri, []byte(paramCode), nil)
	off := strings.Index(paramCode, "  x\n") + 3
	pr := pu.CompleteAt(uri, off)
	pitem := findCompletion(pr.Items, "x")
	if pitem == nil || pitem.Detail != "number" {
		t.Fatalf("param completion item = %+v", pitem)
	}
	numCode := "local n = 12\n"
	nu := analyzeSource(t, uri, []byte(numCode), nil)
	inside := strings.Index(numCode, "12") + 1
	if r := nu.CompleteAt(uri, inside); len(r.Items) != 0 {
		t.Fatalf("completion inside numeric literal = %+v", r.Items)
	}
	// Catalog deprecation completion item metadata.
	dep := apiCompletionItem(&catalog.Entry{
		Name: "dep", Kind: catalog.KindFunction, Summary: "Old function.",
		Deprecated: true, DeprecatedNote: "Use new.", ManualURL: "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG",
	}, 4, uri, source.Span{})
	if !dep.Deprecated || !strings.Contains(dep.Documentation, "**Deprecated.** Use new.") {
		t.Fatalf("deprecated API completion = %+v", dep)
	}
}

func TestRegressionRound3SignatureHelpNestedAndOverloads(t *testing.T) {
	uri := source.FileURI("/cart/sig3.lua")
	nested := "print(pget(1, "
	u := analyzeSource(t, uri, []byte(nested), nil)
	sh := u.SignatureHelpAt(uri, len(nested))
	if sh == nil || len(sh.Signatures) == 0 || !strings.HasPrefix(sh.Signatures[0].Label, "pget(") || sh.ActiveParameter != 1 {
		t.Fatalf("nested unclosed API signature help = %+v", sh)
	}
	clip := "clip("
	cu := analyzeSource(t, uri, []byte(clip), nil)
	sh = cu.SignatureHelpAt(uri, len(clip))
	if sh == nil || sh.ActiveSignature != 1 || sh.ActiveParameter != 0 {
		t.Fatalf("zero-arg overload signature help = %+v", sh)
	}
	clamp := "print(\"x\", 1, 2, 3, 4, "
	clu := analyzeSource(t, uri, []byte(clamp), nil)
	sh = clu.SignatureHelpAt(uri, len(clamp))
	if sh == nil || sh.ActiveSignature != 0 || sh.ActiveParameter != 3 {
		t.Fatalf("unmatched arity signature help = %+v", sh)
	}
}

func TestRegressionRound3CartDocumentSymbolRangesAndEmptyTabs(t *testing.T) {
	code := "function a() end\n-->8\n-- empty tab\n"
	u, cartURI := analyzeCartWithFiles(t, code, nil)
	syms := u.DocumentSymbolsFor(cartURI)
	if len(syms) != 1 || syms[0].Kind != "namespace" || len(syms[0].Children) != 1 || syms[0].Children[0].Name != "a" {
		t.Fatalf("empty-tab cart outline = %+v", syms)
	}
	raw := string(u.OriginSources[cartURI])
	sel := syms[0].SelectionRange
	if got := raw[sel.Start:sel.End]; got != "function a() end" {
		t.Fatalf("tab0 selection = %q (%+v)", got, sel)
	}
	rng := syms[0].Range
	if rng.Start > sel.Start || rng.End < sel.End || rng.Start < strings.Index(raw, "__lua__") {
		t.Fatalf("tab0 range = %+v sel=%+v", rng, sel)
	}
	code2 := "function a() end\n-->8\n-- logic\nfunction b() end\n"
	u2, cartURI2 := analyzeCartWithFiles(t, code2, nil)
	syms2 := u2.DocumentSymbolsFor(cartURI2)
	if len(syms2) != 2 || len(syms2[1].Children) != 1 || syms2[1].Children[0].Name != "b" {
		t.Fatalf("two-tab outline = %+v", syms2)
	}
	raw2 := string(u2.OriginSources[cartURI2])
	sel2 := syms2[1].SelectionRange
	if got := raw2[sel2.Start:sel2.End]; got != "-->8" {
		t.Fatalf("tab1 selection = %q (%+v)", got, sel2)
	}
	if syms2[1].Range.Start > sel2.Start || syms2[1].Range.End < sel2.End {
		t.Fatalf("tab1 range = %+v sel=%+v", syms2[1].Range, sel2)
	}
}

func TestRegressionRound3OutlineParentOrderAndClassMembers(t *testing.T) {
	uri := source.FileURI("/cart/outline3.lua")
	orders := []string{
		"local t = {}\nfunction t.f() end\nfunction outer()\n  function t.f() end\nend\n",
		"local t = {}\nfunction outer()\n  function t.f() end\nend\nfunction t.f() end\n",
	}
	for _, code := range orders {
		u := analyzeSource(t, uri, []byte(code), nil)
		syms := u.DocumentSymbolsFor(uri)
		tSym := findDocumentSymbol(syms, "t")
		outer := findDocumentSymbol(syms, "outer")
		if tSym == nil || outer == nil {
			t.Fatalf("outline missing roots for %q: %+v", code, syms)
		}
		if findDocumentSymbol(syms, "f") != nil {
			t.Fatalf("duplicate nested f leaked as root for %q: %+v", code, syms)
		}
		tf := findDocumentSymbol(tSym.Children, "f")
		of := findDocumentSymbol(outer.Children, "f")
		if tf == nil || of == nil || len(tSym.Children) != 1 || len(outer.Children) != 1 {
			t.Fatalf("outline parent assignment for %q: t=%+v outer=%+v", code, tSym, outer)
		}
		if tf.SelectionRange.Start >= outer.Range.Start && tf.SelectionRange.Start <= outer.Range.End {
			t.Fatalf("top-level t.f placed under outer for %q: tf=%+v outer=%+v", code, tf.SelectionRange, outer.Range)
		}
		if of.SelectionRange.Start < outer.Range.Start || of.SelectionRange.Start > outer.Range.End {
			t.Fatalf("nested t.f outside outer for %q: of=%+v outer=%+v", code, of.SelectionRange, outer.Range)
		}
	}
	classCode := "---@class Vec\n---@field x number\nlocal Vec = {}\nfunction Vec:new() end\nVec.y = 1\n"
	cu := analyzeSource(t, uri, []byte(classCode), nil)
	csyms := cu.DocumentSymbolsFor(uri)
	vec := findDocumentSymbol(csyms, "Vec")
	if vec == nil || vec.Kind != "class" {
		t.Fatalf("class Vec symbol = %+v", csyms)
	}
	if findDocumentSymbol(csyms, "new") != nil || findDocumentSymbol(csyms, "y") != nil {
		t.Fatalf("class members leaked to root: %+v", csyms)
	}
	if !hasChildName(vec.Children, "x") || !hasChildName(vec.Children, "new") || !hasChildName(vec.Children, "y") {
		t.Fatalf("class Vec children = %+v", vec.Children)
	}
}
