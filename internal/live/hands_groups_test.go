package live

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
)

// Every tool, with each choice of the person. What is risky is written down here a second time, so that nothing becomes
// free by mistake. A new tool has to be added.
func TestEveryToolAsks(t *testing.T) {
	d := newDeck(t, nil)
	d.fakeWindow(func(what string, _ json.RawMessage) string {
		return `{"is":{"text":"Done here.","page":"/book","names":["button “Send”"]}}`
	})
	dir := d.s.session.project.Folder
	d.call("POST", "/live/git/start", struct{}{}, nil, 200)
	gitIn(t, dir, "config", "user.name", "Ada")
	gitIn(t, dir, "config", "user.email", "ada@example.com")
	d.call("POST", "/live/run", map[string]any{"project": json.Number(d.project), "processes": []runplan.Process{{Name: "Web", Static: true, Pages: true}}}, nil, 200)
	d.access(agent.Full)
	helper := d.ask(`tool thread_ask {"agent":"Skipper","title":"Wait","text":"tell"}`)
	helper = strings.Fields(helper[strings.Index(helper, "thread "):])[1]

	type row struct {
		tool, input string
		risk        risk
	}
	all := []row{
		{"answer_wait", `{"id":"x"}`, looks},
		{"weft_state", `{}`, looks},
		{"goal", `{"is":"blocked","why":"x"}`, looks},
		{"focus", `{"text":"Running checks"}`, looks},
		{"ask_question", `{"question":"Which one?","options":["One","Two"]}`, looks},
		{"schedule", `{"text":"tell","every":"day","at":"09:00"}`, danger},
		{"page_read", `{}`, looks},
		{"page_picture", `{}`, looks},
		{"page_audit", `{}`, looks},
		{"design_list", `{}`, looks},
		{"design_picture", `{"file":"design.weft"}`, looks},
		{"page_log", `{}`, looks},
		{"page_wait", `{}`, looks},
		{"page_open", `{"page":"/"}`, usual},
		{"page_do", `{"steps":[{"do":"click","element":"a"}]}`, usual},
		{"page_run", `{"code":"1"}`, danger},
		{"page_variations", `{"action":"list"}`, usual},
		{"page_motion", `{}`, looks},
		{"app_output", `{"id":"x"}`, looks},
		{"app_run", `{"do":"restart"}`, usual},
		{"check_run", `{}`, usual},
		{"terminal", `{"text":"echo hi"}`, danger},
		{"show", `{"view":"git"}`, usual},
		{"canvas", `{}`, usual},
		{"export", `{"as":"png","pages":["/"]}`, usual},
		{"git_status", `{}`, looks},
		{"git_diff", `{}`, looks},
		{"git_commit", `{"message":"Change"}`, usual},
		{"git_change", `{"do":"create","branch":"other"}`, danger},
		{"web", `{"search":"runes"}`, usual},
		{"web", `{"pages":["https://other.example.com/?a=b"]}`, danger},
		{"agents", `{}`, looks},
		{"thread_read", `{"thread":"` + helper + `"}`, looks},
		{"thread_stop", `{"thread":"` + helper + `"}`, usual},
		{"thread_ask", `{"agent":"Skipper","text":"tell"}`, danger},
	}
	for _, h := range d.s.hands {
		if !slices.ContainsFunc(all, func(x row) bool { return x.tool == h.Name }) {
			t.Errorf("%s is not in this test", h.Name)
		}
	}
	for _, mode := range []string{agent.AskAlways, agent.AskRisky, agent.Full} {
		d.access(mode)
		for _, x := range all {
			d.send("tool " + x.tool + " " + x.input)
			if x.tool == "ask_question" {
				d.answer("opt:0")
				got := d.said(d.until(d.thread, agent.Idle))
				if !strings.Contains(got, "The person answered: One") {
					t.Errorf("%s with %q: %s", x.tool, mode, got)
				}
				continue
			}
			asked := x.tool == "schedule" || x.risk == danger && mode != agent.Full || x.risk == usual && mode == agent.AskAlways
			if asked {
				d.answer("no")
			}
			got := d.said(d.until(d.thread, agent.Idle)) // fails if it asks and should not
			if strings.Contains(got, "The person said no") != asked {
				t.Errorf("%s with %q: %s", x.tool, mode, got)
			}
		}
	}
}

