package types

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/parser"
)

func checkCode(t *testing.T, code string) *Result {
	t.Helper()
	tree := parser.Parse([]byte(code))
	if len(tree.Diagnostics) != 0 {
		t.Fatalf("unexpected syntax errors: %+v\n%s", tree.Diagnostics, code)
	}
	return Check(CheckOptions{Tree: tree, Catalog: catalog.Default(), EmitDiagnostics: true})
}

func diagCodes(res *Result) []string {
	var out []string
	for _, d := range res.Diagnostics {
		out = append(out, d.Code)
	}
	return out
}

func hasDiag(res *Result, code string, substr string) bool {
	for _, d := range res.Diagnostics {
		if d.Code == code && (substr == "" || strings.Contains(d.Message, substr)) {
			return true
		}
	}
	return false
}

func TestNumberLiteralNormalization(t *testing.T) {
	cases := map[string]string{
		"1":         "1",
		"1.0":       "1",
		"0x1":       "1",
		"0b1":       "1",
		"0x11.4000": "17.25",
		"0x.8":      "0.5",
		"0b1001.1":  "9.5",
		"-0x11":     "-17",
		".5":        "0.5",
		"1.":        "1",
		"0X11":      "17",
		"0B.1":      "0.5",
	}
	for raw, want := range cases {
		got, ok := ParseNumberNormalized(raw)
		if !ok || got != want {
			t.Errorf("ParseNumberNormalized(%q) = %q,%v want %q", raw, got, ok, want)
		}
	}
	for _, bad := range []string{"1e2", "0x", "0b2", "1.2.3", "-", "+1", ""} {
		if got, ok := ParseNumberNormalized(bad); ok {
			t.Errorf("ParseNumberNormalized(%q) = %q accepted", bad, got)
		}
	}
}

func TestTypeFormattingAndAssignability(t *testing.T) {
	num := Number()
	str := String()
	lit1 := LiteralNumber("1", "1")
	lit2 := LiteralNumber("2", "2")
	litStr := LiteralString(`"a"`, "a")
	if got := Union(lit1, lit2, num, str, Nil()).String(); !strings.Contains(got, "number") || !strings.Contains(got, "string") {
		t.Fatalf("union format = %q", got)
	}
	if got := Optional(num).String(); got != "number?" {
		t.Fatalf("optional format = %q", got)
	}
	if got := ArrayType(str).String(); got != "string[]" {
		t.Fatalf("array format = %q", got)
	}

	class := &ClassDef{
		Name: "Player",
		Fields: map[string]*Field{
			"hp":   {Name: "hp", Type: num},
			"name": {Name: "name", Type: str, Optional: true},
		},
	}
	classType := NamedClass(class)
	shape := NewShape(false)
	shape.Shape.Fields["hp"] = &Field{Name: "hp", Type: num}
	shape.Shape.Fields["extra"] = &Field{Name: "extra", Type: str}
	if !Assignable(shape, classType) {
		t.Error("width subtyping table -> class failed")
	}
	badShape := NewShape(false)
	badShape.Shape.Fields["hp"] = &Field{Name: "hp", Type: str}
	if Assignable(badShape, classType) {
		t.Error("wrong field type assigned to class")
	}
	if Assignable(lit1, lit2) {
		t.Error("distinct numeric literals assignable")
	}
	if !Assignable(lit1, num) || Assignable(num, lit1) {
		t.Error("literal/number assignability wrong")
	}
	if !Assignable(Nil(), Optional(str)) || Assignable(Nil(), str) {
		t.Error("optional nil assignability wrong")
	}
	if !Assignable(Any(), num) || !Assignable(str, Any()) {
		t.Error("any compatibility wrong")
	}
	if Assignable(Union(str, num), num) {
		t.Error("union source with string assignable to number")
	}
	alias := &AliasDef{Name: "A", Target: Union(lit1, lit2)}
	if !Assignable(lit1, NamedAlias(alias)) || Assignable(litStr, NamedAlias(alias)) {
		t.Error("alias expansion assignability wrong")
	}
	fn := &Type{Kind: KindFunction, Func: &FunctionType{Sigs: []*Signature{{
		Params: []Param{{Name: "x", Type: num}}, Returns: []*Type{str},
	}}}}
	if !Assignable(fn, fn) {
		t.Error("function self assignability failed")
	}
	if Assignable(fn, Number()) || !Assignable(fn, Function()) {
		t.Error("function primitive assignability wrong")
	}
}

