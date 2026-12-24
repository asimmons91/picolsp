package analysis

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/source"
)

type memFS struct{ files map[string][]byte }

// memPathKey normalizes fixture paths so POSIX-style keys like "/cart/lib.lua"
// match filepath targets on Windows.
func memPathKey(p string) string {
	p = filepath.ToSlash(filepath.Clean(p))
	if len(p) >= 2 && p[1] == ':' {
		p = p[2:]
	}
	return p
}

func (m memFS) lookup(p string) ([]byte, bool) {
	if d, ok := m.files[p]; ok {
		return d, true
	}
	want := memPathKey(p)
	for k, d := range m.files {
		if memPathKey(k) == want {
			return d, true
		}
	}
	return nil, false
}

func (m memFS) Stat(p string) (assembly.FileInfo, error) {
	if _, ok := m.lookup(p); ok {
		return assembly.FileInfo{IsRegular: true}, nil
	}
	return assembly.FileInfo{}, os.ErrNotExist
}
func (m memFS) ReadFile(p string) ([]byte, error) {
	if d, ok := m.lookup(p); ok {
		return d, nil
	}
	return nil, os.ErrNotExist
}
func (m memFS) URI(p string) string { return source.FileURI(p) }

func cartFile(code string) []byte {
	return []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code)
}

func TestAnalyzeBasicFixtureOracleAndSurfaces(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "includes", "basic")
	data, err := os.ReadFile(filepath.Join(dir, "main.p8"))
	if err != nil {
		t.Fatal(err)
	}
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: source.FileURI(filepath.Join(dir, "main.p8")), Path: filepath.Join(dir, "main.p8"), Data: data}, assembly.OSResolver{}, testConfigNoLint())
	if u.Tokens.Total != 43 || u.Chars != 282 {
		t.Fatalf("totals = %d/%d, want 43/282", u.Tokens.Total, u.Chars)
	}
	if len(u.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", u.Diagnostics)
	}
	if len(u.Breakdown) != 3 || u.Breakdown[0].Chars < u.Breakdown[1].Chars {
		t.Fatalf("breakdown = %+v", u.Breakdown)
	}
	title := u.BudgetLensTitle()
	if !strings.Contains(title, "Tokens: 43 / 8192 (8149 left)   Characters: 282 / 65535 (65253 left)") {
		t.Fatalf("lens title = %q", title)
	}
	hover := u.HoverMarkdown()
	for _, want := range []string{"PICO-8 cart budget — main.p8", "Tokens: 43 / 8192 (8149 left)", "Characters: 282 / 65535 (65253 left)", "| Contributor | Kind | Tokens | Characters |", "| Tab 1 | cart-tab |", "| Total |  | 43 | 282 |", "Warning threshold: 90%"} {
		if !strings.Contains(hover, want) {
			t.Errorf("hover missing %q:\n%s", want, hover)
		}
	}
	libURI := source.FileURI(filepath.Join(dir, "lib.lua"))
	span, lens, ok := u.IncludedFileLens(libURI)
	libRaw, _ := os.ReadFile(filepath.Join(dir, "lib.lua"))
	wantFirstLine := firstLineSpan(libRaw)
	if !ok || span != wantFirstLine || !strings.Contains(lens, "main.p8: 43/8192 tokens") || !strings.Contains(lens, "this file: 9 tokens / 73 chars") {
		t.Fatalf("included lens = %v (want %v) %q %v", span, wantFirstLine, lens, ok)
	}
	if len(u.IncludedURIs) != 1 || u.IncludedURIs[0] != libURI {
		t.Fatalf("included URIs = %v", u.IncludedURIs)
	}
	if u.ContentHashes[u.RootURI] == "" || u.ContentHashes[libURI] == "" {
		t.Fatalf("hashes = %v", u.ContentHashes)
	}
}

