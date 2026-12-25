package agent

import (
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/store"
)

// Only what changed is saved again, and a thread from before that is taken over.
func TestSaveOneByOne(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.ask("say one")
	list, err := b.store.ThreadEntries(t.Context(), b.thread)
	b.must(err)
	body, err := b.store.ThreadBody(t.Context(), b.thread)
	b.must(err)
	if len(list) != 2 || strings.Contains(body, `"entries"`) {
		t.Fatal(list, body)
	}
	b.m.Close()
	old := `{"entries":[` + list[0].Body + "," + list[1].Body + `],` + body[1:]
	b.must(b.store.RemoveThread(t.Context(), b.thread))
	b.must(b.store.SaveThread(t.Context(), b.opts.Project, store.Thread{ID: b.thread, Agent: b.agent, Title: "old", Updated: 1, Body: old}))
	b.open()
	if got := b.ask("say two"); got != "two" {
		t.Fatal(got)
	}
	b.m.Close()
	b.open()
	if _, now := b.until(Idle); len(now) < 4 || now[0].Text != "say one" || now[1].Text != "one" || now[len(now)-1].Text != "two" {
		t.Fatalf("%+v", now)
	}
	if body, _ = b.store.ThreadBody(t.Context(), b.thread); strings.Contains(body, `"entries"`) {
		t.Fatal("still all in one")
	}
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	th, _ := b.m.find(b.thread)
	for _, e := range th.entries {
		if e.saved != e.V+1 {
			t.Errorf("%d would be saved again", e.ID)
		}
	}
}
