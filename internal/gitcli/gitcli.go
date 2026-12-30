// Package gitcli works with a project's git history through the git that is installed, so that the person's settings,
// hooks and sign-in count here as they do in a terminal.
package gitcli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/term"
)

var (
	ErrNoGit  = errors.New("git is not installed")
	ErrNoRepo = errors.New("this folder has no git history")
)

// Error is what git said when it refused.
type Error string

func (e Error) Error() string { return string(e) }

// Repo is a repository as it is checked out. Paths of files are those inside of it, with slashes.
type Repo struct {
	Dir         string // its top folder
	Prefix      string // the project inside of it: "", or "web/"
	env         []string
	cmdEnv      []string
	cmdEnvLen   int
	cmdEnvLast  string
	cmdEnvLocks bool
	own         string // folder for weft's copy of git's list of files
	locks       bool
	marks       map[string]string // where git keeps the files that say what goes on, by their names
}

// These files say what git has not finished, the last ones whether anything is set aside, and whether git keeps such
// things in another way, where a missing file says nothing.
var markFiles = []string{"MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD", "index.lock", "logs/refs/stash", "reftable", "index", "config"}

// Clean takes out of an environment what would point git at another repository.
func Clean(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR", "GIT_NAMESPACE":
			return true
		}
		return false
	})
}

func buildCmdEnv(env []string, locks bool) []string {
	out := make([]string, 0, len(env)+7)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "LC_ALL", "GIT_TERMINAL_PROMPT", "GIT_OPTIONAL_LOCKS", "GIT_EDITOR", "GIT_PAGER", "GH_PROMPT_DISABLED", "NO_COLOR":
			continue
		}
		out = append(out, kv)
	}
	optLocks := "GIT_OPTIONAL_LOCKS=0"
	if locks {
		optLocks = "GIT_OPTIONAL_LOCKS=1"
	}
	return append(out, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", optLocks, "GIT_EDITOR=true", "GIT_PAGER=cat", "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
}

func (r *Repo) setCmdEnv(locks bool) {
	r.cmdEnv = buildCmdEnv(r.env, locks)
	r.cmdEnvLen = len(r.env)
	r.cmdEnvLocks = locks
	if len(r.env) > 0 {
		r.cmdEnvLast = r.env[len(r.env)-1]
	} else {
		r.cmdEnvLast = ""
	}
}

// Open finds the repository that a folder is in.
func Open(ctx context.Context, folder string, env []string) (*Repo, error) {
	env = Clean(env)
	if _, err := term.Find("git", env); err != nil {
		return nil, ErrNoGit
	}
	r := &Repo{Dir: folder, env: env}
	r.setCmdEnv(false)
	args := []string{"rev-parse", "--is-inside-work-tree", "--show-toplevel", "--show-prefix"}
	for _, m := range markFiles {
		args = append(args, "--git-path", m)
	}
	out, err := r.run(ctx, nil, args...)
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, ErrNoRepo
		}
		return nil, err
	}
	l := strings.Split(string(out), "\n")
	if len(l) < 3 || l[0] != "true" {
		return nil, ErrNoRepo
	}
	r.Dir, r.Prefix, r.marks = filepath.FromSlash(l[1]), l[2], map[string]string{}
	for i, p := range l[3:min(len(l), 3+len(markFiles))] {
		if !filepath.IsAbs(p) {
			p = filepath.Join(folder, p)
		}
		r.marks[markFiles[i]] = p
	}
	return r, nil
}

// Start makes a repository of a folder.
func Start(ctx context.Context, folder string, env []string) error {
	r := &Repo{Dir: folder, env: Clean(env)}
	r.setCmdEnv(false)
	_, err := r.run(ctx, nil, "init", "-q")
	return err
}

// Hooks is the folder in the repository that git takes its hooks from, with a / at the end, or "" if it is git's own.
func (r *Repo) Hooks(ctx context.Context) string {
	out, err := r.run(ctx, nil, "rev-parse", "--git-path", "hooks")
	if err != nil {
		return ""
	}
	dir := filepath.FromSlash(strings.TrimSpace(string(out)))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(r.Dir, dir)
	}
	rel, err := filepath.Rel(r.Dir, dir)
	if rel = filepath.ToSlash(rel); err != nil || rel == "." || !filepath.IsLocal(rel) || strings.HasPrefix(rel, ".git/") {
		return ""
	}
	return rel + "/"
}

