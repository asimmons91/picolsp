package analysis

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

var phase2FixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type fixtureMeta struct {
	SchemaVersion int      `json:"schemaVersion"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Tags          []string `json:"tags"`
	Source        struct {
		Origin  string `json:"origin"`
		Author  string `json:"author"`
		URL     string `json:"url"`
		License string `json:"license"`
	} `json:"source"`
	Pico8 struct {
		Version  string `json:"version"`
		Build    string `json:"build"`
		Platform string `json:"platform"`
	} `json:"pico8"`
	Expected struct {
		Tokens     *int   `json:"tokens"`
		Chars      *int   `json:"chars"`
		Compressed *int   `json:"compressed"`
		RawInfo    string `json:"rawInfo"`
	} `json:"expected"`
	Notes string `json:"notes"`
}

type goldenDiagnostic struct {
	File     string `json:"file"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

func TestPhase2Fixtures(t *testing.T) {
	categories := []string{"carts", "includes"}
	total := 0
	for _, category := range categories {
		root := filepath.Join("..", "..", "testdata", category)
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			dir := filepath.Join(root, entry.Name())
			metaPath := filepath.Join(dir, "meta.json")
			if _, err := os.Stat(metaPath); err != nil {
				continue
			}
			total++
			slug := entry.Name()
			if !phase2FixtureSlugRE.MatchString(slug) {
				t.Errorf("%s: fixture slug is not lowercase kebab-case", dir)
			}
			var meta fixtureMeta
			raw, err := os.ReadFile(metaPath)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatalf("%s: %v", metaPath, err)
			}
			if meta.SchemaVersion != 1 || meta.Name != slug || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" {
				t.Errorf("%s: incomplete fixture metadata: %+v", metaPath, meta)
			}
			if meta.Source.Origin != "original" && meta.Source.Origin != "third-party" {
				t.Errorf("%s: source.origin = %q", metaPath, meta.Source.Origin)
			}
			if meta.Source.Author == "" || meta.Source.License == "" {
				t.Errorf("%s: missing source author/license", metaPath)
			}
			if meta.Pico8.Version != "0.2.7" || meta.Pico8.Build == "" || meta.Pico8.Platform == "" {
				t.Errorf("%s: incomplete PICO-8 provenance: %+v", metaPath, meta.Pico8)
			}
			for _, tag := range meta.Tags {
				if !phase2FixtureSlugRE.MatchString(tag) {
					t.Errorf("%s: tag %q is not lowercase kebab-case", metaPath, tag)
				}
			}
			if meta.Expected.Tokens != nil || meta.Expected.Chars != nil {
				if meta.Expected.Tokens == nil || meta.Expected.Chars == nil {
					t.Errorf("%s: expected.tokens and expected.chars must be paired", metaPath)
				}
				if meta.Expected.RawInfo == "" {
					t.Errorf("%s: expected.rawInfo required when oracle counts are present", metaPath)
				}
				if meta.Expected.Tokens != nil && (*meta.Expected.Tokens < 0 || *meta.Expected.Chars < 0) {
					t.Errorf("%s: negative expected counts", metaPath)
				}
				if meta.Expected.Tokens != nil {
					checkRawInfoCount(t, metaPath, meta.Expected.RawInfo, "tokens", *meta.Expected.Tokens)
					checkRawInfoCount(t, metaPath, meta.Expected.RawInfo, "chars", *meta.Expected.Chars)
					if meta.Expected.Compressed != nil {
						checkRawInfoCount(t, metaPath, meta.Expected.RawInfo, "compressed", *meta.Expected.Compressed)
					}
				}
			}
			if slug == "plaintext-crlf" {
				wantMain := []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\r\nb=2\r\n")
				gotMain, err := os.ReadFile(filepath.Join(dir, "main.p8"))
				if err != nil || !bytes.Equal(gotMain, wantMain) {
					t.Errorf("%s: raw CRLF main.p8 bytes changed: %q (err=%v)", dir, gotMain, err)
				}
				wantLib := []byte("a=1\r\n")
				gotLib, err := os.ReadFile(filepath.Join(dir, "lib.lua"))
				if err != nil || !bytes.Equal(gotLib, wantLib) {
					t.Errorf("%s: raw CRLF lib.lua bytes changed: %q (err=%v)", dir, gotLib, err)
				}
			}

			// Binary fixtures are asserted by LSP/CLI tests; ensure raw extension
			// and bytes are preserved and skip cart analysis.
			if _, err := os.Stat(filepath.Join(dir, "main.p8.png")); err == nil {
				binPath := filepath.Join(dir, "main.p8.png")
				data, err := os.ReadFile(binPath)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(data, []byte("\x89PNG")) {
					t.Errorf("%s: binary fixture lost raw PNG-like bytes", dir)
				}
				goldenPath := filepath.Join(dir, "diagnostics.golden.json")
				goldenRaw, err := os.ReadFile(goldenPath)
				if err != nil {
					t.Errorf("%s: missing binary diagnostics.golden.json: %v", slug, err)
					continue
				}
				var want []goldenDiagnostic
				if err := json.Unmarshal(goldenRaw, &want); err != nil {
					t.Fatalf("%s: %v", goldenPath, err)
				}
				abs, _ := filepath.Abs(binPath)
				unit := UnsupportedUnit(source.FileURI(abs), abs)
				var got []goldenDiagnostic
				for _, d := range unit.Diagnostics {
					got = append(got, goldenDiagnostic{File: "main.p8.png", Code: d.Code, Severity: string(d.Severity), Start: d.Span.Start, End: d.Span.End})
				}
				if len(got) != len(want) || (len(got) == 1 && got[0] != want[0]) {
					t.Errorf("%s: binary diagnostics = %+v, want %+v", slug, got, want)
				}
				continue
			}
			mainName := "main.p8"
			kind := assembly.RootCart
			if _, err := os.Stat(filepath.Join(dir, mainName)); err != nil {
				mainName = "main.lua"
				kind = assembly.RootStandalone
			}
			mainPath := filepath.Join(dir, mainName)
			abs, err := filepath.Abs(mainPath)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(abs)
			if err != nil {
				t.Fatal(err)
			}
			unit := Analyze(assembly.Root{
				Kind: kind, URI: source.FileURI(abs), Path: abs, Data: data,
			}, assembly.OSResolver{}, testConfigNoLint())
			if meta.Expected.Tokens != nil {
				if unit.Tokens.Total != *meta.Expected.Tokens || unit.Chars != *meta.Expected.Chars {
					t.Errorf("%s: counts = %d tokens/%d chars, want %d/%d", slug, unit.Tokens.Total, unit.Chars, *meta.Expected.Tokens, *meta.Expected.Chars)
				}
			}
			goldenPath := filepath.Join(dir, "diagnostics.golden.json")
			goldenRaw, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Errorf("%s: missing diagnostics.golden.json: %v", slug, err)
				continue
			}
			var want []goldenDiagnostic
			if err := json.Unmarshal(goldenRaw, &want); err != nil {
				t.Fatalf("%s: %v", goldenPath, err)
			}
			var got []goldenDiagnostic
			absDir, _ := filepath.Abs(dir)
			for _, d := range unit.Diagnostics {
				file := d.URI
				if p, ok := source.URIToPath(d.URI); ok {
					if rel, err := filepath.Rel(absDir, p); err == nil {
						file = filepath.ToSlash(rel)
					}
				}
				if d.Message == "" {
					t.Errorf("%s: diagnostic %s has empty message", slug, d.Code)
				}
				got = append(got, goldenDiagnostic{
					File: file, Code: d.Code, Severity: string(d.Severity),
					Start: d.Span.Start, End: d.Span.End,
				})
			}
			sortGolden := func(items []goldenDiagnostic) {
				sort.SliceStable(items, func(i, j int) bool {
					a, b := items[i], items[j]
					if a.File != b.File {
						return a.File < b.File
					}
					if a.Start != b.Start {
						return a.Start < b.Start
					}
					if a.End != b.End {
						return a.End < b.End
					}
					if a.Code != b.Code {
						return a.Code < b.Code
					}
					return a.Severity < b.Severity
				})
			}
			sortGolden(want)
			sortGolden(got)
			if len(got) != len(want) {
				t.Errorf("%s: diagnostics count = %d, want %d\n got=%+v\nwant=%+v", slug, len(got), len(want), got, want)
				continue
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("%s: diagnostic[%d] = %+v, want %+v", slug, i, got[i], want[i])
				}
			}
		}
	}
	if total == 0 {
		t.Fatal("no Phase 2 fixtures found")
	}
}

