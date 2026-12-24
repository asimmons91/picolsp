package refactor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/refactor"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func writeFile(t testing.TB, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cart(code string) string {
	return "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code
}

func snapshotFor(t *testing.T, files map[string]string) (*workspace.Snapshot, string) {
	t.Helper()
	root := t.TempDir()
	for rel, data := range files {
		writeFile(t, filepath.Join(root, rel), data)
	}
	m := workspace.NewManager()
	m.SetFolders([]workspace.Folder{{Path: root}})
	snap := m.Snapshot()
	if snap == nil || snap.Index == nil {
		t.Fatal("missing snapshot index")
	}
	return snap, root
}

type appliedEdit struct {
	uri  string
	span source.Span
	text string
}

func applyEdits(t *testing.T, snap *workspace.Snapshot, edits map[string][]refactor.Edit) map[string]string {
	t.Helper()
	out := map[string]string{}
	for uri, list := range edits {
		text, ok := snap.OriginText(uri)
		if !ok {
			t.Fatalf("missing text for %s", uri)
		}
		buf := string(text)
		for _, e := range list {
			buf = buf[:e.Span.Start] + e.Text + buf[e.Span.End:]
		}
		out[uri] = buf
	}
	return out
}

func TestRenameLocalShadowDotAndStringKeyAndMethod(t *testing.T) {
	src := `local x = 1
do
	local x = 2
	print(x)
end
print(x)
`
	snap, root := snapshotFor(t, map[string]string{"game.p8": cart(src)})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data := string(func() []byte { d, _ := snap.OriginText(uri); return d }())
	outerOff := strings.Index(data, "local x = 1") + len("local ")
	edits, err := refactor.PlanRename(snap.Index, uri, outerOff, "outer")
	if err != nil {
		t.Fatal(err)
	}
	res := applyEdits(t, snap, edits)[uri]
	want := strings.Replace(src, "local x = 1", "local outer = 1", 1)
	want = strings.Replace(want, "print(x)\n", "print(outer)\n", 1)
	// Last print(x) renamed, inner print(x) untouched.
	if !strings.Contains(res, "local outer = 1") || !strings.Contains(res, "local x = 2") ||
		!strings.Contains(res, "print(x)\nend") || !strings.Contains(res, "print(outer)") {
		t.Fatalf("outer rename result:\n%s", res)
	}
	if strings.Count(res, "outer") != 2 {
		t.Fatalf("outer rename counts: %s", res)
	}
	_ = want

	tableSrc := `local t = { ["foo"] = 1 }
t.foo = 2
print(t["foo"])
function t:method() return self end
t.method(t)
`
	snap2, root2 := snapshotFor(t, map[string]string{"game.p8": cart(tableSrc)})
	uri2 := source.FileURI(filepath.Join(root2, "game.p8"))
	data2, _ := snap2.OriginText(uri2)
	fooOff := strings.Index(string(data2), `["foo"]`) + 2
	edits2, err := refactor.PlanRename(snap2.Index, uri2, fooOff, "bar")
	if err != nil {
		t.Fatalf("string key rename: %v", err)
	}
	res2 := applyEdits(t, snap2, edits2)[uri2]
	if !strings.Contains(res2, `["bar"] = 1`) || !strings.Contains(res2, "t.bar = 2") || !strings.Contains(res2, `t["bar"]`) {
		t.Fatalf("string key rename result:\n%s", res2)
	}
	methodOff := strings.Index(string(data2), "method()")
	edits3, err := refactor.PlanRename(snap2.Index, uri2, methodOff, "run")
	if err != nil {
		t.Fatalf("method rename: %v", err)
	}
	res3 := applyEdits(t, snap2, edits3)[uri2]
	if !strings.Contains(res3, "function t:run()") || !strings.Contains(res3, "t.run(t)") {
		t.Fatalf("method rename result:\n%s", res3)
	}
}

