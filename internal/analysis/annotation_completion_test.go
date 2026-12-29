package analysis

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestAnnotationTagCompletion(t *testing.T) {
	uri := source.FileURI("/cart/ann_tag.lua")
	code := "---@\nlocal x = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	res := u.CompleteAt(uri, len("---@"))
	for _, want := range []string{"@class", "@field", "@type", "@alias", "@enum", "@param", "@vararg", "@return", "@overload", "@generic", "@cast", "@deprecated", "@meta", "@diagnostic"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("tag completion missing %q: %+v", want, res.Items)
		}
	}
	if hasCompletion(res.Items, "@module") || hasCompletion(res.Items, "@package") {
		t.Fatalf("deferred tags offered: %+v", res.Items)
	}
	param := findCompletion(res.Items, "@param")
	if param == nil || param.Kind != "keyword" || param.FilterText != "param" ||
		param.InsertText != "@param " || param.InsertTextFormat != "plaintext" ||
		param.ReplaceSpan.Start != 3 || param.ReplaceSpan.End != 4 {
		t.Fatalf("@param item = %+v", param)
	}
	meta := findCompletion(res.Items, "@meta")
	if meta == nil || meta.InsertText != "@meta" {
		t.Fatalf("@meta item = %+v", meta)
	}
	if !strings.Contains(param.Detail, "@param") || !strings.Contains(strings.ToLower(param.Documentation), "parameter") {
		t.Fatalf("@param docs/detail = %+v", param)
	}

	prefixCode := "---@pa\nlocal x = 1\n"
	pu := analyzeSource(t, uri, []byte(prefixCode), nil)
	pres := pu.CompleteAt(uri, len("---@pa"))
	if !hasCompletion(pres.Items, "@param") || hasCompletion(pres.Items, "@class") {
		t.Fatalf("prefixed tag completion = %+v", pres.Items)
	}
	if len(pres.Items) != 1 {
		t.Fatalf("prefixed tag completion count = %d: %+v", len(pres.Items), pres.Items)
	}

	spaceAfter := "---@pa  local x = 1\n"
	su := analyzeSource(t, uri, []byte(spaceAfter), nil)
	sres := su.CompleteAt(uri, len("---@pa"))
	found := findCompletion(sres.Items, "@param")
	if found == nil || found.InsertText != "@param" {
		t.Fatalf("tag completion with following whitespace = %+v", found)
	}

	payloadCode := "---@param \nlocal function f(x) end\n"
	pu2 := analyzeSource(t, uri, []byte(payloadCode), nil)
	pr := pu2.CompleteAt(uri, len("---@param "))
	for _, it := range pr.Items {
		if strings.HasPrefix(it.Label, "@") {
			t.Fatalf("tag completion leaked into payload slot: %+v", pr.Items)
		}
	}
}

