package vector

import (
	"math"
	"sort"
)

// Op is a boolean operation.
type Op string

const (
	Union      Op = "union"
	Subtract   Op = "subtract"
	Intersect  Op = "intersect"
	Difference Op = "difference"
)

const (
	splitEps       = 1e-4
	vertexMergeTol = 0.05
	seamTol        = 0.05
)

type edge struct {
	p0, p1, p2, p3 Vec2
	isLine         bool
}

func lengthUpperBound(s cubic) float64 { return dist(s[0], s[1]) + dist(s[1], s[2]) + dist(s[2], s[3]) }

func (e edge) unitSpeed() cubic {
	if !e.isLine {
		return cubic{e.p0, e.p1, e.p2, e.p3}
	}
	dx, dy := e.p3.X-e.p0.X, e.p3.Y-e.p0.Y
	return cubic{e.p0, {e.p0.X + dx/3, e.p0.Y + dy/3}, {e.p0.X + dx*2/3, e.p0.Y + dy*2/3}, e.p3}
}

func makeEdge(p0, p1, p2, p3 Vec2, forceLine *bool) (edge, bool) {
	if dist(p0, p3) < 1e-4 && dist(p0, p1) < 1e-4 && dist(p2, p3) < 1e-4 {
		return edge{}, false
	}
	isLine := dist(p0, p1) < 1e-4 && dist(p2, p3) < 1e-4
	if forceLine != nil {
		isLine = *forceLine
	}
	if isLine && dist(p0, p3) < 1e-4 {
		return edge{}, false
	}
	if isLine {
		return edge{p0, p0, p3, p3, true}, true
	}
	return edge{p0, p1, p2, p3, false}, true
}

func (e edge) reversed() edge {
	if e.isLine {
		return edge{e.p3, e.p3, e.p0, e.p0, true}
	}
	return edge{e.p3, e.p2, e.p1, e.p0, false}
}

func segmentCubic(a, b Anchor) cubic {
	p0, p3 := Vec2{a.X, a.Y}, Vec2{b.X, b.Y}
	if math.Abs(a.OutDx) < 1e-5 && math.Abs(a.OutDy) < 1e-5 && math.Abs(b.InDx) < 1e-5 && math.Abs(b.InDy) < 1e-5 {
		return cubic{p0, p0, p3, p3}
	}
	return cubic{p0, {a.X + a.OutDx, a.Y + a.OutDy}, {b.X + b.InDx, b.Y + b.InDy}, p3}
}

var (
	yes = true
	no  = false
)

func subpathEdges(sp Subpath) []edge {
	n := len(sp.Points)
	if n < 2 {
		return nil
	}
	var out []edge
	for i := 0; i < n; i++ {
		if !sp.Closed && i == n-1 {
			break
		}
		s := segmentCubic(sp.Points[i], sp.Points[(i+1)%n])
		if e, ok := makeEdge(s[0], s[1], s[2], s[3], nil); ok {
			out = append(out, e)
		}
	}
	if !sp.Closed {
		first, last := sp.Points[0], sp.Points[n-1]
		l, f := Vec2{last.X, last.Y}, Vec2{first.X, first.Y}
		if e, ok := makeEdge(l, l, f, f, &yes); ok {
			out = append(out, e)
		}
	}
	return out
}

// flattenSubpath samples a subpath as a polygon for area and point-in-polygon tests.
func flattenSubpath(sp Subpath, steps int) []Vec2 {
	n := len(sp.Points)
	if n < 2 {
		return nil
	}
	var pts []Vec2
	for i := 0; i < n; i++ {
		if !sp.Closed && i == n-1 {
			break
		}
		s := segmentCubic(sp.Points[i], sp.Points[(i+1)%n])
		if dist(s[0], s[1]) < 1e-4 && dist(s[2], s[3]) < 1e-4 {
			pts = append(pts, s[0])
			continue
		}
		for k := 0; k < steps; k++ {
			pts = append(pts, evalCubic(s[0], s[1], s[2], s[3], float64(k)/float64(steps)))
		}
	}
	return pts
}

