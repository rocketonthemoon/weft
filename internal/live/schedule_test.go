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

func TestScheduleEnhancements(t *testing.T) {
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.Local)

	// Distinct errors for missing vs invalid date/time/cron/maxRuns.
	checkErr := func(x Schedule, want string) {
		t.Helper()
		err := x.check(now)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: got err=%v, want substring %q", x, err, want)
		}
	}
	checkErr(Schedule{Text: "hi", Every: "day", At: ""}, "Choose a time")
	checkErr(Schedule{Text: "hi", Every: "day", At: "25:00"}, "Invalid time")
	checkErr(Schedule{Text: "hi", Every: "once", At: "09:00", Date: ""}, "Choose a date")
	checkErr(Schedule{Text: "hi", Every: "once", At: "09:00", Date: "2026-13-45"}, "Invalid date")
	checkErr(Schedule{Text: "hi", Every: "once", At: "07:00", Date: "2026-12-28"}, "That time is over")
	checkErr(Schedule{Text: "hi", Every: "cron", Cron: ""}, "Give a cron expression")
	checkErr(Schedule{Text: "hi", Every: "cron", Cron: "bad cron"}, "Invalid cron expression")
	checkErr(Schedule{Text: "hi", Every: "day", At: "09:00", MaxRuns: -1}, "maxRuns must be 0 or greater")

	// Human-readable wording for hourly schedules ("on the hour", singular, plural).
	if got := (Schedule{Every: "hour", At: "09:00"}).says(); got != "each hour, on the hour" {
		t.Errorf("hour :00 wording = %q", got)
	}
	if got := (Schedule{Every: "hour", At: "09:01"}).says(); got != "each hour, 1 minute past" {
		t.Errorf("hour :01 wording = %q", got)
	}
	if got := (Schedule{Every: "hour", At: "09:15"}).says(); got != "each hour, 15 minutes past" {
		t.Errorf("hour :15 wording = %q", got)
	}

	// Simple cron next-run calculation (weekdays at 09:30).
	c := Schedule{Text: "cron job", Every: "cron", Cron: "30 9 * * 1-5"}
	if err := c.check(now); err != nil {
		t.Fatalf("valid cron rejected: %v", err)
	}
	if next, ok := c.after(time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)); !ok || !next.Equal(time.Date(2026, 12, 28, 9, 30, 0, 0, time.Local)) {
		t.Errorf("cron next = %v %v, want 2026-12-28 09:30", next, ok)
	}

	// maxRuns stops the schedule automatically after N executed runs.
	d, clk := clocked(t, nil)
	var x Schedule
	d.call("POST", "/live/schedules", Schedule{Text: "say ping", Agent: d.agent, Every: "day", At: "09:00", MaxRuns: 2}, &x, 200)
	*clk = clk.Add(61 * time.Minute)
	y := d.due()
	if y.RunsDone != 1 || !y.On {
		t.Fatalf("after run 1: %+v", y)
	}
	d.until(y.Runs[0].Thread, agent.Idle)
	*clk = clk.AddDate(0, 0, 1)
	y = d.due()
	if y.RunsDone != 2 || y.On || !strings.Contains(y.Why, "max runs (2)") {
		t.Fatalf("after run 2: %+v", y)
	}
	d.until(y.Runs[0].Thread, agent.Idle)
	*clk = clk.AddDate(0, 0, 1)
	if y = d.due(); len(y.Runs) != 2 {
		t.Fatalf("ran past maxRuns: %+v", y.Runs)
	}

	// Busy guard defers firing when target thread is currently busy.
	d.call("POST", "/live/schedules/do", map[string]any{"id": x.ID, "do": "delete"}, nil, 200)
	d.send("wait")
	d.until(d.thread, agent.Working)
	d.call("POST", "/live/schedules", Schedule{Text: "say guarded", Agent: d.agent, Every: "day", At: "09:00", Target: d.thread}, &x, 200)
	*clk = clk.AddDate(0, 0, 1)
	y = d.due()
	if len(y.Runs) != 0 || !strings.Contains(y.Waits, "Target thread is busy") {
		t.Fatalf("expected busy guard to defer firing, got %+v", y)
	}
	d.call("POST", "/live/threads/stop", map[string]string{"thread": d.thread}, nil, 200)
	d.until(d.thread, agent.Idle)
	y = d.due()
	if len(y.Runs) != 1 || y.Runs[0].Thread == "" || y.Waits != "" {
		t.Fatalf("expected guarded schedule to fire once target is idle, got %+v", y)
	}
	d.until(y.Runs[0].Thread, agent.Idle)
}

