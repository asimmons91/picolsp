// Package config implements PICO-8 configuration parsing, validation, layering,
// and POSIX-style glob matching. It has no LSP dependencies.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// Config is the effective configuration for a workspace folder or file.
type Config struct {
	Files        FilesConfig
	Workspace    WorkspaceConfig
	Budget       BudgetConfig
	Diagnostics  DiagnosticsConfig
	InlayHints   InlayHintsConfig
	Formatter    FormatterConfig
	Lint         LintConfig
	MetaFiles    []string
	Experimental ExperimentalConfig
}

// LintConfig holds linter preset and per-rule options.
type LintConfig struct {
	Preset                           string
	EmptyIfCommentsCount             bool
	EmptyLoopCommentsCount           bool
	ShadowedLocalIgnorePattern       string
	UnusedLocalIgnorePattern         string
	UnusedParameterIgnorePattern     string
	UnusedParameterAllowUnusedSelf   bool
	UnscopedGlobalWriteIgnorePattern string
	CyclomaticMaximumComplexity      int
	MultipleStatementsOneLineIf      string
}

// FormatterConfig holds formatter style options.
type FormatterConfig struct {
	ColumnWidth             int
	LineEndings             string
	QuoteStyle              string
	CallParentheses         string
	SpaceAfterFunctionNames string
	BlockNewlineGaps        string
	CollapseSimpleStatement string
	SortRequires            bool
}

type FilesConfig struct {
	StandaloneLuaGlobs []string
}

type WorkspaceConfig struct {
	Exclude []string
}

type BudgetConfig struct {
	WarningThreshold int
	Warnings         bool
	CodeLens         bool
}

type DiagnosticsConfig struct {
	Severities map[string]string
}

type InlayHintsConfig struct {
	Types          bool
	ParameterNames bool
}

type ExperimentalConfig struct {
	BudgetNotifications bool
}

// Default returns built-in defaults.
func Default() Config {
	return Config{
		Files:       FilesConfig{StandaloneLuaGlobs: []string{}},
		Workspace:   WorkspaceConfig{Exclude: []string{}},
		Budget:      BudgetConfig{WarningThreshold: 90, Warnings: true, CodeLens: true},
		Diagnostics: DiagnosticsConfig{Severities: map[string]string{}},
		InlayHints:  InlayHintsConfig{Types: true, ParameterNames: true},
		Formatter: FormatterConfig{
			ColumnWidth: 80, LineEndings: "preserve",
			QuoteStyle: "autoPreferDouble", CallParentheses: "none",
			SpaceAfterFunctionNames: "never", BlockNewlineGaps: "never",
			CollapseSimpleStatement: "never", SortRequires: false,
		},
		Lint: LintConfig{
			Preset:               "recommended",
			EmptyIfCommentsCount: false, EmptyLoopCommentsCount: false,
			ShadowedLocalIgnorePattern: "^_", UnusedLocalIgnorePattern: "^_",
			UnusedParameterIgnorePattern: "^_", UnusedParameterAllowUnusedSelf: true,
			UnscopedGlobalWriteIgnorePattern: "^_", CyclomaticMaximumComplexity: 40,
			MultipleStatementsOneLineIf: "breakReturnOnly",
		},
		MetaFiles:    []string{},
		Experimental: ExperimentalConfig{BudgetNotifications: true},
	}
}

// Layer is a validated partial configuration layer.
type Layer struct {
	Files        *FilesLayer
	Workspace    *WorkspaceLayer
	Budget       *BudgetLayer
	Diagnostics  *DiagnosticsLayer
	InlayHints   *InlayHintsLayer
	Formatter    *FormatterLayer
	Lint         *LintLayer
	MetaFiles    *[]string
	Experimental *ExperimentalLayer
	Warnings     []string
}

type LintLayer struct {
	Preset                           *string
	EmptyIfCommentsCount             *bool
	EmptyLoopCommentsCount           *bool
	ShadowedLocalIgnorePattern       *string
	UnusedLocalIgnorePattern         *string
	UnusedParameterIgnorePattern     *string
	UnusedParameterAllowUnusedSelf   *bool
	UnscopedGlobalWriteIgnorePattern *string
	CyclomaticMaximumComplexity      *int
	MultipleStatementsOneLineIf      *string
}

