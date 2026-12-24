package lsp

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/asimmons91/picolsp/internal/source"
	"github.com/asimmons91/picolsp/internal/workspace"
)

type fakeWatchTimer struct {
	clock   *fakeWatchClock
	fn      func()
	stopped bool
	fired   bool
}

func (t *fakeWatchTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

type fakeWatchClock struct {
	mu     sync.Mutex
	timers []*fakeWatchTimer
	delays []time.Duration
}

func (c *fakeWatchClock) AfterFunc(d time.Duration, f func()) watchTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeWatchTimer{clock: c, fn: f}
	c.timers = append(c.timers, t)
	c.delays = append(c.delays, d)
	return t
}

func (c *fakeWatchClock) fireLatest() bool {
	c.mu.Lock()
	if len(c.timers) == 0 {
		c.mu.Unlock()
		return false
	}
	t := c.timers[len(c.timers)-1]
	if t.stopped || t.fired {
		c.mu.Unlock()
		return false
	}
	t.fired = true
	fn := t.fn
	c.mu.Unlock()
	fn()
	return true
}

func TestWatchDebounceFakeClockCoalescesAndFires(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "game.p8"), testCart("a=1"))
	srv := NewServer(nil)
	srv.wm.SetFolders([]workspace.Folder{{URI: source.FileURI(root), Path: root}})
	srv.refreshLockedNoLock(context.Background())
	if srv.snapshotNoWait() == nil {
		t.Fatal("initial snapshot missing")
	}
	clock := &fakeWatchClock{}
	srv.watchClock = clock
	srv.watchDebounce = WatchDebounce
	if WatchDebounce != 150*time.Millisecond {
		t.Fatalf("WatchDebounce = %v, want 150ms", WatchDebounce)
	}

	newPath := filepath.Join(root, "new.p8")
	writeTestFile(t, newPath, testCart("b=2"))
	newURI := source.FileURI(newPath)
	srv.scheduleWatchedFiles(context.Background(), []protocol.FileEvent{{
		URI: uri.File(newPath), Type: protocol.FileChangeTypeCreated,
	}})
	// A second rapid event resets the timer (trailing debounce).
	srv.scheduleWatchedFiles(context.Background(), []protocol.FileEvent{{
		URI: uri.File(newPath), Type: protocol.FileChangeTypeChanged,
	}})
	clock.mu.Lock()
	nTimers := len(clock.timers)
	first := clock.timers[0]
	delays := append([]time.Duration(nil), clock.delays...)
	clock.mu.Unlock()
	if nTimers != 2 {
		t.Fatalf("timer count = %d, want 2", nTimers)
	}
	for _, d := range delays {
		if d != WatchDebounce {
			t.Fatalf("timer delay = %v, want %v", d, WatchDebounce)
		}
	}
	clock.mu.Lock()
	firstStopped := first.stopped
	clock.mu.Unlock()
	if !firstStopped {
		t.Fatal("first debounce timer was not stopped/reset")
	}
	if got := srv.snapshotNoWait().RootUnits[newURI]; got != nil {
		t.Fatal("watched event applied before debounce fired")
	}
	if !clock.fireLatest() {
		t.Fatal("latest fake timer did not fire")
	}
	if got := srv.snapshotNoWait().RootUnits[newURI]; got == nil {
		t.Fatal("watched event not applied after debounce fired")
	}
	// Stopped timer must not run.
	if clock.fireLatest() {
		t.Fatal("stopped timer fired again")
	}
}

