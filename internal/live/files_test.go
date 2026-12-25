package live

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "index.html"), "one\r\ntwo\n")
	file(t, filepath.Join(dir, "web", "Row.jsx"), "x")
	file(t, filepath.Join(dir, ".gitignore"), "out\n")
	file(t, filepath.Join(dir, "out", "a.js"), "x")
	file(t, filepath.Join(dir, "pic.png"), "\x89PNG\x00\xff")
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Skip(err)
	}
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, http.StatusOK)
	var list []entry
	ask(t, s, "POST", "/live/tree"+q, map[string]string{}, &list, http.StatusOK)
	if len(list) != 5 || list[0] != (entry{"out", true, true}) || list[1] != (entry{"web", true, false}) || list[2].Name != ".gitignore" {
		t.Fatalf("%+v", list)
	}
	ask(t, s, "POST", "/live/tree"+q, map[string]string{"path": "web"}, &list, http.StatusOK)
	if len(list) != 1 || list[0].Name != "Row.jsx" {
		t.Fatalf("%+v", list)
	}

	var f, pic, gone textFile
	ask(t, s, "POST", "/live/file"+q, map[string]string{"path": "index.html"}, &f, http.StatusOK)
	ask(t, s, "POST", "/live/file"+q, map[string]string{"path": "pic.png"}, &pic, http.StatusOK)
	ask(t, s, "POST", "/live/file"+q, map[string]string{"path": "gone.txt"}, &gone, http.StatusOK)
	if f.Text != "one\r\ntwo\n" || pic.No == "" || pic.Text != "" || gone.No == "" || gone.Rev != "" {
		t.Fatalf("%+v %+v %+v", f, pic, gone)
	}
	for _, bad := range []string{".git/config", "web/../.git/config", ""} {
		ask(t, s, "POST", "/live/file"+q, map[string]string{"path": bad}, nil, http.StatusBadRequest)
	}

	// Somebody else changed it: nothing is written.
	var r struct {
		Rev     string
		Changed bool
	}
	file(t, filepath.Join(dir, "index.html"), "theirs")
	ask(t, s, "POST", "/live/file/save"+q, textFile{Path: "index.html", Text: "mine", Rev: f.Rev}, &r, http.StatusOK)
	if b, _ := os.ReadFile(filepath.Join(dir, "index.html")); !r.Changed || string(b) != "theirs" {
		t.Fatalf("%+v %s", r, b)
	}
	ask(t, s, "POST", "/live/file/save"+q, textFile{Path: "index.html", Text: "mine", Rev: r.Rev}, &r, http.StatusOK)
	revs := map[string]string{}
	ask(t, s, "POST", "/live/file/revs"+q, map[string][]string{"paths": {"index.html", "gone.txt"}}, &revs, http.StatusOK)
	if b, _ := os.ReadFile(filepath.Join(dir, "index.html")); string(b) != "mine" || revs["index.html"] != r.Rev || revs["gone.txt"] != "" {
		t.Fatalf("%s %+v %+v", b, r, revs)
	}

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "away")); err != nil {
		t.Skip(err)
	}
	ask(t, s, "POST", "/live/tree"+q, map[string]string{}, &list, http.StatusOK)
	for _, e := range list {
		if e.Name == "away" {
			t.Error("a link out of the project is shown")
		}
	}
	// What weft opens it can also save, up to the largest file. One that it could not open again is not written.
	large := strings.Repeat("\x01", maxText)
	ask(t, s, "POST", "/live/file/save"+q, textFile{Path: "large.txt", Text: large}, &r, http.StatusOK)
	ask(t, s, "POST", "/live/file/save"+q, textFile{Path: "large.txt", Text: large + "x", Rev: r.Rev}, nil, http.StatusRequestEntityTooLarge)
	s2 := call(s, "POST", "/live/file/save"+q, `{"path":"away/x.txt","text":"no"}`, nil)
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); err == nil {
		t.Errorf("written outside: %d", s2.Code)
	}
}