func signedArea(poly []Vec2) float64 {
	a := 0.0
	for i := range poly {
		p, q := poly[i], poly[(i+1)%len(poly)]
		a += p.X*q.Y - q.X*p.Y
	}
	return a / 2
}

func pointInPoly(pt Vec2, poly []Vec2) bool {
	inside := false
	for i, j := 0, len(poly)-1; i < len(poly); j, i = i, i+1 {
		xi, yi, xj, yj := poly[i].X, poly[i].Y, poly[j].X, poly[j].Y
		den := yj - yi
		if den == 0 {
			den = 1e-12
		}
		if (yi > pt.Y) != (yj > pt.Y) && pt.X < (xj-xi)*(pt.Y-yi)/den+xi {
			inside = !inside
		}
	}
	return inside
}

func pointInPolys(pt Vec2, polys [][]Vec2) bool {
	inside := false
	for _, p := range polys {
		if len(p) >= 3 && pointInPoly(pt, p) {
			inside = !inside
		}
	}
	return inside
}

// Contains reports whether pt is inside the shape (even-odd fill), for tests and hit checks.
func Contains(subs []Subpath, pt Vec2) bool {
	polys := make([][]Vec2, len(subs))
	for i, sp := range subs {
		sp.Closed = true
		polys[i] = flattenSubpath(sp, 32)
	}
	return pointInPolys(pt, polys)
}

func reverseSubpath(sp Subpath) Subpath {
	n := len(sp.Points)
	pts := make([]Anchor, n)
	for i, p := range sp.Points {
		pts[n-1-i] = Anchor{X: p.X, Y: p.Y, InDx: p.OutDx, InDy: p.OutDy, OutDx: p.InDx, OutDy: p.InDy}
	}
	return Subpath{Points: pts, Closed: sp.Closed}
}

// normalizeWinding closes every subpath and makes outer loops positive and holes negative.
func normalizeWinding(subs []Subpath) []Subpath {
	var closed []Subpath
	for _, sp := range subs {
		if len(sp.Points) >= 2 {
			closed = append(closed, Subpath{Points: append([]Anchor(nil), sp.Points...), Closed: true})
		}
	}
	polys := make([][]Vec2, len(closed))
	for i, sp := range closed {
		polys[i] = flattenSubpath(sp, 12)
	}
	for idx, sp := range closed {
		poly := polys[idx]
		if len(poly) < 3 {
			continue
		}
		area := signedArea(poly)
		depth := 0
		for j, other := range polys {
			if j != idx && len(other) >= 3 && pointInPoly(poly[0], other) {
				depth++
			}
		}
		wantPositive := depth%2 == 0
		if (wantPositive && area < 0) || (!wantPositive && area > 0) {
			closed[idx] = reverseSubpath(sp)
		}
	}
	return closed
}

type hit struct{ t, u float64 }

func lineChord(a0, a1, b0, b1 Vec2) (hit, bool) {
	dax, day := a1.X-a0.X, a1.Y-a0.Y
	dbx, dby := b1.X-b0.X, b1.Y-b0.Y
	den := dax*dby - day*dbx
	if math.Abs(den) < 1e-9 {
		return hit{}, false
	}
	dx, dy := b0.X-a0.X, b0.Y-a0.Y
	t := (dx*dby - dy*dbx) / den
	u := (dx*day - dy*dax) / den
	if t >= -1e-3 && t <= 1+1e-3 && u >= -1e-3 && u <= 1+1e-3 {
		return hit{clamp(t, 0, 1), clamp(u, 0, 1)}, true
	}
	return hit{}, false
}

func overlap(a, b Box, pad float64) bool {
	return !(a.MaxX+pad < b.MinX || b.MaxX+pad < a.MinX || a.MaxY+pad < b.MinY || b.MaxY+pad < a.MinY)
}

