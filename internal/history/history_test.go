package history

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/store"
)

type desk struct {
	testing.TB
	dir, keep string
	st        *store.Store
	id        int64
	b         *Book
}

func open(t testing.TB) *desk {
	d := &desk{TB: t, dir: filepath.Join(t.TempDir(), "repo", "web"), keep: filepath.Join(t.TempDir(), "h")}
	d.ok(os.MkdirAll(d.dir, 0o755))
	var err error
	d.st, err = store.Open(t.Context(), filepath.Join(t.TempDir(), "weft.db"))
	d.ok(err)
	t.Cleanup(func() { _ = d.st.Close() })
	p, err := d.st.OpenProject(t.Context(), d.dir)
	d.ok(err)
	d.id = p.ID
	d.again()
	return d
}

func (d *desk) again() {
	d.b = Open(d.st, d.id, d.dir, d.keep)
	d.b.join = 0 // tests save faster than people
}

func (d *desk) ok(err error) {
	d.Helper()
	if err != nil {
		d.Fatal(err)
	}
}

func (d *desk) put(name, text string) {
	d.Helper()
	d.ok(os.MkdirAll(filepath.Dir(filepath.Join(d.dir, name)), 0o755))
	d.ok(os.WriteFile(filepath.Join(d.dir, name), []byte(text), 0o644))
}

func (d *desk) is(name, want string) {
	d.Helper()
	b, err := os.ReadFile(filepath.Join(d.dir, name))
	if want == "" && errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || string(b) != want {
		d.Fatalf("%s holds %q, %v; want %q", name, b, err, want)
	}
}

func (d *desk) kept(text string) string {
	d.Helper()
	s, err := d.b.KeepBytes([]byte(text))
	d.ok(err)
	return s
}

func (d *desk) save(name, text string) int64 {
	d.Helper()
	id, _, err := d.b.Text(d.Context(), "save", "", name, Any, []byte(text))
	d.ok(err)
	return id
}

