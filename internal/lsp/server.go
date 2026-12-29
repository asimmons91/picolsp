// Package lsp implements the stdio LSP server on top of
// go.lsp.dev/protocol and go.lsp.dev/jsonrpc2.
package lsp

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/analysis"
	"github.com/asimmons91/picolsp/internal/config"
	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/version"
	"github.com/asimmons91/picolsp/internal/workspace"
)

// LogLevel controls server log verbosity.
type LogLevel int

const (
	// LogError logs only errors.
	LogError LogLevel = iota
	// LogWarn logs errors and warnings (default).
	LogWarn
	// LogInfo adds informational messages.
	LogInfo
	// LogDebug adds debug lifecycle messages.
	LogDebug
)

// ParseLogLevel parses error|warn|info|debug.
func ParseLogLevel(raw string) (LogLevel, error) {
	switch raw {
	case "error":
		return LogError, nil
	case "warn":
		return LogWarn, nil
	case "info":
		return LogInfo, nil
	case "debug":
		return LogDebug, nil
	default:
		return LogWarn, fmt.Errorf("invalid log level %q (want error, warn, info, or debug)", raw)
	}
}

// Server is the LSP server.
type Server struct {
	protocol.UnimplementedServer

	logger   *log.Logger
	logLevel LogLevel
	wm       *workspace.Manager

	opMu              sync.Mutex // serializes mutation + snapshot/publish
	mu                sync.Mutex // protects fields below
	snap              *workspace.Snapshot
	snapCh            chan struct{}
	indexPending      bool
	indexMu           sync.Mutex
	progressMu        sync.Mutex // serializes index progress writes without blocking cancellation
	indexCancel       context.CancelFunc
	indexGen          int
	sessCtx           context.Context
	sessCancel        context.CancelFunc
	published         map[string]bool
	lastWarningKey    string
	loggedUnsupported map[string]bool

	watchMu       sync.Mutex
	pendingWatch  []protocol.FileEvent
	watchTimer    watchTimer
	watchClock    watchClock
	watchDebounce time.Duration

	encoding                 Encoding
	positionEncoding         protocol.PositionEncodingKind
	supportsConfiguration    bool
	supportsRefresh          bool
	supportsWorkDoneProgress bool
	watchDynamic             bool
	watcherRegistered        bool
	watcherKey               string
	shutdownRequested        bool
	exitCh                   chan int

	budgetNegotiated    bool
	budgetNotifications bool
	budgetSent          map[string]sentBudget
	editingNegotiated   bool
}

// NewServer creates an LSP server with a fresh workspace manager.
func NewServer(logger *log.Logger) *Server {
	if logger == nil {
		logger = log.New(ioDiscard{}, "", 0)
	}
	return &Server{
		logger: logger, logLevel: LogWarn, wm: workspace.NewManager(),
		snapCh: make(chan struct{}), watchClock: realWatchClock{}, watchDebounce: WatchDebounce,
		published: make(map[string]bool), loggedUnsupported: make(map[string]bool),
		encoding: EncodingUTF16, positionEncoding: protocol.PositionEncodingKindUTF16,
		exitCh: make(chan int, 1),
	}
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

func (s *Server) isShutdownRequested() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shutdownRequested
}

// SetLogLevel sets the minimum level emitted by the server logger.
func (s *Server) SetLogLevel(level LogLevel) {
	s.mu.Lock()
	s.logLevel = level
	s.mu.Unlock()
}

func optBool(p *bool) bool { return p != nil && *p }

func ptrBool(b bool) *bool { return &b }

func parseSettingLayer(raw protocol.LSPAny) config.Layer {
	b := bytes.TrimSpace([]byte(raw))
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return config.Layer{}
	}
	layer, err := config.ParseJSON(b)
	if err != nil {
		return config.Layer{Warnings: []string{"invalid workspace/configuration settings: " + err.Error()}}
	}
	return layer
}