func TestAnnotationParamNameCompletion(t *testing.T) {
	uri := source.FileURI("/cart/ann_param.lua")
	code := "---@param x number\n---@param \nfunction draw(x, y, ...)\nend\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "---@param \n") + len("---@param ")
	res := u.CompleteAt(uri, off)
	if !hasCompletion(res.Items, "y") || !hasCompletion(res.Items, "...") {
		t.Fatalf("param completion missing params: %+v", res.Items)
	}
	if hasCompletion(res.Items, "x") {
		t.Fatalf("already annotated param offered: %+v", res.Items)
	}
	if got := findCompletion(res.Items, "y"); got == nil || got.Kind != "variable" ||
		!strings.Contains(got.Detail, "parameter") ||
		got.ReplaceSpan.Start != off || got.ReplaceSpan.End != off {
		t.Fatalf("y item = %+v (off=%d)", got, off)
	}
	if items := res.Items; len(items) != 2 || items[0].Label != "y" || items[1].Label != "..." {
		t.Fatalf("param order = %+v", res.Items)
	}

	bracketCode := "---@param [y\nlocal function f(x, y) end\n"
	bu := analyzeSource(t, uri, []byte(bracketCode), nil)
	offB := len("---@param [y")
	br := bu.CompleteAt(uri, offB)
	by := findCompletion(br.Items, "y")
	if by == nil || by.ReplaceSpan.Start != len("---@param [") || by.ReplaceSpan.End != offB {
		t.Fatalf("bracket param item = %+v span=%+v off=%d", by, func() source.Span {
			if by == nil {
				return source.Span{}
			}
			return by.ReplaceSpan
		}(), offB)
	}

	optionalCode := "---@param x? \nlocal function f(x) end\n"
	ou := analyzeSource(t, uri, []byte(optionalCode), nil)
	or := ou.CompleteAt(uri, len("---@param x? "))
	if !hasCompletion(or.Items, "number") {
		t.Fatalf("optional param type completion = %+v", or.Items)
	}

	// Function expression assigned to a local.
	fnCode := "---@param \nlocal f = function(a, b) end\n"
	fu := analyzeSource(t, uri, []byte(fnCode), nil)
	fr := fu.CompleteAt(uri, len("---@param "))
	if !hasCompletion(fr.Items, "a") || !hasCompletion(fr.Items, "b") || len(fr.Items) != 2 {
		t.Fatalf("function-expression param completion = %+v", fr.Items)
	}

	// Method declaration excludes implicit self.
	methodCode := "---@param \nfunction T:m(x) end\n"
	mu := analyzeSource(t, uri, []byte(methodCode), nil)
	mr := mu.CompleteAt(uri, len("---@param "))
	if !hasCompletion(mr.Items, "x") || hasCompletion(mr.Items, "self") {
		t.Fatalf("method param completion = %+v", mr.Items)
	}

	// Table field function expression.
	fieldFnCode := "local t = {\n  ---@param \n  draw = function(self, dt) end,\n}\n"
	ffu := analyzeSource(t, uri, []byte(fieldFnCode), nil)
	ffOff := strings.Index(fieldFnCode, "  ---@param \n") + len("  ---@param ")
	ffr := ffu.CompleteAt(uri, ffOff)
	if !hasCompletion(ffr.Items, "self") || !hasCompletion(ffr.Items, "dt") {
		t.Fatalf("table field function param completion = %+v", ffr.Items)
	}

	// No attached target -> no parameter names.
	noTarget := "---@param \nlocal x = 1\n"
	nu := analyzeSource(t, uri, []byte(noTarget), nil)
	if nr := nu.CompleteAt(uri, len("---@param ")); len(nr.Items) != 0 {
		t.Fatalf("param completion without function target = %+v", nr.Items)
	}
}

func TestAnnotationFieldNameCompletion(t *testing.T) {
	uri := source.FileURI("/cart/ann_field.lua")
	code := "---@class Player\n---@field hp number\n---@field \nlocal player = { hp = 1, x = 2, [\"name\"] = \"p\", [1] = 3, dynamic = 4 }\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "---@field \n") + len("---@field ")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"x", "name", "dynamic"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("field completion missing %q: %+v", want, res.Items)
		}
	}
	if hasCompletion(res.Items, "hp") {
		t.Fatalf("already annotated field offered: %+v", res.Items)
	}
	if hasCompletion(res.Items, "1") {
		t.Fatalf("numeric/array key offered: %+v", res.Items)
	}
	if item := findCompletion(res.Items, "x"); item == nil || item.Kind != "field" ||
		!strings.Contains(item.Detail, "table field") || item.ReplaceSpan.Start != off {
		t.Fatalf("x field item = %+v", item)
	}

	visibilityCode := "---@class Player\n---@field public \nlocal player = { hp = 1, x = 2 }\n"
	vu := analyzeSource(t, uri, []byte(visibilityCode), nil)
	voff := len("---@class Player\n---@field public ")
	vr := vu.CompleteAt(uri, voff)
	if !hasCompletion(vr.Items, "hp") || !hasCompletion(vr.Items, "x") {
		t.Fatalf("visibility field completion = %+v", vr.Items)
	}
	if hasCompletion(vr.Items, "public") {
		t.Fatalf("visibility keyword offered as field: %+v", vr.Items)
	}

	// Indexer key and value are type slots, not field-name slots.
	keyCode := "---@class Box\n---@field [\nlocal b = {}\n"
	ku := analyzeSource(t, uri, []byte(keyCode), nil)
	kr := ku.CompleteAt(uri, len("---@class Box\n---@field ["))
	if !hasCompletion(kr.Items, "string") || !hasCompletion(kr.Items, "number") {
		t.Fatalf("indexer key type completion = %+v", kr.Items)
	}
	valueCode := "---@class Box\n---@field [string] \nlocal b = {}\n"
	valu := analyzeSource(t, uri, []byte(valueCode), nil)
	valr := valu.CompleteAt(uri, len("---@class Box\n---@field [string] "))
	if !hasCompletion(valr.Items, "boolean") || !hasCompletion(valr.Items, "Box") {
		t.Fatalf("indexer value type completion = %+v", valr.Items)
	}

	// Non-table target -> no field names.
	nonTable := "---@field \nlocal x = 1\n"
	nu := analyzeSource(t, uri, []byte(nonTable), nil)
	if nr := nu.CompleteAt(uri, len("---@field ")); len(nr.Items) != 0 {
		t.Fatalf("field completion without table target = %+v", nr.Items)
	}
}

