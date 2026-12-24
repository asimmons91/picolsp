package lsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/assembly"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/counting"
	"github.com/asimmons91/picolsp/internal/format"
	"github.com/asimmons91/picolsp/internal/source"
)

func openLuaDoc(t *testing.T, s *testSession, root, name, text string) (string, *protocol.PublishDiagnosticsParams) {
	t.Helper()
	path := filepath.Join(root, name)
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	diag := s.waitDiagVersion(docURI, 1)
	return docURI, diag
}

func codeActionsFrom(t *testing.T, res []protocol.CommandOrCodeAction) []*protocol.CodeAction {
	t.Helper()
	out := make([]*protocol.CodeAction, 0, len(res))
	for _, item := range res {
		ca, ok := item.(*protocol.CodeAction)
		if !ok {
			t.Fatalf("unexpected action type %T", item)
		}
		out = append(out, ca)
	}
	return out
}

func findAction(actions []*protocol.CodeAction, title string) *protocol.CodeAction {
	for _, a := range actions {
		if a.Title == title {
			return a
		}
	}
	return nil
}

func applyCodeAction(t *testing.T, text string, ca *protocol.CodeAction, docURI string, encoding Encoding) string {
	t.Helper()
	if ca.Edit == nil {
		t.Fatalf("action %q has no edit", ca.Title)
	}
	edits := ca.Edit.Changes[uri.URI(docURI)]
	if len(edits) == 0 {
		t.Fatalf("action %q has no edits for %s: %+v", ca.Title, docURI, ca.Edit.Changes)
	}
	return applyProtocolEdits(t, text, edits, encoding)
}

func TestLSPFormattingBudgetRefusalAndBoundaries(t *testing.T) {
	root := t.TempDir()
	prefix := "local x=1\n--"
	doc := func(total int) string {
		if total <= len(prefix) {
			return prefix[:total]
		}
		return prefix + strings.Repeat("a", total-len(prefix))
	}
	// 65534 chars before, formatting adds two spaces -> 65536 over the limit.
	base := doc(counting.CharLimit - 1)
	if len(base) != counting.CharLimit-1 {
		t.Fatalf("base len = %d", len(base))
	}
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	docURI, _ := openLuaDoc(t, s, root, "near.lua", base)
	_, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) {
		t.Fatalf("formatting error = %v, want RequestFailed", err)
	}
	wantMsg := "formatting would exceed PICO-8 character limit: 65536 / 65535"
	if rpcErr.Message != wantMsg {
		t.Fatalf("formatting error message = %q, want %q", rpcErr.Message, wantMsg)
	}
	// Range formatting refuses at the same boundary and still returns no edits.
	_, err = s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 0, Character: 9}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) || rpcErr.Message != wantMsg {
		t.Fatalf("range formatting error = %v, want %q", err, wantMsg)
	}
	// Already-over units may format (even if character count increases).
	over := doc(counting.CharLimit + 1)
	if len(over) != counting.CharLimit+1 {
		t.Fatalf("over len = %d", len(over))
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: over}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 2)
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(edits) != 1 || edits[0].NewText != "local x = 1" {
		t.Fatalf("over-limit formatting = %+v, %v", edits, err)
	}
	// Crossing the advisory threshold is allowed.
	safe := doc(59000)
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 3},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: safe}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 3)
	edits, err = s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(edits) == 0 {
		t.Fatalf("threshold-crossing formatting = %+v, %v", edits, err)
	}
	// Unsupported binary cart documents are never formatted.
	binPath := filepath.Join(root, "fake.p8.png")
	writeTestFile(t, binPath, "local x=1\n")
	binURI := source.FileURI(binPath)
	if _, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(binURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	}); err != nil {
		t.Fatal(err)
	}
	edits, err = s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(binURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(edits) != 0 {
		t.Fatalf("binary cart formatting = %+v, %v", edits, err)
	}
}

func TestLSPFormattingAppliedUpdatesSnapshotAndBudget(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, true, false)
	text := "local x=1"
	docURI, _ := openLuaDoc(t, s, root, "fmt.lua", text)
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil || len(edits) == 0 {
		t.Fatalf("Formatting = %+v, %v", edits, err)
	}
	formatted := applyProtocolEdits(t, text, edits, EncodingUTF16)
	if formatted != "local x = 1" {
		t.Fatalf("formatted = %q", formatted)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: formatted}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 2)
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	if err != nil || len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Characters: 11 / 65535") {
		t.Fatalf("lens after formatting = %+v, %v", lenses, err)
	}
	// Range format edits only target requested lines in a cart and preserve header.
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a=1\nlocal b=2\n__gfx__\n  raw  \n"
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, cartText)
	cartURI := source.FileURI(cartPath)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	redits, err := s.srv.RangeFormatting(s.ctx, &protocol.DocumentRangeFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 3, Character: 0}, End: protocol.Position{Line: 4, Character: 0}},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := applyProtocolEdits(t, cartText, redits, EncodingUTF16); got != "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nlocal a = 1\nlocal b=2\n__gfx__\n  raw  \n" {
		t.Fatalf("cart range format = %q", got)
	}
}

