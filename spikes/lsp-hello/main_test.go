package main

import (
	"bytes"
	"context"
	"errors"
	"net"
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

func TestStdioLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	var logs lockedBuffer
	serverDone := make(chan int, 1)
	go func() {
		serverDone <- run(ctx, serverConn, &logs)
	}()

	client := &testClient{diagCh: make(chan *protocol.PublishDiagnosticsParams, 1)}
	rpcCtx, conn, srv := protocol.NewClient(ctx, client, jsonrpc2.NewStream(clientConn))
	defer conn.Close()

	// initialize
	initResult, err := srv.Initialize(rpcCtx, &protocol.InitializeParams{})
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

	if err := srv.Initialized(rpcCtx, &protocol.InitializedParams{}); err != nil {
		t.Fatalf("Initialized failed: %v", err)
	}

	// didOpen triggers a publishDiagnostics notification from the server.
	docURI := uri.File(filepath.Join(t.TempDir(), "main.p8"))
	if err := srv.DidOpen(rpcCtx, &protocol.DidOpenTextDocumentParams{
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
	case diags := <-client.diagCh:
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
	lenses, err := srv.CodeLens(rpcCtx, &protocol.CodeLensParams{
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
	sleepCtx, sleepCancel := context.WithTimeout(rpcCtx, 150*time.Millisecond)
	defer sleepCancel()
	var sleepResult any
	start := time.Now()
	err = protocol.Call(sleepCtx, conn, "picolsp/sleep", map[string]any{}, &sleepResult)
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
	waitForLog(t, &logs, "picolsp/sleep cancelled")

	// shutdown + exit yields exit code 0.
	if err := srv.Shutdown(rpcCtx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if err := srv.Exit(rpcCtx); err != nil {
		t.Fatalf("Exit failed: %v", err)
	}

	select {
	case code := <-serverDone:
		if code != 0 {
			t.Fatalf("server exit code = %d, want 0; logs:\n%s", code, logs.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for server exit; logs:\n%s", logs.String())
	}
}
