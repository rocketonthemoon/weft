package mcp

import (
	"context"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rocketonthemoon/weft/internal/app"
	"github.com/rocketonthemoon/weft/internal/designdocs"
)

func registerDesignDocTools(srv *sdkmcp.Server, a *app.App) {
	known := []string{"action", "id", "name", "newName", "content", "query"}
	actions := []string{"list", "get", "create", "update", "delete", "link", "unlink"}
	byAction := map[string][]string{
		"list":   {"query"},
		"get":    {"id", "name"},
		"create": {"name", "content"},
		"update": {"id", "name", "newName", "content"},
		"delete": {"id", "name"},
		"link":   {"id", "name"},
		"unlink": {},
	}

	registerTool(srv, "design_docs",
		`Manage, read, and project-link workspace Design.md specification files saved in the Design System library. Whenever the user opens a project with a linked Design.md (check linkedDesignDoc in get_basic_info) or asks to design/build using a named Design.md, read it first and follow its rules strictly. Actions: "list", "get" (full markdown by id or name), "create", "update", "delete", "link" (attach Design.md by id or name to the current/projectId project), "unlink" (detach linked Design.md from the current/projectId project).`,
		objSchema(map[string]any{
			"action":  enumProp(actions, `Action: "list" (default if omitted without id/name), "get", "create", "update", "delete", "link", "unlink"`),
			"id":      strProp("Design.md document ID (e.g. dd-...)"),
			"name":    strProp("Design.md document name (e.g. \"Acme Brand\"); case-insensitive lookup works on get/update/delete/link"),
			"newName": strProp("Optional new name when renaming an existing Design.md via action: \"update\""),
			"content": strProp("Full Markdown body for create or update"),
			"query":   strProp("Optional search filter across name/slug/markdown content for action: \"list\""),
		}),
		destructiveAnnotations,
		func(ctx context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
			var args struct {
				Action  string  `json:"action"`
				ID      string  `json:"id"`
				Name    string  `json:"name"`
				NewName *string `json:"newName"`
				Content *string `json:"content"`
				Query   string  `json:"query"`
			}
			action, obj, err := decodeActionArgs(req.Params.Arguments, known, "action", byAction, func(m map[string]any) (string, error) {
				if _, ok := m["content"]; ok {
					if _, hasID := m["id"]; hasID {
						return "update", nil
					}
					if _, hasNew := m["newName"]; hasNew {
						return "update", nil
					}
					return "create", nil
				}
				if _, ok := m["newName"]; ok {
					return "update", nil
				}
				if _, ok := m["id"]; ok {
					return "get", nil
				}
				if _, ok := m["name"]; ok {
					return "get", nil
				}
				return "list", nil
			}, &args)
			if err != nil {
				return errResult(err)
			}

			switch action {
			case "list":
				docs := a.DesignDocs.List(args.Query)
				return textResult(map[string]any{
					"docs":  docs,
					"count": len(docs),
				})

			case "get":
				key := strings.TrimSpace(args.ID)
				if key == "" {
					key = strings.TrimSpace(args.Name)
				}
				if key == "" {
					return errMsgResult("id or name is required for design_docs get")
				}
				doc, err := a.DesignDocs.Get(key)
				if err != nil {
					return errResult(err)
				}
				return textResult(doc)

			case "create":
				name := strings.TrimSpace(args.Name)
				var namePtr *string
				if _, has := obj["name"]; has || name != "" {
					namePtr = &name
				}
				saved, err := a.DesignDocs.Save(designdocs.SaveInput{
					Name:    namePtr,
					Content: args.Content,
				})
				if err != nil {
					return errResult(err)
				}
				if a.SSE != nil {
					a.SSE.SendEvent("design-docs", map[string]any{
						"action": "save",
						"id":     saved.ID,
						"name":   saved.Name,
					})
				}
				return textResult(saved)

			case "update":
				key := strings.TrimSpace(args.ID)
				if key == "" {
					key = strings.TrimSpace(args.Name)
				}
				if key == "" {
					return errMsgResult("id or name is required for design_docs update")
				}
				existing, err := a.DesignDocs.Get(key)
				if err != nil {
					return errResult(err)
				}
				var namePtr *string
				if args.NewName != nil {
					trimmed := strings.TrimSpace(*args.NewName)
					namePtr = &trimmed
				} else if strings.TrimSpace(args.ID) != "" {
					if _, has := obj["name"]; has {
						trimmed := strings.TrimSpace(args.Name)
						namePtr = &trimmed
					}
				}
				if namePtr == nil && args.Content == nil {
					return errMsgResult("Provide content and/or newName/name to update")
				}
				saved, err := a.DesignDocs.Save(designdocs.SaveInput{
					ID:      existing.ID,
					Name:    namePtr,
					Content: args.Content,
				})
				if err != nil {
					return errResult(err)
				}
				if a.SSE != nil {
					a.SSE.SendEvent("design-docs", map[string]any{
						"action": "save",
						"id":     saved.ID,
						"name":   saved.Name,
					})
				}
				return textResult(saved)

			case "delete":
				key := strings.TrimSpace(args.ID)
				if key == "" {
					key = strings.TrimSpace(args.Name)
				}
				if key == "" {
					return errMsgResult("id or name is required for design_docs delete")
				}
				deleted, err := a.DesignDocs.Delete(key)
				if err != nil {
					return errResult(err)
				}
				if a.SSE != nil {
					a.SSE.SendEvent("design-docs", map[string]any{
						"action": "delete",
						"id":     deleted.ID,
						"name":   deleted.Name,
					})
				}
				return textResult(map[string]any{
					"ok":   true,
					"id":   deleted.ID,
					"name": deleted.Name,
				})

			case "link":
				key := strings.TrimSpace(args.ID)
				if key == "" {
					key = strings.TrimSpace(args.Name)
				}
				if key == "" {
					return errMsgResult("id or name is required for design_docs link")
				}
				p := a.ProjectFrom(ctx)
				if p == nil || p.PublishedState() == nil {
					return errMsgResult("No project loaded")
				}
				res, err := a.SetProjectDesignDoc(ctx, p.PublishedState().ID, key, "mcp")
				if err != nil {
					return errResult(err)
				}
				return textResult(res)

			case "unlink":
				p := a.ProjectFrom(ctx)
				if p == nil || p.PublishedState() == nil {
					return errMsgResult("No project loaded")
				}
				res, err := a.SetProjectDesignDoc(ctx, p.PublishedState().ID, "", "mcp")
				if err != nil {
					return errResult(err)
				}
				return textResult(res)
			}
			return errMsgResult("unsupported action")
		},
	)
}