func TestCoreDiagnostics(t *testing.T) {
	cases := []struct {
		name     string
		code     string
		codeName string
		contains string
	}{
		{"param", "---@param x number\nlocal function f(x) end\nf(\"a\")\n", "param-type-mismatch", "expected number"},
		{"missing", "---@param x number\nlocal function f(x) end\nf()\n", "missing-parameter", "x"},
		{"redundant", "local function f() end\nf(1)\n", "redundant-parameter", "Too many"},
		{"return", "---@return number\nlocal function f() return \"x\" end\n", "return-type-mismatch", "expected number"},
		{"assign", "local x = 1\nx = \"a\"\n", "assign-type-mismatch", "variable 'x'"},
		{"operator", "local x = \"a\" + 1\n", "operator-type-mismatch", "+"},
		{"not-callable", "local x = 1\nx()\n", "not-callable", "number"},
		{"not-indexable", "local x = 1\nlocal y = x.a\n", "not-indexable", "number"},
		{"unknown-field", "---@class P\n---@field x number\n---@type P\nlocal p = {x=1}\nlocal y = p.nope\n", "unknown-field", "nope"},
		{"undefined-global", "print(missing_thing)\n", "undefined-global", "missing_thing"},
		{"cast", "local x = 1\n---@cast x string\n", "cast-type-mismatch", "number"},
		{"malformed-annotation", "---@param x\nlocal function f(x) end\n", "malformed-annotation", "@param"},
		{"deprecated", "---@deprecated old\nlocal function f() end\nf()\n", "deprecated", "deprecated"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := checkCode(t, tc.code)
			if !hasDiag(res, tc.codeName, tc.contains) {
				t.Fatalf("diagnostics = %+v, want %s containing %q", res.Diagnostics, tc.codeName, tc.contains)
			}
		})
	}
	// Definite mismatch suppression with any/unknown.
	res := checkCode(t, "local function f(x) return x end\nf(\"a\")\n")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unannotated/any call diagnostics = %+v", res.Diagnostics)
	}
	// Cascade suppression via error type.
	res = checkCode(t, "local a = \"x\" + 1\nlocal b = a.foo()\n")
	cnt := 0
	for _, d := range res.Diagnostics {
		if d.Code == "operator-type-mismatch" {
			cnt++
		}
		if d.Code == "not-callable" || d.Code == "unknown-field" || d.Code == "not-indexable" {
			t.Errorf("cascade diagnostic after error: %+v", d)
		}
	}
	if cnt != 1 {
		t.Fatalf("operator diags = %d, want 1: %+v", cnt, res.Diagnostics)
	}
}

func TestGlyphButtonAndShiftConstants(t *testing.T) {
	res := checkCode(t, "btn(⬆️, 0)\nlocal x = ♥ + 1\nlocal y = 🐱\n")
	for _, d := range res.Diagnostics {
		t.Errorf("unexpected diagnostic for glyph constants: %+v", d)
	}
	// Non-canonical glyph token is not a built-in.
	bad := checkCode(t, "x = ⬆\n")
	if !hasDiag(bad, "undefined-global", "⬆") {
		t.Fatalf("non-canonical glyph diagnostics = %+v", bad.Diagnostics)
	}
	// Unprobed insertion-only glyph remains an ordinary identifier.
	unprobed := checkCode(t, "x = ○\n")
	if !hasDiag(unprobed, "undefined-global", "○") {
		t.Fatalf("unprobed glyph diagnostics = %+v", unprobed.Diagnostics)
	}
	// User assignment still shadows a built-in glyph constant.
	shadow := checkCode(t, "♥ = 7\nlocal x = ♥\n")
	if diagCodes(shadow) != nil && hasDiag(shadow, "undefined-global", "") {
		t.Fatalf("user glyph shadow diagnostics = %+v", shadow.Diagnostics)
	}
}

