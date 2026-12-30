package live

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// What agents do at set times, while weft is open with the project. Times are those of the clock on the wall.

const (
	mostRuns     = 20                 // kept of each schedule
	mostPlanned  = 50                 // schedules of a project
	catchUp      = 7 * 24 * time.Hour // what was missed longer ago is not made up for
	late         = 2 * time.Minute
	scheduleTick = 5 * time.Second
	rest         = 10 * time.Minute // after which an agent that nobody writes to is ended
)

// Schedule is a request that weft sends by itself.
type Schedule struct {
	ID       int64  `json:"id"`
	Text     string `json:"text"`
	Agent    string `json:"agent"`
	By       string `json:"by,omitempty"`       // the agent that proposed it; "" for the person
	Access   string `json:"access,omitempty"`   // how much it may do, if that is less than usual
	Every    string `json:"every"`              // once, hour, day, weekdays, week or cron
	At       string `json:"at"`                 // "09:00"; of an hour only the minutes count
	Day      int    `json:"day"`                // of the week, 0 is Sunday
	Date     string `json:"date,omitempty"`     // of once: "2026-12-31"
	Cron     string `json:"cron,omitempty"`     // 5-field cron expression when Every == "cron"
	MaxRuns  int    `json:"maxRuns,omitempty"`  // stop after N runs (0 = unlimited)
	RunsDone int    `json:"runsDone,omitempty"` // executed (non-skipped) runs so far
	Target   string `json:"target,omitempty"`   // optional thread id guarded against concurrent runs
	On       bool   `json:"on"`
	Why      string `json:"why,omitempty"`   // it is off, and not because the person wanted that
	Last     int64  `json:"last"`            // up to when it is done, in ms
	Next     int64  `json:"next,omitempty"`  // 0: never
	Waits    string `json:"waits,omitempty"` // it is due, and this other task is still going
	Runs     []Run  `json:"runs"`            // the latest first
}

// Run is one time that it was due.
type Run struct {
	Due     int64  `json:"due"`
	Late    bool   `json:"late,omitempty"`
	Thread  string `json:"thread,omitempty"`
	Skipped string `json:"skipped,omitempty"` // why
	Times   int    `json:"times,omitempty"`   // that were skipped together, if there were more
}

// schedules are those of the open project.
type schedules struct {
	do   sync.Mutex // one change at a time; it is taken before Server.mu and the lock of the threads
	list []Schedule // guarded by Server.mu
	stop context.CancelFunc
}

func clock(at string) (hour, minute int, ok bool) {
	t, err := time.Parse("15:04", at)
	return t.Hour(), t.Minute(), err == nil && len(at) == 5
}

// cronExpr is a minimal 5-field cron schedule: minute hour dom month dow.
type cronExpr struct {
	fields  [5]map[int]bool
	domStar bool
	dowStar bool
}

var cronBounds = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

func parseCron(expr string) (cronExpr, error) {
	var c cronExpr
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return c, fmt.Errorf("cron needs 5 fields (min hour dom month dow)")
	}
	c.domStar = fields[2] == "*"
	c.dowStar = fields[4] == "*"
	for i, f := range fields {
		lo, hi := cronBounds[i][0], cronBounds[i][1]
		maxHi := hi
		if i == 4 {
			maxHi = 7
		}
		set := map[int]bool{}
		for _, part := range strings.Split(f, ",") {
			if part == "" {
				return c, fmt.Errorf("empty cron item in %q", f)
			}
			rng, stepStr, hasStep := strings.Cut(part, "/")
			step := 1
			if hasStep {
				var err error
				step, err = strconv.Atoi(stepStr)
				if err != nil || step <= 0 {
					return c, fmt.Errorf("invalid cron step %q", stepStr)
				}
			}
			a, b := lo, hi
			isRange := false
			if rng != "*" {
				var left, right string
				if left, right, isRange = strings.Cut(rng, "-"); isRange {
					var err error
					if a, err = strconv.Atoi(left); err != nil {
						return c, fmt.Errorf("invalid cron value %q", left)
					}
					if b, err = strconv.Atoi(right); err != nil {
						return c, fmt.Errorf("invalid cron value %q", right)
					}
				} else {
					n, err := strconv.Atoi(rng)
					if err != nil {
						return c, fmt.Errorf("invalid cron value %q", rng)
					}
					a, b = n, n
					if hasStep {
						b = hi
						if i == 4 && a == 7 {
							b = 7
						}
					}
				}
			}
			if a < lo || b > maxHi || a > b {
				return c, fmt.Errorf("cron value out of range in %q", part)
			}
			for v := a; v <= b; v += step {
				if i == 4 && v == 7 {
					set[0] = true
				} else {
					set[v] = true
				}
			}
		}
		if len(set) == 0 {
			return c, fmt.Errorf("empty cron field %q", f)
		}
		c.fields[i] = set
	}
	return c, nil
}

