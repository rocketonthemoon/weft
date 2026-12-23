package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/export"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/pdfutil"
	"github.com/rocketonthemoon/weft/internal/renderer"
	"github.com/rocketonthemoon/weft/internal/types"
)

// MinExportScale and MaxExportScale bound the PNG export scale; MaxExportSide caps either side of one exported PNG in pixels
// (a bigger frame is exported at the largest scale that fits).
const (
	MinExportScale = 0.25
	MaxExportScale = 4
	MaxExportSide  = 16384
)

// FileExport is a rendered download: its file name, MIME type and bytes.
type FileExport struct {
	FileName    string
	ContentType string
	Buffer      []byte
	Note        string // something the person should know about the file, e.g. that a PDF's pages are images
}

// Export scopes: what an export covers when it names no layers.
const (
	ScopePage    = "page"    // every artboard on the current page (the default)
	ScopeProject = "project" // every artboard on every page, in page order
)

// Video export bounds and multi-frame modes.
const (
	MinVideoFPS       = 15
	MaxVideoFPS       = 60
	DefaultVideoFPS   = 30
	MinVideoDuration  = 0.5
	MaxVideoDuration  = 30.0
	VideoModeSeparate = "separate"
	VideoModeCombined = "combined"
)

// VideoExportRequest says what ExportFramesVideo renders.
type VideoExportRequest struct {
	IDs      []string // layers or artboards; empty: Scope's artboards
	Scope    string   // ScopePage or ScopeProject; only without IDs
	Mode     string   // VideoModeSeparate (default: .zip when >1) or VideoModeCombined (single stitched .webm)
	Scale    float64  // pixel density, MinExportScale–MaxExportScale (1 when 0)
	FPS      int      // frames per second, MinVideoFPS–MaxVideoFPS (DefaultVideoFPS when 0)
	Duration float64  // seconds per target (> 0), or 0 for auto-detected animation cycle
	Loop     *bool    // defaults to true when nil
	Progress func(done, total int)
}

func (r VideoExportRequest) progress(done, total int) {
	if r.Progress != nil {
		r.Progress(done, total)
	}
}

// ExportRequest says what ExportFramesPNG and ExportFramesPDF export.
type ExportRequest struct {
	IDs      []string // layers or artboards; empty: Scope's artboards
	Scope    string   // ScopePage ("" too) or ScopeProject; only without IDs
	Scale    float64  // PNG pixel density, MinExportScale–MaxExportScale (1 when 0); PDFs ignore it
	Progress func(done, total int)
}

func (r ExportRequest) progress(done, total int) {
	if r.Progress != nil {
		r.Progress(done, total)
	}
}

// BeginExport derives a cancelable export context registered under token (or a generated token if empty).
// Callers must invoke the returned cleanup function when the export ends.
func (a *App) BeginExport(parent context.Context, token string) (context.Context, string, func()) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	tok := strings.TrimSpace(token)
	if tok == "" {
		tok = "exp-" + strconv.FormatInt(a.exportSeq.Add(1), 10)
	}
	entry := &activeExport{token: tok, cancel: cancel}
	a.exportMu.Lock()
	if a.activeExports == nil {
		a.activeExports = map[string]*activeExport{}
	}
	prev := a.activeExports[tok]
	a.activeExports[tok] = entry
	a.exportMu.Unlock()
	if prev != nil {
		prev.cancel()
	}
	return renderer.WithOwner(ctx, entry), tok, func() {
		a.exportMu.Lock()
		if a.activeExports[tok] == entry {
			delete(a.activeExports, tok)
		}
		a.exportMu.Unlock()
		cancel()
	}
}

// CancelExport cancels the active export identified by token (or all active exports when token is empty),
// interrupts the renderer if it is working on it (on anything, when token is empty), and returns how many registered exports were canceled.
func (a *App) CancelExport(token string) int {
	tok := strings.TrimSpace(token)
	var canceled []*activeExport
	a.exportMu.Lock()
	if tok != "" {
		if entry, ok := a.activeExports[tok]; ok {
			canceled = append(canceled, entry)
			delete(a.activeExports, tok)
		}
	} else if len(a.activeExports) > 0 {
		for k, entry := range a.activeExports {
			canceled = append(canceled, entry)
			delete(a.activeExports, k)
		}
	}
	a.exportMu.Unlock()
	for _, entry := range canceled {
		entry.cancel()
	}
	// The renderer may be busy with someone else's job (a screenshot, another export) while this one waits its turn.
	if tok == "" {
		a.Renderer.CancelActive(1500 * time.Millisecond)
	} else if len(canceled) > 0 {
		a.Renderer.CancelOwned(canceled[0], 1500*time.Millisecond)
	}
	return len(canceled)
}