func TestLSPCodeActionsSuppressExtendAndCleanup(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)

	// Suppress combines all suppressible codes on the line, inserts EOL style,
	// preserves indentation, and applies cleanly.
	code := "if true then\n  local x = \"s\" + 1 + missing\nend\n"
	docURI, diag := openLuaDoc(t, s, root, "suppress.lua", code)
	if len(diag.Diagnostics) < 2 {
		t.Fatalf("suppress fixture diagnostics = %+v", diag.Diagnostics)
	}
	actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        diag.Diagnostics[0].Range,
		Context: protocol.CodeActionContext{
			Diagnostics: diag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts := codeActionsFrom(t, actions)
	var suppress *protocol.CodeAction
	for _, a := range acts {
		if strings.HasPrefix(a.Title, "Suppress ") {
			suppress = a
			break
		}
	}
	if suppress == nil {
		t.Fatalf("no suppress action in %+v", acts)
	}
	if suppress.Kind == nil || *suppress.Kind != protocol.CodeActionKindQuickFix || len(suppress.Diagnostics) == 0 {
		t.Fatalf("suppress action metadata = %+v", suppress)
	}
	got := applyCodeAction(t, code, suppress, docURI, EncodingUTF16)
	want := "if true then\n  ---@diagnostic disable-next-line: operator-type-mismatch, undefined-global, unused-local\n  local x = \"s\" + 1 + missing\nend\n"
	if got != want {
		t.Fatalf("suppressed = %q, want %q", got, want)
	}
	// Applying the edit removes both diagnostics after reanalysis.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: got}},
	}); err != nil {
		t.Fatal(err)
	}
	after := s.waitDiagVersion(docURI, 2)
	if len(after.Diagnostics) != 0 {
		t.Fatalf("diagnostics after suppress = %+v", after.Diagnostics)
	}

	// Existing directive extension sorts/preserves existing codes and EOL.
	extendCode := "---@diagnostic disable-next-line: undefined-global\r\nlocal x = \"s\" + 1 + missing\r\n"
	extendURI, extDiag := openLuaDoc(t, s, root, "extend.lua", extendCode)
	if len(extDiag.Diagnostics) == 0 {
		t.Fatalf("extend fixture diagnostics = %+v", extDiag.Diagnostics)
	}
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(extendURI)},
		Range:        extDiag.Diagnostics[0].Range,
		Context: protocol.CodeActionContext{
			Diagnostics: extDiag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts = codeActionsFrom(t, actions)
	suppress = nil
	for _, a := range acts {
		if strings.HasPrefix(a.Title, "Suppress ") {
			suppress = a
			break
		}
	}
	if suppress == nil {
		t.Fatalf("no extend suppress action: %+v", acts)
	}
	got = applyCodeAction(t, extendCode, suppress, extendURI, EncodingUTF16)
	if got != "---@diagnostic disable-next-line: operator-type-mismatch, undefined-global, unused-local\r\nlocal x = \"s\" + 1 + missing\r\n" {
		t.Fatalf("extended directive = %q", got)
	}

	// Malformed annotation-only cleanup; preferred false; delete line + EOL.
	malCode := "---@field broken\nlocal x = 1\n"
	malURI, malDiag := openLuaDoc(t, s, root, "malformed.lua", malCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(malURI)},
		Range:        malDiag.Diagnostics[0].Range,
		Context: protocol.CodeActionContext{
			Diagnostics: malDiag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts = codeActionsFrom(t, actions)
	cleanup := findAction(acts, "Remove malformed annotation")
	if cleanup == nil {
		t.Fatalf("malformed cleanup action missing: %+v", acts)
	}
	if cleanup.IsPreferred == nil || *cleanup.IsPreferred {
		t.Fatalf("malformed cleanup isPreferred = %v, want false", cleanup.IsPreferred)
	}
	if got := applyCodeAction(t, malCode, cleanup, malURI, EncodingUTF16); got != "local x = 1\n" {
		t.Fatalf("malformed cleanup = %q", got)
	}
	// Cleanup on a final annotation line without newline removes preceding EOL.
	lastCode := "local x = 1\n---@field broken"
	lastURI, lastDiag := openLuaDoc(t, s, root, "malformed-last.lua", lastCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(lastURI)},
		Range:        lastDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: lastDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cleanup = findAction(codeActionsFrom(t, actions), "Remove malformed annotation")
	if cleanup == nil {
		t.Fatalf("last-line cleanup missing")
	}
	if got := applyCodeAction(t, lastCode, cleanup, lastURI, EncodingUTF16); got != "local x = 1" {
		t.Fatalf("last-line cleanup = %q", got)
	}
	// Mixed line with prose/comment marker is not offered cleanup.
	mixedCode := "---@field broken -- prose\nlocal x = 1\n"
	mixedURI, mixedDiag := openLuaDoc(t, s, root, "mixed.lua", mixedCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mixedURI)},
		Range:        mixedDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: mixedDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if findAction(codeActionsFrom(t, actions), "Remove malformed annotation") != nil {
		t.Fatalf("cleanup offered on mixed comment line: %+v", actions)
	}
	// Unsupported context.only and stale diagnostics return no actions.
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(malURI)},
		Range:        malDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindSource}},
	})
	if err != nil || len(actions) != 0 {
		t.Fatalf("unsupported only returned actions: %+v, %v", actions, err)
	}
	stale := malDiag.Diagnostics[0]
	stale.Range.Start.Character++
	stale.Range.End.Character++
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(malURI)},
		Range:        malDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: []protocol.Diagnostic{stale}, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil || len(actions) != 0 {
		t.Fatalf("stale diagnostic returned actions: %+v, %v", actions, err)
	}
}