// intersectEdges finds the (t, u) crossings of two edges by recursive subdivision.
func intersectEdges(ea, eb edge) []hit {
	if ea.isLine && eb.isLine {
		if h, ok := lineChord(ea.p0, ea.p3, eb.p0, eb.p3); ok {
			return []hit{h}
		}
		return nil
	}
	segA, segB := ea.unitSpeed(), eb.unitSpeed()
	var hits []hit
	var rec func(a cubic, t0, t1 float64, b cubic, u0, u1 float64, depth int)
	rec = func(a cubic, t0, t1 float64, b cubic, u0, u1 float64, depth int) {
		if !overlap(cubicBounds(a[0], a[1], a[2], a[3]), cubicBounds(b[0], b[1], b[2], b[3]), 1e-3) {
			return
		}
		la, lb := lengthUpperBound(a), lengthUpperBound(b)
		if (la < 0.15 && lb < 0.15) || depth >= 16 {
			if h, ok := lineChord(a[0], a[3], b[0], b[3]); ok {
				t, u := t0+(t1-t0)*h.t, u0+(u1-u0)*h.u
				if dist(evalCubic(segA[0], segA[1], segA[2], segA[3], t), evalCubic(segB[0], segB[1], segB[2], segB[3], u)) < 0.25 {
					hits = append(hits, hit{t, u})
				}
			} else if la < 0.05 && lb < 0.05 {
				t, u := (t0+t1)/2, (u0+u1)/2
				if dist(evalCubic(segA[0], segA[1], segA[2], segA[3], t), evalCubic(segB[0], segB[1], segB[2], segB[3], u)) < 0.1 {
					hits = append(hits, hit{t, u})
				}
			}
			return
		}
		splitA := la >= lb || la > 0.15
		splitB := lb > la || lb > 0.15
		tm, um := (t0+t1)/2, (u0+u1)/2
		switch {
		case splitA && splitB:
			aL, aR := splitCubicAt(a[0], a[1], a[2], a[3], 0.5)
			bL, bR := splitCubicAt(b[0], b[1], b[2], b[3], 0.5)
			rec(aL, t0, tm, bL, u0, um, depth+1)
			rec(aL, t0, tm, bR, um, u1, depth+1)
			rec(aR, tm, t1, bL, u0, um, depth+1)
			rec(aR, tm, t1, bR, um, u1, depth+1)
		case splitA:
			aL, aR := splitCubicAt(a[0], a[1], a[2], a[3], 0.5)
			rec(aL, t0, tm, b, u0, u1, depth+1)
			rec(aR, tm, t1, b, u0, u1, depth+1)
		default:
			bL, bR := splitCubicAt(b[0], b[1], b[2], b[3], 0.5)
			rec(a, t0, t1, bL, u0, um, depth+1)
			rec(a, t0, t1, bR, um, u1, depth+1)
		}
	}
	rec(segA, 0, 1, segB, 0, 1, 0)
	var out []hit
	for _, h := range hits {
		dup := false
		for _, d := range out {
			if math.Abs(d.t-h.t) < 2e-3 && math.Abs(d.u-h.u) < 2e-3 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, h)
		}
	}
	return out
}

