// Package mcp implements weft's 69-tool Model Context Protocol server using
// github.com/modelcontextprotocol/go-sdk/mcp.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
)

var reLeadingFloat = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?`)

// NewServer constructs a configured MCP Server with all 69 weft tools registered.
// Safe to call per-session or pooled; carries no package-global state.
func NewServer(a *app.App) *sdkmcp.Server {
	version := a.Config().Version
	if version == "" {
		version = "0.3.0"
	}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "weft",
		Version: version,
	}, &sdkmcp.ServerOptions{
		Instructions: ServerInstructions,
	})

	srv.AddReceivingMiddleware(projectArg(a))
	registerReadTools(srv, a)
	registerDesignAndWriteTools(srv, a)
	registerWorkspaceTools(srv, a)
	registerExportTools(srv, a)
	registerVectorTools(srv, a)
	registerAgentTools(srv, a)
	registerPathTools(srv, a)
	registerIllustrationTools(srv, a)
	return srv
}

func textResult(val any) (*sdkmcp.CallToolResult, error) {
	var s string
	switch v := val.(type) {
	case string:
		s = v
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return errResult(err)
		}
		s = string(b)
	}
	return &sdkmcp.CallToolResult{
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: s}},
	}, nil
}

func errResult(err error) (*sdkmcp.CallToolResult, error) {
	msg := "unknown error"
	if err != nil {
		msg = err.Error()
	}
	return &sdkmcp.CallToolResult{
		IsError: true,
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: msg}},
	}, nil
}

func errMsgResult(msg string) (*sdkmcp.CallToolResult, error) {
	return &sdkmcp.CallToolResult{
		IsError: true,
		Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: msg}},
	}, nil
}

// withHistoryID converts val to a JSON object map and ensures "historyId" is present
// (nil marshals as JSON null, matching TypeScript writeResult).
func withHistoryID(val any, historyID *string) map[string]any {
	out := map[string]any{}
	if val != nil {
		if m, ok := val.(map[string]any); ok {
			for k, v := range m {
				out[k] = v
			}
		} else if b, err := json.Marshal(val); err == nil {
			_ = json.Unmarshal(b, &out)
		}
	}
	if historyID == nil {
		out["historyId"] = nil
	} else {
		out["historyId"] = *historyID
	}
	return out
}

func writeResult(a *app.Project, val any) (*sdkmcp.CallToolResult, error) {
	return textResult(withHistoryID(val, a.LastHistoryID()))
}

func writeNullHistory(val any) (*sdkmcp.CallToolResult, error) {
	return textResult(withHistoryID(val, nil))
}

func appendWarning(out map[string]any, msg string) {
	if msg == "" || out == nil {
		return
	}
	switch prev := out["warnings"].(type) {
	case nil:
		out["warnings"] = []string{msg}
	case []string:
		out["warnings"] = append(prev, msg)
	case []any:
		out["warnings"] = append(prev, msg)
	}
}

// attachPageNotice resolves nodeOrPageID's owning page, pins it for the caller agent if unset, and
// attaches a warning + userPage metadata whenever the UI viewport is currently on a different page.
func attachPageNotice(ctx context.Context, proj *app.Project, nodeOrPageID string, out map[string]any) {
	if proj == nil || out == nil || nodeOrPageID == "" {
		return
	}
	pageID := nodeOrPageID
	if !proj.IsPage(pageID) {
		pid, err := proj.PageOf(nodeOrPageID)
		if err != nil || pid == "" {
			return
		}
		pageID = pid
	}
	proj.PinAgentPageIfUnset(ctx, pageID)
	uiPageID, uiPageName, pageName, mismatch := proj.PageMismatch(ctx, pageID)
	if !mismatch {
		return
	}
	out["pageId"] = pageID
	out["userPage"] = map[string]any{"id": uiPageID, "name": uiPageName}
	appendWarning(out, fmt.Sprintf(
		"Worked on page %q (%s) while the user switched the viewport to %q (%s). Call switch_page({ pageId: %q }) if you want to move to their page.",
		pageName, pageID, uiPageName, uiPageID, uiPageID,
	))
}

// workspaceTools act on the workspace (or take a project id of their own), not on one project, so they don't
// get the optional projectId argument every other tool has.
var workspaceTools = map[string]bool{
	"get_guide": true, "list_projects": true, "create_project": true, "open_project": true, "rename_project": true,
	"duplicate_project": true, "delete_project": true, "list_fonts": true, "add_font": true, "remove_font": true,
	"list_assets": true, "upload_asset": true, "remove_asset": true,
	"list_illustrations": true, "art_struct_create": true, "art_struct_get": true, "art_struct_validate": true, "art_struct_patch": true,
}

const projectArgDesc = "Project to act on (from list_projects). Defaults to your current project: the one you last opened or created."

// projectArg runs a tool call that passes projectId in that project instead of the agent's current one.
func projectArg(a *app.App) sdkmcp.Middleware {
	return func(next sdkmcp.MethodHandler) sdkmcp.MethodHandler {
		return func(ctx context.Context, method string, req sdkmcp.Request) (sdkmcp.Result, error) {
			call, ok := req.(*sdkmcp.CallToolRequest)
			if !ok || method != "tools/call" || call.Params == nil || workspaceTools[call.Params.Name] || len(call.Params.Arguments) == 0 {
				return next(ctx, method, req)
			}
			var args map[string]json.RawMessage
			if json.Unmarshal(call.Params.Arguments, &args) != nil {
				return next(ctx, method, req)
			}
			raw, has := args["projectId"]
			if !has {
				return next(ctx, method, req)
			}
			delete(args, "projectId")
			var id string
			if json.Unmarshal(raw, &id) != nil {
				return errMsgResult("projectId must be a string")
			}
			if b, err := json.Marshal(args); err == nil {
				call.Params.Arguments = b
			}
			if id == "" {
				return next(ctx, method, req)
			}
			p, release, err := a.Use(id)
			if err != nil {
				return errResult(err)
			}
			defer release()
			return next(app.WithProject(ctx, p), method, req)
		}
	}
}

func registerTool(srv *sdkmcp.Server, name, desc string, schema map[string]any, ann *sdkmcp.ToolAnnotations, fn sdkmcp.ToolHandler) {
	if !workspaceTools[name] {
		if props, ok := schema["properties"].(map[string]any); ok {
			if _, taken := props["projectId"]; !taken {
				withProject := make(map[string]any, len(props)+1)
				for k, v := range props {
					withProject[k] = v
				}
				withProject["projectId"] = strProp(projectArgDesc)
				out := make(map[string]any, len(schema))
				for k, v := range schema {
					out[k] = v
				}
				out["properties"] = withProject
				schema = out
			}
		}
	}
	srv.AddTool(&sdkmcp.Tool{
		Name:        name,
		Description: desc,
		InputSchema: schema,
		Annotations: ann,
	}, fn)
}

func emptySchema() map[string]any {
	return objSchema(nil)
}

func floatStrPx(raw string) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	m := reLeadingFloat.FindString(s)
	if m == "" {
		return 0
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}
