// Package history does what weft does to files of a project, and keeps what was in them before.
//
// Everything that weft writes goes through Do: it first keeps the old contents and notes what it is about to do, then
// writes, then closes the note. So whatever happens on the way, it can be finished or taken back, and every version
// that weft replaced can come back later. It works without git. Of each file the last versions stay, see Trim.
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
	"sync/atomic"
	"time"

	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
)

const (
	// Any means that the caller does not care what is in the file.
	Any = "*"
	// Unknown is what a file becomes when something else than weft writes it, such as git.
	Unknown = "?"

	inMemory = 1 << 20 // larger files are kept without being in memory
)

// Edit is one file that changes. Was and To name contents: "" is no file.
type Edit struct {
	Path string // seen from the project's folder, with /. It can start with ../ if the caller knows that this is right.
	Was  string // or the start of it, or Any
	To   string // from Keep, or Unknown
	Perm fs.FileMode
	// Data, if non-nil, holds the bytes for To so Do writes them directly without reading back from disk.
	Data []byte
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
	store    *store.Store
	project  int64
	folder   string
	dir      string      // of the contents
	was      fs.FileInfo // the folder when it was opened
	mu       sync.Mutex
	keeping  sync.RWMutex  // Trim deletes no contents that are being kept right now
	join     time.Duration // savings that follow within this time are one entry
	step     func(string)  // tests stop there
	madeDirs sync.Map      // shard dirs already created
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
	return &Book{store: st, project: project, folder: folder, was: was, dir: dir, join: 10 * time.Second, step: func(string) {}}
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

// packers and unpackers are reused: each gzip writer/reader allocates large internal state.
var (
	packers   = sync.Pool{New: func() any { z, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return z }}
	unpackers = sync.Pool{}
	copyBufs  = sync.Pool{New: func() any { b := make([]byte, 32<<10); return &b }}
)

func (b *Book) ensureDir(dir string) error {
	if _, ok := b.madeDirs.Load(dir); ok {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b.madeDirs.Store(dir, true)
	return nil
}

func syncPath(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync() // not everywhere
		_ = d.Close()
	}
}

func (b *Book) syncDirs(dirs map[string]struct{}) {
	if len(dirs) == 0 {
		return
	}
	if len(dirs) == 1 {
		for d := range dirs {
			syncPath(d)
		}
		return
	}
	list := make([]string, 0, len(dirs))
	for d := range dirs {
		list = append(list, d)
	}
	each(len(list), workers(len(list)), func(i int) bool {
		syncPath(list[i])
		return true
	})
}

// Keep keeps contents and names them.
func (b *Book) Keep(from io.Reader) (string, error) {
	sum, _, err := b.keepStream(from, true)
	return sum, err
}

func (b *Book) keepStream(from io.Reader, syncDir bool) (string, string, error) {
	return b.keep(from, nil, "", syncDir)
}

func (b *Book) keepBytes(text []byte, knownSum string, syncDir bool) (string, string, error) {
	if knownSum == "" {
		knownSum = SumOf(text)
	}
	if b.still(knownSum) {
		return knownSum, "", nil
	}
	return b.keep(nil, text, knownSum, syncDir)
}

func (b *Book) keep(from io.Reader, data []byte, knownSum string, syncDir bool) (string, string, error) {
	b.keeping.RLock()
	defer b.keeping.RUnlock()
	if err := b.ensureDir(b.dir); err != nil {
		return "", "", err
	}
	temp := filepath.Join(b.dir, "new-"+rand.Text())
	f, err := os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrNotExist) {
		b.madeDirs.Delete(b.dir)
		if err = b.ensureDir(b.dir); err == nil {
			f, err = os.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		}
	}
	if err != nil {
		return "", "", err
	}
	moved := false
	defer func() {
		if !moved {
			_ = os.Remove(temp)
		}
	}()
	z := packers.Get().(*gzip.Writer)
	defer packers.Put(z)
	z.Reset(f)
	var sum string
	if data != nil {
		_, err = z.Write(data)
		sum = knownSum
	} else {
		h := sha256.New()
		buf := copyBufs.Get().(*[]byte)
		_, err = io.CopyBuffer(io.MultiWriter(h, z), from, *buf)
		copyBufs.Put(buf)
		sum = hex.EncodeToString(h.Sum(nil))
	}
	err = errors.Join(err, z.Close())
	if err == nil && b.again(sum) {
		return sum, "", f.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", "", err
	}
	shard := filepath.Join(b.dir, sum[:2])
	if err := b.ensureDir(shard); err != nil {
		return "", "", err
	}
	target := b.file(sum)
	err = os.Rename(temp, target)
	if errors.Is(err, fs.ErrNotExist) {
		b.madeDirs.Delete(shard)
		if err = b.ensureDir(shard); err == nil {
			err = os.Rename(temp, target)
		}
	}
	if moved = err == nil; !moved && !b.has(sum) {
		return "", "", err
	}
	if syncDir {
		syncPath(shard)
		return sum, "", nil
	}
	return sum, shard, nil
}