// Env is the environment for commands that run in a terminal: messages in English, so that they can be understood here.
func (r *Repo) Env() []string { return append(slices.Clone(r.env), "LANGUAGE=en") }

// run runs git where nobody can answer a question.
func (r *Repo) run(ctx context.Context, in io.Reader, args ...string) ([]byte, error) {
	return r.program(ctx, "git", in, append([]string{"-c", "safe.bareRepository=explicit", "-c", "core.quotePath=false", "-c", "core.fsmonitor=false", "-c", "color.ui=false"}, args...)...)
}

func (r *Repo) cmdEnvSlice() []string {
	if r.cmdEnv != nil && r.cmdEnvLen == len(r.env) && r.cmdEnvLocks == r.locks && (len(r.env) == 0 || r.cmdEnvLast == r.env[len(r.env)-1]) {
		return r.cmdEnv
	}
	return buildCmdEnv(r.env, r.locks)
}

// runCapped runs git and reads at most maxBytes from stdout. When truncated it returns the
// capped slice, cut=true, and the byte immediately after out (for UTF-8 boundary handling).
func (r *Repo) runCapped(ctx context.Context, maxBytes int, args ...string) ([]byte, bool, byte, error) {
	if maxBytes <= 0 {
		out, err := r.run(ctx, nil, args...)
		return out, false, 0, err
	}
	bin, err := term.Find("git", r.env)
	if err != nil {
		return nil, false, 0, err
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	fullArgs := append([]string{"-c", "safe.bareRepository=explicit", "-c", "core.quotePath=false", "-c", "core.fsmonitor=false", "-c", "color.ui=false"}, args...)
	cmd := exec.CommandContext(cctx, bin, fullArgs...)
	cmd.Dir = r.Dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = r.cmdEnvSlice()
	var said bytes.Buffer
	cmd.Stderr = &said
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, 0, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, 0, err
	}
	buf := make([]byte, maxBytes+1)
	n, readErr := io.ReadFull(stdout, buf)
	if n > maxBytes {
		next := buf[maxBytes]
		buf = buf[:maxBytes]
		cancel()
		_ = stdout.Close()
		_ = cmd.Wait()
		return buf, true, next, nil
	}
	buf = buf[:n]
	waitErr := cmd.Wait()
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return buf, false, 0, readErr
	}
	if waitErr != nil {
		if ctx.Err() != nil {
			return nil, false, 0, ctx.Err()
		}
		if s := Said(said.String()); strings.Contains(s, "index.lock': File exists") {
			return buf, false, 0, Error("Another git works in this repository, or one was cut off and left its lock. Nothing was changed. Try again in a minute. If the lock is still there then, Source Control can remove it.")
		} else if s != "" {
			return buf, false, 0, Error(s)
		}
		return buf, false, 0, Error("git " + args[len(args)-1] + ": " + waitErr.Error())
	}
	return buf, false, 0, nil
}

func (r *Repo) program(ctx context.Context, name string, in io.Reader, args ...string) ([]byte, error) {
	bin, err := term.Find(name, r.env)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Stdin = r.Dir, in
	cmd.WaitDelay = 2 * time.Second // a hook can leave something running
	cmd.Env = r.cmdEnvSlice()
	var said bytes.Buffer
	cmd.Stderr = &said
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if s := Said(said.String()); strings.Contains(s, "index.lock': File exists") {
			return out, Error("Another git works in this repository, or one was cut off and left its lock. Nothing was changed. Try again in a minute. If the lock is still there then, Source Control can remove it.")
		} else if s != "" {
			return out, Error(s)
		}
		return out, Error(name + " " + args[len(args)-1] + ": " + err.Error())
	}
	return out, nil
}

// Said is what git printed, without its marks and hints.
func Said(s string) string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if strings.HasPrefix(l, "hint:") || strings.TrimSpace(l) == "" {
			continue
		}
		for _, p := range []string{"fatal: ", "error: "} {
			l = strings.TrimPrefix(l, p)
		}
		out = append(out, l)
	}
	if len(out) > 12 {
		out = append(out[:12], "…")
	}
	return strings.Join(out, "\n")
}

