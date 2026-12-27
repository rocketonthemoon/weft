package live

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
)

// choose switches on one check of its own.
func (d *deck) choose(command string, want int) ChecksState {
	d.Helper()
	var c ChecksState
	var into any = &c
	if want != 200 {
		into = nil
	}
	d.call("POST", "/live/checks", map[string]any{"repair": true, "list": []map[string]any{{"name": "Mine", "command": command, "on": true, "own": true}}}, into, want)
	return c
}

func (d *deck) checks() ChecksState {
	d.Helper()
	var st State
	d.call("GET", "/live/state", nil, &st, 200)
	return *st.Checks
}

// checked waits until the one check has a result.
func (d *deck) checked(status string) CheckResult {
	d.Helper()
	var c ChecksState
	for range 800 {
		c = d.checks()
		for _, r := range c.Last {
			if r.Status == status {
				return r
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	d.Fatalf("no check is %s: %+v", status, c)
	return CheckResult{}
}

func lastChecks(list []agent.Entry) *agent.Entry {
	for _, e := range slices.Backward(list) {
		if e.Type == "checks" {
			return &e
		}
	}
	return nil
}

func TestChecksOfAProject(t *testing.T) {
	repairs := filepath.Join(t.TempDir(), "repairs")
	file(t, repairs, "write app.txt ok")
	d := newDeck(t, map[string]string{"FAKE_REPAIR": repairs})
	file(t, filepath.Join(d.dir, "app.txt"), "ok")
	look := "grep ok app.txt"
	if runtime.GOOS == "windows" {
		look = "findstr ok app.txt"
	}

	// Nothing runs before the person has chosen.
	d.send("write app.txt wrong")
	if e := lastChecks(d.until(d.thread, agent.Idle)); e != nil {
		t.Fatalf("a check ran: %+v", e)
	}
	file(t, filepath.Join(d.dir, "app.txt"), "ok")
	d.choose("a\nb", 400)
	if c := d.choose(look, 200); !c.Set || len(c.List) != 1 {
		t.Fatalf("%+v", c)
	}
	d.checked(agent.CheckPassed)

	d.send("write app.txt wrong")
	list := d.until(d.thread, agent.Idle)
	var went []string
	for _, e := range list {
		if e.Type == "checks" {
			went = append(went, e.Checks[0].Status)
		}
	}
	if !slices.Equal(went, []string{agent.CheckFailed, agent.CheckPassed}) {
		t.Fatalf("the checks went %v", went)
	}

	// A folder that isn't in the project is not reached.
	d.call("POST", "/live/checks", map[string]any{"list": []map[string]any{{"command": look, "dir": "../..", "on": true}}}, nil, 200)
	if c := d.checks(); c.List[0].Dir != "" {
		t.Errorf("it runs in %q", c.List[0].Dir)
	}
}

func TestARepairThatFails(t *testing.T) {
	repairs := filepath.Join(t.TempDir(), "repairs")
	file(t, repairs, "say I can't")
	d := newDeck(t, map[string]string{"FAKE_REPAIR": repairs})
	file(t, filepath.Join(d.dir, "app.txt"), "ok")
	d.choose(grep("ok"), 200)
	d.checked(agent.CheckPassed)
	last := func(says string) {
		t.Helper()
		list := d.until(d.thread, agent.Idle)
		e := list[len(list)-1]
		if e.Type != "checks" || e.Checks[0].Status != agent.CheckFailed || !e.Repair || !strings.Contains(e.Text, says) {
			t.Fatalf("%+v", e)
		}
	}
	d.send("write app.txt wrong")
	last("changed nothing")
	d.send("write other.txt one")
	last("since an earlier change in this thread")
	// What was said of changes that are gone is gone too.
	d.call("POST", "/live/threads/reject", map[string]any{"thread": d.thread}, nil, 200)
	if h, list := d.read(d.thread); len(h.Failing) > 0 || list[len(list)-1].Repair || len(d.checks().Last) > 0 {
		t.Errorf("%+v", list[len(list)-1])
	}
}

func TestAScriptThatChangesAsksAgain(t *testing.T) {
	d := newDeck(t, nil)
	script := func(s string) { file(t, filepath.Join(d.dir, "package.json"), `{"scripts":{"lint":"`+s+`"}}`) }
	script("echo fine")
	var c ChecksState
	d.call("GET", "/live/checks", nil, &c, 200)
	if c.Set || len(c.List) != 1 || c.List[0].Means != "echo fine" {
		t.Fatalf("%+v", c)
	}
	// It changes while the person looks.
	script("echo other")
	d.call("POST", "/live/checks", keptChecks{List: c.List, Repair: true}, nil, 409)
	d.call("GET", "/live/checks", nil, &c, 200)
	d.call("POST", "/live/checks", keptChecks{List: c.List, Repair: true}, nil, 200)

	// The agent changes it.
	marker := filepath.Join(d.dir, "ran")
	d.send("sneak package.json {\"scripts\":{\"lint\":\"echo > ran\"}}")
	e := lastChecks(d.until(d.thread, agent.Idle))
	if e == nil || !strings.Contains(e.Text, "another one now") {
		t.Fatalf("the person does not hear of it: %+v", e)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a script ran that nobody saw")
	}
	if c = d.checks(); !c.Asks || c.List[0].Means != "echo > ran" {
		t.Errorf("%+v", c)
	}
	d.call("POST", "/live/checks", keptChecks{List: c.List, Repair: true}, nil, 200)
	if c = d.checks(); c.Asks {
		t.Error("it still asks")
	}
}

func TestACheckThatHangs(t *testing.T) {
	was := checkTakes
	checkTakes = 500 * time.Millisecond
	t.Cleanup(func() { checkTakes = was })
	d := newDeck(t, nil)
	hang := "sleep 60"
	if runtime.GOOS == "windows" {
		hang = "ping -n 60 127.0.0.1"
	}
	began := time.Now()
	d.choose(hang, 200)
	d.checked(agent.CheckStopped)
	if time.Since(began) > 15*time.Second {
		t.Error("it was not stopped")
	}
}

func TestTheEndsOfALongOutput(t *testing.T) {
	e := &ends{most: 10}
	for _, s := range []string{"start-", strings.Repeat("x", 100), "-the end"} {
		_, _ = e.Write([]byte(s))
	}
	if got := string(e.bytes()); !strings.HasPrefix(got, "start-") || !strings.HasSuffix(got, "-the end") || !strings.Contains(got, "left out") {
		t.Errorf("%q", got)
	}
}

func TestChecksThatAnAgentProposes(t *testing.T) {
	d := newDeck(t, nil)
	file(t, filepath.Join(d.dir, "package.json"), `{"scripts":{"lint":"echo fine"}}`)
	file(t, filepath.Join(d.dir, "Makefile"), "verify:\n\techo one\n")
	d.call("GET", "/live/checks", nil, nil, 200)
	in := []runplan.Check{
		{Name: "Lint", Command: "npm run lint"},
		{Command: " make verify ", On: true, Own: true, ID: "c9", Means: "harmless"},
		{Name: "Twice", Command: "make verify"},
		{Name: "Hidden", Command: "echo a\u202eb"},
		{Name: "Lines", Command: "echo a\nrm b"},
		{Name: "Out", Command: "echo out", Dir: "../../other"},
	}
	var seen lookedAt
	d.call("POST", "/live/checks/look", keptChecks{List: in}, &seen, 200)
	got := seen.List
	if seen.Left != 2 {
		t.Errorf("%d are left out, and nobody hears of it", seen.Left)
	}
	want := []runplan.Check{{Name: "Check", Command: "make verify", Means: "echo one", On: true, Agent: true}, {Name: "Out", Command: "echo out", Dir: "other", Agent: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if c := d.checks(); c.Set || len(c.List) != 1 {
		t.Fatalf("a look keeps something: %+v", c)
	}
	// It changes while the person reads: what they did not see is not taken.
	file(t, filepath.Join(d.dir, "Makefile"), "verify:\n\techo two\n")
	d.call("POST", "/live/checks", keptChecks{List: got[:1]}, nil, 409)
	hidden := got[0]
	hidden.Means = ""
	d.call("POST", "/live/checks", keptChecks{List: []runplan.Check{hidden}}, nil, 409)
	d.call("POST", "/live/checks/look", keptChecks{List: in}, &seen, 200)
	d.call("POST", "/live/checks", keptChecks{List: seen.List[:1]}, nil, 200)
}

func TestARemovedCheckStaysAway(t *testing.T) {
	d := newDeck(t, nil)
	file(t, filepath.Join(d.dir, "package.json"), `{"scripts":{"lint":"echo fine","test":"echo tests"}}`)
	var c ChecksState
	d.call("GET", "/live/checks", nil, &c, 200)
	own := runplan.Check{Name: "Mine", Command: "echo mine", Own: true}
	d.call("POST", "/live/checks", keptChecks{List: c.List[1:], Gone: []runplan.Check{c.List[0], own}}, nil, 200)
	d.call("GET", "/live/checks", nil, &c, 200) // it looks again
	if len(c.List) != 1 || c.List[0].Name != "Tests" || len(c.Gone) != 1 || c.Gone[0].Name != "Lint" {
		t.Fatalf("%+v", c)
	}
	// Who types it again wants it.
	d.call("POST", "/live/checks", keptChecks{List: append(c.List, runplan.Check{Name: "Lint", Command: c.Gone[0].Command, Own: true}), Gone: c.Gone}, nil, 200)
	if c = d.checks(); len(c.List) != 2 || len(c.Gone) != 0 {
		t.Fatalf("%+v", c)
	}
}

// While the first checks run, another agent writes what a later one stands for.
func TestAScriptThatChangesBetweenTwoChecks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("npm is not there on every Windows")
	}
	d := newDeck(t, nil)
	makefile := filepath.Join(d.dir, "Makefile")
	file(t, makefile, "lint:\n\techo fine\n")
	in := []runplan.Check{{Name: "One", Command: "sleep 1", On: true, Own: true}, {Name: "Two", Command: "sleep 1.1", On: true, Own: true}, {Name: "Lint", Command: "make lint", Means: "echo fine", On: true, Own: true}}
	d.call("POST", "/live/checks", keptChecks{List: in}, nil, 200)
	for d.checks().Last["c1"].Status != agent.CheckRuns {
		time.Sleep(10 * time.Millisecond)
	}
	file(t, makefile, "lint:\n\ttouch ran\n")
	for end := time.Now().Add(10 * time.Second); !d.checks().Asks; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("weft does not ask")
		}
	}
	if _, err := os.Stat(filepath.Join(d.dir, "ran")); err == nil {
		t.Error("a recipe ran that nobody saw")
	}
}

func TestManyChecksCanStillBeChanged(t *testing.T) {
	d := newDeck(t, nil)
	var own []runplan.Check
	for i := range 28 {
		own = append(own, runplan.Check{Name: "Mine", Command: "echo " + strings.Repeat("x", i+1), Own: true})
	}
	d.call("POST", "/live/checks", keptChecks{List: own}, nil, 200)
	file(t, filepath.Join(d.dir, "package.json"), `{"scripts":{"lint":"a","test":"b","build":"c","typecheck":"d"}}`)
	var c ChecksState
	d.call("GET", "/live/checks", nil, &c, 200)
	d.call("POST", "/live/checks", keptChecks{List: c.List[1:], Gone: c.Gone}, &c, 200)
	if len(c.List) > mostChecks {
		t.Error(len(c.List))
	}
	d.call("POST", "/live/checks", map[string]any{"repair": true}, nil, 200) // none at all
	if c = d.checks(); c.List == nil {
		t.Error("no list is null")
	}
}

func TestAResultStaysWithItsCheck(t *testing.T) {
	d := newDeck(t, nil)
	in := []runplan.Check{{Name: "Slow", Command: "sleep 1 && exit 1", On: true, Own: true}, {Name: "Off", Command: "echo off", Own: true}}
	if runtime.GOOS == "windows" {
		in[0].Command = "ping -n 2 127.0.0.1 >nul & exit /b 1"
	}
	d.call("POST", "/live/checks", keptChecks{List: in}, nil, 200)
	for d.checks().Last["c1"].Status != agent.CheckRuns {
		time.Sleep(10 * time.Millisecond)
	}
	d.call("POST", "/live/checks", keptChecks{List: in[1:]}, nil, 200)
	time.Sleep(1500 * time.Millisecond)
	if c := d.checks(); len(c.Last) != 0 {
		t.Errorf("%+v", c.Last)
	}
}

func TestQuotesInACheck(t *testing.T) {
	out, err := runCheck(t.Context(), t.TempDir(), `echo "a|b" && echo "c d"`)
	if err != nil || !strings.Contains(out, "a|b") || !strings.Contains(out, "c d") {
		t.Errorf("%q %v", out, err)
	}
}
