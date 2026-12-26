package live

import (
	"math"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/store"
)

func TestWhatATurnUsed(t *testing.T) {
	d := newDeck(t, nil)
	d.send("used 1000 200 5000 0.25")
	d.until(d.thread, agent.Idle)
	d.send("used 10 20 0 0.30") // the cost is that of the whole session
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
	if len(used) != 3 || used[0].Input != 1000 || used[0].Read != 5000 || used[0].Cost != 0.25 || math.Abs(used[1].Cost-0.05) > 1e-9 || used[2] != nil {
		t.Fatalf("%+v", used)
	}
	var all []store.Usage
	d.call("GET", "/live/usage?since="+time.Now().Add(-24*time.Hour).Format(time.DateOnly), nil, &all, 200)
	var turns, told, out int64
	cost := 0.0
	for _, u := range all {
		turns, told, out, cost = turns+u.Turns, told+u.Told, out+u.Output, cost+u.Cost
		if u.Agent == "" || u.Name == "" || u.Model != "Small" {
			t.Errorf("%+v", u)
		}
	}
	if turns != 3 || told != 2 || out != 220 || math.Abs(cost-0.30) > 1e-9 {
		t.Errorf("%+v", all)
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
