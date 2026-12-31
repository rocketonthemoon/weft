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
	p.r.IncludeEnvFiles = func() bool { return true }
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
	p.write(".env", "changed")
	if err := os.Remove(filepath.Join(p.dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	after := p.take()

	put := p.old(before, after)
	want := []string{".env", "a.txt", "gone.txt", "new/deep/file.txt", "ü b.txt"}
	if got := slices.Sorted(maps.Keys(put)); !reflect.DeepEqual(got, want) {
		t.Fatalf("changes = %q", got)
	}
	p.write("same.txt", "written by the person")
	if err := p.r.Put(t.Context(), put); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"a.txt": "one\r\ntwo\n", "gone.txt": "keep me", "ü b.txt": "x", "new": "(none)",
		"mine.txt": "work that is not committed", "same.txt": "written by the person", ".env": "SECRET"} {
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
	list, _, err := p.r.Changes(p.t.Context(), from, to)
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

func TestLargeFilesAreLeftOut(t *testing.T) {
	odd := "b [1]*.bin"
	if runtime.GOOS == "windows" {
		odd = "b [1]!.bin"
	}
	p := newProject(t, map[string]string{"a": "1", "grows": "small", odd: "0123456789"})
	p.r.max = 8
	from := p.take()
	p.write("a", "2")
	p.write("grows", "now it is large")
	list, lost, err := p.r.Changes(t.Context(), from, p.take())
	if err != nil || len(list) != 1 || list[0].Path != "a" || !slices.Equal(lost, []string{"grows"}) {
		t.Fatal(list, lost, err)
	}
	// A large one that becomes small was there before: undoing must not delete it.
	from = p.take()
	p.write(odd, "1")
	list, lost, err = p.r.Changes(t.Context(), from, p.take())
	if err != nil || len(list) != 0 || !slices.Equal(lost, []string{odd}) {
		t.Fatal(list, lost, err)
	}
}

func TestSecretFiles(t *testing.T) {
	p := newProject(t, map[string]string{".gitignore": ".env*\nnode_modules/\n", "web/.env.local": "KEY=1", ".env/bin/x": "not one", "node_modules/a/.env": "not ours"})
	p.r.IncludeEnvFiles = func() bool { return true }
	from := p.take()
	if err := os.Remove(filepath.Join(p.dir, "web", ".env.local")); err != nil {
		t.Fatal(err)
	}
	p.write(".env/bin/x", "2")
	p.write("node_modules/a/.env", "2")
	list, _, err := p.r.Changes(t.Context(), from, p.take())
	if err != nil || len(list) != 1 || list[0].Path != "web/.env.local" || list[0].New != "" {
		t.Fatal(list, err)
	}
	if got, err := p.r.Text(t.Context(), list[0].Old); got != "KEY=1" || err != nil {
		t.Fatal(got, err)
	}
}

func TestExcludeHelpers(t *testing.T) {
	for _, want := range []string{
		".ssh/config",
		".SSH/id_ed25519.pub",
		"home/.aws/credentials",
		".kube/config",
		".docker/config.json",
		".config/gcloud/credentials.db",
		`dir\.config\gcloud\application_default_credentials.json`,
		"certs/server.pem",
		"certs/SERVER.KEY",
		"keys/id_rsa",
		"keys/id_rsa.bak",
		"keys/id_ed25519",
		"keys/id_ed25519.old",
		"keys/id_ecdsa",
		"keys/id_ecdsa.pem",
		"keys/id_dsa",
		"keys/id_dsa.2",
	} {
		if !IsSecretDirOrKey(want) {
			t.Errorf("IsSecretDirOrKey(%q) = false, want true", want)
		}
	}
	for _, skip := range []string{
		"keys/id_rsa.pub",
		"keys/id_ed25519.PUB",
		"keys/id_ecdsa.pub",
		"keys/id_dsa.pub",
		"src/main.go",
		"docs/gcloud/readme.md",
		".config/nvim/init.lua",
		".env",
		"web/.env.local",
	} {
		if IsSecretDirOrKey(skip) {
			t.Errorf("IsSecretDirOrKey(%q) = true, want false", skip)
		}
	}
	for _, want := range []string{
		".env",
		"web/.env",
		".ENV",
		"web/.env.local",
		"web/.env.production",
		`sub\.env.staging`,
	} {
		if !IsEnvFile(want) {
			t.Errorf("IsEnvFile(%q) = false, want true", want)
		}
	}
	for _, skip := range []string{
		".env.example",
		"web/.env.EXAMPLE",
		".env.sample",
		".env.template",
		".env.dist",
		".env/bin/x",
		".envrc",
		"src/env.go",
	} {
		if IsEnvFile(skip) {
			t.Errorf("IsEnvFile(%q) = true, want false", skip)
		}
	}
}

func TestDefaultExcludesSecretsAndKeys(t *testing.T) {
	p := newProject(t, map[string]string{
		".gitignore":                   ".env.local\n",
		"normal.txt":                   "ok",
		".env":                         "SECRET=1",
		"web/.env.local":               "LOCAL=1",
		".env.example":                 "EXAMPLE=1",
		".env.sample":                  "SAMPLE=1",
		".env.template":                "TEMPLATE=1",
		".env.dist":                    "DIST=1",
		"certs/server.pem":             "PEM",
		"certs/server.key":             "KEY",
		"keys/id_rsa":                  "RSA",
		"keys/id_rsa.pub":              "RSA_PUB",
		"keys/id_ed25519":              "ED",
		"keys/id_ed25519.pub":          "ED_PUB",
		".ssh/config":                  "Host *",
		".ssh/id_ed25519.pub":          "SSH_PUB",
		".aws/credentials":             "AWS",
		".kube/config":                 "KUBE",
		".docker/config.json":          "DOCKER",
		".config/gcloud/credentials.db": "GCLOUD",
	})
	from := p.take()
	for _, kept := range []string{"normal.txt", ".env.example", ".env.sample", ".env.template", ".env.dist", "keys/id_rsa.pub", "keys/id_ed25519.pub"} {
		if e, err := p.r.Entry(t.Context(), from, kept); err != nil || e == "" {
			t.Errorf("expected %s to be archived, got %q %v", kept, e, err)
		}
	}
	excluded := []string{
		".env", "web/.env.local", "certs/server.pem", "certs/server.key",
		"keys/id_rsa", "keys/id_ed25519", ".ssh/config", ".ssh/id_ed25519.pub",
		".aws/credentials", ".kube/config", ".docker/config.json", ".config/gcloud/credentials.db",
	}
	for _, name := range excluded {
		if e, err := p.r.Entry(t.Context(), from, name); err != nil || e != "" {
			t.Errorf("expected %s to be excluded, got %q %v", name, e, err)
		}
	}
	// Editing excluded files must still record them in lost, not in archived changes.
	p.write(".env", "SECRET=2")
	p.write("web/.env.local", "LOCAL=2")
	p.write("certs/server.pem", "PEM2")
	p.write(".ssh/config", "Host example")
	p.write(".aws/credentials", "AWS2")
	p.write("normal.txt", "ok2")
	list, lost, err := p.r.Changes(t.Context(), from, p.take())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Path != "normal.txt" {
		t.Fatalf("changes = %+v, want only normal.txt", list)
	}
	wantLost := []string{".aws/credentials", ".env", ".ssh/config", "certs/server.pem", "web/.env.local"}
	if !slices.Equal(lost, wantLost) {
		t.Fatalf("lost = %q, want %q", lost, wantLost)
	}
}

func TestIncludeEnvFilesOptInStillExcludesKeysAndDirs(t *testing.T) {
	enabled := true
	p := newProject(t, map[string]string{
		".gitignore":       "web/.env.local\n",
		".env":             "SECRET=1",
		"web/.env.local":   "LOCAL=1",
		"certs/server.pem": "PEM",
		"keys/id_ed25519":  "ED",
		".ssh/config":      "Host *",
		".ssh/.env":        "SSH_ENV",
		".aws/credentials": "AWS",
	})
	p.r.IncludeEnvFiles = func() bool { return enabled }
	from := p.take()
	for _, name := range []string{".env", "web/.env.local"} {
		if e, err := p.r.Entry(t.Context(), from, name); err != nil || e == "" {
			t.Fatalf("expected %s to be archived when opted in, got %q %v", name, e, err)
		}
	}
	for _, name := range []string{"certs/server.pem", "keys/id_ed25519", ".ssh/config", ".ssh/.env", ".aws/credentials"} {
		if e, err := p.r.Entry(t.Context(), from, name); err != nil || e != "" {
			t.Fatalf("expected %s to stay excluded when opted in, got %q %v", name, e, err)
		}
	}
	p.write(".env", "SECRET=2")
	p.write("web/.env.local", "LOCAL=2")
	p.write("certs/server.pem", "PEM2")
	put := p.old(from, p.take())
	if got := slices.Sorted(maps.Keys(put)); !slices.Equal(got, []string{".env", "web/.env.local"}) {
		t.Fatalf("changes = %q", got)
	}
	if err := p.r.Put(t.Context(), put); err != nil {
		t.Fatal(err)
	}
	if got := p.read(".env"); got != "SECRET=1" {
		t.Fatalf(".env = %q, want SECRET=1", got)
	}
	if got := p.read("web/.env.local"); got != "LOCAL=1" {
		t.Fatalf("web/.env.local = %q, want LOCAL=1", got)
	}
	// Toggling back off removes previously indexed .env files from future snapshots.
	enabled = false
	afterOff := p.take()
	for _, name := range []string{".env", "web/.env.local"} {
		if e, err := p.r.Entry(t.Context(), afterOff, name); err != nil || e != "" {
			t.Fatalf("expected %s to be dropped after opting out, got %q %v", name, e, err)
		}
	}
}

// What a crash can leave behind in weft's own git folder.
func TestMend(t *testing.T) {
	p := newProject(t, map[string]string{"a": "1"})
	from := p.take()
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(p.r.git, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open := func() {
		r, err := Open(t.Context(), p.dir, p.r.git)
		if err != nil {
			t.Fatal(err)
		}
		p.r = r
	}
	put("index.lock", "")
	put("put-1", "")
	open()
	p.write("a", "2")
	put("index", "damaged")
	if old := p.old(from, p.take()); len(old) != 1 {
		t.Fatal(old)
	}
	put("HEAD", "")
	open()
	p.take()
	if aside, _ := filepath.Glob(p.r.git + ".damaged-*"); len(aside) != 1 {
		t.Fatal("the damaged folder was not put aside", aside)
	}
}

func TestTidyLosesNothing(t *testing.T) {
	p := newProject(t, map[string]string{"a": "1"})
	from := p.take()
	loose, err := p.r.Save(t.Context(), "", "not in a snapshot")
	if err != nil {
		t.Fatal(err)
	}
	p.write("a", "2")
	to := p.take()
	if _, err := p.r.run(t.Context(), nil, nil, "gc", "--quiet", "--prune=never"); err != nil {
		t.Fatal(err)
	}
	if s, err := p.r.Text(t.Context(), loose); err != nil || s != "not in a snapshot" {
		t.Fatal(s, err)
	}
	if old := p.old(from, to); len(old) != 1 {
		t.Fatal(old)
	}
}

func TestTakeOfTheSameFiles(t *testing.T) {
	p := newProject(t, map[string]string{"a": "one"})
	first := p.take()
	if p.take() != first {
		t.Error("another snapshot of the same files")
	}
	p.write("a", "two")
	second := p.take()
	if second == first || p.take() != second {
		t.Error("the change is missing")
	}
	p.write("a", "one")
	if back := p.take(); back == second {
		t.Error("the way back is missing")
	}
}

func TestManyAtOnce(t *testing.T) {
	odd := "a [x]*\tb ü.txt"
	if runtime.GOOS == "windows" {
		odd = "a [x] ü.txt"
	}
	files := map[string]string{odd: "one\n\ntwo", "empty": "", "sub/bin": "\x00\n1 blob 5\n", "z": "no line at the end"}
	p := newProject(t, files)
	id := p.take()
	for _, paths := range [][]string{{odd, "none"}, {odd, "empty", "sub/bin", "z", "none", "sub"}} {
		got, err := p.r.Entries(t.Context(), id, paths)
		if err != nil || got["none"] != "" || got["sub"] != "" {
			t.Fatal(got, err)
		}
		var list []Entry
		for _, path := range paths {
			one, err := p.r.Entry(t.Context(), id, path)
			if err != nil || one != got[path] {
				t.Errorf("%q: %q, not %q", path, got[path], one)
			}
			list = append(list, one)
		}
		texts, err := p.r.Texts(t.Context(), list, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range paths {
			if texts[got[path]] != files[path] {
				t.Errorf("%q: %q", path, texts[got[path]])
			}
		}
	}
	e, _ := p.r.Entry(t.Context(), id, "z")
	if texts, err := p.r.Texts(t.Context(), []Entry{e}, 5); err != nil || len(texts) != 1 {
		t.Error("a file that is too long:", texts, err)
	}
	if _, err := p.r.Texts(t.Context(), []Entry{"100644 0123456789012345678901234567890123456789"}, 100); err == nil {
		t.Error("a missing text passes for an empty one")
	}
}
