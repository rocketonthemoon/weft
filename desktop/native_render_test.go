package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rocketonthemoon/weft/desktop/nativerender"
)

// Native render pages live on the UI thread, which must be the main one: run the tests beside its loop.
func init() { runtime.LockOSThread() }

func TestMain(m *testing.M) { os.Exit(nativerender.RunLoop(m.Run)) }

type mcpContent struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

func mcpTool(t *testing.T, url, name string, args map[string]any) []mcpContent {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "data: ") {
			raw = []byte(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	var out struct {
		Result struct {
			Content []mcpContent `json:"content"`
			IsError bool         `json:"isError"`
		} `json:"result"`
		Error *struct{ Message string } `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s: %v in %s", name, err, raw)
	}
	if out.Error != nil || out.Result.IsError {
		t.Fatalf("%s failed: %s", name, raw)
	}
	return out.Result.Content
}

func TestScreenshotsRenderInBuiltInEngine(t *testing.T) {
	skip := func(why string) {
		if os.Getenv("WEFT_REQUIRE_NATIVE_RENDERER") != "" {
			t.Fatal(why + ", but WEFT_REQUIRE_NATIVE_RENDERER is set")
		}
		t.Skip(why)
	}
	if !useNativeRenderer() {
		skip("no built-in web engine renderer here")
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		skip("no display (run under xvfb-run)")
	}
	t.Setenv("CHROME_PATH", filepath.Join(t.TempDir(), "no-chrome")) // nothing to fall back to
	d := NewDesktopApp(fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>weft</title>")}})
	portZero := 0
	if err := d.InitWithOptions(BackendOptions{
		DataDir:       t.TempDir(),
		SettingsPath:  filepath.Join(t.TempDir(), "desktop-settings.json"),
		PreferredPort: &portZero,
	}); err != nil {
		t.Fatalf("InitWithOptions: %v", err)
	}
	t.Cleanup(func() { d.Shutdown(t.Context()) })
	mcpURL := d.GetServerInfo().MCPURL

	var ab struct{ ID string }
	if err := json.Unmarshal([]byte(mcpTool(t, mcpURL, "create_artboard", map[string]any{"name": "Native", "width": 300, "height": 200})[0].Text), &ab); err != nil {
		t.Fatal(err)
	}
	mcpTool(t, mcpURL, "write_html", map[string]any{"parentId": ab.ID, "html": `<div data-name="Box" style="position:absolute;left:20px;top:30px;width:120px;height:60px;background:#ff0000"></div><button data-name="Tiny" style="position:absolute;left:200px;top:150px;width:24px;height:24px">x</button>`})

	content := mcpTool(t, mcpURL, "get_screenshot", map[string]any{"nodeIds": []string{ab.ID}})
	var shot []byte
	for _, c := range content {
		if c.Type == "image" {
			shot, _ = base64.StdEncoding.DecodeString(c.Data)
		}
	}
	if shot == nil {
		t.Fatalf("no image in get_screenshot result: %+v", content)
	}
	img, err := png.Decode(bytes.NewReader(shot))
	if err != nil {
		t.Fatalf("screenshot is not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 300 || b.Dy() != 200 {
		t.Fatalf("screenshot is %v, want the 300×200 artboard", b)
	}
	if r, g, b, _ := img.At(80, 60).RGBA(); r>>8 < 230 || g>>8 > 30 || b>>8 > 30 {
		t.Fatalf("pixel inside the red box = %d,%d,%d", r>>8, g>>8, b>>8)
	}

	var audit struct {
		Summary map[string]int `json:"summary"`
	}
	if err := json.Unmarshal([]byte(mcpTool(t, mcpURL, "audit_artboard", map[string]any{"nodeIds": []string{ab.ID}, "checkTapTargets": true})[0].Text), &audit); err != nil {
		t.Fatal(err)
	}
	if audit.Summary["tapTargets"] != 1 {
		t.Fatalf("audit summary = %v, want the 24px button as a tap target", audit.Summary)
	}

	// PDF export prints vector pages, each its artboard's size, through the engine: not the fallback of images.
	var ab2 struct{ ID string }
	if err := json.Unmarshal([]byte(mcpTool(t, mcpURL, "create_artboard", map[string]any{"name": "Wide", "width": 640, "height": 120, "x": 400})[0].Text), &ab2); err != nil {
		t.Fatal(err)
	}
	mcpTool(t, mcpURL, "write_html", map[string]any{"parentId": ab2.ID, "html": `<p data-name="Words" style="margin:20px;font:24px sans-serif">Printed words</p>`})
	resp, err := http.Get(d.GetServerInfo().PublicURL + "/api/export/pdf?ids=" + ab.ID + "," + ab2.ID)
	if err != nil {
		t.Fatal(err)
	}
	pdf, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("PDF export = %d %.200q", resp.StatusCode, pdf)
	}
	if note := resp.Header.Get("X-Weft-Export-Note"); note != "" {
		t.Fatalf("PDF export fell back to images: %q", note)
	}
	boxes := regexp.MustCompile(`/MediaBox\s*\[\s*([-0-9.]+)\s+([-0-9.]+)\s+([-0-9.]+)\s+([-0-9.]+)\s*\]`).FindAllStringSubmatch(string(pdf), -1)
	// FitPages appends corrected page objects, so the last boxes are the pages' (one per page, in page order).
	if len(boxes) < 2 {
		t.Fatalf("PDF has %d page boxes, want 2", len(boxes))
	}
	for i, want := range [][2]float64{{225, 150}, {480, 90}} {
		b := boxes[len(boxes)-2+i]
		x0, _ := strconv.ParseFloat(b[1], 64)
		y0, _ := strconv.ParseFloat(b[2], 64)
		x1, _ := strconv.ParseFloat(b[3], 64)
		y1, _ := strconv.ParseFloat(b[4], 64)
		if math.Abs(x1-x0-want[0]) > 0.5 || math.Abs(y1-y0-want[1]) > 0.5 {
			t.Errorf("page %d is %g×%g pt, want %g×%g", i+1, x1-x0, y1-y0, want[0], want[1])
		}
	}
	if !bytes.Contains(pdf, []byte("/Font")) {
		t.Error("the PDF has no fonts: its text is not text")
	}

	if status := d.RendererStatus(); !strings.Contains(status, nativerender.Engine()) {
		t.Fatalf("RendererStatus() = %q, want it to name %s", status, nativerender.Engine())
	}
}