func TestLSPCodeActionsTypoReplacementAndCartBytes(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)

	// undefined-global typo picks a unique catalog candidate.
	code := "print(prin)\n"
	docURI, diag := openLuaDoc(t, s, root, "typo.lua", code)
	actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        diag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: diag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts := codeActionsFrom(t, actions)
	typo := findAction(acts, "Replace 'prin' with 'print'")
	if typo == nil {
		t.Fatalf("typo action missing: %+v", acts)
	}
	if typo.IsPreferred == nil || !*typo.IsPreferred {
		t.Fatalf("typo action isPreferred = %v", typo.IsPreferred)
	}
	if got := applyCodeAction(t, code, typo, docURI, EncodingUTF16); got != "print(print)\n" {
		t.Fatalf("typo edit = %q", got)
	}

	// Tie between two close candidates suppresses the action.
	tieCode := "foo = 1\nfob = 2\nprint(fop)\n"
	tieURI, tieDiag := openLuaDoc(t, s, root, "tie.lua", tieCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(tieURI)},
		Range:        tieDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: tieDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range codeActionsFrom(t, actions) {
		if strings.HasPrefix(a.Title, "Replace 'fop'") {
			t.Fatalf("tie produced typo action: %+v", a)
		}
	}

	// unknown-field typo on inherited class field, including quoted static key.
	classCode := "---@class Base\n---@field health number\n---@class Child : Base\n---@field mana number\n---@type Child\nlocal c\nlocal a = c.helth\nlocal b = c[\"manaa\"]\n"
	classURI, classDiag := openLuaDoc(t, s, root, "fieldtypo.lua", classCode)
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(classURI)},
		Range:        classDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: classDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts = codeActionsFrom(t, actions)
	health := findAction(acts, "Replace 'helth' with 'health'")
	mana := findAction(acts, "Replace 'manaa' with 'mana'")
	if health == nil || mana == nil {
		t.Fatalf("field typo actions = %+v", acts)
	}
	if got := applyCodeAction(t, classCode, health, classURI, EncodingUTF16); !strings.Contains(got, "local a = c.health\n") {
		t.Fatalf("health typo edit = %q", got)
	}
	if got := applyCodeAction(t, classCode, mana, classURI, EncodingUTF16); !strings.Contains(got, "local b = c[\"mana\"]\n") {
		t.Fatalf("quoted key typo edit = %q", got)
	}

	// Cart code actions preserve header and non-code bytes exactly.
	cartText := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\n---@type number\r\nlocal x = 1\r\nx = \"bad\"\r\n__gfx__\r\n  keep  \r\n"
	cartPath := filepath.Join(root, "actions.p8")
	writeTestFile(t, cartPath, cartText)
	cartURI := source.FileURI(cartPath)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
	}}); err != nil {
		t.Fatal(err)
	}
	cartDiag := s.waitDiagWhere(cartURI, "cart assign diag", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if protocolDiagnosticCodeString(d) == "assign-type-mismatch" {
				return true
			}
		}
		return false
	})
	actions, err = s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
		Range:        cartDiag.Diagnostics[0].Range,
		Context:      protocol.CodeActionContext{Diagnostics: cartDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatal(err)
	}
	acts = codeActionsFrom(t, actions)
	var suppress *protocol.CodeAction
	for _, a := range acts {
		if strings.HasPrefix(a.Title, "Suppress assign-type-mismatch") {
			suppress = a
			break
		}
	}
	if suppress == nil {
		t.Fatalf("cart suppress action missing: %+v", acts)
	}
	got := applyCodeAction(t, cartText, suppress, cartURI, EncodingUTF16)
	want := "pico-8 cartridge // http://www.pico-8.com\r\nversion 43\r\n__lua__\r\n---@type number\r\nlocal x = 1\r\n---@diagnostic disable-next-line: assign-type-mismatch\r\nx = \"bad\"\r\n__gfx__\r\n  keep  \r\n"
	if got != want {
		t.Fatalf("cart action result = %q, want %q", got, want)
	}
}

