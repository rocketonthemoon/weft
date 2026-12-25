package live

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rocketonthemoon/weft/internal/agent/fakeagent"
	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/tools"
	"github.com/zalando/go-keyring"
)

// TestMain is also the app that the tests run.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "an-app" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			os.Exit(1)
		}
		fmt.Printf("  Local: \x1b[36mhttp://%s/\x1b[0m\n", ln.Addr())
		_ = http.Serve(ln, http.NotFoundHandler())
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "tools" {
		_ = tools.Bridge(os.Stdin, os.Stdout, os.Getenv("WEFT_TOOLS"), os.Getenv("WEFT_TOOLS_KEY"))
		return
	}
	if os.Getenv("FAKE_AGENT") != "" {
		fakeagent.Run()
		return
	}
	keyring.MockInit()
	os.Exit(m.Run())
}

func post(t *testing.T, s http.Handler, path string, body any, want int) State {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := call(s, "POST", path, string(b), nil)
	if w.Code != want {
		t.Fatalf("%s = %d %s", path, w.Code, w.Body)
	}
	var st State
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	return st
}

func until(t *testing.T, s *Server, what string, ok func(State) bool) State {
	t.Helper()
	var st State
	for range 600 { // containers take a while on a slow computer
		s.mu.Lock()
		st = s.running()
		s.mu.Unlock()
		if ok(st) {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("never: %s; %+v", what, st)
	return st
}

func file(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func answers(app string) bool {
	c, err := net.DialTimeout("tcp", strings.TrimPrefix(app, "http://"), time.Second)
	if err == nil {
		_ = c.Close()
	}
	return err == nil
}

func TestNothingRunsBeforeApproval(t *testing.T) {
	s, apps := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, "package.json"), `{"scripts":{"dev":"node a.js"}}`)
	folder := map[string]string{"folder": dir}

	st := post(t, s, "/live/projects", folder, 200)
	if st.Approved || len(st.Processes) != 0 || len(st.Plan) != 1 || st.Plan[0].Means != "node a.js" {
		t.Fatalf("a new project = %+v", st)
	}
	post(t, s, "/live/restart", map[string]string{}, 409)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mine := []runplan.Process{{Name: "App", Command: `"` + exe + `" an-app`, Pages: true}, {Name: "Fails", Command: "exit 3"}}
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID + 1, "processes": mine}, 409)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": []runplan.Process{{Name: "x"}}}, 400)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": []runplan.Process{{Command: "npm run dev", Means: "something else"}}}, 409)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": mine}, 200)
	st = until(t, s, "the app is on the canvas", func(st State) bool {
		return st.App != "" && st.Processes[0].Status == running && st.Processes[1].Status == ended
	})
	if st.Processes[1].Code != 3 || !answers(st.App) || (*apps)[len(*apps)-1] != st.App {
		t.Fatalf("running = %+v, shell knows %q", st, *apps)
	}
	first := st.App

	// The same project again: approved, so it runs by itself. The first one is gone.
	post(t, s, "/live/projects", folder, 200)
	st = until(t, s, "it runs again", func(st State) bool { return st.App != "" && st.App != first })
	if answers(first) {
		t.Error("the app of before still runs")
	}
	post(t, s, "/live/stop", map[string]string{"id": "p1"}, 200)
	if answers(st.App) {
		t.Error("stopping did not stop it")
	}
	post(t, s, "/live/restart", map[string]string{"id": "p1"}, 200)
	st = until(t, s, "it starts again", func(st State) bool { return st.Processes[0].Address != "" && answers(st.Processes[0].Address) })
	s.Close()
	if answers(st.Processes[0].Address) {
		t.Error("closing weft left the app running")
	}
}

