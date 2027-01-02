package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsFile(t *testing.T) {
	s, _ := server(t)
	var v ownSettings
	if ask(t, s, "GET", "/live/settings", nil, &v, http.StatusOK); v.Rev != "" || !strings.Contains(v.Text, "{") || filepath.Base(v.Path) != "settings.json" {
		t.Fatalf("at the start: %+v", v)
	}
	if err := s.cfg.Store.SetSetting(t.Context(), "look", "no"); err != nil {
		t.Fatal(err)
	}
	if ask(t, s, "GET", "/live/settings", nil, &v, http.StatusOK); !strings.Contains(v.Text, `"updates.checkAtStart": false`) || strings.Contains(v.Text, "notifications") {
		t.Fatalf("what the person said before: %q", v.Text)
	}
	mine := "{ // mine\n  \"editor.fontSize\": 14,\n}\n"
	ask(t, s, "POST", "/live/settings", map[string]string{"text": mine}, &v, http.StatusOK)
	if b, err := os.ReadFile(v.Path); err != nil || string(b) != mine || v.Text != mine || v.Rev == "" {
		t.Fatalf("%q %v %+v", b, err, v)
	}
	old := v.Rev
	file(t, v.Path, "{}") // another program
	ask(t, s, "POST", "/live/settings", map[string]string{"text": mine, "was": old}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/settings", map[string]string{"text": mine}, nil, http.StatusConflict)
	if ask(t, s, "GET", "/live/settings", nil, &v, http.StatusOK); v.Text != "{}" {
		t.Fatalf("overwritten: %+v", v)
	}
	ask(t, s, "POST", "/live/settings", map[string]string{"text": mine, "was": v.Rev}, &v, http.StatusOK)
	file(t, v.Path, "\xff\xfe")
	ask(t, s, "GET", "/live/settings", nil, nil, http.StatusUnprocessableEntity)
}

func TestLayout(t *testing.T) {
	s, _ := server(t)
	var l layout
	if ask(t, s, "GET", "/live/layout", nil, &l, http.StatusOK); l != (layout{}) {
		t.Fatalf("at the start: %+v", l)
	}
	mine := layout{Left: 300, Bottom: 120, RightShut: true, Threads: true}
	ask(t, s, "POST", "/live/layout", mine, nil, http.StatusOK)
	ask(t, s, "POST", "/live/layout", layout{Left: -1}, nil, http.StatusBadRequest)
	if ask(t, s, "GET", "/live/layout", nil, &l, http.StatusOK); l != mine {
		t.Fatalf("kept: %+v", l)
	}
}

func TestIncludeEnvFilesSetting(t *testing.T) {
	s, _ := server(t)
	if s.includeEnvFiles() {
		t.Fatal("expected false when settings.json does not exist")
	}
	path := filepath.Join(s.cfg.State, settingsFile)
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"absent key", `{"editor.fontSize": 14}`, false},
		{"explicit false", `{"files.includeEnvFiles": false}`, false},
		{"explicit true", `{"files.includeEnvFiles": true}`, true},
		{"bom comments trailing comma", "\ufeff// header\n{\n  \"other\": \"http://example.com\", // url\n  \"files.includeEnvFiles\": true, // opt in\n}\n", true},
		{"string value fails closed", `{"files.includeEnvFiles": "true"}`, false},
		{"broken json fails closed", `{ "files.includeEnvFiles": true `, false},
	}
	for _, tc := range cases {
		file(t, path, tc.text)
		if got := s.includeEnvFiles(); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
