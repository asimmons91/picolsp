package refactor_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/asimmons91/picolsp/internal/refactor"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

type fixtureManifest struct {
	SymbolFile     string `json:"symbolFile"`
	SymbolOffset   int    `json:"symbolOffset"`
	NewName        string `json:"newName"`
	WorkspaceQuery string `json:"workspaceQuery"`
	Renames        []struct {
		OldFile string `json:"oldFile"`
		NewFile string `json:"newFile"`
	} `json:"renames"`
}

type fixtureLoc struct {
	File  string `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type fixtureEdit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

type fixtureRename struct {
	Edits   map[string][]fixtureEdit `json:"edits,omitempty"`
	Refusal string                   `json:"refusal,omitempty"`
}

type fixtureSymbol struct {
	Name      string `json:"name"`
	File      string `json:"file"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
	Kind      string `json:"kind"`
	Container string `json:"container"`
}

type fixtureWorkspaceSymbols struct {
	Query   string          `json:"query"`
	Symbols []fixtureSymbol `json:"symbols"`
}

type fixtureFileRename struct {
	Edits map[string][]fixtureEdit `json:"edits"`
}

func fixtureRel(root, uri string) string {
	p, _ := source.URIToPath(uri)
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(rel)
}

func readJSONFile(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}

func TestWorkspaceGoldenFixtures(t *testing.T) {
	base, err := filepath.Abs(filepath.Join("..", "..", "testdata", "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"shared-include", "shared-conflict", "annotations"} {
		scenario := scenario
		t.Run(scenario, func(t *testing.T) {
			dir := filepath.Join(base, scenario)
			var mf fixtureManifest
			readJSONFile(t, filepath.Join(dir, "manifest.json"), &mf)
			m := workspace.NewManager()
			m.SetFolders([]workspace.Folder{{Path: dir}})
			snap := m.Snapshot()
			if snap == nil || snap.Index == nil {
				t.Fatal("missing snapshot index")
			}
			uri := source.FileURI(filepath.Join(dir, mf.SymbolFile))
			refsPath := filepath.Join(dir, "references.golden.json")
			if _, err := os.Stat(refsPath); err == nil {
				locs := snap.Index.References(uri, mf.SymbolOffset, true)
				var got []fixtureLoc
				for _, l := range locs {
					got = append(got, fixtureLoc{File: fixtureRel(dir, l.URI), Start: l.Span.Start, End: l.Span.End})
				}
				var want []fixtureLoc
				readJSONFile(t, refsPath, &want)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("references mismatch:\n got=%+v\nwant=%+v", got, want)
				}
			}
			// Rename golden.
			edits, err := refactor.PlanRename(snap.Index, uri, mf.SymbolOffset, mf.NewName)
			var gotRename fixtureRename
			if err != nil {
				gotRename.Refusal = err.Error()
			} else {
				gotRename.Edits = map[string][]fixtureEdit{}
				for u, list := range edits {
					rel := fixtureRel(dir, u)
					for _, e := range list {
						gotRename.Edits[rel] = append(gotRename.Edits[rel], fixtureEdit{Start: e.Span.Start, End: e.Span.End, Text: e.Text})
					}
				}
			}
			var wantRename fixtureRename
			readJSONFile(t, filepath.Join(dir, "rename.golden.json"), &wantRename)
			if !reflect.DeepEqual(gotRename, wantRename) {
				t.Fatalf("rename mismatch:\n got=%+v\nwant=%+v", gotRename, wantRename)
			}
			wsPath := filepath.Join(dir, "workspace-symbols.golden.json")
			if _, err := os.Stat(wsPath); err == nil {
				syms := snap.Index.WorkspaceSymbols(mf.WorkspaceQuery)
				got := fixtureWorkspaceSymbols{Query: mf.WorkspaceQuery}
				for _, s := range syms {
					got.Symbols = append(got.Symbols, fixtureSymbol{
						Name: s.Name, File: fixtureRel(dir, s.URI),
						Start: s.Span.Start, End: s.Span.End, Kind: s.Kind, Container: s.ContainerName,
					})
				}
				var want fixtureWorkspaceSymbols
				readJSONFile(t, wsPath, &want)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("workspace symbols mismatch:\n got=%+v\nwant=%+v", got, want)
				}
			}
		})
	}
	t.Run("multi-root", func(t *testing.T) {
		dir := filepath.Join(base, "multi-root")
		m := workspace.NewManager()
		m.SetFolders([]workspace.Folder{
			{Path: filepath.Join(dir, "outer")},
			{Path: filepath.Join(dir, "inner")},
		})
		snap := m.Snapshot()
		var mf fixtureManifest
		readJSONFile(t, filepath.Join(dir, "manifest.json"), &mf)
		syms := snap.Index.WorkspaceSymbols(mf.WorkspaceQuery)
		got := fixtureWorkspaceSymbols{Query: mf.WorkspaceQuery}
		for _, s := range syms {
			got.Symbols = append(got.Symbols, fixtureSymbol{
				Name: s.Name, File: fixtureRel(dir, s.URI),
				Start: s.Span.Start, End: s.Span.End, Kind: s.Kind, Container: s.ContainerName,
			})
		}
		var want fixtureWorkspaceSymbols
		readJSONFile(t, filepath.Join(dir, "workspace-symbols.golden.json"), &want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("multi-root workspace symbols mismatch:\n got=%+v\nwant=%+v", got, want)
		}
	})
	t.Run("file-rename", func(t *testing.T) {
		dir := filepath.Join(base, "file-rename")
		m := workspace.NewManager()
		m.SetFolders([]workspace.Folder{{Path: dir}})
		snap := m.Snapshot()
		var mf fixtureManifest
		readJSONFile(t, filepath.Join(dir, "manifest.json"), &mf)
		var renames []refactor.IncludeRename
		for _, rn := range mf.Renames {
			renames = append(renames, refactor.IncludeRename{
				OldURI: source.FileURI(filepath.Join(dir, rn.OldFile)),
				NewURI: source.FileURI(filepath.Join(dir, rn.NewFile)),
			})
		}
		plan := refactor.PlanIncludeRewrites(snap.Index, renames, refactor.IncludePlanOptions{})
		if len(plan.Warnings) != 0 {
			t.Fatalf("include plan warnings = %v", plan.Warnings)
		}
		got := fixtureFileRename{Edits: map[string][]fixtureEdit{}}
		for u, list := range plan.Edits {
			rel := fixtureRel(dir, u)
			for _, e := range list {
				got.Edits[rel] = append(got.Edits[rel], fixtureEdit{Start: e.Span.Start, End: e.Span.End, Text: e.Text})
			}
		}
		var want fixtureFileRename
		readJSONFile(t, filepath.Join(dir, "file-rename.golden.json"), &want)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("file rename edits mismatch:\n got=%+v\nwant=%+v", got, want)
		}
	})
}
