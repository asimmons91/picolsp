package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func TestLSPAnnotationCompletionTypesKindsAndEncodings(t *testing.T) {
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
			cartText := testCart(`---@class Box<T>
---@enum State
---@field idle 1
---@type 
local x = 1
`)
			writeTestFile(t, cartPath, cartText)
			cartURI := source.FileURI(cartPath)
			s := startSession(t)
			s.initialize(root, []protocol.PositionEncodingKind{tc.enc}, false, false, false)
			if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
				URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: cartText,
			}}); err != nil {
				t.Fatal(err)
			}
			_ = s.waitDiagVersion(cartURI, 1)

			codec := NewPositionCodec([]byte(cartText), tc.encoding)
			marker := "---@type "
			typeLineStart := strings.Index(cartText, marker)
			cursor := typeLineStart + len(marker)
			comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
					Position:     codec.OffsetToPosition(cursor),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			list, ok := comp.(*protocol.CompletionList)
			if !ok || list.IsIncomplete {
				t.Fatalf("completion result = %#v", comp)
			}
			state := completionByLabel(list.Items, "State")
			if state == nil || state.Kind != protocol.CompletionItemKindEnum {
				t.Fatalf("State completion = %+v (all=%+v)", state, list.Items)
			}
			tparam := completionByLabel(list.Items, "T")
			if tparam == nil || tparam.Kind != protocol.CompletionItemKindTypeParameter {
				t.Fatalf("T completion = %+v", tparam)
			}
			fun := completionByLabel(list.Items, "fun")
			if fun == nil || fun.Kind != protocol.CompletionItemKindSnippet ||
				fun.InsertTextFormat != protocol.InsertTextFormatSnippet {
				t.Fatalf("fun completion = %+v", fun)
			}
			edit, ok := fun.TextEdit.(*protocol.TextEdit)
			if !ok || edit.NewText != "fun(${1:a: any}): ${2:any}" {
				t.Fatalf("fun edit = %#v", fun.TextEdit)
			}
			stateEdit, ok := state.TextEdit.(*protocol.TextEdit)
			if !ok {
				t.Fatalf("State edit = %#v", state.TextEdit)
			}
			wantPos := codec.OffsetToPosition(cursor)
			if stateEdit.Range.Start != wantPos || stateEdit.Range.End != wantPos {
				t.Fatalf("State range = %+v, want %+v", stateEdit.Range, wantPos)
			}

			// Replace a partial type token and verify the edit range.
			partial := testCart("---@class Player\n---@type Pl\nlocal x = 1\n")
			if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
				TextDocument: protocol.VersionedTextDocumentIdentifier{
					TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2,
				},
				ContentChanges: []protocol.TextDocumentContentChangeEvent{
					&protocol.TextDocumentContentChangeWholeDocument{Text: partial},
				},
			}); err != nil {
				t.Fatal(err)
			}
			_ = s.waitDiagVersion(cartURI, 2)
			partialCodec := NewPositionCodec([]byte(partial), tc.encoding)
			plStart := strings.Index(partial, "---@type Pl") + len("---@type ")
			plEnd := plStart + len("Pl")
			comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
					Position:     partialCodec.OffsetToPosition(plEnd),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			list = comp.(*protocol.CompletionList)
			player := completionByLabel(list.Items, "Player")
			if player == nil || player.Kind != protocol.CompletionItemKindClass {
				t.Fatalf("Player completion = %+v (all=%+v)", player, list.Items)
			}
			playerEdit, ok := player.TextEdit.(*protocol.TextEdit)
			if !ok {
				t.Fatalf("Player edit = %#v", player.TextEdit)
			}
			if playerEdit.Range.Start != partialCodec.OffsetToPosition(plStart) ||
				playerEdit.Range.End != partialCodec.OffsetToPosition(plEnd) ||
				playerEdit.NewText != "Player" {
				t.Fatalf("Player edit = %+v", playerEdit)
			}

			// Tag completion replaces @partial with @tag and trailing space.
			tagText := testCart("---@pa\nlocal x = 1\n")
			if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
				TextDocument: protocol.VersionedTextDocumentIdentifier{
					TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 3,
				},
				ContentChanges: []protocol.TextDocumentContentChangeEvent{
					&protocol.TextDocumentContentChangeWholeDocument{Text: tagText},
				},
			}); err != nil {
				t.Fatal(err)
			}
			_ = s.waitDiagVersion(cartURI, 3)
			tagCodec := NewPositionCodec([]byte(tagText), tc.encoding)
			tagAt := strings.Index(tagText, "---@pa") + len("---@pa")
			comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
					Position:     tagCodec.OffsetToPosition(tagAt),
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			list = comp.(*protocol.CompletionList)
			param := completionByLabel(list.Items, "@param")
			if param == nil || param.Kind != protocol.CompletionItemKindKeyword {
				t.Fatalf("@param completion = %+v (all=%+v)", param, list.Items)
			}
			pEdit, ok := param.TextEdit.(*protocol.TextEdit)
			if !ok {
				t.Fatalf("@param edit = %#v", param.TextEdit)
			}
			atPos := strings.Index(tagText, "---@pa") + len("---")
			if pEdit.Range.Start != tagCodec.OffsetToPosition(atPos) ||
				pEdit.Range.End != tagCodec.OffsetToPosition(tagAt) ||
				pEdit.NewText != "@param " {
				t.Fatalf("@param edit = %+v", pEdit)
			}
		})
	}
}

