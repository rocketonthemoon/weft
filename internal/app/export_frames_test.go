package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/export"
	"github.com/rocketonthemoon/weft/internal/pdfutil"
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

// pixelPage is a paintPage that hands over captures as pixels (renderer.ImageCapturer) and no longer as PNGs.
type pixelPage struct{ paintPage }

func (p *pixelPage) Capture(context.Context, renderer.Clip, float64) ([]byte, error) {
	return nil, errors.New("PNG capture should not be used when the engine gives pixels")
}
func (p *pixelPage) CaptureImage(_ context.Context, clip renderer.Clip, scale float64) (image.Image, error) {
	img := image.NewRGBA(image.Rect(0, 0, int(math.Round(clip.Width*scale)), int(math.Round(clip.Height*scale))))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{38, 62, 127, 128}) // premultiplied half-transparent (76, 125, 255)
	}
	return img, nil
}

func TestPDFExportTakesPixelsFromAnEngineThatGivesThem(t *testing.T) {
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return &pixelPage{paintPage{w: 200, h: 100}}, nil }
	})
	ctx := context.Background()
	ab, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: "Pixels", Width: 200, Height: 100}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out.Buffer)
	if out.Note != RasterPDFNote || !strings.Contains(s, "/MediaBox [0 0 150 75]") || !strings.Contains(s, "/Width 400 /Height 200 /ColorSpace /DeviceRGB") || !strings.Contains(s, "/SMask") {
		t.Fatalf("want a 150×75 pt page holding a translucent 400×200 image, got note %q:\n%.400s", out.Note, s)
	}
}

// sheetPage is an engine that prints one sheet size at a time (renderer.SheetPrinter): it prints the page it last
// loaded as a one-page PDF of the size asked for. With fail set, printing fails.
type sheetPage struct {
	paintPage
	loaded  string
	printed []string
	fail    bool
}

func (p *sheetPage) Navigate(_ context.Context, url string) error {
	p.loaded = url
	return nil
}
func (p *sheetPage) PrintSheet(_ context.Context, w, h float64) ([]byte, error) {
	if p.fail {
		return nil, errors.New("no printer")
	}
	p.printed = append(p.printed, fmt.Sprintf("%s@%gx%g", p.loaded[strings.Index(p.loaded, "/print"):], w, h))
	return pdfutil.WriteImages([]pdfutil.Page{{Image: image.NewNRGBA(image.Rect(0, 0, 1, 1)), Width: w * 0.75, Height: h * 0.75}})
}

