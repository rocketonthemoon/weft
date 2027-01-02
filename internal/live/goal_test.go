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
	end := list[len(list)-1]
	d.has(end.Text, "The agent says that the goal is reached", "Mine already failed before this")
	if !end.Unsure {
		t.Error("it shows as done")
	}
}

func TestTheAgentCanNotGoOn(t *testing.T) {
	d := aim(t, blocked)
	d.goal("write app.txt x")
	h, _ := d.rests()
	d.paused(h, "The agent needs you: I need a key.")
	// The answer of the person wakes it, and what the agent then says counts.
	d.send(reached)
	if h, _ = d.rests(); h.Goal != nil {
		t.Errorf("%+v", h.Goal)
	}
	d.goal("write app.txt y")
	h, _ = d.rests()
	d.paused(h, "I need a key.")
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
	d.paused(h, "without doing anything")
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
	h, _ := d.rests()
	d.paused(h, "You stopped")
	time.Sleep(200 * time.Millisecond)
	if _, list := d.read(d.thread); rounds(list) != 0 {
		t.Fatal("it went on by itself")
	}
	// How to do it instead is what it goes on with.
	d.send("say hello")
	if h, list := d.rests(); rounds(list) != 2 || h.Goal != nil {
		t.Fatalf("%d rounds, %+v", rounds(list), h.Goal)
	}
}

func TestOnlyThePersonEndsTheirPause(t *testing.T) {
	d := aim(t, reached)
	d.goal("rest 300")
	d.until(d.thread, agent.Working)
	d.do("pause")
	d.rests()
	d.send("say something else")
	h, list := d.rests()
	d.paused(h, "You paused it.")
	if rounds(list) != 0 {
		t.Error("it went on")
	}
	// To clear it does not stop what the person asked for meanwhile.
	d.send("rest 400\nsay all done")
	d.until(d.thread, agent.Working)
	d.do("clear")
	h, list = d.rests()
	if h.Goal != nil || !strings.Contains(list[len(list)-1].Text, "all done") {
		t.Errorf("%+v, %+v", h.Goal, list[len(list)-1])
	}
}

func TestWhatIsWrittenWhileItStops(t *testing.T) {
	d := aim(t)
	d.send("rest 700")
	d.until(d.thread, agent.Working)
	d.send("say before")
	d.call("POST", "/live/threads/stop", map[string]any{"thread": d.thread}, nil, 200)
	if h, _ := d.read(d.thread); !h.Stopping {
		t.Skip("it stopped at once")
	}
	d.send("say instead")
	h, list := d.rests()
	if len(h.Queue) != 1 || h.Queue[0].Text != "say before" || list[len(list)-1].Text != "instead" {
		t.Errorf("%+v waits, the last is %+v", h.Queue, list[len(list)-1])
	}
}

func TestReachedIsNotLostToAMessage(t *testing.T) {
	d := aim(t, "say on")
	d.goal("rest 400\n" + reached)
	d.until(d.thread, agent.Working)
	d.send("say thanks")
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 0 || !list[len(list)-1].Unsure {
		t.Errorf("%d rounds, %+v", rounds(list), h.Goal)
	}
	d.has(list[len(list)-1].Text, "no checks to run")
}

func TestACheckThatDoesNotEnd(t *testing.T) {
	was := checkTakes
	checkTakes = 300 * time.Millisecond
	t.Cleanup(func() { checkTakes = was })
	d := aim(t, "say on")
	d.choose(sleeps(), 200)
	d.checked(agent.CheckStopped)
	d.goal("write app.txt y\n" + reached)
	h, _ := d.rests()
	d.paused(h, "Mine did not finish")
}

func sleeps() string {
	if runtime.GOOS == "windows" {
		return "ping -n 20 127.0.0.1"
	}
	return "sleep 20"
}

func TestClearWhileItAsks(t *testing.T) {
	d := aim(t, "say on")
	d.access(agent.AskAlways)
	d.goal("write app.txt z")
	e := d.card()
	no := ""
	for _, c := range e.Tool.Choices {
		if c.Kind == "reject_once" {
			no = c.ID
		}
	}
	d.call("POST", "/live/threads/answer", map[string]any{"thread": d.thread, "entry": e.ID, "choice": no, "instead": map[string]any{"text": "/goal clear"}}, nil, 200)
	h, list := d.rests()
	if h.Goal != nil || rounds(list) != 0 || len(h.Queue) != 0 {
		t.Errorf("%d rounds, %+v, %+v", rounds(list), h.Goal, h.Queue)
	}
}

func TestAGoalAtTheLimit(t *testing.T) {
	f := filepath.Join(t.TempDir(), "rounds")
	file(t, f, "say on")
	d := newDeck(t, map[string]string{"FAKE_GOAL": f, "FAKE_QUOTA": "100"})
	d.goal("quota 100\nsay You have hit your limit.")
	h, list := d.rests()
	d.paused(h, "Your 5-hour limit is reached. It starts anew")
	if rounds(list) != 0 {
		t.Errorf("%d rounds", rounds(list))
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
	// It may ask for the tool too. An answer is taken a moment before the thread stops asking, so each question is answered once.
	d.card()
	answered := map[int]bool{}
	for range 1200 {
		h, list := d.read(d.thread)
		if h.Status == agent.Idle {
			break
		}
		for _, e := range list {
			if h.Status == agent.Asking && e.Tool != nil && len(e.Tool.Choices) > 0 && !answered[e.ID] {
				answered[e.ID] = true
				d.call("POST", "/live/threads/answer", map[string]any{"thread": d.thread, "entry": e.ID, "choice": e.Tool.Choices[0].ID}, nil, 200)
			}
		}
		time.Sleep(25 * time.Millisecond)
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

func TestTheAgentHearsWhatAGoalWaitedFor(t *testing.T) {
	d := aim(t, blocked)
	d.goal("write app.txt x")
	h, _ := d.rests()
	d.paused(h, "I need a key.")
	// Something else is asked: the agent can say at once that it still waits, and is not sent on.
	d.send("tell\n" + blocked)
	h, list := d.rests()
	d.paused(h, "I need a key.")
	if n := rounds(list); n != 1 {
		t.Errorf("weft sent it on: %d rounds", n)
	}
	said := ""
	for _, e := range list {
		said += e.Text
	}
	d.has(said, "waited, and the person read: The agent needs you: I need a key.")
}

func TestAPauseWhileTheChecksRunIsAPause(t *testing.T) {
	d := aim(t, "say on")
	slow := "sleep 1 && exit 1"
	if runtime.GOOS == "windows" {
		slow = "ping -n 2 127.0.0.1 >nul & exit /b 1"
	}
	d.choose(slow, 200)
	d.checked(agent.CheckFailed)
	d.goal("write app.txt y")
	d.until(d.thread, agent.Checking)
	d.do("pause")
	h, list := d.rests()
	d.paused(h, "You paused it")
	time.Sleep(200 * time.Millisecond)
	if _, now := d.read(d.thread); len(now) != len(list) || rounds(now) != 0 {
		t.Fatalf("it went on: %+v", now[len(now)-1])
	}
}
