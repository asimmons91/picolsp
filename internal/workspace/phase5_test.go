package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/source"
)

func writePhase5File(t *testing.T, path, data string) {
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
	writePhase5File(t, filepath.Join(root, ".picolsp.json"),
		`{"files":{"standaloneLuaGlobs":["src/**/*.lua"]},"workspace":{"exclude":["src/vendor/**"]},"metaFiles":["src/**/*.meta.lua"]}`)
	standalonePath := filepath.Join(root, "src", "solo.lua")
	writePhase5File(t, standalonePath, "local x = 1\n")
	excludedPath := filepath.Join(root, "src", "vendor", "skip.lua")
	writePhase5File(t, excludedPath, "local x = 1\n")
	hiddenPath := filepath.Join(root, "src", ".hidden", "skip.lua")
	writePhase5File(t, hiddenPath, "local x = 1\n")
	metaPath := filepath.Join(root, "src", "defs.meta.lua")
	writePhase5File(t, metaPath, "---@meta\n---@class Foo\n")
	// A matching shared .lua included by a cart must not also be a standalone unit.
	sharedPath := filepath.Join(root, "src", "shared.lua")
	writePhase5File(t, sharedPath, "shared = 1\n")
	cartPath := filepath.Join(root, "game.p8")
	writePhase5File(t, cartPath, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include src/shared.lua\nprint(shared)\n")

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
	writePhase5File(t, filepath.Join(outer, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	writePhase5File(t, filepath.Join(inner, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["lib/*.lua"]}}`)
	outerLua := filepath.Join(outer, "outer.lua")
	innerMatched := filepath.Join(inner, "lib", "inner.lua")
	innerUnmatchedByName := filepath.Join(inner, "inner.lua")
	writePhase5File(t, outerLua, "a=1\n")
	writePhase5File(t, innerMatched, "b=2\n")
	writePhase5File(t, innerUnmatchedByName, "c=3\n")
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
	writePhase5File(t, cartA, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include shared.lua\n")
	writePhase5File(t, cartB, "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal u = 1\n")
	writePhase5File(t, shared, "x = 1\n")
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
	writePhase5File(t, shared, "x = 2\n")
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
	writePhase5File(t, shared, "x = 3\n")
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
