// Package restore remembers how a project's files were, so that what an agent changed can be undone.
//
// Snapshots are commits in a git folder of weft's own, outside the project, that uses the project as its work tree.
// The person's own repository, its index and its history are never touched. Files that the project ignores
// (node_modules, .env) are not looked at.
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
	"strings"
	"sync"
	"time"
)

// Repo holds the snapshots of one project.
type Repo struct {
	dir  string // the project
	git  string // weft's git folder for it
	lock sync.Mutex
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

// Open prepares snapshots of the project in dir, kept in the folder git.
func Open(ctx context.Context, dir, git string) (*Repo, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, ErrNoGit
	}
	r := &Repo{dir: dir, git: git}
	if _, err := os.Stat(filepath.Join(git, "HEAD")); err != nil {
		if err := os.MkdirAll(git, 0o700); err != nil {
			return nil, err
		}
		if _, err := r.run(ctx, nil, nil, "init", "--quiet"); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// run calls git on the project with weft's own folder. Nothing of the person's git settings takes part: hooks,
// signing or filters of theirs must not run here.
func (r *Repo) run(ctx context.Context, env []string, stdin io.Reader, args ...string) (string, error) {
	all := append([]string{"--git-dir=" + r.git, "--work-tree=" + r.dir, "-c", "core.autocrlf=false", "-c", "core.safecrlf=false",
		"-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "core.quotePath=false", "-c", "gc.auto=0",
		"-c", "core.untrackedCache=false", "-c", "core.excludesFile=" + os.DevNull, "-c", "core.longpaths=true"}, args...)
	cmd := exec.CommandContext(ctx, "git", all...)
	cmd.Dir = r.dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0",
		"GIT_AUTHOR_NAME=weft", "GIT_AUTHOR_EMAIL=weft@localhost", "GIT_COMMITTER_NAME=weft", "GIT_COMMITTER_EMAIL=weft@localhost")
	cmd.Env = append(cmd.Env, env...)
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
	if err := r.attributes(); err != nil {
		return "", err
	}
	// A file that goes away while git looks at the folder makes it give up, with the index as it was the last time. That
	// must never pass for how the files are now: what the person did since would count as the agent's.
	for try := 1; ; try++ {
		_, err := r.run(ctx, nil, nil, "add", "--all", "--ignore-errors", "--", ".")
		if err == nil || onlyLeftOut(err) {
			break
		}
		if try == 8 {
			return "", err
		}
		time.Sleep(time.Duration(try) * 20 * time.Millisecond)
	}
	tree, err := r.run(ctx, nil, nil, "write-tree")
	if err != nil {
		return "", err
	}
	id, err := r.run(ctx, nil, nil, "commit-tree", "-m", "weft", strings.TrimSpace(tree))
	if err != nil {
		return "", err
	}
	id = strings.TrimSpace(id)
	// A name keeps git from ever clearing it away.
	_, err = r.run(ctx, nil, nil, "update-ref", "refs/weft/"+id, id)
	return id, err
}

// onlyLeftOut tells whether git just left out files that it can't read, and took the others.
func onlyLeftOut(err error) bool {
	left := false
	for l := range strings.Lines(err.Error()) {
		l = strings.TrimSpace(l)
		if i := strings.Index(l, "fatal: "); i >= 0 && l[i:] != "fatal: adding files failed" {
			return false
		}
		left = left || strings.Contains(l, "error: unable to index file") || strings.Contains(l, "error: open(")
	}
	return left
}

// attributes turns off what .gitattributes of the project could do to a file on its way in or out.
func (r *Repo) attributes() error {
	file := filepath.Join(r.git, "info", "attributes")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "exclude"), []byte(exclude), 0o600); err != nil {
		return err
	}
	return os.WriteFile(file, []byte("* -text -filter -ident -working-tree-encoding\n"), 0o600)
}

// Changes lists what differs between two snapshots.
func (r *Repo) Changes(ctx context.Context, from, to string) ([]Change, error) {
	out, err := r.run(ctx, nil, nil, "diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", from, to)
	if err != nil {
		return nil, err
	}
	list := []Change{}
	parts := strings.Split(out, "\x00") // :oldmode newmode oldid newid status, path
	for i := 0; i+1 < len(parts); i += 2 {
		f := strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(f) != 5 {
			return nil, fmt.Errorf("git answered %q", parts[i])
		}
		if f[0] == "160000" || f[1] == "160000" { // another repository inside the project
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
	return list, nil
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
	for dir := filepath.Dir(filepath.FromSlash(path)); dir != "."; dir = filepath.Dir(dir) {
		if root.Remove(dir) != nil { // not empty
			break
		}
	}
	return nil
}
