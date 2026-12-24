package gitcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// lockAge is how old a lock is before weft says that it may be left over.
const lockAge = time.Minute

// Risk lists what git may change or remove when it goes to another commit: files says what is not committed, and over
// names files that git does not know and would overwrite without a word, since it ignores them.
func (r *Repo) Risk(ctx context.Context, to string) (files, over []string, err error) {
	st, err := r.Status(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, l := range [][]File{st.Staged, st.Changes, st.Conflicts} {
		for _, f := range l {
			files = append(files, f.Path)
		}
	}
	if to == "" {
		return files, nil, nil
	}
	have, err := r.names(ctx, "ls-files", "-z", "--full-name")
	if err != nil {
		return nil, nil, err
	}
	known := map[string]bool{}
	for _, n := range have {
		known[n] = true
	}
	// A branch that is not there is git's to tell.
	next, _ := r.names(ctx, "ls-tree", "-r", "-z", "--name-only", "--full-tree", to)
	for _, n := range next {
		if !known[n] && exists(filepath.Join(r.Dir, filepath.FromSlash(n))) {
			over = append(over, n)
		}
	}
	return files, over, nil
}

func (r *Repo) names(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(string(out), func(c rune) bool { return c == 0 }), nil
}

func (r *Repo) lock(ctx context.Context) (string, error) {
	out, err := r.run(ctx, nil, "rev-parse", "--git-path", "index.lock")
	p := strings.TrimSpace(string(out))
	if err == nil && !filepath.IsAbs(p) {
		p = filepath.Join(r.Dir, p)
	}
	return p, err
}

// Locked tells whether git left a lock behind: then it refuses every change. A new one is of a git that still works.
func (r *Repo) Locked(ctx context.Context) bool {
	p, err := r.lock(ctx)
	if err != nil {
		return false
	}
	i, err := os.Stat(p)
	return err == nil && time.Since(i.ModTime()) > lockAge
}

// Unlock removes it.
func (r *Repo) Unlock(ctx context.Context) error {
	if !r.Locked(ctx) {
		return Error("There is no old lock any more.")
	}
	p, err := r.lock(ctx)
	if err != nil {
		return err
	}
	return os.Remove(p)
}
