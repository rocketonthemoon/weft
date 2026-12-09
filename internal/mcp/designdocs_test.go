package mcp_test

import (
	"testing"
)

func TestDesignDocsMCP(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	// Empty initially; get_basic_info omits designDocs unless non-empty or explicitly requested.
	list0 := callToolJSON(t, cs, "design_docs", map[string]any{"action": "list"})
	if list0["count"].(float64) != 0 {
		t.Fatalf("expected 0 design docs, got %+v", list0)
	}
	info0 := callToolJSON(t, cs, "get_basic_info", nil)
	if _, has := info0["designDocs"]; has {
		t.Fatalf("did not expect designDocs key when empty, got %+v", info0["designDocs"])
	}

	// Create a named Design.md file.
	md := "# Nordic Minimal\n\nLight neutral stone palette with 1px borders.\n\n- Primary: `#111111`\n- Surface: `#f7f7f6`\n"
	created := callToolJSON(t, cs, "design_docs", map[string]any{
		"action":  "create",
		"name":    "Nordic Minimal",
		"content": md,
	})
	docID, _ := created["id"].(string)
	if docID == "" || created["name"] != "Nordic Minimal" {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// get_basic_info now surfaces the stored Design.md automatically so agents discover it immediately.
	info1 := callToolJSON(t, cs, "get_basic_info", nil)
	docsField, ok := info1["designDocs"].([]any)
	if !ok || len(docsField) != 1 || docsField[0].(map[string]any)["name"] != "Nordic Minimal" {
		t.Fatalf("expected Nordic Minimal in get_basic_info designDocs, got %+v", info1["designDocs"])
	}

	// Agents can read full markdown by name (case-insensitive) or by id.
	byName := callToolJSON(t, cs, "design_docs", map[string]any{
		"action": "get",
		"name":   "nordic minimal",
	})
	if byName["content"] != md {
		t.Fatalf("content mismatch: %+v", byName)
	}

	// Update by name with newName and content.
	updated := callToolJSON(t, cs, "design_docs", map[string]any{
		"action":  "update",
		"name":    "Nordic Minimal",
		"newName": "Nordic Studio",
		"content": md + "\n- Radius: `8px`\n",
	})
	if updated["id"] != docID || updated["name"] != "Nordic Studio" {
		t.Fatalf("unexpected update result: %+v", updated)
	}

	// Query list searches inside content.
	filtered := callToolJSON(t, cs, "design_docs", map[string]any{
		"action": "list",
		"query":  "8px",
	})
	if filtered["count"].(float64) != 1 {
		t.Fatalf("expected 1 match for 8px, got %+v", filtered)
	}

	// Link Design.md to the active project via MCP, then verify get_basic_info delivers it directly.
	linkRes := callToolJSON(t, cs, "design_docs", map[string]any{
		"action": "link",
		"name":   "Nordic Studio",
	})
	if linkRes["linkedDesignDocId"] != docID {
		t.Fatalf("expected linkedDesignDocId %s, got %+v", docID, linkRes)
	}
	infoLinked := callToolJSON(t, cs, "get_basic_info", nil)
	linkedObj, ok := infoLinked["linkedDesignDoc"].(map[string]any)
	if !ok || linkedObj["id"] != docID || linkedObj["name"] != "Nordic Studio" || linkedObj["content"] != md+"\n- Radius: `8px`\n" {
		t.Fatalf("expected full linkedDesignDoc in get_basic_info, got %+v", infoLinked["linkedDesignDoc"])
	}

	// Unlink removes it cleanly.
	callToolJSON(t, cs, "design_docs", map[string]any{"action": "unlink"})
	infoUnlinked := callToolJSON(t, cs, "get_basic_info", nil)
	if _, has := infoUnlinked["linkedDesignDoc"]; has {
		t.Fatalf("did not expect linkedDesignDoc after unlink, got %+v", infoUnlinked["linkedDesignDoc"])
	}

	// Delete by name.
	del := callToolJSON(t, cs, "design_docs", map[string]any{
		"action": "delete",
		"name":   "Nordic Studio",
	})
	if del["ok"] != true {
		t.Fatalf("expected ok=true on delete, got %+v", del)
	}
}