func TestWorkspaceSnapshotProgressAndCancellation(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 4; i++ {
		p := filepath.Join(root, "c"+string(rune('a'+i))+".p8")
		writeTestFile(t, p, testCart("a=1"))
	}
	m := workspace.NewManager()
	m.SetFolders([]workspace.Folder{{Path: root}})
	var last int
	calls := 0
	snap, err := m.SnapshotWithProgress(context.Background(), func(done, total int) {
		calls++
		if total < done {
			t.Fatalf("progress total %d < done %d", total, done)
		}
		if done < last && total == last {
			// total may grow as standalone units are discovered; done is monotonic.
			t.Fatalf("progress regressed done %d -> %d", last, done)
		}
		last = done
	})
	if err != nil || snap == nil {
		t.Fatalf("SnapshotWithProgress = %v, %v", snap, err)
	}
	if calls < 3 || last < 4 {
		t.Fatalf("progress calls=%d last=%d", calls, last)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if snap, err := m.SnapshotWithProgress(ctx, nil); err == nil || snap != nil {
		t.Fatalf("cancelled snapshot = %v, %v; want nil, context.Canceled", snap, err)
	}
}

func TestWorkDoneProgressCancelMarksSnapshotStale(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.p8"), testCart("a=1"))
	srv := NewServer(nil)
	srv.wm.SetFolders([]workspace.Folder{{URI: source.FileURI(root), Path: root}})
	oldSnap := srv.wm.Snapshot()
	if oldSnap == nil {
		t.Fatal("missing initial snapshot")
	}
	bPath := filepath.Join(root, "b.p8")
	writeTestFile(t, bPath, testCart("b=2"))
	srv.mu.Lock()
	srv.snap = oldSnap
	srv.indexPending = true
	srv.mu.Unlock()
	if err := srv.WorkDoneProgressCancel(context.Background(), &protocol.WorkDoneProgressCancelParams{
		Token: protocol.String(IndexProgressToken),
	}); err != nil {
		t.Fatal(err)
	}
	snap := srv.currentSnapshot(context.Background())
	if snap == nil || snap == oldSnap {
		t.Fatalf("cancelled snapshot stayed stale: %p (old %p)", snap, oldSnap)
	}
	if snap.RootUnits[source.FileURI(bPath)] == nil {
		t.Fatalf("rebuilt snapshot missing new cart: %+v", snap.RootUnits)
	}
	if srv.snapshotNoWait() != snap {
		t.Fatal("synchronous rebuild was not published")
	}
}

type blockingProgressClient struct {
	protocol.Client
	entered chan struct{}
	release chan struct{}
}

func (c *blockingProgressClient) Progress(_ context.Context, _ *protocol.ProgressParams) error {
	select {
	case c.entered <- struct{}{}:
	default:
	}
	<-c.release
	return nil
}

func TestCancelBackgroundIndexDoesNotBlockOnProgressWrite(t *testing.T) {
	srv := NewServer(nil)
	client := &blockingProgressClient{entered: make(chan struct{}, 1), release: make(chan struct{})}
	ctx := protocol.WithClient(context.Background(), client)
	srv.setSessionContext(ctx)
	srv.indexMu.Lock()
	srv.indexGen = 1
	cancelCtx, cancel := context.WithCancel(context.Background())
	srv.indexCancel = cancel
	srv.indexMu.Unlock()
	sent := make(chan struct{})
	go func() {
		srv.sendIndexProgress(ctx, 1, protocol.WorkDoneProgressBegin{Kind: "begin"})
		close(sent)
	}()
	select {
	case <-client.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("progress write did not start")
	}
	canceled := make(chan struct{})
	go func() {
		srv.cancelBackgroundIndex()
		close(canceled)
	}()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelBackgroundIndex blocked on an in-flight progress write")
	}
	if cancelCtx.Err() == nil {
		t.Fatal("cancelBackgroundIndex did not cancel the active index")
	}
	close(client.release)
	select {
	case <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("progress write did not return")
	}
}

type orderedProgressClient struct {
	protocol.Client
	events  chan string
	entered chan struct{}
	block   chan struct{}
}

func (c *orderedProgressClient) Progress(_ context.Context, _ *protocol.ProgressParams) error {
	c.events <- "progress"
	if c.block != nil {
		select {
		case c.entered <- struct{}{}:
		default:
		}
		<-c.block
	}
	return nil
}