// CancelAllExports cancels all registered exports during shutdown or workspace switching.
func (a *App) CancelAllExports() int {
	return a.CancelExport("")
}

// ExportProgress returns an ExportRequest.Progress that sends editors an "export" event,
// { token, done, total }, so the tab that started the export (it chose token) can show how far it got.
func (a *Project) ExportProgress(token string) func(done, total int) {
	if token == "" {
		return nil
	}
	return func(done, total int) {
		a.SSE.SendEditorEvent(a.id, "export", map[string]any{"token": token, "done": done, "total": total})
	}
}

// exportTarget is one layer to export and, for a whole-project export, the page it is on.
type exportTarget struct {
	id   string
	page string // page name; "" unless the export spans pages
}

// ExportFramesPNG renders layers to PNG (see ExportRequest). One target returns a .png; several return a .zip of PNGs
// named after the layers, in a folder per page for a whole-project export.
//
// Rendering is serial (one browser page), so it is the slow part, and most of it is Chrome compressing each PNG. It
// captures with light compression instead, about twice as fast, and recompresses each PNG on the other CPU cores while
// the next one renders, so the files end up no bigger.
func (a *Project) ExportFramesPNG(ctx context.Context, req ExportRequest) (FileExport, error) {
	scale := req.Scale
	if scale == 0 {
		scale = 1
	}
	if math.IsNaN(scale) || scale < MinExportScale || scale > MaxExportScale {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("scale must be between %g and %d", MinExportScale, MaxExportScale))
	}
	doc, targets, err := a.exportTargets(req.IDs, req.Scope)
	if err != nil {
		return FileExport{}, err
	}
	if !a.Renderer.Available() {
		return FileExport{}, model.NewHttpError(http.StatusServiceUnavailable, "PNG export needs Chrome or Chromium (set CHROME_PATH)")
	}

	suffix := ""
	if scale != 1 {
		suffix = "@" + cssNum(scale) + "x"
	}
	names := make([]string, len(targets))
	used := map[string]bool{}
	for i, t := range targets {
		node, err := a.GetNode(t.id)
		if err != nil {
			return FileExport{}, err
		}
		dir := ""
		if t.page != "" {
			dir = export.SlugName(t.page, "page") + "/"
		}
		base := dir + export.SlugName(node.Name, "frame")
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		names[i] = name + suffix + ".png"
	}

	pngs := make([][]byte, len(targets))
	done := 0
	req.progress(0, len(targets))
	pool := newRecompressPool(len(targets))
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			pool.wait()
			return FileExport{}, err
		}
		ab, err := a.ArtboardOf(t.id)
		if err != nil {
			pool.wait()
			return FileExport{}, err
		}
		w, h := a.ArtboardSize(ab)
		res, err := a.Renderer.Screenshot(ctx, renderer.ScreenshotOpts{
			ArtboardID: ab,
			NodeID:     t.id,
			Width:      w,
			Height:     h,
			Scale:      scale,
			MaxSize:    MaxExportSide,
			Fast:       len(targets) > 1,
			Image:      true,
		})
		if err != nil {
			pool.wait()
			return FileExport{}, err
		}
		pngs[i] = res.PNG
		switch {
		case res.Image != nil:
			pool.encode(&pngs[i], res.Image)
		case res.FastPNG:
			pool.recompress(&pngs[i])
		}
		done++
		req.progress(done, len(targets))
	}
	pool.wait()

	if len(targets) == 1 {
		return FileExport{FileName: path.Base(names[0]), ContentType: "image/png", Buffer: pngs[0]}, nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, name := range names {
		// PNGs are already compressed: store them as they are.
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return FileExport{}, err
		}
		if _, err := f.Write(pngs[i]); err != nil {
			return FileExport{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return FileExport{}, err
	}
	return FileExport{FileName: export.SlugName(doc.Name, "project") + "-png.zip", ContentType: "application/zip", Buffer: buf.Bytes()}, nil
}

// recompressPool encodes or recompresses PNGs in place on spare CPU cores, at most a few at a time (each holds a decoded image).
type recompressPool struct {
	wg  sync.WaitGroup
	sem chan struct{}
}

func newRecompressPool(jobs int) *recompressPool {
	n := runtime.GOMAXPROCS(0) - 1 // leave a core for the browser
	n = max(1, min(n, 4, jobs))
	return &recompressPool{sem: make(chan struct{}, n)}
}

// recompress replaces *p with a better-compressed PNG of the same image, in the background (unless that is larger).
// It blocks while every worker is busy, so the renders wait instead of piling up decoded images.
func (p *recompressPool) recompress(png *[]byte) {
	p.sem <- struct{}{}
	p.wg.Add(1)
	go func() {
		defer func() { <-p.sem; p.wg.Done() }()
		if out, err := recompressPNG(*png); err == nil && len(out) < len(*png) {
			*png = out
		}
	}()
}

// encode sets *out to a PNG of img, in the background like recompress.
func (p *recompressPool) encode(out *[]byte, img image.Image) {
	p.sem <- struct{}{}
	p.wg.Add(1)
	go func() {
		defer func() { <-p.sem; p.wg.Done() }()
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&b, img); err == nil {
			*out = b.Bytes()
		}
	}()
}

