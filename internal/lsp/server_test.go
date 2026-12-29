package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/source"
)

type testClient struct {
	protocol.UnimplementedClient
	mu         sync.Mutex
	diagCh     chan *protocol.PublishDiagnosticsParams
	msgCh      chan *protocol.ShowMessageParams
	refreshCh  chan struct{}
	regCh      chan *protocol.RegistrationParams
	unregCh    chan *protocol.UnregistrationParams
	settings   []protocol.LSPAny
	configReqs chan *protocol.ConfigurationParams
	progressCh chan *protocol.ProgressParams
	createdCh  chan *protocol.WorkDoneProgressCreateParams
	budgetCh   chan json.RawMessage
	seenURIs   map[string]bool
}

func newTestClient() *testClient {
	return &testClient{
		// Client handlers run inline in wire order, so keep enough buffer that
		// notification bursts cannot block the client read loop.
		diagCh:     make(chan *protocol.PublishDiagnosticsParams, 4096),
		msgCh:      make(chan *protocol.ShowMessageParams, 256),
		refreshCh:  make(chan struct{}, 256),
		regCh:      make(chan *protocol.RegistrationParams, 64),
		unregCh:    make(chan *protocol.UnregistrationParams, 64),
		configReqs: make(chan *protocol.ConfigurationParams, 256),
		progressCh: make(chan *protocol.ProgressParams, 4096),
		createdCh:  make(chan *protocol.WorkDoneProgressCreateParams, 256),
		budgetCh:   make(chan json.RawMessage, 256),
		seenURIs:   make(map[string]bool),
	}
}
func (c *testClient) PublishDiagnostics(_ context.Context, p *protocol.PublishDiagnosticsParams) error {
	c.mu.Lock()
	c.seenURIs[string(p.URI)] = true
	c.mu.Unlock()
	c.diagCh <- p
	return nil
}
func (c *testClient) sawURI(uriStr string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seenURIs[uriStr]
}
func (c *testClient) ShowMessage(_ context.Context, p *protocol.ShowMessageParams) error {
	c.msgCh <- p
	return nil
}
func (c *testClient) RegisterCapability(_ context.Context, p *protocol.RegistrationParams) error {
	c.regCh <- p
	return nil
}
func (c *testClient) UnregisterCapability(_ context.Context, p *protocol.UnregistrationParams) error {
	c.unregCh <- p
	return nil
}
func (c *testClient) CodeLensRefresh(context.Context) error {
	c.refreshCh <- struct{}{}
	return nil
}
func (c *testClient) Progress(_ context.Context, p *protocol.ProgressParams) error {
	c.progressCh <- p
	return nil
}
func (c *testClient) WorkDoneProgressCreate(_ context.Context, p *protocol.WorkDoneProgressCreateParams) error {
	c.createdCh <- p
	return nil
}
func (c *testClient) Configuration(_ context.Context, p *protocol.ConfigurationParams) ([]protocol.LSPAny, error) {
	c.configReqs <- p
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.settings != nil {
		return append([]protocol.LSPAny(nil), c.settings...), nil
	}
	out := make([]protocol.LSPAny, len(p.Items))
	return out, nil
}
func (c *testClient) setSettings(s []protocol.LSPAny) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settings = append([]protocol.LSPAny(nil), s...)
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

type testSession struct {
	t      *testing.T
	client *testClient
	srv    protocol.Server
	conn   jsonrpc2.Conn
	ctx    context.Context
	done   chan int
	logs   *lockedBuffer
	cancel context.CancelFunc
}

func startSession(t *testing.T) *testSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	serverConn, clientConn := net.Pipe()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, serverConn, log.New(logs, "", 0), NewServer(log.New(logs, "", 0)))
	}()
	client := newTestClient()
	rpcCtx := protocol.WithClient(ctx, client)
	conn := jsonrpc2.NewConn(jsonrpc2.NewStream(clientConn), jsonrpc2.WithCodec(lspCodec{}))
	fallback := func(_ context.Context, req *jsonrpc2.Request) (any, error) {
		if req.Method() == MethodPicolspBudget {
			raw := append(json.RawMessage(nil), req.Params()...)
			client.budgetCh <- raw
			return nil, nil
		}
		return jsonrpc2.MethodNotFoundHandler(context.Background(), req)
	}
	// Handle client notifications inline in wire order; the test client never
	// calls back into the server, and async dispatch can reorder notifications
	// (e.g. diagnostics for several URIs) relative to their send order.
	conn.Go(rpcCtx, protocol.ClientHandler(client, fallback))
	srv := protocol.ServerDispatcher(conn)
	s := &testSession{t: t, client: client, srv: srv, conn: conn, ctx: rpcCtx, done: done, logs: logs, cancel: cancel}
	t.Cleanup(func() {
		_ = conn.Close()
		_ = clientConn.Close()
		cancel()
	})
	return s
}

func boolPtr(b bool) *bool { return &b }

func (s *testSession) initialize(root string, encodings []protocol.PositionEncodingKind, config, refresh, watch bool) *protocol.InitializeResult {
	s.t.Helper()
	params := &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{
			General: &protocol.GeneralClientCapabilities{PositionEncodings: encodings},
			Workspace: &protocol.WorkspaceClientCapabilities{
				Configuration:         boolPtr(config),
				CodeLens:              &protocol.CodeLensWorkspaceClientCapabilities{RefreshSupport: boolPtr(refresh)},
				DidChangeWatchedFiles: &protocol.DidChangeWatchedFilesClientCapabilities{DynamicRegistration: boolPtr(watch)},
			},
		},
	}
	if root != "" {
		wf := []protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}}
		params.WorkspaceFolders = protocol.NewNullable(wf)
	}
	res, err := s.srv.Initialize(s.ctx, params)
	if err != nil {
		s.t.Fatalf("Initialize: %v", err)
	}
	if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
		s.t.Fatalf("Initialized: %v", err)
	}
	return res
}

func (s *testSession) waitDiagWhere(uriStr, what string, match func(*protocol.PublishDiagnosticsParams) bool) *protocol.PublishDiagnosticsParams {
	s.t.Helper()
	deadline := time.After(5 * time.Second)
	var last *protocol.PublishDiagnosticsParams
	for {
		select {
		case p := <-s.client.diagCh:
			if string(p.URI) == uriStr {
				last = p
				if match(p) {
					return p
				}
			}
		case <-deadline:
			s.t.Fatalf("timed out waiting for %s diagnostics for %s (last=%+v)", what, uriStr, last)
		}
	}
}

func (s *testSession) waitDiag(uriStr string) *protocol.PublishDiagnosticsParams {
	s.t.Helper()
	return s.waitDiagWhere(uriStr, "any", func(*protocol.PublishDiagnosticsParams) bool { return true })
}

func (s *testSession) waitDiagVersion(uriStr string, version int32) *protocol.PublishDiagnosticsParams {
	s.t.Helper()
	return s.waitDiagWhere(uriStr, "versioned", func(p *protocol.PublishDiagnosticsParams) bool {
		v, ok := p.Version.Get()
		return ok && v == version
	})
}

