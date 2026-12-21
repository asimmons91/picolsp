package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRegressionShorthandScopeEndsAtStatement(t *testing.T) {
	uri := source.FileURI("/cart/shorthand.lua")
	code := "if (true) local hidden = {x = 1}\nhidden.\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	if r := u.CompleteAt(uri, len(code)-1); hasCompletion(r.Items, "x") {
		t.Fatalf("shorthand local leaked member completion: %+v", r.Items)
	}
	// The local must not shadow the built-in print after the shorthand line.
	sigCode := "if (true) local print = function() end\nprint("
	su := analyzeSource(t, uri, []byte(sigCode), nil)
	if sh := su.SignatureHelpAt(uri, len(sigCode)); sh == nil {
		t.Fatalf("shorthand local leaked and hid print signature help")
	}
	whileCode := "while (false) local w = 1\nw.\n"
	wu := analyzeSource(t, uri, []byte(whileCode), nil)
	if r := wu.CompleteAt(uri, len(whileCode)-1); len(r.Items) != 0 {
		t.Fatalf("shorthand while local leaked: %+v", r.Items)
	}
}

func TestRegressionDynamicAssignmentDoesNotAliasStaticPrefix(t *testing.T) {
	uri := source.FileURI("/cart/dyn.lua")
	code := "local t = {a = {x = 1}}\nlocal k = \"y\"\nt.a[k] = \"s\"\nprint(t.a.)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "print(t.a.") + len("print(t.a.")
	r := u.CompleteAt(uri, off)
	if !hasCompletion(r.Items, "x") {
		t.Fatalf("dynamic assignment turned static prefix into string receiver: %+v", r.Items)
	}
	if hasCompletion(r.Items, "print") {
		t.Fatalf("remote member receiver fell back to globals: %+v", r.Items)
	}
	// A table/function assigned through a dynamic key must not mutate t.a.
	code2 := "local t = {a = {x = 1}}\nlocal k = \"z\"\nt.a[k] = {added = 2}\nprint(t.a.)\n"
	u2 := analyzeSource(t, uri, []byte(code2), nil)
	off2 := strings.Index(code2, "print(t.a.") + len("print(t.a.")
	r2 := u2.CompleteAt(uri, off2)
	if !hasCompletion(r2.Items, "x") || hasCompletion(r2.Items, "added") {
		t.Fatalf("dynamic table assignment mutated static prefix: %+v", r2.Items)
	}
}

func TestRegressionNestedFunctionDeclarationChain(t *testing.T) {
	uri := source.FileURI("/cart/chain.lua")
	code := "t = {sub = {}}\nfunction t.sub.f(x) end\nt.sub.f()\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	compOff := strings.Index(code, "t.sub.f()") + len("t.sub.") - 1
	_ = compOff
	// Completion directly after t.sub.
	dotOff := strings.Index(code, "t.sub.f()") + len("t.sub.")
	r := u.CompleteAt(uri, dotOff)
	if !hasCompletion(r.Items, "f") {
		t.Fatalf("nested chain member f missing: %+v", r.Items)
	}
	// t.sub exists, while f should not be offered directly on t.
	topOff := strings.Index(code, "t.sub.f()") + len("t.")
	tr := u.CompleteAt(uri, topOff)
	if !hasCompletion(tr.Items, "sub") {
		t.Fatalf("intermediate sub missing on t: %+v", tr.Items)
	}
	if hasCompletion(tr.Items, "f") {
		t.Fatalf("nested f leaked onto t: %+v", tr.Items)
	}
	// The function body parameter is indexed.
	paramOff := strings.Index(code, "function t.sub.f(x)") + len("function t.sub.f(")
	if locs := u.DefinitionsAt(uri, paramOff); len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "x") {
		t.Fatalf("nested chain parameter definition = %+v", locs)
	}
	// The sub token resolves to the t.sub member, not the base t.
	subDeclOff := strings.Index(code, "function t.sub.f") + len("function t.")
	locs := u.DefinitionsAt(uri, subDeclOff)
	if len(locs) == 0 {
		t.Fatalf("nested chain sub definition missing")
	}
	for _, loc := range locs {
		if strings.TrimSpace(code[loc.Span.Start:loc.Span.End]) != "sub" {
			t.Fatalf("nested chain sub resolved to %q at %+v", code[loc.Span.Start:loc.Span.End], loc)
		}
	}
	fCallOff := strings.Index(code, "t.sub.f()") + len("t.sub.")
	flocs := u.DefinitionsAt(uri, fCallOff)
	if len(flocs) == 0 || strings.TrimSpace(code[flocs[0].Span.Start:flocs[0].Span.End]) != "f" {
		t.Fatalf("nested chain f definition = %+v", flocs)
	}
}

func TestRegressionMalformedFunctionBodiesRecovered(t *testing.T) {
	uri := source.FileURI("/cart/broken.lua")
	for _, code := range []string{
		"function ()\n  local inside = 1\n  print(inside)\nend\n",
		"local function ()\n  local inside = 1\n  print(inside)\nend\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		useOff := strings.Index(code, "print(inside)") + len("print(")
		locs := u.DefinitionsAt(uri, useOff)
		if len(locs) != 1 || !strings.HasPrefix(code[locs[0].Span.Start:], "inside") {
			t.Errorf("recovered body definition for %q = %+v", code, locs)
		}
		compCode := strings.Replace(code, "print(inside)", "print(in", 1)
		cu := analyzeSource(t, uri, []byte(compCode), nil)
		r := cu.CompleteAt(uri, strings.Index(compCode, "print(in")+len("print(in"))
		if !hasCompletion(r.Items, "inside") {
			t.Errorf("recovered body completion for %q = %+v", code, r.Items)
		}
	}
}

func TestRegressionCompletionMemberWhitespaceAndTrailingComments(t *testing.T) {
	uri := source.FileURI("/cart/ws.lua")
	for _, code := range []string{"local t = {speed = 2}\nt. sp", "local t = {speed = 2}\nt. "} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code))
		if !hasCompletion(r.Items, "speed") {
			t.Fatalf("completion after spaced dot %q = %+v", code, r.Items)
		}
		for _, item := range r.Items {
			if item.Label == "print" || item.Label == "speed" && item.ReplaceSpan.Start != strings.LastIndex(code, "sp") && strings.HasSuffix(code, "sp") {
				t.Fatalf("spaced dot completion item = %+v", item)
			}
		}
	}
	// A line comment ending in a dot on the previous line must not make the
	// following line a member context.
	commentCode := "local t = {speed = 2}\n-- comment.\ns"
	cu := analyzeSource(t, uri, []byte(commentCode), nil)
	cr := cu.CompleteAt(uri, len(commentCode))
	if hasCompletion(cr.Items, "speed") || !hasCompletion(cr.Items, "spr") {
		t.Fatalf("comment dot triggered member completion: %+v", cr.Items)
	}
	// Completion on the empty line after a trailing line comment is not
	// suppressed by the stripped final newline.
	trailing := "print(1) -- note\n"
	tu := analyzeSource(t, uri, []byte(trailing), nil)
	tr := tu.CompleteAt(uri, len(trailing))
	if !hasCompletion(tr.Items, "print") && !hasCompletion(tr.Items, "if") {
		t.Fatalf("trailing line comment suppressed next line: %+v", tr.Items)
	}
	sig := "print(\n-- note\n"
	su := analyzeSource(t, uri, []byte(sig), nil)
	if sh := su.SignatureHelpAt(uri, len(sig)); sh == nil {
		t.Fatalf("trailing line comment suppressed signature help")
	}
	// Unterminated strings/comments suppress completion and signature help.
	for _, unterminated := range []string{`local x = "pr`, `--[[pr`, `--[[ comment`} {
		uu := analyzeSource(t, uri, []byte(unterminated), nil)
		if r := uu.CompleteAt(uri, len(unterminated)); len(r.Items) != 0 {
			t.Errorf("completion inside unterminated %q = %+v", unterminated, r.Items)
		}
	}
	badSig := "print(1, --[[note"
	bu := analyzeSource(t, uri, []byte(badSig), nil)
	if sh := bu.SignatureHelpAt(uri, len(badSig)); sh != nil {
		t.Fatalf("unterminated long comment signature help = %+v", sh)
	}
}

