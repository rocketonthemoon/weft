package agent

import (
	"context"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/rocketonthemoon/weft/internal/store"
)

// Used is what a turn used, as far as the agent tells it. Nothing is guessed.
type Used struct {
	Total    int64   `json:"total,omitempty"`
	Input    int64   `json:"input"`
	Output   int64   `json:"output"`
	Read     int64   `json:"read,omitempty"`    // from the agent's cache
	Written  int64   `json:"written,omitempty"` // to it
	Cost     float64 `json:"cost,omitempty"`
	Currency string  `json:"currency,omitempty"`
}

func now() int64 { return time.Now().UnixMilli() }

// spent takes the tokens of a turn that is over. m.mu is held.
func (t *thread) spent(u *acp.Usage) {
	if u == nil {
		return
	}
	t.used = &Used{Total: u.TotalTokens, Input: u.InputTokens, Output: u.OutputTokens, Read: deref(u.CachedReadTokens), Written: deref(u.CachedWriteTokens)}
}

// paid takes the cost of the whole session, as the agent counts it. An agent that starts again may count from 0.
func (t *thread) paid(c *acp.Cost) {
	if c == nil || c.Amount < 0 {
		return
	}
	if c.Amount < t.cost || c.Currency != t.currency {
		t.cost = 0
	}
	t.turnCost += c.Amount - t.cost
	t.cost, t.currency = c.Amount, c.Currency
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

// count notes at the request what its turn took, and adds it to the days. m.mu is held.
func (m *Manager) countTurn(t *thread) {
	for _, e := range t.entries {
		if e.ID == t.turn {
			e.Ended, e.Waited, e.Used = now(), t.waited, t.used
			if t.turnCost > 0 {
				if e.Used == nil {
					e.Used = &Used{}
				}
				e.Used.Cost, e.Used.Currency = t.turnCost, t.currency
			}
			m.entryChanged(t, e)
			u := store.Usage{Day: time.Now().Format(time.DateOnly), Project: m.Project, Agent: t.head.Agent, Turns: 1, Ms: max(0, e.Ended-e.Began-e.Waited), Waited: e.Waited}
			for _, o := range t.head.Options {
				if o.Category == "model" {
					u.Model = o.name()
				}
			}
			if x := e.Used; x != nil {
				u.Total, u.Input, u.Output, u.Read, u.Written, u.Cost, u.Currency = x.Total, x.Input, x.Output, x.Read, x.Written, x.Cost, x.Currency
			}
			if t.used != nil {
				u.Told = 1
			}
			if err := m.Store.AddUsage(context.Background(), u); err != nil {
				t.head.Problem = "weft could not note what this used: " + err.Error()
			}
		}
	}
}

// name is what the agent calls the value that is chosen.
func (o *Option) name() string {
	for _, v := range o.Values {
		if v.Value == o.Value {
			return v.Name
		}
	}
	return o.Value
}
