// Package history does what weft does to files of a project, and keeps what was in them before.
//
// Everything that weft writes goes through Do: it first keeps the old contents and notes what it is about to do, then
// writes, then closes the note. So whatever happens on the way, it can be finished or taken back, and every version
// that weft replaced can come back later. It works without git, and nothing is ever thrown away by itself.
package history

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
)

const (
	// Any means that the caller does not care what is in the file.
	Any = "*"
	// Unknown is what a file becomes when something else than weft writes it, such as git.
	Unknown = "?"
)

// Edit is one file that changes. Was and To name contents: "" is no file.
type Edit struct {
	Path string // seen from the project's folder, with /. It can start with ../ if the caller knows that this is right.
	Was  string // or the start of it, or Any
	To   string // from Keep, or Unknown
	Perm fs.FileMode
}

// Changed tells which file is not as the caller saw it.
type Changed struct{ Path string }

func (e Changed) Error() string { return e.Path + " changed in the meantime, so nothing was changed." }

func (e Changed) Unwrap() error { return safe.ErrChanged }

// Failed tells which file could not be written.
type Failed struct {
	Path string
	Err  error
}

func (e Failed) Error() string { return e.Path + ": " + e.Err.Error() }

func (e Failed) Unwrap() error { return e.Err }

// Book is the history of one project.
type Book struct {
	store   *store.Store
	project int64
	folder  string
	dir     string      // of the contents
	was     fs.FileInfo // the folder when it was opened
	mu      sync.Mutex
	step    func(string) // tests stop there
}

// Open opens the history of a project, kept in dir.
func Open(st *store.Store, project int64, folder, dir string) *Book {
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real // ../ must lead to the same place for everyone
	}
	was, err := os.Stat(folder)
	if err == nil {
		os.SameFile(was, was) // Windows looks only now which folder it is, not when it is asked later
	}
	return &Book{store: st, project: project, folder: folder, was: was, dir: dir, step: func(string) {}}
}

// at opens the folder that a path is in, and names the file there.
func (b *Book) at(p string) (*os.Root, string, error) {
	if err := b.Here(); err != nil {
		return nil, "", err
	}
	folder := b.folder
	for strings.HasPrefix(p, "../") {
		folder, p = filepath.Dir(folder), p[3:]
	}
	name := filepath.FromSlash(p)
	if !filepath.IsLocal(name) || name == "." {
		return nil, "", fmt.Errorf("%q is not a file of the project", p)
	}
	root, err := os.OpenRoot(folder)
	return root, name, err
}

// Sum names what is in a file now.
func (b *Book) Sum(p string) (string, error) {
	root, name, err := b.at(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	return safe.Sum(root, name)
}

// Keep keeps contents and names them.
func (b *Book) Keep(from io.Reader) (string, error) {
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return "", err
	}
	temp := filepath.Join(b.dir, "new-"+rand.Text())
	f, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(temp) }()
	h := sha256.New()
	z, _ := gzip.NewWriterLevel(f, gzip.BestSpeed)
	_, err = io.Copy(io.MultiWriter(h, z), from)
	err = errors.Join(err, z.Close())
	sum := hex.EncodeToString(h.Sum(nil))
	if err == nil && b.has(sum) {
		return sum, f.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(b.dir, sum[:2]), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(temp, b.file(sum)); err != nil && !b.has(sum) {
		return "", err
	}
	if d, err := os.Open(filepath.Join(b.dir, sum[:2])); err == nil {
		_ = d.Sync() // not everywhere
		_ = d.Close()
	}
	return sum, nil
}

// KeepBytes is Keep for what is in memory.
func (b *Book) KeepBytes(text []byte) (string, error) { return b.Keep(bytes.NewReader(text)) }

func (b *Book) file(sum string) string { return filepath.Join(b.dir, sum[:2], sum[2:]+".gz") }

func (b *Book) has(sum string) bool {
	i, err := os.Stat(b.file(sum))
	return err == nil && i.Size() > 0
}

// Read opens kept contents. Reading fails at the end if they are damaged.
func (b *Book) Read(sum string) (io.ReadCloser, error) {
	if len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
		return nil, fmt.Errorf("%q is not the name of a version", sum)
	}
	f, err := os.Open(b.file(sum))
	if err != nil {
		return nil, err
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		return nil, errDamaged
	}
	return &kept{from: z, file: f, sum: sum, h: sha256.New()}, nil
}