func paths(list []string) io.Reader { return strings.NewReader(strings.Join(list, "\x00") + "\x00") }

// File is a file that differs. Kind is changed, added, deleted, renamed, new (git does not know it yet) or conflict.
type File struct {
	Path string `json:"path"`
	From string `json:"from,omitempty"` // its old name
	Kind string `json:"kind"`
}

// Status is what a person has to know before a commit.
type Status struct {
	Branch   string `json:"branch"` // "" when an old commit is checked out
	Commit   string `json:"commit"` // "" before the first one
	Upstream string `json:"upstream"`
	Gone     bool   `json:"gone,omitempty"` // the upstream was deleted
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Doing    string `json:"doing,omitempty"` // a merge, rebase, cherry-pick or revert that is not finished

	Staged    []File  `json:"staged"`
	Changes   []File  `json:"changes"` // not staged
	Conflicts []File  `json:"conflicts"`
	More      int     `json:"more,omitempty"` // files that are left out of the lists
	Aside     []Aside `json:"aside"`
}

const maxFiles = 2000

var kinds = map[byte]string{'M': "changed", 'T': "changed", 'A': "added", 'D': "deleted", 'R': "renamed", 'C': "added"}

func (r *Repo) Status(ctx context.Context) (Status, error) {
	out, err := r.runStatus(ctx)
	if err != nil {
		return Status{}, err
	}
	st := parseStatus(string(out))
	st.Doing = r.doing()
	st.Aside, err = r.asides(ctx)
	return st, err
}

func parseStatus(out string) Status {
	st := Status{Staged: []File{}, Changes: []File{}, Conflicts: []File{}, Aside: []Aside{}}
	counted := false
	add := func(to *[]File, f File) {
		if len(*to) >= maxFiles {
			st.More++
			return
		}
		*to = append(*to, f)
	}
	list := strings.Split(out, "\x00")
	for i := 0; i < len(list); i++ {
		l := list[i]
		if len(l) < 3 {
			continue
		}
		fields := 0
		switch l[0] {
		case '#':
			k, v, _ := strings.Cut(l[2:], " ")
			switch k {
			case "branch.oid":
				if v != "(initial)" {
					st.Commit = v
				}
			case "branch.head":
				if v != "(detached)" {
					st.Branch = v
				}
			case "branch.upstream":
				st.Upstream = v
			case "branch.ab":
				counted = true
				a, b, _ := strings.Cut(v, " ")
				st.Ahead, _ = strconv.Atoi(strings.TrimPrefix(a, "+"))
				st.Behind, _ = strconv.Atoi(strings.TrimPrefix(b, "-"))
			}
			continue
		case '?':
			add(&st.Changes, File{Path: l[2:], Kind: "new"})
			continue
		case '1':
			fields = 8
		case '2':
			fields = 9
		case 'u':
			fields = 10
		default:
			continue
		}
		p := strings.SplitN(l, " ", fields+1)
		if len(p) <= fields || len(p[1]) != 2 {
			continue
		}
		f := File{Path: p[fields]}
		if l[0] == '2' && i+1 < len(list) {
			i++
			f.From = list[i]
		}
		if l[0] == 'u' {
			f.Kind = "conflict"
			add(&st.Conflicts, f)
			continue
		}
		for n, to := range []*[]File{&st.Staged, &st.Changes} {
			if c := p[1][n]; c != '.' {
				g := f
				if g.Kind = kinds[c]; g.Kind == "" {
					g.Kind = "changed"
				}
				if c != 'R' && c != 'C' {
					g.From = ""
				}
				add(to, g)
			}
		}
	}
	st.Gone = st.Upstream != "" && !counted && st.Commit != ""
	return st
}

// doing names what git has not finished.
func (r *Repo) doing() string {
	for _, m := range [][2]string{{"MERGE_HEAD", "merge"}, {"rebase-merge", "rebase"}, {"rebase-apply", "rebase"}, {"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"}} {
		if exists(r.marks[m[0]]) {
			return m[1]
		}
	}
	return ""
}