func TestLSPSemanticCartIncludeRangeAndEncoding(t *testing.T) {
	root := t.TempDir()
	libText := "local z = 1\n"
	writeTestFile(t, filepath.Join(root, "lib.lua"), libText)
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\nlocal x = [[a\nb]]\nlocal s = \"♥\"\n-->8\nlocal y = 2\n__gfx__\n00\n"
	writeTestFile(t, filepath.Join(root, "game.p8"), cartText)
	cartURI := source.FileURI(filepath.Join(root, "game.p8"))
	libURI := source.FileURI(filepath.Join(root, "lib.lua"))
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	st, err := s.srv.SemanticTokensFull(s.ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if err != nil {
		t.Fatal(err)
	}
	toks := decodeSemanticTokens(t, st.Data)
	find := func(line, start, length uint32, typ string) *decodedSemanticToken {
		for i := range toks {
			if toks[i].Line == line && toks[i].Start == start && toks[i].Length == length && toks[i].Type == typ {
				return &toks[i]
			}
		}
		return nil
	}
	if find(3, 0, 8, "macro") == nil || find(3, 9, 7, "string") == nil {
		t.Fatalf("cart directive tokens missing: %+v", toks)
	}
	if find(4, 0, 5, "keyword") == nil || find(4, 6, 1, "variable") == nil || find(4, 10, 3, "string") == nil {
		t.Fatalf("cart code tokens missing: %+v", toks)
	}
	if find(5, 0, 3, "string") == nil || find(6, 10, 3, "string") == nil {
		t.Fatalf("multiline string tokens missing: %+v", toks)
	}
	if find(7, 0, 4, "comment") == nil {
		t.Fatalf("marker comment token missing: %+v", toks)
	}
	for _, tok := range toks {
		if tok.Line >= 9 {
			t.Fatalf("non-code __gfx__ token emitted: %+v", tok)
		}
	}
	// Included lua request classifies its own origin.
	lt, err := s.srv.SemanticTokensFull(s.ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}})
	if err != nil {
		t.Fatal(err)
	}
	ltoks := decodeSemanticTokens(t, lt.Data)
	if len(ltoks) == 0 || ltoks[0].Line != 0 || ltoks[0].Type != "keyword" {
		t.Fatalf("included lua tokens = %+v", ltoks)
	}
	// Range request filters to the requested line only.
	rr, err := s.srv.SemanticTokensRange(s.ctx, &protocol.SemanticTokensRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
		Range:        protocol.Range{Start: protocol.Position{Line: 4, Character: 0}, End: protocol.Position{Line: 4, Character: 20}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rtoks := decodeSemanticTokens(t, rr.Data)
	if len(rtoks) == 0 {
		t.Fatal("empty range tokens")
	}
	for _, tok := range rtoks {
		if tok.Line != 4 {
			t.Fatalf("range token leaked line %d: %+v", tok.Line, tok)
		}
	}
	// UTF-16 fallback: ♥ is one UTF-16 unit but three UTF-8 bytes; token start
	// after it on the same line must use encoding units.
	utfText := "local x = 1\nlocal s = \"♥\" local y = 2\n"
	utfURI, _ := openLuaDoc(t, s, root, "utf.lua", utfText)
	// Encoding is utf-16 because no encodings were offered.
	ut, err := s.srv.SemanticTokensFull(s.ctx, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(utfURI)}})
	if err != nil {
		t.Fatal(err)
	}
	utoks := decodeSemanticTokens(t, ut.Data)
	foundY := false
	for _, tok := range utoks {
		if tok.Line == 1 && tok.Type == "variable" && tok.Start == 20 { // y after "local s = \"♥\" local "
			foundY = true
		}
	}
	if !foundY {
		t.Fatalf("utf16 semantic token positions = %+v", utoks)
	}
}

