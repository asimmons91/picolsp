package index_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/refactor"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func writeFile(t *testing.T, path, data string) {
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

func TestSharedIncludeReferencesRenameAndConflict(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"a.p8":    cart("#include lib.lua\nlocal v = shared\n"),
		"b.p8":    cart("#include lib.lua\nlocal w = shared\n"),
		"lib.lua": "shared = 1\nfunction foo() end\n",
	})
	libPath := filepath.Join(root, "lib.lua")
	libURI := source.FileURI(libPath)
	lib := "shared = 1\nfunction foo() end\n"
	offset := strings.Index(lib, "shared")
	locs := snap.Index.References(libURI, offset, true)
	if len(locs) != 3 {
		t.Fatalf("references = %+v, want 3 physical locations", locs)
	}
	edits, err := refactor.PlanRename(snap.Index, libURI, offset, "renamed")
	if err != nil {
		t.Fatalf("PlanRename: %v", err)
	}
	if len(edits[libURI]) != 1 || len(edits[source.FileURI(filepath.Join(root, "a.p8"))]) != 1 ||
		len(edits[source.FileURI(filepath.Join(root, "b.p8"))]) != 1 {
		t.Fatalf("rename edits = %+v", edits)
	}

	// Conflict: local shadow in one including cart, global in the other.
	snap2, root2 := snapshotFor(t, map[string]string{
		"a.p8":    cart("local shared = 0\n#include lib.lua\n"),
		"b.p8":    cart("#include lib.lua\n"),
		"lib.lua": "shared = 1\n",
	})
	lib2URI := source.FileURI(filepath.Join(root2, "lib.lua"))
	off2 := strings.Index("shared = 1\n", "shared")
	if _, err := refactor.PrepareRename(snap2.Index, lib2URI, off2); err == nil {
		t.Fatal("expected shared-context conflict refusal")
	} else if !strings.Contains(err.Error(), "it resolves differently across including carts") ||
		!strings.Contains(err.Error(), "a.p8") || !strings.Contains(err.Error(), "b.p8") {
		t.Fatalf("conflict error = %v", err)
	}
}

func TestReferencesBuiltinAndWorkspaceSymbols(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"game.p8": cart("---@class Player\n---@field hp number\nfunction helper() end\n\nlocal p: Player = {hp = 1}\nprint(p.hp)\n"),
	})
	uri := source.FileURI(filepath.Join(root, "game.p8"))
	data := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@class Player\n---@field hp number\nfunction helper() end\n\nlocal p: Player = {hp = 1}\nprint(p.hp)\n"
	printOff := strings.Index(data, "print(")
	refs := snap.Index.References(uri, printOff, true)
	if len(refs) != 1 || refs[0].URI != uri {
		t.Fatalf("print references = %+v", refs)
	}
	if _, err := refactor.PrepareRename(snap.Index, uri, printOff); err == nil || !strings.Contains(err.Error(), "built-in PICO-8 API symbol 'print'") {
		t.Fatalf("builtin rename refusal = %v", err)
	}
	syms := snap.Index.WorkspaceSymbols("")
	names := map[string]bool{}
	for _, s := range syms {
		names[s.Name+":"+s.Kind] = true
	}
	if !names["helper:function"] || !names["Player:class"] || !names["hp:field"] {
		t.Fatalf("workspace symbols = %+v", syms)
	}
	// Locals are excluded.
	for _, s := range syms {
		if s.Name == "p" && s.Kind == "variable" {
			t.Fatalf("local leaked into workspace symbols: %+v", s)
		}
	}
}

