package live

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/term"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// terminalTools types into terminals of the agent's own.
func (s *Server) terminalTools() {
	type typing struct {
		ID      string `json:"id,omitempty" about:"a terminal that you opened; left out: a new one"`
		Text    string `json:"text,omitempty" about:"a command or an answer; Enter is pressed after it"`
		Stop    bool   `json:"stop,omitempty" about:"press Ctrl+C instead"`
		Seconds int    `json:"seconds,omitempty" about:"how long to wait for it to be quiet; 10 if left out, up to 600"`
	}
	add(s, "terminal", "Use a terminal", danger, "Types into a terminal in weft that the person sees too, for programs that stay open or ask something. Gives what was printed; app_output reads it later.",
		func(_ context.Context, u use, in typing) (words, error) {
			if in.Stop == (strings.TrimSpace(in.Text) != "") {
				return words{}, tools.Mistake("Give a text, or stop.")
			}
			if strings.ContainsFunc(in.Text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
				return words{}, tools.Mistake("A text can't hold tabs or other control characters: a shell would complete a word at a tab. For Ctrl+C there is stop.")
			}
			if in.Stop && in.ID == "" {
				return words{}, tools.Mistake("Which terminal should stop? Give its id.")
			}
			its := ""
			if in.ID != "" {
				p, err := s.agentTerm(u, in.ID)
				if err != nil {
					return words{}, err
				}
				its = p.By + "'s terminal " + p.Name
			}
			if in.Stop {
				return words{text: "Press Ctrl+C in " + its, mild: true}, nil
			}
			w := words{text: "Type in " + its + ":\n" + in.Text}
			if in.ID == "" { // in one that is open the same text can be an answer to anything
				w.text = "Run in a terminal:\n" + in.Text
				w.rule, w.always = in.Text, begins(in.Text)
				p := runplan.Process{Command: in.Text}
				if runplan.Explain(u.ss.project.Folder, &p); p.Means != "" { // another script is another question
					w.rule += fmt.Sprintf("\x00%x", sha256.Sum256([]byte(p.Means)))
				}
			}
			return w, nil
		},
		func(ctx context.Context, u use, in typing) (tools.Result, error) {
			id := in.ID
			if id == "" {
				thread, by := u.Thread()
				s.opening.Lock()
				p, err := s.startShell(u.ss.project.ID, thread, by)
				s.opening.Unlock()
				if err != nil {
					return tools.Result{}, err
				}
				s.mu.Lock()
				id = p.ID
				s.changed()
				s.mu.Unlock()
				s.quiet(ctx, p, 0, "", 5*time.Second) // its first line
			}
			p, err := s.agentTerm(u, id)
			if err != nil {
				return tools.Result{}, err
			}
			s.mu.Lock()
			t, from := p.term, p.printed
			s.mu.Unlock()
			if t == nil {
				return tools.Result{}, noTerm
			}
			keys := in.Text + "\r"
			if in.Stop {
				keys = "\x03"
			}
			if _, err := t.Write([]byte(keys)); err != nil {
				return tools.Result{}, noTerm
			}
			if in.Seconds <= 0 {
				in.Seconds = 10
			}
			still := s.quiet(ctx, p, from, in.Text, time.Duration(min(in.Seconds, 600))*time.Second)
			s.mu.Lock()
			defer s.mu.Unlock()
			new := min(p.printed-from, len(p.past))
			text := "Terminal " + id + "."
			if p.term == nil {
				text += " It ended."
			} else if still {
				text += " It still prints."
			}
			return tools.Result{Text: text + "\n" + quoted("what the terminal printed", lastLines(p.past[len(p.past)-new:], 200))}, nil
		})
}