func TestAnnotationCastCompletion(t *testing.T) {
	uri := source.FileURI("/cart/ann_cast.lua")
	code := `---@class Thing
local outer = 1
function globalFn(param)
  local inner = 2
  ---@cast 
end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "  ---@cast ") + len("  ---@cast ")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"outer", "globalFn", "param", "inner"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("cast completion missing %q: %+v", want, res.Items)
		}
	}
	if hasCompletion(res.Items, "Thing") || hasCompletion(res.Items, "if") {
		t.Fatalf("cast completion leaked type name/keyword: %+v", res.Items)
	}
	if item := findCompletion(res.Items, "inner"); item == nil || item.Kind != "variable" ||
		!strings.Contains(item.Detail, "local") {
		t.Fatalf("inner cast item = %+v", item)
	}

	// Prefix filtering.
	prefixed := strings.Replace(code, "---@cast ", "---@cast in", 1)
	pu := analyzeSource(t, uri, []byte(prefixed), nil)
	poff := strings.Index(prefixed, "  ---@cast in") + len("  ---@cast in")
	pr := pu.CompleteAt(uri, poff)
	if !hasCompletion(pr.Items, "inner") || hasCompletion(pr.Items, "outer") {
		t.Fatalf("cast prefix completion = %+v", pr.Items)
	}

	// Implicit self is in scope inside colon methods.
	methodCode := `local obj = {}
function obj:method(arg)
  ---@cast 
end
`
	mu := analyzeSource(t, uri, []byte(methodCode), nil)
	moff := strings.Index(methodCode, "  ---@cast ") + len("  ---@cast ")
	mr := mu.CompleteAt(uri, moff)
	if !hasCompletion(mr.Items, "self") || !hasCompletion(mr.Items, "arg") {
		t.Fatalf("cast completion in method missing self/arg: %+v", mr.Items)
	}
}

func TestAnnotationTypeCompletionPrimitivesAndDeclared(t *testing.T) {
	uri := source.FileURI("/cart/ann_type.lua")
	code := `---@class Player
---@field hp number
---@alias Mode "a"|"b"
---@enum State
---@field idle 1
local marker = 1

---@generic T: number
---@param x 
local function f(x) end
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "---@param x \n") + len("---@param x ")
	res := u.CompleteAt(uri, off)
	for _, want := range []string{"nil", "boolean", "number", "string", "table", "function", "thread", "any", "unknown", "Player", "Mode", "State", "T", "fun"} {
		if !hasCompletion(res.Items, want) {
			t.Fatalf("type completion missing %q: %+v", want, res.Items)
		}
	}
	for _, bad := range []string{"error", "true", "false", "if", "local"} {
		if hasCompletion(res.Items, bad) {
			t.Fatalf("type completion offered %q: %+v", bad, res.Items)
		}
	}
	if item := findCompletion(res.Items, "Player"); item == nil || item.Kind != "class" || item.Detail != "class" {
		t.Fatalf("Player type item = %+v", item)
	}
	if item := findCompletion(res.Items, "Mode"); item == nil || item.Kind != "class" || item.Detail != "alias" {
		t.Fatalf("Mode type item = %+v", item)
	}
	if item := findCompletion(res.Items, "State"); item == nil || item.Kind != "enum" || item.Detail != "enum" {
		t.Fatalf("State type item = %+v", item)
	}
	if item := findCompletion(res.Items, "T"); item == nil || item.Kind != "type-parameter" {
		t.Fatalf("T type item = %+v", item)
	}
	if item := findCompletion(res.Items, "number"); item == nil || item.Kind != "keyword" || item.Detail != "primitive type" {
		t.Fatalf("number type item = %+v", item)
	}
	fun := findCompletion(res.Items, "fun")
	if fun == nil || fun.Kind != "snippet" || fun.InsertText != "fun(${1:a: any}): ${2:any}" ||
		fun.InsertTextFormat != "snippet" || fun.FilterText != "fun" {
		t.Fatalf("fun snippet = %+v", fun)
	}

	// Prefix filtering and catalog dotted names.
	prefixCode := strings.Replace(code, "---@param x ", "---@param x pico8.c", 1)
	pu := analyzeSource(t, uri, []byte(prefixCode), nil)
	poff := strings.Index(prefixCode, "---@param x pico8.c") + len("---@param x pico8.c")
	pr := pu.CompleteAt(uri, poff)
	color := findCompletion(pr.Items, "pico8.color")
	if color == nil || color.ReplaceSpan.Start != strings.Index(prefixCode, "pico8.c") ||
		color.ReplaceSpan.End != poff {
		t.Fatalf("pico8.color completion = %+v (items=%+v)", color, pr.Items)
	}
	if hasCompletion(pr.Items, "pico8.button") {
		t.Fatalf("non-matching catalog alias offered: %+v", pr.Items)
	}

	// @overload ranks fun first.
	overCode := "---@overload \nlocal function f() end\n"
	ou := analyzeSource(t, uri, []byte(overCode), nil)
	or := ou.CompleteAt(uri, len("---@overload "))
	if len(or.Items) == 0 || or.Items[0].Label != "fun" {
		t.Fatalf("overload type completion ranking = %+v", or.Items)
	}

	// Description after a complete type suppresses annotation completion.
	descCode := "---@param x number desc\nlocal function f(x) end\n"
	du := analyzeSource(t, uri, []byte(descCode), nil)
	dr := du.CompleteAt(uri, len("---@param x number desc"))
	if len(dr.Items) != 0 {
		t.Fatalf("description completion = %+v", dr.Items)
	}
}

