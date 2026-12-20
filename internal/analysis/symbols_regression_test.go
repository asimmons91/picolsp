package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRegressionSourceOrderStringReceiver(t *testing.T) {
	code := "t = {a = 1}\nprint(t.a)\nt = \"hi\"\n"
	uri := source.FileURI("/cart/order.lua")
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "print(t.a)") + len("print(t.")
	h := u.HoverAt(uri, off)
	if h == nil {
		t.Fatal("hover on earlier table member missing after later string assignment")
	}
	defs := u.DefinitionsAt(uri, off)
	if len(defs) != 1 {
		t.Fatalf("definition on earlier table member = %+v", defs)
	}
	line := string(u.OriginSources[uri][defs[0].Span.Start:defs[0].Span.End])
	if line != "a" {
		t.Fatalf("definition target = %q", line)
	}
	// Completion state also follows the latest assignment before the cursor.
	compBefore := "t = {a = 1}\nprint(t.)\nt = \"hi\"\n"
	cu := analyzeSource(t, uri, []byte(compBefore), nil)
	beforeOff := strings.Index(compBefore, "print(t.") + len("print(t.")
	if r := cu.CompleteAt(uri, beforeOff); !hasCompletion(r.Items, "a") {
		t.Fatalf("member completion before string assignment = %+v", r.Items)
	}
	compAfter := "t = {a = 1}\nt = \"hi\"\nt.\n"
	au := analyzeSource(t, uri, []byte(compAfter), nil)
	afterOff := strings.Index(compAfter, "\nt.\n") + len("\nt.") // after dot before newline
	if r := au.CompleteAt(uri, afterOff); len(r.Items) != 0 {
		t.Fatalf("string receiver completion after string assignment = %+v", r.Items)
	}
}

func TestRegressionCallResultAndParenReceivers(t *testing.T) {
	uri := source.FileURI("/cart/receiver.lua")
	for _, bad := range []string{"local t = {a = 1}\nget(t).", "local t = {a = 1}\nt(t).", "local t = {a = 1}\nf(t):"} {
		u := analyzeSource(t, uri, []byte(bad), nil)
		r := u.CompleteAt(uri, len(bad))
		if len(r.Items) != 0 {
			t.Errorf("call-result receiver %q returned items: %+v", bad, r.Items)
		}
	}
	for _, good := range []string{"local t = {a = 1}\n(t).", "local t = {a = 1}\n(t[\"a\"])."} {
		u := analyzeSource(t, uri, []byte(good), nil)
		r := u.CompleteAt(uri, len(good))
		if len(r.Items) != 0 && good == "local t = {a = 1}\n(t[\"a\"])." {
			// indexing a number yields an unknown receiver
			t.Errorf("indexed number receiver %q returned items: %+v", good, r.Items)
		}
		if good == "local t = {a = 1}\n(t)." && !hasCompletion(r.Items, "a") {
			t.Errorf("parenthesized receiver returned: %+v", r.Items)
		}
	}
}

