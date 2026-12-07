package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/types"
	"github.com/rocketonthemoon/weft/internal/vector"
)

// The same vector operations as the canvas (ui/src/editor/vector/boolean-ops.ts), run on the server so agents
// get identical layers: a Boolean is <svg> > <g data-bool=op> > hidden source paths + one result path.

var paintAttrKeys = []string{"fill", "fill-opacity", "stroke", "stroke-width", "stroke-linecap", "stroke-linejoin", "stroke-dasharray", "stroke-dashoffset", "vector-effect"}

var primitiveAttrKeys = []string{"cx", "cy", "rx", "ry", "r", "x1", "y1", "x2", "y2", "x", "y", "width", "height", "points"}

var boolLabels = map[vector.Op]string{vector.Union: "Union", vector.Subtract: "Subtract", vector.Intersect: "Intersect", vector.Difference: "Difference"}

var vectorOps = []string{"union", "subtract", "intersect", "difference", "flatten", "split"}

// htmlLeafSkip are tags that can't become a rectangle (text, media, form controls, svg parts).
var htmlLeafSkip = map[string]bool{
	"p": true, "span": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "a": true, "button": true, "label": true,
	"img": true, "input": true, "textarea": true, "select": true, "video": true, "iframe": true, "br": true, "hr": true, "icon": true,
	"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true, "line": true, "polygon": true, "polyline": true,
}

func attrNum(n *types.Layer, key string, def float64) float64 {
	v := strings.TrimSpace(n.Attrs[key])
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
	if err != nil {
		return def
	}
	return f
}

// layerSubpaths is a vector shape layer's geometry in its own (viewBox) coordinates; nil when it isn't a shape.
func layerSubpaths(n *types.Layer) []vector.Subpath {
	if n == nil {
		return nil
	}
	switch n.Tag {
	case "path":
		return vector.ParsePathD(n.Attrs["d"])
	case "ellipse":
		return vector.Ellipse(attrNum(n, "cx", 50), attrNum(n, "cy", 50), max(0.5, attrNum(n, "rx", 50)), max(0.5, attrNum(n, "ry", 50)))
	case "circle":
		r := max(0.5, attrNum(n, "r", 50))
		return vector.Ellipse(attrNum(n, "cx", r), attrNum(n, "cy", r), r, r)
	case "line":
		return vector.Line(attrNum(n, "x1", 0), attrNum(n, "y1", 0), attrNum(n, "x2", 100), attrNum(n, "y2", 0))
	case "rect":
		return vector.RectPath(attrNum(n, "x", 0), attrNum(n, "y", 0), max(1, attrNum(n, "width", 100)), max(1, attrNum(n, "height", 100)), attrNum(n, "rx", 0), attrNum(n, "ry", 0))
	case "polygon", "polyline":
		return vector.Polygon(n.Attrs["points"], n.Tag == "polygon")
	}
	return nil
}

func enclosingSvg(doc *types.Doc, id string) *types.Layer {
	for cur := doc.Nodes[id]; cur != nil && cur.ParentID != nil; cur = doc.Nodes[*cur.ParentID] {
		if cur.Tag == "svg" {
			return cur
		}
	}
	return nil
}

func viewBoxOf(svg *types.Layer) vector.Rect {
	parts := strings.FieldsFunc(svg.Attrs["viewBox"], func(r rune) bool { return r == ' ' || r == ',' })
	if len(parts) == 4 {
		var v [4]float64
		ok := true
		for i, p := range parts {
			f, err := strconv.ParseFloat(p, 64)
			if err != nil {
				ok = false
			}
			v[i] = f
		}
		if ok && v[2] > 0 && v[3] > 0 {
			return vector.Rect{X: v[0], Y: v[1], W: v[2], H: v[3]}
		}
	}
	w, _ := pxStyle(svg, "width")
	h, _ := pxStyle(svg, "height")
	return vector.Rect{W: max(1, orDefault(w, 100)), H: max(1, orDefault(h, 100))}
}

func orDefault(v, def float64) float64 {
	if v == 0 {
		return def
	}
	return v
}

