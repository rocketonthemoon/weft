package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// An agent can take a message while it works: it reads it after its current step. Agents tell in their first answer whether
// they can. None gives a message back that it has, but the person wants to change what waits. So weft keeps a message until a step
// ends: only then the agent gets it, and reads it at its next one. Nobody tells weft when that was, and Stop makes the agent
// forget what it had not read. So the message goes on waiting here until what the agent does shows that it was read.
const steering = "_session/steering"

// Waiting is a message that waits, as the interface shows it.
type Waiting struct {
	ID    int    `json:"id"`
	Text  string `json:"text"`
	Given bool   `json:"given,omitempty"` // the agent has it, and reads it at its next step
	Kept  bool   `json:"kept,omitempty"`  // only the person sends it
	From  string `json:"from,omitempty"`  // the agent that sent it
}

func supportsSteering(meta acp.Meta) bool {
	if len(meta) == 0 {
		return false
	}
	raw, ok := meta["steering"]
	if !ok || raw == nil {
		return false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return false
	}
	var flag bool
	if json.Unmarshal(b, &flag) == nil {
		return flag
	}
	var s struct{ Supported bool }
	return json.Unmarshal(b, &s) == nil && s.Supported
}

func (p *process) steers() bool {
	return supportsSteering(p.init.Meta) || supportsSteering(p.init.AgentCapabilities.Meta) || p.sessionSteer.Load()
}

// wait puts a request in the queue. m.mu is held.
func (t *thread) wait(r Request, first bool) {
	t.ticket++
	r.ID, r.due = t.ticket, false
	at := len(t.queue)
	if first {
		at = 0
	}
	t.queue = slices.Insert(t.queue, at, r)
}

// hand gives the agent the first message that waits, if a step ended since it came. m.mu is held.
func (m *Manager) hand(t *thread) {
	if !t.heard || t.deaf || !t.inTurn || t.stopping || t.handing != nil || len(t.asked) > 0 || t.proc == nil || !t.proc.steers() {
		return
	}
	i := slices.IndexFunc(t.queue, func(r Request) bool { return !r.given && !r.Kept })
	if i < 0 || !t.queue[i].due {
		return
	}
	r := &t.queue[i]
	if _, goal := r.goalIn(); goal || r.From != "" || r.command(t.head.Commands) {
		return // these start a turn of their own, and what waits behind them keeps its place
	}
	r.given, r.taken, r.stepped, r.during = true, false, false, t.message
	m.dispatchSteeringLocked(t, r.ID, *r, t.proc)
}

// dispatchSteeringLocked sends _session/steering for an already-queued, marked-given request. m.mu is held.
func (m *Manager) dispatchSteeringLocked(t *thread, id int, r Request, p *process) <-chan bool {
	over := make(chan struct{})
	resCh := make(chan bool, 1)
	params := map[string]any{"sessionId": t.session, "prompt": m.blocks(r, t.head.Images),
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
		if !took { // it goes when the agent is done (avoid out-of-order sends on timeout too)
			t.deaf = true
			t.takeBack(id)
			m.headChanged(t)
		}
		resCh <- took
		m.hand(t)
	}()
	return resCh
}

// canSteerLocked reports whether a request can be sent via _session/steering right now. m.mu is held.
func (t *thread) canSteerLocked(r Request) bool {
	_, goal := r.goalIn()
	return t.inTurn && !t.stopping && !t.deaf && len(t.asked) == 0 &&
		t.proc != nil && t.session != "" && t.proc.steers() &&
		!goal && r.From == "" && !r.command(t.head.Commands)
}

