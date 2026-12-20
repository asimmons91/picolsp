package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/asimmons91/picolsp/internal/luacats"
)

func minimalCatalogBase() fstest.MapFS {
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

func manifestObj(t *testing.T, m fstest.MapFS) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(m["manifest.json"].Data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func setManifest(t *testing.T, m fstest.MapFS, obj map[string]any) {
	t.Helper()
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	m["manifest.json"] = &fstest.MapFile{Data: b}
}

func addManifestEntry(t *testing.T, m fstest.MapFS, name string, entry map[string]any) {
	t.Helper()
	obj := manifestObj(t, m)
	obj["entries"].(map[string]any)[name] = entry
	setManifest(t, m, obj)
}

func TestCatalogManifestAndCallbackValidation(t *testing.T) {
	validURL := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG"
	cases := []struct {
		name   string
		mutate func(t *testing.T, m fstest.MapFS)
	}{
		{"unknown root field", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			obj["extra"] = true
			setManifest(t, m, obj)
		}},
		{"unknown entry field", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			obj["entries"].(map[string]any)["x.alias"].(map[string]any)["extra"] = true
			setManifest(t, m, obj)
		}},
		{"wrong pico8Version", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			obj["pico8Version"] = "0.2.6"
			setManifest(t, m, obj)
		}},
		{"trailing manifest data", func(t *testing.T, m fstest.MapFS) {
			m["manifest.json"].Data = append(m["manifest.json"].Data, []byte(` {"extra":true}`)...)
		}},
		{"missing callback flag", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			delete(obj["entries"].(map[string]any)["_draw"].(map[string]any), "callback")
			setManifest(t, m, obj)
		}},
		{"callback flag on alias", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			obj["entries"].(map[string]any)["x.alias"].(map[string]any)["callback"] = true
			setManifest(t, m, obj)
		}},
		{"missing callback definition", func(t *testing.T, m fstest.MapFS) {
			obj := manifestObj(t, m)
			delete(obj["entries"].(map[string]any), "_update60")
			setManifest(t, m, obj)
			m["callbacks.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Init.
function _init() end

--- Update.
function _update() end

--- Draw.
function _draw() end
`)}
		}},
		{"missing summary", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte(`---@meta

---@param x number
function bad(x) end
`)}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"invalid category", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "bogus", "manualURL": validURL})
		}},
		{"relative manual URL", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": "pico-8_manual.html#BAG"})
		}},
		{"manual URL without fragment", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": "https://www.lexaloffle.com/dl/docs/pico-8_manual.html"})
		}},
		{"empty example", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL, "examples": []string{"  "}})
		}},
		{"missing param annotation", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad(x) end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"extra param annotation", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@param y number\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"duplicate param annotation", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@param x number\n---@param x number\nfunction bad(x) end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"runtime function used as type", func(t *testing.T, m fstest.MapFS) {
			m["base.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- A function.\nfunction fn() end\n")}
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@param x fn\nfunction bad(x) end\n")}
			addManifestEntry(t, m, "fn", map[string]any{"category": "system", "manualURL": validURL})
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"unresolved class field type", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- A class.\n---@class bad\n---@field x missing.type\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"unresolved class parent", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- A child class.\n---@class child : missingparent\n")}
			addManifestEntry(t, m, "child", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"unresolved enum field type", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- An enum.\n---@enum state\n---@field idle missing.type\n")}
			addManifestEntry(t, m, "state", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"duplicate overload parameter", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@param x number\n---@overload fun(x: number, x: string)\nfunction bad(x) end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"duplicate catalog definition", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad one.\nfunction bad() end\n\n--- Bad two.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"duplicate string class field method", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field dup fun(self: string, x: number): number\n---@field dup fun(self: string): number\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "dup", map[string]any{"category": "strings", "manualURL": validURL, "stringMethod": true})
		}},
		{"missing manual URL", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system"})
		}},
		{"http manual URL", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": "http://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG"})
		}},
		{"missing host manual URL", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": "https:///dl/docs/pico-8_manual.html#BAG"})
		}},
		{"non-manual path", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": "https://www.lexaloffle.com/dl/docs/other.html#BAG"})
		}},
		{"non-fixed callback name", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction helper() end\n")}
			addManifestEntry(t, m, "helper", map[string]any{"category": "system", "manualURL": validURL, "callback": true})
		}},
		{"missing meta header", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"callback flag on string method field", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field bad fun(self: string): string\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "bad", map[string]any{"category": "strings", "manualURL": validURL, "stringMethod": true, "callback": true})
		}},
		{"manifest entry without definition", func(t *testing.T, m fstest.MapFS) {
			addManifestEntry(t, m, "ghost", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"invalid example snippet", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL, "examples": []string{"function ("}})
		}},
		{"invalid string method example snippet", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field bad fun(self: string): string\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "bad", map[string]any{"category": "strings", "manualURL": validURL, "stringMethod": true, "examples": []string{"function ("}})
		}},
		{"duplicate manifest entry key", func(t *testing.T, m fstest.MapFS) {
			raw := string(m["manifest.json"].Data)
			const anchor = `"entries":{`
			idx := strings.Index(raw, anchor)
			if idx < 0 {
				t.Fatalf("manifest missing entries object: %s", raw)
			}
			dup := `"x.alias":{"category":"types","manualURL":"https://www.lexaloffle.com/dl/docs/pico-8_manual.html#Graphics"},`
			raw = raw[:idx+len(anchor)] + dup + raw[idx+len(anchor):]
			m["manifest.json"].Data = []byte(raw)
		}},
		{"duplicate manifest key case variant", func(t *testing.T, m fstest.MapFS) {
			raw := string(m["manifest.json"].Data)
			const anchor = `"schemaVersion":1`
			if !strings.Contains(raw, anchor) {
				t.Fatalf("manifest missing schemaVersion: %s", raw)
			}
			raw = strings.Replace(raw, anchor, anchor+`,"SchemaVersion":1`, 1)
			m["manifest.json"].Data = []byte(raw)
		}},
		{"uppercase function name", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction Bad() end\n")}
			addManifestEntry(t, m, "Bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"uppercase alias name", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@alias Bad number\n")}
			addManifestEntry(t, m, "Bad", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"uppercase class name", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@class Bad\n")}
			addManifestEntry(t, m, "Bad", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"uppercase enum name", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@enum Bad\n")}
			addManifestEntry(t, m, "Bad", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"unresolved return type", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@return missing.type\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL})
		}},
		{"unresolved alias target", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\n---@alias bad.alias missing.type\n")}
			addManifestEntry(t, m, "bad.alias", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"function definition missing manifest", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Ghost.\nfunction ghost() end\n")}
		}},
		{"class definition missing manifest", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Ghost.\n---@class ghost\n")}
		}},
		{"enum definition missing manifest", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Ghost.\n---@enum ghost\n")}
		}},
		{"non-string colon method", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction other:bar() end\n")}
			addManifestEntry(t, m, "bar", map[string]any{"category": "system", "manualURL": validURL, "stringMethod": true})
		}},
		{"string colon method missing marker", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- String.\nfunction string:upper(s) end\n")}
			addManifestEntry(t, m, "upper", map[string]any{"category": "strings", "manualURL": validURL})
		}},
		{"string field missing manifest", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field upper fun(self: string): string\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"string field manifest missing marker", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field upper fun(self: string): string\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "upper", map[string]any{"category": "strings", "manualURL": validURL})
		}},
		{"uppercase string field method", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field Upper fun(self: string): string\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "Upper", map[string]any{"category": "strings", "manualURL": validURL, "stringMethod": true})
		}},
		{"alias missing type", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad alias.\n---@alias bad.alias\n")}
			addManifestEntry(t, m, "bad.alias", map[string]any{"category": "types", "manualURL": validURL})
		}},
		{"stringMethod flag on function", func(t *testing.T, m fstest.MapFS) {
			m["bad.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Bad.\nfunction bad() end\n")}
			addManifestEntry(t, m, "bad", map[string]any{"category": "system", "manualURL": validURL, "stringMethod": true})
		}},
		{"nonfunction string method field", func(t *testing.T, m fstest.MapFS) {
			m["str.lua"] = &fstest.MapFile{Data: []byte("---@meta\n\n--- Strings.\n---@class string\n---@field bad number\n")}
			addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": validURL})
			addManifestEntry(t, m, "bad", map[string]any{"category": "types", "manualURL": validURL, "stringMethod": true})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := minimalCatalogBase()
			tc.mutate(t, m)
			if _, err := LoadFS(m); err == nil {
				t.Fatalf("invalid catalog accepted in case %q", tc.name)
			}
		})
	}
}

func TestCatalogStringMethodLoading(t *testing.T) {
	t.Run("class field", func(t *testing.T) {
		m := minimalCatalogBase()
		m["strings.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- A string method.
---@class string
---@field sub fun(self: string, pos0: number, pos1?: number): string
`)}
		url := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#SUB"
		addManifestEntry(t, m, "string", map[string]any{"category": "types", "manualURL": url})
		addManifestEntry(t, m, "sub", map[string]any{"category": "strings", "manualURL": url, "stringMethod": true, "variadicReturns": true, "examples": []string{`sub("abc", 1, 2)`}})
		c, err := LoadFS(m)
		if err != nil {
			t.Fatal(err)
		}
		e := c.LookupStringMethod("sub")
		if e == nil || e.Kind != KindMethod || !e.StringMethod || e.Receiver != "string" || !e.VariadicReturns || len(e.Examples) != 1 {
			t.Fatalf("string method = %+v", e)
		}
		if len(e.Signatures) != 1 || len(e.Signatures[0].Params) != 2 || e.Signatures[0].Params[0].Name != "pos0" || !e.Signatures[0].Params[1].Optional {
			t.Fatalf("method signature = %+v", e.Signatures)
		}
		if got := e.Signatures[0].Params[0].TypeText; got != "number" {
			t.Errorf("pos0 type = %q", got)
		}
		if label := SignatureLabel(e.Name, e.Signatures[0], false); label != "sub(pos0, [pos1]) → string" {
			t.Errorf("method label = %q", label)
		}
		if len(c.RuntimeEntries()) != len(CallbackNames) {
			t.Errorf("string method leaked into global runtime entries")
		}
	})
	t.Run("colon method declaration", func(t *testing.T) {
		m := minimalCatalogBase()
		m["strings.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Upper cases a string.
---@param s string Input string.
---@return string Uppercased string.
function string:upper(s) end
`)}
		url := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#SUB"
		addManifestEntry(t, m, "upper", map[string]any{"category": "strings", "manualURL": url, "stringMethod": true})
		c, err := LoadFS(m)
		if err != nil {
			t.Fatal(err)
		}
		e := c.LookupStringMethod("upper")
		if e == nil || e.Kind != KindMethod || !e.StringMethod {
			t.Fatalf("colon method = %+v", e)
		}
		if c.Lookup("upper") != nil {
			t.Errorf("string method registered as global symbol")
		}
	})
	t.Run("qualified manifest key", func(t *testing.T) {
		m := minimalCatalogBase()
		m["strings.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Upper cases a string.
---@param s string Input string.
---@return string Uppercased string.
function string:upper(s) end
`)}
		url := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#SUB"
		addManifestEntry(t, m, "string:upper", map[string]any{"category": "strings", "manualURL": url, "stringMethod": true})
		c, err := LoadFS(m)
		if err != nil {
			t.Fatal(err)
		}
		if e := c.LookupStringMethod("upper"); e == nil || e.Kind != KindMethod {
			t.Fatalf("qualified-key string method = %+v", e)
		}
	})
}

