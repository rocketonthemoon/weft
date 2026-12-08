package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/artstruct"
	"github.com/rocketonthemoon/weft/internal/illustrations"
	"github.com/rocketonthemoon/weft/internal/model"
)

type illustrationMetaResp struct {
	illustrations.Meta
	CompositeURL string `json:"compositeUrl,omitempty"`
	PreviewURL   string `json:"previewUrl,omitempty"`
}

const inlinePreviewSVGMaxBytes = 4 << 10 // Keep list metadata compact; larger previews load from /preview.svg.

func toMetaResp(publicURL string, m illustrations.Meta) illustrationMetaResp {
	r := illustrationMetaResp{Meta: m}
	if m.CompositeAsset != "" {
		r.CompositeURL = publicURL + "/api/illustrations/" + m.ID + "/assets/" + m.CompositeAsset
	}
	if strings.TrimSpace(m.PreviewSVG) != "" {
		r.PreviewURL = publicURL + "/api/illustrations/" + m.ID + "/preview.svg"
		if m.UpdatedAt != "" {
			r.PreviewURL += "?v=" + url.QueryEscape(m.UpdatedAt)
		}
		if len(m.PreviewSVG) > inlinePreviewSVGMaxBytes {
			r.Meta.PreviewSVG = ""
		}
	}
	return r
}

