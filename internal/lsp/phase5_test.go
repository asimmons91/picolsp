package lsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
)

func initPhase5Session(t *testing.T, s *testSession, root string) *protocol.InitializeResult {
	t.Helper()
	params := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{
			Window: &protocol.WindowClientCapabilities{WorkDoneProgress: boolPtr(true)},
			Workspace: &protocol.WorkspaceClientCapabilities{
				DidChangeWatchedFiles: &protocol.DidChangeWatchedFilesClientCapabilities{DynamicRegistration: boolPtr(true)},
			},
		},
		WorkspaceFolders: protocol.NewNullable([]protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}}),
	}
	res, err := s.srv.Initialize(s.ctx, params)
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
		t.Fatalf("Initialized: %v", err)
	}
	return res
}

func waitIndexProgressEnd(t *testing.T, s *testSession) []string {
	t.Helper()
	var kinds []string
	deadline := time.After(5 * time.Second)
	for {
		select {
		case p := <-s.client.progressCh:
			if tok, ok := p.Token.(protocol.String); !ok || string(tok) != IndexProgressToken {
				t.Fatalf("unexpected progress token %#v", p.Token)
			}
			var head struct {
				Kind string `json:"kind"`
			}
			if err := protocol.Unmarshal(p.Value, &head); err != nil {
				t.Fatalf("decode progress %s: %v", string(p.Value), err)
			}
			kinds = append(kinds, head.Kind)
			if head.Kind == "end" {
				return kinds
			}
		case <-deadline:
			t.Fatalf("timed out waiting for progress end; kinds=%v", kinds)
		}
	}
}

func applyProtocolEdits(t *testing.T, text string, edits []protocol.TextEdit, encoding Encoding) string {
	t.Helper()
	codec := NewPositionCodec([]byte(text), encoding)
	type offEdit struct {
		start, end int
		text       string
	}
	converted := make([]offEdit, 0, len(edits))
	for _, e := range edits {
		start, ok1 := codec.PositionToOffset(e.Range.Start)
		end, ok2 := codec.PositionToOffset(e.Range.End)
		if !ok1 || !ok2 || start < 0 || end < start || end > len(text) {
			t.Fatalf("bad edit range %+v for text %q", e.Range, text)
		}
		converted = append(converted, offEdit{start, end, e.NewText})
	}
	// Apply descending by original offset so multiple edits remain valid.
	for i := 0; i < len(converted); i++ {
		for j := i + 1; j < len(converted); j++ {
			if converted[j].start > converted[i].start {
				converted[i], converted[j] = converted[j], converted[i]
			}
		}
	}
	for _, e := range converted {
		text = text[:e.start] + e.text + text[e.end:]
	}
	return text
}

func workspaceSymbolsFromResult(res protocol.WorkspaceSymbolResult) []protocol.WorkspaceSymbol {
	switch v := res.(type) {
	case protocol.WorkspaceSymbolSlice:
		out := make([]protocol.WorkspaceSymbol, 0, len(v))
		for i := range v {
			out = append(out, v[i])
		}
		return out
	case protocol.SymbolInformationSlice:
		out := make([]protocol.WorkspaceSymbol, 0, len(v))
		for i := range v {
			si := v[i]
			loc := si.Location
			out = append(out, protocol.WorkspaceSymbol{
				BaseSymbolInformation: si.BaseSymbolInformation,
				Location:              &loc,
			})
		}
		return out
	default:
		return nil
	}
}

