package lsp

import (
	"os"
	"path/filepath"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPPhase9FormatterConfigOptions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".picolsp.json"), []byte(`{"formatter":{"quoteStyle":"forceSingle","callParentheses":"none","spaceAfterFunctionNames":"always"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.lua")
	text := "local a=f\"x\"\nlocal b=f(1)\n"
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatalf("Formatting: %v", err)
	}
	got := applyProtocolEdits(t, text, edits, EncodingUTF16)
	want := "local a = f 'x'\nlocal b = f (1)\n"
	if got != want {
		t.Fatalf("formatted = %q, want %q", got, want)
	}
}
