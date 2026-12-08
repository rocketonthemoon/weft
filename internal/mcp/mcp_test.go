package mcp_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/comments"
	"github.com/rocketonthemoon/weft/internal/history"
	weftmcp "github.com/rocketonthemoon/weft/internal/mcp"
	"github.com/rocketonthemoon/weft/internal/presence"
)

var expectedTools = []string{
	"agent_session", "assets", "audit_artboard", "boolean_nodes", "checkpoints", "comments", "components", "create_artboard",
	"edit_path", "export", "find_nodes", "fonts", "get_basic_info", "get_guide", "get_screenshot", "get_tree_summary",
	"history", "icons", "illustration_create", "illustrations", "inspect_nodes", "manage_nodes", "pages", "projects",
	"root_css", "search_design_system", "update_node", "update_styles", "write_html",
}

func newTestApp(t *testing.T, opts ...func(*app.Config)) *app.App {
	t.Helper()
	cfg := app.Config{
		VerifySnapshots:   true,
		DataDir:           t.TempDir(),
		PersistThrottleMs: -1,
		TabMeasureMs:      -1,
		PublicURL:         "http://127.0.0.1:3000",
	}
	for _, fn := range opts {
		fn(&cfg)
	}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	if err := a.Start(context.Background()); err != nil {
		t.Fatalf("app.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = a.Shutdown(context.Background())
	})
	return a
}

