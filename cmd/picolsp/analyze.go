package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/parser"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func canonicalCLIPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

type cliConfigContext struct {
	cfg       config.Config
	root      string
	warnings  []string
	metaPaths []string
	metaSrcs  []types.MetaSource
	metaBuilt bool
	metaEnv   *types.Env
	metaDiags []types.Diagnostic
}

func findCLIConfigRoot(absFile string) string {
	fileDir := filepath.Dir(absFile)
	dir := fileDir
	found := ""
	for {
		cfgPath := filepath.Join(dir, config.DefaultPath)
		if _, err := os.Stat(cfgPath); err == nil {
			// Keep the outermost ancestor config as the workspace root so a
			// nested .picolsp.json is not treated as an independent project.
			found = dir
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if found == "" {
		return fileDir
	}
	return found
}

func newCLIConfigContext(absFile string) *cliConfigContext {
	ctx := &cliConfigContext{cfg: config.Default()}
	if absFile == "" {
		return ctx
	}
	dir := findCLIConfigRoot(absFile)
	ctx.root = dir
	cfgPath := filepath.Join(dir, config.DefaultPath)
	layer, err := config.LoadFile(cfgPath)
	if err == nil {
		cfg, warns := config.Effective(layer)
		ctx.cfg = cfg
		for _, w := range warns {
			ctx.warnings = append(ctx.warnings, cfgPath+": "+w)
		}
	} else if !os.IsNotExist(err) {
		ctx.warnings = append(ctx.warnings, cfgPath+": "+err.Error())
	}
	if len(ctx.cfg.MetaFiles) > 0 {
		ctx.metaPaths = discoverCLIMetaPaths(dir, ctx.cfg)
		for _, p := range ctx.metaPaths {
			data, err := os.ReadFile(p)
			if err != nil {
				continue
			}
			abs := canonicalCLIPath(p)
			ctx.metaSrcs = append(ctx.metaSrcs, types.MetaSource{
				URI: source.FileURI(abs), Source: append([]byte(nil), data...),
			})
		}
	}
	return ctx
}

func (c *cliConfigContext) isMetaPath(abs string) bool {
	if c == nil {
		return false
	}
	absKeys := cliPathIdentityKeys(abs)
	for _, p := range c.metaPaths {
		for _, k := range cliPathIdentityKeys(p) {
			for _, ak := range absKeys {
				if k == ak {
					return true
				}
			}
		}
	}
	return false
}

func cliSamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	aKeys := cliPathIdentityKeys(a)
	bKeys := cliPathIdentityKeys(b)
	for _, ak := range aKeys {
		for _, bk := range bKeys {
			if ak == bk {
				return true
			}
		}
	}
	return false
}

func (c *cliConfigContext) buildMeta() (*types.Env, []types.Diagnostic) {
	if c == nil || len(c.metaSrcs) == 0 {
		return nil, nil
	}
	if c.metaBuilt {
		return c.metaEnv, c.metaDiags
	}
	c.metaBuilt = true
	c.metaEnv, c.metaDiags = types.BuildEnvironment(catalog.Default(), c.metaSrcs)
	return c.metaEnv, c.metaDiags
}

func cachedCLIConfigContext(cache map[string]*cliConfigContext, absFile string) *cliConfigContext {
	if absFile != "" {
		root := findCLIConfigRoot(absFile)
		if ctx, ok := cache[root]; ok {
			return ctx
		}
		ctx := newCLIConfigContext(absFile)
		cache[root] = ctx
		return ctx
	}
	return newCLIConfigContext(absFile)
}

type cliResolver struct {
	assembly.OSResolver
	metaPaths map[string]bool
}

func cliPathIdentityKeys(path string) []string {
	var keys []string
	add := func(p string) {
		if p == "" {
			return
		}
		k := canonicalCLIPath(p)
		keys = append(keys, k)
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			keys = append(keys, strings.ToLower(k))
		}
	}
	add(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		add(resolved)
	}
	return keys
}

func (r cliResolver) IsMetaPath(path string) bool {
	if len(r.metaPaths) == 0 {
		return false
	}
	for _, k := range cliPathIdentityKeys(path) {
		if r.metaPaths[k] {
			return true
		}
	}
	return false
}

func analyzeCLIRoot(root assembly.Root, ctx *cliConfigContext) *analysis.Unit {
	cfg := config.Default()
	var metaEnv *types.Env
	var resolver assembly.Resolver = assembly.OSResolver{}
	if ctx != nil {
		cfg = ctx.cfg
		if env, _ := ctx.buildMeta(); env != nil {
			metaEnv = env
		}
		if len(ctx.metaPaths) > 0 {
			metaSet := make(map[string]bool, len(ctx.metaPaths))
			for _, p := range ctx.metaPaths {
				for _, k := range cliPathIdentityKeys(p) {
					metaSet[k] = true
				}
			}
			resolver = cliResolver{metaPaths: metaSet}
		}
	}
	return analysis.AnalyzeWithOptions(root, resolver, cfg, analysis.Options{MetaEnv: metaEnv})
}

