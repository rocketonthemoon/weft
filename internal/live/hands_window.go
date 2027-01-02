package live

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

// The canvas, its pages and the panes live in the window. So the core asks the window to do what an agent wants there.

// takes is how long the window has to say that it heard.
// errandExecTimeout bounds remote errands (e.g. screenshots) after ack without cutting off multi-step agent page actions.
var (
	takes             = 10 * time.Second
	errandExecTimeout = 25 * time.Second
)

// errand is something that the window does for an agent.
type errand struct {
	win  *window
	got  chan struct{}
	done chan json.RawMessage
	asks chan bool // whether it waits for the person, such as at a site that wants to know that there is one
}

const (
	noWindow = agent.Refused("weft's window is not open or does not answer, so this can't be done now.")
	badReply = agent.Refused("weft's window did not say what came of it.")
)

// inWindow lets the window do something and reads its answer into into, which may be nil.
func (s *Server) inWindow(ctx context.Context, u use, what string, in, into any) error {
	thread, by := u.Thread()
	waits := false
	defer func() {
		if waits {
			u.Waits(what, u.input, false)
		}
	}()
	return s.askWindow(ctx, u.ss, thread, by, what, in, into, func(on bool) { waits = on; u.Waits(what, u.input, on) })
}

// askWindow does the same when it is weft that wants something, and not an agent.
func (s *Server) askWindow(ctx context.Context, ss *session, thread, by, what string, in, into any, asks func(bool)) error {
	value, err := json.Marshal(map[string]any{"what": what, "thread": thread, "by": by, "in": in})
	if err != nil {
		return err
	}
	id := rand.Text()[:12]
	e := &errand{got: make(chan struct{}), done: make(chan json.RawMessage, 1), asks: make(chan bool, 4)}
	b, err := json.Marshal(message{Type: "do", ID: id, Value: value})
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.session != ss {
		s.mu.Unlock()
		return agent.Refused("Another project is open now.")
	}
	for w := range s.windows { // there is one; after it was loaded again the old one can still be there for a moment
		if e.win == nil || w.since.After(e.win.since) {
			e.win = w
		}
	}
	if e.win == nil {
		s.mu.Unlock()
		return noWindow
	}
	s.errands[id] = e
	e.win.put(b)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.errands[id] == nil {
			return
		}
		delete(s.errands, id)
		if b, err := json.Marshal(message{Type: "leave", ID: id}); err == nil {
			e.win.put(b)
		}
	}()
	late := time.NewTimer(takes)
	defer late.Stop()
	got := e.got
	for {
		select {
		case <-got:
			got = nil
			if !late.Stop() {
				select {
				case <-late.C:
				default:
				}
			}
			if by == "remote" {
				late.Reset(errandExecTimeout)
			}
		case on := <-e.asks:
			if asks != nil {
				asks(on)
			}
		case <-late.C:
			return noWindow
		case <-ctx.Done():
			return agent.Refused("The person stopped this.")
		case v, ok := <-e.done:
			if !ok {
				return noWindow
			}
			var a struct {
				No string          `json:"no"`
				Is json.RawMessage `json:"is"`
			}
			if json.Unmarshal(v, &a) != nil {
				return badReply
			}
			if a.No != "" {
				return agent.Refused(a.No)
			}
			if into != nil && json.Unmarshal(a.Is, into) != nil {
				return badReply
			}
			return nil
		}
	}
}

// answered takes what a window says of an errand. s.mu is held.
func (s *Server) answered(from *window, m message) {
	e := s.errands[m.ID]
	if e == nil || e.win != from {
		return
	}
	if m.Type == "got" {
		select {
		case <-e.got:
		default:
			close(e.got)
		}
		return
	}
	if m.Type == "asks" {
		select {
		case e.asks <- string(m.Value) == "true":
		default:
		}
		return
	}
	delete(s.errands, m.ID)
	e.done <- m.Value
}

// windowGone ends the errands of a window. s.mu is held.
func (s *Server) windowGone(w *window) {
	for id, e := range s.errands {
		if e.win == w {
			delete(s.errands, id)
			close(e.done)
		}
	}
}
