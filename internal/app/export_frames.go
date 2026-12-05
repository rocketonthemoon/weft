package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"net/url"
	"strings"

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

// ExportFramesPNG renders artboards (or any layers) to PNG at scale (1 when 0). With no ids it exports every
// artboard on the current page. One target returns a .png; several return a .zip of PNGs named after the layers.
func (a *App) ExportFramesPNG(ctx context.Context, ids []string, scale float64) (FileExport, error) {
	if scale == 0 {
		scale = 1
	}
	if math.IsNaN(scale) || scale < MinExportScale || scale > MaxExportScale {
		return FileExport{}, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("scale must be between %g and %d", MinExportScale, MaxExportScale))
	}
	doc, targets, err := a.exportTargets(ids)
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
	type shot struct {
		name string
		png  []byte
	}
	shots := make([]shot, 0, len(targets))
	used := map[string]bool{}
	for _, id := range targets {
		node, err := a.GetNode(id)
		if err != nil {
			return FileExport{}, err
		}
		ab, err := a.ArtboardOf(id)
		if err != nil {
			return FileExport{}, err
		}
		w, h := a.ArtboardSize(ab)
		res, err := a.Renderer.Screenshot(ctx, renderer.ScreenshotOpts{
			ArtboardID: ab,
			NodeID:     id,
			Width:      w,
			Height:     h,
			Scale:      scale,
			MaxSize:    MaxExportSide,
		})
		if err != nil {
			return FileExport{}, err
		}
		base := export.SlugName(node.Name, "frame")
		name := base
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		used[name] = true
		shots = append(shots, shot{name: name + suffix + ".png", png: res.PNG})
	}

	if len(shots) == 1 {
		return FileExport{FileName: shots[0].name, ContentType: "image/png", Buffer: shots[0].png}, nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, s := range shots {
		// PNGs are already compressed: store them as they are.
		f, err := zw.CreateHeader(&zip.FileHeader{Name: s.name, Method: zip.Store})
		if err != nil {
			return FileExport{}, err
		}
		if _, err := f.Write(s.png); err != nil {
			return FileExport{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return FileExport{}, err
	}
	return FileExport{FileName: export.SlugName(doc.Name, "project") + "-png.zip", ContentType: "application/zip", Buffer: buf.Bytes()}, nil
}

// exportTargets returns the published document and the de-duplicated ids to export: ids, or every artboard on the
// current page when ids is empty.
func (a *App) exportTargets(ids []string) (*types.Doc, []string, error) {
	doc := a.PublishedState()
	if doc == nil {
		return nil, nil, model.NewHttpError(http.StatusNotFound, "No project open")
	}
	targets := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			targets = append(targets, id)
		}
	}
	if len(targets) == 0 {
		if root := doc.Nodes[doc.RootID]; root != nil {
			targets = append(targets, root.Children...)
		}
		if len(targets) == 0 {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, "This page has no artboards to export")
		}
	}
	return doc, targets, nil
}

// MaxPDFSide is the longest side, in CSS pixels, of a PDF page: PDF caps pages at 200 inches (14400 points).
const MaxPDFSide = 19200

// RasterPDFNote is FileExport.Note for a PDF whose pages are images.
const RasterPDFNote = "The built-in renderer can't print PDFs, so its pages are images: text isn't selectable. With Chrome installed, PDFs keep text and shapes sharp."

type pdfFrame struct {
	id, name string
	w, h     float64
}

// pdfFrames resolves ids (any layers) to their artboards, in order and without repeats, with their sizes.
func (a *App) pdfFrames(ids []string) (*types.Doc, []pdfFrame, error) {
	doc, targets, err := a.exportTargets(ids)
	if err != nil {
		return nil, nil, err
	}
	frames := make([]pdfFrame, 0, len(targets))
	seen := map[string]bool{}
	for _, id := range targets {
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
		w, h := a.ArtboardSize(ab)
		if w > MaxPDFSide || h > MaxPDFSide {
			return nil, nil, model.NewHttpError(http.StatusBadRequest, fmt.Sprintf("%s is %g×%g px: a PDF page can be at most %d px on a side. Export it as PNG instead.", node.Name, w, h, MaxPDFSide))
		}
		frames = append(frames, pdfFrame{id: ab, name: node.Name, w: w, h: h})
	}
	return doc, frames, nil
}

// PrintHTML is the page the renderer prints to PDF: each artboard of ids (any layers; every artboard on the page
// when empty) in a same-origin frame, on its own CSS page sized to the artboard.
func (a *App) PrintHTML(ids []string) (string, error) {
	_, frames, err := a.pdfFrames(ids)
	if err != nil {
		return "", err
	}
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
		css.String() + "</style></head><body>\n" + body.String() + "</body></html>", nil
}

// cssNum formats f with at most three decimals and no trailing zeros.
func cssNum(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", f), "0"), ".")
}

// ExportFramesPDF prints the artboards of ids (any layers; every artboard on the page when empty) to one PDF with a
// page per artboard, each page the artboard's size. Headless Chrome prints vector pages (selectable text); an engine
// that cannot print gets a PDF of 2× images instead, and the result's Note says so.
func (a *App) ExportFramesPDF(ctx context.Context, ids []string) (FileExport, error) {
	doc, frames, err := a.pdfFrames(ids)
	if err != nil {
		return FileExport{}, err
	}
	if !a.Renderer.Available() {
		return FileExport{}, model.NewHttpError(http.StatusServiceUnavailable, "PDF export needs Chrome or Chromium (set CHROME_PATH)")
	}
	name := export.SlugName(doc.Name, "project") + ".pdf"
	if len(frames) == 1 {
		name = export.SlugName(frames[0].name, "frame") + ".pdf"
	}
	abIDs := make([]string, len(frames))
	for i, f := range frames {
		abIDs[i] = f.id
	}
	out, err := a.Renderer.PrintPDF(ctx, "/print?"+url.Values{"ids": {strings.Join(abIDs, ",")}}.Encode())
	if err == nil {
		sizes := make([]pdfutil.Size, len(frames))
		for i, f := range frames {
			sizes[i] = pdfutil.Size{Width: f.w * 0.75, Height: f.h * 0.75}
		}
		return FileExport{FileName: name, ContentType: "application/pdf", Buffer: pdfutil.FitPages(out, sizes)}, nil
	}
	if !errors.Is(err, renderer.ErrPrintUnsupported) {
		return FileExport{}, err
	}
	pages := make([]pdfutil.Page, 0, len(frames))
	for _, f := range frames {
		shot, err := a.Renderer.Screenshot(ctx, renderer.ScreenshotOpts{ArtboardID: f.id, Width: f.w, Height: f.h, Scale: 2, MaxSize: 8192})
		if err != nil {
			return FileExport{}, err
		}
		pages = append(pages, pdfutil.Page{PNG: shot.PNG, Width: f.w * 0.75, Height: f.h * 0.75})
	}
	out, err = pdfutil.WriteImages(pages)
	if err != nil {
		return FileExport{}, err
	}
	return FileExport{FileName: name, ContentType: "application/pdf", Buffer: out, Note: RasterPDFNote}, nil
}
