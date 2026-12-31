package restore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxFile = 50 << 20 // larger files are not kept

// add brings git's list of the files up to date. It returns the files that are left out, with their size and time, so
// that a change to them is still noticed.
func (r *Repo) add(ctx context.Context) (left map[string]string, err error) {
	left = map[string]string{}
	if r.inner == nil {
		r.inner = map[string]bool{}
		out, err := r.run(ctx, nil, nil, "ls-files", "-z", "--stage")
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(out, "\x00") {
			if what, name, _ := strings.Cut(line, "\t"); strings.HasPrefix(what, "160000 ") {
				r.inner[name+"/"] = true
			}
		}
	}
	if err := r.attributes(nil); err != nil {
		return nil, err
	}
	out, err := r.run(ctx, nil, nil, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(out, "\x00") {
		if strings.HasSuffix(name, "/") {
			r.inner[name] = true
		} else if name != "" {
			if r.excludedSecret(name) {
				r.leave(left, name, -1)
			} else {
				r.leave(left, name, r.max)
			}
		}
	}
	// Drop excluded secret files that may already be in weft's index (e.g. from earlier snapshots or before opting out).
	out, err = r.run(ctx, nil, nil, "ls-files", "-z", "--cached")
	if err != nil {
		return nil, err
	}
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" && !strings.HasSuffix(name, "/") && r.excludedSecret(name) {
			r.leave(left, name, -1)
		}
	}
	// Ignored .env* files are only force-added when the user opts in; otherwise stamp them so changes are noticed.
	out, err = r.run(ctx, nil, nil, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", "--directory", "--", ":(glob)**/.env*")
	if err != nil {
		return nil, err
	}
	var secret []string
	for name := range strings.SplitSeq(out, "\x00") {
		if name == "" || strings.HasSuffix(name, "/") {
			continue
		}
		if r.excludedSecret(name) {
			r.leave(left, name, -1)
		} else if r.includeEnv() && IsEnvFile(name) && !r.leave(left, name, r.max) {
			secret = append(secret, name)
		}
	}
	if err := r.attributes(left); err != nil {
		return nil, err
	}
	if err := r.forget(ctx, left); err != nil {
		return nil, err
	}
	unreadable := map[string]string{}
	// The first time all files are new. As one pack instead of a file for each, a large project takes less than half the time and much less room.
	add := []string{"add", "--ignore-errors"}
	if _, err := os.Stat(filepath.Join(r.git, "index")); errors.Is(err, os.ErrNotExist) {
		add = append([]string{"-c", "core.bigFileThreshold=1"}, add...)
	}
	take := func(stdin string, args ...string) error {
		_, err := r.run(ctx, nil, strings.NewReader(stdin), append(slices.Clone(add), args...)...)
		if err == nil {
			return nil
		}
		names, only := leftOut(err)
		if !only {
			return err
		}
		for _, name := range names {
			r.leave(unreadable, name, -1)
		}
		return nil
	}
	if err := take("", "--all", "--", "."); err != nil {
		return nil, err
	}
	if len(secret) > 0 {
		if err := take(strings.Join(secret, "\x00"), "--force", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return nil, err
		}
	}
	if err := r.forget(ctx, unreadable); err != nil {
		return nil, err
	}
	for name, stamp := range unreadable {
		left[name] = stamp
	}
	for name := range r.inner {
		if stamp := r.stampOf(name); stamp != "" {
			left[name] = stamp
		}
	}
	return left, nil
}

// stampOf is another one whenever something changes in another git repository inside the project. git does not look into
// those, so weft can't undo it, but the person has to hear of it.
func (r *Repo) stampOf(name string) string {
	sum, n := sha256.New(), 0
	root := filepath.Join(r.dir, filepath.FromSlash(name))
	if _, err := os.Lstat(filepath.Join(root, ".git")); err != nil {
		return ""
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // what can't be read is left out
		}
		if d.IsDir() {
			if slices.Contains(filledByTools, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if n++; n > 20_000 {
			return filepath.SkipAll
		}
		if i, err := d.Info(); err == nil && d.Name() != ".git" {
			_, _ = fmt.Fprintf(sum, "%s %d %d\n", p, i.Size(), i.ModTime().UnixNano())
		}
		return nil
	})
	return fmt.Sprintf("%x", sum.Sum(nil))
}

var filledByTools = []string{".git", "node_modules", ".venv", "venv", "__pycache__", ".next", ".nuxt", ".svelte-kit", ".turbo", ".cache", "dist", "build", "out", "target", "coverage"}

func (r *Repo) includeEnv() bool {
	return r.IncludeEnvFiles != nil && r.IncludeEnvFiles()
}

