package types

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound2OptionalAndUnionExpectedTypes(t *testing.T) {
	res := checkCode(t, `---@class P
---@field name? string
---@type P
local p = { name = nil }
---@type {x: number}|{x: string}
local t = { x = "s" }
---@type number[]|string[]
local arr = {"s"}
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("optional/union expected diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class Box<T>
---@field value T
---@type Box<"a"|"b">
local ok = { value = "a" }
---@type Box<number>
local bad = { value = 1 }
bad.value = "wrong"
`)
	if countDiag(res, "assign-type-mismatch", "variable 'ok'") != 0 {
		t.Fatalf("generic literal constructor rejected: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "field 'value'") {
		t.Fatalf("generic class field assignment not diagnosed: %+v", res.Diagnostics)
	}
}

func TestRound2UnknownMetatableAndAnyOperators(t *testing.T) {
	res := checkCode(t, `local function f(mt)
  local t = setmetatable({}, mt)
  local x = t + 1
  local y = x.foo
  local s = t .. "a"
  local z = s + 1
  local len = #t
  local bad = len + 1
end
local function g(x)
  local a = x + "s"
  local b = x .. true
  local c = x & 1
  local d = x - true
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unknown metatable/any operator diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2OperatorsLiteralStringsAndMetamethodReturns(t *testing.T) {
	code := `local a = #"hello"
local b = ("abc")[1]
local bad = b + 1
local mt = {}
---@return number
mt.__add = function(x, y) return 1 end
---@return string
mt.__concat = function(x, y) return "s" end
---@return number
mt.__len = function(x) return 1 end
local t = setmetatable({}, mt)
local add = t + 1
local cat = t .. "x"
local len = #t
local reverse = 1 + t
`
	res := checkCode(t, code)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("literal string/metamethod operator mismatches = %d, want 1: %+v", got, res.Diagnostics)
	}
	for _, name := range []string{"add", "cat", "len", "reverse"} {
		off := strings.Index(code, "local "+name+" =") + len("local ")
		info := res.TokenInfos[off]
		if info == nil || info.Type == nil {
			t.Fatalf("token info %s missing: %+v", name, info)
		}
		want := "number"
		if name == "cat" {
			want = "string"
		}
		if info.Type.String() != want {
			t.Errorf("metamethod result %s = %s, want %s", name, info.Type, want)
		}
	}
}

func TestRound2GenericDeterminismAndClassConstraint(t *testing.T) {
	code := `---@generic T
---@param x {a: T, b: T}
---@return T
local function get(x) return x.a end
local r = get({a = 1, b = "s"})
`
	var first string
	for i := 0; i < 40; i++ {
		res := checkCode(t, code)
		var diag string
		for _, d := range res.Diagnostics {
			diag += d.Code + ":" + d.Message + ";"
		}
		if i == 0 {
			first = diag
		} else if diag != first {
			t.Fatalf("nondeterministic generic diagnostics:\n%s\nvs\n%s", first, diag)
		}
	}
	res := checkCode(t, `---@class NumBox<T: number>
---@field value T
local marker = 1
---@type NumBox
local b = {value = "bad"}
`)
	if !hasDiag(res, "assign-type-mismatch", "bad") {
		t.Fatalf("class generic constraint not enforced: %+v", res.Diagnostics)
	}
}

func TestRound2PrepassIsolationAndTransitiveChains(t *testing.T) {
	res := checkCode(t, `---@param t {x: number}
function f(t)
  local a = t.missing
  rawset(t, "other", 1)
end
`)
	if got := countDiag(res, "unknown-field", "missing"); got != 1 {
		t.Fatalf("prepass leaked parameter mutation: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class Foo
---@field x number
function caller1() local a = make(); a.late(); a.nope() end
function make()
  ---@type Foo
  local f = {x = 1}
  return f
end
function caller2() local a = make(); a.late(); a.nope() end
function Foo.late() end
`)
	if got := countDiag(res, "unknown-field", "nope"); got != 2 {
		t.Fatalf("prepass class identity leak unknown-field count = %d, want 2: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "unknown-field", "late"); got != 0 {
		t.Fatalf("forward dot method not predeclared: %+v", res.Diagnostics)
	}
	res = checkCode(t, `function a() return b() end
function b() return c() end
function c() return 1 end
local x = a()
local y = x .. "s"
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("transitive forward chain diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2NarrowingNestedAndShadowedType(t *testing.T) {
	res := checkCode(t, `---@type number|string
local x = 1
if type(x) == "number" then
  if x then
    x = "ok"
  end
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("nested narrowing assignment diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@param type fun(v: any): string
---@param x number|string
local function f(type, x)
  if type(x) == "string" then
    local n = #x
  end
end
`)
	if !hasDiag(res, "operator-type-mismatch", "#") {
		t.Fatalf("shadowed type() still narrowed: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@param x number?
local function f(x)
  if nil ~= x then
    local y = x + 1
  end
  if "string" == type(x) then
    local s = x .. "b"
  end
  if type(x) == "string" then
    local bad = x + 1
  end
end
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("reversed narrowing diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestRound2TableDynamicKeysOpenIndexersAndEmptyStrings(t *testing.T) {
	res := checkCode(t, `local k = "x"
local t = {[k] = "hello"}
if t.missing then
  local n = t.missing + 1
end
local mixed = {1, a = 2}
if mixed.foo then
  mixed.foo()
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("dynamic/open table indexer diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class C
---@field [""] number
---@type C
local c = {[""] = 1}
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("empty string key diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2SuppressionStates(t *testing.T) {
	code := `local x = 1
---@diagnostic disable: all
x = "a"
---@diagnostic enable: assign-type-mismatch
x = "b"
---@diagnostic disable: assign-type-mismatch
x = "c"
---@diagnostic enable: assign-type-mismatch
x = "d"
`
	res := checkCode(t, code)
	var reported []string
	for _, d := range res.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			reported = append(reported, d.Message)
		}
	}
	if len(reported) != 2 {
		t.Fatalf("suppression sequence reported %d, want 2: %+v", len(reported), reported)
	}
	if !strings.Contains(reported[0], `"b"`) || !strings.Contains(reported[1], `"d"`) {
		t.Fatalf("suppression sequence messages = %+v", reported)
	}
	res = checkCode(t, `local x = 1
---@diagnostic disable: assign-type-mismatch
x = "a"
---@diagnostic enable: all
x = "b"
`)
	if got := countDiag(res, "assign-type-mismatch", `"b"`); got != 1 {
		t.Fatalf("enable: all did not re-enable code-specific disable: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local x = 1
---@diagnostic disable: all
---@diagnostic disable: all
x = "a"
---@diagnostic enable: all
x = "b"
`)
	if hasDiag(res, "assign-type-mismatch", "") {
		t.Fatalf("disable all twice + one enable all should remain suppressed: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local x = 1
---@diagnostic disable: assign-type-mismatch, operator-type-mismatch
x = "a"
---@diagnostic enable: assign-type-mismatch
x = "b"
local y = "s" + 1
---@diagnostic enable: all
`)
	if !hasDiag(res, "assign-type-mismatch", `"b"`) {
		t.Fatalf("specific enable did not re-enable assign: %+v", res.Diagnostics)
	}
	if hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("multi-code disable did not keep operator suppressed: %+v", res.Diagnostics)
	}
}

func TestRound2CloneSpansTypeKeyAndGenericOverload(t *testing.T) {
	meta := `---@meta
---@param x number
---@return string
function f(x) end
`
	env, _ := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///m.lua", Source: []byte(meta)}})
	clone := env.Clone()
	orig := env.Globals["f"].Signature
	cloned := clone.Globals["f"].Signature
	if len(cloned.ParamSpans) != len(orig.ParamSpans) || len(cloned.ReturnSpans) != len(orig.ReturnSpans) {
		t.Fatalf("clone signature spans doubled: orig=%d/%d clone=%d/%d", len(orig.ParamSpans), len(orig.ReturnSpans), len(cloned.ParamSpans), len(cloned.ReturnSpans))
	}
	// Meta function declarations differing only in overloads conflict.
	m1 := MetaSource{URI: "file:///a.lua", Source: []byte(`---@meta
---@param x number
---@return number
---@overload fun(x: string): number
function g(x) end
`)}
	m2 := MetaSource{URI: "file:///b.lua", Source: []byte(`---@meta
---@param x number
---@return number
---@overload fun(x: boolean): number
function g(x) end
`)}
	_, md := BuildEnvironment(catalog.Default(), []MetaSource{m1, m2})
	if !hasMetaDiag(md, "type-declaration-conflict", m2.URI) {
		t.Fatalf("overload-only meta conflict missing: %+v", md)
	}
	res := checkCode(t, `---@generic T
---@overload fun(x: T): T
---@param x number
---@return number
local function id(x) return x end
local s = id("hi")
local bad = s + 1
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("generic overload did not bind T: %+v", res.Diagnostics)
	}
	// Invalid generic parameter names.
	res = checkCode(t, `---@generic T U
---@return number
local function h() return 1 end
`)
	if !hasDiag(res, "malformed-annotation", "@generic") {
		t.Fatalf("invalid generic parameter name accepted: %+v", res.Diagnostics)
	}
}

func TestRound2AnnotationStringDelimitersAndLongStrings(t *testing.T) {
	res := checkCode(t, `---@class C
---@field ["a]b"] number
---@type C
local c = {["a]b"] = 1}
---@generic T: "a,b"
---@param x T
---@return T
local function id(x) return x end
---@type "abc"
local long = [[
abc]]
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("string literal delimiter/long string diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2ContextualTypingForCallsAndAssignments(t *testing.T) {
	res := checkCode(t, `---@param opts {mode: "on"|"off"}
local function setMode(opts) end
setMode({mode = "on"})
---@param arr (1|2)[]
local function takes(arr) end
takes({1, 2})
---@class Cfg
---@field opts {mode: "on"|"off"}
---@type Cfg
local c = {opts = {mode = "on"}}
c.opts = {mode = "off"}
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("contextual call/field typing diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2VariadicReturnsAndAnnotations(t *testing.T) {
	res := checkCode(t, `---@return ... number
local function empty() return end
---@return ... number
local function bad() return 1, "bad" end
`)
	if hasDiag(res, "return-type-mismatch", "empty") || !hasDiag(res, "return-type-mismatch", "Return value 2") {
		t.Fatalf("variadic return diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@param ... number
local function f(a) end
---@vararg number
local function g(a) end
`)
	if countDiag(res, "malformed-annotation", "vararg") != 2 {
		t.Fatalf("vararg on non-vararg function diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2UnresolvedSpansAndTrailingCast(t *testing.T) {
	src := []byte("---@meta\n---@class C\n---@field x Missing\n")
	_, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///bad.lua", Source: src}})
	if len(diags) != 1 {
		t.Fatalf("unresolved field diagnostics = %+v", diags)
	}
	res := checkCode(t, `local function f()
  ---@type number|string
  local x = 1
  ---@cast x string
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("trailing cast diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@diagnostic disable-next-line: malformed-annotation
---@overload fun(x: Missing): number
---@return number
local function f(x) end
`)
	if hasDiag(res, "malformed-annotation", "Missing") {
		t.Fatalf("disable-next-line did not suppress @overload unresolved span: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@generic T: Missing
---@return T
local function f() end
`)
	found := false
	for _, d := range res.Diagnostics {
		if d.Code == "malformed-annotation" && strings.Contains(d.Message, "Missing") {
			found = true
			span := parser.Parse([]byte("---@generic T: Missing\n---@return T\nlocal function f() end\n"))
			_ = span
			// Span should be on the @generic line (first line), not doc start.
			if d.Span.Start > 10 {
				t.Errorf("@generic unresolved span = %+v, want first tag line", d.Span)
			}
		}
	}
	if !found {
		t.Fatalf("unresolved generic constraint diagnostic missing: %+v", res.Diagnostics)
	}
	// Multi-type doc block declaration spans.
	metaSrc := []byte("---@meta\n---@class A\n---@class B\n---@alias Al1 number\n---@alias Al2 string\nlocal marker = 1\n")
	env, md := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/m.lua"), Source: metaSrc}})
	if len(md) != 0 {
		t.Fatalf("meta diagnostics = %+v", md)
	}
	if b := env.Classes["B"]; b == nil || b.Origin.Start <= env.Classes["A"].Origin.Start || !strings.Contains(string(metaSrc[b.Origin.Start:b.Origin.End]), "@class B") {
		t.Fatalf("second class span wrong: B=%+v A=%+v", b, env.Classes["A"])
	}
	if a := env.Aliases["Al2"]; a == nil || a.Origin.Start <= env.Aliases["Al1"].Origin.Start || !strings.Contains(string(metaSrc[a.Origin.Start:a.Origin.End]), "@alias Al2") {
		t.Fatalf("second alias span wrong: %+v", a)
	}
}

func TestRound2GenericsContainersFallbackAndFunctionAssignability(t *testing.T) {
	res := checkCode(t, `---@generic T
---@param xs T[]
---@return T
local function first(xs) return xs[1] end
local n = first({1, 2})
---@generic T
---@param x T
---@return T[]
local function wrap(x) return {x} end
local w = wrap(1)
local badw = w[1] + "x"
---@generic T: number
---@param x? T
---@return T
local function mk(x) return x or 1 end
local mknum = mk()
local badm = mknum + "x"
---@type fun(x: number): string
local one
---@type fun(...: number): string
local dstVar = one
---@type fun(x: number, y: number): string
local two
---@type fun(x: number): string
local dstOne = two
---@type fun(): number
local retOne
---@type fun(): number, string
local dstRet = retOne
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("nested generic substitution errors missing: %+v", res.Diagnostics)
	}
	for _, name := range []string{"dstVar", "dstOne", "dstRet"} {
		if !hasDiag(res, "assign-type-mismatch", "variable '"+name+"'") {
			t.Errorf("function variance/arity assignment %s not diagnosed: %+v", name, res.Diagnostics)
		}
	}
}

func TestRound2IndexersAndArraysAssignability(t *testing.T) {
	res := checkCode(t, `---@type {[string]: number}
local ok = {a = 1}
---@type {[string]: number}
local bad = {a = 1, b = "x"}
---@type number[]
local arr = {1, 2}
---@type {a: number}
local shape
---@type {[string]: number}
local idx = shape
---@type {[number]: number}
local keyBad = idx
`)
	if countDiag(res, "assign-type-mismatch", "variable 'ok'") != 0 || countDiag(res, "assign-type-mismatch", "variable 'arr'") != 0 || countDiag(res, "assign-type-mismatch", "variable 'idx'") != 0 {
		t.Fatalf("valid indexer/array assignments rejected: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "field 'b'") || !hasDiag(res, "assign-type-mismatch", "variable 'keyBad'") {
		t.Fatalf("indexer assignment mismatches missing: %+v", res.Diagnostics)
	}
	// Table literal expected field annotation unresolved error and array mismatch.
	res = checkCode(t, `---@type number[]
local badArr = {1, "bad"}
---@type {m: "a"|"b"}
local lit = {m = "a"}
local badField = {
  ---@type Missing
  x = 1,
}
`)
	if !hasDiag(res, "assign-type-mismatch", "array element") || !hasDiag(res, "malformed-annotation", "Missing") {
		t.Fatalf("table literal expected/annotation diagnostics = %+v", res.Diagnostics)
	}
	if got := countDiag(res, "assign-type-mismatch", ""); got != 1 {
		t.Fatalf("table literal contextual mismatch cascaded: %+v", res.Diagnostics)
	}
}

func TestRound2MultiReturnAndVarargs(t *testing.T) {
	res := checkCode(t, `---@return ... number
local function nums() return 1, 2 end
local a, b = nums()
---@param x number
---@param y number
local function two(x, y) end
two(nums())
two((nums()))
---@return number
local function partial() return 1, "s" end
local px, py = partial()
local bad = py + 1
---@param ... number
local function vararg(...)
  local first = ...
  local badv = ... + "x"
end
`)
	if !hasDiag(res, "missing-parameter", "'y'") {
		t.Fatalf("parenthesized truncation missing parameter: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("partial return inferred extra type not checked: %+v", res.Diagnostics)
	}
	// Memory operators and indexing primitives.
	res = checkCode(t, `local a = @0x10 + %0x20 + $0x30
local bad = @"x"
local s = "abc"
local byte = s[1]
local bad2 = byte + 1
local dyn = 1
local bad3 = dyn[s]
`)
	if !hasDiag(res, "operator-type-mismatch", "'@'") || !hasDiag(res, "operator-type-mismatch", "string and 1") || !hasDiag(res, "not-indexable", "") {
		t.Fatalf("memory/string/dynamic indexing diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2OverloadsBestCandidate(t *testing.T) {
	res := checkCode(t, `---@param x number
---@param y number
---@return string
---@overload fun(x: string): number
local function g(x, y) return "s" end
local a = g(1, 2)
local b = g("x")
local c = g(true)
local d = g()
local e = g(1, 2, 3)
`)
	if !hasDiag(res, "param-type-mismatch", "expected") {
		t.Errorf("overload param mismatch missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "missing-parameter", "Missing required") {
		t.Errorf("overload missing-parameter missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "redundant-parameter", "Too many") {
		t.Errorf("overload redundant-parameter missing: %+v", res.Diagnostics)
	}
}

func TestRound2ParameterAssignmentsAndNestedDocLeak(t *testing.T) {
	res := checkCode(t, `---@param x number|string
local function f(x)
  x = 1
  x = "ok"
end
local function g(x)
  x = 1
  x = "ok"
end
---@return fun(): number
local outer = function()
  return function()
    return 1
  end
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("parameter assignment/nested doc diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2MetaParentMethodAliasEnumConflicts(t *testing.T) {
	m1 := MetaSource{URI: "file:///a.lua", Source: []byte(`---@meta
---@class BaseA
---@field a number
---@class BaseB
---@field b string
---@class C : BaseA
---@field x number
---@alias Al number
---@enum En number
---@field one 1
function C:m(x) end
`)}
	m2 := MetaSource{URI: "file:///b.lua", Source: []byte(`---@meta
---@class C : BaseB
---@alias Al string
---@enum En string
---@field one "s"
function C:m(x, y) end
`)}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{m1, m2})
	var parentConflict, aliasConflict, enumConflict, methodConflict bool
	for _, d := range diags {
		if d.Code != "type-declaration-conflict" || d.URI != m2.URI {
			continue
		}
		switch {
		case strings.Contains(d.Message, "Conflicting parent"):
			parentConflict = true
		case strings.Contains(d.Message, "alias 'Al'"):
			aliasConflict = true
		case strings.Contains(d.Message, "enum 'En'"):
			enumConflict = true
		case strings.Contains(d.Message, "member 'm'"):
			methodConflict = true
		}
	}
	if !parentConflict || !aliasConflict || !enumConflict || !methodConflict {
		t.Fatalf("meta conflict coverage parent=%v alias=%v enum=%v method=%v: %+v", parentConflict, aliasConflict, enumConflict, methodConflict, diags)
	}
	if env.Classes["C"] == nil || env.Classes["C"].Parent != env.Classes["BaseB"] {
		t.Fatalf("later conflicting parent did not win: %+v", env.Classes["C"])
	}
}

func TestRound2MetaMethodConflictIdenticalKeepsEarliest(t *testing.T) {
	m1 := MetaSource{URI: "file:///a.lua", Source: []byte(`---@meta
---@class C
function C:m(x) end
`)}
	m2 := MetaSource{URI: "file:///b.lua", Source: []byte(`---@meta
---@class C
function C:m(x) end
`)}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{m1, m2})
	if len(diags) != 0 {
		t.Fatalf("identical meta methods produced diagnostics: %+v", diags)
	}
	f := env.Classes["C"].Fields["m"]
	if f == nil || f.OriginURI != m1.URI {
		t.Fatalf("identical meta method origin = %+v", f)
	}
}

func TestRound2GenericTableFunctionUnionUnification(t *testing.T) {
	code := `---@generic T
---@param t table<string, T>
---@return T
local function fromTable(t) return t["k"] or t.k end
local s = fromTable({k = "hi"})

---@generic T
---@param f fun(x: T): T
---@param v T
---@return T
local function apply(f, v) return f(v) end
local n = apply(function(x) return x end, 1)

---@generic T
---@param x T|nil
---@return T
local function unwrap(x) if x then return x end return nil end
local u = unwrap(1)

---@generic T
---@param x T
---@return {v: T}
local function boxed(x) return {v = x} end
local b = boxed("s")
local bad = b.v + 1

---@generic T
---@param x T
---@return fun(v: T): T
local function callable(x) return function(v) return v end end
local cf = callable(1)
local cv = cf(1)
local bad2 = cv .. "?" .. true
`
	res := checkCode(t, code)
	// b.v is string, so +1 mismatches; cv is number, concat with boolean mismatches.
	if countDiag(res, "operator-type-mismatch", "") != 2 {
		t.Fatalf("generic container/function unification diagnostics = %+v", res.Diagnostics)
	}
	want := map[string]string{"s": "string", "n": "number", "u": "number"}
	for _, info := range res.TokenInfos {
		if typ, ok := want[info.Name]; ok && info.Kind == "local" && info.Type != nil && info.Type.String() != typ {
			t.Errorf("generic result %s = %s, want %s", info.Name, info.Type, typ)
		}
	}
}

func TestRound2AnnotationValidationAndInlineConflicts(t *testing.T) {
	res := checkCode(t, `---@param y number
local function f(x) end
---@param x number
---@param x string
local function g(x) end
g("bad")
---@param ... number
---@vararg number
local function h(...) end
---@type number
---@type string
local dup = 1
`)
	if !hasDiag(res, "malformed-annotation", "unknown parameter 'y'") ||
		!hasDiag(res, "malformed-annotation", "duplicate parameter 'x'") ||
		!hasDiag(res, "malformed-annotation", "vararg already annotated") ||
		!hasDiag(res, "malformed-annotation", "duplicate @type") {
		t.Fatalf("annotation validation diagnostics = %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "expected number") {
		t.Fatalf("duplicate @param did not retain first annotation: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class A : BaseA
---@alias X number
---@enum E number
local marker = 1
---@class A : BaseB
---@alias X string
---@enum E string
local marker2 = 2
`)
	for _, want := range []string{"Conflicting parent", "alias 'X'", "enum 'E'"} {
		if !hasDiag(res, "type-declaration-conflict", want) {
			t.Errorf("inline conflict %q missing: %+v", want, res.Diagnostics)
		}
	}
}

func TestRound2ReversedTypeComparisonsNarrowAllPrimitives(t *testing.T) {
	code := `---@param x any
local function f(x)
  if type(x) == "nil" then
    local a = x
  elseif "boolean" == type(x) then
    local b = x
  elseif type(x) == "table" then
    local c = x.foo
  elseif "function" == type(x) then
    local d = x()
  elseif type(x) == "thread" then
    local e = x
  elseif type(x) == "number" then
    local g = x + 1
  end
  if type(x) ~= "number" then
    local h = x
  end
end
`
	res := checkCode(t, code)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("reversed type narrowing diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound2OverloadedFunctionCoversTargetSignature(t *testing.T) {
	res := checkCode(t, `---@param x number
---@return number
---@overload fun(x: string): number
local function g(x) return 1 end
---@type fun(x: number): number
local h = g
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("overloaded source function assignment diagnostics = %+v", res.Diagnostics)
	}
}