func TestRenameTypeMetaAndGeneric(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		".picolsp.json": `{"metaFiles":["meta.lua"]}`,
		"meta.lua":      "---@meta\n---@class Player\n---@field hp number\n---@enum Direction\n---@field north number\n",
		"a.p8":          cart("---@type Player\nlocal p = {hp=1}\n"),
		"b.p8":          cart("---@param p Player\nlocal function use(p) return p.hp end\n"),
	})
	metaPath := filepath.Join(root, "meta.lua")
	metaURI := source.FileURI(metaPath)
	data, _ := snap.OriginText(metaURI)
	off := strings.Index(string(data), "class Player") + len("class ")
	edits, err := refactor.PlanRename(snap.Index, metaURI, off, "Hero")
	if err != nil {
		t.Fatalf("meta type rename: %v", err)
	}
	applied := applyEdits(t, snap, edits)
	if len(edits) != 3 {
		t.Fatalf("meta type rename edits URIs = %+v", edits)
	}
	if !strings.Contains(applied[metaURI], "---@class Hero") {
		t.Fatalf("meta declaration not renamed: %s", applied[metaURI])
	}
	for _, rel := range []string{"a.p8", "b.p8"} {
		u := source.FileURI(filepath.Join(root, rel))
		if !strings.Contains(applied[u], "Hero") {
			t.Fatalf("%s type reference not renamed: %+v", rel, applied[u])
		}
	}
	// Meta field rename via typed receiver references.
	fieldOff := strings.Index(string(data), "hp number") + len("hp") - 1
	fieldEdits, err := refactor.PlanRename(snap.Index, metaURI, fieldOff, "health")
	if err != nil {
		t.Fatalf("meta field rename: %v", err)
	}
	fieldApplied := applyEdits(t, snap, fieldEdits)
	if !strings.Contains(fieldApplied[metaURI], "---@field health number") {
		t.Fatalf("meta field declaration not renamed: %s", fieldApplied[metaURI])
	}
	hpURI := source.FileURI(filepath.Join(root, "b.p8"))
	if strings.Contains(fieldApplied[hpURI], "p.hp") {
		t.Fatalf("typed member reference not renamed: %s", fieldApplied[hpURI])
	}

	// Generic parameter rename only within its declaration annotations.
	genSnap, genRoot := snapshotFor(t, map[string]string{
		"game.p8": cart("---@generic T\n---@param x T\n---@return T\nlocal function id(x) return x end\n"),
	})
	genURI := source.FileURI(filepath.Join(genRoot, "game.p8"))
	genData, _ := genSnap.OriginText(genURI)
	genOff := strings.Index(string(genData), "@generic T") + len("@generic ")
	genEdits, err := refactor.PlanRename(genSnap.Index, genURI, genOff, "U")
	if err != nil {
		t.Fatalf("generic rename: %v", err)
	}
	if len(genEdits[genURI]) != 3 {
		t.Fatalf("generic rename edits = %+v", genEdits[genURI])
	}
	genApplied := applyEdits(t, genSnap, genEdits)[genURI]
	if !strings.Contains(genApplied, "---@generic U\n---@param x U\n---@return U") {
		t.Fatalf("generic rename result:\n%s", genApplied)
	}
}

func TestRenameValidationAndConflicts(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"game.p8": cart("x = 1\ny = 2\nlocal a = 1\nlocal b = 2\nlocal t = {}\nt.foo = 1\nt.bar = 2\nfunction g() end\nt:method()\n---@class A\n---@class B\n"),
	})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data, _ := snap.OriginText(uri)
	off := func(sub string) int { return strings.Index(string(data), sub) }
	checkErr := func(off int, newName, want string) {
		t.Helper()
		_, err := refactor.PlanRename(snap.Index, uri, off, newName)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("PlanRename(%q) err = %v, want %q", newName, err, want)
		}
	}
	checkErr(off("x = 1"), "", "name must not be empty")
	checkErr(off("x = 1"), "if", "keywords cannot be used")
	checkErr(off("x = 1"), "1bad", "not a valid PICO-8 identifier")
	checkErr(off("x = 1"), "print", "built-in PICO-8 API name")
	checkErr(off("x = 1"), "y", "global 'y' already exists")
	checkErr(off("local a")+len("local "), "b", "already exists in the same scope")
	checkErr(off("t.foo")+len("t."), "bar", "member 'bar' already exists")
	checkErr(off("A"), "B", "type 'B' already exists")
	// Dynamic-key/unresolved symbol refusal.
	unresolved := "local t = {}\nprint(t.missing)\n"
	uSnap, uRoot := snapshotFor(t, map[string]string{"u.p8": cart(unresolved)})
	uURI := source.FileURI(filepath.Join(uRoot, "u.p8"))
	uData, _ := uSnap.OriginText(uURI)
	missingOff := strings.Index(string(uData), "missing")
	if _, err := refactor.PrepareRename(uSnap.Index, uURI, missingOff); err == nil ||
		!strings.Contains(err.Error(), "unresolved or dynamically accessed") {
		t.Fatalf("unresolved prepare err = %v", err)
	}
	// Rename to same name is a no-op returning nil edits.
	if edits, err := refactor.PlanRename(snap.Index, uri, off("x = 1"), "x"); err != nil || edits != nil {
		t.Fatalf("same-name rename = %+v, %v", edits, err)
	}
}