var errDamaged = errors.New("this version is damaged on the disk")

type kept struct {
	from io.Reader
	file *os.File
	sum  string
	h    interface {
		io.Writer
		Sum([]byte) []byte
	}
}

func (k *kept) Read(p []byte) (int, error) {
	n, err := k.from.Read(p)
	_, _ = k.h.Write(p[:n])
	if err == io.EOF {
		if hex.EncodeToString(k.h.Sum(nil)) != k.sum {
			err = errDamaged
		}
	} else if err != nil {
		err = errDamaged
	}
	return n, err
}

func (k *kept) Close() error { return k.file.Close() }

// Do changes files, all of them or none. what is the kind of change, who the agent that made it or "" for the person.
// Files that become Unknown are written by during, which may be nil. It returns 0 if nothing had to change.
func (b *Book) Do(ctx context.Context, what, who string, edits []Edit, during func() error) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.do(ctx, what, who, edits, during)
}

func (b *Book) do(ctx context.Context, what, who string, edits []Edit, during func() error) (int64, error) {
	ctx = context.WithoutCancel(ctx) // half of it is worse than all of it
	files := []store.OpFile{}
	perms := map[string]fs.FileMode{}
	for _, e := range edits {
		was, mode, err := b.copy(e.Path)
		if err != nil {
			return 0, Failed{e.Path, err}
		}
		if e.Was != Any && (e.Was == "") != (was == "") || e.Was != Any && !strings.HasPrefix(was, e.Was) {
			return 0, Changed{e.Path}
		}
		if e.To == was {
			continue
		}
		if perms[e.Path] = e.Perm; e.Perm == 0 {
			perms[e.Path] = 0o644
		}
		files = append(files, store.OpFile{Path: e.Path, Before: was, After: e.To, Mode: uint32(mode)})
	}
	if len(files) == 0 {
		return 0, nil
	}
	id, err := b.store.BeginOp(ctx, b.project, store.Op{What: what, Who: who, Files: files})
	if err != nil {
		return 0, err
	}
	b.step("begun")
	for i, f := range files {
		if f.After == Unknown {
			continue
		}
		if err := b.put(f.Path, f.Before, f.After, perms[f.Path]); err != nil {
			err = Failed{f.Path, err}
			if errors.Is(err, safe.ErrChanged) {
				err = Changed{f.Path}
			}
			return 0, errors.Join(err, b.back(ctx, id, files[:i+1]))
		}
		b.step("written")
	}
	if during != nil {
		err = during()
	}
	b.step("ended")
	return id, errors.Join(err, b.close(ctx, id, files))
}

// back takes back what was written before something went wrong. If that works too, nothing happened.
func (b *Book) back(ctx context.Context, id int64, files []store.OpFile) error {
	left := []store.OpFile{}
	for _, f := range files {
		if f.After == Unknown {
			continue
		}
		now, err := b.Sum(f.Path)
		if err == nil && now == f.Before {
			continue
		}
		if err == nil && now == f.After {
			err = b.put(f.Path, f.After, f.Before, fs.FileMode(f.Mode))
		}
		if err != nil {
			left = append(left, f)
		}
	}
	if len(left) > 0 {
		return nil // it stays open: the person decides, as after a crash
	}
	return b.store.EndOp(ctx, id, nil)
}

// close notes what became of the files.
func (b *Book) close(ctx context.Context, id int64, files []store.OpFile) error {
	out := []store.OpFile{}
	for _, f := range files {
		if f.After == Unknown {
			now, _, err := b.copy(f.Path)
			if err != nil {
				return err
			}
			if f.After = now; f.After == f.Before {
				continue
			}
		}
		out = append(out, f)
	}
	return b.store.EndOp(ctx, id, out)
}

// copy keeps what is in a file now, and tells its mode.
func (b *Book) copy(p string) (string, fs.FileMode, error) {
	root, name, err := b.at(p)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = root.Close() }()
	f, err := safe.Open(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0o644, nil
	} else if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	i, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	sum, err := b.Keep(f)
	return sum, i.Mode().Perm(), err
}

