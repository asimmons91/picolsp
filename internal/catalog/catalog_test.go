package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/asimmons91/picolsp/internal/luacats"
	"github.com/asimmons91/picolsp/internal/parser"
)

func TestEmbeddedCatalogLoadsAndValidates(t *testing.T) {
	c := Default()
	if len(c.Callbacks) != len(CallbackNames) {
		t.Fatalf("callbacks = %d, want %d", len(c.Callbacks), len(CallbackNames))
	}
	for _, name := range CallbackNames {
		e := c.Lookup(name)
		if e == nil || e.Kind != KindCallback || !e.Callback {
			t.Fatalf("callback %q = %+v", name, e)
		}
	}
	for _, name := range []string{"spr", "stat", "print", "pairs", "select", "_draw"} {
		if c.Lookup(name) == nil {
			t.Errorf("missing catalog entry %q", name)
		}
	}
	// No fake string global / stock Lua library globals are offered.
	for _, name := range []string{"string", "table", "math", "io", "os", "require", "pcall", "ipairs", "next", "tostring"} {
		if e := c.Lookup(name); e != nil && e.Kind != KindClass {
			t.Errorf("stock Lua-ish global %q should not be a runtime catalog entry: %+v", name, e)
		}
		for _, g := range c.Globals {
			if g.Name == name {
				t.Errorf("RuntimeEntries includes %q", name)
			}
		}
	}
	if c.Lookup("string") == nil || c.Lookup("string").Kind != KindClass {
		t.Errorf("string type class missing")
	}
	if len(c.StringMethods) != 0 {
		t.Errorf("PICO-8 0.2.7 has no string methods (API-001), got %d", len(c.StringMethods))
	}
	if e := c.Lookup("pico8.stat"); e == nil || e.Kind != KindAlias || e.AliasType == nil {
		t.Fatalf("pico8.stat alias = %+v", e)
	}
	if e := c.Lookup("spr"); e == nil || len(e.Signatures) == 0 || len(e.Signatures[0].Params) != 7 || len(e.Signatures[0].Returns) != 0 {
		t.Fatalf("spr = %+v", e)
	}
	if e := c.Lookup("pget"); e == nil || len(e.Signatures) == 0 || len(e.Signatures[0].Returns) != 1 {
		t.Fatalf("pget = %+v", e)
	}
	if e := c.Lookup("clip"); e == nil || len(e.Signatures) != 2 || !e.Signatures[1].Overload {
		t.Fatalf("clip overload = %+v", e)
	}
	if e := c.Lookup("peek"); e == nil || !e.VariadicReturns {
		t.Fatalf("peek variadic metadata = %+v", e)
	}
	for _, name := range []string{"band", "bor", "bxor", "bnot", "shl", "shr", "lshr", "rotl", "rotr"} {
		if e := c.Lookup(name); e == nil || !strings.HasSuffix(e.ManualURL, "#Bitwise_Operations") {
			t.Errorf("bitwise manual URL for %s = %+v", name, e)
		}
	}
	if e := c.Lookup("extcmd"); e == nil || len(e.Signatures) == 0 || e.Signatures[0].Params[1].TypeText != "number|string" {
		t.Errorf("extcmd parameter types = %+v", e)
	}
	if e := c.Lookup("ord"); e == nil || len(e.Signatures) == 0 || len(e.Signatures[0].Returns) != 1 || e.Signatures[0].Returns[0].TypeText != "number|nil" ||
		e.Signatures[0].Params[0].TypeText != "any" {
		t.Errorf("ord signature = %+v", e)
	}
	if e := c.Lookup("sub"); e == nil || len(e.Signatures) == 0 || e.Signatures[0].Params[2].TypeText != "number|string|boolean" {
		t.Errorf("sub pos1 type = %+v", e)
	}
	for _, name := range []string{"btn", "btnp"} {
		e := c.Lookup(name)
		if e == nil || len(e.Signatures) == 0 || !e.Signatures[0].Params[0].Optional || e.Signatures[0].Returns[0].TypeText != "number|boolean" {
			t.Errorf("%s signature = %+v", name, e)
		}
	}
	if e := c.Lookup("yield"); e == nil || len(e.Signatures) == 0 || len(e.Signatures[0].Params) != 1 || !e.Signatures[0].Params[0].Vararg || e.Signatures[0].Params[0].TypeText != "any" || !e.VariadicReturns {
		t.Errorf("yield signature = %+v", e)
	}
	if e := c.Lookup("getmetatable"); e == nil || len(e.Signatures) == 0 || e.Signatures[0].Params[0].TypeText != "any" {
		t.Errorf("getmetatable signature = %+v", e)
	}
	if e := c.Lookup("fset"); e == nil || len(e.Signatures) != 2 || e.Signatures[0].Params[1].Optional || !e.Signatures[1].Overload || len(e.Signatures[1].Params) != 2 || e.Signatures[1].Params[1].TypeText != "number" {
		t.Errorf("fset signatures = %+v", e)
	}
	for _, name := range []string{"print", "printh"} {
		e := c.Lookup(name)
		if e == nil || len(e.Signatures) == 0 || len(e.Signatures[0].Params) == 0 || e.Signatures[0].Params[0].TypeText != "any" {
			t.Errorf("%s str coercion signature = %+v", name, e)
		}
	}
	if note := c.Lookup("pico8.stat").Notes; !strings.Contains(note, "30 keyboard") || !strings.Contains(note, "110 frame-by-frame") {
		t.Errorf("pico8.stat notes missing code meanings: %q", note)
	}
	// Every entry carries original summary, valid category, and manual URL.
	for _, e := range c.Ordered {
		if e.Summary == "" || e.ManualURL == "" || e.Category == "" {
			t.Errorf("incomplete entry: %+v", e)
		}
		if !strings.Contains(e.ManualURL, "pico-8_manual.html#") {
			t.Errorf("%s: manual URL %q", e.Name, e.ManualURL)
		}
	}
}

