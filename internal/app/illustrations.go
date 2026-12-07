package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/rocketonthemoon/weft/internal/artstruct"
	"github.com/rocketonthemoon/weft/internal/assets"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/illustrations"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

// SaveArtStruct validates (unless strict=false), compiles deterministic SVGs + BrushPlan,
// stores the illustration (preserving existing layers/assets when id is set), and broadcasts SSE updates.
func (a *App) SaveArtStruct(id string, spec artstruct.Spec, strict, compile bool) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	if strings.TrimSpace(spec.Version) == "" {
		spec.Version = artstruct.Version
	}
	if spec.Rev <= 0 {
		spec.Rev = 1
	}
	rep := artstruct.Validate(&spec)
	if strict && !rep.Valid {
		msg := "art-struct validation failed"
		if len(rep.Errors) > 0 {
			msg = fmt.Sprintf("%s: %s", rep.Errors[0].Path, rep.Errors[0].Message)
		}
		return nil, rep, nil, model.NewHttpError(400, msg)
	}

	var prevLayers []illustrations.SaveLayerInput
	kind := "hybrid"
	if spec.Medium.Style == "painterly-vector" || spec.Medium.Style == "editorial-ink" {
		kind = "vector"
	}
	if id != "" {
		if existing, err := a.Illustrations.Get(id); err == nil && existing != nil {
			for _, l := range existing.Layers {
				prevLayers = append(prevLayers, illustrations.SaveLayerInput{
					ID: l.ID, Name: l.Name, Type: l.Type, Visible: l.Visible, Locked: l.Locked,
					AlphaLock: l.AlphaLock, ClipBelow: l.ClipBelow, Opacity: l.Opacity, BlendMode: l.BlendMode,
					AssetFile: l.AssetFile, SVGMarkup: l.SVGMarkup,
				})
			}
			if existing.Kind == "paint" || existing.Kind == "hybrid" {
				kind = existing.Kind
			}
		}
	}

	var compiled *artstruct.CompileResult
	svgMarkup := ""
	if compile {
		res := artstruct.CompileAll(&spec)
		compiled = &res
		svgMarkup = res.PainterlySVG
	}

	saved, err := a.Illustrations.Save(illustrations.SaveInput{
		ID:        id,
		Name:      model.CleanName(spec.Title, "Structured Illustration"),
		Kind:      kind,
		Width:     spec.Frame.Width,
		Height:    spec.Frame.Height,
		SVGMarkup: svgMarkup,
		Layers:    prevLayers,
		ArtStruct: &spec,
	})
	if err != nil {
		return nil, rep, compiled, err
	}
	if a.SSE != nil {
		a.SSE.SendEvent("illustrations", map[string]any{"id": saved.ID, "rev": spec.Rev})
	}
	return saved, rep, compiled, nil
}

// PatchArtStruct applies atomic RFC 6902 / ID-addressed JSON Patches to an existing illustration's ArtStruct spec.
func (a *App) PatchArtStruct(id string, ops []artstruct.PatchOp, baseRev *int, strict bool) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	item, err := a.Illustrations.Get(id)
	if err != nil {
		return nil, artstruct.Report{}, nil, err
	}
	if item.ArtStruct == nil {
		return nil, artstruct.Report{}, nil, model.NewHttpError(400, "Illustration has no artStruct specification")
	}
	next, rep, err := artstruct.ApplyPatch(item.ArtStruct, ops, baseRev, strict)
	if err != nil {
		return nil, rep, nil, model.NewHttpError(400, err.Error())
	}
	return a.SaveArtStruct(id, *next, strict, true)
}

// PreviewArtStruct compiles Artwork, Value, or Structure preview SVG + deterministic BrushPlan for an illustration.
func (a *App) PreviewArtStruct(id, mode string) (string, []artstruct.BrushPass, artstruct.Report, error) {
	item, err := a.Illustrations.Get(id)
	if err != nil {
		return "", nil, artstruct.Report{}, err
	}
	if item.ArtStruct == nil {
		return "", nil, artstruct.Report{}, model.NewHttpError(400, "Illustration has no artStruct specification")
	}
	rep := artstruct.Validate(item.ArtStruct)
	compiled := artstruct.CompileAll(item.ArtStruct)
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "structure":
		return compiled.StructureSVG, compiled.BrushPlan, rep, nil
	case "value":
		return compiled.ValueSVG, compiled.BrushPlan, rep, nil
	default:
		return compiled.PainterlySVG, compiled.BrushPlan, rep, nil
	}
}

