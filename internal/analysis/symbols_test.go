package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func analyzeSource(t *testing.T, uri string, data []byte, files map[string][]byte) *Unit {
	t.Helper()
	fs := memFS{files: files}
	if fs.files == nil {
		fs.files = map[string][]byte{}
	}
	path := "/cart"
	if p, ok := source.URIToPath(uri); ok {
		path = p
	}
	return Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: uri, Path: path, Data: data}, fs, config.Default())
}

func analyzeCartWithFiles(t *testing.T, code string, files map[string][]byte) (*Unit, string) {
	t.Helper()
	if files == nil {
		files = map[string][]byte{}
	}
	uri := source.FileURI("/cart/main.p8")
	path := "/cart/main.p8"
	data := cartFile(code)
	fs := memFS{files: files}
	return Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: path, Data: data}, fs, config.Default()), uri
}

func offsetAfter(t *testing.T, src, needle string) int {
	t.Helper()
	idx := strings.Index(src, needle)
	if idx < 0 {
		t.Fatalf("needle %q not found in source:\n%s", needle, src)
	}
	return idx + len(needle)
}

func hasCompletion(items []CompletionItem, label string) bool {
	for _, item := range items {
		if item.Label == label {
			return true
		}
	}
	return false
}

func findCompletion(items []CompletionItem, label string) *CompletionItem {
	for i := range items {
		if items[i].Label == label {
			return &items[i]
		}
	}
	return nil
}

func TestScopesForwardGlobalsAndCompletionRanking(t *testing.T) {
	code := `local helper_value = 1
local function helper(a)
  local b = a
  return b + helper_value
end
function _update()
  helper(1)
  later()
  x = 2
end
function later()
  return x
end
`
	u := analyzeSource(t, source.FileURI("/cart/main.lua"), []byte(code), nil)
	if u.Symbols == nil {
		t.Fatal("missing symbol index")
	}
	// Completion inside _update body on the line after helper(1).
	offBody := offsetAfter(t, code, "  helper(1)\n  ")
	res := u.CompleteAt(source.FileURI("/cart/main.lua"), offBody)
	if res == nil || len(res.Items) == 0 {
		t.Fatalf("completion empty at body: %+v", res)
	}
	// helper is a local function in an enclosing scope and must rank in group 1.
	helper := findCompletion(res.Items, "helper")
	if helper == nil || !strings.HasPrefix(helper.SortText, "1:") || helper.Kind != "function" {
		t.Fatalf("helper item = %+v", helper)
	}
	// Later globals are offered in group 3 and builtins in group 4.
	later := findCompletion(res.Items, "later")
	if later == nil || !strings.HasPrefix(later.SortText, "3:") {
		t.Fatalf("later item = %+v", later)
	}
	prnt := findCompletion(res.Items, "print")
	if prnt == nil || !strings.HasPrefix(prnt.SortText, "4:") || prnt.Detail == "" || !strings.Contains(prnt.Documentation, "PICO-8 manual") {
		t.Fatalf("print item = %+v", prnt)
	}
	if kw := findCompletion(res.Items, "function"); kw == nil || kw.Kind != "keyword" || !strings.HasPrefix(kw.SortText, "5:") {
		t.Fatalf("keyword item = %+v", kw)
	}
	if !hasCompletion(res.Items, "if") {
		t.Errorf("snippet/keyword if missing")
	}
	// No stock Lua library globals are offered.
	for _, bad := range []string{"string", "table", "math", "require", "tostring", "ipairs", "next"} {
		if hasCompletion(res.Items, bad) {
			t.Errorf("completion leaked stock Lua global %q", bad)
		}
	}
	// Locals are not visible in their own initializer.
	initCode := "local outer = 1\nlocal outer = out"
	iu := analyzeSource(t, source.FileURI("/cart/i.lua"), []byte(initCode), nil)
	ires := iu.CompleteAt(source.FileURI("/cart/i.lua"), len(initCode)-1)
	if got := findCompletion(ires.Items, "outer"); got == nil {
		t.Fatalf("outer local visible in initializer: %+v", ires.Items)
	}
	// A local named only by the new declaration is not suggested in its own initializer.
	selfCode := "local fresh = fre"
	su := analyzeSource(t, source.FileURI("/cart/self.lua"), []byte(selfCode), nil)
	if got := findCompletion(su.CompleteAt(source.FileURI("/cart/self.lua"), len(selfCode)-1).Items, "fresh"); got != nil {
		t.Fatalf("new local visible in its own initializer: %+v", got)
	}
	// Hover builtin print.
	cartCode := "print(1)\n"
	cu := analyzeSource(t, source.FileURI("/cart/p.lua"), []byte(cartCode), nil)
	hover := cu.HoverAt(source.FileURI("/cart/p.lua"), 1)
	if hover == nil || !strings.Contains(hover.Markdown, "print(") || !strings.Contains(hover.Markdown, "pico-8_manual.html#PRINT") {
		t.Fatalf("print hover = %+v", hover)
	}
	// User local hover.
	helperDeclOff := offsetAfter(t, code, "local function helper") - len("helper") + 2
	h := u.HoverAt(source.FileURI("/cart/main.lua"), helperDeclOff)
	if h == nil || !strings.Contains(h.Markdown, "Local function") && !strings.Contains(h.Markdown, "Function") {
		// Function kind label is Function; allow either text form.
		if h == nil || !strings.Contains(h.Markdown, "Function") {
			t.Fatalf("helper hover = %+v", h)
		}
	}
	// Definition of later() call resolves to its declaration.
	laterCallOff := offsetAfter(t, code, "  later") - 1
	locs := u.DefinitionsAt(source.FileURI("/cart/main.lua"), laterCallOff)
	if len(locs) != 1 || locs[0].URI != source.FileURI("/cart/main.lua") {
		t.Fatalf("later definitions = %+v", locs)
	}
	raw := string(u.OriginSources[locs[0].URI])
	if !strings.HasPrefix(raw[locs[0].Span.Start:locs[0].Span.End], "later") {
		t.Fatalf("later definition span = %+v", locs[0])
	}
}

