package agent

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// inOrder is the thread in short: what the person wrote, steps and answers.
func inOrder(list []Entry) string {
	var out []string
	for _, e := range list {
		switch e.Type {
		case "user":
			first, _, _ := strings.Cut(e.Text, "\n")
			out = append(out, "> "+first)
		case "tool":
			out = append(out, e.Tool.Title)
		default:
			out = append(out, e.Text)
		}
	}
	return strings.Join(out, " | ")
}

func (b *bench) look() (Head, []Entry) {
	b.Helper()
	h, raw, err := b.m.Read(b.Context(), b.thread)
	b.must(err)
	list := make([]Entry, len(raw))
	for i := range raw {
		b.must(json.Unmarshal(raw[i], &list[i]))
	}
	return h, list
}

func (b *bench) waitFor(what string, is func(Head, []Entry) bool) (Head, []Entry) {
	b.Helper()
	var h Head
	var list []Entry
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if h, list = b.look(); is(h, list) {
			return h, list
		}
	}
	b.Fatalf("%s: %+v %s", what, h.Queue, inOrder(list))
	return h, list
}

func given(h Head, _ []Entry) bool { return len(h.Queue) == 1 && h.Queue[0].Given }

func TestMessageInTheMiddle(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STEER": "1"})
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "step 700\nsay one\nstep 700\nsay two"}))
	b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 1 })
	b.must(b.m.Ask(b.thread, Request{Text: "say now"}))
	h, list := b.waitFor("the agent has it", given)
	if got := inOrder(list); strings.Contains(got, "> say now") {
		t.Errorf("it is in the thread before the agent read it: %s", got)
	}
	if _, err := b.m.Take(b.thread, h.Queue[0].ID); err == nil {
		t.Error("what the agent has can't be taken back")
	}
	h, list = b.until(Idle)
	if got, want := inOrder(list), "> step 700 | Step 700 | one | Step 700 | > say now | nowtwo"; got != want {
		t.Errorf("%s", got)
	}
	if h.Turns != 1 || len(h.Queue) != 0 {
		t.Errorf("%d turns, %+v waits", h.Turns, h.Queue)
	}
}

// As long as the step runs, the person can take any of them back. The others go as planned, and what was changed comes last.
func TestEditOneOfSeveral(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STEER": "1"})
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "step 1200\nstep 500\nsay zero"}))
	b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 1 })
	for _, s := range []string{"one", "wrong", "three"} {
		b.must(b.m.Ask(b.thread, Request{Text: "say " + s}))
	}
	time.Sleep(300 * time.Millisecond)
	h, _ := b.look()
	if _, err := b.m.Take(b.thread, h.Queue[1].ID); err != nil {
		t.Fatal(err)
	}
	b.must(b.m.Ask(b.thread, Request{Text: "say right"}))
	h, list := b.until(Idle)
	if got := inOrder(list); got != "> step 1200 | Step 1200 | Step 500 | > say one | > say three | > say right | onethreerightzero" || h.Turns != 1 {
		t.Errorf("%d turns: %s", h.Turns, got)
	}
}

// Without a step it can be changed until the agent is done, and is the next message.
func TestMessageWhileItAnswers(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STEER": "1"})
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "say one\nrest 500\nsay two"}))
	b.waitFor("it answers", func(_ Head, l []Entry) bool { return len(l) > 1 })
	b.must(b.m.Ask(b.thread, Request{Text: "say three"}))
	h, list := b.waitFor("all is said", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
	if got := inOrder(list); got != "> say one | onetwo | > say three | three" || h.Turns != 2 {
		t.Errorf("%d turns: %s", h.Turns, got)
	}
}

