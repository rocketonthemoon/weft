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
	Style      string   `json:"style"` // "sfumato-oil" | "tenebrist-oil" | "gouache" | "ink-wash" | "painterly-vector" | "editorial-ink"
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

// PresetSpec builds a validated, production-ready archetype spec for common illustration tasks.
func PresetSpec(archetype, title string, width, height int) *Spec {
	name := strings.TrimSpace(strings.ToLower(archetype))
	if width <= 0 {
		width = 1200
	}
	if height <= 0 {
		height = 1600
	}
	switch name {
	case "narrative", "narrative-scene", "hero", "scene":
		if strings.TrimSpace(title) == "" {
			title = "Narrative Horizon"
		}
		if width == 1200 && height == 1600 {
			width, height = 1600, 900
		}
		return &Spec{
			Version: Version,
			Seed:    42071,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "hero",
				Projection: "aerial-perspective",
				HorizonY:   0.56,
				Grain:      "paper",
				Bg:         "#e8eef2",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "sky-distant", Z: 1, BaseValue: 0.78, TempShift: -0.25, AmbientFog: 0.62, Fill: "#cad8e3"},
					{ID: "mid-ridge", Z: 2, BaseValue: 0.50, TempShift: -0.10, AmbientFog: 0.30, Fill: "#677c85"},
					{ID: "foreground", Z: 3, BaseValue: 0.24, TempShift: 0.35, AmbientFog: 0.04, Fill: "#2e241d"},
				},
				Groups: []MassNode{
					{
						ID: "distant-peaks", Name: "Distant Peaks", Kind: "mass", PlaneID: "sky-distant", Z: 2,
						Bounds: Bounds{X: 0.04, Y: 0.22, W: 0.92, H: 0.38}, Shape: "polygon",
						Points: []Pt2{{0.04, 0.58}, {0.26, 0.28}, {0.48, 0.44}, {0.72, 0.24}, {0.96, 0.56}},
						Fill: "#8da2af", ShadowFill: "#5f7382", ValueRange: [2]float64{0.48, 0.80}, Edge: "soft", ContrastBudget: 0.32,
					},
					{
						ID: "mid-arch", Name: "Bridge Arch", Kind: "mass", PlaneID: "mid-ridge", Z: 4,
						Bounds: Bounds{X: 0.06, Y: 0.48, W: 0.38, H: 0.34}, Shape: "ellipse",
						Fill: "#5c4a3c", ShadowFill: "#32271f", ValueRange: [2]float64{0.26, 0.62}, Edge: "soft", ContrastBudget: 0.48,
					},
				},
				Actors: []MassNode{
					{
						ID: "protagonist", Name: "Traveler", Kind: "actor", PlaneID: "foreground", Z: 7,
						Bounds: Bounds{X: 0.56, Y: 0.34, W: 0.18, H: 0.48}, Shape: "ellipse",
						Fill: "#c96d42", ShadowFill: "#4c1f16", RimFill: "#f5dfb8",
						ValueRange: [2]float64{0.12, 0.92}, Edge: "hard", ContrastBudget: 0.92, NegativeSpaceBuffer: 0.07,
						Landmarks: map[string]Pt2{
							"head":      {X: 0.65, Y: 0.40},
							"eyes":      {X: 0.635, Y: 0.395},
							"shoulders": {X: 0.65, Y: 0.52},
						},
					},
				},
				Vectors: []VectorRay{
					{ID: "traveler-gaze", Kind: "gaze", From: "protagonist#eyes", To: "mid-arch", Weight: 0.85},
				},
			},
			Light: Light{
				Sources: []LightSource{
					{ID: "key-sun", Kind: "key", AzimuthDeg: 215, ElevationDeg: 32, ColorTempK: 4200, Intensity: 0.92, Falloff: "soft"},
					{ID: "sky-fill", Kind: "fill", AzimuthDeg: 35, ElevationDeg: 65, ColorTempK: 7600, Intensity: 0.35, Falloff: "soft"},
				},
				AmbientValue: 0.18,
			},
			Medium: Medium{Style: "gouache", EdgeBlurPx: 2.5, BrushScale: 1.0},
			Intent: Intent{
				ClimaxNode:    "protagonist",
				FocalPriority: []string{"protagonist", "mid-arch"},
				NarrativeBeat: "Golden-hour figure balanced across aerial valley planes",
				Constraints: Constraints{
					EnforceContrastHierarchy: true,
					EnforceNegativeSpace:     true,
					CheckTangents:            true,
					EnforceDepthAttenuation:  true,
				},
			},
		}

	case "spot", "spot-vector", "emblem":
		if strings.TrimSpace(title) == "" {
			title = "Botanical Crest"
		}
		if width == 1200 && height == 1600 {
			width, height = 768, 768
		}
		return &Spec{
			Version: Version,
			Seed:    9183,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "sticker",
				Projection: "orthographic",
				HorizonY:   0.52,
				Grain:      "none",
				Bg:         "transparent",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "halo", Z: 1, BaseValue: 0.88, TempShift: 0.15, AmbientFog: 0.0, Fill: "#f3ead9"},
					{ID: "emblem", Z: 2, BaseValue: 0.42, TempShift: 0.20, AmbientFog: 0.0, Fill: "#3b5e4c"},
				},
				Groups: []MassNode{
					{
						ID: "backdrop-disc", Name: "Warm Halo", Kind: "mass", PlaneID: "halo", Z: 2,
						Bounds: Bounds{X: 0.16, Y: 0.16, W: 0.68, H: 0.68}, Shape: "ellipse",
						Fill: "#ebd9ba", ShadowFill: "#caa97b", ValueRange: [2]float64{0.62, 0.92}, Edge: "soft", ContrastBudget: 0.38,
					},
				},
				Actors: []MassNode{
					{
						ID: "crest-subject", Name: "Crest Subject", Kind: "actor", PlaneID: "emblem", Z: 5,
						Bounds: Bounds{X: 0.28, Y: 0.24, W: 0.44, H: 0.52}, Shape: "ellipse",
						Fill: "#3d6b56", ShadowFill: "#1a3328", RimFill: "#f7e6c4",
						ValueRange: [2]float64{0.14, 0.88}, Edge: "hard", ContrastBudget: 0.88, NegativeSpaceBuffer: 0.05, OccludesAllowed: true,
					},
				},
			},
			Light: Light{
				Sources: []LightSource{
					{ID: "studio-key", Kind: "key", AzimuthDeg: 225, ElevationDeg: 48, ColorTempK: 5200, Intensity: 0.85, Falloff: "medium"},
				},
				AmbientValue: 0.25,
			},
			Medium: Medium{Style: "painterly-vector", EdgeBlurPx: 1.5, BrushScale: 0.9},
			Intent: Intent{
				ClimaxNode:    "crest-subject",
				FocalPriority: []string{"crest-subject"},
				NarrativeBeat: "Crisp layered spot emblem with luminous rim edge",
				Constraints: Constraints{
					EnforceContrastHierarchy: true,
					EnforceNegativeSpace:     true,
					CheckTangents:            true,
				},
			},
		}

	default: // "mona-lisa", "portrait", "chiaroscuro"
		if strings.TrimSpace(title) == "" {
			title = "Chiaroscuro Portrait"
		}
		return &Spec{
			Version: Version,
			Seed:    1503,
			Rev:     1,
			Title:   title,
			Frame: Frame{
				Width:      width,
				Height:     height,
				PresetID:   "mona-lisa",
				Projection: "aerial-perspective",
				HorizonY:   0.44,
				Grain:      "linen",
				Bg:         "#2b241d",
			},
			Layout: Layout{
				Planes: []Plane{
					{ID: "distant-valley", Z: 1, BaseValue: 0.54, TempShift: -0.22, AmbientFog: 0.55, Fill: "#5d6f6a"},
					{ID: "mid-parapet", Z: 2, BaseValue: 0.28, TempShift: 0.12, AmbientFog: 0.18, Fill: "#3b3024"},
					{ID: "portrait-fg", Z: 3, BaseValue: 0.18, TempShift: 0.45, AmbientFog: 0.0, Fill: "#1e1610"},
				},
				Groups: []MassNode{
					{
						ID: "sfumato-hills", Name: "Atmospheric Valley", Kind: "mass", PlaneID: "distant-valley", Z: 2,
						Bounds: Bounds{X: 0.04, Y: 0.10, W: 0.92, H: 0.36}, Shape: "polygon",
						Points: []Pt2{{0.04, 0.44}, {0.22, 0.18}, {0.50, 0.34}, {0.78, 0.16}, {0.96, 0.42}},
						Fill: "#5a6e66", ShadowFill: "#323d3b", ValueRange: [2]float64{0.24, 0.62}, Edge: "sfumato", ContrastBudget: 0.34,
					},
					{
						ID: "velvet-robe", Name: "Drapery Mass", Kind: "mass", PlaneID: "portrait-fg", Z: 4,
						Bounds: Bounds{X: 0.19, Y: 0.44, W: 0.62, H: 0.52}, Shape: "ellipse",
						Fill: "#3d2a1d", ShadowFill: "#140e0a", RimFill: "#8d6846",
						ValueRange: [2]float64{0.08, 0.58}, Edge: "sfumato", ContrastBudget: 0.62, OccludesAllowed: true,
					},
				},
				Actors: []MassNode{
					{
						ID: "sitter", Name: "Portrait Subject", Kind: "actor", PlaneID: "portrait-fg", Z: 6,
						Bounds: Bounds{X: 0.35, Y: 0.15, W: 0.30, H: 0.34}, Shape: "ellipse",
						Fill: "#d6ad82", ShadowFill: "#473121", RimFill: "#f2ddb6",
						ValueRange: [2]float64{0.14, 0.90}, Edge: "sfumato", ContrastBudget: 0.94, NegativeSpaceBuffer: 0.08,
						Landmarks: map[string]Pt2{
							"head":      {X: 0.50, Y: 0.28},
							"eyes":      {X: 0.485, Y: 0.27},
							"mouth":     {X: 0.495, Y: 0.355},
							"shoulders": {X: 0.50, Y: 0.50},
							"hands":     {X: 0.52, Y: 0.76},
						},
					},
				},
				Vectors: []VectorRay{
					{ID: "sitter-gaze", Kind: "gaze", From: "sitter#eyes", To: "0.42,0.58", Weight: 0.90},
					{ID: "drapery-sweep", Kind: "gesture", From: "sitter#shoulders", To: "sitter#hands", Weight: 0.72},
				},
			},
			Light: Light{
				Sources: []LightSource{
					{ID: "key-northern", Kind: "key", AzimuthDeg: 225, ElevationDeg: 40, ColorTempK: 4300, Intensity: 0.90, Falloff: "soft"},
					{ID: "ambient-sky", Kind: "fill", AzimuthDeg: 45, ElevationDeg: 65, ColorTempK: 7200, Intensity: 0.28, Falloff: "soft"},
				},
				AmbientValue: 0.14,
			},
			Medium: Medium{Style: "sfumato-oil", EdgeBlurPx: 4.5, BrushScale: 1.0},
			Intent: Intent{
				ClimaxNode:    "sitter",
				FocalPriority: []string{"sitter", "velvet-robe"},
				NarrativeBeat: "Warm chiaroscuro focal visage over cool aerial valley",
				Constraints: Constraints{
					EnforceContrastHierarchy: true,
					EnforceNegativeSpace:     true,
					CheckTangents:            true,
					EnforceDepthAttenuation:  true,
				},
			},
		}
	}
}