func TestRegressionLuaCATSClassParentAndAnnotationRefs(t *testing.T) {
	code := `---@class Base

---@class Child : Base

---@class MySprite:Sprite

---@class Sprite
---@field item Child

---@alias Mode "a"|"b"

---@enum State
---@field idle number

---@return Base
local function f(x) end

---@type Mode
local mode = "a"
`
	uri := source.FileURI("/cart/ann.lua")
	u := analyzeSource(t, uri, []byte(code), nil)
	// Definition on Base parent after ":" in "Child : Base".
	childParentOff := strings.Index(code, "Child : ") + len("Child : ") + 1
	locs := u.DefinitionsAt(uri, childParentOff)
	if len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Base") {
		t.Fatalf("class parent Base definition = %+v", locs)
	}
	// MySprite:Sprite parent must not resolve to the "Sprite" suffix inside MySprite.
	myParentOff := strings.Index(code, "MySprite:Sprite") + len("MySprite:") + 1
	locs = u.DefinitionsAt(uri, myParentOff)
	if len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Sprite") {
		t.Fatalf("no-space class parent definition = %+v", locs)
	}
	// Field type Child.
	fieldRefOff := strings.Index(code, "---@field item ") + len("---@field item ") + 1
	if locs := u.DefinitionsAt(uri, fieldRefOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Child") {
		t.Fatalf("field type definition = %+v", locs)
	}
	// Return type Base.
	retRefOff := strings.Index(code, "---@return ") + len("---@return ") + 1
	if locs := u.DefinitionsAt(uri, retRefOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Base") {
		t.Fatalf("return type definition = %+v", locs)
	}
	// @type Mode reference.
	typeRefOff := strings.Index(code, "---@type ") + len("---@type ") + 1
	if locs := u.DefinitionsAt(uri, typeRefOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Mode") {
		t.Fatalf("@type definition = %+v", locs)
	}
	// Field type appears in document symbol detail even without a description.
	syms := u.DocumentSymbolsFor(uri)
	var state *DocumentSymbol
	for i := range syms {
		if syms[i].Name == "State" {
			state = &syms[i]
		}
	}
	if state == nil {
		t.Fatalf("State enum outline missing: %+v", syms)
	}
	if len(state.Children) == 0 || state.Children[0].Name != "idle" || state.Children[0].Kind != "enum-member" || state.Children[0].Detail != "number" {
		t.Fatalf("State enum members = %+v", state.Children)
	}
}

func TestRegressionGenericTypeReferenceAndParenType(t *testing.T) {
	code := `---@class Outer
---@class Inner
---@param x Outer<Inner>
local function f(x) end
---@param y (number) Parenthesized type description.
local function g(y) end
`
	uri := source.FileURI("/cart/generic.lua")
	u := analyzeSource(t, uri, []byte(code), nil)
	outerOff := strings.Index(code, "Outer<Inner>") + 1
	if locs := u.DefinitionsAt(uri, outerOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Outer") {
		t.Fatalf("outer generic definition = %+v", locs)
	}
	innerOff := strings.Index(code, "Outer<Inner>") + len("Outer<") + 1
	if locs := u.DefinitionsAt(uri, innerOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "Inner") {
		t.Fatalf("inner generic definition = %+v", locs)
	}
	// Document hover on g includes parenthesized type without stray ")" description.
	gOff := strings.Index(code, "local function g") + len("local function ")
	gh := u.HoverAt(uri, gOff)
	if gh == nil || !strings.Contains(gh.Markdown, "Parenthesized type description.") || strings.Contains(gh.Markdown, ") Parenthesized") {
		t.Fatalf("parenthesized type hover = %+v", gh)
	}
}