// visibleShapes are the shapes a layer draws: a Boolean group's result, not its hidden sources.
func visibleShapes(doc *types.Doc, id string, out []*types.Layer) []*types.Layer {
	n := doc.Nodes[id]
	if n == nil || n.Attrs["data-bool-role"] == "source" {
		return out
	}
	if n.Attrs["data-bool"] != "" {
		for _, cid := range n.Children {
			if c := doc.Nodes[cid]; c != nil && c.Attrs["data-bool-role"] == "result" {
				out = append(out, c)
			}
		}
		return out
	}
	if layerSubpaths(n) != nil {
		return append(out, n)
	}
	for _, cid := range n.Children {
		out = visibleShapes(doc, cid, out)
	}
	return out
}

func paintOf(shape, html *types.Layer) map[string]string {
	out := map[string]string{}
	if shape != nil {
		for _, k := range paintAttrKeys {
			if v := shape.Attrs[k]; v != "" {
				out[k] = v
			}
		}
	}
	if html != nil && len(out) == 0 {
		if bg := html.Styles["backgroundColor"]; bg != "" {
			out["fill"] = bg
		}
		if bc := html.Styles["borderColor"]; bc != "" && floatStrPx(html.Styles["borderWidth"]) > 0 {
			out["stroke"] = bc
			out["stroke-width"] = strconv.FormatFloat(floatStrPx(html.Styles["borderWidth"]), 'f', -1, 64)
		}
	}
	return out
}

type boolSource struct {
	id, name string
	subs     []vector.Subpath
	paint    map[string]string
}

func errNoGeometry(n *types.Layer) error {
	return fmt.Errorf("can't place %s (%q) without its size: open the project in the editor or give it position absolute with px left/top/width/height", n.ID, n.Name)
}

// extractSource converts a layer (an <svg>, a shape inside one, or a plain childless box) to subpaths in parentID's coordinates.
func extractSource(doc *types.Doc, m *boxMeasurer, id, parentID string) (boolSource, error) {
	n := doc.Nodes[id]
	if n == nil {
		return boolSource{}, fmt.Errorf("node %s not found", id)
	}
	svg := n
	if n.Tag != "svg" {
		svg = enclosingSvg(doc, id)
	}
	if svg != nil {
		box, ok := m.inParent(svg.ID, parentID)
		if !ok {
			return boolSource{}, errNoGeometry(svg)
		}
		vb := viewBoxOf(svg)
		shapes := visibleShapes(doc, id, nil)
		var subs []vector.Subpath
		for _, sh := range shapes {
			subs = append(subs, vector.MapRect(layerSubpaths(sh), vb, box)...)
		}
		if len(subs) == 0 {
			return boolSource{}, fmt.Errorf("%s (%q) has no vector shapes", id, n.Name)
		}
		return boolSource{id: id, name: n.Name, subs: subs, paint: paintOf(shapes[0], nil)}, nil
	}
	if len(n.Children) == 0 && n.Text == "" && !htmlLeafSkip[n.Tag] {
		box, ok := m.inParent(id, parentID)
		if !ok {
			return boolSource{}, errNoGeometry(n)
		}
		if box.W < 0.5 || box.H < 0.5 {
			return boolSource{}, fmt.Errorf("%s (%q) has no area", id, n.Name)
		}
		r := floatStrPx(n.Styles["borderRadius"])
		return boolSource{id: id, name: n.Name, subs: vector.RectPath(box.X, box.Y, box.W, box.H, r, r), paint: paintOf(nil, n)}, nil
	}
	return boolSource{}, fmt.Errorf("%s (%q) isn't a shape: combine <svg> layers, shapes inside them, or empty boxes (no children or text)", id, n.Name)
}

func isDarkColor(c string) bool {
	c = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(c)), "#")
	if len(c) == 3 {
		c = string([]byte{c[0], c[0], c[1], c[1], c[2], c[2]})
	}
	if len(c) < 6 {
		return false
	}
	v, err := strconv.ParseUint(c[:6], 16, 32)
	if err != nil {
		return false
	}
	r, g, b := float64(v>>16&255), float64(v>>8&255), float64(v&255)
	return 0.299*r+0.587*g+0.114*b < 128
}

func px(v float64) string { return strconv.FormatFloat(vector.Round2(v), 'f', -1, 64) + "px" }

