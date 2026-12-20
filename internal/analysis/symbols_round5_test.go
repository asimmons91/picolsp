package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound5MemberSetSourceOrderSnapshots(t *testing.T) {
	uri := source.FileURI("/cart/order5.lua")
	// Uninitialized local has no members before its table assignment.
	code1 := "local t\nprint(t.)\nt = {a = 1}\n"
	u1 := analyzeSource(t, uri, []byte(code1), nil)
	if r := u1.CompleteAt(uri, strings.Index(code1, "print(t.")+len("print(t.")); len(r.Items) != 0 {
		t.Fatalf("future member leaked before assignment: %+v", r.Items)
	}
	paramCode := "local function f(t)\n  print(t.a)\n  t = {a = 1}\nend\n"
	pu := analyzeSource(t, uri, []byte(paramCode), nil)
	paramUse := strings.Index(paramCode, "print(t.a)") + len("print(t.")
	if locs := pu.DefinitionsAt(uri, paramUse); len(locs) != 0 {
		t.Fatalf("future member resolved in parameter before assignment: %+v", locs)
	}
	if h := pu.HoverAt(uri, paramUse); h != nil {
		t.Fatalf("future member hovered before assignment: %+v", h)
	}
	// Table literal reassignment replaces old members for locals.
	code2 := "local t = {old = 1}\nt = {}\nprint(t.)\n"
	u2 := analyzeSource(t, uri, []byte(code2), nil)
	if r := u2.CompleteAt(uri, strings.Index(code2, "print(t.")+len("print(t.")); hasCompletion(r.Items, "old") {
		t.Fatalf("old member survived table reassignment: %+v", r.Items)
	}
	oldUse := strings.Index(code2, "print(t.") + len("print(t.")
	if locs := u2.DefinitionsAt(uri, oldUse); len(locs) != 0 {
		t.Fatalf("old member definition survived table reassignment: %+v", locs)
	}
	// Later field additions do not leak backward into earlier snapshots.
	code3 := "local t = {a = 1}\nprint(t.)\nt.b = 2\nprint(t."
	u3 := analyzeSource(t, uri, []byte(code3), nil)
	if r := u3.CompleteAt(uri, strings.Index(code3, "print(t.")+len("print(t.")); hasCompletion(r.Items, "b") {
		t.Fatalf("future field leaked into earlier completion: %+v", r.Items)
	}
	if !hasCompletion(u3.CompleteAt(uri, len(code3)).Items, "b") {
		t.Fatalf("later field missing after assignment")
	}
	// Self-referential table reassignment sees the previous table value on RHS.
	code4 := "local t = {b = 1}\nt = {a = t.a}\n"
	u4 := analyzeSource(t, uri, []byte(code4), nil)
	rhs := strings.Index(code4, "t.a") + len("t.")
	if locs := u4.DefinitionsAt(uri, rhs); len(locs) != 0 {
		t.Fatalf("RHS resolved to newly defined field: %+v", locs)
	}
	code5 := "local t = {b = 1}\nt = {b = t.b}\n"
	u5 := analyzeSource(t, uri, []byte(code5), nil)
	rhs5 := strings.Index(code5, "t.b}") + len("t.")
	locs := u5.DefinitionsAt(uri, rhs5)
	if len(locs) != 1 || locs[0].Span.Start != strings.Index(code5, "b = 1") {
		t.Fatalf("self-referential field RHS definitions = %+v", locs)
	}
}

func TestRound5FunctionMetadataSourceOrder(t *testing.T) {
	uri := source.FileURI("/cart/fnorder5.lua")
	code := "local f = function(a) end\nprint(f)\nf = 1\nprint(f)\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	first := strings.Index(code, "print(f)") + len("print(")
	later := strings.LastIndex(code, "print(f)") + len("print(")
	h1 := u.HoverAt(uri, first)
	if h1 == nil || !strings.Contains(h1.Markdown, "Function") || !strings.Contains(h1.Markdown, "f(a)") {
		t.Fatalf("earlier function hover lost: %+v", h1)
	}
	h2 := u.HoverAt(uri, later)
	if h2 == nil || strings.Contains(h2.Markdown, "Function") || strings.Contains(h2.Markdown, "f(a)") {
		t.Fatalf("later non-function hover stale: %+v", h2)
	}
	// Missing RHS values overwrite extra targets with nil.
	multi := "local b = function(x) end\nlocal a\na, b = 1\nprint(b)\n"
	mu := analyzeSource(t, uri, []byte(multi), nil)
	mb := strings.Index(multi, "print(b)") + len("print(")
	mh := mu.HoverAt(uri, mb)
	if mh == nil || strings.Contains(mh.Markdown, "Function") || strings.Contains(mh.Markdown, "b(x)") {
		t.Fatalf("missing RHS target kept function metadata: %+v", mh)
	}
	multiTable := "local t = {a = 1}\nlocal u\nu, t = 1\nprint(t.)\n"
	tu := analyzeSource(t, uri, []byte(multiTable), nil)
	if r := tu.CompleteAt(uri, strings.Index(multiTable, "print(t.")+len("print(t.")); hasCompletion(r.Items, "a") {
		t.Fatalf("missing RHS target kept table members: %+v", r.Items)
	}
}

func TestRound5BlockLocalMemberOutlineAndNulEof(t *testing.T) {
	uri := source.FileURI("/cart/block5.lua")
	code := "if true then\n  local t = {a = 1}\n  function t.f() end\n  t.b = 2\nend\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	syms := u.DocumentSymbolsFor(uri)
	if len(syms) != 0 {
		t.Fatalf("block-local table members leaked into outline: %+v", syms)
	}
	// Trailing NUL-truncated blank line is a new line after stripped newline.
	nulCode := "local t = {speed = 2}\nt.\n\x00"
	nu := analyzeSource(t, uri, []byte(nulCode), nil)
	r := nu.CompleteAt(uri, len(nulCode))
	if hasCompletion(r.Items, "speed") {
		t.Fatalf("NUL trailing line still treated as dot member context: %+v", r.Items)
	}
	if !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("NUL trailing line completion missing globals: %+v", r.Items)
	}
	nulComment := "-- note\n\x00"
	cu := analyzeSource(t, uri, []byte(nulComment), nil)
	if r := cu.CompleteAt(uri, len(nulComment)); len(r.Items) == 0 {
		t.Fatalf("completion suppressed after comment + NUL line: %+v", r.Items)
	}
}

