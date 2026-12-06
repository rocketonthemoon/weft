package app

import (
	"context"
	"slices"
	"sync"

	"github.com/rocketonthemoon/weft/internal/types"
)

// Each agent (MCP client) has a project of its own: the one it last opened or created. It starts in the active
// project. Opening a project as an agent changes only that agent's project and gives the project a tab in the
// background of the user's windows ("agent-project" event): the user's view doesn't move.

const maxAgentProjects = 256

type agentProjects struct {
	mu    sync.Mutex
	byKey map[string]string
	order []string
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
	}
	return p.StateSnapshot(), nil
}
