package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func byteOffsetToPosition(text string, offset int) protocol.Position {
	if offset < 0 {
		offset = 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	line := 0
	lineStart := 0
	for i := 0; i < offset; i++ {
		if text[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	return protocol.Position{Line: uint32(line), Character: uint32(offset - lineStart)}
}

func positionAfter(text, needle string) protocol.Position {
	idx := strings.Index(text, needle)
	if idx < 0 {
		return protocol.Position{}
	}
	return byteOffsetToPosition(text, idx+len(needle))
}

func positionInside(text, needle string) protocol.Position {
	idx := strings.Index(text, needle)
	if idx < 0 {
		return protocol.Position{}
	}
	return byteOffsetToPosition(text, idx+1)
}

func TestLSPCompletionHoverSignatureDefinitionAndDocumentSymbols(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	cartText := `pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
#include lib.lua
function boot()
  local cfg = {speed = 2}
  pr
  print(cfg.)
  helper()
end
-->8
-- logic
--- Adds one to a value.
function helper(x)
  local s = "ok"
  s:
  return lib_fn(x)
end
`
	writeTestFile(t, cartPath, cartText)
	writeTestFile(t, libPath, "function lib_fn(x)\n  return x + 1\nend\n")
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	res := s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF8}, false, false, false)
	if res.Capabilities.CompletionProvider == nil || res.Capabilities.SignatureHelpProvider == nil ||
		res.Capabilities.DefinitionProvider == nil || res.Capabilities.DocumentSymbolProvider == nil {
		t.Fatalf("missing Phase 3 capabilities: %+v", res.Capabilities)
	}

	// Completion in name position: pr -> print builtin.
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionAfter(cartText, "  pr"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl, ok := comp.(*protocol.CompletionList)
	if !ok || cl.IsIncomplete {
		t.Fatalf("completion = %T %#v", comp, comp)
	}
	var printItem *protocol.CompletionItem
	for i := range cl.Items {
		if cl.Items[i].Label == "print" {
			printItem = &cl.Items[i]
		}
		if cl.Items[i].Label == "PRINT" {
			t.Errorf("completion label not canonical lowercase")
		}
	}
	if printItem == nil || printItem.Detail.IsZero() {
		t.Fatalf("print completion item = %+v; items=%+v", printItem, cl.Items)
	}

	// Member completion after cfg. uses static table literal fields.
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionAfter(cartText, "print(cfg."),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl = comp.(*protocol.CompletionList)
	foundSpeed := false
	for _, item := range cl.Items {
		if item.Label == "speed" {
			foundSpeed = true
		}
		if item.Label == "print" || item.Label == "helper" {
			t.Errorf("member completion leaked global %q", item.Label)
		}
	}
	if !foundSpeed {
		t.Fatalf("member completion missing speed: %+v", cl.Items)
	}

	// String receiver on ':' returns no items and no globals.
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionAfter(cartText, "  s:"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl = comp.(*protocol.CompletionList)
	if len(cl.Items) != 0 {
		t.Fatalf("string receiver completion = %+v", cl.Items)
	}

	// Completion inside a comment returns an empty list.
	commentText := strings.Replace(cartText, "  s:\n", "  -- comment.\n  s:\n", 1)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: commentText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionAfter(commentText, "  -- comment."),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	cl = comp.(*protocol.CompletionList)
	if len(cl.Items) != 0 {
		t.Fatalf("comment completion = %+v", cl.Items)
	}
	// Refresh overlay back to original for later queries by reopening via change.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: cartText}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 2)

	// Signature help on a built-in call.
	cart2 := `pico-8 cartridge // http://www.pico-8.com
version 43
__lua__
spr(1, 2, 
`
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 3,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: cart2}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 3)
	sh, err := s.srv.SignatureHelp(s.ctx, &protocol.SignatureHelpParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionAfter(cart2, "spr(1, 2, "),
		},
	})
	if err != nil || sh == nil || len(sh.Signatures) == 0 {
		t.Fatalf("signatureHelp = %+v, %v", sh, err)
	}
	if v, ok := sh.ActiveParameter.Get(); !ok || v != 2 {
		t.Fatalf("activeParameter = %v,%v want 2", v, ok)
	}
	if !strings.Contains(sh.Signatures[0].Label, "spr(n, x, y, [w], [h], [flip_x], [flip_y])") {
		t.Fatalf("signature label = %q", sh.Signatures[0].Label)
	}

	// Hover on API builtin and user symbol; budget anchor hover remains.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 4,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: cartText}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 4)
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionInside(cartText, "helper()"),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("helper hover = %+v, %v", hover, err)
	}
	hm, _ := hover.Contents.(*protocol.MarkupContent)
	if hm == nil || !strings.Contains(hm.Value, "Adds one") || !strings.Contains(hm.Value, "game.p8:") {
		t.Fatalf("helper hover = %#v", hover.Contents)
	}
	hover, err = s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionInside(cartText, "print(cfg.)"),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("print hover = %+v, %v", hover, err)
	}
	hm, _ = hover.Contents.(*protocol.MarkupContent)
	if hm == nil || !strings.Contains(hm.Value, "pico-8_manual.html#PRINT") {
		t.Fatalf("print hover = %#v", hover.Contents)
	}
	// Budget hover on __lua__ delimiter line still returns cart budget.
	hover, err = s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     protocol.Position{Line: 2, Character: 0},
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("cart budget hover = %+v, %v", hover, err)
	}
	hm, _ = hover.Contents.(*protocol.MarkupContent)
	if hm == nil || !strings.Contains(hm.Value, "PICO-8 cart budget") {
		t.Fatalf("cart budget hover = %#v", hover.Contents)
	}

	// Definition to unopened included .lua file.
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionInside(cartText, "lib_fn(x)"),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("lib_fn definition = %+v, %v", def, err)
	}
	locs, ok := def.(protocol.LocationSlice)
	if !ok || len(locs) != 1 || string(locs[0].URI) != libURI || locs[0].Range.Start.Line != 0 {
		t.Fatalf("lib_fn definition = %#v", def)
	}
	// Definition on #include filename jumps to included file start.
	def, err = s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     positionInside(cartText, "lib.lua"),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("include definition = %+v, %v", def, err)
	}
	locs, _ = def.(protocol.LocationSlice)
	if len(locs) != 1 || string(locs[0].URI) != libURI || locs[0].Range.Start.Line != 0 {
		t.Fatalf("include definition = %#v", def)
	}

	// Document symbols on cart group by tab and exclude included file symbols.
	dsRes, err := s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
	})
	if err != nil || dsRes == nil {
		t.Fatalf("documentSymbol = %+v, %v", dsRes, err)
	}
	ds, ok := dsRes.(protocol.DocumentSymbolSlice)
	if !ok || len(ds) != 2 {
		t.Fatalf("document symbols = %#v", dsRes)
	}
	if ds[0].Kind != protocol.SymbolKindNamespace {
		t.Errorf("tab group kind = %v", ds[0].Kind)
	}
	if ds[1].Name != "logic" {
		t.Errorf("tab 2 name = %q", ds[1].Name)
	}
	foundHelper := false
	for _, child := range ds[1].Children {
		if child.Name == "helper" {
			foundHelper = true
		}
		if child.Name == "lib_fn" {
			t.Errorf("included symbol leaked into cart outline")
		}
	}
	if !foundHelper {
		t.Errorf("cart outline missing helper: %+v", ds[1].Children)
	}
	// Included .lua outline is its own document.
	dsRes, err = s.srv.DocumentSymbol(s.ctx, &protocol.DocumentSymbolParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
	})
	if err != nil || dsRes == nil {
		t.Fatalf("lib documentSymbol = %+v, %v", dsRes, err)
	}
	libDS, _ := dsRes.(protocol.DocumentSymbolSlice)
	if len(libDS) != 1 || libDS[0].Name != "lib_fn" {
		t.Fatalf("lib outline = %#v", dsRes)
	}
	// The unopened lib file remains unchanged (definition target may be unopened).
	if _, err := os.Stat(libPath); err != nil {
		t.Fatal(err)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPDefinitionInIncludedP8TabAndStandaloneHoverPrecedence(t *testing.T) {
	root := t.TempDir()
	tabsPath := filepath.Join(root, "lib.p8")
	tabsText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nfunction tab_zero() end\n-->8\nfunction tab_one()\n  return 42\nend\n"
	writeTestFile(t, tabsPath, tabsText)
	mainPath := filepath.Join(root, "main.p8")
	mainText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.p8:1\ntab_one()\n"
	writeTestFile(t, mainPath, mainText)
	standalonePath := filepath.Join(root, "solo.lua")
	writeTestFile(t, standalonePath, "print(\"x\")\n")
	mainURI := source.FileURI(mainPath)
	tabsURI := source.FileURI(tabsPath)
	soloURI := source.FileURI(standalonePath)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF8}, false, false, false)
	// Definition inside included .p8 tab maps back to the target cart's tab line.
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     positionInside(mainText, "tab_one()"),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("tab_one definition = %+v, %v", def, err)
	}
	locs, _ := def.(protocol.LocationSlice)
	if len(locs) != 1 || string(locs[0].URI) != tabsURI || locs[0].Range.Start.Line != 5 || locs[0].Range.Start.Character != 9 {
		t.Fatalf("tab_one definition = %#v", def)
	}
	// Standalone .lua first-line token hover shows symbol hover; whitespace on
	// the first line shows budget hover.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(soloURI), LanguageID: "pico8-lua", Version: 1, Text: "print(\"x\")\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(soloURI, 1)
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(soloURI)},
			Position:     protocol.Position{Line: 0, Character: 2},
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("standalone symbol hover = %+v, %v", hover, err)
	}
	if hm, _ := hover.Contents.(*protocol.MarkupContent); hm == nil || !strings.Contains(hm.Value, "pico-8_manual.html#PRINT") {
		t.Fatalf("standalone symbol hover = %#v", hover.Contents)
	}
	hover, err = s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(soloURI)},
			Position:     protocol.Position{Line: 0, Character: 5},
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("standalone budget hover = %+v, %v", hover, err)
	}
	if hm, _ := hover.Contents.(*protocol.MarkupContent); hm == nil || !strings.Contains(hm.Value, "PICO-8 cart budget") {
		t.Fatalf("standalone budget hover = %#v", hover.Contents)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
