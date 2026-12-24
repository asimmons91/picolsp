package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cartContent(code string) string {
	return "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code
}

func TestDiscoveryExcludesHiddenSymlinksNestedRoots(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1"))
	writeFile(t, filepath.Join(root, "vendor", "skip.p8"), cartContent("b=2"))
	writeFile(t, filepath.Join(root, ".hidden", "skip.p8"), cartContent("c=3"))
	writeFile(t, filepath.Join(root, "sub", "child.p8"), cartContent("d=4"))
	writeFile(t, filepath.Join(root, "notes.lua"), "x=1")
	sub := filepath.Join(root, "sub")
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte(`{"workspace":{"exclude":["vendor/**"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Symlinked directory is not traversed.
	link := filepath.Join(root, "linkdir")
	if err := os.Symlink(sub, link); err == nil {
		defer os.Remove(link)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}, {Path: sub}})
	snap := m.Snapshot()
	if len(snap.ConfigWarnings) != 0 {
		t.Fatalf("config warnings = %+v", snap.ConfigWarnings)
	}
	var roots []string
	for uri := range snap.RootUnits {
		if p, ok := source.URIToPath(uri); ok {
			rel, _ := filepath.Rel(root, p)
			roots = append(roots, filepath.ToSlash(rel))
		}
	}
	got := strings.Join(roots, ",")
	if !strings.Contains(got, "main.p8") || !strings.Contains(got, "sub/child.p8") {
		t.Fatalf("discovered roots = %v", roots)
	}
	for _, bad := range []string{"vendor/skip.p8", ".hidden/skip.p8", "linkdir/child.p8"} {
		if strings.Contains(got, bad) {
			t.Errorf("discovered excluded/hidden/symlink path %q in %v", bad, roots)
		}
	}
	if len(snap.Folders) != 2 {
		t.Fatalf("folders = %+v", snap.Folders)
	}
}

func TestNestedRootOwnershipConfig(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	writeFile(t, filepath.Join(sub, "child.p8"), cartContent("a=1"))
	// Parent excludes sub/** but child folder owns the file and has no excludes.
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte(`{"workspace":{"exclude":["sub/**"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, ".picolsp.json"), []byte(`{"budget":{"warningThreshold":42}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}, {Path: sub}})
	snap := m.Snapshot()
	childPath := filepath.Join(sub, "child.p8")
	uri := source.FileURI(childPath)
	u := snap.RootUnits[uri]
	if u == nil {
		t.Fatalf("child cart missing; roots=%v", snap.RootUnits)
	}
	if u.Config.Budget.WarningThreshold != 42 {
		t.Fatalf("child config threshold = %d, want deepest folder 42", u.Config.Budget.WarningThreshold)
	}
}

func TestOverlaysIncludesStandaloneAndPublishTargets(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	standalonePath := filepath.Join(root, "solo.lua")
	inertPath := filepath.Join(root, "inert.lua")
	writeFile(t, cartPath, cartContent("#include lib.lua\na=1"))
	writeFile(t, libPath, "function lib() return 1 end\n")
	writeFile(t, inertPath, "x=1\n")
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte(`{"files":{"standaloneLuaGlobs":["solo.lua","lib.lua"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	// Open included lib with an unsaved overlay; parent cart must use it.
	libURI := source.FileURI(libPath)
	m.DidOpen(libURI, []byte("function lib() return 123 end\n"), 1, "lua")
	// Standalone opt-in by glob.
	soloURI := source.FileURI(standalonePath)
	m.DidOpen(soloURI, []byte("print(1)\n"), 1, "lua")
	// Explicit pico8-lua language ID opts in another file.
	inertURI := source.FileURI(inertPath)
	m.DidOpen(inertURI, []byte("print(2)\n"), 1, "pico8-lua")
	// Binary cart open.
	binPath := filepath.Join(root, "main.p8.png")
	binURI := source.FileURI(binPath)
	m.DidOpen(binURI, []byte("\x89PNG"), 1, "pico8")
	snap := m.Snapshot()
	cartURI := source.FileURI(cartPath)
	u := snap.RootUnits[cartURI]
	if u == nil {
		t.Fatal("cart unit missing")
	}
	if !strings.Contains(string(u.Assembled.Text), "return 123") {
		t.Fatalf("overlay not used in cart assembly: %q", u.Assembled.Text)
	}
	if parents := snap.IncludedParents[libURI]; len(parents) != 1 || parents[0].RootURI != cartURI {
		t.Fatalf("included parents = %+v", parents)
	}
	if snap.RootUnits[soloURI] == nil || snap.RootUnits[soloURI].Kind != analysis.UnitStandalone {
		t.Fatalf("glob standalone unit missing")
	}
	if snap.RootUnits[inertURI] == nil || snap.RootUnits[inertURI].Kind != analysis.UnitStandalone {
		t.Fatalf("pico8-lua standalone unit missing")
	}
	un := snap.RootUnits[binURI]
	if un == nil || un.Kind != analysis.UnitUnsupported || len(un.Diagnostics) != 1 || un.Diagnostics[0].Code != "unsupported-cart-format" {
		t.Fatalf("binary unit = %+v", un)
	}
	// Included lib gets no standalone unit even if its name matched globs.
	if _, exists := snap.RootUnits[libURI]; exists {
		t.Fatalf("included lua also got root unit")
	}
	targets := snap.PublishTargets()
	byURI := map[string]PublishTarget{}
	for _, tg := range targets {
		byURI[tg.URI] = tg
	}
	if _, ok := byURI[libURI]; !ok {
		t.Fatalf("missing publish target for open included lua: %+v", targets)
	}
	if byURI[soloURI].Version != 1 || !byURI[soloURI].HasVersion {
		t.Fatalf("standalone version = %+v", byURI[soloURI])
	}
	// Add a standalone file matching glob without open? Discovery only .p8; inert non-glob open gets empty target.
	inert2 := filepath.Join(root, "other.lua")
	inert2URI := source.FileURI(inert2)
	m.DidOpen(inert2URI, []byte("\x00"), 1, "lua")
	snap = m.Snapshot()
	if snap.RootUnits[inert2URI] != nil {
		t.Fatal("inert lua should not have a unit")
	}
	foundEmpty := false
	for _, tg := range snap.PublishTargets() {
		if tg.URI == inert2URI && len(tg.Diagnostics) == 0 {
			foundEmpty = true
		}
	}
	if !foundEmpty {
		t.Fatal("inert open document should be a publish target with no diagnostics")
	}
	// Closing standalone clears unit/target for it.
	m.DidClose(soloURI)
	m.DidClose(binURI)
	m.DidClose(inertURI)
	m.DidClose(inert2URI)
	snap = m.Snapshot()
	if snap.RootUnits[soloURI] != nil || snap.RootUnits[binURI] != nil {
		t.Fatal("closed standalone/binary unit still present")
	}
}

func TestConfigWarningsInvalidFileAndSettings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1"))
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	folderURI := source.FileURI(root)
	m.SetFolders([]Folder{{Path: root}})
	badSettings := configLayerWithWarning(t, `{"budget":{"warningThreshold":0},"foo":1}`)
	m.SetFolderSettings(folderURI, badSettings)
	snap := m.Snapshot()
	if len(snap.ConfigWarnings) < 2 {
		t.Fatalf("config warnings = %+v", snap.ConfigWarnings)
	}
	joined := ""
	for _, w := range snap.ConfigWarnings {
		joined += w.Message + "\n"
	}
	if !strings.Contains(joined, ".picolsp.json") || !strings.Contains(joined, "budget.warningThreshold") || !strings.Contains(joined, `unknown configuration key "foo"`) {
		t.Fatalf("warnings = %s", joined)
	}
	u := snap.RootUnits[source.FileURI(filepath.Join(root, "main.p8"))]
	if u == nil || u.Config.Budget.WarningThreshold != 90 {
		t.Fatalf("fallback config unit = %+v", u)
	}
}

func configLayerWithWarning(t *testing.T, raw string) config.Layer {
	t.Helper()
	layer, err := config.ParseJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return layer
}

func TestIncludedP8RootMergesParentAndOwnDiagnostics(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "base.p8")
	inc := filepath.Join(root, "inc.p8")
	writeFile(t, base, cartContent("#include inc.p8\nb=2"))
	// inc.p8 has a missing include in its own root unit; when included it is
	// scanned as non-recursive included content and gets include-nested.
	writeFile(t, inc, cartContent("#include missing.lua\na=1\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	incURI := source.FileURI(inc)
	targets := snap.PublishTargets()
	var incTarget *PublishTarget
	for i := range targets {
		if targets[i].URI == incURI {
			incTarget = &targets[i]
		}
	}
	if incTarget == nil {
		t.Fatalf("included .p8 root target missing: %+v", targets)
	}
	codes := map[string]bool{}
	for _, d := range incTarget.Diagnostics {
		if d.URI != incURI {
			t.Errorf("target diagnostic anchored at %s, want %s", d.URI, incURI)
		}
		codes[d.Code] = true
	}
	if !codes["include-not-found"] || !codes["include-nested"] {
		t.Fatalf("included .p8 target diagnostics = %+v", incTarget.Diagnostics)
	}
	// Sorted by span after merging.
	for i := 1; i < len(incTarget.Diagnostics); i++ {
		if incTarget.Diagnostics[i-1].Span.Start > incTarget.Diagnostics[i].Span.Start {
			t.Fatalf("diagnostics not sorted: %+v", incTarget.Diagnostics)
		}
	}
}

func TestStandaloneIncludeKeepsBothOpenStandaloneRoots(t *testing.T) {
	root := t.TempDir()
	childPath := filepath.Join(root, "a.lua")
	parentPath := filepath.Join(root, "z.lua")
	writeFile(t, parentPath, "#include a.lua\nx=1\n")
	writeFile(t, childPath, "y=2\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	childURI := source.FileURI(childPath)
	parentURI := source.FileURI(parentPath)
	m.DidOpen(childURI, []byte("y=2\n"), 1, "pico8-lua")
	m.DidOpen(parentURI, []byte("#include a.lua\nx=1\n"), 1, "pico8-lua")
	snap := m.Snapshot()
	// Per the assembly specification, only cart inclusion suppresses a standalone unit;
	// standalone-to-standalone includes keep both open documents as roots and
	// also record the parent context.
	if snap.RootUnits[parentURI] == nil || snap.RootUnits[childURI] == nil {
		t.Fatalf("standalone roots missing: %+v", snap.RootUnits)
	}
	parents := snap.IncludedParents[childURI]
	if len(parents) != 1 || parents[0].RootURI != parentURI {
		t.Fatalf("included parents = %+v", parents)
	}
	var childTarget *PublishTarget
	for _, tg := range snap.PublishTargets() {
		if tg.URI == childURI {
			tg := tg
			childTarget = &tg
		}
	}
	if childTarget == nil || !childTarget.HasVersion || childTarget.Version != 1 {
		t.Fatalf("included lua publish target = %+v", childTarget)
	}
	if _, title, ok := snap.RootUnits[parentURI].IncludedFileLens(childURI); !ok || !strings.Contains(title, "this file: 3 tokens / 7 chars") {
		t.Fatalf("standalone included lens = %q ok=%v", title, ok)
	}
}

func TestFolderURISettingsNormalizeAndCaseDistinctFolders(t *testing.T) {
	root := t.TempDir()
	upper := filepath.Join(root, "App")
	lower := filepath.Join(root, "app")
	writeFile(t, filepath.Join(upper, "a.p8"), cartContent("a=1"))
	writeFile(t, filepath.Join(lower, "b.p8"), cartContent("b=2"))
	m := NewManager()
	// Raw/noncanonical URI plus a distinct case-sensitive folder must both survive.
	rawUpperURI := source.FileURI(upper) + "/"
	lowerURI := source.FileURI(lower)
	m.SetFolders([]Folder{{URI: rawUpperURI, Path: upper}, {URI: lowerURI, Path: lower}})
	// Use a real parsed setting layer.
	layer, err := config.ParseJSON([]byte(`{"budget":{"warningThreshold":42}}`))
	if err != nil {
		t.Fatal(err)
	}
	m.SetFolderSettings(rawUpperURI, layer)
	snap := m.Snapshot()
	upperInfo, upperErr := os.Stat(upper)
	lowerInfo, lowerErr := os.Stat(lower)
	caseSensitive := upperErr == nil && lowerErr == nil && !os.SameFile(upperInfo, lowerInfo)
	if !caseSensitive {
		// Case-insensitive filesystems collapse App/app onto one directory.
		if len(snap.Folders) != 1 {
			t.Fatalf("folders = %+v, want 1 normalized root on case-insensitive fs", snap.Folders)
		}
	} else if len(snap.Folders) != 2 {
		t.Fatalf("folders = %+v, want 2 case-distinct roots", snap.Folders)
	}
	u := snap.ConfigForPath(filepath.Join(upper, "a.p8"))
	if u.Budget.WarningThreshold != 42 {
		t.Fatalf("noncanonical folder URI settings ignored: threshold=%d", u.Budget.WarningThreshold)
	}
	if snap.RootUnits[source.FileURI(canonicalExistingPath(filepath.Join(upper, "a.p8")))] == nil ||
		snap.RootUnits[source.FileURI(canonicalExistingPath(filepath.Join(lower, "b.p8")))] == nil {
		t.Fatalf("case-distinct carts missing: %+v", snap.RootUnits)
	}
}

func TestStandaloneChainDeterministicAndSnapshotText(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a.lua")
	b := filepath.Join(root, "b.lua")
	c := filepath.Join(root, "c.lua")
	writeFile(t, a, "#include b.lua\nx=1\n")
	writeFile(t, b, "y=2\n")
	writeFile(t, c, "#include a.lua\nz=3\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	aURI, bURI, cURI := source.FileURI(a), source.FileURI(b), source.FileURI(c)
	for _, uri := range []string{aURI, bURI, cURI} {
		data, _ := os.ReadFile(map[string]string{aURI: a, bURI: b, cURI: c}[uri])
		m.DidOpen(uri, data, 1, "pico8-lua")
	}
	for i := 0; i < 25; i++ {
		snap := m.Snapshot()
		if snap.RootUnits[aURI] == nil || snap.RootUnits[bURI] == nil || snap.RootUnits[cURI] == nil {
			t.Fatalf("iteration %d roots missing: %+v", i, snap.RootUnits)
		}
		parents := snap.IncludedParents[aURI]
		if len(parents) != 1 || parents[0].RootURI != cURI {
			t.Fatalf("iteration %d parents for a = %+v", i, parents)
		}
	}
	snap := m.Snapshot()
	orig, ok := snap.OriginText(cURI)
	if !ok || !strings.Contains(string(orig), "z=3") {
		t.Fatalf("origin text = %q %v", orig, ok)
	}
	writeFile(t, c, "#include a.lua\nz=999999999\n")
	orig2, ok := snap.OriginText(cURI)
	if !ok || string(orig2) != string(orig) {
		t.Fatalf("snapshot OriginText changed after disk mutation: %q vs %q", orig2, orig)
	}
	m.DidChange(cURI, []byte("#include a.lua\nz=4\n"), 2)
	snap = m.Snapshot()
	orig3, _ := snap.OriginText(cURI)
	if !strings.Contains(string(orig3), "z=4") {
		t.Fatalf("overlay text not used: %q", orig3)
	}
}

func TestResolveCaseInsensitivePath(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Dir")
	writeFile(t, filepath.Join(sub, "Lib.LUA"), "x=1")
	want := filepath.Join(sub, "Lib.LUA")
	got, ok := resolveCaseInsensitivePath(filepath.Join(dir, "dir", "lib.lua"), true)
	if !ok || got != want {
		t.Fatalf("resolveCaseInsensitivePath = %q,%v want %q", got, ok, want)
	}
	if _, ok := resolveCaseInsensitivePath(filepath.Join(dir, "missing", "x"), true); ok {
		t.Fatal("missing path reported resolved")
	}
}

func TestDiscoveryFollowsRegularFileSymlinkButNotDirectorySymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "real.p8")
	writeFile(t, target, cartContent("a=1"))
	linkFile := filepath.Join(root, "linked.p8")
	if err := os.Symlink(target, linkFile); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "outside.p8"), cartContent("b=2"))
	linkDir := filepath.Join(root, "linkdir")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	if snap.RootUnits[source.FileURI(linkFile)] == nil {
		t.Fatalf("symlinked .p8 file not discovered: %+v", snap.RootUnits)
	}
	if snap.RootUnits[source.FileURI(filepath.Join(linkDir, "outside.p8"))] != nil {
		t.Fatal("directory symlink was traversed")
	}
}

func TestStandaloneIncludesAndCyclesStayDeterministicWithoutOrphans(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.lua"), "#include b.lua\na=1\n")
	writeFile(t, filepath.Join(root, "b.lua"), "#include c.lua\n#include x.lua\nb=2\n")
	writeFile(t, filepath.Join(root, "c.lua"), "#include a.lua\nc=3\n")
	writeFile(t, filepath.Join(root, "x.lua"), "x=4\n")
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	names := []string{"a.lua", "b.lua", "c.lua", "x.lua"}
	for _, name := range names {
		data, _ := os.ReadFile(filepath.Join(root, name))
		m.DidOpen(source.FileURI(filepath.Join(root, name)), data, 1, "pico8-lua")
	}
	for i := 0; i < 10; i++ {
		snap := m.Snapshot()
		for _, name := range names {
			uri := source.FileURI(filepath.Join(root, name))
			if snap.RootUnits[uri] == nil {
				t.Fatalf("iteration %d missing standalone root %s: %+v", i, name, snap.RootUnits)
			}
			for _, parent := range snap.IncludedParents[uri] {
				if _, ok := snap.RootUnits[parent.RootURI]; !ok {
					t.Fatalf("iteration %d %s parent %s not kept", i, name, parent.RootURI)
				}
			}
		}
	}
}

func TestExplicitIncludesIgnoreWorkspaceExcludesAndAllowParentPaths(t *testing.T) {
	base := t.TempDir()
	ws := filepath.Join(base, "ws")
	writeFile(t, filepath.Join(base, "shared.lua"), "s=1\n")
	writeFile(t, filepath.Join(ws, "vendor", "lib.lua"), "v=2\n")
	writeFile(t, filepath.Join(ws, "vendor", "skip.p8"), cartContent("skip=1"))
	writeFile(t, filepath.Join(ws, "main.p8"), cartContent("#include vendor/lib.lua\n#include ../shared.lua\nm=3"))
	if err := os.WriteFile(filepath.Join(ws, ".picolsp.json"), []byte(`{"workspace":{"exclude":["vendor/**"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: ws}})
	snap := m.Snapshot()
	mainURI := source.FileURI(filepath.Join(ws, "main.p8"))
	u := snap.RootUnits[mainURI]
	if u == nil {
		t.Fatalf("main cart missing: %+v", snap.RootUnits)
	}
	if len(u.Diagnostics) != 0 {
		t.Fatalf("explicit includes diagnostics = %+v", u.Diagnostics)
	}
	labels := map[string]bool{}
	for _, e := range u.Breakdown {
		if e.Kind == "file" {
			labels[e.Label] = true
		}
	}
	if !labels["vendor/lib.lua"] || !labels["../shared.lua"] {
		t.Fatalf("included contributor labels = %v", labels)
	}
	if _, exists := snap.RootUnits[source.FileURI(filepath.Join(ws, "vendor", "skip.p8"))]; exists {
		t.Fatal("excluded vendor cart was discovered")
	}
}

func TestWorkspaceResolverCachesReadsPerSnapshotAndSymlinkRootDiscovery(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lib.lua")
	writeFile(t, path, "x=1\n")
	res := &workspaceResolver{overlays: map[string]Document{}, reads: make(map[string][]byte)}
	first, err := res.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, "x=999\n")
	second, err := res.ReadFile(path)
	if err != nil || string(second) != string(first) {
		t.Fatalf("snapshot resolver reread disk: %q vs %q", first, second)
	}
	if _, err := res.Stat(path); err != nil {
		t.Fatalf("cached stat: %v", err)
	}
	// Explicitly configured workspace root symlink is traversed.
	realRoot := t.TempDir()
	writeFile(t, filepath.Join(realRoot, "game.p8"), cartContent("a=1"))
	linkParent := t.TempDir()
	linkRoot := filepath.Join(linkParent, "project")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	m := NewManager()
	m.SetFolders([]Folder{{Path: linkRoot}})
	snap := m.Snapshot()
	if snap.RootUnits[source.FileURI(filepath.Join(linkRoot, "game.p8"))] == nil {
		t.Fatalf("symlinked workspace root discovered no carts: %+v", snap.RootUnits)
	}
}

func TestSnapshotPublishTargetsCached(t *testing.T) {
	root := t.TempDir()
	cart := filepath.Join(root, "main.p8")
	writeFile(t, cart, cartContent("local x = 1\nprint(missing)\n"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})
	snap := m.Snapshot()
	first := snap.PublishTargets()
	second := snap.PublishTargets()
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("targets = %+v / %+v", first, second)
	}
	firstDiag := -1
	secondDiag := -1
	for i := range first {
		if first[i].URI == source.FileURI(cart) {
			firstDiag = i
		}
	}
	for i := range second {
		if second[i].URI == source.FileURI(cart) {
			secondDiag = i
		}
	}
	if firstDiag < 0 || secondDiag < 0 || len(first[firstDiag].Diagnostics) == 0 {
		t.Fatalf("missing cart target diagnostics: %+v / %+v", first, second)
	}
	if &first[firstDiag].Diagnostics[0] != &second[secondDiag].Diagnostics[0] {
		t.Fatal("PublishTargets rebuilt diagnostics instead of reusing snapshot cache")
	}
	// Mutating the returned outer slice must not corrupt the cache.
	first[firstDiag].URI = "mutated"
	third := snap.PublishTargets()
	for _, tg := range third {
		if tg.URI == "mutated" {
			t.Fatal("cached publish targets leaked caller mutation")
		}
	}
}

type cancelAfterDoneCalls struct {
	context.Context
	cancel context.CancelFunc
	mu     sync.Mutex
	calls  int
	limit  int
}

func newCancelAfterDoneCalls(parent context.Context, limit int) *cancelAfterDoneCalls {
	ctx, cancel := context.WithCancel(parent)
	return &cancelAfterDoneCalls{Context: ctx, cancel: cancel, limit: limit}
}

func (c *cancelAfterDoneCalls) Done() <-chan struct{} {
	c.mu.Lock()
	c.calls++
	if c.calls >= c.limit {
		c.cancel()
	}
	c.mu.Unlock()
	return c.Context.Done()
}

func TestSnapshotWithProgressChecksContextDuringDiscoveryAndMeta(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["**/*.meta.lua"]}`)
	writeFile(t, filepath.Join(root, "defs.meta.lua"), "---@meta\n---@class Foo\n")
	writeFile(t, filepath.Join(root, "main.p8"), cartContent("a=1"))
	m := NewManager()
	m.SetFolders([]Folder{{Path: root}})

	ctx := newCancelAfterDoneCalls(context.Background(), 4)
	snap, err := m.SnapshotWithProgress(ctx, nil)
	if err == nil || !errors.Is(err, context.Canceled) || snap != nil {
		t.Fatalf("cancelled discovery snapshot = %v, %v; want nil, context.Canceled", snap, err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	folder := FolderState{Path: root, Config: config.Default()}
	if _, err := discoverMetaPaths(cancelled, folder, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("discoverMetaPaths error = %v, want context.Canceled", err)
	}
	if err := discoverCarts(cancelled, folder, map[string]bool{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("discoverCarts error = %v, want context.Canceled", err)
	}
	if _, err := discoverStandaloneLuaPaths(cancelled, folder, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("discoverStandaloneLuaPaths error = %v, want context.Canceled", err)
	}
}
