package artstruct

import (
	"math"
	"strconv"
	"strings"
)

type contourSeg struct {
	isCubic bool
	p1      pxPt
	c1      pxPt
	c2      pxPt
}

// chordPointAtDist walks forward or backward along closed loop pts until accumulated distance >= minDist (or half loop).
func chordPointAtDist(pts []pxPt, idx, dir int, minDist float64) pxPt {
	n := len(pts)
	acc := 0.0
	cur := idx
	maxSteps := max(1, n/3)
	for s := 0; s < maxSteps; s++ {
		nxt := (cur + dir + n) % n
		acc += math.Hypot(pts[nxt].X-pts[cur].X, pts[nxt].Y-pts[cur].Y)
		cur = nxt
		if acc >= minDist {
			return pts[cur]
		}
	}
	return pts[cur]
}

// isMacroCorner checks turning angle across a >=2.5px chord window so 1px pixel staircases on shallow
// diagonal slopes do not trigger false corners while real sharp geometric tips stay crisp.
func isMacroCorner(pts []pxPt, idx int, minChord float64) bool {
	p := pts[idx]
	prev := chordPointAtDist(pts, idx, -1, minChord)
	next := chordPointAtDist(pts, idx, 1, minChord)
	vx1, vy1 := p.X-prev.X, p.Y-prev.Y
	vx2, vy2 := next.X-p.X, next.Y-p.Y
	l1 := math.Hypot(vx1, vy1)
	l2 := math.Hypot(vx2, vy2)
	if l1 < 1e-6 || l2 < 1e-6 {
		return false
	}
	dot := (vx1*vx2 + vy1*vy2) / (l1 * l2)
	// Also ensure local vertex isn't just a collinear midpoint between nearby pixels.
	if dot >= 0.58 {
		return false
	}
	n := len(pts)
	locPrev := pts[(idx-1+n)%n]
	locNext := pts[(idx+1)%n]
	lv1x, lv1y := p.X-locPrev.X, p.Y-locPrev.Y
	lv2x, lv2y := locNext.X-p.X, locNext.Y-p.Y
	ll1, ll2 := math.Hypot(lv1x, lv1y), math.Hypot(lv2x, lv2y)
	if ll1 > 1e-6 && ll2 > 1e-6 {
		locDot := (lv1x*lv2x + lv1y*lv2y) / (ll1 * ll2)
		if locDot > 0.85 {
			return false
		}
	}
	return true
}

// fitClosedContour converts a raw closed loop of Marching Squares points into a starting anchor plus
// corner-preserving smooth cubic Bézier segments (with exact L segments on straight runs).
func fitClosedContour(raw []pxPt, simplifyPx float64) (pxPt, []contourSeg) {
	nRaw := len(raw)
	if nRaw < 3 {
		return pxPt{}, nil
	}
	// Smooth out sub-pixel Marching Squares staircase micro-jaggies while preserving curves and corners.
	preTol := math.Min(0.40, math.Max(0.12, simplifyPx*0.55))
	pts := raw
	if preTol > 0 && nRaw > 6 {
		pts = simplifyClosedPolygon(raw, preTol)
	}
	n := len(pts)
	if n < 3 {
		pts = raw
		n = len(pts)
	}

	// Detect macro corners (>~54 deg turn across a >=2.8px chord arm), keeping max peak per corner run.
	var corners []int
	if n >= 5 {
		minChord := math.Max(2.8, simplifyPx*4.0)
		for i := 0; i < n; i++ {
			if !isMacroCorner(pts, i, minChord) {
				continue
			}
			// Avoid clustering multiple consecutive corners within 1.8px along a tight bend.
			if len(corners) > 0 {
				last := pts[corners[len(corners)-1]]
				if math.Hypot(pts[i].X-last.X, pts[i].Y-last.Y) < 1.8 {
					continue
				}
			}
			corners = append(corners, i)
		}
	}

	if len(corners) == 0 {
		// Smooth closed loop without sharp corners: split at two opposite extreme vertices so tangents stay balanced.
		farIdx := 0
		maxD2 := -1.0
		p0 := pts[0]
		for i := 1; i < n; i++ {
			dx, dy := pts[i].X-p0.X, pts[i].Y-p0.Y
			if d2 := dx*dx + dy*dy; d2 > maxD2 {
				maxD2 = d2
				farIdx = i
			}
		}
		if farIdx > 0 && farIdx < n-1 {
			corners = []int{0, farIdx}
		}
	}

	if len(corners) == 0 {
		segs := make([]contourSeg, 0, n)
		for i := 1; i < n; i++ {
			segs = append(segs, contourSeg{p1: pts[i]})
		}
		segs = append(segs, contourSeg{p1: pts[0]})
		return pts[0], segs
	}

	var segs []contourSeg
	fitTol := math.Max(0.28, simplifyPx*1.35)
	startPt := pts[corners[0]]
	for ci := 0; ci < len(corners); ci++ {
		sIdx := corners[ci]
		eIdx := corners[(ci+1)%len(corners)]
		var span []pxPt
		cur := sIdx
		for {
			span = append(span, pts[cur])
			if cur == eIdx && len(span) > 1 {
				break
			}
			cur = (cur + 1) % n
			if len(span) > n+1 {
				break
			}
		}
		if len(span) < 2 {
			continue
		}
		t1 := spanLeftTangent(span)
		t2 := spanRightTangent(span)
		fitted := fitCubicSpan(span, t1, t2, fitTol, 0)
		segs = append(segs, fitted...)
	}
	return startPt, segs
}