func connectInMemory(t *testing.T, a *app.App) *sdkmcp.ClientSession {
	t.Helper()
	srv := weftmcp.NewServer(a)
	t1, t2 := sdkmcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	agentCtx := history.ContextWithMCP(ctx, &history.MCPStore{
		Agent: &history.AgentSession{ID: "agent-mem", Name: "TestAgent", Color: "#4c7dff"},
	})
	go func() {
		_ = srv.Run(agentCtx, t1)
	}()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callToolRaw(t *testing.T, cs *sdkmcp.ClientSession, name string, args any) (*sdkmcp.CallToolResult, string) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := cs.CallTool(context.Background(), &sdkmcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil {
		t.Fatalf("CallTool(%s) transport error: %v", name, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdkmcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return res, text.String()
}

func callToolJSON(t *testing.T, cs *sdkmcp.ClientSession, name string, args any) map[string]any {
	t.Helper()
	res, txt := callToolRaw(t, cs, name, args)
	if res.IsError {
		t.Fatalf("CallTool(%s) returned error: %s", name, txt)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(txt), &out); err != nil {
		t.Fatalf("CallTool(%s) non-JSON output %q: %v", name, txt, err)
	}
	return out
}

func callToolJSONArray(t *testing.T, cs *sdkmcp.ClientSession, name string, args any) []map[string]any {
	t.Helper()
	res, txt := callToolRaw(t, cs, name, args)
	if res.IsError {
		t.Fatalf("CallTool(%s) returned error: %s", name, txt)
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(txt), &out); err != nil {
		t.Fatalf("CallTool(%s) non-JSON array %q: %v", name, txt, err)
	}
	return out
}

func callToolErr(t *testing.T, cs *sdkmcp.ClientSession, name string, args any, substr string) {
	t.Helper()
	res, txt := callToolRaw(t, cs, name, args)
	if !res.IsError {
		t.Fatalf("CallTool(%s) succeeded (%s), expected error containing %q", name, txt, substr)
	}
	if substr != "" && !strings.Contains(txt, substr) {
		t.Fatalf("CallTool(%s) error %q does not contain %q", name, txt, substr)
	}
}

func TestToolsListMetadataAndStrictValidation(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	initRes := cs.InitializeResult()
	if initRes == nil || initRes.ServerInfo == nil || initRes.ServerInfo.Name != "weft" {
		t.Fatalf("unexpected serverInfo: %+v", initRes)
	}
	if !strings.Contains(initRes.Instructions, "weft") {
		t.Fatalf("expected non-empty instructions")
	}

	listRes, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	gotNames := make([]string, 0, len(listRes.Tools))
	byName := make(map[string]*sdkmcp.Tool, len(listRes.Tools))
	for _, tool := range listRes.Tools {
		gotNames = append(gotNames, tool.Name)
		byName[tool.Name] = tool
		if tool.Description == "" {
			t.Fatalf("tool %s missing description", tool.Name)
		}
		if tool.Annotations == nil {
			t.Fatalf("tool %s missing annotations", tool.Name)
		}
		schemaBytes, _ := json.Marshal(tool.InputSchema)
		var schemaMap map[string]any
		if err := json.Unmarshal(schemaBytes, &schemaMap); err != nil {
			t.Fatalf("tool %s invalid inputSchema: %v", tool.Name, err)
		}
		if schemaMap["type"] != "object" {
			t.Fatalf("tool %s schema type=%v, want object", tool.Name, schemaMap["type"])
		}
		var checkSchema func(path string, v any)
		checkSchema = func(path string, v any) {
			switch n := v.(type) {
			case map[string]any:
				if typ, has := n["type"]; has {
					if _, ok := typ.(string); !ok {
						t.Fatalf("tool %s %s has non-string type %T (%v)", tool.Name, path, typ, typ)
					}
				}
				if typStr, _ := n["type"].(string); typStr == "object" {
					if props, ok := n["properties"].(map[string]any); ok {
						for k, pv := range props {
							pm, ok := pv.(map[string]any)
							if !ok {
								t.Fatalf("tool %s %s.properties.%s is %T, want object", tool.Name, path, k, pv)
							}
							_, hasType := pm["type"]
							_, hasOneOf := pm["oneOf"]
							_, hasAnyOf := pm["anyOf"]
							if !hasType && !hasOneOf && !hasAnyOf {
								t.Fatalf("tool %s %s.properties.%s lacks type/oneOf/anyOf", tool.Name, path, k)
							}
						}
					}
				}
				for k, cv := range n {
					checkSchema(path+"."+k, cv)
				}
			case []any:
				for i, item := range n {
					checkSchema(path+"[]", item)
					_ = i
				}
			}
		}
		checkSchema("$", schemaMap)
	}
	slices.Sort(gotNames)
	if !reflect.DeepEqual(gotNames, expectedTools) {
		t.Fatalf("tool list mismatch:\ngot:  %v\nwant: %v", gotNames, expectedTools)
	}

	if !byName["get_basic_info"].Annotations.ReadOnlyHint {
		t.Fatalf("get_basic_info should be ReadOnlyHint=true")
	}
	if byName["manage_nodes"].Annotations.DestructiveHint == nil || !*byName["manage_nodes"].Annotations.DestructiveHint {
		t.Fatalf("manage_nodes should be DestructiveHint=true")
	}

	// Guide topics
	_, guideAll := callToolRaw(t, cs, "get_guide", nil)
	if !strings.Contains(guideAll, "write_html") {
		t.Fatalf("get_guide missing write_html content")
	}
	// The guide teaches building a screen section by section; "few-calls", the section's old name, still works.
	for _, topic := range []string{"sections", "few-calls"} {
		if _, sec := callToolRaw(t, cs, "get_guide", map[string]any{"topic": topic}); !strings.Contains(sec, "## Build section by section") {
			t.Fatalf("get_guide(%s) = %s", topic, sec)
		}
	}
	if strings.Contains(guideAll, "whole section or screen per") || strings.Contains(guideAll, "get_screenshot each section") {
		t.Fatalf("get_guide still tells agents to write whole screens per call")
	}
	_, guideTopic := callToolRaw(t, cs, "get_guide", map[string]any{"topic": "html-rules"})
	if !strings.Contains(guideTopic, "icons({ action:") {
		t.Fatalf("get_guide(html-rules) missing icons hint: %s", guideTopic)
	}

	// Strict validation + suggestions
	ab := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Main", "width": 400, "height": 400})
	abID := ab["id"].(string)

	callToolErr(t, cs, "update_node", map[string]any{"nodeId": abID, "style": map[string]any{"color": "red"}}, `Unknown argument "style" (did you mean "styles"?)`)
	callToolErr(t, cs, "update_styles", map[string]any{"updates": []map[string]any{{"nodeIds": []string{abID}, "styles": map[string]any{}, "lint": false}}}, `Unknown argument "lint"`)
	callToolErr(t, cs, "update_node", map[string]any{"nodeId": abID}, `Nothing to update`)
	callToolErr(t, cs, "update_node", map[string]any{"nodeId": abID, "updates": []map[string]any{{"nodeId": abID, "name": "X"}}}, `not both`)

	callToolJSON(t, cs, "components", map[string]any{
		"action": "create",
		"name":   "chip",
		"html":   `<div data-name="Chip"><span data-slot="label">Default</span></div>`,
	})
	callToolErr(t, cs, "components", map[string]any{"action": "update", "component": "chip"}, `Nothing to update`)
	callToolErr(t, cs, "components", map[string]any{
		"action":    "update",
		"component": "chip",
		"patch":     map[string]any{"label": map[string]any{"styles": map[string]any{"color": "red"}}},
	}, `Unknown argument "label"`)
	callToolErr(t, cs, "components", map[string]any{
		"action":     "update",
		"component":  "chip",
		"appendHtml": map[string]any{"slot": "label", "html": "<b>x</b>"},
	}, `Unknown argument "slot"`)
}

func TestDesignWriteComponentsIconsAndReadTools(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	// Artboard validation + creation
	for _, badW := range []any{-5, 0, "0px", 1e9} {
		callToolErr(t, cs, "create_artboard", map[string]any{"width": badW}, "between 1 and")
	}
	fluid := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Fluid", "width": "100%", "height": "fit-content"})
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "delete", "nodeIds": []any{fluid["id"]}})

	abA := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "A", "width": 400, "height": 400, "x": 0, "y": 0})
	abAID := abA["id"].(string)
	abB := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "B", "width": 400, "height": 400, "x": 480, "y": 0})
	abBID := abB["id"].(string)

	// Root CSS + Design Tokens (explicit actions & smart defaults)
	callToolErr(t, cs, "root_css", map[string]any{"css": `@import url(https://example.com/x.css);`}, `@import isn't supported`)
	rcUpd := callToolJSON(t, cs, "root_css", map[string]any{
		"css":     `:root { --brand: #4c7dff; } .card { background: var(--brand); padding: 12px; }`,
		"verbose": true,
	})
	if rcUpd["historyId"] == nil {
		t.Fatalf("expected non-null historyId")
	}
	rcSum := callToolJSON(t, cs, "root_css", map[string]any{"format": "names"})
	if len(rcSum["definedClasses"].([]any)) < 1 || rcSum["rulesCount"].(float64) < 1 {
		t.Fatalf("expected definedClasses and rulesCount >= 1, got %v", rcSum)
	}
	callToolErr(t, cs, "root_css", map[string]any{"action": "get", "css": ":root{}"}, `not valid for action="get"`)
	origProjID := a.Active().PublishedState().ID
	donor := callToolJSON(t, cs, "projects", map[string]any{"action": "create", "name": "Donor"})
	donorID := donor["id"].(string)
	callToolJSON(t, cs, "root_css", map[string]any{"action": "update", "css": `.pill { border-radius: 999px; }`})
	callToolJSON(t, cs, "projects", map[string]any{"action": "open", "projectId": origProjID})
	callToolJSON(t, cs, "root_css", map[string]any{
		"sourceProjectId": donorID,
		"mode":            "merge",
	})
	callToolJSON(t, cs, "projects", map[string]any{"action": "delete", "projectId": donorID})

	tokensRes := callToolJSON(t, cs, "root_css", map[string]any{"action": "export_tokens"})
	if tokensRes["brand"] == nil {
		t.Fatalf("expected brand token in export_tokens, got %v", tokensRes)
	}
	callToolJSON(t, cs, "root_css", map[string]any{
		"tokens": map[string]any{
			"color": map[string]any{
				"accent": map[string]any{"$type": "color", "$value": "#ff5500"},
			},
		},
	})

	// Icons
	reg := callToolJSON(t, cs, "icons", map[string]any{
		"icons": []map[string]any{
			{"name": "star", "svg": `<svg viewBox="0 0 24 24"><path d="M12 2L15 9H22L16 14L18 21L12 17L6 21L8 14L2 9H9Z"/></svg>`},
		},
	})
	if len(reg["registered"].([]any)) != 1 {
		t.Fatalf("expected 1 registered icon, got %v", reg)
	}
	iconsRes := callToolJSON(t, cs, "icons", nil)
	if len(iconsRes["icons"].([]any)) != 1 {
		t.Fatalf("expected 1 icon, got %v", iconsRes)
	}

	// Nodes, write_html, edge cases
	callToolErr(t, cs, "manage_nodes", map[string]any{"action": "create", "parentId": abAID, "tag": "img", "text": "x"}, "can't hold text")
	n := callToolJSON(t, cs, "manage_nodes", map[string]any{
		"action":   "create",
		"parentId": abAID,
		"name":     "Typo",
		"styles":   map[string]any{"width": "120", "colour": "red"},
	})
	nID := n["id"].(string)
	doc := a.Active().PublishedState()
	if doc.Nodes[nID].Styles["width"] != "120px" {
		t.Fatalf("expected width=120px, got %q", doc.Nodes[nID].Styles["width"])
	}
	if _, ok := n["hints"]; !ok {
		t.Fatalf("expected CSS typo hint in response: %v", n)
	}

	callToolJSON(t, cs, "update_styles", map[string]any{
		"updates": []map[string]any{{"nodeIds": []string{nID}, "styles": map[string]any{"color": "#ffffff"}}},
	})
	callToolJSON(t, cs, "update_node", map[string]any{
		"updates": []map[string]any{{"nodeId": nID, "name": "RenamedBox"}},
	})
	callToolJSON(t, cs, "update_node", map[string]any{"updates": []map[string]any{{"nodeId": nID, "text": "Hello"}}})
	callToolJSON(t, cs, "update_node", map[string]any{"updates": []map[string]any{{"nodeId": nID, "name": "BoxRenamed"}}})
	callToolJSON(t, cs, "manage_nodes", map[string]any{
		"action":      "update_matching",
		"artboardIds": []string{abAID},
		"styles":      map[string]any{"padding": "16px"},
	})

	callToolErr(t, cs, "manage_nodes", map[string]any{"action": "delete", "nodeIds": []string{nID, "nope"}}, "nothing was deleted")
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "delete", "nodeIds": []string{nID}})

	// start_section shows a placeholder for the next section only; the write_html that follows replaces it.
	callToolErr(t, cs, "agent_session", map[string]any{"action": "start_section", "parentId": "nope", "name": "Hero"}, "not found")
	callToolErr(t, cs, "agent_session", map[string]any{"action": "start_section", "parentId": abAID, "name": "  "}, "name is required")
	callToolErr(t, cs, "agent_session", map[string]any{"action": "start_section", "parentId": a.Active().StateSnapshot().Pages[0], "name": "Hero"}, "create_artboard first")
	lastStep := a.Active().LastHistoryID()
	ss := callToolJSON(t, cs, "agent_session", map[string]any{"parentId": abAID, "name": "Hero", "height": 420})
	if !strings.Contains(fmt.Sprint(ss["next"]), "write_html") {
		t.Fatalf("start_section result: %v", ss)
	}
	if p := a.Active().Presence.Payload().Pending; len(p) != 1 || p[0].Label != "Hero" || p[0].ParentID != abAID || p[0].Height != 420 {
		t.Fatalf("pending after start_section: %+v", p)
	}
	if now := a.Active().LastHistoryID(); (now == nil) != (lastStep == nil) || (now != nil && *now != *lastStep) {
		t.Fatalf("start_section must not add an undo step")
	}
	callToolJSON(t, cs, "write_html", map[string]any{"parentId": abAID, "html": `<section data-name="Hero"><h1>Hi</h1></section>`})
	if p := a.Active().Presence.Payload().Pending; len(p) != 0 {
		t.Fatalf("write_html should replace the placeholder: %+v", p)
	}

	// 120 children cap & pagination
	box := callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "create", "parentId": abAID, "name": "Box"})
	boxID := box["id"].(string)
	var sb strings.Builder
	for i := 0; i < 120; i++ {
		sb.WriteString("<span>r")
		sb.WriteString(jsonInt(i))
		sb.WriteString("</span>")
	}
	wh := callToolJSON(t, cs, "write_html", map[string]any{"parentId": boxID, "html": sb.String()})
	if len(wh["created"].([]any)) != 50 || wh["createdTotal"].(float64) != 120 {
		t.Fatalf("unexpected write_html capping: %v", wh)
	}
	// A write that big comes back asking the agent to work in sections; a section-sized one doesn't.
	if ws := fmt.Sprint(wh["warnings"]); !strings.Contains(ws, "created 120 layers") || !strings.Contains(ws, "one section per write_html") {
		t.Fatalf("big write_html should warn about sections: %v", wh["warnings"])
	}
	kids := callToolJSON(t, cs, "inspect_nodes", map[string]any{"nodeId": boxID, "include": []string{"children"}, "limit": 100})
	if kids["total"].(float64) != 120 || kids["nextOffset"].(float64) != 100 {
		t.Fatalf("unexpected inspect_nodes children page 1: %v", kids)
	}
	rest := callToolJSON(t, cs, "inspect_nodes", map[string]any{"nodeId": boxID, "include": []string{"children"}, "offset": 100})
	if len(rest["children"].([]any)) != 20 || rest["nextOffset"] != nil {
		t.Fatalf("unexpected inspect_nodes children page 2: %v", rest)
	}
	_, tree := callToolRaw(t, cs, "get_tree_summary", map[string]any{"nodeId": boxID})
	if !strings.Contains(tree, "more children of Box") {
		t.Fatalf("expected truncated tree summary, got: %s", tree)
	}
	small := callToolJSON(t, cs, "write_html", map[string]any{"parentId": boxID, "html": "<section><h2>Title</h2><p>Body</p></section>"})
	if strings.Contains(fmt.Sprint(small["warnings"]), "one section per write_html") {
		t.Fatalf("small write_html shouldn't warn: %v", small["warnings"])
	}
	found := callToolJSON(t, cs, "find_nodes", map[string]any{"query": "r1", "limit": 5})
	if found["more"] != true {
		t.Fatalf("expected find_nodes more=true")
	}

	// Move & duplicate
	kid := callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "create", "parentId": abAID, "name": "Kid"})
	callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "move", "nodeIds": []string{kid["id"].(string)}, "parentId": abBID})
	dupsRes := callToolJSON(t, cs, "manage_nodes", map[string]any{"action": "duplicate", "nodeIds": []string{abAID}})
	if dups := dupsRes["nodes"].([]any); len(dups) != 1 {
		t.Fatalf("expected 1 duplicated artboard, got %v", dupsRes)
	}

	// Components lifecycle
	comp := callToolJSON(t, cs, "components", map[string]any{
		"action": "create",
		"name":   "chip",
		"html":   `<div data-name="Chip" class="card"><span data-slot="label">Default</span></div>`,
	})
	if comp["name"] != "chip" {
		t.Fatalf("unexpected components create result: %v", comp)
	}
	inst := callToolJSON(t, cs, "components", map[string]any{
		"action":    "instantiate",
		"component": "chip",
		"parentId":  abBID,
		"overrides": map[string]any{"label": "Mine", "nope": "x"},
	})
	if inst["warnings"] == nil {
		t.Fatalf("expected missing slot warning, got %v", inst)
	}
	callToolJSON(t, cs, "components", map[string]any{
		"action":    "update",
		"component": "chip",
		"slot":      "root",
		"patch":     map[string]any{"styles": map[string]any{"padding": "6px"}},
	})
	compsRes := callToolJSON(t, cs, "components", nil)
	if comps := compsRes["components"].([]any); len(comps) != 1 {
		t.Fatalf("expected 1 component, got %v", compsRes)
	}

	// Computed styles synthetic fallback & JSX export & History inspection
	csOut := callToolJSON(t, cs, "inspect_nodes", map[string]any{
		"nodeIds":    []string{abAID},
		"include":    []string{"computedStyles"},
		"properties": []string{"backgroundColor", "width"},
	})
	abStyles := csOut[abAID].(map[string]any)
	if abStyles["source"] != "synthetic" {
		t.Fatalf("expected synthetic source, got %v", abStyles)
	}
	_, jsxCode := callToolRaw(t, cs, "export", map[string]any{"nodeId": abBID, "format": "jsx"})
	if !strings.Contains(jsxCode, "function ") && !strings.Contains(jsxCode, "const ") && !strings.Contains(jsxCode, "<") {
		t.Fatalf("unexpected JSX output: %s", jsxCode)
	}

	histRes := callToolJSON(t, cs, "history", map[string]any{"limit": 10})
	histList := histRes["steps"].([]any)
	if len(histList) == 0 {
		t.Fatalf("expected history entries")
	}
	firstHistID := histList[0].(map[string]any)["id"].(string)
	step := callToolJSON(t, cs, "history", map[string]any{"historyId": firstHistID})
	if step["id"] != firstHistID {
		t.Fatalf("expected step id %s, got %v", firstHistID, step["id"])
	}

	// Cleanup component & icon
	callToolJSON(t, cs, "components", map[string]any{"action": "delete", "component": "chip"})
	callToolJSON(t, cs, "icons", map[string]any{"action": "delete", "name": "star"})
	basic := callToolJSON(t, cs, "get_basic_info", map[string]any{"include": []string{"project", "fonts", "artboards", "openComments"}})
	if basic["project"] == nil {
		t.Fatalf("expected project metadata in get_basic_info")
	}
}

