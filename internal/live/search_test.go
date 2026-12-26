package live

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/disk"
)

type searched struct {
	Files []foundFile
	Count int
	More  bool
}

func TestSearchAndReplace(t *testing.T) { searchAndReplace(t) }

// The same when not all new texts are in memory at a time: each file still gets its own.
func TestReplaceInParts(t *testing.T) {
	was := keepAtOnce
	defer func() { keepAtOnce = was }()
	keepAtOnce = 1
	searchAndReplace(t)
}

func searchAndReplace(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := exec.Command("git", "init", "-q", dir).Run(); err != nil {
		t.Skip(err)
	}
	const a, b = "Price $5\r\n  the price, prices and price\r\n", "const price = 'préis';\n"
	file(t, filepath.Join(dir, "a.txt"), a)
	file(t, filepath.Join(dir, "web", "b.js"), b)
	file(t, filepath.Join(dir, ".gitignore"), "out\n")
	file(t, filepath.Join(dir, "out", "c.js"), "price")
	file(t, filepath.Join(dir, "pic.png"), "\x89PNG\x00price")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, http.StatusOK)
	look := func(in query) (r searched) {
		t.Helper()
		ask(t, s, "POST", "/live/search"+q, in, &r, http.StatusOK)
		return r
	}
	for _, c := range []struct {
		q    query
		want int
	}{
		{query{Text: "price"}, 5}, {query{Text: "price", Case: true}, 4}, {query{Text: "price", Word: true}, 4},
		{query{Text: "$5"}, 1}, {query{Text: "pr[a-z]+s", Regex: true}, 1}, {query{Text: "x*", Regex: true}, 0}, {query{Text: "pr", Word: true}, 0},
	} {
		if r := look(c.q); r.Count != c.want || r.More {
			t.Errorf("%+v: %+v", c.q, r)
		}
	}
	ask(t, s, "POST", "/live/search"+q, query{Text: "(", Regex: true}, nil, http.StatusBadRequest)

	type at struct {
		Path string `json:"path"`
		Rev  string `json:"rev"`
	}
	put := func(in query, with string, only *int, status int) {
		t.Helper()
		files := []at{}
		for _, f := range look(in).Files {
			if only == nil || f.Path == "a.txt" {
				files = append(files, at{f.Path, f.Rev})
			}
		}
		ask(t, s, "POST", "/live/replace"+q, map[string]any{"query": in, "with": with, "only": only, "files": files}, nil, status)
	}
	is := func(name, want string) {
		t.Helper()
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Fatalf("%s is %q, not %q", name, got, want)
		}
	}
	two := 2
	put(query{Text: "price"}, "cost $1", &two, http.StatusOK)
	is("a.txt", "Price $5\r\n  the price, cost $1s and price\r\n")
	var left []string
	ask(t, s, "POST", "/live/unwrite"+q, struct{}{}, &left, http.StatusOK)
	is("a.txt", a)
	put(query{Text: "(pri)(ce)", Regex: true, Case: true}, "$2$1_$$ $x", nil, http.StatusOK)
	is("a.txt", "Price $5\r\n  the cepri_$ $x, cepri_$ $xs and cepri_$ $x\r\n")
	is(filepath.Join("web", "b.js"), "const cepri_$ $x = 'préis';\n")
	is(filepath.Join("out", "c.js"), "price")
	// What someone changed since then stays.
	file(t, filepath.Join(dir, "a.txt"), "mine")
	ask(t, s, "POST", "/live/unwrite"+q, struct{}{}, &left, http.StatusOK)
	is("a.txt", "mine")
	is(filepath.Join("web", "b.js"), b)
	if len(left) != 1 || left[0] != "a.txt" {
		t.Fatal(left)
	}
	// If one file is not as it was, none is written.
	free := disk.Free
	disk.Free = func(string) (uint64, error) { return disk.None - 1, nil }
	put(query{Text: "price"}, "cost", nil, http.StatusConflict)
	disk.Free = free
	ask(t, s, "POST", "/live/replace"+q, map[string]any{"query": query{Text: "price"}, "with": "x", "files": []at{{"web/b.js", revOf([]byte(b))}, {"a.txt", "old"}}}, nil, http.StatusConflict)
	is(filepath.Join("web", "b.js"), b)
}