func normalizeVec(dx, dy float64) pxPt {
	l := math.Hypot(dx, dy)
	if l < 1e-9 {
		return pxPt{X: 1, Y: 0}
	}
	return pxPt{X: dx / l, Y: dy / l}
}

func spanLeftTangent(pts []pxPt) pxPt {
	return normalizeVec(pts[1].X-pts[0].X, pts[1].Y-pts[0].Y)
}

func spanRightTangent(pts []pxPt) pxPt {
	n := len(pts)
	return normalizeVec(pts[n-2].X-pts[n-1].X, pts[n-2].Y-pts[n-1].Y)
}

func spanCenterTangent(pts []pxPt, mid int) pxPt {
	v1x := pts[mid-1].X - pts[mid].X
	v1y := pts[mid-1].Y - pts[mid].Y
	v2x := pts[mid].X - pts[mid+1].X
	v2y := pts[mid].Y - pts[mid+1].Y
	return normalizeVec((v1x+v2x)*0.5, (v1y+v2y)*0.5)
}

func chordLengthParam(pts []pxPt) []float64 {
	n := len(pts)
	u := make([]float64, n)
	for i := 1; i < n; i++ {
		u[i] = u[i-1] + math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	total := u[n-1]
	if total < 1e-9 {
		for i := range u {
			u[i] = float64(i) / float64(max(1, n-1))
		}
		return u
	}
	for i := range u {
		u[i] /= total
	}
	return u
}

func evalCubic(p0, c1, c2, p3 pxPt, t float64) pxPt {
	mt := 1.0 - t
	mt2 := mt * mt
	t2 := t * t
	a := mt2 * mt
	b := 3.0 * mt2 * t
	c := 3.0 * mt * t2
	d := t2 * t
	return pxPt{
		X: a*p0.X + b*c1.X + c*c2.X + d*p3.X,
		Y: a*p0.Y + b*c1.Y + c*c2.Y + d*p3.Y,
	}
}

func fitSingleCubic(pts []pxPt, u []float64, t1, t2 pxPt) (c1, c2 pxPt, ok bool) {
	n := len(pts)
	p0 := pts[0]
	p3 := pts[n-1]
	var c00, c01, c11, x0, x1 float64

	for i := 0; i < n; i++ {
		t := u[i]
		mt := 1.0 - t
		b0 := mt * mt * mt
		b1 := 3.0 * mt * mt * t
		b2 := 3.0 * mt * t * t
		b3 := t * t * t

		a1x, a1y := t1.X*b1, t1.Y*b1
		a2x, a2y := t2.X*b2, t2.Y*b2

		c00 += a1x*a1x + a1y*a1y
		c01 += a1x*a2x + a1y*a2y
		c11 += a2x*a2x + a2y*a2y

		tmpx := pts[i].X - (p0.X*(b0+b1) + p3.X*(b2+b3))
		tmpy := pts[i].Y - (p0.Y*(b0+b1) + p3.Y*(b2+b3))
		x0 += a1x*tmpx + a1y*tmpy
		x1 += a2x*tmpx + a2y*tmpy
	}

	det := c00*c11 - c01*c01
	if math.Abs(det) < 1e-9 {
		return pxPt{}, pxPt{}, false
	}
	alpha1 := (x0*c11 - x1*c01) / det
	alpha2 := (c00*x1 - c01*x0) / det

	chord := math.Hypot(p3.X-p0.X, p3.Y-p0.Y)
	if alpha1 <= 1e-4*chord || alpha2 <= 1e-4*chord || alpha1 > 1.75*chord || alpha2 > 1.75*chord {
		return pxPt{}, pxPt{}, false
	}
	return pxPt{X: p0.X + t1.X*alpha1, Y: p0.Y + t1.Y*alpha1},
		pxPt{X: p3.X + t2.X*alpha2, Y: p3.Y + t2.Y*alpha2},
		true
}

func fitCubicSpan(pts []pxPt, t1, t2 pxPt, fitTol float64, depth int) []contourSeg {
	n := len(pts)
	if n <= 2 {
		return []contourSeg{{p1: pts[n-1]}}
	}
	// If all interior points lie nearly collinear with the chord, emit a clean straight L segment.
	maxCollinearDev := 0.0
	for i := 1; i < n-1; i++ {
		if d := perpDist(pts[i], pts[0], pts[n-1]); d > maxCollinearDev {
			maxCollinearDev = d
		}
	}
	if maxCollinearDev <= math.Min(0.20, fitTol*0.30) {
		return []contourSeg{{p1: pts[n-1]}}
	}

	u := chordLengthParam(pts)
	c1, c2, ok := fitSingleCubic(pts, u, t1, t2)
	maxDist := math.MaxFloat64
	splitIdx := n / 2

	if ok {
		maxDist = 0
		for i := 1; i < n-1; i++ {
			q := evalCubic(pts[0], c1, c2, pts[n-1], u[i])
			d := math.Hypot(q.X-pts[i].X, q.Y-pts[i].Y)
			if d > maxDist {
				maxDist = d
				splitIdx = i
			}
		}
		if maxDist <= fitTol {
			return []contourSeg{{isCubic: true, p1: pts[n-1], c1: c1, c2: c2}}
		}
	}

	if depth >= 9 || n <= 3 {
		// Fall back cleanly to polyline segments if span is still too twisted at max depth.
		if ok && maxDist <= fitTol*1.8 {
			return []contourSeg{{isCubic: true, p1: pts[n-1], c1: c1, c2: c2}}
		}
		out := make([]contourSeg, 0, n-1)
		for i := 1; i < n; i++ {
			out = append(out, contourSeg{p1: pts[i]})
		}
		return out
	}

	if splitIdx <= 0 {
		splitIdx = 1
	} else if splitIdx >= n-1 {
		splitIdx = n - 2
	}
	tCenter := spanCenterTangent(pts, splitIdx)
	left := fitCubicSpan(pts[:splitIdx+1], t1, tCenter, fitTol, depth+1)
	right := fitCubicSpan(pts[splitIdx:], pxPt{X: -tCenter.X, Y: -tCenter.Y}, t2, fitTol, depth+1)
	return append(left, right...)
}

func writeNormFloat(sb *strings.Builder, v float64) {
	sb.WriteString(strconv.FormatFloat(round4(clampUnit(v)), 'f', -1, 64))
}

func writeNormCurvesSubpath(sb *strings.Builder, start pxPt, segs []contourSeg, w, h int) {
	fw, fh := float64(w), float64(h)
	sb.WriteByte('M')
	writeNormFloat(sb, start.X/fw)
	sb.WriteByte(' ')
	writeNormFloat(sb, start.Y/fh)
	for _, sg := range segs {
		if sg.isCubic {
			sb.WriteString(" C")
			writeNormFloat(sb, sg.c1.X/fw)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.c1.Y/fh)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.c2.X/fw)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.c2.Y/fh)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.p1.X/fw)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.p1.Y/fh)
		} else {
			sb.WriteString(" L")
			writeNormFloat(sb, sg.p1.X/fw)
			sb.WriteByte(' ')
			writeNormFloat(sb, sg.p1.Y/fh)
		}
	}
	sb.WriteString(" Z")
}
