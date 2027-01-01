package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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
	pages  atomic.Int32  // how often the pages still show an error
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
	if !how.Before && p.pages.Load() > 0 {
		p.pages.Add(-1)
		tell(Check{Name: CheckPages, Status: CheckFailed, Output: "/ error: gone once it loads again", Fresh: true})
	}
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
	t.Run("a page is fine again without a change", func(t *testing.T) {
		p := newProof(t, "ok", "say it was the reload")
		p.pages.Store(1)
		list := p.ask("write other.txt one")
		if last := list[len(list)-1]; last.Type != "checks" || last.Repair || slices.ContainsFunc(last.Checks, func(c Check) bool { return c.Status != CheckPassed }) {
			t.Errorf("the person is told %+v", last)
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

func TestWriteFailedFirstErrorAndDedup(t *testing.T) {
	t.Run("first error hoisted above preamble", func(t *testing.T) {
		raw := strings.Join([]string{
			"=== RUN   TestOne",
			"--- PASS: TestOne (0.00s)",
			"=== RUN   TestTwo",
			"    two_test.go:12: expected 42, got 7",
			"--- FAIL: TestTwo (0.01s)",
			"FAIL",
		}, "\n")
		var b strings.Builder
		writeFailed(&b, []Check{{Name: "Tests", Command: "go test ./...", Output: raw}})
		got := b.String()
		firstLine := strings.Index(got, "two_test.go:12: expected 42, got 7")
		omitted := strings.Index(got, "3 earlier lines omitted")
		if firstLine < 0 || omitted < 0 || firstLine > omitted {
			t.Fatalf("expected first error before omitted note, got:\n%s", got)
		}
		if strings.Contains(got, "TestOne") {
			t.Errorf("preamble should have been omitted:\n%s", got)
		}
	})

	t.Run("dedup repeated single-line frames", func(t *testing.T) {
		raw := strings.Join([]string{
			"Error: stack overflow",
			"  at recurse (app.js:10:5)",
			"  at recurse (app.js:10:5)",
			"  at recurse (app.js:10:5)",
			"  at recurse (app.js:10:5)",
		}, "\n")
		got := FormatFailed([]Check{{Name: "Unit", Output: raw}})
		if strings.Count(got, "at recurse (app.js:10:5)") != 1 {
			t.Errorf("expected single frame, got:\n%s", got)
		}
		if !strings.Contains(got, "repeated 3 more times") {
			t.Errorf("expected repeat summary, got:\n%s", got)
		}
	})

	t.Run("dedup repeated go frame pairs", func(t *testing.T) {
		raw := strings.Join([]string{
			"panic: stack overflow",
			"main.recurse(0x1)",
			"\t/app/main.go:10 +0x25",
			"main.recurse(0x1)",
			"\t/app/main.go:10 +0x25",
			"main.recurse(0x1)",
			"\t/app/main.go:10 +0x25",
		}, "\n")
		got := FormatFailed([]Check{{Name: "Go", Output: raw}})
		if strings.Count(got, "main.recurse(0x1)") != 1 {
			t.Errorf("expected single Go frame pair, got:\n%s", got)
		}
		if !strings.Contains(got, "repeated 2 more times") {
			t.Errorf("expected repeat summary, got:\n%s", got)
		}
	})

	t.Run("first error survives middle truncation", func(t *testing.T) {
		preamble := strings.Repeat("info: building module ok\n", 300)
		tail := strings.Repeat("cleanup step done\n", 300)
		raw := preamble + "Error: real root cause here\n" + tail + "FAIL\n"
		got := FormatFailed([]Check{{Name: "Build", Output: raw}})
		if !strings.Contains(got, "Error: real root cause here") {
			t.Fatalf("first error was lost to truncation:\n%s", got)
		}
	})

	t.Run("plain short output unchanged", func(t *testing.T) {
		got := FormatFailed([]Check{{Name: "Types", Output: "broken"}})
		if got != "Types:\nbroken" {
			t.Errorf("unexpected output: %q", got)
		}
	})
}

func TestChecksRunBaselineAndGreenSkip(t *testing.T) {
	t.Run("green check_run skips redundant post-turn check", func(t *testing.T) {
		p := newProof(t, "ok", "")
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		before := p.m.treeNow(t.Context())
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		th.before = before
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		p.put("other.txt", "changed")
		p.must(p.m.look(th))

		n := p.runs.Load()
		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), nil, true)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckPassed {
			t.Fatalf("expected passed check, got %+v", res)
		}
		if p.runs.Load() != n+1 {
			t.Fatalf("expected 1 check run, got %d", p.runs.Load()-n)
		}

		// End-of-turn checkAfter sees the exact same snapshot and skips re-running.
		p.must(p.m.look(th))
		p.m.mu.Lock()
		th.unchecked = true
		ran := p.m.checkAfter(th)
		passed, unchecked := th.passed, th.unchecked
		p.m.mu.Unlock()
		if ran || !passed || unchecked {
			t.Errorf("expected skip (ran=%v passed=%v unchecked=%v)", ran, passed, unchecked)
		}
		if p.runs.Load() != n+1 {
			t.Errorf("check ran redundantly: %d", p.runs.Load()-n)
		}
	})

	t.Run("subset check_run does not skip post-turn check", func(t *testing.T) {
		p := newProof(t, "ok", "")
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), []string{"Types"}, false)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckPassed {
			t.Fatalf("unexpected results: %+v", res)
		}
		p.m.mu.Lock()
		green := th.greenTree
		p.m.mu.Unlock()
		if green != "" {
			t.Errorf("subset run must not set greenTree, got %q", green)
		}
	})

	t.Run("changed file after green check_run triggers post-turn check", func(t *testing.T) {
		p := newProof(t, "ok", "")
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		before := p.m.treeNow(t.Context())
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		th.before = before
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), nil, true)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckPassed {
			t.Fatalf("unexpected results: %+v", res)
		}

		// Edit a file after check_run succeeded.
		p.put("other.txt", "after")
		p.must(p.m.look(th))
		p.m.mu.Lock()
		th.unchecked = true
		ran := p.m.checkAfter(th)
		p.m.mu.Unlock()
		if !ran {
			t.Error("expected post-turn check to run after workspace changed")
		}
		p.until(Idle)
	})

	t.Run("RunChecks reuses CheckBefore baseline", func(t *testing.T) {
		p := newProof(t, "old fault", "")
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		before := p.m.treeNow(t.Context())
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		th.before = before
		th.base = before
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), nil, true)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckBefore {
			t.Fatalf("expected CheckBefore, got %+v", res)
		}
		p.m.mu.Lock()
		green := th.greenTree
		p.m.mu.Unlock()
		if green != "" {
			t.Errorf("CheckBefore must not set greenTree, got %q", green)
		}
	})

	t.Run("named all checks does not set greenTree", func(t *testing.T) {
		p := newProof(t, "ok", "")
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), []string{"Types"}, true)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckPassed {
			t.Fatalf("unexpected results: %+v", res)
		}
		p.m.mu.Lock()
		green := th.greenTree
		p.m.mu.Unlock()
		if green != "" {
			t.Errorf("naming checks explicitly must not set greenTree (preserves checkPages), got %q", green)
		}
	})

	t.Run("changed check signature invalidates greenTree", func(t *testing.T) {
		p := newProof(t, "ok", "")
		sig := "sig-v1"
		p.m.Checks.Signature = func() string { return sig }
		p.m.mu.Lock()
		th, err := p.m.find(p.thread)
		p.m.mu.Unlock()
		p.must(err)
		before := p.m.treeNow(t.Context())
		p.m.mu.Lock()
		th.inTurn = true
		th.turn = 1
		th.before = before
		p.m.mu.Unlock()
		t.Cleanup(func() { p.m.mu.Lock(); th.inTurn = false; p.m.mu.Unlock() })

		h := &Hand{m: p.m, t: th}
		res, err := h.RunChecks(t.Context(), nil, true)
		p.must(err)
		if len(res) != 1 || res[0].Status != CheckPassed {
			t.Fatalf("unexpected results: %+v", res)
		}
		// New check added mid-turn changes signature without touching workspace files.
		sig = "sig-v2"
		p.must(p.m.look(th))
		p.m.mu.Lock()
		th.unchecked = true
		ran := p.m.checkAfter(th)
		p.m.mu.Unlock()
		if !ran {
			t.Error("expected post-turn check to re-run when check signature changed")
		}
		p.until(Idle)
	})
}

