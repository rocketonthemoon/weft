package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/types"
	"github.com/rocketonthemoon/weft/internal/vector"
)

// edit_path: the canvas's point editor for agents. Read a path as numbered points with handles, then move, add,
// delete or reshape single points; saved like the canvas saves an edit (the <svg> frame refits around the path,
// and a Boolean's result is recalculated when one of its sources changes).

var pathEditOps = []string{"move", "handles", "mode", "insert", "add", "delete", "close", "open", "add_subpath", "delete_subpath"}

type xy struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type pathEdit struct {
	Op      string      `json:"op"`
	Subpath int         `json:"subpath"`
	Index   *int        `json:"index"`
	X       *float64    `json:"x"`
	Y       *float64    `json:"y"`
	Dx      *float64    `json:"dx"`
	Dy      *float64    `json:"dy"`
	In      *xy         `json:"in"`
	Out     *xy         `json:"out"`
	Mode    string      `json:"mode"`
	T       *float64    `json:"t"`
	Points  [][]float64 `json:"points"`
	Closed  *bool       `json:"closed"`

	inSet, outSet bool // "in": null / "out": null remove a handle
}

var pathEditKeys = []string{"op", "subpath", "index", "x", "y", "dx", "dy", "in", "out", "mode", "t", "points", "closed"}

// editablePath finds the path layer nodeId means: the path itself, a shape (converted to a path), or an <svg> with
// one visible shape. Boolean results are refused (they are recalculated from the sources).
func editablePath(doc *types.Doc, id string) (shape, svg *types.Layer, err error) {
	n := doc.Nodes[id]
	if n == nil {
		return nil, nil, fmt.Errorf("node %s not found", id)
	}
	shape = n
	if n.Tag == "svg" || n.Tag == "g" {
		shapes := visibleShapes(doc, id, nil)
		if len(shapes) != 1 {
			return nil, nil, fmt.Errorf("%s (%q) has %d shapes: pass the id of the path to edit", id, n.Name, len(shapes))
		}
		shape = shapes[0]
	}
	if layerSubpaths(shape) == nil {
		return nil, nil, fmt.Errorf("%s (%q) isn't a vector shape (path, rect, ellipse, circle, line, polygon or polyline)", shape.ID, shape.Name)
	}
	if shape.Attrs["data-bool-role"] == "result" {
		return nil, nil, fmt.Errorf("%s is a Boolean's result, which is worked out from its sources: edit a source path (inspect_nodes with include: [\"children\"] lists them), or flatten it first with boolean_nodes", shape.ID)
	}
	svg = enclosingSvg(doc, shape.ID)
	if svg == nil {
		return nil, nil, fmt.Errorf("%s isn't inside an <svg>", shape.ID)
	}
	return shape, svg, nil
}

func pathListing(shape, svg *types.Layer, subs []vector.Subpath) map[string]any {
	list := make([]map[string]any, len(subs))
	for si, sp := range subs {
		pts := make([]map[string]any, len(sp.Points))
		for i, p := range sp.Points {
			pt := map[string]any{"index": i, "x": vector.Round2(p.X), "y": vector.Round2(p.Y), "mode": vector.PointMode(p)}
			if p.InDx != 0 || p.InDy != 0 {
				pt["in"] = map[string]float64{"x": vector.Round2(p.InDx), "y": vector.Round2(p.InDy)}
			}
			if p.OutDx != 0 || p.OutDy != 0 {
				pt["out"] = map[string]float64{"x": vector.Round2(p.OutDx), "y": vector.Round2(p.OutDy)}
			}
			pts[i] = pt
		}
		list[si] = map[string]any{"subpath": si, "closed": sp.Closed, "points": pts}
	}
	vb := viewBoxOf(svg)
	out := map[string]any{
		"nodeId": shape.ID, "svgId": svg.ID, "subpaths": list, "d": vector.SerializePath(subs),
		"viewBox": map[string]float64{"x": vb.X, "y": vb.Y, "width": vb.W, "height": vb.H},
	}
	if w, ok := pxStyle(svg, "width"); ok && vb.W > 0 && math.Abs(w/vb.W-1) > 1e-3 {
		out["scale"] = vector.Round2(w / vb.W)
	}
	return out
}

