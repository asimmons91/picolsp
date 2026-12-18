package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

type testClient struct {
	protocol.UnimplementedClient
	diagCh chan *protocol.PublishDiagnosticsParams
}

func (c *testClient) PublishDiagnostics(_ context.Context, params *protocol.PublishDiagnosticsParams) error {
	c.diagCh <- params
	return nil
}

// lockedBuffer is a goroutine-safe log sink for checking server log output.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func waitForLog(t *testing.T, logs *lockedBuffer, substr string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), substr) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for log containing %q; logs:\n%s", substr, logs.String())
}

type session struct {
	ctx        context.Context
	client     *testClient
	clientConn net.Conn
	rpcCtx     context.Context
	conn       jsonrpc2.Conn
	srv        protocol.Server
	logs       *lockedBuffer
	done       chan int
	closeConn  func()
}

func startSession(t *testing.T, ctx context.Context) *session {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, serverConn, logs)
	}()

	client := &testClient{diagCh: make(chan *protocol.PublishDiagnosticsParams, 1)}
	rpcCtx, conn, srv := protocol.NewClient(ctx, client, jsonrpc2.NewStream(clientConn))
	s := &session{
		ctx:        ctx,
		client:     client,
		clientConn: clientConn,
		rpcCtx:     rpcCtx,
		conn:       conn,
		srv:        srv,
		logs:       logs,
		done:       done,
		closeConn: func() {
			_ = clientConn.Close()
			_ = conn.Close()
		},
	}
	t.Cleanup(s.closeConn)
	return s
}

func (s *session) initialize(t *testing.T) {
	t.Helper()
	if _, err := s.srv.Initialize(s.rpcCtx, &protocol.InitializeParams{}); err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if err := s.srv.Initialized(s.rpcCtx, &protocol.InitializedParams{}); err != nil {
		t.Fatalf("Initialized failed: %v", err)
	}
}

func (s *session) waitExit(t *testing.T, want int) {
	t.Helper()
	select {
	case code := <-s.done:
		if code != want {
			t.Fatalf("server exit code = %d, want %d; logs:\n%s", code, want, s.logs.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for server exit (want %d); logs:\n%s", want, s.logs.String())
	}
}

func TestStdioLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := startSession(t, ctx)

	// initialize
	initResult, err := s.srv.Initialize(s.rpcCtx, &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if initResult.ServerInfo.Name != serverName {
		t.Errorf("ServerInfo.Name = %q, want %q", initResult.ServerInfo.Name, serverName)
	}
	if initResult.Capabilities.CodeLensProvider == nil {
		t.Error("CodeLensProvider capability is nil")
	}
	version, ok := initResult.ServerInfo.Version.Get()
	if !ok || version != serverVersion {
		t.Errorf("ServerInfo.Version = %q (present=%v), want %q", version, ok, serverVersion)
	}

	if err := s.srv.Initialized(s.rpcCtx, &protocol.InitializedParams{}); err != nil {
		t.Fatalf("Initialized failed: %v", err)
	}

	// didOpen triggers a publishDiagnostics notification from the server.
	docURI := uri.File(filepath.Join(t.TempDir(), "main.p8"))
	if err := s.srv.DidOpen(s.rpcCtx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{
			URI:        docURI,
			LanguageID: protocol.LanguageKind("pico8"),
			Version:    1,
			Text:       "print(\"hello\")\n",
		},
	}); err != nil {
		t.Fatalf("DidOpen failed: %v", err)
	}

	select {
	case diags := <-s.client.diagCh:
		if diags.URI != docURI {
			t.Errorf("diagnostics URI = %q, want %q", diags.URI, docURI)
		}
		if len(diags.Diagnostics) != 1 {
			t.Fatalf("diagnostics count = %d, want 1", len(diags.Diagnostics))
		}
		if diags.Diagnostics[0].Source.IsZero() {
			t.Error("diagnostic source not set")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for publishDiagnostics")
	}

	// codeLens request works after didOpen.
	lenses, err := s.srv.CodeLens(s.rpcCtx, &protocol.CodeLensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
	})
	if err != nil {
		t.Fatalf("CodeLens failed: %v", err)
	}
	if len(lenses) != 1 || lenses[0].Command.Title == "" {
		t.Fatalf("CodeLens = %+v, want one titled lens", lenses)
	}

	// Cancellation path: cancel an in-flight non-standard request and verify
	// the server observes cancellation promptly.
	sleepCtx, sleepCancel := context.WithTimeout(s.rpcCtx, 150*time.Millisecond)
	defer sleepCancel()
	var sleepResult any
	start := time.Now()
	err = protocol.Call(sleepCtx, s.conn, "picolsp/sleep", map[string]any{}, &sleepResult)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("picolsp/sleep returned nil error, want cancellation error")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("cancelled call took %v, want prompt cancellation", elapsed)
	}
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "cancel") {
		t.Fatalf("cancelled call error = %v, want cancellation error", err)
	}
	waitForLog(t, s.logs, "picolsp/sleep cancelled")

	// shutdown + exit yields exit code 0.
	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 0)
}