func TestRound5TrailingNumericDotNewLine(t *testing.T) {
	uri := source.FileURI("/cart/numline5.lua")
	code := "local x = 1.\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	if r := u.CompleteAt(uri, len(code)); !hasCompletion(r.Items, "print") && !hasCompletion(r.Items, "if") {
		t.Fatalf("completion suppressed on new line after numeric dot: %+v", r.Items)
	}
	inline := "local x = 1."
	iu := analyzeSource(t, uri, []byte(inline), nil)
	if r := iu.CompleteAt(uri, len(inline)); len(r.Items) != 0 {
		t.Fatalf("trailing numeric dot inline completion = %+v", r.Items)
	}
}

func TestRound5MultiLineCommentMemberContextAndRepeatedIncludes(t *testing.T) {
	uri := source.FileURI("/cart/comment5.lua")
	for _, code := range []string{
		"local t = {speed = 2}\nt. --[[\n]] sp",
		"local t = {speed = 2}\nt. --[[\n]] ",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		r := u.CompleteAt(uri, len(code))
		if !hasCompletion(r.Items, "speed") {
			t.Errorf("multi-line comment member completion for %q = %+v", code, r.Items)
		}
	}
	// Repeated include expansions merge completions; signature help is null
	// when expansions disagree.
	files := map[string][]byte{"/cart/lib.lua": []byte("pr")}
	cu, _ := analyzeCartWithFiles(t, "#include lib.lua\nlocal profile = 1\n#include lib.lua\n", files)
	libURI := source.FileURI("/cart/lib.lua")
	lib := "pr"
	if r := cu.CompleteAt(libURI, len(lib)); !hasCompletion(r.Items, "profile") || !hasCompletion(r.Items, "print") {
		t.Fatalf("repeated include completion missing merged globals: %+v", r.Items)
	}
	hoverFiles := map[string][]byte{"/cart/lib.lua": []byte("print")}
	hu, _ := analyzeCartWithFiles(t, "#include lib.lua\nlocal print = 1\n#include lib.lua\n", hoverFiles)
	if h := hu.HoverAt(libURI, 1); h != nil {
		t.Fatalf("differing repeated include hover should be ambiguous: %+v", h)
	}
	sigFiles := map[string][]byte{"/cart/lib.lua": []byte("spr(1, 2, ")}
	su, _ := analyzeCartWithFiles(t, "#include lib.lua\n#include lib.lua\n", sigFiles)
	sh := su.SignatureHelpAt(libURI, len("spr(1, 2, "))
	if sh == nil || len(sh.Signatures) == 0 || !strings.HasPrefix(sh.Signatures[0].Label, "spr(") || sh.ActiveParameter != 2 {
		t.Fatalf("repeated include signature help = %+v", sh)
	}
}

