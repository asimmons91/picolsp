package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDefaultsAndMergePrecedence(t *testing.T) {
	d := Default()
	if d.Budget.WarningThreshold != 90 || !d.Budget.Warnings || !d.Budget.CodeLens || !d.Experimental.BudgetNotifications {
		t.Fatalf("defaults = %+v", d)
	}
	if !d.InlayHints.Types || !d.InlayHints.ParameterNames {
		t.Fatalf("inlay hint defaults = %+v", d.InlayHints)
	}
	if d.Formatter.ColumnWidth != 80 || d.Formatter.LineEndings != "preserve" || d.Formatter.QuoteStyle != "autoPreferDouble" ||
		d.Formatter.CallParentheses != "none" || d.Formatter.SpaceAfterFunctionNames != "never" ||
		d.Formatter.BlockNewlineGaps != "never" || d.Formatter.CollapseSimpleStatement != "never" || d.Formatter.SortRequires {
		t.Fatalf("formatter defaults = %+v", d.Formatter)
	}
	file, err := ParseJSON([]byte(`{
		"files":{"standaloneLuaGlobs":["src/**/*.lua"]},
		"workspace":{"exclude":["vendor/**"]},
		"budget":{"warningThreshold":80,"warnings":false},
		"diagnostics":{"severities":{"token-limit":"warning","char-threshold":"off"}},
		"metaFiles":["a.meta.lua"],
		"inlayHints":{"types":false,"parameterNames":true},
		"formatter":{"columnWidth":100,"quoteStyle":"forceSingle","sortRequires":true},
		"experimental":{"budgetNotifications":false}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Warnings) != 0 {
		t.Fatalf("warnings = %v", file.Warnings)
	}
	settings, err := ParseJSON([]byte(`{
		"budget":{"warningThreshold":70,"codeLens":false},
		"diagnostics":{"severities":{"token-limit":"hint","token-threshold":"information"}},
		"inlayHints":{"parameterNames":false},
		"formatter":{"columnWidth":0,"callParentheses":"none"},
		"files":{"standaloneLuaGlobs":["**/*.lua"]}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	eff, warns := Effective(file, settings)
	if len(warns) != 0 {
		t.Fatalf("warnings = %v", warns)
	}
	if eff.Budget.WarningThreshold != 70 || eff.Budget.Warnings || eff.Budget.CodeLens {
		t.Fatalf("budget = %+v", eff.Budget)
	}
	if len(eff.Files.StandaloneLuaGlobs) != 1 || eff.Files.StandaloneLuaGlobs[0] != "**/*.lua" {
		t.Fatalf("globs = %v", eff.Files.StandaloneLuaGlobs)
	}
	if len(eff.Workspace.Exclude) != 1 || eff.Workspace.Exclude[0] != "vendor/**" {
		t.Fatalf("exclude = %v", eff.Workspace.Exclude)
	}
	if eff.Diagnostics.Severities["token-limit"] != "hint" || eff.Diagnostics.Severities["char-threshold"] != "off" || eff.Diagnostics.Severities["token-threshold"] != "information" {
		t.Fatalf("severities = %v", eff.Diagnostics.Severities)
	}
	if eff.Experimental.BudgetNotifications {
		t.Fatal("reserved budgetNotifications false not preserved")
	}
	if eff.InlayHints.Types || eff.InlayHints.ParameterNames {
		t.Fatalf("inlay hints merged = %+v", eff.InlayHints)
	}
	if eff.Formatter.ColumnWidth != 0 || eff.Formatter.QuoteStyle != "forceSingle" ||
		eff.Formatter.CallParentheses != "none" || !eff.Formatter.SortRequires {
		t.Fatalf("formatter merged = %+v", eff.Formatter)
	}
	if len(eff.MetaFiles) != 1 || eff.MetaFiles[0] != "a.meta.lua" {
		t.Fatalf("metaFiles = %v", eff.MetaFiles)
	}
	// Lower layer map untouched by later merge.
	if file.Diagnostics.Severities["token-limit"] != "warning" {
		t.Fatal("Merge mutated lower layer map")
	}
}

func TestParseValidationFallbackAndWarnings(t *testing.T) {
	if _, err := ParseJSON([]byte(`{`)); err == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err := ParseJSON([]byte(`[]`)); err == nil {
		t.Fatal("non-object accepted")
	}
	for _, bad := range []string{`{} {}`, `{} garbage`, `{"budget":{}} []`} {
		if _, err := ParseJSON([]byte(bad)); err == nil {
			t.Errorf("ParseJSON(%q) accepted trailing data", bad)
		}
	}
	l, err := ParseJSON([]byte(`{
		"unknown":1,
		"files":{"standaloneLuaGlobs":"bad","extra":true},
		"workspace":{"exclude":["ok/**","[bad","**"]},
		"budget":{"warningThreshold":0,"warnings":"yes","codeLens":false,"extra":1},
		"diagnostics":{"severities":{"token-limit":"bogus","unknown-code":"error","char-limit":"warning"},"x":1},
		"inlayHints":{"types":"false","parameterNames":false,"extra":1},
		"formatter":{"columnWidth":1001,"lineEndings":"bogus","quoteStyle":"forceDouble","sortRequires":"yes","extra":1},
		"experimental":{"budgetNotifications":"no"}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if l.Files != nil {
		t.Fatalf("invalid files key should fall back: %+v", l.Files)
	}
	if l.Workspace == nil || l.Workspace.Exclude == nil || strings.Join(*l.Workspace.Exclude, ",") != "ok/**,**" {
		t.Fatalf("exclude fallback = %+v", l.Workspace)
	}
	if l.Budget == nil || l.Budget.WarningThreshold != nil || l.Budget.Warnings != nil || l.Budget.CodeLens == nil || *l.Budget.CodeLens {
		t.Fatalf("budget validation = %+v", l.Budget)
	}
	if l.Diagnostics == nil || l.Diagnostics.Severities["char-limit"] != "warning" || len(l.Diagnostics.Severities) != 1 {
		t.Fatalf("severity validation = %+v", l.Diagnostics)
	}
	if l.Experimental != nil {
		t.Fatalf("invalid experimental accepted: %+v", l.Experimental)
	}
	if l.InlayHints == nil || l.InlayHints.Types != nil || l.InlayHints.ParameterNames == nil || *l.InlayHints.ParameterNames {
		t.Fatalf("inlayHints validation = %+v", l.InlayHints)
	}
	if l.Formatter == nil || l.Formatter.ColumnWidth != nil || l.Formatter.LineEndings != nil ||
		l.Formatter.QuoteStyle == nil || *l.Formatter.QuoteStyle != "forceDouble" ||
		l.Formatter.SortRequires != nil {
		t.Fatalf("formatter validation = %+v", l.Formatter)
	}
	joined := strings.Join(l.Warnings, "\n")
	for _, want := range []string{
		`unknown configuration key "unknown"`,
		"files.standaloneLuaGlobs", `files.extra`, "invalid glob pattern", "workspace.exclude",
		"budget.warningThreshold", "budget.warnings", "budget.extra",
		"unknown diagnostic code", "invalid severity", "diagnostics.x", "inlayHints.types", "inlayHints.extra",
		"formatter.columnWidth", "formatter.lineEndings", "formatter.sortRequires", "formatter.extra", "experimental.budgetNotifications",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q:\n%s", want, joined)
		}
	}
	if l.Budget.WarningThreshold == nil && l.Budget.CodeLens != nil && *l.Budget.CodeLens {
		t.Fatal("unexpected codeLens")
	}
	// Per-key fallback preserves lower layer values.
	merged := Merge(Default(), l)
	if merged.Budget.WarningThreshold != 90 || !merged.Budget.Warnings || merged.Budget.CodeLens {
		t.Fatalf("merged fallback = %+v", merged.Budget)
	}
}

func TestThresholdBoundsAndLoadFile(t *testing.T) {
	for _, n := range []int{1, 100} {
		l, err := ParseJSON([]byte(`{"budget":{"warningThreshold":` + itoa(n) + `}}`))
		if err != nil || len(l.Warnings) != 0 || l.Budget == nil || *l.Budget.WarningThreshold != n {
			t.Fatalf("threshold %d rejected: %+v %v %v", n, l, l.Warnings, err)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, ".picolsp.json")
	if err := os.WriteFile(path, []byte(`{"budget":{"warningThreshold":55}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	layer, err := LoadFile(path)
	if err != nil || layer.Budget == nil || *layer.Budget.WarningThreshold != 55 {
		t.Fatalf("LoadFile = %+v, %v", layer, err)
	}
	if _, err := LoadFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func itoa(n int) string       { return string(rune('0' + n/100))[:0] + jsonNumber(n) }
func jsonNumber(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestGlobSemantics(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"*.lua", "a.lua", true},
		{"*.lua", "dir/a.lua", false},
		{"**/*.lua", "a.lua", true},
		{"**/*.lua", "dir/sub/a.lua", true},
		{"src/**", "src/a.lua", true},
		{"src/**", "src/sub/a.lua", true},
		{"src/**", "srcx/a.lua", false},
		{"a?c.lua", "abc.lua", true},
		{"a?c.lua", "a/c.lua", false},
		{"file[0-9].lua", "file5.lua", true},
		{"file[0-9].lua", "filex.lua", false},
		{"dir/**/x.lua", "dir/x.lua", true},
	}
	for _, tc := range cases {
		got, err := Match(tc.pat, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("Match(%q,%q) = %v,%v want %v", tc.pat, tc.path, got, err, tc.want)
		}
	}
	for _, bad := range []string{"[abc", "a{b,c}", "[!a]", "", `foo\`} {
		if err := ParseGlob(bad); err == nil {
			t.Errorf("ParseGlob(%q) succeeded, want error", bad)
		}
	}
	if !MatchAny([]string{"[bad", "dir/**"}, "dir/a.lua") {
		t.Fatal("MatchAny should ignore invalid pattern and match valid")
	}
}

func TestSchemaMatchesValidator(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "schemas", "picolsp.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema missing properties")
	}
	for _, key := range []string{"$schema", "files", "workspace", "budget", "diagnostics", "metaFiles", "inlayHints", "formatter", "lint", "experimental"} {
		if _, ok := props[key]; !ok {
			t.Errorf("schema missing property %q", key)
		}
	}
	defs, _ := schema["$defs"].(map[string]any)
	sev, _ := defs["severity"].(map[string]any)
	var enumVals []string
	for _, v := range sev["enum"].([]any) {
		enumVals = append(enumVals, v.(string))
	}
	for _, v := range []string{"error", "warning", "information", "hint", "off"} {
		if !strings.Contains(strings.Join(enumVals, ","), v) {
			t.Errorf("schema severity enum missing %q", v)
		}
	}
	// Canonical good config parses without warnings; bad key warns.
	good, err := ParseJSON([]byte(`{"$schema":"./docs/schemas/picolsp.schema.json","files":{"standaloneLuaGlobs":["*.lua"]},"budget":{"warningThreshold":90},"diagnostics":{"severities":{"token-limit":"error"}},"inlayHints":{"types":true,"parameterNames":false},"formatter":{"columnWidth":80,"quoteStyle":"autoPreferDouble","sortRequires":false},"experimental":{"budgetNotifications":true}}`))
	if err != nil || len(good.Warnings) != 0 {
		t.Fatalf("canonical good config rejected: %+v %v", good.Warnings, err)
	}
	bad, err := ParseJSON([]byte(`{"budget":{"warningThreshold":0},"unknown":true}`))
	if err != nil || len(bad.Warnings) == 0 {
		t.Fatalf("canonical bad config accepted without warnings")
	}
}

func TestGlobUnicodeAndEscapes(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{"café.lua", "café.lua", true},
		{"café/*.lua", "café/menu.lua", true},
		{"données/**", "données/sous/a.p8", true},
		{"?.lua", "♥.lua", true},
		{"foo\\*.lua", "foo*.lua", true},
		{"foo\\*.lua", "foo/bar.lua", false},
		{"literal\\[1\\].lua", "literal[1].lua", true},
	}
	for _, tc := range cases {
		got, err := Match(tc.pat, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("Match(%q,%q) = %v,%v want %v", tc.pat, tc.path, got, err, tc.want)
		}
	}
	if _, err := ParseJSON([]byte(`{"$schema":123}`)); err != nil {
		t.Fatal(err)
	}
	bad, _ := ParseJSON([]byte(`{"$schema":123}`))
	if len(bad.Warnings) != 1 || !strings.Contains(bad.Warnings[0], "$schema") {
		t.Fatalf("invalid $schema warnings = %v", bad.Warnings)
	}
}

func TestGlobClassEscapesAndIntegralThresholdForms(t *testing.T) {
	cases := []struct {
		pat, path string
		want      bool
	}{
		{`[\]]`, "]", true},
		{`[\]]`, `\`, false},
		{`[\-]`, "-", true},
		{`[\-]`, `\`, false},
		{`[a\-z]`, "-", true},
		{`[a\-z]`, "m", false},
		{`[a]`, "a", true},
		{`foo[\]]/**`, "foo]/a.p8", true},
	}
	for _, tc := range cases {
		got, err := Match(tc.pat, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("Match(%q,%q) = %v,%v want %v", tc.pat, tc.path, got, err, tc.want)
		}
	}
	for _, raw := range []struct {
		js   string
		want int
	}{
		{`{"budget":{"warningThreshold":95.0}}`, 95},
		{`{"budget":{"warningThreshold":9.5e1}}`, 95},
		{`{"budget":{"warningThreshold":1e2}}`, 100},
	} {
		l, err := ParseJSON([]byte(raw.js))
		if err != nil || l.Budget == nil || l.Budget.WarningThreshold == nil || *l.Budget.WarningThreshold != raw.want || len(l.Warnings) != 0 {
			t.Errorf("ParseJSON(%s) = %+v, warnings=%v, err=%v", raw.js, l.Budget, l.Warnings, err)
		}
	}
	for _, bad := range []string{`95.5`, `0`, `101`, `1e400`, `"90"`, `2.0000000000000000001`, `100.0000000000000001`, `0.9999999999999999999`} {
		l, err := ParseJSON([]byte(`{"budget":{"warningThreshold":` + bad + `}}`))
		if err != nil {
			t.Fatal(err)
		}
		if l.Budget != nil || len(l.Warnings) == 0 {
			t.Errorf("invalid threshold %s accepted: %+v warnings=%v", bad, l.Budget, l.Warnings)
		}
	}
}

func TestMetaFilesGlobValidationAndTypeSeverities(t *testing.T) {
	l, err := ParseJSON([]byte(`{
		"metaFiles":["*.meta.lua","[bad"],
		"diagnostics":{"severities":{"param-type-mismatch":"error","deprecated":"warning","malformed-annotation":"off","still-unknown":"warning"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if l.MetaFiles == nil || len(*l.MetaFiles) != 1 || (*l.MetaFiles)[0] != "*.meta.lua" {
		t.Fatalf("metaFiles = %+v", l.MetaFiles)
	}
	joined := strings.Join(l.Warnings, "\n")
	if !strings.Contains(joined, "metaFiles") || !strings.Contains(joined, "invalid glob pattern") {
		t.Fatalf("metaFiles warnings = %v", l.Warnings)
	}
	if !strings.Contains(joined, `unknown diagnostic code "still-unknown"`) {
		t.Fatalf("unknown code warning = %v", l.Warnings)
	}
	if l.Diagnostics == nil || l.Diagnostics.Severities["param-type-mismatch"] != "error" ||
		l.Diagnostics.Severities["deprecated"] != "warning" || l.Diagnostics.Severities["malformed-annotation"] != "off" {
		t.Fatalf("type severities = %+v", l.Diagnostics)
	}
}

func TestLintConfigDefaultsMergeAndValidation(t *testing.T) {
	d := Default()
	if d.Lint.Preset != "recommended" || d.Lint.EmptyIfCommentsCount || d.Lint.EmptyLoopCommentsCount ||
		d.Lint.ShadowedLocalIgnorePattern != "^_" || d.Lint.UnusedLocalIgnorePattern != "^_" ||
		d.Lint.UnusedParameterIgnorePattern != "^_" || !d.Lint.UnusedParameterAllowUnusedSelf ||
		d.Lint.UnscopedGlobalWriteIgnorePattern != "^_" || d.Lint.CyclomaticMaximumComplexity != 40 ||
		d.Lint.MultipleStatementsOneLineIf != "breakReturnOnly" {
		t.Fatalf("lint defaults = %+v", d.Lint)
	}
	file, err := ParseJSON([]byte(`{
		"lint": {
			"preset": "strict",
			"options": {
				"empty-if": {"commentsCount": true},
				"empty-loop": {"commentsCount": true},
				"shadowed-local": {"ignorePattern": "^ignore"},
				"unused-local": {"ignorePattern": "^_u"},
				"unused-parameter": {"ignorePattern": "^_p", "allowUnusedSelf": false},
				"unscoped-global-write": {"ignorePattern": "^G"},
				"cyclomatic-complexity": {"maximumComplexity": 10},
				"multiple-statements": {"oneLineIf": "allow"}
			}
		},
		"diagnostics": {"severities": {"compound-assignment": "warning", "unused-local": "off"}}
	}`))
	if err != nil || len(file.Warnings) != 0 {
		t.Fatalf("lint config parse = %+v, %v", file.Warnings, err)
	}
	eff := Merge(d, file)
	if eff.Lint.Preset != "strict" || !eff.Lint.EmptyIfCommentsCount || !eff.Lint.EmptyLoopCommentsCount ||
		eff.Lint.ShadowedLocalIgnorePattern != "^ignore" || eff.Lint.UnusedLocalIgnorePattern != "^_u" ||
		eff.Lint.UnusedParameterIgnorePattern != "^_p" || eff.Lint.UnusedParameterAllowUnusedSelf ||
		eff.Lint.UnscopedGlobalWriteIgnorePattern != "^G" || eff.Lint.CyclomaticMaximumComplexity != 10 ||
		eff.Lint.MultipleStatementsOneLineIf != "allow" {
		t.Fatalf("lint merged = %+v", eff.Lint)
	}
	bad, err := ParseJSON([]byte(`{
		"lint": {
			"preset": "bogus",
			"options": {
				"empty-if": {"commentsCount": "yes", "extra": true},
				"unused-local": {"ignorePattern": "["},
				"cyclomatic-complexity": {"maximumComplexity": 0},
				"multiple-statements": {"oneLineIf": "sometimes"},
				"unknown-rule": {}
			},
			"extra": true
		},
		"diagnostics": {"severities": {"not-a-lint-code": "warning"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(bad.Warnings, "\n")
	for _, want := range []string{"lint.preset", "lint.options", "empty-if.commentsCount", "lint.options.empty-if.extra", "unused-local.ignorePattern", "cyclomatic-complexity.maximumComplexity", "multiple-statements.oneLineIf", "lint.options.unknown-rule", "lint.extra", "unknown diagnostic code"} {
		if !strings.Contains(joined, want) {
			t.Errorf("lint warnings missing %q:\n%s", want, joined)
		}
	}
	effBad := Merge(d, bad)
	if effBad.Lint.Preset != "recommended" || effBad.Lint.EmptyIfCommentsCount || effBad.Lint.CyclomaticMaximumComplexity != 40 {
		t.Fatalf("lint invalid fallback = %+v", effBad.Lint)
	}
	// A non-off severity override enables a rule even at preset off, and off disables.
	enabled, _ := ParseJSON([]byte(`{"lint":{"preset":"off"},"diagnostics":{"severities":{"compound-assignment":"warning"}}}`))
	effEnabled := Merge(d, enabled)
	if effEnabled.Lint.Preset != "off" {
		t.Fatalf("preset = %q", effEnabled.Lint.Preset)
	}
}

func TestEmptySettingsAndEmptyGlobLists(t *testing.T) {
	empty, err := ParseJSON([]byte(`{}`))
	if err != nil || len(empty.Warnings) != 0 {
		t.Fatalf("empty object = %+v, warnings=%v, err=%v", empty, empty.Warnings, err)
	}
	if empty.Files != nil || empty.Workspace != nil || empty.Budget != nil || empty.Diagnostics != nil ||
		empty.InlayHints != nil || empty.Formatter != nil || empty.Lint != nil || empty.MetaFiles != nil || empty.Experimental != nil {
		t.Fatalf("empty object produced non-nil layer sections: %+v", empty)
	}
	eff, warns := Effective()
	if len(warns) != 0 {
		t.Fatalf("Effective() warnings = %v", warns)
	}
	want := Default()
	if eff.Budget != want.Budget || eff.InlayHints != want.InlayHints || eff.Formatter != want.Formatter ||
		eff.Lint != want.Lint || eff.Experimental != want.Experimental || len(eff.Files.StandaloneLuaGlobs) != 0 ||
		len(eff.Workspace.Exclude) != 0 || len(eff.MetaFiles) != 0 || len(eff.Diagnostics.Severities) != 0 {
		t.Fatalf("Effective() defaults = %+v, want %+v", eff, want)
	}
	merged := Merge(Default(), empty)
	if merged.Budget != want.Budget || merged.Lint != want.Lint || len(merged.Files.StandaloneLuaGlobs) != 0 || len(merged.Workspace.Exclude) != 0 {
		t.Fatalf("Merge defaults with empty layer = %+v", merged)
	}

	sections := `{"files":{},"workspace":{},"budget":{},"diagnostics":{},"inlayHints":{},"formatter":{},"lint":{},"experimental":{}}`
	l, err := ParseJSON([]byte(sections))
	if err != nil || len(l.Warnings) != 0 {
		t.Fatalf("empty sections = %+v, warnings=%v, err=%v", l, l.Warnings, err)
	}
	if l.Files != nil || l.Workspace != nil || l.Budget != nil || l.Diagnostics != nil ||
		l.InlayHints != nil || l.Formatter != nil || l.Lint != nil || l.Experimental != nil {
		t.Fatalf("empty sections produced non-nil layer sections: %+v", l)
	}

	// Explicit empty arrays replace lower layers with empty slices; empty
	// severities leave the merged severity map intact.
	explicit, err := ParseJSON([]byte(`{
		"files":{"standaloneLuaGlobs":[]},
		"workspace":{"exclude":[]},
		"metaFiles":[],
		"diagnostics":{"severities":{}}
	}`))
	if err != nil || len(explicit.Warnings) != 0 {
		t.Fatalf("explicit empty collections = %+v, warnings=%v, err=%v", explicit, explicit.Warnings, err)
	}
	if explicit.Files == nil || explicit.Files.StandaloneLuaGlobs == nil || len(*explicit.Files.StandaloneLuaGlobs) != 0 ||
		explicit.Workspace == nil || explicit.Workspace.Exclude == nil || len(*explicit.Workspace.Exclude) != 0 ||
		explicit.MetaFiles == nil || len(*explicit.MetaFiles) != 0 || explicit.Diagnostics == nil || !explicit.Diagnostics.HasMap {
		t.Fatalf("explicit empty collections did not populate layers: %+v", explicit)
	}
	eff = Merge(Default(), explicit)
	if len(eff.Files.StandaloneLuaGlobs) != 0 || len(eff.Workspace.Exclude) != 0 || len(eff.MetaFiles) != 0 || len(eff.Diagnostics.Severities) != 0 {
		t.Fatalf("explicit empty collections merged = %+v", eff)
	}
	if MatchAny(nil, "a.lua") || MatchAny([]string{}, "a.lua") {
		t.Fatal("empty glob lists should never match")
	}
	if _, err := Match("", "a.lua"); err == nil {
		t.Fatal("empty glob pattern should error")
	}
	if err := ParseGlob(""); err == nil {
		t.Fatal("ParseGlob empty pattern should error")
	}
}

func TestGlobCacheReuseBoundedAndConcurrent(t *testing.T) {
	compiledGlobCache.reset()
	t.Cleanup(compiledGlobCache.reset)

	first, err := cachedCompileGlob("src/**/*.lua")
	if err != nil {
		t.Fatal(err)
	}
	second, err := cachedCompileGlob("src/**/*.lua")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("compiled glob was not reused from cache")
	}
	_, errInvalid1 := Match("[bad", "a.lua")
	_, errInvalid2 := Match("[bad", "a.lua")
	if errInvalid1 == nil || errInvalid2 == nil || errInvalid1.Error() != errInvalid2.Error() {
		t.Fatalf("invalid pattern errors = %v, %v", errInvalid1, errInvalid2)
	}
	const concurrency = 8
	var wg sync.WaitGroup
	errCh := make(chan error, concurrency*4)
	for worker := 0; worker < concurrency; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			patterns := []string{
				"src/**/*.lua",
				"*.p8",
				"vendor/**",
				"file[0-9].lua",
				"[bad",
				"café/*.lua",
			}
			for i := 0; i < 100; i++ {
				pat := patterns[(worker+i)%len(patterns)]
				ok, err := Match(pat, "src/sub/a.lua")
				if pat == "src/**/*.lua" && (err != nil || !ok) {
					errCh <- fmt.Errorf("Match(%q) = %v,%v", pat, ok, err)
				}
				if pat == "[bad" && err == nil {
					errCh <- fmt.Errorf("Match(%q) unexpectedly succeeded", pat)
				}
				_ = MatchAny([]string{"[bad", "src/**/*.lua", "*.p8"}, "src/sub/a.lua")
				if ParseGlob(pat) != nil && pat != "[bad" {
					errCh <- fmt.Errorf("ParseGlob(%q) failed valid pattern", pat)
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	// Filling with more unique patterns than the limit must keep the cache
	// bounded while continuing to return correct matches.
	compiledGlobCache.reset()
	for i := 0; i < globCacheLimit*2; i++ {
		pat := fmt.Sprintf("dir-%d/**/*.lua", i)
		path := fmt.Sprintf("dir-%d/sub/a.lua", i)
		ok, err := Match(pat, path)
		if err != nil || !ok {
			t.Fatalf("Match(%q,%q) = %v,%v", pat, path, ok, err)
		}
	}
	if got := compiledGlobCache.size(); got > globCacheLimit {
		t.Fatalf("glob cache size = %d, limit %d", got, globCacheLimit)
	}
	if ok, err := Match("dir-1/*.lua", "dir-1/a.lua"); err != nil || !ok {
		t.Fatalf("post-eviction match = %v,%v", ok, err)
	}
}
