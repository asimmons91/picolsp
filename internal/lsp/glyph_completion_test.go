package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPGlyphCompletionUTF8AndUTF16IncludedDocument(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enc      protocol.PositionEncodingKind
		encoding Encoding
	}{
		{"utf8", protocol.PositionEncodingKindUTF8, EncodingUTF8},
		{"utf16", protocol.PositionEncodingKindUTF16, EncodingUTF16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			cartPath := filepath.Join(root, "game.p8")
			libPath := filepath.Join(root, "lib.lua")
			cartText := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n#include lib.lua\n"
			libText := "local s = \"😀 p8-up\"\n-- p8-up\n"
			writeTestFile(t, cartPath, cartText)
			writeTestFile(t, libPath, libText)
			cartURI := source.FileURI(cartPath)
			libURI := source.FileURI(libPath)

			s := startSession(t)
			res := s.initialize(root, []protocol.PositionEncodingKind{tc.enc}, false, false, false)
			if res.Capabilities.PositionEncoding != tc.enc {
				t.Fatalf("positionEncoding = %q, want %q", res.Capabilities.PositionEncoding, tc.enc)
			}
			if res.Capabilities.CompletionProvider == nil ||
				len(res.Capabilities.CompletionProvider.TriggerCharacters) != 3 ||
				res.Capabilities.CompletionProvider.TriggerCharacters[0] != "." ||
				res.Capabilities.CompletionProvider.TriggerCharacters[1] != ":" ||
				res.Capabilities.CompletionProvider.TriggerCharacters[2] != "@" {
				t.Fatalf("completion capabilities changed: %+v", res.Capabilities.CompletionProvider)
			}
			if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
				URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
			}}); err != nil {
				t.Fatal(err)
			}
			_ = s.waitDiagVersion(cartURI, 1)

			libCodec := NewPositionCodec([]byte(libText), tc.encoding)
			aliasStart := strings.Index(libText, "p8-up")
			aliasEnd := aliasStart + len("p8-up")
			comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
					Position:     libCodec.OffsetToPosition(aliasEnd),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cl, ok := comp.(*protocol.CompletionList)
			if !ok || cl.IsIncomplete || len(cl.Items) != 1 {
				t.Fatalf("glyph completion = %#v", comp)
			}
			item := cl.Items[0]
			if item.Label != "⬆️ Up button" || item.Kind != protocol.CompletionItemKindSnippet {
				t.Fatalf("glyph item = %+v", item)
			}
			if item.InsertTextFormat != protocol.InsertTextFormatPlainText {
				t.Errorf("insertTextFormat = %v", item.InsertTextFormat)
			}
			if v, ok := item.FilterText.Get(); !ok || v != "p8-up" {
				t.Errorf("filterText = %v %v", v, ok)
			}
			if v, ok := item.SortText.Get(); !ok || v != "6:p8-up" {
				t.Errorf("sortText = %v %v", v, ok)
			}
			if v, ok := item.Detail.Get(); !ok || !strings.Contains(v, "P8SCII 148") || !strings.Contains(v, "button 2") {
				t.Errorf("detail = %v %v", v, ok)
			}
			doc, ok := item.Documentation.(*protocol.MarkupContent)
			if !ok || !strings.Contains(doc.Value, "`p8-up`") ||
				!strings.Contains(doc.Value, "`chr(148)`") ||
				!strings.Contains(doc.Value, "pico-8_manual.html#BTN") {
				t.Errorf("documentation = %#v", item.Documentation)
			}
			if v, ok := item.InsertText.Get(); !ok || v != "\u2b06\ufe0f" {
				t.Errorf("insertText = %q %v", v, ok)
			}
			edit, ok := item.TextEdit.(*protocol.TextEdit)
			if !ok || edit == nil {
				t.Fatalf("glyph TextEdit = %#v", item.TextEdit)
			}
			wantRange := libCodec.RangeForSpan(aliasStart, aliasEnd)
			if edit.Range != wantRange || edit.NewText != "\u2b06\ufe0f" {
				t.Fatalf("glyph edit = %+v, want range %+v", edit, wantRange)
			}

			// Comment alias completes as glyph-only as well.
			commentStart := strings.Index(libText, "-- p8-up") + len("-- p8-up")
			comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
					Position:     libCodec.OffsetToPosition(commentStart),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cl, ok = comp.(*protocol.CompletionList)
			if !ok || len(cl.Items) != 1 || cl.Items[0].Label != "⬆️ Up button" {
				t.Fatalf("comment glyph completion = %#v", comp)
			}
			if code := s.close(); code != 0 {
				t.Fatalf("exit = %d", code)
			}
		})
	}
}

func TestLSPGlyphCompletionIncompletePrefixSignaling(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.lua")
	text := "x = p\nx = p8\nx = p8-\nx = p8-u\n"
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF8}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 1)

	cases := []struct {
		name           string
		needle         string
		wantIncomplete bool
		wantItems      int
	}{
		{"p prefix", "x = p", true, -1},
		{"p8 prefix", "x = p8", true, 0},
		{"p8- trigger", "x = p8-", false, 45},
		{"p8-u trigger", "x = p8-u", false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
					Position:     positionAfter(text, tc.needle),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			cl, ok := comp.(*protocol.CompletionList)
			if !ok {
				t.Fatalf("completion = %T %#v", comp, comp)
			}
			if cl.IsIncomplete != tc.wantIncomplete {
				t.Fatalf("IsIncomplete = %v, want %v (items=%d)", cl.IsIncomplete, tc.wantIncomplete, len(cl.Items))
			}
			if tc.wantItems >= 0 && len(cl.Items) != tc.wantItems {
				t.Fatalf("items = %d, want %d", len(cl.Items), tc.wantItems)
			}
			if tc.name == "p8-u trigger" && cl.Items[0].Label != "⬆️ Up button" {
				t.Fatalf("p8-u item = %+v", cl.Items[0])
			}
		})
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPGlyphConstantHoverAndDefinition(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.lua")
	text := "btn(⬆️, 0)\n"
	writeTestFile(t, path, text)
	docURI := source.FileURI(path)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF8}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	diags := s.waitDiagVersion(docURI, 1)
	for _, d := range diags.Diagnostics {
		if protocolDiagnosticCodeString(d) == "undefined-global" {
			t.Fatalf("button glyph produced undefined-global: %+v", d)
		}
	}
	glyphPos := byteOffsetToPosition(text, strings.Index(text, "⬆️"))
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     glyphPos,
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("glyph hover = %+v, %v", hover, err)
	}
	mc, ok := hover.Contents.(*protocol.MarkupContent)
	if !ok || mc.Value == "" {
		t.Fatalf("glyph hover contents = %#v", hover.Contents)
	}
	for _, want := range []string{"(constant) ⬆️: 2", "Built-in constant", "chr(148)", "Button 2", "pico-8_manual.html#BTN"} {
		if !strings.Contains(mc.Value, want) {
			t.Errorf("hover missing %q:\n%s", want, mc.Value)
		}
	}
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
			Position:     glyphPos,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if def != nil {
		t.Errorf("built-in glyph definition = %#v", def)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}
