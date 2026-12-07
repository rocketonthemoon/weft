// Package artstruct implements weft's deterministic structural composition and painting compiler
// for Illustrations Playground and MCP agents (schema art-struct/1.0).
package artstruct

import (
	"encoding/json"
	"strings"
)

const Version = "art-struct/1.0"

// Pt2 is a normalized [0.0, 1.0] 2D coordinate inside the active canvas frame.
type Pt2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Bounds is a normalized [0.0, 1.0] rectangle inside the active canvas frame.
type Bounds struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Frame configures canvas geometry, perspective projection, and surface substrate.
type Frame struct {
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	PresetID   string  `json:"presetId,omitempty"`   // "mona-lisa" | "square" | "hero" | "sticker"
	Projection string  `json:"projection,omitempty"` // "aerial-perspective" | "one-point" | "two-point" | "orthographic"
	HorizonY   float64 `json:"horizonY"`             // 0..1 normalized vertical position
	Grain      string  `json:"grain,omitempty"`      // "linen" | "paper" | "none"
	Bg         string  `json:"bg,omitempty"`         // hex color or "transparent"
}

// Plane describes a depth band (background, midground, foreground) with atmospheric attenuation.
type Plane struct {
	ID         string  `json:"id"`
	Z          int     `json:"z"`
	BaseValue  float64 `json:"baseValue"`  // 0..1 average lightness of this depth plane
	TempShift  float64 `json:"tempShift"`  // -1 (cool blue) .. +1 (warm ochre)
	AmbientFog float64 `json:"ambientFog"` // 0..1 aerial perspective haze
	Fill       string  `json:"fill,omitempty"`
}

// MassNode represents a massing group or primary actor in normalized frame coordinates.
type MassNode struct {
	ID                  string         `json:"id"`
	Name                string         `json:"name,omitempty"`
	Kind                string         `json:"kind,omitempty"` // "actor" | "mass"
	PlaneID             string         `json:"planeId"`
	Z                   int            `json:"z"`
	Bounds              Bounds         `json:"bounds"`
	Shape               string         `json:"shape,omitempty"`               // "ellipse" | "rect" | "polygon" | "path"
	Points              []Pt2          `json:"points,omitempty"`              // polygon normalized vertices
	PathD               string         `json:"pathD,omitempty"`               // normalized SVG path in 0..1 space
	Fill                string         `json:"fill,omitempty"`                // base local pigment hex or "none"
	FillRule            string         `json:"fillRule,omitempty"`            // "nonzero" | "evenodd"
	Stroke              string         `json:"stroke,omitempty"`              // ink/vector outline color
	StrokeWidth         float64        `json:"strokeWidth,omitempty"`         // outline thickness in px at frame.width
	StrokeLinecap       string         `json:"strokeLinecap,omitempty"`       // "round" | "butt" | "square"
	ShadowFill          string         `json:"shadowFill,omitempty"`          // optional core shadow pigment hex
	RimFill             string         `json:"rimFill,omitempty"`             // optional warm/cool rim accent hex
	ValueRange          [2]float64     `json:"valueRange"`                    // [minL, maxL] 0..1 lightness range
	Edge                string         `json:"edge,omitempty"`                // "hard" | "soft" | "lost-and-found" | "sfumato"
	ContrastBudget      float64        `json:"contrastBudget"`                // 0..1 allocated tonal contrast budget
	NegativeSpaceBuffer float64        `json:"negativeSpaceBuffer,omitempty"` // 0..0.25 clear breathing margin
	OccludesAllowed     bool           `json:"occludesAllowed,omitempty"`     // allow overlapping climax buffer intentionally
	Landmarks           map[string]Pt2 `json:"landmarks,omitempty"`           // e.g. head, eyes, mouth, shoulders, hands
}

// VectorRay defines a compositional sightline, gaze direction, gesture arc, or perspective ray.
type VectorRay struct {
	ID     string  `json:"id"`
	Kind   string  `json:"kind"` // "gaze" | "gesture" | "perspective"
	From   string  `json:"from"` // "actorId", "actorId#landmark", or "0.5,0.4"
	To     string  `json:"to"`   // "actorId", "actorId#landmark", or "0.8,0.2"
	Weight float64 `json:"weight,omitempty"`
}

// Layout holds spatial hierarchy: depth planes, massing groups, actors, and compositional vectors.
type Layout struct {
	Planes  []Plane     `json:"planes"`
	Groups  []MassNode  `json:"groups,omitempty"`
	Actors  []MassNode  `json:"actors,omitempty"`
	Vectors []VectorRay `json:"vectors,omitempty"`
}