func TestAnnotationTypeCompletionNestedAndTagSlots(t *testing.T) {
	uri := source.FileURI("/cart/ann_type_nested.lua")
	cases := []struct {
		name   string
		code   string
		marker string
		wants  []string
	}{
		{"field-index-key", "---@class Box\n---@field [string] \nlocal b = {}\n", "---@field [string] ", []string{"Box", "number"}},
		{"class-parent", "---@class Child : \nlocal c = {}\n", "---@class Child : ", []string{"number", "table"}},
		{"class-generic-constraint", "---@class Box<T: \nlocal b = {}\n", "---@class Box<T: ", []string{"number", "T"}},
		{"generic-constraint", "---@generic T: number, U: \nlocal function f() end\n", "---@generic T: number, U: ", []string{"number", "T"}},
		{"return-value", "---@return ... \nlocal function f() end\n", "---@return ... ", []string{"number", "string"}},
		{"table-shape-field", "---@type {hp: \nlocal x = 1\n", "---@type {hp: ", []string{"number"}},
		{"table-shape-indexer", "---@type {[string]: \nlocal x = 1\n", "---@type {[string]: ", []string{"number"}},
		{"fun-param-type", "---@overload fun(x: \nlocal function f() end\n", "---@overload fun(x: ", []string{"number", "fun"}},
		{"fun-return-type", "---@overload fun(): \nlocal function f() end\n", "---@overload fun(): ", []string{"number", "fun"}},
		{"union-member", "---@type number| \nlocal x = 1\n", "---@type number| ", []string{"string"}},
		{"qualified-trailing-dot", "---@type pico8.\nlocal x = 1\n", "---@type pico8.", []string{"pico8.color"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := analyzeSource(t, uri, []byte(tc.code), nil)
			off := strings.Index(tc.code, tc.marker) + len(tc.marker)
			res := u.CompleteAt(uri, off)
			for _, want := range tc.wants {
				if !hasCompletion(res.Items, want) {
					t.Fatalf("completion missing %q: %+v", want, res.Items)
				}
			}
		})
	}

	// Free-form declaration slots offer no type/name completion.
	for _, code := range []string{
		"---@alias \nlocal x = 1\n",
		"---@alias Foo\nlocal x = 1\n",
		"---@enum \nlocal x = 1\n",
		"---@enum State\nlocal x = 1\n",
		"---@class \nlocal x = 1\n",
		"---@class Foo<T\nlocal x = 1\n",
		"---@generic \nlocal function f() end\n",
		"---@generic T, \nlocal function f() end\n",
		"---@type {\nlocal x = 1\n",
		"---@overload fun(\nlocal function f() end\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		firstLineEnd := strings.Index(code, "\n")
		res := u.CompleteAt(uri, firstLineEnd)
		if len(res.Items) != 0 {
			t.Fatalf("free-form slot %q offered %+v", strings.SplitN(code, "\n", 2)[0], res.Items)
		}
	}
}

