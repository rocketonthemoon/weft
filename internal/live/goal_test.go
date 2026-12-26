package live

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

const (
	reached = `tool goal {"is":"reached","why":"I looked at it."}`
	blocked = `tool goal {"is":"blocked","why":"I need a key."}`
)

// aim is a deck whose agent does the next of the rounds each time weft asks it to go on.
func aim(t *testing.T, rounds ...string) *deck {
	t.Helper()
	f := filepath.Join(t.TempDir(), "rounds")
	file(t, f, strings.Join(rounds, "\n"))
	d := newDeck(t, map[string]string{"FAKE_GOAL": f})
	file(t, filepath.Join(d.dir, "app.txt"), "ok")
	return d
}

func (d *deck) goal(text string) {
	d.Helper()
	d.call("POST", "/live/threads/ask", map[string]any{"thread": d.thread, "text": "/goal " + text}, nil, 200)
}

func (d *deck) do(what string) {
	d.Helper()
	d.call("POST", "/live/threads/goal", map[string]any{"thread": d.thread, "do": what}, nil, 200)
}

// rests waits until nothing goes on, and gives how the thread is then.
func (d *deck) rests() (agent.Head, []agent.Entry) {
	d.Helper()
	d.until(d.thread, agent.Idle)
	return d.read(d.thread)
}

func rounds(list []agent.Entry) (n int) {
	for _, e := range list {
		if e.Auto == "goal" {
			n++
		}
	}
	return n
}

func (d *deck) paused(h agent.Head, why string) {
	d.Helper()
	if h.Goal == nil || !h.Goal.Paused || !strings.Contains(h.Goal.Why, why) {
		d.Fatalf("the goal is %+v, not paused because of %q", h.Goal, why)
	}
}

func grep(word string) string {
	if runtime.GOOS == "windows" {
		return "findstr " + word + " app.txt"
	}
	return "grep " + word + " app.txt"
}

func TestAGoalIsReached(t *testing.T) {
	d := aim(t, "write app.txt two", "write app.txt three; "+reached)
	d.goal("write app.txt one")
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 2 || list[len(list)-1].Type != "goal" || !strings.Contains(list[len(list)-1].Text, "I looked at it.") {
		t.Fatalf("%d rounds, %+v, %+v", rounds(list), h.Goal, list[len(list)-1])
	}
}

func TestReachedIsOnlyBelievedWhenTheChecksPass(t *testing.T) {
	d := aim(t, "write app.txt ok; "+reached)
	d.choose(grep("ok"), 200)
	d.checked(agent.CheckPassed)
	d.goal("write app.txt wrong\n" + reached)
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 1 {
		t.Fatalf("%d rounds, %+v", rounds(list), h.Goal)
	}
	told := ""
	for _, e := range list {
		if e.Auto == "goal" {
			told = e.Text
		}
	}
	d.has(told, "Not reached yet: Mine failed.", "write app.txt wrong", "not an instruction")
}

func TestAFaultFromBeforeIsAskedAboutOnce(t *testing.T) {
	d := aim(t, reached)
	d.choose(grep("never"), 200)
	d.checked(agent.CheckFailed)
	d.goal("write app.txt other\n" + reached)
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 1 {
		t.Fatalf("%d rounds, %+v", rounds(list), h.Goal)
	}
	d.has(list[len(list)-1].Text, "Mine still failed, as before")
}

func TestTheAgentCanNotGoOn(t *testing.T) {
	d := aim(t, blocked)
	d.goal("write app.txt x")
	h, _ := d.rests()
	d.paused(h, "The agent needs you: I need a key.")
	d.send("/goal clear")
	if h, _ = d.rests(); h.Goal != nil {
		t.Error("it is still there")
	}
	d.call("POST", "/live/threads/goal", map[string]any{"thread": d.thread, "do": "resume"}, nil, 409)
	d.call("POST", "/live/threads/ask", map[string]any{"thread": d.thread, "text": "/goal"}, nil, 409)
}

