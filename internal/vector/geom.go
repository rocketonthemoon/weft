// Package vector is the server-side port of the editor's vector engine (ui/src/editor/vector): SVG path parsing and
// serializing, cubic Bezier math and 2D boolean operations (union, subtract, intersect, difference). It lets MCP
// agents run the same Boolean, Flatten and Split operations the canvas offers, without a browser.
package vector

import "math"

// Vec2 is a point or direction.
type Vec2 struct{ X, Y float64 }

// Anchor is a path point with its incoming and outgoing Bezier handles, relative to the point.
type Anchor struct {
	X, Y         float64
	InDx, InDy   float64
	OutDx, OutDy float64
}

// Subpath is one run of anchors; Closed ends it with Z.
type Subpath struct {
	Points []Anchor
	Closed bool
}

// Box is an axis-aligned bounding box.
type Box struct{ MinX, MinY, MaxX, MaxY float64 }

func (b Box) Width() float64  { return b.MaxX - b.MinX }
func (b Box) Height() float64 { return b.MaxY - b.MinY }

const geomEps = 1e-6

func straight(x, y float64) Anchor { return Anchor{X: x, Y: y} }

func dist(a, b Vec2) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

func dist2(a, b Vec2) float64 {
	dx, dy := a.X-b.X, a.Y-b.Y
	return dx*dx + dy*dy
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func evalCubic(p0, p1, p2, p3 Vec2, t float64) Vec2 {
	u := 1 - t
	uu, tt := u*u, t*t
	return Vec2{
		uu*u*p0.X + 3*uu*t*p1.X + 3*u*tt*p2.X + tt*t*p3.X,
		uu*u*p0.Y + 3*uu*t*p1.Y + 3*u*tt*p2.Y + tt*t*p3.Y,
	}
}

func evalCubicDerivative(p0, p1, p2, p3 Vec2, t float64) Vec2 {
	u := 1 - t
	return Vec2{
		3*u*u*(p1.X-p0.X) + 6*u*t*(p2.X-p1.X) + 3*t*t*(p3.X-p2.X),
		3*u*u*(p1.Y-p0.Y) + 6*u*t*(p2.Y-p1.Y) + 3*t*t*(p3.Y-p2.Y),
	}
}

type cubic [4]Vec2

// splitCubicAt is de Casteljau subdivision at t in [0, 1].
func splitCubicAt(p0, p1, p2, p3 Vec2, t float64) (cubic, cubic) {
	tc := clamp(t, 0, 1)
	lerp := func(a, b Vec2) Vec2 { return Vec2{a.X + (b.X-a.X)*tc, a.Y + (b.Y-a.Y)*tc} }
	q0, q1, q2 := lerp(p0, p1), lerp(p1, p2), lerp(p2, p3)
	r0, r1 := lerp(q0, q1), lerp(q1, q2)
	s := lerp(r0, r1)
	return cubic{p0, q0, r0, s}, cubic{s, r1, q2, p3}
}

func extremaTs(c0, c1, c2, c3 float64) []float64 {
	a := -c0 + 3*c1 - 3*c2 + c3
	b := 2 * (c0 - 2*c1 + c2)
	c := c1 - c0
	ts := []float64{0, 1}
	if math.Abs(a) < geomEps {
		if math.Abs(b) > geomEps {
			if t := -c / b; t > 0 && t < 1 {
				ts = append(ts, t)
			}
		}
		return ts
	}
	if disc := b*b - 4*a*c; disc >= 0 {
		sq := math.Sqrt(disc)
		for _, t := range []float64{(-b - sq) / (2 * a), (-b + sq) / (2 * a)} {
			if t > 0 && t < 1 {
				ts = append(ts, t)
			}
		}
	}
	return ts
}

// cubicBounds is the exact bounding box of a cubic Bezier.
func cubicBounds(p0, p1, p2, p3 Vec2) Box {
	b := Box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, t := range extremaTs(p0.X, p1.X, p2.X, p3.X) {
		x := evalCubic(p0, p1, p2, p3, t).X
		b.MinX, b.MaxX = math.Min(b.MinX, x), math.Max(b.MaxX, x)
	}
	for _, t := range extremaTs(p0.Y, p1.Y, p2.Y, p3.Y) {
		y := evalCubic(p0, p1, p2, p3, t).Y
		b.MinY, b.MaxY = math.Min(b.MinY, y), math.Max(b.MaxY, y)
	}
	return b
}

type closest struct {
	t, dist float64
}

func closestPointOnLine(p0, p1, target Vec2) closest {
	dx, dy := p1.X-p0.X, p1.Y-p0.Y
	lenSq := dx*dx + dy*dy
	t := 0.0
	if lenSq >= geomEps {
		t = clamp(((target.X-p0.X)*dx+(target.Y-p0.Y)*dy)/lenSq, 0, 1)
	}
	return closest{t, dist(Vec2{p0.X + dx*t, p0.Y + dy*t}, target)}
}

func closestPointOnCubic(p0, p1, p2, p3, target Vec2) closest {
	const steps = 24
	bestT, bestD2 := 0.0, math.Inf(1)
	for i := 0; i <= steps; i++ {
		t := float64(i) / steps
		if d2 := dist2(evalCubic(p0, p1, p2, p3, t), target); d2 < bestD2 {
			bestD2, bestT = d2, t
		}
	}
	lo, hi := clamp(bestT-1.0/steps, 0, 1), clamp(bestT+1.0/steps, 0, 1)
	for iter := 0; iter < 18; iter++ {
		m1 := lo + (hi-lo)*0.381966
		m2 := lo + (hi-lo)*0.618034
		d1 := dist2(evalCubic(p0, p1, p2, p3, m1), target)
		d2 := dist2(evalCubic(p0, p1, p2, p3, m2), target)
		if d1 < d2 {
			hi = m2
			if d1 < bestD2 {
				bestD2, bestT = d1, m1
			}
		} else {
			lo = m1
			if d2 < bestD2 {
				bestD2, bestT = d2, m2
			}
		}
	}
	return closest{bestT, math.Sqrt(bestD2)}
}

func isSegmentLine(a, b Anchor) bool {
	return math.Abs(a.OutDx) < geomEps && math.Abs(a.OutDy) < geomEps && math.Abs(b.InDx) < geomEps && math.Abs(b.InDy) < geomEps
}
