package app

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/renderer"
)

// paintPage is a stand-in for the desktop app's built-in web view: it cannot print, and every capture is a solid
// image of the size asked for. Bounding-box queries answer with the artboard's size.
type paintPage struct{ w, h float64 }

func (p *paintPage) SetViewport(context.Context, int, int) error { return nil }
func (p *paintPage) Navigate(context.Context, string) error      { return nil }
func (p *paintPage) Eval(_ context.Context, expr string) (json.RawMessage, error) {
	if strings.Contains(expr, "getBoundingClientRect") {
		b, _ := json.Marshal(map[string]float64{"x": 0, "y": 0, "w": p.w, "h": p.h})
		return b, nil
	}
	return json.RawMessage("true"), nil
}
func (p *paintPage) Capture(_ context.Context, clip renderer.Clip, scale float64) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, int(math.Round(clip.Width*scale)), int(math.Round(clip.Height*scale))))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{76, 125, 255, 255})
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}
func (p *paintPage) Close() {}

func TestPDFExportFallsBackToImagesWhenTheEngineCannotPrint(t *testing.T) {
	page := &paintPage{w: 400, h: 300}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})
	ctx := context.Background()
	ab, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: "Cover Page", Width: 400, Height: 300}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.WriteHTML(ctx, WriteHTMLOpts{ParentID: ab.ID, HTML: `<p data-name="Text">Hi</p>`}, "mcp")
	if err != nil {
		t.Fatal(err)
	}

	// Any layer stands for its artboard; asking twice gives one page.
	out, err := a.ExportFramesPDF(ctx, []string{res.Created[0].ID, ab.ID})
	if err != nil {
		t.Fatal(err)
	}
	if out.FileName != "cover-page.pdf" || out.ContentType != "application/pdf" || out.Note != RasterPDFNote {
		t.Fatalf("got %q %q note %q", out.FileName, out.ContentType, out.Note)
	}
	s := string(out.Buffer)
	if !strings.HasPrefix(s, "%PDF-") || strings.Count(s, "/Type /Page /") != 1 {
		t.Fatalf("want a one-page PDF, got %d pages", strings.Count(s, "/Type /Page /"))
	}
	if !strings.Contains(s, "/MediaBox [0 0 300 225]") || !regexp.MustCompile(`/Width 800 /Height 600 `).MatchString(s) {
		t.Fatal("want a 300×225 pt page holding an 800×600 (2×) image")
	}

	// The print page puts each artboard in a frame on a page of its own size (plus 1 px that FitPages crops).
	html, err := a.PrintHTML([]string{ab.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"@page p0{size:401px 301px;margin:0}", ".p0{page:p0;width:400px;height:300px}", `src="/render/` + ab.ID + `"`, `title="Cover Page"`} {
		if !strings.Contains(html, want) {
			t.Errorf("print page lacks %q:\n%s", want, html)
		}
	}
}

func TestPDFExportRefusesPagesPastThePDFLimit(t *testing.T) {
	a := newTestApp(t)
	if _, err := a.CreateArtboard(context.Background(), CreateArtboardOpts{Name: "Long", Width: 390, Height: 20000}, "mcp"); err != nil {
		t.Fatal(err)
	}
	_, err := a.ExportFramesPDF(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "at most 19200 px") {
		t.Fatalf("want a size error, got %v", err)
	}
}