func (p *recompressPool) wait() { p.wg.Wait() }

func recompressPNG(in []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(in))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// exportTargets returns the published document and the de-duplicated layers to export: ids, or else the scope's
// artboards (the current page's, or every page's in page order, with the page names).
func (a *Project) exportTargets(ids []string, scope string) (*types.Doc, []exportTarget, error) {
	doc := a.PublishedState()
	if doc == nil {
		return nil, nil, model.NewHttpError(http.StatusNotFound, "No project open")
	}
	if scope != "" && scope != ScopePage && scope != ScopeProject {
		return nil, nil, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf(`scope must be "page" or "project", got %q`, scope))
	}
	targets := make([]exportTarget, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			targets = append(targets, exportTarget{id: id})
		}
	}
	if len(targets) > 0 {
		if scope == ScopeProject {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, `scope "project" exports every artboard: leave out the layer ids`)
		}
		return doc, targets, nil
	}
	if scope == ScopeProject {
		pages := 0
		for _, pid := range doc.Pages {
			if pg := doc.Nodes[pid]; pg != nil && len(pg.Children) > 0 {
				pages++
			}
		}
		for _, pid := range doc.Pages {
			pg := doc.Nodes[pid]
			if pg == nil {
				continue
			}
			for _, c := range pg.Children {
				t := exportTarget{id: c}
				if pages > 1 {
					t.page = pg.Name
				}
				targets = append(targets, t)
			}
		}
		if len(targets) == 0 {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, "This project has no artboards to export")
		}
		return doc, targets, nil
	}
	if root := doc.Nodes[doc.RootID]; root != nil {
		for _, c := range root.Children {
			targets = append(targets, exportTarget{id: c})
		}
	}
	if len(targets) == 0 {
		return nil, nil, model.NewHttpError(http.StatusBadRequest, "This page has no artboards to export")
	}
	return doc, targets, nil
}

// MaxPDFSide is the longest side, in CSS pixels, of a PDF page: PDF caps pages at 200 inches (14400 points).
const MaxPDFSide = 19200

// maxPDFPrintBatch bounds how many artboards a single vector /print document mounts at once so large projects
// report incremental progress, keep /print query strings short, and stay within browser iframe/GPU budgets.
const maxPDFPrintBatch = 8

// RasterPDFNote is FileExport.Note for a PDF whose pages are images.
const RasterPDFNote = "The renderer couldn't print this PDF, so its pages are images: text isn't selectable. With Chrome installed, PDFs keep text and shapes sharp."

type pdfFrame struct {
	id, name       string
	w, h           float64
	fixedW, fixedH bool
}

// pdfFrames resolves ids (any layers; scope's artboards when empty) to their artboards, in order and without repeats,
// with their sizes.
func (a *Project) pdfFrames(ids []string, scope string) (*types.Doc, []pdfFrame, error) {
	doc, targets, err := a.exportTargets(ids, scope)
	if err != nil {
		return nil, nil, err
	}
	frames := make([]pdfFrame, 0, len(targets))
	seen := map[string]bool{}
	for _, t := range targets {
		id := t.id
		ab, err := a.ArtboardOf(id)
		if err != nil {
			return nil, nil, err
		}
		if seen[ab] {
			continue
		}
		seen[ab] = true
		node, err := a.GetNode(ab)
		if err != nil {
			return nil, nil, err
		}
		w, h, fixedW, fixedH := a.ArtboardSizeFixed(ab)
		if w > MaxPDFSide || h > MaxPDFSide {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("%s is %g×%g px: a PDF page can be at most %d px on a side. Export it as PNG instead.", node.Name, w, h, MaxPDFSide))
		}
		frames = append(frames, pdfFrame{id: ab, name: node.Name, w: w, h: h, fixedW: fixedW, fixedH: fixedH})
	}
	return doc, frames, nil
}

