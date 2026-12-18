// Command lsp-hello is the Phase 0 technical spike for the go.lsp.dev/protocol
// + go.lsp.dev/jsonrpc2 stack. It is a throwaway stdio language server: it is
// never shipped as picolsp.
package main

import (
	"bytes"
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

// spikeCodec mirrors protocol's unexported lspCodec so the spike can install a
// top-level handler wrapper on a jsonrpc2 connection (see newConnection).
type spikeCodec struct{}

func (spikeCodec) Marshal(v any) ([]byte, error) {
	switch m := v.(type) {
	case jsonrpc2.RawMessage:
		if m == nil {
			return []byte("null"), nil
		}
		return m, nil
	case *jsonrpc2.RawMessage:
		if m == nil || *m == nil {
			return []byte("null"), nil
		}
		return *m, nil
	}
	return protocol.Marshal(v)
}

func (spikeCodec) Unmarshal(data []byte, v any) error {
	if p, ok := v.(*jsonrpc2.RawMessage); ok {
		b := make(jsonrpc2.RawMessage, len(data))
		copy(b, data)
		*p = b
		return nil
	}
	return protocol.Unmarshal(data, v)
}

// readErrorStream wraps a jsonrpc2 stream and signals errCh when a frame read
// fails for any reason (EOF, malformed header, or decode error). jsonrpc2 does
// not close Conn.Done until all in-flight handlers finish, so the spike needs
// this signal to notice a stopped reader while a slow handler is still running.
type readErrorStream struct {
	jsonrpc2.Stream
	errCh chan struct{}
	once  sync.Once
}

func newReadErrorStream(stream jsonrpc2.Stream) *readErrorStream {
	return &readErrorStream{Stream: stream, errCh: make(chan struct{})}
}

func (s *readErrorStream) Read(ctx context.Context) (jsonrpc2.Message, int64, error) {
	msg, n, err := s.Stream.Read(ctx)
	if err != nil {
		s.once.Do(func() { close(s.errCh) })
	}
	return msg, n, err
}

// rawFrameStream mirrors jsonrpc2's raw frame extension so readErrorStream
// preserves batching and the single-decode frame path.
type rawFrameStream interface {
	ReadFrame(ctx context.Context) ([]byte, int64, error)
	WriteFrame(ctx context.Context, data []byte) (int64, error)
}

func (s *readErrorStream) ReadFrame(ctx context.Context) ([]byte, int64, error) {
	fs, ok := s.Stream.(rawFrameStream)
	if !ok {
		err := fmt.Errorf("stream does not support raw frames")
		s.once.Do(func() { close(s.errCh) })
		return nil, 0, err
	}
	body, n, err := fs.ReadFrame(ctx)
	if err != nil {
		s.once.Do(func() { close(s.errCh) })
		return nil, 0, err
	}
	// Decode/classification happens inside jsonrpc2 after ReadFrame returns;
	// validate here so those read-loop errors also signal errCh promptly.
	if err := validateFrame(body); err != nil {
		s.once.Do(func() { close(s.errCh) })
		return nil, 0, err
	}
	return body, n, nil
}

func validateFrame(body []byte) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		_, err := jsonrpc2.ParseRequests(body)
		return err
	}
	_, err := jsonrpc2.DecodeMessage(body)
	return err
}

func (s *readErrorStream) WriteFrame(ctx context.Context, data []byte) (int64, error) {
	fs, ok := s.Stream.(rawFrameStream)
	if !ok {
		return 0, fmt.Errorf("stream does not support raw frames")
	}
	return fs.WriteFrame(ctx, data)
}

var standardMethods = func() map[string]struct{} {
	methods := make(map[string]struct{}, len(protocol.Methods))
	for _, info := range protocol.Methods {
		methods[info.Method] = struct{}{}
	}
	return methods
}()

