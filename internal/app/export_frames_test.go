package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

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
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Pixels", Width: 200, Height: 100}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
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

// pdfPrinterPage is an engine implementing renderer.PDFPrinter (like WebView2 on Windows or headless Chrome).
type pdfPrinterPage struct {
	paintPage
	loaded     string
	loadedURLs []string
	printHTML  func(ids string, sizes string) (string, error)
	htmlSeen   string
}

func (p *pdfPrinterPage) Navigate(_ context.Context, rawURL string) error {
	p.loaded = rawURL
	p.loadedURLs = append(p.loadedURLs, rawURL)
	return nil
}
func (p *pdfPrinterPage) PrintPDF(context.Context) ([]byte, error) {
	u, err := url.Parse(p.loaded)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	if p.printHTML != nil {
		html, err := p.printHTML(q.Get("ids"), q.Get("sizes"))
		if err != nil {
			return nil, err
		}
		p.htmlSeen = html
	}
	matches := regexp.MustCompile(`@page p\d+\{size:([0-9.]+)px ([0-9.]+)px`).FindAllStringSubmatch(p.htmlSeen, -1)
	if len(matches) == 0 {
		return pdfutil.WriteImages([]pdfutil.Page{{Image: image.NewNRGBA(image.Rect(0, 0, 1, 1)), Width: 401 * 0.75, Height: 301 * 0.75}})
	}
	pages := make([]pdfutil.Page, len(matches))
	for i, m := range matches {
		var w, h float64
		fmt.Sscanf(m[1], "%f", &w)
		fmt.Sscanf(m[2], "%f", &h)
		pages[i] = pdfutil.Page{Image: image.NewNRGBA(image.Rect(0, 0, 1, 1)), Width: w * 0.75, Height: h * 0.75}
	}
	return pdfutil.WriteImages(pages)
}

func TestPDFExportPrintsSheetBySheetWhereTheEngineNeedsIt(t *testing.T) {
	page := &sheetPage{paintPage: paintPage{w: 400, h: 300}}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})
	ctx := context.Background()
	one, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "One", Width: 400, Height: 300}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Two", Width: 200, Height: 100}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{one.ID, two.ID}})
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
	out, err = a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{one.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Note != RasterPDFNote {
		t.Fatalf("note = %q, want the raster fallback", out.Note)
	}
}

func TestPDFExportMeasuresFitContentArtboardsAcrossAllPaths(t *testing.T) {
	ctx := context.Background()

	t.Run("SheetPrinter", func(t *testing.T) {
		page := &sheetPage{paintPage: paintPage{w: 1440, h: 2073}}
		a := newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Home", Width: 1440, Height: "fit-content"}, "mcp")
		if err != nil {
			t.Fatal(err)
		}
		out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.printed) != 1 || !strings.HasSuffix(page.printed[0], "@1441x2074") {
			t.Fatalf("printed = %v, want sheet @1441x2074", page.printed)
		}
		boxes := regexp.MustCompile(`/MediaBox \[([^\]]*)\]`).FindAllStringSubmatch(string(out.Buffer), -1)
		if len(boxes) == 0 || boxes[len(boxes)-1][1] != "0 0.75 1080 1555.5" {
			t.Fatalf("page boxes = %v, want final cropped box [0 0.75 1080 1555.5]", boxes)
		}
	})

	t.Run("PDFPrinterAndPrintHTML", func(t *testing.T) {
		var a *App
		page := &pdfPrinterPage{
			paintPage: paintPage{w: 1440, h: 2073},
			printHTML: func(ids, sizes string) (string, error) {
				return a.Active().PrintHTMLWithSizes(strings.Split(ids, ","), sizes)
			},
		}
		a = newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Home", Width: 1440, Height: "fit-content"}, "mcp")
		if err != nil {
			t.Fatal(err)
		}
		out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"@page p0{size:1441px 2074px;margin:0}", ".p0{page:p0;width:1440px;height:2073px}", `style="width:1440px;height:2073px"`} {
			if !strings.Contains(page.htmlSeen, want) {
				t.Errorf("PrintHTML lacks %q:\n%s", want, page.htmlSeen)
			}
		}
		boxes := regexp.MustCompile(`/MediaBox \[([^\]]*)\]`).FindAllStringSubmatch(string(out.Buffer), -1)
		if len(boxes) == 0 || boxes[len(boxes)-1][1] != "0 0.75 1080 1555.5" {
			t.Fatalf("page boxes = %v, want final cropped box [0 0.75 1080 1555.5]", boxes)
		}
	})

	t.Run("RasterFallback", func(t *testing.T) {
		page := &paintPage{w: 1440, h: 2073}
		a := newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Home", Width: 1440, Height: "fit-content"}, "mcp")
		if err != nil {
			t.Fatal(err)
		}
		out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
		if err != nil {
			t.Fatal(err)
		}
		s := string(out.Buffer)
		if !strings.Contains(s, "/MediaBox [0 0 1080 1554.75]") || !regexp.MustCompile(`/Width 2880 /Height 4146 `).MatchString(s) {
			t.Fatalf("want 1080×1554.75 pt page with 2880×4146 image, got:\n%.500s", s)
		}
	})

	t.Run("FitContentPastPDFLimit", func(t *testing.T) {
		page := &paintPage{w: 390, h: 20000}
		a := newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "TooTall", Width: 390, Height: "fit-content"}, "mcp")
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{ab.ID}})
		if err == nil || !strings.Contains(err.Error(), "at most 19200 px") {
			t.Fatalf("want MaxPDFSide error, got %v", err)
		}
	})
}

