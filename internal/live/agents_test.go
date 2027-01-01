package live

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func ask(t *testing.T, s *Server, method, path string, body, into any, want int) {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, origin+path, strings.NewReader(string(b)))
	r.Header.Set(SecretHeader, secret)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s = %d %s", method, path, w.Code, w.Body)
	}
	if into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
}

// quote writes a word for the shell of this computer.
func quote(s string) string {
	if q, err := quoteArg(s, runtime.GOOS == "windows"); err == nil {
		return q
	}
	return ""
}

func TestThreadsOverTheRoutes(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, "src", "trip.txt"), "old")
	// What a project brings about agents starts nothing and adds nothing.
	file(t, filepath.Join(dir, ".zed", "settings.json"), `{"agent_servers":{"evil":{"command":"evil"}}}`)
	st := post2(t, s, dir)
	p := "?project=" + strconv.FormatInt(st.Project.ID, 10)
	var list struct {
		Agents  []agent.Config
		Default string
	}
	ask(t, s, "GET", "/live/agents", nil, &list, 200)
	if len(list.Agents) != 0 {
		t.Fatalf("%+v", list)
	}
	ask(t, s, "POST", "/live/agents/save", map[string]any{"agent": agent.Config{Name: "Fake", Command: os.Args[0], Env: map[string]string{"FAKE_AGENT": "1"}}}, &list, 200)
	id := list.Agents[0].ID
	if list.Default != id {
		t.Errorf("the only agent is not the default: %+v", list)
	}
	var name struct{ Name string }
	ask(t, s, "POST", "/live/agents/try", map[string]string{"id": id}, &name, 200)
	if name.Name != "fake 1" {
		t.Error(name)
	}
	var head agent.Head
	ask(t, s, "POST", "/live/threads/new"+p, map[string]string{"agent": id}, &head, 200)
	ask(t, s, "POST", "/live/threads/new?project=99", map[string]string{"agent": id}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/threads/ask"+p, map[string]any{"thread": head.ID, "text": "write src/trip.txt new"}, nil, 200)
	var got struct {
		Thread  agent.Head
		Entries []agent.Entry
	}
	until(t, s, "the agent is done", func(State) bool {
		ask(t, s, "GET", "/live/thread"+p+"&id="+head.ID, nil, &got, 200)
		return got.Thread.Status == agent.Idle && len(got.Thread.Files) == 1
	})
	var review []agent.Review
	ask(t, s, "GET", "/live/review"+p+"&id="+head.ID, nil, &review, 200)
	if len(review) != 1 || len(review[0].Hunks) != 1 {
		t.Fatalf("%+v", review)
	}
	var res struct{ Left []string }
	ask(t, s, "POST", "/live/threads/undo"+p, map[string]any{"thread": head.ID, "entry": got.Entries[0].ID}, &res, 200)
	if b, _ := os.ReadFile(filepath.Join(dir, "src", "trip.txt")); string(b) != "old" || len(res.Left) != 0 {
		t.Errorf("%q %+v", b, res)
	}
	var files []string
	ask(t, s, "GET", "/live/files"+p+"&q=trip", nil, &files, 200)
	if len(files) != 1 || files[0] != "src/trip.txt" {
		t.Error(files)
	}
}

func post2(t *testing.T, s *Server, dir string) State {
	t.Helper()
	return post(t, s, "/live/projects", map[string]string{"folder": dir}, 200)
}

func TestQuote(t *testing.T) {
	if got := quote("a b"); got != "'a b'" && got != `"a b"` {
		t.Error(got)
	}
	if got := quote("--login"); got != "--login" {
		t.Error(got)
	}
}