// resolvePDFFrames ensures the renderer is available and measures any non-px/fit-content artboards
// via the renderer before PDF page boxes or @page sizes are generated.
func (a *Project) resolvePDFFrames(ctx context.Context, ids []string, scope string) (*types.Doc, []pdfFrame, error) {
	doc, frames, err := a.pdfFrames(ids, scope)
	if err != nil {
		return nil, nil, err
	}
	if !a.Renderer.Available() {
		return nil, nil, model.NewHttpError(http.StatusServiceUnavailable, "PDF export needs Chrome or Chromium (set CHROME_PATH)")
	}
	for i := range frames {
		f := &frames[i]
		if f.fixedW && f.fixedH {
			continue
		}
		mw, mh, err := a.Renderer.MeasureArtboard(ctx, f.id, f.w, f.h)
		if err != nil {
			return nil, nil, err
		}
		if !f.fixedW {
			f.w = math.Ceil(mw)
		}
		if !f.fixedH {
			f.h = math.Ceil(mh)
		}
		if f.w > MaxPDFSide || f.h > MaxPDFSide {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("%s is %g×%g px: a PDF page can be at most %d px on a side. Export it as PNG instead.", f.name, f.w, f.h, MaxPDFSide))
		}
	}
	return doc, frames, nil
}

// PrintHTML is the page the renderer prints to PDF: each artboard of ids (any layers; every artboard on the page
// when empty) in a same-origin frame, on its own CSS page sized to the artboard.
func (a *Project) PrintHTML(ids []string) (string, error) {
	return a.PrintHTMLWithSizes(ids, "")
}

// PrintHTMLWithSizes renders PrintHTML, overriding frame sizes with comma-separated WxH CSS-pixel pairs
// when provided by ExportFramesPDF (e.g. for fit-content artboards measured prior to printing).
func (a *Project) PrintHTMLWithSizes(ids []string, rawSizes string) (string, error) {
	_, frames, err := a.pdfFrames(ids, ScopePage)
	if err != nil {
		return "", err
	}
	if parsed := parsePrintSizes(rawSizes, len(frames)); len(parsed) == len(frames) {
		for i, sz := range parsed {
			if sz.Width > 0 && sz.Height > 0 {
				frames[i].w = sz.Width
				frames[i].h = sz.Height
			}
		}
	}
	return renderPrintHTML(frames), nil
}

func parsePrintSizes(raw string, want int) []pdfutil.Size {
	raw = strings.TrimSpace(raw)
	if raw == "" || want <= 0 {
		return nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) != want {
		return nil
	}
	out := make([]pdfutil.Size, want)
	for i, part := range parts {
		wStr, hStr, ok := strings.Cut(strings.TrimSpace(part), "x")
		if !ok {
			return nil
		}
		w, errW := strconv.ParseFloat(wStr, 64)
		h, errH := strconv.ParseFloat(hStr, 64)
		if errW != nil || errH != nil || math.IsNaN(w) || math.IsNaN(h) || w <= 0 || h <= 0 || w > MaxPDFSide || h > MaxPDFSide {
			return nil
		}
		out[i] = pdfutil.Size{Width: w, Height: h}
	}
	return out
}

func buildPrintQuery(frames []pdfFrame) string {
	ids := make([]string, len(frames))
	sizes := make([]string, len(frames))
	needSizes := false
	for i, f := range frames {
		ids[i] = f.id
		sizes[i] = cssNum(f.w) + "x" + cssNum(f.h)
		if !f.fixedW || !f.fixedH {
			needSizes = true
		}
	}
	q := url.Values{"ids": {strings.Join(ids, ",")}}
	if needSizes {
		q.Set("sizes", strings.Join(sizes, ","))
	}
	return q.Encode()
}