// windowTools uses the canvas, the panes, comments and export.
func (s *Server) windowTools() {
	window := func(what string) func(context.Context, use, any) (tools.Result, error) {
		return func(ctx context.Context, u use, in any) (tools.Result, error) {
			var got seen
			if err := s.inWindow(ctx, u, what, in, &got); err != nil {
				return tools.Result{}, err
			}
			out := tools.Result{Text: got.Text}
			if got.Says != "" {
				out.Text += "\n" + quoted("comments in weft", got.Says)
			}
			return out, nil
		}
	}
	type showing struct {
		File string `json:"file,omitempty" about:"path in the project"`
		Line int    `json:"line,omitempty"`
		Page string `json:"page,omitempty" about:"or a page on the canvas"`
		View string `json:"view,omitempty" one:"pages|files|search|images|comments|run|git|terminal|changes" about:"or a part of weft; changes: what you changed, to review"`
	}
	add(s, "show", "Show something", usual, "Shows the person a file, a page or a part of weft.",
		func(_ context.Context, _ use, in showing) (words, error) {
			n := 0
			for _, x := range []string{in.File, in.Page, in.View} {
				if x != "" {
					n++
				}
			}
			if n != 1 {
				return words{}, tools.Mistake("Give a file, a page or a view.")
			}
			return words{text: "Show " + oneLine(in.File+in.Page+in.View)}, nil
		},
		func(ctx context.Context, u use, in showing) (tools.Result, error) { return window("show")(ctx, u, in) })
	type pages struct {
		Add    []string `json:"add,omitempty" about:"paths of pages"`
		Remove []string `json:"remove,omitempty" about:"paths of pages; their files stay"`
	}
	add(s, "canvas", "Arrange the canvas", usual, "Puts pages of the app on the canvas or takes them off, and shows all of them.",
		func(_ context.Context, _ use, in pages) (words, error) {
			var say []string
			if len(in.Add) > 0 {
				say = append(say, "Put on the canvas: "+oneLine(strings.Join(in.Add, ", ")))
			}
			if len(in.Remove) > 0 {
				say = append(say, "Take off the canvas: "+oneLine(strings.Join(in.Remove, ", ")))
			}
			if len(say) == 0 {
				say = append(say, "Show all pages")
			}
			return words{text: strings.Join(say, "\n")}, nil
		},
		func(ctx context.Context, u use, in pages) (tools.Result, error) { return window("canvas")(ctx, u, in) })
	type nothing struct{}
	add(s, "comments", "Read the comments", looks, "Gives the comments on the pages that are not resolved.", nil,
		func(ctx context.Context, u use, in nothing) (tools.Result, error) {
			return window("comments")(ctx, u, in)
		})
	type remark struct {
		Resolve int    `json:"resolve,omitempty" about:"number of a comment that is dealt with"`
		Page    string `json:"page,omitempty" about:"or, for a new comment: path of the page"`
		Element string `json:"element,omitempty" about:"its name from page_read"`
		Text    string `json:"text,omitempty"`
	}
	add(s, "comment", "Comment on a page", usual, "Leaves a comment at an element of a page, or resolves one.",
		func(ctx context.Context, u use, in remark) (words, error) {
			if in.Resolve > 0 {
				text := fmt.Sprintf("Resolve comment %d", in.Resolve)
				if list, err := s.cfg.Store.Comments(ctx, u.ss.project.ID); err == nil && in.Resolve <= len(list) {
					text += ": " + oneLine(list[in.Resolve-1].Text)
				}
				return words{text: text}, nil
			}
			if in.Element == "" || strings.TrimSpace(in.Text) == "" {
				return words{}, tools.Mistake("A new comment needs an element and a text.")
			}
			return words{text: "Comment: " + begins(in.Text)}, nil
		},
		func(ctx context.Context, u use, in remark) (tools.Result, error) {
			return window("comment")(ctx, u, in)
		})
	type export struct {
		As      string   `json:"as" one:"png|pdf|video"`
		Pages   []string `json:"pages" about:"paths of pages on the canvas; one for a video"`
		Seconds int      `json:"seconds,omitempty" about:"length of a video; 5 if left out"`
	}
	add(s, "export", "Export pages", usual, "Exports pages as pictures, PDF or video. The person chooses where the file goes.",
		func(_ context.Context, _ use, in export) (words, error) {
			if in.As == "video" && len(in.Pages) != 1 {
				return words{}, tools.Mistake("A video shows one page.")
			}
			return words{text: "Export " + begins(strings.Join(in.Pages, ", ")) + " as " + in.As}, nil
		},
		func(ctx context.Context, u use, in export) (tools.Result, error) { return window("export")(ctx, u, in) })
}

const noTerm = agent.Refused("You have no open terminal with that id. weft_state lists yours.")

// agentTerm finds a terminal of the agent's thread. The person's own are theirs.
func (s *Server) agentTerm(u use, id string) (*proc, error) {
	me, _ := u.Thread()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == u.ss {
		for _, p := range u.ss.procs {
			if p.ID == id && p.by != "" && p.by == me && p.term != nil {
				return p, nil
			}
		}
	}
	return nil, noTerm
}

// quiet waits until a terminal printed something after from and then nothing for a moment. It says whether it still prints.
// typed is what was typed right before, which the terminal shows again: a command that has said nothing else yet still works.
func (s *Server) quiet(ctx context.Context, p *proc, from int, typed string, most time.Duration) bool {
	end := time.Now().Add(most)
	was, since := -1, time.Now()
	said := typed == ""
	for time.Now().Before(end) {
		s.mu.Lock()
		now, open, t := p.printed, p.term != nil, p.term
		s.mu.Unlock()
		if !open {
			return false
		}
		if now != was {
			was, since = now, time.Now()
			if !said {
				s.mu.Lock()
				text := term.Plain(p.past[len(p.past)-min(now-from, len(p.past)):])
				s.mu.Unlock()
				said = !strings.HasPrefix(bare(typed), bare(text)) // it can come in pieces, and in several lines
			}
		} else if q := time.Since(since); said && now > from && (q > 800*time.Millisecond || q > 120*time.Millisecond && t.AtPrompt()) {
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(50 * time.Millisecond):
		}
	}
	return time.Since(since) < 800*time.Millisecond
}

func bare(text string) string { return strings.Join(strings.Fields(text), "") }
