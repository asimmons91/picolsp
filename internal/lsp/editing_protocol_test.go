package lsp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/version"
)

const editingV1Capability = `{"picolsp":{"editing":{"versions":[1]}}}`

func editingCapabilityVersions(t *testing.T, res *protocol.InitializeResult) ([]int, bool) {
	t.Helper()
	if len(res.Capabilities.Experimental) == 0 {
		return nil, false
	}
	var obj struct {
		Picolsp struct {
			Editing struct {
				Versions []int `json:"versions"`
			} `json:"editing"`
		} `json:"picolsp"`
	}
	if err := json.Unmarshal([]byte(res.Capabilities.Experimental), &obj); err != nil {
		t.Fatalf("bad server experimental capability %s: %v", res.Capabilities.Experimental, err)
	}
	return obj.Picolsp.Editing.Versions, len(obj.Picolsp.Editing.Versions) > 0
}

func rpcCode(err error) jsonrpc2.Code {
	var rpcErr *jsonrpc2.Error
	if errors.As(err, &rpcErr) {
		return rpcErr.Code
	}
	return 0
}

func callEnterRequest(t *testing.T, s *testSession, params any) (EnterResponse, error) {
	t.Helper()
	res, err := s.srv.Request(s.ctx, MethodPicolspEnter, params)
	if err != nil {
		return EnterResponse{}, err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var out EnterResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode picolsp/enter response %s: %v", raw, err)
	}
	return out, nil
}

func enterParamsFor(uriStr string, version int, line, char int, tabSize int, insertSpaces bool) EnterParams {
	return EnterParams{
		TextDocument: EnterTextDocument{URI: uriStr, Version: version},
		Position:     protocol.Position{Line: uint32(line), Character: uint32(char)},
		Options:      EnterOptions{TabSize: tabSize, InsertSpaces: insertSpaces},
	}
}

func openEditingDoc(t *testing.T, s *testSession, path, languageID, text string, ver int32) string {
	t.Helper()
	docURI := source.FileURI(path)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: protocol.LanguageKind(languageID), Version: ver, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, ver)
	return docURI
}

func TestEditingNegotiationMatrix(t *testing.T) {
	budgetEditing := `{"picolsp":{"budget":{"versions":[1],"notifications":false},"editing":{"versions":[2,1],"extra":true}}}`
	cases := []struct {
		name        string
		capability  protocol.LSPAny
		rootConfig  string
		wantEditing bool
		wantBudget  bool
	}{
		{"absent", nil, "", false, false},
		{"wrong-shape", protocol.LSPAny(`{"picolsp":{"editing":{"versions":"1"}}}`), "", false, false},
		{"empty-versions", protocol.LSPAny(`{"picolsp":{"editing":{"versions":[]}}}`), "", false, false},
		{"duplicate-versions", protocol.LSPAny(`{"picolsp":{"editing":{"versions":[1,1]}}}`), "", false, false},
		{"non-integer-version", protocol.LSPAny(`{"picolsp":{"editing":{"versions":[1.5]}}}`), "", false, false},
		{"string-version", protocol.LSPAny(`{"picolsp":{"editing":{"versions":["1"]}}}`), "", false, false},
		{"non-positive-version", protocol.LSPAny(`{"picolsp":{"editing":{"versions":[0]}}}`), "", false, false},
		{"no-common", protocol.LSPAny(`{"picolsp":{"editing":{"versions":[2]}}}`), "", false, false},
		{"common-unknown-fields", protocol.LSPAny(`{"picolsp":{"future":1,"editing":{"versions":[2,1],"extra":true}}}`), "", true, false},
		{"budget-disabled-config-independent", protocol.LSPAny(editingV1Capability), `{"experimental":{"budgetNotifications":false}}`, true, false},
		{"both-protocols", protocol.LSPAny(budgetEditing), "", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.rootConfig != "" {
				writeTestFile(t, filepath.Join(root, ".picolsp.json"), tc.rootConfig)
			}
			s := startSession(t)
			defer s.close()
			res := s.initializeBudget(root, tc.capability, false, nil)
			versions, gotEditing := editingCapabilityVersions(t, res)
			if gotEditing != tc.wantEditing {
				t.Fatalf("editing capability present = %v, want %v (caps=%s)", gotEditing, tc.wantEditing, res.Capabilities.Experimental)
			}
			if tc.wantEditing && (len(versions) != 1 || versions[0] != version.EditingProtocolVersion) {
				t.Fatalf("editing capability versions = %v", versions)
			}
			gotBudget := hasExecuteCommand(res, CommandGetBudget)
			if gotBudget != tc.wantBudget {
				t.Fatalf("budget command present = %v, want %v", gotBudget, tc.wantBudget)
			}
			if !tc.wantEditing {
				_, err := callEnterRequest(t, s, map[string]any{
					"textDocument": map[string]any{"uri": "file:///none.lua", "version": 1},
					"position":     map[string]any{"line": 0, "character": 0},
				})
				if err == nil || rpcCode(err) != jsonrpc2.Code(protocol.LSPErrorCodesRequestFailed) {
					t.Fatalf("enter without negotiation error = %v (code=%v)", err, rpcCode(err))
				}
			}
			if !tc.wantBudget && tc.wantEditing {
				// Editing negotiation must not advertise the budget pull command.
				if len(res.Capabilities.Experimental) == 0 {
					t.Fatal("editing capability missing")
				}
			}
		})
	}
}

