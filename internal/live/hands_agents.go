package live

import (
	"context"
	"fmt"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// agentTools gives work to other agents, and reads what they answer.
func (s *Server) agentTools() {
	type nothing struct{}
	add(s, "agents", "Look at the agents and threads", looks, "Lists the agents that the person added, and the threads of this project with their state.", nil,
		func(ctx context.Context, u use, _ nothing) (tools.Result, error) {
			list, err := s.agents.List(ctx)
			if err != nil {
				return tools.Result{}, err
			}
			names := map[string]string{}
			var b strings.Builder
			b.WriteString("Agents:\n")
			for _, a := range list {
				names[a.ID] = a.Name
				fmt.Fprintf(&b, "  %s\n", oneLine(a.Name))
			}
			b.WriteString("Threads, the last used first:\n")
			me, _ := u.Thread()
			threads := u.ss.threads.List()
			shown := threads[:min(30, len(threads))]
			counts := map[string]int{}
			for _, h := range shown {
				title := oneLine(h.Title)
				if title == "" {
					title = "(untitled)"
				}
				counts[title]++
			}
			for _, h := range shown {
				title := oneLine(h.Title)
				if title == "" {
					title = "(untitled)"
				}
				if counts[title] > 1 {
					shortID := h.ID
					if len(shortID) > 4 {
						shortID = shortID[len(shortID)-4:]
					}
					title = fmt.Sprintf("%s (%s)", title, shortID)
				}
				whose := ""
				if h.ID == me {
					whose = ", this is you"
				} else if h.Parent == me {
					whose = ", started by you"
				}
				fmt.Fprintf(&b, "  %s %s, %s, %s%s\n", h.ID, title, names[h.Agent], state(h), whose)
			}
			if len(threads) > 30 {
				b.WriteString("  and older ones\n")
			}
			return tools.Result{Text: quoted("the list", b.String())}, nil
		})
	add(s, "thread_read", "Read a thread", looks, "Last answer in a thread, or read/post the handoff board.", nil,
		func(ctx context.Context, u use, in struct {
			Thread string `json:"thread,omitempty" about:"its id"`
			Wait   bool   `json:"wait,omitempty"`
			All    bool   `json:"all,omitempty" about:"whole thread"`
			Board  bool   `json:"board,omitempty"`
			Post   string `json:"post,omitempty"`
		}) (tools.Result, error) {
			if in.Post != "" && in.Thread != "" {
				return tools.Result{}, tools.Mistake("post broadcasts to the handoff board and cannot be combined with thread; omit thread to post, or use thread_ask to message a thread.")
			}
			if in.Post != "" || in.Board && in.Thread == "" {
				var parts []string
				if in.Post != "" {
					if err := u.Post(in.Post); err != nil {
						return tools.Result{}, err
					}
					parts = append(parts, "Posted.")
				}
				if in.Board {
					notes, total := u.Board(50)
					if len(notes) == 0 {
						parts = append(parts, "Board is empty.")
					} else {
						var b strings.Builder
						fmt.Fprintf(&b, "Board (%d notes):\n", total)
						for _, n := range notes {
							fmt.Fprintf(&b, "  #%d %s: %s\n", n.Seq, oneLine(n.From), oneLine(n.Text))
						}
						parts = append(parts, quoted("handoff board", b.String()))
					}
				}
				return tools.Result{Text: strings.Join(parts, "\n")}, nil
			}
			if in.Thread == "" {
				return tools.Result{}, tools.Mistake("Give thread, board, or post.")
			}
			h, checks, text, err := u.ToldSummary(ctx, in.Thread, in.All, in.Wait)
			if err != nil {
				return tools.Result{}, err
			}
			var lines []string
			lines = append(lines, "It is "+state(h)+".")
			if g := h.Goal; g != nil {
				gState := "active"
				if g.Paused {
					gState = "paused"
				} else if g.Checks {
					gState = "waiting for checks"
				}
				line := fmt.Sprintf("goal: %s (turn %d): %s", gState, g.Turns, oneLine(g.Text))
				if g.Paused && g.Why != "" {
					line += " — " + oneLine(g.Why)
				}
				lines = append(lines, line)
			}
			if checks != nil {
				lines = append(lines, formatChecksSummary(checks))
			}
			if len(h.Files) > 0 {
				var plus, minus int
				for _, f := range h.Files {
					plus += f.Plus
					minus += f.Minus
				}
				var files []string
				for _, f := range h.Files[:min(30, len(h.Files))] {
					if f.Binary {
						files = append(files, f.Path+" (binary)")
					} else {
						files = append(files, fmt.Sprintf("%s (+%d -%d)", f.Path, f.Plus, f.Minus))
					}
				}
				extra := ""
				if len(h.Files) > 30 {
					extra = fmt.Sprintf(", +%d more", len(h.Files)-30)
				}
				lines = append(lines, fmt.Sprintf("changedFiles: %s (+%d -%d): %s%s", count(len(h.Files), "file"), plus, minus, strings.Join(files, ", "), extra))
			}
			out := strings.Join(lines, "\n")
			if text == "" {
				sep := " "
				if len(lines) > 1 {
					sep = "\n"
				}
				return tools.Result{Text: out + sep + "It said nothing yet."}, nil
			}
			return tools.Result{Text: out + "\n" + quoted("from another agent", text)}, nil
		})
	type task struct {
		Text      string   `json:"text" about:"task or message"`
		Agent     string   `json:"agent,omitempty" about:"agent name or id"`
		Title     string   `json:"title,omitempty"`
		Thread    string   `json:"thread,omitempty" about:"existing helper id"`
		Scope     []string `json:"scope,omitempty"`
		WaitsOn   []string `json:"waitsOn,omitempty"`
		ForkFrom  string   `json:"forkFrom,omitempty"`
		Workspace string   `json:"workspace,omitempty" one:"inherit|share|branch"`
	}
	find := func(ctx context.Context, name string) (agent.Config, error) {
		list, err := s.agents.List(ctx)
		if err != nil {
			return agent.Config{}, err
		}
		for _, a := range list {
			if strings.EqualFold(a.Name, strings.TrimSpace(name)) || a.ID == name {
				return a, nil
			}
		}
		return agent.Config{}, tools.Mistake("There is no such agent. agents lists them. Only the person can add one.")
	}
	add(s, "thread_ask", "Give work to another agent", danger, "Start or message a helper thread. Supports scope, waitsOn, forkFrom, workspace. Read with thread_read.",
		func(ctx context.Context, u use, in task) (words, error) {
			if strings.TrimSpace(in.Text) == "" {
				return words{}, tools.Mistake("Give a task or message.")
			}
			if (in.Agent == "") == (in.Thread == "") {
				return words{}, tools.Mistake("Give an agent for a new thread, or the id of a thread that you started.")
			}
			details := taskPlanLines(in.Workspace, in.Scope, in.WaitsOn, in.ForkFrom)
			if in.Thread != "" {
				h, err := u.Mine(in.Thread)
				if err != nil {
					return words{}, err
				}
				a, err := find(ctx, h.Agent)
				msg := "Send to " + oneLine(a.Name) + " in “" + oneLine(h.Title) + "”. This uses that agent's plan."
				if details != "" {
					msg += "\n" + details
				}
				return words{text: msg + "\n" + strings.TrimSpace(in.Text)}, err
			}
			if err := u.Room(); err != nil {
				return words{}, err
			}
			a, err := find(ctx, in.Agent)
			msg := "Start " + oneLine(a.Name) + " on a task. This uses that agent's plan."
			if details != "" {
				msg += "\n" + details
			}
			return words{text: msg + "\n" + strings.TrimSpace(in.Text)}, err
		},
		func(ctx context.Context, u use, in task) (tools.Result, error) {
			plan := agent.Plan{
				Scope:     in.Scope,
				WaitsOn:   in.WaitsOn,
				ForkFrom:  in.ForkFrom,
				Workspace: in.Workspace,
			}
			if in.Thread != "" {
				warns, err := u.SayPlan(in.Thread, in.Text, plan)
				if err != nil {
					return tools.Result{}, err
				}
				msg := "Sent."
				if len(warns) > 0 {
					msg += "\n" + strings.Join(warns, "\n")
				}
				return tools.Result{Text: msg}, nil
			}
			a, err := find(ctx, in.Agent)
			if err != nil {
				return tools.Result{}, err
			}
			if in.Title == "" {
				in.Title = in.Text
			}
			id, warns, err := u.BeginPlan(a.ID, in.Title, in.Text, plan)
			if err != nil {
				return tools.Result{}, err
			}
			msg := "It works in thread " + id + " now."
			if len(warns) > 0 {
				msg += "\n" + strings.Join(warns, "\n")
			}
			return tools.Result{Text: msg}, nil
		})
	add(s, "thread_stop", "Stop another agent", usual, "Stops an agent in a thread that you started. What it changed stays.",
		func(_ context.Context, u use, in struct {
			Thread string `json:"thread" about:"its id"`
		}) (words, error) {
			h, err := u.Mine(in.Thread)
			return words{text: "Stop “" + oneLine(h.Title) + "”"}, err
		},
		func(_ context.Context, u use, in struct {
			Thread string `json:"thread" about:"its id"`
		}) (tools.Result, error) {
			if err := u.End(in.Thread); err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Text: "Stopped."}, nil
		})
}

