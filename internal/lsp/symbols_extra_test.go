package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPCompletionTextEditUTF16SnippetsAndIncludedDocument(t *testing.T) {
	root := t.TempDir()
	soloPath := filepath.Join(root, "solo.lua")
	soloText := "local s = \"😀\"; pr\n"
	writeTestFile(t, soloPath, soloText)
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include lib.lua\n"))
	writeTestFile(t, libPath, "local s = {speed = 2}\nprint(s.")
	soloURI := source.FileURI(soloPath)
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(soloURI), LanguageID: "pico8-lua", Version: 1, Text: soloText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(soloURI, 1)
	// UTF-16 replacement range for pr after an emoji.
	reqCodec := NewPositionCodec([]byte(soloText), EncodingUTF16)
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(soloURI)},
			Position:     reqCodec.OffsetToPosition(len(soloText) - 1),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("completion result = %T", comp)
	}
	var printItem *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "print" {
			printItem = &cl.Items[i]
		}
	}
	if printItem == nil {
		t.Fatalf("print completion missing: %+v", cl.Items)
	}
	codec := NewPositionCodec([]byte(soloText), EncodingUTF16)
	wantStart := codec.OffsetToPosition(len(soloText) - 3) // start of "pr"
	wantEnd := codec.OffsetToPosition(len(soloText) - 1)
	edit, ok := printItem.TextEdit.(*protocol.TextEdit)
	if !ok || edit == nil {
		t.Fatalf("print TextEdit = %#v", printItem.TextEdit)
	}
	if edit.Range.Start != wantStart || edit.Range.End != wantEnd || edit.NewText != "print" {
		t.Fatalf("print edit = %+v, want %+v..%+v", edit, wantStart, wantEnd)
	}
	if printItem.Kind != protocol.CompletionItemKindFunction {
		t.Errorf("print kind = %v", printItem.Kind)
	}
	if v, ok := printItem.FilterText.Get(); !ok || v != "print" {
		t.Errorf("print filterText = %v %v", v, ok)
	}
	if v, ok := printItem.SortText.Get(); !ok || !strings.HasPrefix(v, "4:") {
		t.Errorf("print sortText = %v %v", v, ok)
	}
	// Snippet item format and text.
	snText := "local x = 1\n\n"
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(soloURI)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: snText}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(soloURI, 2)
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(soloURI)},
			Position:     protocol.Position{Line: 1, Character: 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl = comp.(*protocol.CompletionList)
	var snippet *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "if" && cl.Items[i].Kind == protocol.CompletionItemKindSnippet {
			snippet = &cl.Items[i]
			break
		}
	}
	if snippet == nil || snippet.InsertTextFormat != protocol.InsertTextFormatSnippet {
		t.Fatalf("snippet item = %+v", snippet)
	}
	if se, ok := snippet.TextEdit.(*protocol.TextEdit); !ok || !strings.Contains(se.NewText, "$0") || !strings.Contains(se.NewText, "${") && !strings.Contains(se.NewText, "$1") {
		t.Fatalf("snippet edit = %#v", snippet.TextEdit)
	}
	// Completion inside an included file targets the included document's range.
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     protocol.Position{Line: 0, Character: 0},
		},
	})
	_ = err
	// Open the included lib document? It is not open, but the parent unit
	// analyzes it; completion queries the included URI directly.
	libText := "local s = {speed = 2}\nprint(s."
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     byteOffsetToPosition(libText, len(libText)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok = comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("lib completion = %T", comp)
	}
	var speed *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "speed" {
			speed = &cl.Items[i]
		}
	}
	if speed == nil {
		t.Fatalf("included file completion missing speed: %+v", cl.Items)
	}
	edit, ok = speed.TextEdit.(*protocol.TextEdit)
	if !ok || edit == nil || edit.Range.Start.Line != 1 || edit.Range.Start.Character != uint32(len("print(s.")) || edit.Range.End != edit.Range.Start {
		t.Fatalf("included speed edit = %#v", speed.TextEdit)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPSignatureHelpDetailsAndDocumentSymbolKinds(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "s.lua")
	text := "print(\"x\", "
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)
	sh, err := s.srv.SignatureHelp(s.ctx, &protocol.SignatureHelpParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     byteOffsetToPosition(text, len(text)),
		},
	})
	if err != nil || sh == nil {
		t.Fatalf("signature help = %+v, %v", sh, err)
	}
	if sh.ActiveSignature == nil || *sh.ActiveSignature != 1 {
		t.Fatalf("activeSignature = %v", sh.ActiveSignature)
	}
	if v, ok := sh.ActiveParameter.Get(); !ok || v != 1 {
		t.Fatalf("activeParameter = %v,%v", v, ok)
	}
	if len(sh.Signatures) != 2 || len(sh.Signatures[1].Parameters) != 2 {
		t.Fatalf("signatures = %+v", sh.Signatures)
	}
	if label, ok := sh.Signatures[1].Parameters[1].Label.(protocol.String); !ok || string(label) != "[col]" {
		t.Fatalf("overload param label = %#v", sh.Signatures[1].Parameters[1].Label)
	}
	if doc, ok := sh.Signatures[1].Documentation.(*protocol.MarkupContent); !ok || !strings.Contains(doc.Value, "PICO-8 manual") {
		t.Fatalf("signature documentation = %#v", sh.Signatures[1].Documentation)
	}
	if pdoc, ok := sh.Signatures[1].Parameters[0].Documentation.(*protocol.MarkupContent); !ok || pdoc.Value == "" {
		t.Fatalf("parameter documentation = %#v", sh.Signatures[1].Parameters[0].Documentation)
	}
	// Document symbol kind mapping for annotations/methods/fields.
	symText := `---@class Vec
---@field x number
local Vec = {}

---@alias Mode "a"|"b"

---@enum State
---@field idle number

local t = {}
function t:m() end
`
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: symText}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 2)
	res, err := s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
	})
	if err != nil || res == nil {
		t.Fatalf("documentSymbol = %+v, %v", res, err)
	}
	syms, ok := res.(protocol.DocumentSymbolSlice)
	if !ok {
		t.Fatalf("documentSymbol result = %T", res)
	}
	gotKinds := map[string]protocol.SymbolKind{}
	var walk func([]protocol.DocumentSymbol)
	walk = func(in []protocol.DocumentSymbol) {
		for _, ds := range in {
			gotKinds[ds.Name] = ds.Kind
			if ds.Range.Start.Line > ds.Range.End.Line || ds.SelectionRange.Start.Line < ds.Range.Start.Line || ds.SelectionRange.End.Line > ds.Range.End.Line {
				t.Errorf("invalid ranges for %s: %+v / %+v", ds.Name, ds.Range, ds.SelectionRange)
			}
			if ds.Range.Start.Line == ds.Range.End.Line && ds.Range.Start.Character == ds.Range.End.Character {
				t.Errorf("zero range for %s", ds.Name)
			}
			walk(ds.Children)
		}
	}
	walk(syms)
	for name, want := range map[string]protocol.SymbolKind{
		"Vec": protocol.SymbolKindClass, "x": protocol.SymbolKindField,
		"Mode": protocol.SymbolKindTypeParameter, "State": protocol.SymbolKindEnum,
		"idle": protocol.SymbolKindEnumMember, "m": protocol.SymbolKindMethod,
	} {
		if gotKinds[name] != want {
			t.Errorf("symbol %s kind = %v, want %v (all=%+v)", name, gotKinds[name], want, gotKinds)
		}
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPUTF16SymbolRangesAndMultiDefinitions(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "unicode.lua")
	text := "local s = \"😀\"; local x = 1\nglobal = 1\nglobal = 2\nprint(x, global)\nprint(\"hi\", "
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	codec := NewPositionCodec([]byte(text), EncodingUTF16)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)

	// Hover range after a non-BMP emoji uses UTF-16 columns.
	xStart := strings.Index(text, "x = 1")
	xEnd := xStart + 1
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     codec.OffsetToPosition(xStart),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("hover = %+v, %v", hover, err)
	}
	if hover.Range == nil {
		t.Fatalf("hover missing range: %+v", hover)
	}
	wantRange := codec.RangeForSpan(xStart, xEnd)
	if *hover.Range != wantRange {
		t.Fatalf("hover range = %+v, want %+v", *hover.Range, wantRange)
	}
	if hover.Range.Start.Character >= uint32(xStart) {
		t.Fatalf("hover range start character = %d looks byte-based (byte col %d)", hover.Range.Start.Character, xStart)
	}

	// Definition returns multiple sorted locations for repeated global assignments.
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     codec.OffsetToPosition(strings.Index(text, "global)") + 1),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("definition = %+v, %v", def, err)
	}
	locs, ok := def.(protocol.LocationSlice)
	if !ok || len(locs) != 2 {
		t.Fatalf("definition result = %#v", def)
	}
	if locs[0].Range.Start.Line != 1 || locs[1].Range.Start.Line != 2 || locs[0].Range.Start.Line > locs[1].Range.Start.Line {
		t.Fatalf("multi-location definition order = %+v", locs)
	}
	for _, loc := range locs {
		if string(loc.URI) != docURI {
			t.Fatalf("definition URI = %q", loc.URI)
		}
	}

	// Document symbol selection ranges use UTF-16 columns after the emoji.
	symsRes, err := s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
	})
	if err != nil || symsRes == nil {
		t.Fatalf("documentSymbol = %+v, %v", symsRes, err)
	}
	syms, ok := symsRes.(protocol.DocumentSymbolSlice)
	if !ok {
		t.Fatalf("documentSymbol result = %T", symsRes)
	}
	var xSym *protocol.DocumentSymbol
	for i := range syms {
		if syms[i].Name == "x" {
			xSym = &syms[i]
		}
	}
	if xSym == nil {
		t.Fatalf("document symbols missing x: %+v", syms)
	}
	wantSel := codec.RangeForSpan(xStart, xEnd)
	if xSym.SelectionRange != wantSel {
		t.Fatalf("x selection range = %+v, want %+v", xSym.SelectionRange, wantSel)
	}

	// Signature help request position after the emoji and multi-byte context.
	sh, err := s.srv.SignatureHelp(s.ctx, &protocol.SignatureHelpParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     codec.OffsetToPosition(len(text)),
		},
	})
	if err != nil || sh == nil {
		t.Fatalf("signature help = %+v, %v", sh, err)
	}
	if v, ok := sh.ActiveParameter.Get(); !ok || v == 0 {
		t.Fatalf("signature active parameter = %v,%v", v, ok)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