func (c cronExpr) next(after time.Time) (time.Time, bool) {
	loc := after.Location()
	years := 4
	if c.fields[3][2] && c.fields[2][29] {
		years = 8
	}
	limit := after.AddDate(years, 0, 1)
	hours := make([]int, 0, len(c.fields[1]))
	for h := 0; h <= 23; h++ {
		if c.fields[1][h] {
			hours = append(hours, h)
		}
	}
	mins := make([]int, 0, len(c.fields[0]))
	for m := 0; m <= 59; m++ {
		if c.fields[0][m] {
			mins = append(mins, m)
		}
	}
	startY, startM, startD := after.Date()
	endY := limit.Year()
	for y := startY; y <= endY; y++ {
		m0 := time.January
		if y == startY {
			m0 = startM
		}
		for m := m0; m <= time.December; m++ {
			if !c.fields[3][int(m)] {
				continue
			}
			d0 := 1
			if y == startY && m == startM {
				d0 = startD
			}
			for d := d0; d <= 31; d++ {
				dayStart := time.Date(y, m, d, 0, 0, 0, 0, loc)
				if dayStart.Month() != m || dayStart.Day() != d {
					break
				}
				if dayStart.After(limit) {
					return after, false
				}
				domMatch := c.fields[2][d]
				dowMatch := c.fields[4][int(dayStart.Weekday())]
				var dayMatch bool
				if !c.domStar && !c.dowStar {
					dayMatch = domMatch || dowMatch
				} else {
					dayMatch = domMatch && dowMatch
				}
				if !dayMatch {
					continue
				}
				for _, h := range hours {
					for _, min := range mins {
						cand := time.Date(y, m, d, h, min, 0, 0, loc)
						if cand.After(after) && !cand.After(limit) {
							return cand, true
						}
					}
				}
			}
		}
	}
	return after, false
}

// after is the first time after t that it is due.
func (x Schedule) after(t time.Time) (time.Time, bool) {
	if x.Every == "cron" {
		c, err := parseCron(x.Cron)
		if err != nil {
			return t, false
		}
		return c.next(t)
	}
	h, m, ok := clock(x.At)
	if !ok {
		return t, false
	}
	switch x.Every {
	case "once":
		d, err := time.ParseInLocation(time.DateOnly, x.Date, t.Location())
		if err != nil {
			return t, false
		}
		at := time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, t.Location())
		return at, at.After(t)
	case "hour": // in steps: an hour that the clocks skip or repeat is right, too
		n := t.Truncate(time.Minute).Add(time.Minute)
		for range 120 {
			if n.Minute() == m {
				return n, true
			}
			n = n.Add(time.Minute)
		}
		return t, false
	}
	for i := range 9 {
		at := time.Date(t.Year(), t.Month(), t.Day()+i, h, m, 0, 0, t.Location())
		day := at.Weekday()
		if at.After(t) && (x.Every == "day" || x.Every == "weekdays" && day != time.Saturday && day != time.Sunday || x.Every == "week" && int(day) == x.Day) {
			return at, true
		}
	}
	return t, false
}

// due gives the latest time that has come since the last run, and how many others came before it.
func (x Schedule) due(now time.Time) (at time.Time, before int, ok bool) {
	from := time.UnixMilli(x.Last).In(now.Location())
	if old := now.Add(-catchUp); from.Before(old) {
		from = old
	}
	for {
		next, more := x.after(from)
		if !more || next.After(now) {
			return at, before, ok
		}
		if ok {
			before++
		}
		at, from, ok = next, next, true
	}
}

