package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func subOf(list []Entry) *Entry {
	for i := range list {
		if list[i].Sub != nil {
			return &list[i]
		}
	}
	return nil
}

func texts(list []Entry, of string) string {
	var out []string
	for _, e := range list {
		if e.Type == "text" && e.Of == of {
			out = append(out, e.Text)
		}
	}
	return strings.Join(out, " | ")
}

func TestASubagentHasStepsOfItsOwnAndCanBeUndone(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.write("a.txt", "old")
	b.must(b.m.Ask(b.thread, Request{Text: "helper 1500 Scout; write a.txt new; note Looks.\nsay I wait."}))
	_, list := b.waitFor("the subagent works", func(_ Head, l []Entry) bool {
		s := subOf(l)
		return s != nil && s.Sub.Task != "" && strings.Contains(texts(l, s.Sub.ID), "Looks.") && texts(l, "") != ""
	})
	s := subOf(list)
	if s.Tool.Title != "Scout" || s.Sub.About != "general-purpose" || !s.Sub.CanStop || s.Sub.Task != "Your work: Scout" || s.Tool.Status != "in_progress" {
		t.Errorf("%+v %+v", s.Tool, s.Sub)
	}
	time.Sleep(300 * time.Millisecond)
	if h, _ := b.look(); h.Status != Working || len(h.Commands) == 0 {
		t.Errorf("status %s, commands %d: the turn lasts as long as its subagents, and theirs are not its commands", h.Status, len(h.Commands))
	}
	h, list := b.until(Idle)
	s = subOf(list)
	if s.Tool.Status != "completed" || s.Ended == 0 || s.Sub.Report != "Scout found it." {
		t.Errorf("%+v %+v", s.Tool, s.Sub)
	}
	if got := texts(list, ""); got != "I wait. | Scout is back." {
		t.Errorf("the agent said %q", got)
	}
	if got := inOrder(list); !strings.HasSuffix(got, " | Finished: Scout | Scout is back.") {
		t.Error(got)
	}
	if h.Turns != 1 || b.files() != "changed a.txt" {
		t.Errorf("turns %d, files %q", h.Turns, b.files())
	}
	_, err := b.m.Undo(b.Context(), b.thread, list[0].ID)
	b.must(err)
	b.is("a.txt", "old")
}

func TestStopOneSubagentOrAll(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	runs := func(_ Head, l []Entry) bool { s := subOf(l); return s != nil && s.Sub.Task != "" }
	b.must(b.m.Ask(b.thread, Request{Text: "helper 60000 Scout"}))
	_, list := b.waitFor("it works", runs)
	id := subOf(list).Sub.ID
	b.must(b.m.StopSub(b.thread, id))
	h, list := b.until(Idle)
	if s := subOf(list); s.Tool.Status != "stopped" || h.Halted || texts(list, "") != "Scout is back." {
		t.Errorf("%s, halted %v, said %q", s.Tool.Status, h.Halted, texts(list, ""))
	}
	if b.m.StopSub(b.thread, id) == nil {
		t.Error("stopped twice")
	}
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "helper 60000 Scout"}))
	b.waitFor("it works", runs)
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
	time.Sleep(300 * time.Millisecond)
	h, list = b.until(Idle)
	if s := subOf(list); s.Tool.Status != "stopped" || h.Turns != 1 || texts(list, "") != "" { // what it makes of that is not wanted
		t.Errorf("%s, turns %d", s.Tool.Status, h.Turns)
	}
}

func TestASubagentAsksWithAForm(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "helper 200 Scout; elicit"}))
	form := func(e Entry) bool { return e.Tool != nil && e.Tool.Elicitation != nil && len(e.Tool.Choices) > 0 }
	_, list := b.waitFor("it asks", func(h Head, l []Entry) bool { return h.Status == Asking && slices.ContainsFunc(l, form) })
	e := list[slices.IndexFunc(list, form)]
	if s := subOf(list); e.Of != s.Sub.ID {
		t.Errorf("it is of %q, not of the subagent", e.Of)
	}
	b.must(b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "api", "env": "prod"}))
	_, list = b.until(Idle)
	if got := texts(list, subOf(list).Sub.ID); !strings.Contains(got, "accept:") {
		t.Error(got)
	}
}

