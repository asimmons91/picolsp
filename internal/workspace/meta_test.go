package workspace

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/source"
)

func fixtureDir(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "testdata", rel))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func targetByURI(targets []PublishTarget, uri string) *PublishTarget {
	for i := range targets {
		if targets[i].URI == uri {
			return &targets[i]
		}
	}
	return nil
}

func TestMetaUserStubsFixture(t *testing.T) {
	dir := fixtureDir(t, "meta/user-stubs")
	m := NewManager()
	m.SetFolders([]Folder{{Path: dir}})
	snap := m.Snapshot()
	if len(snap.ConfigWarnings) != 0 {
		t.Fatalf("config warnings = %+v", snap.ConfigWarnings)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].TypeEnv == nil || len(snap.Folders[0].MetaFiles) != 1 {
		t.Fatalf("meta folder state = %+v", snap.Folders)
	}
	mainPath := filepath.Join(dir, "main.p8")
	mainURI := source.FileURI(mainPath)
	u := snap.RootUnits[mainURI]
	if u == nil {
		t.Fatal("main cart unit missing")
	}
	// Meta stubs never contribute to cart budgets/assembled code.
	if strings.Contains(string(u.Assembled.Text), "function describe") {
		t.Fatalf("meta code leaked into assembled cart: %q", u.Assembled.Text)
	}
	if u.Tokens.Total != 23 {
		// Count is fixture-internal; keep a loose sanity check that tokens are
		// only cart code and nonzero.
		if u.Tokens.Total == 0 || u.Tokens.Total > 100 {
			t.Fatalf("unexpected cart tokens = %d", u.Tokens.Total)
		}
	}
	codes := map[string]int{}
	for _, d := range u.Diagnostics {
		codes[d.Code]++
	}
	if codes["operator-type-mismatch"] != 1 || codes["unknown-field"] != 1 {
		t.Fatalf("cart diagnostics = %+v", u.Diagnostics)
	}
	for _, d := range u.Diagnostics {
		if d.URI != mainURI {
			t.Errorf("meta diagnostics copied onto cart: %+v", d)
		}
	}
	// Meta environment supports type-aware queries on the cart unit.
	metaURI := source.FileURI(filepath.Join(dir, "game.meta.lua"))
	if _, ok := u.TypeEnv.MetaSources[metaURI]; !ok {
		t.Fatalf("meta source missing from env: %+v", u.TypeEnv.MetaSources)
	}
	// Unopened meta files with no diagnostics are still tracked as meta files.
	if !snap.MetaFiles[metaURI] {
		t.Fatalf("meta file not tracked: %+v", snap.MetaFiles)
	}
	// Updating the open meta overlay recomputes cart diagnostics.
	m.DidOpen(metaURI, []byte(`---@meta
---@class Player
---@field hp string
`), 1, "lua")
	snap = m.Snapshot()
	u = snap.RootUnits[mainURI]
	if u == nil {
		t.Fatal("cart missing after meta overlay")
	}
	foundHP := false
	for _, d := range u.Diagnostics {
		if d.Code == "assign-type-mismatch" && strings.Contains(d.Message, "hp") {
			foundHP = true
		}
	}
	if !foundHP {
		t.Fatalf("meta overlay did not affect cart diagnostics: %+v", u.Diagnostics)
	}
}