func TestExitWithoutShutdownReturnsOne(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 1)
}

func TestConnectionClosedBeforeExitReturnsOne(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)
	s.closeConn()
	s.waitExit(t, 1)
}

func TestContextCancelReturnsOne(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	logs := &lockedBuffer{}
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, serverConn, logs)
	}()
	cancel()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("server exit code = %d, want 1", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for server exit after context cancel; logs:\n%s", logs.String())
	}
}

func TestUnknownNotificationIgnoredAndUnknownRequestRejected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)

	// Unknown notifications must be ignored without failing the connection.
	if err := s.conn.Notify(s.rpcCtx, "custom/unknownNotification", map[string]any{"x": 1}); err != nil {
		t.Fatalf("Notify failed: %v", err)
	}
	if _, err := s.srv.CodeLens(s.rpcCtx, &protocol.CodeLensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/tmp/main.p8")},
	}); err != nil {
		t.Fatalf("connection failed after unknown notification: %v", err)
	}

	// Unknown requests still get a JSON-RPC method-not-found error.
	var result any
	err := protocol.Call(s.rpcCtx, s.conn, "custom/unknownMethod", map[string]any{}, &result)
	if err == nil {
		t.Fatal("unknown request returned nil error, want method not found")
	}
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.MethodNotFound {
		t.Fatalf("unknown request error = %v, want method-not-found JSON-RPC error", err)
	}

	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 0)
}

func TestCustomRequestsWithOmittedParams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)

	// JSON-RPC allows omitted params; unknown custom requests must still get
	// method-not-found rather than a parse error from the LSP codec.
	var result any
	err := protocol.Call(s.rpcCtx, s.conn, "custom/unknownMethod", nil, &result)
	if err == nil {
		t.Fatal("unknown request with omitted params returned nil error, want method not found")
	}
	var rpcErr *jsonrpc2.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc2.MethodNotFound {
		t.Fatalf("unknown request error = %v, want method-not-found JSON-RPC error", err)
	}

	// Standard methods with omitted params are not custom methods and must not
	// be misreported as method-not-found.
	err = protocol.Call(s.rpcCtx, s.conn, protocol.MethodInitialize, nil, &result)
	if err == nil {
		t.Fatal("initialize with omitted params returned nil error")
	}
	if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc2.MethodNotFound {
		t.Fatalf("initialize with omitted params returned method-not-found: %v", err)
	}

	// A picolsp/sleep notification has no request ID and must be ignored
	// rather than starting an uncancelable sleep handler.
	if err := s.conn.Notify(s.rpcCtx, "picolsp/sleep", map[string]any{}); err != nil {
		t.Fatalf("Notify(picolsp/sleep) failed: %v", err)
	}
	if _, err := s.srv.CodeLens(s.rpcCtx, &protocol.CodeLensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/tmp/main.p8")},
	}); err != nil {
		t.Fatalf("connection failed after picolsp/sleep notification: %v", err)
	}
	if strings.Contains(s.logs.String(), "picolsp/sleep started") {
		t.Fatalf("picolsp/sleep notification started a handler; logs:\n%s", s.logs.String())
	}

	// picolsp/sleep with omitted params must start and remain cancellable.
	sleepCtx, sleepCancel := context.WithTimeout(s.rpcCtx, 150*time.Millisecond)
	defer sleepCancel()
	err = protocol.Call(sleepCtx, s.conn, "picolsp/sleep", nil, &result)
	if err == nil {
		t.Fatal("picolsp/sleep with omitted params returned nil error, want cancellation")
	}
	waitForLog(t, s.logs, "picolsp/sleep started")
	waitForLog(t, s.logs, "picolsp/sleep cancelled")

	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 0)
}

