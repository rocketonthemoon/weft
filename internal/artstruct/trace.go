package artstruct

import (
	"bytes"
	"fmt"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"image"
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"
)

// TraceOptions configures pixel-to-art-struct contour extraction.
type TraceOptions struct {
	Name       string  `json:"name,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Threshold  int     `json:"threshold,omitempty"`  // luminance cutoff 1..254 (default 140)
	SimplifyPx float64 `json:"simplifyPx,omitempty"` // RDP tolerance in source pixels (default 0.55)
	MinAreaPx  float64 `json:"minAreaPx,omitempty"`  // minimum loop shoelace area in px^2 (default 1.2)
	MaxPaths   int     `json:"maxPaths,omitempty"`   // cap on kept contour loops (default 1200)
	InkColor   string  `json:"inkColor,omitempty"`   // hex fill for traced ink (default "#111111")
	PaperColor string  `json:"paperColor,omitempty"` // hex background (default "#ffffff")
}

type pxPt struct {
	X float64
	Y float64
}

type edgeKey struct {
	Kind uint8 // 0 = horizontal edge (cx, cy)->(cx+1, cy); 1 = vertical edge (cx, cy)->(cx, cy+1)
	X    int
	Y    int
}

type contourLoop struct {
	Pts     []pxPt
	AbsArea float64
	MinX    float64
	MinY    float64
	MaxX    float64
	MaxY    float64
	Parent  int
	Root    int
}

// TraceImageToSpec extracts pixel-accurate ink contours from a raster image
// (PNG, JPEG, or GIF) using sub-pixel Marching Squares and builds a validated
// editorial-ink art-struct/1.0 Spec with fill-rule="evenodd" SVG path nodes.
func TraceImageToSpec(imgBytes []byte, opts TraceOptions) (*Spec, error) {
	if len(imgBytes) == 0 {
		return nil, fmt.Errorf("empty image payload")
	}
	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid image dimensions %dx%d", w, h)
	}

	outW := opts.Width
	if outW <= 0 {
		outW = w
	}
	outH := opts.Height
	if outH <= 0 {
		outH = h
	}
	if outW < 64 || outH < 64 {
		scale := math.Max(64.0/float64(outW), 64.0/float64(outH))
		outW = int(math.Round(float64(outW) * scale))
		outH = int(math.Round(float64(outH) * scale))
	}
	thresh := opts.Threshold
	if thresh <= 0 || thresh >= 255 {
		thresh = 140
	}
	simplifyPx := opts.SimplifyPx
	if simplifyPx <= 0 {
		simplifyPx = 0.55
	}
	minAreaPx := opts.MinAreaPx
	if minAreaPx <= 0 {
		minAreaPx = 1.2
	}
	maxPaths := opts.MaxPaths
	if maxPaths <= 0 {
		maxPaths = 1200
	}
	inkColor := strings.TrimSpace(opts.InkColor)
	if inkColor == "" {
		inkColor = "#111111"
	}
	paperColor := strings.TrimSpace(opts.PaperColor)
	if paperColor == "" {
		paperColor = "#ffffff"
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "Traced Ink Illustration"
	}

	// Build a (w+2) x (h+2) luminance field padded with white paper (255)
	// so every dark contour touching image edges closes cleanly.
	gw := w + 2
	gh := h + 2
	lum := make([][]float64, gh)
	for gy := 0; gy < gh; gy++ {
		row := make([]float64, gw)
		for gx := 0; gx < gw; gx++ {
			row[gx] = 255.0
		}
		lum[gy] = row
	}
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			nc := color.NRGBAModel.Convert(img.At(b.Min.X+px, b.Min.Y+py)).(color.NRGBA)
			alpha := float64(nc.A) / 255.0
			r := float64(nc.R)*alpha + 255.0*(1.0-alpha)
			g := float64(nc.G)*alpha + 255.0*(1.0-alpha)
			bl := float64(nc.B)*alpha + 255.0*(1.0-alpha)
			lum[py+1][px+1] = 0.299*r + 0.587*g + 0.114*bl
		}
	}

	tVal := float64(thresh)
	edgePos := make(map[edgeKey]pxPt, (w+h)*4)
	nextEdge := make(map[edgeKey]edgeKey, (w+h)*4)

	interpEdge := func(k edgeKey) pxPt {
		if pt, ok := edgePos[k]; ok {
			return pt
		}
		var x, y float64
		if k.Kind == 0 {
			// Horizontal edge between (X, Y) and (X+1, Y)
			v0 := lum[k.Y][k.X]
			v1 := lum[k.Y][k.X+1]
			f := 0.5
			if d := v1 - v0; math.Abs(d) > 1e-6 {
				f = (tVal - v0) / d
				if f < 0.05 {
					f = 0.05
				} else if f > 0.95 {
					f = 0.95
				}
			}
			x = (float64(k.X) - 0.5) + f
			y = float64(k.Y) - 0.5
		} else {
			// Vertical edge between (X, Y) and (X, Y+1)
			v0 := lum[k.Y][k.X]
			v1 := lum[k.Y+1][k.X]
			f := 0.5
			if d := v1 - v0; math.Abs(d) > 1e-6 {
				f = (tVal - v0) / d
				if f < 0.05 {
					f = 0.05
				} else if f > 0.95 {
					f = 0.95
				}
			}
			x = float64(k.X) - 0.5
			y = (float64(k.Y) - 0.5) + f
		}
		if x < 0 {
			x = 0
		} else if x > float64(w) {
			x = float64(w)
		}
		if y < 0 {
			y = 0
		} else if y > float64(h) {
			y = float64(h)
		}
		pt := pxPt{X: x, Y: y}
		edgePos[k] = pt
		return pt
	}

	// Marching Squares over (w+1) x (h+1) cells.
	// Directed orientation keeps inside (lum <= tVal) on the right side in screen coords.
	for cy := 0; cy <= h; cy++ {
		for cx := 0; cx <= w; cx++ {
			vTL := lum[cy][cx]
			vTR := lum[cy][cx+1]
			vBR := lum[cy+1][cx+1]
			vBL := lum[cy+1][cx]

			mask := 0
			if vTL <= tVal {
				mask |= 8
			}
			if vTR <= tVal {
				mask |= 4
			}
			if vBR <= tVal {
				mask |= 2
			}
			if vBL <= tVal {
				mask |= 1
			}
			if mask == 0 || mask == 15 {
				continue
			}

			eTop := edgeKey{Kind: 0, X: cx, Y: cy}
			eRight := edgeKey{Kind: 1, X: cx + 1, Y: cy}
			eBottom := edgeKey{Kind: 0, X: cx, Y: cy + 1}
			eLeft := edgeKey{Kind: 1, X: cx, Y: cy}

			addSeg := func(a, b edgeKey) {
				interpEdge(a)
				interpEdge(b)
				nextEdge[a] = b
			}

			switch mask {
			case 1:
				addSeg(eLeft, eBottom)
			case 2:
				addSeg(eBottom, eRight)
			case 3:
				addSeg(eLeft, eRight)
			case 4:
				addSeg(eRight, eTop)
			case 5:
				avg := 0.25 * (vTL + vTR + vBR + vBL)
				if avg <= tVal {
					addSeg(eLeft, eTop)
					addSeg(eRight, eBottom)
				} else {
					addSeg(eRight, eTop)
					addSeg(eLeft, eBottom)
				}
			case 6:
				addSeg(eBottom, eTop)
			case 7:
				addSeg(eLeft, eTop)
			case 8:
				addSeg(eTop, eLeft)
			case 9:
				addSeg(eTop, eBottom)
			case 10:
				avg := 0.25 * (vTL + vTR + vBR + vBL)
				if avg <= tVal {
					addSeg(eTop, eRight)
					addSeg(eBottom, eLeft)
				} else {
					addSeg(eTop, eLeft)
					addSeg(eBottom, eRight)
				}
			case 11:
				addSeg(eTop, eRight)
			case 12:
				addSeg(eRight, eLeft)
			case 13:
				addSeg(eRight, eBottom)
			case 14:
				addSeg(eBottom, eLeft)
			}
		}
	}

	// Stitch directed edge cycles into closed polygon loops.
	visited := make(map[edgeKey]bool, len(nextEdge))
	var loops []contourLoop

	keys := make([]edgeKey, 0, len(nextEdge))
	for k := range nextEdge {
		keys = append(keys, k)
	}
	// Deterministic traversal order across platforms
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Y != keys[j].Y {
			return keys[i].Y < keys[j].Y
		}
		if keys[i].X != keys[j].X {
			return keys[i].X < keys[j].X
		}
		return keys[i].Kind < keys[j].Kind
	})

	for _, start := range keys {
		if visited[start] {
			continue
		}
		var raw []pxPt
		cur := start
		steps := 0
		maxSteps := len(nextEdge) + 4
		closed := false
		for steps < maxSteps {
			visited[cur] = true
			raw = append(raw, edgePos[cur])
			nxt, ok := nextEdge[cur]
			if !ok {
				break
			}
			cur = nxt
			steps++
			if cur == start {
				closed = true
				break
			}
			if visited[cur] {
				break
			}
		}
		if !closed || len(raw) < 3 {
			continue
		}
		absArea := math.Abs(shoelaceArea(raw))
		if absArea < minAreaPx {
			continue
		}
		simp := simplifyClosedPolygon(raw, simplifyPx)
		if len(simp) < 3 {
			continue
		}
		minX, minY, maxX, maxY := bboxOfPts(simp)
		loops = append(loops, contourLoop{
			Pts:     simp,
			AbsArea: absArea,
			MinX:    minX,
			MinY:    minY,
			MaxX:    maxX,
			MaxY:    maxY,
			Parent:  -1,
			Root:    -1,
		})
	}

	if len(loops) == 0 {
		return nil, fmt.Errorf("no dark ink contours found below luminance threshold %d", thresh)
	}

	// Sort descending by area and cap if needed so small specular noise falls off first.
	sort.Slice(loops, func(i, j int) bool {
		return loops[i].AbsArea > loops[j].AbsArea
	})
	if len(loops) > maxPaths {
		loops = loops[:maxPaths]
	}

	// Resolve containment hierarchy so outer dark silhouettes own their nested white holes/islands.
	for i := range loops {
		for j := i - 1; j >= 0; j-- {
			if loops[i].MinX < loops[j].MinX || loops[i].MaxX > loops[j].MaxX ||
				loops[i].MinY < loops[j].MinY || loops[i].MaxY > loops[j].MaxY {
				continue
			}
			if pointInPoly(loops[i].Pts[0], loops[j].Pts) {
				loops[i].Parent = j
				break
			}
		}
		if loops[i].Parent == -1 {
			loops[i].Root = i
		} else {
			loops[i].Root = loops[loops[i].Parent].Root
		}
	}

	// Collect subpaths per top-level root component.
	type rootComponent struct {
		rootIdx int
		indices []int
		minX    float64
		minY    float64
		maxX    float64
		maxY    float64
		area    float64
	}
	byRoot := make(map[int]*rootComponent)
	var rootOrder []*rootComponent
	for i := range loops {
		r := loops[i].Root
		comp, ok := byRoot[r]
		if !ok {
			comp = &rootComponent{
				rootIdx: r,
				minX:    loops[r].MinX,
				minY:    loops[r].MinY,
				maxX:    loops[r].MaxX,
				maxY:    loops[r].MaxY,
				area:    loops[r].AbsArea,
			}
			byRoot[r] = comp
			rootOrder = append(rootOrder, comp)
		}
		comp.indices = append(comp.indices, i)
	}

	// Separate primary large silhouette root(s) vs secondary detail roots into semantic MassNodes.
	// Keeping each root together with all nested descendants preserves fillRule="evenodd" fidelity.
	totalDarkArea := 0.0
	for _, c := range rootOrder {
		totalDarkArea += c.area
	}

	var primaryIndices, upperIndices, midIndices, lowerIndices []int
	primaryAreaCutoff := rootOrder[0].area * 0.25
	if totalDarkArea > 0 && rootOrder[0].area < totalDarkArea*0.35 {
		primaryAreaCutoff = rootOrder[0].area * 0.15
	}

	for idx, c := range rootOrder {
		if idx == 0 || c.area >= primaryAreaCutoff {
			primaryIndices = append(primaryIndices, c.indices...)
			continue
		}
		cyNorm := ((c.minY + c.maxY) * 0.5) / float64(h)
		if cyNorm < 0.44 {
			upperIndices = append(upperIndices, c.indices...)
		} else if cyNorm < 0.72 {
			midIndices = append(midIndices, c.indices...)
		} else {
			lowerIndices = append(lowerIndices, c.indices...)
		}
	}

	buildPathNode := func(id, role, nameLabel string, indices []int, z int, budget float64) *MassNode {
		if len(indices) == 0 {
			return nil
		}
		minX, minY := float64(w), float64(h)
		maxX, maxY := 0.0, 0.0
		var dBuf strings.Builder
		for idx, li := range indices {
			lp := loops[li]
			if lp.MinX < minX {
				minX = lp.MinX
			}
			if lp.MinY < minY {
				minY = lp.MinY
			}
			if lp.MaxX > maxX {
				maxX = lp.MaxX
			}
			if lp.MaxY > maxY {
				maxY = lp.MaxY
			}
			if idx > 0 {
				dBuf.WriteByte(' ')
			}
			writeNormSubpath(&dBuf, lp.Pts, w, h)
		}
		nx := clampUnit(minX / float64(w))
		ny := clampUnit(minY / float64(h))
		nw := clampUnit((maxX - minX) / float64(w))
		nh := clampUnit((maxY - minY) / float64(h))
		if nw < 0.005 {
			nw = 0.005
		}
		if nh < 0.005 {
			nh = 0.005
		}
		return &MassNode{
			ID:                  id,
			Name:                nameLabel,
			Kind:                "actor",
			PlaneID:             "plane-ink",
			Z:                   z,
			Bounds:              Bounds{X: round4(nx), Y: round4(ny), W: round4(nw), H: round4(nh)},
			Shape:               "path",
			PathD:               dBuf.String(),
			Fill:                inkColor,
			FillRule:            "evenodd",
			ValueRange:          [2]float64{0.02, 0.12},
			Edge:                "hard",
			ContrastBudget:      budget,
			NegativeSpaceBuffer: 0,
			OccludesAllowed:     true,
		}
	}

	actors := make([]MassNode, 0, 4)
	climaxID := "ink-primary"
	if n := buildPathNode("ink-primary", "actor", "Primary Ink Silhouette & Linework", primaryIndices, 10, 0.98); n != nil {
		n.Landmarks = map[string]Pt2{
			"top":    {X: round4(n.Bounds.X + n.Bounds.W*0.5), Y: round4(clampUnit(n.Bounds.Y + n.Bounds.H*0.2))},
			"center": {X: round4(n.Bounds.X + n.Bounds.W*0.5), Y: round4(clampUnit(n.Bounds.Y + n.Bounds.H*0.55))},
		}
		actors = append(actors, *n)
	}
	if n := buildPathNode("ink-upper-details", "actor", "Upper Ink Accents", upperIndices, 12, 0.86); n != nil {
		actors = append(actors, *n)
	}
	if n := buildPathNode("ink-mid-details", "actor", "Mid Ink Details", midIndices, 14, 0.82); n != nil {
		actors = append(actors, *n)
	}
	if n := buildPathNode("ink-lower-details", "actor", "Lower Ink Details", lowerIndices, 16, 0.78); n != nil {
		actors = append(actors, *n)
	}

	spec := &Spec{
		Version: Version,
		Seed:    1729,
		Rev:     1,
		Title:   name,
		Frame: Frame{
			Width:      outW,
			Height:     outH,
			PresetID:   "traced-ink",
			Projection: "orthographic",
			HorizonY:   0.72,
			Grain:      "paper",
			Bg:         paperColor,
		},
		Layout: Layout{
			Planes: []Plane{
				{ID: "plane-paper", Z: 0, BaseValue: 0.98, TempShift: 0, AmbientFog: 0, Fill: paperColor},
				{ID: "plane-ink", Z: 10, BaseValue: 0.08, TempShift: 0, AmbientFog: 0, Fill: inkColor},
			},
			Groups: []MassNode{
				{
					ID:              "paper-ground",
					Name:            "Clean Paper Sheet",
					Kind:            "mass",
					PlaneID:         "plane-paper",
					Z:               0,
					Bounds:          Bounds{X: 0, Y: 0, W: 1, H: 1},
					Shape:           "rect",
					Fill:            paperColor,
					ValueRange:      [2]float64{0.96, 1.0},
					Edge:            "hard",
					ContrastBudget:  0.10,
					OccludesAllowed: true,
				},
			},
			Actors: actors,
			Vectors: []VectorRay{
				{
					ID:     "focal-anchor",
					Kind:   "gesture",
					From:   climaxID + "#top",
					To:     climaxID + "#center",
					Weight: 0.7,
				},
			},
		},
		Light: Light{
			Sources: []LightSource{
				{
					ID:           "flat-editorial",
					Kind:         "key",
					AzimuthDeg:   -45,
					ElevationDeg: 75,
					ColorTempK:   5500,
					Intensity:    0.92,
					Falloff:      "sharp",
				},
			},
			AmbientValue: 0.95,
		},
		Medium: Medium{
			Style:      "editorial-ink",
			EdgeBlurPx: 0,
			BrushScale: 0.6,
			Palette:    []string{paperColor, inkColor, "#525252"},
		},
		Intent: Intent{
			ClimaxNode:    climaxID,
			FocalPriority: []string{climaxID},
			NarrativeBeat: fmt.Sprintf("Pixel-traced editorial ink contours (%dx%d, threshold %d, %d loops)", w, h, thresh, len(loops)),
			Constraints: Constraints{
				EnforceContrastHierarchy: true,
				EnforceNegativeSpace:     true,
				CheckTangents:            false,
				EnforceDepthAttenuation:  false,
			},
		},
	}

	rep := Validate(spec)
	if !rep.Valid {
		return nil, fmt.Errorf("traced spec validation failed: %s", rep.Errors[0].Message)
	}
	return spec, nil
}

func shoelaceArea(pts []pxPt) float64 {
	n := len(pts)
	if n < 3 {
		return 0
	}
	sum := 0.0
	for i := 0; i < n; i++ {
		j := (i + 1) % n
		sum += pts[i].X*pts[j].Y - pts[j].X*pts[i].Y
	}
	return 0.5 * sum
}

func bboxOfPts(pts []pxPt) (minX, minY, maxX, maxY float64) {
	minX, minY = pts[0].X, pts[0].Y
	maxX, maxY = pts[0].X, pts[0].Y
	for _, p := range pts[1:] {
		if p.X < minX {
			minX = p.X
		}
		if p.X > maxX {
			maxX = p.X
		}
		if p.Y < minY {
			minY = p.Y
		}
		if p.Y > maxY {
			maxY = p.Y
		}
	}
	return
}

func pointInPoly(p pxPt, poly []pxPt) bool {
	inside := false
	n := len(poly)
	j := n - 1
	for i := 0; i < n; i++ {
		xi, yi := poly[i].X, poly[i].Y
		xj, yj := poly[j].X, poly[j].Y
		if ((yi > p.Y) != (yj > p.Y)) && (p.X < (xj-xi)*(p.Y-yi)/(yj-yi+1e-12)+xi) {
			inside = !inside
		}
		j = i
	}
	return inside
}

func simplifyClosedPolygon(pts []pxPt, eps float64) []pxPt {
	n := len(pts)
	if n <= 4 || eps <= 0 {
		return pts
	}
	// Find two farthest opposite points to split the closed ring into two open polylines.
	p0 := pts[0]
	farIdx := 0
	maxD2 := -1.0
	for i := 1; i < n; i++ {
		dx := pts[i].X - p0.X
		dy := pts[i].Y - p0.Y
		if d2 := dx*dx + dy*dy; d2 > maxD2 {
			maxD2 = d2
			farIdx = i
		}
	}
	if farIdx == 0 || farIdx >= n-1 {
		return rdpOpen(pts, eps)
	}
	firstHalf := rdpOpen(pts[:farIdx+1], eps)
	secondSlice := make([]pxPt, 0, n-farIdx+1)
	secondSlice = append(secondSlice, pts[farIdx:]...)
	secondSlice = append(secondSlice, pts[0])
	secondHalf := rdpOpen(secondSlice, eps)

	out := make([]pxPt, 0, len(firstHalf)+len(secondHalf))
	out = append(out, firstHalf[:len(firstHalf)-1]...)
	out = append(out, secondHalf[:len(secondHalf)-1]...)
	if len(out) < 3 {
		return pts
	}
	return out
}

func rdpOpen(pts []pxPt, eps float64) []pxPt {
	n := len(pts)
	if n <= 2 {
		return pts
	}
	a := pts[0]
	b := pts[n-1]
	maxDist := 0.0
	idx := 0
	for i := 1; i < n-1; i++ {
		d := perpDist(pts[i], a, b)
		if d > maxDist {
			maxDist = d
			idx = i
		}
	}
	if maxDist > eps {
		left := rdpOpen(pts[:idx+1], eps)
		right := rdpOpen(pts[idx:], eps)
		out := make([]pxPt, 0, len(left)+len(right)-1)
		out = append(out, left[:len(left)-1]...)
		out = append(out, right...)
		return out
	}
	return []pxPt{a, b}
}

func perpDist(p, a, b pxPt) float64 {
	dx := b.X - a.X
	dy := b.Y - a.Y
	len2 := dx*dx + dy*dy
	if len2 < 1e-12 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / len2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	px := a.X + t*dx
	py := a.Y + t*dy
	return math.Hypot(p.X-px, p.Y-py)
}

func writeNormSubpath(sb *strings.Builder, pts []pxPt, w, h int) {
	fw := float64(w)
	fh := float64(h)
	for i, p := range pts {
		nx := round4(clampUnit(p.X / fw))
		ny := round4(clampUnit(p.Y / fh))
		if i == 0 {
			sb.WriteByte('M')
		} else {
			sb.WriteString(" L")
		}
		sb.WriteString(strconv.FormatFloat(nx, 'f', -1, 64))
		sb.WriteByte(' ')
		sb.WriteString(strconv.FormatFloat(ny, 'f', -1, 64))
	}
	sb.WriteString(" Z")
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