type FormatterLayer struct {
	ColumnWidth             *int
	LineEndings             *string
	QuoteStyle              *string
	CallParentheses         *string
	SpaceAfterFunctionNames *string
	BlockNewlineGaps        *string
	CollapseSimpleStatement *string
	SortRequires            *bool
}

type FilesLayer struct {
	StandaloneLuaGlobs *[]string
}

type WorkspaceLayer struct {
	Exclude *[]string
}

type BudgetLayer struct {
	WarningThreshold *int
	Warnings         *bool
	CodeLens         *bool
}

type DiagnosticsLayer struct {
	Severities map[string]string
	HasMap     bool
}

type InlayHintsLayer struct {
	Types          *bool
	ParameterNames *bool
}

type ExperimentalLayer struct {
	BudgetNotifications *bool
}

var knownDiagnosticCodes = map[string]bool{
	"token-threshold":           true,
	"token-limit":               true,
	"char-threshold":            true,
	"char-limit":                true,
	"param-type-mismatch":       true,
	"missing-parameter":         true,
	"redundant-parameter":       true,
	"return-type-mismatch":      true,
	"assign-type-mismatch":      true,
	"operator-type-mismatch":    true,
	"not-callable":              true,
	"not-indexable":             true,
	"unknown-field":             true,
	"undefined-global":          true,
	"cast-type-mismatch":        true,
	"deprecated":                true,
	"type-declaration-conflict": true,
	"malformed-annotation":      true,
	// Lint diagnostic codes.
	"almost-swapped":            true,
	"duplicate-keys":            true,
	"constant-table-comparison": true,
	"if-same-then-else":         true,
	"ifs-same-cond":             true,
	"type-check-inside-call":    true,
	"suspicious-reverse-loop":   true,
	"unbalanced-assignments":    true,
	"unreachable-code":          true,
	"same-scope-redeclaration":  true,
	"and-or-fallback":           true,
	"empty-if":                  true,
	"empty-loop":                true,
	"conflicting-callbacks":     true,
	"non-global-callback":       true,
	"must-use-call":             true,
	"unused-local":              true,
	"unused-parameter":          true,
	"shadowed-local":            true,
	"compound-assignment":       true,
	"list-append-idiom":         true,
	"print-shorthand":           true,
	"unfolded-sign-literal":     true,
	"call-sugar-parens":         true,
	"unscoped-global-write":     true,
	"misspelled-global":         true,
	"shadowed-builtin":          true,
	"callback-typo":             true,
	"self-comparison":           true,
	"constant-condition":        true,
	"cyclomatic-complexity":     true,
	"parenthese-conditions":     true,
	"multiple-statements":       true,
	"mixed-table":               true,
	"unnecessary-string-escape": true,
}

var severityValues = map[string]bool{
	"error": true, "warning": true, "information": true, "hint": true, "off": true,
}

// LoadFile reads and parses a .picolsp.json layer. File and JSON syntax errors
// are returned as errors so callers can ignore the file and warn once.
func LoadFile(file string) (Layer, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Layer{}, err
	}
	return ParseJSON(data)
}

// ParseJSON parses and validates a JSON configuration object.
func ParseJSON(data []byte) (Layer, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return Layer{}, err
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return Layer{}, errors.New("trailing data after configuration JSON")
	} else if !errors.Is(err, io.EOF) {
		return Layer{}, fmt.Errorf("invalid JSON after configuration object: %w", err)
	}
	var l Layer
	obj, ok := raw.(map[string]any)
	if !ok {
		return Layer{}, errors.New("configuration must be a JSON object")
	}
	parseObject(obj, &l)
	return l, nil
}

func (l *Layer) warn(format string, args ...any) {
	l.Warnings = append(l.Warnings, fmt.Sprintf(format, args...))
}