func TestScheduleCronAndMaxRunsRegressions(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	nyc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := func(loc *time.Location, s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}

	// dow 7 and 7-7 expand to Sunday (0) only; 5-7 expands to Fri/Sat/Sun; 7/2 expands to Sunday only.
	for _, tc := range []struct {
		expr string
		want map[int]bool
	}{
		{"0 9 * * 7", map[int]bool{0: true}},
		{"0 9 * * 7-7", map[int]bool{0: true}},
		{"0 9 * * 7/2", map[int]bool{0: true}},
		{"0 9 * * 5-7", map[int]bool{5: true, 6: true, 0: true}},
		{"0 9 * * 5-7/2", map[int]bool{5: true, 0: true}},
	} {
		c, err := parseCron(tc.expr)
		if err != nil {
			t.Fatalf("parseCron(%q): %v", tc.expr, err)
		}
		if len(c.fields[4]) != len(tc.want) {
			t.Errorf("parseCron(%q) dow=%v, want %v", tc.expr, c.fields[4], tc.want)
			continue
		}
		for k := range tc.want {
			if !c.fields[4][k] {
				t.Errorf("parseCron(%q) missing dow %d (got %v)", tc.expr, k, c.fields[4])
			}
		}
	}
	if _, err := parseCron("0 9 * * 7-5"); err == nil {
		t.Error("expected error for reversed dow range 7-5")
	}

	// 7-7 fires on Sunday only (2026-12-28 is Monday -> next is Sunday 2027-01-03).
	sunOnly, _ := parseCron("0 9 * * 7-7")
	if got, ok := sunOnly.next(at(berlin, "2026-12-28 08:00")); !ok || !got.Equal(at(berlin, "2027-01-03 09:00")) {
		t.Errorf("7-7 next = %v %v, want 2027-01-03 09:00", got, ok)
	}

	// Standard cron OR semantics when both dom and dow are restricted:
	// 0 9 13 * 5 after Thursday 2026-11-12 10:00 -> Friday 2026-11-13 (both);
	// after 2026-11-13 10:00 -> Friday 2026-11-20 (dow only);
	// after 2026-12-12 10:00 -> Sunday 2026-12-13 (dom only).
	fri13, err := parseCron("0 9 13 * 5")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := fri13.next(at(berlin, "2026-11-13 10:00")); !ok || !got.Equal(at(berlin, "2026-11-20 09:00")) {
		t.Errorf("dom+dow OR (dow match) = %v %v, want 2026-11-20 09:00", got, ok)
	}
	if got, ok := fri13.next(at(berlin, "2026-12-12 10:00")); !ok || !got.Equal(at(berlin, "2026-12-13 09:00")) {
		t.Errorf("dom+dow OR (dom match) = %v %v, want 2026-12-13 09:00", got, ok)
	}

	// Feb 29 accepted in non-leap year (2026 -> 2028-02-29) and across century non-leap gap (2096 -> 2104-02-29).
	feb29 := Schedule{Text: "leap", Every: "cron", Cron: "0 9 29 2 *"}
	if err := feb29.check(at(berlin, "2026-12-28 08:00")); err != nil {
		t.Fatalf("feb29 rejected in 2026: %v", err)
	}
	if got, ok := feb29.after(at(berlin, "2026-12-28 08:00")); !ok || !got.Equal(at(berlin, "2028-02-29 09:00")) {
		t.Errorf("feb29 next after 2026 = %v %v, want 2028-02-29 09:00", got, ok)
	}
	if got, ok := feb29.after(at(berlin, "2096-12-28 08:00")); !ok || !got.Equal(at(berlin, "2104-02-29 09:00")) {
		t.Errorf("feb29 next after 2096 = %v %v, want 2104-02-29 09:00", got, ok)
	}

	// DST spring-forward: Europe/Berlin 2027-03-28 skips 02:00..02:59 -> must NOT skip the day.
	springCron, _ := parseCron("30 2 * * *")
	if got, ok := springCron.next(at(berlin, "2027-03-27 10:00")); !ok || got.Year() != 2027 || got.Month() != time.March || got.Day() != 28 {
		t.Errorf("spring-forward cron skipped day: %v %v", got, ok)
	}
	// DST fall-back: America/New_York 2026-11-01 repeats 01:00..01:59 -> must NOT double-fire 01:30.
	fallCron, _ := parseCron("30 1 * * *")
	first, ok := fallCron.next(at(nyc, "2026-11-01 00:00"))
	if !ok {
		t.Fatal("fall-back first match missing")
	}
	second, ok := fallCron.next(first)
	if !ok || second.Day() != 2 {
		t.Errorf("fall-back cron double-fired: first=%v second=%v", first, second)
	}

	// Target validation in plan().
	d, clk := clocked(t, nil)
	var none map[string]any
	d.call("POST", "/live/schedules", Schedule{Text: "say hi", Agent: d.agent, Every: "day", At: "09:00", Target: "nonexistent-thread"}, &none, 409)

	// Manual do:"run" that reaches MaxRuns must leave On: false with Why set.
	var x Schedule
	d.call("POST", "/live/schedules", Schedule{Text: "say ping", Agent: d.agent, Every: "day", At: "09:00", MaxRuns: 2}, &x, 200)
	*clk = clk.Add(61 * time.Minute)
	y := d.due()
	if y.RunsDone != 1 || !y.On {
		t.Fatalf("after scheduled run 1: %+v", y)
	}
	d.until(y.Runs[0].Thread, agent.Idle)
	var r struct{ Thread string }
	d.call("POST", "/live/schedules/do", map[string]any{"id": x.ID, "do": "run"}, &r, 200)
	if r.Thread == "" {
		t.Fatal("manual run did not start a thread")
	}
	d.until(r.Thread, agent.Idle)
	y = d.scheduled()[0]
	if y.RunsDone != 2 || y.On || !strings.Contains(y.Why, "max runs (2)") {
		t.Errorf("after manual run reaching MaxRuns: %+v", y)
	}
}
