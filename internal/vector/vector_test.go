package vector

import (
	"math"
	"strings"
	"testing"
)

// The same fixture the editor's boolean tests use: a rect 60..220 and a circle centred at (220,220), r 80.
func fixture() (rect, circle []Subpath) {
	return RectPath(60, 60, 160, 160, 0, 0), Ellipse(220, 220, 80, 80)
}

func TestBooleanFills(t *testing.T) {
	aOnly, bOnly, both, none := Vec2{80, 80}, Vec2{270, 240}, Vec2{200, 200}, Vec2{300, 80}
	cases := []struct {
		op                      Op
		aOnly, bOnly, both, out bool
	}{
		{Union, true, true, true, false},
		{Subtract, true, false, false, false},
		{Intersect, false, false, true, false},
		{Difference, true, true, false, false},
	}
	for _, c := range cases {
		r, ci := fixture()
		res := Boolean(r, ci, c.op)
		if len(res) == 0 {
			t.Fatalf("%s: empty result", c.op)
		}
		// Round-trip through path syntax, as the stored layer does.
		res = ParsePathD(SerializePath(res))
		got := []bool{Contains(res, aOnly), Contains(res, bOnly), Contains(res, both), Contains(res, none)}
		want := []bool{c.aOnly, c.bOnly, c.both, c.out}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: point %d inside=%v, want %v (d=%s)", c.op, i, got[i], want[i], SerializePath(res))
			}
		}
	}
}

func TestBooleanManyOrderAndDisjoint(t *testing.T) {
	a := RectPath(0, 0, 100, 100, 0, 0)
	b := RectPath(50, 0, 100, 100, 0, 0)
	c := RectPath(300, 300, 10, 10, 0, 0)
	u := BooleanMany([][]Subpath{a, b, c}, Union)
	if len(u) != 2 {
		t.Fatalf("union of overlapping pair + far square: want 2 loops, got %d: %s", len(u), SerializePath(u))
	}
	bb, _ := Bounds(u)
	if bb.MinX != 0 || bb.MaxX != 310 {
		t.Fatalf("bounds %+v", bb)
	}
	s := BooleanMany([][]Subpath{a, b}, Subtract)
	sb, _ := Bounds(s)
	if sb.MinX != 0 || sb.MaxX != 50 {
		t.Fatalf("a − b should keep x 0..50, got %+v (%s)", sb, SerializePath(s))
	}
	if r := Boolean(a, c, Intersect); len(r) != 0 {
		t.Fatalf("disjoint intersect should be empty, got %s", SerializePath(r))
	}
}

func TestParseSerialize(t *testing.T) {
	d := "M10 10 h 20 v20 H10 Z m 40 0 c 0 -5 10 -5 10 0 s 10 5 10 0 q 5 5 10 0 t 10 0 a 5 5 0 0 1 10 0"
	subs := ParsePathD(d)
	if len(subs) != 2 || !subs[0].Closed || subs[1].Closed {
		t.Fatalf("parsed %+v", subs)
	}
	if got := SerializePath(subs[:1]); got != "M 10 10 L 30 10 L 30 30 L 10 30 Z" {
		t.Fatalf("serialize: %s", got)
	}
	out := SerializePath(subs)
	if !strings.Contains(out, " C ") || strings.Contains(out, "-0 ") {
		t.Fatalf("curves lost or -0 printed: %s", out)
	}
	if again := SerializePath(ParsePathD(out)); again != out {
		t.Fatalf("not stable:\n%s\n%s", out, again)
	}
	b, ok := Bounds(Ellipse(50, 50, 40, 20))
	if !ok || Round2(b.MinX) != 10 || Round2(b.MaxY) != 70 {
		t.Fatalf("ellipse bounds %+v", b)
	}
	f := Fit(RectPath(5, 7, 10, 0.2, 0, 0))
	if f.OffsetX != 5 || f.OffsetY != 7 || f.W != 10 || f.H != 1 || f.ViewBox != "0 0 10 1" {
		t.Fatalf("fit %+v", f)
	}
	if p := Polygon("0,0 10,0 10,10", true); len(p) != 1 || len(p[0].Points) != 3 {
		t.Fatalf("polygon %+v", p)
	}
}

func TestPointEditing(t *testing.T) {
	// Inserting a point keeps the curve: the bounds of a circle don't move.
	c := Ellipse(50, 50, 40, 40)
	before, _ := Bounds(c)
	at := InsertPoint(&c[0], 1, 0.5)
	after, _ := Bounds(c)
	if at != 2 || len(c[0].Points) != 5 || Round2(before.MaxX) != Round2(after.MaxX) || Round2(before.MaxY) != Round2(after.MaxY) {
		t.Fatalf("insert at %d changed the circle: %+v → %+v", at, before, after)
	}
	if m := PointMode(c[0].Points[2]); m != ModeMirrored {
		t.Fatalf("a point inserted on a circle is smooth, got %s", m)
	}
	// Straight corner → mirrored gets handles along its neighbours; back to straight drops them.
	sq := RectPath(0, 0, 100, 100, 0, 0)[0]
	prev, next := Neighbours(sq, 1)
	p := SetPointMode(sq.Points[1], ModeMirrored, prev, next)
	if PointMode(p) != ModeMirrored || math.Abs(p.OutDx+p.InDx) > 1e-9 || p.OutDy <= 0 {
		t.Fatalf("mirrored corner %+v", p)
	}
	if q := SetPointMode(p, ModeStraight, prev, next); PointMode(q) != ModeStraight {
		t.Fatalf("straight %+v", q)
	}
	// Asymmetric keeps lengths, lines the handles up.
	a := SetPointMode(Anchor{InDx: 0, InDy: 5, OutDx: 20, OutDy: 0}, ModeAsymmetric, nil, nil)
	if PointMode(a) != ModeAsymmetric || Round2(math.Hypot(a.InDx, a.InDy)) != 5 {
		t.Fatalf("asymmetric %+v", a)
	}
	if s, seg, tt, d, ok := ClosestSegment([]Subpath{sq}, Vec2{50, -3}); !ok || s != 0 || seg != 0 || Round2(tt) != 0.5 || Round2(d) != 3 {
		t.Fatalf("closest %v %v %v %v", s, seg, tt, d)
	}
}
