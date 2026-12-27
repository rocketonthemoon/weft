package live

import (
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestWhenItIsDue(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", s, berlin)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, c := range []struct {
		x          Schedule
		from, want string
	}{
		{Schedule{Every: "day", At: "09:00"}, "2026-12-27 08:59", "2026-12-27 09:00"},
		{Schedule{Every: "day", At: "09:00"}, "2026-12-27 09:00", "2026-12-28 09:00"},
		{Schedule{Every: "day", At: "09:00"}, "2027-03-27 10:00", "2027-03-28 09:00"}, // the clocks go forward that night
		{Schedule{Every: "day", At: "09:00"}, "2027-10-30 10:00", "2027-10-31 09:00"}, // and back
		{Schedule{Every: "weekdays", At: "09:00"}, "2026-12-25 10:00", "2026-12-28 09:00"},
		{Schedule{Every: "week", Day: 0, At: "09:00"}, "2026-12-27 09:00", "2027-01-03 09:00"},
		{Schedule{Every: "hour", At: "09:15"}, "2026-12-27 23:15", "2026-12-28 00:15"},
		{Schedule{Every: "once", Date: "2026-12-31", At: "23:59"}, "2026-12-27 09:00", "2026-12-31 23:59"},
		{Schedule{Every: "once", Date: "2026-12-31", At: "23:59"}, "2026-12-31 23:59", ""},
		{Schedule{Every: "day", At: "9"}, "2026-12-31 23:59", ""},
	} {
		got, ok := c.x.after(at(c.from))
		if ok != (c.want != "") || ok && !got.Equal(at(c.want)) {
			t.Errorf("%+v after %s: %v %v", c.x, c.from, got, ok)
		}
	}
	// In the hour that comes twice it runs twice, and the one that is left out is no gap.
	x := Schedule{Every: "hour", At: "00:30"}
	n, from := 0, at("2027-10-31 00:00")
	for {
		next, _ := x.after(from)
		if !next.Before(at("2027-10-31 04:00")) {
			break
		}
		n, from = n+1, next
	}
	if n != 5 {
		t.Errorf("%d times", n)
	}
	d := Schedule{Every: "day", At: "09:00", Last: at("2026-12-20 12:00").UnixMilli()}
	if last, before, ok := d.due(at("2026-12-24 08:00")); !ok || before != 2 || !last.Equal(at("2026-12-23 09:00")) {
		t.Error(last, before, ok)
	}
	d.Last = 0
	if _, before, ok := d.due(at("2026-12-24 08:00")); !ok || before != 6 {
		t.Error("what was missed long ago counts", before)
	}
}

// clocked is a deck with a clock that the test moves, and which nobody else looks at.
func clocked(t *testing.T, env map[string]string) (*deck, *time.Time) {
	d := newDeck(t, env)
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.Local) // a Monday
	d.s.mu.Lock()
	d.s.session.planned.stop()
	d.s.mu.Unlock()
	d.s.session.planned.do.Lock()
	d.s.now = func() time.Time { return now }
	d.s.session.planned.do.Unlock()
	return d, &now
}

func (d *deck) due() Schedule {
	d.s.runDue(d.Context(), d.s.session)
	return d.scheduled()[0]
}
func (d *deck) scheduled() []Schedule {
	var st State
	d.call("GET", "/live/state", nil, &st, 200)
	return st.Schedules
}

