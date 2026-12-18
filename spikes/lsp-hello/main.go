// Command lsp-hello is the Phase 0 technical spike for the go.lsp.dev/protocol
// + go.lsp.dev/jsonrpc2 stack. It is a throwaway stdio language server: it is
// never shipped as picolsp.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
)

const (
	serverName    = "picolsp-lsp-hello"
	serverVersion = "0.1.0-spike"
)

type server struct {
	protocol.UnimplementedServer

	logger *log.Logger
	exitCh chan int

	mu                sync.Mutex
	shutdownRequested bool
}

func (s *server) logf(format string, args ...any) {
	s.logger.Printf(format, args...)
}

func (s *server) Initialize(_ context.Context, params *protocol.InitializeParams) (*protocol.InitializeResult, error) {
	clientName := params.ClientInfo.Name
	s.logf("initialize request from client %q", clientName)

	resolveProvider := false
	return &protocol.InitializeResult{
		Capabilities: protocol.ServerCapabilities{
			TextDocumentSync: protocol.TextDocumentSyncKindFull,
			CodeLensProvider: &protocol.CodeLensOptions{
				ResolveProvider: &resolveProvider,
			},
		},
		ServerInfo: protocol.ServerInfo{
			Name:    serverName,
			Version: protocol.NewOptional(serverVersion),
		},
	}, nil
}

func (s *server) Initialized(_ context.Context, _ *protocol.InitializedParams) error {
	s.logf("initialized")
	return nil
}

func (s *server) DidOpen(ctx context.Context, params *protocol.DidOpenTextDocumentParams) error {
	doc := params.TextDocument
	s.logf("didOpen uri=%s language=%s version=%d", doc.URI, doc.LanguageID, doc.Version)

	client, ok := protocol.ClientFromContext(ctx)
	if !ok {
		s.logf("didOpen: no client dispatcher in context")
		return nil
	}

	err := client.PublishDiagnostics(ctx, &protocol.PublishDiagnosticsParams{
		URI:     doc.URI,
		Version: protocol.NewOptional(doc.Version),
		Diagnostics: []protocol.Diagnostic{{
			Range: protocol.Range{
				Start: protocol.Position{Line: 0, Character: 0},
				End:   protocol.Position{Line: 0, Character: 0},
			},
			Severity: protocol.DiagnosticSeverityInformation,
			Source:   protocol.NewOptional("picolsp-lsp-hello"),
			Message:  protocol.String(fmt.Sprintf("lsp-hello: opened %s document", doc.LanguageID)),
		}},
	})
	if err != nil {
		s.logf("publishDiagnostics failed: %v", err)
	}
	return nil
}

func (s *server) CodeLens(_ context.Context, params *protocol.CodeLensParams) ([]protocol.CodeLens, error) {
	s.logf("codeLens uri=%s", params.TextDocument.URI)
	return []protocol.CodeLens{{
		Range: protocol.Range{
			Start: protocol.Position{Line: 0, Character: 0},
			End:   protocol.Position{Line: 0, Character: 0},
		},
		Command: protocol.Command{
			Title:   "lsp-hello: document received",
			Command: "picolsp.lspHello",
		},
	}}, nil
}

func (s *server) Shutdown(_ context.Context) error {
	s.mu.Lock()
	s.shutdownRequested = true
	s.mu.Unlock()
	s.logf("shutdown")
	return nil
}

func (s *server) Exit(_ context.Context) error {
	s.mu.Lock()
	code := 1
	if s.shutdownRequested {
		code = 0
	}
	s.mu.Unlock()

	s.logf("exit code=%d", code)
	select {
	case s.exitCh <- code:
	default:
	}
	return nil
}

// Request handles non-standard requests; picolsp/sleep exists to exercise
// request cancellation through $/cancelRequest.
func (s *server) Request(ctx context.Context, method string, _ any) (any, error) {
	if method != "picolsp/sleep" {
		return nil, jsonrpc2.ErrMethodNotFound
	}
	s.logf("picolsp/sleep started")
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		s.logf("picolsp/sleep cancelled: %v", ctx.Err())
		return nil, protocol.ErrRequestCancelled
	case <-timer.C:
		s.logf("picolsp/sleep completed")
		return "done", nil
	}
}

// stdioConn adapts stdin/stdout into an io.ReadWriteCloser without closing the
// process's standard streams.
type stdioConn struct {
	r io.Reader
	w io.Writer
}

func (c stdioConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c stdioConn) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c stdioConn) Close() error                { return nil }

func run(ctx context.Context, conn io.ReadWriteCloser, logw io.Writer) int {
	logger := log.New(logw, "lsp-hello: ", log.LstdFlags|log.Lmicroseconds)
	srv := &server{
		logger: logger,
		exitCh: make(chan int, 1),
	}

	stream := jsonrpc2.NewStream(conn)
	_, rpcConn, _ := protocol.NewServer(ctx, srv, stream)

	select {
	case code := <-srv.exitCh:
		_ = rpcConn.Close()
		return code
	case <-rpcConn.Done():
		select {
		case code := <-srv.exitCh:
			return code
		default:
			logger.Printf("connection closed before exit notification")
			return 1
		}
	case <-ctx.Done():
		_ = rpcConn.Close()
		return 1
	}
}

func main() {
	conn := stdioConn{r: os.Stdin, w: os.Stdout}
	os.Exit(run(context.Background(), conn, os.Stderr))
}