func parseObject(obj map[string]any, l *Layer) {
	keys := sortedKeys(obj)
	for _, k := range keys {
		v := obj[k]
		switch k {
		case "files":
			if m, ok := v.(map[string]any); ok {
				l.parseFiles(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "files")
			}
		case "workspace":
			if m, ok := v.(map[string]any); ok {
				l.parseWorkspace(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "workspace")
			}
		case "budget":
			if m, ok := v.(map[string]any); ok {
				l.parseBudget(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "budget")
			}
		case "diagnostics":
			if m, ok := v.(map[string]any); ok {
				l.parseDiagnostics(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "diagnostics")
			}
		case "inlayHints":
			if m, ok := v.(map[string]any); ok {
				l.parseInlayHints(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "inlayHints")
			}
		case "formatter":
			if m, ok := v.(map[string]any); ok {
				l.parseFormatter(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "formatter")
			}
		case "lint":
			if m, ok := v.(map[string]any); ok {
				l.parseLint(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "lint")
			}
		case "metaFiles":
			arr, ok := stringArray(v)
			if !ok {
				l.warn("unknown configuration key %q: must be an array of strings", "metaFiles")
				continue
			}
			valid := make([]string, 0, len(arr))
			for _, pat := range arr {
				if _, err := compileGlob(pat); err != nil {
					l.warn("invalid glob pattern %q in metaFiles: %v", pat, err)
					continue
				}
				valid = append(valid, pat)
			}
			l.MetaFiles = &valid
		case "experimental":
			if m, ok := v.(map[string]any); ok {
				l.parseExperimental(m)
			} else {
				l.warn("unknown configuration key %q: must be an object", "experimental")
			}
		case "$schema":
			if _, ok := v.(string); !ok {
				l.warn("invalid configuration value for $schema: expected string")
			}
		default:
			l.warn("unknown configuration key %q", k)
		}
	}
}

func stringArray(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (l *Layer) parseFiles(m map[string]any) {
	fl := &FilesLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "standaloneLuaGlobs":
			arr, ok := stringArray(v)
			if !ok {
				l.warn("invalid configuration value for files.standaloneLuaGlobs: expected array of strings")
				continue
			}
			valid := make([]string, 0, len(arr))
			for _, pat := range arr {
				if _, err := compileGlob(pat); err != nil {
					l.warn("invalid glob pattern %q in files.standaloneLuaGlobs: %v", pat, err)
					continue
				}
				valid = append(valid, pat)
			}
			fl.StandaloneLuaGlobs = &valid
			parsed = true
		default:
			l.warn("unknown configuration key %q", "files."+k)
		}
	}
	if parsed {
		l.Files = fl
	}
}

func (l *Layer) parseWorkspace(m map[string]any) {
	wl := &WorkspaceLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "exclude":
			arr, ok := stringArray(v)
			if !ok {
				l.warn("invalid configuration value for workspace.exclude: expected array of strings")
				continue
			}
			valid := make([]string, 0, len(arr))
			for _, pat := range arr {
				if _, err := compileGlob(pat); err != nil {
					l.warn("invalid glob pattern %q in workspace.exclude: %v", pat, err)
					continue
				}
				valid = append(valid, pat)
			}
			wl.Exclude = &valid
			parsed = true
		default:
			l.warn("unknown configuration key %q", "workspace."+k)
		}
	}
	if parsed {
		l.Workspace = wl
	}
}

func (l *Layer) parseBudget(m map[string]any) {
	bl := &BudgetLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "warningThreshold":
			n, ok := v.(json.Number)
			if !ok {
				l.warn("invalid configuration value for budget.warningThreshold: expected integer 1..100")
				continue
			}
			r, ok := new(big.Rat).SetString(n.String())
			if !ok || r.Denom().Cmp(big.NewInt(1)) != 0 {
				l.warn("invalid configuration value for budget.warningThreshold: expected integer 1..100")
				continue
			}
			num := r.Num()
			if !num.IsInt64() || num.Int64() < 1 || num.Int64() > 100 {
				l.warn("invalid configuration value for budget.warningThreshold: expected integer 1..100")
				continue
			}
			iv := int(num.Int64())
			bl.WarningThreshold = &iv
			parsed = true
		case "warnings":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for budget.warnings: expected boolean")
				continue
			}
			bl.Warnings = &b
			parsed = true
		case "codeLens":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for budget.codeLens: expected boolean")
				continue
			}
			bl.CodeLens = &b
			parsed = true
		default:
			l.warn("unknown configuration key %q", "budget."+k)
		}
	}
	if parsed {
		l.Budget = bl
	}
}

