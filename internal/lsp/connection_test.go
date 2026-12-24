package lsp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"testing"
	"time"
)

type gatedWriter struct {
	mu      sync.Mutex
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *gatedWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.release
	return len(p), nil
}

func TestStdioConnCloseUnblocksBlockedWrite(t *testing.T) {
	g := &gatedWriter{started: make(chan struct{}), release: make(chan struct{})}
	c := newStdioConn(os.Stdin, g)
	defer func() { close(g.release) }()
	errCh := make(chan error, 1)
	go func() {
		_, err := c.Write([]byte("blocked"))
		errCh <- err
	}()
	select {
	case <-g.started:
	case <-time.After(time.Second):
		t.Fatal("write did not start")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errCh:
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("write error = %v, want io.ErrClosedPipe", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not unblock stdioConn.Write")
	}
}

func TestRunIOReturnsWhenStdoutWriterStalls(t *testing.T) {
	var input bytes.Buffer
	req := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"processId":null,"capabilities":{}}}`
	fmt.Fprintf(&input, "Content-Length: %d\r\n\r\n%s", len(req), req)
	g := &gatedWriter{started: make(chan struct{}), release: make(chan struct{})}
	defer func() { close(g.release) }()
	done := make(chan int, 1)
	go func() {
		done <- RunIO(context.Background(), &input, g, log.New(io.Discard, "", 0), NewServer(nil))
	}()
	select {
	case code := <-done:
		if code != 1 {
			t.Fatalf("exit code = %d, want 1 on EOF", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunIO hung with stalled stdout writer")
	}
}

func TestRunTeardownCancelsSessionBackgroundWork(t *testing.T) {
	var input bytes.Buffer
	writeFrame := func(msg string) {
		fmt.Fprintf(&input, "Content-Length: %d\r\n\r\n%s", len(msg), msg)
	}
	writeFrame(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"processId":null,"capabilities":{}}}`)
	writeFrame(`{"jsonrpc":"2.0","method":"initialized","params":{}}`)
	srv := NewServer(nil)
	code := RunIO(context.Background(), &input, io.Discard, log.New(io.Discard, "", 0), srv)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 on EOF", code)
	}
	srv.mu.Lock()
	sess := srv.sessCtx
	srv.mu.Unlock()
	if sess == nil {
		t.Fatal("session context was never initialized")
	}
	if sess.Err() == nil {
		t.Fatal("Run teardown did not cancel session context")
	}
	srv.indexMu.Lock()
	cancel := srv.indexCancel
	srv.indexMu.Unlock()
	if cancel != nil {
		t.Fatal("Run teardown did not cancel background index")
	}
}
