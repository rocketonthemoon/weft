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
	registerTool(srv, "list_illustrations",
		"List saved artworks in the workspace Illustration Store (including whether each has a deterministic art-struct specification).",
		objSchema(map[string]any{
			"query": strProp("Optional case-insensitive name/tag filter"),
			"tag":   strProp("Optional exact tag filter"),
		}),
		readAnnotations,
		func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				Query string `json:"query"`
				Tag   string `json:"tag"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &args)
			list := a.Illustrations.List(args.Query, args.Tag)
			return textResult(map[string]any{"illustrations": list, "count": len(list)})
		},
	)

	registerTool(srv, "art_struct_validate",
		"Dry-run validate an art-struct/1.0 JSON specification and return schema diagnostics, compositional invariant warnings, and contrast/negative-space metrics without modifying the Store.",
		objSchema(map[string]any{
			"spec": map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"description":          "art-struct/1.0 JSON specification object",
			},
		}, "spec"),
		readAnnotations,
		func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				Spec artstruct.Spec `json:"spec"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
			}
			rep := artstruct.Validate(&args.Spec)
			return textResult(map[string]any{"report": rep})
		},
	)

	registerTool(srv, "art_struct_create",
		"Create (or replace) a clean website-ready vector SVG illustration in the Illustration Store (supports monochrome 'editorial-ink' or colored 'editorial-color'/'spot-vector'/'hero-vector', raw svgMarkup, or pixel-tracing from traceImagePath/traceImageData with traceMode 'mono' | 'color').",
		objSchema(map[string]any{
			"preset":         enumProp([]string{"editorial-color", "editorial-ink", "spot-vector", "hero-vector"}, "Vector illustration preset when spec/svgMarkup/trace options are omitted (default editorial-color)"),
			"name":           strProp("Illustration title"),
			"width":          intProp(intPtr(64), intPtr(8192), "Optional SVG viewport width"),
			"height":         intProp(intPtr(64), intPtr(8192), "Optional SVG viewport height"),
			"illustrationId": strProp("Optional existing illustrationId to replace/update"),
			"svgMarkup":      strProp("Optional raw clean <svg>...</svg> markup (supports colored or monochrome vector illustrations) saved directly as a reusable website SVG"),
			"traceImagePath": strProp("Optional local PNG/JPEG/GIF file path to vectorize into crisp SVG paths"),
			"traceImageData": strProp("Optional base64 or data URL raster image to vectorize into crisp SVG paths"),
			"traceMode":       enumProp([]string{"mono", "color"}, "Vectorization mode: 'mono' (single-color ink linework) or 'color' (quantized flat editorial colors + outlines)"),
			"traceColors":     intProp(intPtr(2), intPtr(32), "Number of flat color bands when traceMode='color' (2..32; omitted auto-detects flat-shaded palette or defaults to 6)"),
			"tracePalette":    arrProp(minStrProp(4, "Hex color (#rrggbb or #rgb)"), intPtr(1), intPtr(32), "Optional locked hex palette for color tracing (overrides k-means centroids)"),
			"traceThreshold":  intProp(intPtr(1), intPtr(254), "Luminance ink cutoff (1..254, default 140) for monochrome tracing"),
			"traceSimplifyPx": numProp(floatPtr(0.05), floatPtr(10.0), false, "Contour simplification / cubic curve-fit tolerance in source pixels (default 0.55; 0.25 for pixel-exact)"),
			"traceMinAreaPx":  numProp(floatPtr(0.1), floatPtr(1000.0), false, "Minimum contour loop shoelace area in px^2 (default 1.2)"),
			"traceMaxPaths":   intProp(intPtr(10), intPtr(10000), "Cap on kept contour loops per layer (default 1200)"),
			"traceDespeckle":  intProp(intPtr(0), intPtr(128), "Minimum island area in px to keep before absorbing noise specks into neighbors (default 4; 0 disables)"),
			"traceCurveFit":   boolProp("Fit smooth corner-preserving cubic Béziers (default true; false emits linear polylines)"),
			"traceInkColor":   strProp("Optional hex fill color for monochrome ink tracing (default '#111111')"),
			"tracePaperColor": strProp("Optional background hex color to match/preserve (default '#ffffff', or 'transparent')"),
			"transparent":     boolProp("Use a transparent SVG background instead of paper white when creating/tracing"),
			"spec": map[string]any{
				"type":                 "object",
				"additionalProperties": true,
				"description":          "Optional full art-struct/1.0 vector specification object",
			},
			"strict": boolProp("Reject if strict compositional invariants fail (default true)"),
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
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
			}
			if strings.TrimSpace(args.SVGMarkup) != "" {
				spec, cleanSVG, err := artstruct.SpecFromSVGMarkup(args.SVGMarkup, args.Name, args.Width, args.Height)
				if err != nil {
					return errResult(err)
				}
				item, rep, compiled, err := a.SaveVectorSVGFromAgent(ctx, args.IllustrationID, *spec, cleanSVG, "create", "art_struct_create")
				if err != nil {
					return errResult(err)
				}
				return textResult(map[string]any{
					"illustrationId": item.ID,
					"name":           item.Name,
					"kind":           item.Kind,
					"rev":            item.ArtStruct.Rev,
					"report":         rep,
					"previewSvg":     compiled.PainterlySVG,
				})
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
			item, rep, compiled, err := a.SaveArtStructFromAgent(ctx, args.IllustrationID, spec, strict, true, action, "art_struct_create", nil)
			if err != nil {
				return errMsgResult(fmt.Sprintf("%s | report=%s", err.Error(), mustJSON(rep)))
			}
			return textResult(map[string]any{
				"illustrationId": item.ID,
				"name":           item.Name,
				"kind":           item.Kind,
				"rev":            item.ArtStruct.Rev,
				"report":         rep,
				"previewSvg":     compiled.PainterlySVG,
			})
		},
	)

	registerTool(srv, "art_struct_get",
		"Inspect a saved illustration's art-struct/1.0 spec, compositional validation report, and optional SVG preview (artwork, value, or structure).",
		objSchema(map[string]any{
			"illustrationId": minStrProp(1, "Illustration ID in the Illustration Store"),
			"mode":           enumProp([]string{"artwork", "value", "structure"}, "Optional preview SVG mode to return"),
		}, "illustrationId"),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				IllustrationID string `json:"illustrationId"`
				Mode           string `json:"mode"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
			}
			item, err := a.Illustrations.Get(args.IllustrationID)
			if err != nil {
				return errResult(err)
			}
			if item.ArtStruct == nil {
				return errMsgResult("Illustration has no artStruct specification")
			}
			a.EmitIllustrationActivity(ctx, item, "inspect", "agent", "art_struct_get", nil)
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
		},
	)

	registerTool(srv, "art_struct_patch",
		"Apply atomic JSON Patch operations (supports both numeric array indices and ID predicates like `/layout/actors[@id='sitter']/contrastBudget`) to iterate on a stored art-struct illustration without regenerating it.",
		objSchema(map[string]any{
			"illustrationId": minStrProp(1, "Illustration ID to patch"),
			"baseRev":        intProp(intPtr(1), nil, "Optional expected spec revision for optimistic concurrency"),
			"strict":         boolProp("Roll back atomically if compositional invariants fail (default true)"),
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
			}, intPtr(1), nil, "Patch operations to apply atomically"),
		}, "illustrationId", "ops"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				IllustrationID string              `json:"illustrationId"`
				BaseRev        *int                `json:"baseRev"`
				Strict         *bool               `json:"strict"`
				Ops            []artstruct.PatchOp `json:"ops"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
			}
			strict := args.Strict == nil || *args.Strict
			item, rep, compiled, err := a.PatchArtStructWithActivity(ctx, args.IllustrationID, args.Ops, args.BaseRev, strict, "agent", "art_struct_patch")
			if err != nil {
				return errMsgResult(fmt.Sprintf("%s | report=%s", err.Error(), mustJSON(rep)))
			}
			return textResult(map[string]any{
				"illustrationId": item.ID,
				"rev":            item.ArtStruct.Rev,
				"report":         rep,
				"brushPassCount": len(compiled.BrushPlan),
				"compiledSvg":    compiled.PainterlySVG,
			})
		},
	)

	registerTool(srv, "art_struct_compile",
		"Deterministically compile a stored art-struct/1.0 illustration into Structure, Value, and Painterly SVGs + seeded BrushPlan, and optionally insert directly into a website artboard.",
		objSchema(map[string]any{
			"illustrationId": minStrProp(1, "Illustration ID to compile"),
			"include":        enumProp([]string{"summary", "artwork", "all"}, "Amount of compiled output to include (default summary)"),
			"insert":         boolProp("If true, also insert the compiled illustration into the active website project"),
			"parentId":       strProp("Target artboard or container id when insert=true"),
			"maxWidth":       intProp(intPtr(32), intPtr(4096), "Optional display width cap when insert=true"),
		}, "illustrationId"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				IllustrationID string `json:"illustrationId"`
				Include        string `json:"include"`
				Insert         bool   `json:"insert"`
				ParentID       string `json:"parentId"`
				MaxWidth       *int   `json:"maxWidth"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
			}
			item, err := a.Illustrations.Get(args.IllustrationID)
			if err != nil {
				return errResult(err)
			}
			if item.ArtStruct == nil {
				return errMsgResult("Illustration has no artStruct specification")
			}
			saved, rep, compiled, err := a.SaveArtStructFromAgent(ctx, item.ID, *item.ArtStruct, false, true, "compile", "art_struct_compile", nil)
			if err != nil {
				return errResult(err)
			}
			out := map[string]any{
				"illustrationId": saved.ID,
				"rev":            saved.ArtStruct.Rev,
				"report":         rep,
				"brushPassCount": len(compiled.BrushPlan),
			}
			switch args.Include {
			case "artwork":
				out["painterlySvg"] = compiled.PainterlySVG
			case "all":
				out["compiled"] = compiled
			}
			if args.Insert {
				p := a.ProjectFrom(ctx)
				if p == nil {
					p = a.Active()
				}
				if p == nil {
					return errMsgResult("No project open to insert illustration into")
				}
				ins, err := p.InsertIllustration(ctx, saved.ID, args.ParentID, args.MaxWidth, "agent")
				if err != nil {
					return errResult(err)
				}
				out["inserted"] = ins
			}
			return textResult(out)
		},
	)

	registerTool(srv, "insert_illustration",
		"Insert an artwork from the workspace Illustration Store into the active website project (bundles PNG composites or editable SVG).",
		objSchema(map[string]any{
			"illustrationId": minStrProp(1, "Illustration ID in the Illustration Store"),
			"parentId":       strProp("Target artboard or container node ID (defaults to first artboard on active page)"),
			"maxWidth":       intProp(intPtr(32), intPtr(4096), "Optional maximum width in px (aspect ratio preserved)"),
		}, "illustrationId"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				IllustrationID string `json:"illustrationId"`
				ParentID       string `json:"parentId"`
				MaxWidth       *int   `json:"maxWidth"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return errResult(err)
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
