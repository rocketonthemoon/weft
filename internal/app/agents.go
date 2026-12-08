package app

import (
	"context"
	"slices"
	"sync"

	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/types"
)

// Each agent (MCP client) has a project of its own: the one it last opened or created. It starts in the active
// project. Opening a project as an agent changes only that agent's project and gives the project a tab in the
// background of the user's windows ("agent-project" event): the user's view doesn't move.
// Similarly, while an agent is mid-task on a project page, its working page stays pinned to that page so user
// viewport switches never hijack artboard creation or default reads onto another page without notice.

const (
	maxAgentProjects = 256
	maxAgentPages    = 512
)

type agentPageKey struct {
	agent   string
	project string
}

type agentProjects struct {
	mu         sync.Mutex
	byKey      map[string]string
	order      []string
	pagesByKey map[agentPageKey]string
	pageOrder  []agentPageKey
}

type agentKeyCtx struct{}

// WithAgent returns ctx marking the call as made by the agent known by key (presence.AgentKey).
func WithAgent(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, agentKeyCtx{}, key)
}

// AgentFrom returns the key of the agent ctx carries, or "".
func AgentFrom(ctx context.Context) string {
	k, _ := ctx.Value(agentKeyCtx{}).(string)
	return k
}

func agentKeyFromCtx(ctx context.Context) string {
	if k := AgentFrom(ctx); k != "" {
		return k
	}
	if store := history.MCPFromContext(ctx); store != nil && store.Agent != nil && store.Agent.ID != "" {
		return "mcp:" + store.Agent.ID
	}
	return ""
}

func (a *App) agentPage(key, projectID string) string {
	if key == "" || projectID == "" {
		return ""
	}
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	return a.agents.pagesByKey[agentPageKey{agent: key, project: projectID}]
}

func (a *App) setAgentPage(ctx context.Context, projectID, pageID string) {
	key := agentKeyFromCtx(ctx)
	if key == "" || projectID == "" || pageID == "" {
		return
	}
	k := agentPageKey{agent: key, project: projectID}
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.pagesByKey == nil {
		a.agents.pagesByKey = map[agentPageKey]string{}
	}
	if _, ok := a.agents.pagesByKey[k]; ok {
		a.agents.pageOrder = slices.DeleteFunc(a.agents.pageOrder, func(x agentPageKey) bool { return x == k })
	}
	a.agents.pagesByKey[k] = pageID
	a.agents.pageOrder = append(a.agents.pageOrder, k)
	for len(a.agents.pageOrder) > maxAgentPages {
		delete(a.agents.pagesByKey, a.agents.pageOrder[0])
		a.agents.pageOrder = a.agents.pageOrder[1:]
	}
}

func (a *App) pinAgentPageIfUnset(ctx context.Context, projectID, pageID string) {
	key := agentKeyFromCtx(ctx)
	if key == "" || projectID == "" || pageID == "" {
		return
	}
	if a.agentPage(key, projectID) == "" {
		a.setAgentPage(ctx, projectID, pageID)
	}
}

func (a *App) clearAgentPage(ctx context.Context, projectID string) {
	key := agentKeyFromCtx(ctx)
	if key == "" || projectID == "" {
		return
	}
	k := agentPageKey{agent: key, project: projectID}
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.pagesByKey != nil {
		delete(a.agents.pagesByKey, k)
		a.agents.pageOrder = slices.DeleteFunc(a.agents.pageOrder, func(x agentPageKey) bool { return x == k })
	}
}

func (a *App) resolveAgentPageLocked(ctx context.Context, projectID string, s *types.Doc) string {
	if s == nil {
		return ""
	}
	key := agentKeyFromCtx(ctx)
	if key == "" {
		return s.RootID
	}
	if pid := a.agentPage(key, projectID); pid != "" && slices.Contains(s.Pages, pid) && s.Nodes[pid] != nil {
		return pid
	}
	if s.RootID != "" {
		a.setAgentPage(ctx, projectID, s.RootID)
	}
	return s.RootID
}

