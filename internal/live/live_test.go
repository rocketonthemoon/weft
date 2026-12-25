package live

import (
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rocketonthemoon/weft/internal/store"
)

const (
	origin = "http://localhost:4100"
	secret = "0123456789abcdef0123456789abcdef"
)

func server(t *testing.T) (*Server, *[]string) {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	apps := &[]string{}
	s, err := New(Config{Origin: origin, Secret: secret, Store: st, State: t.TempDir(),
		UI:         fstest.MapFS{"live.html": {Data: []byte("weft")}, "a.js": {Data: []byte("1")}},
		AppChanged: func(o string) { *apps = append(*apps, o) }})
	if err != nil {
		t.Fatal(err)
	}
	return s, apps
}

func call(s http.Handler, method, path, body string, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.Header.Set(SecretHeader, secret)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestOnlyWeftsOwnPageGetsIn(t *testing.T) {
	s, apps := server(t)
	set := func(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }
	refused := map[string]func(*http.Request){
		"no secret":             func(r *http.Request) { r.Header.Del(SecretHeader) },
		"wrong secret":          set(SecretHeader, strings.Repeat("0", 32)),
		"the app's origin":      set("Origin", "http://localhost:3001"),
		"an opaque origin":      set("Origin", "null"),
		"another port":          set("Sec-Fetch-Site", "same-site"),
		"another site":          set("Sec-Fetch-Site", "cross-site"),
		"another name for us":   func(r *http.Request) { r.Host = "evil.example:4100" },
		"this port, other name": func(r *http.Request) { r.Host = "127.0.0.1:4100" },
	}
	for name, change := range refused {
		for _, at := range [][2]string{{"GET", "/"}, {"GET", "/a.js"}, {"GET", "/live/state"}, {"POST", "/live/app"}, {"POST", "/live/projects"}, {"POST", "/live/run"}, {"GET", "/live/ws"}, {"OPTIONS", "/live/app"}} {
			body := ""
			if at[0] == "POST" {
				body = `{"address":"localhost:3001","folder":"/"}`
			}
			if w := call(s, at[0], at[1], body, change); w.Code != http.StatusForbidden {
				t.Errorf("%s: %s %s = %d", name, at[0], at[1], w.Code)
			}
		}
	}
	if len(*apps) != 0 {
		t.Errorf("a refused request opened %v", *apps)
	}
	w := call(s, "GET", "/", "", set("Sec-Fetch-Site", "none"))
	if w.Code != 200 || w.Body.String() != "weft" || w.Header().Get("Origin-Agent-Cluster") != "?1" {
		t.Errorf("weft's own page = %d %q", w.Code, w.Body)
	}
	if w := call(s, "POST", "/live/app", `{"address":"localhost:3001"}`, set("Content-Type", "text/plain")); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("a plain text request = %d", w.Code)
	}
}

func TestSecretIsRequired(t *testing.T) {
	if _, err := New(Config{Secret: "short"}); err == nil {
		t.Fatal("a short secret was accepted")
	}
}

func TestOpenAppAndProject(t *testing.T) {
	s, apps := server(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := l.Addr().String()
	app := `"app":"http://localhost` + at[strings.LastIndex(at, ":"):] + `"`
	if w := call(s, "POST", "/live/app", `{"address":"http://`+at+`/login/","look":true}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), app) || len(*apps) != 0 {
		t.Fatalf("look at an app = %d %s %v", w.Code, w.Body, *apps)
	}
	if w := call(s, "POST", "/live/app", `{"address":"http://`+at+`/login/"}`, nil); w.Code != 200 || !strings.Contains(w.Body.String(), app) {
		t.Fatalf("open app = %d %s", w.Code, w.Body)
	}
	_ = l.Close()
	if w := call(s, "POST", "/live/app", `{"address":"http://`+at+`/"}`, nil); w.Code != 409 || !strings.Contains(w.Body.String(), "Nothing answers at localhost:") {
		t.Fatalf("an app that is not there = %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{`{"address":"` + origin + `"}`, `{"address":"https://example.com"}`, `{`} {
		if w := call(s, "POST", "/live/app", bad, nil); w.Code != 400 {
			t.Errorf("%s = %d", bad, w.Code)
		}
	}
	if len(*apps) != 1 {
		t.Errorf("told the shell %v", *apps)
	}
	if w := call(s, "POST", "/live/projects", `{"folder":"/no/such/folder"}`, nil); w.Code != 400 {
		t.Errorf("missing folder = %d", w.Code)
	}
	if w := call(s, "POST", "/live/projects", `{"folder":"`+filepath.ToSlash(t.TempDir())+`"}`, nil); w.Code != 200 {
		t.Errorf("folder = %d %s", w.Code, w.Body)
	}
	// How the person leaves the canvas is there the next time.
	var st State
	ask(t, s, "GET", "/live/state", nil, &st, 200)
	ask(t, s, "POST", "/live/canvas?project="+strconv.FormatInt(st.Project.ID, 10), map[string]any{"removed": []string{"/old"}}, nil, 200)
	ask(t, s, "POST", "/live/canvas?project="+strconv.FormatInt(st.Project.ID, 10), []int{1}, nil, 400)
	ask(t, s, "POST", "/live/projects/close", map[string]string{}, nil, 200)
	ask(t, s, "POST", "/live/projects", map[string]string{"folder": st.Project.Folder}, &st, 200)
	if string(st.Canvas) != `{"removed":["/old"]}` {
		t.Errorf("the canvas is %s", st.Canvas)
	}
	if w := call(s, "GET", "/live/state", "", nil); !strings.Contains(w.Body.String(), `"folder"`) {
		t.Errorf("state = %s", w.Body)
	}
}

func TestAppOrigin(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:8000/":     "http://localhost:8000",
		"http://0.0.0.0:3000":        "http://localhost:3000",
		"http://[::1]:5173/a?b":      "http://localhost:5173",
		"localhost:3001":             "http://localhost:3001",
		" HTTP://LOCALHOST:80 ":      "http://localhost",
		"https://localhost:8443":     "https://localhost:8443",
		"http://shop.localhost:3000": "http://shop.localhost:3000",
		"https://example.com":        "",
		"http://192.168.1.4:3000":    "",
		"http://localhost.evil.com":  "",
		"file:///etc/passwd":         "",
		"javascript:alert(1)":        "",
		"":                           "",
	} {
		got, err := AppOrigin(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("AppOrigin(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}
