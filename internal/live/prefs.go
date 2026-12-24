package live

import "net/http"

// prefs are the person's choices for weft as a whole.
type prefs struct {
	Tell bool `json:"tell"` // notifications of the system
	Look bool `json:"look"` // for new versions, at the start
}

func (s *Server) prefRoutes() {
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