func (s *Server) Initialize(_ context.Context, params *protocol.InitializeParams) (*protocol.InitializeResult, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	// Position encoding negotiation: prefer utf-8 if offered, else utf-16.
	s.encoding = EncodingUTF16
	s.positionEncoding = protocol.PositionEncodingKindUTF16
	if params.Capabilities.General != nil {
		for _, pe := range params.Capabilities.General.PositionEncodings {
			if pe == protocol.PositionEncodingKindUTF8 {
				s.encoding = EncodingUTF8
				s.positionEncoding = protocol.PositionEncodingKindUTF8
				break
			}
		}
	}
	if params.Capabilities.Workspace != nil {
		s.supportsConfiguration = optBool(params.Capabilities.Workspace.Configuration)
		if params.Capabilities.Workspace.CodeLens != nil {
			s.supportsRefresh = optBool(params.Capabilities.Workspace.CodeLens.RefreshSupport)
		}
		if params.Capabilities.Workspace.DidChangeWatchedFiles != nil {
			s.watchDynamic = optBool(params.Capabilities.Workspace.DidChangeWatchedFiles.DynamicRegistration)
		}
	}
	if params.Capabilities.Window != nil {
		s.supportsWorkDoneProgress = optBool(params.Capabilities.Window.WorkDoneProgress)
	}
	// Workspace folders or rootUri/rootPath fallback.
	var folders []workspace.Folder
	if wfs, ok := params.WorkspaceFolders.Get(); ok {
		for _, wf := range wfs {
			f := workspace.Folder{URI: string(wf.URI)}
			if p, ok := source.URIToPath(string(wf.URI)); ok {
				f.Path = p
			}
			folders = append(folders, f)
		}
	}
	if len(folders) == 0 {
		if params.RootURI != nil {
			u := protocol.URI(*params.RootURI)
			f := workspace.Folder{URI: string(u)}
			if p, ok := source.URIToPath(string(u)); ok {
				f.Path = p
			}
			folders = append(folders, f)
		} else if rp, ok := params.RootPath.Get(); ok && rp != "" {
			folders = append(folders, workspace.Folder{Path: rp})
		}
	}
	s.wm.SetFolders(folders)
	s.logDebug("initialized with %d workspace folders, positionEncoding=%s", len(folders), s.positionEncoding)

	budgetOK, budgetNotify := negotiateBudgetProtocol(params.Capabilities.Experimental, folders)
	editingOK := negotiateEditingProtocol(params.Capabilities.Experimental)
	s.mu.Lock()
	s.budgetNegotiated = budgetOK
	s.budgetNotifications = budgetOK && budgetNotify
	s.budgetSent = make(map[string]sentBudget)
	s.editingNegotiated = editingOK
	s.mu.Unlock()

	resolveProvider := false
	openClose := true
	full := protocol.TextDocumentSyncKindFull
	capabilities := protocol.ServerCapabilities{
		PositionEncoding: s.positionEncoding,
		TextDocumentSync: &protocol.TextDocumentSyncOptions{
			OpenClose: &openClose, Change: &full,
		},
		CodeLensProvider: &protocol.CodeLensOptions{ResolveProvider: &resolveProvider},
		HoverProvider:    protocol.Boolean(true),
		CompletionProvider: &protocol.CompletionOptions{
			TriggerCharacters: []string{".", ":", "@"},
			ResolveProvider:   &resolveProvider,
		},
		SignatureHelpProvider: &protocol.SignatureHelpOptions{
			TriggerCharacters:   []string{"(", ","},
			RetriggerCharacters: []string{","},
		},
		DefinitionProvider:              protocol.Boolean(true),
		DocumentSymbolProvider:          protocol.Boolean(true),
		ReferencesProvider:              protocol.Boolean(true),
		RenameProvider:                  &protocol.RenameOptions{PrepareProvider: ptrBool(true)},
		WorkspaceSymbolProvider:         protocol.Boolean(true),
		DocumentFormattingProvider:      protocol.Boolean(true),
		DocumentRangeFormattingProvider: protocol.Boolean(true),
		CodeActionProvider: &protocol.CodeActionOptions{
			CodeActionKinds: []protocol.CodeActionKind{
				protocol.CodeActionKindQuickFix,
				protocol.CodeActionKind("source.fixAll.picolsp"),
			},
		},
		SemanticTokensProvider: &protocol.SemanticTokensOptions{
			Legend: protocol.SemanticTokensLegend{
				TokenTypes:     analysis.SemanticTokenTypes,
				TokenModifiers: analysis.SemanticTokenModifiers,
			},
			Full:  protocol.Boolean(true),
			Range: protocol.Boolean(true),
		},
		InlayHintProvider:    protocol.Boolean(true),
		FoldingRangeProvider: protocol.Boolean(true),
		Workspace: &protocol.WorkspaceOptions{
			WorkspaceFolders: &protocol.WorkspaceFoldersServerCapabilities{
				Supported: ptrBool(true), ChangeNotifications: protocol.Boolean(true),
			},
			FileOperations: &protocol.FileOperationOptions{
				WillRename: protocol.FileOperationRegistrationOptions{Filters: fileOperationFilters()},
				DidRename:  protocol.FileOperationRegistrationOptions{Filters: fileOperationFilters()},
				DidDelete:  protocol.FileOperationRegistrationOptions{Filters: fileOperationFilters()},
			},
		},
	}
	if budgetOK {
		addBudgetCapabilities(&capabilities)
	}
	if editingOK {
		addEditingCapabilities(&capabilities)
	}
	return &protocol.InitializeResult{
		Capabilities: capabilities,
		ServerInfo: protocol.ServerInfo{
			Name: "picolsp", Version: protocol.NewOptional(version.Version),
		},
	}, nil
}