func TestEnterHelperApplyPassValidation(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	res := s.initializeBudget(root, protocol.LSPAny(editingV1Capability), false, nil)
	if v, ok := editingCapabilityVersions(t, res); !ok || len(v) != 1 || v[0] != 1 {
		t.Fatalf("editing capability = %v,%v", v, ok)
	}
	luaPath := filepath.Join(root, "main.lua")
	text := "if x then\n"
	docURI := openEditingDoc(t, s, luaPath, "pico8-lua", text, 1)

	resp, err := callEnterRequest(t, s, enterParamsFor(docURI, 1, 0, len("if x then"), 2, true))
	if err != nil {
		t.Fatal(err)
	}
	if resp.ProtocolVersion != 1 || resp.Status != enterStatusApply || resp.Cursor == nil {
		t.Fatalf("apply response = %+v", resp)
	}
	if len(resp.Edits) != 1 || resp.Edits[0].Range.Start != (protocol.Position{Line: 0, Character: 9}) ||
		resp.Edits[0].Range.End != (protocol.Position{Line: 0, Character: 9}) || resp.Edits[0].NewText != "\n  \nend" {
		t.Fatalf("apply edits = %+v", resp.Edits)
	}
	if *resp.Cursor != (protocol.Position{Line: 1, Character: 2}) {
		t.Fatalf("apply cursor = %+v", *resp.Cursor)
	}

	// Shorthand line is applied as same-indent newline, no closer.
	shortPath := filepath.Join(root, "short.lua")
	shortText := "if (x) y = 1\n"
	shortURI := openEditingDoc(t, s, shortPath, "pico8-lua", shortText, 1)
	shortResp, err := callEnterRequest(t, s, enterParamsFor(shortURI, 1, 0, len("if (x) y = 1"), 2, true))
	if err != nil {
		t.Fatal(err)
	}
	if shortResp.Status != enterStatusApply || len(shortResp.Edits) != 1 || shortResp.Edits[0].NewText != "\n" ||
		shortResp.Cursor == nil || *shortResp.Cursor != (protocol.Position{Line: 1, Character: 0}) {
		t.Fatalf("shorthand response = %+v", shortResp)
	}

	// Ordinary line is authoritative pass with no edits/cursor.
	plainPath := filepath.Join(root, "plain.lua")
	plainURI := openEditingDoc(t, s, plainPath, "pico8-lua", "a = 1\n", 1)
	passResp, err := callEnterRequest(t, s, enterParamsFor(plainURI, 1, 0, 5, 2, true))
	if err != nil {
		t.Fatal(err)
	}
	if passResp.Status != enterStatusPass || len(passResp.Edits) != 0 || passResp.Cursor != nil || passResp.ProtocolVersion != 1 {
		t.Fatalf("pass response = %+v", passResp)
	}
	// Mid-line cursor is pass.
	midResp, err := callEnterRequest(t, s, enterParamsFor(plainURI, 1, 0, 1, 2, true))
	if err != nil || midResp.Status != enterStatusPass {
		t.Fatalf("mid-line response = %+v, %v", midResp, err)
	}

	// Stale version returns ContentModified; updated version succeeds.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: "while x do\n"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(docURI, 2)
	_, err = callEnterRequest(t, s, enterParamsFor(docURI, 1, 0, 10, 2, true))
	if err == nil || rpcCode(err) != protocol.CodeContentModified {
		t.Fatalf("stale version error = %v (code=%v)", err, rpcCode(err))
	}
	updated, err := callEnterRequest(t, s, enterParamsFor(docURI, 2, 0, 10, 2, true))
	if err != nil || updated.Status != enterStatusApply {
		t.Fatalf("updated version response = %+v, %v", updated, err)
	}

	// Invalid params produce InvalidParams (-32602).
	badParams := []any{
		nil,
		`{}`,
		map[string]any{"textDocument": map[string]any{"uri": ""}, "position": map[string]any{"line": 0, "character": 0}},
		map[string]any{"textDocument": map[string]any{"uri": docURI}, "position": map[string]any{"line": 0, "character": 0}},
		map[string]any{"textDocument": map[string]any{"uri": docURI, "version": 2}, "position": map[string]any{"line": 0}},
		map[string]any{"textDocument": map[string]any{"uri": docURI, "version": 2}, "position": map[string]any{"line": -1, "character": 0}},
		map[string]any{"textDocument": map[string]any{"uri": docURI, "version": 2}, "position": map[string]any{"line": 0, "character": 0}, "options": map[string]any{"tabSize": -1}},
		map[string]any{"textDocument": map[string]any{"uri": docURI, "version": 2}, "position": map[string]any{"line": 99, "character": 0}},
	}
	for i, params := range badParams {
		_, err := callEnterRequest(t, s, params)
		if err == nil || rpcCode(err) != jsonrpc2.ErrInvalidParams.Code {
			t.Fatalf("bad params[%d] error = %v (code=%v)", i, err, rpcCode(err))
		}
	}
	_, err = callEnterRequest(t, s, enterParamsFor("file:///does/not/exist.lua", 1, 0, 0, 2, true))
	if err == nil {
		t.Fatal("unopened document request succeeded")
	}
}

