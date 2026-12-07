package vector

import "math"

// Point modes, as the canvas's point editor names them (ui/src/editor/vector/bezier.ts).
const (
	ModeStraight    = "straight"    // no handles: corners and straight lines
	ModeMirrored    = "mirrored"    // smooth, both handles the same length
	ModeAsymmetric  = "asymmetric"  // smooth, handles in line but their own lengths
	ModeIndependent = "independent" // handles point anywhere (a cusp)
)

// PointMode infers a point's mode from its handles.
func PointMode(p Anchor) string {
	inLen, outLen := math.Hypot(p.InDx, p.InDy), math.Hypot(p.OutDx, p.OutDy)
	if inLen < 1e-4 && outLen < 1e-4 {
		return ModeStraight
	}
	if inLen < 1e-4 || outLen < 1e-4 {
		return ModeIndependent
	}
	if (p.InDx*p.OutDx+p.InDy*p.OutDy)/(inLen*outLen) <= -0.998 {
		if math.Abs(inLen-outLen) < 0.05 {
			return ModeMirrored
		}
		return ModeAsymmetric
	}
	return ModeIndependent
}

// SetPointMode reshapes a point's handles for mode, like the canvas: straight drops them; mirrored and asymmetric
// line them up (a point without handles gets smooth ones along its neighbours); independent keeps them.
func SetPointMode(p Anchor, mode string, prev, next *Anchor) Anchor {
	out := p
	switch mode {
	case ModeStraight:
		out.InDx, out.InDy, out.OutDx, out.OutDy = 0, 0, 0, 0
		return out
	case ModeIndependent:
		return out
	}
	inLen, outLen := math.Hypot(out.InDx, out.InDy), math.Hypot(out.OutDx, out.OutDy)
	if inLen < geomEps && outLen < geomEps {
		tx, ty := 1.0, 0.0
		switch {
		case prev != nil && next != nil:
			tx, ty = next.X-prev.X, next.Y-prev.Y
		case next != nil:
			tx, ty = next.X-p.X, next.Y-p.Y
		case prev != nil:
			tx, ty = p.X-prev.X, p.Y-prev.Y
		}
		l := 24.0
		if prev != nil && next != nil {
			l = clamp(math.Min(math.Hypot(p.X-prev.X, p.Y-prev.Y), math.Hypot(p.X-next.X, p.Y-next.Y))*0.35, 8, 48)
		}
		ux, uy := 1.0, 0.0
		if tl := math.Hypot(tx, ty); tl > geomEps {
			ux, uy = tx/tl, ty/tl
		}
		out.OutDx, out.OutDy, out.InDx, out.InDy = ux*l, uy*l, -ux*l, -uy*l
		return out
	}
	// The longer handle sets the direction.
	if outLen >= inLen {
		ux, uy := out.OutDx/outLen, out.OutDy/outLen
		if mode == ModeMirrored {
			other := outLen
			if inLen > geomEps {
				other = inLen
			}
			l := (outLen + other) / 2
			out.OutDx, out.OutDy, out.InDx, out.InDy = ux*l, uy*l, -ux*l, -uy*l
		} else {
			il := inLen
			if il <= geomEps {
				il = outLen * 0.5
			}
			out.InDx, out.InDy = -ux*il, -uy*il
		}
		return out
	}
	ux, uy := out.InDx/inLen, out.InDy/inLen
	if mode == ModeMirrored {
		other := inLen
		if outLen > geomEps {
			other = outLen
		}
		l := (inLen + other) / 2
		out.InDx, out.InDy, out.OutDx, out.OutDy = ux*l, uy*l, -ux*l, -uy*l
	} else {
		ol := outLen
		if ol <= geomEps {
			ol = inLen * 0.5
		}
		out.OutDx, out.OutDy = -ux*ol, -uy*ol
	}
	return out
}

// Neighbours of point i in a subpath (nil past the ends of an open one).
func Neighbours(sp Subpath, i int) (prev, next *Anchor) {
	n := len(sp.Points)
	if i > 0 {
		prev = &sp.Points[i-1]
	} else if sp.Closed && n > 1 {
		prev = &sp.Points[n-1]
	}
	if i < n-1 {
		next = &sp.Points[i+1]
	} else if sp.Closed && n > 1 {
		next = &sp.Points[0]
	}
	return prev, next
}

// SegmentCount is the number of segments in a subpath (the closing one included when closed).
func SegmentCount(sp Subpath) int {
	n := len(sp.Points)
	if n < 2 {
		return 0
	}
	if sp.Closed {
		return n
	}
	return n - 1
}

// InsertPoint adds a point on segment seg (from point seg to the next) at t in (0, 1) without changing the curve,
// and returns the new point's index.
func InsertPoint(sp *Subpath, seg int, t float64) int {
	n := len(sp.Points)
	ia, ib := seg%n, (seg+1)%n
	a, b := &sp.Points[ia], &sp.Points[ib]
	var p Anchor
	if isSegmentLine(*a, *b) {
		p = straight(a.X+(b.X-a.X)*t, a.Y+(b.Y-a.Y)*t)
	} else {
		l, r := splitCubicAt(Vec2{a.X, a.Y}, Vec2{a.X + a.OutDx, a.Y + a.OutDy}, Vec2{b.X + b.InDx, b.Y + b.InDy}, Vec2{b.X, b.Y}, t)
		a.OutDx, a.OutDy = l[1].X-a.X, l[1].Y-a.Y
		b.InDx, b.InDy = r[2].X-b.X, r[2].Y-b.Y
		m := l[3]
		p = Anchor{X: m.X, Y: m.Y, InDx: l[2].X - m.X, InDy: l[2].Y - m.Y, OutDx: r[1].X - m.X, OutDy: r[1].Y - m.Y}
	}
	at := ia + 1
	sp.Points = append(sp.Points[:at], append([]Anchor{p}, sp.Points[at:]...)...)
	return at
}

// ClosestSegment finds the segment of subs nearest to target: its subpath, segment index and t.
func ClosestSegment(subs []Subpath, target Vec2) (sub, seg int, t, d float64, ok bool) {
	d = math.Inf(1)
	for si, sp := range subs {
		n := len(sp.Points)
		for i := 0; i < SegmentCount(sp); i++ {
			a, b := sp.Points[i], sp.Points[(i+1)%n]
			var c closest
			if isSegmentLine(a, b) {
				c = closestPointOnLine(Vec2{a.X, a.Y}, Vec2{b.X, b.Y}, target)
			} else {
				c = closestPointOnCubic(Vec2{a.X, a.Y}, Vec2{a.X + a.OutDx, a.Y + a.OutDy}, Vec2{b.X + b.InDx, b.Y + b.InDy}, Vec2{b.X, b.Y}, target)
			}
			if c.dist < d {
				sub, seg, t, d, ok = si, i, c.t, c.dist, true
			}
		}
	}
	return
}