func (s *Server) Initialized(ctx context.Context, _ *protocol.InitializedParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.setSessionContext(ctx)
	s.pullSettings(ctx)
	s.startBackgroundIndex(ctx, func(bgCtx context.Context) { s.registerConfigWatcher(bgCtx) })
	s.logDebug("initialized notification handled")
	return nil
}

func (s *Server) pullSettings(ctx context.Context) {
	if !s.supportsConfiguration {
		return
	}
	client, ok := protocol.ClientFromContext(ctx)
	if !ok || client == nil {
		return
	}
	folders := s.wm.Folders()
	section := "picolsp"
	items := make([]protocol.ConfigurationItem, 0, len(folders)+1)
	for _, f := range folders {
		u := uri.URI(f.URI)
		items = append(items, protocol.ConfigurationItem{ScopeURI: &u, Section: &section})
	}
	items = append(items, protocol.ConfigurationItem{Section: &section})
	resp, err := client.Configuration(ctx, &protocol.ConfigurationParams{Items: items})
	if err != nil {
		s.logWarn("workspace/configuration failed: %v", err)
		return
	}
	for i := range folders {
		layer := config.Layer{}
		if i < len(resp) {
			layer = parseSettingLayer(resp[i])
		}
		s.wm.SetFolderSettings(folders[i].URI, layer)
	}
	globalLayer := config.Layer{}
	if len(resp) > len(folders) {
		globalLayer = parseSettingLayer(resp[len(folders)])
	}
	s.wm.SetGlobalSettings(globalLayer)
}

func (s *Server) registerConfigWatcher(ctx context.Context) {
	if !s.watchDynamic {
		return
	}
	client, ok := protocol.ClientFromContext(ctx)
	if !ok || client == nil {
		return
	}
	snap := s.snapshotNoWait()
	var watchers []protocol.FileSystemWatcher
	var keyParts []string
	metaSeen := map[string]bool{}
	kind := protocol.WatchKind(protocol.WatchKindCreate | protocol.WatchKindChange | protocol.WatchKindDelete)
	if snap != nil {
		for _, f := range snap.Folders {
			keyParts = append(keyParts, "folder:"+f.URI)
			base := protocol.URI(f.URI)
			for _, glob := range []string{"**/*.p8", "**/*.lua", "**/.picolsp.json"} {
				watchers = append(watchers, protocol.FileSystemWatcher{
					GlobPattern: &protocol.RelativePattern{BaseURI: base, Pattern: protocol.Pattern(glob)},
					Kind:        kind,
				})
			}
			keyParts = append(keyParts, "meta:"+strings.Join(f.Config.MetaFiles, "\x1f"))
		}
		// Configured meta-file globs remain plain patterns for existing clients.
		for _, f := range snap.Folders {
			for _, pat := range f.Config.MetaFiles {
				glob := pat
				if !strings.HasPrefix(glob, "**/") {
					glob = "**/" + glob
				}
				if metaSeen[glob] {
					continue
				}
				metaSeen[glob] = true
				watchers = append(watchers, protocol.FileSystemWatcher{
					GlobPattern: protocol.Pattern(glob), Kind: kind,
				})
			}
		}
	}
	if len(watchers) == 0 {
		watchers = []protocol.FileSystemWatcher{{GlobPattern: protocol.Pattern("**/.picolsp.json"), Kind: kind}}
	}
	sort.Strings(keyParts)
	key := strings.Join(keyParts, "\n") + "\n" + strings.Join(sortedPatterns(metaSeen), "\n")
	s.mu.Lock()
	if s.watcherRegistered && s.watcherKey == key {
		s.mu.Unlock()
		return
	}
	wasRegistered := s.watcherRegistered
	s.mu.Unlock()
	opts := protocol.DidChangeWatchedFilesRegistrationOptions{Watchers: watchers}
	raw, err := protocol.Marshal(opts)
	if err != nil {
		return
	}
	if wasRegistered {
		if err := client.UnregisterCapability(ctx, &protocol.UnregistrationParams{
			Unregisterations: []protocol.Unregistration{{
				ID: "picolsp-watch-config", Method: "workspace/didChangeWatchedFiles",
			}},
		}); err == nil {
			s.mu.Lock()
			s.watcherRegistered = false
			s.watcherKey = ""
			s.mu.Unlock()
		}
	}
	if err := client.RegisterCapability(ctx, &protocol.RegistrationParams{
		Registrations: []protocol.Registration{{
			ID: "picolsp-watch-config", Method: "workspace/didChangeWatchedFiles",
			RegisterOptions: protocol.LSPAny(raw),
		}},
	}); err != nil {
		return
	}
	s.mu.Lock()
	s.watcherRegistered = true
	s.watcherKey = key
	s.mu.Unlock()
}