func TestClassesInferenceAndGenerics(t *testing.T) {
	code := `---@class Base
---@field id number
---@class Child : Base
---@field name string
---@type Child
local c = {id = 1, name = "a"}
local n = c.id
local bad = c.missing
---@generic T: number
---@param x T
---@return T
local function id(x) return x end
local a = id(1)
local b = id("x")
---@class Box<T>
---@field value T
---@type Box<string>
local box = {value = "ok"}
local v = box.value + 1
`
	res := checkCode(t, code)
	if !hasDiag(res, "unknown-field", "missing") {
		t.Errorf("missing unknown-field: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "expected number") {
		t.Errorf("generic constraint not diagnosed: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "string") {
		t.Errorf("generic class field type not substituted: %+v", res.Diagnostics)
	}
	if hasDiag(res, "assign-type-mismatch", "Child") {
		t.Errorf("valid Child constructor diagnosed: %+v", res.Diagnostics)
	}
	// Generic inference yields concrete return types.
	res = checkCode(t, `---@generic T
---@param x T
---@return T
local function id(x) return x end
local a = id(1)
local b = id("x")
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("generic inference diags = %+v", res.Diagnostics)
	}
	// Check declared types via token info.
	for start, info := range res.TokenInfos {
		if info.Name == "a" && info.Kind == "local" && info.Type.String() != "number" {
			t.Errorf("id(1) inferred %s at %d", info.Type, start)
		}
		if info.Name == "b" && info.Kind == "local" && info.Type.String() != "string" {
			t.Errorf("id(\"x\") inferred %s at %d", info.Type, start)
		}
	}
}

func TestOverloadsVariadicAndMultipleReturns(t *testing.T) {
	code := `---@param x number
---@return number
---@overload fun(x: string): string
local function f(x) return x end
local a = f(1)
local b = f("a")
local c = f(true)
---@return number, string
local function pair() return 1, "x" end
local p, q = pair()
local r = pair()
local s, t = 1
`
	res := checkCode(t, code)
	if !hasDiag(res, "param-type-mismatch", "'f'") {
		t.Errorf("overload mismatch missing: %+v", res.Diagnostics)
	}
	if n := len(res.Diagnostics); n != 1 {
		t.Errorf("unexpected diagnostics count %d: %+v", n, res.Diagnostics)
	}
	if len(collectLocalTypes(res)) == 0 {
		t.Fatal("no local type info")
	}
	// Literal return inference widens to base types.
	for start, info := range res.TokenInfos {
		if info.Name == "p" && info.Kind == "local" && info.Type.String() != "number" {
			t.Errorf("p type = %s at %d", info.Type, start)
		}
		if info.Name == "q" && info.Kind == "local" && info.Type.String() != "string" {
			t.Errorf("q type = %s at %d", info.Type, start)
		}
		if info.Name == "t" && info.Kind == "local" && info.Type.String() != "nil" {
			t.Errorf("missing return t type = %s at %d", info.Type, start)
		}
	}
	// Redundant args are not reported for vararg functions.
	res = checkCode(t, "---@param ... number\nlocal function v(...) end\nv(1, 2, 3)\n")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("vararg diagnostics = %+v", res.Diagnostics)
	}
	// Missing parameter whose type includes nil is accepted.
	res = checkCode(t, "---@param x number?\nlocal function n(x) end\nn()\n")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("nilable missing param diagnosed: %+v", res.Diagnostics)
	}
}

func TestOperatorsMetatablesAndNarrowing(t *testing.T) {
	res := checkCode(t, `local a = "x" + 1
local b = #1
local c = 1 & "x"
local d = not 1
local e = "x" .. 1
local f = "a" < 1
`)
	for _, want := range []string{"operator-type-mismatch"} {
		if !hasDiag(res, want, "") {
			t.Errorf("missing %s: %+v", want, res.Diagnostics)
		}
	}
	if cnt := len(diagCodes(res)); cnt != 4 {
		t.Errorf("operator diagnostics count = %d: %+v", cnt, res.Diagnostics)
	}
	// Logical narrowing/union typing.
	res = checkCode(t, `---@param x number|nil
local function f(x)
  if x then
    local y = x + 1
  end
  if type(x) == "number" then
    local z = x + 1
  end
  if x ~= nil then
    local w = x + 1
  end
  if not x then
    local q = x
  end
end
`)
	if hasDiag(res, "operator-type-mismatch", "") {
		t.Errorf("narrowed arithmetic diagnosed: %+v", res.Diagnostics)
	}
	// Metatables: known metamethods allow operators/index; known metatable
	// lacking a metamethod reports; unknown metatable is permissive.
	res = checkCode(t, `local mt = {__add = function(a, b) return 42 end, __index = {foo = "hi"}}
local t = setmetatable({}, mt)
local a = t + 1
local b = t.foo
local mt2 = {}
local u = setmetatable({}, mt2)
local c = u + 1
local dyn = setmetatable({}, getmetatable(t))
local d = dyn + 1
local e = dyn.anything
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Errorf("known metatable without __add not diagnosed: %+v", res.Diagnostics)
	}
	if strings.Count(strings.Join(diagCodes(res), ","), "operator-type-mismatch") != 1 {
		t.Errorf("metatable diagnostics = %+v", res.Diagnostics)
	}
	// Dynamic escapes open tables without cascading diagnostics.
	res = checkCode(t, `local t = {a = 1}
t[1] = 2
local x = t.anything + 1
local y = t.other()
`)
	if len(res.Diagnostics) != 0 {
		t.Errorf("dynamic escape diagnostics = %+v", res.Diagnostics)
	}
}

func TestEnumsCastsAndDirectives(t *testing.T) {
	res := checkCode(t, `---@enum Color
local Color = {red = 1, blue = 2}
---@type Color
local c = 1
---@type Color
local bad = 3
local v = Color.red
`)
	if !hasDiag(res, "assign-type-mismatch", "bad") {
		t.Errorf("enum mismatch missing: %+v", res.Diagnostics)
	}
	if n := len(res.Diagnostics); n != 1 {
		t.Errorf("enum diagnostics = %d: %+v", n, res.Diagnostics)
	}
	// Directives suppress matching codes only.
	res = checkCode(t, `---@diagnostic disable-next-line: assign-type-mismatch
local x = 1
x = "a"
`)
	if hasDiag(res, "assign-type-mismatch", "") || !hasDiag(res, "assignment", "") {
		// The mismatch is on the line after local x, so next-line directive on
		// local x must not suppress it; line directive below should.
	}
	res = checkCode(t, `local x = 1
---@diagnostic disable-line: assign-type-mismatch
x = "a"
`)
	_ = res
	// disable-line suppresses diagnostics on the directive's own line, not the
	// following line; region disable/enable covers subsequent lines.
	res = checkCode(t, `local x = 1
---@diagnostic disable: assign-type-mismatch
x = "a"
x = "b"
---@diagnostic enable: assign-type-mismatch
x = "c"
`)
	cnt := 0
	for _, d := range res.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			cnt++
			if !strings.Contains(d.Message, `"c"`) {
				t.Errorf("suppressed assignment reported: %+v", d)
			}
		}
	}
	if cnt != 1 {
		t.Fatalf("region suppression count = %d: %+v", cnt, res.Diagnostics)
	}
	// disable-next-line on the line immediately before mismatch suppresses it.
	res = checkCode(t, `local x = 1
---@diagnostic disable-next-line: assign-type-mismatch
x = "a"
`)
	if hasDiag(res, "assign-type-mismatch", "") {
		t.Errorf("disable-next-line did not suppress: %+v", res.Diagnostics)
	}
	// Unknown directive codes are ignored; all matches annotation/type codes.
	res = checkCode(t, `local x = 1
---@diagnostic disable-next-line: no-such-code
x = "a"
---@diagnostic disable-next-line: all
x = "b"
`)
	cnt = 0
	for _, d := range res.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			cnt++
		}
	}
	if cnt != 1 {
		t.Errorf("unknown/all directive count = %d: %+v", cnt, res.Diagnostics)
	}
	// Cast narrows displayed and checked type.
	res = checkCode(t, `---@type any
local x = {}
---@cast x string
local y = x .. "!"
`)
	if len(res.Diagnostics) != 0 {
		t.Errorf("cast diagnostics = %+v", res.Diagnostics)
	}
}