func (s *testSession) close() int {
	s.t.Helper()
	if err := s.srv.Shutdown(s.ctx); err != nil {
		s.t.Fatal(err)
	}
	_ = s.srv.Exit(s.ctx)
	select {
	case code := <-s.done:
		return code
	case <-time.After(5 * time.Second):
		s.t.Fatal("timeout waiting for server exit")
		return -1
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testCart(code string) string {
	return "pico-8 cartridge // http://www.pico-8.com\nversion 43\n__lua__\n" + code
}

func TestInitializeCapabilitiesAndConfigPull(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "game.p8"), testCart("a=1"))
	s := startSession(t)
	res := s.initialize(root, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16, protocol.PositionEncodingKindUTF8}, true, true, true)
	if res.Capabilities.PositionEncoding != protocol.PositionEncodingKindUTF8 {
		t.Errorf("positionEncoding = %q, want utf-8", res.Capabilities.PositionEncoding)
	}
	opts, ok := res.Capabilities.TextDocumentSync.(*protocol.TextDocumentSyncOptions)
	if !ok || opts.OpenClose == nil || !*opts.OpenClose || opts.Change == nil || *opts.Change != protocol.TextDocumentSyncKindFull {
		t.Errorf("textDocumentSync = %#v", res.Capabilities.TextDocumentSync)
	}
	if res.Capabilities.CodeLensProvider == nil || res.Capabilities.CodeLensProvider.ResolveProvider == nil || *res.Capabilities.CodeLensProvider.ResolveProvider {
		t.Errorf("codeLensProvider = %+v", res.Capabilities.CodeLensProvider)
	}
	if res.Capabilities.HoverProvider != protocol.Boolean(true) {
		t.Errorf("hoverProvider = %#v", res.Capabilities.HoverProvider)
	}
	if res.ServerInfo.Name != "picolsp" {
		t.Errorf("serverInfo = %+v", res.ServerInfo)
	}
	if v, ok := res.ServerInfo.Version.Get(); !ok || v == "" {
		t.Errorf("serverInfo.Version = %v,%v, want non-empty", v, ok)
	}
	ws := res.Capabilities.Workspace
	if ws == nil || ws.WorkspaceFolders == nil || ws.WorkspaceFolders.Supported == nil || !*ws.WorkspaceFolders.Supported ||
		ws.WorkspaceFolders.ChangeNotifications != protocol.Boolean(true) {
		t.Errorf("workspace capabilities = %+v", ws)
	}
	if res.Capabilities.CompletionProvider == nil ||
		len(res.Capabilities.CompletionProvider.TriggerCharacters) != 3 ||
		res.Capabilities.CompletionProvider.TriggerCharacters[0] != "." ||
		res.Capabilities.CompletionProvider.TriggerCharacters[1] != ":" ||
		res.Capabilities.CompletionProvider.TriggerCharacters[2] != "@" ||
		res.Capabilities.CompletionProvider.ResolveProvider == nil ||
		*res.Capabilities.CompletionProvider.ResolveProvider {
		t.Errorf("completionProvider = %+v", res.Capabilities.CompletionProvider)
	}
	if res.Capabilities.SignatureHelpProvider == nil ||
		strings.Join(res.Capabilities.SignatureHelpProvider.TriggerCharacters, "") != "(," ||
		strings.Join(res.Capabilities.SignatureHelpProvider.RetriggerCharacters, "") != "," ||
		len(res.Capabilities.SignatureHelpProvider.TriggerCharacters) != 2 ||
		len(res.Capabilities.SignatureHelpProvider.RetriggerCharacters) != 1 {
		t.Errorf("signatureHelpProvider = %+v", res.Capabilities.SignatureHelpProvider)
	}
	if res.Capabilities.DefinitionProvider != protocol.Boolean(true) ||
		res.Capabilities.DocumentSymbolProvider != protocol.Boolean(true) {
		t.Errorf("definition/documentSymbol capabilities = %v/%v", res.Capabilities.DefinitionProvider, res.Capabilities.DocumentSymbolProvider)
	}
	if res.Capabilities.ReferencesProvider != protocol.Boolean(true) ||
		res.Capabilities.WorkspaceSymbolProvider != protocol.Boolean(true) {
		t.Errorf("references/workspaceSymbol capabilities = %v/%v", res.Capabilities.ReferencesProvider, res.Capabilities.WorkspaceSymbolProvider)
	}
	if opts, ok := res.Capabilities.RenameProvider.(*protocol.RenameOptions); !ok || opts.PrepareProvider == nil || !*opts.PrepareProvider {
		t.Errorf("renameProvider = %#v", res.Capabilities.RenameProvider)
	}
	if ws.FileOperations == nil || len(ws.FileOperations.WillRename.Filters) == 0 ||
		len(ws.FileOperations.DidRename.Filters) == 0 || len(ws.FileOperations.DidDelete.Filters) == 0 {
		t.Errorf("workspace fileOperations = %+v", ws.FileOperations)
	}
	if res.Capabilities.DocumentFormattingProvider != protocol.Boolean(true) ||
		res.Capabilities.DocumentRangeFormattingProvider != protocol.Boolean(true) ||
		res.Capabilities.InlayHintProvider != protocol.Boolean(true) ||
		res.Capabilities.FoldingRangeProvider != protocol.Boolean(true) {
		t.Errorf("formatting/inlay/folding capabilities = %+v", res.Capabilities)
	}
	if ca, ok := res.Capabilities.CodeActionProvider.(*protocol.CodeActionOptions); !ok || len(ca.CodeActionKinds) != 2 ||
		ca.CodeActionKinds[0] != protocol.CodeActionKindQuickFix ||
		ca.CodeActionKinds[1] != protocol.CodeActionKind("source.fixAll.picolsp") {
		t.Errorf("codeActionProvider = %#v", res.Capabilities.CodeActionProvider)
	}
	if st, ok := res.Capabilities.SemanticTokensProvider.(*protocol.SemanticTokensOptions); !ok ||
		len(st.Legend.TokenTypes) != len(analysis.SemanticTokenTypes) ||
		len(st.Legend.TokenModifiers) != len(analysis.SemanticTokenModifiers) ||
		st.Full != protocol.Boolean(true) || st.Range != protocol.Boolean(true) {
		t.Errorf("semanticTokensProvider = %#v", res.Capabilities.SemanticTokensProvider)
	}
	// Configuration request was issued with folder scope + section.
	select {
	case req := <-s.client.configReqs:
		if len(req.Items) != 2 || req.Items[0].Section == nil || *req.Items[0].Section != "picolsp" || req.Items[0].ScopeURI == nil {
			t.Errorf("configuration request = %+v", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no workspace/configuration request")
	}
	select {
	case reg := <-s.client.regCh:
		if len(reg.Registrations) != 1 || reg.Registrations[0].Method != "workspace/didChangeWatchedFiles" {
			t.Errorf("registrations = %+v", reg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no dynamic watcher registration")
	}
	// Discovered cart diagnostics published + initial refresh.
	_ = s.waitDiag(source.FileURI(filepath.Join(root, "game.p8")))
	select {
	case <-s.client.refreshCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no codeLens refresh")
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
}

func TestCartOpenEditDiagnosticsCodeLensHover(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	s.initialize(root, nil, false, true, false)
	// Default encoding utf-16 when client offers none.
	// Open cart with overlay text.
	text := testCart("a=1")
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: text,
	}}); err != nil {
		t.Fatal(err)
	}
	diags := s.waitDiagVersion(cartURI, 1)
	if len(diags.Diagnostics) != 0 {
		t.Fatalf("initial diagnostics = %+v", diags.Diagnostics)
	}
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if err != nil || len(lenses) != 1 {
		t.Fatalf("codeLens = %+v, %v", lenses, err)
	}
	if got := lenses[0].Command.Title; got != "Tokens: 3 / 8192 (8189 left)   Characters: 3 / 65535 (65532 left)" {
		t.Fatalf("lens title = %q", got)
	}
	// didSave is a content no-op and keeps the overlay/diagnostics intact.
	if err := s.srv.DidSave(s.ctx, &protocol.DidSaveTextDocumentParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
	}); err != nil {
		t.Fatalf("didSave: %v", err)
	}
	// Anchor line is __lua__ (line 2). Hover anywhere on line 2 returns markdown.
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)},
			Position:     protocol.Position{Line: 2, Character: 0},
		},
	})
	if err != nil || hover == nil {
		t.Fatalf("hover = %+v, %v", hover, err)
	}
	mc, ok := hover.Contents.(*protocol.MarkupContent)
	if !ok || mc.Kind != protocol.MarkupKindMarkdown || !strings.Contains(mc.Value, "PICO-8 cart budget — game.p8") || !strings.Contains(mc.Value, "| Tab 1 | cart-tab | 3 | 3 |") {
		t.Fatalf("hover contents = %#v", hover.Contents)
	}
	if h, _ := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Position: protocol.Position{Line: 1, Character: 0},
	}}); h != nil {
		t.Fatalf("hover off anchor line = %+v, want nil", h)
	}
	// Edit to introduce a syntax error with version bump.
	badText := testCart("if")
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: badText}},
	}); err != nil {
		t.Fatal(err)
	}
	diags = s.waitDiagVersion(cartURI, 2)
	if len(diags.Diagnostics) == 0 || diags.Diagnostics[0].Code != protocol.String("syntax-error") {
		t.Fatalf("edited diagnostics = %+v", diags.Diagnostics)
	}
	if v, ok := diags.Version.Get(); !ok || v != 2 {
		t.Fatalf("diag version = %v,%v want 2", v, ok)
	}
	// Close clears diagnostics for non-workspace? Cart is discovered so remains
	// published as workspace cart; clear by removing? Here discovered cart remains,
	// so diagnostics remain after close (disk text has no error).
	_ = s.srv.DidClose(s.ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	diags = s.waitDiagWhere(cartURI, "closed-clean", func(p *protocol.PublishDiagnosticsParams) bool {
		_, versioned := p.Version.Get()
		return !versioned && len(p.Diagnostics) == 0
	})
	if len(diags.Diagnostics) != 0 {
		t.Fatalf("closed discovered cart diagnostics = %+v", diags.Diagnostics)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestIncludedLuaOverlayDiagnosticsLensAndEdit(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include lib.lua\nmain=1"))
	writeTestFile(t, libPath, "a=1\n")
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	// Open included lua with an error in overlay.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(libURI), LanguageID: "lua", Version: 1, Text: "a = )\n",
	}}); err != nil {
		t.Fatal(err)
	}
	libDiags := s.waitDiagVersion(libURI, 1)
	foundSyntax := false
	for _, d := range libDiags.Diagnostics {
		if d.Code == protocol.String("syntax-error") {
			foundSyntax = true
		}
		if d.Code == protocol.String("token-threshold") || d.Code == protocol.String("char-threshold") {
			t.Errorf("included lua received budget diagnostic: %+v", d)
		}
	}
	if !foundSyntax {
		t.Fatalf("included lua syntax diagnostics missing: %+v", libDiags.Diagnostics)
	}
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}})
	if err != nil || len(lenses) != 1 {
		t.Fatalf("included lens = %+v, %v", lenses, err)
	}
	if !strings.Contains(lenses[0].Command.Title, "game.p8:") || !strings.Contains(lenses[0].Command.Title, "this file:") || lenses[0].Range.Start.Line != 0 {
		t.Fatalf("included lens = %+v", lenses[0])
	}
	// Hover on a code token resolves the user symbol; whitespace on the first
	// line gives the parent budget breakdown.
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Position: protocol.Position{Line: 0, Character: 0},
	}})
	if err != nil || hover == nil {
		t.Fatalf("included symbol hover = %+v %v", hover, err)
	}
	if hm, _ := hover.Contents.(*protocol.MarkupContent); hm == nil || !strings.Contains(hm.Value, "Global variable") {
		t.Fatalf("included symbol hover = %#v", hover.Contents)
	}
	hover, err = s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Position: protocol.Position{Line: 0, Character: 1},
	}})
	if err != nil || hover == nil {
		t.Fatalf("included budget hover = %+v %v", hover, err)
	}
	if hm, _ := hover.Contents.(*protocol.MarkupContent); hm == nil || !strings.Contains(hm.Value, "PICO-8 cart budget") {
		t.Fatalf("included budget hover = %#v", hover.Contents)
	}
	if h, err := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Position: protocol.Position{Line: 1, Character: 0},
	}}); err != nil || h != nil {
		t.Fatalf("included non-anchor hover = %+v, %v; want nil", h, err)
	}
	// Fix overlay -> diagnostics clear, parent cart totals updated.
	_ = s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: "a=1\nb=2\n"}},
	})
	libDiags = s.waitDiagVersion(libURI, 2)
	if len(libDiags.Diagnostics) != 0 {
		t.Fatalf("fixed included diagnostics = %+v", libDiags.Diagnostics)
	}
	cartLenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(cartLenses) != 1 || !strings.Contains(cartLenses[0].Command.Title, "Tokens: 9 / 8192") {
		t.Fatalf("parent lens after edit = %+v", cartLenses)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestStandaloneOptInInertAndUnsupportedBinary(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"budget":{"codeLens":false}}`)
	globsPath := filepath.Join(root, "solo.lua")
	picoPath := filepath.Join(root, "pico.lua")
	inertPath := filepath.Join(root, "inert.lua")
	writeTestFile(t, globsPath, "a=1\n")
	writeTestFile(t, picoPath, "a=1\n")
	writeTestFile(t, inertPath, "a=1\n")
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	// Config file codeLens=false hides all budget lenses.
	soloURI := source.FileURI(globsPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(soloURI), LanguageID: "lua", Version: 1, Text: "a=1\n"}})
	_ = s.waitDiagVersion(soloURI, 1)
	// solo not matching glob (empty defaults) and plain lua -> inert; pico8-lua opts in but lens hidden.
	picoURI := source.FileURI(picoPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(picoURI), LanguageID: "pico8-lua", Version: 1, Text: "a=1\n"}})
	_ = s.waitDiagVersion(picoURI, 1)
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(picoURI)}})
	if len(lenses) != 0 {
		t.Fatalf("codeLens=false lenses = %+v", lenses)
	}
	inertURI := source.FileURI(inertPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(inertURI), LanguageID: "lua", Version: 1, Text: "if\n"}})
	diag := s.waitDiagVersion(inertURI, 1)
	if len(diag.Diagnostics) != 0 {
		t.Fatalf("inert lua diagnostics = %+v", diag.Diagnostics)
	}
	// Unsupported binary open -> warning; close clears.
	binPath := filepath.Join(root, "game.p8.png")
	binURI := source.FileURI(binPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(binURI), LanguageID: "pico8", Version: 1, Text: "\x89PNG"}})
	binDiag := s.waitDiagVersion(binURI, 1)
	if len(binDiag.Diagnostics) != 1 || binDiag.Diagnostics[0].Code != protocol.String("unsupported-cart-format") {
		t.Fatalf("binary diagnostics = %+v", binDiag.Diagnostics)
	}
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(binURI)}})
	if len(lenses) != 0 {
		t.Fatalf("binary lenses = %+v", lenses)
	}
	_ = s.srv.DidClose(s.ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(binURI)}})
	binDiag = s.waitDiagWhere(binURI, "closed-clean", func(p *protocol.PublishDiagnosticsParams) bool {
		_, versioned := p.Version.Get()
		return !versioned && len(p.Diagnostics) == 0
	})
	if len(binDiag.Diagnostics) != 0 {
		t.Fatalf("closed binary diagnostics not cleared: %+v", binDiag.Diagnostics)
	}
	_ = s.close()
}

func TestConfigPrecedenceReloadWarningsAndExcludedDiscovers(t *testing.T) {
	root := t.TempDir()
	// Parent config disables code lens and excludes vendor block; LSP settings
	// re-enable codeLens and use a lower warning threshold.
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"budget":{"codeLens":false},"workspace":{"exclude":["vendor/**"]}}`)
	writeTestFile(t, filepath.Join(root, "vendor", "bad.p8"), testCart("if"))
	gamePath := filepath.Join(root, "game.p8")
	writeTestFile(t, gamePath, testCart("a=1"))
	gameURI := source.FileURI(gamePath)
	s := startSession(t)
	// Provide LSP settings for folder scope and global.
	settingsLayer := `{"budget":{"codeLens":true,"warningThreshold":100}}`
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(settingsLayer), protocol.LSPAny([]byte("null"))})
	s.initialize(root, nil, true, false, false)
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("no initial configuration request")
	}
	_ = s.waitDiag(gameURI)
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(gameURI)}})
	if len(lenses) != 1 {
		t.Fatalf("LSP settings did not override file codeLens=false: %+v", lenses)
	}
	// Excluded discovered cart must not be published. CodeLens above was
	// processed after Initialized's refresh (ordered dispatch), so all initial
	// publish targets have been observed by now.
	vendorURI := source.FileURI(filepath.Join(root, "vendor", "bad.p8"))
	if s.client.sawURI(vendorURI) {
		t.Fatalf("excluded cart published diagnostics")
	}
	// Rewrite config invalid JSON and notify watched file; expect showMessage warning once.
	cfgPath := filepath.Join(root, ".picolsp.json")
	if err := os.WriteFile(cfgPath, []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: uri.File(cfgPath), Type: protocol.FileChangeTypeChanged}}})
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("watched config change did not re-pull settings")
	}
	select {
	case msg := <-s.client.msgCh:
		if msg.Type != protocol.MessageTypeWarning || !strings.Contains(msg.Message, ".picolsp.json") {
			t.Fatalf("config warning message = %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no config warning showMessage")
	}
	// Reload with error-free config toggling standalone glob; file warnings clear.
	if err := os.WriteFile(cfgPath, []byte(`{"files":{"standaloneLuaGlobs":["*.lua"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: uri.File(cfgPath), Type: protocol.FileChangeTypeChanged}}})
	luaPath := filepath.Join(root, "solo.lua")
	luaURI := source.FileURI(luaPath)
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: uri.URI(luaURI), LanguageID: "lua", Version: 1, Text: "a=1\n"}})
	_ = s.waitDiagVersion(luaURI, 1)
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(luaURI)}})
	if len(lenses) != 1 {
		t.Fatalf("standalone glob after config reload lenses = %+v", lenses)
	}
	_ = s.close()
}

func TestShutdownExitAndUnknownMethods(t *testing.T) {
	s := startSession(t)
	s.initialize("", nil, false, false, false)
	// Unknown request returns method-not-found; unknown notification ignored.
	var out any
	err := protocol.Call(s.ctx, s.conn, "picolsp/unknown", map[string]any{}, &out)
	if err == nil {
		t.Fatal("unknown request succeeded")
	}
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.ErrMethodNotFound.Code {
		t.Fatalf("unknown request err = %v", err)
	}
	_ = s.conn.Notify(s.ctx, "picolsp/unknownNotification", map[string]any{})
	if code := s.close(); code != 0 {
		t.Fatalf("shutdown/exit code = %d, want 0", code)
	}
	// Exit without shutdown yields 1.
	s2 := startSession(t)
	s2.initialize("", nil, false, false, false)
	_ = s2.srv.Exit(s2.ctx)
	select {
	case code := <-s2.done:
		if code != 1 {
			t.Fatalf("exit without shutdown = %d, want 1", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not exit")
	}
}

func TestMissingAndNestedIncludeDiagnosticsPublish(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "main.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include missing.lua\n#include lib.lua\na=1"))
	writeTestFile(t, libPath, "#include other.lua\nb=2\n")
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	diag := s.waitDiag(cartURI)
	foundMissing := false
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("include-not-found") && d.Severity == protocol.DiagnosticSeverityError {
			foundMissing = true
			if d.Range.Start.Line != 3 || d.Range.Start.Character != 0 {
				t.Errorf("missing include range = %+v", d.Range)
			}
		}
	}
	if !foundMissing {
		t.Fatalf("missing include diagnostic not published: %+v", diag.Diagnostics)
	}
	// Open included lua overlay; nested diagnostic publishes on it while the
	// malformed nested line's syntax cascade is suppressed.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(libURI), LanguageID: "lua", Version: 1, Text: "#include other.lua\nb=2\n",
	}}); err != nil {
		t.Fatal(err)
	}
	libDiag := s.waitDiagVersion(libURI, 1)
	if len(libDiag.Diagnostics) != 1 || libDiag.Diagnostics[0].Code != protocol.String("include-nested") {
		t.Fatalf("included diagnostics = %+v, want only include-nested", libDiag.Diagnostics)
	}
	if r := libDiag.Diagnostics[0].Range; r.Start.Line != 0 || r.Start.Character != 0 || r.End.Character != 18 {
		t.Fatalf("nested diag range = %+v", r)
	}
	// Fix overlay -> diagnostics clear and parent cart reanalyzes.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: "b=2\nc=3\n"}},
	}); err != nil {
		t.Fatal(err)
	}
	libDiag = s.waitDiagVersion(libURI, 2)
	if len(libDiag.Diagnostics) != 0 {
		t.Fatalf("fixed nested diagnostics = %+v", libDiag.Diagnostics)
	}
	// Remove missing include from cart overlay -> root diagnostics regenerate
	// from overlay (no missing include), while library stays included.
	cartOverlay := testCart("#include lib.lua\na=1")
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 3, Text: cartOverlay,
	}}); err != nil {
		t.Fatal(err)
	}
	cartDiag := s.waitDiagVersion(cartURI, 3)
	if len(cartDiag.Diagnostics) != 0 {
		t.Fatalf("cart overlay diagnostics = %+v", cartDiag.Diagnostics)
	}
	_ = s.srv.DidClose(s.ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}})
	_ = s.waitDiagWhere(libURI, "closed-clean", func(p *protocol.PublishDiagnosticsParams) bool {
		_, versioned := p.Version.Get()
		return !versioned && len(p.Diagnostics) == 0
	})
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestMultipleParentCartsIncludedLensAndHover(t *testing.T) {
	root := t.TempDir()
	aPath := filepath.Join(root, "a.p8")
	bPath := filepath.Join(root, "b.p8")
	sharedPath := filepath.Join(root, "shared.lua")
	writeTestFile(t, aPath, testCart("#include shared.lua"))
	writeTestFile(t, bPath, testCart("#include shared.lua\nb=2"))
	writeTestFile(t, sharedPath, "x=1\n")
	aURI := source.FileURI(aPath)
	bURI := source.FileURI(bPath)
	sharedURI := source.FileURI(sharedPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(sharedURI), LanguageID: "lua", Version: 1, Text: "x=1\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(sharedURI, 1)
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)}})
	if err != nil || len(lenses) != 2 {
		t.Fatalf("shared codeLens = %+v, %v", lenses, err)
	}
	// Stable parent cart URI order: a.p8 then b.p8.
	if lenses[0].Command.Title != "a.p8: 3/8192 tokens · 7/65535 chars · this file: 3 tokens / 7 chars" ||
		lenses[1].Command.Title != "b.p8: 6/8192 tokens · 10/65535 chars · this file: 3 tokens / 7 chars" {
		t.Fatalf("lens titles = %q | %q", lenses[0].Command.Title, lenses[1].Command.Title)
	}
	if lenses[0].Range.Start.Line != 0 || lenses[0].Range.Start.Character != 0 || lenses[0].Range.End.Character != 3 {
		t.Fatalf("lens range = %+v", lenses[0].Range)
	}
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)},
		Position:     protocol.Position{Line: 0, Character: 1},
	}})
	if err != nil || hover == nil {
		t.Fatalf("shared hover = %+v, %v", hover, err)
	}
	mc, ok := hover.Contents.(*protocol.MarkupContent)
	if !ok || !strings.Contains(mc.Value, "## PICO-8 cart budget — a.p8") ||
		!strings.Contains(mc.Value, "## PICO-8 cart budget — b.p8") ||
		!strings.Contains(mc.Value, "\n---\n") {
		t.Fatalf("shared hover = %#v", hover.Contents)
	}
	// Edit shared overlay -> both parents and their lenses update.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: "x=1\ny=2\n"}},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(sharedURI, 2)
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(sharedURI)}})
	if len(lenses) != 2 ||
		!strings.Contains(lenses[0].Command.Title, "a.p8: 6/8192 tokens · 11/65535 chars") ||
		!strings.Contains(lenses[1].Command.Title, "b.p8: 9/8192 tokens · 14/65535 chars") {
		t.Fatalf("updated lens titles = %+v", lenses)
	}
	// Parent carts remain discoverable even without open cart docs.
	cartLenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(aURI)}})
	if len(cartLenses) != 1 || !strings.Contains(cartLenses[0].Command.Title, "Tokens: 6 / 8192") {
		t.Fatalf("parent cart lens = %+v", cartLenses)
	}
	_, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(bURI)}})
	if code := s.close(); code != 0 {
		t.Fatalf("exit = %d", code)
	}
}

func TestDiagnosticRangesUTF8AndUTF16(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "u.lua")
	writeTestFile(t, path, "x=\"♥\" =")
	docURI := source.FileURI(path)
	run := func(t *testing.T, encodings []protocol.PositionEncodingKind, wantStart, wantEnd uint32) {
		s := startSession(t)
		res := s.initialize(root, encodings, false, false, false)
		wantEnc := protocol.PositionEncodingKindUTF16
		if len(encodings) > 0 {
			wantEnc = protocol.PositionEncodingKindUTF8
		}
		if res.Capabilities.PositionEncoding != wantEnc {
			t.Fatalf("positionEncoding = %q, want %q", res.Capabilities.PositionEncoding, wantEnc)
		}
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: "x=\"♥\" =",
		}}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiagVersion(docURI, 1)
		var syntax *protocol.Diagnostic
		for i := range diag.Diagnostics {
			if diag.Diagnostics[i].Code == protocol.String("syntax-error") {
				syntax = &diag.Diagnostics[i]
			}
		}
		if syntax == nil {
			t.Fatalf("no syntax diagnostic: %+v", diag.Diagnostics)
		}
		if syntax.Range.Start.Line != 0 || syntax.Range.End.Line != 0 ||
			syntax.Range.Start.Character != wantStart || syntax.Range.End.Character != wantEnd {
			t.Fatalf("range = %+v, want line0 %d..%d", syntax.Range, wantStart, wantEnd)
		}
		if code := s.close(); code != 0 {
			t.Fatalf("exit = %d", code)
		}
	}
	t.Run("utf8", func(t *testing.T) {
		run(t, []protocol.PositionEncodingKind{protocol.PositionEncodingKindUTF16, protocol.PositionEncodingKindUTF8}, 8, 9)
	})
	t.Run("utf16-default", func(t *testing.T) {
		run(t, nil, 6, 7)
	})
}

func TestMalformedParamsAndUnknownNotification(t *testing.T) {
	s := startSession(t)
	s.initialize("", nil, false, false, false)
	var out any
	err := protocol.Call(s.ctx, s.conn, "textDocument/hover", "not-an-object", &out)
	if err == nil {
		t.Fatal("malformed hover params accepted")
	}
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) {
		t.Fatalf("malformed params error = %T %v, want jsonrpc2 error", err, err)
	}
	if rpcErr.Code != jsonrpc2.ErrInvalidParams.Code {
		t.Fatalf("malformed params code = %d, want %d (%v)", rpcErr.Code, jsonrpc2.ErrInvalidParams.Code, err)
	}
	if err := s.conn.Notify(s.ctx, "picolsp/unknownNotification", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	if code := s.close(); code != 0 {
		t.Fatalf("server unusable after malformed params/unknown notification, exit = %d", code)
	}
}

func TestConfigWarningDedupeAndReset(t *testing.T) {
	root := t.TempDir()
	gameURI := source.FileURI(filepath.Join(root, "game.p8"))
	writeTestFile(t, filepath.Join(root, "game.p8"), testCart("a=1"))
	s := startSession(t)
	s.initialize(root, nil, true, false, false)
	_ = s.waitDiag(gameURI)
	cfgPath := filepath.Join(root, ".picolsp.json")
	if err := os.WriteFile(cfgPath, []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}
	drainDiags := func() {
		for {
			select {
			case <-s.client.diagCh:
			default:
				return
			}
		}
	}
	notify := func() {
		drainDiags()
		_ = s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{URI: uri.File(cfgPath), Type: protocol.FileChangeTypeChanged}}})
	}
	waitRefresh := func(what string) {
		t.Helper()
		_ = s.waitDiagWhere(gameURI, what, func(*protocol.PublishDiagnosticsParams) bool { return true })
	}
	notify()
	select {
	case msg := <-s.client.msgCh:
		if msg.Type != protocol.MessageTypeWarning || !strings.Contains(msg.Message, ".picolsp.json") {
			t.Fatalf("config warning = %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no initial config warning")
	}
	waitRefresh("initial warning refresh")
	// Same invalid config again is deduplicated once the debounced refresh
	// completes (diagnostics publication makes completion observable).
	notify()
	waitRefresh("duplicate refresh")
	select {
	case msg := <-s.client.msgCh:
		t.Fatalf("duplicate config warning spam: %+v", msg)
	default:
	}
	// Fix then break with identical config -> warning appears again. Wait for
	// the refresh that observes the valid config so the reset is deterministic.
	if err := os.WriteFile(cfgPath, []byte(`{"budget":{"warningThreshold":90}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	notify()
	waitRefresh("fixed refresh")
	select {
	case msg := <-s.client.msgCh:
		t.Fatalf("unexpected showMessage after config fix: %+v", msg)
	default:
	}
	if err := os.WriteFile(cfgPath, []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}
	notify()
	select {
	case msg := <-s.client.msgCh:
		if msg.Type != protocol.MessageTypeWarning {
			t.Fatalf("re-shown config warning = %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("config warning not shown again after clear/reset")
	}
	_ = s.close()
}

func TestDidChangeConfigurationRepullAndWorkspaceFolders(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	writeTestFile(t, filepath.Join(rootA, "a.p8"), testCart("a=1"))
	writeTestFile(t, filepath.Join(rootB, "b.p8"), testCart("if"))
	s := startSession(t)
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"budget":{"codeLens":false}}`)})
	s.initialize(rootA, nil, true, false, false)
	// Consume initial configuration request.
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("no initial configuration request")
	}
	_ = s.waitDiag(source.FileURI(filepath.Join(rootA, "a.p8")))
	// didChangeConfiguration re-pulls settings and applies new codeLens value.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(`{"budget":{"codeLens":true}}`)})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("didChangeConfiguration did not re-pull settings")
	}
	// Wait for the refresh triggered by the configuration notification.
	_ = s.waitDiag(source.FileURI(filepath.Join(rootA, "a.p8")))
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(source.FileURI(filepath.Join(rootA, "a.p8")))}})
	if len(lenses) != 1 {
		t.Fatalf("codeLens after re-pull = %+v", lenses)
	}
	// Add second workspace folder -> discovered and diagnosed; remove -> cleared.
	bURI := source.FileURI(filepath.Join(rootB, "b.p8"))
	if err := s.srv.DidChangeWorkspaceFolders(s.ctx, &protocol.DidChangeWorkspaceFoldersParams{
		Event: protocol.WorkspaceFoldersChangeEvent{
			Added: []protocol.WorkspaceFolder{{URI: uri.File(rootB), Name: "b"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	diag := s.waitDiag(bURI)
	if len(diag.Diagnostics) == 0 {
		t.Fatal("added folder cart had no diagnostics")
	}
	if err := s.srv.DidChangeWorkspaceFolders(s.ctx, &protocol.DidChangeWorkspaceFoldersParams{
		Event: protocol.WorkspaceFoldersChangeEvent{
			Removed: []protocol.WorkspaceFolder{{URI: uri.File(rootB), Name: "b"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagWhere(bURI, "removed-clean", func(p *protocol.PublishDiagnosticsParams) bool {
		return len(p.Diagnostics) == 0
	})
	_ = s.close()
}

func TestUntitledDocumentIsInert(t *testing.T) {
	s := startSession(t)
	s.initialize("", nil, false, false, false)
	docURI := "untitled:Untitled-1"
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: "if",
	}}); err != nil {
		t.Fatal(err)
	}
	diag := s.waitDiagVersion(docURI, 1)
	if len(diag.Diagnostics) != 0 {
		t.Fatalf("untitled diagnostics = %+v, want none", diag.Diagnostics)
	}
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	if err != nil || len(lenses) != 0 {
		t.Fatalf("untitled codeLens = %+v, %v", lenses, err)
	}
	hover, err := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)},
		Position:     protocol.Position{Line: 0, Character: 0},
	}})
	if err != nil || hover != nil {
		t.Fatalf("untitled hover = %+v, %v", hover, err)
	}
	_ = s.srv.DidClose(s.ctx, &protocol.DidCloseTextDocumentParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
	_ = s.waitDiagWhere(docURI, "closed-clean", func(p *protocol.PublishDiagnosticsParams) bool {
		return len(p.Diagnostics) == 0
	})
	_ = s.close()
}

func TestOrderedDocumentNotificationsAndImmediateRequests(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	_ = s.waitDiag(cartURI)
	// Send open/change notifications back-to-back without waiting; ordered
	// dispatch must apply them in wire order and not drop the edit or leave the
	// older version as the final snapshot.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: testCart("a=1"),
	}}); err != nil {
		t.Fatal(err)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: testCart("if")}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 3},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: testCart("a=1\nb=2")}},
	}); err != nil {
		t.Fatal(err)
	}
	// A request sent immediately after notifications observes the latest state.
	lenses, err := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if err != nil || len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 6 / 8192") {
		t.Fatalf("immediate codeLens = %+v, %v", lenses, err)
	}
	diag := s.waitDiagVersion(cartURI, 3)
	if len(diag.Diagnostics) != 0 {
		t.Fatalf("version 3 diagnostics = %+v", diag.Diagnostics)
	}
	// No stale version-2 publish may arrive afterwards.
	select {
	case p := <-s.client.diagCh:
		if v, ok := p.Version.Get(); ok && v < 3 && string(p.URI) == cartURI {
			t.Fatalf("stale diagnostic publish after v3: %+v", p)
		}
	case <-time.After(100 * time.Millisecond):
	}
	// Partial edits are ignored rather than corrupting the full-sync overlay.
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 4},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangePartial{Text: "if"}},
	}); err != nil {
		t.Fatal(err)
	}
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 6 / 8192") {
		t.Fatalf("partial edit corrupted overlay: %+v", lenses)
	}
	_ = s.close()
}

func TestBudgetDiagnosticsAndLensRefreshViaLSP(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "big.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	s.initialize(root, nil, false, true, false)
	_ = s.waitDiag(source.FileURI(cartPath))
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: testCart("a=1"),
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(cartURI, 1)
	// Drain initial refresh notifications.
	for len(s.client.refreshCh) > 0 {
		<-s.client.refreshCh
	}
	thresholdText := testCart(strings.Repeat("a=1\n", 2458))
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: thresholdText}},
	}); err != nil {
		t.Fatal(err)
	}
	diag := s.waitDiagVersion(cartURI, 2)
	foundThreshold := false
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("token-threshold") && d.Severity == protocol.DiagnosticSeverityWarning {
			foundThreshold = true
			if d.Range.Start.Line != 2 || d.Range.Start.Character != 0 {
				t.Errorf("budget diag range = %+v", d.Range)
			}
			if len(d.RelatedInformation) == 0 {
				t.Error("budget diag missing relatedInformation")
			}
		}
	}
	if !foundThreshold {
		t.Fatalf("version 2 diagnostics = %+v, want token-threshold", diag.Diagnostics)
	}
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 7374 / 8192 (818 left)") {
		t.Fatalf("threshold lens = %+v", lenses)
	}
	select {
	case <-s.client.refreshCh:
	case <-time.After(2 * time.Second):
		t.Fatal("no codeLens refresh after budget edit")
	}
	overText := testCart(strings.Repeat("a=1\n", 2731))
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 3},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: overText}},
	}); err != nil {
		t.Fatal(err)
	}
	diag = s.waitDiagVersion(cartURI, 3)
	foundLimit := false
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("token-limit") && d.Severity == protocol.DiagnosticSeverityError &&
			fmt.Sprint(d.Message) == "Token limit exceeded: 8193 / 8192 (+1 over)" {
			foundLimit = true
		}
	}
	if !foundLimit {
		t.Fatalf("version 3 diagnostics = %+v, want token-limit", diag.Diagnostics)
	}
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 8193 / 8192 (+1 over)") {
		t.Fatalf("over-limit lens = %+v", lenses)
	}
	charText := testCart("--" + strings.Repeat("x", 59000))
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 4},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: charText}},
	}); err != nil {
		t.Fatal(err)
	}
	diag = s.waitDiagVersion(cartURI, 4)
	foundChar := false
	for _, d := range diag.Diagnostics {
		if d.Code == protocol.String("char-threshold") && d.Severity == protocol.DiagnosticSeverityWarning {
			foundChar = true
		}
	}
	if !foundChar {
		t.Fatalf("version 4 diagnostics = %+v, want char-threshold", diag.Diagnostics)
	}
	_ = s.close()
}

func TestShutdownRejectsFurtherRequests(t *testing.T) {
	s := startSession(t)
	s.initialize("", nil, false, false, false)
	if err := s.srv.Shutdown(s.ctx); err != nil {
		t.Fatal(err)
	}
	var out any
	err := protocol.Call(s.ctx, s.conn, "textDocument/hover", &protocol.HoverParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI("file:///tmp/nope.p8")},
			Position:     protocol.Position{Line: 0, Character: 0},
		},
	}, &out)
	if err == nil {
		t.Fatal("post-shutdown request succeeded")
	}
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.ErrInvalidRequest.Code {
		t.Fatalf("post-shutdown error = %v, want InvalidRequest", err)
	}
	// Notifications after shutdown are ignored; exit still terminates cleanly.
	_ = s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI("file:///tmp/nope.p8"), LanguageID: "pico8", Version: 1, Text: testCart("a=1"),
	}})
	_ = s.srv.Exit(s.ctx)
	select {
	case code := <-s.done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit after shutdown/exit")
	}
}

func TestStandalonePico8LuaOptInAndRootURIFallback(t *testing.T) {
	t.Run("pico8-lua opt-in via LSP", func(t *testing.T) {
		root := t.TempDir()
		path := filepath.Join(root, "solo.lua")
		writeTestFile(t, path, "if")
		docURI := source.FileURI(path)
		s := startSession(t)
		s.initialize(root, nil, false, false, false)
		if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
			URI: uri.URI(docURI), LanguageID: "pico8-lua", Version: 1, Text: "if",
		}}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiagVersion(docURI, 1)
		if len(diag.Diagnostics) == 0 || diag.Diagnostics[0].Code != protocol.String("syntax-error") {
			t.Fatalf("pico8-lua diagnostics = %+v", diag.Diagnostics)
		}
		lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(docURI)}})
		if len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 1 / 8192") {
			t.Fatalf("pico8-lua lens = %+v", lenses)
		}
		_ = s.close()
	})
	t.Run("rootUri fallback", func(t *testing.T) {
		root := t.TempDir()
		cartPath := filepath.Join(root, "game.p8")
		writeTestFile(t, cartPath, testCart("if"))
		cartURI := source.FileURI(cartPath)
		s := startSession(t)
		rootURI := uri.File(root)
		params := &protocol.InitializeParams{
			Capabilities: protocol.ClientCapabilities{},
			RootURI:      &rootURI,
		}
		if _, err := s.srv.Initialize(s.ctx, params); err != nil {
			t.Fatal(err)
		}
		if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiag(cartURI)
		if len(diag.Diagnostics) == 0 {
			t.Fatal("rootUri fallback did not discover cart")
		}
		_ = s.close()
	})
	t.Run("rootPath fallback", func(t *testing.T) {
		root := t.TempDir()
		cartPath := filepath.Join(root, "game.p8")
		writeTestFile(t, cartPath, testCart("if"))
		cartURI := source.FileURI(cartPath)
		s := startSession(t)
		params := &protocol.InitializeParams{
			Capabilities: protocol.ClientCapabilities{},
			RootPath:     protocol.NewNullable(root),
		}
		if _, err := s.srv.Initialize(s.ctx, params); err != nil {
			t.Fatal(err)
		}
		if err := s.srv.Initialized(s.ctx, &protocol.InitializedParams{}); err != nil {
			t.Fatal(err)
		}
		diag := s.waitDiag(cartURI)
		if len(diag.Diagnostics) == 0 {
			t.Fatal("rootPath fallback did not discover cart")
		}
		_ = s.close()
	})
	t.Run("standalone parent lens and hover surfaces", func(t *testing.T) {
		root := t.TempDir()
		parentPath := filepath.Join(root, "parent.lua")
		childPath := filepath.Join(root, "child.lua")
		writeTestFile(t, parentPath, "#include child.lua\nx=1\n")
		writeTestFile(t, childPath, "y=2\n")
		parentURI := source.FileURI(parentPath)
		childURI := source.FileURI(childPath)
		s := startSession(t)
		s.initialize(root, nil, false, false, false)
		for _, tc := range []struct{ path, uri string }{{parentPath, parentURI}, {childPath, childURI}} {
			data, _ := os.ReadFile(tc.path)
			if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
				URI: uri.URI(tc.uri), LanguageID: "pico8-lua", Version: 1, Text: string(data),
			}}); err != nil {
				t.Fatal(err)
			}
		}
		_ = s.waitDiagVersion(childURI, 1)
		lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(childURI)}})
		if len(lenses) != 2 {
			t.Fatalf("standalone child lenses = %+v, want own + parent", lenses)
		}
		// On a code token on the first line, symbol hover wins.
		hover, _ := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(childURI)}, Position: protocol.Position{Line: 0, Character: 0},
		}})
		mc, _ := hover.Contents.(*protocol.MarkupContent)
		if mc == nil || !strings.Contains(mc.Value, "Global variable") {
			t.Fatalf("standalone child symbol hover = %#v", hover)
		}
		// At a non-token position on the anchor line, budget hover still wins.
		hover, _ = s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(childURI)}, Position: protocol.Position{Line: 0, Character: 1},
		}})
		mc, _ = hover.Contents.(*protocol.MarkupContent)
		if mc == nil || !strings.Contains(mc.Value, "child.lua") || !strings.Contains(mc.Value, "parent.lua") {
			t.Fatalf("standalone child budget hover = %#v", hover)
		}
		_ = s.close()
	})

}

func TestGlobalSettingsAndOutsideRootDocuments(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	insidePath := filepath.Join(root, "inside.p8")
	writeTestFile(t, insidePath, testCart("a=1"))
	outsideCart := filepath.Join(outside, "outside.p8")
	writeTestFile(t, outsideCart, testCart("a=1"))
	outsideLua := filepath.Join(outside, "solo.lua")
	writeTestFile(t, outsideLua, "a=1\n")
	insideURI := source.FileURI(insidePath)
	outsideCartURI := source.FileURI(outsideCart)
	outsideLuaURI := source.FileURI(outsideLua)
	s := startSession(t)
	s.client.setSettings([]protocol.LSPAny{
		protocol.LSPAny([]byte("null")),
		protocol.LSPAny(`{"budget":{"warningThreshold":1,"codeLens":true}}`),
	})
	s.initialize(root, nil, true, false, false)
	_ = s.waitDiag(insideURI)
	// Inside folder uses defaults (threshold 90): no budget diagnostics.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(insideURI), LanguageID: "pico8", Version: 1, Text: testCart("a=1"),
	}}); err != nil {
		t.Fatal(err)
	}
	insideDiag := s.waitDiagVersion(insideURI, 1)
	if len(insideDiag.Diagnostics) != 0 {
		t.Fatalf("inside folder got unexpected budget diagnostics: %+v", insideDiag.Diagnostics)
	}
	// Outside-root .p8 uses defaults + global settings (threshold 1%).
	budgetCode := strings.Repeat("a=1\n", 34)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(outsideCartURI), LanguageID: "pico8", Version: 1, Text: testCart(budgetCode),
	}}); err != nil {
		t.Fatal(err)
	}
	outDiag := s.waitDiagVersion(outsideCartURI, 1)
	foundBudget := false
	for _, d := range outDiag.Diagnostics {
		if d.Code == protocol.String("token-threshold") {
			foundBudget = true
		}
	}
	if !foundBudget {
		t.Fatalf("outside-root cart missing global threshold diagnostic: %+v", outDiag.Diagnostics)
	}
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(outsideCartURI)}})
	if len(lenses) != 1 || !strings.Contains(lenses[0].Command.Title, "Tokens: 102 / 8192") {
		t.Fatalf("outside-root cart lens = %+v", lenses)
	}
	hover, _ := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(outsideCartURI)}, Position: protocol.Position{Line: 2, Character: 0},
	}})
	if hover == nil {
		t.Fatal("outside-root cart hover nil")
	}
	// Outside-root standalone .lua opt-in by language ID gets global settings.
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(outsideLuaURI), LanguageID: "pico8-lua", Version: 1, Text: budgetCode,
	}}); err != nil {
		t.Fatal(err)
	}
	luaDiag := s.waitDiagVersion(outsideLuaURI, 1)
	foundBudget = false
	for _, d := range luaDiag.Diagnostics {
		if d.Code == protocol.String("token-threshold") {
			foundBudget = true
		}
	}
	if !foundBudget {
		t.Fatalf("outside-root lua missing global threshold diagnostic: %+v", luaDiag.Diagnostics)
	}
	luaLenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(outsideLuaURI)}})
	if len(luaLenses) != 1 {
		t.Fatalf("outside-root lua lenses = %+v", luaLenses)
	}
	_ = s.close()
}

func TestHiddenDirectorySkippedOverLSP(t *testing.T) {
	root := t.TempDir()
	visible := filepath.Join(root, "good.p8")
	hidden := filepath.Join(root, ".drafts", "bad.p8")
	writeTestFile(t, visible, testCart("a=1"))
	writeTestFile(t, hidden, testCart("if"))
	visibleURI := source.FileURI(visible)
	hiddenURI := source.FileURI(hidden)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	_ = s.waitDiag(visibleURI)
	// CodeLens is ordered after Initialized's refresh completes.
	_, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(visibleURI)}})
	if s.client.sawURI(hiddenURI) {
		t.Fatal("hidden-directory cart published diagnostics")
	}
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(hiddenURI)}})
	if len(lenses) != 0 {
		t.Fatalf("hidden cart lenses = %+v", lenses)
	}
	_ = s.close()
}

func TestIncludedLuaNeverReceivesBudgetDiagnosticsButParentRepublishes(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"budget":{"warningThreshold":1}}`)
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include lib.lua"))
	writeTestFile(t, libPath, "a=1\n")
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(libURI), LanguageID: "lua", Version: 1, Text: "a=1\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(libURI, 1)
	bigLib := strings.Repeat("a=1\n", 34)
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: bigLib}},
	}); err != nil {
		t.Fatal(err)
	}
	// Targets publish in URI order (game.p8 before lib.lua), so wait for the
	// parent cart diagnostic first to avoid discarding it while waiting on the
	// included document version.
	parentDiag := s.waitDiagWhere(cartURI, "parent-token-threshold", func(p *protocol.PublishDiagnosticsParams) bool {
		for _, d := range p.Diagnostics {
			if fmt.Sprint(d.Code) == "token-threshold" {
				return true
			}
		}
		return false
	})
	libDiag := s.waitDiagVersion(libURI, 2)
	for _, d := range libDiag.Diagnostics {
		if strings.HasPrefix(fmt.Sprint(d.Code), "token-") || strings.HasPrefix(fmt.Sprint(d.Code), "char-") {
			t.Fatalf("included lua received budget diagnostic: %+v", d)
		}
	}
	found := false
	for _, d := range parentDiag.Diagnostics {
		if fmt.Sprint(d.Code) == "token-threshold" && d.Severity == protocol.DiagnosticSeverityWarning {
			found = true
		}
	}
	if !found {
		t.Fatalf("parent cart diagnostics = %+v, want token-threshold", parentDiag.Diagnostics)
	}
	_ = s.close()
}

