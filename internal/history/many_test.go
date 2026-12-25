package history

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// many puts files in folders, and says how each is to change: most get another text, some come, some go.
func many(d *desk, n int) (edits []Edit, before, after map[string]string) {
	before, after = map[string]string{}, map[string]string{}
	for i := range n {
		p := fmt.Sprintf("s%d/f%d", i%9, i)
		e := Edit{Path: p, Was: Any, To: d.kept(fmt.Sprintf("new %d", i))}
		after[p] = fmt.Sprintf("new %d", i)
		if i%11 == 3 { // it is new, some in a new folder
			if i%2 == 1 {
				delete(after, p)
				p = fmt.Sprintf("made%d/f%d", i%4, i)
				after[p] = fmt.Sprintf("new %d", i)
			}
			e.Path, e.Was = p, ""
		} else {
			before[p] = fmt.Sprintf("old %d", i)
			d.put(p, before[p])
			if i%13 == 5 {
				e.To = ""
				delete(after, p)
			}
		}
		edits = append(edits, e)
	}
	return edits, before, after
}

func (d *desk) holds(want map[string]string) {
	d.Helper()
	have := map[string]string{}
	d.ok(filepath.WalkDir(d.dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if l, _ := os.ReadDir(p); len(l) == 0 && p != d.dir {
				d.Errorf("%s is empty and still there", p)
			}
			return nil
		}
		text, err := os.ReadFile(p)
		rel, _ := filepath.Rel(d.dir, p)
		have[filepath.ToSlash(rel)] = string(text)
		return err
	}))
	for p, text := range want {
		if have[p] != text {
			d.Fatalf("%s: %q, want %q", p, have[p], text)
		}
	}
	if len(have) != len(want) {
		d.Fatalf("%d files, want %d", len(have), len(want))
	}
}

func TestManyAtOnce(t *testing.T) {
	d := open(t)
	edits, before, after := many(d, 500)
	id, err := d.b.Do(t.Context(), "replace", "", edits, nil)
	d.ok(err)
	d.holds(after)
	left, err := d.b.Undo(t.Context(), id)
	d.ok(err)
	if len(left) > 0 {
		t.Fatal(left)
	}
	d.holds(before)
}

// One of many can't be written, at any time: all the others are as they were.
func TestManyOrNone(t *testing.T) {
	for _, bad := range []int{0, 1, 77, 198, 199} {
		d := open(t)
		edits, before, _ := many(d, 200)
		path := edits[bad].Path
		var once sync.Once
		d.b.step = func(s string) {
			if s == "begun" {
				once.Do(func() { d.put(path, "theirs") }) // someone writes it meanwhile
			}
		}
		_, err := d.b.Do(t.Context(), "replace", "", edits, nil)
		if !errors.As(err, &Changed{}) {
			t.Fatal(bad, err)
		}
		before[path] = "theirs"
		d.holds(before)
		if cut, err := d.b.CutOff(t.Context()); err != nil || len(cut) != 0 {
			t.Fatal(bad, cut, err)
		}
	}
}

// Files that are one file under two names are written one after the other, and noticed as before.
func TestManyWithLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	sym := func(a, b string) error {
		rel, err := filepath.Rel(filepath.Dir(b), a)
		if err != nil {
			return err
		}
		return os.Symlink(rel, b)
	}
	for _, link := range []func(a, b string) error{sym, os.Link} {
		d := open(t)
		edits, before, _ := many(d, 40)
		var one string
		for p := range before {
			if one == "" || p < one {
				one = p
			}
		}
		d.ok(link(filepath.Join(d.dir, one), filepath.Join(d.dir, "other")))
		before["other"] = before[one]
		now, most := atomic.Int32{}, atomic.Int32{}
		d.b.step = func(string) { most.Store(max(most.Load(), now.Add(1))); now.Add(-1) }
		_, err := d.b.Do(t.Context(), "replace", "", append(edits, Edit{Path: "other", Was: Any, To: d.kept("by the other name")}), nil)
		if !errors.As(err, &Changed{}) || !strings.Contains(err.Error(), "other") && !strings.Contains(err.Error(), one) {
			t.Fatal(err)
		}
		if most.Load() != 1 {
			t.Fatal("they were written at the same time")
		}
		d.holds(before)
	}
}

func BenchmarkMany(b *testing.B) {
	for _, kind := range []string{"change", "make", "delete"} {
		b.Run(kind, func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				d := open(b)
				var edits []Edit
				for i := range 500 {
					p := fmt.Sprintf("s%d/f%d", i%20, i)
					e := Edit{Path: p, Was: Any}
					if kind != "make" {
						d.put(p, fmt.Sprint("old ", i))
					}
					if kind != "delete" {
						e.To = d.kept(fmt.Sprint("new ", i))
					}
					edits = append(edits, e)
				}
				b.StartTimer()
				if _, err := d.b.Do(b.Context(), "replace", "", edits, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
