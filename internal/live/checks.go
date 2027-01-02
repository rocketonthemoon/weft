package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/term"
	"github.com/rocketonthemoon/weft/internal/tools"
)

// The project's own checks run after an agent changed something. Nothing runs before the person approved it.

var checkTakes = 5 * time.Minute // at most

const (
	mostChecks  = 30
	keptOfCheck = 256 << 10 // bytes of what a check prints: half from its start, half from its end
)

type checks struct { // guarded by Server.mu
	set    bool // the person chose
	asks   bool // a script is another one now, so nothing runs until the person has seen it
	repair bool
	list   []runplan.Check
	gone   []runplan.Check        // the person removed them, so weft does not find them again
	last   map[string]CheckResult // by id
}

// CheckResult is how a check went the last time.
type CheckResult struct {
	Status string `json:"status"`
	Output string `json:"output,omitempty"`
	Ms     int64  `json:"ms,omitempty"`
}

// ChecksState is what the interface shows of them.
type ChecksState struct {
	Set    bool                   `json:"set"`
	Asks   bool                   `json:"asks,omitempty"`
	Repair bool                   `json:"repair"`
	List   []runplan.Check        `json:"list"`
	Gone   []runplan.Check        `json:"gone,omitempty"`
	Last   map[string]CheckResult `json:"last"`
}

type keptChecks struct {
	List   []runplan.Check `json:"list"`
	Gone   []runplan.Check `json:"gone,omitempty"`
	Repair bool            `json:"repair"`
}

func checksKey(project int64) string { return "checks:" + strconv.FormatInt(project, 10) }

func (c *checks) state() *ChecksState {
	last := map[string]CheckResult{}
	for id, r := range c.last {
		r.Output = "" // it is long, and stands in the thread
		if r.Status == agent.CheckFailed || r.Status == agent.CheckStopped {
			r.Output = endOf(c.last[id].Output, 2000)
		}
		last[id] = r
	}
	return &ChecksState{Set: c.set, Asks: c.asks, Repair: c.repair, List: slices.Clone(c.list), Gone: slices.Clone(c.gone), Last: last}
}

func endOf(s string, most int) string {
	if len(s) <= most {
		return s
	}
	i, count := len(s), 0
	for i > 0 && count < most {
		_, size := utf8.DecodeLastRuneInString(s[:i])
		i -= size
		count++
	}
	if i == 0 {
		return s
	}
	return "…" + s[i:]
}

// readChecks finds what the project offers and what the person chose of it.
func (s *Server) readChecks(ctx context.Context, ss *session) error {
	s.choosing.Lock()
	defer s.choosing.Unlock()
	return s.readChosen(ctx, ss)
}

