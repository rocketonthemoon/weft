package artstruct

import (
	"bytes"
	"encoding/xml"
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

// TraceOptions configures pixel-to-art-struct contour extraction in mono or multi-color vector mode.
type TraceOptions struct {
	Name        string   `json:"name,omitempty"`
	Mode        string   `json:"mode,omitempty"`        // "mono" (default) | "color"
	Colors      int      `json:"colors,omitempty"`      // quantized flat palette count in color mode (2..32; <=0 auto-detects flat colors)
	Palette     []string `json:"palette,omitempty"`     // optional exact hex colors to lock color clustering onto
	Transparent bool     `json:"transparent,omitempty"` // omit paper rect and use transparent SVG background
	Width       int      `json:"width,omitempty"`
	Height      int      `json:"height,omitempty"`
	Threshold   int      `json:"threshold,omitempty"`   // luminance cutoff 1..254 (default 140)
	SimplifyPx  float64  `json:"simplifyPx,omitempty"`  // contour/curve fit tolerance in source pixels (default 0.55)
	MinAreaPx   float64  `json:"minAreaPx,omitempty"`   // minimum loop shoelace area in px^2 (default 1.2)
	MaxPaths    int      `json:"maxPaths,omitempty"`    // cap on kept contour loops per layer (default 1200)
	Despeckle   *int     `json:"despeckle,omitempty"`   // min island px before absorbing into 5x5 neighbors (default 4; 0 disables)
	CurveFit    *bool    `json:"curveFit,omitempty"`    // fit smooth cubic Béziers to curved spans (default true)
	InkColor    string   `json:"inkColor,omitempty"`    // hex fill for traced mono ink (default "#111111")
	PaperColor  string   `json:"paperColor,omitempty"`  // hex background (default "#ffffff")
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
	RawPts  []pxPt
	AbsArea float64
	MinX    float64
	MinY    float64
	MaxX    float64
	MaxY    float64
	Parent  int
	Root    int
}

type rootComponent struct {
	rootIdx int
	indices []int
	minX    float64
	minY    float64
	maxX    float64
	maxY    float64
	area    float64
}

// TraceImageToSpec extracts pixel-accurate SVG contours from a raster image (PNG, JPEG, or GIF)
// using sub-pixel Marching Squares into a validated art-struct/1.0 vector Spec.
// Supports "mono" (editorial-ink) and "color" (editorial-color quantized palette + ink contours).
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
	if opts.SimplifyPx <= 0 {
		opts.SimplifyPx = 0.55
	}
	if opts.MinAreaPx <= 0 {
		opts.MinAreaPx = 1.2
	}
	if opts.MaxPaths <= 0 {
		opts.MaxPaths = 1200
	}
	inkColor := strings.TrimSpace(opts.InkColor)
	if inkColor == "" {
		inkColor = "#111111"
	}
	paperColor := strings.TrimSpace(opts.PaperColor)
	if opts.Transparent || strings.EqualFold(paperColor, "transparent") {
		paperColor = "transparent"
	} else if paperColor == "" {
		paperColor = "#ffffff"
	}

	if strings.EqualFold(strings.TrimSpace(opts.Mode), "color") {
		return traceColorImageToSpec(img, w, h, outW, outH, thresh, inkColor, paperColor, opts)
	}
	return traceMonoImageToSpec(img, w, h, outW, outH, thresh, inkColor, paperColor, opts)
}