func TestTableMembersStringReceiversAndShadowing(t *testing.T) {
	code := `t = {a = 1, ["b"] = 2, sub = {c = 3}}
t.d = "hi"
function t:m(x) return self, x end
function t.f(y) return y end
local s = "hello"
local u = {}
x = t.a
print(t.d)
`
	u := analyzeSource(t, source.FileURI("/cart/m.lua"), []byte(code), nil)
	uri := source.FileURI("/cart/m.lua")
	// Member completion after t.
	off := offsetAfter(t, code, "x = t.")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"a", "b", "sub", "d", "m", "f"} {
		item := findCompletion(res.Items, want)
		if item == nil {
			t.Fatalf("member completion missing %q: %+v", want, res.Items)
		}
		if !strings.HasPrefix(item.SortText, "2:") {
			t.Errorf("member %q sortText = %q", want, item.SortText)
		}
		if want == "m" && item.Kind != "method" {
			t.Errorf("m kind = %q", item.Kind)
		}
	}
	// Nested table member completion.
	offSub := offsetAfter(t, code, "x = t.a\n") // later add sub receiver test below
	_ = offSub
	// Unknown receiver returns no globals/keywords.
	offU := offsetAfter(t, code, "local u = {}\n")
	_ = offU
	unknownCode := "local u = {}\nu."
	uu := analyzeSource(t, source.FileURI("/cart/u.lua"), []byte(unknownCode), nil)
	if r := uu.CompleteAt(source.FileURI("/cart/u.lua"), len(unknownCode)); len(r.Items) != 0 {
		t.Fatalf("unknown receiver returned items: %+v", r.Items)
	}
	// Known string receiver has no methods in PICO-8 0.2.7 and must not leak globals.
	strCode := "local s = \"hi\"\ns:"
	su := analyzeSource(t, source.FileURI("/cart/s.lua"), []byte(strCode), nil)
	if r := su.CompleteAt(source.FileURI("/cart/s.lua"), len(strCode)); len(r.Items) != 0 {
		t.Fatalf("string : completion returned items: %+v", r.Items)
	}
	// Member receiver via nested chain.
	chainCode := "local t = {sub = {c = 3}}\nt.sub."
	cu := analyzeSource(t, source.FileURI("/cart/c.lua"), []byte(chainCode), nil)
	r := cu.CompleteAt(source.FileURI("/cart/c.lua"), len(chainCode))
	if !hasCompletion(r.Items, "c") {
		t.Fatalf("nested member completion = %+v", r.Items)
	}
	// Hover method shows implicit self.
	methodDefOff := offsetAfter(t, code, "function t:m") - 1
	mh := u.HoverAt(uri, methodDefOff)
	if mh == nil || !strings.Contains(mh.Markdown, "function t:m(self, x)") {
		t.Fatalf("method hover = %+v", mh)
	}
	// Definition on t.d returns t.d assignment (unique merged site).
	dUseOff := offsetAfter(t, code, "print(t.")
	dlocs := u.DefinitionsAt(uri, dUseOff)
	if len(dlocs) != 1 {
		t.Fatalf("t.d definitions = %+v", dlocs)
	}
	// Definition on print is nil (builtin).
	printOff := offsetAfter(t, code, "print") - 3
	if got := u.DefinitionsAt(uri, printOff); len(got) != 0 {
		t.Fatalf("print definitions = %+v", got)
	}
	// User global shadows builtin for hover/completion.
	shadowCode := "print = 1\nprint()\n"
	shu := analyzeSource(t, source.FileURI("/cart/sh.lua"), []byte(shadowCode), nil)
	shOff := offsetAfter(t, shadowCode, "print = 1\nprint") - 1
	shh := shu.HoverAt(source.FileURI("/cart/sh.lua"), shOff)
	if shh == nil || strings.Contains(shh.Markdown, "PICO-8 manual") || !strings.Contains(shh.Markdown, "Global variable") {
		t.Fatalf("shadow hover = %+v", shh)
	}
	shr := shu.CompleteAt(source.FileURI("/cart/sh.lua"), len(shadowCode)-2)
	// completion at "print" prefix should contain only one print (user global group 3).
	count := 0
	for _, item := range shr.Items {
		if item.Label == "print" {
			count++
			if !strings.HasPrefix(item.SortText, "3:") {
				t.Errorf("shadow completion print = %+v", item)
			}
		}
	}
	if count != 1 {
		t.Errorf("shadow completion print count = %d; items=%+v", count, shr.Items)
	}
	// Implicit self supports member completion on a static table method, but is
	// not offered as an implicit completion candidate in plain name position.
	selfCode := "t = {a = 1}\nfunction t:m()\n  self.\nend\n"
	su2 := analyzeSource(t, source.FileURI("/cart/selfm.lua"), []byte(selfCode), nil)
	sr := su2.CompleteAt(source.FileURI("/cart/selfm.lua"), offsetAfter(t, selfCode, "  self."))
	if !hasCompletion(sr.Items, "a") {
		t.Fatalf("self member completion missing a: %+v", sr.Items)
	}
	plainCode := "t = {a = 1}\nfunction t:m()\n  se\nend\n"
	pu := analyzeSource(t, source.FileURI("/cart/plainm.lua"), []byte(plainCode), nil)
	pr := pu.CompleteAt(source.FileURI("/cart/plainm.lua"), offsetAfter(t, plainCode, "  se"))
	if hasCompletion(pr.Items, "self") {
		t.Fatalf("implicit self leaked into plain completion: %+v", pr.Items)
	}
	// Static bracket and parenthesized receivers.
	bracketCode := "local t = {sub = {c = 3}}\nt[\"sub\"].\n"
	bu := analyzeSource(t, source.FileURI("/cart/b.lua"), []byte(bracketCode), nil)
	if br := bu.CompleteAt(source.FileURI("/cart/b.lua"), len(bracketCode)-1); !hasCompletion(br.Items, "c") {
		t.Fatalf("bracket receiver completion = %+v", br.Items)
	}
	parenCode := "local t = {sub = {c = 3}}\n(t.sub).\n"
	pau := analyzeSource(t, source.FileURI("/cart/p.lua"), []byte(parenCode), nil)
	if par := pau.CompleteAt(source.FileURI("/cart/p.lua"), len(parenCode)-1); !hasCompletion(par.Items, "c") {
		t.Fatalf("paren receiver completion = %+v", par.Items)
	}

}

