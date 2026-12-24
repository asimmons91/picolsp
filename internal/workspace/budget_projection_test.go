package workspace

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestSnapshotRootResolverCaseFoldLookup(t *testing.T) {
	root := t.TempDir()
	actual := canonicalFolderPath(filepath.Join(root, "lib.lua"))
	res := &snapshotRootResolver{
		files: map[string][]byte{actual: []byte("x")},
		uris:  map[string]string{actual: source.FileURI(actual)},
	}
	other := filepath.Join(root, "Lib.lua")
	if _, _, ok := res.lookupFold(other, false); ok {
		t.Fatal("case-sensitive lookup matched a differently-cased key")
	}
	key, data, ok := res.lookupFold(other, true)
	if !ok || key != actual || string(data) != "x" {
		t.Fatalf("case-folded lookup = %q %q %v", key, data, ok)
	}
}

func TestHypotheticalCharCountsUsesSnapshotBytesOnly(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "main.p8")
	writeFile(t, cartPath, cartContent("#include late.lua\nlocal x=1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	cartURI := source.FileURI(cartPath)
	formatted := []byte(cartContent("#include late.lua\nlocal x=1\n"))
	before := snap.HypotheticalCharCounts(cartURI, formatted)
	if len(before) != 1 {
		t.Fatalf("projections = %+v", before)
	}
	// A file created on disk after the snapshot must not affect reassembly.
	writeFile(t, filepath.Join(root, "late.lua"), strings.Repeat("a", 70000))
	after := snap.HypotheticalCharCounts(cartURI, formatted)
	if len(after) != 1 || after[0].BeforeChars != after[0].AfterChars {
		t.Fatalf("post-snapshot file leaked into projection: before=%+v after=%+v", before, after)
	}
}

func TestHypotheticalCharCountsRootIncludeAndShared(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "main.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeFile(t, cartPath, cartContent("#include lib.lua\nlocal x=1\n"))
	writeFile(t, libPath, "local y=2\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)

	projs := snap.HypotheticalCharCounts(cartURI, []byte(cartContent("#include lib.lua\nlocal x = 1\n")))
	if len(projs) != 1 || projs[0].RootURI != cartURI {
		t.Fatalf("cart projections = %+v", projs)
	}
	if projs[0].AfterChars <= projs[0].BeforeChars {
		t.Fatalf("cart projection chars = %+v", projs[0])
	}
	if projs[0].Limit <= 0 {
		t.Fatalf("limit = %d", projs[0].Limit)
	}

	projs = snap.HypotheticalCharCounts(libURI, []byte("local y = 2\n"))
	if len(projs) != 1 || projs[0].RootURI != cartURI {
		t.Fatalf("included projections = %+v", projs)
	}
	if projs[0].AfterChars <= projs[0].BeforeChars {
		t.Fatalf("included projection chars = %+v", projs[0])
	}

	// Open overlay for the include is used by the snapshot, not disk bytes.
	m.DidOpen(libURI, []byte("local y = 3\n"), 1, "lua")
	snap = m.Snapshot()
	projs = snap.HypotheticalCharCounts(libURI, []byte("local y = 4\n"))
	if len(projs) != 1 || projs[0].AfterChars != projs[0].BeforeChars {
		t.Fatalf("overlay projection = %+v", projs)
	}
}

func TestHypotheticalCharCountsIgnoresBOMTokens(t *testing.T) {
	root := t.TempDir()
	bom := "\xef\xbb\xbf"
	lib := filepath.Join(root, "lib.lua")
	writeFile(t, lib, bom+"local y=2\n")
	cart := filepath.Join(root, "main.p8")
	cartText := cartContent("#include lib.lua\nlocal x=1\n")
	writeFile(t, cart, cartText)
	solo := filepath.Join(root, "solo.lua")
	soloText := bom + "local z=1\n"
	writeFile(t, solo, soloText)

	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(source.FileURI(solo), []byte(soloText), 1, "pico8-lua")
	snap := m.Snapshot()

	cartURI := source.FileURI(cart)
	projs := snap.HypotheticalCharCounts(cartURI, []byte(cartText))
	if len(projs) != 1 || projs[0].AfterTokens != projs[0].BeforeTokens {
		t.Fatalf("cart BOM token projection = %+v, want unchanged tokens", projs)
	}
	soloURI := source.FileURI(solo)
	projs = snap.HypotheticalCharCounts(soloURI, []byte(soloText))
	if len(projs) != 1 || projs[0].AfterTokens != projs[0].BeforeTokens {
		t.Fatalf("standalone BOM token projection = %+v, want unchanged tokens", projs)
	}
}
