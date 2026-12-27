package live

import "time"

const (
	together  = 5 * time.Millisecond // what is printed this close together goes as one message
	mostAhead = 1 << 20              // how far a program may be ahead of what the window has drawn
	mostWait  = 5 * time.Second      // a window that hangs holds a program up no longer than this
)

// flow is what a process printed and the window has not drawn. A program that prints faster waits, as in any terminal.
type flow struct {
	soon   []byte // not sent yet
	timer  bool
	last   time.Time
	unread int
	room   chan struct{} // closed when the window has caught up
}

// release lets the program go on that waits for the window.
func (f *flow) release() {
	if f != nil && f.room != nil {
		close(f.room)
		f.room = nil
	}
}

// flowOut sends the first output at once, and what follows closely together. s.mu is held.
func (s *Server) flowOut(p *proc, b []byte) {
	if len(s.windows) == 0 {
		return
	}
	if p.flow == nil {
		p.flow = &flow{}
	}
	f := p.flow
	f.unread += len(b)
	f.soon = append(f.soon, b...)
	if f.timer {
		return
	}
	if d := time.Since(f.last); d < together {
		f.timer = true
		time.AfterFunc(together-d, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			f.timer = false
			if p.flow == f {
				s.flush(p)
			}
		})
		return
	}
	s.flush(p)
}

// flush sends what waits. s.mu is held.
func (s *Server) flush(p *proc) {
	f := p.flow
	if f == nil || len(f.soon) == 0 {
		return
	}
	m := append(append(make([]byte, 0, 2+len(p.ID)+len(f.soon)), 0, byte(len(p.ID))), p.ID...)
	m = append(m, f.soon...)
	f.soon, f.last = f.soon[:0], time.Now()
	for w := range s.windows {
		w.put(m)
	}
}

// slow waits while the window is far behind. s.mu is not held.
func (s *Server) slow(p *proc) {
	s.mu.Lock()
	f := p.flow
	if f == nil || p.stopped || f.unread < mostAhead || len(s.windows) == 0 {
		s.mu.Unlock()
		return
	}
	if f.room == nil {
		f.room = make(chan struct{})
	}
	room := f.room
	s.mu.Unlock()
	select {
	case <-room:
	case <-time.After(mostWait):
		s.mu.Lock()
		f.unread = 0
		s.mu.Unlock()
	}
}

// hasRead notes that the window has drawn n bytes of a process; of all processes, all of it, without a name. s.mu is held.
func (s *Server) hasRead(id string, n int) {
	if s.session == nil {
		return
	}
	for _, p := range s.session.procs {
		if f := p.flow; f != nil && (id == "" || p.ID == id) {
			if f.unread = max(0, f.unread-n); id == "" {
				f.unread = 0
			}
			if f.unread < mostAhead/2 {
				f.release()
			}
		}
	}
}