// formatChecksSummary formats the latest check counts and failing names for thread_read.
func formatChecksSummary(cs *agent.ChecksSummary) string {
	if cs.Offered && cs.Passed == 0 && cs.Failed == 0 && cs.Before == 0 && cs.Stopped == 0 && cs.Running == 0 {
		return "checks: offered"
	}
	parts := []string{
		fmt.Sprintf("%d passed", cs.Passed),
		fmt.Sprintf("%d failed", cs.Failed),
	}
	if cs.Before > 0 {
		parts = append(parts, fmt.Sprintf("%d before", cs.Before))
	}
	if cs.Stopped > 0 {
		parts = append(parts, fmt.Sprintf("%d stopped", cs.Stopped))
	}
	if cs.Running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", cs.Running))
	}
	out := "checks: " + strings.Join(parts, ", ")
	if len(cs.Failing) > 0 {
		var names []string
		for _, n := range cs.Failing {
			names = append(names, oneLine(n))
		}
		out += " [" + strings.Join(names, ", ") + "]"
	}
	return out
}

// taskPlanLines formats non-empty orchestration fields for thread_ask confirmation cards.
func taskPlanLines(workspace string, scope, waitsOn []string, forkFrom string) string {
	var lines []string
	if ws := strings.TrimSpace(workspace); ws != "" {
		lines = append(lines, "Workspace: "+oneLine(ws))
	}
	if len(scope) > 0 {
		clean := make([]string, 0, len(scope))
		for _, s := range scope {
			if s = oneLine(s); s != "" {
				clean = append(clean, s)
			}
		}
		if len(clean) > 0 {
			lines = append(lines, "Scope: "+strings.Join(clean, ", "))
		}
	}
	if len(waitsOn) > 0 {
		clean := make([]string, 0, len(waitsOn))
		for _, w := range waitsOn {
			if w = oneLine(w); w != "" {
				clean = append(clean, w)
			}
		}
		if len(clean) > 0 {
			lines = append(lines, "Waits on: "+strings.Join(clean, ", "))
		}
	}
	if ff := strings.TrimSpace(forkFrom); ff != "" {
		lines = append(lines, "Fork from: "+oneLine(ff))
	}
	return strings.Join(lines, "\n")
}

// state is how a thread is, for another agent.
func state(h agent.Head) string {
	switch h.Status {
	case agent.Idle:
		return "done"
	case agent.Asking:
		return "waiting for an answer of the person"
	case agent.SignIn:
		return "not signed in; only the person can do that"
	case agent.Broken:
		return "broken: " + oneLine(h.Problem)
	}
	return h.Status
}