func TestRegressionScopesBlankLinesLoopsRepeatAndFunctionEnd(t *testing.T) {
	uri := source.FileURI("/cart/scopes.lua")
	// Blank line inside function body sees parameters.
	fnCode := "local function f(param)\n  \nend\n"
	fu := analyzeSource(t, uri, []byte(fnCode), nil)
	blankOff := strings.Index(fnCode, "  \n") + 1
	if r := fu.CompleteAt(uri, blankOff); !hasCompletion(r.Items, "param") {
		t.Fatalf("blank line inside function missing param: %+v", r.Items)
	}
	// Local inside function leaks past closing end.
	leakCode := "local function f()\n  local ending = 1\nend"
	lu := analyzeSource(t, uri, []byte(leakCode), nil)
	if r := lu.CompleteAt(uri, len(leakCode)); hasCompletion(r.Items, "ending") {
		t.Fatalf("function local leaked after end: %+v", r.Items)
	}
	// Numeric for loop blank line sees loop variable; definition resolves header.
	forCode := "for i = 1, 3 do\n  \nend\n"
	fou := analyzeSource(t, uri, []byte(forCode), nil)
	forBlank := strings.Index(forCode, "  \n") + 1
	if r := fou.CompleteAt(uri, forBlank); !hasCompletion(r.Items, "i") {
		t.Fatalf("blank line inside loop missing i: %+v", r.Items)
	}
	useCode := "for i = 1, 3 do\n  print(i)\nend\n"
	uu := analyzeSource(t, uri, []byte(useCode), nil)
	useOff := strings.Index(useCode, "print(i)") + len("print(")
	if locs := uu.DefinitionsAt(uri, useOff); len(locs) != 1 || useCode[locs[0].Span.Start:locs[0].Span.Start+1] != "i" {
		t.Fatalf("loop variable definition = %+v", locs)
	}
	// Repeat-until condition sees body local.
	repCode := "repeat\n  local body = 1\nuntil body\n"
	ru := analyzeSource(t, uri, []byte(repCode), nil)
	untilOff := strings.Index(repCode, "until body") + len("until ") + 1
	if locs := ru.DefinitionsAt(uri, untilOff); len(locs) != 1 || !strings.HasPrefix(repCode[locs[0].Span.Start:], "body") {
		t.Fatalf("repeat until local definition = %+v", locs)
	}
	// If block blank line sees block local.
	ifCode := "if true then\n  local a = 1\n  \nend\n"
	iu := analyzeSource(t, uri, []byte(ifCode), nil)
	ifBlank := strings.Index(ifCode, "  \n") + 1
	if r := iu.CompleteAt(uri, ifBlank); !hasCompletion(r.Items, "a") {
		t.Fatalf("blank line inside if missing a: %+v", r.Items)
	}
}

func TestRegressionLocalVisibilityAtDeclarationEnd(t *testing.T) {
	uri := source.FileURI("/cart/vis.lua")
	code := "local x = {}"
	u := analyzeSource(t, uri, []byte(code), nil)
	if r := u.CompleteAt(uri, len(code)); !hasCompletion(r.Items, "x") {
		t.Fatalf("local not available immediately after declaration: %+v", r.Items)
	}
	initCode := "local fresh = fre"
	iu := analyzeSource(t, uri, []byte(initCode), nil)
	if r := iu.CompleteAt(uri, len(initCode)-1); hasCompletion(r.Items, "fresh") {
		t.Fatalf("local visible inside its initializer: %+v", r.Items)
	}
}

func TestRegressionCompletionMappingNonCodeAndTrailingNewline(t *testing.T) {
	uri := source.FileURI("/cart/map.lua")
	code := "print(1)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	res := u.CompleteAt(uri, len(code))
	if !hasCompletion(res.Items, "print") && !hasCompletion(res.Items, "if") {
		t.Fatalf("no completions on empty final line: %+v", res.Items)
	}
	for _, item := range res.Items {
		if item.ReplaceURI != uri || item.ReplaceSpan.Start != len(code) || item.ReplaceSpan.End != len(code) {
			t.Fatalf("trailing-newline replacement span = %+v uri=%q", item.ReplaceSpan, item.ReplaceURI)
		}
	}
	// Trailing newline after an incomplete member access must not offer members
	// from the previous line on the new line.
	memberCode := "local t = {a = 1}\nt.\n"
	mu := analyzeSource(t, uri, []byte(memberCode), nil)
	mres := mu.CompleteAt(uri, len(memberCode))
	if hasCompletion(mres.Items, "a") {
		t.Fatalf("member completion leaked across trailing newline: %+v", mres.Items)
	}
	for _, item := range mres.Items {
		if item.ReplaceSpan.Start != len(memberCode) || item.ReplaceSpan.End != len(memberCode) {
			t.Fatalf("member trailing-newline replace span = %+v", item.ReplaceSpan)
		}
	}
	// Directive lines in a standalone root are not code.
	dirCode := "a=1\n#include lib.lua\nb=2\n"
	du := analyzeSource(t, uri, []byte(dirCode), memFiles("/cart/lib.lua", "c=3\n").files)
	dirOff := strings.Index(dirCode, "#include") + 1
	if r := du.CompleteAt(uri, dirOff); len(r.Items) != 0 {
		t.Fatalf("completion on directive line = %+v", r.Items)
	}
	// Nested include directive lines in included content are suppressed.
	nestedFiles := map[string][]byte{
		"/cart/lib.lua":   []byte("#include other.lua\nlocal z = 1\n"),
		"/cart/other.lua": []byte("other = 1\n"),
	}
	cu, cartURI := analyzeCartWithFiles(t, "#include lib.lua\n", nestedFiles)
	libURI := source.FileURI("/cart/lib.lua")
	nestedOff := len("#include ")
	if r := cu.CompleteAt(libURI, nestedOff); len(r.Items) != 0 {
		t.Fatalf("completion on nested include line = %+v", r.Items)
	}
	// Non-code cart section after __lua__ suppresses completion.
	nonCodeCart := string(append(cartFile("print\n"), []byte("__gfx__\n0000\n")...))
	ncu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: "/cart/main.p8", Data: []byte(nonCodeCart)}, memFS{files: map[string][]byte{}}, config.Default())
	gfxOff := strings.Index(nonCodeCart, "__gfx__") + 2
	if r := ncu.CompleteAt(cartURI, gfxOff); len(r.Items) != 0 {
		t.Fatalf("completion in non-code section = %+v", r.Items)
	}
}

