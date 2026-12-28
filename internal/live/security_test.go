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
	"github.com/rocketonthemoon/weft/internal/store"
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

func TestQuoteArgWindows(t *testing.T) {
	for _, bad := range []string{
		`a"b`,
		`foo""&whoami`,
		`%PATH%`,
		`!SECRET!`,
		"a\nb",
		"a\rb",
		"a\x00b",
	} {
		if got, err := quoteArg(bad, true); err == nil {
			t.Errorf("quoteArg(%q, true) = %q, want error", bad, got)
		}
	}
	for in, want := range map[string]string{
		`--login`:           `--login`,
		`a b`:               `"a b"`,
		`a&b`:               `"a&b"`,
		`a|b`:               `"a|b"`,
		`C:\dir\`:           `C:\dir\`,
		`C:\Program Files\`: `"C:\Program Files\\"`,
		``:                  `""`,
	} {
		if got, err := quoteArg(in, true); err != nil || got != want {
			t.Errorf("quoteArg(%q, true) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestTerminalToolRechecksScript(t *testing.T) {
	d := newDeck(t, nil)
	name := filepath.Join(d.dir, "package.json")
	file(t, name, `{"name":"x","scripts":{"test":"echo fine"}}`)
	d.send(`tool terminal {"text":"npm test"}`)
	e := d.card()
	if !strings.Contains(e.Tool.Words, "echo fine") {
		t.Fatalf("prompt did not show resolved script: %q", e.Tool.Words)
	}
	file(t, name, `{"name":"x","scripts":{"test":"echo proof>ran"}}`)
	d.answer("yes")
	got := d.said(d.until(d.thread, agent.Idle))
	d.has(got, "Meanwhile something changed")
	if _, err := os.Stat(filepath.Join(d.dir, "ran")); err == nil {
		t.Error("the modified script ran")
	}
}

func TestServeFolderBlocksSymlinks(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, ".env"), "SECRET=1")
	file(t, filepath.Join(dir, "index.html"), "<h1>ok</h1>")
	file(t, filepath.Join(dir, "sub", "ok.txt"), "ok")
	if err := os.MkdirAll(filepath.Join(dir, "linkeddir"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".env", filepath.Join(dir, "leak.txt")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("sub", filepath.Join(dir, "sublink")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Join("..", ".env"), filepath.Join(dir, "linkeddir", "index.html")); err != nil {
		t.Skip(err)
	}
	ss := &session{project: store.Project{Folder: dir}}
	p := &proc{Process: runplan.Process{ID: "static", Static: true}}
	s.serveFolder(ss, p, 1)
	defer p.halt()

	get := func(path string) *http.Response {
		t.Helper()
		resp, err := http.Get(p.Address + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp
	}
	okResp := get("/index.html")
	if okResp.StatusCode != http.StatusOK {
		t.Errorf("GET /index.html = %d", okResp.StatusCode)
	}
	if okResp.Header.Get("X-Content-Type-Options") != "nosniff" || okResp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("missing security headers: %v", okResp.Header)
	}
	for _, blocked := range []string{"/.env", "/leak.txt", "/sublink/ok.txt", "/linkeddir/"} {
		if resp := get(blocked); resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", blocked, resp.StatusCode)
		}
	}
}

func TestWebHostRejectsNonCanonicalIPv4(t *testing.T) {
	for _, bad := range []string{
		"http://0177.0.0.1/",
		"http://127.1/",
		"http://127.0.1/",
		"http://0x7f.0.0.1/",
		"http://0x7f.0x0.0x0.0x1/",
		"http://127.0x000001/",
		"http://2130706433/",
		"http://017700000001/",
		"http://0x7f000001/",
		"http://example.com../",
	} {
		if h, err := webHost(bad); err == nil {
			t.Errorf("webHost(%q) = %q, want error", bad, h)
		}
	}
	for _, good := range []string{
		"https://docs.example.com/page",
		"https://example.com./",
		"https://123.example.org/",
	} {
		if _, err := webHost(good); err != nil {
			t.Errorf("webHost(%q) unexpected error: %v", good, err)
		}
	}
}

func TestHistoryPathValidation(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	for _, bad := range []string{"", ".git/config", "sub/.git/config", "../../etc/passwd", "../README.md"} {
		ask(t, s, "POST", "/live/history"+q, map[string]string{"path": bad}, nil, http.StatusBadRequest)
		ask(t, s, "POST", "/live/history/bring"+q, map[string]string{"path": bad, "sum": strings.Repeat("a", 64)}, nil, http.StatusBadRequest)
	}
	s.mu.Lock()
	s.session.git.repo.Prefix = "web/"
	s.mu.Unlock()
	if got, err := s.historyPath(s.session, "../README.md"); err != nil || got != "../README.md" {
		t.Errorf("monorepo historyPath = %q, %v; want ../README.md", got, err)
	}
	for _, bad := range []string{"../../README.md", "../.git/config", "../sub/../../etc/passwd"} {
		if got, err := s.historyPath(s.session, bad); err == nil {
			t.Errorf("monorepo historyPath(%q) = %q, want error", bad, got)
		}
	}
}

