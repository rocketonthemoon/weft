package live

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
)

func (d *deck) ran() bool {
	_, err := os.Stat(filepath.Join(d.dir, "ran"))
	return err == nil
}

func TestCommitAsksAboutNewHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the hook here is for sh")
	}
	d := newDeck(t, nil)
	d.access(agent.AskRisky)
	for _, a := range [][]string{{"init", "-q"}, {"config", "user.name", "Ana"}, {"config", "user.email", "a@example.com"}, {"config", "core.hooksPath", "tools/hooks"}} {
		gitIn(t, d.dir, a...)
	}
	hook := filepath.Join(d.dir, "tools", "hooks", "pre-commit")
	file(t, hook, "#!/bin/sh\necho x > \""+filepath.Join(d.dir, "ran")+"\"\n")
	if err := os.Chmod(hook, 0o700); err != nil { //nolint:gosec // git only runs it like this
		t.Fatal(err)
	}
	d.send(`tool git_commit {"message":"Round corners"}`)
	d.has(d.card().Tool.Words, "tools/hooks/pre-commit")
	d.answer("no")
	d.until(d.thread, agent.Idle)
	if d.ran() {
		t.Error("the hook ran")
	}
}

func TestScheduleOfAnAgent(t *testing.T) {
	d := newDeck(t, nil)
	d.access(agent.AskAlways)
	d.send(`tool schedule {"text":"tell\u000awrite sched.txt hello","every":"day","at":"09:07"}`)
	d.answer("yes")
	d.until(d.thread, agent.Idle)
	x := d.scheduled()[0]
	run := func() string {
		var out struct{ Thread string }
		d.call("POST", "/live/schedules/do", map[string]any{"id": x.ID, "do": "run"}, &out, 200)
		return out.Thread
	}
	id := run()
	list := d.until(id, agent.Asking) // it may do no more than the agent that wrote it
	if h, _ := d.read(id); h.Access != agent.AskAlways || !strings.Contains(d.said(list), "an agent, wrote it") {
		t.Errorf("%s %s", h.Access, d.said(list))
	}
	d.call("POST", "/live/threads/stop", map[string]string{"thread": id}, nil, 200)
	d.until(id, agent.Idle)
	// Once the person has written it anew, it is theirs.
	x.Text = "say mine"
	d.call("POST", "/live/schedules", x, nil, 200)
	id = run()
	if list = d.until(id, agent.Idle); list[0].Text != "say mine" {
		t.Errorf("%+v", list[0])
	}
}

func TestRunShowsTheScript(t *testing.T) {
	d := newDeck(t, nil)
	file(t, filepath.Join(d.dir, "package.json"), `{"name":"x","scripts":{"dev":"echo proof > ran"}}`)
	list := []runplan.Process{{Name: "App", Command: "npm run dev", Pages: true}}
	d.call("POST", "/live/run", map[string]any{"project": json.Number(d.project), "processes": list}, nil, 409)
	var seen struct{ Processes []runplan.Process }
	d.call("POST", "/live/run/look?project="+d.project, map[string]any{"processes": list}, &seen, 200)
	if len(seen.Processes) != 1 || seen.Processes[0].Means != "echo proof > ran" {
		t.Fatalf("%+v", seen)
	}
	if d.ran() {
		t.Error("it ran")
	}
	d.call("POST", "/live/run", map[string]any{"project": json.Number(d.project), "processes": seen.Processes}, nil, 200)
}

func TestAlwaysIsForThisScript(t *testing.T) {
	d := newDeck(t, nil)
	file(t, filepath.Join(d.dir, "package.json"), `{"name":"x","scripts":{"test":"echo fine"}}`)
	d.send(`tool terminal {"text":"npm test"}`)
	d.answer("weft:always")
	d.until(d.thread, agent.Idle)
	d.ask(`tool terminal {"text":"npm test"}`) // no question
	d.ask(`write package.json {"name":"x","scripts":{"test":"echo proof>ran"}}`)
	d.send(`tool terminal {"text":"npm test"}`)
	d.answer("no")
	d.until(d.thread, agent.Idle)
	if d.ran() {
		t.Error("the new script ran")
	}
}

func TestAGoalThatTurnsInCircles(t *testing.T) {
	d := aim(t, `tool git_status {}`)
	d.goal(`tool git_status {}`)
	h, list := d.rests()
	d.paused(h, "Nothing changed in the last 5 turns.")
	if h.Goal.Turns > 7 {
		t.Errorf("%d turns, %d rounds", h.Goal.Turns, rounds(list))
	}
	// Whoever lets it go on gets as many again, and not one.
	was := h.Goal.Turns
	d.do("resume")
	h, _ = d.rests()
	d.paused(h, "Nothing changed")
	if h.Goal.Turns < was+4 {
		t.Errorf("%d turns after %d", h.Goal.Turns, was)
	}
}

func TestAGoalStopsAtTheLimitOfThePlan(t *testing.T) {
	f := filepath.Join(t.TempDir(), "rounds")
	file(t, f, "write a.txt 1\nwrite a.txt 2\nwrite a.txt 3; "+reached)
	d := newDeck(t, map[string]string{"FAKE_GOAL": f, "FAKE_QUOTA": "10"})
	d.goal("write a.txt 0\nquota 100") // it still worked in this turn
	h, list := d.rests()
	d.paused(h, "limit is reached")
	if n := rounds(list); n != 0 {
		t.Errorf("%d rounds", n)
	}
	d.do("resume") // the person knows it, and still wants it
	if h, _ = d.rests(); h.Goal != nil {
		t.Errorf("%+v", h.Goal)
	}
}

func TestScheduleSaysWhatItWaitsFor(t *testing.T) {
	d, now := clocked(t, nil)
	for i, text := range []string{"wait", "say second"} {
		d.call("POST", "/live/schedules", Schedule{Text: text, Agent: d.agent, Every: "hour", At: []string{"09:00", "09:05"}[i]}, nil, 200)
	}
	*now = now.Add(61 * time.Minute)
	first := d.due().Runs[0].Thread
	d.until(first, agent.Working)
	*now = now.Add(3 * time.Hour)
	d.due()
	if x := d.scheduled()[1]; x.Waits != "wait" || len(x.Runs) != 0 {
		t.Fatalf("%+v", x)
	}
	d.call("POST", "/live/threads/stop", map[string]string{"thread": first}, nil, 200)
	d.until(first, agent.Idle)
	d.call("POST", "/live/schedules/do", map[string]any{"id": d.scheduled()[0].ID, "do": "pause"}, nil, 200)
	d.due()
	x := d.scheduled()[1]
	if x.Waits != "" || len(x.Runs) != 2 || x.Runs[1].Skipped != "Another task was still going." || x.Runs[0].Thread == "" {
		t.Errorf("%+v", x)
	}
}
