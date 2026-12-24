package lsp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
)

type lspCodec struct{}

func (lspCodec) Marshal(v any) ([]byte, error) {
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

func (lspCodec) Unmarshal(data []byte, v any) error {
	if p, ok := v.(*jsonrpc2.RawMessage); ok {
		b := make(jsonrpc2.RawMessage, len(data))
		copy(b, data)
		*p = b
		return nil
	}
	return protocol.Unmarshal(data, v)
}

type readErrorStream struct {
	jsonrpc2.Stream
	errCh  chan struct{}
	closed bool
}

func newReadErrorStream(stream jsonrpc2.Stream) *readErrorStream {
	return &readErrorStream{Stream: stream, errCh: make(chan struct{})}
}

// rawFrameStream mirrors jsonrpc2's raw frame extension.
type rawFrameStream interface {
	ReadFrame(ctx context.Context) ([]byte, int64, error)
	WriteFrame(ctx context.Context, data []byte) (int64, error)
}

func (s *readErrorStream) signal() {
	if !s.closed {
		s.closed = true
		close(s.errCh)
	}
}

func (s *readErrorStream) Read(ctx context.Context) (jsonrpc2.Message, int64, error) {
	msg, n, err := s.Stream.Read(ctx)
	if err != nil {
		s.signal()
	}
	return msg, n, err
}

func (s *readErrorStream) ReadFrame(ctx context.Context) ([]byte, int64, error) {
	fs, ok := s.Stream.(rawFrameStream)
	if !ok {
		s.signal()
		return nil, 0, fmt.Errorf("stream does not support raw frames")
	}
	body, n, err := fs.ReadFrame(ctx)
	if err != nil {
		s.signal()
		return nil, 0, err
	}
	if err := validateFrame(body); err != nil {
		s.signal()
		return nil, 0, err
	}
	return body, n, nil
}

func (s *readErrorStream) WriteFrame(ctx context.Context, data []byte) (int64, error) {
	fs, ok := s.Stream.(rawFrameStream)
	if !ok {
		return 0, fmt.Errorf("stream does not support raw frames")
	}
	return fs.WriteFrame(ctx, data)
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

var standardMethods = func() map[string]struct{} {
	methods := make(map[string]struct{}, len(protocol.Methods))
	for _, info := range protocol.Methods {
		methods[info.Method] = struct{}{}
	}
	return methods
}()

// orderedHandler processes incoming LSP messages in wire order while still
// releasing jsonrpc2's read loop so handlers can issue client requests
// (workspace/configuration, refresh, etc.) without deadlocking.
type orderedHandler struct {
	handler     jsonrpc2.Handler
	done        <-chan struct{}
	wake        chan struct{}
	mu          sync.Mutex
	queue       []*orderedJob
	processing  bool
	idleWaiters []chan struct{}
}

type orderedJob struct {
	ctx    context.Context
	req    *jsonrpc2.Request
	result any
	err    error
	done   chan struct{}
}

func newOrderedHandler(handler jsonrpc2.Handler, done <-chan struct{}) *orderedHandler {
	o := &orderedHandler{handler: handler, done: done, wake: make(chan struct{}, 1)}
	go o.loop()
	return o
}

func (o *orderedHandler) signalIdleLocked() {
	if len(o.queue) != 0 || o.processing {
		return
	}
	for _, ch := range o.idleWaiters {
		close(ch)
	}
	o.idleWaiters = nil
}

func (o *orderedHandler) finishCanceled() {
	o.mu.Lock()
	pending := o.queue
	o.queue = nil
	o.processing = false
	o.signalIdleLocked()
	o.mu.Unlock()
	for _, job := range pending {
		job.err = context.Canceled
		close(job.done)
	}
}

func (o *orderedHandler) loop() {
	for {
		select {
		case <-o.wake:
			for {
				select {
				case <-o.done:
					o.finishCanceled()
					return
				default:
				}
				o.mu.Lock()
				if len(o.queue) == 0 {
					o.processing = false
					o.signalIdleLocked()
					o.mu.Unlock()
					break
				}
				job := o.queue[0]
				o.queue[0] = nil
				o.queue = o.queue[1:]
				o.processing = true
				o.mu.Unlock()
				job.result, job.err = o.handler(job.ctx, job.req)
				close(job.done)
				o.mu.Lock()
				o.processing = false
				o.signalIdleLocked()
				o.mu.Unlock()
			}
		case <-o.done:
			o.finishCanceled()
			return
		}
	}
}

// waitIdle blocks until the queue has been fully processed and no handler is
// running, or ctx is done. Used after EOF to let a queued exit notification
// deliver its exit code without relying on a wall-clock timeout.
func (o *orderedHandler) waitIdle(ctx context.Context) bool {
	for {
		o.mu.Lock()
		if len(o.queue) == 0 && !o.processing {
			o.mu.Unlock()
			return true
		}
		ch := make(chan struct{})
		o.idleWaiters = append(o.idleWaiters, ch)
		o.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return false
		}
	}
}

func (o *orderedHandler) Handle(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	// Runs inline on the jsonrpc2 read goroutine: enqueue before releasing the
	// loop so arrival order is preserved. Clone the borrowed request first.
	job := &orderedJob{ctx: ctx, req: req.Clone(), done: make(chan struct{})}
	o.mu.Lock()
	o.queue = append(o.queue, job)
	o.mu.Unlock()
	jsonrpc2.Async(ctx)
	select {
	case o.wake <- struct{}{}:
	default:
	}
	select {
	case <-job.done:
		return job.result, job.err
	case <-o.done:
		return nil, context.Canceled
	}
}

type sessionConnKey struct{}

func withSessionConn(ctx context.Context, conn jsonrpc2.Conn) context.Context {
	return context.WithValue(ctx, sessionConnKey{}, conn)
}

func sessionConnFromContext(ctx context.Context) jsonrpc2.Conn {
	if ctx == nil {
		return nil
	}
	conn, _ := ctx.Value(sessionConnKey{}).(jsonrpc2.Conn)
	return conn
}

func newConnection(ctx context.Context, stream jsonrpc2.Stream, srv *Server) (context.Context, jsonrpc2.Conn, protocol.Client, *orderedHandler) {
	conn := jsonrpc2.NewConn(stream, jsonrpc2.WithCodec(lspCodec{}))
	client := protocol.ClientDispatcher(conn)
	ctx = protocol.WithClient(ctx, client)
	ctx = withSessionConn(ctx, conn)
	base := protocol.ServerHandler(srv, jsonrpc2.MethodNotFoundHandler)
	handler := func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		var result any
		var err error
		method := req.Method()
		if srv.isShutdownRequested() && method != protocol.MethodExit {
			if req.IsCall() {
				return nil, jsonrpc2.ErrInvalidRequest
			}
			return nil, nil
		}
		if req.Params() == nil {
			if method == protocol.MethodInitialized {
				err = srv.Initialized(ctx, &protocol.InitializedParams{})
			} else if _, standard := standardMethods[method]; standard {
				result, err = base(ctx, req)
			} else {
				result, err = srv.Request(ctx, method, nil)
			}
		} else {
			result, err = base(ctx, req)
		}
		if err != nil && errors.Is(err, jsonrpc2.ErrParse) {
			// Standard LSP handlers report parameter decode failures as parse
			// errors; LSP requires InvalidParams for malformed request params.
			err = jsonrpc2.ErrInvalidParams
		}
		if !req.IsCall() {
			return nil, nil
		}
		return result, err
	}
	order := newOrderedHandler(handler, ctx.Done())
	conn.Go(ctx, order.Handle)
	return ctx, conn, client, order
}