func svgFrame(parentID, ref, name string, f vector.Fitted) app.NodeBatchOp {
	return app.NodeBatchOp{
		Op: "create", Ref: ref, ParentID: parentID, Tag: "svg", Name: name,
		Attrs:     map[string]any{"viewBox": f.ViewBox, "fill": "none"},
		AttrOrder: []string{"viewBox", "fill"},
		Styles: map[string]any{
			"position": "absolute", "left": px(f.OffsetX), "top": px(f.OffsetY),
			"width": px(f.W), "height": px(f.H), "overflow": "visible",
		},
		StyleOrder: []string{"position", "left", "top", "width", "height", "overflow"},
	}
}

func attrsAny(m map[string]string, order ...string) (map[string]any, []string) {
	out := make(map[string]any, len(m))
	keys := make([]string, 0, len(m))
	seen := map[string]bool{}
	for _, k := range append(append([]string{}, paintAttrKeys...), order...) {
		if v, ok := m[k]; ok && !seen[k] {
			out[k], seen[k] = v, true
			keys = append(keys, k)
		}
	}
	for k, v := range m {
		if !seen[k] {
			out[k] = v
			keys = append(keys, k)
		}
	}
	return out, keys
}

// runBoolean combines nodeIDs (in order) into a Boolean group.
func runBoolean(ctx context.Context, p *app.Project, nodeIDs []string, op vector.Op) (string, error) {
	doc := p.PublishedState()
	for _, id := range nodeIDs {
		n := doc.Nodes[id]
		if n == nil {
			return "", fmt.Errorf("node %s not found", id)
		}
		if isPage(n) || (isArtboard(doc, n) && n.Tag != "svg") {
			return "", fmt.Errorf("%s (%q) is a page or artboard: combine layers inside an artboard", id, n.Name)
		}
	}
	var parentID string
	if svg := enclosingSvg(doc, nodeIDs[0]); svg != nil {
		parentID = *svg.ParentID
	} else if doc.Nodes[nodeIDs[0]].Tag == "svg" {
		parentID = *doc.Nodes[nodeIDs[0]].ParentID
	} else {
		parentID = *doc.Nodes[nodeIDs[0]].ParentID
	}
	m := newBoxMeasurer(ctx, p, doc)
	m.prefetch(append(append([]string{}, nodeIDs...), parentID))
	sources := make([]boolSource, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		src, err := extractSource(doc, m, id, parentID)
		if err != nil {
			return "", err
		}
		sources = append(sources, src)
	}
	shapes := make([][]vector.Subpath, len(sources))
	var all []vector.Subpath
	for i, s := range sources {
		shapes[i] = s.subs
		all = append(all, s.subs...)
	}
	result := vector.BooleanMany(shapes, op)
	var fitted vector.Fitted
	if len(result) > 0 {
		fitted = vector.Fit(result)
	} else {
		fitted = vector.Fit(all)
		fitted.Subpaths = nil
	}
	label := boolLabels[op]
	resultAttrs := map[string]string{}
	for k, v := range sources[0].paint {
		resultAttrs[k] = v
	}
	if resultAttrs["fill"] == "" && resultAttrs["stroke"] == "" {
		bg := doc.Nodes[parentID].Styles["backgroundColor"]
		if bg == "" {
			bg = doc.Nodes[doc.RootID].Styles["backgroundColor"]
		}
		resultAttrs["fill"], resultAttrs["stroke"] = "#dde3e9", "#111318"
		if isDarkColor(bg) {
			resultAttrs["fill"], resultAttrs["stroke"] = "#2c313d", "#ffffff"
		}
		resultAttrs["stroke-width"] = "1.5"
	}
	resultAttrs["d"] = vector.SerializePath(fitted.Subpaths)
	resultAttrs["fill-rule"] = "nonzero"
	if op == vector.Difference || len(fitted.Subpaths) > 1 {
		resultAttrs["fill-rule"] = "evenodd"
	}
	resultAttrs["data-bool-role"] = "result"

	ops := []app.NodeBatchOp{
		svgFrame(parentID, "svg", label, fitted),
		{Op: "create", Ref: "grp", ParentID: "$svg", Tag: "g", Name: label, Attrs: map[string]any{"data-bool": string(op)}},
	}
	for _, s := range sources {
		attrs := map[string]string{}
		for k, v := range s.paint {
			attrs[k] = v
		}
		attrs["d"] = vector.SerializePath(vector.Translate(s.subs, -fitted.OffsetX, -fitted.OffsetY))
		attrs["data-bool-role"] = "source"
		a, order := attrsAny(attrs, "d", "data-bool-role")
		ops = append(ops, app.NodeBatchOp{Op: "create", ParentID: "$grp", Tag: "path", Name: s.name, Attrs: a, AttrOrder: order,
			Styles: map[string]any{"display": "none"}})
	}
	ra, rorder := attrsAny(resultAttrs, "d", "fill-rule", "data-bool-role")
	ops = append(ops, app.NodeBatchOp{Op: "create", ParentID: "$grp", Tag: "path", Name: label + " Result", Attrs: ra, AttrOrder: rorder})

	// Delete the consumed layers, and an <svg> whose shapes were all consumed.
	perSvg := map[string]int{}
	for _, id := range nodeIDs {
		if svg := enclosingSvg(doc, id); svg != nil {
			perSvg[svg.ID]++
		}
	}
	deleted := map[string]bool{}
	for _, id := range nodeIDs {
		target := id
		if svg := enclosingSvg(doc, id); svg != nil && len(svg.Children) == perSvg[svg.ID] {
			target = svg.ID
		}
		if !deleted[target] {
			deleted[target] = true
			ops = append(ops, app.NodeBatchOp{Op: "delete", ID: target})
		}
	}
	res, err := p.NodesBatchAs(ctx, ops, "mcp", label, label)
	if err != nil {
		return "", err
	}
	return createdID(res, 0), nil
}

