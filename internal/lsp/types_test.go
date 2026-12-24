package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func lspPositionAt(text string, index int) protocol.Position {
	if index < 0 {
		index = 0
	}
	if index > len(text) {
		index = len(text)
	}
	line := uint32(0)
	lineStart := 0
	for i := 0; i < index; i++ {
		if text[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	return protocol.Position{Line: line, Character: uint32(index - lineStart)}
}

func TestLSPTypeDiagnosticsMetaToolingAndConfig(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"],"lint":{"preset":"off"}}`)
	metaPath := filepath.Join(root, "game.meta.lua")
	writeTestFile(t, metaPath, `---@meta
---@class Player
---@field hp number
---@field name? string

---@param p Player
---@return string
function describe(p) end

---@type number
MAX_HP = 100
`)
	badMetaPath := filepath.Join(root, "bad.meta.lua")
	writeTestFile(t, badMetaPath, "---@meta\n---@param x\nfunction bad(x) end\n")
	mainPath := filepath.Join(root, "main.p8")
	mainText := testCart(`---@type Player
local p = { hp = 10 }
local text = describe(p)
local bad = text + 1
local hp = p.hp
local maxed = MAX_HP + 1
`)
	writeTestFile(t, mainPath, mainText)
	metaURI := source.FileURI(metaPath)
	badMetaURI := source.FileURI(badMetaPath)
	mainURI := source.FileURI(mainPath)

	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	// Unopened meta files with diagnostics are published (bad.meta.lua sorts
	// before main.p8).
	badDiag := s.waitDiag(badMetaURI)
	foundMalformed := false
	for _, d := range badDiag.Diagnostics {
		if d.Code == protocol.String("malformed-annotation") && d.Severity == protocol.DiagnosticSeverityWarning {
			foundMalformed = true
		}
	}
	if !foundMalformed {
		t.Fatalf("meta file diagnostics = %+v", badDiag.Diagnostics)
	}
	mainDiag := s.waitDiag(mainURI)
	foundOp := false
	for _, d := range mainDiag.Diagnostics {
		if d.Code == protocol.String("operator-type-mismatch") && d.Severity == protocol.DiagnosticSeverityError {
			foundOp = true
		}
	}
	if !foundOp {
		t.Fatalf("cart diagnostics = %+v", mainDiag.Diagnostics)
	}
	// Open the cart and verify type-aware hover, definition, completion, and
	// signature help over LSP.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(mainURI), LanguageID: "pico8", Version: 1, Text: mainText,
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(mainURI, 1)
	descIdx := strings.Index(mainText, "describe(p)") + 1
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     lspPositionAt(mainText, descIdx),
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("describe hover = %+v, %v", hover, err)
	}
	mc, _ := hover.Contents.(*protocol.MarkupContent)
	if mc == nil || !strings.Contains(mc.Value, "p: Player") || !strings.Contains(mc.Value, "→ string") {
		t.Fatalf("describe hover = %#v", hover.Contents)
	}
	// Definition on describe and on p.hp points into the meta file.
	def, err := s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     lspPositionAt(mainText, descIdx),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("describe definition = %+v, %v", def, err)
	}
	locs, _ := def.(protocol.LocationSlice)
	if len(locs) != 1 || string(locs[0].URI) != metaURI {
		t.Fatalf("describe definition = %#v", def)
	}
	hpIdx := strings.Index(mainText, "p.hp") + len("p.") + 1
	def, err = s.srv.Definition(s.ctx, &protocol.DefinitionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     lspPositionAt(mainText, hpIdx),
		},
	})
	if err != nil || def == nil {
		t.Fatalf("hp definition = %+v, %v", def, err)
	}
	locs, _ = def.(protocol.LocationSlice)
	if len(locs) != 1 || string(locs[0].URI) != metaURI {
		t.Fatalf("hp definition = %#v", def)
	}
	// Completion after an annotated receiver member and meta global prefix.
	completeText := testCart(`---@type Player
local p = { hp = 10 }
p.
`)
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)}, Version: 2,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: completeText},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(mainURI, 2)
	comp, err := s.srv.Completion(s.ctx, &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     lspPositionAt(completeText, strings.LastIndex(completeText, "p.")+2),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := comp.(*protocol.CompletionList)
	if !ok {
		t.Fatalf("completion result = %#v", comp)
	}
	var hpItem *protocol.CompletionItem
	for i := range list.Items {
		if list.Items[i].Label == "hp" {
			hpItem = &list.Items[i]
		}
	}
	if hpItem == nil || !func() bool { d, ok := hpItem.Detail.Get(); return ok && strings.Contains(d, "number") }() {
		t.Fatalf("typed completion hp = %+v (all=%+v)", hpItem, list.Items)
	}
	// Signature help on meta function.
	sigText := testCart("---@type Player\nlocal p = { hp = 10 }\ndescribe(")
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument: protocol.VersionedTextDocumentIdentifier{
			TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)}, Version: 3,
		},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{
			&protocol.TextDocumentContentChangeWholeDocument{Text: sigText},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(mainURI, 3)
	sh, err := s.srv.SignatureHelp(s.ctx, &protocol.SignatureHelpParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(mainURI)},
			Position:     lspPositionAt(sigText, len(sigText)),
		},
	})
	if err != nil || sh == nil || len(sh.Signatures) == 0 {
		t.Fatalf("signature help = %+v, %v", sh, err)
	}
	if !strings.Contains(sh.Signatures[0].Label, "p: Player") {
		t.Fatalf("signature label = %q", sh.Signatures[0].Label)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestLSPTypeSeverityOverridesDeprecatedAndDirectiveSuppression(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"),
		`{"diagnostics":{"severities":{"assign-type-mismatch":"information","deprecated":"warning"}}}`)
	mainPath := filepath.Join(root, "game.p8")
	mainURI := source.FileURI(mainPath)
	text := testCart("---@deprecated use new_fn\nlocal function old_fn() end\nlocal x = 1\nold_fn()\nx = \"bad\"\n")
	writeTestFile(t, mainPath, text)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	diag := s.waitDiag(mainURI)
	var sawInfo, sawDep bool
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("assign-type-mismatch") && d.Severity == protocol.DiagnosticSeverityInformation {
			sawInfo = true
		}
		if d.Code == protocol.String("deprecated") && d.Severity == protocol.DiagnosticSeverityWarning {
			sawDep = true
		}
	}
	if !sawInfo || !sawDep {
		t.Fatalf("configured diagnostics = %+v", diag.Diagnostics)
	}
	// Suppress assign mismatch via ---@diagnostic region in an edited overlay;
	// deprecated remains enabled.
	suppressed := testCart("---@deprecated use new_fn\nlocal function old_fn() end\nlocal x = 1\nold_fn()\n---@diagnostic disable-next-line: assign-type-mismatch\nx = \"bad\"\n")
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(mainURI), LanguageID: "pico8", Version: 1, Text: suppressed,
	}}); err != nil {
		t.Fatal(err)
	}
	diag = s.waitDiagVersion(mainURI, 1)
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("assign-type-mismatch") {
			t.Errorf("assignment mismatch was not suppressed: %+v", d)
		}
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestRound2LSPMetaDiskEventRefreshAndDiagnosticClearing(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"metaFiles":["*.meta.lua"],"lint":{"preset":"off"}}`)
	metaPath := filepath.Join(root, "game.meta.lua")
	metaURI := source.FileURI(metaPath)
	writeTestFile(t, metaPath, "---@meta\n---@class Player\n---@field hp number\n")
	cartPath := filepath.Join(root, "main.p8")
	cartURI := source.FileURI(cartPath)
	writeTestFile(t, cartPath, testCart("---@type Player\nlocal p = {hp = 1}\nlocal bad = p.nope\n"))
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, false)
	initial := s.waitDiagWhere(cartURI, "initial", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if d.Code == protocol.String("unknown-field") {
				return true
			}
		}
		return false
	})
	if len(initial.Diagnostics) == 0 {
		t.Fatal("initial unknown-field missing")
	}
	// Modify the meta file on disk and notify watched files.
	writeTestFile(t, metaPath, "---@meta\n---@class Player\n---@field hp number\n---@field nope? string\n")
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(metaPath), Type: protocol.FileChangeTypeChanged}},
	}); err != nil {
		t.Fatal(err)
	}
	refreshed := s.waitDiagWhere(cartURI, "refreshed without unknown-field", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if d.Code == protocol.String("unknown-field") {
				return false
			}
		}
		return true
	})
	if len(refreshed.Diagnostics) != 0 {
		t.Fatalf("refreshed cart diagnostics = %+v", refreshed.Diagnostics)
	}
	// Introduce malformed meta annotation and verify publication, then clear it.
	writeTestFile(t, metaPath, "---@meta\n---@param x\nfunction f(x) end\n")
	_ = s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(metaPath), Type: protocol.FileChangeTypeChanged}},
	})
	bad := s.waitDiagWhere(metaURI, "malformed meta", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if d.Code == protocol.String("malformed-annotation") {
				return true
			}
		}
		return false
	})
	if len(bad.Diagnostics) != 1 {
		t.Fatalf("malformed meta diagnostics = %+v", bad.Diagnostics)
	}
	writeTestFile(t, metaPath, "---@meta\n---@class Player\n---@field hp number\n---@field nope? string\n")
	_ = s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(metaPath), Type: protocol.FileChangeTypeChanged}},
	})
	cleared := s.waitDiagWhere(metaURI, "cleared meta", func(p *protocol.PublishDiagnosticsParams) bool {
		return len(p.Diagnostics) == 0
	})
	if len(cleared.Diagnostics) != 0 {
		t.Fatalf("meta diagnostics not cleared: %+v", cleared.Diagnostics)
	}
}
