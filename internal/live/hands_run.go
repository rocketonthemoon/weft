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
	Do string `json:"do" one:"start|stop|restart" about:"start: only what does not run"`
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
	add(s, "app_run", "Start or stop the app", usual, "Starts, stops or restarts the programs of the project, with the commands that the person approved. Restart after a change that a program does not notice by itself.",
		func(_ context.Context, u use, in program) (words, error) {
			list, err := s.programs(u.ss, in.ID)
			if err != nil {
				return words{}, err
			}
			var names []string
			for _, p := range list {
				names = append(names, p.Name)
			}
			return words{text: strings.ToUpper(in.Do[:1]) + in.Do[1:] + " " + strings.Join(names, ", ")}, nil
		},
		func(ctx context.Context, u use, in program) (tools.Result, error) {
			if in.Do != "stop" { // the agent may have changed what the approved commands stand for
				if err := s.checkPlan(ctx, u.ss); err != nil {
					return tools.Result{}, err
				}
			}
			s.opening.Lock()
			defer s.opening.Unlock()
			if ctx.Err() != nil {
				return tools.Result{}, agent.Refused("The person stopped this.")
			}
			list, err := s.programs(u.ss, in.ID)
			if err != nil {
				return tools.Result{}, err
			}
			if in.Do == "start" { // only those that do not run
				s.mu.Lock()
				var idle []*proc
				for _, p := range list {
					if p.halt == nil && p.Status != waiting {
						idle = append(idle, p)
					}
				}
				s.mu.Unlock()
				if len(idle) == 0 {
					if len(list) > 1 {
						return tools.Result{Text: "They run already."}, nil
					}
					return tools.Result{Text: "It runs already."}, nil
				}
				list = idle
			}
			if in.Do != "start" {
				s.end(list)
			}
			if in.Do == "stop" {
				return tools.Result{Text: "Stopped."}, nil
			}
			for _, p := range list {
				s.start(u.ss, p)
			}
			out, failed := s.settled(ctx, list)
			if failed {
				return tools.Result{}, tools.Mistake(out)
			}
			return tools.Result{Text: out}, nil
		})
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
		return nil, agent.Refused("The person has not approved how this project runs yet. Propose the run command(s) in a ```weft-run JSON block so they can approve and run them in weft.")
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

// settled waits for programs to answer HTTP requests, and says how they are.
// It also reports whether any program ended with a nonzero exit code.
func (s *Server) settled(ctx context.Context, list []*proc) (string, bool) {
	var lastOut []string
	var lastFailed bool
	for range 175 { // up to 35s so settled() finishes before patience (45s)
		s.mu.Lock()
		busy := false
		failed := false
		var out []string
		for _, p := range list {
			line := p.Name + ": " + p.Status
			switch {
			case p.Status == ended:
				if p.Code != 0 {
					failed = true
				}
				line += ", the last it printed:\n" + quoted("output", lastLines(p.past, 30))
			case p.Ready && p.Address != "":
				line += " at " + p.Address + " (ready)"
			case p.Address != "":
				line += " at " + p.Address + " (starting)"
				if p.Pages || p.Status == running {
					busy = true
				}
			case p.Status == waiting || p.Status == setup || p.Pages:
				if p.Stage != "" {
					line += " (" + p.Stage + ")"
				}
				busy = true
			}
			if p.Problem != "" {
				line += ". " + p.Problem
			}
			out = append(out, line)
		}
		lastOut = out
		lastFailed = failed
		s.mu.Unlock()
		if !busy {
			return strings.Join(out, "\n"), failed
		}
		select {
		case <-ctx.Done():
			return strings.Join(out, "\n"), failed
		case <-time.After(200 * time.Millisecond):
		}
	}
	return strings.Join(lastOut, "\n") + "\nIt is still starting. Look again with weft_state and app_output.", lastFailed
}

func lastLines(past []byte, n int) string {
	text := strings.TrimRight(strings.ToValidUTF8(term.Plain(past[max(0, len(past)-60<<10):]), ""), "\n ")
	lines := strings.Split(text, "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