func (e *pathEdit) point(subs []vector.Subpath) (*vector.Subpath, int, error) {
	if e.Subpath < 0 || e.Subpath >= len(subs) {
		return nil, 0, fmt.Errorf("%s: subpath %d doesn't exist (the path has %d)", e.Op, e.Subpath, len(subs))
	}
	sp := &subs[e.Subpath]
	if e.Index == nil {
		return sp, 0, fmt.Errorf("%s needs index", e.Op)
	}
	if *e.Index < 0 || *e.Index >= len(sp.Points) {
		return sp, 0, fmt.Errorf("%s: point %d doesn't exist (subpath %d has %d points)", e.Op, *e.Index, e.Subpath, len(sp.Points))
	}
	return sp, *e.Index, nil
}

func applyPathEdit(subs []vector.Subpath, e pathEdit) ([]vector.Subpath, error) {
	switch e.Op {
	case "move":
		sp, i, err := e.point(subs)
		if err != nil {
			return nil, err
		}
		p := &sp.Points[i]
		switch {
		case e.X != nil && e.Y != nil:
			p.X, p.Y = *e.X, *e.Y
		case e.Dx != nil || e.Dy != nil:
			if e.Dx != nil {
				p.X += *e.Dx
			}
			if e.Dy != nil {
				p.Y += *e.Dy
			}
		default:
			return nil, fmt.Errorf("move needs x and y (where the point goes) or dx / dy (how far)")
		}
	case "handles":
		sp, i, err := e.point(subs)
		if err != nil {
			return nil, err
		}
		if !e.inSet && !e.outSet {
			return nil, fmt.Errorf("handles needs in and/or out: { x, y } relative to the point, or null to remove it")
		}
		p := &sp.Points[i]
		if e.inSet {
			p.InDx, p.InDy = 0, 0
			if e.In != nil {
				p.InDx, p.InDy = e.In.X, e.In.Y
			}
		}
		if e.outSet {
			p.OutDx, p.OutDy = 0, 0
			if e.Out != nil {
				p.OutDx, p.OutDy = e.Out.X, e.Out.Y
			}
		}
	case "mode":
		sp, i, err := e.point(subs)
		if err != nil {
			return nil, err
		}
		if err := checkEnum("mode", e.Mode, vector.ModeStraight, vector.ModeMirrored, vector.ModeAsymmetric, vector.ModeIndependent); err != nil || e.Mode == "" {
			return nil, fmt.Errorf("mode needs mode: straight, mirrored, asymmetric or independent")
		}
		prev, next := vector.Neighbours(*sp, i)
		var pc, nc *vector.Anchor
		if prev != nil {
			c := *prev
			pc = &c
		}
		if next != nil {
			c := *next
			nc = &c
		}
		sp.Points[i] = vector.SetPointMode(sp.Points[i], e.Mode, pc, nc)
	case "insert":
		if e.Index != nil {
			if e.Subpath < 0 || e.Subpath >= len(subs) {
				return nil, fmt.Errorf("insert: subpath %d doesn't exist", e.Subpath)
			}
			sp := &subs[e.Subpath]
			if *e.Index < 0 || *e.Index >= vector.SegmentCount(*sp) {
				return nil, fmt.Errorf("insert: segment %d doesn't exist (subpath %d has %d)", *e.Index, e.Subpath, vector.SegmentCount(*sp))
			}
			t := 0.5
			if e.T != nil {
				t = *e.T
			}
			if t <= 0 || t >= 1 {
				return nil, fmt.Errorf("insert: t must be between 0 and 1")
			}
			vector.InsertPoint(sp, *e.Index, t)
			break
		}
		if e.X == nil || e.Y == nil {
			return nil, fmt.Errorf("insert needs x and y (adds a point on the path where it passes nearest), or index (a segment: from that point to the next) and t")
		}
		si, seg, t, _, ok := vector.ClosestSegment(subs, vector.Vec2{X: *e.X, Y: *e.Y})
		if !ok || t <= 1e-3 || t >= 1-1e-3 {
			return nil, fmt.Errorf("insert: there is already a point there")
		}
		vector.InsertPoint(&subs[si], seg, t)
	case "add":
		if e.Subpath < 0 || e.Subpath >= len(subs) {
			return nil, fmt.Errorf("add: subpath %d doesn't exist", e.Subpath)
		}
		if e.X == nil || e.Y == nil {
			return nil, fmt.Errorf("add needs x and y")
		}
		sp := &subs[e.Subpath]
		at := len(sp.Points)
		if e.Index != nil {
			if *e.Index < 0 || *e.Index >= len(sp.Points) {
				return nil, fmt.Errorf("add: point %d doesn't exist", *e.Index)
			}
			at = *e.Index + 1
		}
		p := vector.Anchor{X: *e.X, Y: *e.Y}
		sp.Points = append(sp.Points[:at], append([]vector.Anchor{p}, sp.Points[at:]...)...)
	case "delete":
		sp, i, err := e.point(subs)
		if err != nil {
			return nil, err
		}
		sp.Points = append(sp.Points[:i], sp.Points[i+1:]...)
		if sp.Closed && len(sp.Points) < 3 {
			sp.Closed = false
		}
		if len(sp.Points) < 2 {
			subs = append(subs[:e.Subpath], subs[e.Subpath+1:]...)
		}
	case "close", "open":
		if e.Subpath < 0 || e.Subpath >= len(subs) {
			return nil, fmt.Errorf("%s: subpath %d doesn't exist", e.Op, e.Subpath)
		}
		if e.Op == "close" && len(subs[e.Subpath].Points) < 3 {
			return nil, fmt.Errorf("close needs 3 or more points")
		}
		subs[e.Subpath].Closed = e.Op == "close"
	case "add_subpath":
		if len(e.Points) < 2 {
			return nil, fmt.Errorf("add_subpath needs points: [[x, y], …] (2 or more)")
		}
		sp := vector.Subpath{Closed: e.Closed != nil && *e.Closed}
		for _, p := range e.Points {
			if len(p) != 2 {
				return nil, fmt.Errorf("add_subpath: each point is [x, y]")
			}
			sp.Points = append(sp.Points, vector.Anchor{X: p[0], Y: p[1]})
		}
		subs = append(subs, sp)
	case "delete_subpath":
		if e.Subpath < 0 || e.Subpath >= len(subs) {
			return nil, fmt.Errorf("delete_subpath: subpath %d doesn't exist", e.Subpath)
		}
		subs = append(subs[:e.Subpath], subs[e.Subpath+1:]...)
	default:
		return nil, checkEnum("op", e.Op, pathEditOps...)
	}
	return subs, nil
}