func sortedPatterns(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (s *Server) refreshLockedNoLock(ctx context.Context) {
	s.cancelBackgroundIndex()
	s.markIndexPending()
	snap := s.wm.Snapshot()
	s.publishSnapshotLockedNoLock(ctx, snap)
}

func (s *Server) publishSnapshotLockedNoLock(ctx context.Context, snap *workspace.Snapshot) {
	s.mu.Lock()
	s.snap = snap
	s.indexPending = false
	if s.snapCh != nil {
		close(s.snapCh)
	}
	s.snapCh = make(chan struct{})
	prev := s.published
	s.mu.Unlock()

	client, hasClient := protocol.ClientFromContext(ctx)
	if len(snap.ConfigWarnings) > 0 {
		var lines []string
		for _, w := range snap.ConfigWarnings {
			msg := w.Message
			if w.URI != "" {
				msg = w.URI + ": " + msg
			}
			lines = append(lines, msg)
		}
		full := strings.Join(lines, "\n")
		s.mu.Lock()
		changed := full != s.lastWarningKey
		if changed {
			s.lastWarningKey = full
		}
		s.mu.Unlock()
		if changed {
			for _, msg := range lines {
				s.logWarn("config warning: %s", msg)
			}
		}
		if changed && hasClient && client != nil {
			_ = client.ShowMessage(ctx, &protocol.ShowMessageParams{
				Type: protocol.MessageTypeWarning, Message: full,
			})
		}
	} else {
		s.mu.Lock()
		s.lastWarningKey = ""
		s.mu.Unlock()
	}
	for _, unit := range snap.RootUnits {
		if unit.Kind == analysis.UnitUnsupported {
			first := false
			s.mu.Lock()
			if !s.loggedUnsupported[unit.RootURI] {
				s.loggedUnsupported[unit.RootURI] = true
				first = true
			}
			s.mu.Unlock()
			if first {
				s.logInfo("unsupported binary cart opened: %s", unit.RootURI)
			}
		}
	}
	if !hasClient || client == nil {
		return
	}
	targets := snap.PublishTargets()
	seen := make(map[string]bool, len(targets))
	for _, t := range targets {
		diags := s.convertDiagnostics(snap, t.Diagnostics)
		params := &protocol.PublishDiagnosticsParams{URI: uri.URI(t.URI), Diagnostics: diags}
		if t.HasVersion {
			params.Version = protocol.NewOptional(int32(t.Version))
		}
		if err := client.PublishDiagnostics(ctx, params); err != nil {
			s.logError("publishDiagnostics failed for %s: %v", t.URI, err)
		}
		seen[t.URI] = true
	}
	for uriStr := range prev {
		if !seen[uriStr] {
			_ = client.PublishDiagnostics(ctx, &protocol.PublishDiagnosticsParams{
				URI: uri.URI(uriStr), Diagnostics: []protocol.Diagnostic{},
			})
		}
	}
	s.mu.Lock()
	s.published = seen
	refresh := s.supportsRefresh
	s.mu.Unlock()
	if refresh {
		_ = client.CodeLensRefresh(ctx)
	}
	s.publishBudgetsLockedNoLock(ctx, snap)
}

func (s *Server) logAt(level LogLevel, format string, args ...any) {
	s.mu.Lock()
	min := s.logLevel
	s.mu.Unlock()
	if s.logger == nil || level > min {
		return
	}
	s.logger.Printf(format, args...)
}

func (s *Server) logError(format string, args ...any) { s.logAt(LogError, format, args...) }
func (s *Server) logWarn(format string, args ...any)  { s.logAt(LogWarn, format, args...) }
func (s *Server) logInfo(format string, args ...any)  { s.logAt(LogInfo, format, args...) }
func (s *Server) logDebug(format string, args ...any) { s.logAt(LogDebug, format, args...) }

func (s *Server) DidOpen(ctx context.Context, params *protocol.DidOpenTextDocumentParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	doc := params.TextDocument
	s.logDebug("didOpen %s version=%d language=%s", doc.URI, doc.Version, doc.LanguageID)
	s.flushPendingWatchedLocked(ctx)
	s.wm.DidOpen(string(doc.URI), []byte(doc.Text), int(doc.Version), string(doc.LanguageID))
	s.refreshLockedNoLock(ctx)
	return nil
}

func (s *Server) DidChange(ctx context.Context, params *protocol.DidChangeTextDocumentParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if len(params.ContentChanges) > 0 {
		var text *string
		for _, ch := range params.ContentChanges {
			switch c := ch.(type) {
			case *protocol.TextDocumentContentChangeWholeDocument:
				if c != nil {
					v := c.Text
					text = &v
				}
			case *protocol.TextDocumentContentChangePartial:
				// Full-sync server: ignore unsupported ranged edits rather than
				// treating the fragment as the whole document.
				s.logWarn("ignoring unsupported partial content change for %s", params.TextDocument.URI)
			}
		}
		if text != nil {
			s.logDebug("didChange %s version=%d", params.TextDocument.URI, params.TextDocument.Version)
			s.flushPendingWatchedLocked(ctx)
			s.wm.DidChange(string(params.TextDocument.URI), []byte(*text), int(params.TextDocument.Version))
			s.refreshLockedNoLock(ctx)
		}
	}
	return nil
}

func (s *Server) DidClose(ctx context.Context, params *protocol.DidCloseTextDocumentParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.logDebug("didClose %s", params.TextDocument.URI)
	s.flushPendingWatchedLocked(ctx)
	s.wm.DidClose(string(params.TextDocument.URI))
	s.refreshLockedNoLock(ctx)
	return nil
}

func (s *Server) DidSave(_ context.Context, _ *protocol.DidSaveTextDocumentParams) error { return nil }

func (s *Server) DidChangeConfiguration(ctx context.Context, _ *protocol.DidChangeConfigurationParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.flushPendingWatchedLocked(ctx)
	s.setSessionContext(ctx)
	s.pullSettings(ctx)
	s.startBackgroundIndex(ctx, func(bgCtx context.Context) { s.registerConfigWatcher(bgCtx) })
	return nil
}

func (s *Server) DidChangeWorkspaceFolders(ctx context.Context, params *protocol.DidChangeWorkspaceFoldersParams) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	removed := map[string]bool{}
	for _, wf := range params.Event.Removed {
		removed[workspace.NormalizeURI(string(wf.URI))] = true
	}
	var folders []workspace.Folder
	for _, f := range s.wm.Folders() {
		if removed[workspace.NormalizeURI(f.URI)] {
			continue
		}
		folders = append(folders, f)
	}
	for _, wf := range params.Event.Added {
		f := workspace.Folder{URI: string(wf.URI)}
		if p, ok := source.URIToPath(string(wf.URI)); ok {
			f.Path = p
		}
		folders = append(folders, f)
	}
	s.flushPendingWatchedLocked(ctx)
	s.wm.SetFolders(folders)
	s.pullSettings(ctx)
	s.setSessionContext(ctx)
	s.startBackgroundIndex(ctx, func(bgCtx context.Context) { s.registerConfigWatcher(bgCtx) })
	return nil
}