func TestLSPInlayConfigSettingsAndRange(t *testing.T) {
	root := t.TempDir()
	code := "local function f(a)\nend\nlocal x = 1\nf(x)\n"
	writeTestFile(t, filepath.Join(root, "main.lua"), code)
	docURI := source.FileURI(filepath.Join(root, "main.lua"))
	s := startSession(t)
	defer s.close()
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"inlayHints":{"types":false,"parameterNames":true}}`)})
	s.initialize(root, nil, true, true, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: code,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)
	fullRange := protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 4, Character: 0}}
	hints, err := s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Range: fullRange})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hints {
		if h.Kind == protocol.InlayHintKindType {
			t.Fatalf("type hint emitted despite settings disable: %+v", hints)
		}
	}
	if len(hints) == 0 {
		t.Fatalf("expected parameter hint: %+v", hints)
	}
	if hints[0].PaddingLeft == nil || *hints[0].PaddingLeft || hints[0].PaddingRight == nil || !*hints[0].PaddingRight {
		t.Fatalf("parameter hint padding = %+v", hints[0])
	}
	// Range filtering includes endpoints and excludes hints outside.
	line3Range := protocol.Range{Start: protocol.Position{Line: 3, Character: 0}, End: protocol.Position{Line: 3, Character: 4}}
	rangeHints, err := s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Range: line3Range})
	if err != nil || len(rangeHints) != 1 {
		t.Fatalf("range hints = %+v, %v", rangeHints, err)
	}
	earlyRange := protocol.Range{Start: protocol.Position{Line: 0, Character: 0}, End: protocol.Position{Line: 2, Character: 0}}
	rangeHints, err = s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Range: earlyRange})
	if err != nil || len(rangeHints) != 0 {
		t.Fatalf("early range hints = %+v, %v", rangeHints, err)
	}
	// Disabling both via settings pull returns [] and leaves code lenses intact.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"inlayHints":{"types":false,"parameterNames":false}}`)})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	hints, err = s.srv.InlayHint(s.ctx, &protocol.InlayHintParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Range: fullRange})
	if err != nil || len(hints) != 0 {
		t.Fatalf("hints after both disabled = %+v, %v", hints, err)
	}
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	if err != nil || len(lenses) != 1 {
		t.Fatalf("codeLens affected by inlay config = %+v, %v", lenses, err)
	}
}