// put makes a file hold the contents to, if it still holds was.
func (b *Book) put(p, was, to string, perm fs.FileMode) error {
	root, name, err := b.at(p)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if to == "" {
		return safe.Remove(root, name, was)
	}
	from, err := b.Read(to)
	if err != nil {
		return err
	}
	defer func() { _ = from.Close() }()
	return safe.Write(root, name, from, was, perm)
}

// Text writes one file. was is what the person saw.
func (b *Book) Text(ctx context.Context, what, who, p, was string, text []byte) (id int64, sum string, err error) {
	if sum, err = b.KeepBytes(text); err != nil {
		return 0, "", err
	}
	id, err = b.Do(ctx, what, who, []Edit{{Path: p, Was: was, To: sum}}, nil)
	return id, sum, err
}

// Note keeps a text that was never in the file, such as what the person typed and did not save.
func (b *Book) Note(ctx context.Context, what, p string, text []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum, err := b.KeepBytes(text)
	if err != nil {
		return err
	}
	was, mode, err := b.copy(p)
	if err != nil || was == sum {
		return err
	}
	file := []store.OpFile{{Path: p, Before: was, After: sum, Mode: uint32(mode)}}
	id, err := b.store.BeginOp(ctx, b.project, store.Op{What: what, Files: file})
	if err != nil {
		return err
	}
	return b.store.EndOp(ctx, id, file)
}

// ErrGone means that the history does not know this any more.
var ErrGone = errors.New("the history does not have that any more")

// Undo takes back one thing that was done. Files that changed since are left alone and returned.
func (b *Book) Undo(ctx context.Context, id int64) (left []string, err error) {
	_, left, err = b.Turn(ctx, id)
	return left, err
}

// Turn is Undo that also gives the change it made, so that this can be taken back too.
func (b *Book) Turn(ctx context.Context, id int64) (back int64, left []string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.undo(ctx, id)
}

func (b *Book) undo(ctx context.Context, id int64) (int64, []string, error) {
	left := []string{}
	op, ok, err := b.store.Op(ctx, b.project, id)
	if err != nil {
		return 0, left, err
	} else if !ok || op.Open {
		return 0, left, ErrGone
	}
	var edits []Edit
	for _, f := range op.Files {
		if now, err := b.Sum(f.Path); err != nil || now != f.After {
			left = append(left, f.Path)
			continue
		}
		edits = append(edits, Edit{Path: f.Path, Was: f.After, To: f.Before, Perm: fs.FileMode(f.Mode)})
	}
	what := "undo"
	if op.What == "rename" { // so that nothing looks deleted
		what = op.What
	}
	back, err := b.do(ctx, what, "", edits, nil)
	return back, left, err
}

// Version is what a file held at some time.
type Version struct {
	Op    int64  `json:"op"` // that made it, or found it
	Sum   string `json:"sum"`
	What  string `json:"what"` // "found": it came from outside of weft
	Who   string `json:"who"`
	Made  int64  `json:"made"`
	Files int    `json:"files"` // that this changed together
}

// Versions lists what a file held, the last first.
func (b *Book) Versions(ctx context.Context, p string) ([]Version, error) {
	ops, err := b.store.OpsOf(ctx, b.project, p)
	if err != nil {
		return nil, err
	}
	list := []Version{}
	for _, o := range ops {
		f := o.Files[0]
		if n := len(list); f.Before != "" && f.Before != f.After && (n == 0 || list[n-1].Sum != f.Before) {
			list = append(list, Version{Op: o.ID, Sum: f.Before, What: "found", Made: o.Made, Files: 1})
		}
		n, err := b.store.OpFiles(ctx, o.ID)
		if err != nil {
			return nil, err
		}
		list = append(list, Version{Op: o.ID, Sum: f.After, What: o.What, Who: o.Who, Made: o.Made, Files: n})
	}
	slices.Reverse(list)
	return list, nil
}

// Bring makes a file hold an earlier version again. What it holds now is kept, too.
func (b *Book) Bring(ctx context.Context, p, sum string) error {
	r, err := b.Read(sum)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, r) // whole?
	if err = errors.Join(err, r.Close()); err != nil {
		return err
	}
	_, err = b.Do(ctx, "back", "", []Edit{{Path: p, Was: Any, To: sum}}, nil)
	return err
}

