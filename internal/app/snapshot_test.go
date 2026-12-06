package app

import (
	"context"
	"testing"

	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/types"
)

// An edit publishes a snapshot that shares every untouched layer with the previous one and carries a fresh
// copy of the edited layer; earlier snapshots are never modified.
func TestEditPublishesIncrementalSnapshot(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "A", Width: 400, Height: 400}, "api")
	if err != nil {
		t.Fatal(err)
	}
	box, err := a.Active().CreateNode(ctx, CreateNodeInput{ParentID: ab.ID, Tag: "div", Name: "Box"}, "api", nil)
	if err != nil {
		t.Fatal(err)
	}
	before := a.Active().PublishedState()
	if _, err := a.Active().UpdateNode(ctx, box.ID, map[string]any{"styles": map[string]any{"width": "123px"}}, "api", nil); err != nil {
		t.Fatal(err)
	}
	after := a.Active().PublishedState()
	if after == before {
		t.Fatal("no new snapshot was published")
	}
	if after.Nodes[ab.ID] != before.Nodes[ab.ID] {
		t.Error("an untouched layer was re-cloned")
	}
	if after.Nodes[box.ID] == before.Nodes[box.ID] {
		t.Error("the edited layer is shared with the previous snapshot")
	}
	if got := after.Nodes[box.ID].Styles["width"]; got != "123px" {
		t.Errorf("published width = %q, want 123px", got)
	}
	if got := before.Nodes[box.ID].Styles["width"]; got == "123px" {
		t.Error("the previous snapshot was modified")
	}
	a.Active().docMu.Lock()
	live := a.Active().state.Nodes[box.ID]
	a.Active().docMu.Unlock()
	if live == after.Nodes[box.ID] {
		t.Error("the snapshot shares the live layer")
	}
}

// A change that bypasses the history tracker is caught by VerifySnapshots rather than published stale.
func TestVerifySnapshotsCatchesUntrackedChange(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "A", Width: 400, Height: 400}, "api")
	if err != nil {
		t.Fatal(err)
	}
	a.Active().docMu.Lock()
	defer a.Active().docMu.Unlock()
	a.Active().state.Nodes[ab.ID].Name = "changed behind history's back"
	defer func() {
		if recover() == nil {
			t.Fatal("VerifySnapshots did not catch the untracked change")
		}
	}()
	a.Active().publishPatchLocked(&types.Patch{}) // a step that names no layers
}

// Undo, redo and jumps publish incrementally too: across steps that change layers, pages, root CSS, icons and
// components, every move publishes a snapshot equal to the document (VerifySnapshots panics otherwise) that
// shares the layers the move didn't touch.
func TestHistoryMovesPublishIncrementalSnapshots(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "A", Width: 400, Height: 400}, "api")
	if err != nil {
		t.Fatal(err)
	}
	box, err := a.Active().CreateNode(ctx, CreateNodeInput{ParentID: ab.ID, Tag: "div", Name: "Box"}, "api", nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "Untouched", Width: 400, Height: 400}, "api")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().UpdateNode(ctx, box.ID, map[string]any{"styles": map[string]any{"width": "10px"}}, "api", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().UpdateRootCss(ctx, designsystem.UpdateRootCssOptions{Vars: map[string]any{"--brand": "#123456"}}, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().RegisterIcons(ctx, designsystem.RegisterIconsOptions{Name: "dot", SVG: `<svg viewBox="0 0 2 2"><circle cx="1" cy="1" r="1"/></svg>`}, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().CreateComponent(ctx, components.CreateOptions{Name: "Card", NodeID: box.ID}, "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().CreatePage(ctx, "Second", "api"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Active().DeleteNode(ctx, box.ID, "api"); err != nil {
		t.Fatal(err)
	}
	last := len(a.Active().HistoryPayload().Entries) - 1

	before := a.Active().PublishedState()
	if !a.Active().StepHistory(ctx, "api", "undo") {
		t.Fatal("nothing to undo")
	}
	if after := a.Active().PublishedState(); after.Nodes[other.ID] != before.Nodes[other.ID] {
		t.Error("undo re-cloned a layer it didn't touch")
	}
	for _, target := range []int{-1, last, 2, 0, last - 2, -1, last} {
		if _, err := a.Active().JumpHistory(ctx, "api", target); err != nil {
			t.Fatalf("jump to %d: %v", target, err)
		}
	}
	for range last + 1 {
		a.Active().StepHistory(ctx, "api", "undo")
	}
	for range last + 1 {
		a.Active().StepHistory(ctx, "api", "redo")
	}
}