func TestArtboardAutoPlacementAndAttrOrderRoundTrip(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	ab1 := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "First", "width": 800, "height": 600})
	ab2 := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Second", "width": 400, "height": 600})
	ab1ID := ab1["id"].(string)
	ab2ID := ab2["id"].(string)
	if ab1["width"] != "800px" {
		t.Fatalf("expected ab1 width 800px, got %v", ab1["width"])
	}
	doc := a.Active().PublishedState()
	if got := doc.Nodes[ab1ID].Styles["left"]; got != "0px" {
		t.Fatalf("expected ab1 left=0px, got %q", got)
	}
	if got := doc.Nodes[ab2ID].Styles["left"]; got != "880px" {
		t.Fatalf("expected ab2 left=880px (auto-placed to right of 800px ab1), got %q", got)
	}

	rawArgs := json.RawMessage(`{"action":"create","parentId":` + string(mustJSON(ab1ID)) + `,"tag":"button","name":"Toggle","text":"Theme","attrs":{"type":"button","role":"switch","aria-pressed":"false"}}`)
	created := callToolJSON(t, cs, "manage_nodes", rawArgs)
	btnID := created["id"].(string)

	// Update preserving existing attribute order and appending aria-label
	updArgs := json.RawMessage(`{"nodeId":` + string(mustJSON(btnID)) + `,"attrs":{"aria-pressed":"true","aria-label":"Dark mode"}}`)
	callToolJSON(t, cs, "update_node", updArgs)

	htmlOut, err := a.Active().ExportCode("html", ab1ID)
	if err != nil {
		t.Fatalf("ExportCode html: %v", err)
	}
	pType := strings.Index(htmlOut, `type="button"`)
	pRole := strings.Index(htmlOut, `role="switch"`)
	pPressed := strings.Index(htmlOut, `aria-pressed="true"`)
	pAria := strings.Index(htmlOut, `aria-label="Dark mode"`)
	if pType < 0 || pRole < 0 || pPressed < 0 || pAria < 0 {
		t.Fatalf("missing expected attributes in HTML:\n%s", htmlOut)
	}
	if !(pType < pRole && pRole < pPressed && pPressed < pAria) {
		t.Fatalf("expected attribute order type < role < aria-pressed < aria-label in:\n%s", htmlOut)
	}
}