func createdID(res []any, i int) string {
	if i >= len(res) {
		return ""
	}
	if l, ok := res[i].(*types.Layer); ok && l != nil {
		return l.ID
	}
	return ""
}

func findBoolGroup(doc *types.Doc, id string) *types.Layer {
	n := doc.Nodes[id]
	if n == nil {
		return nil
	}
	if n.Attrs["data-bool"] != "" {
		return n
	}
	for _, cid := range n.Children {
		if g := findBoolGroup(doc, cid); g != nil {
			return g
		}
	}
	return nil
}

// runFlatten turns a Boolean group into one plain path, or converts shapes (rect, ellipse, …) to paths.
func runFlatten(ctx context.Context, p *app.Project, id string) (string, error) {
	doc := p.PublishedState()
	target := doc.Nodes[id]
	if target == nil {
		return "", fmt.Errorf("node %s not found", id)
	}
	if grp := findBoolGroup(doc, id); grp != nil {
		svg := enclosingSvg(doc, grp.ID)
		if svg == nil {
			return "", fmt.Errorf("boolean group %s isn't inside an <svg>", grp.ID)
		}
		var srcs [][]vector.Subpath
		var result *types.Layer
		for _, cid := range grp.Children {
			c := doc.Nodes[cid]
			switch {
			case c == nil:
			case c.Attrs["data-bool-role"] == "source":
				if s := layerSubpaths(c); len(s) > 0 {
					srcs = append(srcs, s)
				}
			case c.Attrs["data-bool-role"] == "result":
				result = c
			}
		}
		var subs []vector.Subpath
		if len(srcs) >= 2 {
			subs = vector.BooleanMany(srcs, vector.Op(grp.Attrs["data-bool"]))
		}
		if len(subs) == 0 && result != nil {
			subs = layerSubpaths(result)
		}
		attrs := map[string]string{}
		name := grp.Name + " Path"
		if result != nil {
			name = result.Name
			for k, v := range result.Attrs {
				if k != "data-bool-role" && k != "d" {
					attrs[k] = v
				}
			}
		}
		var ops []app.NodeBatchOp
		if len(subs) > 0 && svg.Styles["position"] == "absolute" && len(svg.Children) == 1 {
			vb := viewBoxOf(svg)
			f := vector.Fit(subs)
			subs = f.Subpaths
			curW, okW := pxStyle(svg, "width")
			curH, okH := pxStyle(svg, "height")
			if !okW {
				curW = vb.W
			}
			if !okH {
				curH = vb.H
			}
			sx, sy := curW/vb.W, curH/vb.H
			ops = append(ops, app.NodeBatchOp{Op: "update", ID: svg.ID, Patch: map[string]any{
				"attrs": map[string]any{"viewBox": f.ViewBox},
				"styles": map[string]any{
					"left": px(floatStrPx(svg.Styles["left"]) + (f.OffsetX-vb.X)*sx), "top": px(floatStrPx(svg.Styles["top"]) + (f.OffsetY-vb.Y)*sy),
					"width": px(max(1, f.W*sx)), "height": px(max(1, f.H*sy)),
				},
			}})
		}
		attrs["d"] = vector.SerializePath(subs)
		a, order := attrsAny(attrs, "d")
		ops = append(ops,
			app.NodeBatchOp{Op: "create", ParentID: svg.ID, Tag: "path", Name: name, Attrs: a, AttrOrder: order},
			app.NodeBatchOp{Op: "delete", ID: grp.ID},
		)
		if _, err := p.NodesBatchAs(ctx, ops, "mcp", "Flatten", svg.Name); err != nil {
			return "", err
		}
		return svg.ID, nil
	}
	targets := []*types.Layer{target}
	if target.Tag == "svg" {
		targets = nil
		for _, cid := range target.Children {
			if c := doc.Nodes[cid]; c != nil {
				targets = append(targets, c)
			}
		}
	}
	var ops []app.NodeBatchOp
	for _, sh := range targets {
		subs := layerSubpaths(sh)
		if sh.Tag == "path" || len(subs) == 0 {
			continue
		}
		attrs := map[string]any{"d": vector.SerializePath(subs)}
		for _, k := range primitiveAttrKeys {
			if _, ok := sh.Attrs[k]; ok {
				attrs[k] = nil
			}
		}
		ops = append(ops, app.NodeBatchOp{Op: "update", ID: sh.ID, Patch: map[string]any{"tag": "path", "attrs": attrs}})
	}
	if len(ops) == 0 {
		return "", fmt.Errorf("%s (%q) has nothing to flatten: pass a Boolean group (or its <svg>) or a shape like rect, ellipse or polygon", id, target.Name)
	}
	if _, err := p.NodesBatchAs(ctx, ops, "mcp", "Flatten", target.Name); err != nil {
		return "", err
	}
	return id, nil
}