func TestSignatureHelpAndOverloads(t *testing.T) {
	code := "spr(1, 2, \nprint(\"x\", )\nprint(\"x\", 0, 2, \npal({\n"
	u := analyzeSource(t, source.FileURI("/cart/sig.lua"), []byte(code), nil)
	uri := source.FileURI("/cart/sig.lua")
	sprOff := offsetAfter(t, code, "spr(1, 2, ")
	sh := u.SignatureHelpAt(uri, sprOff)
	if sh == nil || len(sh.Signatures) == 0 || sh.ActiveParameter != 2 {
		t.Fatalf("spr signature help = %+v", sh)
	}
	if !strings.Contains(sh.Signatures[0].Label, "spr(n, x, y, [w], [h], [flip_x], [flip_y])") {
		t.Errorf("spr label = %q", sh.Signatures[0].Label)
	}
	if len(sh.Signatures[0].Parameters) != 7 || sh.Signatures[0].Parameters[3].Label != "[w]" {
		t.Errorf("spr params = %+v", sh.Signatures[0].Parameters)
	}
	// print overload selected for one argument (activeParameter after comma = 1).
	prOff := offsetAfter(t, code, "print(\"x\", ")
	ph := u.SignatureHelpAt(uri, prOff)
	if ph == nil || ph.ActiveSignature != 1 || len(ph.Signatures) != 2 {
		t.Fatalf("print overload help = %+v", ph)
	}
	if !strings.Contains(ph.Signatures[1].Label, "print(str, [col])") {
		t.Errorf("print overload label = %q", ph.Signatures[1].Label)
	}
	// Team print primary for 3 args.
	pr3 := offsetAfter(t, code, "print(\"x\", 0, 2, ")
	ph3 := u.SignatureHelpAt(uri, pr3)
	if ph3 == nil || ph3.ActiveSignature != 0 || ph3.ActiveParameter != 3 {
		t.Fatalf("print 3arg help = %+v", ph3)
	}
	// User-defined functions provide typed signature help.
	userCode := "---@param a number\n---@param b? string\nlocal function f(a, b) end\nf(1, "
	uu := analyzeSource(t, source.FileURI("/cart/uf.lua"), []byte(userCode), nil)
	ush := uu.SignatureHelpAt(source.FileURI("/cart/uf.lua"), len(userCode))
	if ush == nil || len(ush.Signatures) == 0 || len(ush.Signatures[0].Parameters) != 2 {
		t.Fatalf("user function signature help = %+v", ush)
	}
	if !strings.Contains(ush.Signatures[0].Label, "a: number") || !strings.Contains(ush.Signatures[0].Label, "b?: string") {
		t.Fatalf("user signature label = %q", ush.Signatures[0].Label)
	}
	// Unknown target returns null.
	unkCode := "unknown_fn(1, "
	ku := analyzeSource(t, source.FileURI("/cart/uf.lua"), []byte(unkCode), nil)
	if got := ku.SignatureHelpAt(source.FileURI("/cart/uf.lua"), len(unkCode)); got != nil {
		t.Fatalf("unknown signature help = %+v", got)
	}
}

