package live

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/history"
)

// prefs are the person's choices for weft as a whole.
type prefs struct {
	Tell bool `json:"tell"` // notifications of the system
	Look bool `json:"look"` // for new versions, at the start
}

// layout is how wide and high the person made the panes, in pixels. 0 is weft's own size.
type layout struct {
	Left      int  `json:"left"`
	Right     int  `json:"right"`
	Bottom    int  `json:"bottom"`
	Editor    int  `json:"editor"`
	LeftShut  bool `json:"leftShut"`
	RightShut bool `json:"rightShut"`
	// RightSet says that the person chose. Until then it depends on how wide the window is.
	RightSet bool `json:"rightSet"`
}

func (l layout) sane() bool {
	for _, n := range []int{l.Left, l.Right, l.Bottom, l.Editor} {
		if n < 0 || n > 10000 {
			return false
		}
	}
	return true
}

func (s *Server) prefRoutes() {
	// How much room is left where weft and the project are. Not in the state: a network folder can take long to answer.
	s.handle("GET /live/room", func(*http.Request) (any, error) {
		dirs, gone := []string{s.cfg.State}, ""
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		if ss != nil {
			dirs = append(dirs, ss.project.Folder)
			if err := ss.book.Here(); errors.Is(err, history.ErrOtherFolder) {
				gone = "other"
			} else if err != nil {
				gone = "gone"
			}
		}
		n, ok := disk.Least(dirs...)
		return map[string]any{"gone": gone, "free": disk.Words(n), "low": ok && n < disk.Low, "none": ok && n < disk.None}, nil
	})
	s.handle("GET /live/layout", func(r *http.Request) (any, error) {
		text, _, err := s.cfg.Store.Setting(r.Context(), "layout")
		var l layout
		if json.Unmarshal([]byte(text), &l) != nil || !l.sane() {
			l = layout{}
		}
		return l, err
	})
	s.handle("POST /live/layout", func(r *http.Request) (any, error) {
		var l layout
		if err := readJSON(r, &l); err != nil {
			return nil, err
		}
		if !l.sane() {
			return nil, httpError{http.StatusBadRequest, "A pane can't have that size."}
		}
		text, err := json.Marshal(l)
		if err != nil {
			return nil, err
		}
		return l, s.cfg.Store.SetSetting(r.Context(), "layout", string(text))
	})
	s.handle("GET /live/prefs", func(r *http.Request) (any, error) {
		tell, _, err := s.cfg.Store.Setting(r.Context(), "tell")
		if err != nil {
			return nil, err
		}
		look, _, err := s.cfg.Store.Setting(r.Context(), "look")
		return prefs{Tell: tell != "no", Look: look != "no"}, err
	})
	s.handle("POST /live/prefs", func(r *http.Request) (any, error) {
		var p prefs
		if err := readJSON(r, &p); err != nil {
			return nil, err
		}
		for name, on := range map[string]bool{"tell": p.Tell, "look": p.Look} {
			value := "yes"
			if !on {
				value = "no"
			}
			if err := s.cfg.Store.SetSetting(r.Context(), name, value); err != nil {
				return nil, err
			}
		}
		return p, nil
	})
}