func TestAChangedScriptAsksAgain(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	pkg := filepath.Join(dir, "package.json")
	file(t, pkg, `{"scripts":{"dev":"echo one"}}`)
	folder := map[string]string{"folder": dir}
	st := post(t, s, "/live/projects", folder, 200)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": st.Plan}, 200)
	if st = post(t, s, "/live/projects", folder, 200); !st.Approved {
		t.Fatal("asked again without a reason")
	}
	file(t, pkg, `{"scripts":{"dev":"echo two"}}`)
	if st = post(t, s, "/live/projects", folder, 200); st.Approved || len(st.Processes) != 0 || st.Plan[0].Means != "echo two" {
		t.Fatalf("a changed script ran: %+v", st)
	}
}

// Some look for another port themselves. Then nothing is wrong any more.
func TestAPortThatIsTaken(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, "package.json"), `{"scripts":{"dev":"node dev.js"}}`)
	file(t, filepath.Join(dir, "dev.js"), `console.log("Port 3000 is in use, trying another one...");
setInterval(() => { if (require("fs").existsSync("go")) console.log("http://localhost:1"); }, 50);`)
	st := post(t, s, "/live/projects", map[string]string{"folder": dir}, 200)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": st.Plan}, 200)
	until(t, s, "it says which port", func(st State) bool {
		return len(st.Processes) > 0 && st.Processes[0].Status == running && strings.Contains(st.Processes[0].Problem, "uses port 3000.")
	})
	file(t, filepath.Join(dir, "go"), "")
	until(t, s, "it has another port", func(st State) bool { return st.Processes[0].Address != "" && st.Processes[0].Problem == "" })
}

func TestASiteWithoutCommands(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, "index.html"), "hello")
	file(t, filepath.Join(dir, ".env"), "SECRET")
	st := post(t, s, "/live/projects", map[string]string{"folder": dir}, 200)
	post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": st.Plan}, 200)
	st = until(t, s, "the site is up", func(st State) bool { return st.App != "" })
	for _, c := range []struct {
		path, host string
		want       int
	}{{"/", "", 200}, {"/.env", "", 404}, {"/", "evil.example", 404}} {
		r, _ := http.NewRequestWithContext(t.Context(), "GET", st.App+c.path, nil)
		r.Host = c.host
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != c.want {
			t.Errorf("%s as %q = %d", c.path, c.host, res.StatusCode)
		}
	}
}

func TestSocket(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ts := httptest.NewUnstartedServer(nil)
	base := "http://" + ts.Listener.Addr().String()
	s, err := New(Config{Origin: base, Secret: secret, Store: st, State: t.TempDir(), UI: os.DirFS(".")})
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = s
	ts.Start()
	defer ts.Close()
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if c, _, err := websocket.Dial(ctx, base+"/live/ws", nil); err == nil {
		_ = c.CloseNow()
		t.Fatal("a socket without the secret was accepted")
	}
	dir := t.TempDir()
	r := call2(t, base, "/live/projects", map[string]string{"folder": dir})
	call2(t, base, "/live/run", map[string]any{"project": r.Project.ID, "processes": []runplan.Process{{Name: "Echo", Command: "echo early"}}})
	until(t, s, "it ended", func(st State) bool { return st.Processes[0].Status == ended })

	// A window that opens later gets what was printed before.
	c, _, err := websocket.Dial(ctx, base+"/live/ws", &websocket.DialOptions{HTTPHeader: http.Header{SecretHeader: {secret}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	out := ""
	for strings.Count(out, "early") < 2 { // the command itself, then what it printed
		_, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("%v after %q", err, out)
		}
		var m message
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if m.Type == "output" && m.ID == "p1" {
			out += string(m.Data)
		}
	}
}

func call2(t *testing.T, base, path string, body any) State {
	t.Helper()
	b, _ := json.Marshal(body)
	r, _ := http.NewRequestWithContext(t.Context(), "POST", base+path, strings.NewReader(string(b)))
	r.Header.Set(SecretHeader, secret)
	r.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var st State
	if err := json.NewDecoder(res.Body).Decode(&st); err != nil || res.StatusCode != 200 {
		t.Fatalf("%s = %d, %v", path, res.StatusCode, err)
	}
	return st
}