func (r *Repo) excludedSecret(name string) bool {
	if IsSecretDirOrKey(name) {
		return true
	}
	return IsEnvFile(name) && !r.includeEnv()
}

// leave notes a file if it is larger than max.
func (r *Repo) leave(left map[string]string, name string, max int64) bool {
	i, err := os.Lstat(filepath.Join(r.dir, filepath.FromSlash(name)))
	if err != nil || max >= 0 && (!i.Mode().IsRegular() || i.Size() <= max) {
		return false
	}
	left[name] = fmt.Sprintf("%d %d", i.Size(), i.ModTime().UnixNano())
	return true
}

// forget takes files out of git's list, so that an old version is not taken for the one of now.
func (r *Repo) forget(ctx context.Context, names map[string]string) error {
	if len(names) == 0 {
		return nil
	}
	var in strings.Builder
	for name := range names {
		in.WriteString(name + "\x00")
	}
	_, err := r.run(ctx, nil, strings.NewReader(in.String()), "update-index", "--force-remove", "-z", "--stdin")
	return err
}

// leftOut tells whether git just left out files that it can't read, and took the others.
func leftOut(err error) (names []string, only bool) {
	for l := range strings.Lines(err.Error()) {
		l = strings.TrimSpace(l)
		if i := strings.Index(l, "fatal: "); i >= 0 && l[i:] != "fatal: adding files failed" {
			return nil, false
		}
		if _, name, ok := strings.Cut(l, "error: unable to index file '"); ok {
			names = append(names, strings.TrimSuffix(name, "'"))
		}
	}
	return names, len(names) > 0
}

// attributes turns off what .gitattributes of the project could do to a file on its way in or out, and says what git
// does not look at.
func (r *Repo) attributes(left map[string]string) error {
	info := filepath.Join(r.git, "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	var out strings.Builder
	out.WriteString(exclude)
	for name := range left {
		if !strings.Contains(name, "\n") {
			out.WriteString("/" + strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`, ` `, `\ `).Replace(name) + "\n")
		}
	}
	return errors.Join(
		os.WriteFile(filepath.Join(info, "exclude"), []byte(out.String()), 0o600),
		os.WriteFile(filepath.Join(info, "attributes"), []byte("* -text -filter -ident -working-tree-encoding\n"), 0o600))
}

// message is what a snapshot says about the files that are not in it.
func message(left map[string]string) (string, error) {
	b, err := json.Marshal(left)
	return "weft " + string(b), err
}

func (r *Repo) leftOf(ctx context.Context, id string) (map[string]string, error) {
	out, err := r.run(ctx, nil, nil, "cat-file", "commit", id)
	if err != nil {
		return nil, err
	}
	left := map[string]string{}
	_, text, _ := strings.Cut(out, "\n\n")
	if text, ok := strings.CutPrefix(text, "weft "); ok {
		err = json.Unmarshal([]byte(text), &left)
	}
	return left, err
}

// Tidy packs the snapshots when there are many loose files. Nothing is thrown away.
func (r *Repo) Tidy(ctx context.Context) error {
	some, err := os.ReadDir(filepath.Join(r.git, "objects", "17")) // git itself also guesses from one folder of 256
	if err != nil || len(some) < 12 {
		return nil
	}
	_, err = r.run(ctx, nil, nil, "gc", "--quiet", "--prune=never")
	return err
}

// Clean removes the folders that are empty without a file.
func (r *Repo) Clean(name string) {
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return
	}
	defer func() { _ = root.Close() }()
	for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
		if root.Remove(filepath.FromSlash(dir)) != nil { // not empty
			return
		}
	}
}

// mend makes a folder usable again that a crash or a power cut left behind.
func (r *Repo) mend(ctx context.Context) error {
	for _, name := range []string{"index.lock", "HEAD.lock", "packed-refs.lock", "gc.pid"} { // nobody else works in this folder
		_ = os.Remove(filepath.Join(r.git, name))
	}
	if old, err := filepath.Glob(filepath.Join(r.git, "put-*")); err == nil {
		for _, f := range old {
			_ = os.Remove(f)
		}
	}
	if _, err := r.run(ctx, nil, nil, "for-each-ref", "--count=1", "refs/weft"); err == nil {
		return nil
	} else if ctx.Err() != nil {
		return ctx.Err()
	}
	// What is damaged is put aside, not deleted.
	if err := os.Rename(r.git, fmt.Sprintf("%s.damaged-%d", r.git, time.Now().Unix())); err != nil {
		return err
	}
	return r.init(ctx)
}

func (r *Repo) init(ctx context.Context) error {
	if err := os.MkdirAll(r.git, 0o700); err != nil {
		return err
	}
	_, err := r.run(ctx, nil, nil, "init", "--quiet")
	return err
}
