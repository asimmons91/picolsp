package types

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestRound3AliasCycleTerminates(t *testing.T) {
	res := checkCode(t, `---@generic T
---@alias Rec Rec<T>
---@type Rec<number>
local x = 1
`)
	_ = res
}

func TestRound3TrailingDocDoesNotAttach(t *testing.T) {
	res := checkCode(t, "local x = 1 ---@type string\nlocal y = 2\nlocal bad = y + 1\n")
	if len(res.Diagnostics) != 0 {
		t.Fatalf("trailing doc attached to next declaration: %+v", res.Diagnostics)
	}
}

func TestRound3EnumStringKeysAndNegativeConstants(t *testing.T) {
	res := checkCode(t, `---@enum StrE
StrE = {["a"] = "b"}
local x = StrE.a
local bad = x + 1
---@enum Neg
Neg = {a = -1, b = 2}
local n = Neg.a
local ok = n + 1
`)
	if hasDiag(res, "unknown-field", "") {
		t.Fatalf("enum constant extraction lost fields: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("string enum member type not literal string: %+v", res.Diagnostics)
	}
	if countDiag(res, "operator-type-mismatch", "") != 1 {
		t.Fatalf("negative enum member not numeric: %+v", res.Diagnostics)
	}
}

func TestRound3BranchIsolationAndMerge(t *testing.T) {
	res := checkCode(t, `local function f(cond)
  local x
  if cond then
    x = 1
  else
    x = "s"
  end
  x = 1
  x = "s"
end
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("branch state leaked between branches: %+v", res.Diagnostics)
	}
}

func TestRound3GenericClassIndexerAndMethodShadowing(t *testing.T) {
	res := checkCode(t, `---@class Box<T>
---@field [number] T
---@type Box<string>
local b = {}
local v = b[1]
local bad = v + 1
b[2] = 1
`)
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("generic class indexer read not substituted: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "index of type string") {
		t.Fatalf("generic class indexer write not substituted: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class Box<T>
---@field value T
local Box = {}
---@generic T
---@param x T
---@return T
function Box:map(x) return x end
---@type Box<number>
local inst = {value = 1}
local s = inst:map("x")
local bad = s + 1
`)
	if hasDiag(res, "param-type-mismatch", "") {
		t.Fatalf("method generic T captured by class T: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("method generic return not inferred as string: %+v", res.Diagnostics)
	}
}

func TestRound3CompoundAssignDuplicatesAndUnionIndexOptional(t *testing.T) {
	res := checkCode(t, `---@class P
---@field x number
---@type P
local p = {x = 1}
p.missing += 1
`)
	if got := countDiag(res, "unknown-field", "missing"); got != 1 {
		t.Fatalf("compound assign unknown-field count = %d, want 1: %+v", got, res.Diagnostics)
	}
	res = checkCode(t, `---@param t {x: number}|{y: string}
local function f(t)
  local n = t["x"]
  ---@type number
  local a = n
end
`)
	if !hasDiag(res, "assign-type-mismatch", "") {
		t.Fatalf("union static index missing-arm nilability not reported: %+v", res.Diagnostics)
	}
}

func TestRound3LiteralFieldAccessAndFieldTypeAnnotation(t *testing.T) {
	res := checkCode(t, `local a = (5).foo
local b = (true).foo
local t = {}
---@type string
t.x = 1
`)
	if countDiag(res, "not-indexable", "") < 2 {
		t.Fatalf("literal primitive field access not diagnosed: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "target of type string") {
		t.Fatalf("field assignment @type ignored: %+v", res.Diagnostics)
	}
}

func TestRound3MetaTableFunctionsAndFunctionLiteralAnnotations(t *testing.T) {
	meta := `---@meta
M = {}
function M.f(x) end
---@class N
function N.sub.g(x) end
---@param x number
---@return string
function_assign = function(x) return "ok" end
`
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/m.lua"), Source: []byte(meta)}})
	if len(diags) != 0 {
		t.Fatalf("meta diagnostics = %+v", diags)
	}
	if gd := env.Globals["M"]; gd == nil || gd.Type == nil || directFieldOf(gd.Type, "f") == nil {
		t.Fatalf("meta table function M.f missing: %+v", gd)
	}
	if cd := env.Classes["N"]; cd == nil || cd.Fields["sub"] == nil || directFieldOf(cd.Fields["sub"].Type, "g") == nil {
		t.Fatalf("meta namespaced function N.sub.g missing: %+v", cd)
	}
	res := checkCodeWithEnv(t, `function_assign("bad")
local s = function_assign(1)
local bad = s + 1
`, env)
	if !hasDiag(res, "param-type-mismatch", "expected number") {
		t.Fatalf("meta function literal parameter check missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "") {
		t.Fatalf("meta function literal return type missing: %+v", res.Diagnostics)
	}
}

func TestRound3ClassScalarAndInlineParentConflicts(t *testing.T) {
	res := checkCode(t, `---@class C
---@field x number
local c = "bad"
---@class D
---@field y number
D = "bad2"
`)
	if countDiag(res, "assign-type-mismatch", "") != 2 {
		t.Fatalf("class scalar assignments not diagnosed: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@class Base
---@field a number
local marker = 1
---@class C : Base
local marker2 = 2
---@class C : number
local marker3 = 3
---@type C
local c = {}
local x = c.a
`)
	if !hasDiag(res, "type-declaration-conflict", "Conflicting parent") {
		t.Fatalf("inline primitive parent conflict missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "unknown-field", "a") {
		t.Fatalf("inline primitive parent conflict retained old parent: %+v", res.Diagnostics)
	}
}

func TestRound3ForwardMethodsAndSelfShape(t *testing.T) {
	res := checkCode(t, `---@class C
---@field x number
---@param c C
local function show(c) c:draw() end
function C:draw() end
---@type {x: number}
local t = {x = 1}
function t:m()
  self:m()
end
`)
	if hasDiag(res, "unknown-field", "") {
		t.Fatalf("forward method/self method diagnostics = %+v", res.Diagnostics)
	}
}

func TestRound3VariadicReturnSignatureStaysVariadic(t *testing.T) {
	res := checkCode(t, `---@return ... number
local function nums() return 1, 2, 3 end
`)
	if hasDiag(res, "return-type-mismatch", "") {
		t.Fatalf("valid variadic returns diagnosed: %+v", res.Diagnostics)
	}
	var sig *Signature
	for _, info := range res.TokenInfos {
		if info.Name == "nums" && info.Signature != nil {
			sig = info.Signature
			break
		}
	}
	if sig == nil {
		t.Fatal("nums signature not found")
	}
	if !sig.VarargReturns || len(sig.Returns) != 1 {
		t.Fatalf("variadic signature fixed returns = %d vararg=%v", len(sig.Returns), sig.VarargReturns)
	}
}

func TestRound3UnresolvedUnionDedupes(t *testing.T) {
	res := checkCode(t, `---@param x Missing|Missing
local function f(x) end
`)
	if got := countDiag(res, "malformed-annotation", "Missing"); got != 1 {
		t.Fatalf("unresolved union duplicate count = %d, want 1: %+v", got, res.Diagnostics)
	}
	src := []byte("---@meta\n---@class C\n---@field x Missing|Missing\n")
	_, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/bad.lua"), Source: src}})
	dup := 0
	for _, d := range diags {
		if d.Code == "malformed-annotation" && strings.Contains(d.Message, "Missing") {
			dup++
		}
	}
	if dup != 1 {
		t.Fatalf("meta unresolved union duplicate count = %d: %+v", dup, diags)
	}
}
