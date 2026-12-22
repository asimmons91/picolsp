package types

import (
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

func checkCodeWithEnv(t *testing.T, code string, env *Env) *Result {
	t.Helper()
	tree := parser.Parse([]byte(code))
	if len(tree.Diagnostics) != 0 {
		t.Fatalf("unexpected syntax errors: %+v\n%s", tree.Diagnostics, code)
	}
	return Check(CheckOptions{Tree: tree, Env: env, Catalog: catalog.Default(), EmitDiagnostics: true})
}

func countDiag(res *Result, code, substr string) int {
	n := 0
	for _, d := range res.Diagnostics {
		if d.Code == code && (substr == "" || strings.Contains(d.Message, substr)) {
			n++
		}
	}
	return n
}

func TestReviewEnvCloneDeepCopiesDeclarations(t *testing.T) {
	meta := `---@meta
---@class Box<T>
---@field value T
---@field nested {x: number}
---@alias Pair {a: number, b: string}
---@enum Mode "on" | "off"
---@type {y: number}
g = {y = 1}
`
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	if len(diags) != 0 {
		t.Fatalf("meta diagnostics = %+v", diags)
	}
	clone := env.Clone()
	origField := env.Classes["Box"].Fields["value"].Type
	clone.Classes["Box"].Fields["value"].Type = String()
	if env.Classes["Box"].Fields["value"].Type != origField {
		t.Fatal("Clone shared class field type")
	}
	clone.Classes["Box"].Fields["newField"] = &Field{Name: "newField", Type: Number()}
	if env.Classes["Box"].Fields["newField"] != nil {
		t.Fatal("Clone shared class field map")
	}
	nestedOrig := env.Classes["Box"].Fields["nested"].Type
	if nestedOrig.Kind != KindTable || nestedOrig.Shape == nil {
		t.Fatalf("nested field type = %+v", nestedOrig)
	}
	cloneNested := clone.Classes["Box"].Fields["nested"].Type
	if cloneNested == nestedOrig || cloneNested.Shape == nestedOrig.Shape {
		t.Fatal("Clone shared nested table shape")
	}
	cloneNested.Shape.Fields["x"].Type = String()
	if origNested := env.Classes["Box"].Fields["nested"].Type; origNested.Shape.Fields["x"].Type.String() != "number" {
		t.Fatalf("Clone mutation leaked into original nested shape: %+v", origNested.Shape.Fields["x"].Type)
	}
	clone.Aliases["Pair"].Target.Shape.Fields["a"].Type = String()
	if env.Aliases["Pair"].Target.Shape.Fields["a"].Type.String() != "number" {
		t.Fatal("Clone shared alias target shape")
	}
	if clone.Enums["Mode"].Underlying != env.Enums["Mode"].Underlying {
		// Unions may be pointers; the clone must at least have independent
		// member type structures when relevant.
	}
	clone.Globals["g"].Type.Shape.Fields["y"].Type = String()
	if env.Globals["g"].Type.Shape.Fields["y"].Type.String() != "number" {
		t.Fatal("Clone shared global table shape")
	}
	clone.Classes["Box"].Parent = env.Classes["Box"]
	if env.Classes["Box"].Parent != nil {
		t.Fatal("Clone parent link shared/mutated original")
	}
}

func TestReviewCyclicDeclarationsDoNotRecurseForever(t *testing.T) {
	meta := `---@meta
---@class A : B
---@class B : A
`
	env, _ := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///cycle.lua", Source: []byte(meta)}})
	res := checkCodeWithEnv(t, "---@type A\nlocal a = {}\nlocal x = a[\"missing\"]\n", env)
	_ = res
	// Direct cyclic inferred table shape used by generic substitution.
	sh := NewShape(true)
	sh.Shape.Fields["self"] = &Field{Name: "self", Type: sh}
	mat := materializeSubstituted(sh)
	if mat == nil || mat.Shape == nil || mat.Shape.Fields["self"] == nil {
		t.Fatalf("materializeSubstituted cyclic shape = %+v", mat)
	}
	if mat.Shape.Fields["self"].Type != mat {
		t.Fatalf("cyclic materialization did not preserve cycle: %+v", mat.Shape.Fields["self"].Type)
	}
}

func TestReviewPrepassPreservesPreDiagnostics(t *testing.T) {
	code := `function g() return 1 end
---@param x
function h(x) end
`
	res := checkCode(t, code)
	if !hasDiag(res, "malformed-annotation", "@param") {
		t.Fatalf("prepass dropped pre-existing malformed annotation: %+v", res.Diagnostics)
	}
}

func TestReviewMissingParameterPerPosition(t *testing.T) {
	// Optional before required: one supplied arg still misses the required
	// second parameter, while zero args misses both required positions.
	res := checkCode(t, `---@param a? number
---@param b string
local function f(a, b) end
f()
f(1)
f(1, "ok")
`)
	if got := countDiag(res, "missing-parameter", "'b'"); got != 2 {
		t.Fatalf("missing required b diagnostics = %d, want 2: %+v", got, res.Diagnostics)
	}
	if countDiag(res, "missing-parameter", "'a'") != 0 {
		t.Fatalf("optional a reported missing: %+v", res.Diagnostics)
	}
	// Unannotated, any, unknown, and nilable params are not required.
	for _, code := range []string{
		"local function f(x) end\nf()\n",
		"---@param x any\nlocal function f(x) end\nf()\n",
		"---@param x number?\nlocal function f(x) end\nf()\n",
	} {
		res := checkCode(t, code)
		if countDiag(res, "missing-parameter", "") != 0 {
			t.Fatalf("unexpected missing-parameter for %q: %+v", code, res.Diagnostics)
		}
	}
}

func TestReviewNarrowedBranchAssignmentUsesBaseType(t *testing.T) {
	code := `---@type number|string
local x = 1
if type(x) == "string" then
  x = "ok"
  x = 1
  x = true
end
`
	res := checkCode(t, code)
	if got := countDiag(res, "assign-type-mismatch", "variable 'x'"); got != 1 {
		t.Fatalf("narrowed assignments mismatches = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewClassTableLeniencyAndForwardDecls(t *testing.T) {
	res := checkCode(t, `---@class Entity
---@field x number
Entity = {}
---@type Entity
local bad = {}
`)
	if got := countDiag(res, "assign-type-mismatch", "Variable 'Entity'"); got != 0 {
		t.Fatalf("global @class empty table reported mismatch: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "bad") {
		t.Fatalf("strict @type constructor missing mismatch: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@type number
local x
x = 1
x = "bad"
`)
	if got := countDiag(res, "assign-type-mismatch", "variable 'x'"); got != 1 {
		t.Fatalf("forward declaration mismatches = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewMethodFieldsNotRequired(t *testing.T) {
	res := checkCode(t, `---@class Widget
---@field draw fun(self: Widget, dt: number)
---@field hp number
---@type Widget
local w = {hp = 1}
local fn = w.draw
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("method field treated as required: %+v", res.Diagnostics)
	}
}

func TestReviewClosedDeclarationsNotMutatedByAssignments(t *testing.T) {
	meta := `---@meta
---@class Thing
---@field a number
---@alias ThingAlias {x: number}
`
	env, _ := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	res := checkCodeWithEnv(t, `---@type Thing
local t = {a = 1}
t.foo = 2
local y = t.foo
t.a = "bad"
local n = t.a + 1
`, env)
	if got := countDiag(res, "unknown-field", "foo"); got != 2 {
		t.Fatalf("unknown-field foo count = %d, want 2: %+v", got, res.Diagnostics)
	}
	if got := countDiag(res, "assign-type-mismatch", "field 'a'"); got != 1 {
		t.Fatalf("field a mismatch count = %d, want 1: %+v", got, res.Diagnostics)
	}
	if countDiag(res, "operator-type-mismatch", "") != 0 {
		t.Fatalf("mismatched field assignment overwrote field type: %+v", res.Diagnostics)
	}
	// Shared meta class must remain closed/unmodified.
	if f := env.Classes["Thing"].Fields["foo"]; f != nil {
		t.Fatalf("closed class gained foo: %+v", f)
	}
	if f := env.Classes["Thing"].Fields["a"]; f == nil || f.Type.String() != "number" {
		t.Fatalf("closed class field a mutated: %+v", f)
	}

	res = checkCodeWithEnv(t, `---@type ThingAlias
local a = {x = 1}
a.y = 2
`, env)
	if !hasDiag(res, "unknown-field", "y") {
		t.Fatalf("alias target missing unknown-field: %+v", res.Diagnostics)
	}
	if f := env.Aliases["ThingAlias"].Target.Shape.Fields["y"]; f != nil {
		t.Fatalf("alias target mutated with y: %+v", f)
	}
}

func TestReviewFieldPartitionPerTypeInDocBlock(t *testing.T) {
	meta := `---@meta
---@class A
---@field a number
---@class B
---@field b string
local marker = 1
`
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	if len(diags) != 0 {
		t.Fatalf("meta diagnostics = %+v", diags)
	}
	a := env.Classes["A"]
	b := env.Classes["B"]
	if a == nil || b == nil {
		t.Fatalf("classes missing: %+v", env.Classes)
	}
	if a.Fields["a"] == nil || a.Fields["b"] != nil {
		t.Fatalf("class A fields = %+v", a.Fields)
	}
	if b.Fields["b"] == nil || b.Fields["a"] != nil {
		t.Fatalf("class B fields = %+v", b.Fields)
	}
	metaEnum := `---@meta
---@enum E1
---@field one 1
---@enum E2
---@field two 2
local marker = 1
`
	env, diags = BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///enum.lua", Source: []byte(metaEnum)}})
	if len(diags) != 0 {
		t.Fatalf("enum meta diagnostics = %+v", diags)
	}
	e1, e2 := env.Enums["E1"], env.Enums["E2"]
	if e1 == nil || e2 == nil || e1.Values["one"] == nil || e1.Values["two"] != nil ||
		e2.Values["two"] == nil || e2.Values["one"] != nil {
		t.Fatalf("enum partition wrong: e1=%+v e2=%+v", e1, e2)
	}
}

func TestReviewStringEscapesAndUnionTypeArgsDedupe(t *testing.T) {
	got, ok := DecodeStringLiteral(`"A\x42\67\a\b\f\v\z   \nZ\*"`)
	if !ok {
		t.Fatal("DecodeStringLiteral failed")
	}
	want := "ABC\x07\x08\x0c\x0b\nZ*"
	if got != want {
		t.Fatalf("DecodeStringLiteral = %q, want %q", got, want)
	}
	// Escaped physical newline.
	got, ok = DecodeStringLiteral("\"a\\\nb\"")
	if !ok || got != "a\nb" {
		t.Fatalf("escaped newline decode = %q,%v", got, ok)
	}
	def := &ClassDef{Name: "Box", Fields: map[string]*Field{}}
	n := &Type{Kind: KindClass, Name: "Box", Class: def, TypeArgs: []*Type{Number()}}
	s := &Type{Kind: KindClass, Name: "Box", Class: def, TypeArgs: []*Type{String()}}
	u := Union(n, s)
	if u.Kind != KindUnion || len(u.Members) != 2 {
		t.Fatalf("generic class union deduped by name: %+v", u)
	}
}

func TestReviewUnresolvedAnnotationDiagnosticsOnce(t *testing.T) {
	res := checkCode(t, `---@param x Missing
local function f(x) end
`)
	if got := countDiag(res, "malformed-annotation", "Missing"); got != 1 {
		t.Fatalf("unresolved param diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
	res = checkCode(t, `---@type Missing
g = 1
`)
	if got := countDiag(res, "malformed-annotation", "Missing"); got != 1 {
		t.Fatalf("unresolved @type diagnostics = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewMetaEnumShapeAndConflicts(t *testing.T) {
	meta := `---@meta
---@enum Direction
Direction = {north = 1, south = 2}
`
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///dir.lua", Source: []byte(meta)}})
	if len(diags) != 0 {
		t.Fatalf("meta diagnostics = %+v", diags)
	}
	gd := env.Globals["Direction"]
	if gd == nil || gd.Type == nil || gd.Type.Kind != KindTable || gd.Type.Shape == nil {
		t.Fatalf("Direction global = %+v", gd)
	}
	if gd.Type.Shape.Open {
		t.Fatal("meta enum table global shape should be closed")
	}
	if _, st := LookupMember(gd.Type, "north"); st != LookupFound {
		t.Fatalf("enum table member north status = %v", st)
	}
	if _, st := LookupMember(gd.Type, "missing"); st != LookupMissing {
		t.Fatalf("enum table missing member status = %v", st)
	}
	// Conflicting enum table definition in inline cart code.
	conflictCode := `---@enum Direction
Direction = {north = 9}
`
	conflict := checkCodeWithEnv(t, conflictCode, env)
	if !hasDiag(conflict, "type-declaration-conflict", "Direction") {
		t.Fatalf("inline/meta enum table conflict missing: %+v", conflict.Diagnostics)
	}
	// Conflicting enum table across meta files.
	meta2 := MetaSource{URI: "file:///dir2.lua", Source: []byte("---@meta\n---@enum Direction\nDirection = {north = 3}\n")}
	_, md := BuildEnvironment(catalog.Default(), []MetaSource{
		{URI: "file:///dir.lua", Source: []byte(meta)}, meta2,
	})
	if !hasMetaDiag(md, "type-declaration-conflict", meta2.URI) {
		t.Fatalf("meta enum table conflict missing: %+v", md)
	}
}

func hasMetaDiag(diags []Diagnostic, code, uri string) bool {
	for _, d := range diags {
		if d.Code == code && d.URI == uri {
			return true
		}
	}
	return false
}

func TestReviewMetaIndexerAndGlobalConflictsAndSpans(t *testing.T) {
	meta := `---@meta
---@class C
---@field [string] number
---@field [number] number
---@field bad Missing
---@type number
g = 1
function g() end
`
	_, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	var idxConflict, globalConflict, unresolved bool
	for _, d := range diags {
		switch d.Code {
		case "type-declaration-conflict":
			if strings.Contains(d.Message, "indexer") {
				idxConflict = true
			}
			if strings.Contains(d.Message, "global 'g'") {
				globalConflict = true
			}
		case "malformed-annotation":
			if strings.Contains(d.Message, "Missing") {
				unresolved = true
				sp := meta[d.Span.Start:d.Span.End]
				if !strings.Contains(sp, "@field bad") || strings.Contains(sp, "@class") {
					t.Errorf("unresolved field span = %q, want @field tag", sp)
				}
			}
		}
	}
	if !idxConflict || !globalConflict || !unresolved {
		t.Fatalf("meta diagnostics missing: idx=%v global=%v unresolved=%v: %+v", idxConflict, globalConflict, unresolved, diags)
	}
	// Identical meta globals and fields keep the earliest declaration origin.
	m1 := MetaSource{URI: "file:///a.lua", Source: []byte(`---@meta
---@class C
---@field x number
---@type number
g = 1
`)}
	m2 := MetaSource{URI: "file:///b.lua", Source: []byte(`---@meta
---@class C
---@field x number
---@type number
g = 1
`)}
	env, diags := BuildEnvironment(catalog.Default(), []MetaSource{m1, m2})
	if len(diags) != 0 {
		t.Fatalf("identical meta declarations produced diagnostics: %+v", diags)
	}
	if env.Globals["g"].OriginURI != m1.URI {
		t.Fatalf("global g origin = %s, want earliest %s", env.Globals["g"].OriginURI, m1.URI)
	}
	if env.Classes["C"].Fields["x"].OriginURI != m1.URI {
		t.Fatalf("field x origin = %s, want earliest %s", env.Classes["C"].Fields["x"].OriginURI, m1.URI)
	}
}

func TestReviewPrecollectDoesNotShadowMetaGlobals(t *testing.T) {
	meta := `---@meta
---@type {x: number}
t = {x = 1}
`
	env, _ := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	code := "function t.f() end\nt.x = 2\nlocal y = t.x\n"
	res := checkCodeWithEnv(t, code, env)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("meta global base diagnostics: %+v", res.Diagnostics)
	}
	if _, exists := res.GlobalTypes["t"]; exists {
		t.Fatalf("precollected base shadowed meta global t: %+v", res.GlobalTypes["t"])
	}
	tokOff := 0
	for _, tok := range parser.Parse([]byte(code)).Tokens {
		if tok.Text == "t" {
			tokOff = tok.Span.Start
			break
		}
	}
	info := res.TokenInfos[tokOff]
	if info == nil || info.GlobalDef == nil || info.GlobalDef.Layer != LayerMeta {
		t.Fatalf("meta global token info after precollect = %+v", info)
	}
}

func TestReviewCallableUnions(t *testing.T) {
	res := checkCode(t, `---@type (fun(a: number): string) | (fun(a: number): number)
local f
local r = f(1)
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("callable union diagnostics = %+v", res.Diagnostics)
	}
	// The inferred call result is the union of both return types.
	found := false
	for _, info := range res.TokenInfos {
		if info.Name == "r" {
			found = true
			if info.Type == nil || info.Type.Kind != KindUnion || len(info.Type.Members) != 2 {
				t.Fatalf("callable union result = %+v", info.Type)
			}
		}
	}
	if !found {
		t.Fatal("callable union result token info missing")
	}
	res = checkCode(t, `---@type (fun(a: number): string) | (fun(a: number): number)
local f
local r = f("bad")
`)
	if countDiag(res, "param-type-mismatch", "") == 0 {
		t.Fatalf("callable union mismatch diagnostics missing: %+v", res.Diagnostics)
	}
	if countDiag(res, "param-type-mismatch", "") > 2 {
		t.Fatalf("callable union emitted duplicate diagnostics: %+v", res.Diagnostics)
	}
	res = checkCode(t, `---@type number | string
local f
f()
`)
	if !hasDiag(res, "not-callable", "") {
		t.Fatalf("non-callable union missing not-callable: %+v", res.Diagnostics)
	}
}

func TestReviewStaticIndexMissingOnClosedClass(t *testing.T) {
	res := checkCode(t, `---@class P
---@field x number
---@type P
local p = {x = 1}
local y = p["missing"]
`)
	if !hasDiag(res, "unknown-field", "missing") {
		t.Fatalf("static index missing field not diagnosed: %+v", res.Diagnostics)
	}
}

func TestReviewCallableMetamethodAndUnsupportedNames(t *testing.T) {
	code := `local mt = {}
---@return number
mt.__index = function(t, k) return 42 end
local t = setmetatable({}, mt)
local a = t.anything
local mt0 = {}
mt0.__index = function(t, k) return 42 end
local t0 = setmetatable({}, mt0)
local a0 = t0.anything
local mt2 = {__and = function(a, b) return 5 end, __band = function() return 99 end}
local u = setmetatable({}, mt2)
local b = u & 1
local c = u | 1
local bad = ~u
`
	res := checkCode(t, code)
	if hasDiag(res, "operator-type-mismatch", "'&'") || hasDiag(res, "operator-type-mismatch", "u & 1") {
		t.Fatalf("supported __and rejected: %+v", res.Diagnostics)
	}
	if hasDiag(res, "operator-type-mismatch", "|") {
		// Without __or, the known metatable must reject |.
	} else {
		t.Fatalf("unsupported __band/__or case did not reject |: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "operator-type-mismatch", "~") {
		t.Fatalf("unary ~ on table without supported metamethod accepted: %+v", res.Diagnostics)
	}
	// Annotated __index function return type should flow; an unannotated one
	// degrades to any instead of erroring.
	aOff := strings.Index(code, "local a =") + len("local ")
	a0Off := strings.Index(code, "local a0 =") + len("local ")
	if info := res.TokenInfos[aOff]; info == nil || info.Type == nil || info.Type.String() != "number" {
		t.Fatalf("__index function result type = %+v", info)
	}
	if info := res.TokenInfos[a0Off]; info == nil || info.Type == nil || info.Type.String() != "any" {
		t.Fatalf("unannotated __index function result type = %+v", info)
	}
}

func TestReviewLocalDeprecatedAndTableFieldType(t *testing.T) {
	res := checkCode(t, `---@deprecated use y
local x = 1
local v = x
local t = {
  ---@type number
  a = "bad",
}
`)
	if !hasDiag(res, "deprecated", "x") {
		t.Fatalf("local deprecated not reported: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "assign-type-mismatch", "field 'a'") {
		t.Fatalf("table-field @type mismatch missing: %+v", res.Diagnostics)
	}
}

func TestReviewDisableLineSuppression(t *testing.T) {
	res := checkCode(t, `local x = 1
x = "bad" ---@diagnostic disable-line: assign-type-mismatch
local y = 2
y = "bad"
`)
	if got := countDiag(res, "assign-type-mismatch", ""); got != 1 {
		t.Fatalf("disable-line assign mismatches = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewMetaDiagnosticsLocations(t *testing.T) {
	// Ensure source spans index into source bytes correctly for unresolved
	// annotations in meta files.
	src := []byte("---@meta\n---@class X\n---@field y Nope\n")
	_, diags := BuildEnvironment(catalog.Default(), []MetaSource{{URI: source.FileURI("/bad.lua"), Source: src}})
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v", diags)
	}
	if got := string(src[diags[0].Span.Start:diags[0].Span.End]); !strings.Contains(got, "@field") {
		t.Fatalf("diagnostic span text = %q, want @field tag", got)
	}
}

func TestReviewNestedGenericInferenceAndConstraints(t *testing.T) {
	code := `---@generic T
---@param x {value: T}
---@return T
local function get(x) return x.value end
local n = get({value = 1})
local s = get({value = "hi"})

---@class Box<T>
---@field value T
---@generic T
---@param b Box<T>
---@return T
local function unbox(b) return b.value end
---@type Box<number>
local box = {value = 1}
local bn = unbox(box)

---@generic T: table<string, number>
---@param x T
---@return T
local function constrained(x) return x end
local ok = constrained({a = 1})
local badInput = {a = "str"}
local bad = constrained(badInput)
`
	res := checkCode(t, code)
	if !hasDiag(res, "param-type-mismatch", "expected") {
		t.Fatalf("nested generic constraint violation missing: %+v", res.Diagnostics)
	}
	want := map[string]string{"n": "number", "s": "string", "bn": "number"}
	for _, info := range res.TokenInfos {
		if typ, ok := want[info.Name]; ok && info.Kind == "local" && info.Type != nil && info.Type.String() != typ {
			t.Errorf("generic inference %s = %s, want %s", info.Name, info.Type, typ)
		}
	}
}

func TestReviewFunctionVarianceAssignments(t *testing.T) {
	code := `---@type fun(x: number|string): string
local wide
---@type fun(x: number): string
local narrow
---@type fun(x: number): string
local ok = wide
---@type fun(x: number|string): string
local bad = narrow
`
	res := checkCode(t, code)
	if got := countDiag(res, "assign-type-mismatch", "variable 'ok'"); got != 0 {
		t.Fatalf("valid contravariant function assignment rejected: %+v", res.Diagnostics)
	}
	if got := countDiag(res, "assign-type-mismatch", "variable 'bad'"); got != 1 {
		t.Fatalf("invalid contravariant function assignment = %d, want 1: %+v", got, res.Diagnostics)
	}
}

func TestReviewMethodSelfAndArgDiagnostics(t *testing.T) {
	code := `---@class Widget
---@field hp number
---@field draw fun(self: Widget, x: number)
---@type Widget
local w = {hp = 1}
w:draw("bad")
w:draw()

---@class Other
---@field draw fun(self: Widget, x: number)
---@type Other
local o = {}
o:draw(1)
`
	res := checkCode(t, code)
	if !hasDiag(res, "param-type-mismatch", "Argument 1") {
		t.Fatalf("method argument mismatch missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "missing-parameter", "'x'") {
		t.Fatalf("method missing argument missing: %+v", res.Diagnostics)
	}
	if !hasDiag(res, "param-type-mismatch", "self") {
		t.Fatalf("method receiver self mismatch missing: %+v", res.Diagnostics)
	}
}

func TestReviewLogicalOperatorsDefiniteTruthiness(t *testing.T) {
	res := checkCode(t, `---@type number
local num = 1
local yes = num and "yes"
local bad1 = yes + 1
---@type false
local f = false
local orv = f or "fallback"
local bad2 = orv + 1
`)
	if got := countDiag(res, "operator-type-mismatch", "+"); got != 2 {
		t.Fatalf("and/or definite truthiness operator mismatches = %d, want 2: %+v", got, res.Diagnostics)
	}
}

func TestReviewInlineIndexerConflictAndMetaGlobalCast(t *testing.T) {
	code := `---@class I
---@field [string] number
local a = {}
---@class I
---@field [number] number
local b = {}
`
	res := checkCode(t, code)
	if !hasDiag(res, "type-declaration-conflict", "indexer") {
		t.Fatalf("inline indexer conflict missing: %+v", res.Diagnostics)
	}

	meta := `---@meta
---@type number|string
g = 1
`
	env, md := BuildEnvironment(catalog.Default(), []MetaSource{{URI: "file:///meta.lua", Source: []byte(meta)}})
	if len(md) != 0 {
		t.Fatalf("meta diagnostics = %+v", md)
	}
	castOK := checkCodeWithEnv(t, "---@cast g number\nlocal x = g + 1\n", env)
	if len(castOK.Diagnostics) != 0 {
		t.Fatalf("valid meta global cast diagnostics = %+v", castOK.Diagnostics)
	}
	castBad := checkCodeWithEnv(t, "---@cast g boolean\n", env)
	if !hasDiag(castBad, "cast-type-mismatch", "g") {
		t.Fatalf("incompatible meta global cast missing: %+v", castBad.Diagnostics)
	}
	if hasDiag(castBad, "malformed-annotation", "unknown variable") {
		t.Fatalf("meta global cast reported unknown variable: %+v", castBad.Diagnostics)
	}
}

func TestReviewSupportedBitwiseAndShiftMetamethods(t *testing.T) {
	res := checkCode(t, `local mt = {}
mt.__and = function(a, b) return 1 end
mt.__or = function(a, b) return 2 end
mt.__xor = function(a, b) return 3 end
mt.__shl = function(a, b) return 4 end
mt.__shr = function(a, b) return 5 end
mt.__lshr = function(a, b) return 6 end
mt.__rotl = function(a, b) return 7 end
mt.__rotr = function(a, b) return 8 end
local u = setmetatable({}, mt)
local a = u & 1
local b = u | 1
local c = u ^^ 1
local d = u << 1
local e = u >> 1
local f = u >>> 1
local g = u <<> 1
local h = u >>< 1
`)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("supported bitwise/shift metamethods produced diagnostics: %+v", res.Diagnostics)
	}
	res = checkCode(t, `local mt = {__band = function() return 1 end, __bor = function() return 2 end, __bxor = function() return 3 end}
local u = setmetatable({}, mt)
local a = u & 1
local b = u | 1
local c = u ^^ 1
`)
	if got := countDiag(res, "operator-type-mismatch", ""); got != 3 {
		t.Fatalf("unsupported __band/__bor/__bxor operator mismatches = %d, want 3: %+v", got, res.Diagnostics)
	}
}
