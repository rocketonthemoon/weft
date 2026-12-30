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
	add(s, "thread_read", "Read a thread", looks, "Gives what an agent answered last in another thread. With wait: once it is done.", nil,
		func(ctx context.Context, u use, in struct {
			Thread string `json:"thread" about:"its id"`
			Wait   bool   `json:"wait,omitempty"`
			All    bool   `json:"all,omitempty" about:"the whole thread, not only the last answer"`
		}) (tools.Result, error) {
			h, text, err := u.Told(ctx, in.Thread, in.All, in.Wait)
			if err != nil {
				return tools.Result{}, err
			}
			out := "It is " + state(h) + "."
			if len(h.Files) > 0 {
				var files []string
				for _, f := range h.Files[:min(30, len(h.Files))] {
					files = append(files, f.Path)
				}
				out += fmt.Sprintf(" It changed %s: %s.", count(len(h.Files), "file"), strings.Join(files, ", "))
			}
			if text == "" {
				return tools.Result{Text: out + " It said nothing yet."}, nil
			}
			return tools.Result{Text: out + "\n" + quoted("from another agent", text)}, nil
		})
	type task struct {
		Text   string `json:"text" about:"the task or message, with all that it needs to know: it does not see your thread"`
		Agent  string `json:"agent,omitempty" about:"for a new thread: which agent, from agents"`
		Title  string `json:"title,omitempty" about:"of the new thread"`
		Thread string `json:"thread,omitempty" about:"or a thread that you started, to go on there"`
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
	add(s, "thread_ask", "Give work to another agent", danger, "Starts another agent on a task in this project, in a thread of its own, or sends a message to one that you started. It works at the same time as you: give it files that you do not change. Then use thread_read.",
		func(ctx context.Context, u use, in task) (words, error) {
			if strings.TrimSpace(in.Text) == "" {
				return words{}, tools.Mistake("Give a task or message.")
			}
			if (in.Agent == "") == (in.Thread == "") {
				return words{}, tools.Mistake("Give an agent for a new thread, or the id of a thread that you started.")
			}
			if in.Thread != "" {
				h, err := u.Mine(in.Thread)
				if err != nil {
					return words{}, err
				}
				a, err := find(ctx, h.Agent)
				return words{text: "Send to " + oneLine(a.Name) + " in “" + oneLine(h.Title) + "”. This uses that agent's plan.\n" + strings.TrimSpace(in.Text)}, err
			}
			if err := u.Room(); err != nil {
				return words{}, err
			}
			a, err := find(ctx, in.Agent)
			return words{text: "Start " + oneLine(a.Name) + " on a task. This uses that agent's plan.\n" + strings.TrimSpace(in.Text)}, err
		},
		func(ctx context.Context, u use, in task) (tools.Result, error) {
			if in.Thread != "" {
				if err := u.Say(in.Thread, in.Text); err != nil {
					return tools.Result{}, err
				}
				return tools.Result{Text: "Sent."}, nil
			}
			a, err := find(ctx, in.Agent)
			if err != nil {
				return tools.Result{}, err
			}
			if in.Title == "" {
				in.Title = in.Text
			}
			id, err := u.Begin(a.ID, in.Title, in.Text)
			if err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Text: "It works in thread " + id + " now."}, nil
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
