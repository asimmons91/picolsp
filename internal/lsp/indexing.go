package lsp

import (
	"context"
	"fmt"
	"time"

	"go.lsp.dev/protocol"

	"github.com/asimmons91/picolsp/internal/workspace"
)

// WatchDebounce is the coalescing window for workspace/didChangeWatchedFiles.
const WatchDebounce = 150 * time.Millisecond

// IndexProgressToken is the single shared $/progress token for indexing.
const IndexProgressToken = "picolsp/index"

type watchTimer interface {
	Stop() bool
}

type watchClock interface {
	AfterFunc(time.Duration, func()) watchTimer
}

type realWatchClock struct{}

type realWatchTimer struct{ *time.Timer }

func (realWatchClock) AfterFunc(d time.Duration, f func()) watchTimer {
	return realWatchTimer{Timer: time.AfterFunc(d, f)}
}

func (t realWatchTimer) Stop() bool { return t.Timer.Stop() }

func (s *Server) setSessionContext(ctx context.Context) {
	if ctx == nil {
		return
	}
	s.mu.Lock()
	if s.sessCtx == nil {
		derived, cancel := context.WithCancel(context.WithoutCancel(ctx))
		s.sessCtx = derived
		s.sessCancel = cancel
	}
	s.mu.Unlock()
}

func (s *Server) sessionContext() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessCtx != nil {
		return s.sessCtx
	}
	return context.Background()
}

func (s *Server) snapshotNoWait() *workspace.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

func (s *Server) currentSnapshot(ctx context.Context) *workspace.Snapshot {
	if ctx == nil {
		ctx = context.Background()
	}
	for {
		s.mu.Lock()
		snap := s.snap
		pending := s.indexPending
		ch := s.snapCh
		s.mu.Unlock()
		if !pending && snap != nil {
			return snap
		}
		if !pending && snap == nil {
			s.opMu.Lock()
			s.mu.Lock()
			snap = s.snap
			pending = s.indexPending
			s.mu.Unlock()
			if !pending && snap == nil {
				s.markIndexPending()
				snap = s.wm.Snapshot()
				s.publishSnapshotLockedNoLock(s.sessionContext(), snap)
			}
			s.opMu.Unlock()
			continue
		}
		if ch == nil {
			return snap
		}
		select {
		case <-ch:
			continue
		case <-ctx.Done():
			return snap
		}
	}
}

// WorkDoneProgressCancel cancels the current background indexing pass when the
// shared index token is cancelled.
func (s *Server) WorkDoneProgressCancel(_ context.Context, params *protocol.WorkDoneProgressCancelParams) error {
	if params == nil {
		return nil
	}
	tok, ok := params.Token.(protocol.String)
	if !ok || string(tok) != IndexProgressToken {
		return nil
	}
	s.cancelBackgroundIndex()
	s.mu.Lock()
	s.indexPending = false
	// Cancelling an in-flight scan leaves the previous snapshot stale relative
	// to any config/folder changes that triggered it; force the next request to
	// rebuild synchronously.
	s.snap = nil
	if s.snapCh != nil {
		close(s.snapCh)
	}
	s.snapCh = make(chan struct{})
	s.mu.Unlock()
	return nil
}

func (s *Server) markIndexPending() {
	s.mu.Lock()
	s.indexPending = true
	s.mu.Unlock()
}

func (s *Server) cancelBackgroundIndex() {
	s.indexMu.Lock()
	if s.indexCancel != nil {
		s.indexCancel()
		s.indexCancel = nil
	}
	s.indexMu.Unlock()
}

func (s *Server) cancelSessionWork() {
	s.cancelBackgroundIndex()
	s.mu.Lock()
	cancel := s.sessCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	s.watchMu.Lock()
	if s.watchTimer != nil {
		s.watchTimer.Stop()
		s.watchTimer = nil
	}
	s.watchMu.Unlock()
}

func stringPtr(s string) *string { return &s }

func progressValue(v any) protocol.LSPAny {
	raw, err := protocol.Marshal(v)
	if err != nil {
		return nil
	}
	return protocol.LSPAny(raw)
}

func (s *Server) supportsProgress() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.supportsWorkDoneProgress
}

func (s *Server) beginIndexProgress(ctx, bgCtx context.Context, gen int, client protocol.Client) {
	// Serialize WorkDoneProgressCreate and Begin with progress writes from
	// other generations while keeping cancellation paths lock-free.
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	s.indexMu.Lock()
	current := s.indexGen == gen
	s.indexMu.Unlock()
	if !current {
		return
	}
	_ = client.WorkDoneProgressCreate(bgCtx, &protocol.WorkDoneProgressCreateParams{
		Token: protocol.String(IndexProgressToken),
	})
	s.indexMu.Lock()
	current = s.indexGen == gen
	s.indexMu.Unlock()
	if !current {
		return
	}
	cancellable := true
	params := &protocol.ProgressParams{
		Token: protocol.String(IndexProgressToken),
		Value: progressValue(protocol.WorkDoneProgressBegin{
			Kind: "begin", Title: "Indexing PICO-8 workspace",
			Cancellable: &cancellable, Message: stringPtr("starting"),
		}),
	}
	_ = client.Progress(ctx, params)
}

