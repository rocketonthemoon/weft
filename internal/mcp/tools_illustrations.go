package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/artstruct"
)

func registerIllustrationTools(srv *sdkmcp.Server, a *app.App) {
	illustrationCreateKnown := []string{
		"preset", "name", "width", "height", "illustrationId", "svgMarkup",
		"traceImagePath", "traceImageData", "traceMode", "traceColors", "tracePalette",
		"traceThreshold", "traceSimplifyPx", "traceMinAreaPx", "traceMaxPaths",
		"traceDespeckle", "traceCurveFit", "traceInkColor", "tracePaperColor",
		"transparent", "spec", "strict",
		"insert", "parentId", "maxWidth", "includeSvg",
	}

	registerTool(srv, "illustration_create",
		`Create (or replace) a clean website-ready vector SVG illustration in the Illustration Store (supports monochrome 'editorial-ink' or colored 'editorial-color'/'spot-vector'/'hero-vector', raw svgMarkup, or pixel-tracing from traceImagePath/traceImageData with traceMode 'mono' | 'color'). Pass insert: true (with optional parentId / maxWidth) to create and insert onto an artboard in one call. Omits previewSvg by default (returns width, height, svgBytes); pass includeSvg: true if you need the full SVG XML.`,
		objSchema(map[string]any{
			"preset":          enumProp([]string{"editorial-color", "editorial-ink", "spot-vector", "hero-vector"}, "Vector illustration preset when spec/svgMarkup/trace options are omitted (default editorial-color)"),
			"name":            strProp("Illustration title"),
			"width":           intProp(intPtr(64), intPtr(8192), "Optional SVG viewport width"),
			"height":          intProp(intPtr(64), intPtr(8192), "Optional SVG viewport height"),
			"illustrationId":  strProp("Optional existing illustrationId to replace/update"),
			"svgMarkup":       strProp("Optional raw clean <svg>...</svg> markup saved directly as a reusable website SVG"),
			"traceImagePath":  strProp("Optional local PNG/JPEG/GIF file path to vectorize into crisp SVG paths"),
			"traceImageData":  strProp("Optional base64 or data URL raster image to vectorize into crisp SVG paths"),
			"traceMode":       enumProp([]string{"mono", "color"}, "Vectorization mode: 'mono' or 'color'"),
			"traceColors":     intProp(intPtr(2), intPtr(32), "Number of flat color bands when traceMode='color' (2..32)"),
			"tracePalette":    arrProp(minStrProp(4, "Hex color (#rrggbb or #rgb)"), intPtr(1), intPtr(32), "Optional locked hex palette for color tracing"),
			"traceThreshold":  intProp(intPtr(1), intPtr(254), "Luminance ink cutoff (1..254, default 140) for monochrome tracing"),
			"traceSimplifyPx": numProp(floatPtr(0.05), floatPtr(10.0), false, "Contour simplification / cubic curve-fit tolerance in source pixels (default 0.55)"),
			"traceMinAreaPx":  numProp(floatPtr(0.1), floatPtr(1000.0), false, "Minimum contour loop shoelace area in px^2 (default 1.2)"),
			"traceMaxPaths":   intProp(intPtr(10), intPtr(10000), "Cap on kept contour loops per layer (default 1200)"),
			"traceDespeckle":  intProp(intPtr(0), intPtr(128), "Minimum island area in px to keep before absorbing noise specks (default 4; 0 disables)"),
			"traceCurveFit":   boolProp("Fit smooth corner-preserving cubic Béziers (default true)"),
			"traceInkColor":   strProp("Optional hex fill color for monochrome ink tracing (default '#111111')"),
			"tracePaperColor": strProp("Optional background hex color to match/preserve (default '#ffffff', or 'transparent')"),
			"transparent":     boolProp("Use a transparent SVG background instead of paper white when creating/tracing"),
			"spec": map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"description":          "Optional full art-struct/1.0 vector specification object",
			},
			"strict":     boolProp("Reject if strict compositional invariants fail (default true)"),
			"insert":     boolProp("If true, also insert the saved illustration into the open project (one call create + insert)"),
			"parentId":   strProp("Target artboard or container node ID when insert=true (defaults to first artboard on active page)"),
			"maxWidth":   intProp(intPtr(32), intPtr(4096), "Optional display width cap in px when insert=true"),
			"includeSvg": boolProp("Include previewSvg XML in the response (default false; omits large SVGs to save tokens)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				Preset          string          `json:"preset"`
				Name            string          `json:"name"`
				Width           int             `json:"width"`
				Height          int             `json:"height"`
				IllustrationID  string          `json:"illustrationId"`
				SVGMarkup       string          `json:"svgMarkup"`
				TraceImagePath  string          `json:"traceImagePath"`
				TraceImageData  string          `json:"traceImageData"`
				TraceMode       string          `json:"traceMode"`
				TraceColors     int             `json:"traceColors"`
				TracePalette    []string        `json:"tracePalette"`
				TraceThreshold  int             `json:"traceThreshold"`
				TraceSimplifyPx float64         `json:"traceSimplifyPx"`
				TraceMinAreaPx  float64         `json:"traceMinAreaPx"`
				TraceMaxPaths   int             `json:"traceMaxPaths"`
				TraceDespeckle  *int            `json:"traceDespeckle"`
				TraceCurveFit   *bool           `json:"traceCurveFit"`
				TraceInkColor   string          `json:"traceInkColor"`
				TracePaperColor string          `json:"tracePaperColor"`
				Transparent     bool            `json:"transparent"`
				Spec            *artstruct.Spec `json:"spec"`
				Strict          *bool           `json:"strict"`
				Insert          bool            `json:"insert"`
				ParentID        string          `json:"parentId"`
				MaxWidth        *int            `json:"maxWidth"`
				IncludeSvg      bool            `json:"includeSvg"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, illustrationCreateKnown, &args); err != nil {
				return errResult(err)
			}
			if !args.Insert && (rawPresent(req.Params.Arguments, "parentId") || rawPresent(req.Params.Arguments, "maxWidth")) {
				return errMsgResult("parentId and maxWidth require insert: true")
			}

			var targetProj *app.Project
			if args.Insert {
				targetProj = a.ProjectFrom(ctx)
				if targetProj == nil {
					targetProj = a.Active()
				}
				if targetProj == nil {
					return errMsgResult("No project open to insert illustration into")
				}
			}

			if strings.TrimSpace(args.SVGMarkup) != "" {
				spec, cleanSVG, err := artstruct.SpecFromSVGMarkup(args.SVGMarkup, args.Name, args.Width, args.Height)
				if err != nil {
					return errResult(err)
				}
				item, rep, compiled, err := a.SaveVectorSVGFromAgent(ctx, args.IllustrationID, *spec, cleanSVG, "create", "illustration_create")
				if err != nil {
					return errResult(err)
				}
				out := map[string]any{
					"illustrationId": item.ID,
					"name":           item.Name,
					"kind":           item.Kind,
					"rev":            item.ArtStruct.Rev,
					"width":          item.Width,
					"height":         item.Height,
					"svgBytes":       len(compiled.PainterlySVG),
					"report":         rep,
				}
				if args.IncludeSvg {
					out["previewSvg"] = compiled.PainterlySVG
				}
				if args.Insert {
					ins, err := targetProj.InsertIllustration(ctx, item.ID, args.ParentID, args.MaxWidth, "agent")
					if err != nil {
						return errResult(err)
					}
					out["inserted"] = ins
					attachPageNotice(ctx, targetProj, ins.NodeID, out)
					return writeResult(targetProj, out)
				}
				return textResult(out)
			}

			action := "create"
			var spec artstruct.Spec
			if args.Spec != nil {
				spec = *args.Spec
			} else if strings.TrimSpace(args.TraceImageData) != "" || strings.TrimSpace(args.TraceImagePath) != "" {
				action = "trace"
				imgBytes, err := loadTraceImageBytes(args.TraceImagePath, args.TraceImageData)
				if err != nil {
					return errResult(err)
				}
				traced, err := artstruct.TraceImageToSpec(imgBytes, artstruct.TraceOptions{
					Name:        args.Name,
					Mode:        args.TraceMode,
					Colors:      args.TraceColors,
					Palette:     args.TracePalette,
					Transparent: args.Transparent,
					Width:       args.Width,
					Height:      args.Height,
					Threshold:   args.TraceThreshold,
					SimplifyPx:  args.TraceSimplifyPx,
					MinAreaPx:   args.TraceMinAreaPx,
					MaxPaths:    args.TraceMaxPaths,
					Despeckle:   args.TraceDespeckle,
					CurveFit:    args.TraceCurveFit,
					InkColor:    args.TraceInkColor,
					PaperColor:  args.TracePaperColor,
				})
				if err != nil {
					return errResult(err)
				}
				spec = *traced
			} else {
				preset := args.Preset
				if strings.TrimSpace(preset) == "" {
					preset = "editorial-color"
				}
				spec = *artstruct.PresetSpec(preset, args.Name, args.Width, args.Height)
			}
			if strings.TrimSpace(args.Name) != "" {
				spec.Title = args.Name
			}
			if args.Width > 0 {
				spec.Frame.Width = args.Width
			}
			if args.Height > 0 {
				spec.Frame.Height = args.Height
			}
			if args.Transparent {
				spec.Frame.Bg = "transparent"
			}
			strict := args.Strict == nil || *args.Strict
			item, rep, compiled, err := a.SaveArtStructFromAgent(ctx, args.IllustrationID, spec, strict, true, action, "illustration_create", nil)
			if err != nil {
				return errMsgResult(fmt.Sprintf("%s | report=%s", err.Error(), mustJSON(rep)))
			}
			out := map[string]any{
				"illustrationId": item.ID,
				"name":           item.Name,
				"kind":           item.Kind,
				"rev":            item.ArtStruct.Rev,
				"width":          item.Width,
				"height":         item.Height,
				"svgBytes":       len(compiled.PainterlySVG),
				"report":         rep,
			}
			if args.IncludeSvg {
				out["previewSvg"] = compiled.PainterlySVG
			}
			if args.Insert {
				ins, err := targetProj.InsertIllustration(ctx, item.ID, args.ParentID, args.MaxWidth, "agent")
				if err != nil {
					return errResult(err)
				}
				out["inserted"] = ins
				attachPageNotice(ctx, targetProj, ins.NodeID, out)
				return writeResult(targetProj, out)
			}
			return textResult(out)
		},
	)

	illustrationsByAction := map[string][]string{
		"list":     {"query", "tag"},
		"get":      {"illustrationId", "mode"},
		"patch":    {"illustrationId", "baseRev", "strict", "ops", "includeSvg"},
		"validate": {"spec"},
		"compile":  {"illustrationId", "include", "insert", "parentId", "maxWidth"},
		"insert":   {"illustrationId", "parentId", "maxWidth"},
	}
	illustrationsKnown := []string{
		"action", "query", "tag", "illustrationId", "mode",
		"baseRev", "strict", "ops", "includeSvg",
		"spec", "include", "insert", "parentId", "maxWidth",
	}

	registerTool(srv, "illustrations",
		`Manage, inspect, validate, patch, compile, and insert artworks in the workspace Illustration Store. action: "list" (default when no target args), "get" (default when illustrationId/mode given), "patch" (default when ops given — omits compiledSvg unless includeSvg: true), "validate" (default when spec given), "compile" (default when include given), or "insert" (default when parentId/maxWidth/insert given).`,
		objSchema(map[string]any{
			"action":         enumProp([]string{"list", "get", "patch", "validate", "compile", "insert"}, `Action: list | get | patch | validate | compile | insert`),
			"query":          strProp("list: optional case-insensitive name/tag filter"),
			"tag":            strProp("list: optional exact tag filter"),
			"illustrationId": strProp("get/patch/compile/insert: illustration ID in the Illustration Store"),
			"mode":           enumProp([]string{"artwork", "value", "structure"}, "get: optional preview SVG mode to return"),
			"baseRev":        intProp(intPtr(1), nil, "patch: optional expected spec revision for optimistic concurrency"),
			"strict":         boolProp("patch: roll back atomically if compositional invariants fail (default true)"),
			"ops": arrProp(map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"op":   enumProp([]string{"replace", "add", "remove"}, "Patch operation"),
					"path": minStrProp(1, "JSON Pointer or [@id='...'] path"),
					"value": map[string]any{
						"oneOf": []any{
							map[string]any{"type": "string"},
							map[string]any{"type": "number"},
							map[string]any{"type": "boolean"},
							map[string]any{"type": "object", "additionalProperties": true},
							map[string]any{"type": "array", "items": map[string]any{}},
							map[string]any{"type": "null"},
						},
						"description": "Value for replace/add (omit for remove)",
					},
				},
				"required": []string{"op", "path"},
			}, intPtr(1), nil, "patch: atomic JSON Patch operations"),
			"includeSvg": boolProp("patch: include compiledSvg XML in response (default false)"),
			"spec": map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"description":          "validate: art-struct/1.0 JSON specification object",
			},
			"include":  enumProp([]string{"summary", "artwork", "all"}, "compile: amount of compiled output to include (default summary)"),
			"insert":   boolProp("compile: if true, also insert the compiled illustration into the active website project"),
			"parentId": strProp("insert/compile: target artboard or container node ID (defaults to first artboard on active page)"),
			"maxWidth": intProp(intPtr(32), intPtr(4096), "insert/compile: optional maximum width in px (aspect ratio preserved)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				Action         string              `json:"action"`
				Query          string              `json:"query"`
				Tag            string              `json:"tag"`
				IllustrationID string              `json:"illustrationId"`
				Mode           string              `json:"mode"`
				BaseRev        *int                `json:"baseRev"`
				Strict         *bool               `json:"strict"`
				Ops            []artstruct.PatchOp `json:"ops"`
				IncludeSvg     bool                `json:"includeSvg"`
				Spec           *artstruct.Spec     `json:"spec"`
				Include        string              `json:"include"`
				Insert         bool                `json:"insert"`
				ParentID       string              `json:"parentId"`
				MaxWidth       *int                `json:"maxWidth"`
			}
			action, obj, err := decodeActionArgs(req.Params.Arguments, illustrationsKnown, "action", illustrationsByAction, func(m map[string]any) (string, error) {
				if _, ok := m["ops"]; ok {
					return "patch", nil
				}
				if _, ok := m["spec"]; ok {
					return "validate", nil
				}
				if _, ok := m["mode"]; ok {
					return "get", nil
				}
				if _, ok := m["include"]; ok {
					return "compile", nil
				}
				if _, ok := m["parentId"]; ok {
					return "insert", nil
				}
				if _, ok := m["maxWidth"]; ok {
					return "insert", nil
				}
				if _, ok := m["insert"]; ok {
					return "insert", nil
				}
				if _, ok := m["illustrationId"]; ok {
					return "get", nil
				}
				return "list", nil
			}, &args)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				list := a.Illustrations.List(args.Query, args.Tag)
				return textResult(map[string]any{"illustrations": list, "count": len(list)})

			case "validate":
				if _, ok := obj["spec"]; !ok || args.Spec == nil {
					return errMsgResult("spec is required")
				}
				rep := artstruct.Validate(args.Spec)
				return textResult(map[string]any{"report": rep})

			case "get":
				if strings.TrimSpace(args.IllustrationID) == "" {
					return errMsgResult("illustrationId is required")
				}
				if err := checkEnum("mode", args.Mode, "artwork", "value", "structure"); err != nil {
					return errResult(err)
				}
				item, err := a.Illustrations.Get(args.IllustrationID)
				if err != nil {
					return errResult(err)
				}
				if item.ArtStruct == nil {
					return errMsgResult("Illustration has no artStruct specification")
				}
				a.EmitIllustrationActivity(ctx, item, "inspect", "agent", "illustrations", nil)
				out := map[string]any{
					"illustrationId": item.ID,
					"name":           item.Name,
					"artStruct":      item.ArtStruct,
					"report":         artstruct.Validate(item.ArtStruct),
				}
				if args.Mode != "" {
					svg, plan, _, err := a.PreviewArtStruct(args.IllustrationID, args.Mode)
					if err != nil {
						return errResult(err)
					}
					out["mode"] = args.Mode
					out["svg"] = svg
					out["brushPassCount"] = len(plan)
				}
				return textResult(out)

			case "patch":
				if strings.TrimSpace(args.IllustrationID) == "" {
					return errMsgResult("illustrationId is required")
				}
				if len(args.Ops) == 0 {
					return errMsgResult("ops must have at least 1 entry")
				}
				strict := args.Strict == nil || *args.Strict
				item, rep, compiled, err := a.PatchArtStructWithActivity(ctx, args.IllustrationID, args.Ops, args.BaseRev, strict, "agent", "illustrations")
				if err != nil {
					return errMsgResult(fmt.Sprintf("%s | report=%s", err.Error(), mustJSON(rep)))
				}
				out := map[string]any{
					"illustrationId": item.ID,
					"rev":            item.ArtStruct.Rev,
					"report":         rep,
					"brushPassCount": len(compiled.BrushPlan),
					"svgBytes":       len(compiled.PainterlySVG),
				}
				if args.IncludeSvg {
					out["compiledSvg"] = compiled.PainterlySVG
				}
				return textResult(out)

			case "compile":
				if strings.TrimSpace(args.IllustrationID) == "" {
					return errMsgResult("illustrationId is required")
				}
				if err := checkEnum("include", args.Include, "summary", "artwork", "all"); err != nil {
					return errResult(err)
				}
				if !args.Insert && (rawPresent(req.Params.Arguments, "parentId") || rawPresent(req.Params.Arguments, "maxWidth")) {
					return errMsgResult("parentId and maxWidth require insert: true")
				}
				item, err := a.Illustrations.Get(args.IllustrationID)
				if err != nil {
					return errResult(err)
				}
				if item.ArtStruct == nil {
					return errMsgResult("Illustration has no artStruct specification")
				}
				var targetProj *app.Project
				if args.Insert {
					targetProj = a.ProjectFrom(ctx)
					if targetProj == nil {
						targetProj = a.Active()
					}
					if targetProj == nil {
						return errMsgResult("No project open to insert illustration into")
					}
				}
				saved, rep, compiled, err := a.SaveArtStructFromAgent(ctx, item.ID, *item.ArtStruct, false, true, "compile", "illustrations", nil)
				if err != nil {
					return errResult(err)
				}
				out := map[string]any{
					"illustrationId": saved.ID,
					"rev":            saved.ArtStruct.Rev,
					"report":         rep,
					"brushPassCount": len(compiled.BrushPlan),
					"svgBytes":       len(compiled.PainterlySVG),
				}
				switch args.Include {
				case "artwork":
					out["painterlySvg"] = compiled.PainterlySVG
				case "all":
					out["compiled"] = compiled
				}
				if args.Insert {
					ins, err := targetProj.InsertIllustration(ctx, saved.ID, args.ParentID, args.MaxWidth, "agent")
					if err != nil {
						return errResult(err)
					}
					out["inserted"] = ins
					attachPageNotice(ctx, targetProj, ins.NodeID, out)
					return writeResult(targetProj, out)
				}
				return textResult(out)

			case "insert":
				if strings.TrimSpace(args.IllustrationID) == "" {
					return errMsgResult("illustrationId is required")
				}
				p := a.ProjectFrom(ctx)
				if p == nil {
					p = a.Active()
				}
				if p == nil {
					return errMsgResult("No project open")
				}
				res, err := p.InsertIllustration(ctx, args.IllustrationID, args.ParentID, args.MaxWidth, "agent")
				if err != nil {
					return errResult(err)
				}
				out := map[string]any{
					"nodeId":         res.NodeID,
					"illustrationId": res.Illustration,
					"name":           res.Name,
					"kind":           res.Kind,
				}
				if res.AssetURL != "" {
					out["assetUrl"] = res.AssetURL
				}
				attachPageNotice(ctx, p, res.NodeID, out)
				return writeResult(p, out)
			}
			return errMsgResult("Unhandled action")
		},
	)
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func loadTraceImageBytes(imagePath, imageData string) ([]byte, error) {
	if b64 := strings.TrimSpace(imageData); b64 != "" {
		if idx := strings.Index(b64, ";base64,"); idx >= 0 {
			b64 = b64[idx+len(";base64,"):]
		}
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, fmt.Errorf("invalid traceImageData base64: %w", err)
		}
		if len(raw) > 25<<20 {
			return nil, fmt.Errorf("traceImageData exceeds 25MB limit")
		}
		return raw, nil
	}
	cleanPath := filepath.Clean(strings.TrimSpace(imagePath))
	if cleanPath == "" || cleanPath == "." {
		return nil, fmt.Errorf("traceImagePath or traceImageData is required")
	}
	info, err := os.Stat(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("stat traceImagePath: %w", err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("traceImagePath must point to an image file, not a directory")
	}
	if info.Size() > 25<<20 {
		return nil, fmt.Errorf("traceImagePath exceeds 25MB limit")
	}
	return os.ReadFile(cleanPath)
}
