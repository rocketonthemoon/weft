//go:build windows

package nativerender

import (
	"context"
	"os"
	"testing"
	"time"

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
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("expected Close() to remove temp WebView2 profile %q, stat err = %v", dataDir, err)
	}
}
