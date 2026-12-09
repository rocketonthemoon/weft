package app

import (
	"context"
	"slices"
	"time"

	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

// Several projects can be open at once: each browser tab (and each agent) works in a project of its own.
// A project is opened when something uses it and closed again (its edits saved, its undo history kept for
// this run) when nothing has used it for a while, or when too many are open.
//
// The active project (Projects.ActiveID) is the one last opened with OpenProject: clients that don't name a
// project follow it, and it is never closed while active.

const (
	// DefaultMaxOpenProjects is how many projects stay open before the least recently used idle one closes.
	DefaultMaxOpenProjects = 10
	// DefaultProjectIdle is how long an unused project stays open.
	DefaultProjectIdle = 10 * time.Minute
	// closedUndoLimit is how many closed projects keep their undo history for this run.
	closedUndoLimit = 20
)

func (a *App) maxOpen() int {
	if a.cfg.MaxOpenProjects > 0 {
		return a.cfg.MaxOpenProjects
	}
	return DefaultMaxOpenProjects
}

func (a *App) projectIdle() time.Duration {
	if a.cfg.ProjectIdle > 0 {
		return a.cfg.ProjectIdle
	}
	return DefaultProjectIdle
}

// ID returns the project's id.
func (p *Project) ID() string { return p.id }

func (p *Project) touch() { p.lastUsed.Store(time.Now().UnixMilli()) }

// send emits an SSE event from one of the project's services: workspace-wide events go to every client,
// everything else to the clients showing this project.
func (p *Project) send(event string, data any) {
	switch event {
	case "activity", "projects", "fonts":
		p.SSE.SendEvent(event, data)
	default:
		p.SSE.SendProjectEvent(p.id, event, data)
	}
}

// Get returns project id if it is open, else nil. It doesn't open it.
func (a *App) Get(id string) *Project {
	if id == "" {
		return nil
	}
	a.projMu.Lock()
	defer a.projMu.Unlock()
	return a.open[id]
}

// OpenProjects returns the open projects.
func (a *App) OpenProjects() []*Project {
	a.projMu.Lock()
	defer a.projMu.Unlock()
	out := make([]*Project, 0, len(a.open))
	for _, p := range a.open {
		out = append(out, p)
	}
	return out
}

// Use opens project id if needed and holds it open until release is called. Every request and agent call
// that works in a project uses it this way.
func (a *App) Use(id string) (p *Project, release func(), err error) {
	p, err = a.open1(id, true)
	if err != nil {
		return nil, func() {}, err
	}
	return p, func() {
		p.touch()
		if p.uses.Add(-1) == 0 {
			a.trimOpen() // opened past the cap while every open project was in use
		}
	}, nil
}

// trimOpen closes the least recently used idle projects while more than the cap are open.
func (a *App) trimOpen() {
	a.projMu.Lock()
	victims := a.evictLocked()
	a.projMu.Unlock()
	for _, v := range victims {
		v.close(true)
	}
}

// Active returns the active project, opening it if needed; nil before the workspace is loaded.
func (a *App) Active() *Project {
	id := a.Projects.ActiveID()
	if id == "" {
		return nil
	}
	p, err := a.open1(id, false)
	if err != nil {
		return nil
	}
	return p
}

// ProjectOfNode returns the open project holding layer (or page) id, or nil.
func (a *App) ProjectOfNode(id string) *Project {
	for _, p := range a.OpenProjects() {
		if doc := p.PublishedState(); doc != nil && doc.Nodes[id] != nil {
			return p
		}
	}
	return nil
}

func (a *App) load(id string) (*Project, error) { return a.open1(id, false) }

// open1 returns open project id, reading it from disk first if it isn't open. With acquire, it counts a
// use before anything can close it (see Use).
func (a *App) open1(id string, acquire bool) (*Project, error) {
	for {
		a.projMu.Lock()
		if p := a.open[id]; p != nil {
			if acquire {
				p.uses.Add(1)
			}
			p.touch()
			a.projMu.Unlock()
			return p, nil
		}
		if a.loading == nil {
			a.loading = map[string]chan struct{}{}
		}
		if ch := a.loading[id]; ch != nil {
			a.projMu.Unlock()
			<-ch // someone else is opening it
			continue
		}
		ch := make(chan struct{})
		a.loading[id] = ch
		a.projMu.Unlock()

		p, err := a.build(id)

		a.projMu.Lock()
		delete(a.loading, id)
		close(ch)
		if err != nil {
			a.projMu.Unlock()
			return nil, err
		}
		if acquire {
			p.uses.Add(1)
		}
		a.open[id] = p
		victims := a.evictLocked()
		a.projMu.Unlock()
		for _, v := range victims {
			v.close(true)
		}
		return p, nil
	}
}

// build reads project id and wires a Project around it. Runs without projMu: loading the history can call
// back into the workspace.
func (a *App) build(id string) (*Project, error) {
	if _, err := a.Projects.MetaOf(id); err != nil {
		return nil, err
	}
	doc, err := a.Projects.ReadProject(id)
	if err != nil {
		return nil, err
	}
	p := a.newProject(id)
	p.wireServices(p.docHelpers())

	a.projMu.Lock()
	st, kept := a.closedUndo[id]
	delete(a.closedUndo, id)
	a.undoOrder = slices.DeleteFunc(a.undoOrder, func(s string) bool { return s == id })
	a.projMu.Unlock()

	p.docMu.Lock()
	if kept {
		p.History.AttachUndo(id, st)
	}
	loadExtras := p.History.PrepareProjectHistory(id, doc)
	p.state = doc
	p.publishSnapshotLocked()
	loadExtras()
	p.docMu.Unlock()
	p.Presence.Start()
	p.touch()
	return p, nil
}

// evictLocked removes the least recently used idle projects while more than maxOpen are open and returns
// them for closing (outside projMu). The active project, projects in use and projects a client shows stay.
func (a *App) evictLocked() []*Project {
	if len(a.open) <= a.maxOpen() {
		return nil
	}
	active := a.Projects.ActiveID()
	var idle []*Project
	for id, p := range a.open {
		if id != active && p.uses.Load() == 0 && !a.SSE.Watching(id) {
			idle = append(idle, p)
		}
	}
	slices.SortFunc(idle, func(x, y *Project) int { return int(x.lastUsed.Load() - y.lastUsed.Load()) })
	var out []*Project
	for _, p := range idle {
		if len(a.open) <= a.maxOpen() {
			break
		}
		delete(a.open, p.id)
		out = append(out, p)
	}
	return out
}

// close shuts project p down. With save its edits are written and its undo history kept for when it is
// opened again; without (it is being deleted) both are dropped.
func (p *Project) close(save bool) {
	if !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.Presence.Close()
	p.docMu.Lock()
	var (
		st   history.UndoStash
		kept bool
	)
	if save {
		st, kept = p.History.DetachUndo(p.state)
	}
	p.docMu.Unlock()
	p.History.WaitForPendingCommits()
	if save {
		_ = p.Projects.FlushWrites()
	}
	p.History.Close()
	p.SSE.ForgetProject(p.id)
	p.Linked.Invalidate()
	if kept {
		a := p.App
		a.projMu.Lock()
		a.closedUndo[p.id] = st
		a.undoOrder = append(a.undoOrder, p.id)
		for len(a.undoOrder) > closedUndoLimit {
			delete(a.closedUndo, a.undoOrder[0])
			a.undoOrder = a.undoOrder[1:]
		}
		a.projMu.Unlock()
	}
}

// CloseIdle closes the projects nothing has used for longer than idle. Returns how many it closed.
func (a *App) CloseIdle(idle time.Duration) int {
	cutoff := time.Now().Add(-idle).UnixMilli()
	active := a.Projects.ActiveID()
	a.projMu.Lock()
	var victims []*Project
	for id, p := range a.open {
		if id != active && p.uses.Load() == 0 && p.lastUsed.Load() < cutoff && !a.SSE.Watching(id) {
			delete(a.open, id)
			victims = append(victims, p)
		}
	}
	a.projMu.Unlock()
	for _, p := range victims {
		p.close(true)
	}
	return len(victims)
}

func (a *App) startIdleSweep() {
	a.stopIdle = make(chan struct{})
	a.idleDone = make(chan struct{})
	idle := a.projectIdle()
	every := min(time.Minute, idle/2)
	go func() {
		defer close(a.idleDone)
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-a.stopIdle:
				return
			case <-t.C:
				a.CloseIdle(idle)
			}
		}
	}()
}

