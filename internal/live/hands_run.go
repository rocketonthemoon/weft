package live

import (
	"context"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/term"
	"github.com/rocketonthemoon/weft/internal/tools"
)

type program struct {
	ID string `json:"id,omitempty" about:"which program, from weft_state; leave it out for all"`
}

// runTools starts and stops the programs of the project. An agent only gets to those that the person approved.
func (s *Server) runTools() {
	add(s, "app_output", "Read what a program printed", looks, "Gives the last lines that a program of the project, or a terminal of yours, printed.", nil,
		func(_ context.Context, u use, in struct {
			ID    string `json:"id" about:"which program, from weft_state"`
			Lines int    `json:"lines,omitempty" about:"how many lines, 80 if left out, at most 1000"`
		}) (tools.Result, error) {
			if in.Lines <= 0 {
				in.Lines = 80
			}
			me, _ := u.Thread()
			s.mu.Lock()
			defer s.mu.Unlock()
			for _, p := range u.ss.procs {
				if p.ID == in.ID && (!p.extra && !p.Own || p.by != "" && p.by == me) {
					return tools.Result{Text: quoted("what "+p.Name+" printed", lastLines(p.past, min(in.Lines, 1000)))}, nil
				}
			}
			return tools.Result{}, noProgram
		})
	say := func(verb string) func(context.Context, use, program) (words, error) {
		return func(_ context.Context, u use, in program) (words, error) {
			list, err := s.programs(u.ss, in.ID)
			if err != nil {
				return words{}, err
			}
			var names []string
			for _, p := range list {
				names = append(names, p.Name)
			}
			return words{text: verb + " " + strings.Join(names, ", ")}, nil
		}
	}
	act := func(end, begin bool) func(context.Context, use, program) (tools.Result, error) {
		return func(ctx context.Context, u use, in program) (tools.Result, error) {
			s.opening.Lock()
			defer s.opening.Unlock()
			if ctx.Err() != nil {
				return tools.Result{}, agent.Refused("The person stopped this.")
			}
			list, err := s.programs(u.ss, in.ID)
			if err != nil {
				return tools.Result{}, err
			}
			if !end { // only those that do not run
				s.mu.Lock()
				var idle []*proc
				for _, p := range list {
					if p.halt == nil && p.Status != waiting {
						idle = append(idle, p)
					}
				}
				s.mu.Unlock()
				if list = idle; len(list) == 0 {
					return tools.Result{Text: "It runs already."}, nil
				}
			}
			if end {
				s.end(list)
			}
			if !begin {
				return tools.Result{Text: "Stopped."}, nil
			}
			for _, p := range list {
				s.start(u.ss, p)
			}
			return tools.Result{Text: s.settled(ctx, list)}, nil
		}
	}
	add(s, "app_start", "Start the app", usual, "Starts the programs of the project that do not run, with the commands that the person approved.", say("Start"), act(false, true))
	add(s, "app_stop", "Stop the app", usual, "Stops programs of the project.", say("Stop"), act(true, false))
	add(s, "app_restart", "Restart the app", usual, "Stops programs of the project and starts them again.", say("Restart"), act(true, true))
}

const noProgram = agent.Refused("There is no such program. weft_state lists them.")

// programs finds what runs for the project by the approved plan.
func (s *Server) programs(ss *session, id string) ([]*proc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != ss {
		return nil, agent.Refused("Another project is open now.")
	}
	if !ss.approved {
		return nil, agent.Refused("The person has not approved how this project runs yet. They do that with Run in weft.")
	}
	var list []*proc
	for _, p := range ss.procs {
		if !p.Own && !p.extra && (id == "" || p.ID == id) {
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return nil, noProgram
	}
	return list, nil
}

// settled waits a little for programs to answer, and says how they are.
func (s *Server) settled(ctx context.Context, list []*proc) string {
	for range 100 {
		s.mu.Lock()
		busy := false
		var out []string
		for _, p := range list {
			line := p.Name + ": " + p.Status
			switch {
			case p.Status == ended:
				line += ", the last it printed:\n" + quoted("output", lastLines(p.past, 30))
			case p.Address != "":
				line += " at " + p.Address
			case p.Status == waiting || p.Status == setup || p.Pages:
				busy = true
			}
			if p.Problem != "" {
				line += ". " + p.Problem
			}
			out = append(out, line)
		}
		s.mu.Unlock()
		if !busy {
			return strings.Join(out, "\n")
		}
		select {
		case <-ctx.Done():
			return strings.Join(out, "\n")
		case <-time.After(200 * time.Millisecond):
		}
	}
	return "It is still starting. Look again with weft_state and app_output."
}

func lastLines(past []byte, n int) string {
	text := strings.TrimRight(strings.ToValidUTF8(term.Plain(past[max(0, len(past)-60<<10):]), ""), "\n ")
	lines := strings.Split(text, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
