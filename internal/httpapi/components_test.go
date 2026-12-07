package httpapi

import (
	"net/http"
	"testing"
)

// The Components panel's routes: make a component from a layer, place an instance, detach one, delete the component.
func TestComponentRoutes(t *testing.T) {
	_, ts := setupTestServer(t)
	_, state, _ := doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	rootID, _ := state["rootId"].(string)
	_, ab, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/nodes", map[string]any{
		"parentId": rootID, "tag": "div", "name": "Home", "styles": map[string]any{"width": "390px", "height": "844px"},
	})
	abID, _ := ab["id"].(string)
	_, card, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/nodes", map[string]any{"parentId": abID, "tag": "div", "name": "Card"})
	cardID, _ := card["id"].(string)

	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components", map[string]any{"name": "Card"}); code != http.StatusBadRequest {
		t.Fatalf("create without nodeId: status=%d body=%v", code, body)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components", map[string]any{"name": "1bad", "nodeId": cardID}); code != http.StatusBadRequest {
		t.Fatalf("create with a bad name: status=%d body=%v", code, body)
	}
	code, created, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components", map[string]any{"name": "Card", "nodeId": cardID})
	if code != http.StatusOK || created["id"] != "Card" {
		t.Fatalf("create: status=%d body=%v", code, created)
	}

	code, inst, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components/Card/instances", map[string]any{"parentId": abID})
	instID, _ := inst["id"].(string)
	if code != http.StatusOK || instID == "" || inst["parentId"] != abID {
		t.Fatalf("instantiate: status=%d body=%v", code, inst)
	}
	_, state, _ = doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	key, _ := state["components"].(map[string]any)["Card"].(map[string]any)["tree"].(map[string]any)["key"].(string)
	code, moved, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components/Card/instances", map[string]any{
		"parentId": abID, "overrides": map[string]any{key: map[string]any{"styles": map[string]any{"left": "64px"}}},
	})
	_, state, _ = doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	if n, _ := state["nodes"].(map[string]any)[moved["id"].(string)].(map[string]any); code != http.StatusOK || n["styles"].(map[string]any)["left"] != "64px" {
		t.Fatalf("instantiate with overrides: status=%d node=%v", code, n)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/components/Nope/instances", map[string]any{"parentId": abID}); code != http.StatusNotFound {
		t.Fatalf("instantiate unknown: status=%d body=%v", code, body)
	}

	code, det, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/nodes/"+instID+"/detach", nil)
	if code != http.StatusOK || det["detached"] != instID || det["component"] != "Card" {
		t.Fatalf("detach: status=%d body=%v", code, det)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/nodes/"+instID+"/detach", nil); code != http.StatusBadRequest {
		t.Fatalf("detach a plain layer: status=%d body=%v", code, body)
	}
	_, state, _ = doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	nodes, _ := state["nodes"].(map[string]any)
	if n, _ := nodes[instID].(map[string]any); n == nil || n["componentId"] != nil {
		t.Fatalf("detached layer still an instance: %v", n)
	}
	if n, _ := nodes[cardID].(map[string]any); n == nil || n["componentId"] != "Card" {
		t.Fatalf("the source layer should still be an instance: %v", n)
	}

	code, del, _ := doJSONReq(t, http.MethodDelete, ts.URL+"/api/components/Card", nil)
	if code != http.StatusOK || del["deleted"] != "Card" {
		t.Fatalf("delete: status=%d body=%v", code, del)
	}
	_, state, _ = doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	if comps, _ := state["components"].(map[string]any); len(comps) != 0 {
		t.Fatalf("component still listed: %v", comps)
	}
	nodes, _ = state["nodes"].(map[string]any)
	if n, _ := nodes[cardID].(map[string]any); n == nil || n["componentId"] != nil {
		t.Fatalf("instance should be detached after delete: %v", n)
	}
}

// The Icons section: register an icon, place it in an artboard, refuse unknown or invalid names.
func TestIconInstanceRoute(t *testing.T) {
	_, ts := setupTestServer(t)
	_, state, _ := doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	rootID, _ := state["rootId"].(string)
	_, ab, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/nodes", map[string]any{
		"parentId": rootID, "tag": "div", "name": "Home", "styles": map[string]any{"width": "390px", "height": "844px"},
	})
	abID, _ := ab["id"].(string)
	svg := `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor"><path d="M5 12h14"/></svg>`
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/icons", map[string]any{"icons": []map[string]any{{"name": "minus", "svg": svg}}}); code != http.StatusOK {
		t.Fatalf("register: status=%d body=%v", code, body)
	}
	code, res, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/icons/minus/instances", map[string]any{"parentId": abID, "left": 24, "top": 32})
	created, _ := res["created"].([]any)
	if code != http.StatusOK || len(created) != 1 {
		t.Fatalf("insert: status=%d body=%v", code, res)
	}
	id, _ := created[0].(map[string]any)["id"].(string)
	_, state, _ = doJSONReq(t, http.MethodGet, ts.URL+"/api/state", nil)
	n, _ := state["nodes"].(map[string]any)[id].(map[string]any)
	st, _ := n["styles"].(map[string]any)
	if n["tag"] != "svg" || n["parentId"] != abID || st["left"] != "24px" || st["top"] != "32px" || st["width"] != "24px" || len(n["children"].([]any)) != 1 {
		t.Fatalf("placed icon: %v", n)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/icons/nope/instances", map[string]any{"parentId": abID}); code < 400 {
		t.Fatalf("unknown icon: status=%d body=%v", code, body)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/icons/minus/instances", map[string]any{}); code != http.StatusBadRequest {
		t.Fatalf("no parent: status=%d body=%v", code, body)
	}
	if code, body, _ := doJSONReq(t, http.MethodPost, ts.URL+"/api/icons/a%22b/instances", map[string]any{"parentId": abID}); code != http.StatusBadRequest {
		t.Fatalf("bad name: status=%d body=%v", code, body)
	}
}