func (l *Layer) parseDiagnostics(m map[string]any) {
	dl := &DiagnosticsLayer{Severities: map[string]string{}}
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "severities":
			sm, ok := v.(map[string]any)
			if !ok {
				l.warn("invalid configuration value for diagnostics.severities: expected object")
				continue
			}
			dl.HasMap = true
			for _, code := range sortedKeys(sm) {
				sv := sm[code]
				if !knownDiagnosticCodes[code] {
					l.warn("unknown diagnostic code %q in diagnostics.severities", code)
					continue
				}
				s, ok := sv.(string)
				if !ok || !severityValues[s] {
					l.warn("invalid severity %v for diagnostic code %q", sv, code)
					continue
				}
				dl.Severities[code] = s
			}
		default:
			l.warn("unknown configuration key %q", "diagnostics."+k)
		}
	}
	if dl.HasMap {
		l.Diagnostics = dl
	}
}

func (l *Layer) parseInlayHints(m map[string]any) {
	il := &InlayHintsLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "types":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for inlayHints.types: expected boolean")
				continue
			}
			il.Types = &b
			parsed = true
		case "parameterNames":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for inlayHints.parameterNames: expected boolean")
				continue
			}
			il.ParameterNames = &b
			parsed = true
		default:
			l.warn("unknown configuration key %q", "inlayHints."+k)
		}
	}
	if parsed {
		l.InlayHints = il
	}
}

var formatterEnumValues = map[string]map[string]bool{
	"lineEndings":             {"preserve": true, "unix": true, "windows": true},
	"quoteStyle":              {"autoPreferDouble": true, "autoPreferSingle": true, "forceDouble": true, "forceSingle": true},
	"callParentheses":         {"always": true, "noSingleString": true, "noSingleTable": true, "none": true, "input": true},
	"spaceAfterFunctionNames": {"never": true, "definitions": true, "calls": true, "always": true},
	"blockNewlineGaps":        {"never": true, "preserve": true},
	"collapseSimpleStatement": {"never": true, "input": true, "functionOnly": true, "conditionalOnly": true, "always": true},
}

func (l *Layer) parseFormatter(m map[string]any) {
	fl := &FormatterLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "columnWidth":
			n, ok := integerValue(v)
			if !ok || n < 0 || n > 1000 {
				l.warn("invalid configuration value for formatter.columnWidth: expected integer 0..1000")
				continue
			}
			iv := int(n)
			fl.ColumnWidth = &iv
			parsed = true
		case "sortRequires":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for formatter.sortRequires: expected boolean")
				continue
			}
			fl.SortRequires = &b
			parsed = true
		case "lineEndings", "quoteStyle", "callParentheses", "spaceAfterFunctionNames", "blockNewlineGaps", "collapseSimpleStatement":
			s, ok := v.(string)
			if !ok || !formatterEnumValues[k][s] {
				l.warn("invalid configuration value for formatter.%s", k)
				continue
			}
			switch k {
			case "lineEndings":
				fl.LineEndings = &s
			case "quoteStyle":
				fl.QuoteStyle = &s
			case "callParentheses":
				fl.CallParentheses = &s
			case "spaceAfterFunctionNames":
				fl.SpaceAfterFunctionNames = &s
			case "blockNewlineGaps":
				fl.BlockNewlineGaps = &s
			case "collapseSimpleStatement":
				fl.CollapseSimpleStatement = &s
			}
			parsed = true
		default:
			l.warn("unknown configuration key %q", "formatter."+k)
		}
	}
	if parsed {
		l.Formatter = fl
	}
}