func TestDocumentSymbolsTabsIncludesAndAnnotations(t *testing.T) {
	code := `-- header comment
function init_game()
  local localfn = function() return 1 end
  local function nested()
    return localfn()
  end
  return nested()
end

-- logic
t = {a = 1}
function t:m(x)
  return self, x
end
---@class Vec
---@field x number
---@field y number
local Vec = {}
--- Adds one.
---@param v Vec
---@return number
local function inc(v)
  return v.x + 1
end
`
	// Note main cart tab 2 starts after marker "-->8". Put tabs via full cart code.
	cartCode := "function tabone() end\n-->8\n-- logic\n" + strings.SplitN(code, "-- logic\n", 2)[1]
	uri := source.FileURI("/cart/main.p8")
	data := cartFile(cartCode)
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: "/cart/main.p8", Data: data}, memFS{}, config.Default())
	_ = u
	_ = data
	// Simpler standalone lua for symbols + annotations.
	u2 := analyzeSource(t, source.FileURI("/cart/s.lua"), []byte(code), nil)
	syms := u2.DocumentSymbolsFor(source.FileURI("/cart/s.lua"))
	if len(syms) == 0 {
		t.Fatal("no document symbols")
	}
	var names []string
	for _, s := range syms {
		names = append(names, s.Name)
	}
	if !containsString(names, "init_game") || !containsString(names, "t") || !containsString(names, "Vec") || !containsString(names, "inc") {
		t.Fatalf("top symbols = %v", names)
	}
	var initSym, tSym, vecSym *DocumentSymbol
	for i := range syms {
		switch syms[i].Name {
		case "init_game":
			initSym = &syms[i]
		case "t":
			tSym = &syms[i]
		case "Vec":
			if syms[i].Kind == "class" {
				vecSym = &syms[i]
			}
		}
	}
	if initSym == nil || !hasChildName(initSym.Children, "nested") {
		t.Errorf("nested function missing: %+v", initSym)
	}
	if tSym == nil || !hasChildName(tSym.Children, "m") || !hasChildName(tSym.Children, "a") {
		t.Errorf("table member outline = %+v", tSym)
	}
	if vecSym == nil || vecSym.Kind != "class" || !hasChildName(vecSym.Children, "x") || !hasChildName(vecSym.Children, "y") {
		t.Errorf("class outline = %+v", vecSym)
	}
	// Hover on inc shows doc comment + tags + location.
	incOff := offsetAfter(t, code, "local function inc") - 2
	hh := u2.HoverAt(source.FileURI("/cart/s.lua"), incOff)
	if hh == nil || !strings.Contains(hh.Markdown, "Adds one.") || !strings.Contains(hh.Markdown, "@param") || !strings.Contains(hh.Markdown, "s.lua:") {
		t.Fatalf("inc hover = %+v", hh)
	}
	// Definition on annotation type reference Vec in @param v Vec goes to @class Vec comment.
	paramRefOff := offsetAfter(t, code, "---@param v ") + 1
	dlocs := u2.DefinitionsAt(source.FileURI("/cart/s.lua"), paramRefOff)
	if len(dlocs) == 0 {
		t.Fatalf("Vec annotation definition missing")
	}
	// Include-aware cart and .lua document symbols.
	files := map[string][]byte{
		"/cart/lib.lua": []byte("function lib_fn()\n  return 1\nend\n"),
	}
	cartWithInclude := "#include lib.lua\nfunction tabone()\n  return lib_fn()\nend\n-->8\n-- logic\nfunction tabsym() end\n"
	cu, curi := analyzeCartWithFiles(t, cartWithInclude, files)
	cartSyms := cu.DocumentSymbolsFor(curi)
	if len(cartSyms) != 2 {
		t.Fatalf("cart tabs = %+v", cartSyms)
	}
	if cartSyms[0].Kind != "namespace" || cartSyms[1].Name != "logic" {
		t.Fatalf("cart tab groups = %+v", cartSyms)
	}
	libURI := source.FileURI("/cart/lib.lua")
	libSyms := cu.DocumentSymbolsFor(libURI)
	if len(libSyms) != 1 || libSyms[0].Name != "lib_fn" {
		t.Fatalf("included lua symbols = %+v", libSyms)
	}
	// Definition of lib_fn in cart maps to lib.lua.
	callOff := strings.Index(string(cu.OriginSources[curi]), "return lib_fn()") + len("return lib")
	refLocs := cu.DefinitionsAt(curi, callOff)
	if len(refLocs) != 1 || refLocs[0].URI != libURI {
		t.Fatalf("lib_fn definition = %+v", refLocs)
	}
	// Include-filename definition jumps to lib.lua.
	includeCode := "function tabone()\n  return lib_fn()\nend\n-->8\n-- logic\nfunction tabsym() end\n"
	_ = includeCode
	incFiles := map[string][]byte{"/cart/inc/helper.lua": []byte("function helped() end\n")}
	cu2, curi2 := analyzeCartWithFiles(t, "#include inc/helper.lua\nhelped()\n", incFiles)
	src := string(cu2.OriginSources[curi2])
	fnameOff := strings.Index(src, "inc/helper.lua") + 2
	loc := cu2.DefinitionsAt(curi2, fnameOff)
	if len(loc) != 1 || loc[0].URI != source.FileURI("/cart/inc/helper.lua") || loc[0].Span.Start != 0 {
		t.Fatalf("include filename definition = %+v", loc)
	}
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func hasChildName(children []DocumentSymbol, name string) bool {
	for _, c := range children {
		if c.Name == name {
			return true
		}
	}
	return false
}