func analyzeCLIFile(path string, data []byte, kind assembly.RootKind, ctx *cliConfigContext) (*analysis.Unit, string) {
	abs := canonicalCLIPath(path)
	uri := source.FileURI(abs)
	if path == "-" {
		uri = "stdin"
		abs = ""
	}
	root := assembly.Root{Kind: kind, URI: uri, Path: abs, Data: data}
	return analyzeCLIRoot(root, ctx), uri
}

// analyzeCLIStdinWithPath analyzes stdin bytes as if they were rooted at abs,
// preserving relative include resolution for budget checks with --stdin-filepath.
func analyzeCLIStdinWithPath(abs string, data []byte, kind assembly.RootKind, ctx *cliConfigContext) (*analysis.Unit, string) {
	if abs == "" {
		return analyzeCLIFile("-", data, kind, ctx)
	}
	abs = canonicalCLIPath(abs)
	uri := source.FileURI(abs)
	root := assembly.Root{Kind: kind, URI: uri, Path: abs, Data: data}
	return analyzeCLIRoot(root, ctx), uri
}

func analyzeCLIMetaFile(ctx *cliConfigContext, abs string, data []byte) *analysis.Unit {
	uri := source.FileURI(abs)
	cfg := config.Default()
	var env *types.Env
	var rawDiags []types.Diagnostic
	if ctx != nil {
		cfg = ctx.cfg
		env, rawDiags = ctx.buildMeta()
	}
	converted := analysis.ConvertMetaDiagnostics(cfg, rawDiags)
	diags := make([]analysis.Diagnostic, 0, len(converted))
	for _, d := range converted {
		match := d.URI == uri
		if !match {
			if dPath, ok := source.URIToPath(d.URI); ok && cliSamePath(dPath, abs) {
				match = true
			}
		}
		if match {
			d.URI = uri
			diags = append(diags, d)
		}
	}
	sort.SliceStable(diags, func(i, j int) bool {
		a, b := diags[i], diags[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
	tree := parser.Parse(data)
	return &analysis.Unit{
		RootURI: uri, RootPath: abs, Kind: analysis.UnitStandalone,
		Name: filepath.Base(abs), Config: cfg, Tree: tree,
		Tokens: counting.CountTokens(tree.Tokens), Chars: counting.CountChars(data),
		Diagnostics: diags, OriginSources: map[string][]byte{uri: append([]byte(nil), data...)},
		ContentHashes: map[string]string{}, TypeEnv: env,
	}
}

func discoverCLIMetaPaths(root string, cfg config.Config) []string {
	root = canonicalCLIPath(root)
	walkRoot := root
	if fi, err := os.Lstat(root); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if eval, err := filepath.EvalSymlinks(root); err == nil {
			walkRoot = eval
		}
	}
	var paths []string
	_ = filepath.WalkDir(walkRoot, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == walkRoot {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, p)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if config.MatchAny(cfg.Workspace.Exclude, relSlash) {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(p); err != nil || fi.IsDir() || !fi.Mode().IsRegular() {
				return nil
			}
		} else if !d.Type().IsRegular() {
			return nil
		}
		if isBinCartPath(p) || isTextCartPath(p) {
			return nil
		}
		if config.MatchAny(cfg.Workspace.Exclude, relSlash) {
			return nil
		}
		if config.MatchAny(cfg.MetaFiles, relSlash) {
			paths = append(paths, filepath.Join(root, rel))
		}
		return nil
	})
	sort.Strings(paths)
	return paths
}

func warnCLIConfig(stderr io.Writer, warnings []string, seen map[string]bool) {
	for _, w := range warnings {
		if seen[w] {
			continue
		}
		seen[w] = true
		fmt.Fprintf(stderr, "picolsp: %s\n", w)
	}
}

func isBinCartPath(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".p8.png") || strings.HasSuffix(lower, ".p8.rom")
}

func isTextCartPath(path string) bool {
	return strings.HasSuffix(strings.ToLower(path), ".p8") && !isBinCartPath(path)
}

func originDisplayPath(uri, rootPath string, rootURI string) string {
	if uri == rootURI {
		return rootPath
	}
	if p, ok := source.URIToPath(uri); ok {
		if rootPath != "" && rootPath != "-" {
			dir := filepath.Dir(canonicalCLIPath(rootPath))
			if rel, err := filepath.Rel(dir, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return filepath.ToSlash(rel)
			}
		}
		return p
	}
	return uri
}

func lineColForIndex(idx source.LineIndex, srcLen, offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > srcLen {
		offset = srcLen
	}
	line := idx.Line(offset)
	col := offset - idx.Starts[line] + 1
	if col < 1 {
		col = 1
	}
	return line + 1, col
}

func cachedLineCol(cache map[string]source.LineIndex, uri string, src []byte, offset int) (int, int) {
	idx, ok := cache[uri]
	if !ok {
		idx = source.NewLineIndex(src)
		cache[uri] = idx
	}
	return lineColForIndex(idx, len(src), offset)
}
