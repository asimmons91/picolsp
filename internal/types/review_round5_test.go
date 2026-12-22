package types

import (
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestReviewRound5OverloadOrderingAndVariadicForwarding(t *testing.T) {
	res := checkCode(t, `---@param a number
---@param b number
---@return number
---@overload fun(a: string): string
function ov(a, b) end
local x = ov(1)
local y = x + 1
`)
	if !hasDiag(res, "missing-parameter", "'b'") {
		t.Fatalf("overload ordering did not pick fewer-mismatch primary: %+v", res.Diagnostics)
	}
	if hasDiag(res, "param-type-mismatch", "Argument 1") {
		t.Fatalf("overload ordering picked wrong candidate: %+v", res.Diagnostics)
	}
	if hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("overload ordering propagated wrong return type: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@return ... number
local function nums() return 1, 2 end
local function wrap() return nums() end
local function take(x, y) end
take(wrap())
local a, b = wrap()
local bad = b + true
`)
	if hasDiag(res, "missing-parameter", "") {
		t.Fatalf("variadic return forwarding lost tail: %+v", res.Diagnostics)
	}
	if countDiag(res, "operator-type-mismatch", "") != 1 {
		t.Fatalf("variadic forwarded return type diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `local function my_select(i, ...)
  return select(i, ...)
end
local a, b = my_select(2, "x", "y")
local bad = b + 1
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("catalog variadic return forwarding diagnostics = %+v", res.Diagnostics)
	}
}

func TestReviewRound5ForwardDeclarationsAndPartialAnnotations(t *testing.T) {
	res := checkCode(t, `---@class N
---@param n N
local function use(n) n.f() end
function N.f() end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("forward dot declaration diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class T
---@param t T
local function use(t) return t:get() + 1 end
function T:get() return 1 end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("forward pending method return diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `local function caller()
  local a, b = f()
  return b + 1
end
---@return number
function f() return 1, 2 end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("partial annotation prepass diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `local function use() return f("bad") end
---@param x number
---@return string
f = function(x) return "s" end
local x = use()
local bad = x + 1
`)
	if !hasDiag(res, "param-type-mismatch", "expected number") {
		t.Fatalf("forward annotated function expression call unchecked: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("forward annotated function expression return wrong: %+v", res.Diagnostics)
	}
}

func TestReviewRound5AnyUnionOperators(t *testing.T) {
	res := checkCode(t, `---@param x string|any
local function f(x)
  return -x, ~x, #x
end
---@param n number|unknown
local function g(n) return #n end
---@param t table|any
local function h(t) return t .. "a" end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("any-union operator permissiveness diagnostics = %+v", res.Diagnostics)
	}
}

func TestReviewRound5ClassMembershipRawsetAndEnumOrigins(t *testing.T) {
	res := checkCode(t, `---@class Base
---@field x number
---@class Child : Base
---@field x string
local marker = 1
`)
	child := res.Env.Classes["Child"]
	if child == nil {
		t.Fatal("Child class missing")
	}
	members, known := EnumerateMembers(NamedClass(child), res.Env)
	if !known {
		t.Fatal("Child members unknown")
	}
	found := false
	for _, m := range members {
		if m.Name == "x" {
			found = true
			if m.Type == nil || m.Type.Kind != KindString {
				t.Fatalf("child overriding field enumeration type = %+v", m.Type)
			}
		}
	}
	if !found {
		t.Fatalf("Child member x missing: %+v", members)
	}
	res = checkCode(t, `---@type {a: number}
local t = {a = 1}
local r = rawset(t, "b", 2)
local v = r.b
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("rawset dynamic return diagnostics = %+v", res.Diagnostics)
	}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    source.FileURI("/state.meta.lua"),
		Source: []byte("---@meta\n---@enum State\nState = {idle = 0}\n"),
	}})
	if len(diags) != 0 {
		t.Fatalf("meta enum diagnostics = %+v", diags)
	}
	res = checkCodeWithEnv(t, `---@enum State
State = {idle = 5}
local x = State.idle
`, env)
	for _, d := range res.Diagnostics {
		if d.Code != "type-declaration-conflict" {
			t.Fatalf("inline enum override diagnostics = %+v", res.Diagnostics)
		}
	}
	ed := res.Env.Enums["State"]
	if ed == nil || ed.ValueOriginURIs["idle"] != "" {
		t.Fatalf("inline enum origin URI retained stale meta URI: %+v", ed)
	}
}

func TestReviewRound5GenericUnionAndLoopsAndAliases(t *testing.T) {
	res := checkCode(t, `---@generic T: number
---@param x T|any
---@return T
local function f(x) return 1 end
f("hi")
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("generic union any arm diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@generic T, U
---@param v {kind: "a", data: T} | {kind: "b", data: U}
---@return T
local function pick(v) return nil end
local r = pick({kind = "b", data = "hello"})
local bad = r + 1
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("generic discriminated union diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `local function f(x)
  for i = 1, 2 do
    ---@cast x string
    local a = x .. "!"
  end
  local y = x + 1
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("for-loop cast leaked outside loop: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@alias V string|number
---@param x V
local function f(x)
  if type(x) ~= "string" then
    local ok = x + 1
  end
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("alias excludeType narrowing diagnostics = %+v", res.Diagnostics)
	}
}

func TestReviewRound5MetaGlobalOrderingAndAliasMetamethods(t *testing.T) {
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{
		{URI: source.FileURI("/a.meta.lua"), Source: []byte("---@meta\n---@param x number\nfunction API.doThing(x) end\n")},
		{URI: source.FileURI("/b.meta.lua"), Source: []byte("---@meta\nAPI = {}\n")},
	})
	if len(diags) != 0 {
		t.Fatalf("meta namespace order diagnostics = %+v", diags)
	}
	if gd := env.Globals["API"]; gd == nil || gd.Type == nil || directFieldOf(gd.Type, "doThing") == nil {
		t.Fatalf("meta namespace method dropped by file order: %+v", gd)
	}
	res := checkCodeWithEnv(t, "API.doThing(\"bad\")\n", env)
	if !hasDiag(res, "param-type-mismatch", "expected number") {
		t.Fatalf("meta namespace method signature lost after predeclaration: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@alias IndexFn fun(self: table, k: string): number
---@alias CallFn fun(self: table, x: number): number
---@class MT
---@field __index IndexFn
---@field __call CallFn
---@type MT
local mt = {
  __index = function(self, k) return 1 end,
  __call = function(self, x) return x end,
}
local t = setmetatable({}, mt)
local a = t.foo
local r = t(1)
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("alias metamethod diagnostics = %+v", res.Diagnostics)
	}
}

func TestReviewRound5LongStringLiteralTypesAndIndexerClassSources(t *testing.T) {
	res := checkCode(t, `---@type [[x]]
local s = "x"
---@type [=[y]=]
local t = "y"
---@type [[z]]
local bad = 1
`)
	if len(res.Diagnostics) != 1 || !hasDiag(res, "assign-type-mismatch", "variable 'bad'") {
		t.Fatalf("long string literal type diagnostics = %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class C
---@field x number
---@type C
local c = {x = 1}
---@type {["x"]: number}
local ok = c
---@class O
---@field x? number
---@type O
local o = {x = 1}
---@type {["x"]: number}
local bad = o
`)
	if countDiag(res, "assign-type-mismatch", "") != 1 || !hasDiag(res, "assign-type-mismatch", "variable 'bad'") {
		t.Fatalf("class source indexer diagnostics = %+v", res.Diagnostics)
	}
}

func TestReviewRound5UnionKnownAnyAndOperators(t *testing.T) {
	res := checkCode(t, `---@class A
---@field x number
---@param u A|table
local function f(u)
  local v = u.missing
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("union with open arm missing-field false positive: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local mt = { __unm = function(a) return "s" end }
local t = setmetatable({}, mt)
local bad = -t + 1
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("unary __unm return type not checked: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local mt = { __le = function(a, b) return true end }
local a = setmetatable({}, mt)
local b = setmetatable({}, mt)
local ok = a <= b
local badA = setmetatable({}, {})
local badB = setmetatable({}, {})
local bad = badA < badB
---@param unknownMt any
local function f(unknownMt)
  local c = setmetatable({}, unknownMt)
  local d = setmetatable({}, {})
  local ok2 = c < d
end
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 1 {
		t.Fatalf("comparison metamethod diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewRound5RepeatedClassNewGenericParam(t *testing.T) {
	res := checkCode(t, `---@class Box<T>
---@field value T
local box1 = {}
---@class Box<T, U>
---@field extra U
local box2 = {}
---@type Box<string, number>
local b = {value = "x", extra = 1}
local bad = b.extra + "s"
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("appended generic parameter not merged/substituted: %+v", res.Diagnostics)
	}
}

func TestReviewRound5BranchIsolationReturnAndStmtSignatures(t *testing.T) {
	res := checkCode(t, `local obj = {}
local function build(c)
  if c then
    return obj
  end
  return obj
end
obj.x = 1
local v = build(true)
local bad = v.x + true
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("branch return type detached from outer table shape: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local obj = {}
local c = true
if c then
  function makeObj() return obj end
end
obj.x = 1
local v = makeObj()
local bad = v.x + true
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("branch function signature detached from outer table shape: %+v", res.Diagnostics)
	}
}

func TestReviewRound5MetaFunctionAndConflictStructuralKeys(t *testing.T) {
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{
		{URI: source.FileURI("/a.meta.lua"), Source: []byte("---@meta\nfunction f(a) end\n---@alias Pair {a: number, b: string}\n")},
		{URI: source.FileURI("/b.meta.lua"), Source: []byte("---@meta\nfunction f(b) end\n---@alias Pair {b: string, a: number}\n")},
	})
	if len(diags) != 0 {
		t.Fatalf("structurally equivalent meta declarations conflicted: %+v", diags)
	}
	res := checkCodeWithEnv(t, "local x = f()\nlocal n = x + 1\n", env)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("unannotated meta function return treated as nil: %+v", res.Diagnostics)
	}
	env2, diags2 := BuildEnvironment(catalog.Default(), []MetaSource{{
		URI:    source.FileURI("/g.meta.lua"),
		Source: []byte("---@meta\n---@alias T {x: number}\n---@type T\nG = {x = 1}\n"),
	}})
	if len(diags2) != 0 {
		t.Fatalf("meta global alias diagnostics = %+v", diags2)
	}
	res = checkCodeWithEnv(t, "local k = \"y\"\nG[k] = 2\nlocal bad = G.nope\n", env2)
	if !hasDiag(res, "unknown-field", "nope") {
		t.Fatalf("env global dynamic write mutated shared alias target: %+v", res.Diagnostics)
	}
}