// newConnection wires the server over a jsonrpc2 connection. protocol.ServerHandler
// routes non-standard methods to Server.Request without exposing whether the
// message was a call or a notification, and jsonrpc2 fails the whole connection
// when a notification handler returns an error. The outer wrapper therefore
// drops errors from all notifications (including malformed $/cancelRequest
// notifications parsed by protocol.CancelHandler) while still returning errors
// for calls.
func newConnection(ctx context.Context, stream jsonrpc2.Stream, srv *server) (context.Context, jsonrpc2.Conn, protocol.Client) {
	conn := jsonrpc2.NewConn(stream, jsonrpc2.WithCodec(spikeCodec{}))
	client := protocol.ClientDispatcher(conn)
	ctx = protocol.WithClient(ctx, client)

	base := protocol.ServerHandler(srv, jsonrpc2.MethodNotFoundHandler)
	// protocol.ServerHandler fails to unmarshal omitted/null params for
	// non-standard methods before reaching Server.Request, and jsonrpc2 fails
	// the connection if a notification handler returns an error. Route custom
	// requests without params directly to Server.Request, keep only the
	// cancellable picolsp/sleep path asynchronous, and run other requests
	// synchronously in wire order so responses are written before EOF.
	asyncSleep := jsonrpc2.AsyncHandler(func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		return srv.Request(ctx, req.Method(), nil)
	})
	cancellable := protocol.CancelHandler(asyncSleep)
	handler := func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		var (
			result any
			err    error
		)
		switch method := req.Method(); {
		case method == "shutdown" || method == "exit":
			result, err = base(ctx, req)
		case method == protocol.MethodCancelRequest:
			result, err = cancellable(ctx, req)
		case method == "picolsp/sleep":
			if !req.IsCall() {
				return nil, nil
			}
			result, err = cancellable(ctx, req)
		case req.Params() == nil:
			if method == protocol.MethodInitialized {
				err = srv.Initialized(ctx, &protocol.InitializedParams{})
			} else if _, standard := standardMethods[method]; standard {
				result, err = base(ctx, req)
			} else {
				result, err = srv.Request(ctx, method, nil)
			}
		default:
			result, err = base(ctx, req)
		}
		if !req.IsCall() {
			return nil, nil
		}
		return result, err
	}
	conn.Go(ctx, handler)
	return ctx, conn, client
}

func run(ctx context.Context, conn io.ReadWriteCloser, logw io.Writer) int {
	logger := log.New(logw, "lsp-hello: ", log.LstdFlags|log.Lmicroseconds)
	srv := &server{
		logger: logger,
		exitCh: make(chan int, 1),
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	stream := newReadErrorStream(jsonrpc2.NewStream(conn))
	_, rpcConn, _ := newConnection(runCtx, stream, srv)

	shutdown := func(code int) int {
		// Cancel request contexts, close the stream without waiting for the
		// connection's in-flight drain, and let main terminate the process.
		cancel()
		_ = stream.Close()
		return code
	}

	select {
	case code := <-srv.exitCh:
		// LSP requires the server to exit promptly after the exit notification
		// even if in-flight requests remain or stdin stays open.
		return shutdown(code)
	case <-rpcConn.Done():
		select {
		case code := <-srv.exitCh:
			return shutdown(code)
		default:
			logger.Printf("connection closed before exit notification")
			return shutdown(1)
		}
	case <-stream.errCh:
		// The peer closed stdin/connection or sent an unreadable frame. Give an
		// already-queued exit notification a brief chance to be processed so a
		// normal exit-then-close still maps to the requested exit code; otherwise
		// exit 1 promptly (cancelling any in-flight handlers).
		select {
		case code := <-srv.exitCh:
			return shutdown(code)
		case <-time.After(100 * time.Millisecond):
			return shutdown(1)
		}
	case <-runCtx.Done():
		return shutdown(1)
	}
}

func main() {
	conn := stdioConn{r: os.Stdin, w: os.Stdout}
	os.Exit(run(context.Background(), conn, os.Stderr))
}