func TestCatalogEnumAndClassParentLoading(t *testing.T) {
	m := minimalCatalogBase()
	m["types.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- An alias.
---@alias x.alias number

--- Parent class.
---@class parent

--- Child class.
---@class child : parent

--- State enum.
---@enum state
---@field idle number Idle state.
---@field run number Running state.
`)}
	url := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#Graphics"
	for _, name := range []string{"parent", "child", "state"} {
		addManifestEntry(t, m, name, map[string]any{"category": "types", "manualURL": url})
	}
	c, err := LoadFS(m)
	if err != nil {
		t.Fatal(err)
	}
	child := c.Lookup("child")
	if child == nil || child.Kind != KindClass || child.ClassParent != "parent" {
		t.Fatalf("child class = %+v", child)
	}
	enum := c.Lookup("state")
	if enum == nil || enum.Kind != KindEnum || len(enum.Fields) != 2 || enum.Fields[0].Name != "idle" {
		t.Fatalf("state enum = %+v", enum)
	}
	md := c.HoverMarkdown(enum)
	if !strings.Contains(md, "---@enum state") || !strings.Contains(md, "State enum.") {
		t.Fatalf("enum hover markdown = %q", md)
	}
}

func TestValidateSignatureShapesErrors(t *testing.T) {
	typ := &luacats.TypeExpr{Kind: luacats.TypeNamed, Name: "number", Raw: "number"}
	cases := []struct {
		name string
		sigs []Signature
	}{
		{"duplicate parameter", []Signature{{Params: []Param{
			{Name: "x", TypeText: "number", Type: typ},
			{Name: "x", TypeText: "number", Type: typ},
		}}}},
		{"vararg not last", []Signature{{Params: []Param{
			{Name: "...", Vararg: true, TypeText: "any", Type: &luacats.TypeExpr{Kind: luacats.TypeNamed, Name: "any", Raw: "any"}},
			{Name: "x", TypeText: "number", Type: typ},
		}}}},
	}
	for _, tc := range cases {
		if err := validateSignatureShapes(tc.sigs); err == nil {
			t.Errorf("%s accepted", tc.name)
		}
	}
}

func TestCatalogDeprecationMarkdown(t *testing.T) {
	m := minimalCatalogBase()
	m["dep.lua"] = &fstest.MapFile{Data: []byte(`---@meta

--- Old function.
---@deprecated Use new instead.
function dep() end

--- Manifest-deprecated function.
function old() end
`)}
	url := "https://www.lexaloffle.com/dl/docs/pico-8_manual.html#BAG"
	addManifestEntry(t, m, "dep", map[string]any{"category": "system", "manualURL": url})
	addManifestEntry(t, m, "old", map[string]any{"category": "system", "manualURL": url, "deprecated": true})
	c, err := LoadFS(m)
	if err != nil {
		t.Fatal(err)
	}
	dep := c.Lookup("dep")
	if dep == nil || !dep.Deprecated || dep.DeprecatedNote != "Use new instead." {
		t.Fatalf("deprecated tag entry = %+v", dep)
	}
	for _, md := range []string{dep.SummaryMarkdown(), c.HoverMarkdown(dep)} {
		if !strings.Contains(md, "**Deprecated.** Use new instead.") {
			t.Errorf("deprecated markdown = %q", md)
		}
	}
	old := c.Lookup("old")
	if old == nil || !old.Deprecated || old.DeprecatedNote != "" {
		t.Fatalf("manifest-deprecated entry = %+v", old)
	}
	if !strings.Contains(old.SummaryMarkdown(), "**Deprecated.**") {
		t.Errorf("manifest deprecated summary = %q", old.SummaryMarkdown())
	}
}

func TestProbeFixtureMetadata(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "probes", "*", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no probe fixtures found")
	}
	for _, metaPath := range paths {
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			SchemaVersion int      `json:"schemaVersion"`
			Name          string   `json:"name"`
			Description   string   `json:"description"`
			Tags          []string `json:"tags"`
			Pico8         struct {
				Version  string `json:"version"`
				Build    string `json:"build"`
				Platform string `json:"platform"`
			} `json:"pico8"`
			Expected struct {
				RawOutput string `json:"rawOutput"`
			} `json:"expected"`
			Notes string `json:"notes"`
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s: %v", metaPath, err)
		}
		dir := filepath.Dir(metaPath)
		if meta.SchemaVersion != 1 || meta.Name != filepath.Base(dir) || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" {
			t.Errorf("%s: incomplete probe metadata", metaPath)
		}
		if meta.Pico8.Version != "0.2.7" || meta.Pico8.Build == "" || meta.Pico8.Platform == "" {
			t.Errorf("%s: incomplete probe provenance: %+v", metaPath, meta.Pico8)
		}
		if strings.TrimSpace(meta.Expected.RawOutput) == "" {
			t.Errorf("%s: missing expected.rawOutput", metaPath)
		}
		if _, err := os.Stat(filepath.Join(dir, "main.lua")); err != nil {
			if _, err2 := os.Stat(filepath.Join(dir, "main.p8")); err2 != nil {
				t.Errorf("%s: probe fixture has neither main.lua nor main.p8", dir)
			}
		}
	}
}