func TestRegressionSignatureCallTargetTriviaClassification(t *testing.T) {
	uri := source.FileURI("/cart/targets.lua")
	cases := []string{
		"function --[[c]] print(a, ",
		"local t = {}\nt. --[[c]] print(",
		"local t = {}\nt.\nprint(",
		"local s = \"hi\"\ns:\nsub(",
		"local s = \"hi\"\ns: --[[c]] sub(",
		"local t = {}\nt.print(",
		"local function print(a, ",
	}
	for _, code := range cases {
		u := analyzeSource(t, uri, []byte(code), nil)
		if sh := u.SignatureHelpAt(uri, len(code)); sh != nil {
			t.Errorf("signature help for %q = %+v, want nil", code, sh)
		}
	}
	// User-defined function targets are supported in Phase 4.
	userCases := []string{
		"print = function() end\nprint(",
		"local t = {}\nfunction t:print(x) end\nt:print(",
	}
	for _, code := range userCases {
		u := analyzeSource(t, uri, []byte(code), nil)
		if sh := u.SignatureHelpAt(uri, len(code)); sh == nil || len(sh.Signatures) == 0 {
			t.Errorf("user signature help for %q = %+v, want signatures", code, sh)
		}
	}
}

func TestRegressionEOFMappingCartCRLFBlankAndEmptyInclude(t *testing.T) {
	uri := source.FileURI("/cart/eof.lua")
	// Standalone CRLF root with trailing newline.
	crlf := "print(1)\r\n"
	cu := analyzeSource(t, uri, []byte(crlf), nil)
	if r := cu.CompleteAt(uri, len(crlf)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("CRLF EOF completion = %+v", r.Items)
	}
	crlfSig := "print(\r\n"
	csu := analyzeSource(t, uri, []byte(crlfSig), nil)
	if sh := csu.SignatureHelpAt(uri, len(crlfSig)); sh == nil {
		t.Fatalf("CRLF EOF signature help missing")
	}
	// Blank-only roots.
	for _, blank := range []string{"\n", "\r\n"} {
		bu := analyzeSource(t, uri, []byte(blank), nil)
		if r := bu.CompleteAt(uri, len(blank)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
			t.Fatalf("blank root %q completion = %+v", blank, r.Items)
		}
	}
	// Cart root trailing newline and empty __lua__ region.
	cartText := string(cartFile("print(1)\n"))
	cartURI := source.FileURI("/cart/main.p8")
	gu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: "/cart/main.p8", Data: []byte(cartText)}, memFS{files: map[string][]byte{}}, config.Default())
	if r := gu.CompleteAt(cartURI, len(cartText)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("cart EOF completion = %+v", r.Items)
	}
	emptyCart := string(cartFile(""))
	eu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: "/cart/main.p8", Data: []byte(emptyCart)}, memFS{files: map[string][]byte{}}, config.Default())
	if r := eu.CompleteAt(cartURI, len(emptyCart)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("empty cart completion = %+v", r.Items)
	}
	// Empty included file maps to its include site rather than flat offset 0.
	files := map[string][]byte{"/cart/empty.lua": []byte("")}
	iu, _ := analyzeCartWithFiles(t, "local marker = 1\n#include empty.lua\n", files)
	emptyURI := source.FileURI("/cart/empty.lua")
	if r := iu.CompleteAt(emptyURI, 0); !hasCompletion(r.Items, "marker") && !hasCompletion(r.Items, "print") {
		t.Fatalf("empty include completion = %+v", r.Items)
	}
	// Non-code sections after __lua__ must not map EOF to console completion.
	nonCodeCart := string(append(cartFile("print(1)\n"), []byte("__gfx__\n0000\n")...))
	nu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: "/cart/main.p8", Data: []byte(nonCodeCart)}, memFS{files: map[string][]byte{}}, config.Default())
	if r := nu.CompleteAt(cartURI, len(nonCodeCart)); len(r.Items) != 0 {
		t.Fatalf("cart EOF in gfx section completion = %+v", r.Items)
	}
}

