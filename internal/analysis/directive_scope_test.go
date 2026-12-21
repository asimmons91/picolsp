package analysis

import (
	"path/filepath"
	"testing"

	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
)

func TestDiagnosticDirectiveOriginScoping(t *testing.T) {
	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.p8")
	libPath := filepath.Join(dir, "lib.lua")
	files := map[string][]byte{
		libPath: []byte("local y = 1\ny = \"bad\"\n"),
	}
	mainData := []byte("pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@diagnostic disable: assign-type-mismatch\n#include lib.lua\nlocal x = 1\nx = \"bad\"\n")
	u := Analyze(assembly.Root{
		Kind: assembly.RootCart, URI: source.FileURI(mainPath), Path: mainPath, Data: mainData,
	}, memFS{files: files}, config.Default())
	libURI := source.FileURI(libPath)
	mainDiags := u.DiagnosticsForURI(source.FileURI(mainPath))
	libDiags := u.DiagnosticsForURI(libURI)
	if len(mainDiags) != 0 {
		t.Fatalf("disable in cart should suppress cart assignment (same origin): %+v", mainDiags)
	}
	if len(libDiags) != 1 || libDiags[0].Code != "assign-type-mismatch" {
		t.Fatalf("cart directive leaked into included file: %+v", libDiags)
	}
	// A directive in the included file suppresses only that file.
	files[libPath] = []byte("---@diagnostic disable: assign-type-mismatch\nlocal y = 1\ny = \"bad\"\n")
	u = Analyze(assembly.Root{
		Kind: assembly.RootCart, URI: source.FileURI(mainPath), Path: mainPath, Data: mainData,
	}, memFS{files: files}, config.Default())
	if d := u.DiagnosticsForURI(libURI); len(d) != 0 {
		t.Fatalf("included directive did not suppress included diagnostic: %+v", d)
	}
	if d := u.DiagnosticsForURI(source.FileURI(mainPath)); len(d) != 0 {
		t.Fatalf("included directive leaked to cart: %+v", d)
	}
}