func (x *Schedule) note(r Run) {
	x.Runs = append([]Run{r}, x.Runs...) // not in place: the interface may be reading it
	x.Runs = x.Runs[:min(len(x.Runs), mostRuns)]
}

// says tells when, in words.
func (x Schedule) says() string {
	switch x.Every {
	case "once":
		d, _ := time.Parse(time.DateOnly, x.Date)
		return "once, on " + d.Format("2 January 2006") + " at " + x.At
	case "hour":
		m := strings.TrimPrefix(x.At[3:], "0")
		if m == "0" || m == "" {
			return "each hour, on the hour"
		}
		if m == "1" {
			return "each hour, 1 minute past"
		}
		return "each hour, " + m + " minutes past"
	case "day":
		return "each day at " + x.At
	case "weekdays":
		return "each day from Monday to Friday at " + x.At
	case "cron":
		return "on cron " + x.Cron
	}
	return "each " + time.Weekday(x.Day).String() + " at " + x.At
}

// check makes what came from outside one that can be saved.
func (x *Schedule) check(now time.Time) error {
	x.Text = strings.TrimSpace(x.Text)
	if x.Text == "" {
		return agent.Refused("Write what the agent should do.")
	}
	if len(x.Text) > 100_000 {
		return agent.Refused("That is too long.")
	}
	if x.MaxRuns < 0 {
		return agent.Refused("maxRuns must be 0 or greater.")
	}
	if !slices.Contains([]string{"once", "hour", "day", "weekdays", "week", "cron"}, x.Every) || x.Day < 0 || x.Day > 6 {
		return agent.Refused("Choose how often it should run.")
	}
	if x.Every == "cron" {
		x.Cron = strings.TrimSpace(x.Cron)
		x.Date = ""
		if x.Cron == "" {
			return agent.Refused("Give a cron expression, such as 0 9 * * 1-5.")
		}
		if _, err := parseCron(x.Cron); err != nil {
			return agent.Refused("Invalid cron expression: " + err.Error() + ".")
		}
		if _, ok := x.after(now); !ok {
			return agent.Refused("That cron schedule never matches.")
		}
		return nil
	}
	x.Cron = ""
	if strings.TrimSpace(x.At) == "" {
		return agent.Refused("Choose a time, such as 09:00.")
	}
	if _, _, ok := clock(x.At); !ok {
		return agent.Refused("Invalid time; use 24-hour HH:MM such as 09:00.")
	}
	if x.Every != "once" {
		x.Date = ""
	} else {
		x.Date = strings.TrimSpace(x.Date)
		if x.Date == "" {
			return agent.Refused("Choose a date, such as 2026-12-31.")
		}
		if _, err := time.ParseInLocation(time.DateOnly, x.Date, now.Location()); err != nil {
			return agent.Refused("Invalid date; use YYYY-MM-DD such as 2026-12-31.")
		}
	}
	if _, ok := x.after(now); !ok {
		return agent.Refused("That time is over. Choose a later one.")
	}
	return nil
}

func (s *Server) readSchedules(ctx context.Context, ss *session) error {
	saved, err := s.cfg.Store.Schedules(ctx, ss.project.ID)
	if err != nil {
		return err
	}
	for _, r := range saved {
		var x Schedule
		if json.Unmarshal([]byte(r.Body), &x) == nil {
			x.ID, x.Waits = r.ID, ""
			ss.planned.list = append(ss.planned.list, x)
		}
	}
	return nil
}

// watch looks again and again whether something is due. It compares with the clock on the wall, so that it is right
// after the computer slept, too.
func (s *Server) watch(ss *session) {
	ctx, cancel := context.WithCancel(context.Background())
	ss.planned.stop = cancel
	go func() {
		wait := time.NewTimer(time.Second)
		defer wait.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-wait.C:
			}
			var mine map[string]bool
			if list := s.planned(ss); len(list) > 0 {
				s.runDue(ctx, ss)
				mine = map[string]bool{}
				for _, x := range s.planned(ss) {
					for _, r := range x.Runs {
						mine[r.Thread] = true
					}
				}
			}
			ss.threads.Rest(mine, rest)
			wait.Reset(scheduleTick)
		}
	}()
}

