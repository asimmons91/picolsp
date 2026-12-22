package workspace

import (
	"path/filepath"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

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
