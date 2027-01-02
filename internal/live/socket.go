package live

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// message goes over the socket, in both directions.
type message struct {
	Type  string          `json:"type"` // to the window: state, output, clear, threads, thread, entries, do, leave. From it: input, size, got, done
	ID    string          `json:"id,omitempty"`
	Data  []byte          `json:"data,omitempty"`
	State *State          `json:"state,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Cols  int             `json:"cols,omitempty"`
	Rows  int             `json:"rows,omitempty"`
}

// window is an open interface. If it can't keep up it is closed; it connects again and gets everything anew.
type window struct {
	out   chan []byte
	drop  context.CancelFunc
	since time.Time
}

// send tells every window. s.mu is held.
func (s *Server) send(m message) {
	if len(s.windows) == 0 {
		return
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	for w := range s.windows {
		w.put(b)
	}
}

func (w *window) put(b []byte) {
	select {
	case w.out <- b:
	default:
		w.drop()
	}
}

// changed tells every window the new state. s.mu is held.
func (s *Server) changed() {
	st := s.running()
	s.send(message{Type: "state", State: &st})
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	// ServeHTTP has checked where this comes from; Accept checks the origin once more.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(32 << 20) // pictures of pages for an agent
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	win := &window{out: make(chan []byte, 1024), drop: cancel, since: time.Now()}

	s.mu.Lock()
	st := s.running()
	first := []message{{Type: "state", State: &st}}
	if s.session != nil {
		for _, p := range s.session.procs {
			s.flush(p) // it is part of what the new window gets below
			first = append(first, message{Type: "clear", ID: p.ID}, message{Type: "output", ID: p.ID, Data: p.past})
		}
	}
	for _, m := range first {
		if b, err := json.Marshal(m); err == nil {
			win.put(b)
		}
	}
	s.windows[win] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.windows, win)
		s.windowGone(win)
		s.hasRead("", 0)
		s.mu.Unlock()
	}()

	go func() {
		defer cancel()
		for {
			_, b, err := c.Read(ctx)
			var m message
			if err != nil || json.Unmarshal(b, &m) != nil {
				return
			}
			if m.Type == "read" {
				s.mu.Lock()
				s.hasRead(m.ID, m.Cols)
				s.mu.Unlock()
				continue
			}
			if m.Type == "got" || m.Type == "asks" || m.Type == "done" {
				s.mu.Lock()
				s.answered(win, m)
				s.mu.Unlock()
				continue
			}
			s.typed(m)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-win.out:
			wait, stop := context.WithTimeout(ctx, 10*time.Second)
			kind := websocket.MessageText
			if b[0] == 0 { // output: a zero, how long the name is, the name, the bytes. JSON never begins so
				kind = websocket.MessageBinary
			}
			err := c.Write(wait, kind, b)
			stop()
			if err != nil {
				return
			}
		}
	}
}

func (s *Server) typed(m message) {
	s.mu.Lock()
	var p *proc
	if s.session != nil {
		for _, x := range s.session.procs {
			if x.ID == m.ID {
				p = x
			}
		}
	}
	if p == nil || p.term == nil {
		s.mu.Unlock()
		return
	}
	t := p.term
	s.mu.Unlock() // a program that doesn't read its input must not hold up everything else
	switch m.Type {
	case "input":
		_, _ = t.Write(m.Data)
	case "size":
		_ = t.Resize(m.Cols, m.Rows)
	}
}