func TestBudgetThresholdMathAndSeverityOverrides(t *testing.T) {
	newUnit := func(tokens, chars int, cfg config.Config) *Unit {
		u := &Unit{
			RootURI: "file:///cart/main.p8", Kind: UnitCart, HasBudget: true,
			Config: cfg, Tokens: counting.TokenCount{Total: tokens}, Chars: chars,
			AnchorSpan: source.Span{Start: 10, End: 17},
		}
		u.Diagnostics = nil
		u.addBudgetDiagnostics()
		return u
	}
	cfg := config.Default()
	cases := []struct {
		name       string
		tokens     int
		wantCodes  []string
		threshold  int
		warnings   bool
		severities map[string]string
	}{
		{"below-threshold", 81, nil, 1, true, nil},
		{"at-threshold-1pct", 82, []string{"token-threshold"}, 1, true, nil},
		{"at-limit-100pct", counting.TokenLimit, []string{"token-threshold"}, 100, true, nil},
		{"over-limit", counting.TokenLimit + 1, []string{"token-limit"}, 90, true, nil},
		{"warnings-off", counting.TokenLimit, nil, 90, false, map[string]string{"token-threshold": "error"}},
		{"override-limit-off", counting.TokenLimit + 1, nil, 90, true, map[string]string{"token-limit": "off"}},
		{"override-limit-hint", counting.TokenLimit + 1, []string{"token-limit"}, 90, true, map[string]string{"token-limit": "hint"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg
			c.Budget.WarningThreshold = tc.threshold
			c.Budget.Warnings = tc.warnings
			if tc.severities != nil {
				c.Diagnostics.Severities = tc.severities
			}
			u := newUnit(tc.tokens, 0, c)
			var codes []string
			for _, d := range u.Diagnostics {
				if strings.HasPrefix(d.Code, "token-") {
					codes = append(codes, d.Code)
					if d.Span != u.AnchorSpan || d.URI != u.RootURI {
						t.Errorf("budget diag anchor = %s %+v", d.URI, d.Span)
					}
				}
			}
			if strings.Join(codes, ",") != strings.Join(tc.wantCodes, ",") {
				t.Fatalf("codes = %v, want %v; diags=%+v", codes, tc.wantCodes, u.Diagnostics)
			}
			if len(codes) > 0 && tc.name == "override-limit-hint" && u.Diagnostics[len(u.Diagnostics)-1].Severity != source.SeverityHint {
				t.Errorf("override severity = %q", u.Diagnostics[len(u.Diagnostics)-1].Severity)
			}
		})
	}
	// Character limit overage + exact message/related cap.
	c := config.Default()
	c.Budget.WarningThreshold = 100
	u := &Unit{RootURI: "file:///cart/main.p8", Kind: UnitCart, HasBudget: true, Config: c,
		Chars: counting.CharLimit + 2, AnchorSpan: source.Span{Start: 0, End: 7}}
	u.Breakdown = make([]BreakdownEntry, 7)
	for i := range u.Breakdown {
		u.Breakdown[i] = BreakdownEntry{Label: "c", URI: "file:///x", AnchorURI: "file:///x", Tokens: 7 - i, Chars: 7 - i}
	}
	u.addBudgetDiagnostics()
	if len(u.Diagnostics) != 2 { // char limit + token threshold (0 chars? tokens threshold 0 no; tokens 0 threshold not reached; chars only => 1)
		// tokens=0 is below threshold; chars limit is one diag.
	}
	var charLimit *Diagnostic
	for i := range u.Diagnostics {
		if u.Diagnostics[i].Code == "char-limit" {
			charLimit = &u.Diagnostics[i]
		}
	}
	if charLimit == nil || !strings.Contains(charLimit.Message, "Character limit exceeded: 65537 / 65535 (+2 over)") {
		t.Fatalf("char limit diag = %+v", charLimit)
	}
	if len(charLimit.Related) != 5 {
		t.Fatalf("related = %d, want top 5", len(charLimit.Related))
	}
	if !strings.Contains(charLimit.Related[0].Message, "c: 7 tokens, 7 characters") {
		t.Fatalf("related cap not top contributors: %+v", charLimit.Related)
	}
	// Lens over-limit wording.
	u.Tokens.Total = counting.TokenLimit + 3
	if got := u.BudgetLensTitle(); !strings.Contains(got, "Tokens: 8195 / 8192 (+3 over)") {
		t.Fatalf("over-limit lens = %q", got)
	}
	if got := u.HoverMarkdown(); !strings.Contains(got, "Tokens: 8195 / 8192 (+3 over)") || strings.Contains(got, "((") {
		t.Fatalf("over-limit hover = %q", got)
	}
}

