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

var exportFormats = []string{"jsx", "html", "png", "pdf", "video"}

func registerExportTools(srv *sdkmcp.Server, a *app.App) {
	registerTool(srv, "export",
		`Export code, image, or video files for layers, artboards, pages, or the whole project. format: "jsx" (default when no png/pdf/video options are given — React components + used root CSS), "html" (standalone <style> + markup), "png" (PNG, or .zip when multiple frames; default when scale/scope/path/overwrite is passed), "pdf" (one page per artboard), or "video" (WebM VP9/VP8 animation capture: .webm for 1 target or mode "combined", .zip of .webm files for multiple targets in mode "separate"). For png/pdf/video: omit nodeId/nodeIds to export every artboard in scope ("page" default or "project"); files are written to path (absolute file or folder) or DATA_DIR/exports/ and { path, bytes, type, url } is returned without passing binary bytes through context. For screenshots to inspect yourself, use get_screenshot.`,
		objSchema(map[string]any{
			"format":    enumProp(exportFormats, `"jsx" (default) | "html" | "png" | "pdf" | "video"`),
			"nodeId":    strProp("Single layer or artboard id (all formats; omit for active page / scope)"),
			"nodeIds":   arrProp(strProp(""), intPtr(1), intPtr(100), "Layer or artboard ids (png/pdf/video; jsx/html accepts at most 1)"),
			"scope":     enumProp([]string{app.ScopePage, app.ScopeProject}, `png/pdf/video without nodeIds: "page" (default) or "project"`),
			"scale":     numProp(floatPtr(app.MinExportScale), floatPtr(app.MaxExportScale), false, "png/video pixel density 0.25–4 (default 2 for png, 1 for video)"),
			"fps":       intProp(intPtr(app.MinVideoFPS), intPtr(app.MaxVideoFPS), "video: frames per second 15–60 (default 30)"),
			"duration":  numProp(floatPtr(0), floatPtr(app.MaxVideoDuration), false, "video: seconds per target (0 auto-detects animation cycle, else 0.5–30)"),
			"loop":      boolProp("video: align auto-detected duration to repeating cycles when possible (default true)"),
			"mode":      enumProp([]string{app.VideoModeSeparate, app.VideoModeCombined}, `video with multiple targets: "separate" (default: .zip per frame) or "combined" (single stitched .webm reel)`),
			"path":      strProp("png/pdf/video: absolute file path or existing folder (default: DATA_DIR/exports/)"),
			"overwrite": boolProp("png/pdf/video: replace existing file at path (default false)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Format    string   `json:"format"`
				NodeID    string   `json:"nodeId"`
				NodeIDs   []string `json:"nodeIds"`
				Scope     string   `json:"scope"`
				Scale     *float64 `json:"scale"`
				FPS       *int     `json:"fps"`
				Duration  *float64 `json:"duration"`
				Loop      *bool    `json:"loop"`
				Mode      string   `json:"mode"`
				Path      string   `json:"path"`
				Overwrite bool     `json:"overwrite"`
			}
			known := []string{"format", "nodeId", "nodeIds", "scope", "scale", "fps", "duration", "loop", "mode", "path", "overwrite"}
			if err := decodeStrictArgs(req.Params.Arguments, known, &in); err != nil {
				return errResult(err)
			}
			hasNodeID := rawPresent(req.Params.Arguments, "nodeId")
			hasNodeIDs := rawPresent(req.Params.Arguments, "nodeIds")
			if hasNodeID && hasNodeIDs {
				return errMsgResult("Pass either nodeId or nodeIds, not both")
			}
			if hasNodeID && strings.TrimSpace(in.NodeID) == "" {
				return errMsgResult("nodeId cannot be empty")
			}

			hasVideoOpt := rawPresent(req.Params.Arguments, "fps") ||
				rawPresent(req.Params.Arguments, "duration") ||
				rawPresent(req.Params.Arguments, "loop") ||
				rawPresent(req.Params.Arguments, "mode")

			format := in.Format
			if format != "" {
				if err := checkEnum("format", format, exportFormats...); err != nil {
					return errResult(err)
				}
			} else {
				hasFrameOpt := rawPresent(req.Params.Arguments, "scope") ||
					rawPresent(req.Params.Arguments, "scale") ||
					rawPresent(req.Params.Arguments, "path") ||
					rawPresent(req.Params.Arguments, "overwrite") ||
					len(in.NodeIDs) > 1
				if hasVideoOpt {
					format = "video"
				} else if hasFrameOpt {
					format = "png"
				} else {
					format = "jsx"
				}
			}

			if format == "jsx" || format == "html" {
				for _, frameArg := range []string{"scope", "scale", "fps", "duration", "loop", "mode", "path", "overwrite"} {
					if rawPresent(req.Params.Arguments, frameArg) {
						return errMsgResult(fmt.Sprintf("Argument %q is only valid for png/pdf/video export", frameArg))
					}
				}
				targetID := in.NodeID
				if hasNodeIDs {
					if len(in.NodeIDs) != 1 {
						return errMsgResult("jsx/html export accepts at most one id in nodeIds")
					}
					targetID = in.NodeIDs[0]
				}
				if targetID != "" {
					if doc := a.PublishedState(); doc != nil && doc.Nodes[targetID] != nil && !a.IsPage(targetID) {
						a.Presence.Look(ctx, []string{targetID}, "export", doc.Nodes[targetID].Name)
					}
				}
				code, err := a.ExportCode(format, targetID)
				if err != nil {
					return errResult(err)
				}
				return textResult(code)
			}

			ids := in.NodeIDs
			if hasNodeID {
				ids = []string{in.NodeID}
			} else if hasNodeIDs && len(ids) == 0 {
				return errMsgResult("nodeIds must have at least 1 id")
			}
			if in.Scope != "" {
				if err := checkEnum("scope", in.Scope, app.ScopePage, app.ScopeProject); err != nil {
					return errResult(err)
				}
				if len(ids) > 0 && in.Scope == app.ScopeProject {
					return errMsgResult(`scope "project" exports every artboard: leave out nodeId/nodeIds`)
				}
			}
			if format != "video" {
				for _, vidArg := range []string{"fps", "duration", "loop", "mode"} {
					if rawPresent(req.Params.Arguments, vidArg) {
						return errMsgResult(fmt.Sprintf(`Argument %q is only valid for format "video"`, vidArg))
					}
				}
			}
			if in.Scale != nil && format == "pdf" {
				return errMsgResult(`scale applies to PNG/video only: PDFs keep the artboard's size (drop scale, or use format "png")`)
			}
			scale := 2.0
			if format == "video" {
				scale = 1.0
			}
			if in.Scale != nil {
				scale = *in.Scale
			}
			if in.Mode != "" {
				if err := checkEnum("mode", in.Mode, app.VideoModeSeparate, app.VideoModeCombined); err != nil {
					return errResult(err)
				}
			}
			// Check the destination before rendering, so a bad path fails fast.
			if in.Path != "" {
				if _, err := checkExportPath(in.Path, "", in.Overwrite); err != nil {
					return errMsgResult(err.Error())
				}
			}

			if doc := a.PublishedState(); doc != nil && len(ids) > 0 {
				detail := fmt.Sprintf("%d layers", len(ids))
				if n := doc.Nodes[ids[0]]; n != nil && len(ids) == 1 {
					detail = n.Name
				}
				a.Presence.Look(ctx, ids, "export", detail)
			}

			var res app.FileExport
			var err error
			q := url.Values{}
			if len(ids) > 0 {
				q.Set("ids", strings.Join(ids, ","))
			}
			if in.Scope == app.ScopeProject {
				q.Set("scope", in.Scope)
			}
			exp := app.ExportRequest{IDs: ids, Scope: in.Scope, Scale: scale}
			switch format {
			case "pdf":
				res, err = a.ExportFramesPDF(ctx, exp)
			case "video":
				fps := 0
				if in.FPS != nil {
					fps = *in.FPS
					q.Set("fps", fmt.Sprint(fps))
				}
				dur := 0.0
				if in.Duration != nil {
					dur = *in.Duration
					q.Set("duration", fmt.Sprint(dur))
				}
				if in.Mode != "" {
					q.Set("mode", in.Mode)
				}
				if in.Loop != nil {
					q.Set("loop", fmt.Sprint(*in.Loop))
				}
				q.Set("scale", fmt.Sprint(scale))
				res, err = a.ExportFramesVideo(ctx, app.VideoExportRequest{
					IDs:      ids,
					Scope:    in.Scope,
					Mode:     in.Mode,
					Scale:    scale,
					FPS:      fps,
					Duration: dur,
					Loop:     in.Loop,
				})
			default:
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
	if ext != ".png" && ext != ".zip" && ext != ".pdf" && ext != ".webm" {
		return "", fmt.Errorf("path must end in .png, .zip, .pdf, or .webm (or be an existing folder), got %q", filepath.Base(path))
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
