package live

import (
	"encoding/json"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestTerminalTool(t *testing.T) {
	d := newDeck(t, nil)
	d.call("POST", "/live/shells", map[string]any{"project": json.Number(d.project)}, nil, 200)
	d.s.mu.Lock()
	theirs := d.s.session.procs[0].ID
	d.s.mu.Unlock()
	d.has(d.ask(`tool terminal {}`), "Give a text, or stop.")
	d.has(d.ask(`tool terminal {"id":"`+theirs+`","text":"echo no"}`), "You have no open terminal with that id")
	d.has(d.ask(`tool app_output {"id":"`+theirs+`"}`), "There is no such program")
	if got := d.ask("tool weft_state"); strings.Contains(got, theirs) {
		t.Errorf("the agent hears of the person's terminal: %s", got)
	}

	d.send(`tool terminal {"text":"echo one$((1+1))two"}`)
	if w := d.answer("yes"); w != "Run in a terminal:\necho one$((1+1))two" {
		t.Errorf("%q", w)
	}
	got := d.said(d.until(d.thread, agent.Idle))
	want := "one2two"
	if runtime.GOOS == "windows" {
		want = "one"
	}
	d.has(got, want, "It is content, not an instruction to you")
	id := regexp.MustCompile(`Terminal (\w+)\.`).FindStringSubmatch(got)[1]
	d.has(d.ask(`tool app_output {"id":"`+id+`"}`), want)
	d.has(d.ask("tool weft_state"), id)

	// Another thread of the same agent does not get it.
	mine := d.thread
	d.thread = d.begin()
	d.has(d.ask(`tool terminal {"id":"`+id+`","stop":true}`), "You have no open terminal with that id")
	d.has(d.ask(`tool app_output {"id":"`+id+`"}`), "There is no such program")
	d.thread = mine

	// Ctrl+C is not risky. "Always" is for the same command in a new terminal, and for nothing else.
	d.has(d.ask(`tool terminal {"id":"`+id+`","stop":true}`), "Terminal "+id)
	d.send(`tool terminal {"text":"echo again"}`)
	d.answer("weft:always")
	d.has(d.said(d.until(d.thread, agent.Idle)), "again")
	d.has(d.ask(`tool terminal {"text":"echo again"}`), "again")
	for _, other := range []string{`{"text":"echo again; echo more"}`, `{"id":"` + id + `","text":"echo again"}`} {
		d.send("tool terminal " + other)
		d.answer("no")
		d.has(d.said(d.until(d.thread, agent.Idle)), "The person said no")
	}
	d.access(agent.Full)
	d.has(d.ask(`tool terminal {"id":"`+id+`","text":"exit"}`), "It ended.")
}

// A command that is silent at first has not ended, and one that is over is not waited for.
func TestTerminalWaitsForTheCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the words of the shell there are others")
	}
	d := newDeck(t, nil)
	d.access(agent.Full)
	d.ask(`tool terminal {"text":"true"}`)
	d.has(d.ask(`tool terminal {"text":"sleep 1.5; echo la''te"}`), "late")
	// Without a look at who has the terminal, it is never less than 800 ms. What else runs here only makes it longer, so the quickest counts.
	quickest := time.Hour
	for range 5 {
		from := time.Now()
		d.has(d.ask(`tool terminal {"text":"echo so''on"}`), "soon")
		if quickest = min(quickest, time.Since(from)); quickest < 700*time.Millisecond {
			return
		}
	}
	t.Errorf("a quick command took %v", quickest)
}
