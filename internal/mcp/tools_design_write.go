package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/designtokens"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/types"
)

func registerDesignAndWriteTools(srv *sdkmcp.Server, a *app.App) {
	// root_css (get + update + import + export_tokens + import_tokens)
	rootCssIncludeFields := []string{"vars", "classes", "rules", "keyframes", "properties", "definedClasses", "definedKeyframes", "css", "usage", "unused", "unusedClasses", "unusedVars", "unusedKeyframes"}
	rootCssFormats := []string{"summary", "names", "css", "full"}
	importModes := []string{"merge", "replace"}
	nullableClassMapProp := map[string]any{
		"type": "object",
		"additionalProperties": map[string]any{
			"oneOf": []any{
				styleMapProp(""),
				map[string]any{"type": "null"},
			},
		},
	}
	nullableKeyframeMapProp := map[string]any{
		"type": "object",
		"additionalProperties": map[string]any{
			"oneOf": []any{
				map[string]any{
					"type":                 "object",
					"additionalProperties": styleMapProp(""),
				},
				map[string]any{"type": "null"},
			},
		},
		"description": `update: { keyframeName: { "0%": { opacity: 0 }, "100%": { opacity: 1 } } | null }`,
	}
	rootCssByAction := map[string][]string{
		"get":           {"include", "classes", "format"},
		"update":        {"css", "vars", "classes", "keyframes", "replace", "pruneUnused", "verbose"},
		"import":        {"sourceProjectId", "mode", "varsOnly", "classes", "verbose"},
		"export_tokens": {},
		"import_tokens": {"tokens", "mode", "verbose"},
	}
	rootCssKnown := []string{
		"action", "include", "classes", "format",
		"css", "vars", "keyframes", "replace", "pruneUnused", "verbose",
		"sourceProjectId", "mode", "varsOnly", "tokens",
	}

	registerTool(srv, "root_css",
		`Manage the project's shared root CSS (:root variables, .class rules, @keyframes animations, @property, @starting-style, nested states/&/@media) and W3C Design Tokens. action: "get" (default when reading — supports include, classes[], format: names|summary|css|full), "update" (default when css/vars/keyframes/replace/pruneUnused or object classes map is passed — merges or replaces root CSS in one undo step), "import" (default when sourceProjectId/varsOnly is passed), "export_tokens", or "import_tokens" (default when tokens is passed).`,
		objSchema(map[string]any{
			"action":  enumProp([]string{"get", "update", "import", "export_tokens", "import_tokens"}, "Action: get | update | import | export_tokens | import_tokens"),
			"include": arrProp(enumProp(rootCssIncludeFields, ""), intPtr(1), nil, "get: subset of fields to return"),
			"classes": map[string]any{
				"oneOf": []any{
					arrProp(strProp(""), intPtr(1), nil, "get/import: array of class names to scope to"),
					nullableClassMapProp,
				},
				"description": "get/import: array of class names; update: map of { className: { camelCase: value | null } | null }",
			},
			"keyframes": nullableKeyframeMapProp,
			"format":    enumProp(rootCssFormats, "get: names = counts+names; summary = compact counts+usage; css = scoped CSS; full = full object (default)"),
			"css":       strProp(`update: ":root { --name: value; } @keyframes fadeIn { from { opacity: 0; } to { opacity: 1; } } .card { animation: fadeIn 0.3s ease; &:hover { ... } @media (max-width: 640px) { ... } }"`),
			"vars": map[string]any{
				"type": "object",
				"additionalProperties": map[string]any{
					"oneOf": []any{
						map[string]any{"type": "string"},
						map[string]any{"type": "number"},
						map[string]any{"type": "null"},
					},
				},
				"description": `update: { "--name": value | null }`,
			},
			"replace":         boolProp("update: start from an empty root CSS (classes no longer defined are removed from layers)"),
			"pruneUnused":     boolProp("update: remove unreferenced classes and variables in one undo step"),
			"verbose":         boolProp("update/import/import_tokens: include the full definedClasses list (off by default)"),
			"sourceProjectId": strProp("import: source project id (e.g. a Design System / UI Kit project)"),
			"mode":            enumProp(importModes, "import/import_tokens: merge (default) or replace"),
			"varsOnly":        boolProp("import: import :root variables only (skip classes and rules)"),
			"tokens": map[string]any{
				"oneOf": []any{
					map[string]any{"type": "string"},
					map[string]any{"type": "object", "additionalProperties": true},
				},
				"description": "import_tokens: W3C Design Tokens (DTCG) JSON object or serialized JSON string",
			},
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action          string          `json:"action"`
				Include         []string        `json:"include"`
				Classes         json.RawMessage `json:"classes"`
				Keyframes       map[string]any  `json:"keyframes"`
				Format          string          `json:"format"`
				CSS             *string         `json:"css"`
				Vars            map[string]any  `json:"vars"`
				Replace         bool            `json:"replace"`
				PruneUnused     bool            `json:"pruneUnused"`
				Verbose         bool            `json:"verbose"`
				SourceProjectID *string         `json:"sourceProjectId"`
				Mode            string          `json:"mode"`
				VarsOnly        bool            `json:"varsOnly"`
				Tokens          any             `json:"tokens"`
			}
			action, obj, err := decodeActionArgs(req.Params.Arguments, rootCssKnown, "action", rootCssByAction, func(m map[string]any) (string, error) {
				if _, ok := m["css"]; ok {
					return "update", nil
				}
				if _, ok := m["vars"]; ok {
					return "update", nil
				}
				if _, ok := m["keyframes"]; ok {
					return "update", nil
				}
				if _, ok := m["replace"]; ok {
					return "update", nil
				}
				if _, ok := m["pruneUnused"]; ok {
					return "update", nil
				}
				if rawCls, ok := m["classes"]; ok {
					if _, isObj := rawCls.(map[string]any); isObj {
						return "update", nil
					}
				}
				if _, ok := m["sourceProjectId"]; ok {
					return "import", nil
				}
				if _, ok := m["varsOnly"]; ok {
					return "import", nil
				}
				if _, ok := m["tokens"]; ok {
					return "import_tokens", nil
				}
				return "get", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "get":
				if rawPresent(req.Params.Arguments, "include") && len(in.Include) == 0 {
					return errMsgResult("include must have at least 1 item")
				}
				for _, f := range in.Include {
					if err := checkEnum("include", f, rootCssIncludeFields...); err != nil {
						return errResult(err)
					}
				}
				var classFilter []string
				if rawPresent(req.Params.Arguments, "classes") {
					if err := json.Unmarshal(in.Classes, &classFilter); err != nil {
						return errMsgResult(`classes must be an array of class name strings for action="get"`)
					}
					if len(classFilter) == 0 {
						return errMsgResult("classes must have at least 1 item")
					}
				}
				if err := checkEnum("format", in.Format, rootCssFormats...); err != nil {
					return errResult(err)
				}
				res, err := a.DesignSystem.GetRootCss(designsystem.GetRootCssOptions{
					Include: in.Include,
					Classes: classFilter,
					Format:  in.Format,
				}, a.PublishedState())
				if err != nil {
					return errResult(err)
				}
				return textResult(res)

			case "update":
				var classMap map[string]any
				if rawPresent(req.Params.Arguments, "classes") {
					if err := json.Unmarshal(in.Classes, &classMap); err != nil {
						return errMsgResult(`classes must be an object map { className: styles | null } for action="update"`)
					}
				}
				res, err := a.UpdateRootCss(ctx, designsystem.UpdateRootCssOptions{
					CSS:         in.CSS,
					Vars:        in.Vars,
					VarOrder:    types.ExtractNestedObjectKeys(req.Params.Arguments, "vars"),
					Classes:     classMap,
					ClassOrders: types.ExtractNestedObjectKeysMap(req.Params.Arguments, "classes"),
					Keyframes:   in.Keyframes,
					Replace:     in.Replace,
					PruneUnused: in.PruneUnused,
					Verbose:     in.Verbose,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "import":
				if in.SourceProjectID == nil || strings.TrimSpace(*in.SourceProjectID) == "" {
					return errMsgResult("sourceProjectId is required")
				}
				mode := "merge"
				if in.Mode != "" {
					if err := checkEnum("mode", in.Mode, importModes...); err != nil {
						return errResult(err)
					}
					mode = in.Mode
				}
				var classFilter []string
				if rawPresent(req.Params.Arguments, "classes") {
					if err := json.Unmarshal(in.Classes, &classFilter); err != nil {
						return errMsgResult(`classes must be an array of class name strings for action="import"`)
					}
				}
				res, err := a.ImportRootCss(ctx, designsystem.ImportRootCssOptions{
					SourceProjectID: *in.SourceProjectID,
					Mode:            mode,
					VarsOnly:        in.VarsOnly,
					Classes:         classFilter,
					Verbose:         in.Verbose,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "export_tokens":
				return textResult(designtokens.ExportDesignTokens(a.PublishedState()))

			case "import_tokens":
				if _, ok := obj["tokens"]; !ok || in.Tokens == nil {
					return errMsgResult("tokens is required")
				}
				switch in.Tokens.(type) {
				case string, map[string]any:
				default:
					return errMsgResult("tokens must be a JSON string or object")
				}
				mode := "merge"
				if in.Mode != "" {
					if err := checkEnum("mode", in.Mode, importModes...); err != nil {
						return errResult(err)
					}
					mode = in.Mode
				}
				res, err := a.ApplyDesignTokens(ctx, designsystem.ApplyDesignTokensOptions{
					Tokens:  in.Tokens,
					Mode:    mode,
					Verbose: in.Verbose,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// write_html
	// bigWriteLayers: above this many layers, write_html's result asks the agent to work in sections.
	const bigWriteLayers = 80
	writeModes := []string{"insert-children", "replace"}
	registerTool(srv, "write_html",
		`Add designs by writing HTML: class="card" for shared root CSS classes, inline style="" for overrides (use var(--name) for root variables). Default: append the parsed elements as children of parentId (omit parentId to create top-level artboards). mode=replace swaps targetNodeId for the parsed elements. Returns created ids. Write one section per call (a nav, a hero, a card grid: about 10–40 layers) rather than a whole screen at once; screenshot the first section and the finished screen, not every section. See get_guide for the HTML rules.`,
		objSchema(map[string]any{
			"html":         minStrProp(1, ""),
			"parentId":     strProp(""),
			"targetNodeId": strProp(""),
			"mode":         enumProp(writeModes, ""),
			"index":        intProp(nil, nil, "Insert position among siblings (default: end)"),
			"lint":         boolProp("Design system lint hints for un-tokenized spacing, radii, font sizes and colors (default: true)"),
		}, "html"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				HTML         *string `json:"html"`
				ParentID     string  `json:"parentId"`
				TargetNodeID string  `json:"targetNodeId"`
				Mode         string  `json:"mode"`
				Index        *int    `json:"index"`
				Lint         *bool   `json:"lint"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"html", "parentId", "targetNodeId", "mode", "index", "lint"}, &in); err != nil {
				return errResult(err)
			}
			if in.HTML == nil || len(*in.HTML) == 0 {
				return errMsgResult("html is required and cannot be empty")
			}
			mode := "insert-children"
			if in.Mode != "" {
				if err := checkEnum("mode", in.Mode, writeModes...); err != nil {
					return errResult(err)
				}
				mode = in.Mode
			}
			res, err := a.WriteHTML(ctx, app.WriteHTMLOpts{
				HTML:         *in.HTML,
				ParentID:     in.ParentID,
				TargetNodeID: in.TargetNodeID,
				Mode:         mode,
				Index:        in.Index,
				Lint:         in.Lint,
			}, "mcp")
			if err != nil {
				return errResult(err)
			}
			createdIDs := make([]string, len(res.Created))
			firstName := ""
			for i, c := range res.Created {
				createdIDs[i] = c.ID
				if i == 0 {
					firstName = c.Name
				}
			}
			a.Presence.ClearPending(ctx)
			a.Presence.Touch(ctx, createdIDs, "write_html", firstName)
			if res.Layers > bigWriteLayers {
				res.Warnings = append(res.Warnings, fmt.Sprintf("This call created %d layers. Build screens one section per write_html call (about 10–40 layers: a nav, a hero, a card grid) back to back: smaller pieces show up sooner and are easier to get right.", res.Layers))
			}
			out := map[string]any{
				"layers":   res.Layers,
				"parentId": res.ParentID,
				"warnings": res.Warnings,
			}
			for k, v := range CapSlice(res.Created, "created") {
				out[k] = v
			}
			attachPageNotice(ctx, a, res.ParentID, out)
			return writeResult(a, out)
		},
	)

	// create_artboard (optionally switches/creates page by pageName and populates initial html)
	numOrStr := map[string]any{"oneOf": []any{map[string]any{"type": "number"}, map[string]any{"type": "string"}}}
	registerTool(srv, "create_artboard",
		`Create a top-level artboard (screen) on the current page (or pageId / pageName; if pageName doesn't exist yet, creates and switches to it). Placed to the right of existing artboards unless x/y are given. Height may be "fit-content". Pass html to populate initial markup immediately in the same call (rolls back the artboard if HTML fails). Pass linkedTo: <artboardId> to share another artboard's layer tree at a different width, or previewWidths: [768, 1280] for extra responsive preview frames.`,
		objSchema(map[string]any{
			"name":          strProp(""),
			"width":         numOrStr,
			"height":        numOrStr,
			"x":             numProp(nil, nil, false, ""),
			"y":             numProp(nil, nil, false, ""),
			"styles":        styleMapProp(""),
			"pageId":        strProp("Target page id (default: current page)"),
			"pageName":      strProp("Find existing page by name (case-insensitive) or create and switch to it"),
			"linkedTo":      strProp("Artboard id whose layer tree the new artboard shares (edits to either show up in both)"),
			"previewWidths": arrProp(intProp(intPtr(200), intPtr(4096), ""), nil, nil, "Extra widths the canvas can show as additional frames of this artboard"),
			"html":          strProp("Optional initial HTML to insert directly into the created artboard"),
			"lint":          boolProp("Design system lint hints when html is provided (default: true)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Name          string         `json:"name"`
				Width         any            `json:"width"`
				Height        any            `json:"height"`
				X             *float64       `json:"x"`
				Y             *float64       `json:"y"`
				Styles        map[string]any `json:"styles"`
				PageID        string         `json:"pageId"`
				PageName      string         `json:"pageName"`
				LinkedTo      string         `json:"linkedTo"`
				PreviewWidths []int          `json:"previewWidths"`
				HTML          string         `json:"html"`
				Lint          *bool          `json:"lint"`
			}
			known := []string{"name", "width", "height", "x", "y", "styles", "pageId", "pageName", "linkedTo", "previewWidths", "html", "lint"}
			if err := decodeStrictArgs(req.Params.Arguments, known, &in); err != nil {
				return errResult(err)
			}
			hasPageID := rawPresent(req.Params.Arguments, "pageId")
			hasPageName := rawPresent(req.Params.Arguments, "pageName")
			if hasPageID && hasPageName {
				return errMsgResult("Pass either pageId or pageName, not both")
			}
			if hasPageName && strings.TrimSpace(in.PageName) == "" {
				return errMsgResult("pageName cannot be empty")
			}
			if rawPresent(req.Params.Arguments, "html") && strings.TrimSpace(in.HTML) == "" {
				return errMsgResult("html cannot be empty")
			}
			if strings.TrimSpace(in.HTML) != "" && strings.TrimSpace(in.LinkedTo) != "" {
				return errMsgResult("html cannot be combined with linkedTo (linked artboards share their source tree)")
			}
			if rawPresent(req.Params.Arguments, "lint") && strings.TrimSpace(in.HTML) == "" {
				return errMsgResult("lint requires html")
			}
			for _, pw := range in.PreviewWidths {
				if pw < 200 || pw > 4096 {
					return errMsgResult("previewWidths values must be between 200 and 4096")
				}
			}

			pageID := in.PageID
			if trimmedName := strings.TrimSpace(in.PageName); trimmedName != "" {
				var matchedID string
				if doc := a.PublishedState(); doc != nil {
					for _, pid := range doc.Pages {
						if p := doc.Nodes[pid]; p != nil && strings.EqualFold(p.Name, trimmedName) {
							matchedID = pid
							break
						}
					}
				}
				if matchedID != "" {
					p, err := a.SwitchPage(ctx, matchedID, "mcp")
					if err != nil {
						return errResult(err)
					}
					pageID = p.ID
				} else {
					p, err := a.CreatePage(ctx, trimmedName, "mcp")
					if err != nil {
						return errResult(err)
					}
					pageID = p.ID
				}
			}

			node, abWarnings, err := a.CreateArtboardWithWarnings(ctx, app.CreateArtboardOpts{
				Name:          in.Name,
				Width:         in.Width,
				Height:        in.Height,
				X:             in.X,
				Y:             in.Y,
				Styles:        in.Styles,
				StyleOrder:    types.ExtractNestedObjectKeys(req.Params.Arguments, "styles"),
				PageID:        pageID,
				LinkedTo:      in.LinkedTo,
				PreviewWidths: in.PreviewWidths,
			}, "mcp")
			if err != nil {
				return errResult(err)
			}

			if strings.TrimSpace(in.HTML) != "" {
				res, err := a.WriteHTML(ctx, app.WriteHTMLOpts{
					HTML:     in.HTML,
					ParentID: node.ID,
					Mode:     "insert-children",
					Lint:     in.Lint,
				}, "mcp")
				if err != nil {
					_, _ = a.DeleteNodes(ctx, []string{node.ID}, "mcp")
					return errResult(err)
				}
				a.Presence.ClearPending(ctx)
				touchIDs := make([]string, 0, 1+len(res.Created))
				touchIDs = append(touchIDs, node.ID)
				for _, c := range res.Created {
					touchIDs = append(touchIDs, c.ID)
				}
				a.Presence.Touch(ctx, touchIDs, "create_artboard", node.Name)
				sum := SummaryOf(a.PublishedState(), node.ID)
				if sum == nil {
					return textResult(map[string]any{"error": "Node not found", "id": node.ID})
				}
				out := summaryToMap(sum)
				for _, w := range abWarnings {
					appendWarning(out, w)
				}
				for _, w := range res.Warnings {
					appendWarning(out, w)
				}
				if res.Layers > bigWriteLayers {
					appendWarning(out, fmt.Sprintf("This call created %d layers. Build screens one section per write_html call (about 10–40 layers: a nav, a hero, a card grid) back to back: smaller pieces show up sooner and are easier to get right.", res.Layers))
				}
				if node.ParentID != nil && *node.ParentID != "" {
					out["pageId"] = *node.ParentID
				}
				out["layers"] = res.Layers
				for k, v := range CapSlice(res.Created, "created") {
					out[k] = v
				}
				attachPageNotice(ctx, a, node.ID, out)
				return writeResult(a, out)
			}

			a.Presence.Touch(ctx, []string{node.ID}, "create_artboard", node.Name)
			sum := SummaryOf(a.PublishedState(), node.ID)
			if sum == nil {
				return textResult(map[string]any{"error": "Node not found", "id": node.ID})
			}
			out := summaryToMap(sum)
			if node.ParentID != nil && *node.ParentID != "" {
				out["pageId"] = *node.ParentID
			}
			for _, w := range abWarnings {
				appendWarning(out, w)
			}
			attachPageNotice(ctx, a, node.ID, out)
			return writeResult(a, out)
		},
	)

	// update_styles
	styleUpdateItemSchema := objSchema(map[string]any{
		"nodeIds": idsProp(""),
		"styles":  styleMapProp(""),
	}, "nodeIds", "styles")
	registerTool(srv, "update_styles",
		`Batch style changes in one undo step: [{ nodeIds: [...], styles: { camelCase: value | null } }]. Put every style change you have in one call. Takes camelCase keys (`+"`fontSize`"+`); inspect_nodes with include: ["computedStyles"] returns kebab-case — copy-pasting its output into styles is a silent no-op until you rename. For "every layer matching a filter" (e.g. class X, or under nodeId Y) prefer manage_nodes({ action: "update_matching" }) — it saves a find_nodes round-trip.`,
		objSchema(map[string]any{
			"updates": arrProp(styleUpdateItemSchema, intPtr(1), nil, ""),
			"lint":    boolProp("Design system lint hints for un-tokenized spacing, radii, font sizes and colors (default: true)"),
		}, "updates"),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Updates []json.RawMessage `json:"updates"`
				Lint    *bool             `json:"lint"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, []string{"updates", "lint"}, &in); err != nil {
				return errResult(err)
			}
			if len(in.Updates) == 0 {
				return errMsgResult("updates must have at least 1 entry")
			}
			if err := validateStrictRawObjects(in.Updates, []string{"nodeIds", "styles"}); err != nil {
				return errResult(err)
			}
			items := make([]app.StyleUpdateItem, len(in.Updates))
			for i, raw := range in.Updates {
				var item struct {
					NodeIDs []string       `json:"nodeIds"`
					Styles  map[string]any `json:"styles"`
				}
				if err := json.Unmarshal(raw, &item); err != nil {
					return errResult(err)
				}
				if len(item.NodeIDs) == 0 {
					return errMsgResult("each update requires nodeIds with at least 1 id")
				}
				if item.Styles == nil {
					return errMsgResult("each update requires styles")
				}
				items[i] = app.StyleUpdateItem{
					NodeIDs:    item.NodeIDs,
					Styles:     item.Styles,
					StyleOrder: types.ExtractNestedObjectKeys(raw, "styles"),
				}
			}
			lint := true
			if in.Lint != nil {
				lint = *in.Lint
			}
			touched, hints, err := a.UpdateStyles(ctx, items, lint, "mcp")
			if err != nil {
				return errResult(err)
			}
			out := map[string]any{"updated": len(touched)}
			if len(hints) > 0 {
				out["hints"] = hints
			}
			if len(touched) > 0 {
				attachPageNotice(ctx, a, touched[0], out)
			}
			return writeResult(a, out)
		},
	)

	// update_node
	nodePatchSchemaProps := map[string]any{
		"name":            strProp(""),
		"tag":             strProp(""),
		"text":            strProp(""),
		"classes":         classesProp(""),
		"addClasses":      classesProp("Append shared classes without replacing existing ones"),
		"removeClasses":   arrProp(strProp(""), nil, intPtr(12), "Remove shared classes from the layer"),
		"styles":          styleMapProp(""),
		"replaceStyles":   boolProp(""),
		"attrs":           nullableStrMapProp(""),
		"detachComponent": boolProp("Detach this layer's component instance link so master updates no longer affect it"),
	}
	updateNodeKnown := []string{"nodeId", "name", "tag", "text", "classes", "addClasses", "removeClasses", "styles", "replaceStyles", "attrs", "detachComponent", "updates"}
	updateNodePatchKnown := []string{"name", "tag", "text", "classes", "addClasses", "removeClasses", "styles", "replaceStyles", "attrs", "detachComponent"}
	updateItemSchemaProps := map[string]any{"nodeId": strProp("")}
	maps.Copy(updateItemSchemaProps, nodePatchSchemaProps)
	updateNodeSchemaProps := map[string]any{"nodeId": strProp("")}
	maps.Copy(updateNodeSchemaProps, nodePatchSchemaProps)
	updateNodeSchemaProps["updates"] = arrProp(objSchema(updateItemSchemaProps, "nodeId"), intPtr(1), nil, "Batch multiple node updates in one undo step")
	registerTool(srv, "update_node",
		"Patch one layer (nodeId, ...) or many layers in one undo step (updates: [{ nodeId, ... }]). Supports name, tag, text, classes, addClasses, removeClasses, styles (merged unless replaceStyles), attrs, detachComponent.",
		objSchema(updateNodeSchemaProps),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				NodeID  *string           `json:"nodeId"`
				Updates []json.RawMessage `json:"updates"`
			}
			if err := decodeStrictArgs(req.Params.Arguments, updateNodeKnown, &in); err != nil {
				return errResult(err)
			}
			if rawPresent(req.Params.Arguments, "updates") && rawPresent(req.Params.Arguments, "nodeId") {
				return errMsgResult("Pass either nodeId or updates, not both")
			}
			if rawPresent(req.Params.Arguments, "updates") {
				if len(in.Updates) == 0 {
					return errMsgResult("updates must have at least 1 entry")
				}
				updateItemKnown := append([]string{"nodeId"}, updateNodePatchKnown...)
				if err := validateStrictRawObjects(in.Updates, updateItemKnown); err != nil {
					return errResult(err)
				}
				items := make([]app.NodeBatchUpdateItem, len(in.Updates))
				for i, raw := range in.Updates {
					var m map[string]any
					if err := json.Unmarshal(raw, &m); err != nil {
						return errResult(err)
					}
					nid, _ := m["nodeId"].(string)
					if nid == "" {
						return errMsgResult("each update requires nodeId")
					}
					delete(m, "nodeId")
					if err := validatePatchClassBounds(m); err != nil {
						return errResult(err)
					}
					items[i] = app.NodeBatchUpdateItem{
						NodeID:     nid,
						Patch:      m,
						StyleOrder: types.ExtractNestedObjectKeys(raw, "styles"),
						AttrOrder:  types.ExtractNestedObjectKeys(raw, "attrs"),
					}
				}
				updated, hints, err := a.UpdateNodeBatch(ctx, items, "mcp")
				if err != nil {
					return errResult(err)
				}
				doc := a.PublishedState()
				sums := make([]*LayerSummary, 0, len(updated))
				for _, u := range updated {
					if sum := SummaryOf(doc, u.ID); sum != nil {
						sums = append(sums, sum)
					}
				}
				out := map[string]any{"updated": len(updated), "nodes": sums}
				if len(hints) > 0 {
					out["hints"] = hints
				}
				if len(updated) > 0 {
					attachPageNotice(ctx, a, updated[0].ID, out)
				}
				return writeResult(a, out)
			}

			if in.NodeID == nil || *in.NodeID == "" {
				if in.NodeID == nil {
					return errMsgResult("Provide nodeId or updates")
				}
			}
			var rawObj map[string]any
			if req.Params.Arguments != nil {
				_ = json.Unmarshal(req.Params.Arguments, &rawObj)
			}
			patch := map[string]any{}
			for _, k := range updateNodePatchKnown {
				if v, ok := rawObj[k]; ok && v != nil {
					patch[k] = v
				}
			}
			if len(patch) == 0 {
				return errMsgResult("Nothing to update: pass name, tag, text, classes, addClasses, removeClasses, styles, attrs or detachComponent")
			}
			if err := validatePatchClassBounds(patch); err != nil {
				return errResult(err)
			}
			targetName, _ := patch["name"].(string)
			if targetName == "" {
				if doc := a.PublishedState(); doc != nil && doc.Nodes[*in.NodeID] != nil {
					targetName = doc.Nodes[*in.NodeID].Name
				}
			}
			styleOrder := types.ExtractNestedObjectKeys(req.Params.Arguments, "styles")
			attrOrder := types.ExtractNestedObjectKeys(req.Params.Arguments, "attrs")
			n, err := a.UpdateNode(ctx, *in.NodeID, patch, "mcp", &app.UpdateNodeOpts{
				StyleOrder: styleOrder,
				AttrOrder:  attrOrder,
				Meta: &history.EditMeta{
					Tool:    app.UpdateToolName(patch),
					Target:  targetName,
					NodeIDs: []string{*in.NodeID},
				},
			})
			if err != nil {
				return errResult(err)
			}
			detail := n.Name
			if st, ok := patch["styles"].(map[string]any); ok && len(st) > 0 {
				ks := types.OrderedAnyKeys(st, styleOrder)
				if len(ks) > 2 {
					ks = ks[:2]
				}
				detail = strings.Join(ks, ", ")
			}
			a.Presence.Touch(ctx, []string{*in.NodeID}, "update_node", detail)
			sum := SummaryOf(a.PublishedState(), *in.NodeID)
			if sum == nil {
				return textResult(map[string]any{"error": "Node not found", "id": *in.NodeID})
			}
			out := summaryToMap(sum)
			attachPageNotice(ctx, a, *in.NodeID, out)
			return writeResult(a, out)
		},
	)

	// manage_nodes (create | duplicate | delete | move | update_matching | align)
	manageNodesByAction := map[string][]string{
		"create":          {"parentId", "name", "tag", "text", "classes", "styles", "attrs", "index"},
		"duplicate":       {"nodeIds"},
		"delete":          {"nodeIds"},
		"move":            {"nodeIds", "parentId", "index"},
		"update_matching": {"artboardIds", "pageId", "query", "tag", "hasClass", "classes", "addClasses", "removeClasses", "styles", "replaceStyles", "attrs"},
		"align":           {"nodeIds", "align", "to"},
	}
	manageNodesKnown := []string{
		"action", "parentId", "name", "tag", "text", "classes", "addClasses", "removeClasses",
		"styles", "replaceStyles", "attrs", "index", "nodeIds", "artboardIds", "pageId", "query", "hasClass", "align", "to",
	}
	registerTool(srv, "manage_nodes",
		`Layer tree and bulk operations in one undo step. action: "create" (single layer into parentId — prefer write_html for subtrees), "duplicate" (clone nodeIds next to originals), "delete" (delete nodeIds with descendants; use pages to delete a page), "move" (reparent nodeIds into parentId at optional index), "update_matching" (bulk patch every layer matching artboardIds/pageId/query/tag/hasClass), or "align" (align/distribute/tidy position-absolute siblings or artboards: align="left"|"center"|"right"|"top"|"middle"|"bottom"|"distribute-h"|"distribute-v"|"tidy", to="selection"|"parent").`,
		objSchema(map[string]any{
			"action":        enumProp([]string{"create", "duplicate", "delete", "move", "update_matching", "align"}, "Operation to perform"),
			"nodeIds":       idsProp("duplicate/delete/move/align: layer or artboard ids"),
			"parentId":      strProp("create/move: destination parent layer or artboard id"),
			"index":         intProp(nil, nil, "create/move: sibling index (default: end)"),
			"name":          strProp("create: layer name"),
			"tag":           strProp("create: HTML tag; update_matching: tag filter"),
			"text":          strProp("create: text content"),
			"classes":       classesProp("create/update_matching: replace shared classes"),
			"addClasses":    classesProp("update_matching: append shared classes"),
			"removeClasses": arrProp(strProp(""), nil, intPtr(12), "update_matching: remove shared classes"),
			"styles":        styleMapProp("create/update_matching: inline camelCase CSS"),
			"replaceStyles": boolProp("update_matching: replace existing inline styles instead of merging"),
			"attrs":         nullableStrMapProp("create/update_matching: HTML attributes (null removes)"),
			"artboardIds":   idsProp("update_matching: limit to these artboard ids"),
			"pageId":        strProp("update_matching: limit to this page id"),
			"query":         strProp("update_matching: name/text substring filter"),
			"hasClass":      strProp("update_matching: exact shared class filter"),
			"align":         enumProp(alignActions, `align: "left" | "center" | "right" | "top" | "middle" | "bottom" | "distribute-h" | "distribute-v" | "tidy"`),
			"to":            enumProp([]string{"selection", "parent"}, `align: "selection" (default for 2+) or "parent"`),
		}, "action"),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action        string         `json:"action"`
				ParentID      *string        `json:"parentId"`
				Name          string         `json:"name"`
				Tag           string         `json:"tag"`
				Text          string         `json:"text"`
				Classes       []string       `json:"classes"`
				AddClasses    []string       `json:"addClasses"`
				RemoveClasses []string       `json:"removeClasses"`
				Styles        map[string]any `json:"styles"`
				ReplaceStyles bool           `json:"replaceStyles"`
				Attrs         map[string]any `json:"attrs"`
				Index         *int           `json:"index"`
				NodeIDs       []string       `json:"nodeIds"`
				ArtboardIDs   []string       `json:"artboardIds"`
				PageID        string         `json:"pageId"`
				Query         string         `json:"query"`
				HasClass      string         `json:"hasClass"`
				Align         string         `json:"align"`
				To            string         `json:"to"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, manageNodesKnown, "action", manageNodesByAction, nil, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "create":
				if in.ParentID == nil || *in.ParentID == "" {
					return errMsgResult("parentId is required")
				}
				if len(in.Classes) > 12 {
					return errMsgResult("classes may have at most 12 entries")
				}
				var attrsAny map[string]any
				if in.Attrs != nil {
					attrsAny = make(map[string]any, len(in.Attrs))
					for k, v := range in.Attrs {
						if s, ok := v.(string); ok {
							attrsAny[k] = s
						} else if v != nil {
							return errMsgResult(fmt.Sprintf("attrs[%q] must be a string", k))
						}
					}
				}
				n, err := a.CreateNode(ctx, app.CreateNodeInput{
					ParentID:   *in.ParentID,
					Name:       in.Name,
					Tag:        in.Tag,
					Text:       in.Text,
					HasText:    rawPresent(req.Params.Arguments, "text"),
					Classes:    in.Classes,
					HasClass:   rawPresent(req.Params.Arguments, "classes"),
					Styles:     in.Styles,
					StyleOrder: types.ExtractNestedObjectKeys(req.Params.Arguments, "styles"),
					Attrs:      attrsAny,
					AttrOrder:  types.ExtractNestedObjectKeys(req.Params.Arguments, "attrs"),
					Index:      in.Index,
				}, "mcp", nil)
				if err != nil {
					return errResult(err)
				}
				a.Presence.Touch(ctx, []string{n.ID}, "create_node", n.Name)
				var hints []string
				if len(in.Styles) > 0 {
					props := make(map[string]struct{}, len(in.Styles))
					for k := range in.Styles {
						props[k] = struct{}{}
					}
					hints = a.DesignSystem.RootCssHints([]string{n.ID}, a.PublishedState(), designtokens.LintOptions{Props: props})
				}
				sum := SummaryOf(a.PublishedState(), n.ID)
				if sum == nil {
					return textResult(map[string]any{"error": "Node not found", "id": n.ID})
				}
				m := summaryToMap(sum)
				if len(hints) > 0 {
					m["hints"] = hints
				}
				attachPageNotice(ctx, a, n.ID, m)
				return writeResult(a, m)

			case "duplicate":
				if len(in.NodeIDs) == 0 {
					return errMsgResult("nodeIds must have at least 1 id")
				}
				created, err := a.DuplicateNodes(ctx, in.NodeIDs, "mcp")
				if err != nil {
					return errResult(err)
				}
				doc := a.PublishedState()
				sums := make([]*LayerSummary, 0, len(created))
				for _, c := range created {
					if sum := SummaryOf(doc, c.ID); sum != nil {
						sums = append(sums, sum)
					}
				}
				return writeResult(a, map[string]any{"nodes": sums, "count": len(sums)})

			case "delete":
				if len(in.NodeIDs) == 0 {
					return errMsgResult("nodeIds must have at least 1 id")
				}
				deleted, err := a.DeleteNodes(ctx, in.NodeIDs, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, map[string]any{"deleted": len(deleted)})

			case "move":
				if len(in.NodeIDs) == 0 {
					return errMsgResult("nodeIds must have at least 1 id")
				}
				if in.ParentID == nil || *in.ParentID == "" {
					return errMsgResult("parentId is required")
				}
				moved, err := a.MoveNodes(ctx, in.NodeIDs, *in.ParentID, in.Index, "mcp")
				if err != nil {
					return errResult(err)
				}
				out := map[string]any{"moved": moved, "parentId": *in.ParentID}
				attachPageNotice(ctx, a, *in.ParentID, out)
				return writeResult(a, out)

			case "update_matching":
				if rawPresent(req.Params.Arguments, "artboardIds") && len(in.ArtboardIDs) == 0 {
					return errMsgResult("artboardIds must have at least 1 id")
				}
				if len(in.Classes) > 12 || len(in.AddClasses) > 12 || len(in.RemoveClasses) > 12 {
					return errMsgResult("classes/addClasses/removeClasses may have at most 12 entries")
				}
				res, err := a.UpdateNodesMatching(ctx, app.UpdateNodesMatchingOpts{
					ArtboardIDs:   in.ArtboardIDs,
					PageID:        in.PageID,
					Query:         in.Query,
					Tag:           in.Tag,
					HasClass:      in.HasClass,
					Classes:       in.Classes,
					HasClasses:    rawPresent(req.Params.Arguments, "classes"),
					AddClasses:    in.AddClasses,
					RemoveClasses: in.RemoveClasses,
					Styles:        in.Styles,
					StyleOrder:    types.ExtractNestedObjectKeys(req.Params.Arguments, "styles"),
					ReplaceStyles: in.ReplaceStyles,
					Attrs:         in.Attrs,
					AttrOrder:     types.ExtractNestedObjectKeys(req.Params.Arguments, "attrs"),
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				if len(res.NodeIDs) > 0 {
					a.Presence.Touch(ctx, res.NodeIDs, "update_nodes_matching", fmt.Sprintf("%d layers", res.Updated))
				}
				out := map[string]any{
					"matched": res.Matched,
					"updated": res.Updated,
				}
				for k, v := range CapSlice(res.NodeIDs, "nodeIds") {
					out[k] = v
				}
				if len(in.Styles) > 0 && len(res.NodeIDs) > 0 {
					props := make(map[string]struct{}, len(in.Styles))
					for k := range in.Styles {
						props[k] = struct{}{}
					}
					if hints := a.DesignSystem.RootCssHints(res.NodeIDs, a.PublishedState(), designtokens.LintOptions{Props: props}); len(hints) > 0 {
						out["hints"] = hints
					}
				}
				if len(res.NodeIDs) > 0 {
					attachPageNotice(ctx, a, res.NodeIDs[0], out)
				}
				return writeResult(a, out)

			case "align":
				if len(in.NodeIDs) == 0 {
					return errMsgResult("nodeIds must have at least 1 id")
				}
				if in.Align == "" {
					return errMsgResult("align is required for action=\"align\"")
				}
				if err := checkEnum("align", in.Align, alignActions...); err != nil {
					return errResult(err)
				}
				if err := checkEnum("to", in.To, "selection", "parent"); err != nil {
					return errResult(err)
				}
				n, err := runAlign(ctx, a, in.NodeIDs, in.Align, in.To)
				if err != nil {
					return errResult(err)
				}
				if n == 0 {
					return writeNullHistory(map[string]any{"moved": 0, "note": "Already aligned"})
				}
				return writeResult(a, map[string]any{"moved": n})
			}
			return errMsgResult("Unhandled action")
		},
	)

	// components (list | create | instantiate | update | delete)
	overrideSlotObjSchema := objSchema(map[string]any{
		"name":    strProp(""),
		"tag":     strProp(""),
		"text":    strProp(""),
		"classes": classesProp(""),
		"styles":  styleMapProp(""),
		"attrs":   nullableStrMapProp(""),
	})
	compPatchKnown := []string{"name", "tag", "text", "classes", "addClasses", "removeClasses", "styles", "replaceStyles", "attrs"}
	compPatchSchema := objSchema(map[string]any{
		"name":          strProp(""),
		"tag":           strProp(""),
		"text":          strProp(""),
		"classes":       classesProp(""),
		"addClasses":    classesProp(""),
		"removeClasses": classesProp(""),
		"styles":        styleMapProp(""),
		"replaceStyles": boolProp(""),
		"attrs":         nullableStrMapProp(""),
	})
	componentsByAction := map[string][]string{
		"list":        {},
		"create":      {"name", "nodeId", "html", "linkSource", "overwrite"},
		"instantiate": {"component", "parentId", "index", "name", "overrides"},
		"update":      {"component", "html", "slot", "patch", "patches", "appendHtml", "removeSlot", "verbose"},
		"delete":      {"component", "detach"},
	}
	componentsKnown := []string{
		"action", "name", "nodeId", "html", "linkSource", "overwrite",
		"component", "parentId", "index", "overrides",
		"slot", "patch", "patches", "appendHtml", "removeSlot", "verbose", "detach",
	}

	registerTool(srv, "components",
		`Manage reusable components in the open project. action: "list" (default with no args), "create" (from nodeId or single-root html with data-slot="..."), "instantiate" (place linked instance into parentId with optional overrides), "update" (master html / slot+patch / patches / appendHtml / removeSlot, propagating to all instances), or "delete" (detaches existing instances unless detach: false).`,
		objSchema(map[string]any{
			"action":     enumProp([]string{"list", "create", "instantiate", "update", "delete"}, "Action: list (default with no args) | create | instantiate | update | delete"),
			"name":       strProp(`create: component identifier (e.g. "nf-card"); instantiate: optional instance layer name`),
			"nodeId":     strProp("create: existing layer subtree id"),
			"html":       strProp("create/update: single-root HTML markup"),
			"linkSource": boolProp("create with nodeId: turn source subtree into first linked instance (default true)"),
			"overwrite":  boolProp("create: overwrite existing component with same name"),
			"component":  strProp("instantiate/update/delete: component id or name"),
			"parentId":   strProp("instantiate: parent id (default: current page)"),
			"index":      intProp(nil, nil, "instantiate: child index"),
			"overrides": map[string]any{
				"type": "object",
				"additionalProperties": map[string]any{
					"oneOf": []any{
						map[string]any{"type": "string"},
						overrideSlotObjSchema,
					},
				},
				"description": "instantiate: slot overrides by data-slot, key, or layer name",
			},
			"slot": strProp(`update: target slot, key, or layer name in master (default: "root")`),
			"patch": func() map[string]any {
				m := maps.Clone(compPatchSchema)
				m["description"] = "update: changes for the layer named by slot"
				return m
			}(),
			"patches": arrProp(objSchema(map[string]any{
				"slot":  strProp(`Slot, key, or layer name to patch (default: "root")`),
				"patch": compPatchSchema,
			}, "patch"), intPtr(1), nil, "update: batch multiple { slot, patch } items in one call"),
			"appendHtml": objSchema(map[string]any{
				"html":       minStrProp(1, ""),
				"parentSlot": strProp(""),
				"index":      intProp(nil, nil, ""),
			}, "html"),
			"removeSlot": strProp("update: slot key/name to remove"),
			"verbose":    boolProp("update: include full slots list in response (off by default)"),
			"detach":     boolProp("delete: keep existing instances detached on canvas (default true)"),
		}),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action     string                     `json:"action"`
				Name       *string                    `json:"name"`
				NodeID     string                     `json:"nodeId"`
				HTML       *string                    `json:"html"`
				LinkSource *bool                      `json:"linkSource"`
				Overwrite  bool                       `json:"overwrite"`
				Component  *string                    `json:"component"`
				ParentID   string                     `json:"parentId"`
				Index      *int                       `json:"index"`
				Overrides  map[string]json.RawMessage `json:"overrides"`
				Slot       string                     `json:"slot"`
				Patch      json.RawMessage            `json:"patch"`
				Patches    []json.RawMessage          `json:"patches"`
				AppendHtml json.RawMessage            `json:"appendHtml"`
				RemoveSlot string                     `json:"removeSlot"`
				Verbose    bool                       `json:"verbose"`
				Detach     *bool                      `json:"detach"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, componentsKnown, "action", componentsByAction, func(m map[string]any) (string, error) {
				if len(m) == 0 {
					return "list", nil
				}
				return "", fmt.Errorf("action is required when passing arguments (expected: list, create, instantiate, update, delete)")
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				return textResult(map[string]any{"components": a.Components.List(a.PublishedState())})

			case "create":
				if in.Name == nil || len(*in.Name) == 0 {
					return errMsgResult("name is required and cannot be empty")
				}
				htmlStr := ""
				if in.HTML != nil {
					htmlStr = *in.HTML
				}
				res, err := a.CreateComponent(ctx, components.CreateOptions{
					Name:       *in.Name,
					NodeID:     in.NodeID,
					HTML:       htmlStr,
					LinkSource: in.LinkSource,
					Overwrite:  in.Overwrite,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				if in.NodeID != "" {
					a.Presence.Touch(ctx, []string{in.NodeID}, "create_component", res.ID)
				}
				return writeResult(a, res)

			case "instantiate":
				if in.Component == nil || len(*in.Component) == 0 {
					return errMsgResult("component is required and cannot be empty")
				}
				overrideKnown := []string{"name", "tag", "text", "classes", "styles", "attrs"}
				var overrides components.Overrides
				if len(in.Overrides) > 0 {
					overrides = make(components.Overrides, len(in.Overrides))
					for slotKey, raw := range in.Overrides {
						var s string
						if err := json.Unmarshal(raw, &s); err == nil {
							overrides[slotKey] = s
							continue
						}
						if err := validateStrictRawObject(raw, overrideKnown); err != nil {
							return errResult(err)
						}
						var obj map[string]any
						if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
							return errMsgResult(fmt.Sprintf("overrides[%q] must be a string or slot override object", slotKey))
						}
						if err := validatePatchClassBounds(obj); err != nil {
							return errResult(err)
						}
						if styleOrder := types.ExtractNestedObjectKeys(raw, "styles"); len(styleOrder) > 0 {
							obj["__styleOrder"] = styleOrder
						}
						if attrOrder := types.ExtractNestedObjectKeys(raw, "attrs"); len(attrOrder) > 0 {
							obj["__attrOrder"] = attrOrder
						}
						overrides[slotKey] = obj
					}
				}
				instName := ""
				if in.Name != nil {
					instName = *in.Name
				}
				res, err := a.InstantiateComponent(ctx, components.InstantiateOptions{
					Component: *in.Component,
					ParentID:  in.ParentID,
					Index:     in.Index,
					Name:      instName,
					Overrides: overrides,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				a.Presence.Touch(ctx, []string{res.ID}, "instantiate_component", res.Component)
				out := map[string]any{
					"id":        res.ID,
					"component": res.Component,
					"name":      res.Name,
					"parentId":  res.ParentID,
					"layers":    res.Layers,
				}
				if len(res.Warnings) > 0 {
					out["warnings"] = append([]string(nil), res.Warnings...)
				}
				attachPageNotice(ctx, a, res.ID, out)
				return writeResult(a, out)

			case "update":
				if in.Component == nil || len(*in.Component) == 0 {
					return errMsgResult("component is required and cannot be empty")
				}
				var patchMap map[string]any
				if rawPresent(req.Params.Arguments, "patch") {
					if err := validateStrictRawObject(in.Patch, compPatchKnown); err != nil {
						return errResult(err)
					}
					if err := json.Unmarshal(in.Patch, &patchMap); err != nil {
						return errResult(err)
					}
					if err := validatePatchClassBounds(patchMap); err != nil {
						return errResult(err)
					}
				}
				var patchesList []components.UpdatePatchItem
				if rawPresent(req.Params.Arguments, "patches") {
					if len(in.Patches) == 0 {
						return errMsgResult("patches must have at least 1 entry")
					}
					if err := validateStrictRawObjects(in.Patches, []string{"slot", "patch"}); err != nil {
						return errResult(err)
					}
					patchesList = make([]components.UpdatePatchItem, len(in.Patches))
					for i, raw := range in.Patches {
						var it struct {
							Slot  string          `json:"slot"`
							Patch json.RawMessage `json:"patch"`
						}
						if err := json.Unmarshal(raw, &it); err != nil {
							return errResult(err)
						}
						if len(strings.TrimSpace(string(it.Patch))) == 0 || strings.TrimSpace(string(it.Patch)) == "null" {
							return errMsgResult("each patches item requires patch")
						}
						if err := validateStrictRawObject(it.Patch, compPatchKnown); err != nil {
							return errResult(err)
						}
						var pm map[string]any
						if err := json.Unmarshal(it.Patch, &pm); err != nil || pm == nil {
							return errMsgResult("patches[].patch must be an object")
						}
						if err := validatePatchClassBounds(pm); err != nil {
							return errResult(err)
						}
						patchesList[i] = components.UpdatePatchItem{
							Slot:       it.Slot,
							Patch:      pm,
							StyleOrder: types.ExtractNestedObjectKeys(it.Patch, "styles"),
							AttrOrder:  types.ExtractNestedObjectKeys(it.Patch, "attrs"),
						}
					}
				}
				var appendSpec *components.AppendHtmlSpec
				if rawPresent(req.Params.Arguments, "appendHtml") {
					if err := validateStrictRawObject(in.AppendHtml, []string{"html", "parentSlot", "index"}); err != nil {
						return errResult(err)
					}
					var sp struct {
						HTML       *string `json:"html"`
						ParentSlot string  `json:"parentSlot"`
						Index      *int    `json:"index"`
					}
					if err := json.Unmarshal(in.AppendHtml, &sp); err != nil {
						return errResult(err)
					}
					if sp.HTML == nil || len(*sp.HTML) == 0 {
						return errMsgResult("appendHtml.html is required and cannot be empty")
					}
					appendSpec = &components.AppendHtmlSpec{
						HTML:       *sp.HTML,
						ParentSlot: sp.ParentSlot,
						Index:      sp.Index,
					}
				}
				res, err := a.UpdateComponent(ctx, components.UpdateOptions{
					Component:  *in.Component,
					HTML:       in.HTML,
					Slot:       in.Slot,
					Patch:      patchMap,
					StyleOrder: types.ExtractNestedObjectKeys(in.Patch, "styles"),
					AttrOrder:  types.ExtractNestedObjectKeys(in.Patch, "attrs"),
					Patches:    patchesList,
					AppendHtml: appendSpec,
					RemoveSlot: in.RemoveSlot,
					Verbose:    in.Verbose,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "delete":
				if in.Component == nil || len(*in.Component) == 0 {
					return errMsgResult("component is required and cannot be empty")
				}
				res, err := a.RemoveComponent(ctx, components.RemoveOptions{
					Component: *in.Component,
					Detach:    in.Detach,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// icons (list | register | delete)
	iconsByAction := map[string][]string{
		"list":     {},
		"register": {"icons", "name", "svg", "replace"},
		"delete":   {"name"},
	}
	iconsKnown := []string{"action", "icons", "name", "svg", "replace"}
	registerTool(srv, "icons",
		`Manage reusable SVG icons in the open project. action: "list" (default with no args), "register" (default when icons/svg/replace given; once registered, write_html can embed <icon name="..." /> without repeating inline SVG), or "delete" (requires action="delete" and name).`,
		objSchema(map[string]any{
			"action": enumProp([]string{"list", "register", "delete"}, "Action: list (default) | register | delete"),
			"icons": arrProp(objSchema(map[string]any{
				"name": minStrProp(1, ""),
				"svg":  minStrProp(1, ""),
			}, "name", "svg"), intPtr(1), nil, "register: batch list of { name, svg } icons"),
			"name":    strProp("register/delete: single icon name"),
			"svg":     strProp("register: single <svg>...</svg> markup"),
			"replace": boolProp("register: replace entire project icon registry instead of merging"),
		}),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action  string            `json:"action"`
				Icons   []json.RawMessage `json:"icons"`
				Name    *string           `json:"name"`
				SVG     string            `json:"svg"`
				Replace bool              `json:"replace"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, iconsKnown, "action", iconsByAction, func(m map[string]any) (string, error) {
				if _, ok := m["icons"]; ok {
					return "register", nil
				}
				if _, ok := m["svg"]; ok {
					return "register", nil
				}
				if _, ok := m["replace"]; ok {
					return "register", nil
				}
				if _, ok := m["name"]; ok {
					return "", fmt.Errorf(`action is required when passing name alone (expected "register" or "delete")`)
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				return textResult(map[string]any{"icons": a.DesignSystem.ListIcons(a.PublishedState())})

			case "register":
				var iconsList []designsystem.IconInput
				if rawPresent(req.Params.Arguments, "icons") {
					if len(in.Icons) == 0 {
						return errMsgResult("icons must have at least 1 entry when provided")
					}
					if err := validateStrictRawObjects(in.Icons, []string{"name", "svg"}); err != nil {
						return errResult(err)
					}
					iconsList = make([]designsystem.IconInput, len(in.Icons))
					for i, raw := range in.Icons {
						var ic struct {
							Name *string `json:"name"`
							SVG  *string `json:"svg"`
						}
						if err := json.Unmarshal(raw, &ic); err != nil {
							return errResult(err)
						}
						if ic.Name == nil || len(*ic.Name) == 0 || ic.SVG == nil || len(*ic.SVG) == 0 {
							return errMsgResult("each icon requires non-empty name and svg")
						}
						iconsList[i] = designsystem.IconInput{Name: *ic.Name, SVG: *ic.SVG}
					}
				}
				nameStr := ""
				if in.Name != nil {
					nameStr = *in.Name
				}
				res, err := a.RegisterIcons(ctx, designsystem.RegisterIconsOptions{
					Icons:   iconsList,
					Name:    nameStr,
					SVG:     in.SVG,
					Replace: in.Replace,
				}, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "delete":
				if in.Name == nil || len(*in.Name) == 0 {
					return errMsgResult("name is required and cannot be empty")
				}
				res, err := a.DeleteIcon(ctx, *in.Name, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)
			}
			return errMsgResult("Unhandled action")
		},
	)

}

func validatePatchClassBounds(m map[string]any) error {
	for _, key := range []string{"classes", "addClasses", "removeClasses"} {
		if arr, ok := m[key].([]any); ok && len(arr) > 12 {
			return fmt.Errorf("%s may have at most 12 entries", key)
		}
	}
	return nil
}
