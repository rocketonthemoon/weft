package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/designdocs"
	"github.com/rocketonthemoon/weft/internal/model"
)

func registerDesignDocRoutes(mux *http.ServeMux, a *app.App) {
	mux.HandleFunc("GET /api/design-docs", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.DesignDocs.List(r.URL.Query().Get("q")), nil
	}))

	mux.HandleFunc("GET /api/design-docs/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return a.DesignDocs.Get(r.PathValue("id"))
	}))

	mux.HandleFunc("POST /api/design-docs", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		raw, err := readLimitedBody(r, maxJSONBodyBytes, "Design.md payload too large")
		if err != nil {
			return nil, err
		}
		var in designdocs.SaveInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, "Invalid JSON body")
		}
		saved, err := a.DesignDocs.Save(in)
		if err != nil {
			return nil, err
		}
		if a.SSE != nil {
			a.SSE.SendEvent("design-docs", map[string]any{
				"action": "save",
				"id":     saved.ID,
				"name":   saved.Name,
			})
		}
		return saved, nil
	}))

	updateHandler := wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		idOrName := r.PathValue("id")
		existing, err := a.DesignDocs.Get(idOrName)
		if err != nil {
			return nil, err
		}
		raw, err := readLimitedBody(r, maxJSONBodyBytes, "Design.md payload too large")
		if err != nil {
			return nil, err
		}
		var in designdocs.SaveInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, model.NewHttpError(http.StatusBadRequest, "Invalid JSON body")
		}
		in.ID = existing.ID
		saved, err := a.DesignDocs.Save(in)
		if err != nil {
			return nil, err
		}
		if a.SSE != nil {
			a.SSE.SendEvent("design-docs", map[string]any{
				"action": "save",
				"id":     saved.ID,
				"name":   saved.Name,
			})
		}
		return saved, nil
	})
	mux.HandleFunc("PUT /api/design-docs/{id}", updateHandler)
	mux.HandleFunc("PATCH /api/design-docs/{id}", updateHandler)

	mux.HandleFunc("DELETE /api/design-docs/{id}", wrapJSON(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		deleted, err := a.DesignDocs.Delete(r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if a.SSE != nil {
			a.SSE.SendEvent("design-docs", map[string]any{
				"action": "delete",
				"id":     deleted.ID,
				"name":   deleted.Name,
			})
		}
		return map[string]any{"ok": true, "id": deleted.ID, "name": deleted.Name}, nil
	}))
}
