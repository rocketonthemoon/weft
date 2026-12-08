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
	"github.com/rocketonthemoon/weft/internal/projects"
	"github.com/rocketonthemoon/weft/internal/types"
)

// SaveArtStruct validates (unless strict=false), compiles deterministic SVGs + BrushPlan,
// stores the illustration (preserving existing layers/assets when id is set), and broadcasts SSE updates.
func (a *App) SaveArtStruct(id string, spec artstruct.Spec, strict, compile bool) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	return a.saveArtStructWithActivity(context.Background(), id, spec, strict, compile, "", "save", "ui", "art_struct", nil)
}

// SaveArtStructFromAgent validates, compiles, stores, and broadcasts agentic Follow metadata over SSE.
func (a *App) SaveArtStructFromAgent(ctx context.Context, id string, spec artstruct.Spec, strict, compile bool, action, tool string, nodeIDs []string) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	return a.saveArtStructWithActivity(ctx, id, spec, strict, compile, "", action, "agent", tool, nodeIDs)
}

// SaveVectorSVGFromAgent saves verbatim sanitized vector SVG markup wrapped with a companion ArtStruct spec and broadcasts SSE Follow metadata.
func (a *App) SaveVectorSVGFromAgent(ctx context.Context, id string, spec artstruct.Spec, svgMarkup, action, tool string) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	return a.saveArtStructWithActivity(ctx, id, spec, false, false, svgMarkup, action, "agent", tool, nil)
}

func (a *App) saveArtStructWithActivity(ctx context.Context, id string, spec artstruct.Spec, strict, compile bool, overrideSVG, action, source, tool string, nodeIDs []string) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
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
	switch spec.Medium.Style {
	case "painterly-vector", "editorial-ink", "editorial-color", "flat-vector", "duotone-vector":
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
	svgMarkup := strings.TrimSpace(overrideSVG)
	if compile && svgMarkup == "" {
		res := artstruct.CompileAll(&spec)
		compiled = &res
		svgMarkup = res.PainterlySVG
	} else if svgMarkup != "" {
		res := artstruct.CompileAll(&spec)
		res.PainterlySVG = svgMarkup
		compiled = &res
		kind = "vector"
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
	if len(nodeIDs) == 0 && strings.TrimSpace(spec.Intent.ClimaxNode) != "" {
		nodeIDs = []string{spec.Intent.ClimaxNode}
	}
	a.EmitIllustrationActivity(ctx, saved, action, source, tool, nodeIDs)
	return saved, rep, compiled, nil
}

// PatchArtStruct applies atomic RFC 6902 / ID-addressed JSON Patches to an existing illustration's ArtStruct spec.
func (a *App) PatchArtStruct(id string, ops []artstruct.PatchOp, baseRev *int, strict bool) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
	return a.PatchArtStructWithActivity(context.Background(), id, ops, baseRev, strict, "ui", "art_struct_patch")
}

// PatchArtStructWithActivity applies atomic ArtStruct patches and tags SSE Follow metadata with source & agent attribution.
func (a *App) PatchArtStructWithActivity(ctx context.Context, id string, ops []artstruct.PatchOp, baseRev *int, strict bool, source, tool string) (*illustrations.Item, artstruct.Report, *artstruct.CompileResult, error) {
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
	nodeIDs := extractArtStructPatchNodeIDs(ops)
	if source == "agent" {
		return a.SaveArtStructFromAgent(ctx, id, *next, strict, true, "patch", tool, nodeIDs)
	}
	return a.saveArtStructWithActivity(ctx, id, *next, strict, true, "", "patch", source, tool, nodeIDs)
}