func (l *Layer) parseLint(m map[string]any) {
	ll := &LintLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "preset":
			s, ok := v.(string)
			if !ok || (s != "off" && s != "recommended" && s != "strict") {
				l.warn("invalid configuration value for lint.preset: expected off, recommended, or strict")
				continue
			}
			ll.Preset = &s
			parsed = true
		case "options":
			om, ok := v.(map[string]any)
			if !ok {
				l.warn("invalid configuration value for lint.options: expected object")
				continue
			}
			if l.parseIntOptions(om, ll) {
				parsed = true
			}
		default:
			l.warn("unknown configuration key %q", "lint."+k)
		}
	}
	if parsed {
		l.Lint = ll
	}
}

func (l *Layer) parseIntOptions(om map[string]any, ll *LintLayer) bool {
	parsed := false
	for _, rule := range sortedKeys(om) {
		v := om[rule]
		obj, ok := v.(map[string]any)
		if !ok {
			l.warn("invalid configuration value for lint.options.%s: expected object", rule)
			continue
		}
		switch rule {
		case "empty-if", "empty-loop":
			for _, k := range sortedKeys(obj) {
				vv := obj[k]
				if k != "commentsCount" {
					l.warn("unknown configuration key %q", "lint.options."+rule+"."+k)
					continue
				}
				b, ok := vv.(bool)
				if !ok {
					l.warn("invalid configuration value for lint.options.%s.commentsCount: expected boolean", rule)
					continue
				}
				if rule == "empty-if" {
					ll.EmptyIfCommentsCount = &b
				} else {
					ll.EmptyLoopCommentsCount = &b
				}
				parsed = true
			}
		case "shadowed-local", "unused-local", "unused-parameter", "unscoped-global-write":
			for _, k := range sortedKeys(obj) {
				vv := obj[k]
				switch k {
				case "ignorePattern":
					pat, ok := vv.(string)
					if !ok {
						l.warn("invalid configuration value for lint.options.%s.ignorePattern: expected string", rule)
						continue
					}
					if _, err := regexp.Compile(pat); err != nil {
						l.warn("invalid configuration value for lint.options.%s.ignorePattern: %v", rule, err)
						continue
					}
					switch rule {
					case "shadowed-local":
						ll.ShadowedLocalIgnorePattern = &pat
					case "unused-local":
						ll.UnusedLocalIgnorePattern = &pat
					case "unused-parameter":
						ll.UnusedParameterIgnorePattern = &pat
					case "unscoped-global-write":
						ll.UnscopedGlobalWriteIgnorePattern = &pat
					}
					parsed = true
				case "allowUnusedSelf":
					if rule != "unused-parameter" {
						l.warn("unknown configuration key %q", "lint.options."+rule+"."+k)
						continue
					}
					b, ok := vv.(bool)
					if !ok {
						l.warn("invalid configuration value for lint.options.%s.allowUnusedSelf: expected boolean", rule)
						continue
					}
					ll.UnusedParameterAllowUnusedSelf = &b
					parsed = true
				default:
					l.warn("unknown configuration key %q", "lint.options."+rule+"."+k)
				}
			}
		case "cyclomatic-complexity":
			for _, k := range sortedKeys(obj) {
				vv := obj[k]
				if k != "maximumComplexity" {
					l.warn("unknown configuration key %q", "lint.options."+rule+"."+k)
					continue
				}
				n, ok := integerValue(vv)
				if !ok || n < 1 || n > 1000 {
					l.warn("invalid configuration value for lint.options.%s.maximumComplexity: expected integer 1..1000", rule)
					continue
				}
				iv := int(n)
				ll.CyclomaticMaximumComplexity = &iv
				parsed = true
			}
		case "multiple-statements":
			for _, k := range sortedKeys(obj) {
				vv := obj[k]
				if k != "oneLineIf" {
					l.warn("unknown configuration key %q", "lint.options."+rule+"."+k)
					continue
				}
				s, ok := vv.(string)
				if !ok || (s != "breakReturnOnly" && s != "allow" && s != "deny") {
					l.warn("invalid configuration value for lint.options.%s.oneLineIf", rule)
					continue
				}
				ll.MultipleStatementsOneLineIf = &s
				parsed = true
			}
		default:
			l.warn("unknown configuration key %q", "lint.options."+rule)
		}
	}
	return parsed
}