func memFiles(path, content string) memFS {
	return memFS{files: map[string][]byte{path: []byte(content)}}
}

func TestRegressionIncludedFileCompletionReplacement(t *testing.T) {
	files := map[string][]byte{
		"/cart/lib.lua": []byte("local s = {speed = 2}\nprint(s."),
	}
	u, _ := analyzeCartWithFiles(t, "#include lib.lua\nafter = 1\n", files)
	libURI := source.FileURI("/cart/lib.lua")
	lib := string(u.OriginSources[libURI])
	res := u.CompleteAt(libURI, len(lib))
	if !hasCompletion(res.Items, "speed") {
		t.Fatalf("included member completion missing speed: %+v", res.Items)
	}
	for _, item := range res.Items {
		if item.ReplaceURI != libURI {
			t.Fatalf("included completion ReplaceURI = %q, want %q", item.ReplaceURI, libURI)
		}
		if item.ReplaceSpan.Start != len(lib) || item.ReplaceSpan.End != len(lib) {
			t.Fatalf("included completion ReplaceSpan = %+v", item.ReplaceSpan)
		}
	}
}

func TestRegressionSignatureHelpNestedSugarCommentsAndClamp(t *testing.T) {
	uri := source.FileURI("/cart/sig.lua")
	code := "spr(1, f(2, 3), \nspr(1, {a=1, b=2}, \nspr(1, (2 + 3), \n"
	u := analyzeSource(t, uri, []byte(code), nil)
	for _, needle := range []string{"spr(1, f(2, 3), ", "spr(1, {a=1, b=2}, ", "spr(1, (2 + 3), "} {
		off := strings.Index(code, needle) + len(needle)
		sh := u.SignatureHelpAt(uri, off)
		if sh == nil || sh.ActiveParameter != 2 {
			t.Errorf("signature help for %q = %+v, want activeParameter 2", needle, sh)
		}
	}
	// Comments suppress signature help, including long comments and line end.
	for _, comment := range []string{
		"print(\"x\", --[[ comment\n]] 1)",
		"print(1, -- note",
	} {
		cu := analyzeSource(t, uri, []byte(comment), nil)
		var off int
		if strings.Contains(comment, "--[[") {
			off = strings.Index(comment, "comment") + 2
		} else {
			off = len(comment)
		}
		if sh := cu.SignatureHelpAt(uri, off); sh != nil {
			t.Errorf("signature help inside comment %q = %+v", comment, sh)
		}
	}
	// String-call and table-call sugar are calls with one argument.
	strCode := "print \"hello\"\n"
	su := analyzeSource(t, uri, []byte(strCode), nil)
	sh := su.SignatureHelpAt(uri, strings.Index(strCode, "hello")+2)
	if sh == nil || sh.ActiveParameter != 0 || sh.ActiveSignature != 1 {
		t.Fatalf("string-call signature help = %+v", sh)
	}
	tblCode := "print{1, 2}\n"
	tu := analyzeSource(t, uri, []byte(tblCode), nil)
	sh = tu.SignatureHelpAt(uri, strings.Index(tblCode, "{")+1)
	if sh == nil || sh.ActiveParameter != 0 || sh.ActiveSignature != 1 {
		t.Fatalf("table-call signature help = %+v", sh)
	}
	// Vararg and optional clamping.
	clampCode := "poke(1, 2, 3, 4, \nspr(1,2,3,4,5,6,7,8, \n"
	clu := analyzeSource(t, uri, []byte(clampCode), nil)
	if sh := clu.SignatureHelpAt(uri, len("poke(1, 2, 3, 4, ")); sh == nil || sh.ActiveParameter != 2 {
		t.Fatalf("vararg clamp = %+v", sh)
	}
	sprOff := strings.Index(clampCode, "spr(") + len("spr(1,2,3,4,5,6,7,8, ")
	if sh := clu.SignatureHelpAt(uri, sprOff); sh == nil || sh.ActiveParameter != 6 {
		t.Fatalf("optional clamp = %+v", sh)
	}
}