func TestEnterHelperCartRegionsAndOptions(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initializeBudget(root, protocol.LSPAny(editingV1Capability), false, nil)

	cart := "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\nif x then\n__gfx__\n00000000\n"
	cartPath := filepath.Join(root, "game.p8")
	cartURI := openEditingDoc(t, s, cartPath, "pico8", cart, 1)
	// Cart header line is pass.
	headerResp, err := callEnterRequest(t, s, enterParamsFor(cartURI, 1, 0, len("pico-8 cartridge // http://www.pico-8.com"), 2, true))
	if err != nil || headerResp.Status != enterStatusPass {
		t.Fatalf("header response = %+v, %v", headerResp, err)
	}
	// __lua__ opener line is apply.
	openerResp, err := callEnterRequest(t, s, enterParamsFor(cartURI, 1, 3, 9, 2, true))
	if err != nil || openerResp.Status != enterStatusApply || len(openerResp.Edits) != 1 || openerResp.Edits[0].NewText != "\n  \nend" {
		t.Fatalf("cart opener response = %+v, %v", openerResp, err)
	}
	// Non-code section line is pass.
	sectionResp, err := callEnterRequest(t, s, enterParamsFor(cartURI, 1, 5, 8, 2, true))
	if err != nil || sectionResp.Status != enterStatusPass {
		t.Fatalf("section response = %+v, %v", sectionResp, err)
	}

	// CRLF and tab indentation are preserved/honored.
	crlfPath := filepath.Join(root, "crlf.lua")
	crlfURI := openEditingDoc(t, s, crlfPath, "pico8-lua", "if x then\r\n", 1)
	crlfResp, err := callEnterRequest(t, s, enterParamsFor(crlfURI, 1, 0, 9, 2, true))
	if err != nil || len(crlfResp.Edits) != 1 || crlfResp.Edits[0].NewText != "\r\n  \r\nend" {
		t.Fatalf("crlf response = %+v, %v", crlfResp, err)
	}
	tabPath := filepath.Join(root, "tabs.lua")
	tabURI := openEditingDoc(t, s, tabPath, "pico8-lua", "if x then\n", 1)
	tabResp, err := callEnterRequest(t, s, enterParamsFor(tabURI, 1, 0, 9, 4, false))
	if err != nil || len(tabResp.Edits) != 1 || tabResp.Edits[0].NewText != "\n\t\nend" {
		t.Fatalf("tabs response = %+v, %v", tabResp, err)
	}

	// Unsupported binary cart documents pass instead of being edited.
	binPath := filepath.Join(root, "game.p8.png")
	binURI := openEditingDoc(t, s, binPath, "pico8", "\x89PNG\r\n", 1)
	binResp, err := callEnterRequest(t, s, enterParamsFor(binURI, 1, 0, 4, 2, true))
	if err != nil || binResp.Status != enterStatusPass {
		t.Fatalf("binary cart response = %+v, %v", binResp, err)
	}
}

func TestEnterHelperBudgetNotRefused(t *testing.T) {
	root := t.TempDir()
	s := startSession(t)
	defer s.close()
	s.initializeBudget(root, protocol.LSPAny(editingV1Capability), false, nil)
	prefix := "--" + strings.Repeat("x", 65520) + "\nif x then\n"
	path := filepath.Join(root, "huge.lua")
	docURI := openEditingDoc(t, s, path, "pico8-lua", prefix, 1)
	line := 1
	char := len("if x then")
	resp, err := callEnterRequest(t, s, enterParamsFor(docURI, 1, line, char, 2, true))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != enterStatusApply || len(resp.Edits) != 1 {
		t.Fatalf("over-budget response = %+v", resp)
	}
}
