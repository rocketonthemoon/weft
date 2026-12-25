package history

import (
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/store"
)

func (d *desk) texts(name string) (out []string) {
	d.Helper()
	list, err := d.b.Versions(d.Context(), name)
	d.ok(err)
	for _, v := range list {
		if v.Sum == "" {
			out = append(out, v.What)
			continue
		}
		r, err := d.b.Read(v.Sum)
		d.ok(err)
		b, err := io.ReadAll(r)
		d.ok(err)
		d.ok(r.Close())
		out = append(out, string(b))
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%q, want %q", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%q, want %q", got, want)
		}
	}
}

// Savings that follow at once are one version. What was there before them stays, and nothing else is joined.
func TestQuickSavesAreOneVersion(t *testing.T) {
	d := open(t)
	d.b.join = time.Minute
	d.put("a", "old")
	for _, s := range []string{"1", "2", "3"} {
		d.save("a", s)
	}
	same(t, d.texts("a"), "3", "old")
	d.save("a", "old") // back to where it was: this must not look as if nothing happened
	same(t, d.texts("a"), "old", "3", "old")

	d.save("a", "4")
	_, err := d.b.Do(t.Context(), "replace", "", []Edit{{Path: "a", Was: Any, To: d.kept("5")}}, nil)
	d.ok(err)
	d.save("a", "6")
	d.put("a", "outside")
	d.save("a", "7")
	d.save("b", "1")
	d.save("a", "8")
	same(t, d.texts("a"), "8", "outside", "6", "5", "4", "3", "old")

	d.b.join = time.Nanosecond
	time.Sleep(5 * time.Millisecond)
	d.save("a", "9")
	same(t, d.texts("a")[:2], "9", "8")
}

// The last versions stay. The contents of the others go, unless something names them or is about to.
func TestTrim(t *testing.T) {
	d := open(t)
	d.b.join = 0
	for i := range 6 {
		d.save("a", strconv.Itoa(i))
	}
	d.save("b", "1") // as an old one of a
	young := d.kept("young")
	cut, err := d.st.BeginOp(t.Context(), d.id, opOf("c", "", d.kept("cut")))
	d.ok(err)
	past := time.Now().AddDate(0, -2, 0)
	for _, s := range []string{"0", "1", "2", "3", "4", "5", "cut", "stale", "again"} {
		d.ok(os.Chtimes(d.b.file(d.kept(s)), past, past))
	}
	again := d.kept("again") // someone keeps it once more, and will name it
	d.ok(d.b.Trim(t.Context(), 3))
	same(t, d.texts("a"), "5", "4", "3", "2")
	same(t, d.texts("b"), "1")
	for text, want := range map[string]bool{"0": false, "1": true, "2": true, "5": true, "cut": true, "stale": false} {
		if d.b.has(SumOf([]byte(text))) != want {
			t.Errorf("%q is kept: %v", text, !want)
		}
	}
	if !d.b.has(young) || !d.b.has(again) {
		t.Error("what is new was deleted")
	}
	if _, ok, err := d.st.Op(t.Context(), d.id, cut); err != nil || !ok {
		t.Error("what was cut off is gone", err)
	}
	// A deleted file can still come back, however few stay.
	_, err = d.b.Do(t.Context(), "delete", "", []Edit{{Path: "a", Was: Any, To: ""}}, nil)
	d.ok(err)
	d.ok(d.b.Trim(t.Context(), 1))
	gone, err := d.b.Gone(t.Context())
	d.ok(err)
	if len(gone) != 1 {
		t.Fatal(gone)
	}
	d.ok(d.b.Bring(t.Context(), "a", gone[0].Before))
	d.is("a", "5")
}

// Contents that are kept while others are deleted are never lost.
func TestTrimWhileSaving(t *testing.T) {
	d := open(t)
	past := time.Now().AddDate(0, -2, 0)
	done := make(chan error)
	go func() {
		for range 60 {
			if err := d.b.Trim(t.Context(), 1); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for i := range 200 {
		text := strconv.Itoa(i % 3)
		_ = os.Chtimes(d.b.file(SumOf([]byte(text))), past, past) // it may be deleted at any time now
		d.save("a", text)
		d.is("a", text)
	}
	d.ok(<-done)
}

func TestVersionsFollowTheName(t *testing.T) {
	d := open(t)
	d.b.join = 0
	d.save("x/a", "1")
	d.save("x/a", "2")
	d.save("x/twin", "2")
	move := func(pairs ...string) {
		var in, out []Edit
		for i := 0; i < len(pairs); i += 2 {
			sum, err := d.b.Sum(pairs[i])
			d.ok(err)
			in = append(in, Edit{Path: pairs[i+1], To: sum})
			out = append(out, Edit{Path: pairs[i], Was: sum})
		}
		_, err := d.b.Do(t.Context(), "rename", "", append(in, out...), nil)
		d.ok(err)
	}
	move("x/a", "y/a", "x/twin", "y/twin")
	move("y/a", "b")
	d.save("b", "3")
	same(t, d.texts("b"), "3", "2", "2", "2", "1")
	same(t, d.texts("y/twin"), "2", "2") // not the history of the other one
	move("b", "x/a")                     // its old name again
	if got := d.texts("x/a"); got[0] != "3" {
		t.Fatal(got)
	}
}

func opOf(path, before, after string) store.Op {
	return store.Op{What: "save", Files: []store.OpFile{{Path: path, Before: before, After: after, Mode: 0o644}}}
}
