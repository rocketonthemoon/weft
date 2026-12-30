package gitcli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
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

// NumStat holds per-file line addition/deletion counts.
type NumStat struct {
	Plus   int
	Minus  int
	Binary bool
}

// Numstat returns per-file +N/-M diffstat counts using a single git diff --numstat call.
func (r *Repo) Numstat(ctx context.Context, staged bool) (map[string]NumStat, error) {
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--numstat", "-z"}
	if staged {
		args = append(args, "--cached")
	}
	out, err := r.run(ctx, nil, args...)
	if err != nil {
		return nil, err
	}
	stats := make(map[string]NumStat)
	parts := strings.Split(string(out), "\x00")
	for i := 0; i < len(parts); i++ {
		line := parts[i]
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		name := fields[2]
		if name == "" && i+2 < len(parts) { // rename: empty path followed by old\0new\0
			name = parts[i+2]
			i += 2
		}
		if name == "" {
			continue
		}
		var ns NumStat
		if fields[0] == "-" || fields[1] == "-" {
			ns.Binary = true
		} else {
			ns.Plus, _ = strconv.Atoi(fields[0])
			ns.Minus, _ = strconv.Atoi(fields[1])
		}
		stats[name] = ns
	}
	return stats, nil
}

// RawDiff returns a bounded unified diff or --stat summary for the given repo-relative paths.
func (r *Repo) RawDiff(ctx context.Context, files []string, staged, stat bool, maxBytes int) (string, bool, error) {
	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--no-color", "-M", "--src-prefix=a/", "--dst-prefix=b/", "--submodule=short"}
	if stat {
		args = append(args, "--stat=100")
	} else {
		args = append(args, "-U3")
	}
	if staged {
		args = append(args, "--cached")
	}
	if len(files) > 0 {
		args = append(args, "--")
		args = append(args, files...)
	}
	out, cut, next, err := r.runCapped(ctx, maxBytes, args...)
	if err != nil {
		return "", false, err
	}
	if cut {
		c := bytes.LastIndexByte(out, '\n')
		if c <= 0 {
			c = len(out)
			if !utf8.RuneStart(next) {
				for c > 0 && !utf8.RuneStart(out[c-1]) {
					c--
				}
				if c > 0 {
					c--
				}
			}
		}
		return string(out[:c]), true, nil
	}
	return string(out), false, nil
}

// parseCoreHooksPath returns core.hooksPath from git config bytes, ignoring other sections.
func parseCoreHooksPath(b []byte) string {
	inCore := false
	val := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			end := strings.IndexByte(line, ']')
			if end < 0 {
				continue
			}
			inCore = strings.EqualFold(strings.TrimSpace(line[1:end]), "core")
			continue
		}
		if !inCore {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "hooksPath") {
			continue
		}
		v = strings.TrimSpace(v)
		if strings.HasPrefix(v, "\"") && strings.HasSuffix(v, "\"") && len(v) >= 2 {
			v = v[1 : len(v)-1]
		} else if i := strings.IndexAny(v, "#;"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		if v != "" {
			val = v
		}
	}
	return val
}

func (r *Repo) hooksDir() string {
	if cfgPath := r.marks["config"]; cfgPath != "" {
		return filepath.Join(filepath.Dir(cfgPath), "hooks")
	}
	return filepath.Join(r.Dir, ".git", "hooks")
}

// HooksActive inspects .git/hooks and the [core] section of .git/config(.worktree) without spawning git.
func (r *Repo) HooksActive() []string {
	var found []string
	if cfgPath := r.marks["config"]; cfgPath != "" {
		hp := ""
		for _, p := range []string{cfgPath, filepath.Join(filepath.Dir(cfgPath), "config.worktree")} {
			if b, err := os.ReadFile(p); err == nil {
				if v := parseCoreHooksPath(b); v != "" {
					hp = v
				}
			}
		}
		if hp != "" {
			found = append(found, "core.hooksPath="+hp)
		}
	}
	entries, err := os.ReadDir(r.hooksDir())
	if err != nil {
		return found
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".sample") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Mode().Perm()&0o111 != 0 || os.PathSeparator == '\\' {
			found = append(found, ".git/hooks/"+e.Name())
		}
	}
	return found
}

// HookState returns active hook keys mapped to their value or content signature.
// It uses `git config --get core.hooksPath` so config.worktree and includes are respected.
func (r *Repo) HookState(ctx context.Context) map[string]string {
	state := map[string]string{}
	if out, err := r.run(ctx, nil, "config", "--get", "core.hooksPath"); err == nil {
		if hp := strings.TrimSpace(string(out)); hp != "" {
			state["core.hooksPath"] = hp
		}
	}
	hooksDir := r.hooksDir()
	entries, err := os.ReadDir(hooksDir)
	if err != nil {
		return state
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".sample") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Mode().Perm()&0o111 != 0 || os.PathSeparator == '\\' {
			state[".git/hooks/"+e.Name()] = hookSig(filepath.Join(hooksDir, e.Name()), info)
		}
	}
	return state
}

func hookSig(p string, info os.FileInfo) string {
	const maxHash = 1 << 20
	if info.Size() <= maxHash {
		if f, err := os.Open(p); err == nil {
			h := sha256.New()
			_, err = io.Copy(h, io.LimitReader(f, maxHash))
			_ = f.Close()
			if err == nil {
				return fmt.Sprintf("%o:%s", info.Mode().Perm(), hex.EncodeToString(h.Sum(nil)))
			}
		}
	}
	return fmt.Sprintf("%o:%d:%d", info.Mode().Perm(), info.Size(), info.ModTime().UnixNano())
}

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
