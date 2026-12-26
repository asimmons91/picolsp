package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func analyzeRawCart(t *testing.T, data string) (*Unit, string) {
	t.Helper()
	uri := source.FileURI("/cart/main.p8")
	return Analyze(assembly.Root{
		Kind: assembly.RootCart, URI: uri, Path: "/cart/main.p8", Data: []byte(data),
	}, memFS{}, config.Default()), uri
}

func glyphItems(items []CompletionItem) []CompletionItem {
	var out []CompletionItem
	for _, item := range items {
		if item.Kind == "snippet" && strings.HasPrefix(item.FilterText, "p8-") {
			out = append(out, item)
		}
	}
	return out
}

func TestGlyphCompletionItemShapeAndReplacement(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")
	code := "local x = p8-u"
	u := analyzeSource(t, uri, []byte(code), nil)
	res := u.CompleteAt(uri, len(code))
	if len(res.Items) != 1 {
		t.Fatalf("p8-u completion = %+v", res.Items)
	}
	item := res.Items[0]
	if item.Label != "⬆️ Up button" {
		t.Errorf("label = %q", item.Label)
	}
	if item.Kind != "snippet" {
		t.Errorf("kind = %q", item.Kind)
	}
	if item.FilterText != "p8-up" || item.SortText != "6:p8-up" {
		t.Errorf("filter/sort = %q / %q", item.FilterText, item.SortText)
	}
	if item.InsertText != "\u2b06\ufe0f" || item.InsertTextFormat != "plaintext" {
		t.Errorf("insert = %q format=%q", item.InsertText, item.InsertTextFormat)
	}
	if item.Detail != "P8SCII 148 · button 2" {
		t.Errorf("detail = %q", item.Detail)
	}
	if !strings.Contains(item.Documentation, "P8SCII glyph") ||
		!strings.Contains(item.Documentation, "`p8-up`") ||
		!strings.Contains(item.Documentation, "`chr(148)`") ||
		!strings.Contains(item.Documentation, "Button 2") ||
		!strings.Contains(item.Documentation, "pico-8_manual.html#BTN") {
		t.Errorf("documentation = %q", item.Documentation)
	}
	if item.ReplaceURI != uri {
		t.Errorf("replace URI = %q", item.ReplaceURI)
	}
	if item.ReplaceSpan.Start != len("local x = ") || item.ReplaceSpan.End != len(code) {
		t.Errorf("replace span = %+v", item.ReplaceSpan)
	}
	if item.Deprecated {
		t.Error("glyph item marked deprecated")
	}

	// Non-button glyph omits button detail/link.
	heartCode := "s = p8-heart"
	hu := analyzeSource(t, uri, []byte(heartCode), nil)
	hres := hu.CompleteAt(uri, len(heartCode))
	if len(hres.Items) != 1 {
		t.Fatalf("p8-heart completion = %+v", hres.Items)
	}
	heart := hres.Items[0]
	if heart.Label != "♥ Heart" || heart.Detail != "P8SCII 135" || heart.SortText != "6:p8-heart" {
		t.Errorf("heart item = %+v", heart)
	}
	if strings.Contains(heart.Documentation, "pico-8_manual.html") || strings.Contains(heart.Documentation, "Button") {
		t.Errorf("heart documentation unexpectedly has button link: %q", heart.Documentation)
	}
}

