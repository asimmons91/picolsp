package analysis

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound4ClassGlobalAndDuplicateFieldsOutline(t *testing.T) {
	uri := source.FileURI("/cart/class4.lua")
	code := "---@class Entity\n---@field x number\nEntity = {}\nfunction Entity:update() end\nEntity.y = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	if len(syms) != 1 || syms[0].Name != "Entity" || syms[0].Kind != "class" {
		t.Fatalf("global class outline = %+v", syms)
	}
	ent := syms[0]
	for _, want := range []string{"x", "update", "y"} {
		if !hasChildName(ent.Children, want) {
			t.Errorf("global class missing child %q: %+v", want, ent.Children)
		}
	}
	// Duplicate class annotation and runtime field definitions merge into one child.
	dupCode := "---@class Vec\n---@field x number\nlocal Vec = {x = 0}\nVec.x = 1\n"
	du := analyzeSource(t, uri, []byte(dupCode), nil)
	dsyms := du.DocumentSymbolsFor(uri)
	vec := findDocumentSymbol(dsyms, "Vec")
	if vec == nil {
		t.Fatalf("duplicate field class missing: %+v", dsyms)
	}
	xCount := 0
	for _, ch := range vec.Children {
		if ch.Name == "x" {
			xCount++
		}
	}
	if xCount != 1 {
		t.Fatalf("duplicate class field outline x count = %d children=%+v", xCount, vec.Children)
	}
}

func TestRound4ScopeEOFNoLeak(t *testing.T) {
	uri := source.FileURI("/cart/scope4.lua")
	for _, tc := range []struct {
		code string
		leak string
	}{
		{"repeat\n  local r = 1\nuntil true\n", "r"},
		{"if (true) local x = 1\n", "x"},
		{"while (false) local w = 1\n", "w"},
	} {
		u := analyzeSource(t, uri, []byte(tc.code), nil)
		r := u.CompleteAt(uri, len(tc.code))
		if hasCompletion(r.Items, tc.leak) {
			t.Errorf("scope local %q leaked at EOF for %q: %+v", tc.leak, tc.code, r.Items)
		}
	}
}