func integerValue(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	r, ok := new(big.Rat).SetString(n.String())
	if !ok || r.Denom().Cmp(big.NewInt(1)) != 0 || !r.Num().IsInt64() {
		return 0, false
	}
	return r.Num().Int64(), true
}

func (l *Layer) parseExperimental(m map[string]any) {
	el := &ExperimentalLayer{}
	parsed := false
	for _, k := range sortedKeys(m) {
		v := m[k]
		switch k {
		case "budgetNotifications":
			b, ok := v.(bool)
			if !ok {
				l.warn("invalid configuration value for experimental.budgetNotifications: expected boolean")
				continue
			}
			el.BudgetNotifications = &b
			parsed = true
		default:
			l.warn("unknown configuration key %q", "experimental."+k)
		}
	}
	if parsed {
		l.Experimental = el
	}
}

// Merge applies a later layer over base (maps merge key-wise, arrays replace).
func Merge(base Config, layer Layer) Config {
	out := base
	if layer.Files != nil && layer.Files.StandaloneLuaGlobs != nil {
		out.Files.StandaloneLuaGlobs = append([]string(nil), (*layer.Files.StandaloneLuaGlobs)...)
	}
	if layer.Workspace != nil && layer.Workspace.Exclude != nil {
		out.Workspace.Exclude = append([]string(nil), (*layer.Workspace.Exclude)...)
	}
	if layer.Budget != nil {
		if layer.Budget.WarningThreshold != nil {
			out.Budget.WarningThreshold = *layer.Budget.WarningThreshold
		}
		if layer.Budget.Warnings != nil {
			out.Budget.Warnings = *layer.Budget.Warnings
		}
		if layer.Budget.CodeLens != nil {
			out.Budget.CodeLens = *layer.Budget.CodeLens
		}
	}
	if layer.MetaFiles != nil {
		out.MetaFiles = append([]string(nil), (*layer.MetaFiles)...)
	}
	if layer.Diagnostics != nil && layer.Diagnostics.HasMap {
		if out.Diagnostics.Severities == nil {
			out.Diagnostics.Severities = map[string]string{}
		} else {
			copied := make(map[string]string, len(out.Diagnostics.Severities))
			for k, v := range out.Diagnostics.Severities {
				copied[k] = v
			}
			out.Diagnostics.Severities = copied
		}
		for k, v := range layer.Diagnostics.Severities {
			out.Diagnostics.Severities[k] = v
		}
	}
	if layer.InlayHints != nil {
		if layer.InlayHints.Types != nil {
			out.InlayHints.Types = *layer.InlayHints.Types
		}
		if layer.InlayHints.ParameterNames != nil {
			out.InlayHints.ParameterNames = *layer.InlayHints.ParameterNames
		}
	}
	if layer.Formatter != nil {
		if layer.Formatter.ColumnWidth != nil {
			out.Formatter.ColumnWidth = *layer.Formatter.ColumnWidth
		}
		if layer.Formatter.LineEndings != nil {
			out.Formatter.LineEndings = *layer.Formatter.LineEndings
		}
		if layer.Formatter.QuoteStyle != nil {
			out.Formatter.QuoteStyle = *layer.Formatter.QuoteStyle
		}
		if layer.Formatter.CallParentheses != nil {
			out.Formatter.CallParentheses = *layer.Formatter.CallParentheses
		}
		if layer.Formatter.SpaceAfterFunctionNames != nil {
			out.Formatter.SpaceAfterFunctionNames = *layer.Formatter.SpaceAfterFunctionNames
		}
		if layer.Formatter.BlockNewlineGaps != nil {
			out.Formatter.BlockNewlineGaps = *layer.Formatter.BlockNewlineGaps
		}
		if layer.Formatter.CollapseSimpleStatement != nil {
			out.Formatter.CollapseSimpleStatement = *layer.Formatter.CollapseSimpleStatement
		}
		if layer.Formatter.SortRequires != nil {
			out.Formatter.SortRequires = *layer.Formatter.SortRequires
		}
	}
	if layer.Lint != nil {
		if layer.Lint.Preset != nil {
			out.Lint.Preset = *layer.Lint.Preset
		}
		if layer.Lint.EmptyIfCommentsCount != nil {
			out.Lint.EmptyIfCommentsCount = *layer.Lint.EmptyIfCommentsCount
		}
		if layer.Lint.EmptyLoopCommentsCount != nil {
			out.Lint.EmptyLoopCommentsCount = *layer.Lint.EmptyLoopCommentsCount
		}
		if layer.Lint.ShadowedLocalIgnorePattern != nil {
			out.Lint.ShadowedLocalIgnorePattern = *layer.Lint.ShadowedLocalIgnorePattern
		}
		if layer.Lint.UnusedLocalIgnorePattern != nil {
			out.Lint.UnusedLocalIgnorePattern = *layer.Lint.UnusedLocalIgnorePattern
		}
		if layer.Lint.UnusedParameterIgnorePattern != nil {
			out.Lint.UnusedParameterIgnorePattern = *layer.Lint.UnusedParameterIgnorePattern
		}
		if layer.Lint.UnusedParameterAllowUnusedSelf != nil {
			out.Lint.UnusedParameterAllowUnusedSelf = *layer.Lint.UnusedParameterAllowUnusedSelf
		}
		if layer.Lint.UnscopedGlobalWriteIgnorePattern != nil {
			out.Lint.UnscopedGlobalWriteIgnorePattern = *layer.Lint.UnscopedGlobalWriteIgnorePattern
		}
		if layer.Lint.CyclomaticMaximumComplexity != nil {
			out.Lint.CyclomaticMaximumComplexity = *layer.Lint.CyclomaticMaximumComplexity
		}
		if layer.Lint.MultipleStatementsOneLineIf != nil {
			out.Lint.MultipleStatementsOneLineIf = *layer.Lint.MultipleStatementsOneLineIf
		}
	}
	if layer.Experimental != nil && layer.Experimental.BudgetNotifications != nil {
		out.Experimental.BudgetNotifications = *layer.Experimental.BudgetNotifications
	}
	return out
}