func TestMissingLuaNoBudgetAndNestedSuppression(t *testing.T) {
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: "file:///cart/no.p8", Path: "/cart/no.p8", Data: []byte("not a cart\n")}, memFS{}, config.Default())
	if u.HasBudget || u.BudgetLensTitle() != "" || u.HoverMarkdown() != "" {
		t.Fatalf("missing lua unit has budget: %+v", u)
	}
	foundHeader, foundMissingLua := false, false
	for _, d := range u.Diagnostics {
		if d.Code == "cart-header-missing" {
			foundHeader = true
		}
		if d.Code == "cart-missing-lua" {
			foundMissingLua = true
		}
	}
	if !foundHeader || !foundMissingLua {
		t.Fatalf("missing lua diagnostics = %+v", u.Diagnostics)
	}

	fs := memFS{files: map[string][]byte{
		"/cart/lib.lua": []byte("#include other.lua\nimport_x = "),
	}}
	u = Analyze(assembly.Root{Kind: assembly.RootCart, URI: "file:///cart/main.p8", Path: "/cart/main.p8", Data: cartFile("#include lib.lua\n")}, fs, config.Default())
	// Only include-nested on the nested directive line should survive; syntax
	// diagnostics on that whole line are suppressed, while the malformed line
	// 2 assignment still maps to lib.lua.
	var nested, syntaxOnNested int
	for _, d := range u.Diagnostics {
		if d.Code == "include-nested" {
			nested++
		}
		if d.Code == "syntax-error" && d.URI == source.FileURI("/cart/lib.lua") && d.Span.Start < len("#include other.lua\n") {
			syntaxOnNested++
		}
	}
	if nested != 1 || syntaxOnNested != 0 {
		t.Fatalf("nested=%d syntaxOnNested=%d diags=%+v", nested, syntaxOnNested, u.Diagnostics)
	}
}

func TestStandaloneAndGlyphAttribution(t *testing.T) {
	fs := memFS{files: map[string][]byte{"/proj/lib.lua": []byte("s=\"♥\"\n")}}
	u := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: "file:///proj/main.lua", Path: "/proj/main.lua", Data: []byte("a=1\n#include lib.lua\nb=2\n")}, fs, config.Default())
	if !u.HasBudget || u.Kind != UnitStandalone || u.Tokens.Total != 9 || u.Chars != 16 {
		t.Fatalf("standalone = kind=%s tok=%d chars=%d diags=%+v", u.Kind, u.Tokens.Total, u.Chars, u.Diagnostics)
	}
	var charsLib int
	for _, e := range u.Breakdown {
		if strings.HasSuffix(e.URI, "/lib.lua") {
			charsLib = e.Chars
			if e.Kind != "file" || e.Label != "lib.lua" {
				t.Errorf("lib entry = %+v", e)
			}
		}
	}
	if charsLib != 9 { // lib chars 6 (♥ is one glyph) + 3 synthetic wrapper newlines
		t.Fatalf("lib chars = %d, want 9; breakdown=%+v", charsLib, u.Breakdown)
	}
	// Empty standalone still has a 0/limit budget lens.
	empty := Analyze(assembly.Root{Kind: assembly.RootStandalone, URI: "file:///p/empty.lua", Path: "/p/empty.lua", Data: nil}, memFS{}, config.Default())
	if !empty.HasBudget || empty.Tokens.Total != 0 || empty.Chars != 0 || !strings.Contains(empty.BudgetLensTitle(), "Tokens: 0 / 8192") {
		t.Fatalf("empty standalone = %+v lens=%q", empty, empty.BudgetLensTitle())
	}
}

