package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
)

// layout is how wide and high the person made the panes, in pixels. 0 is weft's own size.
type layout struct {
	Left       int  `json:"left"`
	Right      int  `json:"right"`
	Bottom     int  `json:"bottom"`
	LeftShut   bool `json:"leftShut"`
	RightShut  bool `json:"rightShut"`
	BottomShut bool `json:"bottomShut"`
	// RightSet says that the person chose. Until then it depends on how wide the window is.
	RightSet bool `json:"rightSet"`
	// Threads says that the list of threads stands beside the one that is open.
	Threads bool `json:"threads"`
}

func (l layout) sane() bool {
	for _, n := range []int{l.Left, l.Right, l.Bottom} {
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
	s.handle("GET /live/settings", func(r *http.Request) (any, error) { return s.settings(r.Context()) })
	s.handle("POST /live/settings", func(r *http.Request) (any, error) {
		var in struct {
			Text string `json:"text"`
			Was  string `json:"was"` // the rev it was made from
		}
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		if len(in.Text) > mostSettings {
			return nil, httpError{http.StatusRequestEntityTooLarge, "That is too long for the settings."}
		}
		root, err := os.OpenRoot(s.cfg.State)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		if err := safe.Write(root, settingsFile, strings.NewReader(in.Text), in.Was, 0o600); err != nil {
			if errors.Is(err, safe.ErrChanged) {
				return nil, httpError{http.StatusConflict, "settings.json was changed by another program meanwhile. Nothing was overwritten."}
			}
			return nil, err
		}
		return s.settings(r.Context())
	})
}

const (
	settingsFile = "settings.json"
	mostSettings = 1 << 20
)

// ownSettings is the file as the person wrote it. What stands in it is read by the interface: it is about how weft looks
// and behaves. What agents may do is not in it, because an agent that can write files could change it there.
type ownSettings struct {
	Text string `json:"text"`
	Path string `json:"path"`
	Rev  string `json:"rev"` // "" while there is no file
}

func (s *Server) settings(ctx context.Context) (ownSettings, error) {
	v := ownSettings{Path: filepath.Join(s.cfg.State, settingsFile)}
	root, err := os.OpenRoot(s.cfg.State)
	if err != nil {
		return v, err
	}
	defer func() { _ = root.Close() }()
	f, err := safe.Open(root, settingsFile)
	if errors.Is(err, fs.ErrNotExist) {
		v.Text = "// Your settings for weft. Change them here or in the Settings tab: both are the same.\n{\n"
		// Earlier versions kept two choices in the database. Who said no meant it.
		for _, old := range [][2]string{{"tell", "notifications.enabled"}, {"look", "updates.checkAtStart"}} {
			if was, _, err := s.cfg.Store.Setting(ctx, old[0]); err != nil {
				return v, err
			} else if was == "no" {
				v.Text += "  \"" + old[1] + "\": false,\n"
			}
		}
		v.Text += "}\n"
		return v, nil
	}
	if err != nil {
		return v, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, mostSettings+1))
	if err != nil {
		return v, err
	}
	if len(b) > mostSettings || !utf8.Valid(b) {
		return v, httpError{http.StatusUnprocessableEntity, "weft can't read settings.json: it is too long or not a text. Its own settings count until then."}
	}
	sum := sha256.Sum256(b)
	v.Text, v.Rev = string(b), hex.EncodeToString(sum[:])
	return v, nil
}

// includeEnvFiles reports whether settings.json explicitly enables files.includeEnvFiles.
// It strips // line comments and trailing commas, and fails closed to false on any error.
func (s *Server) includeEnvFiles() bool {
	if s.cfg.State == "" {
		return false
	}
	root, err := os.OpenRoot(s.cfg.State)
	if err != nil {
		return false
	}
	defer func() { _ = root.Close() }()
	f, err := safe.Open(root, settingsFile)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, mostSettings+1))
	if err != nil || len(b) > mostSettings || !utf8.Valid(b) {
		return false
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(cleanJSONC(b), &raw); err != nil {
		return false
	}
	v, ok := raw["files.includeEnvFiles"]
	if !ok {
		return false
	}
	var enabled bool
	if err := json.Unmarshal(v, &enabled); err != nil {
		return false
	}
	return enabled
}

// cleanJSONC removes a UTF-8 BOM, // line comments, and trailing commas outside JSON strings.
func cleanJSONC(in []byte) []byte {
	if len(in) >= 3 && in[0] == 0xef && in[1] == 0xbb && in[2] == 0xbf {
		in = in[3:]
	}
	noComments := make([]byte, 0, len(in))
	inString, escaped := false, false
	for i := 0; i < len(in); i++ {
		c := in[i]
		if inString {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(in) && in[i+1] == '/' {
			for i+1 < len(in) && in[i+1] != '\n' {
				i++
			}
			continue
		}
		noComments = append(noComments, c)
	}
	out := make([]byte, 0, len(noComments))
	inString, escaped = false, false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
