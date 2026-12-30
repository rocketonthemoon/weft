package gitcli

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var clean = append(Clean(os.Environ()), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
	"GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=ana@example.com", "GIT_COMMITTER_NAME=Ana", "GIT_COMMITTER_EMAIL=ana@example.com")

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, clean
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func repo(t *testing.T) (*Repo, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	put(t, dir, "a b.txt", "one\ntwo\nthree\n")
	put(t, dir, "old.txt", strings.Repeat("the same line\n", 20))
	put(t, dir, "gone.txt", "x\n")
	put(t, dir, "web/é.css", "a{}\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "First pages")
	r, err := Open(t.Context(), dir, clean)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStatusAndDiff(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()
	// Partly staged elsewhere: one change is in the next commit, a second one in the same file is not.
	put(t, dir, "a b.txt", "ONE\ntwo\nthree\n")
	git(t, dir, "add", "a b.txt")
	put(t, dir, "a b.txt", "ONE\ntwo\nTHREE\n")
	git(t, dir, "mv", "old.txt", "new name.txt")
	must(t, os.Remove(filepath.Join(dir, "gone.txt")))
	put(t, dir, "web/é.css", "b{}\n")
	put(t, dir, "web/-odd[1].js", "let a\nlet b")
	st, err := r.Status(ctx)
	must(t, err)
	if want := []File{{Path: "a b.txt", Kind: "changed"}, {Path: "new name.txt", From: "old.txt", Kind: "renamed"}}; !reflect.DeepEqual(st.Staged, want) {
		t.Errorf("staged %+v", st.Staged)
	}
	if want := []File{{Path: "a b.txt", Kind: "changed"}, {Path: "gone.txt", Kind: "deleted"}, {Path: "web/é.css", Kind: "changed"}, {Path: "web/-odd[1].js", Kind: "new"}}; !reflect.DeepEqual(st.Changes, want) {
		t.Errorf("changes %+v", st.Changes)
	}
	if st.Branch != "main" || st.Commit == "" || st.Upstream != "" || st.Doing != "" {
		t.Errorf("%+v", st)
	}
	for _, c := range []struct {
		f           File
		staged      Against
		plus, minus int
		has         string
	}{
		{st.Staged[0], Staged, 1, 1, "+ONE"}, {st.Changes[0], Index, 1, 1, "+THREE"}, {st.Staged[1], Staged, 0, 0, ""},
		{st.Changes[1], Index, 0, 1, "-x"}, {st.Changes[2], Index, 1, 1, "+b{}"}, {st.Changes[3], Index, 2, 0, "+let b"},
	} {
		d, err := r.Diff(ctx, c.f, c.staged)
		must(t, err)
		text := ""
		for _, h := range d.Hunks {
			for _, l := range h.Lines {
				text += l.Op + l.Text + "\n"
			}
		}
		if d.Plus != c.plus || d.Minus != c.minus || !strings.Contains(text, c.has) {
			t.Errorf("%s: +%d -%d\n%s", c.f.Path, d.Plus, d.Minus, text)
		}
	}
	// Names with brackets and dashes are names, not patterns.
	must(t, r.Stage(ctx, []string{"web/-odd[1].js", "gone.txt"}))
	st, _ = r.Status(ctx)
	if len(st.Staged) != 4 || len(st.Changes) != 2 {
		t.Errorf("%+v %+v", st.Staged, st.Changes)
	}
	must(t, r.Unstage(ctx, []string{"web/-odd[1].js", "gone.txt"}))
	must(t, r.Restore(ctx, []string{"gone.txt", "a b.txt"}))
	if b, _ := os.ReadFile(filepath.Join(dir, "a b.txt")); string(b) != "ONE\ntwo\nthree\n" {
		t.Errorf("what was staged is not there any more: %q", b)
	}
	log, err := r.Log(ctx, 5)
	must(t, err)
	if len(log) != 1 || log[0].Title != "First pages" || log[0].Who != "Ana" || log[0].There {
		t.Errorf("%+v", log)
	}
	in, err := r.InCommit(ctx, log[0].ID)
	must(t, err)
	if len(in) != 4 || in[0].Kind != "added" {
		t.Errorf("%+v", in)
	}
	if d, err := r.CommitDiff(ctx, log[0].ID, in[0]); err != nil || d.Plus != 3 {
		t.Errorf("%+v %v", d, err)
	}
	if _, err := r.CommitDiff(ctx, "--output=x", in[0]); err == nil {
		t.Error("an option passed as a commit")
	}
}

func TestBeforeTheFirstCommit(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(t.Context(), dir, clean); err != ErrNoRepo {
		t.Skip("the temporary folder is inside a repository, or there is no git: ", err)
	}
	must(t, Start(t.Context(), dir, clean))
	put(t, dir, "a.txt", "x\n")
	r, err := Open(t.Context(), dir, clean)
	must(t, err)
	must(t, r.Stage(t.Context(), []string{"a.txt"}))
	st, err := r.Status(t.Context())
	must(t, err)
	if len(st.Staged) != 1 || st.Commit != "" {
		t.Errorf("%+v", st)
	}
	must(t, r.Unstage(t.Context(), []string{"a.txt"}))
	if log, err := r.Log(t.Context(), 5); err != nil || len(log) != 0 {
		t.Error(log, err)
	}
	if about, err := r.About(t.Context(), ""); err != nil || !strings.Contains(about, "A new file: a.txt") {
		t.Error(about, err)
	}
	if list, err := r.Branches(t.Context()); err != nil || len(list) != 0 {
		t.Error(list, err)
	}
}

func TestBranches(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()
	must(t, r.Create(ctx, "corners"))
	put(t, dir, "a b.txt", "corners\n")
	git(t, dir, "commit", "-qam", "Round corners")
	must(t, r.Switch(ctx, Branch{Name: "main"}))

	// A change that fits comes along.
	put(t, dir, "web/é.css", "mine\n")
	must(t, r.Switch(ctx, Branch{Name: "corners"}))
	must(t, r.Switch(ctx, Branch{Name: "main"}))
	// One that does not fit is in the way, and nothing happens.
	put(t, dir, "a b.txt", "mine\n")
	put(t, dir, "new.txt", "mine\n")
	if err := r.Switch(ctx, Branch{Name: "corners"}); !InTheWay(err) {
		t.Fatal(err)
	}
	must(t, r.SetAside(ctx, "main"))
	must(t, r.Switch(ctx, Branch{Name: "corners"}))
	st, _ := r.Status(ctx)
	if len(st.Changes) != 0 || len(st.Aside) != 1 || st.Aside[0].Branch != "main" || st.Branch != "corners" {
		t.Fatalf("%+v", st)
	}
	must(t, r.Switch(ctx, Branch{Name: "main"}))
	must(t, r.BringBack(ctx, st.Aside[0].ID))
	if st, _ = r.Status(ctx); len(st.Changes) != 3 || len(st.Aside) != 0 {
		t.Fatalf("%+v", st)
	}
	for _, bad := range []string{"", "a b", "-x", "a..b", "@{-1}", "x~1"} {
		if r.Create(ctx, bad) == nil {
			t.Errorf("%q became a branch", bad)
		}
	}
	list, err := r.Branches(ctx)
	must(t, err)
	if len(list) != 2 {
		t.Errorf("%+v", list)
	}
}

// What git has not finished, set aside or locked is found from a folder inside the repository, and in a second work tree.
func TestMarks(t *testing.T) {
	_, top := repo(t)
	ctx := t.Context()
	tree := filepath.Join(t.TempDir(), "second")
	git(t, top, "worktree", "add", "-q", "-b", "second", tree)
	for _, dir := range []string{top, tree} {
		r, err := Open(ctx, filepath.Join(dir, "web"), clean)
		must(t, err)
		if st, err := r.Status(ctx); err != nil || st.Doing != "" || len(st.Aside) != 0 || r.Locked() {
			t.Errorf("%+v %v", st, err)
		}
		here := git(t, dir, "rev-parse", "HEAD")
		git(t, dir, "switch", "-q", "--detach")
		put(t, dir, "gone.txt", "theirs\n")
		git(t, dir, "commit", "-qam", "Theirs")
		theirs := git(t, dir, "rev-parse", "HEAD")
		git(t, dir, "switch", "-q", "--detach", here)
		put(t, dir, "gone.txt", "mine\n")
		must(t, r.SetAside(ctx, "main"))
		git(t, dir, "merge", "-q", "--no-ff", "--no-commit", theirs)
		lock := filepath.Join(dir, git(t, dir, "rev-parse", "--git-path", "index.lock"))
		if dir == tree {
			lock = git(t, dir, "rev-parse", "--git-path", "index.lock")
		}
		must(t, os.WriteFile(lock, nil, 0o600))
		must(t, os.Chtimes(lock, time.Now(), time.Now().Add(-time.Hour)))
		if st, err := r.Status(ctx); err != nil || st.Doing != "merge" || len(st.Aside) != 1 || st.Aside[0].Branch != "main" || !r.Locked() {
			t.Errorf("%+v %v", st, err)
		}
		must(t, r.Unlock())
		git(t, dir, "merge", "--abort")
		git(t, dir, "stash", "drop", "-q")
	}
}

func TestPushRemote(t *testing.T) {
	r, dir := repo(t)
	for _, n := range []string{"up", "origin", "Mine"} {
		git(t, dir, "remote", "add", n, "https://example.com/"+n)
	}
	for _, c := range [][3]string{{"", "", "origin"}, {"branch.main.remote", "up", "up"}, {"branch.Main.pushRemote", "Mine", "up"}, {"remote.pushDefault", "Mine", "Mine"},
		{"branch.main.pushRemote", "gone", "Mine"}, {"branch.main.pushRemote", "origin", "origin"}} {
		if c[0] != "" {
			git(t, dir, "config", c[0], c[1])
		}
		if got, err := r.Remote(t.Context(), "main"); err != nil || got != c[2] {
			t.Errorf("%v: %q %v", c, got, err)
		}
	}
}

func TestRemote(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()
	if _, err := r.PushArgs(ctx); err == nil || !strings.Contains(err.Error(), "no remote") {
		t.Error(err)
	}
	far := t.TempDir()
	git(t, far, "init", "-q", "--bare", "-b", "main")
	git(t, dir, "remote", "add", "origin", "https://github.com/ana/harbor.git")
	git(t, dir, "config", "url."+far+".insteadOf", "https://github.com/ana/harbor.git")
	push := func(want string) {
		t.Helper()
		args, err := r.PushArgs(ctx)
		must(t, err)
		if got := strings.Join(args[2:], " "); got != want {
			t.Errorf("push %s, not %s", got, want)
		}
		git(t, dir, args...)
	}
	push("--set-upstream origin refs/heads/main:refs/heads/main")
	put(t, dir, "gone.txt", "y\n")
	git(t, dir, "commit", "-qam", "More")
	push("origin refs/heads/main:refs/heads/main")
	if r.CanAsk(ctx, "main", "origin") {
		t.Error("main into main")
	}
	// A branch that started from origin/main has main as its upstream. It still does not go to main.
	git(t, dir, "switch", "-q", "-c", "corners", "--track", "origin/main")
	put(t, dir, "gone.txt", "z\n")
	put(t, dir, ".env", "TOKEN=1234\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "Corners")
	push("--set-upstream origin refs/heads/corners:refs/heads/corners")
	if !r.CanAsk(ctx, "corners", "origin") {
		t.Error("no pull request")
	}
	q, err := r.Request(ctx, "corners")
	must(t, err)
	if q.Site == nil || q.Site.Repo != "ana/harbor" || q.Base != "main" || len(q.Commits) != 1 || q.Commits[0].Title != "Corners" {
		t.Errorf("%+v", q)
	}
	about, err := r.About(ctx, "origin/main")
	must(t, err)
	if !strings.Contains(about, "+z") || strings.Contains(about, "1234") || !strings.Contains(about, "not shown here: .env") {
		t.Error(about)
	}
	// Someone else was faster.
	other := t.TempDir()
	git(t, other, "clone", "-q", "-b", "corners", far, ".")
	put(t, other, "theirs.txt", "x\n")
	git(t, other, "add", "-A")
	git(t, other, "commit", "-qm", "Theirs")
	git(t, other, "push", "-q")
	put(t, dir, "mine.txt", "x\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "Mine")
	args, _ := r.PushArgs(ctx)
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, r.Env()
	if out, err := cmd.CombinedOutput(); err == nil || !Behind(string(out)) {
		t.Errorf("%s", out)
	}
	git(t, dir, r.PullArgs(ctx)...)
	push("origin refs/heads/corners:refs/heads/corners")
}

func TestSites(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/ana/harbor.git": "github github.com ana/harbor", "git@github.com:ana/harbor.git": "github github.com ana/harbor",
		"ssh://git@ssh.github.com:443/ana/harbor.git": "github github.com ana/harbor", "https://user:pw@gitlab.com/a/b/c.git": "gitlab gitlab.com a/b/c",
		"/srv/git/x.git": "", "https://example.com/a/b": "", `C:\git\x`: "",
	} {
		s, ok := SiteOf(in)
		got := ""
		if ok {
			got = s.Kind + " " + s.Host + " " + s.Repo
		}
		if got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
	u := Site{"github", "github.com", "ana/harbor"}.NewRequest("main", "feat/a b#1", "A & B", "")
	if u != "https://github.com/ana/harbor/compare/main...feat/a%20b%231?body=&expand=1&title=A+%26+B" {
		t.Error(u)
	}
}

func TestDoubtful(t *testing.T) {
	for name, want := range map[string]bool{".env": true, "api/.env.local": true, ".env.example": false, "a.pem": true, "web/node_modules/x/y.js": true, "key.ts": false, "src/keys.js": false} {
		if Doubtful(name) != want {
			t.Error(name)
		}
	}
}

func FuzzStatus(f *testing.F) {
	f.Add("# branch.oid (initial)\x00# branch.head main\x001 .M N... 100644 100644 100644 a b x y\x00")
	f.Add("2 R. N... 1 1 1 a b R100 new\x00old\x00u UU N... 1 1 1 1 a b c f\x00? x\x00")
	f.Fuzz(func(_ *testing.T, s string) { parseStatus(s) })
}

func FuzzDiff(f *testing.F) {
	f.Add("@@ -1,2 +1 @@\n-a\n b\n\\ No newline at end of file\n@@ -9 +8,0 @@ x\n-y\n")
	f.Fuzz(func(_ *testing.T, s string) { read(&Change{}, s) })
}

func TestGitHubsTool(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	r, dir := repo(t)
	bin := t.TempDir()
	put(t, bin, "gh", `#!/bin/sh
echo "$@" >> "$GH_SAW"
case "$1 $2" in
"auth status") test -f "$GH_SAW.in" ;;
"pr view") test -f "$GH_SAW.open" && echo '{"number":12,"title":"Corners","url":"https://github.com/ana/harbor/pull/12","state":"OPEN"}' ;;
"pr create") cat >> "$GH_SAW"; echo; echo "https://github.com/ana/harbor/pull/12" ;;
esac
`)
	must(t, os.Chmod(filepath.Join(bin, "gh"), 0o755))
	saw := filepath.Join(t.TempDir(), "saw")
	r.env = append(r.env, "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GH_SAW="+saw)
	git(t, dir, "remote", "add", "origin", "git@github.com:ana/harbor.git")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	must(t, r.Create(t.Context(), "corners"))
	put(t, dir, "gone.txt", "z\n")
	git(t, dir, "commit", "-qam", "Corners")
	q, err := r.Request(t.Context(), "corners")
	must(t, err)
	if q.Tool != "out" || q.Open != nil {
		t.Errorf("%+v", q)
	}
	put(t, filepath.Dir(saw), "saw.in", "")
	if q, _ = r.Request(t.Context(), "corners"); q.Tool != "ready" || q.Open != nil {
		t.Errorf("%+v", q)
	}
	u, err := r.Ask(t.Context(), *q.Site, "main", "corners", "--title", "Rounder\n`x` $(y)", true)
	must(t, err)
	b, _ := os.ReadFile(saw)
	if u != "https://github.com/ana/harbor/pull/12" || !strings.Contains(string(b), "pr create --repo github.com/ana/harbor --base=main --head=corners --title=--title --body-file=- --draft\nRounder\n`x` $(y)") {
		t.Errorf("%s\n%s", u, b)
	}
	// Open request lookup must work normally and skip leading-dash branches before gh pr view.
	put(t, filepath.Dir(saw), "saw.open", "")
	if q, _ = r.Request(t.Context(), "corners"); q.Open == nil || q.Open.Number != 12 {
		t.Errorf("%+v", q)
	}
	b, _ = os.ReadFile(saw)
	before := len(b)
	_, _ = r.Request(t.Context(), "--help")
	b, _ = os.ReadFile(saw)
	if strings.Contains(string(b[before:]), "pr view") {
		t.Errorf("gh pr view ran for leading-dash branch:\n%s", b[before:])
	}
}

func TestRejectsLeadingDashArgs(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()
	if where, id := r.Goes(ctx, "--help"); where != "" || id != "" {
		t.Errorf("Goes accepted flag: %q %q", where, id)
	}
	if _, ok := r.site(ctx, "--help"); ok {
		t.Error("site accepted flag")
	}
	if r.CanAsk(ctx, "--help", "origin") || r.CanAsk(ctx, "main", "--help") {
		t.Error("CanAsk accepted flag")
	}
	if err := r.Switch(ctx, Branch{Name: "--help"}); err == nil {
		t.Error("Switch accepted flag branch")
	}
	if err := r.Switch(ctx, Branch{Name: "x", Remote: "--help"}); err == nil {
		t.Error("Switch accepted flag remote")
	}
	if err := r.Create(ctx, "--help"); err == nil {
		t.Error("Create accepted flag")
	}
	if _, _, err := r.New(ctx, "--all", 5); err == nil {
		t.Error("New accepted flag")
	}
	if _, err := r.About(ctx, "--output="+filepath.Join(dir, "leak")); err == nil {
		t.Error("About accepted flag")
	}
	if _, err := os.Stat(filepath.Join(dir, "leak")); err == nil {
		t.Error("About wrote file via --output")
	}
	if _, _, err := r.Risk(ctx, "--help"); err == nil {
		t.Error("Risk accepted flag")
	}
	if _, err := r.since(ctx, "--all"); err == nil {
		t.Error("since accepted flag")
	}
	// Crafted remote starting with '-' in .git/config must be rejected by PushArgs.
	cfgPath := filepath.Join(dir, ".git", "config")
	cfg, err := os.ReadFile(cfgPath)
	must(t, err)
	cfg = append(cfg, []byte("\n[remote \"--receive-pack=echo\"]\n\turl = https://example.com/a/b.git\n[branch \"main\"]\n\tremote = --receive-pack=echo\n")...)
	must(t, os.WriteFile(cfgPath, cfg, 0o600))
	if args, err := r.PushArgs(ctx); err == nil {
		t.Errorf("PushArgs accepted leading-dash remote: %v", args)
	}
}

func TestGitHooksActiveAndRawDiff(t *testing.T) {
	r, dir := repo(t)
	cfgPath := filepath.Join(dir, ".git", "config")
	cfg, err := os.ReadFile(cfgPath)
	must(t, err)

	// [other] hooksPath must be ignored by both HooksActive and HookState.
	must(t, os.WriteFile(cfgPath, append(cfg, []byte("\n[other]\n\thooksPath = .evil\n")...), 0o600))
	if got := r.HooksActive(); len(got) != 0 {
		t.Errorf("HooksActive false-positived on [other]: %v", got)
	}
	if st := r.HookState(t.Context()); st["core.hooksPath"] != "" {
		t.Errorf("HookState false-positived on [other]: %v", st)
	}

	// [core] hooksPath must be detected.
	must(t, os.WriteFile(cfgPath, append(cfg, []byte("\n[core]\n\thooksPath = .githooks\n")...), 0o600))
	if got := r.HooksActive(); !reflect.DeepEqual(got, []string{"core.hooksPath=.githooks"}) {
		t.Errorf("HooksActive missed [core]: %v", got)
	}
	if st := r.HookState(t.Context()); st["core.hooksPath"] != ".githooks" {
		t.Errorf("HookState missed [core]: %v", st)
	}

	// RawDiff capped inside a multi-byte UTF-8 line without newlines must stay valid UTF-8.
	longLine := strings.Repeat("🚀", 400)
	put(t, dir, "utf8.txt", "start\n")
	git(t, dir, "add", "utf8.txt")
	git(t, dir, "commit", "-q", "-m", "utf8")
	put(t, dir, "utf8.txt", longLine)
	for limit := 100; limit < 120; limit++ {
		out, cut, err := r.RawDiff(t.Context(), []string{"utf8.txt"}, false, false, limit)
		must(t, err)
		if !cut {
			t.Fatalf("expected cut=true for limit=%d", limit)
		}
		if !utf8.ValidString(out) {
			t.Fatalf("limit=%d produced invalid UTF-8: %q", limit, out)
		}
	}
}