func TestImages(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\nold"
	dir := t.TempDir()
	file(t, filepath.Join(dir, "public", "a.png"), png)
	file(t, filepath.Join(dir, "public", "b.svg"), "<svg><script>1</script></svg>")
	file(t, filepath.Join(dir, "secret.txt"), "x")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	var list []struct{ Path string }
	ask(t, s, "POST", "/live/images"+q, struct{}{}, &list, http.StatusOK)
	if len(list) != 2 || list[0].Path != "public/a.png" {
		t.Fatalf("%+v", list)
	}
	file(t, filepath.Join(dir, "design", "Home.weft"), "<!doctype html>")
	var designs []string
	ask(t, s, "POST", "/live/designs"+q, struct{}{}, &designs, http.StatusOK)
	if len(designs) != 1 || designs[0] != "design/Home.weft" {
		t.Fatal(designs)
	}
	get := func(name string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", s.cfg.Origin+"/live/image"+q+"&path="+name, nil)
		r.Header.Set(SecretHeader, s.cfg.Secret)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w
	}
	if w := get("public/a.png"); w.Code != 200 || w.Body.String() != png || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal(w)
	}
	if w := get("public/b.svg"); w.Header().Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox" {
		t.Fatal(w.Header())
	}
	file(t, filepath.Join(dir, "design", "film.mp4"), "film")
	if w := get("design/film.mp4"); w.Code != 200 || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatal(w)
	}
	for _, no := range []string{"../film.mp4", "secret.txt", "../x.png", "public", ".git/a.png"} {
		if w := get(no); w.Code != http.StatusNotFound {
			t.Fatal(no, w.Code)
		}
	}
	send := func(name, more, body string) int {
		r := httptest.NewRequest("POST", s.cfg.Origin+"/live/image"+q+"&path="+name+more, bytes.NewReader([]byte(body)))
		r.Header.Set(SecretHeader, s.cfg.Secret)
		r.Header.Set("Content-Type", "application/octet-stream")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	is := func(name, want string) {
		t.Helper()
		if got, _ := os.ReadFile(filepath.Join(dir, "public", name)); string(got) != want {
			t.Fatalf("%s is %q", name, got)
		}
	}
	if c := send("public/a.png", "&over=1", "\xff\xd8\xffjpeg"); c != http.StatusConflict {
		t.Fatal(c)
	}
	if c := send("public/a.png", "", png+"2"); c != http.StatusOK {
		t.Fatal(c)
	}
	is("a.png", png)
	is("a-2.png", png+"2")
	ask(t, s, "POST", "/live/unwrite"+q, struct{}{}, nil, http.StatusOK)
	is("a-2.png", "")
	if c := send("public/a.png", "&over=1", png+"3"); c != http.StatusOK {
		t.Fatal(c)
	}
	is("a.png", png+"3")
	ask(t, s, "POST", "/live/unwrite"+q, struct{}{}, nil, http.StatusOK)
	is("a.png", png)
	if c := send("public/x.html", "", "<svg"); c != http.StatusBadRequest {
		t.Fatal(c)
	}
}

// Looking at files waits for no change that still goes on, and a new search gives up the one before.
func TestSearchFindsAFileThatIsNew(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "a.txt"), "price")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	for i, name := range []string{"b.txt", "c.txt"} {
		file(t, filepath.Join(dir, name), "price")
		var r searched
		ask(t, s, "POST", "/live/search"+q, query{Text: "price"}, &r, http.StatusOK)
		if r.Count != i+2 {
			t.Errorf("%+v", r)
		}
	}
}

// A list that took too long is not all of it, so it is not kept.
func TestAHalfListIsNotKept(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, all := listFiles(ctx, t.TempDir(), false); all {
		t.Error("it says that these are all")
	}
}

func TestLookingWaitsForNothing(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "a.txt"), "price")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	gaveUp := false
	s.mu.Lock()
	ss := s.session
	ss.unsearch = func() { gaveUp = true }
	s.mu.Unlock()
	ss.code.mu.Lock()
	defer ss.code.mu.Unlock()
	done := make(chan bool)
	go func() {
		defer close(done)
		for _, p := range []string{"tree", "designs", "images", "history/gone", "history/size"} {
			ask(t, s, "POST", "/live/"+p+q, struct{}{}, nil, http.StatusOK)
		}
		var r searched
		ask(t, s, "POST", "/live/search"+q, query{Text: "price"}, &r, http.StatusOK)
		if r.Count != 1 || r.More {
			t.Errorf("%+v", r)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits")
	}
	if !gaveUp {
		t.Error("the search before goes on")
	}
}

// How an open file is now is not told in the middle of a save: the window would take its own change for somebody else's.
func TestOpenFilesWaitForASave(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "a.txt"), "old")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	s.mu.Lock()
	ss := s.session
	s.mu.Unlock()
	for _, p := range []string{"file", "file/revs", "file/compare"} {
		ss.code.mu.Lock() // as a save does
		done := make(chan bool)
		go func() {
			defer close(done)
			ask(t, s, "POST", "/live/"+p+q, map[string]any{"path": "a.txt", "paths": []string{"a.txt"}}, nil, http.StatusOK)
		}()
		select {
		case <-done:
			t.Error(p, "does not wait")
		case <-time.After(100 * time.Millisecond):
		}
		ss.code.mu.Unlock()
		<-done
	}
}