func (a *App) stopIdleSweep() {
	if a.stopIdle == nil {
		return
	}
	close(a.stopIdle)
	<-a.idleDone
	a.stopIdle = nil
}

// activated tells the clients that follow the active project that project id is now active.
func (a *App) activated(id, source string) {
	p := a.Get(id)
	if p == nil {
		return
	}
	p.docMu.Lock()
	p.publishSnapshotLocked()
	doc := p.state
	a.SSE.BroadcastState(source, doc)
	comments := []types.Comment{}
	if doc != nil && doc.Comments != nil {
		comments = doc.Comments
	}
	p.send("comments", map[string]any{"comments": comments})
	p.docMu.Unlock()
	p.History.SendHistory()
	p.send("presence", p.Presence.Payload())
	a.wsHistory.SendActivity(true)
}

// renameOpen renames open project id's document; false if it isn't open.
func (a *App) renameOpen(id, name, source string) bool {
	p := a.Get(id)
	if p == nil {
		return false
	}
	p.docMu.Lock()
	defer p.docMu.Unlock()
	if p.state == nil {
		return false
	}
	p.state.Name = name
	// The broadcast publishes the snapshot the scheduled write serialises, so it goes first.
	p.publishSnapshotLocked()
	a.SSE.BroadcastPatch(source, p.state, nil, p.state.Version)
	a.Projects.Persist(id, p.PublishedState, true)
	return true
}

