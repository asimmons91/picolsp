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
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/lint"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
)

type lintGoldenDiagnostic struct {
	File         string `json:"file"`
	Code         string `json:"code"`
	Severity     string `json:"severity"`
	Message      string `json:"message"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	FixAvailable bool   `json:"fixAvailable"`
	AutoFixable  bool   `json:"autoFixable"`
	TokenDelta   *int   `json:"tokenDelta,omitempty"`
	FixEditCount int    `json:"fixEditCount,omitempty"`
	FixTitle     string `json:"fixTitle,omitempty"`
}

type lintFixtureMeta struct {
	SchemaVersion                  int            `json:"schemaVersion"`
	Name                           string         `json:"name"`
	Code                           string         `json:"code"`
	Description                    string         `json:"description"`
	Tags                           []string       `json:"tags"`
	Preset                         string         `json:"preset"`
	EmptyIfCommentsCount           *bool          `json:"emptyIfCommentsCount,omitempty"`
	EmptyLoopCommentsCount         *bool          `json:"emptyLoopCommentsCount,omitempty"`
	UnusedParameterAllowUnusedSelf *bool          `json:"unusedParameterAllowUnusedSelf,omitempty"`
	CyclomaticMaximumComplexity    *int           `json:"cyclomaticMaximumComplexity,omitempty"`
	MultipleStatementsOneLineIf    string         `json:"multipleStatementsOneLineIf,omitempty"`
	Expected                       map[string]any `json:"expected"`
	Notes                          string         `json:"notes"`
}

var lintFixtureSlugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func lintFixtureConfig(meta lintFixtureMeta) config.Config {
	cfg := config.Default()
	if meta.Preset != "" {
		cfg.Lint.Preset = meta.Preset
	} else if rm, ok := lint.RuleMetaFor(meta.Code); ok {
		cfg.Lint.Preset = rm.Preset
	}
	if meta.EmptyIfCommentsCount != nil {
		cfg.Lint.EmptyIfCommentsCount = *meta.EmptyIfCommentsCount
	}
	if meta.EmptyLoopCommentsCount != nil {
		cfg.Lint.EmptyLoopCommentsCount = *meta.EmptyLoopCommentsCount
	}
	if meta.UnusedParameterAllowUnusedSelf != nil {
		cfg.Lint.UnusedParameterAllowUnusedSelf = *meta.UnusedParameterAllowUnusedSelf
	}
	if meta.CyclomaticMaximumComplexity != nil {
		cfg.Lint.CyclomaticMaximumComplexity = *meta.CyclomaticMaximumComplexity
	}
	if meta.MultipleStatementsOneLineIf != "" {
		cfg.Lint.MultipleStatementsOneLineIf = meta.MultipleStatementsOneLineIf
	}
	return cfg
}

func analyzeLintFixtureFile(t *testing.T, dir string, cfg config.Config, rel string) (*Unit, string) {
	t.Helper()
	absDir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(absDir, filepath.FromSlash(rel))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	kind := assembly.RootStandalone
	if strings.HasSuffix(strings.ToLower(rel), ".p8") {
		kind = assembly.RootCart
	}
	uri := source.FileURI(path)
	unit := Analyze(assembly.Root{Kind: kind, URI: uri, Path: path, Data: data}, assembly.OSResolver{}, cfg)
	return unit, uri
}

func lintGoldenForUnit(t *testing.T, dir, rootURI string, unit *Unit) []lintGoldenDiagnostic {
	t.Helper()
	absDir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []lintGoldenDiagnostic
	for _, d := range unit.Diagnostics {
		if !lint.IsLintCode(d.Code) {
			continue
		}
		file := d.URI
		if p, ok := source.URIToPath(d.URI); ok {
			if rel, err := filepath.Rel(absDir, p); err == nil {
				file = filepath.ToSlash(rel)
			}
		}
		g := lintGoldenDiagnostic{
			File: file, Code: d.Code, Severity: string(d.Severity), Message: d.Message,
			Start: d.Span.Start, End: d.Span.End,
			FixAvailable: d.Fix != nil, AutoFixable: d.AutoFixable,
		}
		if d.HasTokenDelta {
			delta := d.TokenDelta
			g.TokenDelta = &delta
		}
		if d.Fix != nil {
			g.FixEditCount = len(d.Fix.Edits)
			g.FixTitle = d.Fix.Title
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		return a.Code < b.Code
	})
	return out
}

func applyLintFixtureEdits(t *testing.T, src []byte, edits []lint.Edit) []byte {
	t.Helper()
	if len(edits) == 0 {
		return append([]byte(nil), src...)
	}
	sorted := append([]lint.Edit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Span.Start < sorted[j].Span.Start })
	pos := 0
	for _, e := range sorted {
		if e.Span.Start < 0 || e.Span.End < e.Span.Start || e.Span.End > len(src) {
			t.Fatalf("fix edit out of bounds: %+v (len %d)", e, len(src))
		}
		if e.Span.Start < pos {
			t.Fatalf("fix edits overlap: %+v", sorted)
		}
		pos = e.Span.End
	}
	var out []byte
	pos = 0
	for _, e := range sorted {
		out = append(out, src[pos:e.Span.Start]...)
		out = append(out, e.NewText...)
		pos = e.Span.End
	}
	out = append(out, src[pos:]...)
	return out
}

func validateLintFixtureFix(t *testing.T, unit *Unit, cfg config.Config, rel string, d Diagnostic) {
	t.Helper()
	if d.Fix == nil {
		return
	}
	if d.Fix.Title == "" || len(d.Fix.Edits) == 0 {
		t.Fatalf("invalid fix on %s: %+v", d.Code, d.Fix)
	}
	if d.HasTokenDelta && d.Fix.TokenDelta != d.TokenDelta {
		t.Fatalf("fix token delta mismatch on %s: fix=%d diag=%d", d.Code, d.Fix.TokenDelta, d.TokenDelta)
	}
	if rm, ok := lint.RuleMetaFor(d.Code); ok && rm.AutoFixable != d.Fix.AutoFixable {
		t.Fatalf("%s fix AutoFixable=%v, metadata=%v", d.Code, d.Fix.AutoFixable, rm.AutoFixable)
	}
	byURI := map[string][]lint.Edit{}
	for _, e := range d.Fix.Edits {
		byURI[e.URI] = append(byURI[e.URI], e)
	}
	for uri, edits := range byURI {
		src, ok := unit.OriginSources[uri]
		if !ok {
			t.Fatalf("%s fix targets unknown URI %q", d.Code, uri)
		}
		updated := applyLintFixtureEdits(t, src, edits)
		if string(updated) == string(src) {
			t.Fatalf("%s fix produced no change for %s", d.Code, uri)
		}
		orig := parser.Parse(src)
		after := parser.Parse(updated)
		if len(orig.Diagnostics) == 0 && len(after.Diagnostics) > 0 {
			t.Fatalf("%s fix introduced syntax errors: %v", d.Code, after.Diagnostics)
		}
	}
}

func TestLintFixtures(t *testing.T) {
	base := filepath.Join("..", "..", "testdata", "lint")
	entries, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	seenCodes := map[string]bool{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(base, entry.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		var meta lintFixtureMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("%s: %v", entry.Name(), err)
		}
		if meta.SchemaVersion != 1 || meta.Name != entry.Name() || meta.Code == "" || meta.Description == "" || len(meta.Tags) == 0 || meta.Notes == "" || meta.Expected == nil {
			t.Fatalf("%s: incomplete fixture metadata", entry.Name())
		}
		if !lintFixtureSlugRE.MatchString(meta.Name) {
			t.Fatalf("%s: invalid fixture slug", meta.Name)
		}
		for _, tag := range meta.Tags {
			if !lintFixtureSlugRE.MatchString(tag) {
				t.Fatalf("%s: invalid tag %q", meta.Name, tag)
			}
		}
		if _, ok := lint.RuleMetaFor(meta.Code); !ok {
			t.Fatalf("%s: unknown lint code %q", meta.Name, meta.Code)
		}
		if meta.Preset != "recommended" && meta.Preset != "strict" {
			t.Fatalf("%s: invalid preset %q", meta.Name, meta.Preset)
		}
		positive, _ := meta.Expected["positive"].(string)
		negative, _ := meta.Expected["negative"].(string)
		goldenName, _ := meta.Expected["golden"].(string)
		if positive == "" || negative == "" || goldenName == "" {
			t.Fatalf("%s: expected positive/negative/golden missing", meta.Name)
		}
		cfg := lintFixtureConfig(meta)
		unit, rootURI := analyzeLintFixtureFile(t, dir, cfg, positive)
		got := lintGoldenForUnit(t, dir, rootURI, unit)
		targetFound := false
		for _, d := range unit.Diagnostics {
			if d.Code == meta.Code {
				targetFound = true
			}
			if lint.IsLintCode(d.Code) && (d.URI == rootURI || sourceURIKnown(unit, d.URI)) {
				validateLintFixtureFix(t, unit, cfg, positive, d)
			}
		}
		if !targetFound {
			t.Fatalf("%s: positive fixture %s did not trigger %s (diagnostics=%v)", meta.Name, positive, meta.Code, diagCodes(unit))
		}
		negUnit, _ := analyzeLintFixtureFile(t, dir, cfg, negative)
		for _, d := range negUnit.Diagnostics {
			if d.Code == meta.Code {
				t.Fatalf("%s: negative fixture %s triggered %s: %+v", meta.Name, negative, meta.Code, d)
			}
		}
		goldenPath := filepath.Join(dir, goldenName)
		if os.Getenv("UPDATE_LINT_GOLDENS") == "1" {
			data, err := json.MarshalIndent(got, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, '\n')
			if err := os.WriteFile(goldenPath, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		goldenRaw, err := os.ReadFile(goldenPath)
		if err != nil {
			t.Fatalf("%s: %v", meta.Name, err)
		}
		var want []lintGoldenDiagnostic
		if err := json.Unmarshal(goldenRaw, &want); err != nil {
			t.Fatalf("%s: %v", meta.Name, err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: lint diagnostics = %+v, want %+v", meta.Name, got, want)
		}
		for i := range want {
			if got[i].File != want[i].File || got[i].Code != want[i].Code || got[i].Severity != want[i].Severity ||
				got[i].Message != want[i].Message || got[i].Start != want[i].Start || got[i].End != want[i].End ||
				got[i].FixAvailable != want[i].FixAvailable || got[i].AutoFixable != want[i].AutoFixable ||
				got[i].FixEditCount != want[i].FixEditCount || got[i].FixTitle != want[i].FixTitle ||
				!equalIntPtr(got[i].TokenDelta, want[i].TokenDelta) {
				t.Fatalf("%s: diagnostic[%d] = %+v, want %+v", meta.Name, i, got[i], want[i])
			}
		}
		if meta.Name == meta.Code {
			seenCodes[meta.Code] = true
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no lint fixtures found")
	}
	for _, rule := range lint.Rules {
		if !seenCodes[rule.Code] {
			t.Fatalf("missing lint corpus fixture for rule %s", rule.Code)
		}
	}
}

func sourceURIKnown(unit *Unit, uri string) bool {
	if unit == nil || unit.OriginSources == nil {
		return false
	}
	_, ok := unit.OriginSources[uri]
	return ok
}

func equalIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