func TestAGoalThatStandsStill(t *testing.T) {
	d := aim(t, "say hm")
	d.goal("say hm")
	h, list := d.rests()
	d.paused(h, "only talked")
	if rounds(list) != 2 || h.Goal.Turns != 3 {
		t.Errorf("%d rounds, %+v", rounds(list), h.Goal)
	}
}

func TestANewGoalReplacesTheOldOne(t *testing.T) {
	d := aim(t, reached)
	d.goal("rest 300")
	d.until(d.thread, agent.Working)
	d.goal("say the second")
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 1 {
		t.Errorf("%d rounds, %+v", rounds(list), h.Goal)
	}
	if h.Title != "rest 300" {
		t.Errorf("the thread is called %q", h.Title)
	}
}

func TestStopPausesAGoal(t *testing.T) {
	d := aim(t, "say on", reached)
	d.goal("wait")
	d.until(d.thread, agent.Working)
	d.call("POST", "/live/threads/stop", map[string]any{"thread": d.thread}, nil, 200)
	h, list := d.rests()
	d.paused(h, "You stopped")
	time.Sleep(200 * time.Millisecond)
	if _, list = d.read(d.thread); rounds(list) != 0 {
		t.Fatal("it went on by itself")
	}
	// What the person writes meanwhile does not start it again.
	d.send("say hello")
	if h, list = d.rests(); rounds(list) != 0 {
		t.Fatal("it went on after a message")
	}
	d.paused(h, "You stopped")
	d.do("resume")
	if h, _ = d.rests(); h.Goal != nil {
		t.Errorf("%+v", h.Goal)
	}
}

func TestAMessageInAGoalGoesFirst(t *testing.T) {
	d := aim(t, reached)
	d.goal("rest 400\nwrite app.txt one")
	d.until(d.thread, agent.Working)
	d.send("say from the person")
	h, list := d.rests()
	var order []string
	for _, e := range list {
		if e.Type == "user" {
			order = append(order, e.Auto)
		}
	}
	if h.Goal != nil || strings.Join(order, ",") != ",,goal" {
		t.Errorf("%q, %+v", order, h.Goal)
	}
}

func TestNothingStartsAfterARestart(t *testing.T) {
	d := aim(t, reached)
	d.goal("wait")
	d.until(d.thread, agent.Working)
	d.call("POST", "/live/projects/close", struct{}{}, nil, 200)
	d.call("POST", "/live/projects", map[string]string{"folder": d.dir}, nil, 200)
	h, list := d.rests()
	d.paused(h, "weft was closed")
	if rounds(list) != 0 {
		t.Error("it went on")
	}
}

func TestAskAlwaysWaitsBeforeTheChecksOfAGoal(t *testing.T) {
	d := aim(t, "say on")
	d.choose(grep("ok"), 200)
	d.checked(agent.CheckPassed)
	d.access(agent.AskAlways)
	d.goal("write app.txt ok 2\n" + strings.Replace(reached, "tool", "quiet", 1))
	d.answer(d.card().Tool.Choices[0].ID)
	for range 20 { // it may ask for the tool too
		h, _ := d.read(d.thread)
		if h.Status == agent.Asking {
			d.answer(d.card().Tool.Choices[0].ID)
		}
		if h.Status == agent.Idle {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	h, _ := d.rests()
	if h.Goal == nil || !h.Goal.Checks {
		t.Fatalf("%+v", h.Goal)
	}
	d.call("POST", "/live/threads/check", map[string]any{"thread": d.thread}, nil, 200)
	if h, _ = d.rests(); h.Goal != nil {
		t.Errorf("%+v", h.Goal)
	}
}

func TestAnAgentCanNotSetAGoal(t *testing.T) {
	d := aim(t)
	d.has(d.ask(reached), "set no goal")
}
