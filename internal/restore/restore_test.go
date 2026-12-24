package restore

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

type project struct {
	t   *testing.T
	dir string
	r   *Repo
}

func newProject(t *testing.T, files map[string]string) project {
	t.Helper()
	p := project{t: t, dir: t.TempDir()}
	for name, text := range files {
		p.write(name, text)
	}
	r, err := Open(t.Context(), p.dir, filepath.Join(t.TempDir(), "undo git"))
	if err != nil {
		t.Fatal(err)
	}
	p.r = r
	return p
}

func (p project) write(name, text string) {
	p.t.Helper()
	f := filepath.Join(p.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p project) read(name string) string {
	b, err := os.ReadFile(filepath.Join(p.dir, filepath.FromSlash(name)))
	if err != nil {
		return "(none)"
	}
	return string(b)
}

func (p project) take() string {
	p.t.Helper()
	id, err := p.r.Take(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return id
}

func (p project) git(args ...string) string {
	p.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@b"}, args...)...)
	cmd.Dir = p.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		p.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

func TestUndoReturnsTheTurnAndNothingElse(t *testing.T) {
	p := newProject(t, map[string]string{
		"a.txt": "one\r\ntwo\n", "gone.txt": "keep me", "mine.txt": "committed", "same.txt": "same", "ü b.txt": "x",
		".gitignore": "node_modules\n.env\n", ".env": "SECRET", "node_modules/x.js": "1", ".gitattributes": "* text=auto eol=crlf\n*.txt filter=evil\n",
	})
	p.git("init", "-q")
	p.git("add", "a.txt", "gone.txt", "mine.txt")
	p.git("commit", "-q", "-m", "first")
	p.write("mine.txt", "work that is not committed")
	p.git("add", "mine.txt")
	status := p.git("status", "--porcelain")

	before := p.take()
	p.write("a.txt", "agent")
	p.write("ü b.txt", "agent")
	p.write("new/deep/file.txt", "agent")
	p.write(".env", "changed, but ignored")
	if err := os.Remove(filepath.Join(p.dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	after := p.take()

	put := p.old(before, after)
	want := []string{"a.txt", "gone.txt", "new/deep/file.txt", "ü b.txt"}
	if got := slices.Sorted(maps.Keys(put)); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %q", got)
	}
	p.write("same.txt", "written by the person")
	if err := p.r.Put(t.Context(), put); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "one\r\ntwo\n", "gone.txt": "keep me", "ü b.txt": "x", "new": "(none)",
		"mine.txt": "work that is not committed", "same.txt": "written by the person", ".env": "changed, but ignored"} {
		if got := p.read(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(p.dir, "new")); err == nil {
		t.Error("an empty folder stayed")
	}
	if got := p.git("status", "--porcelain", "--", "a.txt", "gone.txt", "mine.txt"); got != "M  mine.txt\n" {
		t.Errorf("the person's git changed: %q (before %q)", got, status)
	}
}

// old is how the files that changed were before.
func (p project) old(from, to string) map[string]Entry {
	p.t.Helper()
	list, err := p.r.Changes(p.t.Context(), from, to)
	if err != nil {
		p.t.Fatal(err)
	}
	m := map[string]Entry{}
	for _, c := range list {
		m[c.Path] = c.Old
	}
	return m
}

func TestTextAndSave(t *testing.T) {
	p := newProject(t, map[string]string{"a[1]": "1\n", "a1": "other"})
	ctx := t.Context()
	e, err := p.r.Entry(ctx, p.take(), "a[1]")
	if err != nil || e == "" {
		t.Fatal(e, err)
	}
	if s, err := p.r.Text(ctx, e); err != nil || s != "1\n" {
		t.Fatal(s, err)
	}
	two, err := p.r.Save(ctx, e, "2\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.r.Put(ctx, map[string]Entry{"a[1]": two}); err != nil || p.read("a[1]") != "2\r\n" || p.read("a1") != "other" {
		t.Fatal(err, p.read("a[1]"))
	}
	if got, _ := p.r.Entry(ctx, p.take(), "a[1]"); got != two {
		t.Fatalf("%q, want %q", got, two)
	}
	if got, err := p.r.Entry(ctx, p.take(), "nothing"); got != "" || err != nil {
		t.Fatal(got, err)
	}
}

func TestEmptyProjectAndReopen(t *testing.T) {
	p := newProject(t, nil)
	before := p.take()
	p.write("a", "1")
	put := p.old(before, p.take())
	again, err := Open(t.Context(), p.dir, p.r.git)
	if err != nil {
		t.Fatal(err)
	}
	if err := again.Put(t.Context(), put); err != nil || p.read("a") != "(none)" {
		t.Fatal("undo after opening again", err, p.read("a"))
	}
}

// git gives up when a file goes away while it looks, and leaves its index as it was. A snapshot of that would be the
// one before under a new name.
func TestTakeWhenGitGivesUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for git is a shell script")
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	p := newProject(t, map[string]string{"a": "old"})
	p.take()
	bin := t.TempDir()
	fails := filepath.Join(bin, "fails")
	script := "#!/bin/sh\ncase \" $* \" in *\" add \"*)\n  if [ -s '" + fails + "' ]; then sed -i.bak 1d '" + fails + "'; echo \"fatal: unable to stat 'tmp': No such file or directory\" >&2; exit 128; fi;;\nesac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(fails, []byte("1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.write("a", "new")
	e, err := p.r.Entry(t.Context(), p.take(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.r.Text(t.Context(), e); err != nil || got != "new" {
		t.Fatalf("the snapshot has %q, %v", got, err)
	}
	// If it never works, weft has to say so.
	if err := os.WriteFile(fails, bytes.Repeat([]byte("1\n"), 50), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.r.Take(t.Context()); err == nil {
		t.Fatal("a snapshot without the files as they are")
	}
}

func TestTakeLeavesOutUnreadable(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("everything can be read")
	}
	p := newProject(t, map[string]string{"a": "1", "secret": "x"})
	if err := os.Chmod(filepath.Join(p.dir, "secret"), 0); err != nil {
		t.Fatal(err)
	}
	id := p.take()
	if e, err := p.r.Entry(t.Context(), id, "a"); err != nil || e == "" {
		t.Fatal(e, err)
	}
}
