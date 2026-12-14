package renderer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type hintPage struct {
	mu     sync.Mutex
	hints  []bool
	closed atomic.Bool
}

func (p *hintPage) SetViewport(context.Context, int, int) error { return nil }
func (p *hintPage) Navigate(context.Context, string) error      { return nil }
func (p *hintPage) Eval(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"x":0,"y":0,"w":100,"h":100}`), nil
}
func (p *hintPage) Capture(context.Context, Clip, float64) ([]byte, error) {
	return []byte("png"), nil
}
func (p *hintPage) Close() { p.closed.Store(true) }
func (p *hintPage) SetLowMemory(low bool) {
	p.mu.Lock()
	p.hints = append(p.hints, low)
	p.mu.Unlock()
}

func TestNativePageDefaultsToShortIdleAndMemoryHint(t *testing.T) {
	rBrowser := New("http://127.0.0.1", Opts{})
	if rBrowser.idleDuration != defaultIdleDuration {
		t.Fatalf("Chrome idleDuration = %v, want %v", rBrowser.idleDuration, defaultIdleDuration)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	pg := &hintPage{}
	rNative := New(srv.URL, Opts{
		NewPage: func(context.Context) (Page, error) { return pg, nil },
	})
	if rNative.idleDuration != defaultNativeIdleDuration {
		t.Fatalf("native idleDuration = %v, want %v", rNative.idleDuration, defaultNativeIdleDuration)
	}
	defer rNative.Stop()

	rNative.lowMemoryDelay = 15 * time.Millisecond
	if _, err := rNative.Audit(context.Background(), AuditOpts{ArtboardID: "a1", Width: 100, Height: 100}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pg.mu.Lock()
		n := len(pg.hints)
		last := n > 0 && pg.hints[n-1]
		pg.mu.Unlock()
		if last {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := rNative.Audit(context.Background(), AuditOpts{ArtboardID: "a1", Width: 100, Height: 100}); err != nil {
		t.Fatal(err)
	}
	pg.mu.Lock()
	hints := append([]bool(nil), pg.hints...)
	pg.mu.Unlock()
	if len(hints) < 2 || !hints[0] || hints[1] {
		t.Fatalf("expected [true false ...] memory hint cycle across idle -> active job, got %v", hints)
	}
}

func TestStopDuringConcurrentNewPageClosesPage(t *testing.T) {
	pg := &hintPage{}
	started := make(chan struct{})
	release := make(chan struct{})
	var ctxCancelled atomic.Bool

	r := New("http://127.0.0.1", Opts{
		NewPage: func(ctx context.Context) (Page, error) {
			close(started)
			<-ctx.Done()
			ctxCancelled.Store(true)
			<-release
			// Return a page anyway (simulating a NewPage that finished just as Stop fired)
			// to verify Start closes it rather than leaking it onto r.page.
			return pg, nil
		},
	})

	errCh := make(chan error, 1)
	go func() {
		errCh <- r.Start(context.Background())
	}()

	<-started
	r.Stop()
	close(release)

	err := <-errCh
	if err == nil {
		t.Fatal("expected Start to fail when Stop interrupted NewPage")
	}
	if !ctxCancelled.Load() {
		t.Fatal("expected Stop to cancel in-flight NewPage context")
	}
	if !pg.closed.Load() {
		t.Fatal("expected Start to close late-returned page after concurrent Stop")
	}
	if r.Connected() {
		t.Fatal("expected Connected=false after Stop during NewPage")
	}
}

type blockingPage struct {
	evalStarted chan struct{}
	unblock     chan struct{}
	ignoreCtx   bool
	closed      atomic.Bool
}

func (p *blockingPage) SetViewport(context.Context, int, int) error { return nil }
func (p *blockingPage) Navigate(context.Context, string) error      { return nil }
func (p *blockingPage) Eval(ctx context.Context, _ string) (json.RawMessage, error) {
	select {
	case <-p.evalStarted:
	default:
		close(p.evalStarted)
	}
	if p.ignoreCtx {
		<-p.unblock
		return nil, errors.New("unblocked after close")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.unblock:
		return json.RawMessage(`{"x":0,"y":0,"w":100,"h":100}`), nil
	}
}
func (p *blockingPage) Capture(context.Context, Clip, float64) ([]byte, error) {
	return []byte("png"), nil
}
func (p *blockingPage) Close() {
	if p.closed.CompareAndSwap(false, true) && p.ignoreCtx {
		close(p.unblock)
	}
}

func TestRunUnblocksWhenWaitingContextCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	pg := &blockingPage{evalStarted: make(chan struct{}), unblock: make(chan struct{})}
	r := New(srv.URL, Opts{
		NewPage: func(context.Context) (Page, error) { return pg, nil },
	})
	defer r.Stop()

	job1Done := make(chan error, 1)
	go func() {
		_, err := r.Audit(context.Background(), AuditOpts{ArtboardID: "a1", Width: 100, Height: 100})
		job1Done <- err
	}()
	<-pg.evalStarted

	waitCtx, cancelWait := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancelWait()
	start := time.Now()
	_, err := r.Audit(waitCtx, AuditOpts{ArtboardID: "a2", Width: 100, Height: 100})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second job error = %v, want context.DeadlineExceeded", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("second job blocked too long (%v)", time.Since(start))
	}

	close(pg.unblock)
	if err := <-job1Done; err != nil {
		t.Fatalf("first job failed: %v", err)
	}
}

func TestCancelActivePreemptsWedgedJob(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	var opens atomic.Int32
	pg1 := &blockingPage{evalStarted: make(chan struct{}), unblock: make(chan struct{}), ignoreCtx: true}
	pg2 := &hintPage{}
	r := New(srv.URL, Opts{
		NewPage: func(context.Context) (Page, error) {
			if opens.Add(1) == 1 {
				return pg1, nil
			}
			return pg2, nil
		},
	})
	defer r.Stop()

	job1Done := make(chan error, 1)
	go func() {
		_, err := r.Audit(context.Background(), AuditOpts{ArtboardID: "a1", Width: 100, Height: 100})
		job1Done <- err
	}()
	<-pg1.evalStarted

	// Job 1 ignores ctx cancellation, so CancelActive must reset via Stop() after 40ms and unblock job 2.
	r.CancelActive(40 * time.Millisecond)
	<-job1Done
	if !pg1.closed.Load() {
		t.Fatal("expected wedged page 1 to be closed by CancelActive")
	}

	if _, err := r.Audit(context.Background(), AuditOpts{ArtboardID: "a2", Width: 100, Height: 100}); err != nil {
		t.Fatalf("follow-up job after CancelActive failed: %v", err)
	}
}

type shellPage struct {
	setViewCalls atomic.Int32
	navCalls     atomic.Int32
	evalCalls    atomic.Int32
}

func (p *shellPage) SetViewport(context.Context, int, int) error {
	p.setViewCalls.Add(1)
	return nil
}
func (p *shellPage) Navigate(context.Context, string) error {
	p.navCalls.Add(1)
	return nil
}
func (p *shellPage) Eval(_ context.Context, expr string) (json.RawMessage, error) {
	p.evalCalls.Add(1)
	if strings.Contains(expr, "getBoundingClientRect") {
		return json.RawMessage(`{"x":0,"y":0,"w":100,"h":100}`), nil
	}
	return json.RawMessage("true"), nil
}
func (p *shellPage) Capture(context.Context, Clip, float64) ([]byte, error) { return []byte("png"), nil }
func (p *shellPage) Close()                                                 {}

func TestShellSwapAndViewportDedup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	pg := &shellPage{}
	r := New(srv.URL, Opts{
		NewPage: func(context.Context) (Page, error) { return pg, nil },
	})
	defer r.Stop()

	r.Warm(context.Background())
	if !r.Connected() {
		t.Fatal("expected Warm() to pre-connect renderer page")
	}

	if _, err := r.Screenshot(context.Background(), ScreenshotOpts{ArtboardID: "ab1", Width: 100, Height: 100}); err != nil {
		t.Fatalf("ab1 screenshot: %v", err)
	}
	if _, err := r.Screenshot(context.Background(), ScreenshotOpts{ArtboardID: "ab2", Width: 100, Height: 100}); err != nil {
		t.Fatalf("ab2 screenshot: %v", err)
	}

	if got := pg.navCalls.Load(); got != 1 {
		t.Fatalf("expected 1 Navigate call across 2 same-shell artboards, got %d", got)
	}
	if got := pg.setViewCalls.Load(); got != 1 {
		t.Fatalf("expected 1 SetViewport call for identical 100x100 artboards, got %d", got)
	}
}