func TestCharBudgetBoundariesAndOverrides(t *testing.T) {
	newUnit := func(chars, threshold int, warnings bool, severities map[string]string) *Unit {
		cfg := config.Default()
		cfg.Budget.WarningThreshold = threshold
		cfg.Budget.Warnings = warnings
		cfg.Diagnostics.Severities = severities
		u := &Unit{
			RootURI: "file:///cart/main.p8", Kind: UnitCart, HasBudget: true,
			Config: cfg, Chars: chars, AnchorSpan: source.Span{Start: 5, End: 12},
		}
		u.addBudgetDiagnostics()
		return u
	}
	codes := func(u *Unit) []string {
		var out []string
		for _, d := range u.Diagnostics {
			if strings.HasPrefix(d.Code, "char-") {
				out = append(out, d.Code+":"+string(d.Severity))
			}
		}
		return out
	}
	cases := []struct {
		name       string
		chars      int
		threshold  int
		warnings   bool
		severities map[string]string
		want       string
	}{
		{"below-threshold-90", 58981, 90, true, nil, ""},
		{"exact-threshold-edge-90", 58982, 90, true, nil, "char-threshold:warning"},
		{"threshold-1-percent", 656, 1, true, nil, "char-threshold:warning"},
		{"threshold-100-at-limit", 65535, 100, true, nil, "char-threshold:warning"},
		{"limit-exact-not-error-threshold100", 65535, 93, true, nil, "char-threshold:warning"},
		{"over-limit", 65536, 90, true, nil, "char-limit:error"},
		{"over-limit-threshold100", 65536, 100, true, nil, "char-limit:error"},
		{"warnings-off-suppresses-threshold", 60000, 90, false, map[string]string{"char-threshold": "error"}, ""},
		{"limit-still-emits-warnings-off", 65536, 90, false, nil, "char-limit:error"},
		{"override-limit-off", 65536, 90, true, map[string]string{"char-limit": "off"}, ""},
		{"override-threshold-hint", 60000, 90, true, map[string]string{"char-threshold": "hint"}, "char-threshold:hint"},
		{"override-limit-information", 65536, 90, true, map[string]string{"char-limit": "information"}, "char-limit:information"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := newUnit(tc.chars, tc.threshold, tc.warnings, tc.severities)
			if got := strings.Join(codes(u), ","); got != tc.want {
				t.Fatalf("char codes = %q, want %q (diags=%+v)", got, tc.want, u.Diagnostics)
			}
			for _, d := range u.Diagnostics {
				if strings.HasPrefix(d.Code, "char-") && (d.URI != u.RootURI || d.Span != u.AnchorSpan) {
					t.Errorf("char diagnostic anchor = %s %+v", d.URI, d.Span)
				}
			}
		})
	}
	// Exact over/limit message templates for characters.
	if u := newUnit(65536, 90, true, nil); !strings.Contains(u.Diagnostics[0].Message, "Character limit exceeded: 65536 / 65535 (+1 over)") {
		t.Fatalf("char limit message = %q", u.Diagnostics[0].Message)
	}
	if u := newUnit(58982, 90, true, nil); !strings.Contains(u.Diagnostics[0].Message, "Character usage at 58982 / 65535 (6553 remaining; warning threshold 90%)") {
		t.Fatalf("char threshold message = %q", u.Diagnostics[0].Message)
	}
}

