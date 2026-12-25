package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/history"
)

func TestWide(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	state := filepath.Join(home, "settings", "weft")
	for dir, bad := range map[string]bool{
		home: true, filepath.Dir(home): true, filepath.VolumeName(home) + string(filepath.Separator): true, filepath.Join(home, "settings"): true, state: true,
		filepath.Join(home, "code"): false, filepath.Join(home, "code", "harbor"): false, filepath.Join(home, "settings", "weft-site"): false,
	} {
		if got := wide(dir, state); (got != "") != bad {
			t.Errorf("%s: %q", dir, got)
		}
	}

	s, _ := server(t)
	defer s.Close()
	in := map[string]any{"folder": home}
	ask(t, s, "POST", "/live/projects", in, nil, http.StatusPreconditionRequired)
	var st State
	ask(t, s, "GET", "/live/state", nil, &st, 200)
	if st.Project != nil || len(st.Projects) != 0 {
		t.Fatal("it is open")
	}
	in["sure"] = true
	ask(t, s, "POST", "/live/projects", in, nil, 200)
	delete(in, "sure") // it is asked only once
	ask(t, s, "POST", "/live/projects", in, nil, 200)
}

func TestGitTakesNothingUnseen(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, ".gitignore"), ".env\n")
	file(t, filepath.Join(dir, "a.txt"), "one\n")
	gitIn(t, dir, "init", "-q", "-b", "main")
	for k, v := range map[string]string{"user.name": "Ana", "user.email": "ana@example.com", "commit.gpgsign": "false", "core.autocrlf": "false"} {
		gitIn(t, dir, "config", k, v)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-qm", "One")
	gitIn(t, dir, "switch", "-qc", "other")
	file(t, filepath.Join(dir, ".env"), "of the branch")
	gitIn(t, dir, "add", "-f", ".env")
	gitIn(t, dir, "commit", "-qm", "A secret by mistake")
	gitIn(t, dir, "switch", "-q", "main")
	file(t, filepath.Join(dir, ".env"), "of the person") // git overwrites it without a word
	file(t, filepath.Join(dir, "a.txt"), "not committed\n")

	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, http.StatusOK)
	ask(t, s, "POST", "/live/git/switch"+q, map[string]any{"branch": map[string]string{"name": "other"}}, nil, 200)
	if b, _ := os.ReadFile(filepath.Join(dir, ".env")); string(b) != "of the branch" {
		t.Fatalf("%s", b)
	}
	for name, want := range map[string]string{".env": "of the person", "a.txt": "not committed\n"} {
		var list []history.Version
		ask(t, s, "POST", "/live/history"+q, map[string]string{"path": name}, &list, 200)
		if len(list) != 1 || list[0].What != "before" || list[0].Who != "switching to other" {
			t.Fatalf("%s: %+v", name, list)
		}
		ask(t, s, "POST", "/live/history/bring"+q, map[string]string{"path": name, "sum": list[0].Sum}, nil, 200)
		if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
			t.Fatalf("%s: %s", name, b)
		}
	}

	// A lock that a git which was cut off left behind.
	lock := filepath.Join(dir, ".git", "index.lock")
	file(t, lock, "")
	var st gitState
	look := func() bool { ask(t, s, "POST", "/live/git"+q, struct{}{}, &st, 200); return st.Locked }
	if look() {
		t.Fatal("a new lock is of a git that works")
	}
	ask(t, s, "POST", "/live/git/unlock"+q, struct{}{}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/git/stage"+q, map[string]any{"files": []string{"a.txt"}}, nil, http.StatusConflict)
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if !look() {
		t.Fatal("the old lock is not seen")
	}
	ask(t, s, "POST", "/live/git/unlock"+q, struct{}{}, nil, 200)
	ask(t, s, "POST", "/live/git/stage"+q, map[string]any{"files": []string{"a.txt"}}, nil, 200)
}

func TestProjectFolderGoes(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := filepath.Join(t.TempDir(), "harbor")
	file(t, filepath.Join(dir, "a.txt"), "one")
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	is := func(want string) {
		t.Helper()
		var r struct{ Gone string }
		if ask(t, s, "GET", "/live/room", nil, &r, 200); r.Gone != want {
			t.Fatalf("%q, want %q", r.Gone, want)
		}
	}
	is("")
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	is("gone")
	save := map[string]string{"path": "a.txt", "text": "two", "rev": revOf([]byte("one"))}
	ask(t, s, "POST", "/live/file/save"+q, save, nil, http.StatusConflict)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	is("other")
	ask(t, s, "POST", "/live/file/save"+q, save, nil, http.StatusConflict)
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	is("")
	ask(t, s, "POST", "/live/file/save"+q, save, nil, 200)
}