// svgRefit moves and resizes an absolutely positioned <svg> so its viewBox hugs subs; subs come back shifted to match.
func svgRefit(svg *types.Layer, subs []vector.Subpath) (*app.NodeBatchOp, []vector.Subpath, float64, float64) {
	vb := viewBoxOf(svg)
	f := vector.Fit(subs)
	curW, okW := pxStyle(svg, "width")
	curH, okH := pxStyle(svg, "height")
	if !okW {
		curW = vb.W
	}
	if !okH {
		curH = vb.H
	}
	sx, sy := curW/vb.W, curH/vb.H
	op := &app.NodeBatchOp{Op: "update", ID: svg.ID, Patch: map[string]any{
		"attrs": map[string]any{"viewBox": f.ViewBox},
		"styles": map[string]any{
			"left": px(floatStrPx(svg.Styles["left"]) + (f.OffsetX-vb.X)*sx), "top": px(floatStrPx(svg.Styles["top"]) + (f.OffsetY-vb.Y)*sy),
			"width": px(max(1, f.W*sx)), "height": px(max(1, f.H*sy)),
		},
	}}
	return op, f.Subpaths, -f.OffsetX, -f.OffsetY
}

func shapePatch(shape *types.Layer, subs []vector.Subpath) map[string]any {
	attrs := map[string]any{"d": vector.SerializePath(subs)}
	patch := map[string]any{"attrs": attrs}
	if shape.Tag != "path" {
		patch["tag"] = "path"
		for _, k := range primitiveAttrKeys {
			if _, ok := shape.Attrs[k]; ok {
				attrs[k] = nil
			}
		}
	}
	return patch
}