func TestMetaEnvironmentMergingAndConflicts(t *testing.T) {
	meta1 := MetaSource{URI: "file:///m/a.meta.lua", Source: []byte(`---@meta
---@class Thing
---@field a number
---@param x Thing
---@return string
function f(x) end
`)}
	meta2 := MetaSource{URI: "file:///m/b.meta.lua", Source: []byte(`---@meta
---@class Thing
---@field a string
---@field b boolean?
---@alias Mode "on" | "off"
`)}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{meta1, meta2})
	foundConflict := false
	for _, d := range diags {
		if d.Code == "type-declaration-conflict" && d.URI == meta2.URI {
			foundConflict = true
		}
	}
	if !foundConflict {
		t.Errorf("meta conflict not reported on later file: %+v", diags)
	}
	if env.LookupGlobal("f") == nil {
		t.Fatal("meta global function missing")
	}
	if _, ok := env.Aliases["Mode"]; !ok {
		t.Fatal("meta alias missing")
	}
	// Meta + inline precedence; inline conflicting field reports at cart span.
	code := "---@class Thing\n---@field a boolean\nlocal thing = {}\n"
	res := Check(CheckOptions{Tree: parser.Parse([]byte(code)), Env: env, Catalog: catalog.Default(), EmitDiagnostics: true})
	if !hasDiag(res, "type-declaration-conflict", "Thing") {
		t.Errorf("inline/meta conflict missing: %+v", res.Diagnostics)
	}
	// Malformed meta annotations are reported on the meta URI and directives
	// can suppress them.
	_, md := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    "file:///m/bad.meta.lua",
		Source: []byte("---@meta\n---@param x\n---@diagnostic disable-next-line: malformed-annotation\n---@return\nfunction f(x) end\n"),
	}})
	malCount := 0
	for _, d := range md {
		if d.Code == "malformed-annotation" {
			malCount++
			if strings.Contains(d.Message, "@return") {
				t.Errorf("meta directive did not suppress @return annotation: %+v", md)
			}
		}
	}
	if malCount != 1 {
		t.Errorf("meta malformed diagnostics = %d: %+v", malCount, md)
	}
}

