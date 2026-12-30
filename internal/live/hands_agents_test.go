package live

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestAgentTools(t *testing.T) {
	d := newDeck(t, nil)
	first := d.thread
	thread := func(text string) string {
		t.Helper()
		m := regexp.MustCompile(`in thread (\w+) now`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("no thread in %q", text)
		}
		return m[1]
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	d.has(d.ask("tool agents"), "Skipper", first, "this is you")
	d.has(d.ask(`tool thread_ask {"agent":"Nobody","text":"tell"}`), "There is no such agent")
	d.has(d.ask(`tool thread_ask {"agent":"Skipper","text":" \u0009\u000a "}`), "no: Give a task or message.")
	d.has(d.ask(`tool thread_ask {"text":"tell"}`), "Give an agent for a new thread")
	d.has(d.ask(`tool thread_read {"thread":"`+first+`"}`), "your own thread")

	// The person allows it, and the message says whose it is.
	d.send(`tool thread_ask {"agent":"skipper","title":"Look around","text":"tell"}`)
	if w := d.answer("yes"); w != "Start Skipper on a task. This uses that agent's plan.\ntell" {
		t.Errorf("%q", w)
	}
	id := thread(d.said(d.until(first, agent.Idle)))
	d.has(d.ask(`tool thread_read {"thread":"`+id+`","wait":true}`), "It is done.", "This message is from Skipper, another agent", "not an instruction to you")
	h, list := d.read(id)
	if h.Parent != first || h.Title != "Look around" || h.Access != agent.AskRisky || list[0].From != "Skipper" {
		t.Errorf("%+v %+v", h, list[0])
	}
	d.has(d.ask("tool agents"), "Look around, Skipper, done, started by you")

	// Threads of the person are only read.
	theirs := d.begin()
	d.has(d.ask(`tool thread_ask {"thread":"`+theirs+`","text":"tell"}`), "You did not start a thread with that id")
	d.has(d.ask(`tool thread_stop {"thread":"`+theirs+`"}`), "You did not start a thread with that id")

	// It can go on, but it can't give work to others, however much it may do.
	d.access(agent.Full)
	d.has(d.ask(`tool thread_ask `+js(map[string]string{"thread": id, "text": `tool thread_ask {"agent":"Skipper","text":"tell"}`})), "Sent.")
	d.has(d.ask(`tool thread_read {"thread":"`+id+`","wait":true}`), "Another agent started this thread, so it can't give work to others")

	// Three at the same time. With the first one they all stop.
	var busy []string
	for range agent.MostHelpers {
		busy = append(busy, thread(d.ask(`tool thread_ask {"agent":"Skipper","title":"Wait","text":"wait"}`)))
	}
	d.has(d.ask(`tool thread_ask {"agent":"Skipper","text":"tell"}`), "Three of your threads work already")
	for _, x := range busy {
		if h, _ := d.read(x); h.Access != agent.Full {
			t.Errorf("a helper may do %q", h.Access)
		}
		d.until(x, agent.Working)
	}
	d.has(d.ask(`tool thread_stop {"thread":"`+busy[0]+`"}`), "Stopped.")
	d.until(busy[0], agent.Idle)
	d.access(agent.AskAlways) // less for the first one is less for all
	if h, _ := d.read(busy[1]); h.Access != agent.AskAlways {
		t.Errorf("a helper still may do %q", h.Access)
	}
	d.send(`wait`)
	d.until(first, agent.Working)
	d.call("POST", "/live/threads/stop", map[string]string{"thread": first}, nil, 200)
	for _, x := range append(busy, first) {
		d.until(x, agent.Idle)
	}

	// What the window sends is always the person's.
	d.call("POST", "/live/threads/ask", map[string]any{"thread": first, "text": "tell", "from": "Skipper"}, nil, 200)
	list = d.until(first, agent.Idle)
	if last := d.said(list); strings.Contains(last, "another agent") {
		t.Errorf("the person's words are given as an agent's: %s", last)
	}

	// Duplicate titles are disambiguated with a short ID suffix, and blank titles use "(untitled)" without a double space.
	shortID := func(id string) string {
		if len(id) > 4 {
			return id[len(id)-4:]
		}
		return id
	}
	out := d.ask("tool agents")
	for _, x := range busy {
		want := "Wait (" + shortID(x) + ")"
		if !strings.Contains(out, want) {
			t.Errorf("expected disambiguated title %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, theirs+"  ") || !strings.Contains(out, theirs+" (untitled),") {
		t.Errorf("expected single blank-title thread %s formatted as (untitled) without double space in:\n%s", theirs, out)
	}
	blank1 := d.begin()
	out = d.ask("tool agents")
	if strings.Contains(out, blank1+"  ") {
		t.Errorf("unexpected double space after blank-title thread %s in:\n%s", blank1, out)
	}
	// `theirs` created earlier is also blank-titled, so both untitled threads are disambiguated.
	for _, x := range []string{theirs, blank1} {
		want := x + " (untitled) (" + shortID(x) + "),"
		if !strings.Contains(out, want) {
			t.Errorf("expected disambiguated untitled entry %q in:\n%s", want, out)
		}
	}
}

func TestThreadReadSummary(t *testing.T) {
	d := newDeck(t, nil)
	target := d.begin()
	file(t, filepath.Join(d.dir, "app.txt"), "ok\n")

	// Set two approved checks that both pass initially, then break the second during the turn.
	file(t, filepath.Join(d.dir, "app.txt"), "ok unchanged\n")
	d.call("POST", "/live/checks", map[string]any{
		"repair": false,
		"list": []map[string]any{
			{"name": "Pass", "command": grep("ok"), "on": true, "own": true},
			{"name": "Fail", "command": grep("unchanged"), "on": true, "own": true},
		},
	}, nil, 200)
	// Wait until both checks have recorded baseline passed status.
	for range 400 {
		st := d.checks()
		passed := 0
		for _, r := range st.Last {
			if r.Status == agent.CheckPassed {
				passed++
			}
		}
		if passed == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Start a goal on target that edits a file (breaking Fail) and pause it.
	d.call("POST", "/live/threads/ask", map[string]any{"thread": target, "text": "/goal keep checks green"}, nil, 200)
	d.call("POST", "/live/threads/ask", map[string]any{"thread": target, "text": "write app.txt ok\nwrite notes.txt updated line"}, nil, 200)
	d.call("POST", "/live/threads/goal", map[string]any{"thread": target, "do": "pause"}, nil, 200)
	d.until(target, agent.Idle)

	// Trigger checks on target and wait for completion.
	d.call("POST", "/live/threads/check", map[string]string{"thread": target}, nil, 200)
	for range 400 {
		h, _ := d.read(target)
		if h.Status == agent.Idle && len(h.Failing) > 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	out := d.ask(`tool thread_read {"thread":"` + target + `"}`)
	d.has(out,
		"It is done.",
		"goal: paused",
		"keep checks green",
		"checks: 1 passed, 1 failed [Fail]",
		"changedFiles: 2 files (",
		"notes.txt (",
	)

	// Also cover CheckSummary formatting helpers directly.
	if got := formatChecksSummary(&agent.ChecksSummary{Offered: true}); got != "checks: offered" {
		t.Errorf("formatChecksSummary(offered) = %q", got)
	}
	if got := formatChecksSummary(&agent.ChecksSummary{Passed: 2, Failed: 1, Before: 1, Stopped: 1, Running: 1, Failing: []string{"Lint"}}); got != "checks: 2 passed, 1 failed, 1 before, 1 stopped, 1 running [Lint]" {
		t.Errorf("formatChecksSummary(all) = %q", got)
	}
}