func TestIncludedLensHiddenWhenParentCodeLensDisabledAndHoverStillWorks(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"budget":{"codeLens":false}}`)
	cartPath := filepath.Join(root, "game.p8")
	libPath := filepath.Join(root, "lib.lua")
	writeTestFile(t, cartPath, testCart("#include lib.lua\na=1"))
	writeTestFile(t, libPath, "b=2\n")
	cartURI := source.FileURI(cartPath)
	libURI := source.FileURI(libPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(libURI), LanguageID: "lua", Version: 1, Text: "b=2\n",
	}}); err != nil {
		t.Fatal(err)
	}
	_ = s.waitDiagVersion(libURI, 1)
	for _, u := range []string{cartURI, libURI} {
		lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(u)}})
		if len(lenses) != 0 {
			t.Fatalf("codeLens=false lenses for %s = %+v", u, lenses)
		}
	}
	hover, _ := s.srv.Hover(s.ctx, &protocol.HoverParams{TextDocumentPositionParams: protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(libURI)}, Position: protocol.Position{Line: 0, Character: 0},
	}})
	if hover == nil {
		t.Fatal("hover should remain available when codeLens=false")
	}
	_ = s.close()
}

func TestConfigShortResponseClearsLayersAndWatchedConfigRepulls(t *testing.T) {
	root := t.TempDir()
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)
	off := `{"budget":{"codeLens":false}}`
	s := startSession(t)
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(off), protocol.LSPAny([]byte("null"))})
	s.initialize(root, nil, true, false, false)
	_ = s.waitDiag(cartURI)
	lenses, _ := s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 0 {
		t.Fatalf("initial codeLens=false lenses = %+v", lenses)
	}
	// Short response clears the folder layer instead of retaining codeLens=false.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny([]byte("null"))})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("no configuration request after didChangeConfiguration")
	}
	_ = s.waitDiag(cartURI)
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 1 {
		t.Fatalf("short response did not clear folder layer: %+v", lenses)
	}
	// A watched config change re-pulls settings and applies the new layer.
	s.client.setSettings([]protocol.LSPAny{protocol.LSPAny(off), protocol.LSPAny([]byte("null"))})
	cfgPath := filepath.Join(root, ".picolsp.json")
	writeTestFile(t, cfgPath, `{}`)
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{Changes: []protocol.FileEvent{{
		URI: uri.File(cfgPath), Type: protocol.FileChangeTypeChanged,
	}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.client.configReqs:
	case <-time.After(2 * time.Second):
		t.Fatal("watched config change did not re-pull settings")
	}
	_ = s.waitDiag(cartURI)
	lenses, _ = s.srv.CodeLens(s.ctx, &protocol.CodeLensParams{TextDocument: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}})
	if len(lenses) != 0 {
		t.Fatalf("watched config re-pull did not apply settings: %+v", lenses)
	}
	_ = s.close()
}

func TestLSPBudgetSeverityOverridesMapInformationAndHint(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, ".picolsp.json"), `{"budget":{"warningThreshold":1},"diagnostics":{"severities":{"token-threshold":"information","token-limit":"hint"}}}`)
	cartPath := filepath.Join(root, "game.p8")
	writeTestFile(t, cartPath, testCart("a=1"))
	cartURI := source.FileURI(cartPath)
	s := startSession(t)
	s.initialize(root, nil, false, false, false)
	_ = s.waitDiag(cartURI)
	if err := s.srv.DidOpen(s.ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{
		URI: uri.URI(cartURI), LanguageID: "pico8", Version: 1, Text: testCart(strings.Repeat("a=1\n", 34)),
	}}); err != nil {
		t.Fatal(err)
	}
	diag := s.waitDiagVersion(cartURI, 1)
	foundInfo := false
	for _, d := range diag.Diagnostics {
		if fmt.Sprint(d.Code) == "token-threshold" && d.Severity == protocol.DiagnosticSeverityInformation {
			foundInfo = true
		}
	}
	if !foundInfo {
		t.Fatalf("v1 diagnostics = %+v, want information token-threshold", diag.Diagnostics)
	}
	if err := s.srv.DidChange(s.ctx, &protocol.DidChangeTextDocumentParams{
		TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: uri.URI(cartURI)}, Version: 2},
		ContentChanges: []protocol.TextDocumentContentChangeEvent{&protocol.TextDocumentContentChangeWholeDocument{Text: testCart(strings.Repeat("a=1\n", 2731))}},
	}); err != nil {
		t.Fatal(err)
	}
	diag = s.waitDiagVersion(cartURI, 2)
	foundHint := false
	for _, d := range diag.Diagnostics {
		if fmt.Sprint(d.Code) == "token-limit" && d.Severity == protocol.DiagnosticSeverityHint {
			foundHint = true
		}
	}
	if !foundHint {
		t.Fatalf("v2 diagnostics = %+v, want hint token-limit", diag.Diagnostics)
	}
	_ = s.close()
}

func TestMetaWatcherReregistersOnConfigAndFolderChanges(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, ".picolsp.json")
	writeTestFile(t, cfgPath, `{"metaFiles":["meta/*.lua"]}`)
	writeTestFile(t, filepath.Join(root, "game.p8"), testCart("a=1"))
	s := startSession(t)
	defer s.close()
	s.initialize(root, nil, false, false, true)
	waitRegistration := func() []string {
		t.Helper()
		select {
		case reg := <-s.client.regCh:
			if len(reg.Registrations) != 1 {
				t.Fatalf("registrations = %+v", reg.Registrations)
			}
			var opts protocol.DidChangeWatchedFilesRegistrationOptions
			if err := protocol.Unmarshal(reg.Registrations[0].RegisterOptions, &opts); err != nil {
				t.Fatalf("decode registration options: %v", err)
			}
			out := make([]string, 0, len(opts.Watchers))
			for _, w := range opts.Watchers {
				if p, ok := w.GlobPattern.(protocol.Pattern); ok {
					out = append(out, string(p))
				}
			}
			return out
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for watcher registration")
			return nil
		}
	}
	hasGlob := func(globs []string, want string) bool {
		for _, g := range globs {
			if g == want {
				return true
			}
		}
		return false
	}
	initial := waitRegistration()
	if !hasGlob(initial, "**/meta/*.lua") {
		t.Fatalf("initial watcher globs = %v", initial)
	}
	// Config change alters metaFiles globs and re-registers watchers.
	writeTestFile(t, cfgPath, `{"metaFiles":["stubs/*.lua"]}`)
	if err := s.srv.DidChangeWatchedFiles(s.ctx, &protocol.DidChangeWatchedFilesParams{
		Changes: []protocol.FileEvent{{URI: uri.File(cfgPath), Type: protocol.FileChangeTypeChanged}},
	}); err != nil {
		t.Fatal(err)
	}
	updated := waitRegistration()
	if !hasGlob(updated, "**/stubs/*.lua") || hasGlob(updated, "**/meta/*.lua") {
		t.Fatalf("updated watcher globs = %v", updated)
	}
	// Adding a workspace folder with different metaFiles globs re-registers.
	root2 := t.TempDir()
	writeTestFile(t, filepath.Join(root2, ".picolsp.json"), `{"metaFiles":["other/*.lua"]}`)
	if err := s.srv.DidChangeWorkspaceFolders(s.ctx, &protocol.DidChangeWorkspaceFoldersParams{
		Event: protocol.WorkspaceFoldersChangeEvent{
			Added: []protocol.WorkspaceFolder{{URI: uri.File(root2), Name: "root2"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	afterFolder := waitRegistration()
	if !hasGlob(afterFolder, "**/stubs/*.lua") || !hasGlob(afterFolder, "**/other/*.lua") {
		t.Fatalf("folder-change watcher globs = %v", afterFolder)
	}
}

func TestWatcherDidChangeConfigurationAndNoop(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "game.p8"), testCart("a=1"))
	s := startSession(t)
	defer s.close()
	s.client.setSettings([]protocol.LSPAny{
		protocol.LSPAny(`{"metaFiles":["meta/*.lua"]}`),
		protocol.LSPAny([]byte("null")),
	})
	s.initialize(root, nil, true, false, true)
	waitReg := func() []string {
		t.Helper()
		select {
		case reg := <-s.client.regCh:
			var opts protocol.DidChangeWatchedFilesRegistrationOptions
			if err := protocol.Unmarshal(reg.Registrations[0].RegisterOptions, &opts); err != nil {
				t.Fatalf("decode registration: %v", err)
			}
			var globs []string
			for _, w := range opts.Watchers {
				if p, ok := w.GlobPattern.(protocol.Pattern); ok {
					globs = append(globs, string(p))
				}
			}
			return globs
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for registration")
			return nil
		}
	}
	hasGlob := func(globs []string, want string) bool {
		for _, g := range globs {
			if g == want {
				return true
			}
		}
		return false
	}
	initial := waitReg()
	if !hasGlob(initial, "**/meta/*.lua") {
		t.Fatalf("initial watcher globs = %v", initial)
	}
	// Change LSP settings metaFiles and trigger didChangeConfiguration.
	s.client.setSettings([]protocol.LSPAny{
		protocol.LSPAny(`{"metaFiles":["stubs/*.lua"]}`),
		protocol.LSPAny([]byte("null")),
	})
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	select {
	case u := <-s.client.unregCh:
		if len(u.Unregisterations) != 1 || u.Unregisterations[0].Method != "workspace/didChangeWatchedFiles" {
			t.Fatalf("unregistration = %+v", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("didChangeConfiguration did not unregister watcher")
	}
	updated := waitReg()
	if !hasGlob(updated, "**/stubs/*.lua") || hasGlob(updated, "**/meta/*.lua") {
		t.Fatalf("updated watcher globs = %v", updated)
	}
	// Repeating an unchanged configuration event must not churn registrations.
	if err := s.srv.DidChangeConfiguration(s.ctx, &protocol.DidChangeConfigurationParams{}); err != nil {
		t.Fatal(err)
	}
	select {
	case reg := <-s.client.regCh:
		t.Fatalf("unchanged config re-registered watcher: %+v", reg)
	case u := <-s.client.unregCh:
		t.Fatalf("unchanged config unregistered watcher: %+v", u)
	case <-time.After(150 * time.Millisecond):
	}
	// Removing the workspace folder reverts to the base config watch glob.
	if err := s.srv.DidChangeWorkspaceFolders(s.ctx, &protocol.DidChangeWorkspaceFoldersParams{
		Event: protocol.WorkspaceFoldersChangeEvent{
			Removed: []protocol.WorkspaceFolder{{URI: uri.File(root), Name: "root"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.client.unregCh:
	case <-time.After(2 * time.Second):
		t.Fatal("folder removal did not unregister watcher")
	}
	reverted := waitReg()
	if len(reverted) != 1 || reverted[0] != "**/.picolsp.json" {
		t.Fatalf("reverted watcher globs = %v", reverted)
	}
}
