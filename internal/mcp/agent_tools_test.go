package mcp_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/types"
	"github.com/rocketonthemoon/weft/internal/vector"
)

func byName(doc *types.Doc, name string) *types.Layer {
	for _, n := range doc.Nodes {
		if n.Name == name {
			return n
		}
	}
	return nil
}

func TestVectorAlignCommentAndSearchTools(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)
	ab := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Shapes", "width": 600, "height": 400, "x": 0, "y": 0})
	abID := ab["id"].(string)
	callToolJSON(t, cs, "write_html", map[string]any{"parentId": abID, "html": `
		<svg data-name="Square" viewBox="0 0 160 160" style="position:absolute;left:60px;top:60px;width:160px;height:160px"><rect width="160" height="160" fill="#4c7dff" /></svg>
		<svg data-name="Disc" viewBox="0 0 160 160" style="position:absolute;left:140px;top:140px;width:160px;height:160px"><circle cx="80" cy="80" r="80" fill="#ff5500" /></svg>
		<div data-name="Box" style="position:absolute;left:400px;top:40px;width:100px;height:60px;background-color:#00aa55"></div>
		<div data-name="Box2" style="position:absolute;left:430px;top:200px;width:40px;height:40px;background-color:#00aa55"></div>`})
	doc := a.Active().PublishedState()
	sq, disc := byName(doc, "Square"), byName(doc, "Disc")
	if sq == nil || disc == nil {
		t.Fatalf("shapes not written")
	}

	// Boolean: the same rect/circle fixture as the editor's tests, checked by which points the result fills.
	callToolErr(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{sq.ID}, "op": "union"}, "2 or more")
	callToolErr(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{sq.ID, abID}, "op": "union"}, "artboard")
	res := callToolJSON(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{sq.ID, disc.ID}, "op": "subtract"})
	if res["historyId"] == nil || res["resultId"] == nil {
		t.Fatalf("boolean result %v", res)
	}
	doc = a.Active().PublishedState()
	svg := doc.Nodes[res["id"].(string)]
	if svg == nil || svg.Tag != "svg" || svg.Name != "Subtract" || doc.Nodes[sq.ID] != nil || doc.Nodes[disc.ID] != nil {
		t.Fatalf("expected one Subtract svg replacing both sources, got %+v", svg)
	}
	grp := doc.Nodes[svg.Children[0]]
	if grp.Attrs["data-bool"] != "subtract" || len(grp.Children) != 3 {
		t.Fatalf("group %+v", grp)
	}
	result := doc.Nodes[res["resultId"].(string)]
	if result.Attrs["fill"] != "#4c7dff" {
		t.Fatalf("result paint %v", result.Attrs)
	}
	// Back to artboard coordinates: the svg sits at its left/top with a 1:1 viewBox.
	left, top := floatPx(svg.Styles["left"]), floatPx(svg.Styles["top"])
	shape := vector.Translate(vector.ParsePathD(result.Attrs["d"]), left, top)
	for _, c := range []struct {
		x, y float64
		in   bool
	}{{80, 80, true}, {270, 240, false}, {200, 200, false}, {300, 80, false}} {
		if got := vector.Contains(shape, vector.Vec2{X: c.x, Y: c.y}); got != c.in {
			t.Fatalf("subtract fills (%v,%v)=%v, want %v; d=%s at %v,%v", c.x, c.y, got, c.in, result.Attrs["d"], left, top)
		}
	}
	if left != 60 || top != 60 || svg.Styles["width"] != "160px" {
		t.Fatalf("result frame %v", svg.Styles)
	}

	// Flatten the Boolean into one path; undo brings the group back.
	callToolJSON(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{svg.ID}, "op": "flatten"})
	doc = a.Active().PublishedState()
	if kids := doc.Nodes[svg.ID].Children; len(kids) != 1 || doc.Nodes[kids[0]].Tag != "path" || doc.Nodes[kids[0]].Attrs["data-bool-role"] != "" {
		t.Fatalf("flatten left %v", kids)
	}
	callToolJSON(t, cs, "history", map[string]any{"action": "undo"})
	if g := a.Active().PublishedState().Nodes[grp.ID]; g == nil {
		t.Fatalf("undo did not restore the boolean group")
	}

	// Divs become rectangles; union of two far-apart boxes splits back into two layers.
	box, box2 := byName(doc, "Box"), byName(doc, "Box2")
	u := callToolJSON(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{box.ID, box2.ID}, "op": "union"})
	doc = a.Active().PublishedState()
	if r := doc.Nodes[u["resultId"].(string)]; r.Attrs["fill"] != "#00aa55" || r.Attrs["fill-rule"] != "evenodd" {
		t.Fatalf("union of divs %v", r.Attrs)
	}
	sp := callToolJSON(t, cs, "boolean_nodes", map[string]any{"nodeIds": []string{u["id"].(string)}, "op": "split"})
	ids := sp["ids"].([]any)
	if len(ids) != 2 {
		t.Fatalf("split %v", sp)
	}
	doc = a.Active().PublishedState()
	first := doc.Nodes[ids[0].(string)]
	if first.Styles["left"] != "400px" || first.Styles["top"] != "40px" || first.Styles["width"] != "100px" {
		t.Fatalf("split part placed at %v", first.Styles)
	}

	// Align and distribute via manage_nodes.
	callToolJSON(t, cs, "write_html", map[string]any{"parentId": abID, "html": `
		<div data-name="A1" style="position:absolute;left:10px;top:300px;width:20px;height:20px"></div>
		<div data-name="A2" style="position:absolute;left:100px;top:310px;width:40px;height:20px"></div>
		<div data-name="A3" style="position:absolute;left:300px;top:330px;width:20px;height:40px"></div>
		<p data-name="Flow">Not positioned</p>`})
	doc = a.Active().PublishedState()
	a1, a2, a3 := byName(doc, "A1").ID, byName(doc, "A2").ID, byName(doc, "A3").ID
	callToolErr(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a1, byName(doc, "Flow").ID}, "align": "left"}, "position absolute")
	callToolErr(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a1, a2}, "align": "distribute-h"}, "3 or more")
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a1, a2, a3}, "align": "top"})
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a1, a2, a3}, "align": "distribute-h"})
	doc = a.Active().PublishedState()
	if got := []string{doc.Nodes[a1].Styles["top"], doc.Nodes[a2].Styles["top"], doc.Nodes[a3].Styles["top"]}; strings.Join(got, ",") != "300px,300px,300px" {
		t.Fatalf("align top: %v", got)
	}
	// 10..320 holds 80px of layers → 115px gaps: 10, 145, 300.
	if l := doc.Nodes[a2].Styles["left"]; l != "145px" {
		t.Fatalf("distribute: A2 left=%s", l)
	}
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a3}, "align": "right"})
	if l := a.Active().PublishedState().Nodes[a3].Styles["left"]; l != "580px" {
		t.Fatalf("align one layer right in a 600px artboard: left=%s", l)
	}
	if res := callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "align", "nodeIds": []string{a3}, "align": "right"}); res["moved"].(float64) != 0 {
		t.Fatalf("aligning again should move nothing: %v", res)
	}

	// Comments by the agent.
	c := callToolJSON(t, cs, "comments", map[string]any{"action": "create", "nodeId": a1, "text": "Is this the right blue?"})
	threads := a.Active().PublishedState().Comments
	if c["id"] == nil || len(threads) != 1 || threads[0].Messages[0].Author == "you" || threads[0].Messages[0].Text != "Is this the right blue?" {
		t.Fatalf("comment %v / %+v", c, threads)
	}
	callToolErr(t, cs, "comments", map[string]any{"action": "create", "nodeId": a1, "text": "   "}, "empty")

	// Design system search.
	callToolJSON(t, cs, "root_css", map[string]any{"action": "update", "css": `:root { --color-primary: #0f62fe; --radius-card: 12px; } .btn-primary { background: var(--color-primary); }`})
	callToolJSON(t, cs, "icons", map[string]any{"action": "register", "icons": []map[string]any{{"name": "arrow-right", "svg": `<svg viewBox="0 0 24 24"><path d="M5 12h14"/></svg>`}}})
	hits := callToolJSON(t, cs, "search_design_system", map[string]any{"query": "primary"})
	if v := hits["variables"].([]any); len(v) != 1 || v[0].(map[string]any)["use"] != "var(--color-primary)" {
		t.Fatalf("variables %v", hits)
	}
	if c := hits["classes"].([]any); len(c) != 1 || c[0].(map[string]any)["name"] != "btn-primary" {
		t.Fatalf("classes %v", hits)
	}
	if len(hits["icons"].([]any)) != 0 {
		t.Fatalf("icons should not match: %v", hits)
	}
	byValue := callToolJSON(t, cs, "search_design_system", map[string]any{"query": "#0F62FE", "kinds": []string{"variables"}})
	if _, has := byValue["icons"]; has || len(byValue["variables"].([]any)) != 1 {
		t.Fatalf("search by value with kinds: %v", byValue)
	}
	arrows := callToolJSON(t, cs, "search_design_system", map[string]any{"query": "arrow"})
	if ic := arrows["icons"].([]any); len(ic) != 1 || ic[0].(map[string]any)["use"] != `<icon name="arrow-right" />` {
		t.Fatalf("icons %v", arrows)
	}
	callToolErr(t, cs, "search_design_system", map[string]any{"kinds": []string{"fonts"}}, "kinds")
}

func floatPx(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
	return f
}