func TestCoverageChecklistMatchesCatalog(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "catalog-coverage.txt"))
	if err != nil {
		t.Fatal(err)
	}
	sections := map[string][]string{}
	current := ""
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = line[1 : len(line)-1]
			continue
		}
		sections[current] = append(sections[current], line)
	}
	c := Default()
	var symbols []string
	for name := range c.Symbols {
		symbols = append(symbols, name)
	}
	sort.Strings(symbols)
	wantSymbols := append([]string(nil), sections["symbols"]...)
	sort.Strings(wantSymbols)
	if strings.Join(symbols, ",") != strings.Join(wantSymbols, ",") {
		t.Errorf("coverage symbols mismatch:\n got=%v\nwant=%v", symbols, wantSymbols)
	}
	checkAliasLiterals(t, c, "pico8.stat", sections["stat-codes"])
	checkAliasLiterals(t, c, "pico8.button", sections["buttons"])
	checkAliasLiterals(t, c, "pico8.color", sections["colors"])
	if len(sections["stat-codes"]) == 0 || len(sections["extcmd-commands"]) == 0 || len(sections["buttons"]) == 0 || len(sections["colors"]) == 0 {
		t.Fatal("coverage checklist missing required sub-lists")
	}
	// Extcmd commands are string literals; the checklist must match exactly.
	ext := c.Lookup("pico8.extcmd")
	if ext == nil || ext.AliasType == nil {
		t.Fatal("missing pico8.extcmd alias")
	}
	got := map[string]bool{}
	for _, m := range ext.AliasType.Members {
		if m.Kind != luacats.TypeLiteral || m.Literal == "" {
			t.Errorf("unexpected extcmd member %+v", m)
			continue
		}
		got[strings.Trim(m.Literal, "\"'")] = true
	}
	for _, cmd := range sections["extcmd-commands"] {
		if !got[cmd] {
			t.Errorf("extcmd alias missing command %q", cmd)
		}
		delete(got, cmd)
	}
	for cmd := range got {
		t.Errorf("extcmd alias has undocumented extra command %q", cmd)
	}
}

func checkAliasLiterals(t *testing.T, c *Catalog, aliasName string, want []string) {
	t.Helper()
	e := c.Lookup(aliasName)
	if e == nil || e.AliasType == nil {
		t.Fatalf("missing alias %s", aliasName)
	}
	if e.AliasType.Kind != 3 || len(e.AliasType.Members) == 0 {
		// TypeUnion kind value is 3 in luacats; tolerate single literal too.
		if e.AliasType.Kind != 2 {
			t.Fatalf("%s alias is not a literal union: kind=%v", aliasName, e.AliasType.Kind)
		}
	}
	got := map[string]bool{}
	if e.AliasType.Kind == 2 {
		got[e.AliasType.Literal] = true
	} else {
		for _, m := range e.AliasType.Members {
			got[m.Literal] = true
		}
	}
	wantSet := map[string]bool{}
	for _, v := range want {
		wantSet[v] = true
		if !got[v] {
			t.Errorf("%s alias missing literal %q", aliasName, v)
		}
	}
	for v := range got {
		if !wantSet[v] {
			t.Errorf("%s alias has undocumented extra literal %q", aliasName, v)
		}
	}
}

func TestCatalogExamplesParse(t *testing.T) {
	c := Default()
	for _, e := range c.Ordered {
		for _, ex := range e.Examples {
			tree := parser.Parse([]byte(ex))
			if len(tree.Diagnostics) != 0 {
				t.Errorf("%s example %q has syntax errors: %+v", e.Name, ex, tree.Diagnostics)
			}
		}
	}
}

