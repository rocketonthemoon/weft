package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// hand is the thread of the bench while its agent works.
func (b *bench) hand() *Hand {
	b.Helper()
	b.must(b.m.Ask(b.thread, Request{Text: "wait"}))
	b.until(Working)
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	t, err := b.m.find(b.thread)
	b.must(err)
	return &Hand{b.m, t}
}

// An agent that does not start is not one that works: nobody waits for it, and it takes no place.
func TestHelperThatDoesNotStart(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	gone, err := b.opts.Agents.Save(t.Context(), Config{Name: "Gone", Command: os.Args[0] + "-gone"}, nil)
	b.must(err)
	h := b.hand()
	for range MostHelpers + 1 {
		id, err := h.Begin(gone.ID, "Try", "tell")
		b.must(err)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		head, _, err := h.Told(ctx, id, false, true)
		cancel()
		if err != nil || head.Status != Broken {
			t.Fatalf("%v %+v", err, head)
		}
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

// Who started a thread is known after weft was closed, too, before anybody opens it.
func TestHelpersAfterRestart(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.must(b.m.SetAccess(t.Context(), b.thread, Full))
	h := b.hand()
	id, err := h.Begin(b.agent, "Help", "tell")
	b.must(err)
	_, text, err := h.Told(t.Context(), id, false, true)
	if err != nil || !strings.Contains(text, "another agent") {
		t.Fatalf("%v %s", err, text)
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
	b.m.Close()
	b.open()
	for _, x := range b.m.List() {
		if x.ID == id && x.Parent != b.thread {
			t.Error("nobody knows who started it")
		}
	}
	b.must(b.m.SetAccess(t.Context(), b.thread, AskAlways))
	if x, _, err := b.m.Read(t.Context(), id); err != nil || x.Access != AskAlways {
		t.Errorf("%v: it may still do %q", err, x.Access)
	}
}