// PinAgentPageIfUnset binds the caller agent to pageID if it does not yet have a pinned page on this project.
func (p *Project) PinAgentPageIfUnset(ctx context.Context, pageID string) {
	p.App.pinAgentPageIfUnset(ctx, p.id, pageID)
}

// ResolvePageID returns the effective page id for the caller (an agent's pinned page if set, else UI RootID).
func (p *Project) ResolvePageID(ctx context.Context) string {
	s := p.PublishedState()
	if s == nil {
		return ""
	}
	return p.App.resolveAgentPageLocked(ctx, p.id, s)
}

// ClearAgentPage releases any page pin held by the caller agent on this project.
func (p *Project) ClearAgentPage(ctx context.Context) {
	p.App.clearAgentPage(ctx, p.id)
}

// PageMismatch reports whether an MCP agent operated on targetPageID while the UI viewport shows a different page.
func (p *Project) PageMismatch(ctx context.Context, targetPageID string) (uiPageID, uiPageName, targetPageName string, mismatch bool) {
	if agentKeyFromCtx(ctx) == "" || targetPageID == "" {
		return "", "", "", false
	}
	s := p.PublishedState()
	if s == nil || s.RootID == "" || s.RootID == targetPageID {
		return "", "", "", false
	}
	if n := s.Nodes[s.RootID]; n != nil {
		uiPageName = n.Name
	}
	if n := s.Nodes[targetPageID]; n != nil {
		targetPageName = n.Name
	}
	return s.RootID, uiPageName, targetPageName, true
}

// AgentProject returns the project agent key works in: the one it last opened, if it still exists, else the
// active project.
func (a *App) AgentProject(key string) string {
	a.agents.mu.Lock()
	id := a.agents.byKey[key]
	a.agents.mu.Unlock()
	if id != "" {
		if _, err := a.Projects.MetaOf(id); err == nil {
			return id
		}
		a.agents.mu.Lock()
		if a.agents.byKey[key] == id {
			delete(a.agents.byKey, key)
		}
		a.agents.mu.Unlock()
	}
	return a.Projects.ActiveID()
}

func (a *App) setAgentProject(key, id string) {
	a.agents.mu.Lock()
	defer a.agents.mu.Unlock()
	if a.agents.byKey == nil {
		a.agents.byKey = map[string]string{}
	}
	if _, ok := a.agents.byKey[key]; ok {
		a.agents.order = slices.DeleteFunc(a.agents.order, func(k string) bool { return k == key })
	}
	a.agents.byKey[key] = id
	a.agents.order = append(a.agents.order, key)
	for len(a.agents.order) > maxAgentProjects {
		delete(a.agents.byKey, a.agents.order[0])
		a.agents.order = a.agents.order[1:]
	}
}

// AgentOpenEvent is the "agent-project" event: an agent started working in project ProjectID.
type AgentOpenEvent struct {
	ProjectID string `json:"projectId"`
	AgentID   string `json:"agentId,omitempty"`
	AgentName string `json:"agentName,omitempty"`
	Color     string `json:"color,omitempty"`
}

// OpenProjectFor opens project id for the caller. An agent (see WithAgent) moves to it alone, and the user's
// windows give it a background tab; anyone else makes it the active project, as OpenProject does.
func (a *App) OpenProjectFor(ctx context.Context, id, source string) (*types.Doc, error) {
	key := AgentFrom(ctx)
	if key == "" {
		return a.OpenProject(ctx, id, source)
	}
	p, release, err := a.Use(id)
	if err != nil {
		return nil, err
	}
	defer release()
	a.setAgentProject(key, id)
	ev := AgentOpenEvent{ProjectID: id}
	cur := a.ProjectFrom(ctx)
	if cur != nil {
		if s := cur.Presence.AgentByKey(key); s != nil {
			ev.AgentID, ev.AgentName, ev.Color = s.ID, s.Name, s.Color
		}
	}
	a.SSE.SendEvent("agent-project", ev)
	// It left the project it was in: it no longer shows as working there.
	if cur != nil && cur != p {
		cur.Presence.Leave(key)
		a.clearAgentPage(ctx, cur.id)
	}
	return p.StateSnapshot(), nil
}