// LightSource defines a directional light contributor in spherical coordinates.
type LightSource struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`                   // "key" | "fill" | "rim"
	AzimuthDeg   float64 `json:"azimuthDeg"`             // -360..360 (0=right, 90=bottom, 180=left, 270/-90=top)
	ElevationDeg float64 `json:"elevationDeg"`           // 0..90
	ColorTempK   float64 `json:"colorTempK,omitempty"`   // 1800..12000 (default ~4800)
	Intensity    float64 `json:"intensity"`              // 0..1
	Falloff      string  `json:"falloff,omitempty"`      // "soft" | "medium" | "sharp"
}

// Light defines light sources and chiaroscuro attenuation across the frame.
type Light struct {
	Sources      []LightSource `json:"sources"`
	AmbientValue float64       `json:"ambientValue,omitempty"` // 0..1 global floor value
}

// Medium defines surface painting execution style and palette.
type Medium struct {
	Style      string   `json:"style"` // "editorial-ink" | "editorial-color" | "flat-vector" | "duotone-vector" | "painterly-vector"
	EdgeBlurPx float64  `json:"edgeBlurPx,omitempty"`
	BrushScale float64  `json:"brushScale,omitempty"` // multiplier 0.4..2.0
	Palette    []string `json:"palette,omitempty"`
}

// Constraints enables compositional invariant enforcement.
type Constraints struct {
	EnforceContrastHierarchy bool `json:"enforceContrastHierarchy"`
	EnforceNegativeSpace     bool `json:"enforceNegativeSpace"`
	CheckTangents            bool `json:"checkTangents"`
	EnforceDepthAttenuation  bool `json:"enforceDepthAttenuation"`
}

// Intent states the focal subject, compositional priorities, and invariants.
type Intent struct {
	ClimaxNode    string      `json:"climaxNode"`
	FocalPriority []string    `json:"focalPriority,omitempty"`
	NarrativeBeat string      `json:"narrativeBeat,omitempty"`
	Constraints   Constraints `json:"constraints"`
}

// Spec is the root art-struct/1.0 declarative composition document.
type Spec struct {
	Version string `json:"version"`
	Seed    uint32 `json:"seed"`
	Rev     int    `json:"rev"`
	Title   string `json:"title"`
	Frame   Frame  `json:"frame"`
	Layout  Layout `json:"layout"`
	Light   Light  `json:"light"`
	Medium  Medium `json:"medium"`
	Intent  Intent `json:"intent"`
}

// Clone deep-copies a Spec via JSON round-trip so validation and patches stay side-effect free.
func (s *Spec) Clone() (*Spec, error) {
	if s == nil {
		return nil, nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var out Spec
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PresetSpec builds a validated vector illustration spec for website-ready SVG graphics.
func PresetSpec(archetype, title string, width, height int) *Spec {
	name := strings.TrimSpace(strings.ToLower(archetype))
	if width <= 0 {
		width = 600
	}
	if height <= 0 {
		height = 800
	}
	switch name {
	case "hero-vector", "narrative", "narrative-scene", "hero", "scene":
		if strings.TrimSpace(title) == "" {
			title = "Web Hero Vector"
		}
		if width == 600 && height == 800 {
			width, height = 1440, 800
		}
		return &Spec{
			Version: Version,
			Seed:    42071,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "hero-vector",
				Projection: "orthographic",
				HorizonY:   0.64,
				Grain:      "none",
				Bg:         "#f8fafc",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "bg-shapes", Z: 1, BaseValue: 0.94, Fill: "#e2e8f0"},
					{ID: "fg-actors", Z: 5, BaseValue: 0.25, Fill: "#111111"},
				},
				Groups: []MassNode{
					{
						ID: "backdrop-hill", Name: "Soft Backdrop", Kind: "mass", PlaneID: "bg-shapes", Z: 2,
						Bounds: Bounds{X: 0.06, Y: 0.34, W: 0.88, H: 0.44}, Shape: "polygon",
						Points: []Pt2{{0.06, 0.78}, {0.28, 0.42}, {0.56, 0.56}, {0.82, 0.34}, {0.94, 0.78}},
						Fill: "#dbeafe", ValueRange: [2]float64{0.75, 0.96}, Edge: "hard", ContrastBudget: 0.34, OccludesAllowed: true,
					},
				},
				Actors: []MassNode{
					{
						ID: "hero-character", Name: "Focal Figure", Kind: "actor", PlaneID: "fg-actors", Z: 7,
						Bounds: Bounds{X: 0.54, Y: 0.22, W: 0.24, H: 0.62}, Shape: "ellipse",
						Fill: "#4f46e5", Stroke: "#111111", StrokeWidth: 3, StrokeLinecap: "round",
						ValueRange: [2]float64{0.10, 0.88}, Edge: "hard", ContrastBudget: 0.94, OccludesAllowed: true,
						Landmarks: map[string]Pt2{"head": {X: 0.66, Y: 0.30}},
					},
				},
				Vectors: []VectorRay{
					{ID: "hero-focus", Kind: "gaze", From: "hero-character#head", To: "backdrop-hill", Weight: 0.8},
				},
			},
			Light: Light{
				Sources: []LightSource{{ID: "flat-key", Kind: "key", AzimuthDeg: -45, ElevationDeg: 75, ColorTempK: 5600, Intensity: 0.9, Falloff: "sharp"}},
				AmbientValue: 0.92,
			},
			Medium: Medium{Style: "editorial-color", EdgeBlurPx: 0, BrushScale: 1.0, Palette: []string{"#f8fafc", "#dbeafe", "#4f46e5", "#111111"}},
			Intent: Intent{
				ClimaxNode:    "hero-character",
				FocalPriority: []string{"hero-character"},
				NarrativeBeat: "Clean layered SVG hero composition",
				Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: false, CheckTangents: false},
			},
		}

	case "spot", "spot-vector", "emblem":
		if strings.TrimSpace(title) == "" {
			title = "Spot Vector"
		}
		if width == 600 && height == 800 {
			width, height = 512, 512
		}
		return &Spec{
			Version: Version,
			Seed:    9183,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "spot-vector",
				Projection: "orthographic",
				HorizonY:   0.52,
				Grain:      "none",
				Bg:         "transparent",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "halo", Z: 1, BaseValue: 0.90, Fill: "#fef3c7"},
					{ID: "emblem", Z: 2, BaseValue: 0.35, Fill: "#111111"},
				},
				Groups: []MassNode{
					{
						ID: "backdrop-disc", Name: "Accent Halo", Kind: "mass", PlaneID: "halo", Z: 2,
						Bounds: Bounds{X: 0.16, Y: 0.16, W: 0.68, H: 0.68}, Shape: "ellipse",
						Fill: "#fde68a", ValueRange: [2]float64{0.72, 0.96}, Edge: "hard", ContrastBudget: 0.36, OccludesAllowed: true,
					},
				},
				Actors: []MassNode{
					{
						ID: "crest-subject", Name: "Vector Subject", Kind: "actor", PlaneID: "emblem", Z: 5,
						Bounds: Bounds{X: 0.28, Y: 0.24, W: 0.44, H: 0.52}, Shape: "ellipse",
						Fill: "#e0533c", Stroke: "#111111", StrokeWidth: 4, StrokeLinecap: "round",
						ValueRange: [2]float64{0.12, 0.88}, Edge: "hard", ContrastBudget: 0.92, OccludesAllowed: true,
					},
				},
			},
			Light: Light{
				Sources:      []LightSource{{ID: "studio-key", Kind: "key", AzimuthDeg: -45, ElevationDeg: 75, ColorTempK: 5500, Intensity: 0.9, Falloff: "sharp"}},
				AmbientValue: 0.92,
			},
			Medium: Medium{Style: "editorial-color", EdgeBlurPx: 0, BrushScale: 1.0, Palette: []string{"#fde68a", "#e0533c", "#111111"}},
			Intent: Intent{
				ClimaxNode:    "crest-subject",
				FocalPriority: []string{"crest-subject"},
				NarrativeBeat: "Crisp transparent spot vector badge",
				Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: false, CheckTangents: false},
			},
		}

	case "editorial-ink", "mono", "ink":
		if strings.TrimSpace(title) == "" {
			title = "Editorial Ink Vector"
		}
		return &Spec{
			Version: Version,
			Seed:    1729,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "editorial-ink",
				Projection: "orthographic",
				HorizonY:   0.70,
				Grain:      "none",
				Bg:         "#ffffff",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "paper", Z: 0, BaseValue: 0.99, Fill: "#ffffff"},
					{ID: "ink", Z: 10, BaseValue: 0.06, Fill: "#111111"},
				},
				Groups: []MassNode{
					{
						ID: "paper-sheet", Name: "Paper Background", Kind: "mass", PlaneID: "paper", Z: 0,
						Bounds: Bounds{X: 0, Y: 0, W: 1, H: 1}, Shape: "rect", Fill: "#ffffff",
						ValueRange: [2]float64{0.98, 1.0}, Edge: "hard", ContrastBudget: 0.10, OccludesAllowed: true,
					},
				},
				Actors: []MassNode{
					{
						ID: "ink-figure", Name: "Ink Silhouette", Kind: "actor", PlaneID: "ink", Z: 10,
						Bounds: Bounds{X: 0.24, Y: 0.16, W: 0.52, H: 0.68}, Shape: "ellipse",
						Fill: "#111111", FillRule: "evenodd", ValueRange: [2]float64{0.02, 0.12}, Edge: "hard", ContrastBudget: 0.96, OccludesAllowed: true,
					},
				},
			},
			Light: Light{
				Sources:      []LightSource{{ID: "flat-editorial", Kind: "key", AzimuthDeg: -45, ElevationDeg: 80, ColorTempK: 5600, Intensity: 0.95, Falloff: "sharp"}},
				AmbientValue: 0.95,
			},
			Medium: Medium{Style: "editorial-ink", EdgeBlurPx: 0, BrushScale: 1.0, Palette: []string{"#ffffff", "#111111"}},
			Intent: Intent{
				ClimaxNode:    "ink-figure",
				FocalPriority: []string{"ink-figure"},
				NarrativeBeat: "Monochrome crisp ink vector illustration",
				Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: false, CheckTangents: false},
			},
		}

	default: // "editorial-color", "character", "vector"
		if strings.TrimSpace(title) == "" {
			title = "Editorial Color Vector"
		}
		return &Spec{
			Version: Version,
			Seed:    2048,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "editorial-color",
				Projection: "orthographic",
				HorizonY:   0.68,
				Grain:      "none",
				Bg:         "transparent",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "color-fills", Z: 4, BaseValue: 0.62, Fill: "#6366f1"},
					{ID: "ink-linework", Z: 10, BaseValue: 0.08, Fill: "#111111"},
				},
				Groups: []MassNode{
					{
						ID: "garment-fill", Name: "Garment Block", Kind: "mass", PlaneID: "color-fills", Z: 4,
						Bounds: Bounds{X: 0.22, Y: 0.44, W: 0.56, H: 0.42}, Shape: "ellipse",
						Fill: "#6366f1", Stroke: "#111111", StrokeWidth: 3, StrokeLinecap: "round",
						ValueRange: [2]float64{0.30, 0.72}, Edge: "hard", ContrastBudget: 0.62, OccludesAllowed: true,
					},
				},
				Actors: []MassNode{
					{
						ID: "focal-subject", Name: "Editorial Subject", Kind: "actor", PlaneID: "ink-linework", Z: 10,
						Bounds: Bounds{X: 0.30, Y: 0.14, W: 0.40, H: 0.34}, Shape: "ellipse",
						Fill: "#f3c6a5", Stroke: "#111111", StrokeWidth: 3, StrokeLinecap: "round",
						ValueRange: [2]float64{0.10, 0.90}, Edge: "hard", ContrastBudget: 0.96, OccludesAllowed: true,
						Landmarks: map[string]Pt2{"head": {X: 0.50, Y: 0.28}},
					},
				},
				Vectors: []VectorRay{
					{ID: "posture-axis", Kind: "gesture", From: "focal-subject#head", To: "garment-fill", Weight: 0.8},
				},
			},
			Light: Light{
				Sources:      []LightSource{{ID: "studio-flat", Kind: "key", AzimuthDeg: -45, ElevationDeg: 75, ColorTempK: 5600, Intensity: 0.95, Falloff: "sharp"}},
				AmbientValue: 0.95,
			},
			Medium: Medium{Style: "editorial-color", EdgeBlurPx: 0, BrushScale: 1.0, Palette: []string{"#ffffff", "#111111", "#6366f1", "#f3c6a5"}},
			Intent: Intent{
				ClimaxNode:    "focal-subject",
				FocalPriority: []string{"focal-subject", "garment-fill"},
				NarrativeBeat: "Clean layered flat-color + ink vector illustration",
				Constraints:   Constraints{EnforceContrastHierarchy: true, EnforceNegativeSpace: false, CheckTangents: false},
			},
		}
	}
}
