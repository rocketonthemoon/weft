package live

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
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
	inFolder(s, "/live/file/compare", func(_ context.Context, _ *session, root *os.Root, in textFile) (any, error) {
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
	// Creates a new folder strictly inside the project root.
	inFolder(s, "/live/file/mkdir", func(_ context.Context, _ *session, root *os.Root, in struct {
		Path string `json:"path"`
	}) (any, error) {
		dir, err := strictWithin(in.Path)
		if err != nil {
			return nil, err
		}
		fp := filepath.FromSlash(dir)
		if _, err := root.Lstat(fp); err == nil {
			return nil, httpError{http.StatusConflict, dir + " is there already."}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, rootErr(err)
		}
		if err := root.MkdirAll(fp, 0o755); err != nil {
			return nil, rootErr(err)
		}
		return map[string]any{"path": dir}, nil
	})
	// Duplicates a file or folder beside itself using an auto-suffixed name.
	inFolder(s, "/live/file/copy", func(ctx context.Context, ss *session, root *os.Root, in struct {
		Path string `json:"path"`
	}) (any, error) {
		src, err := strictWithin(in.Path)
		if err != nil {
			return nil, err
		}
		info, files, dirs, err := copyFilesIn(root, src)
		if err != nil {
			return nil, rootErr(err)
		}
		dest, err := copyName(root, src, info.IsDir())
		if err != nil {
			return nil, rootErr(err)
		}
		if info.IsDir() && len(files) == 0 {
			if err := root.MkdirAll(filepath.FromSlash(dest), 0o755); err != nil {
				return nil, rootErr(err)
			}
			for _, d := range dirs {
				if err := root.MkdirAll(filepath.FromSlash(dest+strings.TrimPrefix(d, src)), 0o755); err != nil {
					return nil, rootErr(err)
				}
			}
			return map[string]any{"path": dest, "id": int64(0)}, nil
		}
		var edits []history.Edit
		for _, f := range files {
			r, err := root.Open(filepath.FromSlash(f.name))
			if err != nil {
				return nil, rootErr(err)
			}
			sum, err := ss.book.Keep(r)
			if err = errors.Join(err, r.Close()); err != nil {
				return nil, err
			}
			edits = append(edits, history.Edit{Path: dest + strings.TrimPrefix(f.name, src), Was: "", To: sum, Perm: f.perm})
		}
		op, err := ss.book.Do(ctx, "copy", "", edits, nil)
		if err == nil && info.IsDir() {
			for _, d := range dirs {
				err = errors.Join(err, root.MkdirAll(filepath.FromSlash(dest+strings.TrimPrefix(d, src)), 0o755))
			}
		}
		return map[string]any{"path": dest, "id": op}, rootErr(err)
	})
	// Moves multiple files and folders into a destination folder ("" or "." for project root).
	inFolder(s, "/live/file/move-batch", func(ctx context.Context, ss *session, root *os.Root, in struct {
		Paths []string `json:"paths"`
		To    string   `json:"to"`
	}) (any, error) {
		if len(in.Paths) == 0 {
			return nil, httpError{http.StatusBadRequest, "Nothing to move."}
		}
		to, err := destWithin(in.To)
		if err != nil {
			return nil, err
		}
		if to != "" {
			info, err := root.Stat(filepath.FromSlash(to))
			if errors.Is(err, fs.ErrNotExist) {
				return nil, httpError{http.StatusNotFound, to + " does not exist any more."}
			} else if err != nil {
				return nil, rootErr(err)
			} else if !info.IsDir() {
				return nil, httpError{http.StatusConflict, to + " is not a folder."}
			}
		}
		clean := make([]string, 0, len(in.Paths))
		for _, p := range in.Paths {
			name, err := strictWithin(p)
			if err != nil {
				return nil, err
			}
			clean = append(clean, name)
		}
		sources := dedupePaths(clean)
		type movedPair struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		type planItem struct {
			from  string
			to    string
			files []oneFile
		}
		var plan []planItem
		moved := []movedPair{}
		seenDst := map[string]bool{}
		totalFiles := 0
		totalSize := int64(0)
		for _, from := range sources {
			dst := path.Base(from)
			if to != "" {
				dst = to + "/" + dst
			}
			if from == dst {
				continue
			}
			if strings.HasPrefix(dst, from+"/") {
				return nil, httpError{http.StatusConflict, "A folder can't go into itself."}
			}
			old, files, size, err := filesInCounted(root, from, totalFiles, totalSize)
			if err != nil {
				return nil, rootErr(err)
			}
			totalFiles += len(files)
			totalSize += size
			there, err := root.Lstat(filepath.FromSlash(dst))
			if err == nil && !os.SameFile(old, there) {
				return nil, httpError{http.StatusConflict, dst + " is there already."}
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, rootErr(err)
			}
			key := strings.ToLower(dst)
			if seenDst[key] {
				return nil, httpError{http.StatusConflict, dst + " is there already."}
			}
			seenDst[key] = true
			plan = append(plan, planItem{from: from, to: dst, files: files})
			moved = append(moved, movedPair{From: from, To: dst})
		}
		if len(plan) == 0 {
			return map[string]any{"moved": moved, "id": int64(0)}, nil
		}
		// Keep all files and place all new paths before removing old paths in one atomic op.
		var addEdits, delEdits []history.Edit
		var nonEmpty, emptyDirs []planItem
		for _, item := range plan {
			if len(item.files) == 0 {
				emptyDirs = append(emptyDirs, item)
				continue
			}
			nonEmpty = append(nonEmpty, item)
			for _, f := range item.files {
				r, err := root.Open(filepath.FromSlash(f.name))
				if err != nil {
					return nil, rootErr(err)
				}
				sum, err := ss.book.Keep(r)
				if err = errors.Join(err, r.Close()); err != nil {
					return nil, err
				}
				addEdits = append(addEdits, history.Edit{Path: item.to + strings.TrimPrefix(f.name, item.from), Was: "", To: sum, Perm: f.perm})
				delEdits = append(delEdits, history.Edit{Path: f.name, Was: sum, To: ""})
			}
		}
		var op int64
		if len(addEdits) > 0 {
			edits := append(addEdits, delEdits...)
			op, err = ss.book.Do(ctx, "rename", "", edits, nil)
			if err != nil {
				return nil, err
			}
			for _, item := range nonEmpty {
				err = errors.Join(err, empty(root, item.from))
			}
		}
		var renamed []planItem
		for _, item := range emptyDirs {
			if to != "" {
				if mkErr := root.MkdirAll(filepath.Dir(filepath.FromSlash(item.to)), 0o755); mkErr != nil {
					err = errors.Join(err, mkErr)
					break
				}
			}
			if rnErr := root.Rename(filepath.FromSlash(item.from), filepath.FromSlash(item.to)); rnErr != nil {
				for _, prev := range slices.Backward(renamed) {
					_ = root.Rename(filepath.FromSlash(prev.to), filepath.FromSlash(prev.from))
				}
				err = errors.Join(err, rnErr)
				break
			}
			renamed = append(renamed, item)
		}
		return map[string]any{"moved": moved, "id": op}, rootErr(err)
	})
	// Removes multiple files and folders atomically via the history book.
	inFolder(s, "/live/file/remove-batch", func(ctx context.Context, ss *session, root *os.Root, in struct {
		Paths []string `json:"paths"`
	}) (any, error) {
		if len(in.Paths) == 0 {
			return nil, httpError{http.StatusBadRequest, "Nothing to delete."}
		}
		clean := make([]string, 0, len(in.Paths))
		for _, p := range in.Paths {
			name, err := strictWithin(p)
			if err != nil {
				return nil, err
			}
			clean = append(clean, name)
		}
		targets := dedupePaths(clean)
		var edits []history.Edit
		totalFiles := 0
		totalSize := int64(0)
		for _, name := range targets {
			_, files, size, err := filesInCounted(root, name, totalFiles, totalSize)
			if err != nil {
				return nil, rootErr(err)
			}
			totalFiles += len(files)
			totalSize += size
			for _, f := range files {
				edits = append(edits, history.Edit{Path: f.name, Was: history.Any, To: ""})
			}
		}
		op, err := ss.book.Do(ctx, "delete", "", edits, nil)
		if err == nil {
			for _, name := range targets {
				err = errors.Join(err, empty(root, name))
			}
		}
		return map[string]any{"removed": targets, "id": op}, rootErr(err)
	})
}

// strictWithin validates a relative project path and rejects empty, ".", "..", absolute, traversal, and .git paths.
func strictWithin(name string) (string, error) {
	raw := strings.ReplaceAll(name, "\\", "/")
	if strings.TrimSpace(raw) == "" || strings.HasPrefix(raw, "/") || filepath.IsAbs(name) || strings.ContainsRune(raw, 0) {
		return "", httpError{http.StatusBadRequest, "weft can't open that."}
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", httpError{http.StatusBadRequest, "weft can't open that."}
		}
	}
	clean := path.Clean(raw)
	if clean == "" || clean == "." || !filepath.IsLocal(filepath.FromSlash(clean)) || safe.InGit(clean) {
		return "", httpError{http.StatusBadRequest, "weft can't open that."}
	}
	return clean, nil
}

