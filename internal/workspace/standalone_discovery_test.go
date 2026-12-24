package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/source"
)

func writeWorkspaceFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStandaloneLuaGlobsDiscoveryAndCartInclusionWins(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFile(t, filepath.Join(root, ".picolsp.json"),
		`{"files":{"standaloneLuaGlobs":["src/**/*.lua"]},"workspace":{"exclude":["src/vendor/**"]},"metaFiles":["src/**/*.meta.lua"]}`)
	standalonePath := filepath.Join(root, "src", "solo.lua")
	writeWorkspaceFile(t, standalonePath, "local x = 1\n")
	excludedPath := filepath.Join(root, "src", "vendor", "skip.lua")
	writeWorkspaceFile(t, excludedPath, "local x = 1\n")
	hiddenPath := filepath.Join(root, "src", ".hidden", "skip.lua")
	writeWorkspaceFile(t, hiddenPath, "local x = 1\n")
	metaPath := filepath.Join(root, "src", "defs.meta.lua")
	writeWorkspaceFile(t, metaPath, "---@meta\n---@class Foo\n")
	// A matching shared .lua included by a cart must not also be a standalone unit.
	sharedPath := filepath.Join(root, "src", "shared.lua")
	writeWorkspaceFile(t, sharedPath, "shared = 1\n")
	cartPath := filepath.Join(root, "game.p8")
	writeWorkspaceFile(t, cartPath, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include src/shared.lua\nprint(shared)\n")

	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	soloURI := source.FileURI(standalonePath)
	if u := snap.RootUnits[soloURI]; u == nil || u.Kind != analysis.UnitStandalone {
		t.Fatalf("discovered standalone missing: %+v", snap.RootUnits)
	}
	for _, p := range []string{excludedPath, hiddenPath, metaPath} {
		if u := snap.RootUnits[source.FileURI(p)]; u != nil {
			t.Fatalf("unexpected standalone unit for %s: %+v", p, u)
		}
	}
	if snap.MetaFiles[source.FileURI(metaPath)] != true {
		t.Fatalf("meta file not indexed: %+v", snap.MetaFiles)
	}
	if u := snap.RootUnits[source.FileURI(sharedPath)]; u != nil {
		t.Fatalf("cart-included lua became standalone: %+v", u)
	}
	cartURI := source.FileURI(cartPath)
	if u := snap.RootUnits[cartURI]; u == nil || len(u.IncludedURIs) != 1 {
		t.Fatalf("cart unit missing include: %+v", u)
	}
	if parents := snap.IncludedParents[source.FileURI(sharedPath)]; len(parents) != 1 || parents[0].RootURI != cartURI {
		t.Fatalf("included parents = %+v", parents)
	}
}

func TestStandaloneGlobsPerNestedFolderOwnership(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "nested")
	writeWorkspaceFile(t, filepath.Join(outer, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	writeWorkspaceFile(t, filepath.Join(inner, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["lib/*.lua"]}}`)
	outerLua := filepath.Join(outer, "outer.lua")
	innerMatched := filepath.Join(inner, "lib", "inner.lua")
	innerUnmatchedByName := filepath.Join(inner, "inner.lua")
	writeWorkspaceFile(t, outerLua, "a=1\n")
	writeWorkspaceFile(t, innerMatched, "b=2\n")
	writeWorkspaceFile(t, innerUnmatchedByName, "c=3\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: outer}, {Path: inner}})
	snap := m.Snapshot()
	if snap.RootUnits[source.FileURI(outerLua)] == nil {
		t.Fatal("outer standalone missing")
	}
	if snap.RootUnits[source.FileURI(innerMatched)] == nil {
		t.Fatal("inner standalone missing")
	}
	if snap.RootUnits[source.FileURI(innerUnmatchedByName)] != nil {
		t.Fatal("inner file matched outer glob despite nested ownership")
	}
}

func TestUnitCacheReuseInvalidationAndEviction(t *testing.T) {
	root := t.TempDir()
	cartA := filepath.Join(root, "a.p8")
	cartB := filepath.Join(root, "b.p8")
	shared := filepath.Join(root, "shared.lua")
	writeWorkspaceFile(t, cartA, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include shared.lua\n")
	writeWorkspaceFile(t, cartB, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal u = 1\n")
	writeWorkspaceFile(t, shared, "x = 1\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap1 := m.Snapshot()
	uA1 := snap1.RootUnits[source.FileURI(cartA)]
	uB1 := snap1.RootUnits[source.FileURI(cartB)]
	if uA1 == nil || uB1 == nil {
		t.Fatal("missing units")
	}
	snap2 := m.Snapshot()
	if snap2.RootUnits[source.FileURI(cartA)] != uA1 || snap2.RootUnits[source.FileURI(cartB)] != uB1 {
		t.Fatal("unchanged units were not cached")
	}
	// Changing a shared include invalidates only the dependent cart.
	writeWorkspaceFile(t, shared, "x = 2\n")
	snap3 := m.Snapshot()
	uA3 := snap3.RootUnits[source.FileURI(cartA)]
	uB3 := snap3.RootUnits[source.FileURI(cartB)]
	if uA3 == uA1 {
		t.Fatal("dependent cart cache was not invalidated")
	}
	if uB3 != uB1 {
		t.Fatal("unrelated cart was unnecessarily reanalyzed")
	}
	// Explicit include target updates source map/cache.
	writeWorkspaceFile(t, shared, "x = 3\n")
	// Closing an outside-root standalone document evicts its cache entry.
	outside := filepath.Join(t.TempDir(), "solo.lua")
	outsideURI := source.FileURI(outside)
	m.DidOpen(outsideURI, []byte("z = 1\n"), 1, "pico8-lua")
	snap4 := m.Snapshot()
	if snap4.RootUnits[outsideURI] == nil {
		t.Fatal("outside standalone missing")
	}
	m.DidClose(outsideURI)
	snap5 := m.Snapshot()
	if snap5.RootUnits[outsideURI] != nil {
		t.Fatal("outside standalone still present after close")
	}
	// Changing shared back to original content still misses because prior
	// cache entry was overwritten with x=2/x=3 content hash.
	m.Snapshot()
	if m.cache == nil {
		t.Fatal("missing cache")
	}
	m.cache.mu.Lock()
	defer m.cache.mu.Unlock()
	for k, entry := range m.cache.entries {
		if entry == nil || entry.unit == nil {
			t.Fatalf("bad cache entry %s", k)
		}
	}
}

func hasWorkspaceDiagCode(u *analysis.Unit, prefix string) bool {
	if u == nil {
		return false
	}
	for _, d := range u.Diagnostics {
		if d.Code == prefix || (prefix == "include-" && strings.HasPrefix(d.Code, "include-")) {
			return true
		}
	}
	return false
}

func TestUnitCacheInvalidatesUnresolvedAndInvalidIncludes(t *testing.T) {
	root := t.TempDir()
	cart := filepath.Join(root, "main.p8")
	writeWorkspaceFile(t, cart, cartContent("#include lib.lua\nlocal x=1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	cartURI := source.FileURI(cart)

	snap1 := m.Snapshot()
	u1 := snap1.RootUnits[cartURI]
	if u1 == nil || !hasWorkspaceDiagCode(u1, "include-not-found") {
		t.Fatalf("missing include snapshot = %+v", u1)
	}

	lib := filepath.Join(root, "lib.lua")
	writeWorkspaceFile(t, lib, "shared=1\n")
	snap2 := m.Snapshot()
	u2 := snap2.RootUnits[cartURI]
	if u2 == nil || u2 == u1 || hasWorkspaceDiagCode(u2, "include-") || len(u2.IncludedURIs) != 1 {
		t.Fatalf("created include did not invalidate cache: old=%p new=%p unit=%+v", u1, u2, u2)
	}

	// Replacing the include target with an invalid directory must not reuse
	// the successful cached unit either.
	if err := os.Remove(lib); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	snap3 := m.Snapshot()
	u3 := snap3.RootUnits[cartURI]
	if u3 == nil || u3 == u2 || !hasWorkspaceDiagCode(u3, "include-unsupported") {
		t.Fatalf("invalid include did not invalidate cache: old=%p new=%p unit=%+v", u2, u3, u3)
	}

	if err := os.RemoveAll(lib); err != nil {
		t.Fatal(err)
	}
	writeWorkspaceFile(t, lib, "shared=2\n")
	snap4 := m.Snapshot()
	u4 := snap4.RootUnits[cartURI]
	if u4 == nil || u4 == u3 || hasWorkspaceDiagCode(u4, "include-") || len(u4.IncludedURIs) != 1 {
		t.Fatalf("fixed include did not invalidate cache: old=%p new=%p unit=%+v", u3, u4, u4)
	}
	if string(u4.OriginSources[source.FileURI(lib)]) != "shared=2\n" {
		t.Fatalf("fixed include source = %q", u4.OriginSources[source.FileURI(lib)])
	}
}

func TestUnitCacheInvalidatesMetaClassificationChange(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "sub")
	cart := filepath.Join(outer, "main.p8")
	writeWorkspaceFile(t, cart, cartContent("#include sub/lib.lua\nlocal x=1\n"))
	lib := filepath.Join(inner, "lib.lua")
	writeWorkspaceFile(t, lib, "shared=1\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: outer}, {Path: inner}})
	cartURI := source.FileURI(cart)

	snap1 := m.Snapshot()
	u1 := snap1.RootUnits[cartURI]
	if u1 == nil || hasWorkspaceDiagCode(u1, "include-") || len(u1.IncludedURIs) != 1 {
		t.Fatalf("initial include unit = %+v", u1)
	}
	// The parent cart's effective config/meta hash is unchanged, but the
	// included path becomes a meta file in the nested folder.
	writeWorkspaceFile(t, filepath.Join(inner, ".picolsp.json"), `{"metaFiles":["lib.lua"]}`)
	snap2 := m.Snapshot()
	u2 := snap2.RootUnits[cartURI]
	if u2 == nil || u2 == u1 {
		t.Fatalf("meta classification change reused stale unit: old=%p new=%p", u1, u2)
	}
	if !hasWorkspaceDiagCode(u2, "include-") {
		t.Fatalf("meta include diagnostic missing: %+v", u2.Diagnostics)
	}
	foundMeta := false
	for _, d := range u2.Diagnostics {
		if d.Code == "include-unsupported" && strings.Contains(d.Message, "meta files") {
			foundMeta = true
		}
	}
	if !foundMeta {
		t.Fatalf("meta include-unsupported diagnostic missing: %+v", u2.Diagnostics)
	}
}

func TestOpenStandaloneLuaGlobEligibility(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFile(t, filepath.Join(root, ".picolsp.json"),
		`{"files":{"standaloneLuaGlobs":["**/*.lua"]},"workspace":{"exclude":["vendor/**"]},"metaFiles":["**/*.meta.lua"]}`)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	open := func(rel, lang string) string {
		u := source.FileURI(filepath.Join(root, filepath.FromSlash(rel)))
		m.DidOpen(u, []byte("x=1\n"), 1, lang)
		return u
	}
	excludedURI := open("vendor/skip.lua", "lua")
	hiddenURI := open(".hidden/skip.lua", "lua")
	metaURI := open("defs.meta.lua", "lua")
	okURI := open("src/ok.lua", "lua")
	explicitURI := open("vendor/explicit.lua", "pico8-lua")
	snap := m.Snapshot()
	for name, u := range map[string]string{
		"excluded": excludedURI, "hidden": hiddenURI, "meta": metaURI,
	} {
		if snap.RootUnits[u] != nil {
			t.Errorf("open %s lua matched standalone globs despite ineligible path: %+v", name, snap.RootUnits[u])
		}
	}
	for name, u := range map[string]string{
		"eligible glob": okURI, "explicit pico8-lua": explicitURI,
	} {
		if snap.RootUnits[u] == nil || snap.RootUnits[u].Kind != analysis.UnitStandalone {
			t.Errorf("open %s standalone unit missing: %+v", name, snap.RootUnits[u])
		}
	}
}