func TestInitializedNotificationWithOmittedParams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)

	if _, err := s.srv.Initialize(s.rpcCtx, &protocol.InitializeParams{}); err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	if err := s.conn.Notify(s.rpcCtx, protocol.MethodInitialized, nil); err != nil {
		t.Fatalf("Notify(initialized) failed: %v", err)
	}
	waitForLog(t, s.logs, "initialized")

	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 0)
}

func TestMalformedCancelNotificationIgnored(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)

	// A malformed $/cancelRequest notification must not fail the connection.
	if err := s.conn.Notify(s.rpcCtx, protocol.MethodCancelRequest, map[string]any{}); err != nil {
		t.Fatalf("Notify failed: %v", err)
	}
	if _, err := s.srv.CodeLens(s.rpcCtx, &protocol.CodeLensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("/tmp/main.p8")},
	}); err != nil {
		t.Fatalf("connection failed after malformed cancel notification: %v", err)
	}
	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	s.waitExit(t, 0)
}

func TestMalformedFrameWithInFlightRequestExitsPromptly(t *testing.T) {
	invalidJSON := "{bad"
	invalidRPC := `{"id":2,"method":"custom"}`
	frames := []struct {
		name    string
		payload string
	}{
		{name: "bad header", payload: "BadHeader\r\n\r\n"},
		{name: "invalid json", payload: fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(invalidJSON), invalidJSON)},
		{name: "invalid json-rpc", payload: fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(invalidRPC), invalidRPC)},
	}
	for _, tc := range frames {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s := startSession(t, ctx)
			s.initialize(t)

			callDone := make(chan error, 1)
			go func() {
				var result any
				callDone <- protocol.Call(context.Background(), s.conn, "picolsp/sleep", map[string]any{}, &result)
			}()
			waitForLog(t, s.logs, "picolsp/sleep started")

			start := time.Now()
			if _, err := s.clientConn.Write([]byte(tc.payload)); err != nil {
				t.Fatalf("writing malformed frame: %v", err)
			}
			s.waitExit(t, 1)
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Fatalf("exit after malformed frame took %v, want prompt exit", elapsed)
			}
			select {
			case <-callDone:
			case <-time.After(2 * time.Second):
				t.Fatal("in-flight call did not unblock after malformed frame")
			}
		})
	}
}

func TestEOFWithInFlightRequestReturnsOnePromptly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)

	callDone := make(chan error, 1)
	go func() {
		var result any
		callDone <- protocol.Call(context.Background(), s.conn, "picolsp/sleep", map[string]any{}, &result)
	}()
	waitForLog(t, s.logs, "picolsp/sleep started")

	start := time.Now()
	s.closeConn() // simulate peer disconnect (stdin EOF)
	s.waitExit(t, 1)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("exit after EOF took %v, want prompt exit", elapsed)
	}
	select {
	case <-callDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight call did not unblock after EOF")
	}
}

func buildSpikeBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "lsp-hello")
	build := exec.Command("go", "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, out)
	}
	return bin
}

func TestPipelinedShutdownThenExitPreservesExitCode(t *testing.T) {
	bin := buildSpikeBinary(t)
	cmd := exec.Command(bin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	defer func() {
		_ = stdin.Close()
		select {
		case <-waitCh:
		default:
			_ = cmd.Process.Kill()
		}
	}()

	reader := bufio.NewReader(stdout)
	if err := writeRawMessage(stdin, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"capabilities": map[string]any{}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := readRawResponse(reader, 1); err != nil {
		t.Fatalf("initialize response: %v (stderr: %s)", err, stderr.String())
	}
	// Write shutdown and exit back-to-back without waiting for the shutdown
	// response; the server must still record the shutdown before exit.
	if err := writeRawMessage(stdin, map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "shutdown", "params": nil,
	}); err != nil {
		t.Fatal(err)
	}
	if err := writeRawMessage(stdin, map[string]any{
		"jsonrpc": "2.0", "method": "exit", "params": nil,
	}); err != nil {
		t.Fatal(err)
	}
	// Close stdin immediately after exit to exercise the EOF/exit grace path.
	_ = stdin.Close()
	select {
	case err := <-waitCh:
		if err != nil {
			t.Fatalf("server exit status: %v (want exit code 0; stderr: %s)", err, stderr.String())
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("server did not exit after pipelined shutdown+exit (stderr: %s)", stderr.String())
	}
}

func TestExitWithInFlightRequestDoesNotBlock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s := startSession(t, ctx)
	s.initialize(t)

	callDone := make(chan error, 1)
	go func() {
		var result any
		callDone <- protocol.Call(context.Background(), s.conn, "picolsp/sleep", map[string]any{}, &result)
	}()
	waitForLog(t, s.logs, "picolsp/sleep started")

	if err := s.srv.Shutdown(s.rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := s.srv.Exit(s.rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}
	start := time.Now()
	s.waitExit(t, 0)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("exit took %v with in-flight request, want prompt exit", elapsed)
	}
	select {
	case <-callDone:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request did not unblock after server exit")
	}
}

func writeRawMessage(w io.Writer, msg map[string]any) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err = w.Write(body)
	return err
}