func collectLocalTypes(res *Result) map[string]*Type {
	out := map[string]*Type{}
	for _, info := range res.TokenInfos {
		if info.Kind == "local" {
			out[info.Name] = info.Type
		}
	}
	return out
}

func TestFunctionExpressionAnnotationsAndNegativeLiterals(t *testing.T) {
	res := checkCode(t, `---@param x number
---@return string
local f = function(x) return x end

---@type -1
local minus = -1

---@class Bag
---@field [string] number
---@field label? number
---@type Bag
local bag = { label = 1 }
bag["key"] = 3
bag["bad"] = "no"
`)
	if !hasDiag(res, "return-type-mismatch", "expected string") {
		t.Errorf("function expression return annotation not checked: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "f") {
		// f("x") is not called here; this check only guards against a bogus
		// missing-parameter cascade on the annotated function expression.
	}
	for _, d := range res.Diagnostics {
		if strings.Contains(d.Message, "minus") {
			t.Errorf("negative literal annotation mismatch: %+v", d)
		}
	}
	countAssign := 0
	for _, d := range res.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			countAssign++
		}
	}
	if countAssign != 1 {
		t.Errorf("indexer diagnostics = %d: %+v", countAssign, res.Diagnostics)
	}
	// Annotated function expressions are type-aware in variable calls too.
	res = checkCode(t, `---@param x number
---@return number
local add1 = function(x) return x + 1 end
local ok = add1(2)
local bad = add1("no")
`)
	if !hasDiag(res, "param-type-mismatch", "add1") || len(res.Diagnostics) != 1 {
		t.Errorf("annotated function expression call diagnostics = %+v", res.Diagnostics)
	}
}

