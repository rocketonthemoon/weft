package agent

import (
	"context"
	"slices"
	"time"
)

// Agents ask for what they do with their own tools by a mode of their own. Only that mode makes "Ask always" true: Claude, for
// example, starts in one where it decides by itself. These are the names of the modes that ask before every change and command:
// "default" is Manual of Claude, and "read-only" is of Codex, which can still change files once the person says yes.
var careful = []string{"default", "manual", "read-only"}

// planning is the mode in which agents only look and think.
const planning = "plan"

// mode is the option for that, nil if the agent has none.
func (t *thread) mode() *Option {
	if i := slices.IndexFunc(t.head.Options, func(o Option) bool { return o.Category == "mode" }); i >= 0 {
		return &t.head.Options[i]
	}
	return nil
}

// loose tells whether the agent would do things without asking that the person wants to be asked about. m.mu is held.
func (t *thread) loose() bool {
	o := t.mode()
	return t.head.Access == AskAlways && o != nil && o.Asks != "" && o.Value != o.Asks && o.Value != planning
}

// hold puts the agent into the mode that asks, if the person wants to be asked always.
func (m *Manager) hold(t *thread) error {
	m.mu.Lock()
	if !t.loose() || t.proc == nil || closed(t.proc.conn.Done()) { // connect does it when the agent runs again
		m.mu.Unlock()
		return nil
	}
	o := *t.mode()
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := m.set(ctx, t, o, o.Asks); err != nil {
		return Refused("The agent did not agree to ask before everything. It said: " + err.Error())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.freely == "" {
		t.freely = o.Value
	}
	m.save(t)
	return nil
}

// heldBack puts it back when the agent leaves that mode by itself during a turn. An agent that insists is held a few times,
// and again before the next request. m.mu is held.
func (m *Manager) heldBack(t *thread) {
	if !t.loose() || t.replay || t.holds >= 5 || m.closed {
		return
	}
	t.holds++
	m.turns.Go(func() { _ = m.hold(t) })
}

// free gives the agent the mode back that it had before the person wanted to be asked always.
func (m *Manager) free(ctx context.Context, t *thread) {
	m.mu.Lock()
	o, was := t.mode(), t.freely
	t.freely = ""
	if o == nil || was == "" || o.Value != o.Asks || t.proc == nil {
		m.mu.Unlock()
		return
	}
	x := *o
	m.mu.Unlock()
	_ = m.set(ctx, t, x, was) // the person sees which one it has
}