func TestRound4NonFunctionAssignmentMetadataAndMemberHistory(t *testing.T) {
	uri := source.FileURI("/cart/reassign4.lua")
	code := "local f = function(a) end\nf = 1\nprint(f)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	useOff := strings.Index(code, "print(f)") + len("print(")
	h := u.HoverAt(uri, useOff)
	if h == nil || strings.Contains(h.Markdown, "f(a)") || strings.Contains(h.Markdown, "Function") {
		t.Fatalf("local function stale hover after non-function assignment = %+v", h)
	}
	compCode := "local f = function(a) end\nf = 1\nf"
	cu := analyzeSource(t, uri, []byte(compCode), nil)
	item := findCompletion(cu.CompleteAt(uri, len(compCode)).Items, "f")
	if item == nil || item.Kind != "variable" || !strings.Contains(item.Detail, "local") || strings.Contains(item.Detail, "f(a") {
		t.Fatalf("local stale completion after non-function assignment = %+v", item)
	}
	globalCode := "function g(a) end\ng = 1\ng()\n"
	gu := analyzeSource(t, uri, []byte(globalCode), nil)
	gh := gu.HoverAt(uri, strings.Index(globalCode, "g()"))
	if gh == nil || strings.Contains(gh.Markdown, "g(a)") || strings.Contains(gh.Markdown, "Function") {
		t.Fatalf("global function stale hover = %+v", gh)
	}
	memberCode := "local t = {}\nfunction t.f(a) end\nt.f = 1\nt.f()\n"
	mu := analyzeSource(t, uri, []byte(memberCode), nil)
	mh := mu.HoverAt(uri, strings.Index(memberCode, "t.f()")+len("t."))
	if mh == nil || strings.Contains(mh.Markdown, "f(a)") || strings.Contains(mh.Markdown, "Function") {
		t.Fatalf("member function stale hover = %+v", mh)
	}
	paramCode := "---@param x number\nlocal function f(x)\n  x = 1\n  x\nend\n"
	pu := analyzeSource(t, uri, []byte(paramCode), nil)
	pOff := strings.Index(paramCode, "  x = 1") + len("  ")
	ph := pu.HoverAt(uri, strings.Index(paramCode, "  x\nend")+len("  "))
	if ph == nil || !strings.Contains(ph.Markdown, "Parameter") {
		t.Fatalf("parameter kind lost after assignment: %+v", ph)
	}
	_ = pOff
	// Non-table assignment invalidates static members at that point.
	histCode := "local t = {a = 1}\nprint(t.a)\nt = nil\nprint(t.a)\nt.\n"
	tu := analyzeSource(t, uri, []byte(histCode), nil)
	firstUse := strings.Index(histCode, "print(t.a)")
	if locs := tu.DefinitionsAt(uri, firstUse+len("print(t.")); len(locs) == 0 {
		t.Fatalf("earlier table member definition lost after later nil assignment")
	}
	secondUse := strings.LastIndex(histCode, "print(t.a)")
	if locs := tu.DefinitionsAt(uri, secondUse+len("print(t.")); len(locs) != 0 {
		t.Fatalf("table member definition survived nil assignment: %+v", locs)
	}
	if h := tu.HoverAt(uri, secondUse+len("print(t.")); h != nil {
		t.Fatalf("table member hover survived nil assignment: %+v", h)
	}
	if r := tu.CompleteAt(uri, strings.LastIndex(histCode, "t.")+2); hasCompletion(r.Items, "a") {
		t.Fatalf("member completion survived nil assignment: %+v", r.Items)
	}
}

func TestRound4BuiltinGlobalPrecollection(t *testing.T) {
	uri := source.FileURI("/cart/pre4.lua")
	for _, code := range []string{
		"print.foo = 1\nprint = {}\nprint.",
		"print = {}\nprint.foo = 1\nprint.",
		"function print.foo(a) end\nprint = {}\nprint.",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code))
		if !hasCompletion(r.Items, "foo") {
			t.Errorf("precollected global member completion for %q = %+v", code, r.Items)
		}
	}
	// A local shadow inside a function must not precollect a user global.
	localShadow := "local function setup()\n  local print = {}\n  print = 1\nend\nprint.foo = 1\nprint."
	lu := analyzeSource(t, uri, []byte(localShadow), nil)
	if r := lu.CompleteAt(uri, len(localShadow)); hasCompletion(r.Items, "foo") {
		t.Fatalf("local function shadow precollected builtin global: %+v", r.Items)
	}
	genShadow := "for _, print in pairs({}) do\n  print = 1\nend\nprint.foo = 1\nprint."
	gu := analyzeSource(t, uri, []byte(genShadow), nil)
	if r := gu.CompleteAt(uri, len(genShadow)); hasCompletion(r.Items, "foo") {
		t.Fatalf("generic-for local shadow precollected builtin global: %+v", r.Items)
	}
	defCode := "print.foo = 1\nprint = {}\nprint.foo = 2\n"
	du := analyzeSource(t, uri, []byte(defCode), nil)
	fooOff := strings.Index(defCode, "print.foo") + len("print.")
	if locs := du.DefinitionsAt(uri, fooOff); len(locs) == 0 {
		t.Fatalf("precollected global member definitions missing")
	}
}

func TestRound4IncludedEOFQuirksAndMultiRegion(t *testing.T) {
	uri := source.FileURI("/cart/inc4.lua")
	for _, lib := range []string{"local x = 1\nx\r", "local x = 1\nx\x00"} {
		files := map[string][]byte{"/cart/lib.lua": []byte(lib)}
		u, _ := analyzeCartWithFiles(t, "#include lib.lua\n", files)
		libURI := source.FileURI("/cart/lib.lua")
		r := u.CompleteAt(libURI, len(lib))
		if !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") && !hasCompletion(r.Items, "x") {
			t.Errorf("included EOF quirk completion for %q = %+v", lib, r.Items)
		}
	}
	// Cart with a second __lua__ region beginning with a blank CRLF line.
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na = 1\n__lua__\n\r\nb = 2\n"
	cartURI := source.FileURI("/cart/main.p8")
	cu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: cartURI, Path: "/cart/main.p8", Data: []byte(cartText)}, memFS{files: map[string][]byte{}}, config.Default())
	afterFirst := strings.Index(cartText, "__lua__\n") + len("__lua__\n")
	second := afterFirst + strings.Index(cartText[afterFirst:], "__lua__\n") + len("__lua__\n")
	if r := cu.CompleteAt(cartURI, second); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("second __lua__ leading blank completion = %+v", r.Items)
	}
	_ = uri
}