func TestGlyphCompletionPrefixesAndOrdering(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")
	code := "x = p8-"
	u := analyzeSource(t, uri, []byte(code), nil)
	res := u.CompleteAt(uri, len(code))
	if len(res.Items) != 45 {
		t.Fatalf("p8- completion count = %d, want 45", len(res.Items))
	}
	prev := ""
	for _, item := range res.Items {
		if item.Kind != "snippet" {
			t.Errorf("unexpected non-glyph item %+v", item)
		}
		if item.FilterText <= prev {
			t.Errorf("aliases not sorted: %q after %q", item.FilterText, prev)
		}
		prev = item.FilterText
		if !strings.HasPrefix(item.SortText, "6:") {
			t.Errorf("sortText %q lacks 6: group", item.SortText)
		}
	}

	stars := "x = p8-star-"
	su := analyzeSource(t, uri, []byte(stars), nil)
	sres := su.CompleteAt(uri, len(stars))
	if len(sres.Items) != 2 || sres.Items[0].FilterText != "p8-star-5p" || sres.Items[1].FilterText != "p8-star-throwing" {
		t.Fatalf("p8-star- completion = %+v", sres.Items)
	}

	unknown := "x = p8-zz"
	uu := analyzeSource(t, uri, []byte(unknown), nil)
	if r := uu.CompleteAt(uri, len(unknown)); len(r.Items) != 0 {
		t.Fatalf("unknown alias returned %+v", r.Items)
	}

	// Exact alias and question-mark print shorthand both replace only the alias.
	exact := "?p8-up"
	eu := analyzeSource(t, uri, []byte(exact), nil)
	er := eu.CompleteAt(uri, len(exact))
	if len(er.Items) != 1 || er.Items[0].ReplaceSpan.Start != 1 || er.Items[0].ReplaceSpan.End != len(exact) {
		t.Fatalf("?p8-up completion = %+v", er.Items)
	}
}

func TestGlyphCompletionIncompletePrefixSignaling(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")
	cases := []struct {
		name           string
		code           string
		wantIncomplete bool
		wantItems      int
	}{
		{"p prefix", "x = p", true, -1},
		{"p8 prefix", "x = p8", true, 0},
		{"p8- trigger", "x = p8-", false, 45},
		{"p8-u trigger", "x = p8-u", false, 1},
		{"unknown trigger", "x = p8-zz", false, 0},
		{"p8foo", "x = p8foo", false, 0},
		{"empty prefix", "x = ", false, -1},
		{"non-alias prefix", "x = pr", false, -1},
		{"uppercase prefix", "x = P", false, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := analyzeSource(t, uri, []byte(tc.code), nil)
			res := u.CompleteAt(uri, len(tc.code))
			if res.IsIncomplete != tc.wantIncomplete {
				t.Fatalf("IsIncomplete = %v, want %v (items=%d)", res.IsIncomplete, tc.wantIncomplete, len(res.Items))
			}
			if tc.wantItems >= 0 && len(res.Items) != tc.wantItems {
				t.Fatalf("items = %d, want %d", len(res.Items), tc.wantItems)
			}
		})
	}
}

func TestGlyphCompletionBoundariesAndNonTriggers(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")
	cases := []struct {
		name string
		code string
	}{
		{"p8 alone", "x = p8"},
		{"p8foo", "x = p8foo"},
		{"uppercase", "x = P8-up"},
		{"left letter", "x = xp8-up"},
		{"left underscore", "x = _p8-up"},
		{"left glyph", "x = ♥p8-up"},
		{"left hyphen", "x = a-p8-up"},
		{"subtraction", "x = a-b"},
		{"member dot", "local t = {}\nt.p8-u"},
		{"member colon", "local s = \"\"\ns:p8-u"},
	}
	for _, tc := range cases {
		u := analyzeSource(t, uri, []byte(tc.code), nil)
		res := u.CompleteAt(uri, len(tc.code))
		if got := glyphItems(res.Items); len(got) != 0 {
			t.Errorf("%s: unexpected glyph items %+v", tc.name, got)
		}
	}

	// Cursor in the middle of the alias (next byte is still an alias byte).
	mid := "x = p8-up"
	u := analyzeSource(t, uri, []byte(mid), nil)
	if got := glyphItems(u.CompleteAt(uri, len(mid)-1).Items); len(got) != 0 {
		t.Fatalf("mid-token completion returned glyph items %+v", got)
	}

	// A non-trigger completion still works normally and never includes glyph items.
	normal := "local helper = 1\nhel"
	nu := analyzeSource(t, uri, []byte(normal), nil)
	nres := nu.CompleteAt(uri, len(normal))
	if !hasCompletion(nres.Items, "helper") {
		t.Fatalf("normal completion lost helper: %+v", nres.Items)
	}
	if got := glyphItems(nres.Items); len(got) != 0 {
		t.Fatalf("normal completion included glyphs: %+v", got)
	}
}

