package app

import (
	"context"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/projects"
)

func createOpen(t *testing.T, a *App, name string) *Project {
	t.Helper()
	ref, err := a.CreateProject(context.Background(), name, projects.CreateProjectOpts{})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	p, release, err := a.Use(ref.ID)
	if err != nil {
		t.Fatalf("use %s: %v", name, err)
	}
	release()
	return p
}

func addArtboard(t *testing.T, p *Project) string {
	t.Helper()
	page := p.PublishedState().Pages[0]
	n, err := p.CreateNode(context.Background(), CreateNodeInput{ParentID: page, Tag: "div"}, "api", nil)
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	return n.ID
}

// Beyond MaxOpenProjects the least recently used idle project closes; it keeps its edits and its undo history.
func TestOpenProjectsAreCappedAndKeepUndo(t *testing.T) {
	a := newTestApp(t, func(c *Config) { c.MaxOpenProjects = 2 })
	ctx := context.Background()

	pa := createOpen(t, a, "A")
	idA := pa.ID()
	node := addArtboard(t, pa)
	time.Sleep(2 * time.Millisecond)
	createOpen(t, a, "B")
	time.Sleep(2 * time.Millisecond)
	createOpen(t, a, "C")

	if n := len(a.OpenProjects()); n > 2 {
		t.Fatalf("%d projects open, want at most 2", n)
	}
	if a.Get(idA) != nil {
		t.Fatal("A (least recently used) is still open")
	}
	if !pa.closed.Load() {
		t.Fatal("A was not closed")
	}

	// Reopened, A has its artboard and can undo it.
	p, release, err := a.Use(idA)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if p.PublishedState().Nodes[node] == nil {
		t.Fatal("A lost its artboard when it closed")
	}
	if !p.StepHistory(ctx, "api", "undo") {
		t.Fatal("A lost its undo history when it closed")
	}
	if p.PublishedState().Nodes[node] != nil {
		t.Fatal("undo in reopened A did not remove the artboard")
	}
}

// A project in use is never closed, and the active project stays open however idle.
func TestIdleProjectsClose(t *testing.T) {
	a := newTestApp(t)
	pa := createOpen(t, a, "A")
	pb := createOpen(t, a, "B")
	pc := createOpen(t, a, "C")
	if _, err := a.OpenProject(context.Background(), pc.ID(), "api"); err != nil {
		t.Fatal(err)
	}
	_, release, err := a.Use(pb.ID())
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	a.CloseIdle(time.Millisecond)
	if a.Get(pa.ID()) != nil {
		t.Fatal("idle A is still open")
	}
	if a.Get(pb.ID()) == nil {
		t.Fatal("B, in use, was closed")
	}
	if a.Get(pc.ID()) == nil {
		t.Fatal("C, the active project, was closed")
	}
	release()
}

// Deleting an open project closes it without saving it back.
func TestDeletingAnOpenProjectClosesIt(t *testing.T) {
	a := newTestApp(t)
	pa := createOpen(t, a, "A")
	createOpen(t, a, "B")
	if _, err := a.DeleteProject(context.Background(), pa.ID(), "api"); err != nil {
		t.Fatal(err)
	}
	if a.Get(pa.ID()) != nil || !pa.closed.Load() {
		t.Fatal("the deleted project is still open")
	}
	if _, _, err := a.Use(pa.ID()); err == nil {
		t.Fatal("a deleted project could be opened")
	}
}

// Edits in one open project don't touch another, and each has its own undo.
func TestOpenProjectsAreIsolated(t *testing.T) {
	a := newTestApp(t)
	ctx := context.Background()
	pa := createOpen(t, a, "A")
	pb := createOpen(t, a, "B")
	na := addArtboard(t, pa)
	nb := addArtboard(t, pb)
	if pa.PublishedState().Nodes[nb] != nil || pb.PublishedState().Nodes[na] != nil {
		t.Fatal("an edit landed in the other project")
	}
	if !pa.StepHistory(ctx, "api", "undo") {
		t.Fatal("undo in A failed")
	}
	if pa.PublishedState().Nodes[na] != nil {
		t.Fatal("undo in A did not undo A's edit")
	}
	if pb.PublishedState().Nodes[nb] == nil {
		t.Fatal("undo in A undid B's edit")
	}
	if a.ProjectOfNode(nb) != pb {
		t.Fatal("ProjectOfNode did not find B")
	}
}