func TestToolsTurnedOff(t *testing.T) {
	d := newDeck(t, nil)
	turn := func(id string, on bool) (list []group) {
		d.call("POST", "/live/hands", map[string]any{"id": id, "on": on}, &list, 200)
		return list
	}
	key := d.ask("key")
	offered := func() string {
		r, _ := http.NewRequest("POST", d.origin+handsPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Authorization", "Bearer "+key)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var out json.RawMessage
		_ = json.NewDecoder(res.Body).Decode(&out)
		return string(out)
	}
	for _, g := range groups {
		if !slices.ContainsFunc(d.s.hands, func(h *hand) bool { return h.group == g.ID }) {
			t.Errorf("no tool is in %s", g.ID)
		}
	}
	d.has(offered(), "git_status", "page_read", "terminal", "thread_ask")
	turn("git", false)
	if list := turn("agents", false); !list[0].On || !list[2].On || list[3].On || !list[4].On || list[5].On {
		t.Errorf("%+v", list)
	}
	if got := offered(); strings.Contains(got, `"git_status"`) || strings.Contains(got, `"thread_ask"`) || !strings.Contains(got, `"page_read"`) {
		t.Errorf("offered: %s", got)
	}
	d.access(agent.Full) // full access does not turn it on again
	d.has(d.ask("tool git_status"), "The person turned this off in this project.")
	d.has(d.ask("tool weft_state"), "programs")
	turn("git", true)
	d.has(offered(), "git_status")
	turn("weft", false)
	if got := offered(); !strings.Contains(got, `"git_status"`) || strings.Contains(got, `"canvas"`) {
		t.Errorf("offered: %s", got)
	}
	turn("nothing", false)
	d.has(offered(), "git_status")
}

// Showing and git were one choice before.
func TestOldChoiceOfTools(t *testing.T) {
	d := newDeck(t, nil)
	if err := d.s.cfg.Store.SetSetting(t.Context(), "hands off "+d.project, "weft agents"); err != nil {
		t.Fatal(err)
	}
	on := func(list []group) (ids string) {
		for _, g := range list {
			if g.On {
				ids += g.ID + " "
			}
		}
		return ids
	}
	var list []group
	if d.call("GET", "/live/hands", nil, &list, 200); on(list) != "pages run web " {
		t.Errorf("%+v", list)
	}
	if d.call("POST", "/live/hands", map[string]any{"id": "weft", "on": true}, &list, 200); on(list) != "pages run weft web " {
		t.Errorf("%+v", list)
	}
}

func TestManyUses(t *testing.T) {
	d := newDeck(t, nil)
	d.send(strings.Repeat("quiet weft_state\n", 101) + "wait")
	told := false
	for i := 0; i < 400 && !told; i++ {
		h, list := d.read(d.thread)
		told = h.Uses == 100 && slices.ContainsFunc(list, func(e agent.Entry) bool {
			return e.Type == "note" && strings.Contains(e.Text, "used weft 100 times")
		})
		time.Sleep(25 * time.Millisecond)
	}
	if !told {
		t.Fatal("the person is not told")
	}
	d.call("POST", "/live/threads/stop", map[string]string{"thread": d.thread}, nil, 200)
	d.until(d.thread, agent.Idle)
	d.ask("tell")
	if h, _ := d.read(d.thread); h.Uses != 0 {
		t.Error("the next request begins with the count of the last")
	}
}

// After weft was closed, or its core broke, an old key opens nothing.
func TestKeysEndWithTheCore(t *testing.T) {
	d := newDeck(t, nil)
	key := d.ask("key")
	st, state := d.s.cfg.Store, filepath.Join(t.TempDir(), "state")
	d.s.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + strings.Replace(ln.Addr().String(), "127.0.0.1", "localhost", 1)
	s, err := New(Config{Origin: origin, Secret: secret, Store: st, State: state, Program: os.Args[0], AppChanged: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: s} //nolint:gosec // a test
	go func() { _ = srv.Serve(ln) }()
	defer func() { s.Close(); _ = srv.Close() }()
	d.s, d.origin, d.project = s, origin, ""
	var now State
	d.call("POST", "/live/projects", map[string]string{"folder": d.dir}, &now, 200)
	d.project = strconv.FormatInt(now.Project.ID, 10)
	try := func(k string) int {
		r, _ := http.NewRequest("POST", d.origin+handsPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Authorization", "Bearer "+k)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	fresh := d.ask("key")
	if fresh == key || try(key) != http.StatusForbidden || try(fresh) != 200 {
		t.Error("the key from before still works, or the new one does not")
	}
}

func TestCheckRunApprovalGateAndGreenSkip(t *testing.T) {
	d := newDeck(t, nil)
	d.access(agent.Full)

	// Without approved checks, check_run refuses and never runs anything.
	d.has(d.ask(`tool check_run {}`), "There are no approved checks")

	// Set up an approved check whose counter file lives outside the workspace so it does not change snapshots.
	counter := filepath.Join(t.TempDir(), "count")
	file(t, filepath.Join(d.dir, "app.txt"), "start")
	cmd := "echo x >> " + quote(counter) + " && " + grep("ok")
	d.choose(cmd, 200)
	d.checked(agent.CheckFailed)

	// Unknown check names are rejected.
	d.has(d.ask(`tool check_run {"names":["Nope"]}`), "No approved check named Nope")

	countRuns := func() int {
		b, _ := os.ReadFile(counter)
		return len(strings.Fields(string(b)))
	}
	before := countRuns()

	// Write "ok" and run check_run in the same turn: post-turn check must be skipped.
	got := d.ask("write app.txt ok\ntool check_run {}")
	d.has(got, "Mine: passed")
	d.until(d.thread, agent.Idle)
	if after := countRuns(); after != before+1 {
		t.Fatalf("expected exactly 1 check run (green skip), got %d (before=%d after=%d)", after-before, before, after)
	}

	// If an approved script changes on disk, check_run refuses and does not run it.
	file(t, filepath.Join(d.dir, "package.json"), `{"scripts":{"lint":"echo fine"}}`)
	var c ChecksState
	d.call("GET", "/live/checks", nil, &c, 200)
	lintName := ""
	for i := range c.List {
		if strings.EqualFold(c.List[i].Means, "echo fine") {
			c.List[i].On = true
			lintName = c.List[i].Name
		}
	}
	if lintName == "" {
		t.Fatalf("did not discover lint check in %+v", c.List)
	}
	d.call("POST", "/live/checks", keptChecks{List: c.List, Repair: true}, nil, 200)
	marker := filepath.Join(d.dir, "should-not-exist")
	d.send("sneak package.json {\"scripts\":{\"lint\":\"echo > " + strings.ReplaceAll(marker, `\`, `\\`) + "\"}}")
	d.until(d.thread, agent.Idle)
	d.has(d.ask(`tool check_run {"names":["`+lintName+`"]}`), "another one now")
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("unapproved changed script ran via check_run")
	}
}