func TestRegressionDuplicateDefinitionsAndOutlineGrouping(t *testing.T) {
	uri := source.FileURI("/cart/dup.lua")
	code := "x = 1\nx = 2\nprint(x)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	locs := u.DefinitionsAt(uri, strings.Index(code, "print(x)")+len("print("))
	if len(locs) != 2 || locs[0].Span.Start >= locs[1].Span.Start {
		t.Fatalf("duplicate global definitions = %+v", locs)
	}
	// Two tabs declaring the same global function each get an outline entry.
	cartCode := "function dup() end\n-->8\n-- second\nfunction dup(x) end\n"
	cu, cartURI := analyzeCartWithFiles(t, cartCode, nil)
	syms := cu.DocumentSymbolsFor(cartURI)
	if len(syms) != 2 {
		t.Fatalf("duplicate-function tabs = %+v", syms)
	}
	if !hasChildName(syms[0].Children, "dup") || !hasChildName(syms[1].Children, "dup") {
		t.Fatalf("duplicate function outline per tab = %+v", syms)
	}
	// Cross-tab table member appears in its own tab, not under the other tab.
	crossCode := "t = {}\n-->8\n-- methods\nfunction t:m() end\n"
	xu, xuri := analyzeCartWithFiles(t, crossCode, nil)
	xsyms := xu.DocumentSymbolsFor(xuri)
	if len(xsyms) != 2 || !hasChildName(xsyms[0].Children, "t") || !hasChildName(xsyms[1].Children, "m") {
		t.Fatalf("cross-tab member outline = %+v", xsyms)
	}
	// Repeated include expansions do not duplicate included-file outline entries.
	files := map[string][]byte{"/cart/lib.lua": []byte("function helper() end\nlocal value = 1\n")}
	ru, _ := analyzeCartWithFiles(t, "#include lib.lua\n#include lib.lua\n", files)
	libURI := source.FileURI("/cart/lib.lua")
	libSyms := ru.DocumentSymbolsFor(libURI)
	if len(libSyms) != 2 || libSyms[0].Name != "helper" || libSyms[1].Name != "value" {
		t.Fatalf("repeated-include outline = %+v", libSyms)
	}
}

func TestRegressionDocumentSymbolRangesAndKinds(t *testing.T) {
	code := `---@class Vec
---@field x number
---@field y number Y coordinate.
local Vec = {}
---@alias Mode "a"|"b"
---@enum State
---@field idle number
local function f(a)
  return a
end
local t = {}
function t:m() end
`
	uri := source.FileURI("/cart/kinds.lua")
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	kinds := map[string]string{}
	var fSym, tSym, vecSym *DocumentSymbol
	for i := range syms {
		kinds[syms[i].Name] = syms[i].Kind
		switch syms[i].Name {
		case "f":
			fSym = &syms[i]
		case "t":
			tSym = &syms[i]
		case "Vec":
			vecSym = &syms[i]
		}
	}
	if kinds["Mode"] != "type" || kinds["State"] != "enum" {
		t.Fatalf("annotation kinds = %+v", kinds)
	}
	if fSym == nil || fSym.Kind != "function" {
		t.Fatalf("f symbol = %+v", fSym)
	}
	// Function range covers full declaration, selection only name token.
	if !(fSym.Range.Start <= fSym.SelectionRange.Start && fSym.Range.End >= fSym.SelectionRange.End && fSym.Range.End > fSym.SelectionRange.End) {
		t.Fatalf("function ranges = full %+v sel %+v", fSym.Range, fSym.SelectionRange)
	}
	if tSym == nil || !hasChildWithKind(tSym.Children, "m", "method") {
		t.Fatalf("method child = %+v", tSym)
	}
	if vecSym == nil || vecSym.Kind != "class" || len(vecSym.Children) != 2 || vecSym.Children[0].Detail != "number" || vecSym.Children[1].Detail != "number" {
		t.Fatalf("class fields = %+v", vecSym)
	}
	for _, child := range vecSym.Children {
		if child.Kind != "field" {
			t.Fatalf("class field kind = %+v", child)
		}
	}
}

func hasChildWithKind(children []DocumentSymbol, name, kind string) bool {
	for _, c := range children {
		if c.Name == name && c.Kind == kind {
			return true
		}
	}
	return false
}

func TestRegressionIncludeInvalidTabMetadata(t *testing.T) {
	libText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nfunction t0() end\n-->8\nfunction t1() end\n"
	uri := source.FileURI("/cart/main.p8")
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.p8:abc\n#include lib.p8:99\n"
	fs := memFS{files: map[string][]byte{
		"/cart/lib.p8": []byte(libText),
	}}
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: "/cart/main.p8", Data: []byte(cartText)}, fs, config.Default())
	if len(u.Assembled.Includes) != 0 {
		t.Fatalf("failed includes produced target metadata: %+v", u.Assembled.Includes)
	}
	firstFileOff := strings.Index(cartText, "lib.p8:abc") + 1
	if locs := u.DefinitionsAt(uri, firstFileOff); len(locs) != 0 {
		t.Fatalf("invalid tab include definition = %+v", locs)
	}
	// Valid selected tab include points at the selected tab's marker anchor.
	okCart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.p8:1\n"
	ou := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: "/cart/main.p8", Data: []byte(okCart)}, fs, config.Default())
	if len(ou.Assembled.Includes) != 1 || !ou.Assembled.Includes[0].HasTarget {
		t.Fatalf("valid include metadata = %+v", ou.Assembled.Includes)
	}
	info := ou.Assembled.Includes[0]
	if info.TargetSpan.Start != strings.Index(libText, "-->8") {
		t.Fatalf("selected tab target span = %+v, want marker line", info.TargetSpan)
	}
	// Indented directive filename span points at the filename, not indentation.
	indented := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n  #include lib.p8:0\n"
	iu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: uri, Path: "/cart/main.p8", Data: []byte(indented)}, fs, config.Default())
	if len(iu.Assembled.Includes) != 1 {
		t.Fatalf("indented include metadata = %+v", iu.Assembled.Includes)
	}
	fnSpan := iu.Assembled.Includes[0].FilenameSpan
	if indented[fnSpan.Start:fnSpan.End] != "lib.p8:0" {
		t.Fatalf("indented filename span = %q", indented[fnSpan.Start:fnSpan.End])
	}
	fnOff := strings.Index(indented, "lib.p8:0") + 1
	if locs := iu.DefinitionsAt(uri, fnOff); len(locs) != 1 || locs[0].URI != source.FileURI("/cart/lib.p8") {
		t.Fatalf("indented include definition = %+v", locs)
	}
}