func TestLSPPhase5ProgressReferencesRenameSymbolsAndFileRename(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.p8")
	bPath := filepath.Join(root, "b.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, aPath, testCart("#include lib.lua\nlocal v = shared\nprint(v)\n---@class Player\n---@field hp number\n"))
	writeTestFile(t, bPath, testCart("#include lib.lua\nprint(shared)\n"))
	writeTestFile(t, libPath, "shared = 1\n")
	aURI := source.FileURI(aPath)
	bURI := source.FileURI(bPath)
	libURI := source.FileURI(libPath)

	s := startSession(t)
	defer s.close()
	initPhase5Session(t, s, root)
	kinds := waitIndexProgressEnd(t, s)
	if len(kinds) < 3 || kinds[0] != "begin" || kinds[len(kinds)-1] != "end" {
		t.Fatalf("progress kinds = %v", kinds)
	}
	select {
	case p := <-s.client.createdCh:
		if tok, ok := p.Token.(protocol.String); !ok || string(tok) != IndexProgressToken {
			t.Fatalf("progress create token = %#v", p.Token)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no workDoneProgress/create")
	}
	_ = s.waitDiag(aURI)

	// References across shared include from lib.lua.
	refs, err := s.srv.References(s.ctx, &protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
		Context: protocol.ReferenceContext{IncludeDeclaration: true},
	})
	if err != nil {
		t.Fatalf("References: %v", err)
	}
	if len(refs) != 3 {
		t.Fatalf("references = %+v, want 3", refs)
	}
	refsNoDecl, err := s.srv.References(s.ctx, &protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
		Context: protocol.ReferenceContext{IncludeDeclaration: false},
	})
	if err != nil {
		t.Fatalf("References no decl: %v", err)
	}
	if len(refsNoDecl) != 2 {
		t.Fatalf("references without declaration = %+v, want 2", refsNoDecl)
	}

	// PrepareRename + Rename across included carts.
	prep, err := s.srv.PrepareRename(s.ctx, &protocol.PrepareRenameParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
	})
	if err != nil {
		t.Fatalf("PrepareRename: %v", err)
	}
	ph, ok := prep.(*protocol.PrepareRenamePlaceholder)
	if !ok || ph.Placeholder != "shared" {
		t.Fatalf("prepare result = %#v", prep)
	}
	we, err := s.srv.Rename(s.ctx, &protocol.RenameParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
		NewName: "renamed",
	})
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if we == nil || len(we.Changes) != 3 {
		t.Fatalf("rename WorkspaceEdit = %+v", we)
	}
	for _, u := range []string{libURI, aURI, bURI} {
		edits := we.Changes[uri.URI(u)]
		if len(edits) != 1 || edits[0].NewText != "renamed" {
			t.Fatalf("rename edits for %s = %+v", u, edits)
		}
	}
	aText, _ := os.ReadFile(aPath)
	aTextStr := string(aText)
	if renamed := applyProtocolEdits(t, aTextStr, we.Changes[uri.URI(aURI)], EncodingUTF16); !strings.Contains(renamed, "local v = renamed") {
		t.Fatalf("renamed a.p8 = %s", renamed)
	}

	// Builtin refusal uses RequestFailed (-32803), invalid name too.
	_, err = s.srv.PrepareRename(s.ctx, &protocol.PrepareRenameParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(aURI)},
			Position:     protocol.Position{Line: 3, Character: 1}, // print( at __lua__ offset line 3? calculate below
		},
	})
	// Locate "print" position properly from file content.
	aContent, _ := os.ReadFile(aPath)
	aStr := string(aContent)
	printOff := strings.Index(aStr, "print")
	if printOff < 0 {
		t.Fatal("print missing")
	}
	printPos := positionForOffset(aStr, printOff, EncodingUTF16)
	_, err = s.srv.PrepareRename(s.ctx, &protocol.PrepareRenameParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(aURI)},
			Position:     printPos,
		},
	})
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) ||
		!strings.Contains(rpcErr.Message, "cannot rename built-in PICO-8 API symbol 'print'") {
		t.Fatalf("builtin prepare error = %v", err)
	}
	_, err = s.srv.Rename(s.ctx, &protocol.RenameParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
		NewName: "if",
	})
	if !errors.As(err, &rpcErr) || int(rpcErr.Code) != int(protocol.LSPErrorCodesRequestFailed) ||
		!strings.Contains(rpcErr.Message, "keywords cannot be used") {
		t.Fatalf("invalid name error = %v", err)
	}

	// Workspace symbols: ranking/container/dedupe and excluded builtins.
	symRes, err := s.srv.Symbols(s.ctx, &protocol.WorkspaceSymbolParams{Query: "shared"})
	if err != nil {
		t.Fatalf("Symbols: %v", err)
	}
	syms := workspaceSymbolsFromResult(symRes)
	if len(syms) != 1 {
		t.Fatalf("workspace symbols = %#v", symRes)
	}
	if syms[0].Name != "shared" || syms[0].Kind != protocol.SymbolKindVariable ||
		syms[0].ContainerName == nil || *syms[0].ContainerName != "lib.lua" {
		t.Fatalf("shared workspace symbol = %+v", syms[0])
	}
	classRes, err := s.srv.Symbols(s.ctx, &protocol.WorkspaceSymbolParams{Query: "Player"})
	if err != nil {
		t.Fatal(err)
	}
	classSyms := workspaceSymbolsFromResult(classRes)
	if len(classSyms) != 1 || classSyms[0].Kind != protocol.SymbolKindClass {
		t.Fatalf("class symbols = %+v", classSyms)
	}

	// willRenameFiles rewrites #include filename only.
	oldLibURI := source.FileURI(libPath)
	newLibURI := source.FileURI(filepath.Join(root, "sub", "newlib.lua"))
	edit, err := s.srv.WillRenameFiles(s.ctx, &protocol.RenameFilesParams{Files: []protocol.FileRename{{
		OldURI: oldLibURI, NewURI: newLibURI,
	}}})
	if err != nil {
		t.Fatalf("WillRenameFiles: %v", err)
	}
	if edit == nil || len(edit.Changes) != 2 {
		t.Fatalf("willRenameFiles edit = %+v", edit)
	}
	aEdits := edit.Changes[uri.URI(aURI)]
	if len(aEdits) != 1 || aEdits[0].NewText != "sub/newlib.lua" {
		t.Fatalf("willRename edit for a.p8 = %+v", aEdits)
	}
	applied := applyProtocolEdits(t, aStr, aEdits, EncodingUTF16)
	if !strings.Contains(applied, "#include sub/newlib.lua\n") {
		t.Fatalf("include rewrite = %s", applied)
	}
}