func (s *Server) sendIndexProgress(ctx context.Context, gen int, value any) {
	client, ok := protocol.ClientFromContext(ctx)
	if !ok || client == nil {
		return
	}
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	s.indexMu.Lock()
	current := s.indexGen == gen
	s.indexMu.Unlock()
	if !current {
		return
	}
	params := &protocol.ProgressParams{
		Token: protocol.String(IndexProgressToken),
		Value: progressValue(value),
	}
	_ = client.Progress(ctx, params)
}

func (s *Server) startBackgroundIndex(handlerCtx context.Context, after func(context.Context)) {
	if handlerCtx != nil {
		s.setSessionContext(handlerCtx)
	}
	ctx := s.sessionContext()
	s.indexMu.Lock()
	s.indexGen++
	gen := s.indexGen
	if s.indexCancel != nil {
		s.indexCancel()
	}
	bgCtx, cancel := context.WithCancel(ctx)
	s.indexCancel = cancel
	s.indexMu.Unlock()
	s.markIndexPending()
	reportProgress := s.supportsProgress()
	var client protocol.Client
	if reportProgress {
		client, _ = protocol.ClientFromContext(ctx)
	}
	if reportProgress && client != nil {
		s.beginIndexProgress(ctx, bgCtx, gen, client)
	}
	go func() {
		defer cancel()
		snap, err := s.wm.SnapshotWithProgress(bgCtx, func(done, total int) {
			if !reportProgress || client == nil || bgCtx.Err() != nil {
				return
			}
			s.sendIndexProgress(ctx, gen, protocol.WorkDoneProgressReport{
				Kind: "report", Message: stringPtr(fmt.Sprintf("%d/%d units", done, total)),
			})
		})
		if err != nil || bgCtx.Err() != nil || ctx.Err() != nil {
			if reportProgress && client != nil {
				s.sendIndexProgress(ctx, gen, protocol.WorkDoneProgressEnd{
					Kind: "end", Message: stringPtr("indexing cancelled"),
				})
			}
			return
		}
		if reportProgress && client != nil {
			s.sendIndexProgress(ctx, gen, protocol.WorkDoneProgressEnd{
				Kind: "end", Message: stringPtr("workspace indexed"),
			})
		}
		s.opMu.Lock()
		s.indexMu.Lock()
		current := s.indexGen == gen
		s.indexMu.Unlock()
		if !current || bgCtx.Err() != nil || ctx.Err() != nil || s.isShutdownRequested() {
			s.opMu.Unlock()
			return
		}
		s.publishSnapshotLockedNoLock(ctx, snap)
		if after != nil {
			after(ctx)
		}
		s.opMu.Unlock()
	}()
}

func (s *Server) scheduleWatchedFiles(ctx context.Context, events []protocol.FileEvent) {
	if len(events) == 0 {
		return
	}
	if ctx != nil {
		s.setSessionContext(ctx)
	}
	s.watchMu.Lock()
	s.pendingWatch = append(s.pendingWatch, events...)
	if s.watchTimer != nil {
		s.watchTimer.Stop()
	}
	s.watchTimer = s.watchClock.AfterFunc(s.watchDebounce, func() {
		s.flushWatchedAsync()
	})
	s.watchMu.Unlock()
}

func (s *Server) takePendingWatchedLocked() []protocol.FileEvent {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	if s.watchTimer != nil {
		s.watchTimer.Stop()
		s.watchTimer = nil
	}
	events := s.pendingWatch
	s.pendingWatch = nil
	return events
}

func (s *Server) flushPendingWatchedLocked(ctx context.Context) {
	events := s.takePendingWatchedLocked()
	if len(events) == 0 {
		return
	}
	s.processWatchedEventsLocked(ctx, events)
}

func (s *Server) flushWatchedAsync() {
	events := s.takePendingWatchedLocked()
	if len(events) == 0 {
		return
	}
	ctx := s.sessionContext()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.isShutdownRequested() {
		return
	}
	s.processWatchedEventsLocked(ctx, events)
}

func (s *Server) processWatchedEventsLocked(ctx context.Context, events []protocol.FileEvent) {
	configChanged := false
	for _, ev := range events {
		uriStr := string(ev.URI)
		if len(uriStr) >= len(".picolsp.json") && uriStr[len(uriStr)-len(".picolsp.json"):] == ".picolsp.json" {
			configChanged = true
		}
	}
	if configChanged {
		s.pullSettings(ctx)
	}
	s.refreshLockedNoLock(ctx)
	if configChanged {
		s.registerConfigWatcher(ctx)
	}
}
