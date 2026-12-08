package artstruct

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestEditorialInkCompileAndPathScaling(t *testing.T) {
	spec := &Spec{
		Version: Version,
		Seed:    7,
		Rev:     1,
		Title:   "Ink Sample",
		Frame:   Frame{Width: 400, Height: 300, Projection: "orthographic", HorizonY: 0.75, Grain: "paper", Bg: "#ffffff"},
		Layout: Layout{
			Planes: []Plane{
				{ID: "paper-p", Z: 0, BaseValue: 1, Fill: "#ffffff"},
				{ID: "ink-p", Z: 10, BaseValue: 0.1, Fill: "#111111"},
			},
			Groups: []MassNode{
				{
					ID: "paper", Name: "Paper", Kind: "mass", PlaneID: "paper-p", Z: 0,
					Bounds: Bounds{X: 0, Y: 0, W: 1, H: 1}, ValueRange: [2]float64{0.96, 1}, Edge: "hard",
					Shape: "rect", Fill: "#ffffff", ContrastBudget: 0.1, OccludesAllowed: true,
				},
			},
			Actors: []MassNode{
				{
					ID: "ring", Name: "Ring", Kind: "actor", PlaneID: "ink-p", Z: 10,
					Bounds: Bounds{X: 0.2, Y: 0.2, W: 0.6, H: 0.6}, ValueRange: [2]float64{0.02, 0.1}, Edge: "hard",
					Shape:         "path",
					PathD:         "M0.25 0.25 L0.75 0.25 L0.75 0.75 L0.25 0.75 Z",
					Fill:          "#111111",
					FillRule:      "evenodd",
					Stroke:        "#111111",
					StrokeWidth:   2,
					StrokeLinecap: "round",
					ContrastBudget: 0.95,
					OccludesAllowed: true,
				},
			},
		},
		Light: Light{
			Sources: []LightSource{{ID: "key", Kind: "key", Intensity: 0.9, ColorTempK: 5500}},
		},
		Medium: Medium{Style: "editorial-ink", Palette: []string{"#ffffff", "#111111"}},
		Intent: Intent{ClimaxNode: "ring", Constraints: Constraints{EnforceContrastHierarchy: true}},
	}
	rep := Validate(spec)
	if !rep.Valid {
		t.Fatalf("expected valid editorial-ink spec, got errors: %+v", rep.Errors)
	}

	out := CompileAll(spec)
	svg := out.PainterlySVG
	if strings.Contains(svg, `transform="scale(`) {
		t.Fatalf("expected path coordinates to be scaled directly into pixels without SVG transform scale")
	}
	if !strings.Contains(svg, `M 100 75 L 300 75 L 300 225 L 100 225 Z`) {
		t.Fatalf("expected pixel-scaled pathD in compiled SVG, got:\n%s", svg)
	}
	if !strings.Contains(svg, `fill-rule="evenodd"`) {
		t.Fatalf("expected fill-rule=evenodd in compiled SVG")
	}
	if !strings.Contains(svg, `stroke-width="2.00"`) || !strings.Contains(svg, `stroke-linecap="round"`) {
		t.Fatalf("expected stroke attributes in compiled SVG")
	}
	if strings.Contains(svg, `url(#as-key-atmo)`) {
		t.Fatalf("editorial-ink should omit painterly atmospheric key overlay fill")
	}
}