func TestAnnotationTypeCompletionMetaAndPrecedence(t *testing.T) {
	metaURI := source.FileURI("/proj/ann.meta.lua")
	metaSrc := `---@meta
---@class Shared
---@alias MetaOnly number
---@class MetaThing
---@field x number
`
	code := `---@class Shared
---@type 
local x = 1
`
	unit, uri, _ := analyzeWithMeta(t, metaURI, metaSrc, code)
	off := strings.Index(code, "---@type \n") + len("---@type ")
	res := unit.CompleteAt(uri, off)
	shared := findCompletion(res.Items, "Shared")
	if shared == nil || shared.Kind != "class" {
		t.Fatalf("Shared completion = %+v", shared)
	}
	if !strings.Contains(shared.Documentation, "Defined at") {
		t.Fatalf("Shared docs missing inline location: %q", shared.Documentation)
	}
	metaOnly := findCompletion(res.Items, "MetaOnly")
	if metaOnly == nil || metaOnly.Detail != "alias" || !strings.Contains(metaOnly.Documentation, "Defined at") {
		t.Fatalf("MetaOnly completion = %+v", metaOnly)
	}
	color := findCompletion(res.Items, "pico8.color")
	if color == nil || color.Kind != "class" || color.Detail != "alias" ||
		!strings.Contains(color.Documentation, "PICO-8 manual") {
		t.Fatalf("pico8.color completion = %+v", color)
	}
}