func (s *Server) DidChangeWatchedFiles(ctx context.Context, params *protocol.DidChangeWatchedFilesParams) error {
	s.scheduleWatchedFiles(ctx, params.Changes)
	return nil
}

func (s *Server) Shutdown(_ context.Context) error {
	s.mu.Lock()
	s.shutdownRequested = true
	sessCancel := s.sessCancel
	s.mu.Unlock()
	if sessCancel != nil {
		sessCancel()
	}
	s.cancelBackgroundIndex()
	s.watchMu.Lock()
	if s.watchTimer != nil {
		s.watchTimer.Stop()
		s.watchTimer = nil
	}
	s.watchMu.Unlock()
	return nil
}

func (s *Server) Exit(_ context.Context) error {
	s.mu.Lock()
	code := 1
	if s.shutdownRequested {
		code = 0
	}
	s.mu.Unlock()
	select {
	case s.exitCh <- code:
	default:
	}
	return nil
}

func (s *Server) CodeLens(ctx context.Context, params *protocol.CodeLensParams) ([]protocol.CodeLens, error) {
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	root, parents := snap.UnitsForDocument(docURI)
	var lenses []protocol.CodeLens
	if root != nil && root.Kind != analysis.UnitUnsupported && root.HasBudget && root.Config.Budget.CodeLens {
		text := originTextFor(snap, root, root.RootURI)
		codec := NewPositionCodec(text, s.encoding)
		rng := codec.RangeForSpan(root.AnchorSpan.Start, root.AnchorSpan.End)
		lenses = append(lenses, protocol.CodeLens{
			Range: rng, Command: protocol.Command{Title: root.BudgetLensTitle()},
		})
	}
	if len(parents) > 0 && (root == nil || root.Kind == analysis.UnitStandalone) {
		text, _ := snap.OriginText(docURI)
		codec := NewPositionCodec(text, s.encoding)
		for _, parent := range parents {
			if parent == nil || parent.Kind == analysis.UnitUnsupported {
				continue
			}
			if span, title, ok := parent.IncludedFileLens(docURI); ok {
				lenses = append(lenses, protocol.CodeLens{
					Range: codec.RangeForSpan(span.Start, span.End), Command: protocol.Command{Title: title},
				})
			}
		}
	}
	return lenses, nil
}

