package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/projects"
	"github.com/rocketonthemoon/weft/internal/types"
)

func diskDoc(t *testing.T, a *App, id string) *types.Doc {
	t.Helper()
	if err := a.Projects.FlushWrites(); err != nil {
		t.Fatal(err)
	}
	f, err := a.Projects.ProjectFile(id)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f)
	if err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	var d types.Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	return &d
}

func countNamed(d *types.Doc, prefix string) int {
	n := 0
	for _, l := range d.Nodes {
		if len(l.Name) >= len(prefix) && l.Name[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}

// Many projects edited at once, while projects keep closing (a small cap and an aggressive idle sweep): every
// edit lands in its own project, is saved, and undo stays per project. Run with -race.
func TestConcurrentEditsAcrossProjects(t *testing.T) {
	const nProjects, perProject = 8, 12
	a := newTestApp(t, func(c *Config) { c.MaxOpenProjects = 3 })
	ctx := context.Background()

	ids := make([]string, nProjects)
	for i := range ids {
		ref, err := a.CreateProject(ctx, fmt.Sprintf("P%d", i), projects.CreateProjectOpts{})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = ref.ID
	}

	stop := make(chan struct{})
	sweeper := make(chan struct{})
	go func() { // closes whatever is idle, as often as it can
		defer close(sweeper)
		for {
			select {
			case <-stop:
				return
			default:
				a.CloseIdle(0)
				time.Sleep(time.Millisecond)
			}
		}
	}()

	var wg sync.WaitGroup
	errs := make(chan error, nProjects*perProject)
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range perProject {
				p, release, err := a.Use(id)
				if err != nil {
					errs <- err
					return
				}
				page := p.PublishedState().Pages[0]
				name := fmt.Sprintf("P%d-n%d", i, j)
				if _, err := p.CreateNode(ctx, CreateNodeInput{ParentID: page, Tag: "div", Name: name}, "api", nil); err != nil {
					errs <- err
				}
				// Every third edit is undone: the undo must hit this project's last edit.
				if j%3 == 2 && !p.StepHistory(ctx, "api", "undo") {
					errs <- fmt.Errorf("undo in %s failed", id)
				}
				release()
			}
		}()
	}
	wg.Wait()
	close(stop)
	<-sweeper
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := len(a.OpenProjects()); n > 3 {
		t.Errorf("%d projects open, cap is 3", n)
	}

	want := perProject - perProject/3
	for i, id := range ids {
		d := diskDoc(t, a, id)
		prefix := fmt.Sprintf("P%d-", i)
		if got := countNamed(d, prefix); got != want {
			t.Errorf("project %d: %d layers saved, want %d", i, got, want)
		}
		for j := range nProjects {
			if j != i && countNamed(d, fmt.Sprintf("P%d-", j)) > 0 {
				t.Errorf("project %d holds layers of project %d", i, j)
			}
		}
	}
}

// A project closed for being idle has its last edit on disk, and a restart (a new App on the same folder) sees it.
func TestClosedProjectsAreSaved(t *testing.T) {
	dir := t.TempDir()
	a := newTestApp(t, func(c *Config) { c.DataDir = dir })
	pa := createOpen(t, a, "A")
	createOpen(t, a, "B") // active, so A can close
	node := addArtboard(t, pa)
	a.CloseIdle(0)
	if a.Get(pa.ID()) != nil {
		t.Fatal("A did not close")
	}
	if diskDoc(t, a, pa.ID()).Nodes[node] == nil {
		t.Fatal("A's last edit was not saved when it closed")
	}
	if err := a.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	b := newTestApp(t, func(c *Config) { c.DataDir = dir })
	p, release, err := b.Use(pa.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if p.PublishedState().Nodes[node] == nil {
		t.Fatal("after a restart A lost its artboard")
	}
}

// Opening far more projects than the cap keeps memory bounded: at most the cap stay open, closed ones are
// shut down and drop their live-update baselines, and only the most recent closed ones keep undo history.
func TestOpeningManyProjectsStaysBounded(t *testing.T) {
	const max = 4
	a := newTestApp(t, func(c *Config) { c.MaxOpenProjects = max })
	var all []*Project
	for i := range closedUndoLimit + 10 {
		p := createOpen(t, a, fmt.Sprintf("M%d", i))
		addArtboard(t, p)
		all = append(all, p)
		if n := len(a.OpenProjects()); n > max {
			t.Fatalf("after %d projects, %d open (cap %d)", i+1, n, max)
		}
	}
	closed := 0
	for _, p := range all {
		if p.closed.Load() {
			closed++
			if a.Get(p.ID()) != nil {
				t.Errorf("closed project %s still listed as open", p.ID())
			}
		}
	}
	if closed < len(all)-max {
		t.Errorf("%d of %d projects closed, want at least %d", closed, len(all), len(all)-max)
	}
	a.SSE.mu.Lock()
	baselines := len(a.SSE.baselines)
	a.SSE.mu.Unlock()
	if baselines > max+1 {
		t.Errorf("%d live-update baselines kept for %d open projects", baselines, max)
	}
	a.projMu.Lock()
	kept := len(a.closedUndo)
	a.projMu.Unlock()
	if kept > closedUndoLimit {
		t.Errorf("undo history kept for %d closed projects, limit %d", kept, closedUndoLimit)
	}
}
