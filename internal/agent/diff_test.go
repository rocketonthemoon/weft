package agent

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	d := Compare("a", "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "1\nTWO\n3\n4\n5\n6\n7\n8\n9\nten")
	if len(d.Hunks) != 2 || d.Plus != 2 || d.Minus != 1 {
		t.Fatalf("%+v", d)
	}
	h := d.Hunks[1]
	if h.OldLine != 7 || h.NewLine != 7 || h.Lines[len(h.Lines)-1] != (Line{"+", "ten"}) {
		t.Errorf("%+v", h)
	}
	if d := Compare("a", "same\n", "same\n"); len(d.Hunks) != 0 {
		t.Errorf("%+v", d)
	}
}

func TestMarkYours(t *testing.T) {
	for _, c := range []struct{ old, left, now, yours string }{
		{"1\n2\n3\n4\n5\n", "A\n2\n3\n4\nB\n", "A\n2\n3\n4\nB\n", "--"},    // nothing of the person
		{"1\n2\n3\n4\n5\n", "A\n2\n3\n4\nB\n", "A\n2\n3\n4\nmine\n", "-y"}, // over the agent's
		{"1\n2\n3\n4\n5\n", "A\n2\n3\n4\n5\n", "A\nmine\n3\n4\n5\n", "y"},  // right beside it: one place
		{"1\n2\n3\n4\n5\n", "A\n2\n3\n4\n5\n", "A\n2\n3\nmine\n5\n", "-y"}, // somewhere else
		{"1\n2\n3\n4\n5\n", "A\n2\n3\n4\n5\n", "A\n2\n3\n5\n", "-y"},       // a line that the person took out
	} {
		d := Compare("x", c.old, c.now)
		d.markYours(c.left, c.now)
		got := ""
		for _, h := range d.Hunks {
			got += map[bool]string{true: "y", false: "-"}[h.Yours]
		}
		if got != c.yours {
			t.Errorf("%q, %q, %q: %s", c.old, c.left, c.now, got)
		}
	}
}

// Rejecting every change one by one gives the old text; keeping every change one by one gives the new one.
func TestHunksOneByOne(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	text := func() string {
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString(string(rune('a' + r.IntN(4))))
			b.WriteString([]string{"\n", "\r\n", "\n"}[r.IntN(3)])
		}
		if r.IntN(3) == 0 {
			b.WriteString("end")
		}
		return b.String()
	}
	for range 3000 {
		old, now := text(), text()
		a, b := old, now
		for i := 0; a != b; i++ {
			d := Compare("x", a, b)
			if i > 40 || len(d.Hunks) == 0 {
				t.Fatalf("stuck between %q and %q", a, b)
			}
			n := r.IntN(len(d.Hunks))
			if r.IntN(2) == 0 {
				b = d.without(a, b, n)
			} else {
				a = d.with(a, n)
			}
		}
	}
}