func TestSchedule(t *testing.T) {
	d, now := clocked(t, nil)
	var x Schedule
	make := func(in Schedule, want int) { d.call("POST", "/live/schedules", in, &x, want) }
	in := Schedule{Text: "say Good morning", Agent: d.agent, Every: "day", At: "09:00"}
	for _, bad := range []Schedule{{Text: " ", Agent: d.agent, Every: "day", At: "09:00"}, {Text: "x", Agent: "nobody", Every: "day", At: "09:00"}, {Text: "x", Agent: d.agent, Every: "minute", At: "09:00"},
		{Text: "x", Agent: d.agent, Every: "day", At: "25:00"}, {Text: "x", Agent: d.agent, Every: "once", At: "07:00", Date: "2026-12-28"}} {
		var none map[string]any
		d.call("POST", "/live/schedules", bad, &none, 409)
	}
	make(in, 200)
	if y := d.due(); len(y.Runs) != 0 || y.Next != now.Add(time.Hour).UnixMilli() {
		t.Fatalf("%+v", y)
	}
	*now = now.Add(61 * time.Minute)
	y := d.due()
	if len(y.Runs) != 1 || y.Runs[0].Thread == "" || y.Runs[0].Late || y.Runs[0].Skipped != "" {
		t.Fatalf("%+v", y)
	}
	d.until(y.Runs[0].Thread, agent.Idle)
	if h, list := d.read(y.Runs[0].Thread); h.Access != agent.AskRisky || !strings.Contains(list[len(list)-1].Text, "Good morning") {
		t.Errorf("%+v", list)
	}
	if y = d.due(); len(y.Runs) != 1 {
		t.Error("it ran twice")
	}

	// The computer slept until Thursday noon: it runs once, for the latest time, and says that it is late.
	*now = time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	if y = d.due(); len(y.Runs) != 3 || !y.Runs[0].Late || y.Runs[0].Thread == "" || y.Runs[1].Skipped == "" || y.Runs[1].Times != 2 {
		t.Fatalf("%+v", y.Runs)
	}
	d.until(y.Runs[0].Thread, agent.Idle)

	do := func(what string, want int) string {
		var r struct{ Thread string }
		d.call("POST", "/live/schedules/do", map[string]any{"id": x.ID, "do": what}, &r, want)
		return r.Thread
	}
	do("pause", 200)
	*now = now.AddDate(0, 0, 2)
	if y = d.due(); len(y.Runs) != 3 || y.On || y.Next != 0 {
		t.Errorf("it is paused, and ran: %+v", y)
	}
	in.ID = x.ID
	if make(in, 200); d.scheduled()[0].On {
		t.Error("to change it started it")
	}
	do("resume", 200) // what was due while it was paused is not made up for
	if y = d.due(); len(y.Runs) != 3 || !y.On {
		t.Errorf("%+v", y)
	}
	if id := do("run", 200); id == "" {
		t.Error("it did not run")
	} else {
		d.until(id, agent.Idle)
	}
	if y = d.scheduled()[0]; len(y.Runs) != 4 || !y.On || y.Next == 0 {
		t.Errorf("%+v", y)
	}

	// The one before still goes on.
	in.ID, in.Text = x.ID, "wait"
	make(in, 200)
	*now = now.AddDate(0, 0, 1)
	going := d.due().Runs[0].Thread
	d.until(going, agent.Working)
	*now = now.AddDate(0, 0, 1)
	if y = d.due(); y.Runs[0].Skipped == "" || y.Runs[1].Thread != going {
		t.Errorf("%+v", y.Runs)
	}
	d.call("POST", "/live/threads/stop", map[string]string{"thread": going}, nil, 200)
	d.until(going, agent.Idle)

	d.call("POST", "/live/agents/remove", map[string]string{"id": d.agent}, nil, 200)
	*now = now.AddDate(0, 0, 1)
	if y = d.due(); y.On || y.Why == "" || y.Runs[0].Skipped == "" {
		t.Errorf("its agent is gone: %+v", y)
	}
	do("delete", 200)
	if len(d.scheduled()) != 0 {
		t.Error("it is still there")
	}
}

func TestScheduleOnceAndOneAfterTheOther(t *testing.T) {
	d, now := clocked(t, nil)
	for _, text := range []string{"wait", "say second"} {
		d.call("POST", "/live/schedules", Schedule{Text: text, Agent: d.agent, Every: "once", At: "09:00", Date: "2026-12-28"}, nil, 200)
	}
	*now = now.Add(time.Hour)
	d.due()
	list := d.scheduled()
	if list[0].On || len(list[0].Runs) != 1 || !list[1].On || len(list[1].Runs) != 0 {
		t.Fatalf("%+v", list)
	}
	first := list[0].Runs[0].Thread
	d.until(first, agent.Working)
	d.call("POST", "/live/threads/stop", map[string]string{"thread": first}, nil, 200)
	d.until(first, agent.Idle)
	d.due()
	if list = d.scheduled(); list[1].On || len(list[1].Runs) != 1 || list[1].Runs[0].Skipped != "" {
		t.Fatalf("%+v", list)
	}
	d.until(list[1].Runs[0].Thread, agent.Idle)
	// One whose time was more than a week ago does not run.
	d.call("POST", "/live/schedules", Schedule{Text: "say too late", Agent: d.agent, Every: "once", At: "09:00", Date: "2026-12-29"}, nil, 200)
	*now = now.AddDate(0, 0, 20)
	d.due()
	if x := d.scheduled()[2]; x.On || x.Why == "" || x.Runs[0].Thread != "" {
		t.Errorf("%+v", x)
	}
}

// An agent can propose one, and the person is asked, with full access too.
func TestAnAgentSchedules(t *testing.T) {
	d, _ := clocked(t, nil)
	d.access(agent.Full)
	d.send(`tool schedule {"text":"say hi","every":"week","at":"09:00","day":"Friday"}`)
	card := d.card()
	if !strings.Contains(card.Tool.Words, "each Friday at 09:00:\nsay hi") || len(card.Tool.Choices) != 2 {
		t.Fatalf("%+v", card.Tool)
	}
	if len(d.scheduled()) != 0 {
		t.Fatal("it was made before the person said yes")
	}
	d.answer("yes")
	d.until(d.thread, agent.Idle)
	if l := d.scheduled(); len(l) != 1 || l[0].Agent != d.agent || l[0].Day != 5 || !l[0].On {
		t.Errorf("%+v", l)
	}
	d.send(`tool schedule {"text":"say hi","every":"week","at":"09:00"}`)
	d.until(d.thread, agent.Idle)
	if len(d.scheduled()) != 1 {
		t.Error("made without a day")
	}
}

func TestAClockThatWasAheadSilencesNothing(t *testing.T) {
	d, now := clocked(t, nil)
	right := *now
	*now = right.AddDate(1, 0, 0)
	var x Schedule
	d.call("POST", "/live/schedules", Schedule{Text: "say hello", Agent: d.agent, Every: "day", At: "09:00"}, &x, 200)
	*now = right
	if y := d.due(); len(y.Runs) != 0 {
		t.Fatalf("%+v", y)
	}
	*now = right.Add(61 * time.Minute)
	if y := d.due(); len(y.Runs) != 1 || y.Runs[0].Thread == "" {
		t.Fatalf("it stays silent: %+v", y)
	} else {
		d.until(y.Runs[0].Thread, agent.Idle)
	}
}