func TestPDFExportFallsBackToImagesWhenTheEngineCannotPrint(t *testing.T) {
	page := &paintPage{w: 400, h: 300}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})
	ctx := context.Background()
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Cover Page", Width: 400, Height: 300}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Active().WriteHTML(ctx, WriteHTMLOpts{ParentID: ab.ID, HTML: `<p data-name="Text">Hi</p>`}, "mcp")
	if err != nil {
		t.Fatal(err)
	}

	// Any layer stands for its artboard; asking twice gives one page.
	out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{IDs: []string{res.Created[0].ID, ab.ID}})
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
	html, err := a.Active().PrintHTML([]string{ab.ID})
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
	if _, err := a.Active().CreateArtboard(context.Background(), CreateArtboardOpts{Name: "Long", Width: 390, Height: 20000}, "mcp"); err != nil {
		t.Fatal(err)
	}
	_, err := a.Active().ExportFramesPDF(context.Background(), ExportRequest{})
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
	if _, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Home", Width: 200, Height: 100}, "mcp"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().CreatePage(ctx, "Mobile Screens", "mcp"); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Home", "Home"} {
		if _, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: n, Width: 200, Height: 100}, "mcp"); err != nil {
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
	res, err := a.Active().ExportFramesPNG(ctx, req)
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
	pageOne := export.SlugName(a.Active().PublishedState().Nodes[a.Active().PublishedState().Pages[0]].Name, "page")
	if want := []string{pageOne + "/home.png", "mobile-screens/home.png", "mobile-screens/home-2.png"}; strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("zip = %v, want %v", names, want)
	}
	if fmt.Sprint(steps) != "[0 1 2 3]" {
		t.Errorf("progress = %v, want [0 1 2 3]", steps)
	}

	pageOnly, err := a.Active().ExportFramesPNG(ctx, ExportRequest{})
	if err != nil {
		t.Fatal(err)
	}
	zr, _ = zip.NewReader(bytes.NewReader(pageOnly.Buffer), int64(len(pageOnly.Buffer)))
	if len(zr.File) != 2 || zr.File[0].Name != "home.png" || zr.File[1].Name != "home-2.png" {
		t.Fatalf("current page: want home.png and home-2.png without folders, got %d files starting %s", len(zr.File), zr.File[0].Name)
	}

	pdf, err := a.Active().ExportFramesPDF(ctx, ExportRequest{Scope: ScopeProject})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(pdf.Buffer), "/Type /Page /"); n != 3 {
		t.Fatalf("project PDF has %d pages, want 3", n)
	}

	if _, err := a.Active().ExportFramesPNG(ctx, ExportRequest{IDs: []string{"x"}, Scope: ScopeProject}); err == nil || !strings.Contains(err.Error(), "leave out the layer ids") {
		t.Errorf("ids with project scope: got %v", err)
	}
	if _, err := a.Active().ExportFramesPNG(ctx, ExportRequest{Scope: "everything"}); err == nil || !strings.Contains(err.Error(), `scope must be "page" or "project"`) {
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

func TestPDFExportReportsProgressOnVectorPrint(t *testing.T) {
	ctx := context.Background()

	t.Run("SheetPrinter", func(t *testing.T) {
		page := &sheetPage{paintPage: paintPage{w: 200, h: 100}}
		a := newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		for _, n := range []string{"One", "Two", "Three"} {
			if _, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: n, Width: 200, Height: 100}, "mcp"); err != nil {
				t.Fatal(err)
			}
		}
		var steps []int
		_, err := a.Active().ExportFramesPDF(ctx, ExportRequest{
			Progress: func(done, total int) {
				if total != 3 {
					t.Errorf("total = %d, want 3", total)
				}
				steps = append(steps, done)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(steps) != "[0 1 2 3]" {
			t.Fatalf("SheetPrinter progress = %v, want [0 1 2 3]", steps)
		}
	})

	t.Run("PDFPrinter", func(t *testing.T) {
		var a *App
		page := &pdfPrinterPage{
			paintPage: paintPage{w: 200, h: 100},
			printHTML: func(ids, sizes string) (string, error) {
				return a.Active().PrintHTMLWithSizes(strings.Split(ids, ","), sizes)
			},
		}
		a = newTestApp(t, func(c *Config) {
			c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
		})
		for _, n := range []string{"One", "Two", "Three"} {
			if _, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: n, Width: 200, Height: 100}, "mcp"); err != nil {
				t.Fatal(err)
			}
		}
		var steps []int
		_, err := a.Active().ExportFramesPDF(ctx, ExportRequest{
			Progress: func(done, total int) {
				if total != 3 {
					t.Errorf("total = %d, want 3", total)
				}
				steps = append(steps, done)
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(steps) != "[0 3]" {
			t.Fatalf("PDFPrinter progress = %v, want [0 3]", steps)
		}
	})
}

func TestPDFExportBatchesLargeProjectsForVectorPrint(t *testing.T) {
	ctx := context.Background()
	var a *App
	page := &pdfPrinterPage{
		paintPage: paintPage{w: 320, h: 200},
		printHTML: func(ids, sizes string) (string, error) {
			return a.Active().PrintHTMLWithSizes(strings.Split(ids, ","), sizes)
		},
	}
	a = newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})

	for i := 0; i < 18; i++ {
		if _, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: fmt.Sprintf("Screen %d", i+1), Width: 320, Height: 200}, "mcp"); err != nil {
			t.Fatal(err)
		}
	}

	var steps []int
	out, err := a.Active().ExportFramesPDF(ctx, ExportRequest{
		Scope: ScopeProject,
		Progress: func(done, total int) {
			if total != 18 {
				t.Errorf("total = %d, want 18", total)
			}
			steps = append(steps, done)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Note != "" {
		t.Fatalf("expected vector PDF without raster fallback note, got %q", out.Note)
	}
	if len(page.loadedURLs) != 3 {
		t.Fatalf("expected 3 batched /print navigations (8+8+2), got %d: %v", len(page.loadedURLs), page.loadedURLs)
	}
	for i, raw := range page.loadedURLs {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		ids := strings.Split(u.Query().Get("ids"), ",")
		if len(ids) > 8 {
			t.Errorf("batch %d requested %d ids, want <= 8", i, len(ids))
		}
	}
	if fmt.Sprint(steps) != "[0 8 16 18]" {
		t.Fatalf("batched progress = %v, want [0 8 16 18]", steps)
	}
	s := string(out.Buffer)
	if !strings.Contains(s, "/Count 18") {
		t.Fatalf("merged PDF missing /Count 18")
	}
	boxes := regexp.MustCompile(`/MediaBox \[([^\]]*)\]`).FindAllStringSubmatch(s, -1)
	if len(boxes) < 18 {
		t.Fatalf("expected at least 18 MediaBoxes, got %d", len(boxes))
	}
	for i, box := range boxes[len(boxes)-18:] {
		if box[1] != "0 0.75 240 150.75" {
			t.Fatalf("cropped page %d MediaBox = %q, want 0 0.75 240 150.75", i+1, box[1])
		}
	}
}

type videoMockPage struct {
	paintPage
	chunks int
}

func (p *videoMockPage) Eval(_ context.Context, expr string) (json.RawMessage, error) {
	switch {
	case strings.Contains(expr, `typeof VideoEncoder === "function"`):
		return json.RawMessage("true"), nil
	case strings.Contains(expr, "getBoundingClientRect"):
		b, _ := json.Marshal(map[string]float64{"x": 0, "y": 0, "width": p.w, "height": p.h})
		return b, nil
	case strings.Contains(expr, "finiteMs"):
		return json.RawMessage(`{"finiteMs":0,"shaderMs":0,"loopDelayMs":0,"periods":[]}`), nil
	case strings.Contains(expr, "isConfigSupported"):
		return json.RawMessage(`{"supported":true,"webCodecsCodec":"vp8"}`), nil
	case strings.Contains(expr, "encodeQueueSize >="): // a batch of repeated frames: says which frame comes next
		p.chunks++
		m := regexp.MustCompile(`total = (\d+)`).FindStringSubmatch(expr)
		return json.RawMessage(m[1]), nil
	case strings.Contains(expr, "st.enc.encode"):
		p.chunks++
		return json.RawMessage("true"), nil
	case strings.Contains(expr, "st.enc.flush"):
		payload := base64.StdEncoding.EncodeToString([]byte{0x10, 0x02, 0x00, 0x9d, 0x01, 0x2a})
		out := []map[string]any{
			{"t": int64(0), "k": true, "d": payload},
			{"t": int64(33333), "k": false, "d": payload},
		}
		b, _ := json.Marshal(out)
		return b, nil
	default:
		return json.RawMessage("true"), nil
	}
}

func TestExportFramesVideoModesAndValidation(t *testing.T) {
	ctx := context.Background()
	page := &videoMockPage{paintPage: paintPage{w: 320, h: 180}}
	a := newTestApp(t, func(c *Config) {
		c.NewRenderPage = func(context.Context) (renderer.Page, error) { return page, nil }
	})

	a1, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Hero Clip", Width: 320, Height: 180}, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	xPos := 400.0
	a2, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Promo Clip", Width: 320, Height: 180, X: &xPos}, "mcp")
	if err != nil {
		t.Fatal(err)
	}

	// Single artboard -> .webm
	one, err := a.Active().ExportFramesVideo(ctx, VideoExportRequest{
		IDs:      []string{a1.ID},
		FPS:      15,
		Duration: 1,
	})
	if err != nil {
		t.Fatalf("single video failed: %v", err)
	}
	if one.FileName != "hero-clip.webm" || one.ContentType != "video/webm" || !bytes.Contains(one.Buffer[:48], []byte("webm")) {
		t.Fatalf("unexpected single video export: name=%q type=%q len=%d", one.FileName, one.ContentType, len(one.Buffer))
	}

	// Multiple artboards separate mode -> .zip of per-artboard .webm files
	sep, err := a.Active().ExportFramesVideo(ctx, VideoExportRequest{
		Mode:     VideoModeSeparate,
		FPS:      15,
		Duration: 1,
	})
	if err != nil {
		t.Fatalf("separate video zip failed: %v", err)
	}
	if sep.FileName != "untitled-videos.zip" || sep.ContentType != "application/zip" {
		t.Fatalf("unexpected separate export: name=%q type=%q", sep.FileName, sep.ContentType)
	}
	zr, err := zip.NewReader(bytes.NewReader(sep.Buffer), int64(len(sep.Buffer)))
	if err != nil || len(zr.File) != 2 {
		t.Fatalf("expected 2 webm files in zip, err=%v count=%d", err, len(zr.File))
	}
	if zr.File[0].Name != "hero-clip.webm" || zr.File[1].Name != "promo-clip.webm" {
		t.Fatalf("unexpected zip entries: %q, %q", zr.File[0].Name, zr.File[1].Name)
	}

	// Combined mode -> single reel .webm
	comb, err := a.Active().ExportFramesVideo(ctx, VideoExportRequest{
		IDs:      []string{a1.ID, a2.ID},
		Mode:     VideoModeCombined,
		FPS:      15,
		Duration: 1,
	})
	if err != nil {
		t.Fatalf("combined video failed: %v", err)
	}
	if comb.FileName != "untitled-reel.webm" || comb.ContentType != "video/webm" || !bytes.Contains(comb.Buffer[:48], []byte("webm")) {
		t.Fatalf("unexpected combined video export: name=%q type=%q len=%d", comb.FileName, comb.ContentType, len(comb.Buffer))
	}

	// Bounds checks
	for _, bad := range []VideoExportRequest{
		{FPS: 5},
		{FPS: 120},
		{Duration: 0.1},
		{Duration: 99},
		{Scale: 10},
		{Mode: "mp4"},
	} {
		if _, err := a.Active().ExportFramesVideo(ctx, bad); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}
}

func TestBeginCancelExportRegistryAndShutdownTimeout(t *testing.T) {
	a, err := New(Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	expCtx, tok, endExport := a.BeginExport(context.Background(), "tok-cancel-1")
	defer endExport()
	if tok != "tok-cancel-1" || expCtx.Err() != nil {
		t.Fatalf("BeginExport = (%q, %v), want active context", tok, expCtx.Err())
	}
	if n := a.CancelExport("other"); n != 0 {
		t.Fatalf("CancelExport(other) = %d, want 0", n)
	}
	if n := a.CancelExport("tok-cancel-1"); n != 1 {
		t.Fatalf("CancelExport(tok-cancel-1) = %d, want 1", n)
	}
	if expCtx.Err() == nil {
		t.Fatal("expected BeginExport context to be canceled by CancelExport")
	}

	expCtx2, _, endExport2 := a.BeginExport(context.Background(), "tok-cancel-2")
	defer endExport2()
	shutCtx, cancelShut := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelShut()
	if err := a.Shutdown(shutCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if expCtx2.Err() == nil {
		t.Fatal("expected Shutdown to cancel remaining active exports")
	}
}