func TestLSPFoldingCartAndFoldingRangeShape(t *testing.T) {
	root := t.TempDir()
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n-- #region main\nfunction f()\n  if true then\n    return 1\n  end\nend\n-- #endregion\n-->8\nlocal x = 1\n__gfx__\n00\n"
	cartPath := filepath.Join(root, "fold.p8")
	writeTestFile(t, cartPath, cartText)
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	folds, err := s.srv.FoldingRanges(s.ctx, &protocol.FoldingRangeParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if err != nil {
		t.Fatal(err)
	}
	has := func(start, end uint32, kind protocol.FoldingRangeKind) bool {
		for _, f := range folds {
			if f.StartLine == start && f.EndLine == end && f.Kind == kind && f.StartCharacter == nil && f.EndCharacter == nil {
				return true
			}
		}
		return false
	}
	if !has(2, 11, protocol.FoldingRangeKindRegion) { // __lua__ section
		t.Errorf("__lua__ section fold missing: %+v", folds)
	}
	if !has(3, 8, protocol.FoldingRangeKindRegion) { // #region main
		t.Errorf("region fold missing: %+v", folds)
	}
	if !has(3, 9, protocol.FoldingRangeKindRegion) { // tab 0
		t.Errorf("tab0 fold missing: %+v", folds)
	}
	if !has(4, 7, protocol.FoldingRangeKindRegion) { // function f
		t.Errorf("function fold missing: %+v", folds)
	}
	if !has(5, 6, protocol.FoldingRangeKindRegion) { // if
		t.Errorf("if fold missing: %+v", folds)
	}
	if !has(10, 11, protocol.FoldingRangeKindRegion) { // tab 1
		t.Errorf("tab1 fold missing: %+v", folds)
	}
	if !has(12, 13, protocol.FoldingRangeKindRegion) { // __gfx__
		t.Errorf("__gfx__ section fold missing: %+v", folds)
	}
	// Widen check: no fold references a non-existent line.
	for _, f := range folds {
		if f.StartLine >= f.EndLine {
			t.Errorf("invalid folding range: %+v", f)
		}
	}
}

func TestLSPEditorFeatureFixes(t *testing.T) {
	// Folding works for carts without a __lua__ section.
	t.Run("cart folding without lua", func(t *testing.T) {
		root := t.TempDir()
		cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__gfx__\n00\n11\n"
		writeTestFile(t, filepath.Join(root, "nogfx.p8"), cartText)
		docURI := source.FileURI(filepath.Join(root, "nogfx.p8"))
		s := startSession(t)
		defer s.close()
		s.initialize(root, nil, false, false, false)
		folds, err := s.srv.FoldingRanges(s.ctx, &protocol.FoldingRangeParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range folds {
			if f.StartLine == 2 && f.EndLine == 4 && f.Kind == protocol.FoldingRangeKindRegion {
				found = true
			}
		}
		if !found {
			t.Fatalf("cart section fold missing for cart without lua: %+v", folds)
		}
	})

	// Suppression must not rewrite the closing line of a multi-line long token.
	t.Run("suppress protects long token line", func(t *testing.T) {
		root := t.TempDir()
		code := "local s = [[\n---@diagnostic disable-next-line: assign-type-mismatch ]]\nlocal x = \"s\" + 1\n"
		s := startSession(t)
		defer s.close()
		s.initialize(root, nil, false, false, false)
		docURI, diag := openLuaDoc(t, s, root, "longstr.lua", code)
		actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Range:        diag.Diagnostics[0].Range,
			Context: protocol.CodeActionContext{
				Diagnostics: diag.Diagnostics,
				Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		var suppress *protocol.CodeAction
		for _, a := range codeActionsFrom(t, actions) {
			if strings.HasPrefix(a.Title, "Suppress operator-type-mismatch") {
				suppress = a
				break
			}
		}
		if suppress == nil {
			t.Fatalf("suppress action missing for long-string fixture: %+v", actions)
		}
		got := applyCodeAction(t, code, suppress, docURI, EncodingUTF16)
		want := "local s = [[\n---@diagnostic disable-next-line: assign-type-mismatch ]]\n---@diagnostic disable-next-line: operator-type-mismatch, unused-local\nlocal x = \"s\" + 1\n"
		if got != want {
			t.Fatalf("suppress on long-string line = %q, want %q", got, want)
		}
	})

	// Malformed cleanup on an unterminated final annotation line must not
	// absorb a protected preceding line's ending.
	t.Run("cleanup preserves protected previous line", func(t *testing.T) {
		root := t.TempDir()
		s := startSession(t)
		defer s.close()
		s.initialize(root, nil, false, false, false)
		cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n---@field broken"
		writeTestFile(t, filepath.Join(root, "last.p8"), cart)
		cartURI := source.FileURI(filepath.Join(root, "last.p8"))
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cart,
		}}); err != nil {
			t.Fatal(err)
		}
		cartDiag := s.waitDiagWhere(cartURI, "cart malformed annotation", func(p *protocol.PublishDiagnosticsParams) bool {
			for _, d := range p.Diagnostics {
				if protocolDiagnosticCodeString(d) == "malformed-annotation" {
					return true
				}
			}
			return false
		})
		actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Range:        cartDiag.Diagnostics[0].Range,
			Context:      protocol.CodeActionContext{Diagnostics: cartDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
		})
		if err != nil {
			t.Fatal(err)
		}
		cleanup := findAction(codeActionsFrom(t, actions), "Remove malformed annotation")
		if cleanup == nil {
			t.Fatalf("cart cleanup action missing: %+v", actions)
		}
		got := applyCodeAction(t, cart, cleanup, cartURI, EncodingUTF16)
		want := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n"
		if got != want {
			t.Fatalf("cart cleanup changed protected delimiter ending: %q, want %q", got, want)
		}
	})

	// Typo replacement resolves assignment targets with a statement @type
	// annotation through token type info.
	t.Run("typo assignment target", func(t *testing.T) {
		root := t.TempDir()
		s := startSession(t)
		defer s.close()
		s.initialize(root, nil, false, false, false)
		code := "---@class C\n---@field health number\n---@class H\n---@field map C\n---@type H\nlocal h\n---@type C\nlocal c\n---@type number\nc.helth = 1\n---@type number\nh[\"map\"].helth = 1\n"
		docURI, diag := openLuaDoc(t, s, root, "target.lua", code)
		actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Range:        diag.Diagnostics[0].Range,
			Context:      protocol.CodeActionContext{Diagnostics: diag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
		})
		if err != nil {
			t.Fatal(err)
		}
		acts := codeActionsFrom(t, actions)
		count := 0
		for _, a := range acts {
			if a.Title == "Replace 'helth' with 'health'" {
				count++
			}
		}
		if count != 2 {
			t.Fatalf("annotated assignment typo actions = %d, want 2: %+v", count, actions)
		}
		for _, action := range acts {
			if action.Title != "Replace 'helth' with 'health'" {
				continue
			}
			got := applyCodeAction(t, code, action, docURI, EncodingUTF16)
			if !strings.Contains(got, "c.health = 1\n") && !strings.Contains(got, "h[\"map\"].health = 1\n") {
				t.Fatalf("annotated assignment typo edit = %q", got)
			}
		}
		// Long-string static keys replace only the inner identifier.
		longCode := "---@class C\n---@field health number\n---@type C\nlocal c\nlocal a = c[ [[helth]] ]\n"
		longURI, longDiag := openLuaDoc(t, s, root, "longkey.lua", longCode)
		longActions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(longURI)},
			Range:        longDiag.Diagnostics[0].Range,
			Context:      protocol.CodeActionContext{Diagnostics: longDiag.Diagnostics, Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
		})
		if err != nil {
			t.Fatal(err)
		}
		longTypo := findAction(codeActionsFrom(t, longActions), "Replace 'helth' with 'health'")
		if longTypo == nil {
			t.Fatalf("long-string key typo action missing: %+v", longActions)
		}
		if got := applyCodeAction(t, longCode, longTypo, longURI, EncodingUTF16); !strings.Contains(got, "c[ [[health]] ]") {
			t.Fatalf("long-string key typo edit = %q", got)
		}
	})
}

