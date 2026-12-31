// Package restore remembers how a project's files were, so that what an agent changed can be undone.
//
// Snapshots are commits in a git folder of weft's own, outside the project, that uses the project as its work tree.
// The person's own repository, its index and its history are never touched. Files that the project ignores
// (node_modules) are not looked at, and credential directories and private keys are always left out. .env files
// are also left out unless the user opts in via IncludeEnvFiles. Files that are very large or can't be read are left out.
package restore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/term"
)

// Repo holds the snapshots of one project.
type Repo struct {
	// IncludeEnvFiles, when non-nil and returning true, opts .env* files back into snapshots.
	// Nil defaults to false. Secret credential dirs and private keys are always excluded.
	IncludeEnvFiles func() bool

	dir     string // the project
	git     string // weft's git folder for it
	max     int64  // the largest file that is kept
	baseEnv []string
	lock    sync.Mutex
	last    struct{ tree, text, id string } // the snapshot before; lock guards it
	inner   map[string]bool                 // other git repositories inside the project, with a / at the end; lock guards it
}

// Entry is a file as it was at some time: its mode and the name of its contents. "" means that it was not there.
type Entry string

// Change is one file that differs between two snapshots.
type Change struct {
	Path string `json:"path"` // inside the project, with /
	Old  Entry  `json:"old"`
	New  Entry  `json:"new"`
}

// ErrNoGit means that git is not installed.
var ErrNoGit = errors.New("weft needs git to undo changes, and it is not installed")

// Folders that tools fill by themselves. Projects usually ignore them, but not always.
const exclude = "node_modules/\n.venv/\nvenv/\n__pycache__/\n.next/\n.nuxt/\n.svelte-kit/\n.turbo/\n.DS_Store\n.weft-*.tmp\n"

func buildBaseEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0",
		"GIT_AUTHOR_NAME=weft", "GIT_AUTHOR_EMAIL=weft@localhost", "GIT_COMMITTER_NAME=weft", "GIT_COMMITTER_EMAIL=weft@localhost")
}

// Open prepares snapshots of the project in dir, kept in the folder git.
func Open(ctx context.Context, dir, git string) (*Repo, error) {
	if _, err := findGit(); err != nil {
		return nil, ErrNoGit
	}
	r := &Repo{dir: dir, git: git, max: maxFile, baseEnv: buildBaseEnv()}
	if _, err := os.Stat(git); err != nil {
		return r, r.init(ctx)
	}
	return r, r.mend(ctx)
}

// findGit looks on weft's own PATH, and then on the one of the person's terminal, which can know more places.
func findGit() (string, error) {
	if bin, err := term.Find("git", os.Environ()); err == nil {
		return bin, nil
	}
	return term.Find("git", term.Env())
}

// run calls git on the project with weft's own folder. Nothing of the person's git settings takes part: hooks,
// signing or filters of theirs must not run here.
func (r *Repo) run(ctx context.Context, env []string, stdin io.Reader, args ...string) (string, error) {
	all := append([]string{"--git-dir=" + r.git, "--work-tree=" + r.dir, "-c", "core.autocrlf=false", "-c", "core.safecrlf=false",
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "gc.auto=0",
		"-c", "core.untrackedCache=false", "-c", "core.excludesFile=" + os.DevNull, "-c", "core.longpaths=true",
		"-c", "core.fsync=committed,reference", "-c", "core.fsyncMethod=batch"}, args...)
	bin, err := findGit()
	if err != nil {
		return "", ErrNoGit
	}
	cmd := exec.CommandContext(ctx, bin, all...)
	cmd.Dir = r.dir
	base := r.baseEnv
	if base == nil {
		base = buildBaseEnv()
	}
	if len(env) == 0 {
		cmd.Env = base
	} else {
		cmd.Env = append(slices.Clone(base), env...)
	}
	cmd.Stdin = stdin
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(problem.String()))
	}
	return out.String(), nil
}

