package live

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/term"
	"github.com/rocketonthemoon/weft/internal/tools"
)

type program struct {
	Do string `json:"do" one:"start|stop|restart" about:"start skips running"`
	ID string `json:"id,omitempty" about:"program id; omit for all"`
}

var (
	settledWait = 35 * time.Second // finish before patience (45s)
	settledPoll = 100 * time.Millisecond
	ansiSeq     = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
)

// runTools starts and stops the programs of the project. An agent only gets to those that the person approved.
func (s *Server) runTools() {
	add(s, "app_output", "Read what a program printed", looks, "Reads output from a program or your terminal.", nil,
		func(_ context.Context, u use, in struct {
			ID         string `json:"id" about:"program or terminal id"`
			Lines      int    `json:"lines,omitempty" about:"max lines (80 default, 1000 max)"`
			Grep       string `json:"grep,omitempty" about:"case-insensitive filter"`
			SinceBytes int    `json:"sinceBytes,omitempty" about:"cursor from prior nextBytes"`
		}) (tools.Result, error) {
			if in.Lines <= 0 {
				in.Lines = 80
			}
			if in.SinceBytes < 0 {
				return tools.Result{}, tools.Mistake("sinceBytes must be >= 0.")
			}
			me, _ := u.Thread()
			s.mu.Lock()
			defer s.mu.Unlock()
			var progIDs, termIDs []string
			for _, p := range u.ss.procs {
				visible := !p.extra && !p.Own || p.by != "" && p.by == me
				if !visible {
					continue
				}
				if p.Own {
					termIDs = append(termIDs, p.ID)
				} else {
					progIDs = append(progIDs, p.ID)
				}
				if p.ID == in.ID {
					text, missed := formatOutput(p.past, p.printed, min(in.Lines, 1000), in.Grep, in.SinceBytes)
					header := fmt.Sprintf("Output for %s (nextBytes=%d).", p.Name, p.printed)
					if missed > 0 {
						header = fmt.Sprintf("Output for %s (nextBytes=%d, %d bytes omitted since offset %d).", p.Name, p.printed, missed, in.SinceBytes)
					}
					return tools.Result{Text: header + "\n" + quoted("what "+p.Name+" printed", text)}, nil
				}
			}
			return tools.Result{}, missingProgramErr(progIDs, termIDs)
		})
	add(s, "app_run", "Start or stop the app", usual, "Starts, stops, or restarts approved project programs.",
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

func missingProgramErr(progIDs, termIDs []string) error {
	if len(progIDs) == 0 && len(termIDs) == 0 {
		return noProgram
	}
	var parts []string
	parts = append(parts, "There is no such program.")
	if len(progIDs) > 0 {
		parts = append(parts, "Programs: "+strings.Join(progIDs, ", ")+".")
	}
	if len(termIDs) > 0 {
		parts = append(parts, "Terminals: "+strings.Join(termIDs, ", ")+".")
	}
	return agent.Refused(strings.Join(parts, " "))
}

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
// It fast-fails if any program exits with a nonzero code, and includes recent logs on timeout.
func (s *Server) settled(ctx context.Context, list []*proc) (string, bool) {
	deadline := time.Now().Add(settledWait)
	var lastOut []string
	var lastFailed bool
	for {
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
					line += fmt.Sprintf(" (exit %d)", p.Code)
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
		if !busy || failed {
			s.mu.Unlock()
			return strings.Join(out, "\n"), failed
		}
		if time.Now().After(deadline) {
			// Include recent log tail for programs that are still starting.
			for i, p := range list {
				if p.Status != ended && !(p.Ready && p.Address != "") && len(p.past) > 0 {
					lastOut[i] += ", the last it printed:\n" + quoted("output", lastLines(p.past, 30))
				}
			}
			s.mu.Unlock()
			return strings.Join(lastOut, "\n") + "\nIt is still starting. Look again with weft_state and app_output.", lastFailed
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return strings.Join(out, "\n"), failed
		case <-time.After(settledPoll):
		}
	}
}

// safeCut advances cut so it never splits a UTF-8 rune or an ANSI escape sequence.
func safeCut(past []byte, cut int) int {
	if cut <= 0 {
		return 0
	}
	if cut >= len(past) {
		return len(past)
	}
	lookStart := max(0, cut-512)
	if esc := bytes.LastIndexByte(past[lookStart:cut], 0x1b); esc >= 0 {
		abs := lookStart + esc
		if abs+1 < len(past) && past[abs+1] == '\\' && abs+2 > cut {
			cut = abs + 2
		} else if m := ansiSeq.FindIndex(past[abs:min(len(past), abs+512)]); m != nil && m[0] == 0 && abs+m[1] > cut {
			cut = abs + m[1]
		} else if abs+1 < len(past) && past[abs+1] == '[' {
			// Unterminated CSI spanning cut: skip parameter/intermediate bytes and final byte if present.
			i := cut
			for i < len(past) && i < abs+64 && past[i] >= 0x20 && past[i] <= 0x3f {
				i++
			}
			if i < len(past) && past[i] >= 0x40 && past[i] <= 0x7e {
				cut = i + 1
			} else {
				cut = i
			}
		}
	}
	for cut < len(past) && !utf8.RuneStart(past[cut]) {
		cut++
	}
	return cut
}

func formatOutput(past []byte, printed, n int, grep string, sinceBytes int) (text string, missed int) {
	base := printed - len(past)
	data := past
	if sinceBytes > 0 {
		if sinceBytes >= printed {
			return "", 0
		}
		if sinceBytes < base {
			missed = base - sinceBytes
		} else {
			data = past[safeCut(past, sinceBytes-base):]
		}
	}
	raw := cleanLines(data, n, grep)
	return raw, missed
}

func cleanLines(past []byte, n int, grep string) string {
	omitted := 0
	total := len(past)
	data := past
	if len(data) > keepOutput {
		cut := safeCut(data, len(data)-keepOutput)
		omitted = cut
		data = data[cut:]
	}
	text := strings.TrimRight(strings.ToValidUTF8(term.Plain(data), ""), "\n ")
	lines := strings.Split(text, "\n")
	if grep != "" {
		needle := strings.ToLower(grep)
		filtered := make([]string, 0, len(lines))
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), needle) {
				filtered = append(filtered, line)
			}
		}
		lines = filtered
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := strings.Join(lines, "\n")
	if omitted > 0 {
		header := fmt.Sprintf("[truncated: %d of %d bytes omitted]\n", omitted, total)
		return header + out
	}
	return out
}

func lastLines(past []byte, n int) string {
	return cleanLines(past, n, "")
}