// runSplit turns a compound path (2+ subpaths) into one positioned <svg> per subpath.
func runSplit(ctx context.Context, p *app.Project, id string) ([]string, error) {
	doc := p.PublishedState()
	n := doc.Nodes[id]
	if n == nil {
		return nil, fmt.Errorf("node %s not found", id)
	}
	svg := n
	if n.Tag != "svg" {
		svg = enclosingSvg(doc, id)
	}
	if svg == nil {
		return nil, fmt.Errorf("%s (%q) isn't a vector layer", id, n.Name)
	}
	var shape *types.Layer
	var subs []vector.Subpath
	for _, sh := range visibleShapes(doc, id, nil) {
		if s := layerSubpaths(sh); len(s) > 1 {
			shape, subs = sh, s
			break
		}
	}
	if shape == nil {
		return nil, fmt.Errorf("%s (%q) has no shape with 2+ separate parts to split", id, n.Name)
	}
	parentID := *svg.ParentID
	m := newBoxMeasurer(ctx, p, doc)
	box, ok := m.inParent(svg.ID, parentID)
	if !ok {
		return nil, errNoGeometry(svg)
	}
	mapped := vector.MapRect(subs, viewBoxOf(svg), box)
	paint := paintOf(shape, nil)
	base := shape.Name
	if base == "" {
		base = "Path"
	}
	var ops []app.NodeBatchOp
	var creates []int
	k := 0
	for _, sp := range mapped {
		if len(sp.Points) == 0 {
			continue
		}
		k++
		f := vector.Fit([]vector.Subpath{sp})
		ref := fmt.Sprintf("svg_%d", k)
		creates = append(creates, len(ops))
		ops = append(ops, svgFrame(parentID, ref, fmt.Sprintf("%s %d", base, k), f))
		attrs := map[string]string{"fill-rule": "nonzero", "d": vector.SerializePath(f.Subpaths)}
		for kk, v := range paint {
			attrs[kk] = v
		}
		a, order := attrsAny(attrs, "fill-rule", "d")
		ops = append(ops, app.NodeBatchOp{Op: "create", ParentID: "$" + ref, Tag: "path", Name: "Path", Attrs: a, AttrOrder: order})
	}
	if len(svg.Children) == 1 || id == svg.ID {
		ops = append(ops, app.NodeBatchOp{Op: "delete", ID: svg.ID})
	} else {
		ops = append(ops, app.NodeBatchOp{Op: "delete", ID: shape.ID})
	}
	res, err := p.NodesBatchAs(ctx, ops, "mcp", "Split", base)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(creates))
	for _, i := range creates {
		if cid := createdID(res, i); cid != "" {
			ids = append(ids, cid)
		}
	}
	return ids, nil
}

