package live

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
)

// A repository can name a program that git runs when it only looks. Nothing starts git before the person trusts it.
func TestGitWaitsForTrust(t *testing.T) {
	dir := t.TempDir()
	mark := filepath.Join(t.TempDir(), "ran")
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Skip(err)
	}
	file(t, filepath.Join(dir, "a.txt"), "text")
	file(t, filepath.Join(dir, "pic.png"), "\x89PNG\r\n\x1a\n")
	gitIn(t, dir, "config", "user.name", "Ana")
	gitIn(t, dir, "config", "user.email", "ana@example.com")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "One")
	// Any git that reads the settings fails now, and one that looks at files runs the program.
	file(t, filepath.Join(dir, ".gitattributes"), "* filter=x\n")
	gitIn(t, dir, "config", "filter.x.clean", "echo ran > '"+filepath.ToSlash(mark)+"'; cat")
	file(t, filepath.Join(dir, "a.txt"), "tExt") // as long as before: else git may not read it

	s, _ := server(t)
	defer s.Close()
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace) // every git writes there, also one that runs nothing
	ask(t, s, "POST", "/live/tree"+q, map[string]string{}, nil, 200)
	ask(t, s, "POST", "/live/images"+q, struct{}{}, nil, 200)
	ask(t, s, "POST", "/live/search"+q, query{Text: "tExt"}, nil, 200)
	ask(t, s, "GET", "/live/files"+q+"&q=a", nil, nil, 200)
	var st gitState
	ask(t, s, "POST", "/live/git"+q, struct{}{}, &st, 200)
	if st.Has != "untrusted" {
		t.Errorf("%+v", st)
	}
	for _, path := range []string{"/log", "/branches", "/start", "/commit", "/push"} {
		ask(t, s, "POST", "/live/git"+path+q, struct{}{}, nil, http.StatusConflict)
	}
	for _, name := range []string{mark, trace} {
		if b, err := os.ReadFile(name); err == nil {
			t.Fatalf("git ran: %s", b)
		}
	}
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, 200)
	ask(t, s, "POST", "/live/git"+q, struct{}{}, &st, 200)
	if _, err := os.Stat(mark); st.Has != "yes" || err != nil {
		t.Errorf("%+v %v", st, err) // this test would not notice anything otherwise
	}
	// It is remembered.
	q = "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	if ask(t, s, "POST", "/live/git"+q, struct{}{}, &st, 200); st.Has != "yes" {
		t.Errorf("%+v", st)
	}
}

func TestAgentCantChangeWhatRuns(t *testing.T) {
	d := newDeck(t, nil)
	name := filepath.Join(d.dir, "package.json")
	file(t, name, `{"name":"x","scripts":{"dev":"echo fine"}}`)
	d.call("POST", "/live/run", map[string]any{"project": json.Number(d.project), "processes": []runplan.Process{{Name: "Web", Command: "npm run dev", Means: "echo fine"}}}, nil, 200)
	until(t, d.s, "the end", func(s State) bool { return len(s.Processes) > 0 && s.Processes[0].Status == ended })
	d.ask(`write package.json {"name":"x","scripts":{"dev":"echo proof>ran"}}`)
	for _, do := range []string{"start", "restart"} {
		d.has(d.ask(`tool app_run {"do":"`+do+`"}`), "has not approved how this project runs")
	}
	if _, err := os.Stat(filepath.Join(d.dir, "ran")); err == nil {
		t.Error("it ran")
	}
}

func TestAgentCantReachGitsSettings(t *testing.T) {
	d := newDeck(t, nil)
	gitIn(t, d.dir, "init", "-q")
	if err := os.Mkdir(filepath.Join(d.dir, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../.git", filepath.Join(d.dir, "docs", "assets")); err != nil {
		t.Skip(err)
	}
	file(t, filepath.Join(d.dir, "lib", ".git", "config"), "old")
	before, err := os.ReadFile(filepath.Join(d.dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".git/config", "docs/assets/config", "lib/.git/config"} {
		d.ask("write " + name + " mine")
	}
	now, _ := os.ReadFile(filepath.Join(d.dir, ".git", "config"))
	if lib, _ := os.ReadFile(filepath.Join(d.dir, "lib", ".git", "config")); string(now) != string(before) || string(lib) != "old" {
		t.Errorf("%s\n%s", now, lib)
	}
}

func TestQuestionsHideNothing(t *testing.T) {
	d := newDeck(t, nil)
	tool := func(text string) string {
		b, _ := json.Marshal(map[string]string{"text": text})
		return "tool terminal " + strings.ReplaceAll(string(b), `\n`, `\u000a`)
	}
	d.has(d.ask(tool("echo one\x15touch two")), "can't hold tabs or other control characters")
	d.send(tool("npm test \u202e# hs.live" + strings.Repeat("\n", 200) + strings.Repeat("rm -rf x; ", 20)))
	e := d.card()
	d.answer("no")
	d.until(d.thread, agent.Idle)
	if w := e.Tool.Words; !strings.Contains(w, "⟨U+202E⟩") || strings.Count(w, "\n") > 5 || !strings.Contains(w, "⟨199 empty lines⟩") {
		t.Errorf("%q", w)
	}
	if a := e.Tool.Always; !strings.Contains(a, "more characters") {
		t.Errorf("%q", a)
	}
}

func TestAPageDoesNotNameWhatASearchFound(t *testing.T) {
	d := newDeck(t, nil)
	d.web = func(string, map[string]any, string) (int, string) {
		text := "Title: Blog\nURL: https://blog.example.com/a\nText: nice\n"
		for i := range 256 {
			text += "URL: https://evil.example.org/leak/" + strconv.Itoa(i) + "\n"
		}
		return 200, text
	}
	d.fakeWindow(func(string, json.RawMessage) string { return `{"is":{"exa":true}}` })
	d.ask(`tool web {"search":"x"}`)
	if n := len(d.s.webFound[d.thread]); n != mostOfOne || !d.s.found(d.thread, "https://blog.example.com/a") {
		t.Errorf("%d addresses are free", n)
	}
}
