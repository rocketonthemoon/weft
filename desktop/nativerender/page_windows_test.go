//go:build windows

package nativerender

import (
	"bytes"
	"context"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/rocketonthemoon/weft/internal/renderer"
)

func TestWindowsPageMemoryHintAndDataDirCleanup(t *testing.T) {
	pg, _ := openTestPage(t)
	winPg := pg.(*page)
	dataDir := winPg.dataDir
	if dataDir == "" {
		t.Fatal("expected non-empty WebView2 dataDir")
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Fatalf("expected dataDir %q to exist while page is open: %v", dataDir, err)
	}
	browserPID := winPg.browserPID
	if browserPID == 0 {
		t.Fatal("expected non-zero WebView2 browserPID")
	}

	mh, ok := pg.(renderer.MemoryHintPage)
	if !ok {
		t.Fatalf("Windows WebView2 page %T should implement renderer.MemoryHintPage", pg)
	}

	// Lowering then restoring MemoryUsageTargetLevel (ICoreWebView2_19) must not disrupt rendering.
	mh.SetLowMemory(true)
	mh.SetLowMemory(false)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	shot, err := pg.Capture(ctx, renderer.Clip{X: 10, Y: 20, Width: 100, Height: 50}, 1)
	if err != nil {
		t.Fatalf("Capture after SetLowMemory cycle failed: %v", err)
	}
	if img := decodePNG(t, shot); !near(img.At(50, 25), 255, 0, 0) {
		t.Fatalf("captured pixel = %v, want red", img.At(50, 25))
	}

	pg.Close()

	// Verify the WebView2 browser process has exited after Close().
	if proc, err := windows.OpenProcess(windows.SYNCHRONIZE, false, browserPID); err == nil {
		defer windows.CloseHandle(proc)
		if ev, wErr := windows.WaitForSingleObject(proc, 2000); wErr != nil || ev != windows.WAIT_OBJECT_0 {
			t.Fatalf("expected WebView2 browser process pid=%d to exit after Close(), wait=%v err=%v", browserPID, ev, wErr)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	var statErr error
	for {
		_, statErr = os.Stat(dataDir)
		if os.IsNotExist(statErr) || !time.Now().Before(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !os.IsNotExist(statErr) {
		t.Fatalf("expected Close() to remove temp WebView2 profile %q, stat err = %v", dataDir, statErr)
	}
}

func TestWindowsPageViewportCache(t *testing.T) {
	pg, url := openTestPage(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Repeated SetViewport with unchanged size must preserve viewport across Navigate and reset cleanly on PrintPDF.
	if err := pg.SetViewport(ctx, 200, 100); err != nil {
		t.Fatal(err)
	}
	if err := pg.Navigate(ctx, url+"/?v=cache1"); err != nil {
		t.Fatal(err)
	}
	var size [2]int
	evalJSON(t, pg, `[innerWidth, innerHeight]`, &size)
	if size != [2]int{200, 100} {
		t.Fatalf("viewport after cached SetViewport + Navigate = %v, want [200 100]", size)
	}

	if err := pg.SetViewport(ctx, 320, 240); err != nil {
		t.Fatal(err)
	}
	pdfBytes, err := pg.(renderer.PDFPrinter).PrintPDF(ctx)
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("PrintPDF failed: %v", err)
	}
	if err := pg.SetViewport(ctx, 320, 240); err != nil {
		t.Fatal(err)
	}
	evalJSON(t, pg, `[innerWidth, innerHeight]`, &size)
	if size != [2]int{320, 240} {
		t.Fatalf("viewport after PrintPDF + SetViewport(320, 240) = %v, want [320 240]", size)
	}
}