func traceMonoImageToSpec(img image.Image, w, h, outW, outH, thresh int, inkColor, paperColor string, opts TraceOptions) (*Spec, error) {
	b := img.Bounds()
	gw, gh := w+2, h+2
	lum := makeWhitePaddedField(gw, gh)
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			nc := color.NRGBAModel.Convert(img.At(b.Min.X+px, b.Min.Y+py)).(color.NRGBA)
			lum[py+1][px+1] = compositedLum(nc)
		}
	}

	loops, rootOrder := extractContoursFromField(lum, w, h, float64(thresh), opts.SimplifyPx, opts.MinAreaPx, opts.MaxPaths)
	if len(loops) == 0 {
		return nil, fmt.Errorf("no dark ink contours found below luminance threshold %d", thresh)
	}

	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "Editorial Ink Vector"
	}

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

	curveFit := opts.CurveFit == nil || *opts.CurveFit
	actors := make([]MassNode, 0, 4)
	climaxID := "ink-primary"
	if n := buildPathNodeFromLoops("ink-primary", "Primary Ink Linework", "plane-ink", inkColor, 10, 0.98, w, h, loops, primaryIndices, opts.SimplifyPx, curveFit); n != nil {
		n.Landmarks = map[string]Pt2{
			"top":    {X: round4(n.Bounds.X + n.Bounds.W*0.5), Y: round4(clampUnit(n.Bounds.Y + n.Bounds.H*0.2))},
			"center": {X: round4(n.Bounds.X + n.Bounds.W*0.5), Y: round4(clampUnit(n.Bounds.Y + n.Bounds.H*0.55))},
		}
		actors = append(actors, *n)
	}
	if n := buildPathNodeFromLoops("ink-upper-details", "Upper Ink Accents", "plane-ink", inkColor, 12, 0.86, w, h, loops, upperIndices, opts.SimplifyPx, curveFit); n != nil {
		actors = append(actors, *n)
	}
	if n := buildPathNodeFromLoops("ink-mid-details", "Mid Ink Details", "plane-ink", inkColor, 14, 0.82, w, h, loops, midIndices, opts.SimplifyPx, curveFit); n != nil {
		actors = append(actors, *n)
	}
	if n := buildPathNodeFromLoops("ink-lower-details", "Lower Ink Details", "plane-ink", inkColor, 16, 0.78, w, h, loops, lowerIndices, opts.SimplifyPx, curveFit); n != nil {
		actors = append(actors, *n)
	}

	var groups []MassNode
	if paperColor != "transparent" {
		groups = append(groups, MassNode{
			ID: "paper-ground", Name: "Clean Paper Sheet", Kind: "mass", PlaneID: "plane-paper", Z: 0,
			Bounds: Bounds{X: 0, Y: 0, W: 1, H: 1}, Shape: "rect", Fill: paperColor,
			ValueRange: [2]float64{0.96, 1.0}, Edge: "hard", ContrastBudget: 0.10, OccludesAllowed: true,
		})
	}

	spec := &Spec{
		Version: Version,
		Seed:    1729,
		Rev:     1,
		Title:   name,
		Frame: Frame{
			Width:      outW,
			Height:     outH,
			PresetID:   "editorial-ink",
			Projection: "orthographic",
			HorizonY:   0.72,
			Grain:      "none",
			Bg:         paperColor,
		},
		Layout: Layout{
			Planes: []Plane{
				{ID: "plane-paper", Z: 0, BaseValue: 0.98, Fill: paperColor},
				{ID: "plane-ink", Z: 10, BaseValue: 0.08, Fill: inkColor},
			},
			Groups: groups,
			Actors: actors,
			Vectors: []VectorRay{
				{ID: "focal-anchor", Kind: "gesture", From: climaxID + "#top", To: climaxID + "#center", Weight: 0.7},
			},
		},
		Light: Light{
			Sources:      []LightSource{{ID: "flat-editorial", Kind: "key", AzimuthDeg: -45, ElevationDeg: 75, ColorTempK: 5500, Intensity: 0.92, Falloff: "sharp"}},
			AmbientValue: 0.95,
		},
		Medium: Medium{
			Style:      "editorial-ink",
			EdgeBlurPx: 0,
			BrushScale: 1.0,
			Palette:    []string{paperColor, inkColor, "#525252"},
		},
		Intent: Intent{
			ClimaxNode:    climaxID,
			FocalPriority: []string{climaxID},
			NarrativeBeat: fmt.Sprintf("Pixel-traced monochrome SVG contours (%dx%d, threshold %d, %d loops)", w, h, thresh, len(loops)),
			Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: true, CheckTangents: false},
		},
	}

	rep := Validate(spec)
	if !rep.Valid {
		return nil, fmt.Errorf("traced mono spec validation failed: %s", rep.Errors[0].Message)
	}
	return spec, nil
}

