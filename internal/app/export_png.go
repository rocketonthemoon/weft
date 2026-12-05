package app

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/rocketonthemoon/weft/internal/export"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/renderer"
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
	doc := a.PublishedState()
	if doc == nil {
		return FileExport{}, model.NewHttpError(http.StatusNotFound, "No project open")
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
			return FileExport{}, model.NewHttpError(http.StatusBadRequest, "This page has no artboards to export")
		}
	}
	if !a.Renderer.Available() {
		return FileExport{}, model.NewHttpError(http.StatusServiceUnavailable, "PNG export needs Chrome or Chromium (set CHROME_PATH)")
	}

	suffix := ""
	if scale != 1 {
		suffix = "@" + strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", scale), "0"), ".") + "x"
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