// EmitIllustrationActivity broadcasts an enriched "illustrations" SSE frame and records live MCP presence when available.
func (a *App) EmitIllustrationActivity(ctx context.Context, item *illustrations.Item, action, source, tool string, nodeIDs []string) {
	if a == nil || item == nil {
		return
	}
	if source == "" {
		source = "ui"
	}
	agentID := "default"
	agentName := "Agent"
	agentColor := "#7c3aed"
	if ctx != nil {
		if store := history.MCPFromContext(ctx); store != nil && store.Agent != nil {
			if store.Agent.ID != "" {
				agentID = store.Agent.ID
			}
			if store.Agent.Name != "" {
				agentName = store.Agent.Name
			}
			if store.Agent.Color != "" {
				agentColor = store.Agent.Color
			}
		}
		if source == "agent" {
			if p := a.ProjectFrom(ctx); p != nil {
				p.Presence.NoteMCPActivity(ctx, tool, item.Name)
			} else if act := a.Active(); act != nil {
				act.Presence.NoteMCPActivity(ctx, tool, item.Name)
			}
		}
	}
	rev := 0
	if item.ArtStruct != nil {
		rev = item.ArtStruct.Rev
	}
	if a.SSE != nil {
		payload := map[string]any{
			"id":     item.ID,
			"name":   item.Name,
			"kind":   item.Kind,
			"rev":    rev,
			"action": action,
			"source": source,
			"tool":   tool,
		}
		if source == "agent" {
			payload["agentId"] = agentID
			payload["agentName"] = agentName
			payload["agentColor"] = agentColor
		}
		if len(nodeIDs) > 0 {
			payload["nodeIds"] = nodeIDs
		}
		a.SSE.SendEvent("illustrations", payload)
	}
}

func extractArtStructPatchNodeIDs(ops []artstruct.PatchOp) []string {
	seen := make(map[string]bool)
	var out []string
	for _, op := range ops {
		p := op.Path
		const prefix = "[@id='"
		for {
			idx := strings.Index(p, prefix)
			if idx < 0 {
				break
			}
			rest := p[idx+len(prefix):]
			end := strings.IndexByte(rest, '\'')
			if end < 0 {
				break
			}
			id := rest[:end]
			if id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
			p = rest[end+1:]
		}
	}
	return out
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
		pageID := a.ResolvePageID(ctx)
		if doc != nil {
			if root := doc.Nodes[pageID]; root != nil {
				if len(root.Children) > 0 {
					targetParent = root.Children[0]
				} else {
					targetParent = pageID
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

// OpenIllustrationResult describes the temporary separate project created for viewing or editing a stored illustration.
type OpenIllustrationResult struct {
	ProjectID  string `json:"projectId"`
	Name       string `json:"name"`
	ArtboardID string `json:"artboardId"`
	NodeID     string `json:"nodeId"`
}

// OpenIllustrationTempProject opens an independent copy of a stored illustration inside a temporary (placeholder) project.
// The project stays hidden from saved projects and is discarded when closed/restarted unless the user edits it.
func (a *App) OpenIllustrationTempProject(ctx context.Context, illID, source string) (OpenIllustrationResult, error) {
	if source == "" {
		source = "ui"
	}
	item, err := a.Illustrations.Get(illID)
	if err != nil {
		return OpenIllustrationResult{}, err
	}

	openTrue := true
	ref, err := a.Projects.CreateProject(ctx, item.Name, projects.CreateProjectOpts{
		Open:        &openTrue,
		Source:      source,
		Placeholder: true,
	})
	if err != nil {
		return OpenIllustrationResult{}, err
	}
	a.Projects.DropPlaceholders(ctx, ref.ID, source)

	cleanup := func() {
		_, _ = a.Projects.DeleteProject(ctx, ref.ID, source)
	}

	proj, release, err := a.Use(ref.ID)
	if err != nil {
		cleanup()
		return OpenIllustrationResult{}, err
	}
	defer release()

	w := item.Width
	h := item.Height
	if w <= 0 {
		w = 512
	}
	if h <= 0 {
		h = 512
	}

	doc := proj.PublishedState()
	if doc == nil {
		cleanup()
		return OpenIllustrationResult{}, model.NewHttpError(500, "Failed to initialize temporary project")
	}
	ab, err := proj.CreateNode(ctx, CreateNodeInput{
		ParentID: doc.RootID,
		Tag:      "section",
		Name:     item.Name,
		Styles: map[string]any{
			"position":        "absolute",
			"left":            0,
			"top":             0,
			"width":           w,
			"height":          h,
			"backgroundColor": "#ffffff",
		},
	}, source, nil)
	if err != nil {
		cleanup()
		return OpenIllustrationResult{}, err
	}

	ins, err := proj.InsertIllustration(ctx, item.ID, ab.ID, nil, source)
	if err != nil {
		cleanup()
		return OpenIllustrationResult{}, err
	}

	proj.History.ResetTimeline()
	if err := a.Projects.SetPlaceholder(ref.ID, true); err != nil {
		return OpenIllustrationResult{}, err
	}

	return OpenIllustrationResult{
		ProjectID:  ref.ID,
		Name:       ref.Name,
		ArtboardID: ab.ID,
		NodeID:     ins.NodeID,
	}, nil
}

// Keep reference to types.Layer import clean if refactored.
var _ *types.Layer
