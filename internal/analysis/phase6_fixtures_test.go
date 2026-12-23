package analysis

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"unicode/utf8"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

var phase6FixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type phase6FixtureMeta struct {
	SchemaVersion int            `json:"schemaVersion"`
	Name          string         `json:"name"`
	Description   string         `json:"description"`
	Tags          []string       `json:"tags"`
	Expected      map[string]any `json:"expected"`
	Notes         string         `json:"notes"`
}

func loadPhase6Meta(t *testing.T, dir, slug string) phase6FixtureMeta {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta phase6FixtureMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	if meta.SchemaVersion != 1 || meta.Name != slug || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" || meta.Expected == nil {
		t.Fatalf("%s: incomplete fixture metadata: %s", slug, raw)
	}
	if !phase6FixtureSlugRE.MatchString(meta.Name) {
		t.Fatalf("%s: bad slug", meta.Name)
	}
	for _, tag := range meta.Tags {
		if !phase6FixtureSlugRE.MatchString(tag) {
			t.Fatalf("%s: bad tag %q", slug, tag)
		}
	}
	return meta
}

func utf16Pos(text []byte, off int) (uint32, uint32) {
	if off < 0 {
		off = 0
	}
	if off > len(text) {
		off = len(text)
	}
	line, lineStart := 0, 0
	for i := 0; i < off; i++ {
		if text[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	col := 0
	for i := lineStart; i < off; {
		r, size := utf8.DecodeRune(text[i:off])
		if r == utf8.RuneError && size == 1 {
			col++
			i++
			continue
		}
		if r > 0xFFFF {
			col += 2
		} else {
			col++
		}
		i += size
	}
	return uint32(line), uint32(col)
}

type goldenSemanticToken struct {
	Line      uint32   `json:"line"`
	StartChar uint32   `json:"startChar"`
	Length    uint32   `json:"length"`
	Type      string   `json:"type"`
	Modifiers []string `json:"modifiers"`
}

func TestPhase6SemanticTokenFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "semantic-tokens")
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
		meta := loadPhase6Meta(t, dir, entry.Name())
		checked++
		mainAbs, err := filepath.Abs(filepath.Join(dir, "main.lua"))
		if err != nil {
			t.Fatal(err)
		}
		cart := false
		if _, err := os.Stat(mainAbs); err != nil {
			mainAbs, err = filepath.Abs(filepath.Join(dir, "main.p8"))
			if err != nil {
				t.Fatal(err)
			}
			cart = true
		}
		mainData, err := os.ReadFile(mainAbs)
		if err != nil {
			t.Fatal(err)
		}
		kind := assembly.RootStandalone
		if cart {
			kind = assembly.RootCart
		}
		u := Analyze(assembly.Root{Kind: kind, URI: source.FileURI(mainAbs), Path: mainAbs, Data: mainData}, assembly.OSResolver{}, config.Default())
		type target struct{ file, golden string }
		var targets []target
		switch exp := meta.Expected["tokens"].(type) {
		case string:
			targets = append(targets, target{file: filepath.Base(mainAbs), golden: exp})
		case map[string]any:
			for file, g := range exp {
				gs, ok := g.(string)
				if !ok {
					t.Fatalf("%s: expected.tokens.%s is not a string", entry.Name(), file)
				}
				targets = append(targets, target{file: file, golden: gs})
			}
		default:
			t.Fatalf("%s: expected.tokens has unexpected shape %T", entry.Name(), meta.Expected["tokens"])
		}
		for _, tg := range targets {
			fileAbs := filepath.Join(dir, filepath.FromSlash(tg.file))
			if tg.file == filepath.Base(mainAbs) {
				fileAbs = mainAbs
			} else {
				fileAbs, err = filepath.Abs(fileAbs)
				if err != nil {
					t.Fatal(err)
				}
			}
			uri := source.FileURI(fileAbs)
			raw, ok := u.OriginSources[uri]
			if !ok {
				t.Fatalf("%s: origin source missing for %s", entry.Name(), tg.file)
			}
			goldenRaw, err := os.ReadFile(filepath.Join(dir, tg.golden))
			if err != nil {
				t.Fatal(err)
			}
			var want []goldenSemanticToken
			if err := json.Unmarshal(goldenRaw, &want); err != nil {
				t.Fatalf("%s/%s: %v", entry.Name(), tg.golden, err)
			}
			var got []goldenSemanticToken
			for _, tok := range u.SemanticTokensFor(uri) {
				line, col := utf16Pos(raw, tok.Span.Start)
				line2, col2 := utf16Pos(raw, tok.Span.End)
				if line != line2 || col2 <= col {
					t.Fatalf("%s: multi-line/invalid token %+v in %s", entry.Name(), tok, tg.file)
				}
				mods := append([]string(nil), tok.Modifiers...)
				if mods == nil {
					mods = []string{}
				}
				got = append(got, goldenSemanticToken{Line: line, StartChar: col, Length: col2 - col, Type: tok.Type, Modifiers: mods})
			}
			if got == nil {
				got = []goldenSemanticToken{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s/%s semantic tokens mismatch:\ngot  %+v\nwant %+v", entry.Name(), tg.golden, got, want)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no semantic-token fixtures found")
	}
}

type goldenInlayHint struct {
	File      string `json:"file"`
	Line      uint32 `json:"line"`
	Character uint32 `json:"character"`
	Label     string `json:"label"`
	Kind      string `json:"kind"`
}

func TestPhase6InlayHintFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "inlay-hints")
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
		meta := loadPhase6Meta(t, dir, entry.Name())
		checked++
		mainAbs, err := filepath.Abs(filepath.Join(dir, "main.lua"))
		if err != nil {
			t.Fatal(err)
		}
		cart := false
		if _, err := os.Stat(mainAbs); err != nil {
			mainAbs, err = filepath.Abs(filepath.Join(dir, "main.p8"))
			if err != nil {
				t.Fatal(err)
			}
			cart = true
		}
		mainData, err := os.ReadFile(mainAbs)
		if err != nil {
			t.Fatal(err)
		}
		kind := assembly.RootStandalone
		if cart {
			kind = assembly.RootCart
		}
		u := Analyze(assembly.Root{Kind: kind, URI: source.FileURI(mainAbs), Path: mainAbs, Data: mainData}, assembly.OSResolver{}, config.Default())
		type target struct{ file, golden string }
		var targets []target
		switch exp := meta.Expected["hints"].(type) {
		case string:
			targets = append(targets, target{file: filepath.Base(mainAbs), golden: exp})
		case map[string]any:
			for file, g := range exp {
				gs, ok := g.(string)
				if !ok {
					t.Fatalf("%s: expected.hints.%s not string", entry.Name(), file)
				}
				targets = append(targets, target{file: file, golden: gs})
			}
		default:
			t.Fatalf("%s: expected.hints unexpected shape %T", entry.Name(), meta.Expected["hints"])
		}
		for _, tg := range targets {
			fileAbs := filepath.Join(dir, filepath.FromSlash(tg.file))
			if tg.file == filepath.Base(mainAbs) {
				fileAbs = mainAbs
			} else {
				fileAbs, err = filepath.Abs(fileAbs)
				if err != nil {
					t.Fatal(err)
				}
			}
			uri := source.FileURI(fileAbs)
			raw, ok := u.OriginSources[uri]
			if !ok {
				t.Fatalf("%s: origin source missing for %s", entry.Name(), tg.file)
			}
			goldenRaw, err := os.ReadFile(filepath.Join(dir, tg.golden))
			if err != nil {
				t.Fatal(err)
			}
			var want []goldenInlayHint
			if err := json.Unmarshal(goldenRaw, &want); err != nil {
				t.Fatalf("%s/%s: %v", entry.Name(), tg.golden, err)
			}
			var got []goldenInlayHint
			for _, h := range u.InlayHintsFor(uri, config.Default().InlayHints) {
				line, col := utf16Pos(raw, h.Offset)
				got = append(got, goldenInlayHint{File: tg.file, Line: line, Character: col, Label: h.Label, Kind: h.Kind})
			}
			if got == nil {
				got = []goldenInlayHint{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s/%s inlay hints mismatch:\ngot  %+v\nwant %+v", entry.Name(), tg.golden, got, want)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no inlay-hint fixtures found")
	}
}