func TestCatalogFormatting(t *testing.T) {
	c := Default()
	spr := c.Lookup("spr")
	if got := spr.PrimaryDetail(); !strings.Contains(got, "spr(n, x, y, [w], [h], [flip_x], [flip_y])") {
		t.Errorf("spr detail = %q", got)
	}
	peek := c.Lookup("peek")
	if got := peek.PrimaryDetail(); !strings.Contains(got, "→ number...") {
		t.Errorf("peek detail = %q", got)
	}
	printEntry := c.Lookup("print")
	if len(printEntry.Signatures) != 2 {
		t.Fatalf("print signatures = %+v", printEntry.Signatures)
	}
	if got := SignatureLabel("print", printEntry.Signatures[1], printEntry.VariadicReturns); !strings.Contains(got, "print(str, [col])") {
		t.Errorf("print overload = %q", got)
	}
	hover := c.HoverMarkdown(spr)
	for _, want := range []string{"```lua", "spr(n, x, y, [w], [h], [flip_x], [flip_y])", "**Parameters**", "`n` (`number`)", "PICO-8 manual", "pico-8_manual.html#SPR"} {
		if !strings.Contains(hover, want) {
			t.Errorf("spr hover missing %q:\n%s", want, hover)
		}
	}
	pgetHover := c.HoverMarkdown(c.Lookup("pget"))
	for _, want := range []string{"pget(x, y) → pico8.color", "**Returns**", "0 black", "pico-8_manual.html#PGET"} {
		if !strings.Contains(pgetHover, want) {
			t.Errorf("pget hover missing %q:\n%s", want, pgetHover)
		}
	}
	if h := c.HoverMarkdown(c.Lookup("pico8.stat")); !strings.Contains(h, "---@alias pico8.stat") || !strings.Contains(h, "pico-8_manual.html#STAT") {
		t.Errorf("alias hover = %q", h)
	}
	// Documentation summary includes manual link and no params dump.
	doc := spr.SummaryMarkdown()
	if !strings.Contains(doc, "PICO-8 manual") || strings.Contains(doc, "**Parameters**") {
		t.Errorf("completion markdown = %q", doc)
	}
}

func TestLoaderRejectsInvalidCatalogs(t *testing.T) {
	base := func() fstest.MapFS {
		m := fstest.MapFS{}
		m["types.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- An alias.
---@alias x.alias number
`)}
		m["callbacks.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Init.
function _init() end

--- Update.
function _update() end

--- Update60.
function _update60() end

--- Draw.
function _draw() end
`)}
		entries := map[string]any{
			"x.alias": map[string]any{"category": "types", "manualURL": "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#Graphics"},
		}
		for _, name := range CallbackNames {
			entries[name] = map[string]any{"category": "callbacks", "manualURL": "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#_UPDATE", "callback": true}
		}
		b, _ := json.Marshal(map[string]any{"schemaVersion": 1, "pico8Version": "0.2.7", "entries": entries})
		m["manifest.json"] = &fstest.MapFile{Data: b}
		return m
	}

	if _, err := LoadFS(base()); err != nil {
		t.Fatalf("valid minimal catalog rejected: %v", err)
	}

	// Missing manifest entry.
	m := base()
	man0 := parseManifest(t, m)
	delete(man0["entries"].(map[string]any), "x.alias")
	writeManifestObj(t, m, man0)
	if _, err := LoadFS(m); err == nil {
		t.Error("missing manifest entry accepted")
	}

	// Unresolved type reference.
	m = base()
	m["bad.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Bad function.
---@param x missing.type
function bad(x) end
`)}
	man := parseManifest(t, m)
	man["entries"].(map[string]any)["bad"] = map[string]any{"category": "system", "manualURL": "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG"}
	writeManifestObj(t, m, man)
	if _, err := LoadFS(m); err == nil {
		t.Error("unresolved type reference accepted")
	}

	// Unknown manifest field / invalid schema version.
	m = base()
	m["manifest.json"] = &fstest.MapFile{Data: []byte(`{"schemaVersion":2,"pico8Version":"0.2.7","entries":{}}`)}
	if _, err := LoadFS(m); err == nil {
		t.Error("bad schema version accepted")
	}

	// Duplicate overload shape.
	m = base()
	m["bad.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Bad overload.
---@param x number
---@overload fun(x: number)
function bad(x) end
`)}
	man = parseManifest(t, m)
	man["entries"].(map[string]any)["bad"] = map[string]any{"category": "system", "manualURL": "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG"}
	writeManifestObj(t, m, man)
	if _, err := LoadFS(m); err == nil {
		t.Error("duplicate overload shape accepted")
	}
}

func parseManifest(t *testing.T, m fstest.MapFS) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(m["manifest.json"].Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func writeManifest(t *testing.T, m fstest.MapFS) {
	t.Helper()
	writeManifestObj(t, m, parseManifest(t, m))
}

func writeManifestObj(t *testing.T, m fstest.MapFS, obj map[string]any) {
	t.Helper()
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	m["manifest.json"] = &fstest.MapFile{Data: b}
}
