package refactor_test

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/refactor"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func setupLargeWorkspace(b *testing.B) (*workspace.Manager, *workspace.Snapshot, string, string) {
	b.Helper()
	root := b.TempDir()
	files := map[string]string{}
	libNames := make([]string, 5)
	for i := 0; i < 5; i++ {
		name := fmt.Sprintf("lib/shared%d.lua", i)
		libNames[i] = name
		var sb strings.Builder
		for j := 0; j < 120; j++ {
			fmt.Fprintf(&sb, "shared_%d_%d = %d\n", i, j, j)
		}
		files[name] = sb.String()
	}
	const carts = 60
	for c := 0; c < carts; c++ {
		var code strings.Builder
		for _, name := range libNames {
			fmt.Fprintf(&code, "#include %s\n", name)
		}
		for j := 0; j < 80; j++ {
			fmt.Fprintf(&code, "local v%d = shared_0_%d + shared_1_%d\n", j, j, j)
		}
		fmt.Fprintf(&code, "function cart_%d_fn(x)\n\treturn x + shared_2_1\nend\n", c)
		files[fmt.Sprintf("cart_%02d.p8", c)] = "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code.String()
	}
	for rel, data := range files {
		writeFile(b, filepath.Join(root, rel), data)
	}
	m := workspace.NewManager()
	m.SetFolders([]workspace.Folder{{Path: root}})
	snap := m.Snapshot()
	if snap == nil || snap.Index == nil {
		b.Fatal("failed to build benchmark workspace")
	}
	libURI := source.FileURI(filepath.Join(root, "lib/shared0.lua"))
	libText, _ := snap.OriginText(libURI)
	symOff := strings.Index(string(libText), "shared_0_1")
	return m, snap, libURI, strconv.Itoa(symOff)
}

func BenchmarkPhase5SnapshotIndexBuild(b *testing.B) {
	m, _, _, _ := setupLargeWorkspace(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snap := m.Snapshot()
		if snap == nil || snap.Index == nil {
			b.Fatal("nil snapshot")
		}
	}
}

func BenchmarkPhase5References(b *testing.B) {
	_, snap, libURI, offStr := setupLargeWorkspace(b)
	off, _ := strconv.Atoi(offStr)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		locs := snap.Index.References(libURI, off, true)
		if len(locs) == 0 {
			b.Fatal("missing references")
		}
	}
}

func BenchmarkPhase5RenamePlan(b *testing.B) {
	_, snap, libURI, offStr := setupLargeWorkspace(b)
	off, _ := strconv.Atoi(offStr)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		edits, err := refactor.PlanRename(snap.Index, libURI, off, "renamed_shared_0_1")
		if err != nil || len(edits) == 0 {
			b.Fatalf("PlanRename: %v %v", edits, err)
		}
	}
}

func BenchmarkPhase5WorkspaceSymbols(b *testing.B) {
	_, snap, _, _ := setupLargeWorkspace(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		syms := snap.Index.WorkspaceSymbols("shared_")
		if len(syms) == 0 {
			b.Fatal("missing workspace symbols")
		}
	}
}

func BenchmarkPhase5IncrementalSingleCartEdit(b *testing.B) {
	m, _, _, _ := setupLargeWorkspace(b)
	root := m.Folders()[0].Path
	cartPath := filepath.Join(root, "cart_00.p8")
	cartURI := source.FileURI(cartPath)
	original := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = 1\n"
	m.DidOpen(cartURI, []byte(original), 1, "pico8")
	if snap := m.Snapshot(); snap == nil {
		b.Fatal("initial snapshot failed")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		version := i + 2
		text := fmt.Sprintf("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal x = %d\n", version)
		m.DidChange(cartURI, []byte(text), version)
		if snap := m.Snapshot(); snap == nil {
			b.Fatal("snapshot failed")
		}
	}
}