func splitEdge(e edge, raw []float64) []edge {
	var ts []float64
	for _, t := range raw {
		if t > splitEps && t < 1-splitEps {
			ts = append(ts, t)
		}
	}
	sort.Float64s(ts)
	var clean []float64
	for _, t := range ts {
		if len(clean) == 0 || t-clean[len(clean)-1] > splitEps {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return []edge{e}
	}
	var pieces []edge
	if e.isLine {
		params := append(append([]float64{0}, clean...), 1)
		for i := 0; i+1 < len(params); i++ {
			ta, tb := params[i], params[i+1]
			pa := Vec2{e.p0.X + (e.p3.X-e.p0.X)*ta, e.p0.Y + (e.p3.Y-e.p0.Y)*ta}
			pb := Vec2{e.p0.X + (e.p3.X-e.p0.X)*tb, e.p0.Y + (e.p3.Y-e.p0.Y)*tb}
			if p, ok := makeEdge(pa, pa, pb, pb, &yes); ok {
				pieces = append(pieces, p)
			}
		}
		return pieces
	}
	cur := cubic{e.p0, e.p1, e.p2, e.p3}
	prev := 0.0
	for _, t := range clean {
		local := (t - prev) / math.Max(1e-9, 1-prev)
		l, r := splitCubicAt(cur[0], cur[1], cur[2], cur[3], local)
		if p, ok := makeEdge(l[0], l[1], l[2], l[3], &no); ok {
			pieces = append(pieces, p)
		}
		cur, prev = r, t
	}
	if p, ok := makeEdge(cur[0], cur[1], cur[2], cur[3], &no); ok {
		pieces = append(pieces, p)
	}
	return pieces
}

func (e edge) mid() Vec2 {
	if e.isLine {
		return Vec2{(e.p0.X + e.p3.X) / 2, (e.p0.Y + e.p3.Y) / 2}
	}
	return evalCubic(e.p0, e.p1, e.p2, e.p3, 0.5)
}

func unit(d Vec2) Vec2 {
	l := math.Hypot(d.X, d.Y)
	if l == 0 {
		l = 1
	}
	return Vec2{d.X / l, d.Y / l}
}

func (e edge) tangent(t float64) Vec2 {
	if e.isLine {
		return unit(Vec2{e.p3.X - e.p0.X, e.p3.Y - e.p0.Y})
	}
	return unit(evalCubicDerivative(e.p0, e.p1, e.p2, e.p3, t))
}

type relation int

const (
	relNone relation = iota
	relSame
	relOpposite
)

// seamRelation tells whether e's midpoint lies on one of others, running the same way or the opposite way.
func seamRelation(e edge, others []edge) relation {
	m := e.mid()
	for _, o := range others {
		var c closest
		if o.isLine {
			c = closestPointOnLine(o.p0, o.p3, m)
		} else {
			c = closestPointOnCubic(o.p0, o.p1, o.p2, o.p3, m)
		}
		if c.dist <= seamTol {
			ta, tb := e.tangent(0.5), o.tangent(c.t)
			if ta.X*tb.X+ta.Y*tb.Y >= 0 {
				return relSame
			}
			return relOpposite
		}
	}
	return relNone
}

// edgesToSubpaths stitches directed edges into closed loops.
func edgesToSubpaths(edges []edge) []Subpath {
	if len(edges) == 0 {
		return nil
	}
	var verts []Vec2
	intern := func(p Vec2) int {
		for i, v := range verts {
			if dist(v, p) <= vertexMergeTol {
				return i
			}
		}
		verts = append(verts, p)
		return len(verts) - 1
	}
	type gEdge struct {
		e          edge
		start, end int
		used       bool
	}
	graph := make([]*gEdge, len(edges))
	for i, e := range edges {
		s, t := intern(e.p0), intern(e.p3)
		ne := e
		ne.p0, ne.p3 = verts[s], verts[t]
		if e.isLine {
			ne.p1, ne.p2 = verts[s], verts[t]
		}
		graph[i] = &gEdge{e: ne, start: s, end: t}
	}
	out := map[int][]*gEdge{}
	for _, g := range graph {
		out[g.start] = append(out[g.start], g)
	}
	var cycles [][]edge
	for _, seed := range graph {
		if seed.used {
			continue
		}
		var cycle []edge
		cur := seed
		closedCycle := false
		for guard := 0; cur != nil && !cur.used && guard <= len(graph)+2; guard++ {
			cur.used = true
			cycle = append(cycle, cur.e)
			if cur.end == seed.start {
				closedCycle = true
				break
			}
			var cands []*gEdge
			for _, c := range out[cur.end] {
				if !c.used {
					cands = append(cands, c)
				}
			}
			if len(cands) == 0 {
				break
			}
			if len(cands) > 1 {
				prevT := cur.e.tangent(1)
				sort.SliceStable(cands, func(i, j int) bool {
					ti, tj := cands[i].e.tangent(0), cands[j].e.tangent(0)
					return prevT.X*ti.X+prevT.Y*ti.Y > prevT.X*tj.X+prevT.Y*tj.Y
				})
			}
			cur = cands[0]
		}
		if closedCycle && len(cycle) >= 2 {
			cycles = append(cycles, cycle)
		}
	}
	subs := make([]Subpath, 0, len(cycles))
	for _, cycle := range cycles {
		n := len(cycle)
		pts := make([]Anchor, n)
		for i := range cycle {
			prev, next := cycle[(i-1+n)%n], cycle[i]
			pt := straight(next.p0.X, next.p0.Y)
			if !prev.isLine {
				pt.InDx, pt.InDy = prev.p2.X-prev.p3.X, prev.p2.Y-prev.p3.Y
			}
			if !next.isLine {
				pt.OutDx, pt.OutDy = next.p1.X-next.p0.X, next.p1.Y-next.p0.Y
			}
			pts[i] = pt
		}
		subs = append(subs, Subpath{Points: pts, Closed: true})
	}
	return subs
}

func selectEdges(subA, subB []Subpath, op Op) []edge {
	var edgesA, edgesB []edge
	for _, sp := range subA {
		edgesA = append(edgesA, subpathEdges(sp)...)
	}
	for _, sp := range subB {
		edgesB = append(edgesB, subpathEdges(sp)...)
	}
	tsA, tsB := make([][]float64, len(edgesA)), make([][]float64, len(edgesB))
	for i := range edgesA {
		for j := range edgesB {
			for _, h := range intersectEdges(edgesA[i], edgesB[j]) {
				tsA[i] = append(tsA[i], h.t)
				tsB[j] = append(tsB[j], h.u)
			}
		}
	}
	var piecesA, piecesB []edge
	for i, e := range edgesA {
		piecesA = append(piecesA, splitEdge(e, tsA[i])...)
	}
	for j, e := range edgesB {
		piecesB = append(piecesB, splitEdge(e, tsB[j])...)
	}
	polysA, polysB := make([][]Vec2, len(subA)), make([][]Vec2, len(subB))
	for i, sp := range subA {
		polysA[i] = flattenSubpath(sp, 14)
	}
	for i, sp := range subB {
		polysB[i] = flattenSubpath(sp, 14)
	}
	var kept []edge
	for _, pa := range piecesA {
		switch seamRelation(pa, piecesB) {
		case relOpposite:
			if op == Subtract {
				kept = append(kept, pa)
			}
			continue
		case relSame:
			if op == Union || op == Intersect {
				kept = append(kept, pa)
			}
			continue
		}
		inB := pointInPolys(pa.mid(), polysB)
		if (op == Union || op == Subtract) && !inB || op == Intersect && inB {
			kept = append(kept, pa)
		}
	}
	for _, pb := range piecesB {
		if seamRelation(pb, piecesA) != relNone {
			continue // resolved with A's pieces
		}
		inA := pointInPolys(pb.mid(), polysA)
		switch {
		case op == Union && !inA, op == Intersect && inA:
			kept = append(kept, pb)
		case op == Subtract && inA:
			kept = append(kept, pb.reversed())
		}
	}
	return kept
}

// Boolean combines two shapes.
func Boolean(a, b []Subpath, op Op) []Subpath {
	na, nb := normalizeWinding(a), normalizeWinding(b)
	if len(na) == 0 {
		if op == Union || op == Difference {
			return Clone(nb)
		}
		return nil
	}
	if len(nb) == 0 {
		if op == Intersect {
			return nil
		}
		return Clone(na)
	}
	if op == Difference {
		return append(edgesToSubpaths(selectEdges(na, nb, Subtract)), edgesToSubpaths(selectEdges(nb, na, Subtract))...)
	}
	return edgesToSubpaths(selectEdges(na, nb, op))
}

// BooleanMany folds op over shapes in order (Subtract = first − the rest).
func BooleanMany(shapes [][]Subpath, op Op) []Subpath {
	if len(shapes) == 0 {
		return nil
	}
	acc := Clone(shapes[0])
	for _, s := range shapes[1:] {
		acc = Boolean(acc, s, op)
	}
	return acc
}
