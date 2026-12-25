package live

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/history"
)

// What is renamed or deleted at once. Every file goes into the history first, so a whole folder of packages would take long.
const (
	mostMoved = 1000
	maxMoved  = 200 << 20
)

// moveRoutes rename and delete files and folders. Both can be taken back.
func (s *Server) moveRoutes() {
	inFolder(s, "/live/file/move", func(ctx context.Context, ss *session, root *os.Root, in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}) (any, error) {
		from, err := within(in.From)
		if err != nil {
			return nil, err
		}
		to, err := within(in.To)
		if err != nil {
			return nil, err
		}
		if from == to {
			return map[string]any{"op": 0, "files": 0}, nil
		}
		if strings.HasPrefix(to, from+"/") {
			return nil, httpError{http.StatusConflict, "A folder can't go into itself."}
		}
		old, files, err := filesIn(root, from)
		if err != nil {
			return nil, err
		}
		there, err := root.Lstat(filepath.FromSlash(to))
		if err == nil && !os.SameFile(old, there) {
			return nil, httpError{http.StatusConflict, to + " is there already."}
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err == nil || len(files) == 0 { // only other capitals, or an empty folder: the names change and nothing is written
			if err := root.MkdirAll(filepath.Dir(filepath.FromSlash(to)), 0o755); err != nil {
				return nil, err
			}
			return map[string]any{"op": 0, "files": len(files)}, root.Rename(filepath.FromSlash(from), filepath.FromSlash(to))
		}
		var edits []history.Edit
		for _, f := range files { // the new ones first: at no time is a text nowhere
			r, err := root.Open(filepath.FromSlash(f.name))
			if err != nil {
				return nil, err
			}
			sum, err := ss.book.Keep(r)
			if err = errors.Join(err, r.Close()); err != nil {
				return nil, err
			}
			edits = append(edits, history.Edit{Path: to + strings.TrimPrefix(f.name, from), Was: "", To: sum, Perm: f.perm})
		}
		for i, f := range files {
			edits = append(edits, history.Edit{Path: f.name, Was: edits[i].To, To: ""})
		}
		op, err := ss.book.Do(ctx, "rename", "", edits, nil)
		if err == nil {
			err = empty(root, from)
		}
		return map[string]any{"op": op, "files": len(files)}, err
	})
	inFolder(s, "/live/file/remove", func(ctx context.Context, ss *session, root *os.Root, in struct {
		Path string `json:"path"`
	}) (any, error) {
		name, err := within(in.Path)
		if err != nil {
			return nil, err
		}
		_, files, err := filesIn(root, name)
		if err != nil {
			return nil, err
		}
		var edits []history.Edit
		for _, f := range files {
			edits = append(edits, history.Edit{Path: f.name, Was: history.Any, To: ""})
		}
		op, err := ss.book.Do(ctx, "delete", "", edits, nil)
		if err == nil {
			err = empty(root, name)
		}
		return map[string]any{"op": op, "files": len(files)}, err
	})
	// What the person typed, against the file as something else wrote it.
	lookInFolder(s, "/live/file/compare", func(_ context.Context, _ *session, root *os.Root, in textFile) (any, error) {
		name, err := within(in.Path)
		if err != nil {
			return nil, err
		}
		now, err := readText(root, name)
		if err != nil {
			return nil, err
		}
		if now.No != "" {
			return nil, httpError{http.StatusConflict, now.No}
		}
		d := agent.Compare(name, now.Text, in.Text)
		return map[string]any{"plus": d.Plus, "minus": d.Minus, "hunks": append([]agent.Hunk{}, d.Hunks...)}, nil
	})
}

type oneFile struct {
	name string // with /
	perm fs.FileMode
}

// filesIn finds a file, or all files of a folder.
func filesIn(root *os.Root, name string) (fs.FileInfo, []oneFile, error) {
	info, err := root.Lstat(filepath.FromSlash(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, httpError{http.StatusNotFound, name + " does not exist any more."}
	} else if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, nil, httpError{http.StatusConflict, name + " is not a normal file. weft leaves it alone."}
	}
	var list []oneFile
	size := int64(0)
	err = fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.EqualFold(path.Base(p), ".git") {
				return httpError{http.StatusConflict, path.Dir(p) + " has a git history of its own. weft leaves it alone."}
			}
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if !i.Mode().IsRegular() {
			return httpError{http.StatusConflict, p + " is not a normal file. weft leaves it alone."}
		}
		list = append(list, oneFile{p, i.Mode().Perm()})
		if size += i.Size(); len(list) > mostMoved || size > maxMoved {
			return httpError{http.StatusConflict, name + " is too much for weft to keep a copy of. Use a terminal for it."}
		}
		return nil
	})
	return info, list, err
}

// empty removes what is left of a folder: only folders without any file.
func empty(root *os.Root, name string) error {
	if info, err := root.Lstat(filepath.FromSlash(name)); err != nil || !info.IsDir() {
		return nil // it went away with its last file
	}
	var dirs []string
	err := fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return err
	})
	for _, d := range slices.Backward(dirs) {
		err = errors.Join(err, root.Remove(filepath.FromSlash(d)))
	}
	return err
}