// readChosen does it. s.choosing is held, so that nothing older comes last.
func (s *Server) readChosen(ctx context.Context, ss *session) error {
	saved, _, err := s.cfg.Store.Setting(ctx, checksKey(ss.project.ID))
	if err != nil {
		return err
	}
	found := runplan.Checks(ss.project.Folder)
	c := checks{repair: true, list: found, last: map[string]CheckResult{}}
	var kept keptChecks
	if saved != "" && json.Unmarshal([]byte(saved), &kept) == nil {
		c = checks{set: true, repair: kept.Repair, list: kept.List, gone: kept.Gone, last: map[string]CheckResult{}}
		c.asks = explained(ss.project.Folder, c.list)
		for _, f := range found { // new ones are shown, and stay off until the person switches them on
			if !holds(c.list, f) && !holds(c.gone, f) && len(c.list) < mostChecks {
				f.On = false
				c.list = append(c.list, f)
			}
		}
		c.list = runplan.NumberChecks(c.list)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range c.list { // what is known of one that stays
		for _, o := range ss.checks.list {
			if r, ok := ss.checks.last[o.ID]; ok && o.Same(x) {
				c.last[c.list[i].ID] = r
			}
		}
	}
	ss.checks = c
	return nil
}

// explained looks up what the commands stand for now, and says whether one that is on is another than the person saw.
func explained(folder string, list []runplan.Check) (other bool) {
	for i := range list {
		seen := list[i].Means
		runplan.ExplainCheck(folder, &list[i])
		other = other || list[i].On && list[i].Means != seen
	}
	return other
}

// holds says whether a list has a command already.
func holds(list []runplan.Check, c runplan.Check) bool {
	return slices.ContainsFunc(list, func(o runplan.Check) bool { return o.Command == c.Command && o.Dir == c.Dir })
}

var unseen = regexp.MustCompile(`\p{C}`) // signs that don't show, or that turn the text around

// lookedAt is what the person can choose of what an agent proposes. Left is how many weft can't take.
type lookedAt struct {
	List []runplan.Check `json:"list"`
	Left int             `json:"left"`
}

// lookAt makes of what an agent proposes what the person can read and choose. Nothing of it is kept or runs.
func (s *Server) lookAt(ss *session, in []runplan.Check) lookedAt {
	s.mu.Lock()
	known := slices.Clone(ss.checks.list)
	s.mu.Unlock()
	out := lookedAt{List: []runplan.Check{}}
	for _, c := range in {
		c = runplan.Check{Name: strings.TrimSpace(c.Name), Command: strings.TrimSpace(c.Command), Dir: cleanDir(c.Dir), On: c.On, Agent: true}
		if holds(known, c) || holds(out.List, c) {
			continue
		}
		if c.Command == "" || unseen.MatchString(c.Name+c.Command+c.Dir) || len(known)+len(out.List) >= mostChecks {
			out.Left++
			continue
		}
		if c.Name == "" {
			c.Name = "Check"
		}
		runplan.ExplainCheck(ss.project.Folder, &c)
		out.List = append(out.List, c)
	}
	return out
}

func cleanDir(dir string) string {
	return strings.Trim(path.Clean("/"+filepath.ToSlash(dir)), "/")
}

func (s *Server) checkRoutes() {
	s.handle("POST /live/checks/look", s.withSession(func(r *http.Request, ss *session) (any, error) {
		var in keptChecks
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		return s.lookAt(ss, in.List), nil
	}))
	s.handle("GET /live/checks", s.withSession(func(r *http.Request, ss *session) (any, error) {
		if err := s.readChecks(r.Context(), ss); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return ss.checks.state(), nil
	}))
	s.handle("POST /live/checks", s.withSession(func(r *http.Request, ss *session) (any, error) {
		var in keptChecks
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		if err := s.chooseChecks(r.Context(), ss, in); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, c := range ss.checks.list {
			if _, known := ss.checks.last[c.ID]; c.On && !known { // so that weft can tell later what an agent broke
				go func() { _ = ss.threads.Learn() }()
				break
			}
		}
		s.changed()
		return ss.checks.state(), nil
	}))
	s.handle("POST /live/checks/run", s.withSession(func(_ *http.Request, ss *session) (any, error) {
		return map[string]bool{"ok": true}, ss.threads.Learn()
	}))
	s.handle("POST /live/checks/ready", s.withSession(func(_ *http.Request, ss *session) (any, error) {
		ss.threads.Ready()
		return map[string]bool{"ok": true}, nil
	}))
	s.handle("POST /live/checks/stop", s.withSession(func(_ *http.Request, ss *session) (any, error) {
		ss.threads.Unlearn()
		return map[string]bool{"ok": true}, nil
	}))
	type entry struct {
		Thread string
		Entry  int
	}
	done := map[string]bool{"ok": true}
	threads(s, "/live/threads/check", func(_ context.Context, m *agent.Manager, in entry) (any, error) {
		return done, m.CheckNow(in.Thread)
	})
	threads(s, "/live/threads/repair", func(_ context.Context, m *agent.Manager, in entry) (any, error) {
		return done, m.Repair(in.Thread, in.Entry)
	})
}

// chooseChecks keeps what the person chose. What they saw is what runs.
func (s *Server) chooseChecks(ctx context.Context, ss *session, in keptChecks) error {
	s.choosing.Lock()
	defer s.choosing.Unlock()
	if in.List == nil {
		in.List = []runplan.Check{}
	}
	if len(in.List) > mostChecks || len(in.Gone) > 10*mostChecks {
		return httpError{http.StatusBadRequest, "These are too many checks."}
	}
	for i := range in.List {
		c := &in.List[i]
		c.Name, c.Command = strings.TrimSpace(c.Name), strings.TrimSpace(c.Command)
		c.Dir = cleanDir(c.Dir)
		if c.Command == "" {
			return httpError{http.StatusBadRequest, "One of the commands is empty."}
		}
		if strings.ContainsAny(c.Command+c.Name, "\r\n\x00") {
			return httpError{http.StatusBadRequest, "A command has to fit on one line."}
		}
		if c.Name == "" {
			c.Name = "Check"
		}
		seen := c.Means
		runplan.ExplainCheck(ss.project.Folder, c)
		if c.On && c.Means != seen && !(seen == "" && c.ID == "" && !c.Agent) { // one that the person just typed has shown nothing yet
			_ = s.readChosen(ctx, ss)
			s.changed()
			return httpError{http.StatusConflict, "The project's scripts changed while you were looking. Look at them again."}
		}
	}
	in.Gone = slices.DeleteFunc(in.Gone, func(c runplan.Check) bool { return c.Own || c.Agent || holds(in.List, c) })
	names := map[string]bool{}
	for i := range in.List { // a result is found by its name
		for n, name := 2, in.List[i].Name; names[in.List[i].Name]; n++ {
			in.List[i].Name = fmt.Sprintf("%s %d", name, n)
		}
		names[in.List[i].Name] = true
	}
	text, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if err := s.cfg.Store.SetSetting(ctx, checksKey(ss.project.ID), string(text)); err != nil {
		return err
	}
	return s.readChosen(ctx, ss)
}

func (s *Server) checkTools() {
	type input struct {
		Names []string `json:"names,omitempty" about:"check names, or Pages for errors on the pages; omit for all"`
	}
	add(s, "check_run", "Run checks", usual, "Run approved project checks.",
		func(_ context.Context, _ use, in input) (words, error) {
			if len(in.Names) > 0 {
				return words{text: "Run checks: " + strings.Join(in.Names, ", ")}, nil
			}
			return words{text: "Run approved checks"}, nil
		},
		func(ctx context.Context, u use, in input) (tools.Result, error) {
			s.mu.Lock()
			if s.session != u.ss {
				s.mu.Unlock()
				return tools.Result{}, agent.Refused("Another project is open now.")
			}
			c := &u.ss.checks
			if !c.set || !slices.ContainsFunc(c.list, func(x runplan.Check) bool { return x.On }) {
				s.mu.Unlock()
				return tools.Result{}, agent.Refused("There are no approved checks. Approve them in the Run view.")
			}
			if c.asks {
				s.mu.Unlock()
				return tools.Result{}, errOther
			}
			enabled := slices.DeleteFunc(slices.Clone(c.list), func(x runplan.Check) bool { return !x.On })
			s.mu.Unlock()

			var matched []string
			all := len(in.Names) == 0
			if !all {
				seen := map[string]bool{}
				for _, raw := range in.Names {
					want := strings.TrimSpace(raw)
					if want == "" {
						continue
					}
					if strings.EqualFold(want, agent.CheckPages) { // what weft itself looks at after a turn
						if !slices.Contains(matched, agent.CheckPages) {
							matched = append(matched, agent.CheckPages)
						}
						continue
					}
					i := slices.IndexFunc(enabled, func(x runplan.Check) bool { return strings.EqualFold(x.Name, want) })
					if i < 0 {
						return tools.Result{}, tools.Mistake("No approved check named " + oneLine(want) + ".")
					}
					name := enabled[i].Name
					if !seen[name] {
						seen[name] = true
						matched = append(matched, name)
					}
				}
				if len(matched) == 0 {
					return tools.Result{}, tools.Mistake("Give valid check names or omit names to run all.")
				}
				all = len(slices.DeleteFunc(slices.Clone(matched), func(n string) bool { return n == agent.CheckPages })) == len(enabled)
			}

			results, err := u.RunChecks(ctx, matched, all)
			if err != nil {
				return tools.Result{}, err
			}
			if len(results) == 0 {
				return tools.Result{Text: "No checks ran."}, nil
			}
			var b strings.Builder
			var failed []agent.Check
			for _, r := range results {
				fmt.Fprintf(&b, "%s: %s (%dms)\n", r.Name, r.Status, r.Ms)
				if r.Status == agent.CheckFailed || r.Status == agent.CheckBefore || r.Status == agent.CheckStopped && r.Output != "" {
					failed = append(failed, r)
				}
			}
			out := strings.TrimSpace(b.String())
			if len(failed) > 0 {
				out += "\n\n" + quoted("check output", agent.FormatFailed(failed))
			}
			return tools.Result{Text: out}, nil
		}).alwaysLoad()
}

func (s *Server) checker(ss *session) *agent.Checker {
	return &agent.Checker{
		Now: func() (run, repair bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			c := &ss.checks
			return c.set && slices.ContainsFunc(c.list, func(x runplan.Check) bool { return x.On }), c.repair
		},
		Run: func(ctx context.Context, how agent.CheckRun, tell func(agent.Check)) error {
			return s.runChecks(ctx, ss, how, tell)
		},
		Signature: func() string {
			s.mu.Lock()
			defer s.mu.Unlock()
			c := &ss.checks
			if !c.set {
				return ""
			}
			var keys []string
			for _, x := range c.list {
				if x.On {
					keys = append(keys, x.ID+"\x00"+x.Name+"\x00"+x.Command+"\x00"+x.Dir+"\x00"+x.Means)
				}
			}
			if len(keys) == 0 {
				return ""
			}
			slices.Sort(keys)
			sum := sha256.Sum256([]byte(strings.Join(keys, "\x01")))
			return hex.EncodeToString(sum[:])
		},
	}
}

const errOther = agent.Refused("A script behind the checks is another one now, so weft did not run them. Look at it in the Run view.")

var repairsItself = regexp.MustCompile(`--fix\b|--write\b|(^|\s)-w(\s|$)`)

func (s *Server) runChecks(ctx context.Context, ss *session, how agent.CheckRun, tell func(agent.Check)) error {
	s.mu.Lock()
	list := slices.DeleteFunc(slices.Clone(ss.checks.list), func(c runplan.Check) bool { return !c.On })
	asks := ss.checks.asks
	s.mu.Unlock()
	if len(how.Names) > 0 {
		list = slices.DeleteFunc(list, func(c runplan.Check) bool { return !slices.Contains(how.Names, c.Name) })
		if len(list) == 0 && !slices.Contains(how.Names, agent.CheckPages) {
			return agent.Refused("No matching approved checks.")
		}
	}
	baseDir := ss.project.Folder
	inWorktree := how.Dir != ""
	if inWorktree {
		baseDir = how.Dir
	}
	other := func(list ...runplan.Check) bool { // what one stands for is not what the person saw
		if !explained(baseDir, slices.Clone(list)) {
			return false
		}
		if inWorktree {
			return true
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if !ss.checks.asks {
			ss.checks.asks = true
			ss.checks.last = map[string]CheckResult{} // they were for the script of before
			_ = explained(baseDir, ss.checks.list)    // so that the person sees what it is now
			s.changed()
		}
		return true
	}
	if asks || other(list...) {
		return errOther
	}
	fixes := func(c runplan.Check) bool { return repairsItself.MatchString(c.Command + " " + c.Means) }
	if how.Before {
		list = slices.DeleteFunc(list, fixes)
	}
	atOnce := 2
	if slices.ContainsFunc(list, fixes) {
		atOnce = 1 // the others would look at files that are being written
	}
	var changed atomic.Bool
	one := func(c runplan.Check) {
		if how.Calm != nil && how.Calm.Err() != nil || changed.Load() {
			return
		}
		if other(c) { // another agent, or an earlier check, wrote it while the others ran
			changed.Store(true)
			return
		}
		a := agent.Check{Name: c.Name, Command: c.Command, Dir: c.Dir, Status: agent.CheckRuns}
		if !inWorktree {
			s.noteCheck(ss, a)
		}
		tell(a)
		began := time.Now()
		out, err := runCheck(ctx, filepath.Join(baseDir, filepath.FromSlash(c.Dir)), c.Command)
		a.Output, a.Ms = out, time.Since(began).Milliseconds()
		var code *exec.ExitError
		switch {
		case ctx.Err() != nil:
			a.Status, a.Output = agent.CheckStopped, ""
		case err == nil:
			a.Status = agent.CheckPassed
		case errors.Is(err, errSlow):
			a.Status = agent.CheckStopped
			a.Output = strings.TrimSpace(out + "\n" + "weft stopped it: it did not end within " + strconv.Itoa(int(checkTakes.Minutes())) + " minutes.")
		case errors.As(err, &code):
			a.Status = agent.CheckFailed
		default:
			a.Status, a.Output = agent.CheckStopped, "It could not start: "+err.Error()
		}
		tell(a)
		if !inWorktree {
			s.noteCheck(ss, a)
		}
	}
	var all sync.WaitGroup
	next := make(chan runplan.Check)
	for range atOnce {
		all.Go(func() {
			for c := range next {
				one(c)
			}
		})
	}
	for _, c := range list {
		if ctx.Err() == nil && (how.Calm == nil || how.Calm.Err() == nil) {
			next <- c
		}
	}
	close(next)
	all.Wait()
	if changed.Load() {
		return errOther
	}
	if !inWorktree && !how.Before && (len(how.Names) == 0 || slices.Contains(how.Names, agent.CheckPages)) && !how.Since.IsZero() && ctx.Err() == nil {
		s.checkPages(ctx, ss, how, tell)
	}
	return ctx.Err()
}

// oldChecks forgets how the checks went, as they looked at files that are now taken back.
func (s *Server) oldChecks(m *agent.Manager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil && s.session.threads == m && len(s.session.checks.last) > 0 {
		s.session.checks.last = map[string]CheckResult{}
		s.changed()
	}
}

// noteCheck keeps how a check went, if the person still has it.
func (s *Server) noteCheck(ss *session, a agent.Check) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != ss {
		return
	}
	for _, c := range ss.checks.list {
		if c.Command == a.Command && c.Dir == a.Dir {
			ss.checks.last[c.ID] = CheckResult{Status: a.Status, Output: a.Output, Ms: a.Ms}
			s.changed()
			return
		}
	}
}

// checkPages looks for errors that the pages of the app have only since the agent's last change.
func (s *Server) checkPages(ctx context.Context, ss *session, how agent.CheckRun, tell func(agent.Check)) {
	s.mu.Lock()
	app := s.app
	s.mu.Unlock()
	if app == "" {
		return
	}
	c := agent.Check{Name: agent.CheckPages, Status: agent.CheckRuns, Fresh: true}
	tell(c)
	began := time.Now()
	var is struct {
		Pages  int `json:"pages"`
		Errors []struct {
			Page  string   `json:"page"`
			Lines []string `json:"lines"`
		} `json:"errors"`
	}
	in := map[string]int64{"began": how.Began.UnixMilli(), "since": how.Since.UnixMilli()}
	if s.askWindow(ctx, ss, "", "weft", "errors", in, &is, nil) != nil || is.Pages == 0 {
		c.Status = "" // there is nobody who could look
		tell(c)
		return
	}
	c.Status, c.Ms = agent.CheckPassed, time.Since(began).Milliseconds()
	var b strings.Builder
	for _, p := range is.Errors {
		fmt.Fprintf(&b, "%s\n", p.Page)
		for _, l := range p.Lines {
			fmt.Fprintf(&b, "  %s\n", l)
		}
	}
	if b.Len() > 0 {
		c.Status, c.Output = agent.CheckFailed, strings.TrimSpace(b.String())
	}
	tell(c)
}

var errSlow = errors.New("it did not end")

// runCheck runs a command to its end, with nothing to type into, and gives what it printed.
func runCheck(ctx context.Context, dir, command string) (string, error) {
	name, args := "/bin/sh", []string{"-c", command}
	if runtime.GOOS == "windows" {
		name, args = "cmd.exe", []string{"/d", "/c", command}
	}
	// CI: tools then don't wait for keys or watch files.
	env := append(slices.Clone(term.Env()), "CI=1", "NO_COLOR=1")
	bin, err := term.Find(name, env)
	if err != nil {
		return "", err
	}
	out := &ends{most: keptOfCheck / 2}
	cmd := exec.Command(bin, args...)
	if runtime.GOOS == "windows" {
		term.Quote(cmd, bin, command)
	}
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = dir, env, out, out, time.Second
	group, err := term.StartGroup(cmd)
	if err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	late := time.NewTimer(checkTakes)
	defer late.Stop()
	var why error
	select {
	case err = <-done:
	case <-ctx.Done():
		why = ctx.Err()
	case <-late.C:
		why = errSlow
	}
	if why != nil {
		group.Ask()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			group.Kill()
			<-done
		}
		err = why
	}
	group.Kill() // what it left behind
	group.Close()
	if errors.Is(err, exec.ErrWaitDelay) { // it ended well, and something that it started did not
		err = nil
	}
	return strings.TrimSpace(term.Plain(out.bytes())), err
}

// ends keeps the start and the end of what is written.
type ends struct {
	mu         sync.Mutex
	most       int
	head, tail []byte
	cut        bool
}

func (e *ends) Write(b []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := len(b)
	fits := min(n, e.most-len(e.head))
	e.head = append(e.head, b[:fits]...)
	e.tail = append(e.tail, b[fits:]...)
	if len(e.tail) > 2*e.most {
		e.tail, e.cut = append([]byte(nil), e.tail[len(e.tail)-e.most:]...), true
	}
	return n, nil
}

func (e *ends) bytes() []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	between := ""
	if e.cut {
		between = "\n… the middle is left out …\n"
	}
	return slices.Concat(e.head, []byte(between), e.tail)
}
