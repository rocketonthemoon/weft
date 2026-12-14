package renderer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestNormalizeEvenVideoDims(t *testing.T) {
	w, h := normalizeEvenVideoDims(391, 845, 1, 1920)
	if w%2 != 0 || h%2 != 0 {
		t.Fatalf("expected even dimensions, got %dx%d", w, h)
	}
	if w != 390 || h != 844 {
		t.Fatalf("expected 390x844, got %dx%d", w, h)
	}

	w2, h2 := normalizeEvenVideoDims(1440, 900, 2, 1920)
	if w2 != 1920 || h2 != 1200 {
		t.Fatalf("expected capped 1920x1200 at 2x, got %dx%d", w2, h2)
	}
}

func TestResolveAutoDurationSec(t *testing.T) {
	if got := resolveAutoDurationSec(0, 0, true, true); got != 3.0 {
		t.Fatalf("single fallback = %v, want 3.0", got)
	}
	if got := resolveAutoDurationSec(0, 0, false, true); got != 2.0 {
		t.Fatalf("slide fallback = %v, want 2.0", got)
	}
	if got := resolveAutoDurationSec(0, 900, true, true); got != 1.8 {
		t.Fatalf("loop-aligned 900ms = %v, want 1.8", got)
	}
	if got := resolveAutoDurationSec(25000, 0, true, false); got != 10.0 {
		t.Fatalf("clamped max = %v, want 10.0", got)
	}
}

func TestRendererVideoAnimationEndToEnd(t *testing.T) {
	chrome := findChromeBinary()
	if chrome == "" {
		t.Skip("no CHROME_PATH or system Chromium binary installed")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><style>
			@keyframes slideBox {
				0% { transform: translateX(0px); background: #6366f1; }
				100% { transform: translateX(120px); background: #22d3ee; }
			}
			.box { width: 80px; height: 80px; animation: slideBox 1s linear infinite; }
		</style></head><body style="margin:0;background:#0b0e14">
			<div data-layer="ab1" style="box-sizing:border-box;width:320px;height:180px;display:flex;align-items:center;padding:20px;">
				<div class="box"></div>
			</div>
		</body></html>`)
	}))
	defer srv.Close()

	ren := New(srv.URL, Opts{ChromePath: chrome})
	defer ren.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	t0 := time.Now()
	var progressCalls int
	res, err := ren.Video(ctx, VideoOpts{
		Frames: []VideoFrameSpec{{ArtboardID: "ab1", Width: 320, Height: 180}},
		FPS:    15,
		Loop:   true,
		Progress: func(done, total int) {
			progressCalls++
		},
	})
	t.Logf("Renderer.Video (15f @ 15fps): %v", time.Since(t0))
	if err != nil {
		t.Fatalf("Renderer.Video failed: %v", err)
	}
	if res.Width != 320 || res.Height != 180 {
		t.Fatalf("unexpected video dimensions %dx%d", res.Width, res.Height)
	}
	if res.FrameCount != 15 {
		t.Fatalf("expected 15 frames for 1s @ 15fps auto-detected loop, got %d", res.FrameCount)
	}
	if progressCalls < 15 {
		t.Fatalf("expected progress callbacks, got %d", progressCalls)
	}
	if !bytes.Contains(res.WebM[:48], []byte("webm")) {
		t.Fatalf("output missing webm header")
	}

	// Verify static + 60fps periodic loop cache reuse renders a 2s (120f) clip rapidly.
	t1 := time.Now()
	reel, err := ren.Video(ctx, VideoOpts{
		Frames: []VideoFrameSpec{
			{ArtboardID: "ab1", Width: 320, Height: 180},
		},
		FPS:         60,
		DurationSec: 2.0,
		Loop:        true,
	})
	t.Logf("Renderer.Video (2s=120f @ 60fps loop-cached): %v", time.Since(t1))
	if err != nil {
		t.Fatalf("loop-cached Renderer.Video failed: %v", err)
	}
	if reel.FrameCount != 120 {
		t.Fatalf("expected 120 frames for 2s @ 60fps, got %d", reel.FrameCount)
	}
	if !bytes.Contains(reel.WebM[:48], []byte("webm")) {
		t.Fatalf("loop reel missing webm header")
	}

	// Verify multi-segment combined reel reuses one persistent VideoEncoder + shell swap cleanly.
	t2 := time.Now()
	multiReel, err := ren.Video(ctx, VideoOpts{
		Frames: []VideoFrameSpec{
			{ArtboardID: "ab1", Width: 320, Height: 180},
			{ArtboardID: "ab1", NodeID: "ab1", Width: 320, Height: 180},
		},
		FPS:         30,
		DurationSec: 1.5,
		Loop:        true,
	})
	t.Logf("Renderer.Video (2-segment 90f @ 30fps persistent encoder): %v", time.Since(t2))
	if err != nil {
		t.Fatalf("multi-segment Renderer.Video failed: %v", err)
	}
	if multiReel.FrameCount != 90 {
		t.Fatalf("expected 90 frames across 2x1.5s @ 30fps segments, got %d", multiReel.FrameCount)
	}
	if !bytes.Contains(multiReel.WebM[:48], []byte("webm")) {
		t.Fatalf("multi-segment reel missing webm header")
	}
}

func findChromeBinary() string {
	for _, p := range DefaultCandidates(os.Getenv("CHROME_PATH")) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