// KeepBytes is Keep for what is in memory.
func (b *Book) KeepBytes(text []byte) (string, error) {
	sum, _, err := b.keepBytes(text, "", true)
	return sum, err
}

// KeepAll is KeepBytes for many, syncing each touched shard directory once.
func (b *Book) KeepAll(texts []string) ([]string, error) {
	sums, errs := make([]string, len(texts)), make([]error, len(texts))
	shards := make([]string, len(texts))
	each(len(texts), workers(len(texts)), func(i int) bool {
		sums[i], shards[i], errs[i] = b.keepBytes([]byte(texts[i]), "", false)
		return errs[i] == nil
	})
	err := errors.Join(errs...)
	if err != nil {
		return sums, err
	}
	dirs := map[string]struct{}{}
	for _, s := range shards {
		if s != "" {
			dirs[s] = struct{}{}
		}
	}
	b.syncDirs(dirs)
	return sums, nil
}

// KeepAllBytes is KeepAll for byte slices without string copies.
func (b *Book) KeepAllBytes(texts [][]byte) ([]string, error) {
	sums, errs := make([]string, len(texts)), make([]error, len(texts))
	shards := make([]string, len(texts))
	each(len(texts), workers(len(texts)), func(i int) bool {
		sums[i], shards[i], errs[i] = b.keepBytes(texts[i], "", false)
		return errs[i] == nil
	})
	err := errors.Join(errs...)
	if err != nil {
		return sums, err
	}
	dirs := map[string]struct{}{}
	for _, s := range shards {
		if s != "" {
			dirs[s] = struct{}{}
		}
	}
	b.syncDirs(dirs)
	return sums, nil
}