func TestRegressionFuncVarargResetAndDotAfterMethod(t *testing.T) {
	uri := source.FileURI("/cart/sigs.lua")
	code := "function f(...) end\nfunction f(a) end\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	fOff := strings.Index(code, "function f(") + len("function ")
	h := u.HoverAt(uri, fOff)
	if h == nil || strings.Contains(h.Markdown, "a, ...") || strings.Contains(h.Markdown, "..., a") {
		t.Fatalf("redefined function retained vararg: %+v", h)
	}
	methodCode := "t = {}\nfunction t:m() return self end\nfunction t.m() return self end\n"
	mu := analyzeSource(t, uri, []byte(methodCode), nil)
	secondSelf := strings.LastIndex(methodCode, "return self") + len("return ") + 2
	if h := mu.HoverAt(uri, secondSelf); h != nil {
		// self is not an implicit parameter of the dot-defined function; it may
		// resolve as an unknown symbol (nil).
		t.Fatalf("dot redefinition resolved implicit self: %+v", h)
	}
}

func TestRegressionDynamicTargetTraversalBuiltinBaseAndShadowing(t *testing.T) {
	uri := source.FileURI("/cart/misc.lua")
	// Dynamic index target evaluates all index expressions for references.
	dynCode := "local t, k, j = {}, 1, 2\nt[k][j] = 3\n"
	du := analyzeSource(t, uri, []byte(dynCode), nil)
	jOff := strings.Index(dynCode, "t[k][j]") + len("t[k][")
	if locs := du.DefinitionsAt(uri, jOff); len(locs) != 1 || !strings.HasPrefix(dynCode[locs[0].Span.Start:], "j") {
		t.Fatalf("dynamic target j definition = %+v", locs)
	}
	// Builtin base still creates lexical parameter bindings and records base ref.
	baseCode := "function print.foo(a)\n  return a\nend\n"
	bu := analyzeSource(t, uri, []byte(baseCode), nil)
	aOff := strings.Index(baseCode, "return a") + len("return ")
	if locs := bu.DefinitionsAt(uri, aOff); len(locs) != 1 || !strings.HasPrefix(baseCode[locs[0].Span.Start:], "a") {
		t.Fatalf("builtin-base param definition = %+v", locs)
	}
	printOff := strings.Index(baseCode, "print") + 1
	if h := bu.HoverAt(uri, printOff); h == nil || !strings.Contains(h.Markdown, "pico-8_manual.html#PRINT") {
		t.Fatalf("builtin base hover = %+v", h)
	}
	// Inner shadowed local wins over outer at reference sites.
	shadowCode := "local x = 1\ndo\n  local x = 2\n  print(x)\nend\nprint(x)\n"
	su := analyzeSource(t, uri, []byte(shadowCode), nil)
	innerOff := strings.Index(shadowCode, "print(x)") + len("print(")
	outerOff := strings.LastIndex(shadowCode, "print(x)") + len("print(")
	innerLocs := su.DefinitionsAt(uri, innerOff)
	outerLocs := su.DefinitionsAt(uri, outerOff)
	if len(innerLocs) != 1 || len(outerLocs) != 1 || innerLocs[0].Span.Start != strings.Index(shadowCode, "local x = 2")+len("local ") ||
		outerLocs[0].Span.Start != len("local ") {
		t.Fatalf("shadow definitions inner=%+v outer=%+v", innerLocs, outerLocs)
	}
}

func TestRegressionRepeatedIncludeDefinitionDedup(t *testing.T) {
	files := map[string][]byte{
		"/cart/lib.lua": []byte("function helper() end\n"),
	}
	u, cartURI := analyzeCartWithFiles(t, "#include lib.lua\n#include lib.lua\nhelper()\n", files)
	callOff := strings.Index(string(u.OriginSources[cartURI]), "helper()") + 1
	locs := u.DefinitionsAt(cartURI, callOff)
	libURI := source.FileURI("/cart/lib.lua")
	if len(locs) != 1 || locs[0].URI != libURI || locs[0].Span.Start != 9 || locs[0].Span.End != 15 {
		t.Fatalf("repeated include definition = %+v", locs)
	}
}