func TestRound4NumericTrailingDotAndQuestionSnippet(t *testing.T) {
	uri := source.FileURI("/cart/snip4.lua")
	for _, code := range []string{"x = 1.", "x = 2.5"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		off := len(code)
		if strings.HasSuffix(code, "5") {
			off = len(code) - 1 // inside numeric literal
		}
		if r := u.CompleteAt(uri, off); len(r.Items) != 0 {
			t.Errorf("completion at numeric literal %q = %+v", code, r.Items)
		}
	}
	q := "?"
	qu := analyzeSource(t, uri, []byte(q), nil)
	r := qu.CompleteAt(uri, len(q))
	if len(r.Items) != 1 || r.Items[0].Label != "? print" || r.Items[0].InsertText != "?$1" ||
		r.Items[0].ReplaceSpan.Start != 0 || r.Items[0].ReplaceSpan.End != 1 {
		t.Fatalf("? snippet completion = %+v", r.Items)
	}
	snippets := curatedSnippets()
	want := []string{"if", "if-else", "for", "while", "repeat", "function", "local function", "? print"}
	if len(snippets) != len(want) {
		t.Fatalf("snippet count = %d, want %d", len(snippets), len(want))
	}
	for i, sn := range snippets {
		if sn.Label != want[i] || sn.InsertText == "" {
			t.Errorf("snippet[%d] = %+v", i, sn)
		}
		if strings.HasPrefix(sn.Label, "?") && sn.FilterText != "?" && sn.Detail == "" {
			t.Errorf("? snippet metadata = %+v", sn)
		}
	}
}

func TestRound4SuppressionAndUnclosedSignatureHelp(t *testing.T) {
	uri := source.FileURI("/cart/sup4.lua")
	for _, code := range []string{"local x = \"pr\n", "--[[pr\n"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		if r := u.CompleteAt(uri, len(code)); len(r.Items) == 0 {
			t.Errorf("completion suppressed on new line after %q", code)
		}
	}
	sig := "print(1, --[[pr\n"
	su := analyzeSource(t, uri, []byte(sig), nil)
	if sh := su.SignatureHelpAt(uri, len(sig)); sh == nil {
		t.Fatalf("signature help suppressed after unfinished long comment newline")
	}
	// Unclosed string-call sugar at EOF still provides signature help.
	for _, code := range []string{"print \"abc", "print [[abc"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		sh := u.SignatureHelpAt(uri, len(code))
		if sh == nil || len(sh.Signatures) == 0 || !strings.HasPrefix(sh.Signatures[0].Label, "print(") {
			t.Errorf("unclosed string-call signature help for %q = %+v", code, sh)
		}
	}
	// Bare-CR line terminator at EOF behaves like a new line.
	cr := "-- note\r"
	cu := analyzeSource(t, uri, []byte(cr), nil)
	if r := cu.CompleteAt(uri, len(cr)); len(r.Items) == 0 {
		t.Fatalf("bare-CR EOF completion empty")
	}
	crSig := "print(\n-- note\r"
	csu := analyzeSource(t, uri, []byte(crSig), nil)
	if sh := csu.SignatureHelpAt(uri, len(crSig)); sh == nil {
		t.Fatalf("bare-CR EOF signature help nil")
	}
}

