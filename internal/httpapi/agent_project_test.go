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

// An agent's registered clientInfo name (and title) must survive creating/switching projects,
// appear in /api/mcp, and not degrade to "Agent" even with a generic User-Agent or stateless HTTP client.
func TestAgentIdentityPersistsAcrossProjectSwitch(t *testing.T) {
	a, ts := setupTestServer(t)

	postMCP := func(payload map[string]any, headers map[string]string) (string, string) {
		t.Helper()
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("POST /mcp -> %d: %s", res.StatusCode, body)
		}
		return res.Header.Get("Mcp-Session-Id"), string(body)
	}

	// 1) Sessioned client initializes with generic UA + clientInfo.name, then creates and works in a new project.
	sid, _ := postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "antigravity-mcp", "version": "1.0"},
		},
	}, map[string]string{"User-Agent": "node-fetch/3.0"})
	if sid == "" {
		t.Fatal("expected Mcp-Session-Id from initialize")
	}

	_, createRes := postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": "projects", "arguments": map[string]any{"action": "create", "name": "New Agent Project"}},
	}, map[string]string{"User-Agent": "node-fetch/3.0", "Mcp-Session-Id": sid})
	if !strings.Contains(createRes, "New Agent Project") {
		t.Fatalf("unexpected projects create response: %s", createRes)
	}

	postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params":  map[string]any{"name": "create_artboard", "arguments": map[string]any{"name": "Home", "width": 390, "height": 844}},
	}, map[string]string{"User-Agent": "node-fetch/3.0", "Mcp-Session-Id": sid})

	newProjID := a.AgentProject(sid)
	newProj := a.Get(newProjID)
	if newProj == nil {
		t.Fatalf("expected open project for %q", sid)
	}
	sess := newProj.Presence.AgentByKey(sid)
	if sess == nil || sess.Name != "Antigravity" {
		t.Fatalf("expected agent name Antigravity in new project, got %+v", sess)
	}
	active := newProj.Presence.Payload().Active
	if len(active) == 0 || active[0].Name != "Antigravity" {
		t.Fatalf("expected active presence name Antigravity, got %+v", active)
	}

	code, mcpOut, _ := doJSONReq(t, "GET", ts.URL+"/api/mcp", nil)
	if code != 200 {
		t.Fatalf("GET /api/mcp -> %d", code)
	}
	agentsRaw, _ := mcpOut["agents"].([]any)
	foundAntigravity := false
	for _, item := range agentsRaw {
		m, _ := item.(map[string]any)
		if m["name"] == "Antigravity" {
			foundAntigravity = true
		}
	}
	if !foundAntigravity {
		t.Fatalf("expected Antigravity in /api/mcp agents list, got %v", agentsRaw)
	}

	// 2) Stateless HTTP client using clientInfo.title and omitting Mcp-Session-Id on follow-up calls.
	statelessSid, _ := postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      10,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"title": "Cursor IDE", "version": "1.0"},
		},
	}, map[string]string{"User-Agent": "undici/6.0"})
	postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      11,
		"method":  "tools/call",
		"params":  map[string]any{"name": "get_basic_info", "arguments": map[string]any{}},
	}, map[string]string{"User-Agent": "undici/6.0"})

	statelessSess := a.Active().Presence.AgentByKey(statelessSid)
	if statelessSess == nil || statelessSess.Name != "Cursor IDE" {
		t.Fatalf("expected Cursor IDE for stateless client, got %+v", statelessSess)
	}
	if _, mcpOut, _ := doJSONReq(t, "GET", ts.URL+"/api/mcp", nil); true {
		list, _ := mcpOut["agents"].([]any)
		if len(list) != 2 {
			t.Fatalf("expected exactly 2 agents (Antigravity and Cursor IDE), got %v", list)
		}
	}
}

// A stateless client (e.g. Antigravity calling tools/call directly without initialize or Mcp-Session-Id)
// carries its identity in params._meta["io.modelcontextprotocol/clientInfo"] or vendor _meta keys.
func TestStatelessMetaClientIdentity(t *testing.T) {
	a, ts := setupTestServer(t)

	postMCP := func(payload map[string]any, headers map[string]string) string {
		t.Helper()
		b, _ := json.Marshal(payload)
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 {
			t.Fatalf("POST /mcp -> %d: %s", res.StatusCode, body)
		}
		return string(body)
	}

	// 1) Direct tools/call with generic UA, no Mcp-Session-Id, no prior initialize, using io.modelcontextprotocol/clientInfo in _meta.
	postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      71,
		"method":  "tools/call",
		"params": map[string]any{
			"_meta": map[string]any{
				"io.modelcontextprotocol/clientInfo": map[string]any{"name": "antigravity-client", "version": "v1.0.0"},
				"antigravity.google/conversation_id": "conv-1",
			},
			"name":      "create_artboard",
			"arguments": map[string]any{"name": "Meta Home", "width": 390, "height": 844},
		},
	}, map[string]string{"User-Agent": "Go-http-client/1.1"})

	sess := a.Active().Presence.AgentByKey("Go-http-client/1.1")
	if sess == nil || sess.Name != "Antigravity" {
		t.Fatalf("expected Antigravity from _meta clientInfo, got %+v", sess)
	}
	code, actOut, _ := doJSONReq(t, "GET", ts.URL+"/api/activity", nil)
	if code != 200 {
		t.Fatalf("GET /api/activity -> %d", code)
	}
	sessionsRaw, _ := actOut["sessions"].([]any)
	if len(sessionsRaw) == 0 || sessionsRaw[0].(map[string]any)["agentName"] != "Antigravity" {
		t.Fatalf("expected activity session agentName Antigravity, got %v", sessionsRaw)
	}

	// 2) Fallback to vendor _meta key prefix when clientInfo is generic "Agent" (second concurrent Antigravity session).
	postMCP(map[string]any{
		"jsonrpc": "2.0",
		"id":      72,
		"method":  "tools/call",
		"params": map[string]any{
			"_meta": map[string]any{
				"io.modelcontextprotocol/clientInfo": map[string]any{"name": "Agent"},
				"antigravity.google/conversation_id": "conv-2",
			},
			"name":      "get_basic_info",
			"arguments": map[string]any{},
		},
	}, map[string]string{"User-Agent": "Go-http-client/1.1", "Mcp-Session-Id": "sess-vendor-meta"})

	sessVendor := a.Active().Presence.AgentByKey("sess-vendor-meta")
	if sessVendor == nil || sessVendor.Name != "Antigravity 2" {
		t.Fatalf("expected Antigravity 2 from vendor _meta key fallback, got %+v", sessVendor)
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
