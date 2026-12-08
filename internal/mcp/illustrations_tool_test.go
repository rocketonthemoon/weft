package mcp_test

import (
	"strings"
	"testing"
)

func TestArtStructMCPToolsEndToEnd(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	ab := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Hero Gallery", "width": 800, "height": 900, "x": 0, "y": 0})
	abID := ab["id"].(string)

	// 1. Create a crisp editorial color vector via preset; omits previewSvg by default and reports svgBytes.
	created := callToolJSON(t, cs, "illustration_create", map[string]any{
		"preset": "editorial-color",
		"name":   "Curly Hero",
	})
	illID := created["illustrationId"].(string)
	if illID == "" || created["kind"] != "vector" {
		t.Fatalf("unexpected illustration_create response: %+v", created)
	}
	if _, has := created["previewSvg"]; has {
		t.Fatalf("expected previewSvg omitted by default when includeSvg is false, got %+v", created)
	}
	if sb, _ := created["svgBytes"].(float64); sb <= 0 {
		t.Fatalf("expected positive svgBytes, got %+v", created)
	}
	if w, _ := created["width"].(float64); w <= 0 {
		t.Fatalf("expected positive width, got %+v", created)
	}

	// 2. Dry-run validate custom spec.
	createdWithSvg := callToolJSON(t, cs, "illustration_create", map[string]any{
		"preset":     "editorial-color",
		"name":       "Curly With SVG",
		"includeSvg": true,
	})
	if !strings.Contains(createdWithSvg["previewSvg"].(string), "<svg") || strings.Contains(createdWithSvg["previewSvg"].(string), "<feGaussianBlur") {
		t.Fatalf("expected crisp vector SVG without painterly Gaussian blurs")
	}

	// 3. Listing confirms Store reflects hasArtStruct.
	listed := callToolJSON(t, cs, "illustrations", map[string]any{"action": "list", "query": "Curly Hero"})
	if int(listed["count"].(float64)) != 1 {
		t.Fatalf("expected 1 listed illustration, got %+v", listed)
	}

	// 4. Patching contrast hierarchy violation fails strictly and rolls back.
	callToolErr(t, cs, "illustrations", map[string]any{
		"action":         "patch",
		"illustrationId": illID,
		"ops": []map[string]any{
			{"op": "replace", "path": "/layout/actors[@id='focal-subject']/contrastBudget", "value": 0.15},
		},
	}, "contrastBudget")

	// 5. Valid ID-addressed patch succeeds and increments rev; omits compiledSvg by default.
	patched := callToolJSON(t, cs, "illustrations", map[string]any{
		"action":         "patch",
		"illustrationId": illID,
		"baseRev":        1,
		"ops": []map[string]any{
			{"op": "replace", "path": "/light/sources[@id='studio-flat']/azimuthDeg", "value": 160},
			{"op": "replace", "path": "/layout/actors[@id='focal-subject']/contrastBudget", "value": 0.98},
		},
	})
	if int(patched["rev"].(float64)) != 2 {
		t.Fatalf("expected rev 2 after patch, got %v", patched["rev"])
	}
	if _, has := patched["compiledSvg"]; has {
		t.Fatalf("expected compiledSvg omitted by default in patch response")
	}
	if sb, _ := patched["svgBytes"].(float64); sb <= 0 {
		t.Fatalf("expected positive svgBytes in patch response, got %+v", patched)
	}
	patchedSvg := callToolJSON(t, cs, "illustrations", map[string]any{
		"illustrationId": illID,
		"includeSvg":     true,
		"ops": []map[string]any{
			{"op": "replace", "path": "/light/sources[@id='studio-flat']/azimuthDeg", "value": 165},
		},
	})
	if !strings.Contains(patchedSvg["compiledSvg"].(string), "<svg") {
		t.Fatalf("expected compiledSvg when includeSvg=true, got %+v", patchedSvg)
	}

	// 6. Inspect Value / Structure preview modes.
	got := callToolJSON(t, cs, "illustrations", map[string]any{
		"illustrationId": illID,
		"mode":           "structure",
	})
	if !strings.Contains(got["svg"].(string), `data-as-node="focal-subject"`) {
		t.Fatalf("expected structure overlay SVG markers, got %s", got["svg"])
	}

	// 7. Compile and insert straight into the active website artboard.
	compiled := callToolJSON(t, cs, "illustrations", map[string]any{
		"action":         "compile",
		"illustrationId": illID,
		"insert":         true,
		"parentId":       abID,
		"maxWidth":       500,
	})
	ins := compiled["inserted"].(map[string]any)
	if ins["nodeId"].(string) == "" {
		t.Fatalf("expected inserted node id, got %+v", compiled)
	}
	doc := a.Active().PublishedState()
	if doc.Nodes[ins["nodeId"].(string)] == nil {
		t.Fatalf("inserted illustration node not found in document")
	}

	// 8. Create and insert a monochrome vector illustration in a single call via raw svgMarkup.
	customSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240" width="240" height="240"><circle cx="120" cy="120" r="80" fill="#111111"/></svg>`
	ink := callToolJSON(t, cs, "illustration_create", map[string]any{
		"name":       "Ink Dot Mascot",
		"svgMarkup":  customSVG,
		"insert":     true,
		"parentId":   abID,
		"maxWidth":   180,
		"includeSvg": true,
	})
	if ink["kind"] != "vector" || !strings.Contains(ink["previewSvg"].(string), "cx=\"120\"") {
		t.Fatalf("expected raw svgMarkup vector creation, got %+v", ink)
	}
	inkIns, ok := ink["inserted"].(map[string]any)
	if !ok || inkIns["nodeId"].(string) == "" {
		t.Fatalf("expected one-call insert result on illustration_create, got %+v", ink)
	}
	if a.Active().PublishedState().Nodes[inkIns["nodeId"].(string)] == nil {
		t.Fatalf("one-call inserted illustration node not found in document")
	}

	// parentId without insert: true is rejected.
	callToolErr(t, cs, "illustration_create", map[string]any{
		"name":      "Bad",
		"svgMarkup": customSVG,
		"parentId":  abID,
	}, "insert: true")
}