// Stage puts files into the next commit as they are now.
func (r *Repo) Stage(ctx context.Context, files []string) error {
	_, err := r.run(ctx, paths(files), "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

// Unstage takes files out of the next commit. The files themselves stay as they are.
func (r *Repo) Unstage(ctx context.Context, files []string) error {
	_, err := r.run(ctx, paths(files), "--literal-pathspecs", "reset", "-q", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

// Restore puts files back to how they are staged, or else to the last commit. What was in them is lost: keep it before.
func (r *Repo) Restore(ctx context.Context, files []string) error {
	_, err := r.run(ctx, paths(files), "--literal-pathspecs", "restore", "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

// Branch is a branch that can be checked out.
type Branch struct {
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty"` // it is only there so far
	When   int64  `json:"when"`
	Title  string `json:"title"` // of its last commit
	Here   bool   `json:"here,omitempty"`
}

// Branches lists the newest first.
func (r *Repo) Branches(ctx context.Context) ([]Branch, error) {
	remotes, err := r.remotes(ctx)
	if err != nil {
		return nil, err
	}
	out, err := r.run(ctx, nil, "for-each-ref", "--sort=-committerdate", "--format=%(refname)%00%(committerdate:unix)%00%(HEAD)%00%(symref)%00%(contents:subject)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	list, far, local := []Branch{}, []Branch{}, map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		p := strings.SplitN(l, "\x00", 5)
		if len(p) < 5 || p[3] != "" {
			continue
		}
		b := Branch{Title: p[4], Here: p[2] == "*"}
		b.When, _ = strconv.ParseInt(p[1], 10, 64)
		if n, ok := strings.CutPrefix(p[0], "refs/heads/"); ok {
			b.Name, local[n] = n, true
			list = append(list, b)
			continue
		}
		full := strings.TrimPrefix(p[0], "refs/remotes/")
		for _, m := range remotes {
			if n, ok := strings.CutPrefix(full, m+"/"); ok {
				b.Name, b.Remote = n, m
				far = append(far, b)
				break
			}
		}
	}
	for _, b := range far {
		if !local[b.Name] {
			list = append(list, b)
		}
	}
	return list, nil
}

func (r *Repo) remotes(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, nil, "remote")
	return strings.Fields(string(out)), err
}

// Remote is where a branch goes with a push: where it went before, or origin, or the only one there is.
func (r *Repo) Remote(ctx context.Context, branch string) (string, error) {
	list, err := r.remotes(ctx)
	if err != nil || len(list) == 0 {
		return "", err
	}
	// All that the settings say about this at once. It fails if they say nothing.
	out, _ := r.run(ctx, nil, "config", "-z", "--get-regexp", `^(remote\.pushdefault|branch\..*\.(push)?remote)$`)
	set := map[string]string{}
	for _, l := range strings.Split(string(out), "\x00") {
		k, v, _ := strings.Cut(l, "\n")
		set[k] = v // the last one counts
	}
	for _, k := range []string{"branch." + branch + ".pushremote", "remote.pushdefault", "branch." + branch + ".remote"} {
		if n := strings.TrimSpace(set[k]); slices.Contains(list, n) {
			return n, nil
		}
	}
	if slices.Contains(list, "origin") {
		return "origin", nil
	}
	return list[0], nil
}

func badArg(s string) bool { return s == "" || strings.HasPrefix(s, "-") }

// Goes says where a push to a remote really goes, for the person, and names it so that a change of it is noticed. The
// name of a remote says nothing: the settings can give it another address at any time.
func (r *Repo) Goes(ctx context.Context, remote string) (where, id string) {
	if badArg(remote) {
		return "", ""
	}
	out, err := r.run(ctx, nil, "remote", "get-url", "--push", "--all", "--", remote)
	if err != nil {
		return "", ""
	}
	sum := sha256.Sum256(out)
	list := strings.Fields(string(out))
	for i, a := range list {
		if u, err := url.Parse(a); err == nil && u.User != nil && u.Host != "" { // it can hold a password
			u.User = nil
			list[i] = u.String()
		}
	}
	return " (" + strings.Join(list, ", ") + ")", hex.EncodeToString(sum[:12])
}

// Switch checks out a branch. Changes that are not committed come along; git refuses if they would be lost.
func (r *Repo) Switch(ctx context.Context, b Branch) error {
	if badArg(b.Name) || b.Remote != "" && badArg(b.Remote) {
		return Error("git does not allow this name for a branch or remote.")
	}
	if b.Remote != "" {
		_, err := r.run(ctx, nil, "switch", "--track", "-c", b.Name, "--", b.Remote+"/"+b.Name)
		return err
	}
	_, err := r.run(ctx, nil, "switch", "--no-guess", "--", b.Name)
	return err
}

// Create makes a branch from what is checked out, and checks it out.
func (r *Repo) Create(ctx context.Context, name string) error {
	if badArg(name) || strings.HasPrefix(name, "@") {
		return Error("git does not allow this name for a branch. Letters, numbers, - and / always work.")
	}
	if _, err := r.run(ctx, nil, "check-ref-format", "--branch", name); err != nil {
		return Error("git does not allow this name for a branch. Letters, numbers, - and / always work.")
	}
	_, err := r.run(ctx, nil, "switch", "-c", name)
	return err
}

// InTheWay says whether git refused to switch because of changes that are not committed.
func InTheWay(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "would be overwritten by") || strings.Contains(err.Error(), "you need to resolve your current index first"))
}

// Aside is work that weft set aside on a branch.
type Aside struct {
	ID     string `json:"id"`
	Branch string `json:"branch"`
	When   int64  `json:"when"`
}

const asideMark = "weft: set aside on "

func (r *Repo) SetAside(ctx context.Context, branch string) error {
	_, err := r.run(ctx, nil, "stash", "push", "-q", "--include-untracked", "-m", asideMark+branch)
	return err
}

func (r *Repo) asides(ctx context.Context) ([]Aside, error) {
	if !exists(r.marks["logs/refs/stash"]) && !exists(r.marks["reftable"]) {
		return []Aside{}, nil
	}
	out, err := r.run(ctx, nil, "stash", "list", "-z", "--format=%H%x1f%ct%x1f%gs")
	list := []Aside{}
	for _, l := range strings.Split(string(out), "\x00") {
		p := strings.SplitN(l, "\x1f", 3)
		if len(p) < 3 {
			continue
		}
		if _, on, ok := strings.Cut(p[2], asideMark); ok {
			when, _ := strconv.ParseInt(p[1], 10, 64)
			list = append(list, Aside{ID: p[0], Branch: on, When: when})
		}
	}
	return list, err
}

// BringBack puts work that was set aside back into the files. If that does not work, it stays set aside.
func (r *Repo) BringBack(ctx context.Context, id string) error {
	out, err := r.run(ctx, nil, "stash", "list", "-z", "--format=%H")
	if err != nil {
		return err
	}
	n := slices.Index(strings.Split(string(out), "\x00"), id)
	if n < 0 || id == "" {
		return Error("That is not set aside any more.")
	}
	_, err = r.run(ctx, nil, "stash", "pop", "-q", "--index", "stash@{"+strconv.Itoa(n)+"}")
	if err != nil { // staged parts can't always be told apart again
		_, err = r.run(ctx, nil, "stash", "pop", "-q", "stash@{"+strconv.Itoa(n)+"}")
	}
	return err
}

// Commit is one of the history.
type Commit struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Text    string   `json:"text,omitempty"`
	Who     string   `json:"who"`
	When    int64    `json:"when"`
	There   bool     `json:"there"`   // the remote has it
	Parents []string `json:"parents"` // the commits before it
}

// Log is the newest history of what is checked out.
func (r *Repo) Log(ctx context.Context, n int) ([]Commit, error) {
	list := []Commit{}
	if _, err := r.run(ctx, nil, "rev-parse", "-q", "--verify", "HEAD"); err != nil {
		return list, nil
	}
	const format = "--format=%H%x1f%s%x1f%b%x1f%an%x1f%ct%x1f%P"
	out, err := r.run(ctx, nil, "log", "-z", "-n", strconv.Itoa(n), format, "HEAD")
	if err != nil {
		return nil, err
	}
	mine, err := r.run(ctx, nil, "rev-list", "-n", strconv.Itoa(n), "HEAD", "--not", "--remotes")
	if err != nil {
		return nil, err
	}
	mineSet := map[string]bool{}
	for _, id := range strings.Fields(string(mine)) {
		mineSet[id] = true
	}
	for _, l := range strings.Split(string(out), "\x00") {
		p := strings.Split(l, "\x1f")
		if len(p) < 6 {
			continue
		}
		when, _ := strconv.ParseInt(p[4], 10, 64)
		list = append(list, Commit{ID: p[0], Title: p[1], Text: strings.TrimSpace(p[2]), Who: p[3], When: when, There: !mineSet[p[0]], Parents: strings.Fields(p[5])})
	}
	return list, nil
}

// New is how many commits are here and not in base, and the titles of the newest n. base "" is every remote.
func (r *Repo) New(ctx context.Context, base string, n int) (titles []string, all int, err error) {
	if strings.HasPrefix(base, "-") {
		return nil, 0, Error("git does not allow this name for a branch.")
	}
	if base == "" {
		base = "--remotes"
	}
	out, err := r.run(ctx, nil, "rev-list", "--count", "HEAD", "--not", base)
	if err != nil {
		return nil, 0, err
	}
	if all, err = strconv.Atoi(strings.TrimSpace(string(out))); err != nil || all == 0 {
		return nil, all, err
	}
	if out, err = r.run(ctx, nil, "log", "-z", "-n", strconv.Itoa(n), "--format=%s", "HEAD", "--not", base); err != nil {
		return nil, all, err
	}
	return strings.Split(strings.TrimRight(string(out), "\x00"), "\x00"), all, nil
}

// Doubtful tells files that rarely belong in a commit: they hold secrets, or were installed.
func Doubtful(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	base := parts[len(parts)-1]
	if slices.Contains(parts[:len(parts)-1], "node_modules") || slices.Contains(parts[:len(parts)-1], ".venv") {
		return true
	}
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		return !slices.Contains([]string{".example", ".sample", ".template", ".dist"}, path.Ext(base))
	}
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore", ".jks", ".kdbx", ".tfstate":
		return true
	}
	return slices.Contains([]string{"id_rsa", "id_ed25519", "id_ecdsa", "credentials.json", ".netrc", ".pgpass", ".npmrc", "service-account.json"}, base)
}