func (s *Server) planned(ss *session) []Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(ss.planned.list)
}

// keep saves a schedule and shows it. planned.do is held.
func (s *Server) keep(ctx context.Context, ss *session, x *Schedule) error {
	x.Next = 0
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	if x.ID, err = s.cfg.Store.SaveSchedule(ctx, ss.project.ID, store.Schedule{ID: x.ID, Body: string(b)}); err != nil {
		return err
	}
	saved := *x
	saved.Runs = slices.Clone(x.Runs)
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(ss.planned.list, func(y Schedule) bool { return y.ID == x.ID }); i >= 0 {
		ss.planned.list[i] = saved
	} else {
		ss.planned.list = append(ss.planned.list, saved)
	}
	if s.session == ss {
		s.changed()
	}
	return nil
}

func (s *Server) runDue(ctx context.Context, ss *session) {
	ss.planned.do.Lock()
	defer ss.planned.do.Unlock()
	now := s.now()
	for _, x := range s.planned(ss) {
		if ctx.Err() != nil {
			return
		}
		if !x.On {
			continue
		}
		if x.MaxRuns > 0 && x.RunsDone >= x.MaxRuns {
			x.On, x.Why, x.Waits = false, fmt.Sprintf("Reached max runs (%d).", x.MaxRuns), ""
			if err := s.keep(ctx, ss, &x); err != nil {
				log.Printf("[weft] a schedule: %v", err)
			}
			continue
		}
		if x.Last > now.UnixMilli() { // the clock was ahead then, and would silence this until it is there again
			x.Last = now.UnixMilli()
			if err := s.keep(ctx, ss, &x); err != nil {
				log.Printf("[weft] a schedule: %v", err)
			}
			continue
		}
		at, before, ok := x.due(now)
		if !ok {
			if _, more := x.after(now); more {
				continue
			}
			x.On, x.Why, x.Last = false, "Its time was more than a week ago.", now.UnixMilli()
			x.note(Run{Due: now.UnixMilli(), Skipped: "weft was not open with this project."})
			if err := s.keep(ctx, ss, &x); err != nil {
				log.Printf("[weft] a schedule: %v", err)
			}
			continue
		}
		own, other := s.working(ss, x.ID, x.Target)
		if !own && other != "" { // one after the other: it is its turn after that
			if x.Waits != other {
				x.Waits = other
				if err := s.keep(ctx, ss, &x); err != nil {
					log.Printf("[weft] a schedule: %v", err)
				}
			}
			continue
		}
		if before > 0 {
			why := "weft was not open with this project."
			if x.Waits != "" {
				why = "Another task was still going."
			}
			x.note(Run{Due: at.UnixMilli(), Skipped: why, Times: before})
		}
		x.Waits = ""
		r := Run{Due: at.UnixMilli(), Late: now.Sub(at) > late}
		if own {
			r.Skipped = "The run before was still going."
		}
		s.runSchedule(ctx, ss, x, r, now)
	}
}

// working says whether a run of this schedule still goes on, or one of another (or target thread is busy). One that waits for the person holds up
// only its own.
func (s *Server) working(ss *session, id int64, target string) (own bool, other string) {
	heads := map[string]string{}
	for _, h := range ss.threads.List() {
		heads[h.ID] = h.Status
	}
	if target != "" {
		switch heads[target] {
		case agent.Working, agent.Checking, agent.Starting:
			other = "Target thread is busy."
		}
	}
	for _, x := range s.planned(ss) {
		for _, r := range x.Runs {
			switch heads[r.Thread] {
			case agent.Working, agent.Checking, agent.Starting:
				if x.ID == id {
					own = true
				} else {
					other = x.Text
				}
			case agent.Asking, agent.SignIn:
				own = own || x.ID == id
			}
		}
	}
	return own, other
}