// Effective applies layers in increasing precedence to defaults.
func Effective(layers ...Layer) (Config, []string) {
	cfg := Default()
	var warnings []string
	for _, l := range layers {
		cfg = Merge(cfg, l)
		warnings = append(warnings, l.Warnings...)
	}
	return cfg, warnings
}

// --- Glob matching ---

type compiledGlob struct {
	re *regexp.Regexp
}

func compileGlob(pattern string) (*compiledGlob, error) {
	if pattern == "" {
		return nil, errors.New("empty pattern")
	}
	// Patterns are POSIX-style; backslashes are escapes on every platform, so
	// do not run filepath.ToSlash on the pattern itself.
	p := pattern
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(p); {
		c := p[i]
		switch c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				for i < len(p) && p[i] == '*' {
					i++
				}
				if i < len(p) && p[i] == '/' {
					b.WriteString("(?:.*/)?")
					i++
				} else {
					b.WriteString(".*")
				}
				continue
			}
			b.WriteString("[^/]*")
			i++
		case '?':
			b.WriteString("[^/]")
			i++
		case '[':
			i++
			if i >= len(p) {
				return nil, errors.New("unterminated character class")
			}
			if p[i] == '!' {
				return nil, errors.New("negated character classes are not supported")
			}
			var cb strings.Builder
			cb.WriteByte('[')
			count := 0
			for i < len(p) && p[i] != ']' {
				var r rune
				var size int
				escaped := false
				if p[i] == '\\' {
					if i+1 >= len(p) {
						return nil, errors.New("trailing escape in character class")
					}
					r, size = utf8.DecodeRuneInString(p[i+1:])
					i += 1 + size
					escaped = true
				} else {
					r, size = utf8.DecodeRuneInString(p[i:])
					i += size
				}
				if r == '-' && !escaped {
					cb.WriteByte('-')
				} else {
					switch r {
					case ']', '\\', '^', '-', '[':
						cb.WriteByte('\\')
					}
					cb.WriteRune(r)
				}
				count++
			}
			if i >= len(p) || p[i] != ']' {
				return nil, errors.New("unterminated character class")
			}
			if count == 0 {
				return nil, errors.New("empty character class")
			}
			i++ // consume ']'
			cb.WriteByte(']')
			b.WriteString(cb.String())
		case '\\':
			if i+1 < len(p) {
				r, size := utf8.DecodeRuneInString(p[i+1:])
				b.WriteString(regexp.QuoteMeta(string(r)))
				i += 1 + size
			} else {
				return nil, errors.New("trailing escape")
			}
		case '{', '}':
			return nil, errors.New("brace expansion is not supported")
		default:
			if c >= utf8.RuneSelf {
				r, size := utf8.DecodeRuneInString(p[i:])
				b.WriteString(regexp.QuoteMeta(string(r)))
				i += size
			} else {
				b.WriteString(regexp.QuoteMeta(string(c)))
				i++
			}
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil, err
	}
	return &compiledGlob{re: re}, nil
}

