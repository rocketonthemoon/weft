package httpapi

import (
	"net/http"
	"testing"
)

func TestDesignDocsHTTPRoutes(t *testing.T) {
	a, ts := setupTestServer(t)

	// Accessible from workspace routes (no active project header needed).
	code, _, _ := doJSONReq(t, http.MethodGet, ts.URL+"/api/design-docs", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/design-docs status %d", code)
	}

	// Create a Design.md doc.
	code, created, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/design-docs", map[string]any{
		"name":    "Obsidian Paper",
		"content": "# Obsidian Paper\n\n- Background: `#141414`\n- Surface: `#1c1c1c`\n",
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/design-docs status %d: %+v", code, created)
	}
	id, _ := created["id"].(string)
	if id == "" || created["name"] != "Obsidian Paper" {
		t.Fatalf("unexpected created response: %+v", created)
	}

	// Update via PUT.
	code, updResp, _ := doJSONReq(t, http.MethodPut, ts.URL+"/api/design-docs/"+id, map[string]any{
		"name":    "Obsidian Stone",
		"content": "# Obsidian Stone\n\nUpdated tokens.\n",
	})
	if code != http.StatusOK {
		t.Fatalf("PUT /api/design-docs status %d: %+v", code, updResp)
	}

	// Verify persisted on store & readable by name.
	got, err := a.DesignDocs.Get("Obsidian Stone")
	if err != nil || got.ID != id {
		t.Fatalf("DesignDocs.Get failed: %+v, err=%v", got, err)
	}

	// Link to active project via HTTP route and verify persistence in /api/state.
	activeID := a.Projects.ActiveID()
	code, linkResp, _ := doJSONReq(t, http.MethodPut, ts.URL+"/api/projects/"+activeID+"/design-doc", map[string]any{
		"designDocId": id,
	})
	if code != http.StatusOK || linkResp["linkedDesignDocId"] != id {
		t.Fatalf("PUT /api/projects/%s/design-doc failed (%d): %+v", activeID, code, linkResp)
	}
	if st := a.Active().PublishedState(); st == nil || st.LinkedDesignDocID != id {
		t.Fatalf("expected active state LinkedDesignDocID=%s, got %+v", id, st)
	}

	// Unlink cleanly via DELETE.
	code, _, _ = doJSONReq(t, http.MethodDelete, ts.URL+"/api/projects/"+activeID+"/design-doc", nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE /api/projects/%s/design-doc status %d", activeID, code)
	}
	if st := a.Active().PublishedState(); st == nil || st.LinkedDesignDocID != "" {
		t.Fatalf("expected empty LinkedDesignDocID after unlink, got %+v", st)
	}

	// Delete.
	code, delResp, _ := doJSONReq(t, http.MethodDelete, ts.URL+"/api/design-docs/"+id, nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE /api/design-docs status %d: %+v", code, delResp)
	}
	if list := a.DesignDocs.List(""); len(list) != 0 {
		t.Fatalf("expected empty list after delete, got %+v", list)
	}
}