func positionForOffset(text string, offset int, enc Encoding) protocol.Position {
	codec := NewPositionCodec([]byte(text), enc)
	return codec.OffsetToPosition(offset)
}

func TestLSPPhase5WatchersRegistrationAndDiskLifecycle(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"files":{"standaloneLuaGlobs":["*.lua"]}}`)
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)

	s := startSession(t)
	defer s.close()
	initPhase5Session(t, s, root)
	_ = waitIndexProgressEnd(t, s)
	_ = s.waitDiag(cartURI)

	// Registration includes per-folder relative patterns and config watcher.
	select {
	case reg := <-s.client.regCh:
		var opts protocol.DidChangeWatchedFilesRegistrationOptions
		if err := protocol.Unmarshal(reg.Registrations[0].RegisterOptions, &opts); err != nil {
			t.Fatal(err)
		}
		var sawP8, sawLua, sawConfig bool
		for _, w := range opts.Watchers {
			if rp, ok := w.GlobPattern.(*protocol.RelativePattern); ok && rp.BaseURI == protocol.URI(source.FileURI(root)) {
				switch string(rp.Pattern) {
				case "**/*.p8":
					sawP8 = true
				case "**/*.lua":
					sawLua = true
				case "**/.picolsp.json":
					sawConfig = true
				}
			}
		}
		if !sawP8 || !sawLua || !sawConfig {
			t.Fatalf("watcher patterns missing: %+v", opts.Watchers)
		}
		if opts.Watchers[0].Kind != protocol.WatchKind(7) {
			t.Fatalf("watcher kind = %d, want 7", opts.Watchers[0].Kind)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for watcher registration")
	}

	// Created .lua watcher event adds standalone context after debounce.
	soloPath := filepath.Join(root, "solo.lua")
	soloURI := source.FileURI(soloPath)
	writeTestFile(t, soloPath, "solo = 1\n")
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(soloPath), Type: protocol.FileChangeTypeCreated}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiag(soloURI)

	// Deleted watcher event removes the context and clears diagnostics.
	if err := os.Remove(soloPath); err != nil {
		t.Fatal(err)
	}
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(soloPath), Type: protocol.FileChangeTypeDeleted}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagWhere(soloURI, "deleted standalone clear", func(p *protocol.PublishDiagnosticsParams) bool {
		return len(p.Diagnostics) == 0
	})

	// Disk modification of included file refreshes parent diagnostics.
	// New cart created via watched event appears in workspace symbols.
	newPath := filepath.Join(root, "extra.p8")
	writeTestFile(t, newPath, testCart("extra_global = 1\n"))
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(newPath), Type: protocol.FileChangeTypeCreated}},
	}); err != nil {
		t.Fatal(err)
	}
	newURI := source.FileURI(newPath)
	_ = s.waitDiag(newURI)
	res, err := s.srv.Symbols(s.ctx, &protocol.WorkspaceSymbolParams{Query: "extra_global"})
	if err != nil {
		t.Fatal(err)
	}
	syms := workspaceSymbolsFromResult(res)
	if len(syms) != 1 || syms[0].Location == nil {
		t.Fatalf("extra cart not indexed after watcher event: %+v", syms)
	}
}

func TestLSPPhase5DidRenameAndDidDeleteFiles(t *testing.T) {
	root := t.TempDir()
	gamePath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, gamePath, testCart("#include lib.lua\nprint(shared)\n"))
	writeTestFile(t, libPath, "shared = 1\n")
	gameURI := source.FileURI(gamePath)
	oldLibURI := source.FileURI(libPath)

	s := startSession(t)
	defer s.close()
	initPhase5Session(t, s, root)
	waitIndexProgressEnd(t, s)
	_ = s.waitDiag(gameURI)

	// Simulate client applying willRenameFiles + filesystem rename.
	newDir := filepath.Join(root, "moved")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	newLibPath := filepath.Join(newDir, "newlib.lua")
	if err := os.Rename(libPath, newLibPath); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, gamePath, testCart("#include moved/newlib.lua\nprint(shared)\n"))
	newLibURI := source.FileURI(newLibPath)
	if err := s.srv.DidRenameFiles(s.ctx, &protocol.RenameFilesParams{Files: []protocol.FileRename{{
		OldURI: oldLibURI, NewURI: newLibURI,
	}}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagWhere(gameURI, "renamed include clean", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if strings.HasPrefix(fmt.Sprint(d.Code), "include-") {
				return false
			}
		}
		return true
	})
	// Index now resolves references at the new physical location.
	refs, err := s.srv.References(s.ctx, &protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(newLibURI)},
			Position:     protocol.Position{Line: 0, Character: 1},
		},
		Context: protocol.ReferenceContext{IncludeDeclaration: true},
	})
	if err != nil || len(refs) != 2 {
		t.Fatalf("references after didRenameFiles = %+v, err=%v", refs, err)
	}
	// Delete the cart and notify: diagnostics for it clear.
	if err := os.Remove(gamePath); err != nil {
		t.Fatal(err)
	}
	if err := s.srv.DidDeleteFiles(s.ctx, &protocol.DeleteFilesParams{Files: []protocol.FileDelete{{URI: gameURI}}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagWhere(gameURI, "deleted cart clear", func(p *protocol.PublishDiagnosticsParams) bool {
		return len(p.Diagnostics) == 0
	})
}
