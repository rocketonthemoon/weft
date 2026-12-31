package live

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/store"
)

func TestVariationsToolAndREST(t *testing.T) {
	d := newDeck(t, nil)
	d.access(agent.Full)

	// Tool is registered in the pages group.
	if !slices.ContainsFunc(d.s.hands, func(h *hand) bool { return h.Name == "page_variations" && h.group == "pages" }) {
		t.Fatal("page_variations tool not registered in pages group")
	}

	// Reject >15 variants.
	tooMany := make([]variation, 0, maxVariants+1)
	for i := range maxVariants + 1 {
		tooMany = append(tooMany, variation{ID: fmt.Sprintf("v-%d", i+1), Name: fmt.Sprintf("Option %d", i+1)})
	}
	b, _ := json.Marshal(map[string]any{"action": "set", "set": "hero", "title": "Hero", "variants": tooMany})
	d.has(d.ask("tool page_variations "+string(b)), "At most 15 variants")

	// Reject reserved "original" and duplicate IDs.
	d.has(d.ask(`tool page_variations {"action":"set","set":"hero","variants":[{"id":"original","name":"Orig"}]}`), "reserved")
	d.has(d.ask(`tool page_variations {"action":"set","set":"hero","variants":[{"id":"a","name":"A"},{"id":"a","name":"B"}]}`), "Duplicate")
	d.has(d.ask(`tool page_variations {"action":"set","set":"Bad_ID","variants":[{"id":"a","name":"A"}]}`), "set id must match")

	// Accept exactly 15 variants and prepend original.
	fifteen := tooMany[:maxVariants]
	b, _ = json.Marshal(map[string]any{"action": "set", "set": "hero", "title": "Hero Layout", "variants": fifteen})
	d.has(d.ask("tool page_variations "+string(b)), `Variation set "hero"`, "1 of 15", `localStorage['weft:variation:hero'] = "v-1"`)

	// List returns the set with 16 entries (original + 15).
	raw := d.ask(`tool page_variations {"action":"list"}`)
	var listed []variationSetView
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatalf("bad list JSON: %v\n%s", err, raw)
	}
	if len(listed) != 1 || listed[0].ID != "hero" || listed[0].Active != "v-1" || len(listed[0].Variants) != 16 || listed[0].Variants[0].ID != "original" {
		t.Fatalf("unexpected listed sets: %+v", listed)
	}

	// Select via MCP tool.
	d.has(d.ask(`tool page_variations {"action":"select","set":"hero","show":"v-3"}`), "3 of 15", `"v-3"`)
	d.has(d.ask(`tool page_variations {"action":"select","set":"hero","show":"missing"}`), "not in set")

	// REST GET /live/variations, POST /live/variations/select, POST /live/variations/clear.
	var restList []variationSetView
	d.call("GET", "/live/variations?thread="+d.thread, nil, &restList, http.StatusOK)
	if len(restList) != 1 || restList[0].Active != "v-3" {
		t.Fatalf("GET /live/variations = %+v", restList)
	}

	var updated variationSetView
	d.call("POST", "/live/variations/select", map[string]string{
		"thread":  d.thread,
		"set":     "hero",
		"variant": "original",
	}, &updated, http.StatusOK)
	if updated.Active != "original" {
		t.Fatalf("POST /live/variations/select active = %q, want original", updated.Active)
	}

	var remaining []variationSetView
	d.call("POST", "/live/variations/clear", map[string]string{
		"thread": d.thread,
		"set":    "hero",
	}, &remaining, http.StatusOK)
	if len(remaining) != 0 {
		t.Fatalf("POST /live/variations/clear remaining = %+v, want empty", remaining)
	}

	// Clearing via MCP tool also works cleanly.
	d.has(d.ask(`tool page_variations {"action":"set","set":"nav","variants":[{"id":"slim","name":"Slim"}]}`), `Variation set "nav"`)
	d.has(d.ask(`tool page_variations {"action":"clear"}`), "Cleared 1 variation set(s).")
	if got := d.ask(`tool page_variations {"action":"list"}`); strings.TrimSpace(got) != "[]" {
		t.Fatalf("expected empty list after clear, got %s", got)
	}
}

func TestVariationsPersistAcrossReopen(t *testing.T) {
	ctx := t.Context()
	dbFile := filepath.Join(t.TempDir(), "weft.db")
	st, err := store.Open(ctx, dbFile)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Origin: "http://localhost:0", Secret: secret, Store: st, State: t.TempDir(), Program: os.Args[0], AppChanged: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.OpenProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.saveVariationSet(ctx, p.ID, "thread-1", "cards", "Card styles", []variation{
		{ID: "dense", Name: "Dense"},
		{ID: "airy", Name: "Airy"},
	}, "airy"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	_ = st.Close()

	st2, err := store.Open(ctx, dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	s2, err := New(Config{Origin: "http://localhost:0", Secret: secret, Store: st2, State: t.TempDir(), Program: os.Args[0], AppChanged: func(string) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	sets, err := s2.listVariations(ctx, p.ID, "thread-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(sets) != 1 || sets[0].ID != "cards" || sets[0].Active != "airy" || len(sets[0].Variants) != 3 {
		t.Fatalf("persisted sets = %+v", sets)
	}
	if got, err := s2.listVariations(ctx, p.ID, ""); err != nil || len(got) != 1 {
		t.Fatalf("listVariations(all) = %+v, %v (project %s)", got, err, strconv.FormatInt(p.ID, 10))
	}
}
