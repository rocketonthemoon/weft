package agent

import (
	"strings"
	"testing"
	"time"
)

// An agent that says much more than weft handles at once is not cut off.
func TestManyUpdatesAtOnce(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "say " + strings.Repeat("word ", 20_000) + "end"}))
	x := b.of(b.thread)
	b.m.mu.Lock()
	for len(x.entries) < 2 { // until it answers
		b.m.mu.Unlock()
		time.Sleep(time.Millisecond)
		b.m.mu.Lock()
	}
	time.Sleep(time.Second) // weft is busy
	b.m.mu.Unlock()
	h, list := b.until(Idle)
	if last := list[len(list)-1]; h.Problem != "" || last.Type != "text" || strings.Count(last.Text, "word") != 20_000 || !strings.HasSuffix(last.Text, "end") {
		t.Fatalf("%s: %d words, then %+v", h.Problem, strings.Count(last.Text, "word"), last.Type)
	}
}
