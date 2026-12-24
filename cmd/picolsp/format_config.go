package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/format"
)

type formatOptionPatch struct {
	InsertSpaces            *bool
	TabSize                 *int
	ColumnWidth             *int
	LineEndings             *format.LineEndings
	QuoteStyle              *format.QuoteStyle
	CallParentheses         *format.CallParentheses
	SpaceAfterFunctionNames *format.SpaceAfterFunctionNames
	BlockNewlineGaps        *format.BlockNewlineGaps
	CollapseSimpleStatement *format.CollapseSimpleStatement
	SortRequires            *bool
}

func (p formatOptionPatch) apply(o *format.Options) {
	if p.InsertSpaces != nil {
		o.InsertSpaces = *p.InsertSpaces
	}
	if p.TabSize != nil {
		o.TabSize = *p.TabSize
	}
	if p.ColumnWidth != nil {
		o.ColumnWidth = *p.ColumnWidth
	}
	if p.LineEndings != nil {
		o.LineEndings = *p.LineEndings
	}
	if p.QuoteStyle != nil {
		o.QuoteStyle = *p.QuoteStyle
	}
	if p.CallParentheses != nil {
		o.CallParentheses = *p.CallParentheses
	}
	if p.SpaceAfterFunctionNames != nil {
		o.SpaceAfterFunctionNames = *p.SpaceAfterFunctionNames
	}
	if p.BlockNewlineGaps != nil {
		o.BlockNewlineGaps = *p.BlockNewlineGaps
	}
	if p.CollapseSimpleStatement != nil {
		o.CollapseSimpleStatement = *p.CollapseSimpleStatement
	}
	if p.SortRequires != nil {
		o.SortRequires = *p.SortRequires
	}
}

func optionsFromFormatterConfig(cfg config.Config) format.Options {
	o := format.DefaultOptions()
	fc := cfg.Formatter
	if fc.ColumnWidth == 0 {
		o.ColumnWidth = -1
	} else {
		o.ColumnWidth = fc.ColumnWidth
	}
	if fc.LineEndings != "" {
		o.LineEndings = format.LineEndings(fc.LineEndings)
	}
	if fc.QuoteStyle != "" {
		o.QuoteStyle = format.QuoteStyle(fc.QuoteStyle)
	}
	if fc.CallParentheses != "" {
		o.CallParentheses = format.CallParentheses(fc.CallParentheses)
	}
	if fc.SpaceAfterFunctionNames != "" {
		o.SpaceAfterFunctionNames = format.SpaceAfterFunctionNames(fc.SpaceAfterFunctionNames)
	}
	if fc.BlockNewlineGaps != "" {
		o.BlockNewlineGaps = format.BlockNewlineGaps(fc.BlockNewlineGaps)
	}
	if fc.CollapseSimpleStatement != "" {
		o.CollapseSimpleStatement = format.CollapseSimpleStatement(fc.CollapseSimpleStatement)
	}
	o.SortRequires = fc.SortRequires
	return o
}

func canonicalCLIEnum(kind, raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch kind {
	case "line-endings":
		switch v {
		case "preserve", "unix", "windows":
			return v, true
		}
	case "quote-style":
		switch v {
		case "autopreferdouble":
			return "autoPreferDouble", true
		case "autoprefersingle":
			return "autoPreferSingle", true
		case "forcedouble":
			return "forceDouble", true
		case "forcesingle":
			return "forceSingle", true
		}
	case "call-parentheses":
		switch v {
		case "always":
			return "always", true
		case "nosinglestring":
			return "noSingleString", true
		case "nosingletable":
			return "noSingleTable", true
		case "none":
			return "none", true
		case "input":
			return "input", true
		}
	case "space-after-function-names":
		switch v {
		case "never", "definitions", "calls", "always":
			return v, true
		}
	case "block-newline-gaps":
		switch v {
		case "never", "preserve":
			return v, true
		}
	case "collapse-simple-statement":
		switch v {
		case "never", "input", "always":
			return v, true
		case "functiononly":
			return "functionOnly", true
		case "conditionalonly":
			return "conditionalOnly", true
		}
	}
	return "", false
}

