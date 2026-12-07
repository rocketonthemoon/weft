package artstruct

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Diagnostic reports a schema error or compositional warning tied to a path and remediation hint.
type Diagnostic struct {
	Code    string `json:"code"`
	Level   string `json:"level"` // "error" | "warning"
	Path    string `json:"path"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// CompositionMetrics summarizes objective structural & tonal quality indicators.
type CompositionMetrics struct {
	PlaneCount              int     `json:"planeCount"`
	MassCount               int     `json:"massCount"`
	ActorCount              int     `json:"actorCount"`
	VectorCount             int     `json:"vectorCount"`
	FocalContrastMargin     float64 `json:"focalContrastMargin"`
	NegativeSpaceViolations int     `json:"negativeSpaceViolations"`
	TangentWarnings         int     `json:"tangentWarnings"`
}

// Report is returned by Validate and ApplyPatch.
type Report struct {
	Valid    bool               `json:"valid"`
	Errors   []Diagnostic       `json:"errors"`
	Warnings []Diagnostic       `json:"warnings"`
	Metrics  CompositionMetrics `json:"metrics"`
}

var (
	validEdges  = map[string]bool{"": true, "hard": true, "soft": true, "lost-and-found": true, "sfumato": true}
	validShapes = map[string]bool{"": true, "ellipse": true, "rect": true, "polygon": true, "path": true}
	validStyles = map[string]bool{
		"sfumato-oil": true, "tenebrist-oil": true, "gouache": true, "ink-wash": true, "painterly-vector": true,
		"editorial-ink": true, "editorial-color": true, "flat-vector": true, "duotone-vector": true,
	}
)

// Validate checks schema bounds, ID references, and compositional invariants.
func Validate(spec *Spec) Report {
	rep := Report{
		Errors:   []Diagnostic{},
		Warnings: []Diagnostic{},
	}
	if spec == nil {
		rep.Errors = append(rep.Errors, Diagnostic{Code: "nil_spec", Level: "error", Path: "/", Message: "Spec cannot be null"})
		return rep
	}

	if spec.Version != Version {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "bad_version", Level: "error", Path: "/version",
			Message: fmt.Sprintf("Unsupported version %q; expected %q", spec.Version, Version),
			Hint:    `Set "version": "art-struct/1.0"`,
		})
	}
	if spec.Frame.Width < 64 || spec.Frame.Width > 8192 || spec.Frame.Height < 64 || spec.Frame.Height > 8192 {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "bad_frame_dims", Level: "error", Path: "/frame",
			Message: fmt.Sprintf("Canvas dimensions %dx%d must be within 64..8192", spec.Frame.Width, spec.Frame.Height),
		})
	}
	if spec.Frame.HorizonY < 0 || spec.Frame.HorizonY > 1 {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "out_of_bounds", Level: "error", Path: "/frame/horizonY",
			Message: "horizonY must be between 0.0 and 1.0",
		})
	}
	if spec.Medium.Style != "" && !validStyles[spec.Medium.Style] {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "bad_medium_style", Level: "error", Path: "/medium/style",
			Message: fmt.Sprintf("Unknown medium style %q", spec.Medium.Style),
		})
	}
	if len(spec.Layout.Planes) == 0 {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "missing_planes", Level: "error", Path: "/layout/planes",
			Message: "At least one depth plane is required",
		})
	}

	planesByID := make(map[string]Plane, len(spec.Layout.Planes))
	for i, p := range spec.Layout.Planes {
		if strings.TrimSpace(p.ID) == "" {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "missing_id", Level: "error", Path: fmt.Sprintf("/layout/planes/%d/id", i), Message: "Plane id cannot be empty"})
			continue
		}
		if _, dup := planesByID[p.ID]; dup {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "duplicate_id", Level: "error", Path: fmt.Sprintf("/layout/planes/%d/id", i), Message: fmt.Sprintf("Duplicate plane id %q", p.ID)})
		}
		if p.BaseValue < 0 || p.BaseValue > 1 {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: fmt.Sprintf("/layout/planes/%d/baseValue", i), Message: "Plane baseValue must be in [0, 1]"})
		}
		planesByID[p.ID] = p
	}

	nodesByID := make(map[string]MassNode, len(spec.Layout.Groups)+len(spec.Layout.Actors))
	allNodes := make([]MassNode, 0, len(spec.Layout.Groups)+len(spec.Layout.Actors))

	checkNodeList := func(nodes []MassNode, basePath string) {
		for i, n := range nodes {
			p := fmt.Sprintf("%s/%d", basePath, i)
			if strings.TrimSpace(n.ID) == "" {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "missing_id", Level: "error", Path: p + "/id", Message: "Node id cannot be empty"})
				continue
			}
			if _, dup := nodesByID[n.ID]; dup {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "duplicate_id", Level: "error", Path: p + "/id", Message: fmt.Sprintf("Duplicate node id %q", n.ID)})
			}
			if _, ok := planesByID[n.PlaneID]; !ok {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "unknown_plane", Level: "error", Path: p + "/planeId", Message: fmt.Sprintf("Unknown planeId %q", n.PlaneID)})
			}
			if n.Bounds.W <= 0 || n.Bounds.H <= 0 || n.Bounds.X < 0 || n.Bounds.Y < 0 || n.Bounds.X+n.Bounds.W > 1.0001 || n.Bounds.Y+n.Bounds.H > 1.0001 {
				rep.Errors = append(rep.Errors, Diagnostic{
					Code: "out_of_bounds", Level: "error", Path: p + "/bounds",
					Message: fmt.Sprintf("Bounds (%.3f, %.3f, %.3f, %.3f) must stay inside [0.0, 1.0]", n.Bounds.X, n.Bounds.Y, n.Bounds.W, n.Bounds.H),
				})
			}
			if n.ContrastBudget < 0 || n.ContrastBudget > 1 {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: p + "/contrastBudget", Message: "contrastBudget must be in [0.0, 1.0]"})
			}
			if n.ValueRange[0] < 0 || n.ValueRange[1] > 1 || n.ValueRange[0] > n.ValueRange[1] {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_value_range", Level: "error", Path: p + "/valueRange", Message: "valueRange must satisfy 0 <= min <= max <= 1"})
			}
			if !validEdges[n.Edge] {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_edge", Level: "error", Path: p + "/edge", Message: fmt.Sprintf("Unknown edge mode %q", n.Edge)})
			}
			if !validShapes[n.Shape] {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_shape", Level: "error", Path: p + "/shape", Message: fmt.Sprintf("Unknown shape %q", n.Shape)})
			}
			if n.Shape == "polygon" && len(n.Points) < 3 {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_polygon", Level: "error", Path: p + "/points", Message: "Polygon shape requires at least 3 vertices"})
			}
			if n.Shape == "path" && strings.TrimSpace(n.PathD) == "" {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "missing_path_d", Level: "error", Path: p + "/pathD", Message: "Path shape requires pathD"})
			}
			if n.StrokeWidth < 0 {
				rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_stroke_width", Level: "error", Path: p + "/strokeWidth", Message: "strokeWidth cannot be negative"})
			}
			for lk, pt := range n.Landmarks {
				if pt.X < 0 || pt.X > 1 || pt.Y < 0 || pt.Y > 1 {
					rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: p + "/landmarks/" + lk, Message: "Landmark point must be in [0.0, 1.0]"})
				}
			}
			nodesByID[n.ID] = n
			allNodes = append(allNodes, n)
		}
	}

	checkNodeList(spec.Layout.Groups, "/layout/groups")
	checkNodeList(spec.Layout.Actors, "/layout/actors")

	if len(spec.Light.Sources) == 0 {
		rep.Errors = append(rep.Errors, Diagnostic{Code: "missing_light", Level: "error", Path: "/light/sources", Message: "At least one light source is required"})
	}
	for i, ls := range spec.Light.Sources {
		p := fmt.Sprintf("/light/sources/%d", i)
		if ls.AzimuthDeg < -360 || ls.AzimuthDeg > 360 {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: p + "/azimuthDeg", Message: "azimuthDeg must be within -360..360"})
		}
		if ls.ElevationDeg < 0 || ls.ElevationDeg > 90 {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: p + "/elevationDeg", Message: "elevationDeg must be within 0..90"})
		}
		if ls.Intensity < 0 || ls.Intensity > 1 {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "out_of_bounds", Level: "error", Path: p + "/intensity", Message: "intensity must be within 0..1"})
		}
	}

	for i, v := range spec.Layout.Vectors {
		p := fmt.Sprintf("/layout/vectors/%d", i)
		if _, ok := ResolveEndpoint(v.From, nodesByID); !ok {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_vector_ref", Level: "error", Path: p + "/from", Message: fmt.Sprintf("Cannot resolve vector origin %q", v.From)})
		}
		if _, ok := ResolveEndpoint(v.To, nodesByID); !ok {
			rep.Errors = append(rep.Errors, Diagnostic{Code: "bad_vector_ref", Level: "error", Path: p + "/to", Message: fmt.Sprintf("Cannot resolve vector target %q", v.To)})
		}
	}

	climax, hasClimax := nodesByID[spec.Intent.ClimaxNode]
	if strings.TrimSpace(spec.Intent.ClimaxNode) == "" || !hasClimax {
		rep.Errors = append(rep.Errors, Diagnostic{
			Code: "bad_climax_node", Level: "error", Path: "/intent/climaxNode",
			Message: fmt.Sprintf("climaxNode %q must reference an existing actor or massing group", spec.Intent.ClimaxNode),
		})
	} else {
		// Contrast hierarchy invariant: focal subject should lead contrast budget.
		maxOther := 0.0
		maxOtherID := ""
		for _, n := range allNodes {
			if n.ID == climax.ID {
				continue
			}
			if n.ContrastBudget > maxOther {
				maxOther = n.ContrastBudget
				maxOtherID = n.ID
			}
		}
		margin := climax.ContrastBudget - maxOther
		rep.Metrics.FocalContrastMargin = math.Round(margin*1000) / 1000
		if maxOtherID != "" && margin < 0.05 {
			diag := Diagnostic{
				Code:    "contrast_hierarchy_violation",
				Level:   "error",
				Path:    "/intent/climaxNode",
				Message: fmt.Sprintf("climaxNode %q contrastBudget (%.2f) must exceed %q (%.2f) by at least 0.05", climax.ID, climax.ContrastBudget, maxOtherID, maxOther),
				Hint:    fmt.Sprintf("Raise /layout/...[@id='%s']/contrastBudget or lower /layout/...[@id='%s']/contrastBudget", climax.ID, maxOtherID),
			}
			if spec.Intent.Constraints.EnforceContrastHierarchy {
				rep.Errors = append(rep.Errors, diag)
			} else {
				diag.Level = "warning"
				rep.Warnings = append(rep.Warnings, diag)
			}
		}

		// Negative space buffer invariant.
		if climax.NegativeSpaceBuffer > 0 {
			buf := Bounds{
				X: math.Max(0, climax.Bounds.X-climax.NegativeSpaceBuffer),
				Y: math.Max(0, climax.Bounds.Y-climax.NegativeSpaceBuffer),
				W: math.Min(1, climax.Bounds.W+2*climax.NegativeSpaceBuffer),
				H: math.Min(1, climax.Bounds.H+2*climax.NegativeSpaceBuffer),
			}
			for _, n := range allNodes {
				if n.ID == climax.ID || n.OccludesAllowed || n.Z < climax.Z-2 {
					continue
				}
				if boundsIntersect(buf, n.Bounds) {
					rep.Metrics.NegativeSpaceViolations++
					diag := Diagnostic{
						Code:    "negative_space_violation",
						Level:   "error",
						Path:    "/intent/climaxNode",
						Message: fmt.Sprintf("Node %q intrudes into %q negativeSpaceBuffer (%.3f)", n.ID, climax.ID, climax.NegativeSpaceBuffer),
						Hint:    fmt.Sprintf("Shift %q bounds away or set occludesAllowed: true", n.ID),
					}
					if spec.Intent.Constraints.EnforceNegativeSpace {
						rep.Errors = append(rep.Errors, diag)
					} else {
						diag.Level = "warning"
						rep.Warnings = append(rep.Warnings, diag)
					}
				}
			}
		}
	}

	if spec.Intent.Constraints.CheckTangents {
		for _, n := range allNodes {
			const eps = 0.006
			if math.Abs(n.Bounds.X) < eps || math.Abs((n.Bounds.X+n.Bounds.W)-1.0) < eps ||
				math.Abs(n.Bounds.Y-spec.Frame.HorizonY) < eps || math.Abs((n.Bounds.Y+n.Bounds.H)-spec.Frame.HorizonY) < eps {
				rep.Metrics.TangentWarnings++
				rep.Warnings = append(rep.Warnings, Diagnostic{
					Code:    "tangent_warning",
					Level:   "warning",
					Path:    "/layout/" + n.ID + "/bounds",
					Message: fmt.Sprintf("Node %q forms a tight edge tangent with canvas edge or horizonY", n.ID),
					Hint:    "Nudge bounds by >= 0.02 to avoid an awkward border kiss",
				})
			}
		}
	}

	if spec.Intent.Constraints.EnforceDepthAttenuation && spec.Frame.Projection == "aerial-perspective" && len(spec.Layout.Planes) > 1 {
		planes := slices.Clone(spec.Layout.Planes)
		slices.SortFunc(planes, func(a, b Plane) int { return a.Z - b.Z })
		if planes[0].AmbientFog+0.02 < planes[len(planes)-1].AmbientFog {
			rep.Warnings = append(rep.Warnings, Diagnostic{
				Code:    "aerial_fog_inversion",
				Level:   "warning",
				Path:    "/layout/planes",
				Message: fmt.Sprintf("Distant plane %q has less ambientFog (%.2f) than foreground %q (%.2f)", planes[0].ID, planes[0].AmbientFog, planes[len(planes)-1].ID, planes[len(planes)-1].AmbientFog),
			})
		}
	}

	rep.Metrics.PlaneCount = len(spec.Layout.Planes)
	rep.Metrics.MassCount = len(spec.Layout.Groups)
	rep.Metrics.ActorCount = len(spec.Layout.Actors)
	rep.Metrics.VectorCount = len(spec.Layout.Vectors)
	rep.Valid = len(rep.Errors) == 0
	return rep
}

// ResolveEndpoint parses "actorId", "actorId#landmark", or "0.42,0.58" into normalized Pt2.
func ResolveEndpoint(ref string, nodes map[string]MassNode) (Pt2, bool) {
	s := strings.TrimSpace(ref)
	if s == "" {
		return Pt2{}, false
	}
	if strings.Contains(s, ",") {
		parts := strings.Split(s, ",")
		if len(parts) != 2 {
			return Pt2{}, false
		}
		x, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		y, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 != nil || err2 != nil || x < 0 || x > 1 || y < 0 || y > 1 {
			return Pt2{}, false
		}
		return Pt2{X: x, Y: y}, true
	}
	id := s
	landmark := ""
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		id = s[:idx]
		landmark = s[idx+1:]
	}
	n, ok := nodes[id]
	if !ok {
		return Pt2{}, false
	}
	if landmark != "" {
		pt, found := n.Landmarks[landmark]
		return pt, found
	}
	return Pt2{X: n.Bounds.X + n.Bounds.W*0.5, Y: n.Bounds.Y + n.Bounds.H*0.5}, true
}

func boundsIntersect(a, b Bounds) bool {
	return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}
