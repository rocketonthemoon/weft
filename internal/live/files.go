package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/term"
)

const (
	maxText    = 4 << 20 // larger files are not opened as text
	maxEntries = 5000
)

type entry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir,omitempty"`
	Ignored bool   `json:"ignored,omitempty"` // by git
}

type textFile struct {
	Path string `json:"path"`
	Text string `json:"text"`
	Rev  string `json:"rev"` // changes with the content; empty if there is no such file
	No   string `json:"no,omitempty"`
}

func revOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:12])
}

// within cleans the name of a file of the project. Git's own files are not for editing.
func within(name string) (string, error) {
	clean := path.Clean("/" + strings.ReplaceAll(name, "\\", "/"))[1:]
	if clean == "" || !filepath.IsLocal(filepath.FromSlash(clean)) || safe.InGit(clean) {
		return "", httpError{http.StatusBadRequest, "weft can't open that."}
	}
	return clean, nil
}

func readText(root *os.Root, name string) (textFile, error) {
	f := textFile{Path: name}
	info, err := root.Stat(filepath.FromSlash(name))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		f.No = "This file does not exist any more."
		return f, nil
	case err != nil:
		return f, err
	case !info.Mode().IsRegular():
		f.No = "This is not a file."
	case info.Size() > maxText:
		f.No = "This file is too large to open here."
	}
	if f.No != "" {
		f.Rev = "-"
		return f, nil
	}
	b, err := root.ReadFile(filepath.FromSlash(name))
	if err != nil {
		return f, err
	}
	f.Rev = revOf(b)
	if !utf8.Valid(b) || slices.Contains(b[:min(len(b), 8000)], 0) {
		f.No = "This file is not text."
	} else {
		f.Text = string(b)
	}
	return f, nil
}

// inFolder is inProject for what works with files, and lookInFolder is lookInProject.
func inFolder[T any](s *Server, path string, fn func(context.Context, *session, *os.Root, T) (any, error)) {
	inProject(s, path, rooted(fn))
}

func lookInFolder[T any](s *Server, path string, fn func(context.Context, *session, *os.Root, T) (any, error)) {
	lookInProject(s, path, rooted(fn))
}

func rooted[T any](fn func(context.Context, *session, *os.Root, T) (any, error)) func(context.Context, *session, T) (any, error) {
	return func(ctx context.Context, ss *session, in T) (any, error) {
		if err := ss.book.Here(); err != nil {
			return nil, err
		}
		root, err := os.OpenRoot(ss.project.Folder) // links that lead outside are refused
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		return fn(ctx, ss, root, in)
	}
}

type revEntry struct {
	size  int64
	mtime int64
	rev   string
}

type revCache struct {
	mu sync.Mutex
	by map[string]revEntry
}

func (c *revCache) get(name string, size, mtime int64) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.by[name]
	if ok && e.size == size && e.mtime == mtime {
		return e.rev, true
	}
	return "", false
}

func (c *revCache) set(name string, size, mtime int64, rev string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.by == nil {
		c.by = map[string]revEntry{}
	}
	c.by[name] = revEntry{size: size, mtime: mtime, rev: rev}
}

func (c *revCache) delete(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.by, name)
}

func (c *revCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.by)
}

func readRev(root *os.Root, cache *revCache, name string) (string, error) {
	fp := filepath.FromSlash(name)
	info, err := root.Stat(fp)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		cache.delete(name)
		return "", nil
	case err != nil:
		return "", err
	case !info.Mode().IsRegular() || info.Size() > maxText:
		cache.delete(name)
		return "-", nil
	}
	size, mtime := info.Size(), info.ModTime().UnixNano()
	// Avoid trusting mtime+size on files modified within the last 2s (racy-git guard).
	if time.Since(info.ModTime()) > 2*time.Second {
		if rev, ok := cache.get(name, size, mtime); ok {
			return rev, nil
		}
	}
	b, err := root.ReadFile(fp)
	if err != nil {
		return "", err
	}
	rev := revOf(b)
	cache.set(name, size, mtime, rev)
	return rev, nil
}