func TestIsSingleAnnotationLineMixedContent(t *testing.T) {
	for _, line := range []string{
		"---@type string extra prose",
		"---@type ??? extra prose",
		"---@type string,@param x number",
		"---@field broken -- prose",
		"---@param x number @return number",
	} {
		if isSingleAnnotationLine(line) {
			t.Errorf("isSingleAnnotationLine(%q) = true, want false", line)
		}
	}
	for _, line := range []string{
		"---@field broken",
		"---@type string",
		"---@type string, number",
		"---@param x number description",
		"---@alias Mode \"a\"|\"b\"",
		"---@class C : Base",
	} {
		if !isSingleAnnotationLine(line) {
			t.Errorf("isSingleAnnotationLine(%q) = false, want true", line)
		}
	}
}

func TestTypoSimilarityThresholdsAndNormalization(t *testing.T) {
	cases := []struct {
		old   string
		cands []string
		want  string
		ok    bool
	}{
		{"ab", []string{"abc"}, "", false},                   // length < 3
		{"prn", []string{"print"}, "", false},                // length 3 threshold 1, distance 2
		{"prnt", []string{"print"}, "print", true},           // length 4, distance 1
		{"prnit", []string{"print"}, "print", true},          // transposition distance 1
		{"prnit", []string{"print", "prink"}, "print", true}, // transposition beats two edits
		{"prin", []string{"print", "prank"}, "print", true},  // unique strictly better
		{"MYVAR", []string{"myVar", "other"}, "", false},     // normalized-equal excluded
		{"fop", []string{"foo", "fob"}, "", false},           // tie distance 1
	}
	for _, tc := range cases {
		got, ok := uniqueTypoCandidate(tc.old, tc.cands)
		if tc.ok {
			if !ok || got != tc.want {
				t.Errorf("uniqueTypoCandidate(%q,%v) = %q,%v want %q,true", tc.old, tc.cands, got, ok, tc.want)
			}
		} else if ok {
			t.Errorf("uniqueTypoCandidate(%q,%v) = %q,true want refusal", tc.old, tc.cands, got)
		}
	}
	if got := damerauLevenshtein("prnit", "print"); got != 1 {
		t.Errorf("damerauLevenshtein transposition = %d", got)
	}
	if got := damerauLevenshtein("ca", "abc"); got != 2 {
		t.Errorf("damerauLevenshtein unrestricted transposition = %d, want 2", got)
	}
	if got, _, ok := identifierTokenForDiagnostic([]byte(`c["manaa"]`), source.Span{Start: 2, End: 9}); !ok || got != "manaa" {
		t.Errorf("quoted identifier extraction = %q, %v", got, ok)
	}
	// Huge identifiers must not allocate quadratic Levenshtein matrices.
	huge := strings.Repeat("a", 50000)
	if got, ok := uniqueTypoCandidate(huge, []string{huge + "b"}); ok {
		t.Fatalf("huge typo candidate accepted: %q", got)
	}
	if got, ok := uniqueTypoCandidate("health", []string{strings.Repeat("x", 50000)}); ok {
		t.Fatalf("length-mismatched huge candidate accepted: %q", got)
	}
	if d := damerauLevenshtein(huge, huge); d <= 2 {
		t.Fatalf("huge direct distance = %d, want guarded sentinel", d)
	}
}