// What was given but not read is not lost with Stop, and the person decides about it.
func TestStopKeepsWhatWasNotRead(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STEER": "1"})
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "step 700\nstep 60000"}))
	b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 1 })
	b.must(b.m.Ask(b.thread, Request{Text: "say later"}))
	b.waitFor("the agent has it", given)
	b.must(b.m.Stop(b.thread))
	h, list := b.until(Idle)
	if len(h.Queue) != 1 || h.Queue[0].Given || strings.Contains(inOrder(list), "later") {
		t.Fatalf("%+v %s", h.Queue, inOrder(list))
	}
	r, err := b.m.Take(b.thread, h.Queue[0].ID)
	b.must(err)
	if h, _ = b.look(); r.Text != "say later" || len(h.Queue) != 0 {
		t.Errorf("%+v %+v", r, h.Queue)
	}
}

func TestSendNow(t *testing.T) {
	t.Parallel()
	for name, env := range map[string]map[string]string{"takes them": {"FAKE_STEER": "1"}, "does not": nil, "refuses": {"FAKE_STEER": "no"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, env)
			b.start()
			b.must(b.m.Ask(b.thread, Request{Text: "say one\nstep 60000"}))
			b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 2 })
			b.must(b.m.Ask(b.thread, Request{Text: "say two"}))
			b.must(b.m.Ask(b.thread, Request{Text: "say three"}))
			h, _ := b.waitFor("both wait", func(h Head, _ []Entry) bool { return len(h.Queue) == 2 })
			b.must(b.m.SendNow(b.thread, h.Queue[1].ID))
			_, list := b.waitFor("all is said", func(h Head, l []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
			got := inOrder(list)
			at := func(s string) int { return strings.Index(got, s) }
			if at("> say three") < 0 || at("> say three") > at("> say two") || strings.Count(got, "> say two") != 1 || strings.Count(got, "Stopped for your next message") != 1 {
				t.Errorf("%s", got)
			}
		})
	}
	t.Run("at once", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, map[string]string{"FAKE_STEER": "1"})
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 60000"}))
		b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 1 })
		b.must(b.m.Ask(b.thread, Request{Text: "say two", Now: true}))
		h, list := b.waitFor("it is answered", func(h Head, _ []Entry) bool { return h.Status == Idle })
		if list[len(list)-1].Text != "two" || h.Halted || h.Turns != 2 {
			t.Errorf("%+v %s", h, inOrder(list))
		}
	})
}