func TestWorkspacePagesProjectsCommentsCheckpointsAndUndo(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	// Pages
	p2 := callToolJSON(t, cs, "pages", map[string]any{"action": "create", "name": "Mobile"})
	p2ID := p2["id"].(string)
	callToolJSON(t, cs, "pages", map[string]any{"action": "update", "pageId": p2ID, "name": "Mobile 2"})
	callToolJSON(t, cs, "pages", map[string]any{"action": "switch", "pageId": p2ID})
	callToolJSON(t, cs, "pages", map[string]any{"action": "delete", "pageId": p2ID})

	// Projects
	proj := callToolJSON(t, cs, "projects", map[string]any{"action": "create", "name": "Alt Project"})
	projID := proj["id"].(string)
	projs := callToolJSON(t, cs, "projects", nil)["projects"].([]any)
	if len(projs) < 2 {
		t.Fatalf("expected >= 2 projects, got %d", len(projs))
	}
	callToolJSON(t, cs, "projects", map[string]any{"action": "rename", "projectId": projID, "name": "Alt Renamed"})
	dupProj := callToolJSON(t, cs, "projects", map[string]any{"action": "duplicate", "projectId": projID, "name": "Alt Copy"})
	callToolJSON(t, cs, "projects", map[string]any{"action": "open", "projectId": projID})
	callToolJSON(t, cs, "projects", map[string]any{"action": "delete", "projectId": dupProj["id"]})

	// Checkpoints & Git status
	callToolJSON(t, cs, "agent_session", map[string]any{"action": "set_title", "title": "Build hero"})
	cp := callToolJSON(t, cs, "checkpoints", map[string]any{"action": "save", "name": "v1"})
	cps := callToolJSON(t, cs, "checkpoints", nil)["checkpoints"].([]any)
	if len(cps) == 0 {
		t.Fatalf("expected checkpoints")
	}
	ab := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Temp"})
	abID := ab["id"].(string)
	callToolJSON(t, cs, "checkpoints", map[string]any{"action": "restore", "id": cp["id"]})
	if a.Active().PublishedState().Nodes[abID] != nil {
		t.Fatalf("expected Temp artboard gone after restoring v1")
	}
	gs := callToolJSON(t, cs, "checkpoints", map[string]any{"action": "git_status"})
	if _, ok := gs["branch"]; !ok {
		t.Fatalf("unexpected git_status response: %v", gs)
	}

	// Comments (visible vs hidden from agent)
	ab2 := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "Comments"})
	ab2ID := ab2["id"].(string)
	visible, err := a.Active().AddComment(comments.AddCommentOptions{NodeID: ab2ID, Text: "Fix contrast"})
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	hidden := false
	if _, err := a.Active().AddComment(comments.AddCommentOptions{NodeID: ab2ID, Text: "Secret", AgentsCanSee: &hidden}); err != nil {
		t.Fatalf("AddComment hidden: %v", err)
	}
	commentList := callToolJSON(t, cs, "comments", map[string]any{"nodeId": ab2ID})["comments"].([]any)
	if len(commentList) != 1 || commentList[0].(map[string]any)["id"] != visible.ID {
		t.Fatalf("unexpected comments: %v", commentList)
	}
	callToolJSON(t, cs, "comments", map[string]any{"action": "reply", "commentId": visible.ID, "text": "Fixed!"})

	// Selection & finish working
	setSel := callToolJSON(t, cs, "agent_session", map[string]any{"action": "select", "nodeIds": []string{ab2ID}, "zoom": false})
	if len(setSel["selected"].([]any)) != 1 {
		t.Fatalf("expected 1 selected node, got %v", setSel)
	}
	a.Active().Presence.SetUISelection([]string{ab2ID})
	sel := callToolJSON(t, cs, "inspect_nodes", nil)
	if len(sel["nodes"].([]any)) != 1 {
		t.Fatalf("expected 1 selected node in inspect_nodes selection, got %v", sel)
	}
	callToolJSON(t, cs, "agent_session", map[string]any{"action": "finish", "nodeIds": []string{ab2ID}})

	// Fonts & Assets (including 4KB base64 rejection)
	_ = callToolJSON(t, cs, "fonts", nil)
	bigB64 := base64.StdEncoding.EncodeToString(make([]byte, 5000))
	callToolErr(t, cs, "assets", map[string]any{"action": "upload", "fileName": "big.png", "dataBase64": bigB64}, "4096 byte MCP cap")

	// Tiny 1x1 PNG upload, list, remove
	tinyPNG := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	up := callToolJSON(t, cs, "assets", map[string]any{"action": "upload", "fileName": "pixel.png", "dataBase64": tinyPNG})
	assetID := up["id"].(string)
	assetsList := callToolJSON(t, cs, "assets", nil)["assets"].([]any)
	if len(assetsList) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assetsList))
	}
	callToolJSON(t, cs, "assets", map[string]any{"action": "remove", "assetId": assetID})

	// Multi-agent selective undo & redo (preserving user edit on color)
	box := callToolJSON(t, cs, "create_artboard", map[string]any{"name": "UndoBox", "width": 40})
	boxID := box["id"].(string)
	callToolJSON(t, cs, "update_styles", map[string]any{
		"updates": []map[string]any{{"nodeIds": []string{boxID}, "styles": map[string]any{"width": "80px", "color": "red"}}},
	})
	// Simulate UI user edit directly (non-MCP context)
	if _, err := a.Active().UpdateNode(context.Background(), boxID, map[string]any{"styles": map[string]any{"color": "green"}}, "user", nil); err != nil {
		t.Fatalf("user edit: %v", err)
	}
	// Agent undo refuses by default if user step is latest? No, agent undo skips user step and undoes agent step keeping user's color!
	callToolJSON(t, cs, "history", map[string]any{"action": "undo"})
	docAfterUndo := a.Active().PublishedState()
	if docAfterUndo.Nodes[boxID].Styles["width"] != "40px" {
		t.Fatalf("expected width reverted to 40px, got %q", docAfterUndo.Nodes[boxID].Styles["width"])
	}
	if docAfterUndo.Nodes[boxID].Styles["color"] != "green" {
		t.Fatalf("expected user's color=green preserved, got %q", docAfterUndo.Nodes[boxID].Styles["color"])
	}
	callToolJSON(t, cs, "history", map[string]any{"action": "redo"})
	if a.Active().PublishedState().Nodes[boxID].Styles["width"] != "80px" {
		t.Fatalf("expected width redone to 80px")
	}
}

