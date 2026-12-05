package mcp

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rocketonthemoon/weft/internal/app"
)

var exportFrameFormats = []string{"png", "pdf"}

func registerExportTools(srv *sdkmcp.Server, a *app.App) {
	registerTool(srv, "export_frames",
		`Save layers or artboards as image files: format "png" (default, at scale 1–4, default 2) gives one .png per layer, zipped when there are several; "pdf" gives one PDF with a page per artboard at its size (a layer stands for its artboard), with selectable text when the server renders with Chrome (the desktop app's built-in engine makes image pages, and the result says so). Omit nodeIds for every artboard on the current page, or pass scope: "project" for every artboard on every page (PNGs get a folder per page; the PDF has them all in page order). The server writes the file itself (nothing passes through the conversation): to path when given (an absolute path to a new file with the matching extension, or to an existing folder, which gets the file's default name, numbered when taken; an existing file is only replaced with overwrite: true), else to DATA_DIR/exports/. The result gives the saved path, its size, and a url that downloads the same export, for when the server's disk is not yours (e.g. Docker). To look at a render yourself, use get_screenshot instead.`,
		objSchema(map[string]any{
			"nodeIds":   arrProp(strProp(""), intPtr(1), intPtr(100), "Layers or artboards to export (default: every artboard in scope)"),
			"scope":     enumProp([]string{app.ScopePage, app.ScopeProject}, `Without nodeIds: "page" (default, the current page's artboards) or "project" (every page's)`),
			"format":    enumProp(exportFrameFormats, `"png" (default) or "pdf"`),
			"scale":     numProp(floatPtr(app.MinExportScale), floatPtr(app.MaxExportScale), false, "PNG pixel density, 0.25–4 (default 2). PDFs ignore it"),
			"path":      strProp("Absolute path of the file to write, or of an existing folder to write it into. Default: DATA_DIR/exports/"),
			"overwrite": boolProp("Replace the file at path if it exists (default false)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var in struct {
				NodeIDs   []string `json:"nodeIds"`
				Scope     string   `json:"scope"`
				Format    string   `json:"format"`
				Scale     *float64 `json:"scale"`
				Path      string   `json:"path"`
				Overwrite bool     `json:"overwrite"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeIds", "scope", "format", "scale", "path", "overwrite"}, &in); err != nil {
				return errResult(err)
			}
			format := "png"
			if in.Format != "" {
				if err := checkEnum("format", in.Format, exportFrameFormats...); err != nil {
					return errResult(err)
				}
				format = in.Format
			}
			if in.Scope != "" {
				if err := checkEnum("scope", in.Scope, app.ScopePage, app.ScopeProject); err != nil {
					return errResult(err)
				}
				if len(in.NodeIDs) > 0 && in.Scope == app.ScopeProject {
					return errMsgResult(`scope "project" exports every artboard: leave out nodeIds`)
				}
			}
			if in.Scale != nil && format == "pdf" {
				return errMsgResult(`scale applies to PNG only: PDFs keep the artboard's size (drop scale, or use format "png")`)
			}
			scale := 2.0
			if in.Scale != nil {
				scale = *in.Scale
			}
			// Check the destination before rendering, so a bad path fails fast.
			if in.Path != "" {
				if _, err := checkExportPath(in.Path, "", in.Overwrite); err != nil {
					return errMsgResult(err.Error())
				}
			}

			if doc := a.PublishedState(); doc != nil && len(in.NodeIDs) > 0 {
				detail := fmt.Sprintf("%d layers", len(in.NodeIDs))
				if n := doc.Nodes[in.NodeIDs[0]]; n != nil && len(in.NodeIDs) == 1 {
					detail = n.Name
				}
				a.Presence.Look(ctx, in.NodeIDs, "export_frames", detail)
			}

			var res app.FileExport
			var err error
			q := url.Values{}
			if len(in.NodeIDs) > 0 {
				q.Set("ids", strings.Join(in.NodeIDs, ","))
			}
			if in.Scope == app.ScopeProject {
				q.Set("scope", in.Scope)
			}
			exp := app.ExportRequest{IDs: in.NodeIDs, Scope: in.Scope, Scale: scale}
			if format == "pdf" {
				res, err = a.ExportFramesPDF(ctx, exp)
			} else {
				res, err = a.ExportFramesPNG(ctx, exp)
				q.Set("scale", fmt.Sprint(scale))
			}
			if err != nil {
				return errResult(err)
			}

			dest := in.Path
			if dest == "" {
				dir := filepath.Join(a.Config().DataDir, "exports")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return errResult(err)
				}
				dest = uniquePath(filepath.Join(dir, res.FileName))
			}
			dest, err = checkExportPath(dest, res.FileName, in.Overwrite)
			if err != nil {
				return errMsgResult(err.Error())
			}
			if err := os.WriteFile(dest, res.Buffer, 0o644); err != nil {
				return errResult(err)
			}
			out := map[string]any{
				"path":  dest,
				"bytes": len(res.Buffer),
				"type":  res.ContentType,
				"url":   fmt.Sprintf("%s/api/export/%s?%s", a.Config().PublicURL, format, q.Encode()),
			}
			if res.Note != "" {
				out["note"] = res.Note
			}
			return textResult(out)
		},
	)
}

// checkExportPath resolves where an export goes. path must be absolute: an existing folder (the file goes inside it,
// as fileName) or a file in an existing folder. Its extension must suit fileName (.png, .zip or .pdf), and an existing
// file is only replaced with overwrite. With fileName "" (before rendering, when the name is not known yet) it checks
// only what it can.
func checkExportPath(path, fileName string, overwrite bool) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("path must be absolute, got %q", path)
	}
	path = filepath.Clean(path)
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		if fileName == "" {
			return path, nil
		}
		return checkExportPath(uniquePath(filepath.Join(path, fileName)), fileName, overwrite)
	}
	if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
		return "", fmt.Errorf("folder %s does not exist", filepath.Dir(path))
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".png" && ext != ".zip" && ext != ".pdf" {
		return "", fmt.Errorf("path must end in .png, .zip or .pdf (or be an existing folder), got %q", filepath.Base(path))
	}
	if fileName != "" {
		if want := strings.ToLower(filepath.Ext(fileName)); ext != want {
			return "", fmt.Errorf("this export is a %s file (%s), but path ends in %s", want, fileName, ext)
		}
	}
	if _, err := os.Stat(path); err == nil && !overwrite {
		return "", fmt.Errorf("%s already exists: pass overwrite: true to replace it, or another path", path)
	}
	return path, nil
}

// uniquePath returns path, or path with " 2", " 3"… before its extension while that name is taken.
func uniquePath(path string) string {
	if _, err := os.Stat(path); err != nil {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		p := fmt.Sprintf("%s %d%s", base, i, ext)
		if _, err := os.Stat(p); err != nil {
			return p
		}
		if i > 10000 {
			return fmt.Sprintf("%s %d%s", base, time.Now().UnixNano(), ext)
		}
	}
}