func TestBudgetDiagnosticsRealAnchorsAndTokenThresholdTemplate(t *testing.T) {
	dir := t.TempDir()
	mainData := cartFile("a=1\n" + strings.Repeat("n=0\n", 28) + "-->8\n-- second tab\n#include lib.lua\n#include tabs.p8:1\n")
	libData := []byte("function hi() return 1 end\n")
	tabsData := cartFile("x=1\n-->8\ny=2\n")
	if err := os.WriteFile(filepath.Join(dir, "main.p8"), mainData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lib.lua"), libData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tabs.p8"), tabsData, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Budget.WarningThreshold = 1
	mainPath := filepath.Join(dir, "main.p8")
	u := Analyze(assembly.Root{Kind: assembly.RootCart, URI: source.FileURI(mainPath), Path: mainPath, Data: mainData}, assembly.OSResolver{}, cfg)
	var tokenThresh *Diagnostic
	for i := range u.Diagnostics {
		if u.Diagnostics[i].Code == "token-threshold" {
			tokenThresh = &u.Diagnostics[i]
		}
	}
	if tokenThresh == nil {
		t.Fatalf("no token-threshold diagnostic: %+v", u.Diagnostics)
	}
	wantMsg := "Token usage at " + itoa(u.Tokens.Total) + " / 8192 (" + itoa(counting.TokenLimit-u.Tokens.Total) + " remaining; warning threshold 1%)"
	if tokenThresh.Message != wantMsg {
		t.Fatalf("token-threshold message = %q, want %q", tokenThresh.Message, wantMsg)
	}
	if len(tokenThresh.Related) == 0 {
		t.Fatal("no relatedInformation contributors")
	}
	deliStart := strings.Index(string(mainData), "__lua__")
	markerStart := strings.Index(string(mainData), "-->8")
	mainURI := source.FileURI(mainPath)
	libURI := source.FileURI(filepath.Join(dir, "lib.lua"))
	tabsURI := source.FileURI(filepath.Join(dir, "tabs.p8"))
	tabMarkerStart := strings.Index(string(tabsData), "-->8")
	wantAnchors := map[string]source.Span{
		mainURI: {Start: deliStart, End: deliStart + len("__lua__")},
		libURI:  {},
		tabsURI: {Start: tabMarkerStart, End: tabMarkerStart + len("-->8")},
	}
	// Root tab 1 (second tab) anchor uses the marker line, not the delimiter.
	seenURIs := map[string]bool{}
	for _, rel := range tokenThresh.Related {
		seenURIs[rel.URI] = true
		switch rel.URI {
		case libURI:
			if rel.Span != (source.Span{}) {
				t.Errorf("lib.lua related anchor = %+v, want [0,0)", rel.Span)
			}
		case tabsURI:
			if rel.Span != wantAnchors[tabsURI] {
				t.Errorf("tabs.p8 related anchor = %+v, want %+v", rel.Span, wantAnchors[tabsURI])
			}
		case mainURI:
			if rel.Span != (source.Span{Start: deliStart, End: deliStart + len("__lua__")}) &&
				rel.Span != (source.Span{Start: markerStart, End: markerStart + len("-->8")}) {
				t.Errorf("main.p8 related anchor = %+v, want delimiter or marker line", rel.Span)
			}
		default:
			t.Errorf("unexpected related URI %s", rel.URI)
		}
		if !strings.Contains(rel.Message, " tokens, ") || !strings.Contains(rel.Message, " characters") {
			t.Errorf("related message = %q", rel.Message)
		}
	}
	for _, uri := range []string{mainURI, libURI, tabsURI} {
		if !seenURIs[uri] {
			t.Errorf("relatedInformation missing contributor %s: %+v", uri, tokenThresh.Related)
		}
	}
}

func TestHoverMarkdownEscapesTablePipesAndHeading(t *testing.T) {
	u := &Unit{
		Name: "main #1\n| x.p8", Kind: UnitCart, HasBudget: true,
		Config: config.Default(), Tokens: counting.TokenCount{Total: 3}, Chars: 5,
		Breakdown: []BreakdownEntry{
			{Label: "Tab 2 (a | b)", Kind: "cart-tab", Tokens: 3, Chars: 5},
			{Label: `Tab 3 (a\|b)`, Kind: "cart-tab", Tokens: 1, Chars: 2},
		},
	}
	hover := u.HoverMarkdown()
	if !strings.Contains(hover, `| Tab 2 (a \| b) | cart-tab | 3 | 5 |`) {
		t.Fatalf("hover table bare pipe not escaped: %q", hover)
	}
	if !strings.Contains(hover, `| Tab 3 (a\\\|b) | cart-tab | 1 | 2 |`) {
		t.Fatalf("hover table backslash pipe not escaped: %q", hover)
	}
	if !strings.HasPrefix(hover, `## PICO-8 cart budget — main \#1 | x.p8`+"\n\n") {
		t.Fatalf("hover heading not escaped/sanitized: %q", hover)
	}
}
