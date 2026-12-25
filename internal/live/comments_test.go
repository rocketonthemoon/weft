package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/store"
)

func TestComments(t *testing.T) {
	s, _ := server(t)
	first := "?project=" + strconv.FormatInt(post2(t, s, t.TempDir()).Project.ID, 10)
	spot := []byte(`{"place":[1,0],"tag":"h1"}`)
	var list []store.Comment
	ask(t, s, "POST", "/live/comments/save"+first, store.Comment{Page: "/", Spot: spot, Text: "  Larger \n"}, &list, http.StatusOK)
	if len(list) != 1 || list[0].Text != "Larger" || string(list[0].Spot) != string(spot) || list[0].Solved || list[0].Made == 0 {
		t.Fatalf("%+v", list)
	}
	c := list[0]
	for _, bad := range []store.Comment{{Page: "/", Spot: spot, Text: " "}, {Page: "x", Spot: spot, Text: "a"}} {
		ask(t, s, "POST", "/live/comments/save"+first, bad, nil, http.StatusBadRequest)
	}
	ask(t, s, "POST", "/live/comments/save"+first, store.Comment{ID: c.ID, Spot: spot, Text: "Smaller", Solved: true}, &list, http.StatusOK)
	if len(list) != 1 || list[0].Text != "Smaller" || !list[0].Solved || list[0].Page != "/" || list[0].Made != c.Made {
		t.Fatalf("%+v", list)
	}
	// Who was asked about it stays, also when its words change.
	asked := &store.Asked{Agent: "Skipper", Thread: "t1", When: 5}
	ask(t, s, "POST", "/live/comments/save"+first, store.Comment{ID: c.ID, Spot: spot, Text: "Smaller", Asked: asked}, &list, http.StatusOK)
	if len(list) != 1 || list[0].Asked == nil || *list[0].Asked != *asked {
		t.Fatalf("%+v", list)
	}
	// Another project neither sees nor changes it.
	other := "?project=" + strconv.FormatInt(post2(t, s, t.TempDir()).Project.ID, 10)
	ask(t, s, "POST", "/live/comments/remove"+other, map[string]int64{"id": c.ID}, &list, http.StatusOK)
	if len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	ask(t, s, "POST", "/live/comments"+first, struct{}{}, nil, http.StatusConflict)
	if kept, err := s.cfg.Store.Comments(t.Context(), 1); err != nil || len(kept) != 1 {
		t.Fatal(kept, err)
	}
}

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
	mine := layout{Left: 300, Bottom: 120, RightShut: true}
	ask(t, s, "POST", "/live/layout", mine, nil, http.StatusOK)
	ask(t, s, "POST", "/live/layout", layout{Left: -1}, nil, http.StatusBadRequest)
	if ask(t, s, "GET", "/live/layout", nil, &l, http.StatusOK); l != mine {
		t.Fatalf("kept: %+v", l)
	}
}