// There is the name of the branch at the remote. It is another one if the person set that up, but never the branch
// that work goes into: a branch that only started from main does not get pushed to main.
func (r *Repo) There(ctx context.Context, st Status) string {
	remote, err := r.Remote(ctx, st.Branch)
	if err != nil {
		return st.Branch
	}
	n, ok := strings.CutPrefix(st.Upstream, remote+"/")
	if base, _ := r.bases(ctx, remote, st.Branch); !ok || n == base || st.Gone {
		return st.Branch
	}
	return n
}

// PushArgs is the command that brings the branch to its remote. It never overwrites what is there.
func (r *Repo) PushArgs(ctx context.Context) ([]string, error) {
	st, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if st.Branch == "" || st.Commit == "" {
		return nil, Error("There is no branch with a commit here yet.")
	}
	remote, err := r.Remote(ctx, st.Branch)
	if err != nil {
		return nil, err
	}
	if remote == "" {
		return nil, Error("This repository has no remote to push to. Make one on the web, then add it with: git remote add origin <address>")
	}
	there := r.There(ctx, st)
	if badArg(remote) || badArg(st.Branch) || badArg(there) {
		return nil, Error("git does not allow this name for a remote or branch.")
	}
	args := []string{"push", "--porcelain"}
	if st.Upstream != remote+"/"+there && (st.Upstream == "" || st.Gone || strings.HasPrefix(st.Upstream, remote+"/")) {
		args = append(args, "--set-upstream")
	}
	return append(args, remote, "refs/heads/"+st.Branch+":refs/heads/"+there), nil
}

// PullArgs is the command that brings in what the remote has. Without a choice in the person's settings it merges.
func (r *Repo) PullArgs(ctx context.Context) []string {
	args := []string{"pull", "--no-edit"}
	if _, err := r.run(ctx, nil, "config", "--get-regexp", `^(pull\.(rebase|ff)|branch\..*\.rebase)$`); err != nil {
		args = append(args, "--no-rebase")
	}
	return args
}

// Behind says whether a push failed because the remote has commits that are not here.
func Behind(out string) bool {
	return strings.Contains(out, "(fetch first)") || strings.Contains(out, "(non-fast-forward)")
}

// Conflict says whether a pull stopped because both sides changed the same lines.
func Conflict(out string) bool { return strings.Contains(out, "CONFLICT (") }