func registerIllustrationRoutes(mux *http.ServeMux, a *app.App) {
	publicURL := strings.TrimRight(a.Config().PublicURL, "/")

	mux.HandleFunc("GET /api/illustrations", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		q := r.URL.Query()
		list := a.Illustrations.List(q.Get("q"), q.Get("tag"))
		out := make([]illustrationMetaResp, len(list))
		for i, m := range list {
			out[i] = toMetaResp(publicURL, m)
		}
		return out, nil
	}))

	mux.HandleFunc("GET /api/illustrations/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		item, err := a.Illustrations.Get(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		type layerResp struct {
			illustrations.PlaygroundLayer
			AssetURL string `json:"assetUrl,omitempty"`
		}
		layers := make([]layerResp, len(item.Layers))
		for i, l := range item.Layers {
			lr := layerResp{PlaygroundLayer: l}
			if l.AssetFile != "" {
				lr.AssetURL = publicURL + "/api/illustrations/" + item.ID + "/assets/" + l.AssetFile
			}
			layers[i] = lr
		}
		return struct {
			illustrationMetaResp
			SVGMarkup string           `json:"svgMarkup,omitempty"`
			Layers    []layerResp      `json:"layers"`
			ArtStruct *artstruct.Spec  `json:"artStruct,omitempty"`
		}{
			illustrationMetaResp: toMetaResp(publicURL, item.Meta),
			SVGMarkup:            item.SVGMarkup,
			Layers:               layers,
			ArtStruct:            item.ArtStruct,
		}, nil
	}))

	mux.HandleFunc("POST /api/illustrations", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		raw, err := readLimitedBody(r, maxJSONBodyBytes, "Illustration payload too large")
		if err != nil {
			return nil, err
		}
		var in illustrations.SaveInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, "Invalid JSON body")
		}
		saved, err := a.Illustrations.Save(in)
		if err != nil {
			return nil, err
		}
		if a.SSE != nil {
			a.SSE.SendEvent("illustrations", map[string]any{
				"id":     saved.ID,
				"name":   saved.Name,
				"kind":   saved.Kind,
				"action": "save",
				"source": "ui",
			})
		}
		return toMetaResp(publicURL, saved.Meta), nil
	}))

	mux.HandleFunc("POST /api/illustrations/art-struct/trace", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		raw, err := readLimitedBody(r, 20<<20, "Trace image payload too large")
		if err != nil {
			return nil, err
		}
		var body struct {
			ImageData      string   `json:"imageData"`
			Name           string   `json:"name"`
			Mode           string   `json:"mode"`
			Colors         int      `json:"colors"`
			Palette        []string `json:"palette"`
			Transparent    bool     `json:"transparent"`
			Width          int      `json:"width"`
			Height         int      `json:"height"`
			Threshold      int      `json:"threshold"`
			SimplifyPx     float64  `json:"simplifyPx"`
			MinAreaPx      float64  `json:"minAreaPx"`
			MaxPaths       int      `json:"maxPaths"`
			Despeckle      *int     `json:"despeckle"`
			CurveFit       *bool    `json:"curveFit"`
			InkColor       string   `json:"inkColor"`
			PaperColor     string   `json:"paperColor"`
			Save           *bool    `json:"save"`
			IllustrationID string   `json:"illustrationId"`
			Strict         *bool    `json:"strict"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, "Invalid JSON body")
		}
		b64 := strings.TrimSpace(body.ImageData)
		if idx := strings.Index(b64, ";base64,"); idx >= 0 {
			b64 = b64[idx+len(";base64,"):]
		}
		if b64 == "" {
			return nil, model.NewHttpError(http.StatusBadRequest, "imageData is required")
		}
		imgBytes, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, "Invalid base64 imageData")
		}
		spec, err := artstruct.TraceImageToSpec(imgBytes, artstruct.TraceOptions{
			Name:        body.Name,
			Mode:        body.Mode,
			Colors:      body.Colors,
			Palette:     body.Palette,
			Transparent: body.Transparent,
			Width:       body.Width,
			Height:      body.Height,
			Threshold:   body.Threshold,
			SimplifyPx:  body.SimplifyPx,
			MinAreaPx:   body.MinAreaPx,
			MaxPaths:    body.MaxPaths,
			Despeckle:   body.Despeckle,
			CurveFit:    body.CurveFit,
			InkColor:    body.InkColor,
			PaperColor:  body.PaperColor,
		})
		if err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, err.Error())
		}
		if body.Save != nil && !*body.Save {
			compiled := artstruct.CompileAll(spec)
			rep := artstruct.Validate(spec)
			return map[string]any{"spec": spec, "report": rep, "compiled": compiled}, nil
		}
		strict := body.Strict == nil || *body.Strict
		item, rep, compiled, err := a.SaveArtStruct(body.IllustrationID, *spec, strict, true)
		if err != nil {
			return map[string]any{"error": err.Error(), "report": rep}, err
		}
		return map[string]any{
			"meta":      toMetaResp(publicURL, item.Meta),
			"artStruct": item.ArtStruct,
			"report":    rep,
			"compiled":  compiled,
		}, nil
	}))

	mux.HandleFunc("POST /api/illustrations/{id}/art-struct", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Spec    artstruct.Spec `json:"spec"`
			Strict  *bool          `json:"strict"`
			Compile *bool          `json:"compile"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		strict := body.Strict == nil || *body.Strict
		compile := body.Compile == nil || *body.Compile
		item, rep, compiled, err := a.SaveArtStruct(r.PathValue("id"), body.Spec, strict, compile)
		if err != nil {
			return map[string]any{"error": err.Error(), "report": rep}, err
		}
		return map[string]any{
			"meta":      toMetaResp(publicURL, item.Meta),
			"artStruct": item.ArtStruct,
			"report":    rep,
			"compiled":  compiled,
		}, nil
	}))

	mux.HandleFunc("POST /api/illustrations/{id}/art-struct/patch", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Ops     []artstruct.PatchOp `json:"ops"`
			BaseRev *int                `json:"baseRev"`
			Strict  *bool               `json:"strict"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		strict := body.Strict == nil || *body.Strict
		item, rep, compiled, err := a.PatchArtStruct(r.PathValue("id"), body.Ops, body.BaseRev, strict)
		if err != nil {
			return map[string]any{"error": err.Error(), "report": rep}, err
		}
		return map[string]any{
			"meta":      toMetaResp(publicURL, item.Meta),
			"artStruct": item.ArtStruct,
			"report":    rep,
			"compiled":  compiled,
		}, nil
	}))

	mux.HandleFunc("POST /api/illustrations/art-struct/compile", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Spec artstruct.Spec `json:"spec"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		rep := artstruct.Validate(&body.Spec)
		compiled := artstruct.CompileAll(&body.Spec)
		return map[string]any{
			"spec":     body.Spec,
			"report":   rep,
			"compiled": compiled,
		}, nil
	}))

	mux.HandleFunc("GET /api/illustrations/{id}/art-struct/preview", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		mode := r.URL.Query().Get("mode")
		if mode == "" {
			mode = "artwork"
		}
		svg, plan, rep, err := a.PreviewArtStruct(r.PathValue("id"), mode)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"mode":      mode,
			"svg":       svg,
			"brushPlan": plan,
			"report":    rep,
		}, nil
	}))

	mux.HandleFunc("PATCH /api/illustrations/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			Name *string   `json:"name"`
			Tags *[]string `json:"tags"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		meta, err := a.Illustrations.UpdateMeta(r.PathValue("id"), body.Name, body.Tags)
		if err != nil {
			return nil, err
		}
		return toMetaResp(publicURL, *meta), nil
	}))

	mux.HandleFunc("DELETE /api/illustrations/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id := r.PathValue("id")
		if err := a.Illustrations.Delete(id); err != nil {
			return nil, err
		}
		if a.SSE != nil {
			a.SSE.SendEvent("illustrations", map[string]any{
				"id":     id,
				"action": "delete",
				"source": who(r),
			})
		}
		return map[string]string{"deleted": id}, nil
	}))

	mux.HandleFunc("POST /api/illustrations/{id}/open", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.OpenIllustrationTempProject(r.Context(), r.PathValue("id"), who(r))
	}))

	mux.HandleFunc("POST /api/illustrations/{id}/insert", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		var body struct {
			ProjectID string `json:"projectId"`
			ParentID  string `json:"parentId"`
			MaxWidth  *int   `json:"maxWidth"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		proj := a.ProjectFrom(r.Context())
		if pid := strings.TrimSpace(body.ProjectID); pid != "" && (proj == nil || pid != proj.ID()) {
			opened, release, err := a.Use(pid)
			if err != nil {
				return nil, err
			}
			defer release()
			proj = opened
		}
		if proj == nil {
			proj = a.Active()
		}
		if proj == nil {
			return nil, model.NewHttpError(400, "No website project open to insert into")
		}
		return proj.InsertIllustration(r.Context(), r.PathValue("id"), body.ParentID, body.MaxWidth, who(r))
	}))

	mux.HandleFunc("GET /api/illustrations/{id}/preview.svg", func(w http.ResponseWriter, r *http.Request) {
		it, err := a.Illustrations.Get(r.PathValue("id"))
		if err != nil || strings.TrimSpace(it.PreviewSVG) == "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		etag := fmt.Sprintf(`"%s-%d"`, it.UpdatedAt, len(it.PreviewSVG))
		w.Header().Set("ETag", etag)
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		setUntrustedFileHeaders(w, "image/svg+xml", "")
		_, _ = w.Write([]byte(it.PreviewSVG))
	})

	mux.HandleFunc("GET /api/illustrations/{id}/assets/{file}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.Illustrations.AssetPath(r.PathValue("id"), r.PathValue("file"))
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if strings.HasSuffix(strings.ToLower(p), ".webp") {
			setUntrustedFileHeaders(w, "image/webp", r.PathValue("file"))
		} else {
			setUntrustedFileHeaders(w, "image/png", r.PathValue("file"))
		}
		http.ServeFile(w, r, p)
	})
}