func (s *Server) fileRoutes() {
	type at struct {
		Path string `json:"path"`
	}
	lookInFolder(s, "/live/tree", func(ctx context.Context, ss *session, root *os.Root, in at) (any, error) {
		dir := "."
		if in.Path != "" {
			var err error
			if dir, err = within(in.Path); err != nil {
				return nil, err
			}
		}
		f, err := root.Open(filepath.FromSlash(dir))
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		list, err := f.ReadDir(maxEntries)
		if err != nil && len(list) == 0 && !strings.Contains(err.Error(), "EOF") {
			return nil, err
		}
		out := []entry{}
		for _, e := range list {
			if dir == "." && strings.EqualFold(e.Name(), ".git") {
				continue
			}
			isDir := e.IsDir()
			if e.Type()&fs.ModeSymlink != 0 {
				info, err := root.Stat(filepath.Join(filepath.FromSlash(dir), e.Name()))
				if err != nil {
					continue // it leads nowhere, or out of the project
				}
				isDir = info.IsDir()
			}
			out = append(out, entry{Name: e.Name(), Dir: isDir})
		}
		if s.trusts(ss) {
			ignored(ctx, ss.project.Folder, dir, out)
		}
		slices.SortFunc(out, func(a, b entry) int {
			if a.Dir != b.Dir {
				if a.Dir {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		return out, nil
	})
	inFolder(s, "/live/file", func(_ context.Context, _ *session, root *os.Root, in at) (any, error) {
		name, err := within(in.Path)
		if err != nil {
			return nil, err
		}
		return readText(root, name)
	})
	// What open files are now, so that the window notices changes made elsewhere.
	inFolder(s, "/live/file/revs", func(_ context.Context, ss *session, root *os.Root, in struct {
		Paths []string `json:"paths"`
	}) (any, error) {
		out := map[string]string{}
		for _, p := range in.Paths[:min(len(in.Paths), 100)] {
			if name, err := within(p); err == nil {
				if rev, err := readRev(root, &ss.revs, name); err == nil {
					out[p] = rev
				}
			}
		}
		return out, nil
	})
	// Writes a file, if it is still as the person saw it.
	inFolder(s, "/live/file/save", func(ctx context.Context, ss *session, root *os.Root, in textFile) (any, error) {
		name, err := within(in.Path)
		if err != nil {
			return nil, err
		}
		if len(in.Text) > maxText { // it could not be opened again
			return nil, httpError{http.StatusRequestEntityTooLarge, "With this, the file is larger than 4 MB. weft can't work with files of that size, so it was not saved."}
		}
		now, err := readText(root, name)
		if err != nil {
			return nil, err
		}
		if now.Rev != in.Rev {
			return map[string]any{"changed": true, "rev": now.Rev}, nil
		}
		var other history.Changed
		if _, _, err := ss.book.Text(ctx, "save", "", name, in.Rev, []byte(in.Text)); errors.As(err, &other) { // just now
			now, err := readText(root, name)
			return map[string]any{"changed": true, "rev": now.Rev}, err
		} else if err != nil {
			return nil, err
		}
		ss.revs.delete(name)
		res := map[string]any{"rev": revOf([]byte(in.Text))}
		if _, err := ss.staticSync.syncAsset(ss.project.Folder, name); err != nil {
			log.Printf("[weft] static sync %s: %v", name, err)
			res["syncError"] = err.Error()
		}
		return res, nil
	})
}

// ignored marks what git ignores. Without git nothing is marked.
func ignored(ctx context.Context, folder, dir string, list []entry) {
	var names strings.Builder
	for _, e := range list {
		names.WriteString(path.Join(dir, e.Name) + "\x00")
	}
	cmd := exec.CommandContext(ctx, term.Path("git"), "-c", "safe.bareRepository=explicit", "-c", "core.fsmonitor=false", "check-ignore", "-z", "--stdin")
	cmd.Dir, cmd.Stdin = folder, strings.NewReader(names.String())
	out, _ := cmd.Output() // it fails when nothing is ignored
	is := map[string]bool{}
	for _, n := range strings.Split(string(out), "\x00") {
		is[n] = true
	}
	for i := range list {
		list[i].Ignored = is[path.Join(dir, list[i].Name)]
	}
}