func traceColorImageToSpec(img image.Image, w, h, outW, outH, thresh int, inkColor, paperColor string, opts TraceOptions) (*Spec, error) {
	b := img.Bounds()
	nPix := w * h
	rgb := make([]rgbSample, nPix)
	isBg := make([]bool, nPix)

	var lockedCentroids []rgbSample
	paletteHasWhite := false
	for _, rawHex := range opts.Palette {
		if c, ok := parseHexRGB(rawHex); ok {
			lockedCentroids = append(lockedCentroids, c)
			if c.R >= 246 && c.G >= 246 && c.B >= 246 {
				paletteHasWhite = true
			}
		}
	}

	paperRGB, hasPaperRGB := parseHexRGB(paperColor)
	var paperLab labColor
	if hasPaperRGB {
		paperLab = rgbToLab(paperRGB)
	}
	explicitPaper := strings.TrimSpace(opts.PaperColor) != "" && !strings.EqualFold(strings.TrimSpace(opts.PaperColor), "transparent")
	paperNormHex := ""
	if hasPaperRGB {
		paperNormHex = rgbToHex(paperRGB)
	}
	paletteLocksPaper := false
	if paperNormHex != "" {
		for _, c := range lockedCentroids {
			if rgbToHex(c) == paperNormHex {
				paletteLocksPaper = true
				break
			}
		}
	}

	fgPixels := 0
	for py := 0; py < h; py++ {
		for px := 0; px < w; px++ {
			nc := color.NRGBAModel.Convert(img.At(b.Min.X+px, b.Min.Y+py)).(color.NRGBA)
			a := float64(nc.A) / 255.0
			r := float64(nc.R)*a + 255.0*(1.0-a)
			g := float64(nc.G)*a + 255.0*(1.0-a)
			bl := float64(nc.B)*a + 255.0*(1.0-a)
			idx := py*w + px
			sample := rgbSample{R: r, G: g, B: bl}
			rgb[idx] = sample

			if a < 0.08 {
				isBg[idx] = true
				continue
			}

			// Preserve off-white highlights (#f0f0f0-#fafafa); only skip exact paper white or transparent backdrop.
			if opts.Transparent {
				if explicitPaper && hasPaperRGB && !paletteLocksPaper {
					if labDist2(rgbToLab(sample), paperLab) <= 4.0*4.0 {
						isBg[idx] = true
						continue
					}
				} else if !paletteHasWhite {
					lum := 0.299*r + 0.587*g + 0.114*bl
					mx := math.Max(r, math.Max(g, bl))
					mn := math.Min(r, math.Min(g, bl))
					if lum >= 250 && (mx-mn) <= 8 {
						isBg[idx] = true
						continue
					}
				}
			} else if explicitPaper && hasPaperRGB && !paletteLocksPaper {
				if labDist2(rgbToLab(sample), paperLab) <= 3.5*3.5 {
					isBg[idx] = true
					continue
				}
			} else if !paletteHasWhite {
				lum := 0.299*r + 0.587*g + 0.114*bl
				mx := math.Max(r, math.Max(g, bl))
				mn := math.Min(r, math.Min(g, bl))
				if lum >= 252 && (mx-mn) <= 6 {
					isBg[idx] = true
					continue
				}
			}
			fgPixels++
		}
	}

	if fgPixels == 0 {
		return nil, fmt.Errorf("no non-background color regions detected")
	}

	var centroids []rgbSample
	if len(lockedCentroids) > 0 {
		centroids = lockedCentroids
	} else {
		bins, totalW := buildWeightedHistogram(rgb, isBg)
		k := opts.Colors
		if k <= 0 {
			k = autoDetectFlatColorCount(bins, totalW)
		}
		if k < 2 {
			k = 2
		}
		if k > 32 {
			k = 32
		}
		if len(bins) < k {
			k = len(bins)
		}
		centroids = weightedLabKMeans(bins, totalW, k)
	}

	centroidsLab := make([]labColor, len(centroids))
	for i, c := range centroids {
		centroidsLab[i] = rgbToLab(c)
	}

	labels := make([]int, nPix)
	for i := 0; i < nPix; i++ {
		if isBg[i] {
			labels[i] = -1
			continue
		}
		pLab := rgbToLab(rgb[i])
		best := 0
		bestD := math.MaxFloat64
		for ci, cLab := range centroidsLab {
			if d := labDist2(pLab, cLab); d < bestD {
				bestD = d
				best = ci
			}
		}
		labels[i] = best
	}

	despeckleMin := 4
	if opts.Despeckle != nil {
		despeckleMin = *opts.Despeckle
	}
	if despeckleMin > 1 {
		despeckleLabels(labels, rgb, centroidsLab, w, h, despeckleMin)
	}

	counts := make([]int, len(centroids))
	for _, lbl := range labels {
		if lbl >= 0 && lbl < len(counts) {
			counts[lbl]++
		}
	}

	type clusterInfo struct {
		idx   int
		hex   string
		lum   float64
		count int
	}
	var activeClusters []clusterInfo
	minClusterPix := max(4, nPix/4000)
	if len(lockedCentroids) > 0 {
		minClusterPix = 2
	}
	for ci, c := range centroids {
		if counts[ci] < minClusterPix {
			continue
		}
		lum := 0.299*c.R + 0.587*c.G + 0.114*c.B
		activeClusters = append(activeClusters, clusterInfo{idx: ci, hex: rgbToHex(c), lum: lum, count: counts[ci]})
	}
	if len(activeClusters) == 0 {
		return traceMonoImageToSpec(img, w, h, outW, outH, thresh, inkColor, paperColor, opts)
	}

	// Render broader lighter fills underneath and sharper dark accents/linework on top.
	sort.SliceStable(activeClusters, func(i, j int) bool {
		if activeClusters[i].lum < 95 != (activeClusters[j].lum < 95) {
			return activeClusters[j].lum < 95
		}
		return activeClusters[i].count > activeClusters[j].count
	})

	curveFit := opts.CurveFit == nil || *opts.CurveFit
	actors := make([]MassNode, 0, len(activeClusters))
	palette := make([]string, 0, len(activeClusters)+1)
	if paperColor != "transparent" {
		palette = append(palette, paperColor)
	}
	gw, gh := w+2, h+2
	totalLoops := 0
	field := makeWhitePaddedField(gw, gh)
	for orderIdx, cl := range activeClusters {
		for py := 0; py < h; py++ {
			row := field[py+1]
			base := py * w
			for px := 0; px < w; px++ {
				if labels[base+px] == cl.idx {
					row[px+1] = 0.0
				} else {
					row[px+1] = 255.0
				}
			}
		}
		loops, _ := extractContoursFromField(field, w, h, 127.5, opts.SimplifyPx, opts.MinAreaPx, opts.MaxPaths)
		if len(loops) == 0 {
			continue
		}
		totalLoops += len(loops)
		allIdx := make([]int, len(loops))
		for i := range loops {
			allIdx[i] = i
		}
		z := 4 + orderIdx*2
		nodeID := fmt.Sprintf("color-layer-%d", orderIdx+1)
		nodeName := fmt.Sprintf("Color Fill %s", cl.hex)
		budget := 0.35 + 0.50*(float64(orderIdx)/float64(max(1, len(activeClusters)-1)))
		if orderIdx == len(activeClusters)-1 {
			budget = 0.96
		}
		if n := buildPathNodeFromLoops(nodeID, nodeName, "plane-color", cl.hex, z, round4(budget), w, h, loops, allIdx, opts.SimplifyPx, curveFit); n != nil {
			// Subtle same-color stroke bleed on non-top fill layers prevents hairline seams at shared polygon borders.
			if orderIdx < len(activeClusters)-1 && cl.lum >= 65 {
				n.Stroke = cl.hex
				n.StrokeWidth = 0.45
				n.StrokeLinecap = "round"
			}
			actors = append(actors, *n)
			palette = append(palette, cl.hex)
		}
	}

	if len(actors) == 0 {
		return traceMonoImageToSpec(img, w, h, outW, outH, thresh, inkColor, paperColor, opts)
	}
	climaxID := actors[len(actors)-1].ID
	actors[len(actors)-1].ContrastBudget = 0.96

	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "Editorial Color Vector"
	}

	var groups []MassNode
	if paperColor != "transparent" {
		groups = append(groups, MassNode{
			ID: "paper-ground", Name: "Background Sheet", Kind: "mass", PlaneID: "plane-paper", Z: 0,
			Bounds: Bounds{X: 0, Y: 0, W: 1, H: 1}, Shape: "rect", Fill: paperColor,
			ValueRange: [2]float64{0.96, 1.0}, Edge: "hard", ContrastBudget: 0.10, OccludesAllowed: true,
		})
	}

	spec := &Spec{
		Version: Version,
		Seed:    2718,
		Rev:     1,
		Title:   name,
		Frame: Frame{
			Width:      outW,
			Height:     outH,
			PresetID:   "editorial-color",
			Projection: "orthographic",
			HorizonY:   0.70,
			Grain:      "none",
			Bg:         paperColor,
		},
		Layout: Layout{
			Planes: []Plane{
				{ID: "plane-paper", Z: 0, BaseValue: 0.98, Fill: paperColor},
				{ID: "plane-color", Z: 8, BaseValue: 0.48, Fill: palette[len(palette)-1]},
			},
			Groups: groups,
			Actors: actors,
		},
		Light: Light{
			Sources:      []LightSource{{ID: "studio-flat", Kind: "key", AzimuthDeg: -45, ElevationDeg: 75, ColorTempK: 5600, Intensity: 0.95, Falloff: "sharp"}},
			AmbientValue: 0.95,
		},
		Medium: Medium{
			Style:      "editorial-color",
			EdgeBlurPx: 0,
			BrushScale: 1.0,
			Palette:    palette,
		},
		Intent: Intent{
			ClimaxNode:    climaxID,
			FocalPriority: []string{climaxID},
			NarrativeBeat: fmt.Sprintf("Color-quantized editorial SVG (%dx%d, %d colors, %d loops)", w, h, len(actors), totalLoops),
			Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: false, CheckTangents: false},
		},
	}

	rep := Validate(spec)
	if !rep.Valid {
		return nil, fmt.Errorf("traced color spec validation failed: %s", rep.Errors[0].Message)
	}
	return spec, nil
}

