package artstruct

import (
	"fmt"
	"html"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// StrokePt is one control point in canvas pixel space with normalized stylus pressure.
type StrokePt struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Pressure float64 `json:"pressure"`
}

// BrushPass represents one deterministic stroke pass executed by Playground's canvas brush engine.
type BrushPass struct {
	LayerName    string     `json:"layerName"`
	BlendMode    string     `json:"blendMode,omitempty"` // "source-over" | "multiply" | "soft-light" | "overlay" | "screen"
	LayerOpacity float64    `json:"layerOpacity,omitempty"`
	Preset       string     `json:"preset"` // "sfumato" | "oil" | "charcoal" | "liner" | "watercolor"
	Color        string     `json:"color"`
	Size         float64    `json:"size"`
	Flow         float64    `json:"flow"`
	Opacity      float64    `json:"opacity"`
	Hardness     float64    `json:"hardness"`
	Grain        float64    `json:"grain"`
	Points       []StrokePt `json:"points"`
}

// CompileResult bundles all deterministic outputs derived from an art-struct/1.0 Spec.
type CompileResult struct {
	StructureSVG string      `json:"structureSvg"`
	ValueSVG     string      `json:"valueSvg"`
	PainterlySVG string      `json:"painterlySvg"`
	BrushPlan    []BrushPass `json:"brushPlan"`
}

// CompileAll deterministically produces Structure, Value, Painterly SVGs and seeded BrushPlan from spec.
func CompileAll(spec *Spec) CompileResult {
	if spec == nil {
		return CompileResult{}
	}
	return CompileResult{
		StructureSVG: CompileStructureSVG(spec),
		ValueSVG:     CompileValueSVG(spec),
		PainterlySVG: CompilePainterlySVG(spec),
		BrushPlan:    CompileBrushPlan(spec),
	}
}

func frameDims(spec *Spec) (float64, float64) {
	w := float64(spec.Frame.Width)
	h := float64(spec.Frame.Height)
	if w <= 0 {
		w = 1200
	}
	if h <= 0 {
		h = 1600
	}
	return w, h
}

