package live

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/rocketonthemoon/weft/internal/term"
)

const maxShells = 20

// openShell opens a terminal with the person's own shell in the project's folder. It needs no approval of what the
// project runs: here only runs what the person types.
func (s *Server) openShell(r *http.Request) (any, error) {
	var in struct {
		Project int64 `json:"project"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	term.Env() // the first time this asks the person's shell, which can take a moment
	if _, err := s.startShell(in.Project, "", ""); err != nil {
		return nil, err
	}
	return s.current(r.Context())
}

// startShell opens a terminal for the person, or for a thread of an agent.
func (s *Server) startShell(project int64, thread, by string) (*proc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss := s.session
	if ss == nil || ss.project.ID != project {
		return nil, httpError{http.StatusConflict, "Another project is open now."}
	}
	n := 0
	for _, p := range ss.procs {
		if p.Own {
			n++
		}
	}
	if n >= maxShells {
		return nil, httpError{http.StatusConflict, "There are many terminals open already. Close one first."}
	}
	p := &proc{Status: running, Own: true, extra: true, by: thread, By: by}
	p.ID = "t" + strconv.FormatInt(time.Now().UnixNano(), 36)
	t, name, err := term.Shell(ss.project.Folder, term.Events{
		Output: func(b []byte) {
			defer s.slow(p)
			s.mu.Lock()
			defer s.mu.Unlock()
			s.output(p, b)
		},
		Exit: func(int) {
			s.mu.Lock()
			defer s.mu.Unlock()
			p.Status, p.halt, p.term = ended, nil, nil
			ss.procs = slices.DeleteFunc(ss.procs, func(x *proc) bool { return x == p })
			s.changed()
		},
	})
	if err != nil {
		return nil, httpError{http.StatusInternalServerError, "The terminal could not open: " + err.Error()}
	}
	p.Name, p.term, p.halt = name, t, t.Stop
	taken := func(n string) bool {
		return slices.ContainsFunc(ss.procs, func(x *proc) bool { return x.Own && x.Name == n })
	}
	for i := 2; taken(p.Name); i++ {
		p.Name = name + " " + strconv.Itoa(i)
	}
	ss.procs = append(ss.procs, p)
	return p, nil
}

// closeShell ends a terminal that the person opened, with what still runs in it.
func (s *Server) closeShell(r *http.Request) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	var list []*proc
	if s.session != nil {
		for _, p := range s.session.procs {
			if p.Own && p.ID == in.ID {
				list = append(list, p)
			}
		}
	}
	s.mu.Unlock()
	s.end(list)
	return s.current(r.Context())
}