func originTextFor(snap *workspace.Snapshot, unit *analysis.Unit, uri string) []byte {
	if snap != nil {
		if data, ok := snap.OriginText(uri); ok {
			return data
		}
	}
	if unit != nil {
		if data, ok := unit.OriginSources[uri]; ok {
			return data
		}
	}
	return nil
}

func (s *Server) Hover(ctx context.Context, params *protocol.HoverParams) (*protocol.Hover, error) {
	snap := s.currentSnapshot(ctx)
	if snap == nil {
		return nil, nil
	}
	docURI := workspace.NormalizeURI(string(params.TextDocument.URI))
	root, parents := snap.UnitsForDocument(docURI)
	text, ok := snap.OriginText(docURI)
	if !ok {
		return nil, nil
	}
	codec := NewPositionCodec(text, s.encoding)
	pos := params.Position
	if int(pos.Line) >= codec.LineCount() {
		return nil, nil
	}
	offset, ok := codec.PositionToOffset(pos)
	if !ok {
		return nil, nil
	}
	units := s.unitsForDocument(snap, docURI)
	symHover := s.symbolHover(snap, docURI, offset, units)
	hoverBudgetSuppressed := func() bool {
		for _, u := range units {
			if u.HoverSuppressedAt(docURI, offset) {
				return true
			}
		}
		return false
	}
	budgetHover := func() string {
		if hoverBudgetSuppressed() {
			return ""
		}
		if root != nil && root.Kind != analysis.UnitUnsupported && root.HasBudget {
			anchorLine := codec.OffsetToPosition(root.AnchorSpan.Start).Line
			if pos.Line == anchorLine {
				md := root.HoverMarkdown()
				if root.Kind == analysis.UnitStandalone && len(parents) > 0 {
					if extra := analysis.CombinedHoverMarkdown(parents, docURI); extra != "" {
						md += "\n---\n\n" + extra
					}
				}
				return md
			}
		} else if len(parents) > 0 && pos.Line == 0 {
			return analysis.CombinedHoverMarkdown(parents, docURI)
		}
		return ""
	}
	if root != nil && root.Kind == analysis.UnitCart && root.HasBudget {
		anchorLine := codec.OffsetToPosition(root.AnchorSpan.Start).Line
		if pos.Line == anchorLine {
			if md := budgetHover(); md != "" {
				return &protocol.Hover{Contents: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: md}}, nil
			}
		}
		if symHover != nil {
			return s.hoverResultFor(snap, docURI, codec, symHover, units), nil
		}
		return nil, nil
	}
	if root != nil && root.Kind == analysis.UnitStandalone && root.HasBudget {
		if symHover != nil {
			return s.hoverResultFor(snap, docURI, codec, symHover, units), nil
		}
		if md := budgetHover(); md != "" {
			return &protocol.Hover{Contents: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: md}}, nil
		}
		return nil, nil
	}
	if root == nil || root.Kind == analysis.UnitUnsupported {
		if symHover != nil {
			return s.hoverResultFor(snap, docURI, codec, symHover, units), nil
		}
		if len(parents) > 0 && pos.Line == 0 && !hoverBudgetSuppressed() {
			if md := analysis.CombinedHoverMarkdown(parents, docURI); md != "" {
				return &protocol.Hover{Contents: &protocol.MarkupContent{Kind: protocol.MarkupKindMarkdown, Value: md}}, nil
			}
		}
		return nil, nil
	}
	if symHover != nil {
		return s.hoverResultFor(snap, docURI, codec, symHover, units), nil
	}
	return nil, nil
}