func checkRawInfoCount(t *testing.T, metaPath, rawInfo, label string, want int) {
	t.Helper()
	re := regexp.MustCompile(label + `:\s*(\d+)\s*/`)
	m := re.FindStringSubmatch(rawInfo)
	if m == nil {
		t.Errorf("%s: rawInfo missing %s count line", metaPath, label)
		return
	}
	got, err := strconv.Atoi(m[1])
	if err != nil || got != want {
		t.Errorf("%s: rawInfo %s = %q, want %d", metaPath, label, m[1], want)
	}
}

func TestExternalCartCorpus(t *testing.T) {
	root := os.Getenv("PICOLSP_EXTERNAL_CORPUS")
	if root == "" {
		t.Skip("PICOLSP_EXTERNAL_CORPUS not set")
	}
	count := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".p8") {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: read: %v", path, err)
			return nil
		}
		count++
		abs, _ := filepath.Abs(path)
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panic: %v", path, r)
				}
			}()
			unit := Analyze(assembly.Root{
				Kind: assembly.RootCart, URI: source.FileURI(abs), Path: abs, Data: data,
			}, assembly.OSResolver{}, config.Default())
			if unit.Assembled == nil || unit.Assembled.Map == nil {
				t.Errorf("%s: analysis produced no assembled map", path)
			}
			_ = unit.Tokens.Total
			_ = unit.Chars
			_ = unit.Diagnostics
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Logf("no .p8 carts under %s", root)
	}
}

func TestCountingCaptureCartsMatchOracle(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "testdata", "counting", "*", "meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no counting fixtures found")
	}
	for _, metaPath := range paths {
		dir := filepath.Dir(metaPath)
		var meta struct {
			Name     string `json:"name"`
			Expected struct {
				Tokens *int `json:"tokens"`
				Chars  *int `json:"chars"`
			} `json:"expected"`
		}
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s: %v", metaPath, err)
		}
		if meta.Expected.Tokens == nil || meta.Expected.Chars == nil {
			continue
		}
		capture := filepath.Join(dir, "capture.p8")
		data, err := os.ReadFile(capture)
		if err != nil {
			t.Fatalf("%s: %v", capture, err)
		}
		abs, _ := filepath.Abs(capture)
		unit := Analyze(assembly.Root{Kind: assembly.RootCart, URI: source.FileURI(abs), Path: abs, Data: data}, assembly.OSResolver{}, testConfigNoLint())
		if unit.Tokens.Total != *meta.Expected.Tokens || unit.Chars != *meta.Expected.Chars {
			t.Errorf("%s: capture.p8 assembled counts = %d tokens/%d chars, want %d/%d", meta.Name, unit.Tokens.Total, unit.Chars, *meta.Expected.Tokens, *meta.Expected.Chars)
		}
	}
}
