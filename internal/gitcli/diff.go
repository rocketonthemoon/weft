package gitcli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/agent"
)

const maxDiff = 1 << 20

// Change is what is different in one file.
type Change struct {
	File
	Plus   int          `json:"plus"`
	Minus  int          `json:"minus"`
	Binary bool         `json:"binary,omitempty"`
	Cut    bool         `json:"cut,omitempty"` // too long to show in full
	Hunks  []agent.Hunk `json:"hunks"`
}

var diffArgs = []string{"--no-ext-diff", "--no-textconv", "--no-color", "-M", "-U3", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short"}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// Against says what a file is compared with.
type Against int

const (
	Index  Against = iota // what is not staged
	Staged                // what is staged, with the last commit
	Head                  // the file as it is, with the last commit
)

// Diff shows what changed in a file.
func (r *Repo) Diff(ctx context.Context, f File, with Against) (Change, error) {
	c := Change{File: f, Hunks: []agent.Hunk{}}
	if f.Kind == "new" && with != Staged {
		return r.whole(c)
	}
	args := append([]string{"--literal-pathspecs", "diff"}, diffArgs...)
	switch with {
	case Staged:
		args = append(args, "--cached")
	case Head:
		args = append(args, "HEAD")
	}
	args = append(args, "--", f.Path)
	if f.From != "" {
		args = append(args, f.From)
	}
	out, err := r.run(ctx, nil, args...)
	if err != nil {
		return c, err
	}
	read(&c, string(out))
	return c, nil
}

// whole shows a file that git does not know yet.
func (r *Repo) whole(c Change) (Change, error) {
	root, err := os.OpenRoot(r.Dir)
	if err != nil {
		return c, err
	}
	defer func() { _ = root.Close() }()
	name := filepath.FromSlash(c.Path)
	info, err := root.Lstat(name)
	if err != nil {
		return c, Error("This file is not there any more.")
	}
	if !info.Mode().IsRegular() || info.Size() > 8<<20 {
		c.Binary = true
		return c, nil
	}
	b, err := root.ReadFile(name)
	if err != nil {
		return c, err
	}
	if !utf8.Valid(b) || bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		c.Binary = true
		return c, nil
	}
	if len(b) > maxDiff {
		b, c.Cut = b[:maxDiff], true
	}
	if len(b) == 0 {
		return c, nil
	}
	h := agent.Hunk{OldLine: 0, NewLine: 1}
	for _, l := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		h.Lines = append(h.Lines, agent.Line{Op: "+", Text: strings.TrimSuffix(l, "\r")})
	}
	c.Plus, c.Hunks = len(h.Lines), append(c.Hunks, h)
	return c, nil
}

// read takes the places that changed out of git's own format, for one file.
func read(c *Change, out string) {
	if len(out) > maxDiff {
		out, c.Cut = out[:strings.LastIndexByte(out[:maxDiff], '\n')+1], true
	}
	var h *agent.Hunk
	old, now := 0, 0 // lines that the hunk still has
	for _, l := range strings.Split(out, "\n") {
		if h == nil || old <= 0 && now <= 0 {
			if strings.HasPrefix(l, "@@ -") {
				p := strings.Fields(l)
				if len(p) < 3 {
					continue
				}
				var g agent.Hunk
				g.OldLine, old = span(p[1])
				g.NewLine, now = span(p[2])
				c.Hunks = append(c.Hunks, g)
				h = &c.Hunks[len(c.Hunks)-1]
			} else if strings.HasPrefix(l, "Binary files ") {
				c.Binary = true
			}
			continue
		}
		if l == "" || l[0] == '\\' {
			continue
		}
		op := l[:1]
		switch op {
		case "+":
			now--
			c.Plus++
		case "-":
			old--
			c.Minus++
		default:
			old--
			now--
		}
		h.Lines = append(h.Lines, agent.Line{Op: op, Text: strings.TrimSuffix(l[1:], "\r")})
	}
}

// span reads "-12,3".
func span(s string) (from, n int) {
	a, b, ok := strings.Cut(s[1:], ",")
	from, _ = strconv.Atoi(a)
	n = 1
	if ok {
		n, _ = strconv.Atoi(b)
	}
	return from, n
}

func isCommit(id string) bool {
	return len(id) >= 7 && len(id) <= 64 && strings.Trim(id, "0123456789abcdef") == ""
}

// InCommit lists the files that a commit changed.
func (r *Repo) InCommit(ctx context.Context, id string) ([]File, error) {
	if !isCommit(id) {
		return nil, Error("There is no such commit.")
	}
	out, err := r.run(ctx, nil, "show", "--format=", "--first-parent", "-m", "-M", "--name-status", "-z", id)
	if err != nil {
		return nil, err
	}
	list := []File{}
	p := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(p) && len(list) < maxFiles; i++ {
		k := strings.TrimSpace(p[i])
		if k == "" {
			continue
		}
		f := File{Kind: kinds[k[0]]}
		if f.Kind == "" {
			f.Kind = "changed"
		}
		if (k[0] == 'R' || k[0] == 'C') && i+2 < len(p) {
			i++
			f.From = p[i]
		}
		i++
		f.Path = p[i]
		list = append(list, f)
	}
	return list, nil
}

// CommitDiff shows what a commit changed in a file.
func (r *Repo) CommitDiff(ctx context.Context, id string, f File) (Change, error) {
	c := Change{File: f, Hunks: []agent.Hunk{}}
	if !isCommit(id) {
		return c, Error("There is no such commit.")
	}
	args := append([]string{"--literal-pathspecs", "show", "--format=", "--first-parent", "-m"}, diffArgs...)
	args = append(args, id, "--", f.Path)
	if f.From != "" {
		args = append(args, f.From)
	}
	out, err := r.run(ctx, nil, args...)
	if err != nil {
		return c, err
	}
	read(&c, string(out))
	return c, nil
}
