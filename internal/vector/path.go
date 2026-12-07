package vector

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

const kappa = 0.5522847498307936 // 4 * (sqrt(2) - 1) / 3

var numberRe = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

type pathReader struct {
	s string
	i int
}

func (r *pathReader) skipSep() {
	for r.i < len(r.s) {
		switch r.s[r.i] {
		case ' ', '\t', '\n', '\r', ',':
			r.i++
		default:
			return
		}
	}
}

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func (r *pathReader) more() bool { r.skipSep(); return r.i < len(r.s) }

func (r *pathReader) peekCommand() bool { r.skipSep(); return r.i < len(r.s) && isLetter(r.s[r.i]) }

func (r *pathReader) flag() (float64, bool) {
	r.skipSep()
	if r.i < len(r.s) && (r.s[r.i] == '0' || r.s[r.i] == '1') {
		r.i++
		return float64(r.s[r.i-1] - '0'), true
	}
	return 0, false
}

func (r *pathReader) number() (float64, bool) {
	r.skipSep()
	m := numberRe.FindString(r.s[r.i:])
	if m == "" {
		return 0, false
	}
	r.i += len(m)
	v, err := strconv.ParseFloat(m, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	return v, true
}

func (r *pathReader) numbers(n int) ([]float64, bool) {
	out := make([]float64, n)
	for k := range out {
		v, ok := r.number()
		if !ok {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// arcToCubics converts an SVG elliptical arc to 1–4 cubic segments (SVG 2 F.6.5–F.6.6); each is [c1, c2, end].
func arcToCubics(x1, y1, rx, ry, phiDeg float64, largeArc, sweep bool, x2, y2 float64) [][3]Vec2 {
	if math.Hypot(x2-x1, y2-y1) < 1e-7 {
		return nil
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx < 1e-7 || ry < 1e-7 {
		return [][3]Vec2{{{x1, y1}, {x2, y2}, {x2, y2}}}
	}
	phi := phiDeg * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)
	dx2, dy2 := (x1-x2)/2, (y1-y2)/2
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2
	rxSq, rySq := rx*rx, ry*ry
	x1pSq, y1pSq := x1p*x1p, y1p*y1p
	if lambda := x1pSq/rxSq + y1pSq/rySq; lambda > 1 {
		s := math.Sqrt(lambda)
		rx, ry = rx*s, ry*s
		rxSq, rySq = rx*rx, ry*ry
	}
	sign := 1.0
	if largeArc == sweep {
		sign = -1
	}
	num := math.Max(0, rxSq*rySq-rxSq*y1pSq-rySq*x1pSq)
	den := rxSq*y1pSq + rySq*x1pSq
	coef := 0.0
	if den >= 1e-12 {
		coef = sign * math.Sqrt(num/den)
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * (-(ry * x1p) / rx)
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2
	vecAngle := func(ux, uy, vx, vy float64) float64 {
		l := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		ratio := 1.0
		if l >= 1e-12 {
			ratio = clamp((ux*vx+uy*vy)/l, -1, 1)
		}
		a := math.Acos(ratio)
		if ux*vy-uy*vx < 0 {
			a = -a
		}
		return a
	}
	theta1 := vecAngle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dTheta := vecAngle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	}
	if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}
	segs := int(math.Max(1, math.Ceil(math.Abs(dTheta)/(math.Pi/2))))
	delta := dTheta / float64(segs)
	alpha := 4.0 / 3 * math.Tan(delta/4)
	mapPt := func(px, py float64) Vec2 {
		return Vec2{cx + cosPhi*(rx*px) - sinPhi*(ry*py), cy + sinPhi*(rx*px) + cosPhi*(ry*py)}
	}
	out := make([][3]Vec2, 0, segs)
	for i := 0; i < segs; i++ {
		t1 := theta1 + float64(i)*delta
		t2 := theta1 + float64(i+1)*delta
		c1, s1, c2, s2 := math.Cos(t1), math.Sin(t1), math.Cos(t2), math.Sin(t2)
		out = append(out, [3]Vec2{mapPt(c1-alpha*s1, s1+alpha*c1), mapPt(c2+alpha*s2, s2-alpha*c2), mapPt(c2, s2)})
	}
	return out
}

// ParsePathD parses an SVG path `d` string (all commands, absolute and relative) into subpaths.
func ParsePathD(d string) []Subpath {
	r := &pathReader{s: d}
	var subs []Subpath
	var cx, cy, startX, startY, prevCtrlX, prevCtrlY float64
	lastCmd, active := byte(0), byte(0)

	push := func(x, y float64) {
		subs = append(subs, Subpath{Points: []Anchor{straight(x, y)}})
		cx, cy, startX, startY = x, y, x, y
	}
	cur := func() *Subpath {
		if len(subs) == 0 {
			push(cx, cy)
		}
		return &subs[len(subs)-1]
	}
	appendCubic := func(c1x, c1y, c2x, c2y, x, y float64) {
		sp := cur()
		prev := &sp.Points[len(sp.Points)-1]
		prev.OutDx, prev.OutDy = c1x-prev.X, c1y-prev.Y
		sp.Points = append(sp.Points, Anchor{X: x, Y: y, InDx: c2x - x, InDy: c2y - y})
		cx, cy = x, y
	}
	appendLine := func(x, y float64) {
		sp := cur()
		prev := sp.Points[len(sp.Points)-1]
		if math.Hypot(x-prev.X, y-prev.Y) >= 1e-6 {
			sp.Points = append(sp.Points, straight(x, y))
		}
		cx, cy = x, y
	}

	for r.more() {
		if r.peekCommand() {
			active = r.s[r.i]
			r.i++
		} else if active == 0 {
			break
		}
		rel := active >= 'a' && active <= 'z'
		cmd := active &^ 0x20 // upper case
		ax := func(v float64) float64 {
			if rel {
				return cx + v
			}
			return v
		}
		ay := func(v float64) float64 {
			if rel {
				return cy + v
			}
			return v
		}
		switch cmd {
		case 'Z':
			if len(subs) > 0 && len(subs[len(subs)-1].Points) > 0 {
				sp := &subs[len(subs)-1]
				sp.Closed = true
				if n := len(sp.Points); n > 1 {
					first, last := &sp.Points[0], sp.Points[n-1]
					if math.Hypot(last.X-first.X, last.Y-first.Y) < 1e-3 {
						first.InDx, first.InDy = last.InDx, last.InDy
						sp.Points = sp.Points[:n-1]
					}
				}
				cx, cy = startX, startY
			}
			lastCmd, active = 'Z', 0
			continue
		case 'M':
			n, ok := r.numbers(2)
			if !ok {
				return subs
			}
			push(ax(n[0]), ay(n[1]))
			lastCmd = 'M'
			if rel {
				active = 'l'
			} else {
				active = 'L'
			}
		case 'L':
			n, ok := r.numbers(2)
			if !ok {
				return subs
			}
			appendLine(ax(n[0]), ay(n[1]))
			lastCmd = 'L'
		case 'H':
			n, ok := r.numbers(1)
			if !ok {
				return subs
			}
			appendLine(ax(n[0]), cy)
			lastCmd = 'H'
		case 'V':
			n, ok := r.numbers(1)
			if !ok {
				return subs
			}
			appendLine(cx, ay(n[0]))
			lastCmd = 'V'
		case 'C':
			n, ok := r.numbers(6)
			if !ok {
				return subs
			}
			c2x, c2y := ax(n[2]), ay(n[3])
			appendCubic(ax(n[0]), ay(n[1]), c2x, c2y, ax(n[4]), ay(n[5]))
			prevCtrlX, prevCtrlY, lastCmd = c2x, c2y, 'C'
		case 'S':
			n, ok := r.numbers(4)
			if !ok {
				return subs
			}
			c1x, c1y := cx, cy
			if lastCmd == 'C' || lastCmd == 'S' {
				c1x, c1y = 2*cx-prevCtrlX, 2*cy-prevCtrlY
			}
			c2x, c2y := ax(n[0]), ay(n[1])
			appendCubic(c1x, c1y, c2x, c2y, ax(n[2]), ay(n[3]))
			prevCtrlX, prevCtrlY, lastCmd = c2x, c2y, 'S'
		case 'Q', 'T':
			var qx, qy, x, y float64
			if cmd == 'Q' {
				n, ok := r.numbers(4)
				if !ok {
					return subs
				}
				qx, qy, x, y = ax(n[0]), ay(n[1]), ax(n[2]), ay(n[3])
			} else {
				n, ok := r.numbers(2)
				if !ok {
					return subs
				}
				qx, qy = cx, cy
				if lastCmd == 'Q' || lastCmd == 'T' {
					qx, qy = 2*cx-prevCtrlX, 2*cy-prevCtrlY
				}
				x, y = ax(n[0]), ay(n[1])
			}
			appendCubic(cx+2.0/3*(qx-cx), cy+2.0/3*(qy-cy), x+2.0/3*(qx-x), y+2.0/3*(qy-y), x, y)
			prevCtrlX, prevCtrlY, lastCmd = qx, qy, cmd
		case 'A':
			rx, ok1 := r.number()
			ry, ok2 := r.number()
			rot, ok3 := r.number()
			large, ok4 := r.flag()
			sweep, ok5 := r.flag()
			nx, ok6 := r.number()
			ny, ok7 := r.number()
			if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) {
				return subs
			}
			x, y := ax(nx), ay(ny)
			for _, c := range arcToCubics(cx, cy, rx, ry, rot, large == 1, sweep == 1, x, y) {
				appendCubic(c[0].X, c[0].Y, c[1].X, c[1].Y, c[2].X, c[2].Y)
			}
			lastCmd = 'A'
		default:
			return subs
		}
	}
	return subs
}

func fmtNum(v float64) string {
	r := math.Round(v*100) / 100
	if r == 0 {
		r = 0 // no "-0"
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// SerializePath writes subpaths as minimal absolute SVG path syntax, rounded to 2 decimals.
func SerializePath(subs []Subpath) string {
	var parts []string
	for _, sp := range subs {
		n := len(sp.Points)
		if n == 0 {
			continue
		}
		parts = append(parts, "M "+fmtNum(sp.Points[0].X)+" "+fmtNum(sp.Points[0].Y))
		segs := n - 1
		if sp.Closed {
			segs = n
		}
		for i := 0; i < segs; i++ {
			a, b := sp.Points[i], sp.Points[(i+1)%n]
			line := isSegmentLine(a, b)
			if sp.Closed && i == n-1 && line {
				continue // Z draws the closing line
			}
			if line {
				parts = append(parts, "L "+fmtNum(b.X)+" "+fmtNum(b.Y))
			} else {
				parts = append(parts, "C "+strings.Join([]string{
					fmtNum(a.X + a.OutDx), fmtNum(a.Y + a.OutDy), fmtNum(b.X + b.InDx), fmtNum(b.Y + b.InDy), fmtNum(b.X), fmtNum(b.Y),
				}, " "))
			}
		}
		if sp.Closed {
			parts = append(parts, "Z")
		}
	}
	return strings.Join(parts, " ")
}

// Bounds is the tight bounding box of every curve; ok is false when there are no points.
func Bounds(subs []Subpath) (Box, bool) {
	b := Box{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	grow := func(o Box) {
		b.MinX, b.MinY = math.Min(b.MinX, o.MinX), math.Min(b.MinY, o.MinY)
		b.MaxX, b.MaxY = math.Max(b.MaxX, o.MaxX), math.Max(b.MaxY, o.MaxY)
	}
	for _, sp := range subs {
		n := len(sp.Points)
		if n == 1 {
			p := sp.Points[0]
			grow(Box{p.X, p.Y, p.X, p.Y})
			continue
		}
		segs := n - 1
		if sp.Closed {
			segs = n
		}
		for i := 0; i < segs; i++ {
			a, c := sp.Points[i], sp.Points[(i+1)%n]
			p0, p3 := Vec2{a.X, a.Y}, Vec2{c.X, c.Y}
			if isSegmentLine(a, c) {
				grow(Box{math.Min(p0.X, p3.X), math.Min(p0.Y, p3.Y), math.Max(p0.X, p3.X), math.Max(p0.Y, p3.Y)})
			} else {
				grow(cubicBounds(p0, Vec2{a.X + a.OutDx, a.Y + a.OutDy}, Vec2{c.X + c.InDx, c.Y + c.InDy}, p3))
			}
		}
	}
	if math.IsInf(b.MinX, 1) {
		return Box{}, false
	}
	return b, true
}

// Translate moves every point by (dx, dy).
func Translate(subs []Subpath, dx, dy float64) []Subpath {
	out := Clone(subs)
	for i := range out {
		for j := range out[i].Points {
			out[i].Points[j].X += dx
			out[i].Points[j].Y += dy
		}
	}
	return out
}

// MapRect maps subpaths from the src box onto the dst box (scaling handles too), rounded to 2 decimals.
func MapRect(subs []Subpath, src, dst Rect) []Subpath {
	sx, sy := 1.0, 1.0
	if src.W > 0 {
		sx = dst.W / src.W
	}
	if src.H > 0 {
		sy = dst.H / src.H
	}
	out := Clone(subs)
	for i := range out {
		for j := range out[i].Points {
			p := &out[i].Points[j]
			p.X, p.Y = Round2(dst.X+(p.X-src.X)*sx), Round2(dst.Y+(p.Y-src.Y)*sy)
			p.InDx, p.InDy = Round2(p.InDx*sx), Round2(p.InDy*sy)
			p.OutDx, p.OutDy = Round2(p.OutDx*sx), Round2(p.OutDy*sy)
		}
	}
	return out
}

// Rect is a positioned box (x, y, width, height).
type Rect struct{ X, Y, W, H float64 }

// Round2 rounds to 2 decimals, as the editor does for coordinates.
func Round2(v float64) float64 { return math.Round(v*100) / 100 }

// Clone deep-copies subpaths.
func Clone(subs []Subpath) []Subpath {
	out := make([]Subpath, len(subs))
	for i, sp := range subs {
		out[i] = Subpath{Points: append([]Anchor(nil), sp.Points...), Closed: sp.Closed}
	}
	return out
}

// Fitted is the result of Fit: subpaths moved to start at (0, 0), the box they came from and its viewBox.
type Fitted struct {
	Subpaths         []Subpath
	OffsetX, OffsetY float64
	W, H             float64
	ViewBox          string
}

// Fit moves subpaths so their bounds start at (0, 0), for an <svg> placed at (OffsetX, OffsetY) of size W×H (min 1).
func Fit(subs []Subpath) Fitted {
	b, _ := Bounds(subs)
	w, h := Round2(math.Max(1, b.Width())), Round2(math.Max(1, b.Height()))
	return Fitted{
		Subpaths: Translate(subs, -b.MinX, -b.MinY),
		OffsetX:  b.MinX, OffsetY: b.MinY, W: w, H: h,
		ViewBox: "0 0 " + fmtNum(w) + " " + fmtNum(h),
	}
}

// Ellipse is a closed 4-anchor ellipse.
func Ellipse(cx, cy, rx, ry float64) []Subpath {
	kx, ky := rx*kappa, ry*kappa
	return []Subpath{{Closed: true, Points: []Anchor{
		{X: cx, Y: cy - ry, InDx: -kx, OutDx: kx},
		{X: cx + rx, Y: cy, InDy: -ky, OutDy: ky},
		{X: cx, Y: cy + ry, InDx: kx, OutDx: -kx},
		{X: cx - rx, Y: cy, InDy: ky, OutDy: -ky},
	}}}
}

// RectPath is a closed rectangle, with rounded corners when rx/ry > 0 (ry defaults to rx).
func RectPath(x, y, w, h, rxIn, ryIn float64) []Subpath {
	rx := math.Max(0, math.Min(w/2, rxIn))
	if ryIn == 0 {
		ryIn = rxIn
	}
	ry := math.Max(0, math.Min(h/2, ryIn))
	if rx < 1e-4 || ry < 1e-4 {
		return []Subpath{{Closed: true, Points: []Anchor{straight(x, y), straight(x+w, y), straight(x+w, y+h), straight(x, y+h)}}}
	}
	kx, ky := rx*kappa, ry*kappa
	return []Subpath{{Closed: true, Points: []Anchor{
		{X: x + rx, Y: y, InDx: -kx},
		{X: x + w - rx, Y: y, OutDx: kx},
		{X: x + w, Y: y + ry, InDy: -ky},
		{X: x + w, Y: y + h - ry, OutDy: ky},
		{X: x + w - rx, Y: y + h, InDx: kx},
		{X: x + rx, Y: y + h, OutDx: -kx},
		{X: x, Y: y + h - ry, InDy: ky},
		{X: x, Y: y + ry, OutDy: -ky},
	}}}
}

// Line is an open 2-point subpath.
func Line(x1, y1, x2, y2 float64) []Subpath {
	return []Subpath{{Points: []Anchor{straight(x1, y1), straight(x2, y2)}}}
}

var anyNumberRe = regexp.MustCompile(`[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

// Polygon parses a points attribute (polygon when closed, polyline otherwise).
func Polygon(points string, closed bool) []Subpath {
	nums := anyNumberRe.FindAllString(points, -1)
	if len(nums) < 2 {
		return nil
	}
	var pts []Anchor
	for i := 0; i+1 < len(nums); i += 2 {
		x, _ := strconv.ParseFloat(nums[i], 64)
		y, _ := strconv.ParseFloat(nums[i+1], 64)
		pts = append(pts, straight(x, y))
	}
	return []Subpath{{Points: pts, Closed: closed}}
}
