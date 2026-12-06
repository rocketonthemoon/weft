package app

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/rocketonthemoon/weft/internal/checkpoint"
	"github.com/rocketonthemoon/weft/internal/components"
	"github.com/rocketonthemoon/weft/internal/designsystem"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/types"
)

// committedSnapshot waits for checkpoint cp's commit and reads it back.
func committedSnapshot(t *testing.T, a *App, cp types.Checkpoint) checkpoint.Snapshot {
	t.Helper()
	a.Active().History.WaitForPendingCommits()
	var oid string
	for _, c := range a.Active().PublicCheckpoints(history.CheckpointFilter{Limit: 1000}) {
		if c.ID == cp.ID && c.Commit != nil {
			oid = *c.Commit
		}
	}
	if oid == "" {
		t.Fatalf("checkpoint %q has no commit", cp.Name)
	}
	repo, err := a.Projects.RepoOf(a.Active().StateSnapshot().ID)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := repo.Read(oid)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func snapJSON(s checkpoint.Snapshot) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Every checkpoint commits the document exactly as it was when the checkpoint was made, whatever kind of change
// came before it (the commit uses the published snapshot when it matches, and its layers' cached encodings).
func TestCheckpointCommitsMatchTheDocument(t *testing.T) {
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
	steps := []struct {
		name string
		do   func() error
	}{
		{"start", func() error { return nil }},
		{"edit", func() error {
			_, err := a.Active().UpdateNode(ctx, box.ID, map[string]any{"styles": map[string]any{"width": "123px"}}, "api", nil)
			return err
		}},
		{"edit again", func() error {
			_, err := a.Active().UpdateNode(ctx, box.ID, map[string]any{"styles": map[string]any{"width": "77px"}}, "api", nil)
			return err
		}},
		{"undo", func() error {
			if !a.Active().StepHistory(ctx, "api", "undo") {
				return fmt.Errorf("nothing to undo")
			}
			return nil
		}},
		{"redo", func() error {
			if !a.Active().StepHistory(ctx, "api", "redo") {
				return fmt.Errorf("nothing to redo")
			}
			return nil
		}},
		{"root css", func() error {
			_, err := a.Active().UpdateRootCss(ctx, designsystem.UpdateRootCssOptions{Vars: map[string]any{"--brand": "#123456"}}, "api")
			return err
		}},
		{"icon", func() error {
			_, err := a.Active().RegisterIcons(ctx, designsystem.RegisterIconsOptions{Name: "dot", SVG: `<svg viewBox="0 0 2 2"><circle cx="1" cy="1" r="1"/></svg>`}, "api")
			return err
		}},
		{"component", func() error {
			_, err := a.Active().CreateComponent(ctx, components.CreateOptions{Name: "Card", NodeID: box.ID}, "api")
			return err
		}},
		{"page", func() error {
			_, err := a.Active().CreatePage(ctx, "Second", "api")
			return err
		}},
		{"rename", func() error {
			_, err := a.RenameProject(ctx, a.Active().StateSnapshot().ID, "Renamed", "api")
			return err
		}},
		{"delete", func() error {
			_, err := a.Active().DeleteNode(ctx, box.ID, "api")
			return err
		}},
	}
	for _, st := range steps {
		if err := st.do(); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		want := snapJSON(checkpoint.DocToSnapshot(a.Active().StateSnapshot()))
		cp := a.Active().SaveCheckpoint(st.name, false, "manual")
		if got := snapJSON(committedSnapshot(t, a, cp)); got != want {
			t.Fatalf("after %s the checkpoint committed\n%s\nwant\n%s", st.name, got, want)
		}
	}
}

// A burst of checkpoints commits in the order the checkpoints were made, each with its own document.
func TestCheckpointBurstCommitsInOrder(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	ab, err := a.Active().CreateArtboard(ctx, CreateArtboardOpts{Name: "A", Width: 400, Height: 400}, "api")
	if err != nil {
		t.Fatal(err)
	}
	// Enough layers that each commit takes a while, so checkpoints made during a commit really do queue up.
	for i := range 300 {
		if _, err := a.Active().CreateNode(ctx, CreateNodeInput{ParentID: ab.ID, Tag: "div", Name: fmt.Sprintf("Box %d", i)}, "api", nil); err != nil {
			t.Fatal(err)
		}
	}
	const n = 60
	cps := make([]types.Checkpoint, n)
	for i := range n {
		if _, err := a.Active().UpdateNode(ctx, ab.ID, map[string]any{"name": fmt.Sprintf("A%d", i)}, "api", nil); err != nil {
			t.Fatal(err)
		}
		cps[i] = a.Active().SaveCheckpoint(fmt.Sprintf("cp%d", i), false, "manual")
	}
	a.Active().History.WaitForPendingCommits()
	repo, err := a.Projects.RepoOf(a.Active().StateSnapshot().ID)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := a.Projects.RepoDir(a.Active().StateSnapshot().ID)
	if err != nil {
		t.Fatal(err)
	}
	gitRepo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	commits := map[string]string{}
	for _, c := range a.Active().PublicCheckpoints(history.CheckpointFilter{Limit: 1000}) {
		if c.Commit != nil {
			commits[c.ID] = *c.Commit
		}
	}
	for i, cp := range cps {
		oid := commits[cp.ID]
		if oid == "" {
			t.Fatalf("cp%d has no commit", i)
		}
		snap, err := repo.Read(oid)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := snap.Nodes[ab.ID].Name, fmt.Sprintf("A%d", i); got != want {
			t.Errorf("cp%d committed name %q, want %q", i, got, want)
		}
		if i > 0 {
			c, err := gitRepo.CommitObject(plumbing.NewHash(oid))
			if err != nil {
				t.Fatal(err)
			}
			if len(c.ParentHashes) != 1 || c.ParentHashes[0].String() != commits[cps[i-1].ID] {
				t.Errorf("cp%d's parents are %v, want cp%d's commit %s", i, c.ParentHashes, i-1, commits[cps[i-1].ID])
			}
		}
	}
}