func filepathToSlash(p string) string {
	return filepath.ToSlash(p)
}

const globCacheLimit = 1024

type globCacheEntry struct {
	glob *compiledGlob
	err  error
}

type globCacheStore struct {
	mu      sync.RWMutex
	entries map[string]globCacheEntry
	limit   int
}

func newGlobCache(limit int) *globCacheStore {
	return &globCacheStore{
		entries: make(map[string]globCacheEntry),
		limit:   limit,
	}
}

func (c *globCacheStore) lookup(pattern string) (globCacheEntry, bool) {
	c.mu.RLock()
	entry, ok := c.entries[pattern]
	c.mu.RUnlock()
	return entry, ok
}

func (c *globCacheStore) store(pattern string, entry globCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]globCacheEntry)
	}
	if _, exists := c.entries[pattern]; !exists && c.limit > 0 && len(c.entries) >= c.limit {
		// Bound memory with a simple coarse eviction: drop roughly half the
		// cache so hot patterns survive for a while and misses remain amortized.
		target := c.limit / 2
		for k := range c.entries {
			delete(c.entries, k)
			if len(c.entries) <= target {
				break
			}
		}
	}
	c.entries[pattern] = entry
}

func (c *globCacheStore) reset() {
	c.mu.Lock()
	c.entries = make(map[string]globCacheEntry)
	c.mu.Unlock()
}

func (c *globCacheStore) size() int {
	c.mu.RLock()
	n := len(c.entries)
	c.mu.RUnlock()
	return n
}

var compiledGlobCache = newGlobCache(globCacheLimit)

func cachedCompileGlob(pattern string) (*compiledGlob, error) {
	if entry, ok := compiledGlobCache.lookup(pattern); ok {
		return entry.glob, entry.err
	}
	glob, err := compileGlob(pattern)
	compiledGlobCache.store(pattern, globCacheEntry{glob: glob, err: err})
	return glob, err
}

// Match reports whether a POSIX-style relative path matches pattern.
func Match(pattern, rel string) (bool, error) {
	re, err := cachedCompileGlob(pattern)
	if err != nil {
		return false, err
	}
	rel = strings.TrimPrefix(filepathToSlash(rel), "./")
	return re.re.MatchString(rel), nil
}

// MatchAny reports whether rel matches any pattern; invalid patterns are
// ignored (validation warns separately).
func MatchAny(patterns []string, rel string) bool {
	rel = strings.TrimPrefix(filepathToSlash(rel), "./")
	for _, pat := range patterns {
		if g, err := cachedCompileGlob(pat); err == nil && g.re.MatchString(rel) {
			return true
		}
	}
	return false
}

// ParseGlob validates a glob pattern.
func ParseGlob(pattern string) error {
	_, err := cachedCompileGlob(pattern)
	return err
}

// SeverityOverride returns the configured severity override for code.
func (c Config) SeverityOverride(code string) (string, bool) {
	if c.Diagnostics.Severities == nil {
		return "", false
	}
	v, ok := c.Diagnostics.Severities[code]
	return v, ok
}

// DefaultPath is the workspace-root config filename.
const DefaultPath = ".picolsp.json"