func TestIncludeRewritePreservesSyntaxAndSuffix(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"main.p8": cart("  #include   lib.lua   \n#include tabs.p8:1\nlocal x = 1\n"),
		"lib.lua": "x = 1\n",
		"tabs.p8": cart("a=1\n-->8\nb=2\n"),
	})
	mainURI := source.FileURI(filepath.Join(root, "main.p8"))
	libOld := source.FileURI(filepath.Join(root, "lib.lua"))
	libNew := source.FileURI(filepath.Join(root, "sub", "newlib.lua"))
	tabsOld := source.FileURI(filepath.Join(root, "tabs.p8"))
	tabsNew := source.FileURI(filepath.Join(root, "other.p8"))
	plan := refactor.PlanIncludeRewrites(snap.Index, []refactor.IncludeRename{
		{OldURI: libOld, NewURI: libNew},
		{OldURI: tabsOld, NewURI: tabsNew},
	}, refactor.IncludePlanOptions{})
	if len(plan.Warnings) != 0 {
		t.Fatalf("include warnings = %v", plan.Warnings)
	}
	edits := plan.Edits[mainURI]
	if len(edits) != 2 {
		t.Fatalf("include edits = %+v", edits)
	}
	// Edits are sorted descending.
	if edits[0].Span.Start < edits[1].Span.Start {
		t.Fatalf("edits not descending: %+v", edits)
	}
	applied := applyEdits(t, snap, plan.Edits)[mainURI]
	if !strings.Contains(applied, "  #include   sub/newlib.lua   \n") {
		t.Fatalf("lib include rewrite failed:\n%s", applied)
	}
	if !strings.Contains(applied, "#include other.p8:1\n") {
		t.Fatalf("p8 suffix preserve failed:\n%s", applied)
	}
	if !strings.Contains(applied, "local x = 1\n") {
		t.Fatalf("code changed:\n%s", applied)
	}
	// Unsupported scheme is skipped with warning.
	plan2 := refactor.PlanIncludeRewrites(snap.Index, []refactor.IncludeRename{{
		OldURI: "untitled:foo", NewURI: "untitled:bar",
	}}, refactor.IncludePlanOptions{})
	if len(plan2.Edits) != 0 || len(plan2.Warnings) == 0 {
		t.Fatalf("unsupported scheme plan = %+v", plan2)
	}
}

func TestRenameBuiltinAndSharedConflictRefusals(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"game.p8": cart("print(1)\n"),
	})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data, _ := snap.OriginText(uri)
	off := strings.Index(string(data), "print")
	if _, err := refactor.PrepareRename(snap.Index, uri, off); err == nil ||
		!strings.Contains(err.Error(), "cannot rename built-in PICO-8 API symbol 'print'") {
		t.Fatalf("builtin prepare = %v", err)
	}
}