func TestAnnotationDiagnosticCompletion(t *testing.T) {
	uri := source.FileURI("/cart/ann_diag.lua")
	kindCode := "---@diagnostic \nlocal x = 1\n"
	ku := analyzeSource(t, uri, []byte(kindCode), nil)
	kr := ku.CompleteAt(uri, len("---@diagnostic "))
	for _, want := range []string{"disable", "enable", "disable-next-line", "disable-line"} {
		if !hasCompletion(kr.Items, want) {
			t.Fatalf("diagnostic kind completion missing %q: %+v", want, kr.Items)
		}
	}
	if item := findCompletion(kr.Items, "disable"); item == nil || item.Kind != "keyword" || item.ReplaceSpan.Start != len("---@diagnostic ") {
		t.Fatalf("diagnostic kind item = %+v", item)
	}

	code := "---@diagnostic disable: \nlocal x = 1\n"
	cu := analyzeSource(t, uri, []byte(code), nil)
	cr := cu.CompleteAt(uri, len("---@diagnostic disable: "))
	for _, want := range []string{"all", "param-type-mismatch", "malformed-annotation", "unused-local"} {
		if !hasCompletion(cr.Items, want) {
			t.Fatalf("diagnostic code completion missing %q: %+v", want, cr.Items)
		}
	}
	if hasCompletion(cr.Items, "token-limit") || hasCompletion(cr.Items, "syntax-error") {
		t.Fatalf("non-suppressible diagnostic code offered: %+v", cr.Items)
	}
	if item := findCompletion(cr.Items, "param-type-mismatch"); item == nil ||
		!strings.Contains(item.Detail, "type diagnostic") {
		t.Fatalf("type code item = %+v", item)
	}
	if item := findCompletion(cr.Items, "unused-local"); item == nil ||
		!strings.Contains(item.Detail, "lint") {
		t.Fatalf("lint code item = %+v", item)
	}

	afterComma := "---@diagnostic disable: malformed-annotation, \nlocal x = 1\n"
	au := analyzeSource(t, uri, []byte(afterComma), nil)
	ar := au.CompleteAt(uri, len("---@diagnostic disable: malformed-annotation, "))
	if hasCompletion(ar.Items, "all") {
		t.Fatalf("all offered after comma: %+v", ar.Items)
	}
	if !hasCompletion(ar.Items, "unused-local") {
		t.Fatalf("codes missing after comma: %+v", ar.Items)
	}

	prefixCode := "---@diagnostic dis\nlocal x = 1\n"
	pu := analyzeSource(t, uri, []byte(prefixCode), nil)
	pr := pu.CompleteAt(uri, len("---@diagnostic dis"))
	if !hasCompletion(pr.Items, "disable") || hasCompletion(pr.Items, "enable") {
		t.Fatalf("diagnostic kind prefix = %+v", pr.Items)
	}
}

func TestAnnotationCompletionSuppressionAndGlyphPrecedence(t *testing.T) {
	uri := source.FileURI("/cart/ann_suppress.lua")
	for _, code := range []string{
		"--@pa\nlocal x = 1\n",
		"----@pa\nlocal x = 1\n",
		"--[[ ---@pa ]]\nlocal x = 1\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		off := strings.Index(code, "pa") + len("pa")
		if res := u.CompleteAt(uri, off); len(res.Items) != 0 {
			t.Fatalf("non-doc comment completion for %q = %+v", code, res.Items)
		}
	}

	// Glyph aliases still work in doc prose.
	prose := "--- p8-up\nlocal x = 1\n"
	pu := analyzeSource(t, uri, []byte(prose), nil)
	pr := pu.CompleteAt(uri, len("--- p8-up"))
	gotGlyph := false
	for _, item := range pr.Items {
		if item.InsertText == "⬆️" {
			gotGlyph = true
			break
		}
	}
	if !gotGlyph {
		t.Fatalf("doc prose glyph completion missing: %+v", pr.Items)
	}

	// Annotation type slots suppress glyph aliases.
	for _, code := range []string{
		"---@type p8-up\nlocal x = 1\n",
		"---@param x p8-up\nlocal function f(x) end\n",
		"---@diagnostic disable: p8-up\nlocal x = 1\n",
	} {
		u := analyzeSource(t, uri, []byte(code), nil)
		off := strings.Index(code, "p8-up") + len("p8-up")
		res := u.CompleteAt(uri, off)
		for _, item := range res.Items {
			if item.InsertText == "⬆️" {
				t.Fatalf("glyph completion leaked into annotation slot %q: %+v", code, res.Items)
			}
		}
	}

	// Malformed tag payloads do not fall back to tag completion.
	meta := "---@meta \nlocal x = 1\n"
	mu := analyzeSource(t, uri, []byte(meta), nil)
	if mr := mu.CompleteAt(uri, len("---@meta ")); len(mr.Items) != 0 {
		t.Fatalf("@meta payload completion = %+v", mr.Items)
	}
}