func TestVersions(t *testing.T) {
	d := open(t)
	d.put("a", "zero")
	d.save("a", "one")
	d.save("a", "two")
	d.put("a", "from outside")
	id := d.save("a", "three")
	if n := d.save("a", "three"); n != 0 {
		t.Fatal("the same again is not a change")
	}
	list, err := d.b.Versions(t.Context(), "a")
	d.ok(err)
	var got []string
	for _, v := range list {
		r, err := d.b.Read(v.Sum)
		d.ok(err)
		b, err := io.ReadAll(r)
		d.ok(err)
		_ = r.Close()
		got = append(got, v.What+" "+string(b))
	}
	if want := []string{"save three", "found from outside", "save two", "save one", "found zero"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	left, err := d.b.Undo(t.Context(), id)
	d.ok(err)
	d.is("a", "from outside")
	if len(left) != 0 {
		t.Fatal(left)
	}
	if left, err = d.b.Undo(t.Context(), id); err != nil || !slices.Equal(left, []string{"a"}) {
		t.Fatal(left, err)
	}
	d.ok(d.b.Bring(t.Context(), "a", d.kept("one")))
	d.is("a", "one")
	if _, _, err := d.b.Text(t.Context(), "save", "", "a", d.kept("old")[:24], []byte("x")); !errors.As(err, &Changed{}) {
		t.Fatal(err)
	}
	d.is("a", "one")
	if d.b.Size() == 0 {
		t.Fatal("it takes no room")
	}
	d.ok(d.b.Clear(t.Context()))
	if list, _ := d.b.Versions(t.Context(), "a"); len(list) != 0 || d.b.Size() != 0 {
		t.Fatal(list)
	}
}

func TestDeletedAndOutside(t *testing.T) {
	d := open(t)
	d.put("x/run.sh", "go")
	d.ok(os.Chmod(filepath.Join(d.dir, "x/run.sh"), 0o755))
	d.put("../api/a", "old")
	if From("web/", "web/x/run.sh") != "x/run.sh" || From("web/", "api/a") != "../api/a" || From("", "a/b") != "a/b" || From("a/b/", "c") != "../../c" {
		t.Fatal("wrong place")
	}
	if To("web/", "x") != "web/x" || To("a/b/", "../../c/d") != "c/d" {
		t.Fatal("wrong way back")
	}
	// Something else, like git, writes the second one.
	id, err := d.b.Do(t.Context(), "discard", "", []Edit{{Path: "x/run.sh", Was: Any}, {Path: "../api/a", Was: Any, To: Unknown}}, func() error {
		d.put("../api/a", "new")
		return nil
	})
	d.ok(err)
	d.is("x/run.sh", "")
	gone, err := d.b.Gone(t.Context())
	d.ok(err)
	if len(gone) != 1 || gone[0].Path != "x/run.sh" {
		t.Fatal(gone)
	}
	d.again()
	left, err := d.b.Undo(t.Context(), id)
	d.ok(err)
	d.is("x/run.sh", "go")
	d.is("../api/a", "old")
	if i, _ := os.Stat(filepath.Join(d.dir, "x/run.sh")); len(left) > 0 || runtime.GOOS != "windows" && i.Mode().Perm() != 0o755 {
		t.Fatal(left, i.Mode())
	}
	if gone, _ = d.b.Gone(t.Context()); len(gone) != 0 {
		t.Fatal(gone)
	}
	if _, err := d.b.Do(t.Context(), "save", "", []Edit{{Path: "x/../../y", Was: Any, To: d.kept("a")}}, nil); err == nil {
		t.Fatal("it left the project")
	}
}

// A file that can't be written: none of the others stays changed.
func TestAllOrNone(t *testing.T) {
	d := open(t)
	d.put("a", "a")
	d.put("c", "c")
	d.ok(os.Mkdir(filepath.Join(d.dir, "b"), 0o755))
	n := 0
	d.b.step = func(s string) {
		if s == "written" {
			if n++; n == 1 {
				d.put("c", "theirs") // someone writes it meanwhile
			}
		}
	}
	_, err := d.b.Do(t.Context(), "replace", "", []Edit{{Path: "a", Was: Any, To: d.kept("A")}, {Path: "new", To: d.kept("N")}, {Path: "c", Was: Any, To: d.kept("C")}}, nil)
	if !errors.As(err, &Changed{}) {
		t.Fatal(err)
	}
	d.is("a", "a")
	d.is("new", "")
	d.is("c", "theirs")
	if cut, err := d.b.CutOff(t.Context()); err != nil || len(cut) != 0 {
		t.Fatal(cut, err)
	}
	if v, _ := d.b.Versions(t.Context(), "a"); len(v) != 0 {
		t.Fatal(v)
	}
}

// A stop at every moment of a change to three files.
func TestCutOff(t *testing.T) {
	names := []string{"a", "b", "c"}
	for at := range 5 {
		for _, finish := range []bool{true, false} {
			d := open(t)
			var edits []Edit
			for _, n := range names {
				d.put(n, "old "+n)
				edits = append(edits, Edit{Path: n, Was: Any, To: d.kept("new " + n)})
			}
			n := 0
			func() {
				defer func() { _ = recover() }()
				d.b.step = func(string) {
					if n == at {
						panic("power cut")
					}
					n++
				}
				_, _ = d.b.Do(t.Context(), "replace", "", edits, nil)
			}()
			d.again()
			cut, err := d.b.CutOff(t.Context())
			d.ok(err)
			want := "old "
			if at == 0 || at >= 3 { // nothing or everything was written: there is nothing to ask
				if len(cut) != 0 {
					t.Fatal(at, cut)
				}
				if at >= 3 {
					want = "new "
				}
			} else {
				if len(cut) != 1 || len(cut[0].Done) != at || len(cut[0].Open) != 3-at {
					t.Fatal(at, cut)
				}
				d.ok(d.b.Settle(t.Context(), cut[0].ID, finish))
				if finish {
					want = "new "
				}
			}
			for _, n := range names {
				d.is(n, want+n)
			}
			if cut, err = d.b.CutOff(t.Context()); err != nil || len(cut) != 0 {
				t.Fatal(at, cut, err)
			}
		}
	}
}

func TestCutOffOutside(t *testing.T) {
	d := open(t)
	d.put("a", "mine")
	func() {
		defer func() { _ = recover() }()
		_, _ = d.b.Do(context.Background(), "discard", "", []Edit{{Path: "a", Was: Any, To: Unknown}}, func() error {
			d.put("a", "committed")
			panic("power cut")
		})
	}()
	d.again()
	if cut, err := d.b.CutOff(t.Context()); err != nil || len(cut) != 0 {
		t.Fatal(cut, err)
	}
	d.ok(d.b.Bring(t.Context(), "a", d.kept("mine"))) // it was kept
	if v, err := d.b.Versions(t.Context(), "a"); err != nil || len(v) != 3 || v[1].What != "discard" {
		t.Fatal(v, err)
	}
}

func TestDamagedVersion(t *testing.T) {
	d := open(t)
	d.put("a", "now")
	sum := d.kept(strings.Repeat("long text ", 100))
	b, err := os.ReadFile(d.b.file(sum))
	d.ok(err)
	d.ok(os.WriteFile(d.b.file(sum), b[:len(b)/2], 0o600))
	if err := d.b.Bring(t.Context(), "a", sum); !errors.Is(err, errDamaged) {
		t.Fatal(err)
	}
	d.is("a", "now")
	if _, err := d.b.Read("../../../etc/passwd"); err == nil {
		t.Fatal("that is no version")
	}
}