func TestGlyphCompletionContexts(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")

	positive := []struct {
		name string
		code string
		off  int
	}{
		{"short string", "s = \"p8-u\"", strings.LastIndex("s = \"p8-u\"", "\"")},
		{"single string", "s = 'p8-up'", strings.LastIndex("s = 'p8-up'", "'")},
		{"long string", "s = [[p8-up]]", strings.Index("s = [[p8-up]]", "]]")},
		{"line comment", "-- p8-up", len("-- p8-up")},
		{"slash comment", "// p8-up", len("// p8-up")},
		{"long comment", "--[[p8-up]]", strings.Index("--[[p8-up]]", "]]")},
		{"unterminated string", "s = \"p8-up", len("s = \"p8-up")},
		{"unterminated long comment", "--[[p8-up", len("--[[p8-up")},
		{"after string code", "s = \"x\" p8-up", len("s = \"x\" p8-up")},
		{"after plus boundary", "x = 1+p8-up", len("x = 1+p8-up")},
	}
	for _, tc := range positive {
		u := analyzeSource(t, uri, []byte(tc.code), nil)
		res := u.CompleteAt(uri, tc.off)
		glyphs := glyphItems(res.Items)
		if len(glyphs) != 1 || glyphs[0].FilterText != "p8-up" {
			t.Errorf("%s: glyph completion = %+v (all=%+v)", tc.name, glyphs, res.Items)
		}
		for _, item := range res.Items {
			if item.Kind != "snippet" {
				t.Errorf("%s: non-glyph item in suppressed context: %+v", tc.name, item)
			}
		}
	}

	// In strings/comments, non-trigger completion stays suppressed.
	for _, code := range []string{"s = \"pr", "--[[pr"} {
		u := analyzeSource(t, uri, []byte(code), nil)
		res := u.CompleteAt(uri, len(code))
		if len(res.Items) != 0 {
			t.Errorf("non-trigger completion in literal context %q = %+v", code, res.Items)
		}
	}

	// Numeric literal still suppresses completion.
	for _, code := range []string{"x = 1.", "x = 2.5"} {
		off := len(code)
		if strings.HasSuffix(code, "5") {
			off--
		}
		u := analyzeSource(t, uri, []byte(code), nil)
		if r := u.CompleteAt(uri, off); len(r.Items) != 0 {
			t.Errorf("numeric completion %q = %+v", code, r.Items)
		}
	}
}

func TestGlyphCompletionCartAndIncludeRestrictions(t *testing.T) {
	// Root .p8 header and non-code sections never offer glyph items.
	header := "pico-8 cartridge // p8-up\nversion 43\n__lua__\nx=1\n__gfx__\np8-up\n"
	hu, headerURI := analyzeRawCart(t, header)
	headerOff := strings.Index(header, "p8-up") + len("p8-up")
	if got := glyphItems(hu.CompleteAt(headerURI, headerOff).Items); len(got) != 0 {
		t.Errorf("header glyph completion = %+v", got)
	}
	gfxOff := strings.LastIndex(header, "p8-up") + len("p8-up")
	if got := glyphItems(hu.CompleteAt(headerURI, gfxOff).Items); len(got) != 0 {
		t.Errorf("__gfx__ glyph completion = %+v", got)
	}

	// -->8 marker comment lines are excluded.
	marker := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\na=1\n-->8 p8-up\nb=2\n"
	mu, markerURI := analyzeRawCart(t, marker)
	markerOff := strings.Index(marker, "p8-up") + len("p8-up")
	if got := glyphItems(mu.CompleteAt(markerURI, markerOff).Items); len(got) != 0 {
		t.Errorf("marker glyph completion = %+v", got)
	}

	// Top-level #include directive and nested directive lines are excluded.
	incCart := "#include lib.lua\nx = 1\n"
	lib := "#include nested.lua p8-up\n"
	cu, cartURI := analyzeCartWithFiles(t, incCart, map[string][]byte{"/cart/lib.lua": []byte(lib)})
	topOff := strings.Index("#include lib.lua", "lib.lua") + len("lib.lua")
	if got := glyphItems(cu.CompleteAt(cartURI, topOff).Items); len(got) != 0 {
		t.Errorf("top-level include glyph completion = %+v", got)
	}
	libURI := source.FileURI("/cart/lib.lua")
	nestedOff := strings.Index(lib, "p8-up") + len("p8-up")
	if got := glyphItems(cu.CompleteAt(libURI, nestedOff).Items); len(got) != 0 {
		t.Errorf("nested include glyph completion = %+v", got)
	}

	// Included .lua strings complete in their own origin range.
	lib2 := "s = \"p8-up\"\n"
	u, _ := analyzeCartWithFiles(t, "#include lib.lua\n", map[string][]byte{"/cart/lib.lua": []byte(lib2)})
	off := strings.LastIndex(lib2, "\"")
	res := u.CompleteAt(libURI, off)
	glyphs := glyphItems(res.Items)
	if len(glyphs) != 1 || glyphs[0].FilterText != "p8-up" {
		t.Fatalf("included glyph completion = %+v", res.Items)
	}
	if glyphs[0].ReplaceURI != libURI || glyphs[0].ReplaceSpan.Start != len("s = \"") || glyphs[0].ReplaceSpan.End != off {
		t.Errorf("included replace = %q %+v", glyphs[0].ReplaceURI, glyphs[0].ReplaceSpan)
	}
	if len(glyphs) != 1 || glyphs[0].Documentation == "" {
		t.Errorf("included item metadata = %+v", glyphs)
	}
}