// runSchedule sends the request in a new thread, unless r says that it is skipped. It is noted first: if weft ends now, it does
// not run twice.
func (s *Server) runSchedule(ctx context.Context, ss *session, x Schedule, r Run, now time.Time) string {
	x.Last, x.Waits = now.UnixMilli(), ""
	if x.Every == "once" {
		x.On = false
	}
	if r.Skipped == "" {
		if _, err := s.agents.Get(x.Agent); err != nil {
			x.On, x.Why, r.Skipped = false, "Its agent is not there any more.", "Its agent is not there any more."
		}
	}
	x.note(r)
	if err := s.keep(ctx, ss, &x); err != nil {
		log.Printf("[weft] a schedule: %v", err)
		return ""
	}
	if r.Skipped != "" {
		return ""
	}
	h, err := ss.threads.New(x.Agent)
	if err == nil && x.Access != "" {
		err = ss.threads.SetAccess(ctx, h.ID, x.Access)
	}
	if err == nil {
		x.Runs[0].Thread = h.ID
		err = ss.threads.Ask(h.ID, agent.Request{Text: x.Text, Plan: x.By})
	}
	if err != nil {
		text, _ := said(err)
		x.Runs[0].Skipped = text
	} else {
		x.RunsDone++
		if x.MaxRuns > 0 && x.RunsDone >= x.MaxRuns {
			x.On = false
			x.Why = fmt.Sprintf("Reached max runs (%d).", x.MaxRuns)
		}
	}
	if err := s.keep(ctx, ss, &x); err != nil {
		log.Printf("[weft] a schedule: %v", err)
	}
	return h.ID
}

// plan saves a new schedule, or what the person changed of one.
func (s *Server) plan(ctx context.Context, ss *session, in Schedule) (Schedule, error) {
	now := s.now()
	if err := in.check(now); err != nil {
		return in, err
	}
	if _, err := s.agents.Get(in.Agent); err != nil {
		return in, err
	}
	in.Target = strings.TrimSpace(in.Target)
	if in.Target != "" && !slices.ContainsFunc(ss.threads.List(), func(h agent.Head) bool { return h.ID == in.Target }) {
		return in, agent.Refused("Target thread was not found.")
	}
	ss.planned.do.Lock()
	defer ss.planned.do.Unlock()
	list := s.planned(ss)
	x := Schedule{Runs: []Run{}}
	if in.ID != 0 {
		i := slices.IndexFunc(list, func(y Schedule) bool { return y.ID == in.ID })
		if i < 0 {
			return in, agent.Refused("That task was deleted.")
		}
		x = list[i]
	} else if len(list) >= mostPlanned {
		return in, agent.Refused("There are " + strconv.Itoa(mostPlanned) + " scheduled tasks already. Delete one first.")
	}
	_, more := x.after(now)
	paused := in.ID != 0 && !x.On && x.Why == "" && more // by the person: a change does not start it
	x.Text, x.Agent, x.Every, x.At, x.Day, x.Date = in.Text, in.Agent, in.Every, in.At, in.Day, in.Date
	x.Cron, x.MaxRuns, x.Target = in.Cron, in.MaxRuns, in.Target
	x.On, x.Why, x.Last = !paused, "", now.UnixMilli()
	if x.MaxRuns > 0 && x.RunsDone >= x.MaxRuns {
		x.On, x.Why = false, fmt.Sprintf("Reached max runs (%d).", x.MaxRuns)
	}
	x.By, x.Access = in.By, in.Access
	err := s.keep(ctx, ss, &x)
	return x, err
}

