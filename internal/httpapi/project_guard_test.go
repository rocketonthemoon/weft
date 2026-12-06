package httpapi

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Several projects are open at once: a request works in the project it names (X-Project-Id or ?project=),
// whichever project another window or agent opened last. A project that no longer exists is refused.
func TestRequestsWorkInTheProjectTheyName(t *testing.T) {
	a, ts := setupTestServer(t)

	send := func(method, path, project, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if project != "" {
			req.Header.Set(ProjectHeader, project)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	create := func(name string) string {
		t.Helper()
		code, out := send("POST", "/api/projects", "", `{"name":"`+name+`","open":true}`)
		if code/100 != 2 {
			t.Fatalf("create %s: %d %v", name, code, out)
		}
		return a.Projects.ActiveID()
	}

	idA := create("A")
	pageA := a.Get(idA).PublishedState().Pages[0]
	idB := create("B")
	if a.Projects.ActiveID() != idB {
		t.Fatal("B is not the active project")
	}

	// A tab still showing A adds an artboard to A, not to the active B.
	code, out := send("POST", "/api/nodes", idA, `{"parentId":"`+pageA+`","tag":"div"}`)
	if code != 200 {
		t.Fatalf("create in A: %d %v", code, out)
	}
	nodeID, _ := out["id"].(string)
	if a.Get(idA).PublishedState().Nodes[nodeID] == nil {
		t.Fatal("the artboard did not land in A")
	}
	if a.Get(idB).PublishedState().Nodes[nodeID] != nil {
		t.Fatal("the artboard landed in B")
	}
	// Undo in A undoes it there; B is untouched.
	if code, _ := send("POST", "/api/undo", idA, "{}"); code != 200 {
		t.Fatalf("undo in A: %d", code)
	}
	if a.Get(idA).PublishedState().Nodes[nodeID] != nil {
		t.Fatal("undo in A did not remove the artboard")
	}
	// ?project= works too, and reads see the named project.
	if code, out := send("GET", "/api/state?project="+idA, "", ""); code != 200 || out["id"] != idA {
		t.Fatalf("state of A: %d id=%v", code, out["id"])
	}
	// No project named: the active one.
	if code, out := send("GET", "/api/state", "", ""); code != 200 || out["id"] != idB {
		t.Fatalf("state without a project: %d id=%v", code, out["id"])
	}
	// A project that doesn't exist (deleted in another window) is refused.
	if code, out := send("POST", "/api/undo", "no-such-project", "{}"); code != http.StatusConflict || out["projectChanged"] != true {
		t.Fatalf("undo for a missing project: %d %v", code, out)
	}
	// Workspace routes ignore the header.
	if code, _ := send("GET", "/api/projects", "no-such-project", ""); code != 200 {
		t.Fatalf("project list with a stale header: %d", code)
	}

	// An event stream for A starts from A's document even though B is active.
	res, err := http.Get(ts.URL + "/events?role=editor&project=" + idA)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(res.Body, 1<<20))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			var first struct {
				State struct {
					ID string `json:"id"`
				} `json:"state"`
			}
			_ = json.Unmarshal([]byte(data), &first)
			if first.State.ID != idA {
				t.Fatalf("first event of A's stream is for %q", first.State.ID)
			}
			return
		}
	}
	t.Fatal("no event received")
}
