package agent

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"

	acp "github.com/coder/acp-go-sdk"
)

// quiet is for a question that needs no files and no thread. It refuses everything an agent could ask for.
type quiet struct {
	client
	mu   sync.Mutex
	text strings.Builder
}

var errQuiet = acp.NewInvalidParams(map[string]string{"error": "Answer from what is in the request. There are no files and no commands here."})

func (q *quiet) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, errQuiet
}

func (q *quiet) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, errQuiet
}

func (q *quiet) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, errQuiet
}

func (q *quiet) RequestPermission(context.Context, acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{Outcome: "cancelled"}}}, nil
}

func (q *quiet) quotaTold(Quota) {}

func (q *quiet) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	if c := n.Update.AgentMessageChunk; c != nil && c.Content.Text != nil {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.text.Len() < 64<<10 {
			q.text.WriteString(c.Content.Text.Text)
		}
	}
	return nil
}

// Once asks an agent something and gives its answer. It works in an empty folder, so the project stays as it is.
func (m *Manager) Once(ctx context.Context, agent, text string) (string, error) {
	c, err := m.Agents.Get(agent)
	if err != nil {
		return "", err
	}
	env, err := environment(c, m.Agents.Secret)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "weft-ask-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	q := &quiet{client: client{m, newThread("", agent)}}
	p, err := launch(ctx, c, dir, env, q)
	if err != nil {
		return "", Refused(plain(err))
	}
	defer p.stop()
	s, err := p.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: dir, McpServers: []acp.McpServer{}})
	if err == nil {
		_, err = p.conn.Prompt(ctx, acp.PromptRequest{SessionId: s.SessionId, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", Refused(c.Name + " did not answer: " + plain(p.explain(err)))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return strings.TrimSpace(q.text.String()), nil
}

// Busy says whether an agent works in the project now, besides the one of these threads.
func (m *Manager) Busy(besides ...string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.threads {
		if t.inTurn && !slices.Contains(besides, t.head.ID) {
			return true
		}
	}
	return false
}
