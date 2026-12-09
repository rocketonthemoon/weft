package renderer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
