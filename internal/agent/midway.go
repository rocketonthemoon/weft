package agent

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// An agent can take a message while it works: it reads it after its current step. Agents tell in their first answer whether
// they can. Nobody tells weft when the message was read, and Stop makes the agent forget one that was not. So the message
// goes on waiting here until what the agent does shows that it has it.
const steering = "_session/steering"

// Waiting is a message that waits, as the interface shows it.
type Waiting struct {
	ID    int    `json:"id"`
	Text  string `json:"text"`
	Given bool   `json:"given,omitempty"` // the agent has it, and reads it after its current step
	Kept  bool   `json:"kept,omitempty"`  // only the person sends it
	From  string `json:"from,omitempty"`  // the agent that sent it
}

func (p *process) steers() bool {
	var s struct{ Supported bool }
	return json.Unmarshal(p.init.Meta["steering"], &s) == nil && s.Supported
}

// wait puts a request in the queue. m.mu is held.
func (t *thread) wait(r Request, first bool) {
	t.ticket++
	r.ID, r.since = t.ticket, time.Now()
	at := len(t.queue)
	if first {
		at = 0
	}
	t.queue = slices.Insert(t.queue, at, r)
}

// hand gives the agent the first message that waits, if it can take one in the middle of its work. m.mu is held.
func (m *Manager) hand(t *thread) {
	if !t.heard || t.deaf || !t.inTurn || t.stopping || t.handing != nil || len(t.asked) > 0 || t.proc == nil || !t.proc.steers() {
		return
	}
	i := slices.IndexFunc(t.queue, func(r Request) bool { return !r.given && !r.Kept })
	if i < 0 {
		return
	}
	r := &t.queue[i]
	if left := time.Until(r.since.Add(m.Hold)); left > 0 {
		time.AfterFunc(left, func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.hand(t)
		})
		return
	}
	if _, goal := r.goalIn(); goal || r.From != "" || r.command(t.head.Commands) {
		return // these start a turn of their own, and what waits behind them keeps its place
	}
	r.given, r.taken, r.stepped, r.during = true, false, false, t.message
	id, p, over := r.ID, t.proc, make(chan struct{})
	params := map[string]any{"sessionId": t.session, "prompt": m.blocks(*r, t.head.Images),
		"_meta": map[string]any{"steering": map[string]any{"idleBehavior": "promptRequired"}}}
	t.handing = over
	m.headChanged(t)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		raw, err := p.conn.CallExtension(ctx, steering, params)
		var res struct{ Outcome string }
		_ = json.Unmarshal(raw, &res)
		m.mu.Lock()
		defer m.mu.Unlock()
		close(over)
		t.handing = nil
		took := err == nil && (res.Outcome == "injected" || res.Outcome == "startedNewTurn")
		for i := range t.queue {
			if t.queue[i].ID == id {
				t.queue[i].taken = took
			}
		}
		if !took && ctx.Err() == nil { // it goes when the agent is done
			t.deaf = true
			t.takeBack(id)
			m.headChanged(t)
		}
		m.hand(t)
	}()
}

// takeBack lets a message wait again that the agent did not read. 0: all of them. m.mu is held.
func (t *thread) takeBack(id int) {
	for i := range t.queue {
		if id == 0 || t.queue[i].ID == id {
			t.queue[i].given = false
		}
	}
}

// hears looks at what the agent sends now, before it gets into the thread. If that is an answer to a message in the middle
// of the work, the message comes first. message: the agent's name for the text that this is a part of. tool: a new tool call.
// m.mu is held.
func (m *Manager) hears(t *thread, message string, tool bool) {
	if !t.inTurn {
		return
	}
	t.heard = true
	if tool {
		t.message = "" // that text is complete
	} else if message != "" {
		t.message = message
	}
	if !slices.ContainsFunc(t.queue, func(r Request) bool { return r.given }) {
		return
	}
	runs := slices.ContainsFunc(t.entries, func(e *Entry) bool {
		return e.ID > t.turn && e.Tool != nil && (e.Tool.Status == "pending" || e.Tool.Status == "in_progress")
	})
	for i := 0; i < len(t.queue); i++ {
		r := &t.queue[i]
		if !r.given {
			continue
		}
		another := message != "" && r.during != "" && message != r.during
		if r.during == "" {
			r.during = message // it was asked for before the message came
		}
		if r.taken && (r.stepped && !runs || another) {
			m.read(t, i)
			i--
		}
	}
}

// stepped notes that a tool call ended: what the agent sends after that, it knows the message. m.mu is held.
func (t *thread) stepped() {
	for i := range t.queue {
		t.queue[i].stepped = t.queue[i].stepped || t.queue[i].given
	}
}

// read puts a message into the thread that the agent has read. m.mu is held.
func (m *Manager) read(t *thread, i int) {
	r := t.queue[i]
	t.queue = slices.Delete(t.queue, i, i+1)
	m.entryChanged(t, t.add(&Entry{Type: "user", Midway: true, Text: r.Text, Images: r.Images, About: r.About, Marks: r.Marks, Files: r.Files}))
	if g := t.head.Goal; g != nil {
		g.idle, g.still = 0, 0
	}
	m.headChanged(t)
	m.save(t)
}

// handed ends what was given during a turn. lost: the agent did not finish it, so it may not know what it had not read.
// m.mu is held.
func (m *Manager) handed(t *thread, lost bool) {
	if lost {
		t.takeBack(0)
		return
	}
	for i := 0; i < len(t.queue); i++ {
		if t.queue[i].given {
			m.read(t, i)
			i--
		}
	}
}

// settled waits until the agent has said whether it took the last message, so that none is lost or sent twice.
func (m *Manager) settled(t *thread) {
	m.mu.Lock()
	t.deaf = true // no more of them
	over := t.handing
	m.mu.Unlock()
	if over != nil {
		<-over
	}
}

// chunkOf is the agent's name for the text that a chunk belongs to.
func chunkOf(id *acp.MessageId) string {
	if id == nil {
		return ""
	}
	return string(*id)
}