// Take remembers the files as they are now and returns the snapshot's name.
func (r *Repo) Take(ctx context.Context) (string, error) {
	r.lock.Lock()
	defer r.lock.Unlock()
	// A file that goes away while git looks at the folder makes it give up, with the index as it was the last time. That
	// must never pass for how the files are now: what the person did since would count as the agent's.
	var left map[string]string
	for try := 1; ; try++ {
		var err error
		if left, err = r.add(ctx); err == nil {
			break
		}
		if try == 8 || ctx.Err() != nil {
			return "", err
		}
		if try == 4 { // git's list may be damaged. It can always be made again.
			_ = os.Remove(filepath.Join(r.git, "index"))
			_ = os.Remove(filepath.Join(r.git, "index.lock"))
		}
		time.Sleep(time.Duration(try) * 20 * time.Millisecond)
	}
	tree, err := r.run(ctx, nil, nil, "write-tree")
	if err != nil {
		return "", err
	}
	text, err := message(left)
	if err != nil {
		return "", err
	}
	if r.last.id != "" && r.last.tree == tree && r.last.text == text { // nothing changed since
		return r.last.id, nil
	}
	id, err := r.run(ctx, nil, strings.NewReader(text), "commit-tree", strings.TrimSpace(tree))
	if err != nil {
		return "", err
	}
	id = strings.TrimSpace(id)
	// A name keeps git from ever clearing it away.
	if _, err = r.run(ctx, nil, nil, "update-ref", "refs/weft/"+id, id); err == nil {
		r.last.tree, r.last.text, r.last.id = tree, text, id
	}
	return id, err
}

