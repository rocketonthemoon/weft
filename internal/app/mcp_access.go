package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/presence"
)

// mcpAccessFile holds the workspace's agent-access preference, next to workspace.json.
const mcpAccessFile = "mcp-access.json"

type mcpAccess struct {
	once     sync.Once
	mu       sync.Mutex
	disabled bool
}

type mcpAccessDisk struct {
	Enabled bool `json:"enabled"`
}

func (a *App) mcpAccessPath() string {
	if a.cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(a.cfg.DataDir, mcpAccessFile)
}

func (a *App) loadMCPAccess() {
	a.mcpAccess.once.Do(func() {
		p := a.mcpAccessPath()
		if p == "" {
			return
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return
		}
		var d mcpAccessDisk
		if json.Unmarshal(raw, &d) == nil {
			a.mcpAccess.disabled = !d.Enabled
		}
	})
}

// MCPEnabled reports whether agents may use the MCP endpoint. It is on unless the user turned it off in Settings.
func (a *App) MCPEnabled() bool {
	a.loadMCPAccess()
	a.mcpAccess.mu.Lock()
	defer a.mcpAccess.mu.Unlock()
	return !a.mcpAccess.disabled
}

// SetMCPEnabled turns agent access on or off and remembers the choice for this workspace.
func (a *App) SetMCPEnabled(enabled bool) error {
	a.loadMCPAccess()
	a.mcpAccess.mu.Lock()
	defer a.mcpAccess.mu.Unlock()
	if p := a.mcpAccessPath(); p != "" {
		raw, _ := json.MarshalIndent(mcpAccessDisk{Enabled: enabled}, "", "  ")
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	a.mcpAccess.disabled = !enabled
	return nil
}

// MCPAgents lists the agents that have connected over MCP, most recently seen first.
func (a *App) MCPAgents() []presence.AgentSession {
	p := a.Active()
	if p == nil {
		return []presence.AgentSession{}
	}
	out := []presence.AgentSession{}
	for _, s := range p.Presence.SnapshotSessions() {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SeenAt > out[j].SeenAt })
	return out
}

// ForgetMCPAgent drops an agent's session, its cursor and activity. A client that calls again reconnects.
func (a *App) ForgetMCPAgent(id string) error {
	p := a.Active()
	if p == nil || !p.Presence.DeleteSessionByID(id) {
		return model.NewHttpError(404, "Agent not found")
	}
	return nil
}