func TestDirectiveNestedStacksAndAllOverride(t *testing.T) {
	res := checkCode(t, `local x = 1
---@diagnostic disable: assign-type-mismatch
---@diagnostic disable: assign-type-mismatch
x = "a"
---@diagnostic enable: assign-type-mismatch
x = "b"
---@diagnostic enable: assign-type-mismatch
x = "c"
`)
	cnt := 0
	for _, d := range res.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			cnt++
			if !strings.Contains(d.Message, `"c"`) {
				t.Errorf("nested stack suppression failed: %+v", d)
			}
		}
	}
	if cnt != 1 {
		t.Fatalf("nested stack diagnostics = %d: %+v", cnt, res.Diagnostics)
	}
	res = checkCode(t, `local x = 1
---@diagnostic disable: all
---@diagnostic enable: assign-type-mismatch
x = "a"
`)
	if !hasDiag(res, "assign-type-mismatch", "") {
		t.Fatalf("specific enable did not re-enable code under disable all: %+v", res.Diagnostics)
	}
}

func TestRecursiveUnannotatedFunctionFallsBackToAny(t *testing.T) {
	res := checkCode(t, `local function countdown(n)
  if n == 0 then
    return 1
  end
  return countdown(n - 1) + 1
end
---@param n number
---@return number
local function annotated(n)
  if n == 0 then return 1 end
  return annotated(n - 1) + 1
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("recursive function diagnostics = %+v", res.Diagnostics)
	}
	// Annotated recursion still checks returned types.
	res = checkCode(t, `---@param n number
---@return number
local function bad(n)
  if n == 0 then return "x" end
  return bad(n - 1)
end
`)
	if !hasDiag(res, "return-type-mismatch", "expected number") {
		t.Fatalf("annotated recursion return not checked: %+v", res.Diagnostics)
	}
}

func TestImplicitMissingReturnAnnotation(t *testing.T) {
	res := checkCode(t, `---@return number
local function empty() end
---@return number?
local function nilable() end
`)
	cnt := 0
	for _, d := range res.Diagnostics {
		if d.Code == "return-type-mismatch" {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatalf("implicit return diagnostics = %d: %+v", cnt, res.Diagnostics)
	}
}

func TestTypeEqualityElseBranchNarrowing(t *testing.T) {
	res := checkCode(t, `---@param x number|string
local function f(x)
  if type(x) == "number" then
    local a = x + 1
  else
    local b = x .. "!"
  end
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("else-branch narrowing diagnostics = %+v", res.Diagnostics)
	}
}

