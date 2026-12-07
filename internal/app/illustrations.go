package app

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/rocketonthemoon/weft/internal/assets"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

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

	// Pure vector illustrations preserve editable <svg> nodes when SVGMarkup is present.
	if item.Kind == "vector" && strings.TrimSpace(item.SVGMarkup) != "" {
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