// InsertIllustrationResult summarizes the layer(s) inserted into a website project.
type InsertIllustrationResult struct {
	NodeID       string `json:"nodeId"`
	Illustration string `json:"illustrationId"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	AssetURL     string `json:"assetUrl,omitempty"`
}

// InsertIllustration instantiates a saved Illustration Store entry into this project.
// Raster composites are copied into the workspace asset library so exports stay self-contained.
func (a *Project) InsertIllustration(ctx context.Context, illID, parentID string, maxW *int, source string) (InsertIllustrationResult, error) {
	if source == "" {
		source = "ui"
	}
	item, err := a.Illustrations.Get(illID)
	if err != nil {
		return InsertIllustrationResult{}, err
	}

	targetParent := strings.TrimSpace(parentID)
	if targetParent == "" {
		doc := a.PublishedState()
		if doc != nil {
			if root := doc.Nodes[doc.RootID]; root != nil {
				if len(root.Children) > 0 {
					targetParent = root.Children[0]
				} else {
					targetParent = doc.RootID
				}
			}
		}
	}
	if targetParent == "" {
		return InsertIllustrationResult{}, model.NewHttpError(400, "No target artboard or page available")
	}

	w := item.Width
	h := item.Height
	if w <= 0 {
		w = 400
	}
	if h <= 0 {
		h = 400
	}
	if maxW != nil && *maxW > 0 && w > *maxW {
		scale := float64(*maxW) / float64(w)
		w = *maxW
		h = max(1, int(float64(h)*scale+0.5))
	}

	// Preserve editable <svg> nodes when Kind is vector or when no raster composite has been rendered yet.
	if (item.Kind == "vector" || item.CompositeAsset == "") && strings.TrimSpace(item.SVGMarkup) != "" {
		res, err := a.WriteHTML(ctx, WriteHTMLOpts{
			ParentID: targetParent,
			HTML:     item.SVGMarkup,
		}, source)
		if err != nil {
			return InsertIllustrationResult{}, err
		}
		if len(res.Created) > 0 {
			nid := res.Created[0].ID
			_, _ = a.UpdateNode(ctx, nid, map[string]any{
				"name": item.Name,
				"styles": map[string]any{
					"width":  fmt.Sprintf("%dpx", w),
					"height": fmt.Sprintf("%dpx", h),
				},
			}, source, nil)
			return InsertIllustrationResult{
				NodeID:       nid,
				Illustration: item.ID,
				Name:         item.Name,
				Kind:         item.Kind,
			}, nil
		}
	}

	if item.CompositeAsset == "" {
		return InsertIllustrationResult{}, model.NewHttpError(400, "Illustration has no composite image or SVG markup")
	}
	assetPath, ok := a.Illustrations.AssetPath(item.ID, item.CompositeAsset)
	if !ok {
		return InsertIllustrationResult{}, model.NewHttpError(404, "Illustration composite image file missing")
	}
	data, err := os.ReadFile(assetPath)
	if err != nil {
		return InsertIllustrationResult{}, err
	}
	slug := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, strings.ToLower(item.Name))
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "illustration"
	}
	ext := "png"
	mimeType := "image/png"
	if strings.HasSuffix(strings.ToLower(item.CompositeAsset), ".webp") {
		ext = "webp"
		mimeType = "image/webp"
	}
	assetEntry, err := a.AddAssetUpload(assets.AddUploadOptions{
		FileName: fmt.Sprintf("%s.%s", slug, ext),
		Data:     data,
		Mime:     mimeType,
		Kind:     "asset",
	})
	if err != nil {
		return InsertIllustrationResult{}, err
	}

	publicBase := strings.TrimRight(a.Config().PublicURL, "/")
	assetURL := publicBase + "/api/assets/" + assetEntry.File

	node, err := a.CreateNode(ctx, CreateNodeInput{
		ParentID: targetParent,
		Tag:      "img",
		Name:     item.Name,
		Attrs: map[string]any{
			"src": assetURL,
			"alt": item.Name,
		},
		Styles: map[string]any{
			"width":     w,
			"height":    h,
			"objectFit": "contain",
		},
	}, source, &history.EditMeta{Tool: "Insert illustration", Target: item.Name})
	if err != nil {
		return InsertIllustrationResult{}, err
	}
	return InsertIllustrationResult{
		NodeID:       node.ID,
		Illustration: item.ID,
		Name:         item.Name,
		Kind:         item.Kind,
		AssetURL:     assetURL,
	}, nil
}

// Keep reference to types.Layer import clean if refactored.
var _ *types.Layer