// SumOf names contents, without keeping them.
func SumOf(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

func (b *Book) file(sum string) string { return filepath.Join(b.dir, sum[:2], sum[2:]+".gz") }

func (b *Book) has(sum string) bool {
	i, err := os.Stat(b.file(sum))
	return err == nil && i.Size() > 0
}

// again tells whether contents are kept already. They count as new then, as someone is about to name them.
func (b *Book) again(sum string) bool {
	now := time.Now()
	return b.has(sum) && os.Chtimes(b.file(sum), now, now) == nil
}

func (b *Book) still(sum string) bool {
	b.keeping.RLock()
	defer b.keeping.RUnlock()
	return b.again(sum)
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
	var z *gzip.Reader
	if v := unpackers.Get(); v != nil {
		z = v.(*gzip.Reader)
		err = z.Reset(f)
	} else {
		z, err = gzip.NewReader(f)
	}
	if err != nil {
		_ = f.Close()
		return nil, errDamaged
	}
	return &kept{from: z, file: f, sum: sum, h: sha256.New()}, nil
}

var errDamaged = errors.New("this version is damaged on the disk")

type kept struct {
	from *gzip.Reader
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

func (k *kept) Close() error {
	var err error
	if k.from != nil {
		err = k.from.Close()
		unpackers.Put(k.from)
		k.from = nil
	}
	return errors.Join(err, k.file.Close())
}

// Do changes files, all of them or none. what is the kind of change, who the agent that made it or "" for the person.
// Files that become Unknown are written by during, which may be nil. It returns 0 if nothing had to change.
func (b *Book) Do(ctx context.Context, what, who string, edits []Edit, during func() error) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.do(ctx, what, who, edits, during)
}

type bookBatch struct {
	b        *Book
	mu       sync.Mutex
	roots    map[string]*os.Root
	realDirs map[string]string
}

func (b *Book) newBatch() (*bookBatch, error) {
	if err := b.Here(); err != nil {
		return nil, err
	}
	return &bookBatch{b: b, roots: map[string]*os.Root{}, realDirs: map[string]string{}}, nil
}

func (bb *bookBatch) close() {
	for _, r := range bb.roots {
		_ = r.Close()
	}
}

func (bb *bookBatch) at(p string) (*os.Root, string, error) {
	folder := bb.b.folder
	for strings.HasPrefix(p, "../") {
		folder, p = filepath.Dir(folder), p[3:]
	}
	name := filepath.FromSlash(p)
	if !filepath.IsLocal(name) || name == "." {
		return nil, "", fmt.Errorf("%q is not a file of the project", p)
	}
	bb.mu.Lock()
	root, ok := bb.roots[folder]
	if !ok {
		var err error
		root, err = os.OpenRoot(folder)
		if err != nil {
			bb.mu.Unlock()
			return nil, "", err
		}
		bb.roots[folder] = root
	}
	bb.mu.Unlock()
	return root, name, nil
}

func (bb *bookBatch) placeOf(root *os.Root, name string) string {
	full := filepath.Join(root.Name(), name)
	if i, err := root.Lstat(name); err == nil && i.Mode()&fs.ModeSymlink != 0 {
		return strings.ToLower(whole(full))
	}
	dir := filepath.Dir(full)
	bb.mu.Lock()
	realDir, ok := bb.realDirs[dir]
	bb.mu.Unlock()
	if !ok {
		realDir = whole(dir)
		bb.mu.Lock()
		bb.realDirs[dir] = realDir
		bb.mu.Unlock()
	}
	return strings.ToLower(filepath.Join(realDir, filepath.Base(full)))
}

func (b *Book) do(ctx context.Context, what, who string, edits []Edit, during func() error) (int64, error) {
	ctx = context.WithoutCancel(ctx) // half of it is worse than all of it
	if len(edits) == 0 {
		return 0, nil
	}
	bb, err := b.newBatch()
	if err != nil {
		return 0, Failed{edits[0].Path, err}
	}
	defer bb.close()
	found := make([]found, len(edits))
	shards := make([]string, len(edits))
	each(len(edits), workers(len(edits)), func(i int) bool {
		found[i], shards[i] = b.findWith(bb, edits[i].Path, false)
		return found[i].err == nil
	})
	shardDirs := map[string]struct{}{}
	files := []store.OpFile{}
	var dataList [][]byte
	perms := map[string]fs.FileMode{}
	alone := false // one after the other: they share a file, or something else than its name leads there
	places := map[string]bool{}
	for i, e := range edits {
		was, mode, err := found[i].sum, found[i].mode, found[i].err
		if err != nil {
			return 0, Failed{e.Path, err}
		}
		if shards[i] != "" {
			shardDirs[shards[i]] = struct{}{}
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
		dataList = append(dataList, e.Data)
		alone = alone || found[i].linked || places[found[i].place]
		places[found[i].place] = true
	}
	if len(files) == 0 {
		b.syncDirs(shardDirs)
		return 0, nil
	}
	// Ensure all kept old blobs and their shard directories are durable before recording the op.
	b.syncDirs(shardDirs)
	id, err := b.store.BeginOp(ctx, b.project, store.Op{What: what, Who: who, Files: files})
	if err != nil {
		return 0, err
	}
	b.step("begun")
	tried := make([]bool, len(files))
	failed := make([]error, len(files))
	type rootDir struct {
		root *os.Root
		dir  string
	}
	writtenDirs := make([]rootDir, len(files))
	write := func(i int) bool {
		f := files[i]
		if f.After == Unknown {
			return true
		}
		tried[i] = true
		root, dir, err := b.putWith(bb, f.Path, f.Before, f.After, perms[f.Path], dataList[i], false)
		if err != nil {
			failed[i] = Failed{f.Path, err}
			if errors.Is(err, safe.ErrChanged) {
				failed[i] = Changed{f.Path}
			}
			return false
		}
		writtenDirs[i] = rootDir{root, dir}
		b.step("written")
		return true
	}
	// Files are written side by side. What is deleted keeps its turn, as a folder may go with it that the next one needs.
	for from, ok := 0, true; ok && from < len(files); {
		to := from + 1
		for files[from].After != "" && to < len(files) && files[to].After != "" {
			to++
		}
		n := workers(to - from)
		if alone {
			n = 1
		}
		ok = each(to-from, n, func(i int) bool { return write(from + i) })
		from = to
	}
	// Flush every unique parent directory once before settling or closing the op.
	seenDirs := map[rootDir]struct{}{}
	var toFlush []rootDir
	for _, rd := range writtenDirs {
		if rd.root != nil && rd.dir != "" {
			if _, ok := seenDirs[rd]; !ok {
				seenDirs[rd] = struct{}{}
				toFlush = append(toFlush, rd)
			}
		}
	}
	if len(toFlush) > 0 {
		each(len(toFlush), workers(len(toFlush)), func(i int) bool {
			safe.FlushDir(toFlush[i].root, toFlush[i].dir)
			return true
		})
	}
	if i := slices.IndexFunc(failed, func(err error) bool { return err != nil }); i >= 0 {
		back := []store.OpFile{}
		for j, f := range files {
			if tried[j] {
				back = append(back, f)
			}
		}
		return 0, errors.Join(failed[i], b.back(ctx, id, back))
	}
	if during != nil {
		err = during()
	}
	b.step("ended")
	return id, errors.Join(err, b.close(ctx, id, files))
}

// workers is how many work at the same time on n files. Most of the time goes into waiting for the disk.
func workers(n int) int {
	if n < 8 {
		return 1
	}
	return 8
}

// each does something n times, by so many workers. Once one says no, nothing new is begun; what has begun is finished.
func each(n, workers int, do func(i int) bool) bool {
	if workers == 1 {
		for i := range n {
			if !do(i) {
				return false
			}
		}
		return true
	}
	var next atomic.Int64
	var no atomic.Bool
	var all sync.WaitGroup
	for range workers {
		all.Go(func() {
			for !no.Load() {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if !do(i) {
					no.Store(true)
				}
			}
		})
	}
	all.Wait()
	return !no.Load()
}

// found is what do has to know about a file before it changes it.
type found struct {
	sum    string
	mode   fs.FileMode
	place  string // the file that the name stands for, the same for every name of it
	linked bool   // it has more names on the disk
	err    error
}

// whole follows the links in a path. What is not there yet stands in the folder that is.
func whole(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	dir := filepath.Dir(p)
	if dir == p {
		return p
	}
	return filepath.Join(whole(dir), filepath.Base(p))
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
	f := b.find(p)
	return f.sum, f.mode, f.err
}

// find keeps what is in a file now, and tells all about it.
func (b *Book) find(p string) found {
	f, _ := b.findWith(nil, p, true)
	return f
}

func (b *Book) findWith(bb *bookBatch, p string, syncDir bool) (found, string) {
	var (
		root  *os.Root
		name  string
		err   error
		place string
	)
	if bb != nil {
		root, name, err = bb.at(p)
	} else {
		root, name, err = b.at(p)
		if err == nil {
			defer func() { _ = root.Close() }()
		}
	}
	if err != nil {
		return found{err: err}, ""
	}
	if bb != nil {
		place = bb.placeOf(root, name)
	} else {
		place = strings.ToLower(whole(filepath.Join(root.Name(), name)))
	}
	f, err := safe.Open(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return found{mode: 0o644, place: place}, ""
	} else if err != nil {
		return found{err: err}, ""
	}
	defer func() { _ = f.Close() }()
	i, err := f.Stat()
	if err != nil {
		return found{err: err}, ""
	}
	out := found{mode: i.Mode().Perm(), place: place, linked: safe.Linked(i)}
	var shard string
	if i.Size() > inMemory {
		out.sum, shard, out.err = b.keepStream(f, syncDir)
		return out, shard
	}
	text, err := io.ReadAll(f)
	if err != nil {
		return found{err: err}, ""
	}
	out.sum, shard, out.err = b.keepBytes(text, "", syncDir) // often it is kept already, and then nothing is written
	return out, shard
}

// put makes a file hold the contents to, if it still holds was.
func (b *Book) put(p, was, to string, perm fs.FileMode) error {
	_, _, err := b.putWith(nil, p, was, to, perm, nil, true)
	return err
}

func (b *Book) putWith(bb *bookBatch, p, was, to string, perm fs.FileMode, data []byte, syncDir bool) (*os.Root, string, error) {
	var (
		root *os.Root
		name string
		err  error
	)
	if bb != nil {
		root, name, err = bb.at(p)
	} else {
		root, name, err = b.at(p)
		if err == nil {
			defer func() { _ = root.Close() }()
		}
	}
	if err != nil {
		return nil, "", err
	}
	if to == "" {
		return root, "", safe.Remove(root, name, was)
	}
	var from io.Reader
	if data != nil {
		from = bytes.NewReader(data)
	} else {
		rc, err := b.Read(to)
		if err != nil {
			return nil, "", err
		}
		defer func() { _ = rc.Close() }()
		from = rc
	}
	if syncDir {
		return root, "", safe.Write(root, name, from, was, perm)
	}
	dir, err := safe.WriteBatch(root, name, from, was, perm)
	return root, dir, err
}

// Text writes one file. was is what the person saw.
func (b *Book) Text(ctx context.Context, what, who, p, was string, text []byte) (id int64, sum string, err error) {
	if sum, err = b.KeepBytes(text); err != nil {
		return 0, "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id, err = b.do(ctx, what, who, []Edit{{Path: p, Was: was, To: sum, Data: text}}, nil)
	if err == nil && id != 0 && what == "save" && who == "" && b.join > 0 {
		_ = b.store.JoinSave(context.WithoutCancel(ctx), b.project, id, p, b.join) // if not, there are two entries
	}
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
		now, err := b.Sum(f.Path)
		if err != nil && len(op.Files) == 1 && !errors.Is(err, safe.ErrNotFile) {
			return 0, left, Failed{f.Path, err} // it can't be read now, which does not mean that it is another one
		}
		if err != nil || now != f.After {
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

// Versions lists what a file held, the last first. What it held under an earlier name is there too.
func (b *Book) Versions(ctx context.Context, p string) ([]Version, error) {
	ops, err := b.store.OpsOf(ctx, b.project, p)
	if err != nil {
		return nil, err
	}
	for seen := map[int64]bool{}; len(ops) > 0 && ops[0].What == "rename" && ops[0].Files[0].Before == "" && !seen[ops[0].ID]; {
		first := ops[0]
		seen[first.ID] = true
		old, err := b.before(ctx, first)
		if err != nil {
			return nil, err
		}
		ops = append(old, ops...)
	}
	list := []Version{}
	for _, o := range ops {
		f := o.Files[0]
		if n := len(list); f.Before != "" && f.Before != f.After && (n == 0 || list[n-1].Sum != f.Before) {
			list = append(list, Version{Op: o.ID, Sum: f.Before, What: "found", Made: o.Made, Files: 1})
		}
		list = append(list, Version{Op: o.ID, Sum: f.After, What: o.What, Who: o.Who, Made: o.Made, Files: o.Count})
	}
	slices.Reverse(list)
	return list, nil
}

// before lists what was done to a file until it got its name with op.
func (b *Book) before(ctx context.Context, op store.Op) ([]store.Op, error) {
	all, ok, err := b.store.Op(ctx, b.project, op.ID)
	if err != nil || !ok {
		return nil, err
	}
	name, was := op.Files[0], ""
	for _, f := range all.Files { // of several with the same contents, the one that had the same name in another folder
		if f.After == "" && f.Before == name.After && (was == "" || path.Base(f.Path) == path.Base(name.Path)) {
			was = f.Path
		}
	}
	if was == "" {
		return nil, nil
	}
	list, err := b.store.OpsOf(ctx, b.project, was)
	return slices.DeleteFunc(list, func(o store.Op) bool { return o.ID >= op.ID }), err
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

// Trim keeps the last versions of each file, as many as most, and deletes contents that nothing names any more.
func (b *Book) Trim(ctx context.Context, most int) error {
	b.mu.Lock()
	named, err := b.store.TrimHistory(ctx, b.project, max(1, most))
	b.mu.Unlock()
	if err != nil {
		return err
	}
	// What is new may not be named yet, and whoever keeps the same contents again makes them new. A month, as a damaged
	// database is replaced by an older copy, which does not name what came after it.
	old := time.Now().AddDate(0, -1, 0)
	return filepath.WalkDir(b.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		sum := strings.TrimSuffix(filepath.Base(filepath.Dir(p))+d.Name(), ".gz")
		if d.IsDir() || len(sum) != 64 || named[sum] || p != b.file(sum) {
			return ctx.Err()
		}
		b.keeping.Lock()
		defer b.keeping.Unlock()
		if i, err := os.Stat(p); err == nil && i.ModTime().Before(old) {
			return os.Remove(p)
		}
		return nil
	})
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
	b.madeDirs.Clear()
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