// SpecFromSVGMarkup wraps clean vector <svg> markup into a validated art-struct/1.0 vector Spec
// so agents can also submit bespoke raw SVG characters/illustrations seamlessly via art_struct_create.
func SpecFromSVGMarkup(svgMarkup, title string, overrideW, overrideH int) (*Spec, string, error) {
	trimmed := strings.TrimSpace(svgMarkup)
	if trimmed == "" {
		return nil, "", fmt.Errorf("svgMarkup is empty")
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "<script") || strings.Contains(lower, "javascript:") || strings.Contains(lower, "onload=") || strings.Contains(lower, "onerror=") {
		return nil, "", fmt.Errorf("svgMarkup contains unsafe script or event attributes")
	}

	type svgNodeInfo struct {
		XMLName xml.Name
		Width   string `xml:"width,attr"`
		Height  string `xml:"height,attr"`
		ViewBox string `xml:"viewBox,attr"`
		Fill    string `xml:"fill,attr"`
		Stroke  string `xml:"stroke,attr"`
	}
	dec := xml.NewDecoder(strings.NewReader(trimmed))
	var root svgNodeInfo
	foundRoot := false
	colors := make(map[string]bool)
	shapeCount := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		tag := strings.ToLower(se.Name.Local)
		if !foundRoot {
			if tag != "svg" {
				return nil, "", fmt.Errorf("root element must be <svg>, got <%s>", se.Name.Local)
			}
			foundRoot = true
			for _, a := range se.Attr {
				switch strings.ToLower(a.Name.Local) {
				case "width":
					root.Width = a.Value
				case "height":
					root.Height = a.Value
				case "viewbox":
					root.ViewBox = a.Value
				}
			}
			continue
		}
		if tag == "path" || tag == "rect" || tag == "circle" || tag == "ellipse" || tag == "polygon" || tag == "polyline" || tag == "line" {
			shapeCount++
		}
		for _, a := range se.Attr {
			an := strings.ToLower(a.Name.Local)
			if an == "fill" || an == "stroke" {
				v := strings.TrimSpace(a.Value)
				if v != "" && v != "none" && v != "transparent" && v != "currentColor" {
					colors[strings.ToLower(v)] = true
				}
			}
		}
	}
	if !foundRoot {
		return nil, "", fmt.Errorf("missing <svg> root element")
	}

	w, h := overrideW, overrideH
	if w <= 0 || h <= 0 {
		vw, vh := parseSVGDims(root.Width, root.Height, root.ViewBox)
		if w <= 0 {
			w = vw
		}
		if h <= 0 {
			h = vh
		}
	}
	if w < 64 {
		w = 512
	}
	if h < 64 {
		h = 512
	}
	if w > 8192 {
		w = 8192
	}
	if h > 8192 {
		h = 8192
	}

	style := "editorial-ink"
	nonMono := 0
	var pal []string
	for c := range colors {
		pal = append(pal, c)
		if !isMonoHex(c) {
			nonMono++
		}
	}
	sort.Strings(pal)
	if nonMono > 0 {
		style = "editorial-color"
	}
	if strings.TrimSpace(title) == "" {
		title = "Vector Illustration"
	}

	spec := PresetSpec(style, title, w, h)
	spec.Medium.Palette = pal
	spec.Intent.NarrativeBeat = fmt.Sprintf("Custom SVG vector (%dx%d, %d shapes)", w, h, shapeCount)
	return spec, trimmed, nil
}