// Steer sends a message mid-turn via ACP _session/steering without aborting or restarting the active turn.
// When the agent does not advertise steering support (or steering is unavailable/rejected), it falls back cleanly
// to the normal queue (keeping idempotency and kept/given semantics intact). It returns true if the agent accepted
// the message mid-turn via _session/steering.
func (m *Manager) Steer(id string, r Request) (bool, error) {
	if strings.TrimSpace(r.Text) == "" && len(r.Images) == 0 && len(r.Files) == 0 {
		return false, Refused("There is nothing to send.")
	}
	if err := m.ready(context.Background(), id); err != nil {
		return false, err
	}
	m.mu.Lock()
	t, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return false, err
	}
	if m.closed {
		m.mu.Unlock()
		return false, Refused("Another project is open now.")
	}
	if done, err := m.goalCommand(t, &r); done || err != nil {
		m.mu.Unlock()
		return false, err
	}
	if !t.inTurn {
		if t.head.Status == Starting || t.head.Status == SignIn {
			r.Kept, r.next, r.Now = false, false, false
			t.wait(r, false)
			m.headChanged(t)
			m.save(t)
			m.mu.Unlock()
			return false, nil
		}
		m.uncheck(t)
		m.begin(t, r, nil)
		m.mu.Unlock()
		return false, nil
	}
	for t.handing != nil && t.canSteerLocked(r) {
		over := t.handing
		m.mu.Unlock()
		<-over
		m.mu.Lock()
	}
	if !t.canSteerLocked(r) {
		r.Kept, r.next, r.Now = false, t.stopping, false
		t.wait(r, false)
		m.hand(t)
		m.headChanged(t)
		m.save(t)
		m.mu.Unlock()
		return false, nil
	}
	r.Kept, r.next, r.Now = false, false, false
	t.ticket++
	r.ID, r.due, r.given, r.taken, r.stepped, r.during = t.ticket, false, true, false, false, t.message
	at := 0
	for at < len(t.queue) && t.queue[at].given {
		at++
	}
	t.queue = slices.Insert(t.queue, at, r)
	m.save(t)
	resCh := m.dispatchSteeringLocked(t, r.ID, r, t.proc)
	m.mu.Unlock()
	return <-resCh, nil
}

// SteerQueued sends an already-queued message mid-turn via _session/steering without stopping the agent.
// Falls back cleanly to leaving it queued if steering is unavailable or rejected.
func (m *Manager) SteerQueued(id string, waiting int) (bool, error) {
	if err := m.ready(context.Background(), id); err != nil {
		return false, err
	}
	m.mu.Lock()
	t, at, err := m.waiting(id, waiting)
	if err != nil {
		m.mu.Unlock()
		return false, err
	}
	r := t.queue[at]
	if r.given {
		m.mu.Unlock()
		return false, Refused("The agent has this message already. It reads it at its next step.")
	}
	if !t.inTurn {
		m.mu.Unlock()
		return false, m.SendNow(id, waiting)
	}
	for t.handing != nil && t.canSteerLocked(r) {
		over := t.handing
		m.mu.Unlock()
		<-over
		m.mu.Lock()
		var ok bool
		if at = slices.IndexFunc(t.queue, func(q Request) bool { return q.ID == waiting }); at < 0 {
			m.mu.Unlock()
			return false, Refused("That is not waiting any more.")
		}
		ok = !t.queue[at].given
		if !ok {
			m.mu.Unlock()
			return false, Refused("The agent has this message already. It reads it at its next step.")
		}
		r = t.queue[at]
	}
	if !t.canSteerLocked(r) {
		if t.queue[at].Kept {
			t.queue[at].Kept, t.queue[at].next, t.queue[at].due = false, t.stopping, false
		}
		m.hand(t)
		m.headChanged(t)
		m.save(t)
		m.mu.Unlock()
		return false, nil
	}
	t.queue = slices.Delete(t.queue, at, at+1)
	r.Kept, r.next, r.Now = false, false, false
	r.due, r.given, r.taken, r.stepped, r.during = false, true, false, false, t.message
	ins := 0
	for ins < len(t.queue) && t.queue[ins].given {
		ins++
	}
	t.queue = slices.Insert(t.queue, ins, r)
	m.save(t)
	resCh := m.dispatchSteeringLocked(t, r.ID, r, t.proc)
	m.mu.Unlock()
	return <-resCh, nil
}

// takeBack lets a message wait again that the agent did not read. 0: all of them. m.mu is held.
func (t *thread) takeBack(id int) {
	for i := range t.queue {
		if id == 0 || t.queue[i].ID == id {
			t.queue[i].given, t.queue[i].due = false, false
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
	runs := t.runs(nil)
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

// runs says whether a tool call of this turn runs, other than one. m.mu is held.
func (t *thread) runs(other *Tool) bool {
	return slices.ContainsFunc(t.entries, func(e *Entry) bool {
		return e.ID > t.turn && !e.aside() && e.Tool != nil && e.Tool != other && (e.Tool.Status == "pending" || e.Tool.Status == "in_progress")
	})
}

// stepped notes that a tool call ends. The agent knows by then what it was given before. What waits it gets when nothing else
// runs, as it could not read it sooner. m.mu is held.
func (t *thread) stepped(x *Tool) {
	over := !t.runs(x)
	for i := range t.queue {
		r := &t.queue[i]
		r.stepped = r.stepped || r.given
		r.due = r.due || over && !r.Kept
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