func TestStreamableHTTPPoolConcurrentAgentsAndRaceSafety(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()

	var mu sync.Mutex
	pool := make([]*sdkmcp.Server, 0, 4)
	getServer := func(_ *http.Request) *sdkmcp.Server {
		mu.Lock()
		defer mu.Unlock()
		return weftmcp.NewServer(a)
	}
	_ = pool

	handler := sdkmcp.NewStreamableHTTPHandler(getServer, &sdkmcp.StreamableHTTPOptions{
		JSONResponse: true,
	})
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent := a.Active().Presence.AgentFromHeaders(presence.RequestHeaders{WeftClient: r.Header.Get("x-weft-client")}, "", "")
		store := &history.MCPStore{Agent: &history.AgentSession{ID: agent.ID, Name: agent.Name, Color: agent.Color}}
		r = r.WithContext(history.ContextWithMCP(r.Context(), store))
		handler.ServeHTTP(w, r)
	})

	ts := httptest.NewServer(wrapped)
	defer ts.Close()

	// Helper to invoke MCP tool over Streamable HTTP with agent header
	callHTTP := func(agentID string, tool string, args map[string]any) (map[string]any, error) {
		transport := &sdkmcp.StreamableClientTransport{
			Endpoint: ts.URL,
			HTTPClient: &http.Client{
				Transport: headerRoundTripper{
					base:  http.DefaultTransport,
					agent: agentID,
				},
			},
		}
		cli := sdkmcp.NewClient(&sdkmcp.Implementation{Name: agentID, Version: "1.0.0"}, nil)
		sess, err := cli.Connect(ctx, transport, nil)
		if err != nil {
			return nil, err
		}
		defer sess.Close()
		res, err := sess.CallTool(ctx, &sdkmcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			return nil, err
		}
		if res.IsError {
			return nil, context.DeadlineExceeded
		}
		var out map[string]any
		_ = json.Unmarshal([]byte(res.Content[0].(*sdkmcp.TextContent).Text), &out)
		return out, nil
	}

	board, err := callHTTP("agent-0", "create_artboard", map[string]any{"name": "Pool"})
	if err != nil {
		t.Fatalf("create_artboard: %v", err)
	}
	boardID := board["id"].(string)

	// Trigger an error in one request and verify subsequent requests succeed
	if _, err := callHTTP("agent-0", "inspect_nodes", map[string]any{"nodeIds": []string{"missing"}}); err == nil {
		t.Fatalf("expected error on missing node")
	}

	// 24 concurrent edits across 2 distinct agents
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			agent := "agent-0"
			if idx%2 == 1 {
				agent = "agent-1"
			}
			_, err := callHTTP(agent, "update_node", map[string]any{
				"updates": []map[string]any{{"nodeId": boardID, "name": "Agent " + jsonInt(idx)}},
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent update_node failed: %v", err)
	}

	entries := a.Active().History.GetHistoryState().Timeline
	if len(entries) != 25 {
		t.Fatalf("expected 25 history entries (1 + 24), got %d", len(entries))
	}
}