type goldenFoldRange struct {
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Kind      string `json:"kind"`
}

func TestPhase6FoldingFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "folding")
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
		meta := loadPhase6Meta(t, dir, entry.Name())
		goldenName, ok := meta.Expected["ranges"].(string)
		if !ok {
			t.Fatalf("%s: expected.ranges missing", entry.Name())
		}
		checked++
		mainAbs, err := filepath.Abs(filepath.Join(dir, "main.lua"))
		if err != nil {
			t.Fatal(err)
		}
		cart := false
		if _, err := os.Stat(mainAbs); err != nil {
			mainAbs, err = filepath.Abs(filepath.Join(dir, "main.p8"))
			if err != nil {
				t.Fatal(err)
			}
			cart = true
		}
		data, err := os.ReadFile(mainAbs)
		if err != nil {
			t.Fatal(err)
		}
		kind := assembly.RootStandalone
		if cart {
			kind = assembly.RootCart
		}
		uri := source.FileURI(mainAbs)
		u := Analyze(assembly.Root{Kind: kind, URI: uri, Path: mainAbs, Data: data}, assembly.OSResolver{}, config.Default())
		goldenRaw, err := os.ReadFile(filepath.Join(dir, goldenName))
		if err != nil {
			t.Fatal(err)
		}
		var want []goldenFoldRange
		if err := json.Unmarshal(goldenRaw, &want); err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		var got []goldenFoldRange
		for _, r := range u.FoldingRangesFor(uri) {
			got = append(got, goldenFoldRange{StartLine: r.StartLine, EndLine: r.EndLine, Kind: r.Kind})
		}
		if got == nil {
			got = []goldenFoldRange{}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s folding ranges mismatch:\ngot  %+v\nwant %+v", entry.Name(), got, want)
		}
	}
	if checked == 0 {
		t.Fatal("no folding fixtures found")
	}
}