func (s *Server) convertDiagnostics(snap *workspace.Snapshot, diags []analysis.Diagnostic) []protocol.Diagnostic {
	out := make([]protocol.Diagnostic, 0, len(diags))
	codecs := make(map[string]*PositionCodec)
	texts := make(map[string][]byte)
	for _, d := range diags {
		text, ok := texts[d.URI]
		if !ok {
			if t, found := snap.OriginText(d.URI); found {
				text = t
			}
			texts[d.URI] = text
		}
		codec := codecs[d.URI]
		if codec == nil {
			codec = NewPositionCodec(text, s.encoding)
			codecs[d.URI] = codec
		}
		sev, okSev := diagnosticSeverity(d.Severity)
		if !okSev {
			continue
		}
		pd := protocol.Diagnostic{
			Range:    codec.RangeForSpan(d.Span.Start, d.Span.End),
			Severity: sev,
			Code:     protocol.String(d.Code),
			Source:   protocol.NewOptional("PicoLSP"),
			Message:  protocol.String(d.Message),
		}
		if len(d.Tags) > 0 {
			var tags []protocol.DiagnosticTag
			for _, tag := range d.Tags {
				switch tag {
				case "unnecessary":
					tags = append(tags, protocol.DiagnosticTagUnnecessary)
				case "deprecated":
					tags = append(tags, protocol.DiagnosticTagDeprecated)
				}
			}
			if len(tags) > 0 {
				pd.Tags = protocol.NewDiagnosticTags(tags...)
			}
		}
		for _, rel := range d.Related {
			relText, ok := texts[rel.URI]
			if !ok {
				if t, found := snap.OriginText(rel.URI); found {
					relText = t
				}
				texts[rel.URI] = relText
			}
			rc := codecs[rel.URI]
			if rc == nil {
				rc = NewPositionCodec(relText, s.encoding)
				codecs[rel.URI] = rc
			}
			pd.RelatedInformation = append(pd.RelatedInformation, protocol.DiagnosticRelatedInformation{
				Location: protocol.Location{URI: uri.URI(rel.URI), Range: rc.RangeForSpan(rel.Span.Start, rel.Span.End)},
				Message:  rel.Message,
			})
		}
		out = append(out, pd)
	}
	return out
}

func diagnosticSeverity(sev source.Severity) (protocol.DiagnosticSeverity, bool) {
	switch sev {
	case source.SeverityError:
		return protocol.DiagnosticSeverityError, true
	case source.SeverityWarning:
		return protocol.DiagnosticSeverityWarning, true
	case source.SeverityInformation:
		return protocol.DiagnosticSeverityInformation, true
	case source.SeverityHint:
		return protocol.DiagnosticSeverityHint, true
	default:
		return 0, false
	}
}