func TestTraceImageToSpecSyntheticRingAndCutout(t *testing.T) {
	w, h := 80, 60
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	// Outer dark ring (20..60 x 12..48) with white cutout inside (30..50 x 22..38) + small inner ink pupil
	for y := 12; y <= 48; y++ {
		for x := 20; x <= 60; x++ {
			inHole := x >= 30 && x <= 50 && y >= 22 && y <= 38
			inPupil := x >= 37 && x <= 43 && y >= 27 && y <= 33
			if !inHole || inPupil {
				img.SetNRGBA(x, y, color.NRGBA{R: 15, G: 15, B: 15, A: 255})
			}
		}
	}
	// Faint background grid (#e6e6e6) should be ignored below default threshold 140
	for y := 0; y < h; y++ {
		img.SetNRGBA(10, y, color.NRGBA{R: 230, G: 230, B: 230, A: 255})
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	spec, err := TraceImageToSpec(buf.Bytes(), TraceOptions{Name: "Ring Trace"})
	if err != nil {
		t.Fatalf("TraceImageToSpec error: %v", err)
	}
	if spec.Medium.Style != "editorial-ink" {
		t.Fatalf("expected editorial-ink style, got %q", spec.Medium.Style)
	}
	if len(spec.Layout.Actors) == 0 {
		t.Fatalf("expected traced actor paths")
	}
	primary := spec.Layout.Actors[0]
	if primary.FillRule != "evenodd" || strings.Count(primary.PathD, "M") < 2 {
		t.Fatalf("expected outer+hole evenodd subpaths in primary node, got %d M commands", strings.Count(primary.PathD, "M"))
	}
	if primary.Bounds.X < 0.18 || primary.Bounds.X > 0.30 {
		t.Fatalf("expected outer ring X near 0.25 without grid line leakage, got bounds %+v", primary.Bounds)
	}
	rep := Validate(spec)
	if !rep.Valid {
		t.Fatalf("traced spec failed validation: %+v", rep.Errors)
	}
}

func TestTraceUploadedInkIllustrationIfPresent(t *testing.T) {
	path := `C:\Users\Vartotojas\.gemini\antigravity\brain\6a97d5a4-1b8c-4689-8d70-56eee40da491\.user_uploaded\media_1796653127850_ef2beea2.png`
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("user uploaded illustration not present: %v", err)
	}
	spec, err := TraceImageToSpec(raw, TraceOptions{Name: "Curly Reader Editorial Ink"})
	if err != nil {
		t.Fatalf("TraceImageToSpec on uploaded image: %v", err)
	}
	rep := Validate(spec)
	if !rep.Valid {
		t.Fatalf("uploaded traced spec invalid: %+v", rep.Errors)
	}
	compiled := CompileAll(spec)
	if !strings.Contains(compiled.PainterlySVG, `fill-rule="evenodd"`) {
		t.Fatalf("expected evenodd SVG output")
	}
	t.Logf("Traced uploaded image %dx%d: %d actors, Primary PathD len=%d bytes, Subpaths=%d",
		spec.Frame.Width, spec.Frame.Height, len(spec.Layout.Actors),
		len(spec.Layout.Actors[0].PathD), strings.Count(spec.Layout.Actors[0].PathD, "M"))
}

func TestTraceColorVectorAndRawSVGMarkup(t *testing.T) {
	w, h := 80, 80
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	// Purple hoodie block + warm skin head + crisp dark hair/outline
	for y := 44; y <= 72; y++ {
		for x := 16; x <= 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 99, G: 102, B: 241, A: 255})
		}
	}
	for y := 18; y <= 44; y++ {
		for x := 28; x <= 52; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 243, G: 198, B: 165, A: 255})
		}
	}
	for y := 10; y <= 24; y++ {
		for x := 22; x <= 58; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 18, G: 18, B: 20, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode color png: %v", err)
	}
	spec, err := TraceImageToSpec(buf.Bytes(), TraceOptions{
		Name:        "Color Curly Reader",
		Mode:        "color",
		Colors:      4,
		Transparent: true,
	})
	if err != nil {
		t.Fatalf("color trace error: %v", err)
	}
	if spec.Medium.Style != "editorial-color" || spec.Frame.Bg != "transparent" {
		t.Fatalf("expected editorial-color transparent spec, got style=%q bg=%q", spec.Medium.Style, spec.Frame.Bg)
	}
	if len(spec.Layout.Actors) < 3 {
		t.Fatalf("expected >= 3 quantized color layers, got %d", len(spec.Layout.Actors))
	}

	// Raw SVG ingestion
	rawSVG := `<svg viewBox="0 0 240 240" width="240" height="240"><circle cx="120" cy="120" r="90" fill="#4f46e5"/><path d="M80 120 Q120 160 160 120" stroke="#111111" stroke-width="6" fill="none"/></svg>`
	svgSpec, cleanSVG, err := SpecFromSVGMarkup(rawSVG, "Badge", 0, 0)
	if err != nil {
		t.Fatalf("SpecFromSVGMarkup error: %v", err)
	}
	if svgSpec.Frame.Width != 240 || svgSpec.Medium.Style != "editorial-color" || !strings.Contains(cleanSVG, "#4f46e5") {
		t.Fatalf("unexpected SpecFromSVGMarkup result: %+v", svgSpec)
	}
}