func parseSVGDims(wAttr, hAttr, viewBox string) (int, int) {
	var w, h float64
	if parts := strings.Fields(strings.ReplaceAll(viewBox, ",", " ")); len(parts) == 4 {
		if vw, err := strconv.ParseFloat(parts[2], 64); err == nil && vw > 0 {
			w = vw
		}
		if vh, err := strconv.ParseFloat(parts[3], 64); err == nil && vh > 0 {
			h = vh
		}
	}
	if pw := parseNumPx(wAttr); pw > 0 {
		w = pw
	}
	if ph := parseNumPx(hAttr); ph > 0 {
		h = ph
	}
	return int(math.Round(w)), int(math.Round(h))
}

func parseNumPx(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(s), "px"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

func isMonoHex(c string) bool {
	if !strings.HasPrefix(c, "#") || (len(c) != 7 && len(c) != 4) {
		return false
	}
	if len(c) == 4 {
		return c[1] == c[2] && c[2] == c[3]
	}
	return c[1:3] == c[3:5] && c[3:5] == c[5:7]
}

func makeWhitePaddedField(gw, gh int) [][]float64 {
	backing := make([]float64, gw*gh)
	for i := range backing {
		backing[i] = 255.0
	}
	lum := make([][]float64, gh)
	for gy := 0; gy < gh; gy++ {
		lum[gy] = backing[gy*gw : (gy+1)*gw]
	}
	return lum
}

func compositedLum(nc color.NRGBA) float64 {
	alpha := float64(nc.A) / 255.0
	r := float64(nc.R)*alpha + 255.0*(1.0-alpha)
	g := float64(nc.G)*alpha + 255.0*(1.0-alpha)
	bl := float64(nc.B)*alpha + 255.0*(1.0-alpha)
	return 0.299*r + 0.587*g + 0.114*bl
}

func clampU8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func buildPathNodeFromLoops(id, nameLabel, planeID, fillHex string, z int, budget float64, w, h int, loops []contourLoop, indices []int, simplifyPx float64, curveFit bool) *MassNode {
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
		if curveFit && len(lp.RawPts) >= 4 {
			start, segs := fitClosedContour(lp.RawPts, simplifyPx)
			if len(segs) > 0 {
				writeNormCurvesSubpath(&dBuf, start, segs, w, h)
				continue
			}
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
		ID:              id,
		Name:            nameLabel,
		Kind:            "actor",
		PlaneID:         planeID,
		Z:               z,
		Bounds:          Bounds{X: round4(nx), Y: round4(ny), W: round4(nw), H: round4(nh)},
		Shape:           "path",
		PathD:           dBuf.String(),
		Fill:            fillHex,
		FillRule:        "evenodd",
		ValueRange:      [2]float64{0.02, 0.90},
		Edge:            "hard",
		ContrastBudget:  budget,
		OccludesAllowed: true,
	}
}

func extractContoursFromField(lum [][]float64, w, h int, tVal, simplifyPx, minAreaPx float64, maxPaths int) ([]contourLoop, []*rootComponent) {
	edgePos := make(map[edgeKey]pxPt, (w+h)*4)
	nextEdge := make(map[edgeKey]edgeKey, (w+h)*4)

	interpEdge := func(k edgeKey) pxPt {
		if pt, ok := edgePos[k]; ok {
			return pt
		}
		var x, y float64
		if k.Kind == 0 {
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

	visited := make(map[edgeKey]bool, len(nextEdge))
	var loops []contourLoop
	keys := make([]edgeKey, 0, len(nextEdge))
	for k := range nextEdge {
		keys = append(keys, k)
	}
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
			Pts: simp, RawPts: raw, AbsArea: absArea, MinX: minX, MinY: minY, MaxX: maxX, MaxY: maxY, Parent: -1, Root: -1,
		})
	}
	if len(loops) == 0 {
		return nil, nil
	}

	sort.Slice(loops, func(i, j int) bool {
		return loops[i].AbsArea > loops[j].AbsArea
	})
	if len(loops) > maxPaths {
		loops = loops[:maxPaths]
	}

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

	byRoot := make(map[int]*rootComponent)
	var rootOrder []*rootComponent
	for i := range loops {
		r := loops[i].Root
		comp, ok := byRoot[r]
		if !ok {
			comp = &rootComponent{
				rootIdx: r, minX: loops[r].MinX, minY: loops[r].MinY,
				maxX: loops[r].MaxX, maxY: loops[r].MaxY, area: loops[r].AbsArea,
			}
			byRoot[r] = comp
			rootOrder = append(rootOrder, comp)
		}
		comp.indices = append(comp.indices, i)
	}
	return loops, rootOrder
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
