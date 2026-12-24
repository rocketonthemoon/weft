package live

import "net/http"

// prefs are the person's choices for weft as a whole.
type prefs struct {
	Tell bool `json:"tell"` // notifications of the system
}

func (s *Server) prefRoutes() {
	s.handle("GET /live/prefs", func(r *http.Request) (any, error) {
		tell, _, err := s.cfg.Store.Setting(r.Context(), "tell")
		return prefs{Tell: tell != "no"}, err
	})
	s.handle("POST /live/prefs", func(r *http.Request) (any, error) {
		var p prefs
		if err := readJSON(r, &p); err != nil {
			return nil, err
		}
		tell := "yes"
		if !p.Tell {
			tell = "no"
		}
		return p, s.cfg.Store.SetSetting(r.Context(), "tell", tell)
	})
}