func TestAnnotationCompletionCartIncludedAndCRLF(t *testing.T) {
	uri := source.FileURI("/cart/ann_main.lua")
	crlf := "---@class Player\r\nlocal p = {}\r\n---@type Pl\r\nlocal x = 1\r\n"
	u := analyzeSource(t, uri, []byte(crlf), nil)
	plLine := strings.Index(crlf, "---@type Pl")
	off := plLine + len("---@type Pl")
	res := u.CompleteAt(uri, off)
	player := findCompletion(res.Items, "Player")
	if player == nil {
		t.Fatalf("CRLF type completion missing Player: %+v", res.Items)
	}
	wantStart := plLine + len("---@type ")
	if player.ReplaceSpan.Start != wantStart || player.ReplaceSpan.End != off {
		t.Fatalf("CRLF replacement span = %+v, want %d..%d (player=%q)", player.ReplaceSpan, wantStart, off, crlf[player.ReplaceSpan.Start:player.ReplaceSpan.End])
	}

	// Included Lua file with repeated includes.
	lib := "---@class Shared\n---@type Sh\nlocal y = 1\n"
	cu, _ := analyzeCartWithFiles(t, "#include lib.lua\n#include lib.lua\n", map[string][]byte{
		"/cart/lib.lua": []byte(lib),
	})
	libURI := source.FileURI("/cart/lib.lua")
	libOff := strings.Index(lib, "---@type Sh") + len("---@type Sh")
	lr := cu.CompleteAt(libURI, libOff)
	shared := findCompletion(lr.Items, "Shared")
	if shared == nil {
		t.Fatalf("included completion missing Shared: %+v", lr.Items)
	}
	libTypeStart := strings.Index(lib, "---@type Sh") + len("---@type ")
	if shared.ReplaceURI != libURI || shared.ReplaceSpan.Start != libTypeStart || shared.ReplaceSpan.End != libOff {
		t.Fatalf("included replacement = %q %+v", shared.ReplaceURI, shared.ReplaceSpan)
	}

	// Cart code region.
	cartCode := "---@type \nlocal x = 1\n"
	cartUnit, cartURI := analyzeCartWithFiles(t, cartCode, nil)
	cartOff := strings.Index(string(cartUnit.OriginSources[cartURI]), "---@type ") + len("---@type ")
	cr := cartUnit.CompleteAt(cartURI, cartOff)
	if !hasCompletion(cr.Items, "number") || !hasCompletion(cr.Items, "pico8.color") {
		t.Fatalf("cart annotation type completion = %+v", cr.Items)
	}
	for _, item := range cr.Items {
		if item.ReplaceURI != cartURI {
			t.Fatalf("cart replace URI = %q, want %q", item.ReplaceURI, cartURI)
		}
	}
}

func TestAnnotationCastMetaGlobalsAndShadowing(t *testing.T) {
	metaURI := source.FileURI("/proj/cast.meta.lua")
	metaSrc := `---@meta
---@param x number
function metaFn(x) end
META_CONST = 1
`
	code := `---@class Hidden
local shadow = 1
local function f(shadow)
  ---@cast 
end
`
	unit, uri, _ := analyzeWithMeta(t, metaURI, metaSrc, code)
	off := strings.Index(code, "  ---@cast ") + len("  ---@cast ")
	res := unit.CompleteAt(uri, off)
	if !hasCompletion(res.Items, "metaFn") || !hasCompletion(res.Items, "META_CONST") {
		t.Fatalf("cast meta globals missing: %+v", res.Items)
	}
	if hasCompletion(res.Items, "Hidden") {
		t.Fatalf("cast offered type name: %+v", res.Items)
	}
	sh := findCompletion(res.Items, "shadow")
	if sh == nil || !strings.Contains(sh.Detail, "parameter") {
		t.Fatalf("shadowing cast completion should prefer parameter: %+v", sh)
	}
	count := 0
	for _, item := range res.Items {
		if item.Label == "shadow" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("shadow duplicate count = %d: %+v", count, res.Items)
	}
	if item := findCompletion(res.Items, "META_CONST"); item == nil || item.Kind != "variable" {
		t.Fatalf("META_CONST cast item = %+v", item)
	}
}