// Changes lists what differs between two snapshots. lost are files that changed and of which weft has no earlier version.
func (r *Repo) Changes(ctx context.Context, from, to string) (list []Change, lost []string, err error) {
	a, err := r.leftOf(ctx, from)
	if err != nil {
		return nil, nil, err
	}
	b, err := r.leftOf(ctx, to)
	if err != nil {
		return nil, nil, err
	}
	for name, stamp := range a {
		if b[name] != stamp {
			lost = append(lost, name)
		}
	}
	for name := range b {
		if a[name] == "" {
			lost = append(lost, name)
		}
	}
	slices.Sort(lost)
	out, err := r.run(ctx, nil, nil, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", from, to)
	if err != nil {
		return nil, nil, err
	}
	parts := strings.Split(out, "\x00") // :oldmode newmode oldid newid status, path
	for i := 0; i+1 < len(parts); i += 2 {
		f := strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(f) != 5 {
			return nil, nil, fmt.Errorf("git answered %q", parts[i])
		}
		if f[0] == "160000" || f[1] == "160000" { // another repository inside the project
			continue
		}
		if a[parts[i+1]] != "" || b[parts[i+1]] != "" {
			continue
		}
		c := Change{Path: parts[i+1], Old: Entry(f[0] + " " + f[2]), New: Entry(f[1] + " " + f[3])}
		if f[0] == "000000" {
			c.Old = ""
		}
		if f[1] == "000000" {
			c.New = ""
		}
		list = append(list, c)
	}
	return list, lost, nil
}

// Entry finds a file in a snapshot.
func (r *Repo) Entry(ctx context.Context, id, path string) (Entry, error) {
	out, err := r.run(ctx, nil, nil, "--literal-pathspecs", "ls-tree", "-z", id, "--", path)
	if err != nil || out == "" {
		return "", err
	}
	f := strings.Fields(strings.SplitN(out, "\t", 2)[0]) // mode type id
	if len(f) != 3 || f[1] != "blob" {
		return "", nil
	}
	return Entry(f[0] + " " + f[2]), nil
}

// Entries finds many files in a snapshot at once. One that is not there has no entry.
func (r *Repo) Entries(ctx context.Context, id string, paths []string) (map[string]Entry, error) {
	all := map[string]Entry{}
	if len(paths) < 3 {
		for _, p := range paths {
			e, err := r.Entry(ctx, id, p)
			if err != nil {
				return nil, err
			}
			if e != "" {
				all[p] = e
			}
		}
		return all, nil
	}
	out, err := r.run(ctx, nil, nil, "ls-tree", "-r", "-z", "--full-tree", id)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, p := range paths {
		want[p] = true
	}
	for line := range strings.SplitSeq(out, "\x00") { // mode type id, path
		what, path, _ := strings.Cut(line, "\t")
		if f := strings.Fields(what); want[path] && len(f) == 3 && f[1] == "blob" {
			all[path] = Entry(f[0] + " " + f[2])
		}
	}
	return all, nil
}

// Texts reads what many files held, all at once. Those with more than most bytes are not among them.
func (r *Repo) Texts(ctx context.Context, list []Entry, most int) (map[Entry]string, error) {
	all := map[Entry]string{"": ""}
	list = slices.Compact(slices.Sorted(slices.Values(list)))
	list = slices.DeleteFunc(list, func(e Entry) bool { return e == "" })
	sizes, err := r.objects(ctx, "--batch-check", list)
	if err != nil {
		return nil, err
	}
	var small []Entry
	for _, e := range list {
		head, rest, _ := strings.Cut(sizes, "\n")
		n, err := size(head)
		if err != nil {
			return nil, err
		}
		if sizes = rest; n <= most {
			small = append(small, e)
		}
	}
	out, err := r.objects(ctx, "--batch", small)
	if err != nil {
		return nil, err
	}
	for _, e := range small { // a line about it, the text, the end of a line
		head, rest, _ := strings.Cut(out, "\n")
		n, err := size(head)
		if err != nil {
			return nil, err
		}
		if len(rest) <= n {
			return nil, errors.New("git gave only a part of a file")
		}
		all[e], out = rest[:n], rest[n+1:]
	}
	return all, nil
}

func (r *Repo) objects(ctx context.Context, how string, list []Entry) (string, error) {
	if len(list) == 0 {
		return "", nil
	}
	var in strings.Builder
	for _, e := range list {
		_, id, _ := strings.Cut(string(e), " ")
		in.WriteString(id + "\n")
	}
	return r.run(ctx, nil, strings.NewReader(in.String()), "cat-file", how)
}

// size reads what git tells about a file: its id, "blob" and how long it is.
func size(line string) (int, error) {
	if f := strings.Fields(line); len(f) == 3 && f[1] == "blob" {
		if n, err := strconv.Atoi(f[2]); err == nil && n >= 0 {
			return n, nil
		}
	}
	return 0, fmt.Errorf("git answered %q", line)
}

// Text reads what a file held.
func (r *Repo) Text(ctx context.Context, e Entry) (string, error) {
	if e == "" {
		return "", nil
	}
	_, id, _ := strings.Cut(string(e), " ")
	return r.run(ctx, nil, nil, "cat-file", "blob", id)
}

// Save keeps a text, for a file like like, and returns its entry.
func (r *Repo) Save(ctx context.Context, like Entry, text string) (Entry, error) {
	mode, _, ok := strings.Cut(string(like), " ")
	if !ok {
		mode = "100644"
	}
	id, err := r.run(ctx, nil, strings.NewReader(text), "hash-object", "-w", "--stdin")
	return Entry(mode + " " + strings.TrimSpace(id)), err
}

// Put writes files into the project as their entries say. A file without an entry is deleted.
func (r *Repo) Put(ctx context.Context, files map[string]Entry) error {
	r.lock.Lock()
	defer r.lock.Unlock()
	var in, paths strings.Builder
	for path, e := range files {
		if e == "" {
			if err := r.remove(path); err != nil {
				return err
			}
			continue
		}
		fmt.Fprintf(&in, "%s\t%s\x00", e, path)
		paths.WriteString(path + "\x00")
	}
	if in.Len() == 0 {
		return nil
	}
	// Its own index, so that the next snapshot starts from the right one.
	index := filepath.Join(r.git, fmt.Sprintf("put-%d", time.Now().UnixNano()))
	defer func() { _ = os.Remove(index) }()
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := r.run(ctx, env, strings.NewReader(in.String()), "update-index", "-z", "--index-info"); err != nil {
		return err
	}
	_, err := r.run(ctx, env, strings.NewReader(paths.String()), "checkout-index", "--force", "-z", "--stdin")
	return err
}

// remove deletes a file that the agent made, and the folders that are empty without it.
func (r *Repo) remove(path string) error {
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.Remove(filepath.FromSlash(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r.Clean(path)
	return nil
}