func TestRound4StringAnnotationsCallbacksAndStaticIndexRefs(t *testing.T) {
	uri := source.FileURI("/cart/annot4.lua")
	for _, code := range []string{
		"---@type string\nlocal t = {a = 1}\nt.",
		"---@type string?\nlocal t = {a = 1}\nt.",
		"---@param s string\nlocal function f(s)\n  s:",
		"---@return string\nlocal function g() end\ng:",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		if r := u.CompleteAt(uri, len(code)); len(r.Items) != 0 {
			t.Errorf("string annotation receiver completion for %q = %+v", code, r.Items)
		}
	}
	// Callback completion, hover, signature help, and null definition.
	comp := "_d"
	cu := analyzeSource(t, uri, []byte(comp), nil)
	cr := cu.CompleteAt(uri, len(comp))
	draw := findCompletion(cr.Items, "_draw")
	if draw == nil || draw.Kind != "function" || !strings.HasPrefix(draw.SortText, "4:") {
		t.Fatalf("callback completion = %+v", draw)
	}
	callCode := "_draw()"
	hu := analyzeSource(t, uri, []byte(callCode), nil)
	h := hu.HoverAt(uri, 1)
	if h == nil || !strings.Contains(h.Markdown, "pico-8_manual.html#_DRAW") {
		t.Fatalf("callback hover = %+v", h)
	}
	if locs := hu.DefinitionsAt(uri, 1); len(locs) != 0 {
		t.Fatalf("callback definition = %+v", locs)
	}
	sigCode := "_draw("
	su := analyzeSource(t, uri, []byte(sigCode), nil)
	if sh := su.SignatureHelpAt(uri, len(sigCode)); sh == nil || len(sh.Signatures) == 0 || sh.Signatures[0].Label != "_draw()" {
		t.Fatalf("callback signature help = %+v", sh)
	}
	// Static string-index keys resolve to static member definitions.
	idxCode := "local t = {sub = {c = 3}}\nprint(t[\"sub\"].c)\n"
	iu := analyzeSource(t, uri, []byte(idxCode), nil)
	keyOff := strings.Index(idxCode, `"sub"`) + 2
	locs := iu.DefinitionsAt(uri, keyOff)
	if len(locs) == 0 || strings.TrimSpace(idxCode[locs[0].Span.Start:locs[0].Span.End]) != "sub" {
		t.Fatalf("static index key definition = %+v", locs)
	}
	if h := iu.HoverAt(uri, keyOff); h == nil || !strings.Contains(h.Markdown, "sub") {
		t.Fatalf("static index key hover = %+v", h)
	}
	// Long-string call sugar signature help.
	for _, code := range []string{"print [[hello]]", "print [=[hello]=]"} {
		start := strings.Index(code, "hello")
		u := analyzeSource(t, uri, []byte(code), nil)
		sh := u.SignatureHelpAt(uri, start+2)
		if sh == nil || len(sh.Signatures) == 0 || sh.ActiveParameter != 0 {
			t.Errorf("long-string call sugar signature help for %q = %+v", code, sh)
		}
	}
}

