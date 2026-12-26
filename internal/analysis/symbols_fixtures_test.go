package analysis

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

type symbolGolden struct {
	SchemaVersion   int                      `json:"schemaVersion"`
	Completions     []symbolGoldenCompletion `json:"completions"`
	Hovers          []symbolGoldenHover      `json:"hovers"`
	SignatureHelp   []symbolGoldenSigHelp    `json:"signatureHelp"`
	Definitions     []symbolGoldenDef        `json:"definitions"`
	DocumentSymbols []symbolGoldenDocSymbols `json:"documentSymbols"`
}

type symbolGoldenCompletion struct {
	File          string `json:"file"`
	Line          int    `json:"line"`
	Character     int    `json:"character"`
	ReplaceStart  *int   `json:"replaceStart"`
	ReplaceEnd    *int   `json:"replaceEnd"`
	ExpectedEmpty bool   `json:"expectedEmpty"`
	ExactLabels   bool   `json:"exactLabels"`
	Items         []struct {
		Label                 string   `json:"label"`
		Kind                  string   `json:"kind"`
		SortPrefix            string   `json:"sortPrefix"`
		DetailContains        string   `json:"detailContains"`
		FilterText            string   `json:"filterText"`
		InsertText            string   `json:"insertText"`
		InsertTextFormat      string   `json:"insertTextFormat"`
		DocumentationContains []string `json:"documentationContains"`
	} `json:"items"`
}

type symbolGoldenHover struct {
	File      string   `json:"file"`
	Line      int      `json:"line"`
	Character int      `json:"character"`
	Markdown  *string  `json:"markdown"`
	Contains  []string `json:"contains"`
}

type symbolGoldenSigHelp struct {
	File            string   `json:"file"`
	Line            int      `json:"line"`
	Character       int      `json:"character"`
	ActiveSignature int      `json:"activeSignature"`
	ActiveParameter int      `json:"activeParameter"`
	SignatureLabels []string `json:"signatureLabels"`
}

type symbolGoldenDef struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Character int    `json:"character"`
	Locations []struct {
		File  string `json:"file"`
		Start int    `json:"start"`
		End   int    `json:"end"`
	} `json:"locations"`
}

type symbolGoldenDocSymbols struct {
	File string            `json:"file"`
	Tree []goldenDocSymbol `json:"tree"`
}

type goldenDocSymbol struct {
	Name     string            `json:"name"`
	Kind     string            `json:"kind"`
	Detail   string            `json:"detail"`
	Children []goldenDocSymbol `json:"children"`
}

func lineCharToOffset(t *testing.T, data []byte, line, char int) int {
	t.Helper()
	text := string(data)
	curLine := 0
	lineStart := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			if curLine == line {
				if char > i-lineStart {
					return i
				}
				return lineStart + char
			}
			curLine++
			lineStart = i + 1
		}
	}
	if curLine == line {
		off := lineStart + char
		if off > len(text) {
			off = len(text)
		}
		return off
	}
	t.Fatalf("line %d out of range (have %d lines)", line, curLine+1)
	return 0
}

func TestSymbolGoldenFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "symbols")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		metaPath := filepath.Join(dir, "meta.json")
		metaRaw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var meta struct {
			SchemaVersion int      `json:"schemaVersion"`
			Name          string   `json:"name"`
			Description   string   `json:"description"`
			Tags          []string `json:"tags"`
			Notes         string   `json:"notes"`
		}
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			t.Fatalf("%s: %v", metaPath, err)
		}
		if meta.SchemaVersion != 1 || meta.Name != entry.Name() || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" {
			t.Errorf("%s: incomplete symbol fixture metadata", metaPath)
		}
		goldenRaw, err := os.ReadFile(filepath.Join(dir, "symbols.golden.json"))
		if err != nil {
			t.Fatal(err)
		}
		var golden symbolGolden
		if err := json.Unmarshal(goldenRaw, &golden); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if golden.SchemaVersion != 1 {
			t.Errorf("%s: schemaVersion = %d", dir, golden.SchemaVersion)
		}
		dirAbs, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		mainPath := filepath.Join(dirAbs, "main.p8")
		kind := assembly.RootCart
		if _, err := os.Stat(mainPath); err != nil {
			mainPath = filepath.Join(dirAbs, "main.lua")
			kind = assembly.RootStandalone
		}
		mainData, err := os.ReadFile(mainPath)
		if err != nil {
			t.Fatal(err)
		}
		unit := Analyze(assembly.Root{
			Kind: kind, URI: source.FileURI(mainPath), Path: mainPath, Data: mainData,
		}, assembly.OSResolver{}, config.Default())
		fileData := func(rel string) []byte {
			data, err := os.ReadFile(filepath.Join(dirAbs, rel))
			if err != nil {
				t.Fatalf("read fixture file %s: %v", rel, err)
			}
			return data
		}
		fileURI := func(rel string) string { return source.FileURI(filepath.Join(dirAbs, rel)) }

		for _, q := range golden.Completions {
			off := lineCharToOffset(t, fileData(q.File), q.Line, q.Character)
			res := unit.CompleteAt(fileURI(q.File), off)
			if res == nil {
				t.Fatalf("%s: completion nil for %s:%d:%d", entry.Name(), q.File, q.Line, q.Character)
			}
			if q.ExpectedEmpty && len(res.Items) != 0 {
				t.Errorf("%s: completion at %s:%d:%d expected empty, got %+v", entry.Name(), q.File, q.Line, q.Character, res.Items)
			}
			for _, item := range res.Items {
				if q.ReplaceStart != nil && item.ReplaceSpan.Start != *q.ReplaceStart {
					t.Errorf("%s: completion at %s:%d:%d replaceStart = %d, want %d", entry.Name(), q.File, q.Line, q.Character, item.ReplaceSpan.Start, *q.ReplaceStart)
				}
				if q.ReplaceEnd != nil && item.ReplaceSpan.End != *q.ReplaceEnd {
					t.Errorf("%s: completion at %s:%d:%d replaceEnd = %d, want %d", entry.Name(), q.File, q.Line, q.Character, item.ReplaceSpan.End, *q.ReplaceEnd)
				}
			}
			if q.ExactLabels && len(res.Items) != len(q.Items) {
				t.Errorf("%s: completion at %s:%d:%d got %d items, want %d: %+v", entry.Name(), q.File, q.Line, q.Character, len(res.Items), len(q.Items), res.Items)
			}
			for _, want := range q.Items {
				item := findCompletion(res.Items, want.Label)
				if item == nil {
					t.Errorf("%s: completion at %s:%d:%d missing %q: %+v", entry.Name(), q.File, q.Line, q.Character, want.Label, res.Items)
					continue
				}
				if want.Kind != "" && item.Kind != want.Kind {
					t.Errorf("%s: %q kind = %q, want %q", entry.Name(), want.Label, item.Kind, want.Kind)
				}
				if want.SortPrefix != "" && !strings.HasPrefix(item.SortText, want.SortPrefix) {
					t.Errorf("%s: %q sortText = %q, want prefix %q", entry.Name(), want.Label, item.SortText, want.SortPrefix)
				}
				if want.DetailContains != "" && !strings.Contains(item.Detail, want.DetailContains) {
					t.Errorf("%s: %q detail = %q, want contains %q", entry.Name(), want.Label, item.Detail, want.DetailContains)
				}
				if want.FilterText != "" && item.FilterText != want.FilterText {
					t.Errorf("%s: %q filterText = %q, want %q", entry.Name(), want.Label, item.FilterText, want.FilterText)
				}
				if want.InsertText != "" && item.InsertText != want.InsertText {
					t.Errorf("%s: %q insertText = %q, want %q", entry.Name(), want.Label, item.InsertText, want.InsertText)
				}
				if want.InsertTextFormat != "" && item.InsertTextFormat != want.InsertTextFormat {
					t.Errorf("%s: %q insertTextFormat = %q, want %q", entry.Name(), want.Label, item.InsertTextFormat, want.InsertTextFormat)
				}
				for _, sub := range want.DocumentationContains {
					if !strings.Contains(item.Documentation, sub) {
						t.Errorf("%s: %q documentation missing %q: %s", entry.Name(), want.Label, sub, item.Documentation)
					}
				}
			}
		}
		for _, q := range golden.Hovers {
			off := lineCharToOffset(t, fileData(q.File), q.Line, q.Character)
			h := unit.HoverAt(fileURI(q.File), off)
			if h == nil {
				t.Errorf("%s: hover nil for %s:%d:%d", entry.Name(), q.File, q.Line, q.Character)
				continue
			}
			md := strings.ReplaceAll(h.Markdown, filepath.ToSlash(dirAbs), "<dir>")
			if q.Markdown != nil && md != *q.Markdown {
				t.Errorf("%s: hover at %s:%d:%d markdown mismatch:\n got=%q\nwant=%q", entry.Name(), q.File, q.Line, q.Character, md, *q.Markdown)
			}
			for _, sub := range q.Contains {
				if !strings.Contains(h.Markdown, sub) {
					t.Errorf("%s: hover at %s:%d:%d missing %q:\n%s", entry.Name(), q.File, q.Line, q.Character, sub, h.Markdown)
				}
			}
		}
		for _, q := range golden.SignatureHelp {
			off := lineCharToOffset(t, fileData(q.File), q.Line, q.Character)
			sh := unit.SignatureHelpAt(fileURI(q.File), off)
			if sh == nil {
				t.Errorf("%s: signature help nil for %s:%d:%d", entry.Name(), q.File, q.Line, q.Character)
				continue
			}
			if sh.ActiveSignature != q.ActiveSignature || sh.ActiveParameter != q.ActiveParameter {
				t.Errorf("%s: signature help = activeSig %d param %d, want %d/%d", entry.Name(), sh.ActiveSignature, sh.ActiveParameter, q.ActiveSignature, q.ActiveParameter)
			}
			if len(q.SignatureLabels) > 0 && len(sh.Signatures) != len(q.SignatureLabels) {
				t.Errorf("%s: signature count = %d, want %d", entry.Name(), len(sh.Signatures), len(q.SignatureLabels))
			}
			for i, label := range q.SignatureLabels {
				if i < len(sh.Signatures) && sh.Signatures[i].Label != label {
					t.Errorf("%s: signature[%d] = %q, want %q", entry.Name(), i, sh.Signatures[i].Label, label)
				}
			}
		}
		for _, q := range golden.Definitions {
			off := lineCharToOffset(t, fileData(q.File), q.Line, q.Character)
			locs := unit.DefinitionsAt(fileURI(q.File), off)
			if len(locs) != len(q.Locations) {
				t.Errorf("%s: definition at %s:%d:%d got %+v, want %+v", entry.Name(), q.File, q.Line, q.Character, locs, q.Locations)
				continue
			}
			for i, want := range q.Locations {
				wantURI := fileURI(want.File)
				if locs[i].URI != wantURI || locs[i].Span.Start != want.Start || locs[i].Span.End != want.End {
					t.Errorf("%s: definition[%d] = %+v, want %s %d..%d", entry.Name(), i, locs[i], want.File, want.Start, want.End)
				}
			}
		}
		for _, q := range golden.DocumentSymbols {
			syms := unit.DocumentSymbolsFor(fileURI(q.File))
			got := convertDocSymbols(syms)
			if !docSymbolsEqual(got, q.Tree) {
				t.Errorf("%s: document symbols for %s mismatch:\n got=%+v\nwant=%+v", entry.Name(), q.File, got, q.Tree)
			}
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no symbol fixtures found")
	}
}

func convertDocSymbols(in []DocumentSymbol) []goldenDocSymbol {
	out := make([]goldenDocSymbol, 0, len(in))
	for _, ds := range in {
		gs := goldenDocSymbol{Name: ds.Name, Kind: ds.Kind, Detail: ds.Detail}
		if len(ds.Children) > 0 {
			gs.Children = convertDocSymbols(ds.Children)
		}
		out = append(out, gs)
	}
	return out
}

func docSymbolsEqual(a, b []goldenDocSymbol) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Kind != b[i].Kind || a[i].Detail != b[i].Detail || !docSymbolsEqual(a[i].Children, b[i].Children) {
			return false
		}
	}
	return true
}
