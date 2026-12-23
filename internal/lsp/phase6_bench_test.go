package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

func phase6BenchActionInputs(b *testing.B) (*Server, *workspace.Snapshot, string, []byte, *format.Layout, *PositionCodec, []analysis.Diagnostic, []protocol.Diagnostic) {
	b.Helper()
	var code strings.Builder
	code.WriteString("---@class BenchObj\n---@field health number\n---@field mana number\n---@type BenchObj\nlocal obj\n")
	code.WriteString("---@type number\nlocal bad = \"s\"\n")
	code.WriteString("local typo = obj.helth\n")
	code.WriteString("---@field broken\n")
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&code, "local function f%03d(x)\n  local y = x + %d\n  return y\nend\nlocal v%03d = f%03d(%d)\n", i, i%7, i, i, i)
	}
	if rem := 65000 - code.Len(); rem > 8 {
		code.WriteString("--")
		code.WriteString(strings.Repeat("q", rem-3))
		code.WriteByte('\n')
	}
	root := b.TempDir()
	cartPath := filepath.Join(root, "bench.p8")
	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code.String()
	if err := os.WriteFile(cartPath, []byte(cart), 0o644); err != nil {
		b.Fatal(err)
	}
	m := workspace.NewManager()
	m.SetFolders([]workspace.Folder{{Path: root}})
	uri := source.FileURI(cartPath)
	m.DidOpen(uri, []byte(cart), 1, "pico8")
	snap := m.Snapshot()
	u := snap.RootUnits[uri]
	if u == nil {
		b.Fatal("missing unit")
	}
	text, ok := snap.OriginText(uri)
	if !ok {
		b.Fatal("missing cart text")
	}
	var diags []analysis.Diagnostic
	for _, d := range u.Diagnostics {
		if d.URI == uri {
			diags = append(diags, d)
		}
	}
	if len(diags) == 0 {
		b.Fatal("benchmark cart produced no diagnostics")
	}
	srv := &Server{encoding: EncodingUTF16}
	proto := srv.convertDiagnostics(snap, diags)
	layout := format.NewLayout(text, true)
	codec := NewPositionCodec(text, EncodingUTF16)
	return srv, snap, uri, text, layout, codec, diags, proto
}

func BenchmarkPhase6CodeActions(b *testing.B) {
	srv, snap, uri, text, layout, codec, diags, proto := phase6BenchActionInputs(b)
	units := srv.unitsForDocument(snap, uri)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		count := 0
		for di := range diags {
			if di >= len(proto) {
				break
			}
			d := diags[di]
			if a := suppressActionFor(srv, snap, uri, text, layout, codec, d, proto[di], diags); a != nil {
				count++
			}
			if a := typoActionFor(srv, snap, uri, text, layout, codec, units, d, proto[di]); a != nil {
				count++
			}
			if a := malformedCleanupActionFor(srv, uri, text, layout, codec, d, proto[di]); a != nil {
				count++
			}
		}
		if count == 0 {
			b.Fatal("no actions computed")
		}
	}
}