func sortedNodes(spec *Spec) []MassNode {
	out := make([]MassNode, 0, len(spec.Layout.Groups)+len(spec.Layout.Actors))
	out = append(out, spec.Layout.Groups...)
	out = append(out, spec.Layout.Actors...)
	slices.SortStableFunc(out, func(a, b MassNode) int {
		if a.Z != b.Z {
			return a.Z - b.Z
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func nodeMap(spec *Spec) map[string]MassNode {
	m := make(map[string]MassNode, len(spec.Layout.Groups)+len(spec.Layout.Actors))
	for _, g := range spec.Layout.Groups {
		m[g.ID] = g
	}
	for _, a := range spec.Layout.Actors {
		m[a.ID] = a
	}
	return m
}

func keyLightVector(spec *Spec) (dx, dy float64, key *LightSource) {
	for i := range spec.Light.Sources {
		if spec.Light.Sources[i].Kind == "key" {
			key = &spec.Light.Sources[i]
			break
		}
	}
	if key == nil && len(spec.Light.Sources) > 0 {
		key = &spec.Light.Sources[0]
	}
	az := 225.0
	if key != nil {
		az = key.AzimuthDeg
	}
	rad := az * math.Pi / 180.0
	return math.Cos(rad), math.Sin(rad), key
}

func sanitizeSVGIdent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "node"
	}
	return res
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// CompileStructureSVG renders bounding frames, negative space margin, z badges, sightlines, and light gizmo.
func CompileStructureSVG(spec *Spec) string {
	w, h := frameDims(spec)
	nodes := sortedNodes(spec)
	nmap := nodeMap(spec)
	lx, ly, _ := keyLightVector(spec)

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">`, w, h, w, h)
	b.WriteString(`<defs>`)
	b.WriteString(`<marker id="as-arrow" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse"><path d="M 0 1 L 10 5 L 0 9 z" fill="#3b66f5"/></marker>`)
	b.WriteString(`</defs>`)

	if spec.Frame.HorizonY > 0 && spec.Frame.HorizonY < 1 {
		hy := spec.Frame.HorizonY * h
		fmt.Fprintf(&b, `<line x1="0" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#94a3b8" stroke-width="1.5" stroke-dasharray="8 6" opacity="0.7"/>`, hy, w, hy)
	}

	// Rule-of-thirds construction lines.
	for _, f := range []float64{1.0 / 3.0, 2.0 / 3.0} {
		fmt.Fprintf(&b, `<line x1="%.1f" y1="0" x2="%.1f" y2="%.1f" stroke="#cbd5e1" stroke-width="1" opacity="0.35"/>`, w*f, w*f, h)
		fmt.Fprintf(&b, `<line x1="0" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#cbd5e1" stroke-width="1" opacity="0.35"/>`, h*f, w, h*f)
	}

	for _, n := range nodes {
		nx, ny, nw, nh := n.Bounds.X*w, n.Bounds.Y*h, n.Bounds.W*w, n.Bounds.H*h
		isFocal := n.ID == spec.Intent.ClimaxNode
		strokeCol := "#475569"
		strokeW := 1.6
		if isFocal {
			strokeCol = "#e0533c"
			strokeW = 2.6
			if n.NegativeSpaceBuffer > 0 {
				pad := n.NegativeSpaceBuffer
				bx := math.Max(0, n.Bounds.X-pad) * w
				by := math.Max(0, n.Bounds.Y-pad) * h
				bw := math.Min(1, n.Bounds.W+2*pad) * w
				bh := math.Min(1, n.Bounds.H+2*pad) * h
				fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="14" fill="none" stroke="#e0533c" stroke-width="1.4" stroke-dasharray="6 5" opacity="0.55"/>`, bx, by, bw, bh)
			}
		} else if n.Kind == "actor" {
			strokeCol = "#3b66f5"
			strokeW = 2.0
		}

		fmt.Fprintf(&b, `<rect data-as-node="%s" x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="6" fill="rgba(59,102,245,0.06)" stroke="%s" stroke-width="%.1f"/>`,
			html.EscapeString(n.ID), nx, ny, nw, nh, strokeCol, strokeW)

		if n.Shape == "ellipse" || n.Shape == "" {
			fmt.Fprintf(&b, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="none" stroke="%s" stroke-width="1.2" stroke-dasharray="4 4" opacity="0.65"/>`,
				nx+nw/2, ny+nh/2, nw/2, nh/2, strokeCol)
		}

		for _, lk := range slices.Sorted(maps.Keys(n.Landmarks)) {
			pt := n.Landmarks[lk]
			fmt.Fprintf(&b, `<circle data-as-landmark="%s#%s" cx="%.1f" cy="%.1f" r="4" fill="%s" stroke="#ffffff" stroke-width="1.5"/>`,
				html.EscapeString(n.ID), html.EscapeString(lk), pt.X*w, pt.Y*h, strokeCol)
		}

		// Z-index & contrast badge.
		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="54" height="20" rx="5" fill="%s"/>`, nx+4, ny+4, strokeCol)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" fill="#ffffff" font-family="ui-monospace,monospace" font-size="11" font-weight="600">z%d %.0f%%</text>`,
			nx+9, ny+18, n.Z, n.ContrastBudget*100)
	}

	// Sightline & gesture rays.
	for _, v := range spec.Layout.Vectors {
		p1, ok1 := ResolveEndpoint(v.From, nmap)
		p2, ok2 := ResolveEndpoint(v.To, nmap)
		if !ok1 || !ok2 {
			continue
		}
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#3b66f5" stroke-width="2" stroke-dasharray="7 4" marker-end="url(#as-arrow)" opacity="0.88"/>`,
			p1.X*w, p1.Y*h, p2.X*w, p2.Y*h)
	}

	// Key light handle indicator in corner -> direction vector.
	kx := (0.5 + lx*0.36) * w
	ky := (0.5 + ly*0.36) * h
	fmt.Fprintf(&b, `<g data-as-light="key"><line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="#f59e0b" stroke-width="2" stroke-dasharray="4 4"/><circle cx="%.1f" cy="%.1f" r="14" fill="#fef3c7" stroke="#f59e0b" stroke-width="2.5"/><circle cx="%.1f" cy="%.1f" r="5" fill="#f59e0b"/></g>`,
		w*0.5, h*0.5, kx, ky, kx, ky, kx, ky)

	b.WriteString(`</svg>`)
	return b.String()
}

// CompileValueSVG generates a deterministic grayscale chiaroscuro Notan block-in preview.
func CompileValueSVG(spec *Spec) string {
	w, h := frameDims(spec)
	nodes := sortedNodes(spec)
	lx, ly, _ := keyLightVector(spec)

	planes := slices.Clone(spec.Layout.Planes)
	slices.SortStableFunc(planes, func(a, b Plane) int { return a.Z - b.Z })

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">`, w, h, w, h)
	b.WriteString(`<defs>`)
	b.WriteString(`<filter id="as-val-blur" x="-20%" y="-20%" width="140%" height="140%"><feGaussianBlur stdDeviation="12"/></filter>`)
	b.WriteString(`<filter id="as-val-soft" x="-15%" y="-15%" width="130%" height="130%"><feGaussianBlur stdDeviation="5"/></filter>`)
	for i, n := range nodes {
		cxPct := clamp01(0.5 + lx*0.28)
		cyPct := clamp01(0.5 + ly*0.28)
		hi := int(math.Round(clamp01(n.ValueRange[1]) * 255))
		lo := int(math.Round(clamp01(n.ValueRange[0]) * 255))
		mid := (hi*2 + lo) / 3
		fmt.Fprintf(&b, `<radialGradient id="as-vg-%d" cx="%.2f" cy="%.2f" r="0.68"><stop offset="0%%" stop-color="rgb(%d,%d,%d)"/><stop offset="55%%" stop-color="rgb(%d,%d,%d)"/><stop offset="100%%" stop-color="rgb(%d,%d,%d)"/></radialGradient>`,
			i, cxPct, cyPct, hi, hi, hi, mid, mid, mid, lo, lo, lo)
	}
	b.WriteString(`</defs>`)

	baseFloor := int(math.Round(clamp01(spec.Light.AmbientValue) * 255))
	fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="rgb(%d,%d,%d)"/>`, w, h, baseFloor, baseFloor, baseFloor)

	for idx, p := range planes {
		v := int(math.Round(clamp01(p.BaseValue) * 255))
		top := (float64(idx) / float64(max(1, len(planes)))) * h * 0.48
		fmt.Fprintf(&b, `<rect x="0" y="%.1f" width="%.0f" height="%.1f" fill="rgb(%d,%d,%d)" opacity="0.6"/>`,
			top, w, h-top, v, v, v)
	}

	for i, n := range nodes {
		filt := ""
		switch n.Edge {
		case "sfumato", "lost-and-found":
			filt = ` filter="url(#as-val-blur)"`
		case "soft":
			filt = ` filter="url(#as-val-soft)"`
		}
		writeShapeElement(&b, n, w, h, fmt.Sprintf("url(#as-vg-%d)", i), filt)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// CompilePainterlySVG emits a layered, Weft-sanitizer-safe chiaroscuro vector illustration.
func CompilePainterlySVG(spec *Spec) string {
	w, h := frameDims(spec)
	nodes := sortedNodes(spec)
	lx, ly, key := keyLightVector(spec)

	planes := slices.Clone(spec.Layout.Planes)
	slices.SortStableFunc(planes, func(a, b Plane) int { return a.Z - b.Z })

	bg := spec.Frame.Bg
	isInk := spec.Medium.Style == "editorial-ink" ||
		spec.Medium.Style == "editorial-color" ||
		spec.Medium.Style == "flat-vector" ||
		spec.Medium.Style == "duotone-vector"
	if bg == "" {
		if isInk {
			bg = "#ffffff"
		} else {
			bg = "#2b241d"
		}
	}
	blurBase := spec.Medium.EdgeBlurPx
	if blurBase <= 0 {
		blurBase = 4.0
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">`, w, h, w, h)
	keyWarmth := "#f6dfb6"
	if key != nil && key.ColorTempK >= 5800 {
		keyWarmth = "#dce9ff"
	}
	if !isInk {
		b.WriteString(`<defs>`)
		fmt.Fprintf(&b, `<filter id="as-blur-sfumato" x="-25%%" y="-25%%" width="150%%" height="150%%"><feGaussianBlur stdDeviation="%.1f"/></filter>`, blurBase*2.4)
		fmt.Fprintf(&b, `<filter id="as-blur-soft" x="-15%%" y="-15%%" width="130%%" height="130%%"><feGaussianBlur stdDeviation="%.1f"/></filter>`, blurBase)
		fmt.Fprintf(&b, `<filter id="as-blur-rim" x="-10%%" y="-10%%" width="120%%" height="120%%"><feGaussianBlur stdDeviation="%.1f"/></filter>`, math.Max(1.2, blurBase*0.5))
		fmt.Fprintf(&b, `<radialGradient id="as-key-atmo" cx="%.2f" cy="%.2f" r="0.72"><stop offset="0%%" stop-color="%s" stop-opacity="0.22"/><stop offset="65%%" stop-color="%s" stop-opacity="0.06"/><stop offset="100%%" stop-color="#000000" stop-opacity="0.28"/></radialGradient>`,
			clamp01(0.5+lx*0.32), clamp01(0.5+ly*0.32), keyWarmth, keyWarmth)
		for _, n := range nodes {
			sid := sanitizeSVGIdent(n.ID)
			base := nonEmptyColor(n.Fill, "#8d6846")
			shad := nonEmptyColor(n.ShadowFill, "#2c2118")
			rim := nonEmptyColor(n.RimFill, keyWarmth)
			cx := clamp01(0.5 + lx*0.26)
			cy := clamp01(0.5 + ly*0.26)
			fmt.Fprintf(&b, `<radialGradient id="as-grad-%s" cx="%.2f" cy="%.2f" r="0.65"><stop offset="0%%" stop-color="%s"/><stop offset="28%%" stop-color="%s"/><stop offset="100%%" stop-color="%s"/></radialGradient>`,
				sid, cx, cy, rim, base, shad)
		}
		b.WriteString(`</defs>`)
	}

	if bg != "transparent" {
		fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="%s"/>`, w, h, html.EscapeString(bg))
	}

	// Atmospheric depth planes (skip translucent wash layers on clean editorial paper).
	if !isInk {
		for i, p := range planes {
			fill := nonEmptyColor(p.Fill, "#4b5a69")
			top := (float64(i) / float64(max(1, len(planes)))) * h * 0.45
			op := 0.35 + p.AmbientFog*0.4
			fmt.Fprintf(&b, `<rect x="0" y="%.1f" width="%.0f" height="%.1f" fill="%s" opacity="%.2f"/>`,
				top, w, h-top, html.EscapeString(fill), clamp01(op))
		}
	}

	// Layer each mass/actor cleanly in pixel space.
	for _, n := range nodes {
		sid := sanitizeSVGIdent(n.ID)
		filt := ""
		if !isInk {
			switch n.Edge {
			case "sfumato", "lost-and-found":
				filt = ` filter="url(#as-blur-sfumato)"`
			case "soft":
				filt = ` filter="url(#as-blur-soft)"`
			}
		}
		fillVal := fmt.Sprintf("url(#as-grad-%s)", sid)
		if isInk {
			if strings.TrimSpace(n.Fill) != "" {
				fillVal = html.EscapeString(n.Fill)
			} else if strings.TrimSpace(n.Stroke) != "" {
				fillVal = "none"
			} else {
				fillVal = "#111111"
			}
		}
		extra := filt + shapePaintAttrs(n)
		writeShapeElement(&b, n, w, h, fillVal, extra)

		if !isInk {
			// Landmark facial/figure accents for crisp focal storytelling.
			if eyes, ok := n.Landmarks["eyes"]; ok {
				ex, ey := eyes.X*w, eyes.Y*h
				dx := n.Bounds.W * w * 0.14
				fmt.Fprintf(&b, `<g fill="#1c140f" opacity="0.82" filter="url(#as-blur-rim)"><ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/><ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f"/></g>`,
					ex-dx, ey, math.Max(4, dx*0.42), math.Max(2.5, dx*0.24),
					ex+dx, ey, math.Max(4, dx*0.42), math.Max(2.5, dx*0.24))
			}
			if mouth, ok := n.Landmarks["mouth"]; ok {
				mx, my := mouth.X*w, mouth.Y*h
				mw := n.Bounds.W * w * 0.14
				fmt.Fprintf(&b, `<path d="M %.1f %.1f Q %.1f %.1f %.1f %.1f" fill="none" stroke="#47271c" stroke-width="%.1f" stroke-linecap="round" opacity="0.86"/>`,
					mx-mw, my, mx, my+mw*0.26, mx+mw, my-mw*0.04, math.Max(2.2, mw*0.09))
			}
		}
	}

	if !isInk {
		// Subtle atmospheric glaze pass.
		fmt.Fprintf(&b, `<rect width="%.0f" height="%.0f" fill="url(#as-key-atmo)"/>`, w, h)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func shapePaintAttrs(n MassNode) string {
	var b strings.Builder
	if strings.TrimSpace(n.FillRule) != "" {
		fmt.Fprintf(&b, ` fill-rule="%s"`, html.EscapeString(n.FillRule))
	}
	if strings.TrimSpace(n.Stroke) != "" {
		sw := n.StrokeWidth
		if sw <= 0 {
			sw = 2.5
		}
		capMode := n.StrokeLinecap
		if capMode == "" {
			capMode = "round"
		}
		fmt.Fprintf(&b, ` stroke="%s" stroke-width="%.2f" stroke-linecap="%s" stroke-linejoin="round"`,
			html.EscapeString(n.Stroke), sw, html.EscapeString(capMode))
	}
	return b.String()
}

var reSVGPathToken = regexp.MustCompile(`[A-Za-z]|[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)

// scalePathD converts normalized [0..1] SVG path commands into pixel coordinates (w x h)
// so stroke-width and filter stdDeviation evaluate directly in canvas pixels cleanly.
func scalePathD(d string, w, h float64) string {
	tokens := reSVGPathToken.FindAllString(d, -1)
	if len(tokens) == 0 {
		return d
	}
	var out strings.Builder
	var cmd byte = 'M'
	paramIdx := 0
	for _, tok := range tokens {
		if len(tok) == 1 && ((tok[0] >= 'A' && tok[0] <= 'Z') || (tok[0] >= 'a' && tok[0] <= 'z')) {
			cmd = tok[0]
			paramIdx = 0
			if out.Len() > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(tok)
			continue
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			continue
		}
		scaled := v
		switch cmd {
		case 'H', 'h':
			scaled = v * w
		case 'V', 'v':
			scaled = v * h
		case 'A', 'a':
			// A rx ry x-axis-rotation large-arc-flag sweep-flag x y
			slot := paramIdx % 7
			switch slot {
			case 0, 5:
				scaled = v * w
			case 1, 6:
				scaled = v * h
			}
		default:
			if paramIdx%2 == 0 {
				scaled = v * w
			} else {
				scaled = v * h
			}
		}
		paramIdx++
		out.WriteByte(' ')
		out.WriteString(strconv.FormatFloat(math.Round(scaled*100)/100, 'f', -1, 64))
	}
	return out.String()
}

func writeShapeElement(b *strings.Builder, n MassNode, w, h float64, fill, extraAttrs string) {
	nx, ny, nw, nh := n.Bounds.X*w, n.Bounds.Y*h, n.Bounds.W*w, n.Bounds.H*h
	switch n.Shape {
	case "rect":
		fmt.Fprintf(b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="8" fill="%s"%s/>`, nx, ny, nw, nh, fill, extraAttrs)
	case "polygon":
		if len(n.Points) >= 3 {
			var pts []string
			for _, pt := range n.Points {
				pts = append(pts, fmt.Sprintf("%.1f,%.1f", pt.X*w, pt.Y*h))
			}
			fmt.Fprintf(b, `<polygon points="%s" fill="%s"%s/>`, strings.Join(pts, " "), fill, extraAttrs)
			return
		}
		fmt.Fprintf(b, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="%s"%s/>`, nx+nw/2, ny+nh/2, nw/2, nh/2, fill, extraAttrs)
	case "path":
		fmt.Fprintf(b, `<path d="%s" fill="%s"%s/>`, html.EscapeString(scalePathD(n.PathD, w, h)), fill, extraAttrs)
	default: // "ellipse"
		fmt.Fprintf(b, `<ellipse cx="%.1f" cy="%.1f" rx="%.1f" ry="%.1f" fill="%s"%s/>`, nx+nw/2, ny+nh/2, nw/2, nh/2, fill, extraAttrs)
	}
}

func nonEmptyColor(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

// CompileBrushPlan emits a deterministic, seeded sequence of Playground brush passes.
func CompileBrushPlan(spec *Spec) []BrushPass {
	w, h := frameDims(spec)
	minDim := math.Min(w, h)
	scale := spec.Medium.BrushScale
	if scale <= 0 {
		scale = 1.0
	}
	nodes := sortedNodes(spec)
	lx, ly, _ := keyLightVector(spec)

	var passes []BrushPass

	// 1. Atmospheric planes underwash.
	planes := slices.Clone(spec.Layout.Planes)
	slices.SortStableFunc(planes, func(a, b Plane) int { return a.Z - b.Z })
	for i, p := range planes {
		y := (float64(i)/float64(max(1, len(planes)))*0.5 + 0.12) * h
		col := nonEmptyColor(p.Fill, "#4b5a69")
		passes = append(passes, BrushPass{
			LayerName:    "Underpainting",
			BlendMode:    "source-over",
			LayerOpacity: 0.92,
			Preset:       "watercolor",
			Color:        col,
			Size:         math.Round(minDim*0.26*scale*10) / 10,
			Flow:         0.34,
			Opacity:      0.72,
			Hardness:     0.15,
			Grain:        0.25,
			Points: []StrokePt{
				{X: w * 0.08, Y: y, Pressure: 0.75},
				{X: w * 0.50, Y: y - h*0.02, Pressure: 0.95},
				{X: w * 0.92, Y: y + h*0.02, Pressure: 0.72},
			},
		})
	}

	// 2. Each mass/actor gets shadow pass -> halftone fill -> key-light sfumato highlight -> crisp details.
	for _, n := range nodes {
		cx := (n.Bounds.X + n.Bounds.W*0.5) * w
		cy := (n.Bounds.Y + n.Bounds.H*0.5) * h
		rw := n.Bounds.W * w * 0.45
		rh := n.Bounds.H * h * 0.45
		major := math.Max(18, math.Min(rw, rh)*1.15) * scale

		preset := "oil"
		hardness := 0.55
		flow := 0.65
		grain := 0.35
		layerName := "Oil Paint"
		switch n.Edge {
		case "sfumato", "lost-and-found":
			preset = "sfumato"
			hardness = 0.04
			flow = 0.24
			grain = 0.08
			layerName = "Sfumato"
		case "soft":
			preset = "watercolor"
			hardness = 0.22
			flow = 0.32
			grain = 0.22
		}

		// Core shadow crescent away from key light.
		passes = append(passes, BrushPass{
			LayerName:    "Underpainting",
			BlendMode:    "multiply",
			LayerOpacity: 0.88,
			Preset:       "sfumato",
			Color:        nonEmptyColor(n.ShadowFill, "#2c2118"),
			Size:         math.Round(major*0.85*10) / 10,
			Flow:         0.42,
			Opacity:      0.85,
			Hardness:     0.08,
			Grain:        0.15,
			Points: []StrokePt{
				{X: cx - lx*rw*0.25 - rw*0.35, Y: cy - ly*rh*0.25 - rh*0.2, Pressure: 0.6},
				{X: cx - lx*rw*0.32, Y: cy - ly*rh*0.32, Pressure: 1.0},
				{X: cx - lx*rw*0.25 + rw*0.35, Y: cy - ly*rh*0.25 + rh*0.25, Pressure: 0.55},
			},
		})

		// Midtone body glaze: curved volumetric sweep inside mass bounds.
		var fillPts []StrokePt
		steps := 9
		for si := 0; si <= steps; si++ {
			t := float64(si) / float64(steps)
			ang := -math.Pi*0.75 + t*math.Pi*1.75
			rFrac := 0.55 - t*0.38
			fillPts = append(fillPts, StrokePt{
				X:        cx + math.Cos(ang)*rw*rFrac,
				Y:        cy + math.Sin(ang)*rh*rFrac,
				Pressure: 0.7 + math.Sin(t*math.Pi)*0.3,
			})
		}
		passes = append(passes, BrushPass{
			LayerName:    layerName,
			BlendMode:    "source-over",
			LayerOpacity: 0.96,
			Preset:       preset,
			Color:        nonEmptyColor(n.Fill, "#b2875e"),
			Size:         math.Round(major*0.78*10) / 10,
			Flow:         flow,
			Opacity:      0.92,
			Hardness:     hardness,
			Grain:        grain,
			Points:       fillPts,
		})

		// Lit highlight plane facing key light.
		passes = append(passes, BrushPass{
			LayerName:    layerName,
			BlendMode:    "soft-light",
			LayerOpacity: 0.92,
			Preset:       "sfumato",
			Color:        nonEmptyColor(n.RimFill, "#f2ddb6"),
			Size:         math.Round(major*0.58*10) / 10,
			Flow:         0.28,
			Opacity:      clamp01(0.55 + n.ContrastBudget*0.38),
			Hardness:     0.05,
			Grain:        0.04,
			Points: []StrokePt{
				{X: cx + lx*rw*0.22 - rw*0.18, Y: cy + ly*rh*0.22 - rh*0.18, Pressure: 0.65},
				{X: cx + lx*rw*0.30, Y: cy + ly*rh*0.30, Pressure: 0.95},
				{X: cx + lx*rw*0.22 + rw*0.18, Y: cy + ly*rh*0.22 + rh*0.12, Pressure: 0.55},
			},
		})

		// Precision liner accent on eyes/mouth landmarks when focal actor.
		if eyes, ok := n.Landmarks["eyes"]; ok {
			ex, ey := eyes.X*w, eyes.Y*h
			dx := n.Bounds.W * w * 0.13
			lsz := math.Max(4, math.Round(minDim*0.008*scale*10)/10)
			passes = append(passes,
				BrushPass{
					LayerName: "Detail Liner", BlendMode: "source-over", LayerOpacity: 1.0,
					Preset: "liner", Color: "#1e140e", Size: lsz, Flow: 0.9, Opacity: 0.92, Hardness: 0.92, Grain: 0,
					Points: []StrokePt{{ex - dx*1.3, ey, 0.55}, {ex - dx*0.7, ey - lsz*0.4, 0.95}},
				},
				BrushPass{
					LayerName: "Detail Liner", BlendMode: "source-over", LayerOpacity: 1.0,
					Preset: "liner", Color: "#1e140e", Size: lsz, Flow: 0.9, Opacity: 0.92, Hardness: 0.92, Grain: 0,
					Points: []StrokePt{{ex + dx*0.7, ey - lsz*0.4, 0.95}, {ex + dx*1.3, ey, 0.55}},
				},
			)
		}
		if mouth, ok := n.Landmarks["mouth"]; ok {
			mx, my := mouth.X*w, mouth.Y*h
			mw := n.Bounds.W * w * 0.13
			lsz := math.Max(4, math.Round(minDim*0.007*scale*10)/10)
			passes = append(passes, BrushPass{
				LayerName: "Detail Liner", BlendMode: "source-over", LayerOpacity: 1.0,
				Preset: "liner", Color: "#4c2218", Size: lsz, Flow: 0.88, Opacity: 0.9, Hardness: 0.88, Grain: 0,
				Points: []StrokePt{{mx - mw, my, 0.48}, {mx, my + mw*0.16, 0.92}, {mx + mw, my - mw*0.03, 0.52}},
			})
		}
	}

	return passes
}
