package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/artstruct"
)

var testPNG = []byte{
	0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n',
	0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89,
	0x00, 0x00, 0x00, 0x0a, 'I', 'D', 'A', 'T',
	0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00, 0x05, 0x00, 0x01,
	0x0d, 0x0a, 0x2d, 0xb4,
	0x00, 0x00, 0x00, 0x00, 'I', 'E', 'N', 'D',
	0xae, 0x42, 0x60, 0x82,
}

func TestIllustrationStoreHTTPFlow(t *testing.T) {
	ctx := context.Background()
	a, err := app.New(app.Config{
		DataDir:           t.TempDir(),
		PersistThrottleMs: -1,
		TabMeasureMs:      -1,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if err := a.Start(ctx); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() { _ = a.Shutdown(ctx) }()

	// Create a target artboard in the active project.
	proj := a.Active()
	if proj == nil {
		t.Fatal("expected active project")
	}
	doc := proj.PublishedState()
	ab, err := proj.CreateNode(ctx, app.CreateNodeInput{
		ParentID: doc.RootID,
		Tag:      "div",
		Name:     "Hero Screen",
		Styles:   map[string]any{"width": 1200, "height": 800},
	}, "ui", nil)
	if err != nil {
		t.Fatalf("CreateNode artboard: %v", err)
	}

	h := NewHandler(a)

	// 1. Save a hybrid painting into Illustration Store via HTTP.
	b64 := "data:image/png;base64," + base64.StdEncoding.EncodeToString(testPNG)
	saveBody, _ := json.Marshal(map[string]any{
		"name":          "Mona Lisa",
		"tags":          []string{"Portrait", "Oil"},
		"kind":          "paint",
		"width":         768,
		"height":        1024,
		"compositeData": b64,
		"layers": []map[string]any{
			{"id": "l1", "name": "Oil Layer", "type": "paint", "visible": true, "opacity": 1, "imageData": b64},
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/illustrations", bytes.NewReader(saveBody))
	req.Host = "127.0.0.1:4197"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("POST /api/illustrations = %d: %s", rec.Code, rec.Body.String())
	}
	var saved struct {
		ID           string `json:"id"`
		CompositeURL string `json:"compositeUrl"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || saved.ID == "" || saved.CompositeURL == "" {
		t.Fatalf("unexpected save resp: %s (%v)", rec.Body.String(), err)
	}

	// 2. Insert saved illustration into the open website artboard.
	insBody, _ := json.Marshal(map[string]any{"projectId": proj.ID(), "parentId": ab.ID, "maxWidth": 480})
	insReq := httptest.NewRequest(http.MethodPost, "/api/illustrations/"+saved.ID+"/insert", bytes.NewReader(insBody))
	insReq.Host = "127.0.0.1:4197"
	insReq.Header.Set("Content-Type", "application/json")
	insRec := httptest.NewRecorder()
	h.ServeHTTP(insRec, insReq)
	if insRec.Code != 200 {
		t.Fatalf("POST /insert = %d: %s", insRec.Code, insRec.Body.String())
	}
	var insResp app.InsertIllustrationResult
	if err := json.Unmarshal(insRec.Body.Bytes(), &insResp); err != nil || insResp.NodeID == "" || insResp.AssetURL == "" {
		t.Fatalf("unexpected insert resp: %s (%v)", insRec.Body.String(), err)
	}

	// 3. Delete from Illustration Store and confirm inserted website asset still resolves.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/illustrations/"+saved.ID, nil)
	delReq.Host = "127.0.0.1:4197"
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != 200 {
		t.Fatalf("DELETE /api/illustrations = %d: %s", delRec.Code, delRec.Body.String())
	}

	assetReq := httptest.NewRequest(http.MethodGet, insResp.AssetURL, nil)
	assetReq.Host = "127.0.0.1:4197"
	assetRec := httptest.NewRecorder()
	h.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != 200 || !bytes.Equal(assetRec.Body.Bytes(), testPNG) {
		t.Fatalf("GET inserted asset = %d, len=%d", assetRec.Code, assetRec.Body.Len())
	}

	// 4. Create an item, attach an ArtStruct spec, patch it, and verify value/structure previews.
	newBody, _ := json.Marshal(map[string]any{"name": "Fresh Mona", "kind": "hybrid", "width": 800, "height": 1000})
	newReq := httptest.NewRequest(http.MethodPost, "/api/illustrations", bytes.NewReader(newBody))
	newReq.Host = "127.0.0.1:4197"
	newReq.Header.Set("Content-Type", "application/json")
	newRec := httptest.NewRecorder()
	h.ServeHTTP(newRec, newReq)
	if newRec.Code != 200 {
		t.Fatalf("POST /api/illustrations = %d: %s", newRec.Code, newRec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(newRec.Body.Bytes(), &created)

	spec := artstruct.PresetSpec("mona-lisa", "HTTP Mona", 800, 1000)
	asBody, _ := json.Marshal(map[string]any{"spec": spec, "strict": true})
	asReq := httptest.NewRequest(http.MethodPost, "/api/illustrations/"+created.ID+"/art-struct", bytes.NewReader(asBody))
	asReq.Host = "127.0.0.1:4197"
	asReq.Header.Set("Content-Type", "application/json")
	asRec := httptest.NewRecorder()
	h.ServeHTTP(asRec, asReq)
	if asRec.Code != 200 {
		t.Fatalf("POST /art-struct = %d: %s", asRec.Code, asRec.Body.String())
	}

	prevReq := httptest.NewRequest(http.MethodGet, "/api/illustrations/"+created.ID+"/art-struct/preview?mode=value", nil)
	prevReq.Host = "127.0.0.1:4197"
	prevRec := httptest.NewRecorder()
	h.ServeHTTP(prevRec, prevReq)
	if prevRec.Code != 200 || !strings.Contains(prevRec.Body.String(), "as-val-blur") {
		t.Fatalf("GET /art-struct/preview = %d: %s", prevRec.Code, prevRec.Body.String())
	}

	// 5. Large previewSvg (>4KB) is omitted from list responses and served from /preview.svg with caching headers.
	bigSVG := `<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400">` + strings.Repeat(`<path d="M0 0L10 10"/>`, 300) + `</svg>`
	bigBody, _ := json.Marshal(map[string]any{"name": "Big Vector", "kind": "vector", "width": 400, "height": 400, "svgMarkup": bigSVG})
	bigReq := httptest.NewRequest(http.MethodPost, "/api/illustrations", bytes.NewReader(bigBody))
	bigReq.Host = "127.0.0.1:4197"
	bigReq.Header.Set("Content-Type", "application/json")
	bigRec := httptest.NewRecorder()
	h.ServeHTTP(bigRec, bigReq)
	if bigRec.Code != 200 {
		t.Fatalf("POST large vector = %d: %s", bigRec.Code, bigRec.Body.String())
	}
	var bigSaved struct {
		ID         string `json:"id"`
		PreviewURL string `json:"previewUrl"`
		PreviewSVG string `json:"previewSvg"`
	}
	if err := json.Unmarshal(bigRec.Body.Bytes(), &bigSaved); err != nil || bigSaved.PreviewURL == "" || bigSaved.PreviewSVG != "" {
		t.Fatalf("expected previewUrl and omitted large previewSvg in POST resp: %s (%v)", bigRec.Body.String(), err)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/illustrations", nil)
	listReq.Host = "127.0.0.1:4197"
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if listRec.Code != 200 {
		t.Fatalf("GET /api/illustrations = %d", listRec.Code)
	}
	var items []struct {
		ID         string `json:"id"`
		PreviewURL string `json:"previewUrl"`
		PreviewSVG string `json:"previewSvg"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	var found bool
	for _, it := range items {
		if it.ID == bigSaved.ID {
			found = true
			if it.PreviewSVG != "" || it.PreviewURL == "" {
				t.Fatalf("list item should omit >4KB previewSvg and include previewUrl: %+v", it)
			}
		}
	}
	if !found {
		t.Fatalf("bigSaved item %s missing from list", bigSaved.ID)
	}

	svgReq := httptest.NewRequest(http.MethodGet, bigSaved.PreviewURL, nil)
	svgReq.Host = "127.0.0.1:4197"
	svgRec := httptest.NewRecorder()
	h.ServeHTTP(svgRec, svgReq)
	if svgRec.Code != 200 || !strings.HasPrefix(svgRec.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(svgRec.Body.String(), "<svg") {
		t.Fatalf("GET /preview.svg = %d, ct=%q, body=%q", svgRec.Code, svgRec.Header().Get("Content-Type"), svgRec.Body.String())
	}
	if etag := svgRec.Header().Get("ETag"); etag != "" {
		condReq := httptest.NewRequest(http.MethodGet, bigSaved.PreviewURL, nil)
		condReq.Host = "127.0.0.1:4197"
		condReq.Header.Set("If-None-Match", etag)
		condRec := httptest.NewRecorder()
		h.ServeHTTP(condRec, condReq)
		if condRec.Code != http.StatusNotModified {
			t.Fatalf("conditional GET /preview.svg = %d, want 304", condRec.Code)
		}
	}
}

func TestIllustrationStoreOpenInTempProjectAndIndependence(t *testing.T) {
	ctx := context.Background()
	a, err := app.New(app.Config{
		DataDir:           t.TempDir(),
		PersistThrottleMs: -1,
		TabMeasureMs:      -1,
	})
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if err := a.Start(ctx); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	defer func() { _ = a.Shutdown(ctx) }()

	h := NewHandler(a)

	// 1. Create a real source project A and save a vector illustration to the Illustration Store.
	createResp, code := map[string]any{}, 0
	{
		body, _ := json.Marshal(map[string]any{"name": "Source Site"})
		req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewReader(body))
		req.Host = "127.0.0.1:4197"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		code = rec.Code
		_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	}
	if code != 200 {
		t.Fatalf("POST /api/projects = %d", code)
	}
	sourceProjID, _ := createResp["id"].(string)
	if sourceProjID == "" {
		t.Fatalf("missing source project id: %v", createResp)
	}

	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="240" viewBox="0 0 320 240"><rect width="320" height="240" fill="#ff0000"/></svg>`
	var saved struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	{
		body, _ := json.Marshal(map[string]any{
			"name":      "Independent Vector",
			"kind":      "vector",
			"width":     320,
			"height":    240,
			"svgMarkup": svg,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/illustrations", bytes.NewReader(body))
		req.Host = "127.0.0.1:4197"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("POST /api/illustrations = %d: %s", rec.Code, rec.Body.String())
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &saved)
	}

	// 2. Delete the source project A; illustration store copy must remain completely intact.
	{
		req := httptest.NewRequest(http.MethodDelete, "/api/projects/"+sourceProjID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("DELETE /api/projects = %d: %s", rec.Code, rec.Body.String())
		}
	}
	{
		req := httptest.NewRequest(http.MethodGet, "/api/illustrations/"+saved.ID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Independent Vector") {
			t.Fatalf("GET /api/illustrations/{id} after source project delete = %d: %s", rec.Code, rec.Body.String())
		}
	}

	// Create another real project B so we verify opening an illustration does NOT modify B and uses a separate temp project.
	var projBID string
	{
		body, _ := json.Marshal(map[string]any{"name": "Website B"})
		req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewReader(body))
		req.Host = "127.0.0.1:4197"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		projBID, _ = out["id"].(string)
	}

	// 3. Open the illustration in a temporary separate project.
	var opened app.OpenIllustrationResult
	{
		req := httptest.NewRequest(http.MethodPost, "/api/illustrations/"+saved.ID+"/open", nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("POST /api/illustrations/{id}/open = %d: %s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &opened); err != nil {
			t.Fatalf("unmarshal open resp: %v", err)
		}
	}
	if opened.ProjectID == "" || opened.ProjectID == sourceProjID || opened.ProjectID == projBID {
		t.Fatalf("expected separate temp projectId, got %+v (projB=%s)", opened, projBID)
	}
	if opened.ArtboardID == "" || opened.NodeID == "" {
		t.Fatalf("expected seeded artboardId and nodeId, got %+v", opened)
	}
	// Temp project starts marked Placeholder=true so it isn't permanently stored unless edited.
	meta, err := a.Projects.MetaOf(opened.ProjectID)
	if err != nil || !meta.Placeholder {
		t.Fatalf("expected temp project Placeholder=true before edit, got %+v (err=%v)", meta, err)
	}

	// If not edited, DropPlaceholders discards it on restart / cleanup.
	a.Projects.DropPlaceholders(ctx, projBID, "init")
	if _, err := a.Projects.MetaOf(opened.ProjectID); err == nil {
		t.Fatalf("expected unedited temp project %s to be dropped", opened.ProjectID)
	}

	// 4. Open again and edit the temp project -> it becomes stored (Placeholder=false), leaving store copy intact.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/illustrations/"+saved.ID+"/open", nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("second POST /open = %d: %s", rec.Code, rec.Body.String())
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &opened)
	}
	{
		patchBody, _ := json.Marshal(map[string]any{"name": "Edited Copy"})
		req := httptest.NewRequest(http.MethodPatch, "/api/nodes/"+opened.NodeID, bytes.NewReader(patchBody))
		req.Host = "127.0.0.1:4197"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(ProjectHeader, opened.ProjectID)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("PATCH /api/nodes = %d: %s", rec.Code, rec.Body.String())
		}
	}
	metaEdited, err := a.Projects.MetaOf(opened.ProjectID)
	if err != nil || metaEdited.Placeholder {
		t.Fatalf("expected edited temp project Placeholder=false, got %+v (err=%v)", metaEdited, err)
	}

	// Deleting the edited project still keeps the original illustration in the store.
	{
		req := httptest.NewRequest(http.MethodDelete, "/api/projects/"+opened.ProjectID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("DELETE edited temp project = %d: %s", rec.Code, rec.Body.String())
		}
	}
	{
		req := httptest.NewRequest(http.MethodGet, "/api/illustrations/"+saved.ID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("illustration should still exist after deleting project: %d", rec.Code)
		}
	}

	// 5. Only deleting from Illustration Store removes it.
	{
		req := httptest.NewRequest(http.MethodDelete, "/api/illustrations/"+saved.ID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("DELETE /api/illustrations = %d", rec.Code)
		}
	}
	{
		req := httptest.NewRequest(http.MethodGet, "/api/illustrations/"+saved.ID, nil)
		req.Host = "127.0.0.1:4197"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 404 {
			t.Fatalf("expected 404 after deleting from store, got %d", rec.Code)
		}
	}
}