func TestSharedGlobalExtraDefinitionsAndUnrelatedCarts(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"a.p8":    cart("#include lib.lua\nshared = 2\nprint(shared)\n"),
		"b.p8":    cart("#include lib.lua\nprint(shared)\n"),
		"lib.lua": "shared = 1\n",
	})
	libURI := source.FileURI(filepath.Join(root, "lib.lua"))
	off := strings.Index("shared = 1\n", "shared")
	locs := snap.Index.References(libURI, off, true)
	if len(locs) != 4 {
		t.Fatalf("shared global references = %+v, want 4", locs)
	}
	edits, err := refactor.PlanRename(snap.Index, libURI, off, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	aURI := source.FileURI(filepath.Join(root, "a.p8"))
	bURI := source.FileURI(filepath.Join(root, "b.p8"))
	if len(edits[libURI]) != 1 || len(edits[aURI]) != 2 || len(edits[bURI]) != 1 {
		t.Fatalf("shared global edits = %+v", edits)
	}

	// Unrelated carts never share globals.
	snap2, root2 := snapshotFor(t, map[string]string{
		"a.p8": cart("same = 1\nprint(same)\n"),
		"b.p8": cart("same = 2\nprint(same)\n"),
	})
	a2 := source.FileURI(filepath.Join(root2, "a.p8"))
	data, _ := snap2.OriginText(a2)
	off2 := strings.Index(string(data), "same")
	locs2 := snap2.Index.References(a2, off2, true)
	if len(locs2) != 2 {
		t.Fatalf("unrelated global references = %+v", locs2)
	}
	for _, loc := range locs2 {
		if loc.URI != a2 {
			t.Fatalf("unrelated cart reference leaked: %+v", loc)
		}
	}
}

func TestIncludedP8TabReferencesAndRename(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		"a.p8": cart("#include b.p8:1\nprint(fromb)\n"),
		"b.p8": "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal unused = 0\n-->8\nfromb = 4\n",
	})
	bURI := source.FileURI(filepath.Join(root, "b.p8"))
	bData, _ := snap.OriginText(bURI)
	off := strings.Index(string(bData), "fromb")
	locs := snap.Index.References(bURI, off, true)
	if len(locs) != 2 {
		t.Fatalf("included p8 references = %+v", locs)
	}
	edits, err := refactor.PlanRename(snap.Index, bURI, off, "renamed")
	if err != nil {
		t.Fatal(err)
	}
	aURI := source.FileURI(filepath.Join(root, "a.p8"))
	if len(edits[bURI]) != 1 || len(edits[aURI]) != 1 {
		t.Fatalf("included p8 rename edits = %+v", edits)
	}
}

func TestEnumMembersMetaSymbolsAndInheritedMemberConflict(t *testing.T) {
	snap, root := snapshotFor(t, map[string]string{
		".picolsp.json": `{"metaFiles":["meta.lua"]}`,
		"meta.lua":      "---@meta\n---@class Base\n---@field hp number\n---@class Child : Base\n---@field speed number\n---@alias Handle number\n---@enum Direction\n---@field north number\n---@field south number\n",
		"game.p8":       cart("---@type Child\nlocal c = {hp=1, speed=2}\n"),
	})
	syms := snap.Index.WorkspaceSymbols("")
	got := map[string]string{}
	for _, s := range syms {
		got[s.Name] = s.Kind
	}
	for want, kind := range map[string]string{
		"Base": "class", "Child": "class", "hp": "field", "speed": "field",
		"Handle": "type", "Direction": "enum", "north": "enum-member", "south": "enum-member",
	} {
		if got[want] != kind {
			t.Fatalf("workspace symbol %s = %q, want %q (all=%+v)", want, got[want], kind, syms)
		}
	}
	metaURI := source.FileURI(filepath.Join(root, "meta.lua"))
	metaData, _ := snap.OriginText(metaURI)
	speedOff := strings.Index(string(metaData), "speed")
	if _, err := refactor.PlanRename(snap.Index, metaURI, speedOff, "hp"); err == nil || !strings.Contains(err.Error(), "already exists on 'Child'") {
		t.Fatalf("inherited member conflict err = %v", err)
	}
}

func TestWorkspaceSymbolRankingAndCap(t *testing.T) {
	snap, _ := snapshotFor(t, map[string]string{
		"a.p8": cart("foo = 1\n"),
		"b.p8": cart("foobar = 1\n"),
		"c.p8": cart("barfoo = 1\n"),
	})
	syms := snap.Index.WorkspaceSymbols("foo")
	if len(syms) != 3 || syms[0].Name != "foo" || syms[1].Name != "foobar" || syms[2].Name != "barfoo" {
		t.Fatalf("ranking = %+v", syms)
	}
	var b strings.Builder
	b.WriteString("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n")
	for i := 0; i < 1005; i++ {
		b.WriteString("g")
		b.WriteString(itoaTest(i))
		b.WriteString(" = 1\n")
	}
	snap2, _ := snapshotFor(t, map[string]string{"many.p8": b.String()})
	all := snap2.Index.WorkspaceSymbols("")
	if len(all) != 1000 {
		t.Fatalf("workspace symbol cap = %d, want 1000", len(all))
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
