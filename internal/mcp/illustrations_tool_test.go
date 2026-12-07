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

	// 1. Create a crisp editorial color vector via preset.
	created := callToolJSON(t, cs, "art_struct_create", map[string]any{
		"preset": "editorial-color",
		"name":   "Curly Hero",
	})
	illID := created["illustrationId"].(string)
	if illID == "" || created["kind"] != "vector" {
		t.Fatalf("unexpected art_struct_create response: %+v", created)
	}
	if !strings.Contains(created["previewSvg"].(string), "<svg") || strings.Contains(created["previewSvg"].(string), "<feGaussianBlur") {
		t.Fatalf("expected crisp vector SVG without painterly Gaussian blurs")
	}

	// 2. Listing confirms Store reflects hasArtStruct.
	listed := callToolJSON(t, cs, "list_illustrations", map[string]any{"query": "Curly"})
	if int(listed["count"].(float64)) != 1 {
		t.Fatalf("expected 1 listed illustration, got %+v", listed)
	}

	// 3. Patching contrast hierarchy violation fails strictly and rolls back.
	callToolErr(t, cs, "art_struct_patch", map[string]any{
		"illustrationId": illID,
		"ops": []map[string]any{
			{"op": "replace", "path": "/layout/actors[@id='focal-subject']/contrastBudget", "value": 0.15},
		},
	}, "contrastBudget")

	// 4. Valid ID-addressed patch succeeds and increments rev.
	patched := callToolJSON(t, cs, "art_struct_patch", map[string]any{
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

	// 5. Inspect Value / Structure preview modes.
	got := callToolJSON(t, cs, "art_struct_get", map[string]any{
		"illustrationId": illID,
		"mode":           "structure",
	})
	if !strings.Contains(got["svg"].(string), `data-as-node="focal-subject"`) {
		t.Fatalf("expected structure overlay SVG markers, got %s", got["svg"])
	}

	// 6. Compile and insert straight into the active website artboard.
	compiled := callToolJSON(t, cs, "art_struct_compile", map[string]any{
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

	// 7. Create a monochrome vector illustration directly via raw svgMarkup.
	customSVG := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 240 240" width="240" height="240"><circle cx="120" cy="120" r="80" fill="#111111"/></svg>`
	ink := callToolJSON(t, cs, "art_struct_create", map[string]any{
		"name":      "Ink Dot Mascot",
		"svgMarkup": customSVG,
	})
	if ink["kind"] != "vector" || !strings.Contains(ink["previewSvg"].(string), "cx=\"120\"") {
		t.Fatalf("expected raw svgMarkup vector creation, got %+v", ink)
	}
}
