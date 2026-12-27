package live

import (
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestWhatATurnUsed(t *testing.T) {
	d := newDeck(t, nil)
	d.send("used 1000 200 5000")
	d.until(d.thread, agent.Idle)
	d.send("say nothing is told")
	d.until(d.thread, agent.Idle)
	_, list := d.read(d.thread)
	var used []*agent.Used
	for _, e := range list {
		if e.Began == 0 || e.Ended < e.Began && e.Type != "note" {
			t.Errorf("%s has the times %d and %d", e.Type, e.Began, e.Ended)
		}
		if e.Type == "user" {
			used = append(used, e.Used)
		}
	}
	if len(used) != 2 || used[0].Input != 1000 || used[0].Read != 5000 || used[1] != nil {
		t.Fatalf("%+v", used)
	}
}

// Only the provider knows what is left of a plan: weft hands on what it says, and counts nothing.
func TestWhatIsLeftOfThePlan(t *testing.T) {
	ask := func(d *deck, status int) bool {
		var r struct{ Told bool }
		d.call("POST", "/live/threads/usage", map[string]string{"thread": d.thread}, &r, status)
		return r.Told
	}
	d := newDeck(t, nil)
	if ask(d, 200) {
		t.Error("an agent that can't tell it told it")
	}
	if h, _ := d.read(d.thread); h.Quota != nil {
		t.Errorf("%+v", h.Quota)
	}

	d = newDeck(t, map[string]string{"FAKE_QUOTA": "42"})
	if !ask(d, 200) {
		t.Fatal("not told")
	}
	h, _ := d.read(d.thread)
	if q := h.Quota; q == nil || len(q.Pools) != 2 || *q.Pools[0].Meters[0].Percent != 42 || q.Pools[0].Meters[0].Resets == "" || q.Pools[0].Meters[0].Used != nil || *q.Pools[1].Meters[0].Limit != 50 {
		t.Fatalf("%+v", q)
	}
	d.send("quota 95") // it tells it by itself
	d.until(d.thread, agent.Idle)
	if h, _ = d.read(d.thread); *h.Quota.Pools[0].Meters[0].Percent != 95 || h.Quota.Pools[0].Meters[0].Status != "warning" {
		t.Errorf("%+v", h.Quota)
	}
	d.send("quota broken")
	d.until(d.thread, agent.Idle)
	ask(d, 409)
	d.send("quota none")
	d.until(d.thread, agent.Idle)
	if h, _ = d.read(d.thread); !ask(d, 200) || len(h.Quota.Pools) != 0 {
		t.Errorf("%+v", h.Quota)
	}
}

// The time that the agent waits for the person is apart from its work.
func TestWaitingIsApart(t *testing.T) {
	d := newDeck(t, nil)
	d.access(agent.AskAlways)
	d.send("write a.txt x")
	card := d.card()
	time.Sleep(400 * time.Millisecond)
	d.answer(card.Tool.Choices[0].ID)
	d.until(d.thread, agent.Idle)
	_, list := d.read(d.thread)
	for _, e := range list {
		if e.Type == "user" && (e.Waited < 400 || e.Waited > e.Ended-e.Began) {
			t.Errorf("it waited %d of %d ms", e.Waited, e.Ended-e.Began)
		}
	}
}