// savePathEdit writes the edited path like the canvas does, in one undo step.
func savePathEdit(ctx context.Context, p *app.Project, doc *types.Doc, shape, svg *types.Layer, subs []vector.Subpath) error {
	var ops []app.NodeBatchOp
	grp := (*types.Layer)(nil)
	if shape.ParentID != nil && shape.Attrs["data-bool-role"] == "source" {
		if g := doc.Nodes[*shape.ParentID]; g != nil && g.Attrs["data-bool"] != "" {
			grp = g
		}
	}
	if grp == nil {
		if len(subs) > 0 && svg.Styles["position"] == "absolute" && len(svg.Children) == 1 && svg.Children[0] == shape.ID {
			op, fitted, _, _ := svgRefit(svg, subs)
			ops = append(ops, *op)
			subs = fitted
		}
		ops = append(ops, app.NodeBatchOp{Op: "update", ID: shape.ID, Patch: shapePatch(shape, subs)})
		_, err := p.NodesBatchAs(ctx, ops, "mcp", "Edit path", shape.Name)
		return err
	}
	// A Boolean source: recalculate the result from every source, in the same step.
	type src struct {
		n    *types.Layer
		subs []vector.Subpath
	}
	var srcs []src
	var result *types.Layer
	for _, cid := range grp.Children {
		c := doc.Nodes[cid]
		switch {
		case c == nil:
		case c.ID == shape.ID:
			srcs = append(srcs, src{c, subs})
		case c.Attrs["data-bool-role"] == "source":
			if s := layerSubpaths(c); len(s) > 0 {
				srcs = append(srcs, src{c, s})
			}
		case c.Attrs["data-bool-role"] == "result":
			result = c
		}
	}
	shapes := make([][]vector.Subpath, 0, len(srcs))
	for _, s := range srcs {
		if len(s.subs) > 0 {
			shapes = append(shapes, s.subs)
		}
	}
	res := vector.BooleanMany(shapes, vector.Op(grp.Attrs["data-bool"]))
	dx, dy := 0.0, 0.0
	if len(res) > 0 && svg.Styles["position"] == "absolute" && len(svg.Children) == 1 && svg.Children[0] == grp.ID {
		var op *app.NodeBatchOp
		op, res, dx, dy = svgRefit(svg, res)
		ops = append(ops, *op)
	}
	for _, s := range srcs {
		if s.n.ID == shape.ID || dx != 0 || dy != 0 {
			ops = append(ops, app.NodeBatchOp{Op: "update", ID: s.n.ID, Patch: shapePatch(s.n, vector.Translate(s.subs, dx, dy))})
		}
	}
	if result != nil {
		ops = append(ops, app.NodeBatchOp{Op: "update", ID: result.ID, Patch: map[string]any{"attrs": map[string]any{"d": vector.SerializePath(res)}}})
	}
	_, err := p.NodesBatchAs(ctx, ops, "mcp", "Edit path", grp.Name)
	return err
}