func (s *Server) changeSchedule(ctx context.Context, ss *session, id int64, do string) (string, error) {
	ss.planned.do.Lock()
	defer ss.planned.do.Unlock()
	list := s.planned(ss)
	i := slices.IndexFunc(list, func(y Schedule) bool { return y.ID == id })
	if i < 0 {
		return "", agent.Refused("That task was deleted.")
	}
	x, now := list[i], s.now()
	switch do {
	case "run":
		if _, err := s.agents.Get(x.Agent); err != nil {
			return "", err
		}
		last, on, why := x.Last, x.On, x.Why
		thread := s.runSchedule(ctx, ss, x, Run{Due: now.UnixMilli()}, now)
		// Its own times stay as they are, unless this run hit maxRuns.
		for _, y := range s.planned(ss) {
			if y.ID == id {
				y.Last = last
				if y.MaxRuns > 0 && y.RunsDone >= y.MaxRuns {
					y.On = false
					if y.Why == "" {
						y.Why = fmt.Sprintf("Reached max runs (%d).", y.MaxRuns)
					}
				} else if y.Why == "" {
					y.On, y.Why = on, why
				}
				return thread, s.keep(ctx, ss, &y)
			}
		}
		return thread, nil
	case "pause":
		x.On, x.Why = false, ""
	case "resume":
		if _, ok := x.after(now); !ok {
			return "", agent.Refused("That time is over. Choose a later one.")
		}
		x.On, x.Why, x.Last = true, "", now.UnixMilli()
	case "delete":
		if err := s.cfg.Store.RemoveSchedule(ctx, ss.project.ID, id); err != nil {
			return "", err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		ss.planned.list = slices.DeleteFunc(ss.planned.list, func(y Schedule) bool { return y.ID == id })
		s.changed()
		return "", nil
	default:
		return "", httpError{http.StatusBadRequest, "unknown change"}
	}
	return "", s.keep(ctx, ss, &x)
}

func (s *Server) scheduleRoutes() {
	s.handle("POST /live/schedules", s.withSession(func(r *http.Request, ss *session) (any, error) {
		var in Schedule
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		in.By, in.Access = "", "" // now it is the person's
		return s.plan(r.Context(), ss, in)
	}))
	s.handle("POST /live/schedules/do", s.withSession(func(r *http.Request, ss *session) (any, error) {
		var in struct {
			ID int64
			Do string
		}
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		thread, err := s.changeSchedule(r.Context(), ss, in.ID, in.Do)
		return map[string]string{"thread": thread}, err
	}))
}

var weekdays = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// scheduleTool lets an agent propose a schedule. The person is asked each time, whatever else they allowed: it goes on
// without them.
func (s *Server) scheduleTool() {
	type planning struct {
		Text    string `json:"text" about:"full prompt (new thread)"`
		Every   string `json:"every" one:"once|hour|day|weekdays|week|cron"`
		At      string `json:"at,omitempty" about:"local HH:MM; hour uses MM"`
		Day     string `json:"day,omitempty" about:"week: monday..sunday"`
		Date    string `json:"date,omitempty" about:"once: YYYY-MM-DD"`
		Cron    string `json:"cron,omitempty" about:"cron: 5 fields"`
		MaxRuns int    `json:"maxRuns,omitempty" about:"stop after N"`
		Target  string `json:"target,omitempty" about:"skip while thread runs"`
	}
	read := func(u use, in planning) (Schedule, error) {
		target := strings.TrimSpace(in.Target)
		x := Schedule{Text: in.Text, Agent: u.Agent(), Every: in.Every, At: in.At, Date: in.Date, Cron: in.Cron, MaxRuns: in.MaxRuns, Target: target}
		if in.Every == "week" {
			if x.Day = slices.Index(weekdays, strings.ToLower(in.Day)); x.Day < 0 {
				return x, tools.Mistake("For week, give the day, such as monday.")
			}
		}
		if err := x.check(s.now()); err != nil {
			return x, err
		}
		if target != "" && !slices.ContainsFunc(u.ss.threads.List(), func(h agent.Head) bool { return h.ID == target }) {
			return x, tools.Mistake("Target thread was not found.")
		}
		return x, nil
	}
	add(s, "schedule", "Schedule a task", danger, "Schedules a request while project is open (always asks).",
		func(_ context.Context, u use, in planning) (words, error) {
			x, err := read(u, in)
			if err != nil {
				return words{}, err
			}
			return words{text: fmt.Sprintf("Do this by itself, %s:\n%s", x.says(), x.Text), each: true}, nil
		},
		func(ctx context.Context, u use, in planning) (tools.Result, error) {
			x, err := read(u, in)
			if err != nil {
				return tools.Result{}, err
			}
			if _, x.By = u.Thread(); u.Access() == agent.AskAlways {
				x.Access = agent.AskAlways
			}
			x, err = s.plan(ctx, u.ss, x)
			if err != nil {
				return tools.Result{}, err
			}
			return tools.Result{Text: "The person agreed. Scheduled " + x.says() + ". The person can change it with /schedule."}, nil
		})
}