func TestGlyphConstantsAndHover(t *testing.T) {
	uri := source.FileURI("/cart/main.lua")
	code := strings.Join([]string{
		"btn(⬅️, 0)",
		"btn(➡️, 0)",
		"btn(⬆️, 0)",
		"btn(⬇️, 0)",
		"btn(🅾️, 0)",
		"btn(❎, 0)",
		"local n = ⬆️ + 1",
		"spr(⬆️)",
		"local h = ♥ + 1",
	}, "\n")
	u := analyzeSource(t, uri, []byte(code), nil)
	for _, d := range u.Diagnostics {
		if d.Code == "undefined-global" || strings.HasPrefix(d.Code, "param-") || d.Code == "operator-type-mismatch" {
			t.Errorf("unexpected diagnostic for button glyph constants: %+v", d)
		}
	}

	hoverOff := strings.Index(code, "⬆️") + 1
	h := u.HoverAt(uri, hoverOff)
	if h == nil {
		t.Fatal("hover on button glyph is nil")
	}
	for _, want := range []string{
		"(constant) ⬆️: 2",
		"Built-in constant",
		"P8SCII glyph `⬆️` (Up button)",
		"code `chr(148)`",
		"Button 2",
		"pico-8_manual.html#BTN",
	} {
		if !strings.Contains(h.Markdown, want) {
			t.Errorf("hover missing %q:\n%s", want, h.Markdown)
		}
	}
	if defs := u.DefinitionsAt(uri, hoverOff); len(defs) != 0 {
		t.Errorf("built-in glyph definition = %+v", defs)
	}
	heartOff := strings.Index(code, "♥") + 1
	hh := u.HoverAt(uri, heartOff)
	if hh == nil || !strings.Contains(hh.Markdown, "(constant) ♥: 20927.5") ||
		!strings.Contains(hh.Markdown, "chr(135)") || !strings.Contains(hh.Markdown, "Constant value `20927.5`") {
		t.Errorf("heart glyph hover = %+v", hh)
	}

	// Non-canonical glyph sequence and unprobed glyph remain ordinary globals.
	for _, bad := range []string{"x = ⬆\n", "x = ○\n"} {
		bu := analyzeSource(t, uri, []byte(bad), nil)
		found := false
		for _, d := range bu.Diagnostics {
			if d.Code == "undefined-global" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q: expected undefined-global, got %+v", bad, bu.Diagnostics)
		}
	}
	// User-defined glyph globals still shadow/define normally.
	shadow := "♥ = 5\nprint(♥)\n"
	su := analyzeSource(t, uri, []byte(shadow), nil)
	for _, d := range su.Diagnostics {
		if d.Code == "undefined-global" {
			t.Errorf("user glyph global warned: %+v", d)
		}
	}

	// Glyph constants are not exposed as raw completion labels.
	comp := analyzeSource(t, uri, []byte("pr"), nil).CompleteAt(uri, 2)
	for _, item := range comp.Items {
		if item.Label == "⬆️" || strings.Contains(item.FilterText, "p8-") {
			t.Errorf("raw glyph item in normal completion: %+v", item)
		}
	}
}
