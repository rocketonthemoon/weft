package renderer

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCombineLoops(t *testing.T) {
	for _, c := range []struct {
		name    string
		periods []float64
		delay   float64
		cycle   float64
		repeats bool
	}{
		{"none", nil, 0, 0, false},
		{"one", []float64{900}, 0, 900, true},
		{"different periods meet at their common multiple", []float64{1000, 1500}, 0, 3000, true},
		{"one inside the other", []float64{6000, 12000}, 0, 12000, true},
		{"no common period in reach", []float64{7000, 9000}, 0, 9000, false},
		{"start delay is shown once, not every cycle", []float64{1000}, 500, 1500, false},
		{"equal fractional periods", []float64{333.3, 333.3}, 0, 333.3, true},
		{"mixed fractional periods", []float64{333.3, 1000}, 0, 1000, false},
	} {
		if cycle, repeats := combineLoops(c.periods, c.delay); cycle != c.cycle || repeats != c.repeats {
			t.Errorf("%s: combineLoops = (%v, %v), want (%v, %v)", c.name, cycle, repeats, c.cycle, c.repeats)
		}
	}
}

// boxLeft is the x position of the first white pixel in the row through the middle of img.
func boxLeft(img image.Image) int {
	b := img.Bounds()
	for x := b.Min.X; x < b.Max.X; x++ {
		if color.GrayModel.Convert(img.At(x, b.Dy()/2)).(color.Gray).Y > 128 {
			return x
		}
	}
	return -1
}

func TestVideoPlaysAlternateLoopsBackwards(t *testing.T) {
	chrome := findChromeBinary()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if chrome == "" || err != nil {
		t.Skip("needs Chrome and ffmpeg")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><html><head><style>
			@keyframes slide { from { transform: translateX(0) } to { transform: translateX(200px) } }
			.box { width: 40px; height: 100px; background: #fff; animation: slide 1s linear infinite alternate; }
		</style></head><body style="margin:0;background:#000"><div data-layer="ab1" style="width:320px;height:100px;background:#000"><div class="box"></div></div></body></html>`)
	}))
	defer srv.Close()
	ren := New(srv.URL, Opts{ChromePath: chrome})
	defer ren.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	// 4s: the second half is made of repeated frames.
	res, err := ren.Video(ctx, VideoOpts{Frames: []VideoFrameSpec{{ArtboardID: "ab1", Width: 320, Height: 100}}, FPS: 20, DurationSec: 4, Loop: true})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "v.webm")
	if err := os.WriteFile(file, res.WebM, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-i", file, "-vsync", "passthrough", filepath.Join(dir, "%03d.png")).CombinedOutput(); err != nil {
		t.Fatalf("decode: %v %s", err, out)
	}
	for frame, want := range map[int]int{0: 0, 10: 100, 19: 190, 30: 100, 39: 10, 50: 100, 59: 190, 70: 100} {
		f, err := os.Open(filepath.Join(dir, fmt.Sprintf("%03d.png", frame+1)))
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := boxLeft(img); got < want-6 || got > want+6 {
			t.Errorf("frame %d: box at x=%d, want about %d", frame, got, want)
		}
	}
}

func TestFFmpegReadsTheFramesThePageReturns(t *testing.T) {
	pngPage, jpegPage := &Renderer{page: &hintPage{}}, &Renderer{}
	if got := pngPage.videoFrameCodec(); got != "png" {
		t.Fatalf("page without CaptureJPEG: codec %q, want png", got)
	}
	if got := jpegPage.videoFrameCodec(); got != "mjpeg" {
		t.Fatalf("headless Chrome: codec %q, want mjpeg", got)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("needs ffmpeg")
	}
	var frames bytes.Buffer
	for range 5 {
		if err := png.Encode(&frames, image.NewRGBA(image.Rect(0, 0, 64, 64))); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "o.webm")
	cmd := exec.Command(ffmpeg, ffmpegVideoArgs("png", 15, "scale=64:64", out)...)
	cmd.Stdin = &frames
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg with PNG frames: %v\n%s", err, msg)
	}
}

func TestCancelOwnedLeavesOtherJobsAlone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	pg := &blockingPage{evalStarted: make(chan struct{}), unblock: make(chan struct{})}
	r := New(srv.URL, Opts{NewPage: func(context.Context) (Page, error) { return pg, nil }})
	defer r.Stop()

	mine, other := new(int), new(int)
	done := make(chan error, 1)
	go func() {
		_, err := r.Audit(WithOwner(context.Background(), mine), AuditOpts{ArtboardID: "a1", Width: 100, Height: 100})
		done <- err
	}()
	<-pg.evalStarted
	r.CancelOwned(other, 20*time.Millisecond)
	r.CancelOwned(nil, 20*time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("someone else's cancel ended the job: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	r.CancelOwned(mine, time.Second)
	if err := <-done; err == nil {
		t.Fatal("the owner's cancel did not end the job")
	}
}

// Slow (10s or more without a GPU), so only on request: WEFT_LONG_VIDEO=1.
func TestLongFullHDVideo(t *testing.T) {
	chrome := findChromeBinary()
	if os.Getenv("WEFT_LONG_VIDEO") == "" || chrome == "" {
		t.Skip("set WEFT_LONG_VIDEO=1 (needs Chrome)")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<!doctype html><body style="margin:0"><div data-layer="ab1" style="width:1920px;height:1080px;background:linear-gradient(#123,#9cf);font-size:90px">Long clip</div></body>`)
	}))
	defer srv.Close()
	ren := New(srv.URL, Opts{ChromePath: chrome})
	defer ren.Stop()
	res, err := ren.Video(context.Background(), VideoOpts{Frames: []VideoFrameSpec{{ArtboardID: "ab1", Width: 1920, Height: 1080}}, FPS: 30, DurationSec: 30})
	if err != nil {
		t.Fatal(err)
	}
	if res.FrameCount != 900 {
		t.Fatalf("frames = %d, want 900", res.FrameCount)
	}
}