// A message that comes just as the agent ends is neither lost nor sent twice.
func TestMessageAtTheEnd(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STEER": "1"})
	b.start()
	for i := range 25 {
		b.must(b.m.Ask(b.thread, Request{Text: "say a\nstep 5\nsay b"}))
		time.Sleep(time.Duration(i) * time.Millisecond)
		b.must(b.m.Ask(b.thread, Request{Text: "say extra"}))
		b.waitFor("all is done", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
	}
	_, list := b.look()
	n := 0
	for _, e := range list {
		if e.Type == "user" && e.Text == "say extra" {
			n++
		}
	}
	answers := strings.Count(inOrder(slices.DeleteFunc(slices.Clone(list), func(e Entry) bool { return e.Type == "user" })), "extra")
	if n != 25 || answers != 25 {
		t.Errorf("%d messages, %d answers: %s", n, answers, inOrder(list))
	}
}

// Several messages keep their order, and each is answered once.
func TestSeveralMessages(t *testing.T) {
	t.Parallel()
	for name, env := range map[string]map[string]string{"takes them": {"FAKE_STEER": "1"}, "does not": nil, "refuses": {"FAKE_STEER": "no"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, env)
			b.start()
			b.must(b.m.Ask(b.thread, Request{Text: "step 700\nstep 700\nsay zero"}))
			for _, s := range []string{"one", "two", "three", "four"} { // the first ones even before it began
				b.must(b.m.Ask(b.thread, Request{Text: "say " + s}))
			}
			h, list := b.waitFor("all is said", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
			got := inOrder(list)
			at := -1
			for _, s := range []string{"one", "two", "three", "four"} {
				i := strings.Index(got, "> say "+s)
				if i <= at || strings.Count(got, "> say "+s) != 1 || strings.Count(got, s) != 2 {
					t.Errorf("%s: %s", s, got)
				}
				at = i
			}
			if name == "takes them" && h.Turns != 1 {
				t.Errorf("%d turns", h.Turns)
			}
		})
	}
	t.Run("stop", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, map[string]string{"FAKE_STEER": "1"})
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 60000"}))
		b.waitFor("it works", func(_ Head, l []Entry) bool { return len(l) > 1 })
		for _, s := range []string{"one", "two", "three"} {
			b.must(b.m.Ask(b.thread, Request{Text: "say " + s}))
		}
		b.must(b.m.Stop(b.thread))
		h, _ := b.until(Idle)
		var left []string
		for _, q := range h.Queue {
			if q.Given || !q.Kept {
				t.Errorf("%+v", q)
			}
			left = append(left, q.Text)
		}
		if !slices.Equal(left, []string{"say one", "say two", "say three"}) {
			t.Errorf("%q", left)
		}
		// Sent one after the other: none stops the one before.
		for _, q := range h.Queue {
			b.must(b.m.SendNow(b.thread, q.ID))
		}
		h, list := b.waitFor("all is said", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
		if got := inOrder(list); strings.Contains(got, "for your next message") || strings.Index(got, "> say two") > strings.Index(got, "> say three") {
			t.Errorf("%s", got)
		}
		// All at once: the agent stops once, and gets them in their order.
		turns := h.Turns
		b.must(b.m.Ask(b.thread, Request{Text: "step 60000"}))
		b.waitFor("it works", func(_ Head, l []Entry) bool { return l[len(l)-1].Type == "tool" })
		for _, s := range []string{"four", "five", "six"} {
			b.must(b.m.Ask(b.thread, Request{Text: "say " + s}))
		}
		b.must(b.m.SendNow(b.thread, 0))
		h, list = b.waitFor("all is said", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 && h.Turns > turns+1 })
		got := inOrder(list)
		if four, five, six := strings.Index(got, "> say four"), strings.Index(got, "> say five"), strings.Index(got, "> say six"); four < 0 || four > five || five > six || strings.Count(got, "for your next message") != 1 {
			t.Errorf("%s", got)
		}
		b.must(b.m.Ask(b.thread, Request{Text: "step 60000"}))
		b.waitFor("it works", func(_ Head, l []Entry) bool { return l[len(l)-1].Type == "tool" })
		b.must(b.m.Ask(b.thread, Request{Text: "say seven"}))
		b.must(b.m.Ask(b.thread, Request{Text: "say eight"}))
		b.must(b.m.Stop(b.thread))
		b.until(Idle)
		b.must(b.m.SendNow(b.thread, 0))
		_, list = b.waitFor("all is said", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
		if got := inOrder(list); !strings.HasSuffix(got, "> say seven | seven | > say eight | eight") {
			t.Errorf("%s", got)
		}
	})
}

// A phone can't change every message. One that it may not take goes on waiting in its place.
func TestTakeIfLeavesWhatItMayNot(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "wait"}))
	b.waitFor("working", func(_ Head, l []Entry) bool { return len(l) > 0 })
	b.must(b.m.Ask(b.thread, Request{Text: "say marked", Marks: []Mark{{}}}))
	b.must(b.m.Ask(b.thread, Request{Text: "say plain"}))
	h, _ := b.look()
	if len(h.Queue) != 2 || !h.Queue[0].Marked || h.Queue[1].Marked {
		t.Fatalf("want a marked and a plain one, got %+v", h.Queue)
	}
	may := func(r Request) error {
		if len(r.Marks) > 0 {
			return Refused("no")
		}
		return nil
	}
	if _, err := b.m.TakeIf(b.thread, h.Queue[0].ID, may); err == nil {
		t.Fatal("the marked one was given")
	}
	r, err := b.m.TakeIf(b.thread, h.Queue[1].ID, may)
	b.must(err)
	if h, _ = b.look(); r.Text != "say plain" || len(h.Queue) != 1 || h.Queue[0].Text != "say marked" {
		t.Fatalf("took %q, left %+v", r.Text, h.Queue)
	}
}
