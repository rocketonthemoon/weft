package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestMoveAndRemove(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "index.html"), "<h1>one</h1>")
	file(t, filepath.Join(dir, "parts", "a.txt"), "a")
	file(t, filepath.Join(dir, "parts", "deep", "b.txt"), "b")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type did struct {
		Op    int64
		Files int
	}
	call := func(what string, body any, code int) (d did) {
		t.Helper()
		if code == 200 {
			ask(t, s, "POST", "/live/"+what+q, body, &d, code)
		} else {
			ask(t, s, "POST", "/live/"+what+q, body, nil, code)
		}
		return d
	}
	is := func(name, want string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if want == "" && err == nil || want != "" && string(b) != want {
			t.Errorf("%s holds %q", name, b)
		}
	}
	type m = map[string]any

	// A folder with all that is in it, and back.
	d := call("file/move", m{"from": "parts", "to": "web/bits"}, 200)
	is("web/bits/deep/b.txt", "b")
	is("parts/a.txt", "")
	if _, err := os.Stat(filepath.Join(dir, "parts")); err == nil || d.Files != 2 {
		t.Errorf("the old folder is still there, %+v", d)
	}
	var gone []struct{ Path string }
	ask(t, s, "POST", "/live/history/gone"+q, m{}, &gone, 200)
	if len(gone) != 0 {
		t.Errorf("renamed files are shown as deleted: %v", gone)
	}
	call("history/undo", m{"id": d.Op}, 200)
	is("parts/deep/b.txt", "b")
	is("web/bits/a.txt", "")

	// Nothing is written over, and nothing leaves the project.
	call("file/move", m{"from": "index.html", "to": "parts/a.txt"}, http.StatusConflict)
	call("file/move", m{"from": "parts", "to": "parts/in"}, http.StatusConflict)
	call("file/move", m{"from": "index.html", "to": ".git/x"}, http.StatusBadRequest)
	call("file/move", m{"from": "nowhere", "to": "x"}, http.StatusNotFound)
	call("file/remove", m{"path": ""}, http.StatusBadRequest)
	is("parts/a.txt", "a")

	// Only other capitals: on some systems that is the same file.
	call("file/move", m{"from": "index.html", "to": "Index.html"}, 200)
	is("Index.html", "<h1>one</h1>")

	// Deleted, and back.
	d = call("file/remove", m{"path": "parts"}, 200)
	if _, err := os.Stat(filepath.Join(dir, "parts")); err == nil || d.Files != 2 {
		t.Errorf("the folder is still there, %+v", d)
	}
	ask(t, s, "POST", "/live/history/gone"+q, m{}, &gone, 200)
	if len(gone) != 2 {
		t.Errorf("%v", gone)
	}
	call("history/undo", m{"id": d.Op}, 200)
	is("parts/deep/b.txt", "b")

	// A folder with nothing in it.
	if err := os.MkdirAll(filepath.Join(dir, "none", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	call("file/move", m{"from": "none", "to": "never"}, 200)
	call("file/remove", m{"path": "never"}, 200)
	if _, err := os.Stat(filepath.Join(dir, "never")); err == nil {
		t.Error("the empty folder is still there")
	}

	// A history of its own is not weft's to delete, and a link leads somewhere else.
	file(t, filepath.Join(dir, "sub", ".git", "HEAD"), "x")
	call("file/remove", m{"path": "sub"}, http.StatusConflict)
	if os.Symlink(t.TempDir(), filepath.Join(dir, "far")) == nil {
		call("file/remove", m{"path": "far"}, http.StatusConflict)
	}

	var c struct{ Plus, Minus int }
	ask(t, s, "POST", "/live/file/compare"+q, m{"path": "parts/a.txt", "text": "a\nmine\n"}, &c, 200)
	if c.Plus != 2 || c.Minus != 1 {
		t.Errorf("%+v", c)
	}
}
