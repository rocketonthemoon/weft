package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/renderer"
	"github.com/rocketonthemoon/weft/internal/rootcss"
	"github.com/rocketonthemoon/weft/internal/types"
)

var (
	reClassLead     = regexp.MustCompile(`^\.(-?[_A-Za-z][\w-]*)`)
	reVarIdent      = regexp.MustCompile(`^--[\w-]+$`)
	defaultCSSProps = []string{
		"display", "position", "flex-direction", "align-items", "justify-content", "gap", "padding", "margin",
		"width", "height", "color", "background-color", "border", "border-radius", "box-shadow", "opacity", "font-family", "font-size", "font-weight",
		"line-height", "letter-spacing", "text-align", "overflow",
	}
)

func registerReadTools(srv *sdkmcp.Server, a *app.App) {
	// 1. get_guide
	guideTopics := []string{"workspace", "root-css", "sections", "few-calls", "workflow", "html-rules", "styling", "quality"}
	registerTool(srv, "get_guide",
		`weft MCP usage guide: workflow, write_html rules, comments, checkpoints, styling and quality tips. Pass topic to fetch just one section (~1 KB): "workspace" | "root-css" | "sections" | "workflow" | "html-rules" | "styling" | "quality". Omit topic for the full guide.`,
		objSchema(map[string]any{
			"topic": enumProp(guideTopics, "Section to return; omit for the whole guide."),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var in struct {
				Topic string `json:"topic"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"topic"}, &in); err != nil {
				return errResult(err)
			}
			if err := checkEnum("topic", in.Topic, guideTopics...); err != nil {
				return errResult(err)
			}
			out, err := GetGuide(in.Topic)
			if err != nil {
				return errResult(err)
			}
			return textResult(out)
		},
	)

	// 2. get_basic_info
	basicIncludeFields := []string{"canvas", "project", "pages", "page", "artboards", "artboardsById", "layers", "fonts", "rootCss", "selection", "openComments", "agentWorkingOn", "screenshots", "designDocs", "linkedDesignDoc"}
	registerTool(srv, "get_basic_info",
		"Overview: open project, its pages (current one marked), artboards on the current page (id, name, x, y, size, child count) — also exposed as `artboardsById: Record<id, artboard>` for cheap lookup, layer count, font library, root CSS variable and class names, the user's selection, openComments count, any linked project `Design.md` (`linkedDesignDoc`, follow its rules strictly before designing!), saved workspace Design.md names (`designDocs`), and nodes agents are working on. Pass `include: [...]` to fetch just the fields you need (e.g. `[\"project\", \"artboards\"]`) and skip the rest.",
		objSchema(map[string]any{
			"include": arrProp(enumProp(basicIncludeFields, ""), intPtr(1), nil, "Subset of fields to return (default: all). Each field costs one lookup; artboardsById is redundant when artboards is included."),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			designDocsStore := a.DesignDocs
			a := a.ProjectFrom(ctx)
			var in struct {
				Include []string `json:"include"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"include"}, &in); err != nil {
				return errResult(err)
			}
			if rawPresent(req.Params.Arguments, "include") && len(in.Include) == 0 {
				return errMsgResult("include must have at least 1 item")
			}
			for _, f := range in.Include {
				if err := checkEnum("include", f, basicIncludeFields...); err != nil {
					return errResult(err)
				}
			}
			want := func(k string) bool {
				return len(in.Include) == 0 || slices.Contains(in.Include, k)
			}

			s := a.PublishedState()
			if s == nil {
				return errMsgResult("No project loaded")
			}
			activePageID := a.ResolvePageID(ctx)
			root := s.Nodes[activePageID]
			buildArtboards := func() []map[string]any {
				if root == nil {
					return []map[string]any{}
				}
				list := make([]map[string]any, 0, len(root.Children))
				for _, id := range root.Children {
					n := s.Nodes[id]
					if n == nil {
						continue
					}
					item := map[string]any{
						"id":       id,
						"name":     n.Name,
						"x":        floatStrPx(n.Styles["left"]),
						"y":        floatStrPx(n.Styles["top"]),
						"width":    n.Styles["width"],
						"height":   n.Styles["height"],
						"children": len(n.Children),
					}
					if n.Styles["width"] == "" {
						delete(item, "width")
					}
					if n.Styles["height"] == "" {
						delete(item, "height")
					}
					if n.LinkedGroupID != "" {
						item["linkedGroupId"] = n.LinkedGroupID
						item["linkedSiblings"] = a.LinkedSiblings(s, id)
					}
					if len(n.PreviewWidths) > 0 {
						item["previewWidths"] = n.PreviewWidths
					}
					list = append(list, item)
				}
				return list
			}

			out := map[string]any{}
			if want("canvas") {
				out["canvas"] = a.Config().PublicURL
			}
			if want("project") {
				out["project"] = map[string]any{"id": s.ID, "name": s.Name}
			}
			if want("pages") {
				pages := make([]map[string]any, 0, len(s.Pages))
				for _, pid := range s.Pages {
					p := s.Nodes[pid]
					if p == nil {
						continue
					}
					pm := map[string]any{
						"id":        pid,
						"name":      p.Name,
						"artboards": len(p.Children),
					}
					if pid == activePageID {
						pm["current"] = true
					}
					if pid == s.RootID && s.RootID != activePageID {
						pm["userViewing"] = true
					}
					pages = append(pages, pm)
				}
				out["pages"] = pages
			}
			if want("page") {
				fill := "#eef2f6"
				name := ""
				if root != nil {
					name = root.Name
					if bg := root.Styles["backgroundColor"]; bg != "" {
						fill = bg
					}
				}
				out["page"] = map[string]any{"id": activePageID, "name": name, "fill": fill}
			}
			if s.RootID != "" && s.RootID != activePageID && (want("page") || want("pages")) {
				uiName := ""
				if un := s.Nodes[s.RootID]; un != nil {
					uiName = un.Name
				}
				out["userPage"] = map[string]any{"id": s.RootID, "name": uiName}
				out["note"] = fmt.Sprintf(
					"User is currently viewing page %q (%s) in the UI, while your MCP session is pinned to %q (%s). Call pages({ action: \"switch\", pageId: %q }) to move to the user's page.",
					uiName, s.RootID, func() string {
						if root != nil {
							return root.Name
						}
						return ""
					}(), activePageID, s.RootID,
				)
			}
			if want("artboards") || want("artboardsById") {
				abs := buildArtboards()
				if want("artboards") {
					out["artboards"] = abs
				}
				if want("artboardsById") {
					byID := make(map[string]any, len(abs))
					for _, ab := range abs {
						id, _ := ab["id"].(string)
						byID[id] = ab
					}
					out["artboardsById"] = byID
				}
			}
			if want("layers") {
				out["layers"] = len(s.Nodes) - len(s.Pages)
			}
			if want("fonts") {
				seen := map[string]bool{}
				families := []string{}
				for _, f := range a.ListFonts() {
					if !seen[f.CSSFamily] {
						seen[f.CSSFamily] = true
						families = append(families, f.CSSFamily)
					}
				}
				out["fonts"] = families
			}
			if want("rootCss") {
				rcRes, _ := a.DesignSystem.GetRootCss(designsystem.GetRootCssOptions{}, s)
				varNames := []string{}
				switch vars := rcRes["vars"].(type) {
				case types.OrderedStringMap:
					if keys := types.OrderedKeys(vars.Values, vars.Order); len(keys) > 0 {
						varNames = keys
					}
				case map[string]string:
					for k := range vars {
						varNames = append(varNames, k)
					}
					slices.Sort(varNames)
				}
				defClasses := rcRes["definedClasses"]
				if defClasses == nil {
					defClasses = []string{}
				}
				out["rootCss"] = map[string]any{
					"vars":    varNames,
					"classes": defClasses,
				}
			}
			if want("selection") {
				sel := a.Selection()
				ids := sel.IDs
				if ids == nil {
					ids = []string{}
				}
				out["selection"] = ids
			}
			if want("openComments") {
				out["openComments"] = a.OpenCommentCount()
			}
			if want("agentWorkingOn") {
				pres := a.Presence.PresenceList()
				ids := make([]string, len(pres))
				for i, p := range pres {
					ids[i] = p.ID
				}
				if len(ids) > 20 {
					out["agentWorkingOn"] = ids[:20]
					out["agentWorkingOnTotal"] = len(ids)
				} else {
					out["agentWorkingOn"] = ids
				}
			}
			if want("screenshots") {
				if a.Renderer.Available() {
					out["screenshots"] = "available"
				} else {
					out["screenshots"] = "unavailable (no Chrome/Chromium found; set CHROME_PATH)"
				}
			}
			if designDocsStore != nil && want("designDocs") {
				docs := designDocsStore.List("")
				if len(docs) > 0 || slices.Contains(in.Include, "designDocs") {
					list := make([]map[string]any, len(docs))
					for i, d := range docs {
						list[i] = map[string]any{
							"id":        d.ID,
							"name":      d.Name,
							"slug":      d.Slug,
							"updatedAt": d.UpdatedAt,
						}
					}
					out["designDocs"] = list
				}
			}
			if designDocsStore != nil && want("linkedDesignDoc") {
				if s.LinkedDesignDocID != "" {
					if dd, err := designDocsStore.Get(s.LinkedDesignDocID); err == nil {
						out["linkedDesignDoc"] = map[string]any{
							"id":        dd.ID,
							"name":      dd.Name,
							"slug":      dd.Slug,
							"updatedAt": dd.UpdatedAt,
							"content":   dd.Content,
						}
					} else {
						out["linkedDesignDoc"] = map[string]any{
							"id":      s.LinkedDesignDocID,
							"missing": true,
						}
					}
				} else if slices.Contains(in.Include, "linkedDesignDoc") {
					out["linkedDesignDoc"] = nil
				}
			}
			return textResult(out)
		},
	)

	// 3. inspect_nodes
	inspectIncludes := []string{"info", "children", "computedStyles"}
	nodeInfoFields := []string{"id", "name", "tag", "text", "classes", "styles", "attrs", "parentId", "pageId", "artboardId", "box", "component", "path", "children"}
	registerTool(srv, "inspect_nodes",
		`Inspect layers or read the user's current UI selection: omit nodeId/nodeIds to return { updatedAt, nodes } for the UI selection. Pass nodeId or nodeIds with include: ["info" | "children" | "computedStyles"] (default: ["info"]). info returns layer metadata, styles, classes, ancestor path, child summaries, and rendered bounding box (pass fields: [...] for a subset). children returns paginated direct children ({ nodeId, children, total, offset, nextOffset? }). computedStyles measures kebab-case computed CSS + layout boxes from the editor tab or headless Chrome (with synthetic fallback).`,
		objSchema(map[string]any{
			"nodeId":     strProp("Inspect one layer or artboard (alternative to nodeIds)"),
			"nodeIds":    idsProp("Inspect one or many layers/artboards (leave both nodeId and nodeIds empty to read the current UI selection)"),
			"include":    arrProp(enumProp(inspectIncludes, ""), intPtr(1), nil, "Sections to return: info (default), children, computedStyles"),
			"fields":     arrProp(enumProp(nodeInfoFields, ""), intPtr(1), nil, "When include contains info: subset of fields to return (default: all)"),
			"properties": arrProp(strProp(""), nil, nil, "When include contains computedStyles: kebab-case CSS properties (default: common layout/typography set)"),
			"offset":     intProp(intPtr(0), nil, "When include contains children: child pagination offset (default 0)"),
			"limit":      intProp(intPtr(1), intPtr(500), "When include contains children: max children to return (default 100)"),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				NodeID     string   `json:"nodeId"`
				NodeIDs    []string `json:"nodeIds"`
				Include    []string `json:"include"`
				Fields     []string `json:"fields"`
				Properties []string `json:"properties"`
				Offset     *int     `json:"offset"`
				Limit      *int     `json:"limit"`
			}
			known := []string{"nodeId", "nodeIds", "include", "fields", "properties", "offset", "limit"}
			if err := decodeStrictArgs(req.Params.Arguments, known, &in); err != nil {
				return errResult(err)
			}
			hasNodeID := rawPresent(req.Params.Arguments, "nodeId")
			hasNodeIDs := rawPresent(req.Params.Arguments, "nodeIds")
			if hasNodeID && hasNodeIDs {
				return errMsgResult("Pass either nodeId or nodeIds, not both")
			}
			if hasNodeID && strings.TrimSpace(in.NodeID) == "" {
				return errMsgResult("nodeId cannot be empty")
			}
			if hasNodeIDs && len(in.NodeIDs) == 0 {
				return errMsgResult("nodeIds must have at least 1 id")
			}
			if rawPresent(req.Params.Arguments, "include") && len(in.Include) == 0 {
				return errMsgResult("include must contain at least 1 entry when provided")
			}
			for _, inc := range in.Include {
				if err := checkEnum("include", inc, inspectIncludes...); err != nil {
					return errResult(err)
				}
			}
			if rawPresent(req.Params.Arguments, "fields") && len(in.Fields) == 0 {
				return errMsgResult("fields must contain at least 1 entry when provided")
			}
			for _, f := range in.Fields {
				if err := checkEnum("fields", f, nodeInfoFields...); err != nil {
					return errResult(err)
				}
			}
			if in.Offset != nil && *in.Offset < 0 {
				return errMsgResult("offset must be >= 0")
			}
			if in.Limit != nil && (*in.Limit < 1 || *in.Limit > 500) {
				return errMsgResult("limit must be between 1 and 500")
			}

			// Omit both nodeId and nodeIds -> return current UI selection.
			if !hasNodeID && !hasNodeIDs {
				for _, opt := range []string{"include", "fields", "properties", "offset", "limit"} {
					if rawPresent(req.Params.Arguments, opt) {
						return errMsgResult(fmt.Sprintf("Argument %q requires nodeId or nodeIds; omit all arguments to read the current UI selection", opt))
					}
				}
				sel := a.Selection()
				doc := a.PublishedState()
				var updatedAt *string
				if sel.At > 0 {
					ts := time.UnixMilli(sel.At).UTC().Format(time.RFC3339Nano)
					updatedAt = &ts
				}
				nodes := []map[string]any{}
				for _, id := range sel.IDs {
					sum := SummaryOf(doc, id)
					if sum == nil || a.IsPage(id) {
						continue
					}
					abID, err := a.ArtboardOf(id)
					var abName any
					if err == nil {
						if abSum := SummaryOf(doc, abID); abSum != nil {
							abName = abSum.Name
						}
					}
					m := summaryToMap(sum)
					if abName != nil {
						m["artboard"] = abName
					}
					nodes = append(nodes, m)
				}
				return textResult(map[string]any{
					"updatedAt": updatedAt,
					"nodes":     nodes,
				})
			}

			var targets []string
			if hasNodeID {
				targets = []string{in.NodeID}
			} else {
				targets = dedupeStrings(in.NodeIDs)
			}

			includes := in.Include
			if len(includes) == 0 {
				includes = []string{"info"}
			}
			wantInfo := slices.Contains(includes, "info")
			wantChildren := slices.Contains(includes, "children")
			wantComputed := slices.Contains(includes, "computedStyles")

			if rawPresent(req.Params.Arguments, "fields") && !wantInfo {
				return errMsgResult(`Argument "fields" requires "info" in include`)
			}
			if rawPresent(req.Params.Arguments, "properties") && !wantComputed {
				return errMsgResult(`Argument "properties" requires "computedStyles" in include`)
			}
			if (rawPresent(req.Params.Arguments, "offset") || rawPresent(req.Params.Arguments, "limit")) && !wantChildren {
				return errMsgResult(`Arguments "offset" and "limit" require "children" in include`)
			}

			// Resolve all requested nodes upfront so missing IDs fail fast.
			targetNodes := make([]*types.Layer, len(targets))
			for i, id := range targets {
				n, err := a.GetNode(id)
				if err != nil {
					return errResult(err)
				}
				targetNodes[i] = n
			}

			doc := a.PublishedState()

			var computedOut map[string]any
			if wantComputed {
				var err error
				computedOut, err = measureComputedStyles(ctx, a, doc, targets, in.Properties)
				if err != nil {
					return errResult(err)
				}
			}

			// Pure computedStyles mode preserves exact map<id, { styles, box, source }> response.
			if wantComputed && !wantInfo && !wantChildren {
				return textResult(computedOut)
			}

			offset := 0
			if in.Offset != nil {
				offset = *in.Offset
			}
			limit := 100
			if in.Limit != nil {
				limit = *in.Limit
			}

			buildChildrenPage := func(n *types.Layer) (page []*LayerSummary, total int, nextOffset *int) {
				all := n.Children
				end := min(offset+limit, len(all))
				start := min(offset, len(all))
				page = make([]*LayerSummary, 0, end-start)
				for _, cid := range all[start:end] {
					if sum := SummaryOf(doc, cid); sum != nil {
						page = append(page, sum)
					}
				}
				if offset+limit < len(all) {
					next := offset + limit
					nextOffset = &next
				}
				return page, len(all), nextOffset
			}

			// Children-only mode (no info)
			if wantChildren && !wantInfo {
				buildChildEntry := func(n *types.Layer) map[string]any {
					page, total, nextOffset := buildChildrenPage(n)
					entry := map[string]any{
						"nodeId":   n.ID,
						"children": page,
						"total":    total,
						"offset":   offset,
					}
					if nextOffset != nil {
						entry["nextOffset"] = *nextOffset
					}
					if wantComputed {
						entry["computed"] = computedOut[n.ID]
					}
					return entry
				}
				if len(targetNodes) == 1 {
					return textResult(buildChildEntry(targetNodes[0]))
				}
				list := make([]map[string]any, len(targetNodes))
				for i, n := range targetNodes {
					list[i] = buildChildEntry(n)
				}
				return textResult(map[string]any{"nodes": list})
			}

			// Info mode (optionally combined with children and/or computedStyles).
			wantField := func(k string) bool {
				return len(in.Fields) == 0 || slices.Contains(in.Fields, k)
			}

			buildInfoEntry := func(n *types.Layer) map[string]any {
				isPage := a.IsPage(n.ID)
				var pathStr string
				if wantField("path") && doc != nil {
					var parts []string
					pID := ""
					if n.ParentID != nil {
						pID = *n.ParentID
					}
					for p := doc.Nodes[pID]; p != nil && !slices.Contains(doc.Pages, p.ID); {
						parts = append([]string{p.Name}, parts...)
						if p.ParentID == nil {
							break
						}
						p = doc.Nodes[*p.ParentID]
					}
					pathStr = strings.Join(parts, " / ")
				}

				var boxMap map[string]any
				if wantField("box") && !isPage {
					if ab, err := a.ArtboardOf(n.ID); err == nil {
						if measured := a.MeasureInTab(ctx, ab, []string{n.ID}, []string{"box"}); measured != nil {
							if b := extractUsableBox(measured[n.ID]); b != nil {
								b["source"] = "tab"
								boxMap = b
							}
						}
						if boxMap == nil && a.Renderer.Available() {
							w, h := a.ArtboardSize(ab)
							if measured, err := a.Renderer.Computed(ctx, renderer.ComputedOpts{
								ArtboardID: ab,
								NodeIDs:    []string{n.ID},
								Width:      w,
								Height:     h,
								Properties: []string{"box"},
							}); err == nil && measured[n.ID] != nil {
								cb := measured[n.ID].Box
								if cb.Width >= 1 && cb.Height >= 1 {
									boxMap = map[string]any{
										"x": cb.X, "y": cb.Y, "width": cb.Width, "height": cb.Height,
										"source": "headless",
									}
								}
							}
						}
					}
				}

				out := map[string]any{}
				if wantField("id") {
					out["id"] = n.ID
				}
				if wantField("name") {
					out["name"] = n.Name
				}
				if wantField("tag") {
					out["tag"] = n.Tag
				}
				if wantField("text") && n.Text != "" {
					out["text"] = n.Text
				}
				if wantField("classes") && len(n.Classes) > 0 {
					out["classes"] = n.Classes
				}
				if wantField("styles") {
					st := n.Styles
					if st == nil {
						st = types.StyleMap{}
					}
					out["styles"] = st
				}
				if wantField("attrs") && len(n.Attrs) > 0 {
					out["attrs"] = n.Attrs
				}
				if wantField("parentId") {
					out["parentId"] = n.ParentID
				}
				if wantField("pageId") {
					if pid, err := a.PageOf(n.ID); err == nil {
						out["pageId"] = pid
					}
				}
				if wantField("artboardId") && !isPage {
					if ab, err := a.ArtboardOf(n.ID); err == nil {
						out["artboardId"] = ab
					}
				}
				if wantField("box") && boxMap != nil {
					out["box"] = boxMap
				}
				if wantField("component") && n.ComponentID != "" {
					out["component"] = map[string]any{
						"id":        n.ComponentID,
						"key":       n.ComponentKey,
						"rootId":    n.ComponentRootID,
						"overrides": n.ComponentOverrides,
					}
				}
				if wantField("path") && pathStr != "" {
					out["path"] = pathStr
				}
				if wantChildren {
					page, total, nextOffset := buildChildrenPage(n)
					out["children"] = page
					out["childrenTotal"] = total
					out["childrenOffset"] = offset
					if nextOffset != nil {
						out["childrenNextOffset"] = *nextOffset
					}
				} else if wantField("children") {
					lim := min(50, len(n.Children))
					children := make([]*LayerSummary, 0, lim)
					for _, cid := range n.Children[:lim] {
						if sum := SummaryOf(doc, cid); sum != nil {
							children = append(children, sum)
						}
					}
					out["children"] = children
					if len(n.Children) > 50 {
						out["childrenTotal"] = len(n.Children)
						out["more"] = fmt.Sprintf(`inspect_nodes({ nodeId: %q, include: ["children"], offset: 50 }) for the rest`, n.ID)
					}
				}
				if wantField("box") && boxMap == nil && !isPage {
					out["hint"] = `box unavailable — inspect_nodes({ nodeIds: ["<id>"], include: ["computedStyles"] }) for a one-off measurement`
				}
				if wantComputed {
					out["computed"] = computedOut[n.ID]
				}
				return out
			}

			var lookIDs []string
			var firstName string
			for _, n := range targetNodes {
				if !a.IsPage(n.ID) {
					if len(lookIDs) == 0 {
						firstName = n.Name
					}
					lookIDs = append(lookIDs, n.ID)
				}
			}
			if len(lookIDs) > 0 && !wantComputed {
				detail := firstName
				if len(lookIDs) > 1 {
					detail = fmt.Sprintf("%d layers", len(lookIDs))
				}
				a.Presence.Look(ctx, lookIDs, "inspect_nodes", detail)
			}

			if len(targetNodes) == 1 {
				return textResult(buildInfoEntry(targetNodes[0]))
			}
			nodes := make([]map[string]any, len(targetNodes))
			for i, n := range targetNodes {
				nodes[i] = buildInfoEntry(n)
			}
			return textResult(map[string]any{"nodes": nodes})
		},
	)

	// 4. get_tree_summary
	registerTool(srv, "get_tree_summary",
		`Compact indented outline of a subtree: `+"`id <tag> name [w x h] \"text\"`"+`. Default: whole page, depth 3.`,
		objSchema(map[string]any{
			"nodeId": strProp(""),
			"depth":  intProp(intPtr(0), intPtr(30), ""),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				NodeID string `json:"nodeId"`
				Depth  *int   `json:"depth"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeId", "depth"}, &in); err != nil {
				return errResult(err)
			}
			depth := 3
			if in.Depth != nil {
				if *in.Depth < 0 || *in.Depth > 30 {
					return errMsgResult("depth must be between 0 and 30")
				}
				depth = *in.Depth
			}
			out, err := a.OutlineCtx(ctx, in.NodeID, depth, 0, 0)
			if err != nil {
				return errResult(err)
			}
			return textResult(out)
		},
	)

	// 5. find_nodes
	registerTool(srv, "find_nodes",
		`Search layers in the open project (all pages, in document order) by name, text, or component (case-insensitive substring on name and text), optionally filtered by tag, class, and artboard. name matches only the layer name; text matches only the visible text; query matches name OR text OR id. component: "<componentName>" returns every instance of that component (discover valid names with components({ action: "list" })). class: "<sharedClassName>" matches exact shared classes. Each result includes position, zIndex, and classes (no renderer cost); for rendered bounding boxes call inspect_nodes({ nodeIds: ["<id>"], include: ["computedStyles"] }). All provided filters AND together. Returns { nodes, more }.`,
		objSchema(map[string]any{
			"query":      strProp("Case-insensitive substring; matches name OR text OR id. Prefer name or text for precise filters."),
			"name":       strProp(`Case-insensitive substring match on the layer name only (e.g. name: "Hero").`),
			"text":       strProp("Case-insensitive substring match on the layer's visible text only."),
			"tag":        strProp(""),
			"class":      strProp(`Filter by shared class name (exact token, case-sensitive). E.g. class: "dash-card".`),
			"component":  strProp("Component name (case-sensitive); returns every instance of that component. Discover names via components."),
			"artboardId": strProp(""),
			"limit":      intProp(intPtr(1), intPtr(200), ""),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Query      string `json:"query"`
				Name       string `json:"name"`
				Text       string `json:"text"`
				Tag        string `json:"tag"`
				Class      string `json:"class"`
				Component  string `json:"component"`
				ArtboardID string `json:"artboardId"`
				Limit      *int   `json:"limit"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"query", "name", "text", "tag", "class", "component", "artboardId", "limit"}, &in); err != nil {
				return errResult(err)
			}
			limit := 30
			if in.Limit != nil {
				if *in.Limit < 1 || *in.Limit > 200 {
					return errMsgResult("limit must be between 1 and 200")
				}
				limit = *in.Limit
			}
			s := a.PublishedState()
			if s == nil {
				return textResult(map[string]any{"nodes": []any{}, "more": false})
			}

			var componentID string
			if in.Component != "" {
				var items []model.NamedItem
				for _, c := range s.Components {
					items = append(items, model.NamedItem{ID: c.ID, Name: c.Name})
					if c.Name == in.Component {
						componentID = c.ID
					}
				}
				if componentID == "" {
					return errMsgResult(fmt.Sprintf(`Component %q not found%s`, in.Component, model.DidYouMean("component", in.Component, items)))
				}
			}

			var linkedAb map[string]bool
			if in.ArtboardID != "" {
				linkedAb = map[string]bool{in.ArtboardID: true}
				for _, sib := range a.LinkedSiblings(s, in.ArtboardID) {
					linkedAb[sib] = true
				}
			}

			var order []string
			var walk func(id string)
			walk = func(id string) {
				order = append(order, id)
				if n := s.Nodes[id]; n != nil {
					for _, cid := range n.Children {
						walk(cid)
					}
				}
			}
			for _, pid := range s.Pages {
				walk(pid)
			}

			q := strings.ToLower(in.Query)
			nameQ := strings.ToLower(in.Name)
			textQ := strings.ToLower(in.Text)

			out := []map[string]any{}
			more := false
			for _, id := range order {
				n := s.Nodes[id]
				if n == nil || slices.Contains(s.Pages, n.ID) {
					continue
				}
				if in.Tag != "" && n.Tag != in.Tag {
					continue
				}
				if in.Class != "" && !slices.Contains(n.Classes, in.Class) {
					continue
				}
				if componentID != "" && n.ComponentID != componentID {
					continue
				}
				if nameQ != "" && !strings.Contains(strings.ToLower(n.Name), nameQ) {
					continue
				}
				if textQ != "" && !strings.Contains(strings.ToLower(n.Text), textQ) {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(n.Name), q) && !strings.Contains(strings.ToLower(n.Text), q) && n.ID != in.Query {
					continue
				}
				abID := docArtboardOf(s, n.ID)
				if linkedAb != nil && !linkedAb[abID] {
					continue
				}
				if len(out) >= limit {
					more = true
					break
				}
				sum := SummaryOf(s, n.ID)
				m := summaryToMap(sum)
				if ab := s.Nodes[abID]; ab != nil {
					m["artboard"] = ab.Name
				}
				if p := s.Nodes[docPageOf(s, n.ID)]; p != nil {
					m["page"] = p.Name
				}
				out = append(out, m)
			}
			return textResult(map[string]any{
				"nodes": out,
				"more":  more,
			})
		},
	)

	// 6. get_screenshot
	diagModes := []string{"off", "summary", "full"}
	registerTool(srv, "get_screenshot",
		`PNG screenshot of one or more layers/artboards rendered exactly like the canvas/export (headless Chrome). Pass nodeIds: [<id>] for one or many, or omit for the user's selection / first artboard. Pass width or widths ([390, 834, 1440]) to test @media breakpoints. Pass viewport: {x, y, width, height} to capture only an artboard-relative rectangle. By default each PNG includes a one-line audit summary — pass diagnostics: "full" for the full JSON or "off" to skip. For diagnostics-only without a PNG, use audit_artboard. nodeIds take the hex ids from get_tree_summary or inspect_nodes.`,
		objSchema(map[string]any{
			"nodeIds": arrProp(strProp(""), intPtr(1), intPtr(12), "One or more layers/artboards to capture (default: user's selection or first artboard on the current page)"),
			"scale":   numProp(floatPtr(0.1), floatPtr(3), false, "Default 1; large frames are capped at 1600px on the long edge"),
			"width":   intProp(intPtr(200), intPtr(4096), "Viewport/artboard width override in px"),
			"widths":  arrProp(intProp(intPtr(200), intPtr(4096), ""), intPtr(1), intPtr(6), "Capture each target across multiple widths, e.g. [390, 834, 1440]"),
			"viewport": objSchema(map[string]any{
				"x":      numProp(nil, nil, false, ""),
				"y":      numProp(nil, nil, false, ""),
				"width":  numProp(floatPtr(0), floatPtr(4096), true, ""),
				"height": numProp(floatPtr(0), floatPtr(4096), true, ""),
			}, "x", "y", "width", "height"),
			"diagnostics":      enumProp(diagModes, "Audit attachment: 'summary' (default), 'full', or 'off'"),
			"checkContrast":    boolProp("Include WCAG text contrast ratios in the audit (default off)"),
			"checkTapTargets":  boolProp("Override mobile (<44px) tap-target checking — when unset, enabled for widths <= 480px"),
			"settleAnimations": boolProp("Fast-forward finite entrance CSS animations before capture (default true)"),
			"animationTimeMs":  numProp(floatPtr(0), nil, false, "Pause and scrub all CSS animations to this timestamp in ms before capture"),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				NodeIDs          []string        `json:"nodeIds"`
				Scale            *float64        `json:"scale"`
				Width            *int            `json:"width"`
				Widths           []int           `json:"widths"`
				Viewport         json.RawMessage `json:"viewport"`
				Diagnostics      string          `json:"diagnostics"`
				CheckContrast    bool            `json:"checkContrast"`
				CheckTapTargets  *bool           `json:"checkTapTargets"`
				SettleAnimations *bool           `json:"settleAnimations"`
				AnimationTimeMs  *float64        `json:"animationTimeMs"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeIds", "scale", "width", "widths", "viewport", "diagnostics", "checkContrast", "checkTapTargets", "settleAnimations", "animationTimeMs"}, &in); err != nil {
				return errResult(err)
			}
			if rawPresent(req.Params.Arguments, "nodeIds") && (len(in.NodeIDs) < 1 || len(in.NodeIDs) > 12) {
				return errMsgResult("nodeIds must have between 1 and 12 entries")
			}
			scale := 1.0
			if in.Scale != nil {
				if *in.Scale < 0.1 || *in.Scale > 3 {
					return errMsgResult("scale must be between 0.1 and 3")
				}
				scale = *in.Scale
			}
			if in.Width != nil && (*in.Width < 200 || *in.Width > 4096) {
				return errMsgResult("width must be between 200 and 4096")
			}
			if rawPresent(req.Params.Arguments, "widths") && (len(in.Widths) < 1 || len(in.Widths) > 6) {
				return errMsgResult("widths must have between 1 and 6 entries")
			}
			for _, w := range in.Widths {
				if w < 200 || w > 4096 {
					return errMsgResult("each width must be between 200 and 4096")
				}
			}
			var vpPtr *renderer.Viewport
			if rawPresent(req.Params.Arguments, "viewport") {
				if err := validateStrictRawObject(in.Viewport, []string{"x", "y", "width", "height"}); err != nil {
					return errResult(err)
				}
				var vp struct {
					X      *float64 `json:"x"`
					Y      *float64 `json:"y"`
					Width  *float64 `json:"width"`
					Height *float64 `json:"height"`
				}
				if err := json.Unmarshal(in.Viewport, &vp); err != nil {
					return errResult(err)
				}
				if vp.X == nil || vp.Y == nil || vp.Width == nil || vp.Height == nil {
					return errMsgResult("viewport requires x, y, width, and height")
				}
				if math.IsNaN(*vp.X) || math.IsInf(*vp.X, 0) || math.IsNaN(*vp.Y) || math.IsInf(*vp.Y, 0) ||
					*vp.Width <= 0 || *vp.Width > 4096 || *vp.Height <= 0 || *vp.Height > 4096 {
					return errMsgResult("viewport dimensions out of range")
				}
				vpPtr = &renderer.Viewport{X: *vp.X, Y: *vp.Y, Width: *vp.Width, Height: *vp.Height}
			}
			diag := "summary"
			if in.Diagnostics != "" {
				if err := checkEnum("diagnostics", in.Diagnostics, diagModes...); err != nil {
					return errResult(err)
				}
				diag = in.Diagnostics
			}

			var targets []string
			if len(in.NodeIDs) > 0 {
				targets = dedupeStrings(in.NodeIDs)
			} else {
				sel := a.Selection()
				if len(sel.IDs) > 0 {
					targets = []string{sel.IDs[0]}
				} else if doc := a.PublishedState(); doc != nil {
					pid := a.ResolvePageID(ctx)
					if doc.Nodes[pid] != nil && len(doc.Nodes[pid].Children) > 0 {
						targets = []string{doc.Nodes[pid].Children[0]}
					}
				}
				if len(targets) == 0 {
					return errMsgResult("Canvas is empty")
				}
			}

			type shotItem struct {
				id     string
				target *types.Layer
				ab     string
			}
			items := make([]shotItem, 0, len(targets))
			for _, id := range targets {
				t, err := a.GetNode(id)
				if err != nil {
					return errResult(err)
				}
				ab, err := a.ArtboardOf(id)
				if err != nil {
					return errResult(err)
				}
				items = append(items, shotItem{id: id, target: t, ab: ab})
			}
			detail := fmt.Sprintf("%d targets", len(items))
			if len(items) == 1 {
				detail = items[0].target.Name
			}
			a.Presence.Look(ctx, targets, "get_screenshot", detail)

			var widthList []*int
			if len(in.Widths) > 0 {
				for _, w := range dedupeInts(in.Widths) {
					wc := w
					widthList = append(widthList, &wc)
				}
			} else if in.Width != nil {
				wc := *in.Width
				widthList = []*int{&wc}
			} else {
				widthList = []*int{nil}
			}

			var content []sdkmcp.Content
			for _, it := range items {
				baseW, baseH := a.ArtboardSize(it.ab)
				for _, w := range widthList {
					effW := baseW
					var widthOverride int
					if w != nil {
						effW = float64(*w)
						widthOverride = *w
					}
					shot, err := a.Renderer.Screenshot(ctx, renderer.ScreenshotOpts{
						ArtboardID:       it.ab,
						NodeID:           it.id,
						Width:            effW,
						Height:           baseH,
						WidthOverride:    widthOverride,
						Scale:            scale,
						ReuseDOM:         len(widthList) > 1 || w != nil,
						Diagnostics:      diag != "off",
						CheckContrast:    in.CheckContrast,
						CheckTapTargets:  in.CheckTapTargets,
						Viewport:         vpPtr,
						SettleAnimations: in.SettleAnimations,
						AnimationTimeMs:  in.AnimationTimeMs,
					})
					if err != nil {
						return errResult(err)
					}
					vpLabel := ""
					if w != nil {
						vpLabel = fmt.Sprintf(" @ %dpx", *w)
					} else if vpPtr != nil {
						vpLabel = fmt.Sprintf(" @ viewport %g×%g", vpPtr.Width, vpPtr.Height)
					}
					docNow := a.PublishedState()
					nodeName := it.target.Name
					if docNow != nil && docNow.Nodes[it.id] != nil {
						nodeName = docNow.Nodes[it.id].Name
					}
					content = append(content,
						&sdkmcp.ImageContent{Data: shot.PNG, MIMEType: "image/png"},
						&sdkmcp.TextContent{Text: fmt.Sprintf("%s (%s)%s · %d×%dpx at scale %g", nodeName, it.id, vpLabel, shot.Width, shot.Height, shot.Scale)},
					)
					if shot.Diagnostics != nil {
						a.ExplainAudit(shot.Diagnostics)
						if diag == "summary" {
							if line := formatAuditSummaryLine(shot.Diagnostics); line != "" {
								content = append(content, &sdkmcp.TextContent{Text: line})
							}
						} else {
							b, _ := json.MarshalIndent(map[string]any{"diagnostics": shot.Diagnostics}, "", "  ")
							content = append(content, &sdkmcp.TextContent{Text: string(b)})
						}
					}
				}
			}
			return &sdkmcp.CallToolResult{Content: content}, nil
		},
	)

	// 7. audit_artboard
	registerTool(srv, "audit_artboard",
		"Run automated DOM & rendering diagnostics on one or more artboards (headless Chrome or open editor tab): broken images, horizontal overflow or clipped containers, unloaded custom webfonts, missing glyphs, mobile (<44px) tap targets, sibling overlap, z-index stacking, and optional WCAG contrast checks. Defaults to selection or all artboards on the current page.",
		objSchema(map[string]any{
			"nodeIds":         arrProp(strProp(""), intPtr(1), nil, "Artboard or layer IDs to audit (resolved to unique artboards)"),
			"width":           intProp(intPtr(200), intPtr(4096), "Optional viewport width override (e.g. 390, 834, 1440)"),
			"checkContrast":   boolProp("Check WCAG contrast ratios on text layers (4.5:1 normal, 3:1 large)"),
			"checkTapTargets": boolProp("Check interactive controls <44px (default: enabled when width <= 480px)"),
		}),
		readAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				NodeIDs         []string `json:"nodeIds"`
				Width           *int     `json:"width"`
				CheckContrast   bool     `json:"checkContrast"`
				CheckTapTargets *bool    `json:"checkTapTargets"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"nodeIds", "width", "checkContrast", "checkTapTargets"}, &in); err != nil {
				return errResult(err)
			}
			if rawPresent(req.Params.Arguments, "nodeIds") && len(in.NodeIDs) == 0 {
				return errMsgResult("nodeIds must have at least 1 id")
			}
			if in.Width != nil && (*in.Width < 200 || *in.Width > 4096) {
				return errMsgResult("width must be between 200 and 4096")
			}
			auditWidth := 0
			if in.Width != nil {
				auditWidth = *in.Width
			}
			res, err := a.AuditArtboards(ctx, app.AuditArtboardsOpts{
				NodeIDs:         in.NodeIDs,
				Width:           auditWidth,
				CheckContrast:   in.CheckContrast,
				CheckTapTargets: in.CheckTapTargets,
			})
			if err != nil {
				return errResult(err)
			}
			return textResult(res)
		},
	)
}

func measureComputedStyles(ctx context.Context, a *app.Project, doc *types.Doc, targets, requestedProps []string) (map[string]any, error) {
	props := requestedProps
	if len(props) == 0 {
		props = defaultCSSProps
	}
	groups := map[string][]string{}
	var groupOrder []string
	for _, id := range targets {
		if _, err := a.GetNode(id); err != nil {
			return nil, err
		}
		ab, err := a.ArtboardOf(id)
		if err != nil {
			return nil, err
		}
		if _, exists := groups[ab]; !exists {
			groupOrder = append(groupOrder, ab)
		}
		groups[ab] = append(groups[ab], id)
	}
	plural := "s"
	if len(targets) == 1 {
		plural = ""
	}
	a.Presence.Look(ctx, targets, "inspect_nodes", fmt.Sprintf("%d layer%s", len(targets), plural))

	out := map[string]any{}
	var classToProps map[string]map[string]string
	var rootVars map[string]string
	getSyntheticCSS := func(d *types.Doc) (map[string]string, map[string]map[string]string) {
		if classToProps != nil {
			return rootVars, classToProps
		}
		classToProps = map[string]map[string]string{}
		if d != nil {
			rootVars = d.RootCss.Vars
			for _, r := range d.RootCss.Rules {
				if !rootcss.IsBase(r) {
					continue
				}
				m := reClassLead.FindStringSubmatch(r.Selector)
				if len(m) < 2 {
					continue
				}
				cls := m[1]
				if classToProps[cls] == nil {
					classToProps[cls] = map[string]string{}
				}
				for k, v := range r.Styles {
					classToProps[cls][k] = v
				}
			}
		}
		if rootVars == nil {
			rootVars = map[string]string{}
		}
		return rootVars, classToProps
	}

	for _, ab := range groupOrder {
		list := groups[ab]
		measured := a.MeasureInTab(ctx, ab, list, props)
		if measured == nil {
			w, h := a.ArtboardSize(ab)
			if cm, err := a.Renderer.Computed(ctx, renderer.ComputedOpts{
				ArtboardID: ab,
				NodeIDs:    list,
				Width:      w,
				Height:     h,
				Properties: props,
			}); err == nil && cm != nil {
				measured = map[string]any{}
				for k, v := range cm {
					measured[k] = v
				}
			}
		}
		if measured == nil {
			vars, c2p := getSyntheticCSS(doc)
			for _, id := range list {
				layer, err := a.GetNode(id)
				if err != nil {
					continue
				}
				merged := map[string]string{}
				for _, cls := range layer.Classes {
					for k, v := range c2p[cls] {
						merged[k] = v
					}
				}
				for k, v := range layer.Styles {
					if v != "" {
						merged[k] = v
					}
				}
				styles := map[string]string{}
				for _, p := range props {
					v, ok := merged[p]
					if !ok {
						v, ok = merged[rootcss.Camel(p)]
					}
					if ok {
						styles[p] = resolveCSSVars(v, merged, vars, nil)
					}
				}
				boxVal := func(k string) any {
					v, ok := merged[k]
					if !ok {
						return nil
					}
					resolved := resolveCSSVars(v, merged, vars, nil)
					return parseSyntheticPx(resolved)
				}
				x := boxVal("left")
				if x == nil {
					x = 0.0
				}
				y := boxVal("top")
				if y == nil {
					y = 0.0
				}
				out[id] = map[string]any{
					"styles": styles,
					"box": map[string]any{
						"x":      x,
						"y":      y,
						"width":  boxVal("width"),
						"height": boxVal("height"),
					},
					"source": "synthetic",
				}
			}
		} else {
			for k, v := range measured {
				out[k] = v
			}
		}
	}
	return out, nil
}

func summaryToMap(sum *LayerSummary) map[string]any {
	if sum == nil {
		return nil
	}
	m := map[string]any{
		"id":   sum.ID,
		"name": sum.Name,
		"tag":  sum.Tag,
	}
	if sum.Text != "" {
		m["text"] = sum.Text
	}
	if sum.Width != "" {
		m["width"] = sum.Width
	}
	if sum.Height != "" {
		m["height"] = sum.Height
	}
	if sum.Position != "" {
		m["position"] = sum.Position
	}
	if sum.ZIndex != "" {
		m["zIndex"] = sum.ZIndex
	}
	if len(sum.Classes) > 0 {
		m["classes"] = sum.Classes
	}
	if sum.Children > 0 {
		m["children"] = sum.Children
	}
	return m
}

func rawPresent(raw json.RawMessage, key string) bool {
	if len(raw) == 0 {
		return false
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return false
	}
	v, ok := obj[key]
	return ok && v != nil
}

func docPageOf(s *types.Doc, id string) string {
	n := s.Nodes[id]
	for n != nil && n.ParentID != nil && *n.ParentID != "" {
		p := s.Nodes[*n.ParentID]
		if p == nil {
			break
		}
		n = p
	}
	if n != nil {
		return n.ID
	}
	return ""
}

func docArtboardOf(s *types.Doc, id string) string {
	n := s.Nodes[id]
	if n == nil {
		return ""
	}
	for n.ParentID != nil && !slices.Contains(s.Pages, *n.ParentID) {
		p := s.Nodes[*n.ParentID]
		if p == nil {
			break
		}
		n = p
	}
	return n.ID
}

func extractUsableBox(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok || m == nil {
		return nil
	}
	b, ok := m["box"].(map[string]any)
	if !ok || b == nil {
		return nil
	}
	x, xOK := toFloat(b["x"])
	y, yOK := toFloat(b["y"])
	w, wOK := toFloat(b["width"])
	h, hOK := toFloat(b["height"])
	if !xOK || !yOK || !wOK || !hOK || w < 1 || h < 1 {
		return nil
	}
	return map[string]any{"x": x, "y": y, "width": w, "height": h}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func resolveCSSVars(raw string, scopeVars, globalVars map[string]string, seen map[string]bool) string {
	var out strings.Builder
	for i := 0; i < len(raw); {
		if strings.HasPrefix(raw[i:], "var(") && (i == 0 || !isIdentChar(raw[i-1])) {
			depth := 1
			j := i + 4
			for j < len(raw) && depth > 0 {
				switch raw[j] {
				case '(':
					depth++
				case ')':
					depth--
				}
				j++
			}
			if depth == 0 {
				inner := raw[i+4 : j-1]
				comma := strings.IndexByte(inner, ',')
				name := strings.TrimSpace(inner)
				fallback := ""
				if comma != -1 {
					name = strings.TrimSpace(inner[:comma])
					fallback = strings.TrimSpace(inner[comma+1:])
				}
				if reVarIdent.MatchString(name) && !seen[name] {
					bound, ok := scopeVars[name]
					if !ok {
						bound, ok = globalVars[name]
					}
					if ok && bound != "" {
						nextSeen := make(map[string]bool, len(seen)+1)
						for k, v := range seen {
							nextSeen[k] = v
						}
						nextSeen[name] = true
						out.WriteString(resolveCSSVars(bound, scopeVars, globalVars, nextSeen))
						i = j
						continue
					}
				}
				if fallback != "" {
					out.WriteString(resolveCSSVars(fallback, scopeVars, globalVars, seen))
				}
				i = j
				continue
			}
		}
		out.WriteByte(raw[i])
		i++
	}
	return out.String()
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func parseSyntheticPx(raw string) any {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "px")
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		end := 0
		seenDot := false
		if end < len(s) && (s[end] == '-' || s[end] == '+') {
			end++
		}
		digits := 0
		for end < len(s) {
			c := s[end]
			if c >= '0' && c <= '9' {
				digits++
				end++
			} else if c == '.' && !seenDot {
				seenDot = true
				end++
			} else {
				break
			}
		}
		if digits == 0 {
			return nil
		}
		f, err = strconv.ParseFloat(s[:end], 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
	}
	return f
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func dedupeInts(in []int) []int {
	seen := make(map[int]bool, len(in))
	out := make([]int, 0, len(in))
	for _, n := range in {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func formatAuditSummaryLine(diag map[string]any) string {
	sumMap, _ := diag["summary"].(map[string]any)
	if sumMap == nil {
		return ""
	}
	fields := []struct {
		key   string
		label string
	}{
		{"brokenImages", "broken image"},
		{"overflows", "overflow"},
		{"missingFonts", "missing font"},
		{"missingGlyphs", "missing glyph"},
		{"tapTargets", "small tap target"},
		{"lowContrast", "low-contrast text"},
		{"overlaps", "overlapping pair"},
		{"stacking", "stacking issue"},
	}
	var parts []string
	for _, f := range fields {
		n := 0
		switch v := sumMap[f.key].(type) {
		case int:
			n = v
		case float64:
			n = int(v)
		}
		if n > 0 {
			plural := ""
			if n != 1 {
				plural = "s"
			}
			parts = append(parts, fmt.Sprintf("%d %s%s", n, f.label, plural))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "audit: " + strings.Join(parts, ", ")
}
