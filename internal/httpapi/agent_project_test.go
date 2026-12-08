package httpapi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/app"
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
	call("one", "projects", map[string]any{"action": "create", "name": "Agent Work"})
	if a.Projects.ActiveID() != active {
		t.Fatal("create_project by an agent changed the user's active project")
	}
	if got := call("one", "get_basic_info", map[string]any{}); !strings.Contains(got, "Agent Work") {
		t.Fatalf("agent one is not in its new project: %s", got)
	}
	left := a.Get(active).Presence
	one := left.AgentByKey("one")
	if one == nil {
		t.Fatal("agent one lost its identity in the project it left (its undo there would no longer be its own)")
	}
	for _, act := range left.Payload().Active {
		if act.ID == one.ID {
			t.Fatal("agent one still shows as working in the project it left")
		}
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
	call("two", "projects", map[string]any{"action": "open", "projectId": work})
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

// readEvents collects the names (and data) of the events a stream sends until stop says enough or it times out.
func readEvents(t *testing.T, url string, stop func(name, data string) bool) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	done := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 4<<20)
		name := ""
		for sc.Scan() {
			line := sc.Text()
			if n, ok := strings.CutPrefix(line, "event: "); ok {
				name = n
			} else if d, ok := strings.CutPrefix(line, "data: "); ok && stop(name, d) {
				done <- true
				return
			}
		}
		done <- false
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("event stream ended early")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the event")
	}
}

// An agent opening a project tells every window ("agent-project"), so it can appear as a background tab.
func TestAgentOpeningAProjectIsAnnounced(t *testing.T) {
	a, ts := setupTestServer(t)
	if code, _, _ := doJSONReq(t, "POST", ts.URL+"/api/projects", map[string]any{"name": "Mine", "open": true}); code/100 != 2 {
		t.Fatal("create")
	}
	mine := a.Projects.ActiveID()

	var ev app.AgentOpenEvent
	readEvents(t, ts.URL+"/events?role=editor&project="+mine, func(name, data string) bool {
		if name == "state" { // connected: now the agent acts
			go func() {
				body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"projects","arguments":{"action":"create","name":"Agent Side"}}}`
				req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Accept", "application/json, text/event-stream")
				req.Header.Set("X-Weft-Client", "bot")
				if res, err := http.DefaultClient.Do(req); err == nil {
					res.Body.Close()
				}
			}()
		}
		if name != "agent-project" {
			return false
		}
		_ = json.Unmarshal([]byte(data), &ev)
		return true
	})
	if ev.ProjectID == "" || ev.ProjectID == mine {
		t.Fatalf("agent-project names %q", ev.ProjectID)
	}
	if ev.AgentName == "" {
		t.Error("agent-project has no agent name")
	}
	if a.Projects.ActiveID() != mine {
		t.Fatal("the agent moved the user's project")
	}
}

// A project a window shows stays open however idle, and however many others are opened.
func TestShownProjectsStayOpen(t *testing.T) {
	a, ts := setupTestServer(t)
	create := func(name string) string {
		code, out, _ := doJSONReq(t, "POST", ts.URL+"/api/projects", map[string]any{"name": name, "open": false})
		if code/100 != 2 {
			t.Fatalf("create %s: %d", name, code)
		}
		return out["id"].(string)
	}
	shown := create("Shown")
	res, err := http.Get(ts.URL + "/events?role=editor&project=" + shown)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	time.Sleep(100 * time.Millisecond)
	for i := range 12 {
		id := create(fmt.Sprintf("Other %d", i))
		if code, _, _ := doJSONReq(t, "GET", ts.URL+"/api/state?project="+id, nil); code != 200 {
			t.Fatalf("open other %d: %d", i, code)
		}
	}
	a.CloseIdle(0)
	if a.Get(shown) == nil {
		t.Fatal("the project a window shows was closed")
	}
}