func TestAnnotationTypeCompletionForwardGenericAndOrdering(t *testing.T) {
	uri := source.FileURI("/cart/ann_type_forward.lua")
	code := `---@type Later
local x = 1

---@class Later
---@field value number
`
	u := analyzeSource(t, uri, []byte(code), nil)
	off := len("---@type Later")
	res := u.CompleteAt(uri, off)
	later := findCompletion(res.Items, "Later")
	if later == nil || later.Kind != "class" {
		t.Fatalf("forward type completion missing Later: %+v", res.Items)
	}
	if later.ReplaceSpan.Start != len("---@type ") || later.ReplaceSpan.End != off {
		t.Fatalf("forward type span = %+v", later.ReplaceSpan)
	}

	methodCode := `---@class Box<T>
local Box = {}

---@generic U: number
---@param x 
function Box:get(x) end
`
	mu := analyzeSource(t, uri, []byte(methodCode), nil)
	moff := strings.Index(methodCode, "---@param x \n") + len("---@param x ")
	mr := mu.CompleteAt(uri, moff)
	if !hasCompletion(mr.Items, "T") || !hasCompletion(mr.Items, "U") {
		t.Fatalf("class/function generic type completion = %+v", mr.Items)
	}

	// Deterministic group ordering: type parameters, inline, meta, catalog,
	// primitives, fun).
	orderCode := `---@class Zeta
local Z = 1
---@generic T
---@param x 
local function f(x) end
`
	ou := analyzeSource(t, uri, []byte(orderCode), nil)
	ooff := strings.Index(orderCode, "---@param x \n") + len("---@param x ")
	or := ou.CompleteAt(uri, ooff)
	rank := map[string]int{"T": 1, "Zeta": 2, "pico8.color": 4, "number": 5, "fun": 6}
	last := 0
	for _, item := range or.Items {
		if g, ok := rank[item.Label]; ok {
			if g < last {
				t.Fatalf("type completion ranking out of order at %q: %+v", item.Label, or.Items)
			}
			last = g
		}
	}

	// Vararg parameter type slot and optional marker spans.
	paramCode := "---@param ... \nlocal function f(...) end\n"
	pu := analyzeSource(t, uri, []byte(paramCode), nil)
	pr := pu.CompleteAt(uri, len("---@param ... "))
	if !hasCompletion(pr.Items, "number") {
		t.Fatalf("vararg param type completion = %+v", pr.Items)
	}
	fnCode := "---@param x number?\nlocal function f(x) end\n"
	fu := analyzeSource(t, uri, []byte(fnCode), nil)
	fr := fu.CompleteAt(uri, len("---@param x number?"))
	// No partial token after '?'; an empty list is fine, but no bogus items.
	for _, item := range fr.Items {
		if item.Label == "error" {
			t.Fatalf("error type offered: %+v", fr.Items)
		}
	}
}

func TestAnnotationCompletionIndentedWhitespaceAndStandalone(t *testing.T) {
	uri := source.FileURI("/cart/ann_indent.lua")
	code := "  --- @pa\n  local x = 1\n"
	u := analyzeSource(t, uri, []byte(code), nil)
	off := strings.Index(code, "--- @pa") + len("--- @pa")
	res := u.CompleteAt(uri, off)
	if !hasCompletion(res.Items, "@param") {
		t.Fatalf("indented spaced tag completion = %+v", res.Items)
	}
	if len(res.Items) != 1 {
		t.Fatalf("indented tag completion count = %d: %+v", len(res.Items), res.Items)
	}
	if p := findCompletion(res.Items, "@param"); p == nil || p.ReplaceSpan.Start != strings.Index(code, "@pa") || p.ReplaceSpan.End != off {
		t.Fatalf("indented tag replacement = %+v", p)
	}

	// Standalone doc comment without a target still completes tags/types.
	standalone := "---@type \n"
	su := analyzeSource(t, uri, []byte(standalone), nil)
	sr := su.CompleteAt(uri, len("---@type "))
	if !hasCompletion(sr.Items, "number") || !hasCompletion(sr.Items, "pico8.color") {
		t.Fatalf("standalone type completion = %+v", sr.Items)
	}
}

func TestAnnotationCompletionAfterTrailingNewlineSuppressed(t *testing.T) {
	uri := source.FileURI("/cart/ann_newline.lua")
	code := "---@type \n"
	u := analyzeSource(t, uri, []byte(code), nil)
	res := u.CompleteAt(uri, len(code))
	for _, item := range res.Items {
		if strings.HasPrefix(item.Label, "@") || item.Label == "number" || item.Label == "pico8.color" {
			t.Fatalf("annotation completion leaked after trailing newline: %+v", res.Items)
		}
	}
}