func TestRenameMetaTypeFromCartAndGenericConflict(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		".picolsp.json": `{"metaFiles":["meta.lua"]}`,
		"meta.lua":      "---@meta\n---@class Player\n",
		"a.p8":          cart("---@type Player\nlocal p = {}\n"),
	})
	aURI := source.FileURI(filepath.Join(root, "a.p8"))
	aData, _ := snap.OriginText(aURI)
	off := strings.Index(string(aData), "Player")
	edits, err := refactor.PlanRename(snap.Index, aURI, off, "Hero")
	if err != nil {
		t.Fatalf("rename meta type from cart: %v", err)
	}
	if len(edits) != 2 {
		t.Fatalf("meta type rename edits = %+v", edits)
	}
	metaURI := source.FileURI(filepath.Join(root, "meta.lua"))
	if len(edits[metaURI]) != 1 || edits[metaURI][0].Text != "Hero" {
		t.Fatalf("meta declaration edit = %+v", edits[metaURI])
	}
	genSnap, genRoot := snapshotFor(t, map[string]string{
		"g.p8": cart("---@generic T, U\n---@param x T\n---@return T\nlocal function id(x) return x end\n"),
	})
	gURI := source.FileURI(filepath.Join(genRoot, "g.p8"))
	gData, _ := genSnap.OriginText(gURI)
	tOff := strings.Index(string(gData), "@generic T") + len("@generic ")
	if _, err := refactor.PlanRename(genSnap.Index, gURI, tOff, "U"); err == nil ||
		!strings.Contains(err.Error(), "generic parameter 'U' already exists") {
		t.Fatalf("generic conflict err = %v", err)
	}
}

func TestMetaEnumTableLiteralWorkspaceSymbolsAndBuiltinRefs(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		".picolsp.json": `{"metaFiles":["meta.lua"]}`,
		"meta.lua":      "---@meta\n---@enum Direction\nDirection = { north = 1, south = 2 }\n",
		"a.p8":          cart("#include lib.lua\nprint(1)\n"),
		"b.p8":          cart("#include lib.lua\nprint(2)\n"),
		"lib.lua":       "gl = 1\n",
	})
	syms := snap.Index.WorkspaceSymbols("north")
	if len(syms) != 1 || syms[0].Kind != "enum-member" {
		t.Fatalf("meta enum literal member symbols = %+v", syms)
	}
	aURI := source.FileURI(filepath.Join(root, "a.p8"))
	aData, _ := snap.OriginText(aURI)
	printOff := strings.Index(string(aData), "print")
	refs := snap.Index.References(aURI, printOff, true)
	if len(refs) != 2 {
		t.Fatalf("builtin references across carts = %+v, want 2", refs)
	}
}

func TestRenameRejectsLexicalShadowingCaptureAndReservedNames(t *testing.T) {
	checkRefused := func(t *testing.T, files map[string]string, rel, sub string, offsetDelta int, newName, want string) {
		t.Helper()
		snap, root := snapshotFor(t, files)
		uri := source.FileURI(filepath.Join(root, rel))
		data, _ := snap.OriginText(uri)
		off := strings.Index(string(data), sub)
		if off < 0 {
			t.Fatalf("substring %q not found", sub)
		}
		_, err := refactor.PlanRename(snap.Index, uri, off+offsetDelta, newName)
		if err == nil || (want != "" && !strings.Contains(err.Error(), want)) {
			t.Fatalf("PlanRename(%s -> %s) err = %v, want %q", sub, newName, err, want)
		}
	}

	checkRefused(t, map[string]string{
		"game.p8": cart("local x = 1\nprint(x)\n"),
	}, "game.p8", "local x", len("local "), "print", "built-in")

	checkRefused(t, map[string]string{
		"game.p8": cart("local x = 1\nlocal function f(y)\n  print(x, y)\nend\nf(2)\n"),
	}, "game.p8", "local x", len("local "), "y", "cannot rename")

	checkRefused(t, map[string]string{
		"game.p8": cart("local x = 1\nlocal function f(y)\n  print(x, y)\nend\nf(2)\n"),
	}, "game.p8", "f(y)", len("f("), "x", "cannot rename")

	checkRefused(t, map[string]string{
		"game.p8": cart("foo = 1\nlocal function f()\n  local bar = 2\n  print(foo, bar)\nend\nf()\n"),
	}, "game.p8", "foo = 1", 0, "bar", "cannot rename")

	checkRefused(t, map[string]string{
		"game.p8": cart("local t = {}\nfunction t:m()\n  local x = 1\n  print(x, self)\nend\n"),
	}, "game.p8", "local x", len("local "), "self", "cannot rename")

	checkRefused(t, map[string]string{
		"game.p8": cart("---@alias MyNum number\n---@type MyNum\nlocal n = 1\n"),
	}, "game.p8", "alias MyNum", len("alias "), "string", "already exists")
}

