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
}