// destWithin validates a destination folder path where "" or "." represents the project root.
func destWithin(name string) (string, error) {
	trimmed := strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if trimmed == "" || trimmed == "." || trimmed == "./" {
		return "", nil
	}
	return strictWithin(name)
}

// rootErr maps os.Root symlink-escape errors to 400 Bad Request so callers never see a 500.
func rootErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "escapes from parent") {
		return httpError{http.StatusBadRequest, "weft can't open that."}
	}
	return err
}

// dedupePaths drops duplicates and descendants whose ancestor is already present.
func dedupePaths(paths []string) []string {
	sorted := slices.Clone(paths)
	slices.SortFunc(sorted, func(a, b string) int {
		if len(a) != len(b) {
			return len(a) - len(b)
		}
		return strings.Compare(a, b)
	})
	out := make([]string, 0, len(sorted))
	for _, p := range sorted {
		dup := false
		for _, prev := range out {
			if p == prev || strings.HasPrefix(p, prev+"/") {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

// copyName picks an unused sibling name ("name copy.ext", "name copy 2.ext", or "dir copy", "dir copy 2").
func copyName(root *os.Root, src string, isDir bool) (string, error) {
	dir := path.Dir(src)
	base := path.Base(src)
	stem, ext := base, ""
	if !isDir {
		if idx := strings.LastIndex(base, "."); idx > 0 {
			stem, ext = base[:idx], base[idx:]
		}
	}
	for i := 1; i <= 1000; i++ {
		name := stem + " copy" + ext
		if i > 1 {
			name = fmt.Sprintf("%s copy %d%s", stem, i, ext)
		}
		cand := name
		if dir != "." {
			cand = dir + "/" + name
		}
		if _, err := root.Lstat(filepath.FromSlash(cand)); errors.Is(err, fs.ErrNotExist) {
			return cand, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", httpError{http.StatusConflict, src + " has too many copies already."}
}

type oneFile struct {
	name string // with /
	perm fs.FileMode
}

// filesIn finds a file, or all files of a folder.
func filesIn(root *os.Root, name string) (fs.FileInfo, []oneFile, error) {
	info, list, _, err := filesInCounted(root, name, 0, 0)
	return info, list, err
}

func filesInCounted(root *os.Root, name string, baseCount int, baseSize int64) (fs.FileInfo, []oneFile, int64, error) {
	info, err := root.Lstat(filepath.FromSlash(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, 0, httpError{http.StatusNotFound, name + " does not exist any more."}
	} else if err != nil {
		return nil, nil, 0, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, nil, 0, httpError{http.StatusConflict, name + " is not a normal file. weft leaves it alone."}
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
		if size += i.Size(); baseCount+len(list) > mostMoved || baseSize+size > maxMoved {
			return httpError{http.StatusConflict, name + " is too much for weft to keep a copy of. Use a terminal for it."}
		}
		return nil
	})
	return info, list, size, err
}

// copyFilesIn collects regular files and subdirectories under name, skipping symlinks inside folders.
func copyFilesIn(root *os.Root, name string) (fs.FileInfo, []oneFile, []string, error) {
	info, err := root.Lstat(filepath.FromSlash(name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil, httpError{http.StatusNotFound, name + " does not exist any more."}
	} else if err != nil {
		return nil, nil, nil, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return nil, nil, nil, httpError{http.StatusConflict, name + " is not a normal file. weft leaves it alone."}
	}
	var list []oneFile
	var dirs []string
	size := int64(0)
	err = fs.WalkDir(root.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// Skip symlinks inside copied folders (including ones that escape the project root).
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(path.Base(p), ".git") {
				return httpError{http.StatusConflict, path.Dir(p) + " has a git history of its own. weft leaves it alone."}
			}
			if p != name {
				dirs = append(dirs, p)
			}
			return nil
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if !i.Mode().IsRegular() {
			return nil
		}
		list = append(list, oneFile{p, i.Mode().Perm()})
		if size += i.Size(); len(list) > mostMoved || size > maxMoved {
			return httpError{http.StatusConflict, name + " is too much for weft to keep a copy of. Use a terminal for it."}
		}
		return nil
	})
	return info, list, dirs, err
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
