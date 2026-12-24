package live

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/store"
)

// Comments are weft's own, not the project's: they are in its store. Each change answers with all of them.
func (s *Server) commentRoutes() {
	inProject(s, "/live/comments", func(ctx context.Context, ss *session, _ struct{}) (any, error) {
		return s.cfg.Store.Comments(ctx, ss.project.ID)
	})
	inProject(s, "/live/comments/save", func(ctx context.Context, ss *session, c store.Comment) (any, error) {
		c.Text = strings.TrimSpace(c.Text)
		if c.Text == "" || utf8.RuneCountInString(c.Text) > 10_000 {
			return nil, httpError{http.StatusBadRequest, "A comment needs some text, and no more than 10,000 characters."}
		}
		if c.ID == 0 && (!strings.HasPrefix(c.Page, "/") || len(c.Spot) > 4096 || !json.Valid(c.Spot)) {
			return nil, httpError{http.StatusBadRequest, "That is not a place on a page."}
		}
		c.Made = time.Now().UnixMilli()
		if err := s.cfg.Store.SaveComment(ctx, ss.project.ID, c); err != nil {
			return nil, err
		}
		return s.cfg.Store.Comments(ctx, ss.project.ID)
	})
	inProject(s, "/live/comments/remove", func(ctx context.Context, ss *session, in struct {
		ID int64 `json:"id"`
	}) (any, error) {
		if err := s.cfg.Store.RemoveComment(ctx, ss.project.ID, in.ID); err != nil {
			return nil, err
		}
		return s.cfg.Store.Comments(ctx, ss.project.ID)
	})
}
