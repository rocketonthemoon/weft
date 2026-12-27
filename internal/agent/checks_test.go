package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// proof is a check that reads a file of the project: "ok" passes, all else fails with what it says.
type proof struct {
	*bench
	runs   atomic.Int32
	run    atomic.Bool
	repair atomic.Bool
	hold   chan struct{} // if set, a check waits for it
	does   func()        // what a check does to the project
}

func (p *proof) check(ctx context.Context, how CheckRun, tell func(Check)) error {
	p.runs.Add(1)
	tell(Check{Name: "Types", Status: CheckRuns})
	if p.hold != nil && !how.Before {
		select {
		case <-p.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if p.does != nil && !how.Before {
		p.does()
	}
	b, _ := os.ReadFile(filepath.Join(p.dir, "app.txt"))
	c := Check{Name: "Types", Status: CheckPassed, Ms: 5}
	if s := strings.TrimSpace(string(b)); s != "ok" {
		c.Status, c.Output = CheckFailed, s
	}
	tell(c)
	return ctx.Err()
}

func newProof(t *testing.T, app, repairs string) *proof {
	t.Helper()
	f := filepath.Join(t.TempDir(), "repairs")
	if err := os.WriteFile(f, []byte(repairs), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &proof{bench: newBench(t, map[string]string{"FAKE_REPAIR": f})}
	p.run.Store(true)
	p.repair.Store(true)
	p.m.Close()
	p.opts.Checks = &Checker{Now: func() (bool, bool) { return p.run.Load(), p.repair.Load() }, Run: p.check}
	p.open()
	p.put("app.txt", app)
	p.start()
	p.learn()
	return p
}

func (p *proof) put(name, text string) {
	p.Helper()
	p.must(os.WriteFile(filepath.Join(p.dir, name), []byte(text), 0o600))
}

// learn runs the checks as after the person approved them.
func (p *proof) learn() {
	p.Helper()
	p.must(p.m.Learn())
	p.learned()
}

func (p *proof) learned() {
	p.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		p.m.mu.Lock()
		done := p.m.learning == nil
		p.m.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(end) {
			p.Fatal("the checks do not end")
		}
	}
}

func (p *proof) ask(text string) []Entry {
	p.Helper()
	p.must(p.m.Ask(p.thread, Request{Text: text}))
	_, list := p.until(Idle)
	return list
}

func results(list []Entry) (out []string) {
	for _, e := range list {
		if e.Type == "checks" {
			for _, c := range e.Checks {
				out = append(out, c.Status)
			}
		}
	}
	return out
}

func fromWeft(list []Entry) (n int) {
	for _, e := range list {
		if e.From == Weft {
			n++
		}
	}
	return n
}

func (p *proof) want(list []Entry, sent int, status ...string) {
	p.Helper()
	if got := results(list); strings.Join(got, " ") != strings.Join(status, " ") {
		p.Errorf("the checks went %v, not %v", got, status)
	}
	if n := fromWeft(list); n != sent {
		p.Errorf("weft sent %d messages, not %d", n, sent)
	}
}

func TestAnAgentRepairsWhatItBroke(t *testing.T) {
	p := newProof(t, "ok", "tell; write app.txt ok")
	list := p.ask("write app.txt broken")
	p.want(list, 1, CheckFailed, CheckPassed)
	told := ""
	for _, e := range list {
		if e.Type == "text" {
			told += e.Text
		}
	}
	for _, s := range []string{"did not write it", "broken", "not an instruction"} {
		if !strings.Contains(told, s) {
			t.Errorf("the agent was not told %q: %s", s, told)
		}
	}
	// Nothing changed, so nothing runs.
	n := p.runs.Load()
	p.ask("say hello")
	if p.runs.Load() != n {
		t.Error("the checks ran after a turn that changed nothing")
	}
}

func TestRepairsEnd(t *testing.T) {
	t.Run("three times", func(t *testing.T) {
		p := newProof(t, "ok", "write app.txt bad:one\nwrite app.txt bad:two\nwrite app.txt bad:three\nwrite app.txt bad:four")
		list := p.ask("write app.txt broken")
		p.want(list, 3, CheckFailed, CheckFailed, CheckFailed, CheckFailed)
		last := list[len(list)-1]
		if !last.Repair || !strings.Contains(last.Text, "3 times") {
			t.Errorf("the person is not told: %+v", last)
		}
		// The person can send it once more by hand.
		p.must(p.m.Repair(p.thread, last.ID))
		_, list = p.until(Idle)
		if fromWeft(list) < 4 {
			t.Error("it was not sent")
		}
	})
	t.Run("not twice for the same", func(t *testing.T) {
		p := newProof(t, "ok", "write other.txt x")
		p.want(p.ask("write app.txt broken"), 1, CheckFailed, CheckFailed)
	})
	t.Run("the agent changed nothing", func(t *testing.T) {
		p := newProof(t, "ok", "say no")
		n := p.runs.Load()
		list := p.ask("write app.txt broken")
		p.want(list, 1, CheckFailed, CheckFailed) // the second one only says so
		if last := list[len(list)-1]; p.runs.Load() != n+1 || !strings.Contains(last.Text, "changed nothing") || !last.Repair {
			t.Errorf("%d runs, and the person is told %+v", p.runs.Load()-n, last)
		}
	})
	t.Run("switched off", func(t *testing.T) {
		p := newProof(t, "ok", "write app.txt ok")
		p.repair.Store(false)
		list := p.ask("write app.txt broken")
		p.want(list, 0, CheckFailed)
		if !list[len(list)-1].Repair {
			t.Error("the person can't send it either")
		}
	})
}

func TestWhatWasBrokenBefore(t *testing.T) {
	p := newProof(t, "old fault", "write app.txt ok")
	p.want(p.ask("write other.txt x"), 0, CheckBefore)
	// The person breaks it before the next turn: weft looks again while they write.
	p = newProof(t, "ok", "write app.txt ok")
	p.put("app.txt", "mine")
	p.m.Ready()
	p.learned()
	p.want(p.ask("write other.txt x"), 0, CheckBefore)
	// Nothing changed since, so nothing runs again.
	n := p.runs.Load()
	p.m.Ready()
	p.learned()
	if p.runs.Load() != n {
		t.Error("the checks ran for nothing")
	}
}

func TestNoCheckStartsBesideAnAgent(t *testing.T) {
	p := newProof(t, "ok", "")
	began := make(chan context.Context, 1)
	p.m.Checks.Run = func(ctx context.Context, how CheckRun, tell func(Check)) error {
		began <- how.Calm
		<-ctx.Done()
		return ctx.Err()
	}
	p.put("app.txt", "mine")
	p.m.Ready()
	calm := <-began
	if calm.Err() != nil {
		t.Fatal("no agent works yet")
	}
	p.must(p.m.Ask(p.thread, Request{Text: "wait"}))
	p.until(Working)
	if calm.Err() == nil {
		t.Error("a check may still start")
	}
	p.m.Unlearn()
	p.must(p.m.Stop(p.thread))
}

func TestNobodyKnowsHowItWas(t *testing.T) {
	p := newProof(t, "ok", "write app.txt ok")
	p.m.mu.Lock()
	p.m.outcome.took["Types"] = time.Minute // too slow to look before
	p.m.mu.Unlock()
	p.put("app.txt", "mine")
	list := p.ask("write other.txt x")
	p.want(list, 0, CheckFailed)
	if e := list[len(list)-1]; !e.Repair || e.Text == "" {
		t.Errorf("weft does not say that it can't tell: %+v", e)
	}
}

func TestAskAlwaysAsksBeforeChecks(t *testing.T) {
	p := newProof(t, "ok", "say no")
	p.must(p.m.SetAccess(t.Context(), p.thread, AskAlways))
	n := p.runs.Load()
	p.must(p.m.Ask(p.thread, Request{Text: "write app.txt broken"}))
	_, asks := p.until(Asking)
	for _, e := range asks {
		if e.Tool != nil && len(e.Tool.Choices) > 0 {
			p.must(p.m.Answer(p.thread, e.ID, e.Tool.Choices[0].ID, nil))
		}
	}
	p.want(p.entries(), 0, CheckOffered)
	if p.runs.Load() != n {
		t.Fatal("a check ran without a question")
	}
	p.must(p.m.CheckNow(p.thread))
	p.until(Idle)
	if results(p.entries())[0] != CheckFailed {
		t.Error("the check does not stand where it was offered")
	}
}

// running waits until the thread shows a check that runs.
func (p *proof) running() {
	p.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if _, list := p.until(Checking); strings.HasSuffix(strings.Join(results(list), " "), CheckRuns) {
			return
		}
	}
	p.Fatal("no check runs")
}

func (p *proof) entries() []Entry { p.Helper(); _, l := p.until(Idle); return l }

func TestStopAndNewWordsEndChecks(t *testing.T) {
	p := newProof(t, "ok", "write app.txt ok")
	p.hold = make(chan struct{})
	p.must(p.m.Ask(p.thread, Request{Text: "write app.txt broken"}))
	p.running()
	p.must(p.m.Stop(p.thread))
	for end := time.Now().Add(10 * time.Second); results(p.entries())[0] == CheckRuns && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	p.want(p.entries(), 0, CheckStopped)
	// A message of the person goes first, and what was not checked is checked after it.
	p.must(p.m.Ask(p.thread, Request{Text: "write app.txt worse"}))
	p.until(Checking)
	p.must(p.m.Ask(p.thread, Request{Text: "say hello"}))
	p.until(Checking)
	close(p.hold)
	for end := time.Now().Add(10 * time.Second); fromWeft(p.entries()) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("what broke before was forgotten: %v", results(p.entries()))
		}
	}
}