func TestTraceColor14ColorsOffWhiteAndDespeckle(t *testing.T) {
	w, h := 160, 120
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}

	// 14 distinct colors including near-white snow/highlight (#f4f5f7, lum ~245) that previously dropped to paper!
	palette := []color.NRGBA{
		{R: 244, G: 245, B: 247, A: 255}, // off-white fill
		{R: 239, G: 68, B: 68, A: 255},
		{R: 249, G: 115, B: 22, A: 255},
		{R: 245, G: 158, B: 11, A: 255},
		{R: 132, G: 204, B: 22, A: 255},
		{R: 34, G: 197, B: 94, A: 255},
		{R: 20, G: 184, B: 166, A: 255},
		{R: 6, G: 182, B: 212, A: 255},
		{R: 59, G: 130, B: 246, A: 255},
		{R: 99, G: 102, B: 241, A: 255},
		{R: 139, G: 92, B: 246, A: 255},
		{R: 217, G: 70, B: 239, A: 255},
		{R: 236, G: 72, B: 153, A: 255},
		{R: 20, G: 20, B: 24, A: 255},
	}
	lockedHex := make([]string, len(palette))
	for i, c := range palette {
		lockedHex[i] = rgbToHex(rgbSample{R: float64(c.R), G: float64(c.G), B: float64(c.B)})
		col, row := i%7, i/7
		x0, y0 := 8+col*20, 12+row*46
		for y := y0; y < y0+36; y++ {
			for x := x0; x < x0+16; x++ {
				img.SetNRGBA(x, y, c)
			}
		}
	}
	// Inject an isolated 1px green noise speck inside white paper margin — despeckle should remove it.
	img.SetNRGBA(3, 3, color.NRGBA{R: 34, G: 197, B: 94, A: 255})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode 14-color png: %v", err)
	}

	despeckle4 := 4
	spec, err := TraceImageToSpec(buf.Bytes(), TraceOptions{
		Name:      "14 Color Palette",
		Mode:      "color",
		Colors:    14,
		Palette:   lockedHex,
		Despeckle: &despeckle4,
	})
	if err != nil {
		t.Fatalf("TraceImageToSpec 14-color error: %v", err)
	}
	if len(spec.Layout.Actors) != 14 {
		t.Fatalf("expected all 14 locked colors including off-white #f4f5f7, got %d actors", len(spec.Layout.Actors))
	}
	foundOffWhite := false
	foundSeamBleed := false
	for _, a := range spec.Layout.Actors {
		if a.Fill == "#f4f5f7" {
			foundOffWhite = true
		}
		if a.Stroke != "" && a.Stroke == a.Fill && a.StrokeWidth > 0 {
			foundSeamBleed = true
		}
	}
	if !foundOffWhite {
		t.Fatalf("expected off-white #f4f5f7 fill to be preserved instead of clipped")
	}
	if !foundSeamBleed {
		t.Fatalf("expected lower fill layers to carry same-color seam-bleed stroke")
	}
}

func TestTraceCubicBezierCurvesOnSmoothCircle(t *testing.T) {
	w, h := 120, 120
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := float64(x) - 60.0
			dy := float64(y) - 60.0
			if dx*dx+dy*dy <= 42.0*42.0 {
				img.SetNRGBA(x, y, color.NRGBA{R: 18, G: 18, B: 20, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode circle png: %v", err)
	}

	curveTrue := true
	curveFalse := false
	specC, err := TraceImageToSpec(buf.Bytes(), TraceOptions{Name: "Circle Cubic", SimplifyPx: 0.6, CurveFit: &curveTrue})
	if err != nil {
		t.Fatalf("TraceImageToSpec cubic error: %v", err)
	}
	specL, err := TraceImageToSpec(buf.Bytes(), TraceOptions{Name: "Circle Poly", SimplifyPx: 0.6, CurveFit: &curveFalse})
	if err != nil {
		t.Fatalf("TraceImageToSpec linear error: %v", err)
	}
	if !strings.Contains(specC.Layout.Actors[0].PathD, " C") {
		t.Fatalf("expected cubic Bezier C commands on curved circle, got %s", specC.Layout.Actors[0].PathD)
	}
	if strings.Contains(specL.Layout.Actors[0].PathD, " C") {
		t.Fatalf("expected linear segments when curveFit=false")
	}
	compiled := CompileAll(specC)
	if !strings.Contains(compiled.PainterlySVG, " C ") && !strings.Contains(compiled.PainterlySVG, " C") {
		t.Fatalf("expected scaled cubic Béziers in compiled SVG")
	}
}

func BenchmarkTraceColorImageToSpec(b *testing.B) {
	w, h := 320, 240
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	palette := []color.NRGBA{
		{R: 255, G: 255, B: 255, A: 255},
		{R: 24, G: 28, B: 38, A: 255},
		{R: 215, G: 72, B: 56, A: 255},
		{R: 52, G: 132, B: 224, A: 255},
		{R: 240, G: 186, B: 64, A: 255},
		{R: 46, G: 168, B: 120, A: 255},
		{R: 152, G: 88, B: 212, A: 255},
		{R: 232, G: 122, B: 162, A: 255},
		{R: 84, G: 96, B: 114, A: 255},
		{R: 244, G: 228, B: 204, A: 255},
		{R: 126, G: 68, B: 42, A: 255},
		{R: 20, G: 160, B: 188, A: 255},
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := ((x / 40) + (y/40)*3) % len(palette)
			img.SetNRGBA(x, y, palette[idx])
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		b.Fatalf("encode png: %v", err)
	}
	raw := buf.Bytes()
	opts := TraceOptions{Name: "Bench", Mode: "color", Colors: 12}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := TraceImageToSpec(raw, opts); err != nil {
			b.Fatalf("TraceImageToSpec: %v", err)
		}
	}
}