func TestWhatWasSaidWhileATurnBeganCounts(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "say Hi."}))
	b.until(Idle)
	// Something ended and the agent said all about it, before the computer got round to listening.
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.must(err)
	x.backAt = time.Now()
	time.Sleep(5 * time.Millisecond)
	x.heardFrom(false)
	x.heardFrom(true)
	b.m.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	from := time.Now()
	b.must(b.m.follow(x, true))
	if took := time.Since(from); took > mostWait/2 {
		t.Errorf("it waited %s for what was said already", took)
	}
}

func TestAMessageDoesNotWaitForSubagents(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "helper 3500 Scout"}))
	b.waitFor("it works", func(_ Head, l []Entry) bool { return subOf(l) != nil })
	b.must(b.m.Ask(b.thread, Request{Text: "say Hello."}))
	_, list := b.waitFor("the answer", func(_ Head, l []Entry) bool { return strings.Contains(texts(l, ""), "Hello.") })
	if s := subOf(list); s.Tool.Status != "in_progress" {
		t.Errorf("the subagent is %s", s.Tool.Status)
	}
	_, list = b.until(Idle)
	if s := subOf(list); s.Tool.Status != "completed" || !strings.Contains(texts(list, ""), "Scout is back.") {
		t.Errorf("%s, said %q", s.Tool.Status, texts(list, ""))
	}
}

func TestACommandInTheBackground(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	find := func(l []Entry) *Entry {
		for i := range l {
			if l[i].Tool != nil && l[i].Tool.Back != "" {
				return &l[i]
			}
		}
		return nil
	}
	for _, c := range []struct {
		code, is, says string
		n              int
	}{{"0", backDone, "Finished: npm test", 0}, {"3", backFailed, "Failed: npm test", 3}} {
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "background 1500 " + c.code + " npm test"}))
		_, list := b.until(Idle)
		e := find(list)
		if e == nil || e.Tool.Back != backRuns || e.Ended != 0 {
			t.Fatalf("%+v", e)
		}
		if out, err := b.m.Printed(b.thread, e.ID); err != nil || out != "begins\n" {
			t.Errorf("printed %q, %v", out, err)
		}
		_, list = b.waitFor("its end", func(h Head, l []Entry) bool { return h.Turns == 2 && h.Status == Idle })
		e = find(list)
		if e.Tool.Back != c.is || e.Tool.Code != c.n || e.Tool.Output != "begins\nends" || e.Ended == 0 {
			t.Errorf("%+v", e.Tool)
		}
		if got := inOrder(list); !strings.HasSuffix(got, c.says+" | npm test is over.") {
			t.Error(got)
		}
	}
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "background 60000 0 npm start"}))
	b.until(Idle)
	b.m.Close()
	b.open()
	if _, list := b.look(); find(list).Tool.Back != backStopped {
		t.Error("it runs after weft was closed")
	}
}

// A reminder that the agent set for itself comes long after its turn. What it does then is a turn of its own.
func TestAReminderIsATurnOfItsOwn(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	// However long weft still looks at the files after the answer, the time counts from the answer.
	b.m.looking = func() {
		b.m.mu.Lock()
		x, err := b.m.find(b.thread)
		slow := err == nil && !x.answered.IsZero()
		b.m.mu.Unlock()
		if slow {
			time.Sleep(3500 * time.Millisecond)
		}
	}
	b.must(b.m.Ask(b.thread, Request{Text: "write a.txt new\nsay It is set.\nremind 6000 Time for tea."}))
	_, list := b.until(Idle)
	if got := inOrder(list); !strings.HasSuffix(got, "It is set.") {
		t.Fatal(got)
	}
	_, list = b.waitFor("the reminder", func(h Head, l []Entry) bool { return h.Turns == 2 && h.Status == Idle })
	if got := inOrder(list); !strings.HasSuffix(got, "It is set. | Time for tea.") && !strings.HasSuffix(got, "The agent goes on by itself | Time for tea.") {
		t.Error(got)
	}
}

func TestOnlyAPlainFileIsRead(t *testing.T) {
	t.Parallel()
	d := t.TempDir()
	real, link := filepath.Join(d, "a.output"), filepath.Join(d, "b.output")
	if err := os.WriteFile(real, []byte(strings.Repeat("x", maxShown)+"\x1b[31mend"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := tail(real); !strings.HasSuffix(got, "xend") || len(got) > maxShown+4 {
		t.Errorf("%d", len(got))
	}
	if os.Symlink(real, link) == nil && tail(link) != "" {
		t.Error("a link was followed")
	}
	if tail(d) != "" || tail(filepath.Join(d, "none")) != "" {
		t.Error("read something that is no file")
	}
}
