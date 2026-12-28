package safe

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func room(t *testing.T) (string, *os.Root) {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return dir, root
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte(text), 0o644)); err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, dir, name, want string) {
	t.Helper()
	if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
		t.Fatalf("%s holds %q, %v; want %q", name, b, err, want)
	}
}

func sum(t *testing.T, root *os.Root, name string) string {
	t.Helper()
	s, err := Sum(root, name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func alone(t *testing.T, dir string, want int) {
	t.Helper()
	if l, _ := os.ReadDir(dir); len(l) != want {
		t.Fatalf("there are %d files, want %d: %v", len(l), want, l)
	}
}

func TestWrite(t *testing.T) {
	dir, root := room(t)
	if err := Write(root, filepath.Join("a", "b", "new.txt"), strings.NewReader("one"), "", 0o644); err != nil {
		t.Fatal(err)
	}
	is(t, dir, "a/b/new.txt", "one")
	put(t, dir, "x.sh", "old")
	if err := os.Chmod(filepath.Join(dir, "x.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, "x.sh", strings.NewReader("new"), sum(t, root, "x.sh"), 0o600); err != nil {
		t.Fatal(err)
	}
	is(t, dir, "x.sh", "new")
	if i, _ := os.Stat(filepath.Join(dir, "x.sh")); runtime.GOOS != "windows" && i.Mode().Perm() != 0o755 {
		t.Fatalf("its mode is %v now", i.Mode())
	}
	if err := Write(root, "x.sh", strings.NewReader("bad"), "something else", 0o644); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if err := Write(root, "x.sh", strings.NewReader("bad"), "", 0o644); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	if err := Write(root, "a", strings.NewReader("bad"), "", 0o644); !errors.Is(err, ErrNotFile) {
		t.Fatal(err)
	}
	is(t, dir, "x.sh", "new")
	alone(t, dir, 2)
	if err := Remove(root, filepath.Join("a", "b", "new.txt"), sum(t, root, "a/b/new.txt")); err != nil {
		t.Fatal(err)
	}
	alone(t, dir, 1)
}

// A stop at any moment leaves the old or the new version, and what is left over can be tidied.
func TestStopAnywhere(t *testing.T) {
	defer func() { step = func(string) {} }()
	for _, at := range []string{"create", "write", "flush", "check", "rename", "renamed"} {
		dir, root := room(t)
		put(t, dir, "f", "old")
		was := sum(t, root, "f")
		// Ends the goroutine without the clean-up that a real kill would not do either.
		stop := make(chan struct{})
		step = func(s string) {
			if s == at {
				close(stop)
				select {}
			}
		}
		go func() { _ = Write(root, "f", strings.NewReader("new"), was, 0) }()
		<-stop
		want := "old"
		if at == "renamed" {
			want = "new"
		}
		is(t, dir, "f", want)
		if runtime.GOOS != "windows" { // there the stopped write still holds it
			Tidy(root, ".")
			alone(t, dir, 1)
		}
	}
}

type broken struct{ err error }

func (b broken) Read([]byte) (int, error) { return 0, b.err }

func TestFailedWriteLeavesNothing(t *testing.T) {
	dir, root := room(t)
	put(t, dir, "f", "old")
	want := errors.New("no")
	if err := Write(root, "f", io.MultiReader(strings.NewReader("half"), broken{want}), sum(t, root, "f"), 0); !errors.Is(err, want) {
		t.Fatal(err)
	}
	is(t, dir, "f", "old")
	alone(t, dir, 1)
}

func TestChangedOnTheWay(t *testing.T) {
	defer func() { step = func(string) {} }()
	dir, root := room(t)
	put(t, dir, "f", "old")
	step = func(s string) {
		if s == "flush" {
			put(t, dir, "f", "theirs")
		}
	}
	if err := Write(root, "f", strings.NewReader("mine"), sum(t, root, "f"), 0); !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
	is(t, dir, "f", "theirs")
	alone(t, dir, 1)
}

func TestProtected(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write everything")
	}
	dir, root := room(t)
	put(t, dir, "f", "old")
	if err := os.Chmod(filepath.Join(dir, "f"), 0o444); err != nil {
		t.Fatal(err)
	}
	err := Write(root, "f", strings.NewReader("new"), sum(t, root, "f"), 0)
	if !errors.Is(err, fs.ErrPermission) || Explain(err) == "" {
		t.Fatal(err)
	}
	is(t, dir, "f", "old")
	_ = os.Chmod(filepath.Join(dir, "f"), 0o644)
	if runtime.GOOS == "windows" {
		return
	}
	// A folder where no file can be made: the file itself can still be written.
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o755) }()
	if err := Write(root, "f", strings.NewReader("n"), sum(t, root, "f"), 0); err != nil {
		t.Fatal(err)
	}
	is(t, dir, "f", "n")
}

func TestLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	dir, root := room(t)
	put(t, dir, "real/deep/f", "old")
	put(t, dir, "g", "old")
	link := func(to, name string) {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	link("real/deep", "d")
	link("../../g", "real/deep/up") // through d this is not dir/../..
	link(filepath.Join(filepath.Dir(dir), "outside"), "abs")
	link("../outside", "out")
	link("loop", "loop")
	for name, where := range map[string]string{"d/f": "real/deep/f", "d/up": "g"} {
		if err := Write(root, name, strings.NewReader("new"), sum(t, root, name), 0); err != nil {
			t.Fatal(name, err)
		}
		is(t, dir, where, "new")
	}
	if i, _ := os.Lstat(filepath.Join(dir, "real/deep/up")); i.Mode()&fs.ModeSymlink == 0 {
		t.Fatal("the link is gone")
	}
	for _, name := range []string{"abs", "out", "loop"} {
		if err := Write(root, name, strings.NewReader("x"), "", 0o644); err == nil {
			t.Fatal(name + " was written")
		}
	}
	if err := os.Link(filepath.Join(dir, "g"), filepath.Join(dir, "g2")); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, "g", strings.NewReader("x"), sum(t, root, "g"), 0); err != nil {
		t.Fatal(err)
	}
	is(t, dir, "g2", "x") // still one file with two names
	for _, bad := range []string{"/etc/passwd", `\etc\passwd`, "../outside"} {
		if _, err := Resolve(root, bad); err == nil {
			t.Errorf("Resolve(%q) succeeded", bad)
		}
	}
	link(`\outside`, "bsabs")
	if _, err := Resolve(root, "bsabs"); err == nil {
		t.Error(`Resolve("bsabs") succeeded for root-relative symlink`)
	}
}

func TestGitIsLeftAlone(t *testing.T) {
	for name, want := range map[string]bool{
		".git/config": true, "a/.GIT/x": true, `a\.git\x`: true, ".git./x": true, ".git /x": true, "GIT~1/x": true, ".git::$INDEX_ALLOCATION/x": true, ".g\u200cit/x": true, ".git": true,
		".gitignore": false, ".github/x": false, "a.git/x": false, "git/x": false, "git~x/a": false,
	} {
		if InGit(name) != want {
			t.Errorf("%q", name)
		}
	}
	dir, root := room(t)
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".git/config", "old")
	names := []string{".git/config"}
	if os.Symlink(".git", filepath.Join(dir, "link")) == nil {
		names = append(names, "link/config")
	}
	for _, name := range names {
		if err := Write(root, name, strings.NewReader("new"), sum(t, root, name), 0o600); !errors.Is(err, ErrGit) {
			t.Errorf("%s: %v", name, err)
		}
		if err := Remove(root, name, sum(t, root, name)); !errors.Is(err, ErrGit) {
			t.Errorf("%s: %v", name, err)
		}
	}
	is(t, dir, ".git/config", "old")
}

// Another program, such as a virus scanner or an editor, often reads a file at the moment when its new version is ready.
func TestWriteWhileAnotherProgramReads(t *testing.T) {
	dir, root := room(t)
	put(t, dir, "a", "old")
	was, err := Sum(root, "a")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, func() { _ = f.Close() })
	if err := Write(root, "a", strings.NewReader("new"), was, 0o600); err != nil {
		t.Fatalf("%v (%s)", err, Explain(err))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a")); string(b) != "new" {
		t.Fatalf("%q", b)
	}
}