func renderPrintHTML(frames []pdfFrame) string {
	var css, body strings.Builder
	for i, f := range frames {
		w, h := cssNum(f.w), cssNum(f.h)
		// Chrome rounds each sheet to a grid of its own, up to about 0.7 px smaller or larger than the page asked
		// for: larger leaves a white hairline, smaller makes it shrink the content to fit. So ask for 1 px more, then
		// FitPages crops each sheet back to the artboard.
		pw, ph := cssNum(f.w+1), cssNum(f.h+1)
		fmt.Fprintf(&css, "@page p%d{size:%spx %spx;margin:0}.p%d{page:p%d;width:%spx;height:%spx}\n", i, pw, ph, i, i, w, h)
		fmt.Fprintf(&body, `<div class="f p%d"><iframe title="%s" src="/render/%s" style="width:%spx;height:%spx"></iframe></div>`+"\n",
			i, html.EscapeString(f.name), url.PathEscape(f.id), w, h)
	}
	return "<!doctype html><html><head><meta charset=\"utf-8\"><style>\n" +
		"@page{margin:0}html,body{margin:0;padding:0;background:transparent}\n" +
		".f{display:block;overflow:hidden;break-after:page}.f:last-child{break-after:auto}iframe{display:block;border:0;margin:0}\n" +
		css.String() + "</style></head><body>\n" + body.String() + "</body></html>"
}

// cssNum formats f with at most three decimals and no trailing zeros.
func cssNum(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}

// ExportFramesPDF prints the artboards of the request (a layer stands for its artboard) to one PDF with a page per
// artboard, each page the artboard's size. Headless Chrome and the desktop app's built-in engines print vector pages
// (selectable text); where the engine cannot print, the PDF is of 2× images instead, and the result's Note says so.
func (a *Project) ExportFramesPDF(ctx context.Context, req ExportRequest) (FileExport, error) {
	doc, frames, err := a.resolvePDFFrames(ctx, req.IDs, req.Scope)
	if err != nil {
		return FileExport{}, err
	}
	name := export.SlugName(doc.Name, "project") + ".pdf"
	if len(frames) == 1 {
		name = export.SlugName(frames[0].name, "frame") + ".pdf"
	}
	// For an engine that prints one sheet size at a time: each artboard's print page on its own, 1 px larger as
	// PrintHTML makes its page (FitPages crops it back).
	sheets := make([]renderer.Sheet, len(frames))
	for i, f := range frames {
		sheets[i] = renderer.Sheet{Path: "/print?" + buildPrintQuery([]pdfFrame{f}), Width: f.w + 1, Height: f.h + 1}
	}

	var batchPDFs [][]byte
	maxDone := 0
	req.progress(0, len(frames))
	for start := 0; start < len(frames); start += maxPDFPrintBatch {
		end := min(start+maxPDFPrintBatch, len(frames))
		batch := frames[start:end]
		batchSheets := sheets[start:end]
		b, bErr := a.Renderer.PrintPDFProgress(ctx, "/print?"+buildPrintQuery(batch), batchSheets, func(done int) {
			if cur := start + done; cur > maxDone {
				maxDone = cur
				req.progress(cur, len(frames))
			}
		})
		if bErr != nil {
			err = bErr
			break
		}
		batchPDFs = append(batchPDFs, b)
	}
	if err == nil {
		out := batchPDFs[0]
		if len(batchPDFs) > 1 {
			out, err = pdfutil.Merge(batchPDFs)
			if err != nil && ctx.Err() == nil {
				err = fmt.Errorf("%w: %v", renderer.ErrPrintUnsupported, err)
			}
		}
		if err == nil {
			sizes := make([]pdfutil.Size, len(frames))
			for i, f := range frames {
				sizes[i] = pdfutil.Size{Width: f.w * 0.75, Height: f.h * 0.75}
			}
			return FileExport{FileName: name, ContentType: "application/pdf", Buffer: pdfutil.FitPages(out, sizes)}, nil
		}
	}
	if !errors.Is(err, renderer.ErrPrintUnsupported) {
		return FileExport{}, err
	}
	// Each page is compressed into the PDF while the next is captured, so only a few pages' pixels are held at once.
	pdf := pdfutil.NewImageWriter()
	if maxDone > 0 {
		req.progress(0, len(frames))
	}
	for i, f := range frames {
		if err := ctx.Err(); err != nil {
			pdf.Abort()
			return FileExport{}, err
		}
		shot, err := a.Renderer.Screenshot(ctx, renderer.ScreenshotOpts{ArtboardID: f.id, Width: f.w, Height: f.h, Scale: 2, MaxSize: 8192, Image: true})
		if err == nil {
			err = pdf.Add(pdfutil.Page{PNG: shot.PNG, Image: shot.Image, Width: f.w * 0.75, Height: f.h * 0.75})
		}
		if err != nil {
			pdf.Abort()
			return FileExport{}, err
		}
		req.progress(i+1, len(frames))
	}
	out, err := pdf.Finish()
	if err != nil {
		return FileExport{}, err
	}
	return FileExport{FileName: name, ContentType: "application/pdf", Buffer: out, Note: RasterPDFNote}, nil
}

