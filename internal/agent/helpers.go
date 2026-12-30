package agent

import (
	"context"
	"slices"
	"strings"
	"time"

	"crypto/rand"
)

// An agent can give work to other agents. Each gets a thread of its own, which belongs to the one that started it.

// MostHelpers is how many threads of one agent work at the same time.
const MostHelpers = 3

func rank(access string) int { return slices.Index([]string{AskAlways, AskRisky, Full}, access) }

// helpers are the threads that a thread started. m.mu is held.
func (m *Manager) helpers(t *thread) []*thread {
	var out []*thread
	for _, x := range m.threads {
		if x.head.Parent == t.head.ID {
			out = append(out, x)
		}
	}
	return out
}

func (t *thread) works() bool {
	if t.head.Status == Broken || t.head.Status == SignIn { // only the person can help it
		return false
	}
	return t.inTurn || t.aims() || t.head.Status == Checking || t.head.Status == Starting || slices.ContainsFunc(t.queue, func(r Request) bool { return !r.Kept })
}

// room says whether a thread may give work to one more. m.mu is held.
func (h *Hand) room(besides *thread) error {
	if h.t.head.Parent != "" {
		return Refused("Another agent started this thread, so it can't give work to others. Do it yourself, or say in your answer what is missing.")
	}
	n := 0
	for _, x := range h.m.helpers(h.t) {
		if x != besides && x.works() {
			n++
		}
	}
	if n >= MostHelpers {
		return Refused("Three of your threads work already. Wait for one with thread_read.")
	}
	return nil
}

// Room says whether this thread may give work to one more.
func (h *Hand) Room() error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.room(nil)
}

// Begin starts another agent on a task, and gives the id of its thread.
func (h *Hand) Begin(agent, title, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", Refused("Say what the agent should do.")
	}
	if _, err := h.m.Agents.Get(agent); err != nil {
		return "", err
	}
	_, name := h.Thread()
	m := h.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "", Refused("Another project is open now.")
	}
	if err := h.room(nil); err != nil {
		return "", err
	}
	t := newThread(rand.Text(), agent)
	t.loaded = true
	t.head.Title, t.head.Parent, t.head.Access = short(title), h.t.head.ID, h.t.head.Access
	t.head.Updated, t.head.Status = time.Now().UnixMilli(), Starting
	t.wait(Request{Text: text, From: name}, false)
	m.threads = append(m.threads, t)
	m.headChanged(t)
	m.save(t)
	m.turns.Go(func() { m.start(t) })
	return t.head.ID, nil
}

// mine finds a thread that this one started. m.mu is held.
func (h *Hand) mine(id string) (*thread, error) {
	for _, x := range h.m.helpers(h.t) {
		if x.head.ID == id {
			return x, h.m.load(x)
		}
	}
	return nil, Refused("You did not start a thread with that id. agents lists yours.")
}

// Say sends a message to a thread that this one started.
func (h *Hand) Say(id, text string) error {
	_, name := h.Thread()
	h.m.mu.Lock()
	t, err := h.mine(id)
	if err == nil {
		err = h.room(t)
	}
	lowered := false
	if err == nil && rank(t.head.Access) > rank(h.t.head.Access) { // it never does more than the one that sends it
		t.head.Access = h.t.head.Access
		lowered = t.head.Access == AskAlways && t.inTurn
		h.m.headChanged(t)
		h.m.save(t)
	}
	h.m.mu.Unlock()
	if err != nil {
		return err
	}
	if lowered {
		_ = h.m.hold(t)
	}
	return h.m.Ask(id, Request{Text: text, From: name})
}

// Mine is the head of a thread that this one started.
func (h *Hand) Mine(id string) (Head, error) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	t, err := h.mine(id)
	if err != nil {
		return Head{}, err
	}
	return t.copyHead(), nil
}

// End stops a thread that this one started.
func (h *Hand) End(id string) error {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	t, err := h.mine(id)
	if err != nil {
		return err
	}
	h.m.stop(t)
	return nil
}

// waitsOn reports whether start can reach target through current wait edges. m.mu is held.
func waitsOn(start, target *thread) bool {
	seen := map[*thread]bool{}
	var stack []*thread
	stack = append(stack, start)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == target {
			return true
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for next, n := range cur.waitsFor {
			if n > 0 && !seen[next] {
				stack = append(stack, next)
			}
		}
	}
	return false
}