func registerVectorTools(srv *sdkmcp.Server, a *app.App) {
	registerTool(srv, "boolean_nodes",
		`Vector operations, the same as the canvas's, in one undo step. op "union" | "subtract" | "intersect" | "difference" combines 2+ nodeIds in the given order (subtract = first minus the rest) into one Boolean layer: <svg> > <g data-bool> holding the hidden source paths and the visible result path (editable later; the sources keep their names). Sources: <svg> layers, shapes inside them, or empty boxes (a div with a background and no children or text becomes a rectangle with its border-radius). They move into the first layer's parent. op "flatten" (1 nodeId): turn a Boolean layer into one plain path, or convert shapes (rect, ellipse, circle, line, polygon) to <path>. op "split" (1 nodeId): turn a path with separate parts into one <svg> layer per part. Layers are measured in the user's open editor tab (else headless Chrome); absolutely positioned layers with px left/top/width/height need neither. Returns the new or changed layer ids.`,
		objSchema(map[string]any{
			"nodeIds": idsProp("Layers in order: 2+ for union/subtract/intersect/difference, exactly 1 for flatten/split"),
			"op":      enumProp(vectorOps, ""),
		}, "nodeIds", "op"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			p := a.ProjectFrom(ctx)
			var in struct {
				NodeIDs []string `json:"nodeIds"`
				Op      string   `json:"op"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeIds", "op"}, &in); err != nil {
				return errResult(err)
			}
			if err := checkEnum("op", in.Op, vectorOps...); err != nil {
				return errResult(err)
			}
			seen := map[string]bool{}
			for _, id := range in.NodeIDs {
				if seen[id] {
					return errMsgResult("nodeIds has " + id + " twice")
				}
				seen[id] = true
			}
			switch in.Op {
			case "flatten", "split":
				if len(in.NodeIDs) != 1 {
					return errMsgResult(in.Op + " takes exactly 1 node id")
				}
				if in.Op == "flatten" {
					id, err := runFlatten(ctx, p, in.NodeIDs[0])
					if err != nil {
						return errResult(err)
					}
					return writeResult(p, map[string]any{"id": id, "node": SummaryOf(p.PublishedState(), id)})
				}
				ids, err := runSplit(ctx, p, in.NodeIDs[0])
				if err != nil {
					return errResult(err)
				}
				return writeResult(p, map[string]any{"ids": ids})
			}
			if len(in.NodeIDs) < 2 {
				return errMsgResult(in.Op + " needs 2 or more node ids")
			}
			id, err := runBoolean(ctx, p, in.NodeIDs, vector.Op(in.Op))
			if err != nil {
				return errResult(err)
			}
			out := map[string]any{"id": id, "node": SummaryOf(p.PublishedState(), id)}
			if doc := p.PublishedState(); doc.Nodes[id] != nil {
				for _, gid := range doc.Nodes[id].Children {
					for _, cid := range doc.Nodes[gid].Children {
						if c := doc.Nodes[cid]; c != nil && c.Attrs["data-bool-role"] == "result" {
							out["resultId"], out["d"] = c.ID, c.Attrs["d"]
							if c.Attrs["d"] == "" {
								out["note"] = "The shapes don't overlap that way, so the result is empty"
							}
						}
					}
				}
			}
			return writeResult(p, out)
		},
	)
}