func TestRenameAvoidsMemberFalseCaptureAndGenericTypeCollisions(t *testing.T) {
	// A table/member write named y is not a lexical value capture for local x -> y.
	snap, root := snapshotFor(t, map[string]string{
		"game.p8": cart("local x = 1\nlocal t = {}\nt.y = 2\nprint(x, t.y)\n"),
	})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data, _ := snap.OriginText(uri)
	off := strings.Index(string(data), "local x") + len("local ")
	edits, err := refactor.PlanRename(snap.Index, uri, off, "y")
	if err != nil {
		t.Fatalf("local rename with member y falsely conflicted: %v", err)
	}
	applied := applyEdits(t, snap, edits)[uri]
	if !strings.Contains(applied, "local y = 1") || !strings.Contains(applied, "t.y = 2") ||
		!strings.Contains(applied, "print(y, t.y)") {
		t.Fatalf("local rename result:\n%s", applied)
	}

	// A generic parameter cannot take an existing class type name.
	genericSource := "---@class Foo\nlocal Foo = {}\n---@generic T\n---@param x T\n---@param y Foo\n---@return T\nlocal function id(x, y) return x end\n"
	genSnap, genRoot := snapshotFor(t, map[string]string{"game.p8": cart(genericSource)})
	genURI := source.FileURI(filepath.Join(genRoot, "game.p8"))
	genData, _ := genSnap.OriginText(genURI)
	genOff := strings.Index(string(genData), "@generic T") + len("@generic ")
	if _, err := refactor.PlanRename(genSnap.Index, genURI, genOff, "Foo"); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Fatalf("generic rename to type name err = %v", err)
	}

	// A class cannot take a generic parameter name that would capture annotations.
	classOff := strings.Index(string(genData), "@class Foo") + len("@class ")
	if _, err := refactor.PlanRename(genSnap.Index, genURI, classOff, "T"); err == nil ||
		!strings.Contains(err.Error(), "already exists") {
		t.Fatalf("type rename to generic name err = %v", err)
	}
}

func TestRenameSharedTabPermissionContextNoFalseConflict(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"a.p8":    cart("#include tabs.p8:0\nprint(1)\n"),
		"b.p8":    cart("#include tabs.p8:1\nprint(target)\n"),
		"tabs.p8": "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x=0\n-->8\ntarget = 4\n",
	})
	tabsURI := source.FileURI(filepath.Join(root, "tabs.p8"))
	data, _ := snap.OriginText(tabsURI)
	off := strings.Index(string(data), "target")
	if _, err := refactor.PrepareRename(snap.Index, tabsURI, off); err != nil {
		t.Fatalf("tab-1 symbol falsely conflicting: %v", err)
	}
	edits, err := refactor.PlanRename(snap.Index, tabsURI, off, "renamed")
	if err != nil {
		t.Fatalf("tab-1 rename failed: %v", err)
	}
	if len(edits[tabsURI]) != 1 {
		t.Fatalf("tab-1 rename edits = %+v", edits)
	}
}

func TestDotFunctionMemberRenameAndConflict(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"game.p8": cart("local t = {}\nfunction t.f() end\nt.g = 1\nt.f()\n"),
	})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data, _ := snap.OriginText(uri)
	fOff := strings.Index(string(data), "t.f") + len("t.")
	if _, err := refactor.PlanRename(snap.Index, uri, fOff, "g"); err == nil ||
		!strings.Contains(err.Error(), "member 'g' already exists") {
		t.Fatalf("dot member conflict err = %v", err)
	}
	edits, err := refactor.PlanRename(snap.Index, uri, fOff, "run")
	if err != nil {
		t.Fatalf("dot member rename: %v", err)
	}
	if len(edits[uri]) != 2 {
		t.Fatalf("dot member rename edits = %+v", edits[uri])
	}
}