func discoverFormatConfigPath(startDir string, searchParents bool) (string, bool) {
	dir := startDir
	found := ""
	for {
		cfgPath := filepath.Join(dir, config.DefaultPath)
		if fi, err := os.Stat(cfgPath); err == nil && !fi.IsDir() {
			found = cfgPath
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil && !searchParents {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if found != "" {
		return found, true
	}
	if searchParents {
		var candidates []string
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			candidates = append(candidates, filepath.Join(xdg, "picolsp", config.DefaultPath))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			candidates = append(candidates, filepath.Join(home, ".config", "picolsp", config.DefaultPath))
		}
		for _, p := range candidates {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p, true
			}
		}
	}
	return "", false
}

type formatConfigResolver struct {
	explicitLayer  *config.Layer
	explicitPath   string
	searchParents  bool
	noEditorConfig bool
	mu             sync.Mutex
	cache          map[string]formatResolvedConfig
}

type formatResolvedConfig struct {
	opts     format.Options
	cfg      config.Config
	warnings []string
}

func loadExplicitConfig(path string) (*config.Layer, string, error) {
	if path == "" {
		return nil, "", errors.New("empty config path")
	}
	layer, err := config.LoadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", path, err)
	}
	return &layer, path, nil
}

func (r *formatConfigResolver) resolve(absFile string, startDir string) (format.Options, config.Config, []string, error) {
	if absFile == "" {
		absFile = filepath.Join(startDir, "stdin.lua")
	}
	if startDir == "" {
		startDir = filepath.Dir(absFile)
	}
	key := absFile
	if r.explicitPath != "" {
		key = "explicit:" + r.explicitPath
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cache == nil {
		r.cache = map[string]formatResolvedConfig{}
	}
	if cached, ok := r.cache[key]; ok {
		return cached.opts, cached.cfg, append([]string(nil), cached.warnings...), nil
	}
	cfg := config.Default()
	var warnings []string
	foundConfig := false
	if r.explicitLayer != nil {
		var ws []string
		cfg, ws = config.Effective(*r.explicitLayer)
		for _, w := range ws {
			warnings = append(warnings, r.explicitPath+": "+w)
		}
		foundConfig = true
	} else {
		cfgPath, found := discoverFormatConfigPath(startDir, r.searchParents)
		if found {
			foundConfig = true
			layer, err := config.LoadFile(cfgPath)
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					warnings = append(warnings, cfgPath+": "+err.Error())
				}
			} else {
				var ws []string
				cfg, ws = config.Effective(layer)
				for _, w := range ws {
					warnings = append(warnings, cfgPath+": "+w)
				}
			}
		} else {
			cfg = config.Default()
		}
	}
	opts := optionsFromFormatterConfig(cfg)
	if !foundConfig && !r.noEditorConfig {
		applyEditorConfig(&opts, absFile)
	}
	r.cache[key] = formatResolvedConfig{opts: opts, cfg: cfg, warnings: append([]string(nil), warnings...)}
	return opts, cfg, append([]string(nil), warnings...), nil
}

// resolveCLI resolves per-file config/EditorConfig options then applies CLI
// overrides.
func (r *formatConfigResolver) resolveCLI(absFile, startDir string, patch formatOptionPatch) (format.Options, config.Config, []string, error) {
	opts, cfg, warnings, err := r.resolve(absFile, startDir)
	if err != nil {
		return opts, cfg, warnings, err
	}
	patch.apply(&opts)
	return opts, cfg, warnings, nil
}

// --- EditorConfig ---

type editorConfigSection struct {
	pattern string
	values  map[string]string
	order   []string
}

type editorConfigFile struct {
	root     bool
	sections []editorConfigSection
}

func parseEditorConfig(data []byte) editorConfigFile {
	out := editorConfigFile{}
	cur := -1
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			pattern := strings.TrimSpace(line[1 : len(line)-1])
			out.sections = append(out.sections, editorConfigSection{pattern: pattern, values: map[string]string{}})
			cur = len(out.sections) - 1
			continue
		}
		idx := strings.IndexAny(line, "=:")
		if idx < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:idx]))
		val := strings.ToLower(strings.TrimSpace(line[idx+1:]))
		if cur < 0 {
			if key == "root" && val == "true" {
				out.root = true
			}
			continue
		}
		s := &out.sections[cur]
		if _, exists := s.values[key]; !exists {
			s.order = append(s.order, key)
		}
		s.values[key] = val
	}
	return out
}

func expandBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	depth := 0
	close := -1
	for i := open; i < len(pattern); i++ {
		switch pattern[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				close = i
				goto found
			}
		}
	}
