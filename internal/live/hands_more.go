package live

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"slices"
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
		ID      string `json:"id,omitempty" about:"id; omit for new"`
		Text    string `json:"text,omitempty" about:"input"`
		Stop    bool   `json:"stop,omitempty" about:"Ctrl+C"`
		Close   bool   `json:"close,omitempty" about:"close"`
		Seconds int    `json:"seconds,omitempty" about:"wait (10, max 600)"`
	}
	add(s, "terminal", "Use a terminal", danger, "Runs input in a visible terminal; returns output.",
		func(_ context.Context, u use, in typing) (words, error) {
			hasText := strings.TrimSpace(in.Text) != ""
			if in.Close {
				if in.Stop || in.Text != "" {
					return words{}, tools.Mistake("Give only one of text, stop, or close.")
				}
				if in.ID == "" {
					return words{}, tools.Mistake("Which terminal should close? Give its id.")
				}
			} else if in.Stop && in.Text != "" || !in.Stop && !hasText {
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
			if in.Close {
				return words{text: "Close " + its, mild: true}, nil
			}
			if in.Stop {
				return words{text: "Press Ctrl+C in " + its, mild: true}, nil
			}
			w := words{text: "Type in " + its + ":\n" + in.Text}
			if in.ID == "" { // in one that is open the same text can be an answer to anything
				w.text = "Run in a terminal:\n" + in.Text
				w.rule, w.always, w.exact = in.Text, begins(in.Text), true
				if trimmed := strings.TrimRight(in.Text, "\r\n"); strings.Contains(trimmed, "\n") {
					lines := strings.Count(trimmed, "\n") + 1
					w.always += fmt.Sprintf(" (multi-line: %d lines)", lines)
					w.text += fmt.Sprintf("\n\nWarning: multi-line command (%d lines).", lines)
				}
				p := runplan.Process{Command: in.Text}
				if runplan.Explain(u.ss.project.Folder, &p); p.Means != "" { // another script is another question
					w.text += "\n\nRuns:\n" + p.Means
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
				if ctx.Err() != nil {
					s.end([]*proc{p})
					return tools.Result{}, agent.Refused("The person stopped this.")
				}
			}
			p, err := s.agentTerm(u, id)
			if err != nil {
				return tools.Result{}, err
			}
			if in.Close {
				s.end([]*proc{p})
				s.mu.Lock()
				u.ss.procs = slices.DeleteFunc(u.ss.procs, func(x *proc) bool { return x == p })
				s.changed()
				s.mu.Unlock()
				return tools.Result{Text: "Terminal " + id + " closed."}, nil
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
			wait := time.Duration(min(in.Seconds, 600)) * time.Second
			if in.Stop {
				wait = min(wait, 2*time.Second)
			}
			still := s.quiet(ctx, p, from, in.Text, wait)
			s.mu.Lock()
			defer s.mu.Unlock()
			printed := min(p.printed-from, len(p.past))
			text := "Terminal " + id + "."
			if p.term == nil {
				text += " It ended."
			} else if still {
				text += " It still prints."
			}
			return tools.Result{Text: text + "\n" + quoted("what the terminal printed", lastLines(p.past[len(p.past)-printed:], 200))}, nil
		})
}

// windowTools uses the canvas, the panes and export.
func (s *Server) windowTools() {
	window := func(what string) func(context.Context, use, any) (tools.Result, error) {
		return func(ctx context.Context, u use, in any) (tools.Result, error) {
			var got seen
			if err := s.inWindow(ctx, u, what, in, &got); err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Text: got.Text}, nil
		}
	}
	validViews := []string{"pages", "files", "search", "images", "run", "git", "terminal", "changes"}
	type showing struct {
		File string `json:"file,omitempty" about:"project path"`
		Line int    `json:"line,omitempty"`
		Page string `json:"page,omitempty" about:"canvas page"`
		View string `json:"view,omitempty" one:"pages|files|search|images|run|git|terminal|changes" about:"weft view (changes: review)"`
	}
	add(s, "show", "Show something", usual, "Shows the person a file, a page or a part of weft. A .weft design becomes an artifact.",
		func(_ context.Context, u use, in showing) (words, error) {
			if in.File != "" && strings.TrimSpace(in.File) == "" {
				return words{}, tools.Mistake("A file path can't be empty.")
			}
			if in.Page != "" && strings.TrimSpace(in.Page) == "" {
				return words{}, tools.Mistake("A page path can't be empty.")
			}
			if in.View != "" && strings.TrimSpace(in.View) == "" {
				return words{}, tools.Mistake("A view can't be empty.")
			}
			file, page, view := strings.TrimSpace(in.File), strings.TrimSpace(in.Page), strings.TrimSpace(in.View)
			n := 0
			for _, x := range []string{file, page, view} {
				if x != "" {
					n++
				}
			}
			if n != 1 {
				return words{}, tools.Mistake("Give a file, a page or a view.")
			}
			if in.Line < 0 {
				return words{}, tools.Mistake("Line must be 1 or greater.")
			}
			if in.Line != 0 && file == "" {
				return words{}, tools.Mistake("Line can only be used with file.")
			}
			if file != "" {
				if strings.ContainsFunc(file, unicode.IsControl) {
					return words{}, tools.Mistake("A file path can't hold control characters.")
				}
				if filepath.IsAbs(file) {
					rel, err := filepath.Rel(u.ss.project.Folder, file)
					if err != nil || !filepath.IsLocal(rel) {
						return words{}, tools.Mistake(file + " is outside the project folder.")
					}
				} else if !filepath.IsLocal(filepath.Clean(file)) {
					return words{}, tools.Mistake(file + " is outside the project folder.")
				}
			}
			if page != "" && strings.ContainsFunc(page, unicode.IsControl) {
				return words{}, tools.Mistake("A page path can't hold control characters.")
			}
			if view != "" && !slices.Contains(validViews, view) {
				return words{}, tools.Mistake("Unknown view: " + oneLine(view))
			}
			say := words{text: "Show " + oneLine(file+page+view)}
			if strings.EqualFold(filepath.Ext(file), ".weft") {
				if filepath.IsAbs(file) {
					file, _ = filepath.Rel(u.ss.project.Folder, file) // it was looked at above
				}
				say.design = filepath.ToSlash(filepath.Clean(file))
			}
			return say, nil
		},
		func(ctx context.Context, u use, in showing) (tools.Result, error) { return window("show")(ctx, u, in) })
	type pages struct {
		Add    []string `json:"add,omitempty" about:"paths of pages"`
		Remove []string `json:"remove,omitempty" about:"paths of pages; their files stay"`
	}
	add(s, "canvas", "Arrange the canvas", usual, "Puts pages of the app on the canvas or takes them off, and shows all of them.",
		func(_ context.Context, _ use, in pages) (words, error) {
			for _, p := range slices.Concat(in.Add, in.Remove) {
				if strings.TrimSpace(p) == "" {
					return words{}, tools.Mistake("Page paths can't be empty.")
				}
				if strings.ContainsFunc(p, unicode.IsControl) {
					return words{}, tools.Mistake("Page paths can't hold control characters.")
				}
			}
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
	type export struct {
		As      string   `json:"as" one:"png|pdf|video"`
		Pages   []string `json:"pages" about:"paths of pages on the canvas; one for a video"`
		Seconds int      `json:"seconds,omitempty" about:"length of a video; 5 if left out"`
	}
	add(s, "export", "Export pages", usual, "Exports pages as pictures, PDF or video. The person chooses where the file goes.",
		func(_ context.Context, _ use, in export) (words, error) {
			if !slices.Contains([]string{"png", "pdf", "video"}, in.As) {
				return words{}, tools.Mistake("Export as png, pdf, or video.")
			}
			if len(in.Pages) == 0 {
				return words{}, tools.Mistake("Give at least one page to export.")
			}
			for _, p := range in.Pages {
				if strings.TrimSpace(p) == "" {
					return words{}, tools.Mistake("Page paths can't be empty.")
				}
				if strings.ContainsFunc(p, unicode.IsControl) {
					return words{}, tools.Mistake("Page paths can't hold control characters.")
				}
			}
			if in.As == "video" && len(in.Pages) != 1 {
				return words{}, tools.Mistake("A video shows one page.")
			}
			if in.Seconds < 0 || in.Seconds > 600 {
				return words{}, tools.Mistake("Video length must be between 1 and 600 seconds.")
			}
			if in.As != "video" && in.Seconds != 0 {
				return words{}, tools.Mistake("Seconds only applies to video export.")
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
		} else if q := time.Since(since); said && now > from && (q > s.silent || q > 120*time.Millisecond && t.AtPrompt()) {
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(50 * time.Millisecond):
		}
	}
	return time.Since(since) < s.silent
}

func bare(text string) string { return strings.Join(strings.Fields(text), "") }