func registerPathTools(srv *sdkmcp.Server, a *app.App) {
	point := objSchema(map[string]any{
		"op":      enumProp(pathEditOps, ""),
		"subpath": intProp(intPtr(0), nil, "Which subpath (default 0)"),
		"index":   intProp(intPtr(0), nil, "Point index (move, handles, mode, delete; add puts the new point after it); for insert, the segment from this point to the next"),
		"x":       numProp(nil, nil, false, "move: where the point goes; add / insert: the new point"),
		"y":       numProp(nil, nil, false, ""),
		"dx":      numProp(nil, nil, false, "move: by how much (instead of x / y)"),
		"dy":      numProp(nil, nil, false, ""),
		"in": map[string]any{
			"oneOf": []any{
				map[string]any{
					"type": "object",
					"properties": map[string]any{
						"x": map[string]any{"type": "number"},
						"y": map[string]any{"type": "number"},
					},
					"additionalProperties": false,
				},
				map[string]any{"type": "null"},
			},
			"description": "handles: the incoming handle { x, y }, relative to the point; null removes it",
		},
		"out": map[string]any{
			"oneOf": []any{
				map[string]any{
					"type": "object",
					"properties": map[string]any{
						"x": map[string]any{"type": "number"},
						"y": map[string]any{"type": "number"},
					},
					"additionalProperties": false,
				},
				map[string]any{"type": "null"},
			},
			"description": "handles: the outgoing handle { x, y }, relative to the point; null removes it",
		},
		"mode":   enumProp([]string{vector.ModeStraight, vector.ModeMirrored, vector.ModeAsymmetric, vector.ModeIndependent}, "mode: straight (corner, no handles), mirrored (smooth, equal handles), asymmetric (smooth, own lengths), independent (cusp)"),
		"t":      numProp(nil, nil, false, "insert with index: where on the segment, between 0 and 1 (default 0.5)"),
		"points": arrProp(arrProp(map[string]any{"type": "number"}, intPtr(2), nil, ""), intPtr(2), nil, "add_subpath: [[x, y], …]"),
		"closed": boolProp("add_subpath: close it"),
	}, "op")
	registerTool(srv, "edit_path",
		`Edit a vector path point by point, like the canvas's point editor. Without edits it lists the path: subpaths of numbered points, each with x, y, mode (straight | mirrored | asymmetric | independent) and in / out handles relative to the point, in the <svg>'s viewBox units (scale says how many px one unit is when it isn't 1). With edits (applied in order, each seeing the result of the last) it changes the path in one undo step: move a point (x, y or dx, dy), set its handles, change its mode (mirrored on a corner adds smooth handles), insert a point on the curve without changing its shape (at x, y nearest the path, or on segment index at t), add a point after index, delete one, close / open a subpath, add_subpath / delete_subpath. nodeId: a path, a shape (rect, ellipse, … becomes a path), or an <svg> holding one shape. The <svg> frame refits around the path, and editing a Boolean's source recalculates its result. Returns the path as it is after the edits (coordinates shift when the frame refits).`,
		objSchema(map[string]any{
			"nodeId": strProp(""),
			"edits":  arrProp(point, intPtr(1), intPtr(200), ""),
		}, "nodeId"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			p := a.ProjectFrom(ctx)
			var in struct {
				NodeID string            `json:"nodeId"`
				Edits  []json.RawMessage `json:"edits"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeId", "edits"}, &in); err != nil {
				return errResult(err)
			}
			doc := p.PublishedState()
			shape, svg, err := editablePath(doc, in.NodeID)
			if err != nil {
				return errResult(err)
			}
			subs := layerSubpaths(shape)
			if !rawPresent(req.Params.Arguments, "edits") {
				return textResult(pathListing(shape, svg, subs))
			}
			if len(in.Edits) == 0 {
				return errMsgResult("edits must have at least 1 edit (leave it out to read the path)")
			}
			if err := validateStrictRawObjects(in.Edits, pathEditKeys); err != nil {
				return errResult(err)
			}
			for i, raw := range in.Edits {
				var e pathEdit
				if err := json.Unmarshal(raw, &e); err != nil {
					return errResult(fmt.Errorf("edits[%d]: %v", i, err))
				}
				e.inSet, e.outSet = hasKey(raw, "in"), hasKey(raw, "out")
				if subs, err = applyPathEdit(subs, e); err != nil {
					return errResult(fmt.Errorf("edits[%d]: %v", i, err))
				}
			}
			if len(subs) == 0 {
				return errMsgResult("the edits would leave no path: delete the layer with manage_nodes({ action: \"delete\", nodeIds: [...] }) instead")
			}
			if err := savePathEdit(ctx, p, doc, shape, svg, subs); err != nil {
				return errResult(err)
			}
			doc = p.PublishedState()
			shape, svg = doc.Nodes[shape.ID], doc.Nodes[svg.ID]
			if shape == nil || svg == nil {
				return writeResult(p, map[string]any{"updated": true})
			}
			return writeResult(p, pathListing(shape, svg, layerSubpaths(shape)))
		},
	)
}

// hasKey reports whether an object has key, even when its value is null.
func hasKey(raw json.RawMessage, key string) bool {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	_, ok := obj[key]
	return ok
}