found:
	if close < 0 {
		return []string{pattern}
	}
	inner := pattern[open+1 : close]
	var parts []string
	depth = 0
	start := 0
	for i, c := range inner {
		switch c {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, inner[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, inner[start:])
	var out []string
	for _, part := range parts {
		for _, rest := range expandBraces(pattern[close+1:]) {
			pref := pattern[:open] + part
			out = append(out, pref+rest)
		}
	}
	return out
}

func editorConfigMatch(pattern, rel string) bool {
	rel = filepath.ToSlash(rel)
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	for _, exp := range expandBraces(pattern) {
		exp = strings.TrimPrefix(exp, "/")
		if strings.Contains(exp, "/") {
			if ok, err := config.Match(exp, rel); err == nil && ok {
				return true
			}
			continue
		}
		if ok, err := config.Match(exp, filepath.Base(rel)); err == nil && ok {
			return true
		}
	}
	return false
}

func applyEditorConfig(opts *format.Options, absFile string) {
	dir := filepath.Dir(absFile)
	var files []string
	var parsed []editorConfigFile
	for {
		path := filepath.Join(dir, ".editorconfig")
		if data, err := os.ReadFile(path); err == nil {
			ec := parseEditorConfig(data)
			files = append(files, path)
			parsed = append(parsed, ec)
			if ec.root {
				break
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	// Merge matching properties outermost to innermost so closer files win,
	// and apply EditorConfig `unset` by removing inherited values.
	merged := map[string]string{}
	for i := len(parsed) - 1; i >= 0; i-- {
		ec := parsed[i]
		base := filepath.Dir(files[i])
		rel, err := filepath.Rel(base, absFile)
		if err != nil {
			continue
		}
		for _, sec := range ec.sections {
			if !editorConfigMatch(sec.pattern, rel) {
				continue
			}
			for _, key := range sec.order {
				value := sec.values[key]
				if value == "unset" {
					delete(merged, key)
				} else {
					merged[key] = value
				}
			}
		}
	}
	base := format.DefaultOptions()
	applyEditorConfigValues(&base, merged)
	*opts = base
}

func applyEditorConfigValues(opts *format.Options, values map[string]string) {
	get := func(k string) (string, bool) {
		v, ok := values[k]
		return v, ok
	}
	if v, ok := get("tab_width"); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			opts.TabSize = n
		}
	}
	if v, ok := get("indent_style"); ok {
		switch v {
		case "space":
			opts.InsertSpaces = true
		case "tab":
			opts.InsertSpaces = false
		}
	}
	if v, ok := get("indent_size"); ok {
		if v == "tab" {
			// tab_width (above), if any, defines the width.
		} else if n, err := strconv.Atoi(v); err == nil && n > 0 {
			opts.TabSize = n
		}
	}
	if v, ok := get("end_of_line"); ok {
		switch v {
		case "lf", "cr":
			opts.LineEndings = format.LineEndingsUnix
		case "crlf":
			opts.LineEndings = format.LineEndingsWindows
		}
	}
	if v, ok := get("max_line_length"); ok {
		if v == "off" {
			opts.ColumnWidth = -1
		} else if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			if n == 0 {
				opts.ColumnWidth = -1
			} else {
				opts.ColumnWidth = n
			}
		}
	}
	decodeEnum := func(key, kind string, dst func(string)) {
		if v, ok := get(key); ok {
			if canonical, ok := canonicalCLIEnum(kind, v); ok {
				dst(canonical)
			}
		}
	}
	decodeEnum("picolsp_quote_style", "quote-style", func(v string) { opts.QuoteStyle = format.QuoteStyle(v) })
	decodeEnum("picolsp_call_parentheses", "call-parentheses", func(v string) { opts.CallParentheses = format.CallParentheses(v) })
	decodeEnum("picolsp_space_after_function_names", "space-after-function-names", func(v string) {
		opts.SpaceAfterFunctionNames = format.SpaceAfterFunctionNames(v)
	})
	decodeEnum("picolsp_block_newline_gaps", "block-newline-gaps", func(v string) {
		opts.BlockNewlineGaps = format.BlockNewlineGaps(v)
	})
	decodeEnum("picolsp_collapse_simple_statement", "collapse-simple-statement", func(v string) {
		opts.CollapseSimpleStatement = format.CollapseSimpleStatement(v)
	})
	if v, ok := get("picolsp_sort_requires"); ok {
		switch v {
		case "true":
			opts.SortRequires = true
		case "false":
			opts.SortRequires = false
		}
	}
}
