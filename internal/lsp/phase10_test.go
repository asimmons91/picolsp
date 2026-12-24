package lsp

import (
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPPhase10LintQuickFixAndSourceFixAll(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)

	code := "local x=1\nx=x+1\nprint(1)\nprint(x)\n"
	docURI, diag := openLuaDoc(t, s, root, "lint.lua", code)
	var compound, shorthand *protocol.Diagnostic
	for i := range diag.Diagnostics {
		switch protocolDiagnosticCodeString(diag.Diagnostics[i]) {
		case "compound-assignment":
			compound = &diag.Diagnostics[i]
		case "print-shorthand":
			shorthand = &diag.Diagnostics[i]
		}
	}
	if compound == nil || shorthand == nil {
		t.Fatalf("lint diagnostics = %+v", diag.Diagnostics)
	}
	actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        compound.Range,
		Context: protocol.CodeActionContext{
			Diagnostics: []protocol.Diagnostic{*compound},
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var fix *protocol.CodeAction
	for _, a := range codeActionsFrom(t, actions) {
		if strings.Contains(a.Title, "compound assignment") {
			fix = a
			break
		}
	}
	if fix == nil || fix.Edit == nil || fix.IsPreferred == nil || !*fix.IsPreferred {
		t.Fatalf("compound quick fix = %+v in %+v", fix, actions)
	}
	if !strings.Contains(fix.Title, "saves 2 tokens") {
		t.Fatalf("fix title missing token delta: %q", fix.Title)
	}
	got := applyCodeAction(t, code, fix, docURI, EncodingUTF16)
	if got != "local x=1\nx += 1\nprint(1)\nprint(x)\n" {
		t.Fatalf("compound fix result = %q", got)
	}

	// Document-scoped source.fixAll.picolsp combines all auto-fixable lint edits.
	code2 := "local x=1\nx=x+1\nprint(1)\nprint(x)\n"
	docURI2, _ := openLuaDoc(t, s, root, "fixall.lua", code2)
	fullRange := NewPositionCodec([]byte(code2), EncodingUTF16).RangeForSpan(0, len(code2))
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI2)},
		Range:        fullRange,
		Context: protocol.CodeActionContext{
			Only: []protocol.CodeActionKind{protocol.CodeActionKind("source.fixAll.picolsp")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var fixAll *protocol.CodeAction
	for _, a := range codeActionsFrom(t, actions) {
		if a.Kind != nil && *a.Kind == protocol.CodeActionKind("source.fixAll.picolsp") {
			fixAll = a
			break
		}
	}
	if fixAll == nil || fixAll.Edit == nil {
		t.Fatalf("source fixAll action missing: %+v", actions)
	}
	if !strings.Contains(fixAll.Title, "saves") {
		t.Fatalf("fixAll title missing token delta: %q", fixAll.Title)
	}
	got2 := applyCodeAction(t, code2, fixAll, docURI2, EncodingUTF16)
	if got2 != "local x=1\nx += 1\n?1\n?x\n" {
		t.Fatalf("fixAll result = %q", got2)
	}
	// Generic source.fixAll filter is accepted too.
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI2)},
		Range:        fullRange,
		Context: protocol.CodeActionContext{
			Only: []protocol.CodeActionKind{protocol.CodeActionKind("source.fixAll")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(actions) == 0 {
		t.Fatalf("generic source.fixAll filter returned no actions")
	}

	// Suppression works for lint codes and directive is honored on reanalysis.
	suppressCode := "print(1)\n"
	docURI3, diag3 := openLuaDoc(t, s, root, "suppress_lint.lua", suppressCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI3)},
		Range:        diag3.Diagnostics[0].Range,
		Context: protocol.CodeActionContext{
			Diagnostics: diag3.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var suppress *protocol.CodeAction
	for _, a := range codeActionsFrom(t, actions) {
		if strings.HasPrefix(a.Title, "Suppress print-shorthand") {
			suppress = a
			break
		}
	}
	if suppress == nil {
		t.Fatalf("lint suppress action missing: %+v", actions)
	}
	got3 := applyCodeAction(t, suppressCode, suppress, docURI3, EncodingUTF16)
	if got3 != "---@diagnostic disable-next-line: print-shorthand\nprint(1)\n" {
		t.Fatalf("suppress result = %q", got3)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI3)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: got3}},
	}); err != nil {
		t.Fatal(err)
	}
	after := s.waitDiagVersion(docURI3, 2)
	if len(after.Diagnostics) != 0 {
		t.Fatalf("diagnostics after lint suppress = %+v", after.Diagnostics)
	}
	// Ensure helper import/source stays referenced.
	_, _ = source.URIToPath(source.FileURI(root))
}
