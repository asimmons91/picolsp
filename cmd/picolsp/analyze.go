package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/catalog"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/types"
)

func canonicalCLIPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

func analyzeCLIFile(path string, data []byte, kind assembly.RootKind) (*analysis.Unit, string) {
	abs := canonicalCLIPath(path)
	uri := source.FileURI(abs)
	if path == "-" {
		uri = "stdin"
		abs = ""
	}
	root := assembly.Root{Kind: kind, URI: uri, Path: abs, Data: data}
	cfg := config.Default()
	var metaEnv *types.Env
	if abs != "" {
		dir := filepath.Dir(abs)
		configRoot := ""
		for {
			cfgPath := filepath.Join(dir, config.DefaultPath)
			if _, err := os.Stat(cfgPath); err == nil {
				if layer, err := config.LoadFile(cfgPath); err == nil {
					cfg, _ = config.Effective(layer)
				}
				configRoot = dir
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
		if configRoot != "" && len(cfg.MetaFiles) > 0 {
			if env := buildCLIMetaEnv(configRoot, cfg.MetaFiles); env != nil {
				metaEnv = env
			}
		}
	}
	unit := analysis.AnalyzeWithOptions(root, assembly.OSResolver{}, cfg, analysis.Options{MetaEnv: metaEnv})
	return unit, uri
}

func buildCLIMetaEnv(root string, patterns []string) *types.Env {
	root = canonicalCLIPath(root)
	var paths []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		if config.MatchAny(patterns, filepath.ToSlash(rel)) {
			paths = append(paths, p)
		}
		return nil
	})
	sort.Strings(paths)
	var sources []types.MetaSource
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		abs := canonicalCLIPath(p)
		sources = append(sources, types.MetaSource{URI: source.FileURI(abs), Source: data})
	}
	if len(sources) == 0 {
		return nil
	}
	env, _ := types.BuildEnvironment(catalog.Default(), sources)
	return env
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

func lineColFor(src []byte, offset int) (int, int) {
	if offset < 0 {
		offset = 0
	}
	if offset > len(src) {
		offset = len(src)
	}
	idx := source.NewLineIndex(src)
	line := idx.Line(offset)
	col := offset - idx.Starts[line] + 1
	if col < 1 {
		col = 1
	}
	return line + 1, col
}