// setDesignDocOpen sets LinkedDesignDocID on open project id and broadcasts it; false if not open.
func (a *App) setDesignDocOpen(id, designDocID, source string) bool {
	p := a.Get(id)
	if p == nil {
		return false
	}
	p.docMu.Lock()
	defer p.docMu.Unlock()
	if p.state == nil {
		return false
	}
	p.state.LinkedDesignDocID = designDocID
	p.publishSnapshotLocked()
	a.SSE.BroadcastPatch(source, p.state, nil, p.state.Version)
	a.Projects.Persist(id, p.PublishedState, true)
	return true
}

// drop closes open project id without saving it: it is being deleted.
func (a *App) drop(id string) {
	a.projMu.Lock()
	p := a.open[id]
	delete(a.open, id)
	delete(a.closedUndo, id)
	a.undoOrder = slices.DeleteFunc(a.undoOrder, func(s string) bool { return s == id })
	a.projMu.Unlock()
	if p != nil {
		p.close(false)
	}
}

// AllActivitySessions returns recent activity sessions across the workspace's projects.
func (a *App) AllActivitySessions() []types.ActivitySession {
	return a.wsHistory.AllActivitySessions()
}

// RevertActivitySession reverts activity session sid in whichever project it belongs to, and makes that
// project the active one (clients following it switch there to see the result).
func (a *App) RevertActivitySession(ctx context.Context, sid, mode string, force bool, source string) (history.SessionRevertResult, error) {
	target := ""
	for _, meta := range a.Projects.GetWorkspaceProjects() {
		list, err := a.Projects.SessionsOf(meta.ID)
		if err != nil {
			continue
		}
		for _, s := range list {
			if s.ID == sid {
				target = meta.ID
				break
			}
		}
		if target != "" {
			break
		}
	}
	if target == "" {
		return history.SessionRevertResult{}, model.NewHttpError(404, `Session "`+sid+`" not found`)
	}
	p, release, err := a.Use(target)
	if err != nil {
		return history.SessionRevertResult{}, err
	}
	defer release()
	if a.Projects.ActiveID() != target {
		if _, err := a.OpenProject(ctx, target, source); err != nil {
			return history.SessionRevertResult{}, err
		}
	}
	p.docMu.Lock()
	defer p.docMu.Unlock()
	return p.History.RevertActivitySession(ctx, sid, mode, force, source)
}

type projectCtxKey struct{}

// WithProject returns ctx carrying project p: the project a request or agent call works in.
func WithProject(ctx context.Context, p *Project) context.Context {
	return context.WithValue(ctx, projectCtxKey{}, p)
}

// ProjectFrom returns the project ctx carries (see WithProject), else the active project.
func (a *App) ProjectFrom(ctx context.Context) *Project {
	if p, ok := ctx.Value(projectCtxKey{}).(*Project); ok && p != nil {
		return p
	}
	return a.Active()
}
