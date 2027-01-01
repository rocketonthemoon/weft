package gitcli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"
)

// weft only looks, so it never takes git's lock, and git can't write down what it found out about the files. Then git reads
// each file that is as new as its list again, every time: after a checkout or a clone that is most of them. So weft looks with
// a copy of the list, in its own folder. There git may write, and also remembers which folders have nothing new, except on Windows.

// owns holds a lock for each such folder. git replaces the copy when it ends, so two at a time could put an old one back
// after a new one was made.
var owns sync.Map

// Own says where the copy is kept. "" is to look without one.
func (r *Repo) Own(dir string) { r.own = dir }

func stamp(name string) (fileStamp, bool) {
	i, err := os.Stat(name)
	if err != nil {
		return fileStamp{}, false
	}
	return fileStamp{i.Size(), i.ModTime().UnixNano()}, true
}

const ownWait = 5 * time.Second

type fileStamp struct{ size, time int64 }

// ownIndex brings the copy up to date and gives its name, "" if there can be none.
func (r *Repo) ownIndex() string {
	from := r.marks["index"]
	is, ok := stamp(from)
	if r.own == "" || !ok {
		return ""
	}
	name, note := filepath.Join(r.own, "index"), filepath.Join(r.own, "index.of")
	want := []byte(from + "\n" + strconv.FormatInt(is.size, 10) + " " + strconv.FormatInt(is.time, 10))
	if had, err := os.ReadFile(note); err == nil && string(had) == string(want) {
		if _, ok := stamp(name); ok {
			return name
		}
	}
	if os.MkdirAll(r.own, 0o700) != nil {
		return ""
	}
	_ = os.Remove(note)
	in, err := openShared(from)
	if err != nil {
		return ""
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil || info.Size() != is.size || info.ModTime().UnixNano() != is.time {
		return ""
	}
	out, err := os.Create(name + ".new")
	if err != nil {
		return ""
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err != nil || e != nil {
		return ""
	}
	// git compares the time of its list with that of each file, to know which it must read again. The copy keeps the time.
	if os.Chtimes(name+".new", info.ModTime(), info.ModTime()) != nil || os.Rename(name+".new", name) != nil || os.WriteFile(note, want, 0o600) != nil {
		return ""
	}
	return name
}

func (r *Repo) runStatus(ctx context.Context) ([]byte, error) {
	args := []string{"status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all"}
	if r.own == "" {
		return r.run(ctx, nil, args...)
	}
	l, _ := owns.LoadOrStore(r.own, make(chan struct{}, 1))
	turn := l.(chan struct{})
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-time.After(ownWait):
		return r.run(ctx, nil, args...)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if own := r.ownIndex(); own != "" {
		_ = os.Remove(own + ".lock") // of one that was cut off
		q := *r
		q.env = append(slices.Clone(r.env), "GIT_INDEX_FILE="+own)
		q.locks = true
		q.setCmdEnv(true)
		how := []string{"-c", "core.splitIndex=false", "-c", "status.showUntrackedFiles=all"}
		if runtime.GOOS != "windows" { // there the time of a folder can be late, and a new file in it would be missed
			how = append(how, "-c", "core.untrackedCache=true")
		}
		if out, err := q.run(ctx, nil, append(how, args...)...); err == nil || ctx.Err() != nil {
			return out, err
		}
		_ = os.Remove(own)
	}
	return r.run(ctx, nil, args...)
}

// Still tells whether the repository is where it was found.
func (r *Repo) Still() bool { return r.Dir != "" && exists(filepath.Join(r.Dir, ".git")) }

// Settings changes when the repository's own settings do.
func (r *Repo) Settings() string {
	is, _ := stamp(r.marks["config"])
	return strconv.FormatInt(is.size, 10) + " " + strconv.FormatInt(is.time, 10)
}
