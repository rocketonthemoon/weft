package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	"time"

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

func BenchmarkNativeExports(b *testing.B) {
	if !useNativeRenderer() {
		b.Skip("no built-in native web engine here")
	}
	b.Setenv("CHROME_PATH", filepath.Join(b.TempDir(), "no-chrome"))
	d := NewDesktopApp(fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>weft</title>")}})
	portZero := 0
	if err := d.InitWithOptions(BackendOptions{
		DataDir:       b.TempDir(),
		SettingsPath:  filepath.Join(b.TempDir(), "desktop-settings.json"),
		PreferredPort: &portZero,
	}); err != nil {
		b.Fatalf("InitWithOptions: %v", err)
	}
	b.Cleanup(func() { d.Shutdown(b.Context()) })

	info := d.GetServerInfo()
	callMCP := func(name string, args map[string]any) json.RawMessage {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		req, _ := http.NewRequest(http.MethodPost, info.MCPURL, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			b.Fatalf("%s: %v", name, err)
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
		}
		if err := json.Unmarshal(raw, &out); err != nil || out.Result.IsError || len(out.Result.Content) == 0 {
			b.Fatalf("%s failed: %s", name, raw)
		}
		return json.RawMessage(out.Result.Content[0].Text)
	}

	callMCP("root_css", map[string]any{
		"action": "update",
		"css":    "@keyframes pulseCard { 0%,100% { transform: translateY(0px); opacity: 0.9; } 50% { transform: translateY(-6px); opacity: 1; } } .anim-card { animation: pulseCard 1s ease-in-out infinite; }",
	})
	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		var ab struct{ ID string }
		_ = json.Unmarshal(callMCP("create_artboard", map[string]any{
			"name": fmt.Sprintf("Screen %d", i+1), "width": 1440, "height": 900, "x": i * 1600,
		}), &ab)
		ids[i] = ab.ID
		cls := ""
		if i == 0 || i == 2 {
			cls = `class="anim-card"`
		}
		callMCP("write_html", map[string]any{
			"parentId": ab.ID,
			"html": fmt.Sprintf(`<div %s style="width:1360px;height:820px;margin:40px;padding:32px;background:#141821;border-radius:16px;color:#fff;font-family:sans-serif;display:flex;flex-direction:column;gap:16px"><h1 style="margin:0;font-size:32px">Screen %d Dashboard</h1><div style="display:grid;grid-template-columns:repeat(3,1fr);gap:16px"><div style="height:160px;background:#1f2737;border-radius:12px;padding:16px">Card A</div><div style="height:160px;background:#263147;border-radius:12px;padding:16px">Card B</div><div style="height:160px;background:#2e3b56;border-radius:12px;padding:16px">Card C</div></div></div>`, cls, i+1),
		})
	}

	measure := func(label, url string) {
		b.Run(label, func(sb *testing.B) {
			for i := 0; i < sb.N; i++ {
				t0 := time.Now()
				resp, err := http.Get(info.PublicURL + url)
				if err != nil {
					sb.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					sb.Fatalf("%s status=%d body=%s", label, resp.StatusCode, body)
				}
				sb.ReportMetric(float64(time.Since(t0).Milliseconds()), "ms/op")
				sb.ReportMetric(float64(len(body))/1024.0, "KB")
			}
		})
	}

	measure("1_Cold_PNG_2x", "/api/export/png?ids="+ids[0]+"&scale=2")
	measure("2_Warm_PNG_2x", "/api/export/png?ids="+ids[1]+"&scale=2")
	measure("3_Warm_PNG_1x", "/api/export/png?ids="+ids[1]+"&scale=1")
	measure("4_Five_Artboard_PNG_ZIP_2x", "/api/export/png?scale=2")
	measure("5_Five_Artboard_Vector_PDF", "/api/export/pdf")
	measure("6_Animated_WebM_60fps_3s_180f", "/api/export/video?ids="+ids[0]+"&fps=60&duration=3&loop=1")
	measure("7_Five_Artboard_Reel_60fps", "/api/export/video?mode=combined&fps=60&loop=1")
}
