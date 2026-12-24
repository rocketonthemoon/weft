package live

import (
	"net/http"
	"strconv"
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

func TestPrefs(t *testing.T) {
	s, _ := server(t)
	var p prefs
	if ask(t, s, "GET", "/live/prefs", nil, &p, http.StatusOK); !p.Tell || !p.Look {
		t.Fatal("weft tells and looks unless the person says otherwise")
	}
	ask(t, s, "POST", "/live/prefs", prefs{Look: true}, nil, http.StatusOK)
	if ask(t, s, "GET", "/live/prefs", nil, &p, http.StatusOK); p.Tell || !p.Look {
		t.Fatal("the choice was not kept")
	}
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