func readRawResponse(r *bufio.Reader, wantID int) error {
	for {
		contentLength := -1
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return err
			}
			line = strings.TrimRight(line, "\r\n")
			if line == "" {
				break
			}
			lower := strings.ToLower(line)
			switch {
			case strings.HasPrefix(lower, "content-length:"):
				if _, err := fmt.Sscanf(strings.TrimSpace(strings.SplitN(line, ":", 2)[1]), "%d", &contentLength); err != nil {
					return err
				}
			case strings.HasPrefix(lower, "content-type:"):
				// allowed header
			default:
				return fmt.Errorf("unexpected stdout line before response: %q", line)
			}
		}
		if contentLength < 0 {
			return errors.New("missing Content-Length header")
		}
		body := make([]byte, contentLength)
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		var resp struct {
			ID     *int `json:"id"`
			Error  any  `json:"error"`
			Result any  `json:"result"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return err
		}
		if resp.ID == nil {
			continue // notification
		}
		if *resp.ID != wantID {
			continue
		}
		if resp.Error != nil {
			return fmt.Errorf("response %d error: %v", wantID, resp.Error)
		}
		return nil
	}
}

// TestStdioProcessExitsAfterExit guards the real-stdio exit path: the server
// must terminate promptly after exit even though stdin remains open.
func TestStdioProcessExitsAfterExit(t *testing.T) {
	bin := buildSpikeBinary(t)
	cmd := exec.Command(bin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout = stdoutW
	var stderr lockedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = stdoutW.Close()
	defer stdoutR.Close()
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	defer func() {
		_ = stdin.Close()
		select {
		case <-waitCh:
		default:
			_ = cmd.Process.Kill()
		}
	}()

	reader := bufio.NewReader(stdoutR)
	if err := writeRawMessage(stdin, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"capabilities": map[string]any{}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := readRawResponse(reader, 1); err != nil {
		t.Fatalf("initialize response: %v (stderr: %s)", err, stderr.String())
	}
	if err := writeRawMessage(stdin, map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}}); err != nil {
		t.Fatal(err)
	}
	if err := writeRawMessage(stdin, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "shutdown", "params": nil}); err != nil {
		t.Fatal(err)
	}
	if err := readRawResponse(reader, 2); err != nil {
		t.Fatalf("shutdown response: %v (stderr: %s)", err, stderr.String())
	}
	if err := writeRawMessage(stdin, map[string]any{"jsonrpc": "2.0", "method": "exit", "params": nil}); err != nil {
		t.Fatal(err)
	}

	// Deliberately keep stdin open while waiting for the server process to exit.
	select {
	case err := <-waitCh:
		if err != nil {
			t.Fatalf("server process exit status: %v (want exit code 0; stderr: %s)", err, stderr.String())
		}
	case <-time.After(3 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("server did not exit after exit notification while stdin stayed open (stderr: %s)", stderr.String())
	}

	// Logging must go to stderr only; stdout must contain only framed responses.
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("reading remaining stdout: %v", err)
	}
	if len(rest) != 0 {
		t.Fatalf("unexpected extra stdout data after responses: %q", rest)
	}
	logs := stderr.String()
	if !strings.Contains(logs, "lsp-hello:") || !strings.Contains(logs, "exit code=0") {
		t.Fatalf("expected server logs on stderr, got: %q", logs)
	}
}
