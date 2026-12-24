package gitcli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
)

// maxMarked is the largest file that is searched for conflict marks.
const maxMarked = 5 << 20

// marks counts the conflicts that git marked in a text and nobody solved.
func marks(text []byte) (n int) {
	open := false
	for line := range bytes.Lines(text) {
		switch {
		case bytes.HasPrefix(line, []byte("<<<<<<< ")):
			open = true
		case open && bytes.HasPrefix(line, []byte(">>>>>>> ")):
			n++
			open = false
		}
	}
	return n
}

// Marks counts the conflicts that are left in files that git could not merge. Files without any are not in it.
func (r *Repo) Marks(files []File) map[string]int {
	left := map[string]int{}
	for _, f := range files {
		p := filepath.Join(r.Dir, filepath.FromSlash(f.Path))
		if i, err := os.Lstat(p); err != nil || !i.Mode().IsRegular() || i.Size() > maxMarked {
			continue
		}
		text, err := os.ReadFile(p) // #nosec G304 -- a path that git gave, in the repository
		if n := marks(text); err == nil && n > 0 {
			left[f.Path] = n
		}
	}
	return left
}

// Marked names files that go into the next commit with conflict marks in them.
func (r *Repo) Marked(ctx context.Context) ([]string, error) {
	list, err := r.names(ctx, "diff", "--cached", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "--diff-filter=d", "-G^(<<<<<<<|>>>>>>>) ")
	if err != nil {
		return nil, err
	}
	var marked []string
	for _, p := range list {
		text, err := r.run(ctx, nil, "cat-file", "blob", ":0:"+p)
		if err == nil && marks(text) > 0 {
			marked = append(marked, p)
		}
	}
	return marked, nil
}

// CancelArgs gives the command that takes back what git has not finished, and the commit that it goes back to.
func CancelArgs(doing string) (args []string, to string) {
	if doing == "rebase" {
		return []string{"rebase", "--abort"}, "ORIG_HEAD"
	}
	return []string{doing, "--abort"}, "HEAD"
}

// Cancel takes back what git has not finished. What is in the files goes: keep it before.
func (r *Repo) Cancel(ctx context.Context, doing string) error {
	args, _ := CancelArgs(doing)
	_, err := r.run(ctx, nil, args...)
	return err
}

// Silent is the same repository for commands that must not open an editor.
func (r *Repo) Silent() *Repo {
	q := *r
	q.env = append(slices.Clone(r.env), "GIT_EDITOR=true", "GIT_SEQUENCE_EDITOR=true")
	return &q
}