func TestPDFExportPrintsSheetBySheetWhereTheEngineNeedsIt(t *testing.T) {
	page := &sheetPage{paintPage: paintPage{w: 400, h: 300}}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})
	ctx := context.Background()
	one, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: "One", Width: 400, Height: 300}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: "Two", Width: 200, Height: 100}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.ExportFramesPDF(ctx, ExportRequest{IDs: []string{one.ID, two.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Note != "" {
		t.Fatalf("a printed PDF should carry no note, got %q", out.Note)
	}
	// Each artboard's own print page, on a sheet 1 px larger than the artboard.
	if want := fmt.Sprintf("[/print?ids=%s@401x301 /print?ids=%s@201x101]", one.ID, two.ID); fmt.Sprint(page.printed) != want {
		t.Fatalf("sheets printed = %v, want %s", page.printed, want)
	}
	s := string(out.Buffer)
	boxes := regexp.MustCompile(`/MediaBox \[([^\]]*)\]`).FindAllStringSubmatch(s, -1)
	if n := len(boxes); n < 2 || boxes[n-2][1] != "0 0.75 300 225.75" || boxes[n-1][1] != "0 0.75 150 75.75" {
		t.Fatalf("page boxes = %v, want the sheets cropped to 300×225 and 150×75 pt", boxes)
	}

	// An engine that fails to print falls back to images rather than failing the export.
	page.fail = true
	out, err = a.ExportFramesPDF(ctx, ExportRequest{IDs: []string{one.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Note != RasterPDFNote {
		t.Fatalf("note = %q, want the raster fallback", out.Note)
	}
}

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
	out, err := a.ExportFramesPDF(ctx, ExportRequest{IDs: []string{res.Created[0].ID, ab.ID}})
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
	_, err := a.ExportFramesPDF(context.Background(), ExportRequest{})
	if err == nil || !strings.Contains(err.Error(), "at most 19200 px") {
		t.Fatalf("want a size error, got %v", err)
	}
}

func TestWholeProjectExportCoversEveryPageInOrder(t *testing.T) {
	page := &paintPage{w: 200, h: 100}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})
	ctx := context.Background()
	if _, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: "Home", Width: 200, Height: 100}, "mcp"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreatePage(ctx, "Mobile Screens", "mcp"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Home", "Home"} {
		if _, err := a.CreateArtboard(ctx, CreateArtboardOpts{Name: n, Width: 200, Height: 100}, "mcp"); err != nil {
			t.Fatal(err)
		}
	}

	// The current page alone, then the project: a folder per page, in page order, names kept apart per folder.
	var steps []int
	req := ExportRequest{Scope: ScopeProject, Progress: func(done, total int) {
		if total != 3 {
			t.Errorf("total = %d, want 3", total)
		}
		steps = append(steps, done)
	}}
	res, err := a.ExportFramesPNG(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(res.Buffer), int64(len(res.Buffer)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	pageOne := export.SlugName(a.PublishedState().Nodes[a.PublishedState().Pages[0]].Name, "page")
	if want := []string{pageOne + "/home.png", "mobile-screens/home.png", "mobile-screens/home-2.png"}; strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("zip = %v, want %v", names, want)
	}
	if fmt.Sprint(steps) != "[0 1 2 3]" {
		t.Errorf("progress = %v, want [0 1 2 3]", steps)
	}

	pageOnly, err := a.ExportFramesPNG(ctx, ExportRequest{})
	if err != nil {
		t.Fatal(err)
	}
	zr, _ = zip.NewReader(bytes.NewReader(pageOnly.Buffer), int64(len(pageOnly.Buffer)))
	if len(zr.File) != 2 || zr.File[0].Name != "home.png" || zr.File[1].Name != "home-2.png" {
		t.Fatalf("current page: want home.png and home-2.png without folders, got %d files starting %s", len(zr.File), zr.File[0].Name)
	}

	pdf, err := a.ExportFramesPDF(ctx, ExportRequest{Scope: ScopeProject})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(pdf.Buffer), "/Type /Page /"); n != 3 {
		t.Fatalf("project PDF has %d pages, want 3", n)
	}

	if _, err := a.ExportFramesPNG(ctx, ExportRequest{IDs: []string{"x"}, Scope: ScopeProject}); err == nil || !strings.Contains(err.Error(), "leave out the layer ids") {
		t.Errorf("ids with project scope: got %v", err)
	}
	if _, err := a.ExportFramesPNG(ctx, ExportRequest{Scope: "everything"}); err == nil || !strings.Contains(err.Error(), `scope must be "page" or "project"`) {
		t.Errorf("unknown scope: got %v", err)
	}
}

func TestRecompressPNGKeepsThePixels(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	var fast bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&fast, img); err != nil {
		t.Fatal(err)
	}
	out, err := recompressPNG(fast.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(out) >= fast.Len() {
		t.Errorf("recompressed %d bytes, not smaller than %d", len(out), fast.Len())
	}
	back, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := back.(*image.NRGBA); !bytes.Equal(got.Pix, img.Pix) {
		t.Error("pixels changed")
	}

	// The pool replaces in place, and keeps a PNG it cannot improve.
	pngs := [][]byte{fast.Bytes(), []byte("not a png")}
	pool := newRecompressPool(2)
	pool.recompress(&pngs[0])
	pool.recompress(&pngs[1])
	pool.wait()
	if !bytes.Equal(pngs[0], out) || string(pngs[1]) != "not a png" {
		t.Error("pool did not recompress in place")
	}
}
