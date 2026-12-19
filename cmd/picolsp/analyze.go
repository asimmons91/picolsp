package main

import (
	"path/filepath"
	"strings"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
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
	unit := analysis.Analyze(root, assembly.OSResolver{}, config.Default())
	return unit, uri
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
