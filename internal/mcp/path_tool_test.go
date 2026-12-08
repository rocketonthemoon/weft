package mcp_test

import (
	"testing"

	"github.com/rocketonthemoon/weft/internal/vector"
)

func pts(res map[string]any, sub int) []map[string]any {
	list := res["subpaths"].([]any)[sub].(map[string]any)["points"].([]any)
	out := make([]map[string]any, len(list))
	for i, p := range list {
		out[i] = p.(map[string]any)
	}
	return out
}

func TestEditPathTool(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)
	ab := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Paths", "width": 600, "height": 400, "x": 0, "y": 0})
	abID := ab["id"].(string)
	callToolJSON(t, cs, "write_html", map[string]any{"parentId": abID, "html": `
		<svg data-name="Tri" viewBox="0 0 100 100" style="position:absolute;left:20px;top:20px;width:100px;height:100px"><path d="M 0 100 L 50 0 L 100 100 Z" fill="#333" /></svg>
		<svg data-name="Two" viewBox="0 0 100 100" style="position:absolute;left:200px;top:20px;width:100px;height:100px"><rect width="40" height="40" /><circle cx="70" cy="70" r="20" /></svg>
		<svg data-name="Box" viewBox="0 0 80 80" style="position:absolute;left:300px;top:200px;width:80px;height:80px"><rect width="80" height="80" fill="#00f" /></svg>
		<svg data-name="Cut" viewBox="0 0 80 80" style="position:absolute;left:340px;top:240px;width:80px;height:80px"><rect width="80" height="80" /></svg>`})
	doc := a.Active().PublishedState()
	tri := byName(doc, "Tri")

	// Read: an <svg> with one shape lists its path.
	read := callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": tri.ID})
	if p := pts(read, 0); len(p) != 3 || p[1]["x"].(float64) != 50 || p[1]["y"].(float64) != 0 || p[1]["mode"] != "straight" {
		t.Fatalf("listing %v", read)
	}
	pathID := read["nodeId"].(string)
	callToolErr(t, cs, "edit_path", map[string]any{"nodeId": byName(doc, "Two").ID}, "has 2 shapes")
	callToolErr(t, cs, "edit_path", map[string]any{"nodeId": abID}, "isn't a vector shape")
	callToolErr(t, cs, "edit_path", map[string]any{"nodeId": pathID, "edits": []map[string]any{{"op": "move", "index": 9, "x": 1, "y": 1}}}, "point 9 doesn't exist")
	callToolErr(t, cs, "edit_path", map[string]any{"nodeId": pathID, "edits": []map[string]any{{"op": "move", "index": 0, "z": 1}}}, "z")

	// Make the apex smooth, raise it above the frame, insert a point on the base: one undo step, frame refits.
	res := callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": pathID, "edits": []map[string]any{
		{"op": "mode", "index": 1, "mode": "mirrored"},
		{"op": "move", "index": 1, "dy": -20},
		{"op": "insert", "x": 50, "y": 102},
	}})
	if res["historyId"] == nil {
		t.Fatalf("no history step: %v", res)
	}
	p := pts(res, 0)
	if len(p) != 4 || p[1]["mode"] != "mirrored" || p[1]["y"].(float64) != 0 || p[3]["y"].(float64) != 120 {
		t.Fatalf("after edits %v", p)
	}
	doc = a.Active().PublishedState()
	svg := doc.Nodes[tri.ID]
	if svg.Styles["top"] != "0px" || svg.Styles["height"] != "120px" || svg.Attrs["viewBox"] != "0 0 100 120" {
		t.Fatalf("frame did not refit: %v %v", svg.Styles, svg.Attrs)
	}
	callToolJSON(t, cs, "history", map[string]any{"action": "undo"})
	if d := a.Active().PublishedState().Nodes[pathID].Attrs["d"]; d != "M 0 100 L 50 0 L 100 100 Z" {
		t.Fatalf("undo restored %q", d)
	}

	// Handles: set one, remove one; open the path; add_subpath and delete_subpath.
	res = callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": pathID, "edits": []map[string]any{
		{"op": "handles", "index": 0, "out": map[string]any{"x": 10, "y": -30}},
		{"op": "handles", "index": 0, "in": nil},
		{"op": "open"},
		{"op": "add_subpath", "points": [][]float64{{10, 10}, {20, 10}, {20, 20}}, "closed": true},
	}})
	sub := res["subpaths"].([]any)
	if len(sub) != 2 || sub[0].(map[string]any)["closed"] != false || pts(res, 0)[0]["out"] == nil || pts(res, 0)[0]["in"] != nil {
		t.Fatalf("handles/open/add_subpath %v", res)
	}
	res = callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": pathID, "edits": []map[string]any{{"op": "delete_subpath", "subpath": 1}, {"op": "delete", "index": 2}}})
	if len(res["subpaths"].([]any)) != 1 || len(pts(res, 0)) != 2 {
		t.Fatalf("delete %v", res)
	}

	// A rect becomes a path when edited.
	box, cut := byName(doc, "Box"), byName(doc, "Cut")
	rectID := doc.Nodes[box.ID].Children[0]
	callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": rectID, "edits": []map[string]any{{"op": "move", "index": 2, "dx": 0, "dy": 0}}})
	if n := a.Active().PublishedState().Nodes[rectID]; n.Tag != "path" || n.Attrs["width"] != "" || n.Attrs["d"] == "" {
		t.Fatalf("rect not converted: %+v", n)
	}

	// Editing a Boolean's source recalculates its result.
	bres := callToolJSON(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{box.ID, cut.ID}, "op": "subtract"})
	callToolErr(t, cs, "edit_path", map[string]any{"nodeId": bres["resultId"].(string)}, "Boolean's result")
	doc = a.Active().PublishedState()
	grp := doc.Nodes[doc.Nodes[bres["id"].(string)].Children[0]]
	cutSrc := grp.Children[1]
	beforeD := doc.Nodes[bres["resultId"].(string)].Attrs["d"]
	callToolJSON(t, cs, "edit_path", map[string]any{"nodeId": cutSrc, "edits": []map[string]any{{"op": "move", "index": 0, "dx": 30, "dy": 30}}})
	doc = a.Active().PublishedState()
	result := doc.Nodes[bres["resultId"].(string)]
	if result.Attrs["d"] == beforeD {
		t.Fatalf("result not recalculated")
	}
	// The cutter's corner moved from (40,40) to (70,70) in Box's coordinates: (50,50) is now kept.
	svgB := doc.Nodes[bres["id"].(string)]
	shape := vector.Translate(vector.ParsePathD(result.Attrs["d"]), floatPx(svgB.Styles["left"])-300, floatPx(svgB.Styles["top"])-200)
	if !vector.Contains(shape, vector.Vec2{X: 50, Y: 50}) || vector.Contains(shape, vector.Vec2{X: 75, Y: 75}) || !vector.Contains(shape, vector.Vec2{X: 10, Y: 10}) {
		t.Fatalf("recalculated result wrong: %s at %v,%v", result.Attrs["d"], svgB.Styles["left"], svgB.Styles["top"])
	}
}