func TestRegressionTableKeyEvaluatedOnceAndQueryAPIs(t *testing.T) {
	uri := source.FileURI("/cart/query.lua")
	code := "local k = 1\nlocal t = {[k] = 2, a = 3, b = 4}\nlocal s = {z = 1}\nprint(t)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	keyOff := strings.Index(code, "[k]") + 1
	ref := u.ResolveSymbolAt(uri, keyOff)
	if ref == nil || ref.Binding == nil || ref.Binding.Name != "k" {
		t.Fatalf("ResolveSymbolAt(k) = %+v", ref)
	}
	refs := u.ReferencesOf(ref.Binding)
	keyRefs := 0
	for _, r := range refs {
		if r.FlatSpan.Start == keyOff {
			keyRefs++
		}
	}
	if keyRefs != 1 {
		t.Fatalf("table key references at %d = %d (refs=%+v)", keyOff, keyRefs, refs)
	}
	printRef := u.ResolveSymbolAt(uri, strings.Index(code, "print")+1)
	if printRef == nil || printRef.Binding != nil || printRef.Builtin == nil {
		t.Fatalf("ResolveSymbolAt(print) = %+v", printRef)
	}
	if u.ResolveSymbolAt(uri, strings.Index(code, " = 2")+1) != nil {
		t.Fatalf("ResolveSymbolAt on non-symbol offset returned non-nil")
	}
	// MemberBindingsOf sorted member enumeration.
	tRef := u.ResolveSymbolAt(uri, strings.Index(code, "print(t)")+len("print(t")-1)
	if tRef == nil || tRef.Binding == nil {
		t.Fatalf("ResolveSymbolAt(t) missing")
	}
	members := u.MemberBindingsOf(tRef.Binding)
	if len(members) != 2 || members[0].Name != "a" || members[1].Name != "b" {
		t.Fatalf("MemberBindingsOf(t) = %+v", members)
	}
	// BindingsInScopeAt is ordered innermost scope outward.
	scopeCode := "local outer = 1\nrepeat\n  local inner = 2\n  \nuntil true\n"
	su := analyzeSource(t, uri, []byte(scopeCode), nil)
	scopeOff := strings.Index(scopeCode, "  \n") + 1
	binds := su.BindingsInScopeAt(uri, scopeOff)
	if len(binds) < 2 || binds[0].Name != "inner" || binds[len(binds)-1].Name != "outer" {
		t.Fatalf("BindingsInScopeAt order = %+v", binds)
	}
}

