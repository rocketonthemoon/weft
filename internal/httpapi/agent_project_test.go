package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Each agent has its own current project: open_project moves only that agent, the user's active project stays,
// and projectId runs one call in another project.
func TestAgentsHaveTheirOwnProject(t *testing.T) {
	a, ts := setupTestServer(t)

	call := func(client, tool string, args map[string]any) string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-Weft-Client", client)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("%s %s: %d %s", client, tool, res.StatusCode, body)
		}
		return string(body)
	}

	if code, _, _ := doJSONReq(t, "POST", ts.URL+"/api/projects", map[string]any{"name": "User Project", "open": true}); code/100 != 2 {
		t.Fatalf("create the user's project: %d", code)
	}
	active := a.Projects.ActiveID()
	activeName := a.Get(active).PublishedState().Name

	// Agent one creates "Agent Work": it becomes agent one's project only.
	call("one", "create_project", map[string]any{"name": "Agent Work"})
	if a.Projects.ActiveID() != active {
		t.Fatal("create_project by an agent changed the user's active project")
	}
	if got := call("one", "get_basic_info", map[string]any{}); !strings.Contains(got, "Agent Work") {
		t.Fatalf("agent one is not in its new project: %s", got)
	}
	if got := call("two", "get_basic_info", map[string]any{}); !strings.Contains(got, activeName) || strings.Contains(got, "Agent Work") {
		t.Fatalf("agent two moved with agent one: %s", got)
	}

	// projectId runs one call elsewhere without moving the agent.
	if got := call("one", "get_basic_info", map[string]any{"projectId": active}); !strings.Contains(got, activeName) {
		t.Fatalf("projectId was not honoured: %s", got)
	}
	if got := call("one", "get_basic_info", map[string]any{}); !strings.Contains(got, "Agent Work") {
		t.Fatalf("a projectId call moved the agent: %s", got)
	}
	if got := call("one", "get_basic_info", map[string]any{"projectId": "missing"}); !strings.Contains(got, `"isError":true`) {
		t.Fatalf("an unknown projectId was not refused: %s", got)
	}

	// open_project moves agent two back and forth, never the user.
	work := ""
	for _, p := range a.Projects.ProjectList() {
		if p.Name == "Agent Work" {
			work = p.ID
		}
	}
	call("two", "open_project", map[string]any{"projectId": work})
	if got := call("two", "get_basic_info", map[string]any{}); !strings.Contains(got, "Agent Work") {
		t.Fatalf("open_project did not move agent two: %s", got)
	}
	if a.Projects.ActiveID() != active {
		t.Fatal("open_project by an agent changed the user's active project")
	}

	// Deleting an agent's project sends it back to the active one.
	if _, err := a.DeleteProject(t.Context(), work, "api"); err != nil {
		t.Fatal(err)
	}
	if got := call("one", "get_basic_info", map[string]any{}); !strings.Contains(got, activeName) {
		t.Fatalf("agent one did not fall back to the active project: %s", got)
	}
}