// Gone lists files that were deleted here and are still not there.
func (b *Book) Gone(ctx context.Context) ([]store.OpFile, error) {
	list, err := b.store.GoneFiles(ctx, b.project, 200)
	return slices.DeleteFunc(list, func(f store.OpFile) bool {
		now, err := b.Sum(f.Path)
		return err != nil || now != ""
	}), err
}

// Cut is something that was cut off with only a part of its files written.
type Cut struct {
	ID    int64    `json:"id"`
	What  string   `json:"what"`
	Who   string   `json:"who"`
	Made  int64    `json:"made"`
	Done  []string `json:"done"`
	Open  []string `json:"open"`  // still as before
	Other []string `json:"other"` // neither: written in part, or changed since
}

// CutOff looks at what was cut off by a crash. What turns out whole is settled at once; the person decides the rest.
func (b *Book) CutOff(ctx context.Context) ([]Cut, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ops, err := b.store.OpenOps(ctx, b.project)
	if err != nil {
		return nil, err
	}
	out := []Cut{}
	for _, o := range ops {
		c := Cut{ID: o.ID, What: o.What, Who: o.Who, Made: o.Made, Done: []string{}, Open: []string{}, Other: []string{}}
		outside := false
		for _, f := range o.Files {
			b.tidy(f.Path)
			now, err := b.Sum(f.Path)
			switch {
			case f.After == Unknown:
				outside = true
			case err != nil:
				c.Other = append(c.Other, f.Path)
			case now == f.After:
				c.Done = append(c.Done, f.Path)
			case now == f.Before:
				c.Open = append(c.Open, f.Path)
			default:
				c.Other = append(c.Other, f.Path)
			}
		}
		if outside || len(c.Open) == 0 && len(c.Other) == 0 || len(c.Done) == 0 && len(c.Other) == 0 {
			if err := b.close(ctx, o.ID, b.happened(o.Files)); err != nil {
				return out, err
			}
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// happened leaves out the files that are still as before.
func (b *Book) happened(files []store.OpFile) []store.OpFile {
	return slices.DeleteFunc(slices.Clone(files), func(f store.OpFile) bool {
		now, err := b.Sum(f.Path)
		return err == nil && now == f.Before
	})
}

func (b *Book) tidy(p string) {
	if root, name, err := b.at(p); err == nil {
		safe.Tidy(root, filepath.Dir(name))
		_ = root.Close()
	}
}

// Settle finishes what was cut off, or takes it back. What the files hold now is kept in any case.
func (b *Book) Settle(ctx context.Context, id int64, finish bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	op, ok, err := b.store.Op(ctx, b.project, id)
	if err != nil {
		return err
	} else if !ok || !op.Open {
		return ErrGone
	}
	var edits []Edit
	for _, f := range op.Files {
		to := f.Before
		if finish {
			to = f.After
		}
		if to != Unknown {
			edits = append(edits, Edit{Path: f.Path, Was: Any, To: to, Perm: fs.FileMode(f.Mode)})
		}
	}
	what := "undo"
	if finish {
		what = op.What
	}
	if _, err := b.do(ctx, what, op.Who, edits, nil); err != nil {
		return err
	}
	return b.store.EndOp(ctx, id, nil) // the new one tells it all
}

// Size counts the bytes on the disk.
func (b *Book) Size() (n int64) {
	_ = filepath.WalkDir(b.dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// Clear forgets everything. Only the person asks for this.
func (b *Book) Clear(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.store.ClearHistory(ctx, b.project); err != nil {
		return err
	}
	return os.RemoveAll(b.dir)
}

// From tells the path of a file, seen from the project, that is known in a repository around it. prefix is where the
// project is in there, as git tells it: "" or "web/".
func From(prefix, p string) string {
	if rest, ok := strings.CutPrefix(p, prefix); ok {
		return rest
	}
	return strings.Repeat("../", strings.Count(prefix, "/")) + path.Clean(p)
}

// To is From the other way.
func To(prefix, p string) string {
	if strings.HasPrefix(p, "../") {
		return strings.ReplaceAll(p, "../", "")
	}
	return prefix + p
}
