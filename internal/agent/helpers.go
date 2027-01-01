package agent

import (
	"context"
	"slices"
	"strings"
)

// An agent can give work to other agents. Each gets a thread of its own, which belongs to the one that started it.

// MostHelpers is how many threads of one agent work at the same time.
const MostHelpers = 3

// HelperMeta returns read-only copies of a helper thread's declared file scope and pending dependency thread IDs.
func (m *Manager) HelperMeta(id string) (scope, waitsOn []string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.threads {
		if t.head.ID != id {
			continue
		}
		if t.h == nil {
			return nil, nil, true
		}
		scope = slices.Clone(t.h.scope)
		for _, d := range t.h.deps {
			waitsOn = append(waitsOn, d.head.ID)
		}
		return scope, waitsOn, true
	}
	return nil, nil, false
}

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
	if t.h != nil && len(t.h.deps) > 0 { // it waits for others to start
		return true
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
	id, _, err := h.BeginPlan(agent, title, text, Plan{})
	return id, err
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
	_, err := h.SayPlan(id, text, Plan{})
	return err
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
		if cur.h != nil {
			for _, next := range cur.h.deps {
				if !seen[next] {
					stack = append(stack, next)
				}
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
		wake := m.wakeCh()
		m.mu.Unlock()
		if err := m.sleep(ctx, wake); err != nil {
			return Head{}, nil, "", err
		}
	}
}

func (t *thread) told(all bool) string {
	var out []string
	for _, e := range t.entries {
		switch {
		case e.Of != "" || e.Auto == "woke":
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
