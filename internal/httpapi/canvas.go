package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

func registerCanvasRoutes(mux *http.ServeMux, a *app.App) {
	mux.HandleFunc("POST /api/measure/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Version int            `json:"version"`
			Result  map[string]any `json:"result"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		ok := a.AnswerTabMeasure(r.PathValue("id"), body.Version, body.Result)
		return map[string]bool{"ok": ok}, nil
	}))

	mux.HandleFunc("GET /api/root-css", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.GetRootCss(designsystem.GetRootCssOptions{})
	}))

	mux.HandleFunc("PATCH /api/root-css", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Vars        map[string]any       `json:"vars"`
			Classes     map[string]any       `json:"classes"`
			Keyframes   map[string]any       `json:"keyframes"`
			CSS         *string              `json:"css"`
			Rules       []model.RawRuleInput `json:"rules"`
			Replace     bool                 `json:"replace"`
			PruneUnused bool                 `json:"pruneUnused"`
			Verbose     bool                 `json:"verbose"`
		}
		rawBytes, err := decodeOptionalJSONWithRaw(r, &body)
		if err != nil {
			return nil, err
		}
		if ruleOrders := types.ExtractArrayObjectKeys(rawBytes, "rules", "styles"); len(ruleOrders) > 0 {
			for i := range body.Rules {
				if i < len(ruleOrders) {
					body.Rules[i].StyleOrder = ruleOrders[i]
				}
			}
		}
		return a.UpdateRootCss(r.Context(), designsystem.UpdateRootCssOptions{
			Vars:        body.Vars,
			VarOrder:    types.ExtractNestedObjectKeys(rawBytes, "vars"),
			Classes:     body.Classes,
			ClassOrders: types.ExtractNestedObjectKeysMap(rawBytes, "classes"),
			Keyframes:   body.Keyframes,
			CSS:         body.CSS,
			Rules:       body.Rules,
			Replace:     body.Replace,
			PruneUnused: body.PruneUnused,
			Verbose:     body.Verbose,
		}, who(r))
	}))

	mux.HandleFunc("POST /api/root-css/import", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			SourceProjectID string   `json:"sourceProjectId"`
			Mode            string   `json:"mode"`
			VarsOnly        bool     `json:"varsOnly"`
			Classes         []string `json:"classes"`
			Verbose         bool     `json:"verbose"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		return a.ImportRootCss(r.Context(), designsystem.ImportRootCssOptions{
			SourceProjectID: body.SourceProjectID,
			Mode:            body.Mode,
			VarsOnly:        body.VarsOnly,
			Classes:         body.Classes,
			Verbose:         body.Verbose,
		}, who(r))
	}))

	// Components (Components panel): make one from a layer, place an instance, detach one instance, delete one.
	mux.HandleFunc("POST /api/components", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Name   string `json:"name"`
			NodeID string `json:"nodeId"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		if body.NodeID == "" {
			return nil, model.NewHttpError(400, "nodeId is required")
		}
		return a.CreateComponent(r.Context(), components.CreateOptions{Name: body.Name, NodeID: body.NodeID}, who(r))
	}))

	mux.HandleFunc("POST /api/components/{id}/instances", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			ParentID  string               `json:"parentId"`
			Index     *int                 `json:"index"`
			Overrides components.Overrides `json:"overrides"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		return a.InstantiateComponent(r.Context(), components.InstantiateOptions{Component: r.PathValue("id"), ParentID: body.ParentID, Index: body.Index, Overrides: body.Overrides}, who(r))
	}))

	mux.HandleFunc("DELETE /api/components/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.RemoveComponent(r.Context(), components.RemoveOptions{Component: r.PathValue("id")}, who(r))
	}))

	mux.HandleFunc("POST /api/nodes/{id}/detach", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.DetachInstance(r.Context(), r.PathValue("id"), who(r))
	}))

	mux.HandleFunc("GET /api/icons", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		list := a.ListIcons()
		if list == nil {
			list = []designsystem.IconSummary{}
		}
		return list, nil
	}))

	mux.HandleFunc("POST /api/icons", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Icons   []designsystem.IconInput `json:"icons"`
			Name    string                   `json:"name"`
			SVG     string                   `json:"svg"`
			Replace bool                     `json:"replace"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		return a.RegisterIcons(r.Context(), designsystem.RegisterIconsOptions{
			Icons:   body.Icons,
			Name:    body.Name,
			SVG:     body.SVG,
			Replace: body.Replace,
		}, who(r))
	}))

	mux.HandleFunc("DELETE /api/icons/{name}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.DeleteIcon(r.Context(), r.PathValue("name"), who(r))
	}))

	// Icons panel: place a registered icon in a layer, as write_html's <icon name="…" /> does (one undo step).
	mux.HandleFunc("POST /api/icons/{name}/instances", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		name := r.PathValue("name")
		if !model.IconNameRe.MatchString(name) {
			return nil, model.NewHttpError(400, "Invalid icon name")
		}
		var body struct {
			ParentID string   `json:"parentId"`
			Left     *float64 `json:"left"`
			Top      *float64 `json:"top"`
			Size     float64  `json:"size"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		if body.ParentID == "" {
			return nil, model.NewHttpError(400, "parentId is required")
		}
		size := body.Size
		if size <= 0 || size > 2048 {
			size = 24
		}
		style := fmt.Sprintf("width:%gpx;height:%gpx", size, size)
		if body.Left != nil && body.Top != nil {
			style = fmt.Sprintf("position:absolute;left:%gpx;top:%gpx;", *body.Left, *body.Top) + style
		}
		res, err := a.WriteHTML(r.Context(), app.WriteHTMLOpts{
			HTML:     fmt.Sprintf(`<icon name="%s" style="%s" />`, name, style),
			ParentID: body.ParentID,
		}, who(r))
		if err != nil {
			return nil, err
		}
		if len(res.Created) == 0 {
			msg := fmt.Sprintf(`Icon "%s" isn't registered`, name)
			return nil, model.NewHttpError(404, msg)
		}
		return res, nil
	}))

	mux.HandleFunc("GET /api/tokens", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.ExportDesignTokens(), nil
	}))

	mux.HandleFunc("POST /api/tokens", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Tokens  any    `json:"tokens"`
			Mode    string `json:"mode"`
			Verbose bool   `json:"verbose"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		return a.ApplyDesignTokens(r.Context(), designsystem.ApplyDesignTokensOptions{
			Tokens:  body.Tokens,
			Mode:    body.Mode,
			Verbose: body.Verbose,
		}, who(r))
	}))

	mux.HandleFunc("POST /api/nodes", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			ParentID string         `json:"parentId"`
			Tag      string         `json:"tag"`
			Name     any            `json:"name"`
			Text     *string        `json:"text"`
			Styles   map[string]any `json:"styles"`
			Attrs    map[string]any `json:"attrs"`
			Classes  *[]string      `json:"classes"`
			Index    *int           `json:"index"`
		}
		rawBytes, err := decodeOptionalJSONWithRaw(r, &body)
		if err != nil {
			return nil, err
		}
		in := app.CreateNodeInput{
			ParentID:   body.ParentID,
			Tag:        body.Tag,
			Name:       anyToString(body.Name),
			Styles:     body.Styles,
			StyleOrder: types.ExtractNestedObjectKeys(rawBytes, "styles"),
			Attrs:      body.Attrs,
			AttrOrder:  types.ExtractNestedObjectKeys(rawBytes, "attrs"),
			Index:      body.Index,
		}
		if body.Text != nil {
			in.HasText = true
			in.Text = *body.Text
		}
		if body.Classes != nil {
			in.HasClass = true
			in.Classes = *body.Classes
		}
		return a.CreateNode(r.Context(), in, who(r), nil)
	}))

	mux.HandleFunc("POST /api/nodes/html", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			ParentID string `json:"parentId"`
			HTML     string `json:"html"`
			Index    *int   `json:"index"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		if strings.TrimSpace(body.HTML) == "" {
			return nil, model.NewHttpError(http.StatusBadRequest, "html is required")
		}
		parentID := strings.TrimSpace(body.ParentID)
		if parentID == "" {
			if doc := a.PublishedState(); doc != nil {
				if root := doc.Nodes[doc.RootID]; root != nil && len(root.Children) > 0 {
					parentID = root.Children[0]
				} else {
					parentID = doc.RootID
				}
			}
		}
		return a.WriteHTML(r.Context(), app.WriteHTMLOpts{
			ParentID: parentID,
			HTML:     body.HTML,
			Index:    body.Index,
		}, who(r))
	}))

	mux.HandleFunc("POST /api/nodes/batch", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			Ops json.RawMessage `json:"ops"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		var ops []app.NodeBatchOp
		if len(body.Ops) > 0 {
			_ = json.Unmarshal(body.Ops, &ops)
			if opOrders := types.ExtractArrayObjectKeys(body.Ops, "", "patch", "styles"); len(opOrders) > 0 {
				for i := range ops {
					if i < len(opOrders) && len(opOrders[i]) > 0 {
						ops[i].StyleOrder = opOrders[i]
					}
				}
			}
			if attrOrders := types.ExtractArrayObjectKeys(body.Ops, "", "patch", "attrs"); len(attrOrders) > 0 {
				for i := range ops {
					if i < len(attrOrders) && len(attrOrders[i]) > 0 {
						ops[i].AttrOrder = attrOrders[i]
					}
				}
			}
			if createStyles := types.ExtractArrayObjectKeys(body.Ops, "", "styles"); len(createStyles) > 0 {
				for i := range ops {
					if i < len(createStyles) && len(ops[i].StyleOrder) == 0 && len(createStyles[i]) > 0 {
						ops[i].StyleOrder = createStyles[i]
					}
				}
			}
			if createAttrs := types.ExtractArrayObjectKeys(body.Ops, "", "attrs"); len(createAttrs) > 0 {
				for i := range ops {
					if i < len(createAttrs) && len(ops[i].AttrOrder) == 0 && len(createAttrs[i]) > 0 {
						ops[i].AttrOrder = createAttrs[i]
					}
				}
			}
		}
		results, err := a.NodesBatch(r.Context(), ops, who(r))
		if err != nil {
			return nil, err
		}
		return map[string]any{"results": results}, nil
	}))

	mux.HandleFunc("PATCH /api/nodes/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		patch, rawBytes, err := decodeOptionalJSONMapWithRaw(r)
		if err != nil {
			return nil, err
		}
		styleOrder := types.ExtractNestedObjectKeys(rawBytes, "styles")
		attrOrder := types.ExtractNestedObjectKeys(rawBytes, "attrs")
		var opts *app.UpdateNodeOpts
		if len(styleOrder) > 0 || len(attrOrder) > 0 {
			opts = &app.UpdateNodeOpts{StyleOrder: styleOrder, AttrOrder: attrOrder}
		}
		return a.UpdateNode(r.Context(), r.PathValue("id"), patch, who(r), opts)
	}))

	mux.HandleFunc("DELETE /api/nodes/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		removed, err := a.DeleteNode(r.Context(), r.PathValue("id"), who(r))
		if err != nil {
			return nil, err
		}
		if removed == nil {
			removed = []string{}
		}
		return map[string]any{"deleted": removed}, nil
	}))

	mux.HandleFunc("POST /api/nodes/{id}/duplicate", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return a.DuplicateNode(r.Context(), r.PathValue("id"), who(r))
	}))

	mux.HandleFunc("POST /api/undo", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return map[string]bool{"ok": a.StepHistory(r.Context(), who(r), "undo")}, nil
	}))

	mux.HandleFunc("POST /api/redo", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		return map[string]bool{"ok": a.StepHistory(r.Context(), who(r), "redo")}, nil
	}))

	mux.HandleFunc("POST /api/selection", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		a := a.ProjectFrom(r.Context())
		var body struct {
			IDs []any `json:"ids"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(body.IDs))
		for _, item := range body.IDs {
			if s, ok := item.(string); ok {
				ids = append(ids, s)
			}
		}
		a.SetUISelectionFiltered(ids)
		return map[string]bool{"ok": true}, nil
	}))

	mux.HandleFunc("GET /preview/{id}/frame", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		fill := r.URL.Query().Get("fill") == "1"
		html, err := a.PreviewFrameHTML(r.PathValue("id"), fill)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(html))
	})

	mux.HandleFunc("GET /preview/{id}", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		html, err := a.PreviewShellHTML(r.PathValue("id"))
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(html))
	})

	mux.HandleFunc("GET /render/{id}", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		var widthPtr *int
		if rawW := strings.TrimSpace(r.URL.Query().Get("width")); rawW != "" {
			if f, err := strconv.ParseFloat(rawW, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f > 0 {
				wi := int(f)
				widthPtr = &wi
			}
		}
		html, err := a.RenderPageHTML(r.PathValue("id"), widthPtr)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(html))
	})

	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		format := firstNonEmpty(q.Get("format"), "html")
		nodeID := q.Get("nodeId")
		includeShaders := q.Get("shaders") == "1" || q.Get("shaders") == "true"
		code, err := a.ExportCodeWithOptions(format, nodeID, includeShaders)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(code))
	})

	mux.HandleFunc("GET /api/export/png", func(w http.ResponseWriter, r *http.Request) {
		p := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		ids := splitIDs(q.Get("ids"))
		scale := 1.0
		if raw := strings.TrimSpace(q.Get("scale")); raw != "" {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				writeError(w, model.NewHttpError(http.StatusBadRequest, "scale must be a number"))
				return
			}
			scale = f
		}
		ctx, _, endExport := a.BeginExport(r.Context(), q.Get("progress"))
		defer endExport()
		res, err := p.ExportFramesPNG(ctx, app.ExportRequest{IDs: ids, Scope: q.Get("scope"), Scale: scale, Progress: p.ExportProgress(q.Get("progress"))})
		if err != nil {
			writeError(w, err)
			return
		}
		writeFileExport(w, res)
	})

	mux.HandleFunc("GET /print", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		html, err := a.PrintHTMLWithSizes(splitIDs(q.Get("ids")), q.Get("sizes"))
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(html))
	})

	mux.HandleFunc("GET /api/export/pdf", func(w http.ResponseWriter, r *http.Request) {
		p := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		ctx, _, endExport := a.BeginExport(r.Context(), q.Get("progress"))
		defer endExport()
		res, err := p.ExportFramesPDF(ctx, app.ExportRequest{IDs: splitIDs(q.Get("ids")), Scope: q.Get("scope"), Progress: p.ExportProgress(q.Get("progress"))})
		if err != nil {
			writeError(w, err)
			return
		}
		writeFileExport(w, res)
	})

	mux.HandleFunc("GET /api/export/video", func(w http.ResponseWriter, r *http.Request) {
		p := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		scale := 1.0
		if raw := strings.TrimSpace(q.Get("scale")); raw != "" {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				writeError(w, model.NewHttpError(http.StatusBadRequest, "scale must be a number"))
				return
			}
			scale = f
		}
		fps := 0
		if raw := strings.TrimSpace(q.Get("fps")); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				writeError(w, model.NewHttpError(http.StatusBadRequest, "fps must be an integer"))
				return
			}
			fps = v
		}
		duration := 0.0
		if raw := strings.TrimSpace(q.Get("duration")); raw != "" {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				writeError(w, model.NewHttpError(http.StatusBadRequest, "duration must be a number"))
				return
			}
			duration = f
		}
		var loopPtr *bool
		if raw := strings.TrimSpace(q.Get("loop")); raw != "" {
			b := raw != "0" && strings.ToLower(raw) != "false"
			loopPtr = &b
		}
		ctx, _, endExport := a.BeginExport(r.Context(), q.Get("progress"))
		defer endExport()
		res, err := p.ExportFramesVideo(ctx, app.VideoExportRequest{
			IDs:      splitIDs(q.Get("ids")),
			Scope:    q.Get("scope"),
			Mode:     q.Get("mode"),
			Scale:    scale,
			FPS:      fps,
			Duration: duration,
			Loop:     loopPtr,
			Progress: p.ExportProgress(q.Get("progress")),
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeFileExport(w, res)
	})

	mux.HandleFunc("POST /api/export/cancel", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		token := strings.TrimSpace(r.URL.Query().Get("token"))
		var body struct {
			Token string `json:"token"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			return nil, err
		}
		if token == "" {
			token = strings.TrimSpace(body.Token)
		}
		return map[string]any{"canceled": a.CancelExport(token)}, nil
	}))

	mux.HandleFunc("POST /api/export/warm", wrapJSON(func(_ http.ResponseWriter, _ *http.Request) (any, error) {
		go func() {
			warmCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			a.Renderer.Warm(warmCtx)
		}()
		return map[string]any{"warming": true}, nil
	}))

	mux.HandleFunc("GET /api/export/zip", func(w http.ResponseWriter, r *http.Request) {
		a := a.ProjectFrom(r.Context())
		q := r.URL.Query()
		projectID := q.Get("projectId")
		format := firstNonEmpty(q.Get("format"), "html")
		includeShaders := q.Get("shaders") == "1" || q.Get("shaders") == "true"
		zipRes, err := a.ExportProjectZIPWithOptions(r.Context(), projectID, format, includeShaders)
		if err != nil {
			writeError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+zipRes.FileName+`"`)
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(zipRes.Buffer)
	})
}

// splitIDs splits a comma-separated ids query value (nil when empty).
func splitIDs(raw string) []string {
	if raw == "" {
		return nil
	}
	return strings.Split(raw, ",")
}

// writeFileExport sends an export as a download; its Note, if any, goes in the X-Weft-Export-Note header.
func writeFileExport(w http.ResponseWriter, res app.FileExport) {
	w.Header().Set("Content-Type", res.ContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+res.FileName+`"`)
	w.Header().Set("Cache-Control", "no-cache")
	if res.Note != "" {
		w.Header().Set("X-Weft-Export-Note", res.Note)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(res.Buffer)
}