func TestRegressionAnonymousAndImplicitBaseOutline(t *testing.T) {
	uri := source.FileURI("/cart/outline.lua")
	code := "foreach({1}, function(v)\n  local hidden = v\nend)\nfunction print.foo(a)\n  local builtinHidden = a\nend\nobj.a = 1\nfunction obj:m() end\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	names := map[string]*DocumentSymbol{}
	for i := range syms {
		names[syms[i].Name] = &syms[i]
	}
	if _, ok := names["hidden"]; ok {
		t.Fatalf("anonymous function local leaked to top-level outline: %+v", syms)
	}
	if _, ok := names["builtinHidden"]; ok {
		t.Fatalf("builtin-base function local leaked to top-level outline: %+v", syms)
	}
	tSym := names["obj"]
	if tSym == nil || !hasChildName(tSym.Children, "a") || !hasChildName(tSym.Children, "m") {
		t.Fatalf("implicit base table outline = %+v (all=%+v)", tSym, syms)
	}
}

func TestRegressionReceiverHoverDefinitionForms(t *testing.T) {
	uri := source.FileURI("/cart/receivers.lua")
	code := "local t = {sub = {c = 3}}\nprint(t.sub.c)\nprint(t[\"sub\"].c)\nprint((t.sub).c)\nfunction t:m(x) end\nt:m(1)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	needles := []string{"print(t.sub.c)", "print(t[\"sub\"].c)", "print((t.sub).c)"}
	for _, needle := range needles {
		start := strings.Index(code, needle)
		cOff := start + strings.LastIndex(needle, ".c") + 1
		h := u.HoverAt(uri, cOff)
		if h == nil || !strings.Contains(h.Markdown, "c") {
			t.Errorf("hover for receiver %q = %+v", needle, h)
		}
		locs := u.DefinitionsAt(uri, cOff)
		if len(locs) == 0 || !strings.HasPrefix(code[locs[0].Span.Start:], "c") {
			t.Errorf("definition for receiver %q = %+v", needle, locs)
		}
	}
	mCallOff := strings.Index(code, "t:m(1)") + len("t:")
	mh := u.HoverAt(uri, mCallOff)
	if mh == nil || !strings.Contains(mh.Markdown, "function t:m(self, x)") {
		t.Fatalf("method call hover = %+v", mh)
	}
	mlocs := u.DefinitionsAt(uri, mCallOff)
	if len(mlocs) == 0 || strings.TrimSpace(code[mlocs[0].Span.Start:mlocs[0].Span.End]) != "m" {
		t.Fatalf("method call definition = %+v", mlocs)
	}
	for _, completionCode := range []string{
		"local t = {sub = {c = 3}}\n(t).sub.",
		"local t = {sub = {c = 3}}\nt[\"sub\"].\n",
		"local t = {sub = {c = 3}}\nt . sub .\n",
	} {
		cu := analyzeSource(t, uri, []byte(completionCode), nil)
		off := len(completionCode)
		if strings.HasSuffix(completionCode, "\n") {
			off--
		}
		if r := cu.CompleteAt(uri, off); !hasCompletion(r.Items, "c") {
			t.Errorf("receiver completion for %q = %+v", completionCode, r.Items)
		}
	}
}

func TestRegressionDocTagFormattingAndAnnotationSpans(t *testing.T) {
	uri := source.FileURI("/cart/docs.lua")
	code := `---@class Base

---@class Item

---@class Holder
---@field public x Item public field.
---@field [y] Item optional field.

--- Does things.
---@deprecated use g instead
---@type number
---@class Foo : Base
---@field f string field desc
---@alias Bar number
---@enum E
---@param [v] Item optional param
---@param ... Item vararg desc
---@return ... Item return desc
local function g(v, ...) end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	// Hover on g includes all recognized tag formatting branches.
	gOff := strings.Index(code, "local function g") + len("local function ")
	h := u.HoverAt(uri, gOff)
	if h == nil {
		t.Fatal("hover on g missing")
	}
	for _, want := range []string{
		"- **@deprecated** use g instead",
		"- **@type** `number`",
		"- **@class** `Foo` : `Base`",
		"- **@field** `f` (`string`): field desc",
		"- **@alias** `Bar` `number`",
		"- **@enum** `E`",
		"- **@param** `v?` (`Item`): optional param",
		"- **@return** `... Item`: return desc",
	} {
		if !strings.Contains(h.Markdown, want) {
			t.Errorf("hover missing %q:\n%s", want, h.Markdown)
		}
	}
	// Type references on visibility-prefixed/bracketed/variadic annotations.
	itemDeclStart := strings.Index(code, "---@class Item")
	checkRef := func(desc, needle string) {
		t.Helper()
		idx := strings.Index(code, needle)
		if idx < 0 {
			t.Fatalf("needle %q missing", needle)
			return
		}
		off := idx + len(needle) - 1
		locs := u.DefinitionsAt(uri, off)
		if len(locs) != 1 || locs[0].Span.Start != itemDeclStart+len("---@class ") {
			t.Errorf("%s definition = %+v, want Item declaration at %d", desc, locs, itemDeclStart+len("---@class "))
		}
	}
	checkRef("public field type", "---@field public x Item")
	checkRef("bracketed field type", "---@field [y] Item")
	checkRef("bracketed param type", "---@param [v] Item")
	checkRef("vararg param type", "---@param ... Item")
	checkRef("variadic return type", "---@return ... Item")
}

func TestRegressionIncludeMetadataEdgeCases(t *testing.T) {
	urlHeader := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n"
	// All-tabs .p8 include points at the target cart's first tab anchor.
	libAll := urlHeader + "__lua__\nfunction t0() end\n-->8\nfunction t1() end\n"
	mainAll := urlHeader + "__lua__\n#include lib.p8\n"
	mainURI := source.FileURI("/cart/main.p8")
	libURI := source.FileURI("/cart/lib.p8")
	fs := memFS{files: map[string][]byte{"/cart/lib.p8": []byte(libAll)}}
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: "/cart/main.p8", Data: []byte(mainAll)}, fs, config.Default())
	if len(u.Assembled.Includes) != 1 || !u.Assembled.Includes[0].HasTarget {
		t.Fatalf("all-tabs include metadata = %+v", u.Assembled.Includes)
	}
	info := u.Assembled.Includes[0]
	if info.TargetURI != libURI {
		t.Fatalf("all-tabs target URI = %q, want %q", info.TargetURI, libURI)
	}
	if got := libAll[info.TargetSpan.Start:info.TargetSpan.End]; got != "__lua__" {
		t.Fatalf("all-tabs target span = %q (%+v), want __lua__", got, info.TargetSpan)
	}
	fnOff := strings.Index(mainAll, "lib.p8") + 1
	locs := u.DefinitionsAt(mainURI, fnOff)
	if len(locs) != 1 || locs[0].URI != libURI || locs[0].Span != info.TargetSpan {
		t.Fatalf("all-tabs include definition = %+v, want %+v", locs, info.TargetSpan)
	}
	// Empty tab suffix after colon is invalid: no metadata or definition.
	badMain := urlHeader + "__lua__\n#include lib.p8:\n"
	bu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: "/cart/main.p8", Data: []byte(badMain)}, fs, config.Default())
	if len(bu.Assembled.Includes) != 0 {
		t.Fatalf("empty tab suffix produced metadata = %+v", bu.Assembled.Includes)
	}
	badOff := strings.Index(badMain, "lib.p8:") + 1
	if got := bu.DefinitionsAt(mainURI, badOff); len(got) != 0 {
		t.Fatalf("empty tab suffix definition = %+v", got)
	}
	foundDiag := false
	for _, d := range bu.Assembled.Diagnostics {
		if d.Code == "include-invalid-tab" {
			foundDiag = true
		}
	}
	if !foundDiag {
		t.Fatalf("empty tab suffix diagnostics = %+v", bu.Assembled.Diagnostics)
	}
	// Graphics-only .p8 target has no __lua__ code and no definition target.
	gfxLib := urlHeader + "__gfx__\n0000\n"
	gfxMain := urlHeader + "__lua__\n#include gfx.p8\n"
	gfs := memFS{files: map[string][]byte{"/cart/gfx.p8": []byte(gfxLib)}}
	gu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: "/cart/main.p8", Data: []byte(gfxMain)}, gfs, config.Default())
	if len(gu.Assembled.Includes) != 1 || gu.Assembled.Includes[0].HasTarget {
		t.Fatalf("graphics-only include metadata = %+v", gu.Assembled.Includes)
	}
	gfxOff := strings.Index(gfxMain, "gfx.p8") + 1
	if got := gu.DefinitionsAt(mainURI, gfxOff); len(got) != 0 {
		t.Fatalf("graphics-only include definition = %+v", got)
	}
}
