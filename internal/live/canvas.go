package live

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func canvasKey(project int64) string { return "canvas:" + strconv.FormatInt(project, 10) }

// The canvas as the person left it: the pages they added and took off, where things are, and where they looked.
func (s *Server) canvasRoutes() {
	inProject(s, "/live/canvas", func(ctx context.Context, ss *session, in json.RawMessage) (any, error) {
		if len(in) > 64<<10 || !strings.HasPrefix(strings.TrimSpace(string(in)), "{") {
			return nil, httpError{http.StatusBadRequest, "That is not a canvas."}
		}
		s.mu.Lock()
		ss.canvas = in
		s.mu.Unlock()
		return struct{}{}, s.cfg.Store.SetSetting(ctx, canvasKey(ss.project.ID), string(in))
	})
}