func TestLSPSuppressAfterDocBlock(t *testing.T) {
	root := t.TempDir()
	code := "---@type string\nlocal x = 1\n"
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	docURI, diag := openLuaDoc(t, s, root, "docblock.lua", code)
	if len(diag.Diagnostics) == 0 {
		t.Fatal("expected assign-type-mismatch diagnostic")
	}
	actions, err := s.srv.CodeAction(s.ctx, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Range:        diag.Diagnostics[0].Range,
		Context: protocol.CodeActionContext{
			Diagnostics: diag.Diagnostics,
			Only:        []protocol.CodeActionKind{protocol.CodeActionKindQuickFix},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var suppress *protocol.CodeAction
	for _, a := range codeActionsFrom(t, actions) {
		if strings.HasPrefix(a.Title, "Suppress assign-type-mismatch") {
			suppress = a
			break
		}
	}
	if suppress == nil {
		t.Fatalf("suppress action missing: %+v", actions)
	}
	got := applyCodeAction(t, code, suppress, docURI, EncodingUTF16)
	want := "---@type string\n---@diagnostic disable-next-line: assign-type-mismatch, unused-local\nlocal x = 1\n"
	if got != want {
		t.Fatalf("doc block suppress edit = %q, want %q", got, want)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: got}},
	}); err != nil {
		t.Fatal(err)
	}
	after := s.waitDiagVersion(docURI, 2)
	if len(after.Diagnostics) != 0 {
		t.Fatalf("diagnostics after suppressing after doc block = %+v", after.Diagnostics)
	}
}

func TestLSPFormattingIncludedFileBudgetRefusal(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "main.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include lib.lua\nlocal root_x = 1\n"))
	prefix := "local y=1\n--"
	libFor := func(total int) string {
		if total <= len(prefix) {
			return prefix[:total]
		}
		return prefix + strings.Repeat("a", total-len(prefix))
	}
	charsFor := func(libText string) int {
		t.Helper()
		if err := os.WriteFile(libPath, []byte(libText), 0o644); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(cartPath)
		if err != nil {
			t.Fatal(err)
		}
		u := analysis.Analyze(assembly.Root{Kind: assembly.RootCart, URI: source.FileURI(cartPath), Path: cartPath, Data: data}, assembly.OSResolver{}, config.Default())
		return u.Chars
	}
	total := 100
	before := charsFor(libFor(total))
	total += counting.CharLimit - 1 - before
	libText := libFor(total)
	before = charsFor(libText)
	for i := 0; i < 4 && before != counting.CharLimit-1; i++ {
		total += counting.CharLimit - 1 - before
		libText = libFor(total)
		before = charsFor(libText)
	}
	if before != counting.CharLimit-1 {
		t.Fatalf("could not reach limit-1: chars=%d", before)
	}
	res, err := format.FormatWhitespaceDocument([]byte(libText), false, format.Options{TabSize: 2, InsertSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	after := charsFor(string(res.NewText))
	if after <= counting.CharLimit {
		t.Fatalf("formatted included unit chars = %d, want over limit", after)
	}
	// Restore near-limit bytes on disk before opening via LSP.
	if err := os.WriteFile(libPath, []byte(libText), 0o644); err != nil {
		t.Fatal(err)
	}
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(source.FileURI(libPath)), LanguageID: "lua", Version: 1, Text: libText,
	}}); err != nil {
		t.Fatal(err)
	}
	edits, err := s.srv.Formatting(s.ctx, &protocol.DocumentFormattingParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(source.FileURI(libPath))},
		Options:      protocol.FormattingOptions{TabSize: 2, InsertSpaces: true},
	})
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) {
		t.Fatalf("included formatting error = %v", err)
	}
	want := fmt.Sprintf("formatting would exceed PICO-8 character limit: %d / %d", after, counting.CharLimit)
	if rpcErr.Message != want {
		t.Fatalf("included formatting message = %q, want %q", rpcErr.Message, want)
	}
	if len(edits) != 0 {
		t.Fatalf("included refusal returned edits: %+v", edits)
	}
}
