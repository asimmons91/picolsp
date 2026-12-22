package types

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound4RecursiveGenericClassAndAliasTerminate(t *testing.T) {
	res := checkCode(t, `---@class Node<T>
---@field value T
---@field next? Node<T>
---@type Node<number>
local a
---@type Node<number>
local b
a = b
---@generic T
---@alias List {head: T, tail: List<T>?}
---@type List<number>
local x
---@type List<number>
local y
x = y
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("recursive generic assignment diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound4ExplicitEnumUnderlying(t *testing.T) {
	res := checkCode(t, `---@enum Color number
local Color = {red = 1, blue = 2}
---@type Color
local ok = 3
---@type Color
local bad = "s"
`)
	if countDiag(res, "assign-type-mismatch", "variable 'ok'") != 0 {
		t.Fatalf("explicit enum underlying rejected number: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "variable 'bad'") {
		t.Fatalf("explicit enum underlying accepted string: %+v", res.Diagnostics)
	}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    source.FileURI("/state.meta.lua"),
		Source: []byte("---@meta\r\n---@enum State number\r\nState = {idle = 0, run = 1}\r\n"),
	}})
	if len(diags) != 0 {
		t.Fatalf("meta enum diagnostics = %+v", diags)
	}
	res = checkCodeWithEnv(t, "---@type State\nlocal ok = 4\n---@type State\nlocal bad = \"s\"\n", env)
	if countDiag(res, "assign-type-mismatch", "variable 'ok'") != 0 || !hasDiag(res, "assign-type-mismatch", "variable 'bad'") {
		t.Fatalf("meta explicit enum underlying diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound4ZeroResultCallExpansion(t *testing.T) {
	code := `---@param x number
local function f(x) end
local function noop() end
f(1, noop())
f(noop())
`
	res := checkCode(t, code)
	if got := countDiag(res, "redundant-parameter", ""); got != 0 {
		t.Fatalf("zero-result call expanded to nil argument: %+v", res.Diagnostics)
	}
	if got := countDiag(res, "missing-parameter", "'x'"); got != 1 {
		t.Fatalf("zero-result call missing parameter count = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestRound4OverloadScoring(t *testing.T) {
	code := `---@param a number
---@param b number
---@param c string
---@overload fun(x: number): number
local function ov(a, b, c) return 1 end
ov(1, 2, 3)
print(1, 2, 3, "bad")
`
	res := checkCode(t, code)
	if !hasDiag(res, "param-type-mismatch", "Argument 3 to 'ov': expected string") {
		t.Fatalf("longer overload not selected: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "Argument 4 to 'print'") {
		t.Fatalf("catalog overload argument not diagnosed: %+v", res.Diagnostics)
	}
}

func TestRound4UnionAllMissingAndStaticIndex(t *testing.T) {
	code := `---@param t {x: number}|{y: string}
local function f(t)
  local a = t.missing
  local b = t["missing2"]
end
`
	res := checkCode(t, code)
	if got := countDiag(res, "unknown-field", ""); got != 2 {
		t.Fatalf("union all-missing unknown-field count = %d, want 2: %+v", got, res.Diagnostics)
	}
}

func TestRound4RepeatedGenericClassDeclarationMerge(t *testing.T) {
	res := checkCode(t, `---@class Box<T>
---@field value T
local box1 = {}

---@class Box<T>
---@field extra T
local box2 = {}

---@type Box<string>
local b = {value = "x", extra = "y"}
local s = b.extra
local bad = s + 1
b.extra = 3
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("merged generic field read not substituted: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "field 'extra'") {
		t.Fatalf("merged generic field write not substituted: %+v", res.Diagnostics)
	}
}

func TestRound4ContextualTableMismatchNoCascade(t *testing.T) {
	res := checkCode(t, `---@type number[]
local badArr = {1, "bad"}
---@param t {a: number}
local function g(t) end
g({a = "bad"})
`)
	if got := countDiag(res, "assign-type-mismatch", ""); got != 2 {
		t.Fatalf("contextual table mismatch count = %d, want 2: %+v", got, res.Diagnostics)
	}
	if countDiag(res, "assign-type-mismatch", "variable 'badArr'") != 0 {
		t.Fatalf("array contextual mismatch cascaded: %+v", res.Diagnostics)
	}
	if countDiag(res, "param-type-mismatch", "") != 0 {
		t.Fatalf("call contextual mismatch cascaded: %+v", res.Diagnostics)
	}
}

func TestRound4VarargReturnInference(t *testing.T) {
	res := checkCode(t, `---@param ... number
local function sum(...) return ... end
local a, b = sum(1, 2)
local good = b + 1
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("vararg return forwarding diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound4UnionMetatableOperatorAndDedupe(t *testing.T) {
	res := checkCode(t, `local mt = {__add = function(a, b) return 42 end}
local a = setmetatable({x = 1}, mt)
local b = setmetatable({y = 2}, mt)
local cond = 1
local u = a
if cond then u = a else u = b end
local sum = u + 1
local bad = sum + "s"
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("shared-metatable union operator diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
	res = checkCode(t, `local mt1 = {__add = function(a, b) return 42 end}
local mt2 = {}
local a = setmetatable({}, mt1)
local b = setmetatable({}, mt2)
local cond = 1
local u = a
if cond then u = a else u = b end
local bad = u + 1
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("union arm lacking __add not diagnosed: %+v", res.Diagnostics)
	}
}

func TestRound4GenericLiteralConstraints(t *testing.T) {
	res := checkCode(t, `---@generic T: "a"|"b"
---@param x T
---@return T
local function pick(x) return x end
local p = pick("a")
---@generic T: 5
---@param x T
---@return T
local function five(x) return x end
local r = five(5)
pick("c")
`)
	if got := countDiag(res, "param-type-mismatch", ""); got != 1 {
		t.Fatalf("generic literal constraint mismatch count = %d, want 1: %+v", got, res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "pick") {
		t.Fatalf("invalid literal constraint not diagnosed: %+v", res.Diagnostics)
	}
}

func TestRound4NarrowingAliases(t *testing.T) {
	res := checkCode(t, `---@alias Maybe string?
---@param x Maybe
local function f(x)
  if x then
    local y = x .. "!"
  end
  if x ~= nil then
    local z = #x
  end
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("alias narrowing false positives = %+v", res.Diagnostics)
	}
}

func TestRound4VarargSourceFunctionAssignability(t *testing.T) {
	res := checkCode(t, `---@type fun(a: number, b: string)
local f
---@param ... number
local function g(...) end
f = g
`)
	if !hasDiag(res, "assign-type-mismatch", "variable 'f'") {
		t.Fatalf("vararg source accepting wrong destination param type not rejected: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@type fun(a: number, b: number)
local f
---@param ... number
local function g(...) end
f = g
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("compatible vararg function assignment rejected: %+v", res.Diagnostics)
	}
}

func TestRound4FieldBeforeClassAndConflictSpans(t *testing.T) {
	res := checkCode(t, `---@field x number
---@class C
---@type C
local c = {x = 1}
local v = c.x
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("@field before @class diagnostics = %+v", res.Diagnostics)
	}
	src := []byte("---@meta\n---@alias A number\n---@alias A string\nlocal marker = 1\n")
	_, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/alias.meta.lua"), Source: src}})
	if len(diags) != 1 || diags[0].Code != "type-declaration-conflict" {
		t.Fatalf("duplicate alias diagnostics = %+v", diags)
	}
	if got := string(src[diags[0].Span.Start:diags[0].Span.End]); !strings.Contains(got, "string") {
		t.Fatalf("conflict span = %q, want later declaration", got)
	}
	if len(diags[0].Related) != 1 {
		t.Fatalf("conflict related = %+v", diags[0].Related)
	}
	if got := string(src[diags[0].Related[0].Span.Start:diags[0].Related[0].Span.End]); !strings.Contains(got, "number") {
		t.Fatalf("conflict related span = %q, want earlier declaration", got)
	}
}

func TestRound4TrailingCastLongStringKeyAndTypeFieldCascade(t *testing.T) {
	res := checkCode(t, `local function f()
  local x = 1
  ---@cast x string
end
`)
	for _, d := range res.Diagnostics {
		if d.Code == "malformed-annotation" {
			t.Fatalf("trailing @cast reported malformed annotation: %+v", res.Diagnostics)
		}
	}
	code := `---@class C
---@field x number
---@type C
local c = {x = 1}
c[ [[x]] ] = "bad"
`
	res = checkCode(t, code)
	var assign *Diagnostic
	for i := range res.Diagnostics {
		if res.Diagnostics[i].Code == "assign-type-mismatch" {
			assign = &res.Diagnostics[i]
		}
	}
	if assign == nil {
		t.Fatalf("long-string key assignment not diagnosed: %+v", res.Diagnostics)
	}
	if got := code[assign.Span.Start:assign.Span.End]; got != "x" {
		t.Fatalf("long-string key diagnostic span = %q, want x", got)
	}
	res = checkCode(t, `---@class C
---@field x number
---@type C
local c = {x = 1}
---@type string
c.x = 1
`)
	if got := countDiag(res, "assign-type-mismatch", ""); got != 1 {
		t.Fatalf("@type field mismatch count = %d, want 1: %+v", got, res.Diagnostics)
	}
	if hasDiag(res, "assign-type-mismatch", "field 'x'") {
		t.Fatalf("@type field mismatch cascaded: %+v", res.Diagnostics)
	}
}

func TestRound4CRLFMetaLongString(t *testing.T) {
	meta := "---@meta\r\n---@enum E\r\nE = {a = [[x\r\ny]]}\r\n"
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/e.meta.lua"), Source: []byte(meta)}})
	if len(diags) != 0 {
		t.Fatalf("CRLF meta diagnostics = %+v", diags)
	}
	res := checkCodeWithEnv(t, "---@type \"x\\ny\"\nlocal s = E.a\n", env)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("CRLF long-string normalization diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound4DynamicAliasDoesNotMutateSharedTarget(t *testing.T) {
	res := checkCode(t, `---@alias T {x: number}
---@type T
local a = {x = 1}
local k = "y"
a[k] = 2
---@type T
local b = {x = 1}
local bad = b.x + true
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("dynamic alias escape leaked into alias target: %+v", res.Diagnostics)
	}
}

func TestRound4IndexerOptionalFieldAndNumericIndexer(t *testing.T) {
	res := checkCode(t, `---@type {a?: number}
local src
---@type {[string]: number}
local dst = src
`)
	if !hasDiag(res, "assign-type-mismatch", "variable 'dst'") {
		t.Fatalf("optional field satisfying non-nil indexer not rejected: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class Arr
---@field [number] string
---@field name string
---@type Arr
local a = {name = "x"}
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("numeric-indexer class record construction rejected: %+v", res.Diagnostics)
	}
}

func TestRound4NotIndexableChainAndComparisonMetamethod(t *testing.T) {
	res := checkCode(t, `local x = 1
x.y.z = 2
`)
	if !hasDiag(res, "not-indexable", "number") {
		t.Fatalf("assignment chain non-indexable missing: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local mt = {__lt = function(a, b) return true end}
local a = setmetatable({}, {})
local b = setmetatable({}, mt)
local ok = a < b
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("right-hand comparison metamethod rejected: %+v", res.Diagnostics)
	}
}

func TestRound4GenericConstraintColonArgumentPosition(t *testing.T) {
	res := checkCode(t, `---@class Box
function Box:put(x) end
---@generic T: number
---@param x T
function Box:gen(x) end
---@type Box
local b = {}
b:gen("bad")
`)
	if !hasDiag(res, "param-type-mismatch", "Argument 1 to 'gen'") {
		t.Fatalf("colon generic violation argument position wrong: %+v", res.Diagnostics)
	}
	if hasDiag(res, "param-type-mismatch", "Argument 2 to 'gen'") {
		t.Fatalf("colon generic violation reported Argument 2: %+v", res.Diagnostics)
	}
}

func TestRound4NestedGenericSubstitution(t *testing.T) {
	res := checkCode(t, `---@class Box<T>
---@field pair {value: T}
---@field cb fun(x: T): T
---@type Box<string>
local b = {pair = {value = "x"}, cb = function(x) return x end}
local bad = b.pair.value + 1
local badCall = b.cb(1)
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("nested table generic substitution failed: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "expected string, got") {
		t.Fatalf("function generic substitution failed: %+v", res.Diagnostics)
	}
}

func TestRound4SetmetatableVariablePropagation(t *testing.T) {
	res := checkCode(t, `local mt = {__add = function(a, b) return 42 end, __index = {foo = "hi"}}
local t = {}
setmetatable(t, mt)
local sum = t + 1
local foo = t.foo
local bad = foo + 1
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("setmetatable variable propagation diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
	if hasDiag(res, "operator-type-mismatch", "t + 1") {
		t.Fatalf("setmetatable variable __add not propagated: %+v", res.Diagnostics)
	}
}

func TestRound4PredeclareNestedForwardMethod(t *testing.T) {
	res := checkCode(t, `---@param n N
local function use(n) n.sub:draw() end
---@class N
function N.sub:draw() end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("nested forward method diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound4BranchMetaCastRestore(t *testing.T) {
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    source.FileURI("/g.meta.lua"),
		Source: []byte("---@meta\n---@type number|{x: number}\ng = 1\n"),
	}})
	if len(diags) != 0 {
		t.Fatalf("meta global diagnostics = %+v", diags)
	}
	res := checkCodeWithEnv(t, `local flag = true
if flag then
  ---@cast g number
  local ok = g + 1
end
local n = g + 1
`, env)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("branch @cast leaked outside branch: %+v", res.Diagnostics)
	}
}

func TestRound4MetaTableChainAndCallableMetatable(t *testing.T) {
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    source.FileURI("/m.meta.lua"),
		Source: []byte("---@meta\nM = {}\nfunction M.sub:g(x) end\n"),
	}})
	if len(diags) != 0 {
		t.Fatalf("meta table chain diagnostics = %+v", diags)
	}
	res := checkCodeWithEnv(t, "M.sub:g(1)\n", env)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("meta table chain call diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `local mt = {}
local t = setmetatable({}, mt)
t()
local mt2 = {__call = function(self, x) return x + 1 end}
local t2 = setmetatable({}, mt2)
local v = t2(2)
local bad = v + "s"
`)
	if !hasDiag(res, "not-callable", "table") {
		t.Fatalf("known metatable without __call not rejected: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("__call return type not used: %+v", res.Diagnostics)
	}
}

func TestRound4GenericFunctionConstraintFunctionConstraint(t *testing.T) {
	res := checkCode(t, `---@generic T: fun(): number, string
---@param x T
---@return T
local function id(x) return x end
---@return number
local function one() return 1 end
local x = id(one)
`)
	if !hasDiag(res, "param-type-mismatch", "id") {
		t.Fatalf("function-type constraint multi-return not enforced: %+v", res.Diagnostics)
	}
}

func TestRound4BranchStateDoesNotLeakSharedTypes(t *testing.T) {
	res := checkCode(t, `---@class P
---@field x number
---@type P
local p = {x = 1}
local k = "y"
local function f(cond)
  if cond then
    p[k] = 2
  else
    local bad = p.nope
  end
  local after = p.nope
end
`)
	if got := countDiag(res, "unknown-field", "nope"); got < 2 {
		t.Fatalf("branch dynamic mutation leaked into other/after branch: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local function f(cond)
  local t = {}
  if cond then
    t.y = "s"
  else
    local n = t.y + 1
  end
  local m = t.y + 1
end
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 0 {
		t.Fatalf("branch open-table field leaked into other/after branch: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class P
---@field x number
---@type P
local p = {x = 1}
local k = "y"
local function f(c)
  if c then
    local bad = p.nope
  elseif rawset(p, k, 2) then
    local x = 1
  end
  local after = p.nope
end
`)
	if got := countDiag(res, "unknown-field", "nope"); got != 2 {
		t.Fatalf("elseif condition side effect leaked into then/after: %+v", res.Diagnostics)
	}
}