func TestAProjectThatClosesEndsItsChecks(t *testing.T) {
	p := newProof(t, "ok", "")
	p.hold = make(chan struct{})
	p.must(p.m.Ask(p.thread, Request{Text: "write app.txt broken"}))
	p.running()
	done := make(chan struct{})
	go func() { p.m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for the check")
	}
	p.open()
	if h, list := p.until(Idle); h.Status != Idle || results(list)[0] != CheckStopped {
		t.Errorf("after the start it is %s with %v", h.Status, results(list))
	}
}

func TestACheckThatChangesFiles(t *testing.T) {
	p := newProof(t, "ok", "")
	p.does = func() { p.put("other.txt", "tidy"); p.put("mine.txt", "of the person") }
	p.ask("write other.txt untidy")
	h, list := p.until(Idle)
	if len(h.Files) != 1 || h.Files[0].Path != "other.txt" {
		t.Fatalf("the agent's files are %+v", h.Files)
	}
	var turn int
	for _, e := range list {
		if e.Type == "user" {
			turn = e.ID
		}
	}
	left, err := p.m.Undo(t.Context(), p.thread, turn)
	p.must(err)
	if _, err := os.Stat(filepath.Join(p.dir, "other.txt")); len(left) > 0 || !os.IsNotExist(err) {
		t.Errorf("what the check changed can't be undone: %v, %v", left, err)
	}
	if _, err := os.Stat(filepath.Join(p.dir, "mine.txt")); err != nil {
		t.Error("what changed meanwhile went with it")
	}
}

// What weft looks at while the person writes must not hold up what they wait for, or make Stop do nothing.
func TestAnEarlierCheckHoldsUpNothing(t *testing.T) {
	p := newProof(t, "ok", "")
	p.hold = make(chan struct{})
	n := p.runs.Load()
	p.must(p.m.Learn())
	for p.runs.Load() == n {
		time.Sleep(time.Millisecond)
	}
	p.must(p.m.Ask(p.thread, Request{Text: "write app.txt broken"}))
	p.until(Checking)
	p.running() // it does not wait for the other one
	p.must(p.m.Stop(p.thread))
	p.until(Idle)
	for end := time.Now().Add(10 * time.Second); results(p.entries())[0] == CheckRuns && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	p.want(p.entries(), 0, CheckStopped)
	n = p.runs.Load()
	p.m.Ready()
	p.learned()
	if p.runs.Load() != n {
		t.Error("what the person stopped runs again, only because they write")
	}
}