func TestAgentPagePinnedAcrossUISwitchAndNoArtboardOverlap(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)
	proj := a.Active()

	info1 := callToolJSON(t, cs, "get_basic_info", nil)
	p1 := info1["page"].(map[string]any)["id"].(string)

	callToolJSON(t, cs, "create_artboard", map[string]any{
		"name": "Home Board", "width": 400, "height": 600, "x": 0, "y": 0,
	})

	// UI user creates and switches to a second page while the agent is mid-task.
	p2, err := proj.CreatePage(context.Background(), "UI Page", "ui")
	if err != nil {
		t.Fatalf("CreatePage UI: %v", err)
	}
	zero := 0.0
	if _, err := proj.CreateArtboard(context.Background(), app.CreateArtboardOpts{
		Name: "UI Existing", Width: 400, Height: 600, X: &zero, Y: &zero, PageID: p2.ID,
	}, "ui"); err != nil {
		t.Fatalf("CreateArtboard UI: %v", err)
	}
	if _, err := proj.SwitchPage(context.Background(), p2.ID, "ui"); err != nil {
		t.Fatalf("SwitchPage UI: %v", err)
	}

	// Agent omits pageId and requests x=0,y=0: must stay pinned on Page 1 and avoid overlapping Home Board.
	ab2 := callToolJSON(t, cs, "create_artboard", map[string]any{
		"name": "Next On P1", "width": 400, "height": 600, "x": 0, "y": 0,
	})
	if got := ab2["pageId"]; got != p1 {
		t.Fatalf("expected create_artboard to stay pinned on %s, got %v", p1, got)
	}
	userPage, ok := ab2["userPage"].(map[string]any)
	if !ok || userPage["id"] != p2.ID {
		t.Fatalf("expected userPage.id=%s, got %#v", p2.ID, ab2["userPage"])
	}
	warningsRaw, ok := ab2["warnings"].([]any)
	if !ok || len(warningsRaw) < 2 {
		t.Fatalf("expected overlap + cross-page warnings, got %#v", ab2["warnings"])
	}
	var joined strings.Builder
	for _, w := range warningsRaw {
		joined.WriteString(fmt.Sprint(w))
		joined.WriteByte('\n')
	}
	if !strings.Contains(joined.String(), "overlapped") {
		t.Fatalf("expected overlap warning, got %q", joined.String())
	}
	if !strings.Contains(joined.String(), p2.ID) {
		t.Fatalf("expected cross-page warning mentioning %s, got %q", p2.ID, joined.String())
	}

	ab2ID := ab2["id"].(string)
	p1Children := callToolJSON(t, cs, "inspect_nodes", map[string]any{"nodeId": p1, "include": []string{"children"}})["children"].([]any)
	if len(p1Children) != 2 {
		t.Fatalf("expected 2 artboards on Page 1, got %d", len(p1Children))
	}
	p2Children := callToolJSON(t, cs, "inspect_nodes", map[string]any{"nodeId": p2.ID, "include": []string{"children"}})["children"].([]any)
	if len(p2Children) != 1 {
		t.Fatalf("expected Page 2 to stay untouched with 1 artboard, got %d", len(p2Children))
	}
	ab2Node, err := proj.GetNode(ab2ID)
	if err != nil {
		t.Fatalf("GetNode(%s): %v", ab2ID, err)
	}
	if left := fmt.Sprint(ab2Node.Styles["left"]); left == "0px" || left == "" || left == "<nil>" {
		t.Fatalf("expected Next On P1 to be shifted off x=0px to avoid Home Board, got left=%q", left)
	}

	// Agent's get_basic_info stays pinned on Page 1 and reports userPage + note.
	info2 := callToolJSON(t, cs, "get_basic_info", nil)
	if got := info2["page"].(map[string]any)["id"]; got != p1 {
		t.Fatalf("expected get_basic_info page.id=%s, got %v", p1, got)
	}
	if up, ok := info2["userPage"].(map[string]any); !ok || up["id"] != p2.ID {
		t.Fatalf("expected get_basic_info userPage.id=%s, got %#v", p2.ID, info2["userPage"])
	}
	if note := fmt.Sprint(info2["note"]); !strings.Contains(note, "UI Page") {
		t.Fatalf("expected cross-page note mentioning UI Page, got %q", note)
	}

	// Follow-up write_html continues cleanly on pinned Page 1 and still surfaces userPage notice.
	wh := callToolJSON(t, cs, "write_html", map[string]any{
		"parentId": ab2ID,
		"html":     `<section style="padding: 16px;"><h1>Hero</h1></section>`,
	})
	if got := wh["pageId"]; got != p1 {
		t.Fatalf("expected write_html pageId=%s, got %v", p1, got)
	}
	if up, ok := wh["userPage"].(map[string]any); !ok || up["id"] != p2.ID {
		t.Fatalf("expected write_html userPage.id=%s, got %#v", p2.ID, wh["userPage"])
	}

	// Finishing work clears the agent pin so subsequent get_basic_info follows UI's Page 2.
	callToolJSON(t, cs, "agent_session", map[string]any{"action": "finish"})
	info3 := callToolJSON(t, cs, "get_basic_info", nil)
	if got := info3["page"].(map[string]any)["id"]; got != p2.ID {
		t.Fatalf("expected get_basic_info after agent_session finish to follow UI page %s, got %v", p2.ID, got)
	}
	if _, exists := info3["userPage"]; exists {
		t.Fatalf("expected userPage to clear once agent and UI match, got %#v", info3["userPage"])
	}
}


