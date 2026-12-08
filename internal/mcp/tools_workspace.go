package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/assets"
	"github.com/rocketonthemoon/weft/internal/comments"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/projects"
)

func registerWorkspaceTools(srv *sdkmcp.Server, a *app.App) {
	// projects (list | create | open | rename | duplicate | delete)
	projectsByAction := map[string][]string{
		"list":      {},
		"create":    {"name", "open"},
		"open":      {"projectId"},
		"rename":    {"projectId", "name"},
		"duplicate": {"projectId", "name"},
		"delete":    {"projectId"},
	}
	projectsKnown := []string{"action", "projectId", "name", "open"}
	registerTool(srv, "projects",
		`Manage workspace project files. action: "list" (default with no args — active project marked), "create" (new empty project, opens by default unless open: false), "open" (make projectId your current project), "rename", "duplicate", or "delete" (permanent; keeps a fresh Untitled placeholder if deleting the only project).`,
		objSchema(map[string]any{
			"action":    enumProp([]string{"list", "create", "open", "rename", "duplicate", "delete"}, "Action: list (default with no args) | create | open | rename | duplicate | delete"),
			"projectId": strProp("open/rename/duplicate/delete: target project id"),
			"name":      strProp("create/rename/duplicate: project name"),
			"open":      boolProp("create: switch to the new project immediately (default true)"),
		}),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action    string  `json:"action"`
				ProjectID *string `json:"projectId"`
				Name      *string `json:"name"`
				Open      *bool   `json:"open"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, projectsKnown, "action", projectsByAction, func(m map[string]any) (string, error) {
				if len(m) == 0 {
					return "list", nil
				}
				return "", fmt.Errorf("action is required when passing arguments (expected: list, create, open, rename, duplicate, delete)")
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				return textResult(map[string]any{"projects": a.Projects.ProjectList()})

			case "create":
				if in.Name == nil || len(*in.Name) == 0 {
					return errMsgResult("name is required and cannot be empty")
				}
				dontOpen := false
				res, err := a.CreateProject(ctx, *in.Name, projects.CreateProjectOpts{
					Open:   &dontOpen,
					Source: "mcp",
				})
				if err != nil {
					return errResult(err)
				}
				if in.Open == nil || *in.Open {
					if _, err := a.OpenProjectFor(ctx, res.ID, "mcp"); err != nil {
						return errResult(err)
					}
				}
				return writeNullHistory(res)

			case "open":
				if in.ProjectID == nil || *in.ProjectID == "" {
					return errMsgResult("projectId is required")
				}
				doc, err := a.OpenProjectFor(ctx, *in.ProjectID, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{
					"id":    doc.ID,
					"name":  doc.Name,
					"pages": len(doc.Pages),
				})

			case "rename":
				if in.ProjectID == nil || *in.ProjectID == "" {
					return errMsgResult("projectId is required")
				}
				if in.Name == nil || len(*in.Name) == 0 {
					return errMsgResult("name is required and cannot be empty")
				}
				res, err := a.RenameProject(ctx, *in.ProjectID, *in.Name, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)

			case "duplicate":
				if in.ProjectID == nil || *in.ProjectID == "" {
					return errMsgResult("projectId is required")
				}
				dupName := ""
				if in.Name != nil {
					dupName = *in.Name
				}
				res, err := a.DuplicateProject(ctx, *in.ProjectID, dupName)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)

			case "delete":
				if in.ProjectID == nil || *in.ProjectID == "" {
					return errMsgResult("projectId is required")
				}
				deleted, err := a.DeleteProject(ctx, *in.ProjectID, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{"deleted": deleted})
			}
			return errMsgResult("Unhandled action")
		},
	)

	// pages (list | create | switch | update | delete)
	pagesByAction := map[string][]string{
		"list":   {},
		"create": {"name"},
		"switch": {"pageId"},
		"update": {"pageId", "name", "index"},
		"delete": {"pageId"},
	}
	pagesKnown := []string{"action", "pageId", "name", "index"}
	registerTool(srv, "pages",
		`Manage pages in the open project. action: "list" (default with no args), "create" (adds a page and switches to it), "switch" (moves session + user UI to pageId), "update" (rename or reorder pageId), or "delete" (undoable; project keeps at least one page). Tip: create_artboard({ name, pageName, html }) creates/switches a page, artboard, and HTML in one call.`,
		objSchema(map[string]any{
			"action": enumProp([]string{"list", "create", "switch", "update", "delete"}, "Action: list (default with no args) | create | switch | update | delete"),
			"pageId": strProp("switch/update/delete: target page id"),
			"name":   strProp("create/update: page name"),
			"index":  intProp(nil, nil, "update: new position in the page list"),
		}),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action string  `json:"action"`
				PageID *string `json:"pageId"`
				Name   *string `json:"name"`
				Index  *int    `json:"index"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, pagesKnown, "action", pagesByAction, func(m map[string]any) (string, error) {
				if len(m) == 0 {
					return "list", nil
				}
				return "", fmt.Errorf("action is required when passing arguments (expected: list, create, switch, update, delete)")
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				s := a.PublishedState()
				if s == nil {
					return errMsgResult("No project loaded")
				}
				activePageID := a.ResolvePageID(ctx)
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
				return textResult(map[string]any{"pages": pages})

			case "create":
				name := ""
				if in.Name != nil {
					name = *in.Name
				}
				p, err := a.CreatePage(ctx, name, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, map[string]any{"id": p.ID, "name": p.Name})

			case "switch":
				if in.PageID == nil || *in.PageID == "" {
					return errMsgResult("pageId is required")
				}
				p, err := a.SwitchPage(ctx, *in.PageID, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{"id": p.ID, "name": p.Name})

			case "update":
				if in.PageID == nil || *in.PageID == "" {
					return errMsgResult("pageId is required")
				}
				p, err := a.UpdatePage(ctx, *in.PageID, in.Name, in.Index, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, map[string]any{"id": p.ID, "name": p.Name})

			case "delete":
				if in.PageID == nil || *in.PageID == "" {
					return errMsgResult("pageId is required")
				}
				deleted, err := a.DeletePage(ctx, *in.PageID, "mcp")
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, map[string]any{"deleted": deleted})
			}
			return errMsgResult("Unhandled action")
		},
	)

	// fonts (list | add | remove)
	fontStyles := []string{"normal", "italic"}
	fontsByAction := map[string][]string{
		"list":   {},
		"add":    {"family", "axes", "filePath", "fileName", "dataBase64", "weight", "style"},
		"remove": {"fontId"},
	}
	fontsKnown := []string{"action", "family", "axes", "filePath", "fileName", "dataBase64", "weight", "style", "fontId"}
	registerTool(srv, "fonts",
		`Shared font library (built-in Geist / Geist Mono, uploaded files, Google Fonts). action: "list" (default with no args), "add" (default when family/filePath/dataBase64 given — pass Google Fonts family, local filePath, or fileName + dataBase64), or "remove" (requires action="remove" and fontId). Use cssFamily as fontFamily.`,
		objSchema(map[string]any{
			"action":     enumProp([]string{"list", "add", "remove"}, "Action: list (default) | add | remove"),
			"family":     strProp(`add: Google Fonts family (e.g. "Inter") or font family override`),
			"axes":       strProp(`add: optional Google Fonts axes (e.g. "wght@400;700" or "wght@100..900")`),
			"filePath":   strProp("add: local .woff2/.woff/.ttf/.otf file path"),
			"fileName":   strProp("add: filename when passing dataBase64"),
			"dataBase64": strProp("add: base64 font file contents"),
			"weight":     intProp(intPtr(1), intPtr(1000), "add: font weight override (1–1000)"),
			"style":      enumProp(fontStyles, "add: normal | italic"),
			"fontId":     strProp("remove: font id to remove"),
		}),
		openWorldDestructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action     string  `json:"action"`
				Family     string  `json:"family"`
				Axes       string  `json:"axes"`
				FilePath   string  `json:"filePath"`
				FileName   string  `json:"fileName"`
				DataBase64 string  `json:"dataBase64"`
				Weight     *int    `json:"weight"`
				Style      string  `json:"style"`
				FontID     *string `json:"fontId"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, fontsKnown, "action", fontsByAction, func(m map[string]any) (string, error) {
				if _, ok := m["fontId"]; ok {
					return "", fmt.Errorf(`action="remove" is required to remove a font`)
				}
				for _, k := range []string{"family", "axes", "filePath", "fileName", "dataBase64", "weight", "style"} {
					if _, ok := m[k]; ok {
						return "add", nil
					}
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				return textResult(map[string]any{"fonts": a.ListFonts()})

			case "add":
				if in.Weight != nil && (*in.Weight < 1 || *in.Weight > 1000) {
					return errMsgResult("weight must be between 1 and 1000")
				}
				if err := checkEnum("style", in.Style, fontStyles...); err != nil {
					return errResult(err)
				}
				var input app.AddFontInput
				switch {
				case in.FilePath != "":
					input = app.AddFontInput{
						FilePath: in.FilePath,
						Family:   in.Family,
						Weight:   in.Weight,
						Style:    in.Style,
					}
				case in.DataBase64 != "":
					fn := in.FileName
					if fn == "" {
						fn = "font"
					}
					input = app.AddFontInput{
						FileName:   fn,
						DataBase64: in.DataBase64,
						Family:     in.Family,
						Weight:     in.Weight,
						Style:      in.Style,
					}
				case in.Family != "":
					input = app.AddFontInput{
						Source: "google",
						Family: in.Family,
						Axes:   in.Axes,
					}
				default:
					return errMsgResult("Provide family (Google Fonts), filePath, or fileName + dataBase64")
				}
				res, err := a.AddFont(ctx, input)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)

			case "remove":
				if in.FontID == nil || *in.FontID == "" {
					return errMsgResult("fontId is required")
				}
				removedFamily, err := a.RemoveFont(*in.FontID)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{"removed": removedFamily})
			}
			return errMsgResult("Unhandled action")
		},
	)

	// assets (list | upload | remove)
	assetKinds := []string{"asset", "reference"}
	assetsByAction := map[string][]string{
		"list":   {"kind"},
		"upload": {"url", "filePath", "fileName", "dataBase64", "mime", "kind"},
		"remove": {"assetId"},
	}
	assetsKnown := []string{"action", "kind", "url", "filePath", "fileName", "dataBase64", "mime", "assetId"}
	registerTool(srv, "assets",
		`Project asset library ({ id, name, format, bytes, uploadedAt, kind, url } — use url in <img src="…">). action: "list" (default when empty or only kind given), "upload" (default when url/filePath/dataBase64 given; NEVER base64-encode files > 4 KB — pass url, filePath, or curl -sS -F "file=@..." <canvas>/api/assets), or "remove" (requires action="remove" and assetId).`,
		objSchema(map[string]any{
			"action":     enumProp([]string{"list", "upload", "remove"}, "Action: list (default) | upload | remove"),
			"kind":       enumProp(assetKinds, `list/upload: "asset" (default, embeddable images) | "reference" (background docs)`),
			"url":        strProp("upload: remote http:// or https:// URL to fetch"),
			"filePath":   strProp("upload: local path the server can read"),
			"fileName":   strProp(`upload: filename including extension, required with dataBase64`),
			"dataBase64": strProp(`upload: tiny inline payloads only (<= 4 KB decoded); larger payloads are rejected`),
			"mime":       strProp("upload: MIME type override for non-image files"),
			"assetId":    strProp("remove: asset id to remove"),
		}),
		openWorldDestructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action     string  `json:"action"`
				Kind       string  `json:"kind"`
				URL        string  `json:"url"`
				FilePath   string  `json:"filePath"`
				FileName   string  `json:"fileName"`
				DataBase64 string  `json:"dataBase64"`
				Mime       string  `json:"mime"`
				AssetID    *string `json:"assetId"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, assetsKnown, "action", assetsByAction, func(m map[string]any) (string, error) {
				if _, ok := m["assetId"]; ok {
					return "", fmt.Errorf(`action="remove" is required to remove an asset`)
				}
				for _, k := range []string{"url", "filePath", "fileName", "dataBase64", "mime"} {
					if _, ok := m[k]; ok {
						return "upload", nil
					}
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				if err := checkEnum("kind", in.Kind, assetKinds...); err != nil {
					return errResult(err)
				}
				list := a.Assets.List(in.Kind)
				out := make([]map[string]any, len(list))
				for i, ast := range list {
					out[i] = assetWithURL(a.App, ast)
				}
				return textResult(map[string]any{"assets": out})

			case "upload":
				if err := checkEnum("kind", in.Kind, assetKinds...); err != nil {
					return errResult(err)
				}
				if in.DataBase64 != "" {
					decodedBytes := measureBase64Bytes(in.DataBase64)
					if decodedBytes > assets.MaxMCPBase64Bytes {
						return errMsgResult(fmt.Sprintf(
							`Refusing dataBase64 (%d bytes > %d byte MCP cap) to prevent burning LLM tokens. Upload local or generated files directly over HTTP with zero tokens: curl -sS -F "file=@/path/to/file" "%s/api/assets" (or pass a public http/https url, or a server-readable filePath).`,
							decodedBytes, assets.MaxMCPBase64Bytes, a.Config().PublicURL,
						))
					}
				}
				ast, err := a.AddAsset(ctx, app.AddAssetInput{
					URL:        in.URL,
					FilePath:   in.FilePath,
					FileName:   in.FileName,
					DataBase64: in.DataBase64,
					Mime:       in.Mime,
					Kind:       in.Kind,
				})
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(assetWithURL(a.App, ast))

			case "remove":
				if in.AssetID == nil || *in.AssetID == "" {
					return errMsgResult("assetId is required")
				}
				ast, err := a.RemoveAsset(*in.AssetID)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(ast)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// checkpoints (list | save | restore | git_status | git_push | git_pull)
	checkpointKinds := []string{"auto", "manual"}
	checkpointsByAction := map[string][]string{
		"list":       {"limit", "since", "kind"},
		"save":       {"name"},
		"restore":    {"id", "force"},
		"git_status": {},
		"git_push":   {},
		"git_pull":   {},
	}
	checkpointsKnown := []string{"action", "limit", "since", "kind", "name", "id", "force"}
	registerTool(srv, "checkpoints",
		`Named restore points and git sync for the open project. action: "list" (default when listing/empty — limit default 10, since ISO, kind: auto|manual), "save" (default when name given — persists a restore point), "restore" (requires action="restore" and id — rolls back whole project as one undoable step; pass force: true if another edit happened since), "git_status", "git_push", or "git_pull".`,
		objSchema(map[string]any{
			"action": enumProp([]string{"list", "save", "restore", "git_status", "git_push", "git_pull"}, "Action: list (default) | save | restore | git_status | git_push | git_pull"),
			"limit":  intProp(intPtr(1), intPtr(200), "list: max checkpoints to return (default 10)"),
			"since":  strProp("list: ISO timestamp cutoff (at >= since)"),
			"kind":   enumProp(checkpointKinds, "list: filter by auto | manual"),
			"name":   minStrProp(1, "save: checkpoint name"),
			"id":     strProp("restore: checkpoint id"),
			"force":  boolProp("restore: overwrite newer user/other-agent edits (only when requested)"),
		}),
		openWorldDestructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action string  `json:"action"`
				Limit  *int    `json:"limit"`
				Since  string  `json:"since"`
				Kind   string  `json:"kind"`
				Name   *string `json:"name"`
				ID     *string `json:"id"`
				Force  bool    `json:"force"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, checkpointsKnown, "action", checkpointsByAction, func(m map[string]any) (string, error) {
				if _, ok := m["id"]; ok {
					return "", fmt.Errorf(`action="restore" is required to restore a checkpoint`)
				}
				if _, ok := m["force"]; ok {
					return "", fmt.Errorf(`action="restore" is required to restore a checkpoint`)
				}
				if _, ok := m["name"]; ok {
					return "save", nil
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				limit := 10
				if in.Limit != nil {
					if *in.Limit < 1 || *in.Limit > 200 {
						return errMsgResult("limit must be between 1 and 200")
					}
					limit = *in.Limit
				}
				if err := checkEnum("kind", in.Kind, checkpointKinds...); err != nil {
					return errResult(err)
				}
				return textResult(map[string]any{
					"checkpoints": a.History.PublicCheckpoints(history.CheckpointFilter{
						Limit: limit,
						Since: in.Since,
						Kind:  in.Kind,
					}),
				})

			case "save":
				if in.Name == nil || len(*in.Name) == 0 {
					return errMsgResult("name is required and cannot be empty")
				}
				cp := a.SaveCheckpoint(*in.Name, false, "manual")
				return writeNullHistory(map[string]any{
					"id":         cp.ID,
					"name":       cp.Name,
					"at":         cp.At,
					"layerCount": cp.LayerCount,
				})

			case "restore":
				if in.ID == nil || *in.ID == "" {
					return errMsgResult("id is required")
				}
				res, err := a.RestoreCheckpointForMCP(ctx, *in.ID, in.Force)
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "git_status":
				res, err := a.GitStatus()
				if err != nil {
					return errResult(err)
				}
				return textResult(res)

			case "git_push":
				res, err := a.GitPush(ctx)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)

			case "git_pull":
				res, err := a.GitPull(ctx)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// history (list | get_step | undo | redo)
	includeUserDesc := "undo/redo: also revert/redo a step the user made in the UI (default false)"
	includeOtherDesc := "undo/redo: also revert/redo a step another agent made (default false)"
	historyByAction := map[string][]string{
		"list":     {"limit"},
		"get_step": {"historyId"},
		"undo":     {"includeUserEdits", "includeOtherAgentsEdits"},
		"redo":     {"includeUserEdits", "includeOtherAgentsEdits"},
	}
	historyKnown := []string{"action", "limit", "historyId", "includeUserEdits", "includeOtherAgentsEdits"}
	registerTool(srv, "history",
		`Inspect, diff, undo, or redo steps in the open project's 60-step timeline. action: "list" (default when empty/limit given — newest-first step metadata), "get_step" (default when historyId given — per-node field diff of one historyId), "undo" (takes back only your own latest step without discarding others' edits), or "redo".`,
		objSchema(map[string]any{
			"action":                  enumProp([]string{"list", "get_step", "undo", "redo"}, "Action: list (default) | get_step | undo | redo"),
			"limit":                   intProp(intPtr(1), intPtr(60), "list: max steps to return (default 20, max 60)"),
			"historyId":               strProp("get_step: historyId returned by a write tool"),
			"includeUserEdits":        boolProp(includeUserDesc),
			"includeOtherAgentsEdits": boolProp(includeOtherDesc),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action                  string  `json:"action"`
				Limit                   *int    `json:"limit"`
				HistoryID               *string `json:"historyId"`
				IncludeUserEdits        bool    `json:"includeUserEdits"`
				IncludeOtherAgentsEdits bool    `json:"includeOtherAgentsEdits"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, historyKnown, "action", historyByAction, func(m map[string]any) (string, error) {
				if _, ok := m["historyId"]; ok {
					return "get_step", nil
				}
				if _, ok := m["includeUserEdits"]; ok {
					return "", fmt.Errorf(`action is required ("undo" or "redo")`)
				}
				if _, ok := m["includeOtherAgentsEdits"]; ok {
					return "", fmt.Errorf(`action is required ("undo" or "redo")`)
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				limit := 20
				if in.Limit != nil {
					if *in.Limit < 1 || *in.Limit > 60 {
						return errMsgResult("limit must be between 1 and 60")
					}
					limit = *in.Limit
				}
				hs := a.History.GetHistoryState()
				start := max(0, len(hs.Timeline)-limit)
				slice := hs.Timeline[start:]
				out := make([]map[string]any, 0, len(slice))
				for i := len(slice) - 1; i >= 0; i-- {
					e := slice[i]
					realIdx := start + i
					item := map[string]any{
						"id":         e.ID,
						"tool":       e.Tool,
						"target":     e.Target,
						"label":      e.Label,
						"source":     e.Source,
						"at":         e.At,
						"layerCount": e.LayerCount,
						"isCurrent":  realIdx == hs.Cursor,
						"isReverted": realIdx > hs.Cursor || (e.RevertedBy != "" && e.RedoneBy == ""),
					}
					if e.AgentName != "" {
						item["agentName"] = e.AgentName
					}
					out = append(out, item)
				}
				return textResult(map[string]any{"steps": out})

			case "get_step":
				if in.HistoryID == nil || *in.HistoryID == "" {
					return errMsgResult("historyId is required")
				}
				hs := a.History.GetHistoryState()
				idx := a.History.FindHistoryIndex(*in.HistoryID)
				if idx == -1 || idx >= len(hs.Timeline) {
					return errMsgResult(fmt.Sprintf(`History step %q not found in the open project's undo timeline`, *in.HistoryID))
				}
				e := hs.Timeline[idx]
				idSet := map[string]struct{}{}
				for id := range e.Patch.Before.Nodes {
					idSet[id] = struct{}{}
				}
				for id := range e.Patch.After.Nodes {
					idSet[id] = struct{}{}
				}
				allIDs := make([]string, 0, len(idSet))
				for id := range idSet {
					allIDs = append(allIDs, id)
				}
				slices.Sort(allIDs)

				nodes := []map[string]any{}
				for _, id := range allIDs {
					before := e.Patch.Before.Nodes[id]
					after := e.Patch.After.Nodes[id]
					d := LayerDiff(before, after)
					if d.Status == "unchanged" {
						continue
					}
					ref := before
					if ref == nil {
						ref = after
					}
					item := map[string]any{
						"id":     id,
						"name":   ref.Name,
						"tag":    ref.Tag,
						"status": d.Status,
					}
					switch d.Status {
					case "created":
						item["after"] = d.Full
					case "deleted":
						item["before"] = d.Full
					default:
						item["diff"] = d.Diff
					}
					nodes = append(nodes, item)
				}

				out := map[string]any{
					"id":         e.ID,
					"tool":       e.Tool,
					"target":     e.Target,
					"label":      e.Label,
					"source":     e.Source,
					"at":         e.At,
					"layerCount": e.LayerCount,
					"isCurrent":  idx == hs.Cursor,
					"isReverted": idx > hs.Cursor || (e.RevertedBy != "" && e.RedoneBy == ""),
					"nodes":      nodes,
				}
				if e.AgentName != "" {
					out["agentName"] = e.AgentName
				}
				if e.Kind != "" {
					out["kind"] = e.Kind
				}
				if len(e.RevertOf) > 0 {
					out["revertOf"] = e.RevertOf
				}
				if meta := MetaDiff(e.Patch.Before.Meta, e.Patch.After.Meta); len(meta) > 0 {
					out["meta"] = meta
				}
				return textResult(out)

			case "undo":
				res, err := a.AgentHistoryStep(ctx, "undo", in.IncludeUserEdits, in.IncludeOtherAgentsEdits)
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)

			case "redo":
				res, err := a.AgentHistoryStep(ctx, "redo", in.IncludeUserEdits, in.IncludeOtherAgentsEdits)
				if err != nil {
					return errResult(err)
				}
				return writeResult(a, res)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// comments (list | create | reply)
	commentStatuses := []string{"open", "read", "replied", "resolved"}
	commentsByAction := map[string][]string{
		"list":   {"status", "nodeId", "summaryOnly", "markRead"},
		"create": {"nodeId", "text"},
		"reply":  {"id", "commentId", "text", "linkStep", "reopen"},
	}
	commentsKnown := []string{"action", "status", "nodeId", "summaryOnly", "markRead", "id", "commentId", "text", "linkStep", "reopen"}
	registerTool(srv, "comments",
		`Read, start, or reply to reviewer comment threads pinned to layers (excludes private hidden comments). action: "list" (default when reading — status string or array, summaryOnly, markRead default false), "create" (default when nodeId + text given), or "reply" (default when id/commentId given — links your latest edit step by default; only the user resolves threads).`,
		objSchema(map[string]any{
			"action": enumProp([]string{"list", "create", "reply"}, "Action: list (default) | create | reply"),
			"status": map[string]any{
				"oneOf": []any{
					enumProp(commentStatuses, ""),
					arrProp(enumProp(commentStatuses, ""), intPtr(1), nil, ""),
				},
				"description": "list: filter by thread status or array of statuses",
			},
			"nodeId":      strProp("list/create: layer or artboard id"),
			"summaryOnly": boolProp("list: per-thread metadata only without message bodies"),
			"markRead":    boolProp("list: bump open threads' readAt (default false)"),
			"id":          strProp("reply: comment thread id"),
			"commentId":   strProp("reply: alias for id"),
			"text":        minStrProp(1, "create/reply: comment text (up to 4000 chars)"),
			"linkStep":    boolProp("reply: link your latest canvas edit step (default true)"),
			"reopen":      boolProp("reply: reopen a resolved thread (default false)"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action      string  `json:"action"`
				Status      any     `json:"status"`
				NodeID      string  `json:"nodeId"`
				SummaryOnly bool    `json:"summaryOnly"`
				MarkRead    bool    `json:"markRead"`
				ID          *string `json:"id"`
				CommentID   *string `json:"commentId"`
				Text        *string `json:"text"`
				LinkStep    *bool   `json:"linkStep"`
				Reopen      bool    `json:"reopen"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, commentsKnown, "action", commentsByAction, func(m map[string]any) (string, error) {
				for _, k := range []string{"id", "commentId", "linkStep", "reopen"} {
					if _, ok := m[k]; ok {
						return "reply", nil
					}
				}
				if _, hasText := m["text"]; hasText {
					if _, hasNode := m["nodeId"]; hasNode {
						return "create", nil
					}
					return "", fmt.Errorf(`action is required ("create" with nodeId or "reply" with id)`)
				}
				return "list", nil
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				var statuses []string
				if in.Status != nil {
					switch v := in.Status.(type) {
					case string:
						if err := checkEnum("status", v, commentStatuses...); err != nil {
							return errResult(err)
						}
						if v != "" {
							statuses = []string{v}
						}
					case []any:
						if len(v) == 0 {
							return errMsgResult("status array must have at least 1 item")
						}
						for _, item := range v {
							s, ok := item.(string)
							if !ok {
								return errMsgResult("status items must be strings")
							}
							if err := checkEnum("status", s, commentStatuses...); err != nil {
								return errResult(err)
							}
							statuses = append(statuses, s)
						}
					default:
						return errMsgResult("status must be a string or array of status strings")
					}
				}
				return textResult(map[string]any{
					"comments": a.MCPGetComments(comments.MCPGetCommentsOptions{
						Status:      statuses,
						NodeID:      in.NodeID,
						SummaryOnly: in.SummaryOnly,
						MarkRead:    in.MarkRead,
					}),
				})

			case "create":
				if in.NodeID == "" {
					return errMsgResult("nodeId is required")
				}
				if in.Text == nil || len(*in.Text) == 0 {
					return errMsgResult("text is required and cannot be empty")
				}
				c, err := a.MCPAddComment(ctx, in.NodeID, *in.Text)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{"id": c.ID, "nodeId": c.NodeID, "layerName": c.LayerName, "status": c.Status})

			case "reply":
				if in.Text == nil || len(*in.Text) == 0 {
					return errMsgResult("text is required and cannot be empty")
				}
				if in.ID != nil && in.CommentID != nil && *in.ID != *in.CommentID {
					return errMsgResult("Pass either id or commentId, not different values")
				}
				targetID := ""
				if in.ID != nil {
					targetID = *in.ID
				} else if in.CommentID != nil {
					targetID = *in.CommentID
				}
				if targetID == "" {
					return errMsgResult("Provide id (comment thread id)")
				}
				linkStep := true
				if in.LinkStep != nil {
					linkStep = *in.LinkStep
				}
				res, err := a.MCPReplyComment(ctx, targetID, *in.Text, linkStep, in.Reopen)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)
			}
			return errMsgResult("Unhandled action")
		},
	)

	// agent_session (start_section | finish | select | set_title)
	sessionByAction := map[string][]string{
		"start_section": {"parentId", "name", "height", "index"},
		"finish":        {"nodeIds"},
		"select":        {"nodeIds", "zoom"},
		"set_title":     {"text", "title"},
	}
	sessionKnown := []string{"action", "parentId", "name", "height", "index", "nodeIds", "zoom", "text", "title"}
	registerTool(srv, "agent_session",
		`Optional live presence, viewport focus, and session labelling. action: "finish" (clears agent working outlines and live cursor — pass optional nodeIds to clear specific layers), "select" (select nodeIds in user's UI and zoom by default), "set_title" (short dashboard summary title via text or title), or "start_section" (optional wireframe placeholder in parentId before write_html).`,
		objSchema(map[string]any{
			"action":   enumProp([]string{"start_section", "finish", "select", "set_title"}, "Action: start_section | finish | select | set_title"),
			"parentId": strProp("start_section: artboard or container id"),
			"name":     strProp("start_section: placeholder label (e.g. Hero, Pricing)"),
			"height":   numProp(floatPtr(16), floatPtr(4000), false, "start_section: approximate height in px (default 240)"),
			"index":    intProp(intPtr(0), nil, "start_section: position among parentId's children"),
			"nodeIds":  arrProp(strProp(""), nil, nil, "finish: optional subset to clear; select: layer ids to select (empty array clears)"),
			"zoom":     boolProp("select: zoom viewport to selection (default true)"),
			"text":     minStrProp(1, "set_title: short summary title"),
			"title":    minStrProp(1, "set_title: alias for text"),
		}),
		writeAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			a := a.ProjectFrom(ctx)
			var in struct {
				Action   string   `json:"action"`
				ParentID string   `json:"parentId"`
				Name     string   `json:"name"`
				Height   *float64 `json:"height"`
				Index    *int     `json:"index"`
				NodeIDs  []string `json:"nodeIds"`
				Zoom     *bool    `json:"zoom"`
				Text     *string  `json:"text"`
				Title    *string  `json:"title"`
			}
			action, _, err := decodeActionArgs(req.Params.Arguments, sessionKnown, "action", sessionByAction, func(m map[string]any) (string, error) {
				if _, ok := m["text"]; ok {
					return "set_title", nil
				}
				if _, ok := m["title"]; ok {
					return "set_title", nil
				}
				for _, k := range []string{"parentId", "name", "height", "index"} {
					if _, ok := m[k]; ok {
						return "start_section", nil
					}
				}
				if _, ok := m["zoom"]; ok {
					return "select", nil
				}
				return "", fmt.Errorf("action is required (expected: start_section, finish, select, set_title)")
			}, &in)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "start_section":
				name := strings.TrimSpace(in.Name)
				if in.ParentID == "" {
					return errMsgResult("parentId is required")
				}
				if name == "" {
					return errMsgResult("name is required")
				}
				if len([]rune(name)) > 80 {
					name = string([]rune(name)[:80])
				}
				if _, err := a.GetNode(in.ParentID); err != nil {
					return errResult(err)
				}
				if a.IsPage(in.ParentID) {
					return errMsgResult("parentId is a page: create_artboard first, then start_section inside it")
				}
				height := 240.0
				if in.Height != nil {
					height = *in.Height
				}
				a.Presence.StartSection(ctx, in.ParentID, in.Index, name, height)
				out := map[string]any{
					"ok":   true,
					"next": fmt.Sprintf("Placeholder %q is on the canvas. Now write_html({ parentId: %q, html }) with that section; it replaces the placeholder.", name, in.ParentID),
				}
				attachPageNotice(ctx, a, in.ParentID, out)
				return writeNullHistory(out)

			case "finish":
				a.Presence.FinishWorking(ctx, in.NodeIDs)
				if len(in.NodeIDs) == 0 {
					a.ClearAgentPage(ctx)
				}
				return writeNullHistory(map[string]any{"ok": true})

			case "select":
				if !rawPresent(req.Params.Arguments, "nodeIds") || in.NodeIDs == nil {
					return errMsgResult("nodeIds is required")
				}
				for _, id := range in.NodeIDs {
					if _, err := a.GetNode(id); err != nil {
						return errResult(err)
					}
				}
				zoom := true
				if in.Zoom != nil {
					zoom = *in.Zoom
				}
				if err := a.FocusNodes(ctx, in.NodeIDs, zoom); err != nil {
					return errResult(err)
				}
				return writeNullHistory(map[string]any{"selected": in.NodeIDs})

			case "set_title":
				if in.Text != nil && len(*in.Text) == 0 {
					return errMsgResult("text cannot be empty")
				}
				if in.Title != nil && len(*in.Title) == 0 {
					return errMsgResult("title cannot be empty")
				}
				if in.Text != nil && in.Title != nil && *in.Text != *in.Title {
					return errMsgResult("Pass either text or title, not different values")
				}
				next := ""
				if in.Text != nil {
					next = *in.Text
				} else if in.Title != nil {
					next = *in.Title
				}
				if next == "" {
					return errMsgResult("Provide text (or title) for the session title")
				}
				res, err := a.History.SetSessionTitle(ctx, next)
				if err != nil {
					return errResult(err)
				}
				return writeNullHistory(res)
			}
			return errMsgResult("Unhandled action")
		},
	)
}

func assetWithURL(a *app.App, ast any) map[string]any {
	out := map[string]any{}
	if b, err := json.Marshal(ast); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	file, _ := out["file"].(string)
	out["url"] = fmt.Sprintf("%s/api/assets/%s", a.Config().PublicURL, file)
	return out
}

func measureBase64Bytes(raw string) int {
	compact := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, raw)
	if idx := strings.Index(compact, "base64,"); idx != -1 && strings.HasPrefix(compact, "data:") {
		compact = compact[idx+7:]
	}
	approxMaxChars := (assets.MaxMCPBase64Bytes*4+2)/3 + 16
	if len(compact) > approxMaxChars {
		return (len(compact) * 3) / 4
	}
	if b, err := base64.StdEncoding.DecodeString(compact); err == nil {
		return len(b)
	}
	if b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(compact, "=")); err == nil {
		return len(b)
	}
	return (len(compact) * 3) / 4
}
