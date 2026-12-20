package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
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

func TestProtocolCompletionItemDeprecatedMapping(t *testing.T) {
	pi := protocolCompletionItem(analysis.CompletionItem{
		Label: "old", Kind: "function", InsertText: "old",
		Documentation: "**Deprecated.** Use new.", Deprecated: true,
	}, protocol.Range{})
	if v, ok := pi.Deprecated.Get(); !ok || !v {
		t.Fatalf("deprecated flag = %v, %v", v, ok)
	}
	foundTag := false
	for _, tag := range pi.Tags {
		if tag == protocol.CompletionItemTagDeprecated {
			foundTag = true
		}
	}
	if !foundTag {
		t.Fatalf("deprecated tags = %+v", pi.Tags)
	}
	doc, ok := pi.Documentation.(*protocol.MarkupContent)
	if !ok || !strings.Contains(doc.Value, "Deprecated") {
		t.Fatalf("deprecated documentation = %#v", pi.Documentation)
	}
}

func TestLSPMultiParentSharedSymbols(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.p8")
	bPath := filepath.Join(root, "b.p8")
	sharedPath := filepath.Join(root, "shared.lua")
	sharedText := "a_only()\nb_only()\n"
	writeTestFile(t, aPath, testCart("#include shared.lua\nfunction a_only() end\n"))
	writeTestFile(t, bPath, testCart("#include shared.lua\nfunction b_only() end\n"))
	writeTestFile(t, sharedPath, sharedText)
	aURI := source.FileURI(aPath)
	bURI := source.FileURI(bPath)
	sharedURI := source.FileURI(sharedPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(sharedURI), LanguageID: "lua", Version: 1, Text: sharedText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(sharedURI, 1)
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)},
			Position:     protocol.Position{Line: 2, Character: 0},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("completion result = %T", comp)
	}
	counts := map[string]int{}
	for _, item := range cl.Items {
		counts[item.Label]++
	}
	if counts["a_only"] == 0 || counts["b_only"] == 0 {
		t.Fatalf("multi-parent completion missing globals: %+v", counts)
	}
	if counts["print"] != 1 {
		t.Fatalf("multi-parent completion did not dedupe API item: count=%d", counts["print"])
	}
	// Definitions target the appropriate parent cart root.
	for _, tc := range []struct {
		needle string
		want   string
	}{
		{"a_only", aURI},
		{"b_only", bURI},
	} {
		idx := strings.Index(sharedText, tc.needle)
		def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
			TextDocumentPositionParams: protocol.TextDocumentPositionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)},
				Position:     byteOffsetToPosition(sharedText, idx+1),
			},
		})
		if err != nil || def == nil {
			t.Fatalf("%s definition = %+v, %v", tc.needle, def, err)
		}
		locs, ok := def.(protocol.LocationSlice)
		if !ok || len(locs) != 1 || string(locs[0].URI) != tc.want {
			t.Fatalf("%s definition = %#v, want %s", tc.needle, def, tc.want)
		}
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPIncludedNonASCIIUTF16Targets(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	cartText := testCart("#include lib.lua\nlib_fn()\n")
	libText := "local s = \"😀\"; function lib_fn(x)\n  return x\nend\nlocal t = \"😀\"; pr"
	writeTestFile(t, cartPath, cartText)
	writeTestFile(t, libPath, libText)
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	libCodec := NewPositionCodec([]byte(libText), EncodingUTF16)
	nameStart := strings.Index(libText, "lib_fn")
	wantRange := libCodec.RangeForSpan(nameStart, nameStart+len("lib_fn"))
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     byteOffsetToPosition(cartText, strings.Index(cartText, "lib_fn()")+1),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("included non-ASCII definition = %+v, %v", def, err)
	}
	locs, ok := def.(protocol.LocationSlice)
	if !ok || len(locs) != 1 || string(locs[0].URI) != libURI {
		t.Fatalf("included non-ASCII definition = %#v", def)
	}
	if locs[0].Range != wantRange {
		t.Fatalf("included non-ASCII definition range = %+v, want %+v", locs[0].Range, wantRange)
	}
	symsRes, err := s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
	})
	if err != nil || symsRes == nil {
		t.Fatalf("included document symbols = %+v, %v", symsRes, err)
	}
	syms, ok := symsRes.(protocol.DocumentSymbolSlice)
	if !ok {
		t.Fatalf("included document symbols = %T", symsRes)
	}
	var fn *protocol.DocumentSymbol
	for i := range syms {
		if syms[i].Name == "lib_fn" {
			fn = &syms[i]
		}
	}
	if fn == nil || fn.SelectionRange != wantRange {
		t.Fatalf("included lib_fn symbol = %+v, want selection %+v", fn, wantRange)
	}
	// Included-file UTF-16 completion replacement range after a non-BMP char.
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     libCodec.OffsetToPosition(len(libText)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("included completion = %T", comp)
	}
	var printItem *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "print" {
			printItem = &cl.Items[i]
		}
	}
	if printItem == nil {
		t.Fatalf("included UTF-16 completion missing print: %+v", cl.Items)
	}
	edit, ok := printItem.TextEdit.(*protocol.TextEdit)
	if !ok {
		t.Fatalf("included print edit = %#v", printItem.TextEdit)
	}
	wantEdit := libCodec.RangeForSpan(len(libText)-2, len(libText))
	if edit.Range != wantEdit {
		t.Fatalf("included UTF-16 print edit range = %+v, want %+v", edit.Range, wantEdit)
	}
	// Included-file symbol hover range after a non-BMP char.
	tStart := strings.LastIndex(libText, "t =")
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     libCodec.OffsetToPosition(tStart),
		},
	})
	if err != nil || hover == nil || hover.Range == nil {
		t.Fatalf("included UTF-16 hover = %+v, %v", hover, err)
	}
	wantHoverRange := libCodec.RangeForSpan(tStart, tStart+1)
	if *hover.Range != wantHoverRange || hover.Range.Start.Character >= uint32(tStart) {
		t.Fatalf("included UTF-16 hover range = %+v, want %+v", *hover.Range, wantHoverRange)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPStandaloneAnchorHoverSuppression(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "anchor.lua")
	text := "local s = \"abc\" --[[x]] zzz\n"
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
	for _, tc := range []struct {
		name string
		off  int
	}{
		{"string", strings.Index(text, `"abc"`) + 2},
		{"comment", strings.Index(text, "--[[x]]") + 4},
		{"unknown identifier", strings.Index(text, "zzz") + 1},
	} {
		hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
			TextDocumentPositionParams: protocol.TextDocumentPositionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
				Position:     byteOffsetToPosition(text, tc.off),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if hover != nil {
			t.Errorf("hover inside %s = %+v, want nil", tc.name, hover)
		}
	}
	// Whitespace on the anchor line still gets budget hover.
	wsOff := strings.Index(text, " s")
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     byteOffsetToPosition(text, wsOff),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("anchor whitespace hover = %+v, %v", hover, err)
	}
	if mc, _ := hover.Contents.(*protocol.MarkupContent); mc == nil || !strings.Contains(mc.Value, "PICO-8 cart budget") {
		t.Fatalf("anchor whitespace hover contents = %#v", hover.Contents)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPCartDocumentSymbolsUTF16Tabs(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "tabs.p8")
	cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nfunction first() end\n-->8\n-- logic\nlocal s = \"😀\"; function second() end\n"
	writeTestFile(t, path, cartText)
	cartURI := source.FileURI(path)
	codec := NewPositionCodec([]byte(cartText), EncodingUTF16)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	res, err := s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
	})
	if err != nil || res == nil {
		t.Fatalf("cart document symbols = %+v, %v", res, err)
	}
	syms, ok := res.(protocol.DocumentSymbolSlice)
	if !ok || len(syms) != 2 {
		t.Fatalf("cart document symbols = %#v", res)
	}
	var tab2 *protocol.DocumentSymbol
	for i := range syms {
		for _, ch := range syms[i].Children {
			if ch.Name == "second" {
				tab2 = &syms[i]
			}
		}
	}
	if tab2 == nil {
		t.Fatalf("tab2 namespace missing: %+v", syms)
	}
	markerStart := strings.Index(cartText, "-->8")
	if want := codec.RangeForSpan(markerStart, markerStart+len("-->8")); tab2.SelectionRange != want {
		t.Fatalf("tab2 selection = %+v, want %+v", tab2.SelectionRange, want)
	}
	var second *protocol.DocumentSymbol
	for i := range tab2.Children {
		if tab2.Children[i].Name == "second" {
			second = &tab2.Children[i]
		}
	}
	if second == nil {
		t.Fatalf("tab2 child second missing: %+v", tab2.Children)
	}
	secStart := strings.Index(cartText, "second")
	wantSel := codec.RangeForSpan(secStart, secStart+len("second"))
	if second.SelectionRange != wantSel || second.SelectionRange.Start.Character >= uint32(secStart) {
		t.Fatalf("tab2 second selection = %+v, want %+v", second.SelectionRange, wantSel)
	}
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     codec.OffsetToPosition(secStart),
		},
	})
	if err != nil || hover == nil || hover.Range == nil {
		t.Fatalf("tab2 hover = %+v, %v", hover, err)
	}
	wantHover := codec.RangeForSpan(secStart, secStart+len("second"))
	if *hover.Range != wantHover || hover.Range.Start.Character >= uint32(secStart) {
		t.Fatalf("tab2 hover range = %+v, want %+v", *hover.Range, wantHover)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPRootlessIncludedHoverSuppression(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	libText := "local s = \"abc\" -- comment\n"
	writeTestFile(t, cartPath, testCart("#include lib.lua\n"))
	writeTestFile(t, libPath, libText)
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	// Open only the cart so lib.lua is resolved as a cart-included file.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: testCart("#include lib.lua\n"),
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	for _, tc := range []struct {
		name string
		off  int
	}{
		{"string", strings.Index(libText, `"abc"`) + 2},
		{"comment", strings.Index(libText, "-- comment") + 3},
		{"keyword", strings.Index(libText, "local") + 1},
	} {
		hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
			TextDocumentPositionParams: protocol.TextDocumentPositionParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
				Position:     byteOffsetToPosition(libText, tc.off),
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if hover != nil {
			t.Errorf("rootless included hover inside %s = %+v, want nil", tc.name, hover)
		}
	}
	// Whitespace on line 0 still gets parent budget hover.
	wsOff := strings.Index(libText, " s")
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     byteOffsetToPosition(libText, wsOff),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("rootless included whitespace hover = %+v, %v", hover, err)
	}
	if mc, _ := hover.Contents.(*protocol.MarkupContent); mc == nil || !strings.Contains(mc.Value, "PICO-8 cart budget") {
		t.Fatalf("rootless included whitespace hover = %#v", hover.Contents)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPMethodCompletionKindAndMultiParentDefinitionUnion(t *testing.T) {
	root := t.TempDir()
	methodPath := filepath.Join(root, "method.lua")
	methodText := "local t = {}\nfunction t:m() end\nt."
	writeTestFile(t, methodPath, methodText)
	methodURI := source.FileURI(methodPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(methodURI), LanguageID: "pico8-lua", Version: 1, Text: methodText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(methodURI, 1)
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(methodURI)},
			Position:     byteOffsetToPosition(methodText, len(methodText)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("method completion = %T", comp)
	}
	var methodItem *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "m" {
			methodItem = &cl.Items[i]
		}
	}
	if methodItem == nil || methodItem.Kind != protocol.CompletionItemKindMethod {
		t.Fatalf("method completion item = %+v", methodItem)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}

	// Two parent carts define the same global and share a helper definition.
	aPath := filepath.Join(root, "a.p8")
	bPath := filepath.Join(root, "b.p8")
	sharedPath := filepath.Join(root, "shared2.lua")
	sharedText := "common()\nhelper()\nfunction helper() end\n"
	writeTestFile(t, aPath, testCart("#include shared2.lua\nfunction common() end\n"))
	writeTestFile(t, bPath, testCart("#include shared2.lua\nfunction common() end\n"))
	writeTestFile(t, sharedPath, sharedText)
	aURI := source.FileURI(aPath)
	bURI := source.FileURI(bPath)
	sharedURI := source.FileURI(sharedPath)
	s2 := startSession(t)
	s2.initialize(root, nil, false, false, false)
	if err := s2.srv.DidOpen(s2.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(sharedURI), LanguageID: "lua", Version: 1, Text: sharedText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s2.waitDiagVersion(sharedURI, 1)
	def, err := s2.srv.Definition(s2.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)},
			Position:     byteOffsetToPosition(sharedText, strings.Index(sharedText, "common")+1),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("common definition = %+v, %v", def, err)
	}
	locs, ok := def.(protocol.LocationSlice)
	if !ok || len(locs) != 2 || string(locs[0].URI) != aURI || string(locs[1].URI) != bURI {
		t.Fatalf("common definition locations = %#v", def)
	}
	def, err = s2.srv.Definition(s2.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)},
			Position:     byteOffsetToPosition(sharedText, strings.Index(sharedText, "helper()")+1),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("helper definition = %+v, %v", def, err)
	}
	locs, ok = def.(protocol.LocationSlice)
	if !ok || len(locs) != 1 || string(locs[0].URI) != sharedURI {
		t.Fatalf("helper definition locations = %#v", def)
	}
	if code := s2.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
