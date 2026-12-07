package mcp

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/types"
	"github.com/rocketonthemoon/weft/internal/vector"
)

var alignActions = []string{"left", "center", "right", "top", "middle", "bottom", "distribute-h", "distribute-v", "tidy"}

type alignItem struct {
	id   string
	rect vector.Rect
}

type posUpdate struct {
	id        string
	left, top *float64
}

func union(items []alignItem) vector.Rect {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, it := range items {
		x0, y0 = math.Min(x0, it.rect.X), math.Min(y0, it.rect.Y)
		x1, y1 = math.Max(x1, it.rect.X+it.rect.W), math.Max(y1, it.rect.Y+it.rect.H)
	}
	return vector.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// alignUpdates is computeAlignUpdates from ui/src/editor/align.ts: new left/top for the layers that move.
func alignUpdates(items []alignItem, action string, b vector.Rect) []posUpdate {
	var out []posUpdate
	set := func(it alignItem, nx, ny float64) {
		u := posUpdate{id: it.id}
		if nx != math.Round(it.rect.X) {
			u.left = &nx
		}
		if ny != math.Round(it.rect.Y) {
			u.top = &ny
		}
		if u.left != nil || u.top != nil {
			out = append(out, u)
		}
	}
	switch action {
	case "left", "center", "right", "top", "middle", "bottom":
		for _, it := range items {
			r := it.rect
			nx, ny := math.Round(r.X), math.Round(r.Y)
			switch action {
			case "left":
				nx = math.Round(b.X)
			case "center":
				nx = math.Round(b.X + (b.W-r.W)/2)
			case "right":
				nx = math.Round(b.X + b.W - r.W)
			case "top":
				ny = math.Round(b.Y)
			case "middle":
				ny = math.Round(b.Y + (b.H-r.H)/2)
			case "bottom":
				ny = math.Round(b.Y + b.H - r.H)
			}
			set(it, nx, ny)
		}
	case "distribute-h", "distribute-v":
		horiz := action == "distribute-h"
		main := func(r vector.Rect) (float64, float64) {
			if horiz {
				return r.X, r.W
			}
			return r.Y, r.H
		}
		sorted := append([]alignItem(nil), items...)
		sort.SliceStable(sorted, func(i, j int) bool { a, _ := main(sorted[i].rect); c, _ := main(sorted[j].rect); return a < c })
		start, _ := main(sorted[0].rect)
		ls, lw := main(sorted[len(sorted)-1].rect)
		total := 0.0
		for _, it := range sorted {
			_, s := main(it.rect)
			total += s
		}
		gap := (ls + lw - start - total) / float64(len(sorted)-1)
		cursor := start
		for _, it := range sorted {
			_, s := main(it.rect)
			if horiz {
				set(it, math.Round(cursor), math.Round(it.rect.Y))
			} else {
				set(it, math.Round(it.rect.X), math.Round(cursor))
			}
			cursor += s + gap
		}
	case "tidy":
		minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, it := range items {
			minX, maxX = math.Min(minX, it.rect.X), math.Max(maxX, it.rect.X)
			minY, maxY = math.Min(minY, it.rect.Y), math.Max(maxY, it.rect.Y)
		}
		horiz := maxX-minX >= maxY-minY
		pick := func(r vector.Rect) (start, size, cross, crossSize float64) {
			if horiz {
				return r.X, r.W, r.Y, r.H
			}
			return r.Y, r.H, r.X, r.W
		}
		sorted := append([]alignItem(nil), items...)
		sort.SliceStable(sorted, func(i, j int) bool {
			a, _, _, _ := pick(sorted[i].rect)
			c, _, _, _ := pick(sorted[j].rect)
			return a < c
		})
		gaps := 0.0
		for i := 0; i+1 < len(sorted); i++ {
			s, w, _, _ := pick(sorted[i].rect)
			n, _, _, _ := pick(sorted[i+1].rect)
			gaps += n - (s + w)
		}
		tidyGap := math.Max(0, math.Round(gaps/float64(len(sorted)-1)/4)*4)
		crossMin, crossMax, centers := math.Inf(1), math.Inf(-1), 0.0
		for _, it := range sorted {
			_, _, c, cs := pick(it.rect)
			crossMin, crossMax = math.Min(crossMin, c), math.Max(crossMax, c)
			centers += c + cs/2
		}
		avgCenter := math.Round(centers / float64(len(sorted)))
		cursor, _, _, _ := pick(sorted[0].rect)
		cursor = math.Round(cursor)
		for _, it := range sorted {
			_, size, _, cs := pick(it.rect)
			cross := math.Round(crossMin)
			if crossMax-crossMin > 16 {
				cross = math.Round(avgCenter - cs/2)
			}
			if horiz {
				set(it, math.Round(cursor), cross)
			} else {
				set(it, cross, math.Round(cursor))
			}
			cursor += size + tidyGap
		}
	}
	return out
}

func runAlign(ctx context.Context, p *app.Project, ids []string, action, to string) (int, error) {
	doc := p.PublishedState()
	var parentID string
	for i, id := range ids {
		n := doc.Nodes[id]
		if n == nil {
			return 0, fmt.Errorf("node %s not found", id)
		}
		if isPage(n) {
			return 0, fmt.Errorf("%s is a page", id)
		}
		if i == 0 {
			parentID = *n.ParentID
		} else if *n.ParentID != parentID {
			return 0, fmt.Errorf("align layers that share a parent: %s (%q) is in another one", id, n.Name)
		}
		if !isArtboard(doc, n) && n.Styles["position"] != "absolute" {
			return 0, fmt.Errorf("%s (%q) is laid out by its parent (not position absolute): set position absolute first, or align with the parent's flex/grid styles", id, n.Name)
		}
	}
	if len(ids) == 1 {
		to = "parent"
	}
	if (action == "distribute-h" || action == "distribute-v") && len(ids) < 3 {
		return 0, fmt.Errorf("%s needs 3 or more layers", action)
	}
	if action == "tidy" && len(ids) < 2 {
		return 0, fmt.Errorf("tidy needs 2 or more layers")
	}
	m := newBoxMeasurer(ctx, p, doc)
	m.prefetch(append(append([]string{}, ids...), parentID))
	items := make([]alignItem, 0, len(ids))
	for _, id := range ids {
		r, ok := m.inParent(id, parentID)
		if !ok {
			return 0, errNoGeometry(doc.Nodes[id])
		}
		items = append(items, alignItem{id, r})
	}
	ref := union(items)
	if to == "parent" && strings.HasPrefix(action, "distribute") == false && action != "tidy" {
		parent := doc.Nodes[parentID]
		if isPage(parent) {
			return 0, fmt.Errorf("artboards sit on the page, which has no bounds: align them to each other (to: \"selection\")")
		}
		pr, ok := m.inArtboard(parentID)
		if !ok {
			return 0, errNoGeometry(parent)
		}
		ref = vector.Rect{W: pr.W, H: pr.H}
	}
	updates := alignUpdates(items, action, ref)
	if len(updates) == 0 {
		return 0, nil
	}
	ops := make([]app.NodeBatchOp, 0, len(updates))
	for _, u := range updates {
		st := map[string]any{}
		if u.left != nil {
			st["left"] = px(*u.left)
		}
		if u.top != nil {
			st["top"] = px(*u.top)
		}
		ops = append(ops, app.NodeBatchOp{Op: "update", ID: u.id, Patch: map[string]any{"styles": st}})
	}
	label := map[string]string{"distribute-h": "Distribute", "distribute-v": "Distribute", "tidy": "Tidy up"}[action]
	if label == "" {
		label = "Align " + action
	}
	if _, err := p.NodesBatchAs(ctx, ops, "mcp", label, ""); err != nil {
		return 0, err
	}
	return len(updates), nil
}

var plainClassRe = regexp.MustCompile(`^\.([A-Za-z_][\w-]*)$`)

func matchesAll(words []string, fields ...string) bool {
	hay := strings.ToLower(strings.Join(fields, " "))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

var designKinds = []string{"variables", "classes", "components", "icons"}

func searchDesignSystem(doc *types.Doc, query string, kinds []string, limit int) map[string]any {
	words := strings.Fields(strings.ToLower(query))
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	if len(want) == 0 {
		for _, k := range designKinds {
			want[k] = true
		}
	}
	out := map[string]any{}
	total := map[string]int{}
	add := func(kind string, list *[]map[string]any, item map[string]any) {
		total[kind]++
		if len(*list) < limit {
			*list = append(*list, item)
		}
	}
	if want["variables"] {
		names := doc.RootCss.VarOrder
		if len(names) != len(doc.RootCss.Vars) {
			names = names[:0:0]
			for k := range doc.RootCss.Vars {
				names = append(names, k)
			}
			sort.Strings(names)
		}
		list := []map[string]any{}
		for _, name := range names {
			if v, ok := doc.RootCss.Vars[name]; ok && matchesAll(words, name, v) {
				add("variables", &list, map[string]any{"name": name, "value": v, "use": "var(" + name + ")"})
			}
		}
		out["variables"] = list
	}
	if want["classes"] {
		list := []map[string]any{}
		seen := map[string]bool{}
		for _, r := range doc.RootCss.Rules {
			mm := plainClassRe.FindStringSubmatch(r.Selector)
			if mm == nil || r.Media != "" || seen[mm[1]] {
				continue
			}
			keys := types.OrderedKeys(r.Styles, r.StyleOrder)
			decl := make([]string, 0, len(keys))
			for _, k := range keys {
				decl = append(decl, k+": "+r.Styles[k])
			}
			css := strings.Join(decl, "; ")
			if matchesAll(words, mm[1], css) {
				seen[mm[1]] = true
				add("classes", &list, map[string]any{"name": mm[1], "styles": css, "use": `class="` + mm[1] + `"`})
			}
		}
		out["classes"] = list
	}
	if want["components"] {
		counts := map[string]int{}
		for _, n := range doc.Nodes {
			if n.ComponentID != "" && n.ComponentRootID == "" {
				counts[n.ComponentID]++
			}
		}
		comps := make([]types.Component, 0, len(doc.Components))
		for _, c := range doc.Components {
			comps = append(comps, c)
		}
		sort.Slice(comps, func(i, j int) bool { return comps[i].Name < comps[j].Name })
		list := []map[string]any{}
		for _, c := range comps {
			if matchesAll(words, c.Name, c.Tree.Tag) {
				add("components", &list, map[string]any{"id": c.ID, "name": c.Name, "rootTag": c.Tree.Tag, "instances": counts[c.ID], "use": "instantiate_component({ component: \"" + c.Name + "\", parentId })"})
			}
		}
		out["components"] = list
	}
	if want["icons"] {
		names := make([]string, 0, len(doc.Icons))
		for k := range doc.Icons {
			names = append(names, k)
		}
		sort.Strings(names)
		list := []map[string]any{}
		for _, name := range names {
			if matchesAll(words, name) {
				add("icons", &list, map[string]any{"name": name, "viewBox": doc.Icons[name].ViewBox, "use": `<icon name="` + name + `" />`})
			}
		}
		out["icons"] = list
	}
	for k, n := range total {
		if n > limit {
			out["truncated"] = true
			out[k+"Total"] = n
		}
	}
	return out
}

func registerAgentTools(srv *sdkmcp.Server, a *app.App) {
	registerTool(srv, "align_nodes",
		`Align, distribute or tidy layers in one undo step, the same as the canvas's Align buttons. action "left" | "center" | "right" | "top" | "middle" | "bottom" lines the layers up with each other (to: "selection", the default for 2+) or with their parent (to: "parent", always for 1 layer); "distribute-h" | "distribute-v" spaces 3+ layers evenly between the outermost two; "tidy" puts 2+ layers in a row or column with an even gap (rounded to 4px). Layers must share a parent and be position absolute (or be artboards); layers in flex/grid are placed by their parent's styles instead. Changes their left/top.`,
		objSchema(map[string]any{
			"nodeIds": idsProp(""),
			"action":  enumProp(alignActions, ""),
			"to":      enumProp([]string{"selection", "parent"}, "What to align to (left…bottom only): the layers' combined bounds (default) or their parent's box"),
		}, "nodeIds", "action"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			p := a.ProjectFrom(ctx)
			var in struct {
				NodeIDs []string `json:"nodeIds"`
				Action  string   `json:"action"`
				To      string   `json:"to"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeIds", "action", "to"}, &in); err != nil {
				return errResult(err)
			}
			if err := checkEnum("action", in.Action, alignActions...); err != nil {
				return errResult(err)
			}
			if err := checkEnum("to", in.To, "selection", "parent"); err != nil {
				return errResult(err)
			}
			if len(in.NodeIDs) == 0 {
				return errMsgResult("nodeIds must have at least 1 id")
			}
			n, err := runAlign(ctx, p, in.NodeIDs, in.Action, in.To)
			if err != nil {
				return errResult(err)
			}
			if n == 0 {
				return writeNullHistory(map[string]any{"moved": 0, "note": "Already aligned"})
			}
			return writeResult(p, map[string]any{"moved": n})
		},
	)

	registerTool(srv, "create_comment",
		"Start a comment thread on a layer or artboard, written by you, e.g. to flag a question or a decision for the user. It shows on the canvas and in the Comments panel; reply_to_comment adds to it, and only the user resolves it.",
		objSchema(map[string]any{
			"nodeId": strProp("The layer or artboard the comment is pinned to"),
			"text":   minStrProp(1, "The comment (up to 4000 characters)"),
		}, "nodeId", "text"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			p := a.ProjectFrom(ctx)
			var in struct {
				NodeID string `json:"nodeId"`
				Text   string `json:"text"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeId", "text"}, &in); err != nil {
				return errResult(err)
			}
			if in.NodeID == "" {
				return errMsgResult("nodeId is required")
			}
			c, err := p.MCPAddComment(ctx, in.NodeID, in.Text)
			if err != nil {
				return errResult(err)
			}
			return writeNullHistory(map[string]any{"id": c.ID, "nodeId": c.NodeID, "layerName": c.LayerName, "status": c.Status})
		},
	)

	registerTool(srv, "search_design_system",
		`Find what the open project already has before you style or draw anything: one query searches root CSS variables (name and value), shared classes (name and declarations), components and icons, and says how to use each hit (var(--x), class="x", instantiate_component, <icon name="x" />). Words must all match (case-insensitive); an empty query lists everything. Narrow with kinds; limit caps hits per kind (default 20).`,
		objSchema(map[string]any{
			"query": strProp(`e.g. "primary", "radius", "button", "arrow", "#0f62fe"`),
			"kinds": arrProp(enumProp(designKinds, ""), intPtr(1), nil, "Only these kinds (default: all)"),
			"limit": intProp(intPtr(1), intPtr(200), "Max hits per kind (default 20)"),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			p := a.ProjectFrom(ctx)
			var in struct {
				Query string   `json:"query"`
				Kinds []string `json:"kinds"`
				Limit int      `json:"limit"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"query", "kinds", "limit"}, &in); err != nil {
				return errResult(err)
			}
			for _, k := range in.Kinds {
				if err := checkEnum("kinds", k, designKinds...); err != nil {
					return errResult(err)
				}
			}
			if in.Limit == 0 {
				in.Limit = 20
			}
			if in.Limit < 1 || in.Limit > 200 {
				return errMsgResult("limit must be between 1 and 200")
			}
			return textResult(searchDesignSystem(p.PublishedState(), in.Query, in.Kinds, in.Limit))
		},
	)
}