func TestOneShotCreateArtboardPageNameHTMLAndRollback(t *testing.T) {
	a := newTestApp(t)
	cs := connectInMemory(t, a)

	// Reject passing both pageId and pageName
	baseInfo := callToolJSON(t, cs, "get_basic_info", map[string]any{"include": []string{"page"}})
	p1ID := baseInfo["page"].(map[string]any)["id"].(string)
	callToolErr(t, cs, "create_artboard", map[string]any{"name": "Bad", "pageId": p1ID, "pageName": "Pricing"}, "not both")

	// Create page + artboard + HTML in one call
	landing := callToolJSON(t, cs, "create_artboard", map[string]any{
		"name":     "Desktop",
		"pageName": "Pricing",
		"width":    1280,
		"height":   800,
		"html":     `<section data-name="Plans"><h1>Pricing</h1></section>`,
		"lint":     false,
	})
	pricingPageID := landing["pageId"].(string)
	if pricingPageID == p1ID {
		t.Fatalf("expected new Pricing page id != %s", p1ID)
	}
	if landing["layers"].(float64) < 2 || len(landing["created"].([]any)) != 1 {
		t.Fatalf("expected created HTML layers in create_artboard response, got %v", landing)
	}

	// Case-insensitive pageName reuse attaches to the same page
	mobile := callToolJSON(t, cs, "create_artboard", map[string]any{
		"name":     "Mobile",
		"pageName": "pricing",
		"width":    390,
		"height":   844,
	})
	if mobile["pageId"] != pricingPageID {
		t.Fatalf("expected case-insensitive pageName reuse (%s), got %v", pricingPageID, mobile["pageId"])
	}
	pagesRes := callToolJSON(t, cs, "pages", nil)["pages"].([]any)
	if len(pagesRes) != 2 {
		t.Fatalf("expected 2 pages total, got %d", len(pagesRes))
	}

	// Failing HTML rolls back the newly created artboard
	beforeNodes := len(a.Active().PublishedState().Nodes)
	callToolErr(t, cs, "create_artboard", map[string]any{
		"name": "RollbackMe",
		"html": "<!-- empty -->",
	}, "No elements found in html")
	afterNodes := len(a.Active().PublishedState().Nodes)
	if afterNodes != beforeNodes {
		t.Fatalf("expected failed create_artboard HTML to roll back artboard (%d vs %d)", beforeNodes, afterNodes)
	}

	// root_css action=update rejects array classes
	callToolErr(t, cs, "root_css", map[string]any{"action": "update", "classes": []string{"btn"}}, "object map")
}

type headerRoundTripper struct {
	base  http.RoundTripper
	agent string
}

func (h headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("x-weft-client", h.agent)
	return h.base.RoundTrip(clone)
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