func TestCompletionSuppressionAndCaseSensitivity(t *testing.T) {
	code := "Foo = 1\nfoo = 2\n-- comment.id\n\"str.print\"\nFo"
	u := analyzeSource(t, source.FileURI("/cart/c.lua"), []byte(code), nil)
	uri := source.FileURI("/cart/c.lua")
	res := u.CompleteAt(uri, len(code))
	if findCompletion(res.Items, "Foo") == nil {
		t.Errorf("case-sensitive Foo missing for prefix Fo")
	}
	if findCompletion(res.Items, "foo") != nil {
		t.Errorf("lowercase foo offered for prefix Fo")
	}
	if findCompletion(res.Items, "print") != nil {
		t.Errorf("builtin print offered for prefix Fo")
	}
	// Inside comment: no completions.
	cOff := offsetAfter(t, code, "-- comment.")
	if r := u.CompleteAt(uri, cOff); len(r.Items) != 0 {
		t.Errorf("comment completion = %+v", r.Items)
	}
	// Inside string: no completions.
	sOff := offsetAfter(t, code, "\"str.")
	if r := u.CompleteAt(uri, sOff); len(r.Items) != 0 {
		t.Errorf("string completion = %+v", r.Items)
	}
	// Non-code cart header: no completions.
	cu, curi := analyzeCartWithFiles(t, "a=1", nil)
	hdr := string(cu.OriginSources[curi])
	if r := cu.CompleteAt(curi, strings.Index(hdr, "pico-8")+3); len(r.Items) != 0 {
		t.Errorf("header completion = %+v", r.Items)
	}
	// Upper-case prefix must not match lowercase API names (ID-002).
	upCode := "PR"
	uu := analyzeSource(t, source.FileURI("/cart/up.lua"), []byte(upCode), nil)
	if r := uu.CompleteAt(source.FileURI("/cart/up.lua"), len(upCode)); findCompletion(r.Items, "print") != nil {
		t.Errorf("uppercase prefix matched lowercase builtin")
	}
}

func TestCompletionReplacementRangesUTF8(t *testing.T) {
	code := "pr\u2665"
	u := analyzeSource(t, source.FileURI("/cart/u.lua"), []byte(code), nil)
	// Not a valid identifier prefix extension match; just ensure query doesn't panic and range maps.
	res := u.CompleteAt(source.FileURI("/cart/u.lua"), len(code))
	for _, item := range res.Items {
		if item.ReplaceSpan.Start > len(code) || item.ReplaceSpan.End > len(code) {
			t.Fatalf("bad replacement span %+v", item.ReplaceSpan)
		}
	}
}
