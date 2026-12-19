package lsp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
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

func newConnection(ctx context.Context, stream jsonrpc2.Stream, srv *Server) (context.Context, jsonrpc2.Conn, protocol.Client) {
	conn := jsonrpc2.NewConn(stream, jsonrpc2.WithCodec(lspCodec{}))
	client := protocol.ClientDispatcher(conn)
	ctx = protocol.WithClient(ctx, client)
	base := protocol.ServerHandler(srv, jsonrpc2.MethodNotFoundHandler)
	handler := func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		var result any
		var err error
		method := req.Method()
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
	conn.Go(ctx, jsonrpc2.AsyncHandler(handler))
	return ctx, conn, client
}

// stdioConn adapts stdin/stdout without closing process streams.
type stdioConn struct {
	r io.Reader
	w io.Writer
}

func (c stdioConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c stdioConn) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c stdioConn) Close() error                { return nil }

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
	_, rpcConn, _ := newConnection(runCtx, stream, srv)
	shutdown := func(code int) int {
		cancel()
		_ = stream.Close()
		return code
	}
	select {
	case code := <-srv.exitCh:
		return shutdown(code)
	case <-rpcConn.Done():
		select {
		case code := <-srv.exitCh:
			return shutdown(code)
		default:
			return shutdown(1)
		}
	case <-stream.errCh:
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

// RunIO serves one LSP session over separate reader/writer streams.
func RunIO(ctx context.Context, r io.Reader, w io.Writer, logger *log.Logger, srv *Server) int {
	return Run(ctx, stdioConn{r: r, w: w}, logger, srv)
}