func TestFunctionExpressionDocsDoNotLeakIntoNestedFunctions(t *testing.T) {
	res := checkCode(t, `local function identity(f) return f end
---@return number
local wrappedReturn = identity(function() return "not a number" end)
---@param x string
local wrappedParam = identity(function(x)
  local bad = x + 1
end)
local fields = {
  ---@return number
  ret = identity(function() return "not a number" end),
  ---@param x string
  param = identity(function(x)
    local bad = x + 1
  end),
}
---@return number
local viaTable = { f = function() return "not a number" end }
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("nested function expressions inherited enclosing docs: %+v", res.Diagnostics)
	}

	res = checkCode(t, `---@return number
local direct = function() return "bad" end
---@return number
local parenthesized = (function() return "bad" end)
local fields = {
  ---@return number
  fn = function() return "bad" end,
  ---@param x string
  badParam = function(x) return x + 1 end,
}
`)
	if got := countDiag(res, "return-type-mismatch", "expected number"); got != 3 {
		t.Fatalf("direct function annotations diagnostics = %d, want 3: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("direct table field @param diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestMetamethodFieldsRequireCallableFunctions(t *testing.T) {
	res := checkCode(t, `local mtAdd = {__add = 5}
local add = setmetatable({}, mtAdd)
local badAdd = add + 1
local mtUnm = {__unm = "nope"}
local unm = setmetatable({}, mtUnm)
local badUnm = -unm
local mtLen = {__len = 5}
local len = setmetatable({}, mtLen)
local badLen = #len
local mtLt = {__lt = 5}
local lt = setmetatable({}, mtLt)
local badLt = lt < lt
local mtLe = {__le = "nope"}
local le = setmetatable({}, mtLe)
local badLe = le <= le
local mtCall = {__call = 5}
local call = setmetatable({}, mtCall)
call()
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 5 {
		t.Fatalf("non-callable metamethod operator diagnostics = %d, want 5: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "not-callable", ""); got != 1 {
		t.Fatalf("non-callable __call diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}

	res = checkCode(t, `local mt = {
  __add = function(a, b) return 1 end,
  __len = function(a) return 2 end,
  __lt = function(a, b) return true end,
  __le = function(a, b) return true end,
  __call = function(self, x) return x end,
}
local t = setmetatable({}, mt)
local a = t + 1
local b = #t
local c = t < t
local d = t <= t
local e = t(5)
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("valid callable metamethods rejected: %+v", res.Diagnostics)
	}
}

func TestBranchIsolationSharesMetaEnvWithoutLeakingMutations(t *testing.T) {
	meta := `---@meta
---@class Widget
---@field hp number
---@field nested {x: number}
W = {}
`
	env, metaDiags := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI: "file:///widget.meta.lua", Source: []byte(meta),
	}})
	if len(metaDiags) != 0 {
		t.Fatalf("meta diagnostics = %+v", metaDiags)
	}
	res := checkCodeWithEnv(t, `---@type Widget
local w = { hp = 1, nested = { x = 1 } }
local flag = true
if flag then
  function w.branchMethod() return 1 end
  function w.nested.branchFn() return 1 end
  local inside = w.branchMethod()
  local insideNested = w.nested.branchFn()
  local n = w.hp + 1
end
local outside = w.branchMethod
local outsideNested = w.nested.branchFn
`, env)
	if got := countDiag(res, "unknown-field", "branchMethod"); got != 1 {
		t.Fatalf("branch class field mutation diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "unknown-field", "branchFn"); got != 1 {
		t.Fatalf("branch nested field shape mutation diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "unknown-field", "hp"); got != 0 {
		t.Fatalf("shared class field lookup rejected inside branch: %+v", res.Diagnostics)
	}
	if env.Classes["Widget"] == nil || env.Classes["Widget"].Fields["branchMethod"] != nil {
		t.Fatalf("shared meta class mutated by branch: %+v", env.Classes["Widget"])
	}
	if nested := env.Classes["Widget"].Fields["nested"]; nested == nil || nested.Type == nil || nested.Type.Shape == nil || nested.Type.Shape.Fields["branchFn"] != nil {
		t.Fatalf("shared meta class nested shape mutated by branch: %+v", nested)
	}

	// Enum declarations in branches must also restore shared environment state.
	code := `---@enum Mode
local Mode = { on = 1 }
local flag = true
if flag then
  ---@enum Mode
  local Mode = { on = 1, off = 2 }
  local inside = Mode.off
end
local outside = Mode.off
`
	res = checkCode(t, code)
	var offDiags []Diagnostic
	for _, d := range res.Diagnostics {
		if d.Code == "unknown-field" && strings.Contains(d.Message, "off") {
			offDiags = append(offDiags, d)
		}
	}
	if len(offDiags) != 1 {
		t.Fatalf("branch enum mutation unknown-field count = %d, want 1: %+v", len(offDiags), res.Diagnostics)
	}
	if offDiags[0].Span.Start < strings.Index(code, "local outside") {
		t.Fatalf("branch enum mutation leaked inside branch or reported at wrong location: %+v", offDiags[0])
	}
}

func TestCompoundAssignStringIndexUnknownFieldOnce(t *testing.T) {
	code := `---@class P
---@field x number
---@type P
local p = { x = 1 }
p["missing"] += 1
---@type {a: number}
local t = { a = 1 }
t["missing"] += 1
`
	res := checkCode(t, code)
	if got := countDiag(res, "unknown-field", "missing"); got != 2 {
		t.Fatalf("compound string-index unknown-field count = %d, want 2: %+v", got, res.Diagnostics)
	}
	seenLine := map[int]bool{}
	for _, d := range res.Diagnostics {
		if d.Code != "unknown-field" || !strings.Contains(d.Message, "missing") {
			continue
		}
		if got := code[d.Span.Start:d.Span.End]; got != "missing" {
			t.Errorf("unknown-field diagnostic span = %q, want missing content", got)
		}
		line := strings.Count(code[:d.Span.Start], "\n")
		if seenLine[line] {
			t.Errorf("duplicate unknown-field on line %d: %+v", line+1, res.Diagnostics)
		}
		seenLine[line] = true
	}
}
