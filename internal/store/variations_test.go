package store

import (
	"path/filepath"
	"testing"
)

func TestVariationsSurviveReopenAndCascade(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "weft.db")
	s := openTest(t, file)

	p, err := s.OpenProject(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveThread(ctx, p.ID, Thread{ID: "t1", Agent: "a", Title: "Hero", Updated: 1, Body: "{}"}); err != nil {
		t.Fatal(err)
	}
	const variants = `[{"id":"original","name":"Original"},{"id":"compact","name":"Compact"}]`
	if err := s.SaveVariationSet(ctx, p.ID, VariationSet{
		ID:       "hero",
		Thread:   "t1",
		Title:    "Hero options",
		Variants: variants,
		Active:   "compact",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s = openTest(t, file)
	defer func() { _ = s.Close() }()
	got, err := s.VariationSets(ctx, p.ID, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "hero" || got[0].Active != "compact" || got[0].Title != "Hero options" {
		t.Fatalf("unexpected sets after reopen: %+v", got)
	}

	if ok, err := s.SelectVariation(ctx, p.ID, "t1", "hero", "original"); err != nil || !ok {
		t.Fatalf("SelectVariation = %v, %v", ok, err)
	}
	if ok, err := s.SelectVariation(ctx, p.ID, "other", "hero", "original"); err != nil || ok {
		t.Fatalf("cross-thread SelectVariation should be false: %v, %v", ok, err)
	}

	if err := s.RemoveThread(ctx, "t1"); err != nil {
		t.Fatal(err)
	}
	got, err = s.VariationSets(ctx, p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected cascade delete on RemoveThread, got %+v", got)
	}
}
