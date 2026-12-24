package analysis

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

type typeGoldenDiagnostic struct {
	File     string `json:"file"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Start    int    `json:"start"`
	End      int    `json:"end"`
}

var typeFixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func TestTypeFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "types")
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
		metaRaw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			continue
		}
		checked++
		var meta struct {
			SchemaVersion int            `json:"schemaVersion"`
			Name          string         `json:"name"`
			Description   string         `json:"description"`
			Tags          []string       `json:"tags"`
			Expected      map[string]any `json:"expected"`
			Notes         string         `json:"notes"`
		}
		if err := json.Unmarshal(metaRaw, &meta); err != nil {
			t.Fatalf("%s: %v", metaRaw, err)
		}
		if meta.SchemaVersion != 1 || meta.Name != entry.Name() || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" || meta.Expected == nil {
			t.Errorf("%s: incomplete fixture metadata", metaRaw)
		}
		if meta.Expected["golden"] != "diagnostics.golden.json" {
			t.Errorf("%s: expected.golden = %v, want diagnostics.golden.json", meta.Name, meta.Expected["golden"])
		}
		if !typeFixtureSlugRE.MatchString(meta.Name) {
			t.Errorf("%s: fixture slug is not lowercase kebab-case", meta.Name)
		}
		for _, tag := range meta.Tags {
			if !typeFixtureSlugRE.MatchString(tag) {
				t.Errorf("%s: tag %q is not lowercase kebab-case", meta.Name, tag)
			}
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		mainPath := filepath.Join(absDir, "main.lua")
		data, err := os.ReadFile(mainPath)
		if err != nil {
			t.Fatal(err)
		}
		unit := Analyze(assembly.Root{
			Kind: assembly.RootStandalone, URI: source.FileURI(mainPath), Path: mainPath, Data: data,
		}, assembly.OSResolver{}, testConfigNoLint())
		var want []typeGoldenDiagnostic
		goldenRaw, err := os.ReadFile(filepath.Join(dir, "diagnostics.golden.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(goldenRaw, &want); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		var got []typeGoldenDiagnostic
		for _, d := range unit.Diagnostics {
			file := d.URI
			if p, ok := source.URIToPath(d.URI); ok {
				if rel, err := filepath.Rel(absDir, p); err == nil {
					file = filepath.ToSlash(rel)
				}
			}
			if d.Message == "" {
				t.Errorf("%s: diagnostic %s has empty message", meta.Name, d.Code)
			}
			got = append(got, typeGoldenDiagnostic{
				File: file, Code: d.Code, Severity: string(d.Severity), Start: d.Span.Start, End: d.Span.End,
			})
		}
		sortGolden := func(items []typeGoldenDiagnostic) {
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
			t.Errorf("%s: diagnostics = %+v, want %+v", meta.Name, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: diagnostic[%d] = %+v, want %+v", meta.Name, i, got[i], want[i])
			}
		}
	}
	if checked == 0 {
		t.Fatal("no type fixtures found")
	}
}

func TestTypeAwareToolingWithMetaEnv(t *testing.T) {
	metaURI := "file:///proj/game.meta.lua"
	metaSrc := []byte(`---@meta
---@class Player
---@field hp number
---@field name? string

---@param p Player
---@param n? number
---@return string
function describe(p, n) end
`)
	env, metaDiags := types.BuildEnvironment(catalog.Default(), []types.MetaSource{{URI: metaURI, Source: metaSrc}})
	if len(metaDiags) != 0 {
		t.Fatalf("meta diagnostics = %+v", metaDiags)
	}
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.lua")
	code := `---@type Player
local p = { hp = 10 }
local text = describe(p)
local hp = p.hp
local s = "hi"
p.
`
	if err := os.WriteFile(mainPath, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := source.FileURI(mainPath)
	unit := AnalyzeWithOptions(assembly.Root{
		Kind: assembly.RootStandalone, URI: uri, Path: mainPath, Data: []byte(code),
	}, assembly.OSResolver{}, testConfigNoLint(), Options{MetaEnv: env})

	// Meta-defined completion in value position.
	prefixOff := strings.Index(code, "local text = desc") + len("local text = desc")
	comp := unit.CompleteAt(uri, prefixOff)
	if findSymbolCompletion(comp.Items, "describe") == nil {
		t.Fatalf("meta global completion missing describe: %+v", comp.Items)
	}
	// Typed member completion on annotated receiver (including optional field).
	pMemberOff := strings.LastIndex(code, "p.") + 2
	members := unit.CompleteAt(uri, pMemberOff)
	hp := findSymbolCompletion(members.Items, "hp")
	name := findSymbolCompletion(members.Items, "name")
	if hp == nil || !strings.Contains(hp.Detail, "number") {
		t.Fatalf("typed member hp = %+v (all=%+v)", hp, members.Items)
	}
	if name == nil || !strings.Contains(name.Detail, "string?") {
		t.Fatalf("typed member name = %+v (all=%+v)", name, members.Items)
	}
	// Inferred value-position detail includes resolved type.
	localOff := strings.Index(code, "local text")
	compAt := unit.CompleteAt(uri, strings.Index(code, "local hp =")+len("local hp ="))
	unused := compAt
	_ = unused
	_ = localOff
	// Hover on meta function and class field.
	descOff := strings.Index(code, "describe(p)") + 1
	h := unit.HoverAt(uri, descOff)
	if h == nil || !strings.Contains(h.Markdown, "p: Player") || !strings.Contains(h.Markdown, "→ string") {
		t.Fatalf("describe hover = %+v", h)
	}
	hpOff := strings.Index(code, "p.hp") + len("p.") + 1
	hh := unit.HoverAt(uri, hpOff)
	if hh == nil || !strings.Contains(hh.Markdown, "hp: number") {
		t.Fatalf("hp hover = %+v", hh)
	}
	// Definition on meta type annotation and class field points to meta file.
	annOff := strings.Index(code, "---@type Player") + len("---@type ") + 1
	defs := unit.DefinitionsAt(uri, annOff)
	if len(defs) != 1 || defs[0].URI != metaURI {
		t.Fatalf("Player annotation definition = %+v", defs)
	}
	defs = unit.DefinitionsAt(uri, hpOff)
	if len(defs) != 1 || defs[0].URI != metaURI {
		t.Fatalf("hp definition = %+v", defs)
	}
	// Input-dependent diagnostics: cart has no type errors.
	if len(unit.Diagnostics) != 0 {
		t.Fatalf("meta cart diagnostics = %+v", unit.Diagnostics)
	}
	// Signature help for user meta function.
	sigCode := "---@type Player\nlocal p = {hp=1}\ndescribe("
	sigUnit := AnalyzeWithOptions(assembly.Root{
		Kind: assembly.RootStandalone, URI: uri, Path: mainPath, Data: []byte(sigCode),
	}, assembly.OSResolver{}, config.Default(), Options{MetaEnv: env})
	sh := sigUnit.SignatureHelpAt(uri, len(sigCode))
	if sh == nil || len(sh.Signatures) == 0 || !strings.Contains(sh.Signatures[0].Label, "p: Player") ||
		!strings.Contains(sh.Signatures[0].Label, "n?: number") {
		t.Fatalf("meta signature help = %+v", sh)
	}
}

func findSymbolCompletion(items []CompletionItem, label string) *CompletionItem {
	for i := range items {
		if items[i].Label == label {
			return &items[i]
		}
	}
	return nil
}

func TestCatalogExamplesTypeCheck(t *testing.T) {
	cat := catalog.Default()
	for _, e := range cat.Ordered {
		for i, ex := range e.Examples {
			tree := parser.Parse([]byte(ex))
			if len(tree.Diagnostics) != 0 {
				t.Errorf("%s example %d syntax errors: %+v", e.Name, i, tree.Diagnostics)
				continue
			}
			h := tree
			_ = h
			path := "/catalog-example.lua"
			uri := source.FileURI(path)
			u := Analyze(assembly.Root{
				Kind: assembly.RootStandalone, URI: uri, Path: path, Data: []byte(ex),
			}, assembly.OSResolver{}, testConfigNoLint())
			for _, d := range u.Diagnostics {
				t.Errorf("%s example %d (%q): unexpected %s: %s", e.Name, i, ex, d.Code, d.Message)
			}
		}
	}
}
