package mcp

import (
	"context"
	"regexp"
	"strings"

	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/renderer"
	"github.com/rocketonthemoon/weft/internal/types"
	"github.com/rocketonthemoon/weft/internal/vector"
)

var pxValueRe = regexp.MustCompile(`^-?(?:\d+\.?\d*|\.\d+)(?:px)?$`)

// pxStyle reads a style as plain pixels ("12", "12px"); ok is false for auto, %, var(), calc() and the like.
func pxStyle(n *types.Layer, key string) (float64, bool) {
	v := strings.TrimSpace(n.Styles[key])
	if !pxValueRe.MatchString(v) {
		return 0, false
	}
	return floatStrPx(v), true
}

func isPage(n *types.Layer) bool { return n != nil && n.ParentID == nil }

func isArtboard(doc *types.Doc, n *types.Layer) bool {
	return n != nil && n.ParentID != nil && isPage(doc.Nodes[*n.ParentID])
}

// styleBox is a layer's box from its own left/top/width/height styles, when they are all plain pixels (left and top
// default to 0). Artboards are always placed this way; other layers only when absolutely positioned.
func styleBox(doc *types.Doc, n *types.Layer) (vector.Rect, bool) {
	if !isArtboard(doc, n) && n.Styles["position"] != "absolute" {
		return vector.Rect{}, false
	}
	w, okW := pxStyle(n, "width")
	h, okH := pxStyle(n, "height")
	if !okW || !okH || w <= 0 || h <= 0 {
		return vector.Rect{}, false
	}
	x, okX := pxStyle(n, "left")
	y, okY := pxStyle(n, "top")
	if n.Styles["left"] == "" {
		x, okX = 0, true
	}
	if n.Styles["top"] == "" {
		y, okY = 0, true
	}
	if !okX || !okY {
		return vector.Rect{}, false
	}
	return vector.Rect{X: x, Y: y, W: w, H: h}, true
}

// boxMeasurer measures layers relative to their artboard: in the user's open editor tab, else headless Chrome.
// Results are cached per artboard for one tool call.
type boxMeasurer struct {
	ctx   context.Context
	p     *app.Project
	doc   *types.Doc
	cache map[string]map[string]vector.Rect // artboard → layer → box
}

func newBoxMeasurer(ctx context.Context, p *app.Project, doc *types.Doc) *boxMeasurer {
	return &boxMeasurer{ctx: ctx, p: p, doc: doc, cache: map[string]map[string]vector.Rect{}}
}

// prefetch measures ids (grouped by artboard) in one round trip per artboard.
func (m *boxMeasurer) prefetch(ids []string) {
	groups := map[string][]string{}
	var order []string
	for _, id := range ids {
		ab, err := m.p.ArtboardOf(id)
		if err != nil || ab == id {
			continue
		}
		if _, ok := groups[ab]; !ok {
			order = append(order, ab)
		}
		groups[ab] = append(groups[ab], id)
	}
	for _, ab := range order {
		got := m.cache[ab]
		if got == nil {
			got = map[string]vector.Rect{}
			m.cache[ab] = got
		}
		list := groups[ab]
		if measured := m.p.MeasureInTab(m.ctx, ab, list, []string{"box"}); measured != nil {
			for _, id := range list {
				if b := extractUsableBox(measured[id]); b != nil {
					got[id] = vector.Rect{X: b["x"].(float64), Y: b["y"].(float64), W: b["width"].(float64), H: b["height"].(float64)}
				}
			}
		}
		var missing []string
		for _, id := range list {
			if _, ok := got[id]; !ok {
				missing = append(missing, id)
			}
		}
		if len(missing) == 0 || m.p.Renderer == nil || !m.p.Renderer.Available() {
			continue
		}
		w, h := m.p.ArtboardSize(ab)
		cm, err := m.p.Renderer.Computed(m.ctx, renderer.ComputedOpts{ArtboardID: ab, NodeIDs: missing, Width: w, Height: h, Properties: []string{"box"}})
		if err != nil {
			continue
		}
		for _, id := range missing {
			if c := cm[id]; c != nil && c.Box.Width > 0 && c.Box.Height > 0 {
				got[id] = vector.Rect{X: float64(c.Box.X), Y: float64(c.Box.Y), W: float64(c.Box.Width), H: float64(c.Box.Height)}
			}
		}
	}
}

// inArtboard is the measured box of a layer relative to its artboard (an artboard itself is at 0,0).
func (m *boxMeasurer) inArtboard(id string) (vector.Rect, bool) {
	n := m.doc.Nodes[id]
	if n == nil {
		return vector.Rect{}, false
	}
	if isArtboard(m.doc, n) {
		w, h := m.p.ArtboardSize(id)
		return vector.Rect{W: w, H: h}, true
	}
	ab, err := m.p.ArtboardOf(id)
	if err != nil {
		return vector.Rect{}, false
	}
	if r, ok := m.cache[ab][id]; ok {
		return r, true
	}
	m.prefetch([]string{id})
	r, ok := m.cache[ab][id]
	return r, ok
}

// inParent is a layer's box in parentID's coordinates: from its styles when it is a direct child placed in pixels,
// else measured (both measured relative to the same artboard).
func (m *boxMeasurer) inParent(id, parentID string) (vector.Rect, bool) {
	n := m.doc.Nodes[id]
	if n == nil {
		return vector.Rect{}, false
	}
	if n.ParentID != nil && *n.ParentID == parentID {
		if r, ok := styleBox(m.doc, n); ok {
			return r, true
		}
	}
	if isPage(m.doc.Nodes[parentID]) {
		return vector.Rect{}, false // artboards without pixel geometry
	}
	r, ok := m.inArtboard(id)
	if !ok {
		return vector.Rect{}, false
	}
	pr, ok := m.inArtboard(parentID)
	if !ok {
		return vector.Rect{}, false
	}
	return vector.Rect{X: r.X - pr.X, Y: r.Y - pr.Y, W: r.W, H: r.H}, true
}