// ExportFramesVideo renders one or more animated frames/artboards to WebM video:
// one target or Mode "combined" returns a .webm file; multiple targets in Mode "separate" return a .zip of .webm files.
func (a *Project) ExportFramesVideo(ctx context.Context, req VideoExportRequest) (FileExport, error) {
	scale := req.Scale
	if scale == 0 {
		scale = 1
	}
	if math.IsNaN(scale) || scale < MinExportScale || scale > MaxExportScale {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("scale must be between %g and %d", MinExportScale, MaxExportScale))
	}
	fps := req.FPS
	if fps == 0 {
		fps = DefaultVideoFPS
	}
	if fps < MinVideoFPS || fps > MaxVideoFPS {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("fps must be between %d and %d", MinVideoFPS, MaxVideoFPS))
	}
	if math.IsNaN(req.Duration) || req.Duration < 0 || (req.Duration > 0 && (req.Duration < MinVideoDuration || req.Duration > MaxVideoDuration)) {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("duration must be 0 (auto) or between %g and %g seconds", MinVideoDuration, MaxVideoDuration))
	}
	mode := req.Mode
	if mode == "" {
		mode = VideoModeSeparate
	}
	if mode != VideoModeSeparate && mode != VideoModeCombined {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf(`mode must be %q or %q, got %q`, VideoModeSeparate, VideoModeCombined, mode))
	}
	loop := req.Loop == nil || *req.Loop

	doc, targets, err := a.exportTargets(req.IDs, req.Scope)
	if err != nil {
		return FileExport{}, err
	}
	if !a.Renderer.Available() {
		return FileExport{}, model.NewHttpError(http.StatusServiceUnavailable, "Video export needs Chrome or Chromium (set CHROME_PATH)")
	}

	specs := make([]renderer.VideoFrameSpec, len(targets))
	names := make([]string, len(targets))
	used := map[string]bool{}
	for i, t := range targets {
		node, err := a.GetNode(t.id)
		if err != nil {
			return FileExport{}, err
		}
		ab, err := a.ArtboardOf(t.id)
		if err != nil {
			return FileExport{}, err
		}
		w, h := a.ArtboardSize(ab)
		specs[i] = renderer.VideoFrameSpec{
			ArtboardID: ab,
			NodeID:     t.id,
			Width:      w,
			Height:     h,
		}
		dir := ""
		if t.page != "" {
			dir = export.SlugName(t.page, "page") + "/"
		}
		base := dir + export.SlugName(node.Name, "frame")
		name := base
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		used[name] = true
		names[i] = name + ".webm"
	}

	if len(targets) == 1 || mode == VideoModeCombined {
		res, err := a.Renderer.Video(ctx, renderer.VideoOpts{
			Frames:      specs,
			Scale:       scale,
			FPS:         fps,
			DurationSec: req.Duration,
			Loop:        loop,
			Progress:    req.Progress,
		})
		if err != nil {
			return FileExport{}, err
		}
		fileName := export.SlugName(doc.Name, "project") + "-reel.webm"
		if len(targets) == 1 {
			fileName = path.Base(names[0])
		}
		return FileExport{FileName: fileName, ContentType: "video/webm", Buffer: res.WebM}, nil
	}

	videos := make([][]byte, len(targets))
	n := len(targets)
	req.progress(0, n)
	for i, spec := range specs {
		if err := ctx.Err(); err != nil {
			return FileExport{}, err
		}
		res, err := a.Renderer.Video(ctx, renderer.VideoOpts{
			Frames:      []renderer.VideoFrameSpec{spec},
			Scale:       scale,
			FPS:         fps,
			DurationSec: req.Duration,
			Loop:        loop,
		})
		if err != nil {
			return FileExport{}, err
		}
		videos[i] = res.WebM
		req.progress(i+1, n)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, name := range names {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return FileExport{}, err
		}
		if _, err := f.Write(videos[i]); err != nil {
			return FileExport{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return FileExport{}, err
	}
	return FileExport{FileName: export.SlugName(doc.Name, "project") + "-videos.zip", ContentType: "application/zip", Buffer: buf.Bytes()}, nil
}