func TestRound4AllTabsIncludeDefinitionAndMetadataErrors(t *testing.T) {
	header := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n"
	lib := header + "__lua__\nfunction t0() end;\n-->8\nfunction t1() end\n"
	main := header + "__lua__\n#include lib.p8\nt1()\n"
	mainURI := source.FileURI("/cart/main.p8")
	libURI := source.FileURI("/cart/lib.p8")
	fs := memFS{files: map[string][]byte{"/cart/lib.p8": []byte(lib)}}
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: "/cart/main.p8", Data: []byte(main)}, fs, config.Default())
	callOff := strings.Index(main, "t1()") + 1
	locs := u.DefinitionsAt(mainURI, callOff)
	if len(locs) != 1 || locs[0].URI != libURI {
		t.Fatalf("all-tabs p8 definition = %+v", locs)
	}
	if got := lib[locs[0].Span.Start:locs[0].Span.End]; got != "t1" {
		t.Fatalf("all-tabs p8 definition span = %q, want t1", got)
	}
	// Valid include metadata records the directive span.
	if len(u.Assembled.Includes) != 1 {
		t.Fatalf("valid include metadata missing: %+v", u.Assembled.Includes)
	}
	inc := u.Assembled.Includes[0]
	if got := main[inc.DirectiveSpan.Start:inc.DirectiveSpan.End]; got != "#include lib.p8" {
		t.Fatalf("directive span = %q", got)
	}
	// Missing/unsupported/directory/non-regular/read-error targets emit no metadata.
	badMain := header + "__lua__\n#include missing.lua\n#include somedir\n#include weird.txt\n#include unreadable.lua\n"
	badURI := source.FileURI("/cart/bad.p8")
	res := testIncludeResolver{
		infos: map[string]assembly.FileInfo{
			"/cart/somedir":        {IsDir: true},
			"/cart/weird.txt":      {},
			"/cart/unreadable.lua": {IsRegular: true},
		},
		readErr: map[string]error{"/cart/unreadable.lua": errors.New("boom")},
	}
	bu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: badURI, Path: "/cart/bad.p8", Data: []byte(badMain)}, res, config.Default())
	if len(bu.Assembled.Includes) != 0 {
		t.Fatalf("failed include targets produced metadata: %+v", bu.Assembled.Includes)
	}
	for _, needle := range []string{"missing.lua", "somedir", "weird.txt", "unreadable.lua"} {
		off := strings.Index(badMain, needle) + 1
		if got := bu.DefinitionsAt(badURI, off); len(got) != 0 {
			t.Errorf("failed include %q definition = %+v", needle, got)
		}
	}
}

type testIncludeResolver struct {
	infos   map[string]assembly.FileInfo
	readErr map[string]error
}

func (r testIncludeResolver) Stat(path string) (assembly.FileInfo, error) {
	if info, ok := r.infos[path]; ok {
		return info, nil
	}
	return assembly.FileInfo{}, os.ErrNotExist
}

func (r testIncludeResolver) ReadFile(path string) ([]byte, error) {
	if err, ok := r.readErr[path]; ok {
		return nil, err
	}
	return nil, os.ErrNotExist
}

func (r testIncludeResolver) URI(path string) string { return source.FileURI(path) }

func TestRound4NestedIncludeJoinedMarkerSuppression(t *testing.T) {
	header := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n"
	lib := header + "__lua__\n#include other.lua\n-->8\nb = 2\n"
	main := header + "__lua__\n#include lib.p8\n"
	mainURI := source.FileURI("/cart/main.p8")
	libURI := source.FileURI("/cart/lib.p8")
	fs := memFS{files: map[string][]byte{"/cart/lib.p8": []byte(lib)}}
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mainURI, Path: "/cart/main.p8", Data: []byte(main)}, fs, config.Default())
	// Start of b=2 sits exactly at the suppression end after marker joining.
	bOff := strings.Index(lib, "b = 2")
	r := u.CompleteAt(libURI, bOff)
	if !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("completion at next-tab token start suppressed: %+v", r.Items)
	}
}

func TestRound4MalformedCartTabRangeClamp(t *testing.T) {
	u, cartURI := analyzeCartWithFiles(t, "function a()\n-->8\nfunction b() end\n", nil)
	syms := u.DocumentSymbolsFor(cartURI)
	if len(syms) != 2 || len(syms[0].Children) == 0 {
		t.Fatalf("malformed cart outline = %+v", syms)
	}
	tab0 := syms[0]
	if tab0.Children[0].Range.Start < tab0.Range.Start || tab0.Children[0].Range.End > tab0.Range.End {
		t.Fatalf("child range escapes tab range: child=%+v tab=%+v", tab0.Children[0].Range, tab0.Range)
	}
}

func TestRound4TopLevelBlockLocalsOmittedFromOutline(t *testing.T) {
	uri := source.FileURI("/cart/outline4.lua")
	code := "if true then\n  local x = 1\nend\nfor i = 1, 2 do\n  local y = 2\nend\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	if findDocumentSymbol(syms, "x") != nil || findDocumentSymbol(syms, "y") != nil {
		t.Fatalf("block locals leaked into top-level outline: %+v", syms)
	}
}