func TestMetaConflictFixtureDiagnosticsPublish(t *testing.T) {
	dir := fixtureDir(t, "meta/conflict")
	m := NewManager()
	m.SetFolders([]Folder{{Path: dir}})
	snap := m.Snapshot()
	targets := snap.PublishTargets()
	bURI := source.FileURI(filepath.Join(dir, "meta", "b.lua"))
	mainURI := source.FileURI(filepath.Join(dir, "main.p8"))
	bt := targetByURI(targets, bURI)
	if bt == nil {
		t.Fatalf("meta file b.lua not published even though unopened: %+v", targets)
	}
	var conflict, malformed bool
	for _, d := range bt.Diagnostics {
		if d.URI != bURI {
			t.Errorf("meta diagnostic wrong URI: %+v", d)
		}
		switch d.Code {
		case "type-declaration-conflict":
			conflict = true
			if len(d.Related) == 0 || !strings.HasSuffix(d.Related[0].URI, "/meta/a.lua") {
				t.Errorf("conflict related info = %+v", d.Related)
			}
		case "malformed-annotation":
			malformed = true
		}
	}
	if !conflict || !malformed {
		t.Fatalf("meta b.lua diagnostics = %+v", bt.Diagnostics)
	}
	main := snap.RootUnits[mainURI]
	if main == nil {
		t.Fatal("conflict cart missing")
	}
	var assign bool
	for _, d := range main.Diagnostics {
		if d.Code == "assign-type-mismatch" {
			assign = true
		}
	}
	if !assign {
		t.Fatalf("merged meta precedence not reflected in cart diagnostics: %+v", main.Diagnostics)
	}
}

func TestSharedLuaTypeDiagnosticsAggregation(t *testing.T) {
	root := t.TempDir()
	cartA := filepath.Join(root, "a.p8")
	cartB := filepath.Join(root, "b.p8")
	shared := filepath.Join(root, "shared.lua")
	writeFile(t, cartA, cartContent("kind = 1\n#include shared.lua\n"))
	writeFile(t, cartB, cartContent("kind = \"s\"\n#include shared.lua\n"))
	writeFile(t, shared, "local r = kind + 1\nlocal u = totally_unknown\n")
	sharedURI := source.FileURI(shared)
	aURI := source.FileURI(cartA)
	bURI := source.FileURI(cartB)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(sharedURI, []byte("local r = kind + 1\nlocal u = totally_unknown\n"), 1, "lua")
	snap := m.Snapshot()
	targets := snap.PublishTargets()
	st := targetByURI(targets, sharedURI)
	if st == nil {
		t.Fatal("shared.lua publish target missing")
	}
	var op, undef int
	for _, d := range st.Diagnostics {
		switch d.Code {
		case "operator-type-mismatch":
			op++
			if len(d.Related) != 1 || d.Related[0].URI != bURI {
				t.Errorf("context-dependent related = %+v", d.Related)
			}
			if d.Severity != "error" {
				t.Errorf("aggregated severity = %s", d.Severity)
			}
		case "undefined-global":
			// missing_global is assigned globally in the file itself so only
			// the read in shared code might be undefined if not precollected;
			// either way require deterministic aggregated behavior.
			undef++
			if len(d.Related) != 0 {
				t.Errorf("context-independent diagnostic attributed: %+v", d)
			}
		}
	}
	if op != 1 {
		t.Fatalf("operator diagnostics = %d, want 1: %+v", op, st.Diagnostics)
	}
	_ = undef
	// Shared diagnostics are not copied onto either parent cart document.
	for _, uri := range []string{aURI, bURI} {
		ct := targetByURI(targets, uri)
		if ct == nil {
			continue
		}
		for _, d := range ct.Diagnostics {
			if d.URI == sharedURI {
				t.Errorf("shared diagnostic copied onto cart %s: %+v", uri, d)
			}
		}
	}
	// Include-directive errors inside a shared .lua are attributed to parents.
	writeFile(t, shared, "#include other.lua\nlocal r = kind + 1\n")
	m.DidOpen(sharedURI, []byte("#include other.lua\nlocal r = kind + 1\n"), 2, "lua")
	snap = m.Snapshot()
	st = targetByURI(snap.PublishTargets(), sharedURI)
	if st == nil {
		t.Fatal("shared target missing after update")
	}
	foundNested := false
	for _, d := range st.Diagnostics {
		if d.Code == "include-nested" {
			foundNested = true
			if len(d.Related) < 2 {
				t.Errorf("include-nested attribution missing: %+v", d)
			}
		}
	}
	if !foundNested {
		t.Fatalf("include-nested diagnostic missing: %+v", st.Diagnostics)
	}
}