// ChecksSummary summarizes the latest checks for a thread.
type ChecksSummary struct {
	Passed  int      `json:"passed"`
	Failed  int      `json:"failed"`
	Before  int      `json:"before,omitempty"`
	Stopped int      `json:"stopped,omitempty"`
	Running int      `json:"running,omitempty"`
	Offered bool     `json:"offered,omitempty"`
	Failing []string `json:"failing,omitempty"`
}

func (t *thread) checksSummary() *ChecksSummary {
	var list []Check
	if len(t.lastChecks) > 0 {
		list = t.lastChecks
	} else {
		for _, e := range slices.Backward(t.entries) {
			if e.Type == "checks" && len(e.Checks) > 0 {
				list = e.Checks
				break
			}
		}
	}
	if len(list) == 0 && len(t.head.Failing) == 0 {
		return nil
	}
	cs := &ChecksSummary{}
	for _, c := range list {
		switch c.Status {
		case CheckPassed:
			cs.Passed++
		case CheckFailed:
			cs.Failed++
			cs.Failing = append(cs.Failing, c.Name)
		case CheckBefore:
			cs.Before++
		case CheckStopped:
			cs.Stopped++
		case CheckRuns:
			cs.Running++
		case CheckOffered:
			cs.Offered = true
		}
	}
	if len(cs.Failing) == 0 && len(t.head.Failing) > 0 {
		cs.Failing = slices.Clone(t.head.Failing)
		cs.Failed = len(cs.Failing)
	}
	return cs
}

// Told is what was said in a thread: all of it, or only since the last message to its agent. With wait it first waits
// until the agent is done.
func (h *Hand) Told(ctx context.Context, id string, all, wait bool) (Head, string, error) {
	head, _, said, err := h.ToldSummary(ctx, id, all, wait)
	return head, said, err
}

// ToldSummary is like Told, and also returns the latest checks summary for the thread.
func (h *Hand) ToldSummary(ctx context.Context, id string, all, wait bool) (Head, *ChecksSummary, string, error) {
	m := h.m
	if err := m.ready(ctx, id); err != nil {
		return Head{}, nil, "", err
	}
	var waitingOn *thread
	release := func() {
		if waitingOn == nil {
			return
		}
		if h.t.waitsFor[waitingOn] <= 1 {
			delete(h.t.waitsFor, waitingOn)
		} else {
			h.t.waitsFor[waitingOn]--
		}
		waitingOn = nil
	}
	defer func() {
		m.mu.Lock()
		release()
		m.mu.Unlock()
	}()
	for {
		m.mu.Lock()
		t, err := m.find(id)
		if err != nil {
			m.mu.Unlock()
			return Head{}, nil, "", err
		}
		if t == h.t {
			m.mu.Unlock()
			return Head{}, nil, "", Refused("That is your own thread.")
		}
		if !wait || !t.works() {
			head, checks, said := t.copyHead(), t.checksSummary(), t.told(all)
			m.mu.Unlock()
			return head, checks, said, nil
		}
		if waitsOn(t, h.t) {
			release()
			m.mu.Unlock()
			return Head{}, nil, "", Refused("That agent waits for you, so waiting for it would never end. Do your part and end your turn.")
		}
		if waitingOn != t {
			release()
			if h.t.waitsFor == nil {
				h.t.waitsFor = map[*thread]int{}
			}
			h.t.waitsFor[t]++
			waitingOn = t
		}
		m.mu.Unlock()
		select {
		case <-ctx.Done():
			return Head{}, nil, "", Refused("The person stopped this.")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (t *thread) told(all bool) string {
	var out []string
	for _, e := range t.entries {
		switch {
		case e.Type == "user":
			if !all {
				out = nil
				continue
			}
			who := "The person"
			if e.From != "" {
				who = e.From
			}
			out = append(out, who+": "+e.text())
		case e.Type == "text":
			out = append(out, e.text())
		case e.Type == "note":
			out = append(out, "("+e.text()+")")
		case e.Tool != nil && all:
			what := e.Tool.Title
			if e.Tool.Words != "" {
				what = short(e.Tool.Words)
			}
			out = append(out, "("+what+": "+e.Tool.Status+")")
		}
	}
	return strings.Join(out, "\n")
}