func TestCompactFailureBenignLinesAndFrames(t *testing.T) {
	// Benign host:port / URL / step lines must NOT be hoisted as the first error line.
	for _, benign := range []string{
		"localhost:8080: ready",
		"127.0.0.1:8080: listening",
		"http://localhost:8080: ready",
		"step 1:2: ok",
		"step1:2: ok",
	} {
		raw := "important earlier line\n" + benign + "\nstill running"
		got := compactFailure(raw, 4000)
		if strings.Contains(got, "earlier line omitted") || strings.Contains(got, "earlier lines omitted") {
			t.Errorf("benign line %q was hoisted as an error:\n%s", benign, got)
		}
	}

	// Real file:line diagnostic IS hoisted.
	diag := "noise line\nsrc/app.go:42: undefined: missingFn\nmore"
	got := compactFailure(diag, 4000)
	if !strings.HasPrefix(got, "src/app.go:42:") {
		t.Errorf("expected real file:line diagnostic hoisted, got:\n%s", got)
	}

	// Standalone repeated foo(bar) output lines are NOT collapsed as stack frames.
	out := "foo(bar)\nfoo(bar)\nfoo(bar)"
	if collapsed := strings.Join(dedupStackFrames(strings.Split(out, "\n")), "\n"); strings.Contains(collapsed, "repeated") {
		t.Errorf("ordinary foo(bar) lines must not be treated as stack frames:\n%s", collapsed)
	}

	// Go call-site immediately above a file:line frame IS collapsed.
	trace := "pkg.foo(0x1)\n\t/tmp/app.go:12 +0x20\npkg.foo(0x1)\n\t/tmp/app.go:12 +0x20"
	if collapsed := strings.Join(dedupStackFrames(strings.Split(trace, "\n")), "\n"); !strings.Contains(collapsed, "repeated 1 more time") {
		t.Errorf("expected Go frame pair to collapse, got:\n%s", collapsed)
	}
}