func TestRound5StaticStringKeyDefinitionsAndMiscCoverage(t *testing.T) {
	uri := source.FileURI("/cart/keys5.lua")
	code := "local t = { foo = 1, [\"bar\"] = 2 }\nprint(t[\"bar\"])\nt[\"baz\"] = 3\nprint(t[\"baz\"])\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	for _, tc := range []struct {
		needle string
		name   string
	}{
		{`["bar"]`, "bar"},
		{`["baz"] = 3`, "baz"},
	} {
		off := strings.Index(code, tc.needle) + 2
		locs := u.DefinitionsAt(uri, off)
		if len(locs) == 0 || strings.TrimSpace(code[locs[0].Span.Start:locs[0].Span.End]) != tc.name {
			t.Errorf("string key %q definition = %+v", tc.needle, locs)
		}
		if h := u.HoverAt(uri, off); h == nil || !strings.Contains(h.Markdown, tc.name) {
			t.Errorf("string key %q hover = %+v", tc.needle, h)
		}
	}
	// Unknown doc tag rendered raw on hover.
	docCode := "--- Summary.\n---@unknown thing\nlocal x = 1\nprint(x)\n"
	du := analyzeSource(t, uri, []byte(docCode), nil)
	dh := du.HoverAt(uri, strings.Index(docCode, "print(x)")+len("print("))
	if dh == nil || !strings.Contains(dh.Markdown, "@unknown thing") {
		t.Fatalf("unknown doc tag hover = %+v", dh)
	}
	// Table field string receiver suppresses member suggestions.
	fieldStr := "local t = {s = \"hi\"}\nt.s:"
	fu := analyzeSource(t, uri, []byte(fieldStr), nil)
	if r := fu.CompleteAt(uri, len(fieldStr)); len(r.Items) != 0 {
		t.Fatalf("field string receiver completion = %+v", r.Items)
	}
	libURI := source.FileURI("/cart/lib.lua")
	// Repeated include hover is ambiguous when expansions resolve differently.
	hoverFiles := map[string][]byte{"/cart/lib.lua": []byte("print")}
	hu, _ := analyzeCartWithFiles(t, "#include lib.lua\nlocal print = 1\n#include lib.lua\n", hoverFiles)
	if h := hu.HoverAt(libURI, 1); h != nil {
		t.Fatalf("differing repeated include hover should be ambiguous: %+v", h)
	}
	// Included-file signature help maps through source map.
	sigFiles := map[string][]byte{"/cart/lib.lua": []byte("spr(1, 2, ")}
	su, _ := analyzeCartWithFiles(t, "#include lib.lua\n", sigFiles)
	sh := su.SignatureHelpAt(libURI, len("spr(1, 2, "))
	if sh == nil || len(sh.Signatures) == 0 || !strings.HasPrefix(sh.Signatures[0].Label, "spr(") || sh.ActiveParameter != 2 {
		t.Fatalf("included signature help = %+v", sh)
	}
	// Multi-origin definitions sort by URI and include both files.
	defFiles := map[string][]byte{
		"/cart/lib.lua": []byte("function helper() end\n"),
	}
	cu, cartURI := analyzeCartWithFiles(t, "#include lib.lua\nfunction helper() end\nhelper()\n", defFiles)
	callOff := strings.Index(string(cu.OriginSources[cartURI]), "helper()") + 1
	locs := cu.DefinitionsAt(cartURI, callOff)
	if len(locs) != 2 || locs[0].URI > locs[1].URI {
		t.Fatalf("multi-origin definitions = %+v", locs)
	}
	// Multi-region cart document symbols map both __lua__ regions.
	header := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n"
	multiCart := header + "__lua__\nfunction a() end\n__lua__\nfunction b() end\n"
	multiURI := source.FileURI("/cart/multi.p8")
	mu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: multiURI, Path: "/cart/multi.p8", Data: []byte(multiCart)}, memFS{files: map[string][]byte{}}, config.Default())
	msyms := mu.DocumentSymbolsFor(multiURI)
	if len(msyms) != 1 || !hasChildName(msyms[0].Children, "a") || !hasChildName(msyms[0].Children, "b") {
		t.Fatalf("multi-region cart document symbols = %+v", msyms)
	}
	// Three-tab .p8:1 includes the middle tab and points metadata at its marker.
	p8Lib := header + "__lua__\na = 1\n-->8\nb = 2\n-->8\nc = 3\n"
	main := header + "__lua__\n#include lib.p8:1\n"
	mURI := source.FileURI("/cart/main.p8")
	lURI := source.FileURI("/cart/lib.p8")
	pfs := memFS{files: map[string][]byte{"/cart/lib.p8": []byte(p8Lib)}}
	pu := Analyze(assembly.Root{Kind: assembly.RootCart, URI: mURI, Path: "/cart/main.p8", Data: []byte(main)}, pfs, config.Default())
	if len(pu.Assembled.Includes) != 1 || !pu.Assembled.Includes[0].HasTarget {
		t.Fatalf("middle-tab include metadata = %+v", pu.Assembled.Includes)
	}
	info := pu.Assembled.Includes[0]
	if info.TargetURI != lURI || p8Lib[info.TargetSpan.Start:info.TargetSpan.End] != "-->8" {
		t.Fatalf("middle-tab target = %q %+v", info.TargetURI, info.TargetSpan)
	}
	flat := string(pu.Assembled.Text)
	if strings.Contains(flat, "a = 1") || !strings.Contains(flat, "b = 2") || strings.Contains(flat, "c = 3") {
		t.Fatalf("middle-tab include flat text = %q", flat)
	}
}
