package agent

import (
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// Used is the tokens of a turn, as the agent told them.
type Used struct {
	Total   int64 `json:"total"`
	Input   int64 `json:"input"`
	Output  int64 `json:"output"`
	Read    int64 `json:"read,omitempty"`    // from the agent's cache
	Written int64 `json:"written,omitempty"` // to it
}

func now() int64 { return time.Now().UnixMilli() }

// spent takes the tokens of a turn that is over. m.mu is held.
func (t *thread) spent(u *acp.Usage) {
	if u == nil {
		return
	}
	t.used = &Used{Total: u.TotalTokens, Input: u.InputTokens, Output: u.OutputTokens, Read: deref(u.CachedReadTokens), Written: deref(u.CachedWriteTokens)}
}

// waits counts the time in which the agent waits for the person, once if it asks several things. m.mu is held.
func (t *thread) waits(e *Entry) (over func()) {
	from := now()
	if t.waiting++; t.waiting == 1 {
		t.waitFrom = from
	}
	return func() {
		e.Waited += now() - from
		if t.waiting--; t.waiting == 0 {
			t.waited += now() - t.waitFrom
		}
	}
}

// timed notes at the request what its turn took. m.mu is held.
func (m *Manager) timed(t *thread) {
	for _, e := range t.entries {
		if e.ID == t.turn {
			e.Ended, e.Waited, e.Used = now(), t.waited, t.used
			m.entryChanged(t, e)
		}
	}
}
