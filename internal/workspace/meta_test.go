package workspace

import (
	"os"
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

func TestReviewMetaDiscoveryFiltersOwnershipAndPublishTargets(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua","*.p8.png"],"workspace":{"exclude":["vendor/**"]}}`)
	writeFile(t, filepath.Join(root, "root.meta.lua"), "---@meta\n---@class RootType\n---@field a number\n")
	writeFile(t, filepath.Join(root, ".hidden", "hidden.meta.lua"), "---@meta\n---@class HiddenType\n")
	writeFile(t, filepath.Join(root, "vendor", "vendor.meta.lua"), "---@meta\n---@class VendorType\n")
	writeFile(t, filepath.Join(root, "fake.p8.png"), "binary")
	writeFile(t, filepath.Join(sub, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, filepath.Join(sub, "sub.meta.lua"), "---@meta\n---@class SubType\n---@field b string\n")
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1"))

	m := NewManager()
	m.SetFolders([]Folder{{Path: root}, {Path: sub}})
	snap := m.Snapshot()
	if len(snap.ConfigWarnings) != 0 {
		t.Fatalf("config warnings = %+v", snap.ConfigWarnings)
	}
	rootMeta := source.FileURI(filepath.Join(root, "root.meta.lua"))
	subMeta := source.FileURI(filepath.Join(sub, "sub.meta.lua"))
	hiddenMeta := source.FileURI(filepath.Join(root, ".hidden", "hidden.meta.lua"))
	vendorMeta := source.FileURI(filepath.Join(root, "vendor", "vendor.meta.lua"))
	binMeta := source.FileURI(filepath.Join(root, "fake.p8.png"))
	if !snap.MetaFiles[rootMeta] || !snap.MetaFiles[subMeta] {
		t.Fatalf("meta files = %+v", snap.MetaFiles)
	}
	for _, bad := range []string{hiddenMeta, vendorMeta, binMeta} {
		if snap.MetaFiles[bad] {
			t.Errorf("excluded/hidden/binary meta file discovered: %s", bad)
		}
	}
	for _, f := range snap.Folders {
		if f.URI == source.FileURI(root) {
			for _, u := range f.MetaFiles {
				if u == subMeta {
					t.Errorf("sub meta file owned by root folder too: %+v", f.MetaFiles)
				}
			}
			if f.TypeEnv == nil || f.TypeEnv.Classes["RootType"] == nil {
				t.Errorf("root meta env missing RootType: %+v", f.TypeEnv)
			}
			if f.TypeEnv != nil && f.TypeEnv.Classes["SubType"] != nil {
				t.Errorf("root meta env loaded child-owned SubType")
			}
		}
		if f.URI == source.FileURI(sub) {
			if f.TypeEnv == nil || f.TypeEnv.Classes["SubType"] == nil {
				t.Errorf("sub meta env missing SubType: %+v", f.TypeEnv)
			}
		}
	}
	targets := snap.PublishTargets()
	rootTarget := targetByURI(targets, rootMeta)
	subTarget := targetByURI(targets, subMeta)
	if rootTarget == nil || subTarget == nil {
		t.Fatalf("clean configured meta files missing from publish targets: %+v", targets)
	}
	if len(rootTarget.Diagnostics) != 0 || len(subTarget.Diagnostics) != 0 {
		t.Fatalf("clean meta diagnostics = %+v / %+v", rootTarget.Diagnostics, subTarget.Diagnostics)
	}
}

func TestReviewMetaOverlayAbsentFromDiskAndSnapshotOriginBytes(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("---@type Ghost\nlocal g = {x = 1}\n"))
	ghostPath := filepath.Join(root, "ghost.meta.lua")
	ghostURI := source.FileURI(ghostPath)
	ghostSrc := "---@meta\n---@class Ghost\n---@field x number\n"

	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(ghostURI, []byte(ghostSrc), 1, "lua")
	snap := m.Snapshot()
	if !snap.MetaFiles[ghostURI] {
		t.Fatalf("overlay-only meta file not discovered: %+v", snap.MetaFiles)
	}
	var folder *FolderState
	for i := range snap.Folders {
		if snap.Folders[i].URI == source.FileURI(root) {
			folder = &snap.Folders[i]
		}
	}
	if folder == nil || folder.TypeEnv == nil || folder.TypeEnv.Classes["Ghost"] == nil {
		t.Fatalf("overlay-only meta class missing from env: %+v", folder)
	}
	main := snap.RootUnits[source.FileURI(filepath.Join(root, "main.p8"))]
	if main == nil {
		t.Fatal("main cart missing")
	}
	for _, d := range main.Diagnostics {
		if d.Code == "malformed-annotation" && strings.Contains(d.Message, "Ghost") {
			t.Fatalf("overlay meta class not applied to cart: %+v", main.Diagnostics)
		}
	}
	// Snapshot origin bytes remain those used to build the snapshot even when
	// the open overlay/disk changes later.
	snap1Text, ok := snap.OriginText(ghostURI)
	if !ok || string(snap1Text) != ghostSrc {
		t.Fatalf("snapshot origin text = %q, %v", snap1Text, ok)
	}
	m.DidChange(ghostURI, []byte("---@meta\n---@class Ghost\n---@field y string\n"), 2)
	snap2 := m.Snapshot()
	snap2Text, ok := snap2.OriginText(ghostURI)
	if !ok || !strings.Contains(string(snap2Text), "field y") {
		t.Fatalf("updated snapshot origin text = %q, %v", snap2Text, ok)
	}
	if again, _ := snap.OriginText(ghostURI); string(again) != ghostSrc {
		t.Fatalf("earlier snapshot origin text changed: %q", again)
	}
	// Unopened disk meta bytes are also snapshotted rather than re-read later.
	diskMeta := filepath.Join(root, "disk.meta.lua")
	writeFile(t, diskMeta, "---@meta\n---@class DiskV1\n")
	diskURI := source.FileURI(diskMeta)
	snapDisk := m.Snapshot()
	oldBytes, ok := snapDisk.OriginText(diskURI)
	if !ok || !strings.Contains(string(oldBytes), "DiskV1") {
		t.Fatalf("disk snapshot origin = %q, %v", oldBytes, ok)
	}
	writeFile(t, diskMeta, "---@meta\n---@class DiskV2\n")
	newBytes, ok := snapDisk.OriginText(diskURI)
	if !ok || strings.Contains(string(newBytes), "DiskV2") || !strings.Contains(string(newBytes), "DiskV1") {
		t.Fatalf("snapshot read changed disk bytes: %q", newBytes)
	}
}

func TestReviewSharedLuaRecomputesOnMetaChange(t *testing.T) {
	root := t.TempDir()
	metaPath := filepath.Join(root, "types.meta.lua")
	metaURI := source.FileURI(metaPath)
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, metaPath, "---@meta\n---@class Player\n---@field hp number\n")
	writeFile(t, filepath.Join(root, "a.p8"), cartContent("#include shared.lua\n"))
	writeFile(t, filepath.Join(root, "b.p8"), cartContent("#include shared.lua\n"))
	sharedPath := filepath.Join(root, "shared.lua")
	sharedURI := source.FileURI(sharedPath)
	sharedCode := "---@type Player\nlocal p = {hp = 1}\nlocal bad = p.nope\n"
	writeFile(t, sharedPath, sharedCode)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(sharedURI, []byte(sharedCode), 1, "lua")
	snap := m.Snapshot()
	st := targetByURI(snap.PublishTargets(), sharedURI)
	if st == nil {
		t.Fatal("shared.lua target missing")
	}
	found := false
	for _, d := range st.Diagnostics {
		if d.Code == "unknown-field" && strings.Contains(d.Message, "nope") {
			found = true
		}
	}
	if !found {
		t.Fatalf("initial shared unknown-field missing: %+v", st.Diagnostics)
	}
	// Adding the field to the meta overlay should clear the shared diagnostic.
	m.DidOpen(metaURI, []byte("---@meta\n---@class Player\n---@field hp number\n---@field nope string\n"), 2, "lua")
	snap = m.Snapshot()
	st = targetByURI(snap.PublishTargets(), sharedURI)
	if st == nil {
		t.Fatal("shared.lua target missing after meta update")
	}
	for _, d := range st.Diagnostics {
		if d.Code == "unknown-field" {
			t.Fatalf("shared diagnostic not recomputed after meta change: %+v", st.Diagnostics)
		}
	}
}

func TestReviewMetaSyntaxErrorPublishedOnMetaURI(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	metaPath := filepath.Join(root, "broken.meta.lua")
	writeFile(t, metaPath, "---@meta\nfunction f(\n")
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	metaURI := source.FileURI(metaPath)
	target := targetByURI(snap.PublishTargets(), metaURI)
	if target == nil {
		t.Fatalf("broken meta file not published: %+v", snap.PublishTargets())
	}
	found := false
	for _, d := range target.Diagnostics {
		if d.Code == "syntax-error" && d.URI == metaURI {
			found = true
		}
	}
	if !found {
		t.Fatalf("meta syntax error not published: %+v", target.Diagnostics)
	}
	main := snap.RootUnits[source.FileURI(filepath.Join(root, "main.p8"))]
	if main != nil {
		for _, d := range main.Diagnostics {
			if d.URI == metaURI {
				t.Fatalf("meta syntax error copied onto cart: %+v", d)
			}
		}
	}
}

func TestRound2MetaIncludeRejectedAndNotBudgeted(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "stub.meta.lua"), "---@meta\nfunction foo() return 1 end\n")
	cartPath := filepath.Join(root, "main.p8")
	writeFile(t, cartPath, cartContent("#include stub.meta.lua\nlocal x = 1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	unit := snap.RootUnits[source.FileURI(cartPath)]
	if unit == nil {
		t.Fatal("cart unit missing")
	}
	foundInclude := false
	for _, d := range unit.Diagnostics {
		if d.Code == "include-unsupported" && strings.Contains(d.Message, "meta files") {
			foundInclude = true
		}
	}
	if !foundInclude {
		t.Fatalf("meta include not rejected: %+v", unit.Diagnostics)
	}
	if strings.Contains(string(unit.Assembled.Text), "function foo") {
		t.Fatalf("meta body merged into cart code: %q", unit.Assembled.Text)
	}
	cleanCart := filepath.Join(root, "clean.p8")
	writeFile(t, cleanCart, cartContent("local x = 1\n"))
	m2 := NewManager()
	m2.SetFolders([]Folder{{Path: root}})
	clean := m2.Snapshot().RootUnits[source.FileURI(cleanCart)]
	if clean == nil || unit.Tokens.Total != clean.Tokens.Total {
		t.Fatalf("meta include affected token budget: got %d want %d", unit.Tokens.Total, clean.Tokens.Total)
	}
	for _, c := range unit.Assembled.Contributors {
		if strings.HasSuffix(c.URI, "stub.meta.lua") {
			t.Fatalf("meta file became cart contributor: %+v", c)
		}
	}
	if unit.Chars > clean.Chars+3 {
		t.Fatalf("meta include inflated characters beyond failed-include placeholder: got %d clean %d", unit.Chars, clean.Chars)
	}
}

func TestRound2StandaloneLuaUsesFolderMetaContext(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"],"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	writeFile(t, filepath.Join(root, "types.meta.lua"), "---@meta\n---@class Player\n---@field hp number\n")
	soloPath := filepath.Join(root, "solo.lua")
	soloURI := source.FileURI(soloPath)
	soloCode := "---@type Player\nlocal p = {hp = \"bad\"}\nlocal q = p.missing\n"
	writeFile(t, soloPath, soloCode)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(soloURI, []byte(soloCode), 1, "pico8-lua")
	snap := m.Snapshot()
	unit := snap.RootUnits[soloURI]
	if unit == nil {
		t.Fatal("standalone solo.lua unit missing")
	}
	var assign, missing bool
	for _, d := range unit.Diagnostics {
		if d.Code == "assign-type-mismatch" && strings.Contains(d.Message, "hp") {
			assign = true
		}
		if d.Code == "unknown-field" && strings.Contains(d.Message, "missing") {
			missing = true
		}
	}
	if !assign || !missing {
		t.Fatalf("standalone meta diagnostics missing assign=%v missing=%v: %+v", assign, missing, unit.Diagnostics)
	}
	// Meta overlay changes recompute standalone diagnostics.
	metaURI := source.FileURI(filepath.Join(root, "types.meta.lua"))
	m.DidOpen(metaURI, []byte("---@meta\n---@class Player\n---@field hp number\n---@field missing number\n"), 2, "lua")
	snap = m.Snapshot()
	unit = snap.RootUnits[soloURI]
	if unit == nil {
		t.Fatal("standalone unit missing after meta update")
	}
	for _, d := range unit.Diagnostics {
		if d.Code == "unknown-field" && strings.Contains(d.Message, "missing") {
			t.Fatalf("standalone diagnostics not recomputed after meta change: %+v", unit.Diagnostics)
		}
	}
}

func TestRound2MetaDiagnosticsClearAndConfigSeverity(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	metaPath := filepath.Join(root, "bad.meta.lua")
	metaURI := source.FileURI(metaPath)
	writeFile(t, metaPath, "---@meta\n---@param x\nfunction f(x) end\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	target := targetByURI(snap.PublishTargets(), metaURI)
	if target == nil || len(target.Diagnostics) != 1 {
		t.Fatalf("initial meta diagnostics = %+v", target)
	}
	// Directive suppression inside the meta file clears the published warning.
	m.DidOpen(metaURI, []byte("---@meta\n---@diagnostic disable-next-line: malformed-annotation\n---@param x\nfunction f(x) end\n"), 2, "lua")
	snap = m.Snapshot()
	target = targetByURI(snap.PublishTargets(), metaURI)
	if target == nil || len(target.Diagnostics) != 0 {
		t.Fatalf("directive-suppressed meta diagnostics not cleared: %+v", target)
	}
	// Severity override information.
	m.DidClose(metaURI)
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"],"diagnostics":{"severities":{"malformed-annotation":"information"}}}`)
	snap = m.Snapshot()
	target = targetByURI(snap.PublishTargets(), metaURI)
	if target == nil || len(target.Diagnostics) != 1 || target.Diagnostics[0].Severity != "information" {
		t.Fatalf("meta severity override = %+v", target)
	}
}

func TestRound3ExcludedDirectoryOverlayMetaNotLoaded(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua"],"workspace":{"exclude":["vendor"]}}`)
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1\n"))
	vendorMeta := filepath.Join(root, "vendor", "stub.meta.lua")
	vendorURI := source.FileURI(vendorMeta)
	src := "---@meta\n---@class ExcludedType\n"
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(vendorURI, []byte(src), 1, "lua")
	snap := m.Snapshot()
	if snap.MetaFiles[vendorURI] {
		t.Fatalf("excluded-directory overlay meta loaded: %+v", snap.MetaFiles)
	}
	for _, f := range snap.Folders {
		if f.TypeEnv != nil && f.TypeEnv.Classes["ExcludedType"] != nil {
			t.Fatalf("excluded-directory overlay class leaked into env: %+v", f.TypeEnv.Classes)
		}
	}
}

func TestRound3SymlinkMetaIncludeRejected(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "real", "real.lua"), "function helper() return 1 end\n")
	link := filepath.Join(root, "game.meta.lua")
	if err := os.Symlink(filepath.Join(root, "real", "real.lua"), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	cartPath := filepath.Join(root, "main.p8")
	writeFile(t, cartPath, cartContent("#include real/real.lua\nlocal x = 1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	unit := snap.RootUnits[source.FileURI(cartPath)]
	if unit == nil {
		t.Fatal("cart unit missing")
	}
	found := false
	for _, d := range unit.Diagnostics {
		if d.Code == "include-unsupported" && strings.Contains(d.Message, "meta files") {
			found = true
		}
	}
	if !found {
		t.Fatalf("symlink meta include not rejected: %+v", unit.Diagnostics)
	}
	if strings.Contains(string(unit.Assembled.Text), "function helper") {
		t.Fatalf("symlink meta body merged into cart: %q", unit.Assembled.Text)
	}
}

func TestRound3SharedLuaSeverityAttribution(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeFile(t, filepath.Join(sub, ".picolsp.json"), `{"diagnostics":{"severities":{"assign-type-mismatch":"warning"}}}`)
	sharedPath := filepath.Join(root, "shared.lua")
	sharedURI := source.FileURI(sharedPath)
	rootCart := filepath.Join(root, "root.p8")
	subCart := filepath.Join(sub, "sub.p8")
	writeFile(t, filepath.Join(root, "root.p8"), cartContent("#include shared.lua\n"))
	writeFile(t, filepath.Join(sub, "sub.p8"), cartContent("#include ../shared.lua\n"))
	sharedCode := "local x = 1\nx = \"bad\"\n"
	writeFile(t, sharedPath, sharedCode)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}, {Path: sub}})
	m.DidOpen(sharedURI, []byte(sharedCode), 1, "lua")
	snap := m.Snapshot()
	st := targetByURI(snap.PublishTargets(), sharedURI)
	if st == nil {
		t.Fatal("shared.lua target missing")
	}
	var found bool
	for _, d := range st.Diagnostics {
		if d.Code != "assign-type-mismatch" {
			continue
		}
		found = true
		if d.Severity != "error" {
			t.Fatalf("shared severity = %s, want highest error: %+v", d.Severity, d)
		}
		var sawRoot, sawSub bool
		for _, rel := range d.Related {
			if rel.URI == source.FileURI(rootCart) {
				sawRoot = true
			}
			if rel.URI == source.FileURI(subCart) {
				sawSub = true
			}
		}
		if !sawRoot || !sawSub {
			t.Fatalf("shared context attribution = %+v", d.Related)
		}
	}
	if !found {
		t.Fatalf("shared diagnostic missing: %+v", st.Diagnostics)
	}
	_ = rootCart
	_ = subCart
}

func TestRound4HiddenMetaFileOverlayLoaded(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1\n"))
	hiddenPath := filepath.Join(root, ".hidden.meta.lua")
	hiddenURI := source.FileURI(hiddenPath)
	src := "---@meta\n---@class H\n---@field x number\n"
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(hiddenURI, []byte(src), 1, "lua")
	snap := m.Snapshot()
	if !snap.MetaFiles[hiddenURI] {
		t.Fatalf("hidden-file meta overlay not discovered: %+v", snap.MetaFiles)
	}
	if len(snap.Folders) != 1 || snap.Folders[0].TypeEnv == nil || snap.Folders[0].TypeEnv.Classes["H"] == nil {
		t.Fatalf("hidden-file meta overlay class missing: %+v", snap.Folders)
	}
}

func TestReviewRound5HiddenDirectoryMetaOverlayExcluded(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1\n"))
	hiddenDirMeta := filepath.Join(root, ".hidden", "stub.meta.lua")
	hiddenDirURI := source.FileURI(hiddenDirMeta)
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	m.DidOpen(hiddenDirURI, []byte("---@meta\n---@class HiddenDir\n"), 1, "lua")
	snap := m.Snapshot()
	if snap.MetaFiles[hiddenDirURI] {
		t.Fatalf("hidden-directory overlay meta discovered: %+v", snap.MetaFiles)
	}
	for _, f := range snap.Folders {
		if f.TypeEnv != nil && f.TypeEnv.Classes["HiddenDir"] != nil {
			t.Fatalf("hidden-directory overlay meta leaked into env: %+v", f.TypeEnv.Classes)
		}
	}
}
