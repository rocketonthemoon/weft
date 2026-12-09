package httpapi

import (
	"net/http"
	"strings"

	"github.com/rocketonthemoon/weft/internal/app"
)

// ProjectHeader names the project a browser tab made a request for. Several projects can be open at once
// (one per tab), so every request that reads or changes a document says which one; `?project=` does the same
// for URLs loaded without headers (iframes, downloads). Requests that name none (MCP, scripts, older
// clients) work in the active project: the one last opened.
const ProjectHeader = "X-Project-Id"

// Routes that don't act on a project's document: projects, the font and asset libraries, MCP and its
// settings, workspace activity. /events picks its project itself.
var workspaceRoutes = []string{"/api/projects", "/api/fonts", "/api/assets", "/api/illustrations", "/api/design-docs", "/api/mcp", "/mcp", "/api/activity", "/api/runtime", "/events", "/fonts", "/fonts.css"}

// Paths that act on a project.
var projectPrefixes = []string{"/api/", "/preview/", "/render/", "/print"}

func isProjectRoute(path string) bool {
	if strings.HasPrefix(path, "/api/illustrations/") && strings.HasSuffix(path, "/insert") {
		return true
	}
	for _, p := range workspaceRoutes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return false
		}
	}
	for _, p := range projectPrefixes {
		if strings.HasPrefix(path, p) || path == strings.TrimSuffix(p, "/") {
			return true
		}
	}
	return false
}

// requestedProject returns the project r names, or "" for the active project. explicit says whether r named
// one itself (as opposed to it being found from a layer id in the path).
func requestedProject(a *app.App, r *http.Request) (id string, explicit bool) {
	if id = r.Header.Get(ProjectHeader); id != "" {
		return id, true
	}
	if id = r.URL.Query().Get("project"); id != "" {
		return id, true
	}
	// /preview/{id} and /render/{id} are loaded by iframes: find the project from the artboard id.
	for _, p := range []string{"/preview/", "/render/"} {
		if rest, ok := strings.CutPrefix(r.URL.Path, p); ok {
			node, _, _ := strings.Cut(rest, "/")
			if proj := a.ProjectOfNode(node); proj != nil {
				return proj.ID(), false
			}
		}
	}
	return "", false
}

// WriteProjectChanged answers a request for a project that no longer exists (it was deleted, or the
// workspace folder was switched).
func WriteProjectChanged(w http.ResponseWriter) {
	writeJSON(w, http.StatusConflict, map[string]any{"error": "This project is no longer open", "projectChanged": true})
}

// projectGuard opens the project a request names, holds it open for the request and puts it in the request's
// context (handlers read it with app.ProjectFrom). It runs after the host / origin checks.
func projectGuard(a *app.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isProjectRoute(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		id, explicit := requestedProject(a, r)
		if id == "" {
			id = a.Projects.ActiveID()
		}
		if id == "" {
			next.ServeHTTP(w, r)
			return
		}
		p, release, err := a.Use(id)
		if err != nil {
			if explicit {
				WriteProjectChanged(w)
			} else {
				writeError(w, err)
			}
			return
		}
		defer release()
		next.ServeHTTP(w, r.WithContext(app.WithProject(r.Context(), p)))
	})
}