func completionByLabel(items []protocol.CompletionItem, label string) *protocol.CompletionItem {
	for i := range items {
		if items[i].Label == label {
			return &items[i]
		}
	}
	return nil
}

func TestLSPAtTriggerOnlyServesAnnotations(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.lua")
	code := "x = @\n"
	writeTestFile(t, path, code)
	uriStr := source.FileURI(path)
	s := startSession(t)
	s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16}, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(uriStr), LanguageID: "pico8-lua", Version: 1, Text: code,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(uriStr, 1)
	atTrigger := &protocol.CompletionContext{
		TriggerKind: protocol.CompletionTriggerKindTriggerCharacter, TriggerCharacter: stringPtr("@"),
	}
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(uriStr)},
			Position:     lspPositionAt(code, strings.Index(code, "@")+1),
		},
		Context: *atTrigger,
	})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("completion result = %#v", comp)
	}
	if len(list.Items) != 0 {
		t.Fatalf("code @ trigger returned %d items, want 0: %+v", len(list.Items), list.Items)
	}

	// Annotation contexts still complete for @-triggered requests.
	ann := "---@pa\nlocal x = 1\n"
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(uriStr)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: ann},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(uriStr, 2)
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(uriStr)},
			Position:     lspPositionAt(ann, strings.Index(ann, "---@pa")+len("---@pa")),
		},
		Context: *atTrigger,
	})
	if err != nil {
		t.Fatal(err)
	}
	list = comp.(*protocol.CompletionList)
	if completionByLabel(list.Items, "@param") == nil {
		t.Fatalf("@ trigger in annotation context missing @param: %+v", list.Items)
	}

	// Explicit/invoked completion in code keeps the pre-existing behavior.
	code2 := "local visible = 1\nx = @\n"
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(uriStr)}, Version: 3,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: code2},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(uriStr, 3)
	comp, err = s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(uriStr)},
			Position:     lspPositionAt(code2, strings.LastIndex(code2, "@")+1),
		},
		Context: protocol.CompletionContext{TriggerKind: protocol.CompletionTriggerKindInvoked},
	})
	if err != nil {
		t.Fatal(err)
	}
	list = comp.(*protocol.CompletionList)
	if completionByLabel(list.Items, "visible") == nil {
		t.Fatalf("invoked completion after @ lost normal items: %+v", list.Items)
	}
}