func (c *orderedProgressClient) WorkDoneProgressCreate(_ context.Context, _ *protocol.WorkDoneProgressCreateParams) error {
	c.events <- "create"
	return nil
}

func TestBeginIndexProgressSerializedWithInflightProgress(t *testing.T) {
	srv := NewServer(nil)
	client := &orderedProgressClient{
		events: make(chan string, 4), entered: make(chan struct{}, 1), block: make(chan struct{}),
	}
	ctx := protocol.WithClient(context.Background(), client)
	srv.indexMu.Lock()
	srv.indexGen = 1
	srv.indexMu.Unlock()
	oldDone := make(chan struct{})
	go func() {
		srv.sendIndexProgress(ctx, 1, protocol.WorkDoneProgressBegin{Kind: "begin", Message: stringPtr("old")})
		close(oldDone)
	}()
	select {
	case <-client.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("old progress write did not start")
	}
	if ev := <-client.events; ev != "progress" {
		t.Fatalf("first event = %q", ev)
	}
	srv.indexMu.Lock()
	srv.indexGen = 2
	srv.indexMu.Unlock()
	newDone := make(chan struct{})
	go func() {
		srv.beginIndexProgress(ctx, ctx, 2, client)
		close(newDone)
	}()
	select {
	case ev := <-client.events:
		t.Fatalf("new progress event %q raced ahead of in-flight progress write", ev)
	case <-time.After(75 * time.Millisecond):
	}
	close(client.block)
	select {
	case <-oldDone:
	case <-time.After(2 * time.Second):
		t.Fatal("old progress write did not return")
	}
	select {
	case <-newDone:
	case <-time.After(2 * time.Second):
		t.Fatal("new begin progress did not finish")
	}
	var got []string
	for {
		select {
		case ev := <-client.events:
			got = append(got, ev)
		default:
			if len(got) != 2 || got[0] != "create" || got[1] != "progress" {
				t.Fatalf("new progress event order = %v, want [create progress]", got)
			}
			return
		}
	}
}

func TestIndexProgressGenerationDropsStaleEnd(t *testing.T) {
	srv := NewServer(nil)
	client := newTestClient()
	ctx := protocol.WithClient(context.Background(), client)
	srv.setSessionContext(ctx)
	srv.indexMu.Lock()
	srv.indexGen = 1
	srv.indexMu.Unlock()
	srv.sendIndexProgress(ctx, 1, protocol.WorkDoneProgressBegin{
		Kind: "begin", Message: stringPtr("old begin"),
	})
	srv.indexMu.Lock()
	srv.indexGen = 2
	srv.indexMu.Unlock()
	srv.sendIndexProgress(ctx, 2, protocol.WorkDoneProgressBegin{
		Kind: "begin", Message: stringPtr("new begin"),
	})
	srv.sendIndexProgress(ctx, 1, protocol.WorkDoneProgressEnd{
		Kind: "end", Message: stringPtr("old end"),
	})
	srv.sendIndexProgress(ctx, 2, protocol.WorkDoneProgressEnd{
		Kind: "end", Message: stringPtr("new end"),
	})
	var got []string
	for {
		select {
		case p := <-client.progressCh:
			var head struct {
				Kind    string `json:"kind"`
				Message string `json:"message"`
			}
			if err := protocol.Unmarshal(p.Value, &head); err != nil {
				t.Fatalf("decode progress %s: %v", p.Value, err)
			}
			got = append(got, head.Kind+":"+head.Message)
		default:
			if len(got) == 0 {
				// progress calls are synchronous through the test client
				t.Fatal("no progress messages sent")
			}
			goto done
		}
	}
done:
	want := []string{"begin:old begin", "begin:new begin", "end:new end"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("progress sequence = %v, want %v", got, want)
	}
}