// stdioConn adapts stdin/stdout without closing process streams, while still
// allowing Close to interrupt a blocked stdout write so shutdown can complete.
type stdioConn struct {
	r         io.Reader
	w         io.Writer
	closeOnce sync.Once
	closed    chan struct{}
}

func newStdioConn(r io.Reader, w io.Writer) *stdioConn {
	return &stdioConn{r: r, w: w, closed: make(chan struct{})}
}

func (c *stdioConn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (c *stdioConn) Write(p []byte) (int, error) {
	select {
	case <-c.closed:
		return 0, io.ErrClosedPipe
	default:
	}
	type writeResult struct {
		n   int
		err error
	}
	done := make(chan writeResult, 1)
	go func() {
		n, err := c.w.Write(p)
		done <- writeResult{n: n, err: err}
	}()
	select {
	case res := <-done:
		return res.n, res.err
	case <-c.closed:
		return 0, io.ErrClosedPipe
	}
}

func (c *stdioConn) Close() error {
	c.closeOnce.Do(func() { close(c.closed) })
	return nil
}

// Run serves one LSP session over conn until exit/EOF and returns the exit code.
func Run(ctx context.Context, conn io.ReadWriteCloser, logger *log.Logger, srv *Server) int {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	if srv == nil {
		srv = NewServer(logger)
	}
	srv.logger = logger
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream := newReadErrorStream(jsonrpc2.NewStream(conn))
	_, rpcConn, _, order := newConnection(runCtx, stream, srv)
	shutdown := func(code int) int {
		srv.cancelSessionWork()
		cancel()
		_ = stream.Close()
		return code
	}
	awaitExit := func() int {
		// Give already-read messages (including a queued exit notification and
		// pending responses) a short chance to drain before closing the stream.
		// If a handler is stalled writing diagnostics, close the stream to
		// interrupt the write, then wait a bounded time for the ordered loop.
		graceCtx, graceCancel := context.WithTimeout(ctx, 150*time.Millisecond)
		idle := order.waitIdle(graceCtx)
		graceCancel()
		if !idle {
			_ = stream.Close()
			waitCtx, waitCancel := context.WithTimeout(ctx, time.Second)
			order.waitIdle(waitCtx)
			waitCancel()
		}
		select {
		case code := <-srv.exitCh:
			return code
		default:
			return 1
		}
	}
	select {
	case code := <-srv.exitCh:
		return shutdown(code)
	case <-rpcConn.Done():
		return shutdown(awaitExit())
	case <-stream.errCh:
		return shutdown(awaitExit())
	case <-runCtx.Done():
		return shutdown(1)
	}
}

// RunIO serves one LSP session over separate reader/writer streams.
func RunIO(ctx context.Context, r io.Reader, w io.Writer, logger *log.Logger, srv *Server) int {
	return Run(ctx, newStdioConn(r, w), logger, srv)
}
