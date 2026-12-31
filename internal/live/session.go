package live

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/term"
)

const (
	keepOutput = 256 << 10 // of each process, for a window that opens later
	answerWait = 2 * time.Minute
)

// A session is the open project with what runs for it. Fields are guarded by Server.mu.
type session struct {
	ctx       context.Context
	stop      context.CancelFunc
	canvas    json.RawMessage // guarded by Server.mu
	project        store.Project
	plan           runplan.Plan
	changedScripts []string
	approved       bool
	trusted   bool // git may run here; guarded by Server.mu
	routes    []string
	sources   map[string]string // the file of each route
	procs     []*proc
	threads   *agent.Manager
	code      code
	git       git
	list      listing
	revs      revCache
	book      *history.Book
	checks    checks
	planned   schedules
	designs   []string           // cached .weft design files; guarded by Server.mu
	designsAt time.Time          // when designs was last walked; guarded by Server.mu
	unsearch  context.CancelFunc // gives up the search that runs; guarded by Server.mu
	written   int64              // what weft last did to several files or a picture, to take it back; code.mu guards it

	staticSync staticSyncer // mirrors JVM static assets; guarded by its own mutex
}

// Status of a process.
const (
	waiting = "waiting"
	setup   = "setup" // installing
	running = "running"
	ended   = "ended"
)

type proc struct {
	runplan.Process
	Status  string `json:"status"`
	Ready   bool   `json:"ready,omitempty"`
	Stage   string `json:"stage,omitempty"`
	Code    int    `json:"code"`
	Address string `json:"address"`
	Problem string `json:"problem,omitempty"`
	Quiet   bool   `json:"quiet,omitempty"` // need not be shown yet

	Own bool `json:"own,omitempty"` // a terminal that the person opened

	By string `json:"by,omitempty"` // the agent that opened it, by its name

	by      string // and its thread; only that one can type in it and read it
	extra   bool   // not from the plan: an agent's sign-in, git, or the person's own
	run     int    // counts starts; events of an earlier start are ignored
	stopped bool
	halt    func()
	said    string   // the address that an app in a container prints: the one inside of it
	boxes   []string // the containers it started
	past    []byte
	flow    *flow
	printed int // how much in all
	term    *term.Term
}

// State is what the interface shows.
type State struct {
	Launch    string            `json:"launch"`
	Rev       int               `json:"rev"` // grows; an answer and the socket can overtake each other
	Mended    string            `json:"mended"`
	App       string            `json:"app"` // origin of the running app, or ""
	Projects  []store.Project   `json:"projects"`
	Project   *store.Project    `json:"project"`
	Approved       bool              `json:"approved"`
	ChangedScripts []string          `json:"changedScripts,omitempty"`
	Plan           []runplan.Process `json:"plan"`
	Processes []proc            `json:"processes"`
	Checks    *ChecksState      `json:"checks"`
	Schedules []Schedule        `json:"schedules"`
	Routes    []string          `json:"routes"`
	Sources   map[string]string `json:"sources"`          // the project's file that each route is written in
	Canvas    json.RawMessage   `json:"canvas,omitempty"` // how the person left the canvas
}

func (s *Server) state(r *http.Request) (any, error) { return s.current(r.Context()) }

func (s *Server) current(ctx context.Context) (State, error) {
	list, err := s.cfg.Store.Projects(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.running()
	st.Projects = list
	return st, err
}

// running is the state without the list of projects. s.mu is held.
func (s *Server) running() State {
	s.rev++
	st := State{Launch: s.launch, Mended: s.cfg.Mended, Rev: s.rev, App: s.app, Plan: []runplan.Process{}, Processes: []proc{}, Schedules: []Schedule{}, Routes: []string{}, Sources: map[string]string{}}
	if ss := s.session; ss != nil {
		p := ss.project
		st.Project, st.Approved = &p, ss.approved
		if len(ss.changedScripts) > 0 {
			st.ChangedScripts = append([]string(nil), ss.changedScripts...)
		}
		st.Canvas = ss.canvas
		st.Checks = ss.checks.state()
		for _, x := range ss.planned.list {
			if next, ok := x.after(s.now()); x.On && ok {
				x.Next = next.UnixMilli()
			}
			st.Schedules = append(st.Schedules, x)
		}
		st.Plan = append(st.Plan, ss.plan.Processes...)
		st.Routes = append(st.Routes, ss.routes...)
		maps.Copy(st.Sources, ss.sources)
		for _, p := range ss.procs {
			st.Processes = append(st.Processes, proc{Process: p.Process, Status: p.Status, Ready: p.Ready, Stage: p.Stage, Code: p.Code, Address: p.Address, Problem: p.Problem, Quiet: p.Quiet, Own: p.Own, By: p.By})
		}
	}
	return st
}

// openProject shows a project, and runs it if the person approved exactly this before.
func (s *Server) openProject(r *http.Request) (any, error) {
	var in struct {
		Folder string `json:"folder"`
		Sure   bool   `json:"sure"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	return s.openProjectFolder(r.Context(), in.Folder, in.Sure)
}

func (s *Server) openProjectFolder(ctx context.Context, folder string, sure bool) (State, error) {
	if info, err := os.Stat(folder); folder == "" || err != nil || !info.IsDir() {
		return State{}, httpError{http.StatusBadRequest, "There is no folder at that place."}
	}
	if why := wide(folder, s.cfg.State); why != "" {
		key := "wide:" + real(folder)
		if sure {
			if err := s.cfg.Store.SetSetting(ctx, key, "yes"); err != nil {
				return State{}, err
			}
		} else if _, ok, err := s.cfg.Store.Setting(ctx, key); err != nil {
			return State{}, err
		} else if !ok {
			return State{}, httpError{http.StatusPreconditionRequired, why + " Agents could change all of it, and weft would keep copies of it, which can take long and need a lot of room. A folder with one project is safer."}
		}
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	project, err := s.cfg.Store.OpenProject(ctx, folder)
	if err != nil {
		return State{}, err
	}
	s.closeSession()
	sctx, scancel := context.WithCancel(context.Background())
	ss := &session{ctx: sctx, stop: scancel, project: project, book: history.Open(s.cfg.Store, project.ID, project.Folder, filepath.Join(s.cfg.State, "history", strconv.FormatInt(project.ID, 10)))}
	if ss.plan, err = runplan.Detect(project.Folder); err != nil {
		return State{}, httpError{http.StatusBadRequest, "That folder can't be read."}
	}
	left, _, err := s.cfg.Store.Setting(ctx, canvasKey(project.ID))
	if err != nil {
		return State{}, err
	}
	if json.Valid([]byte(left)) {
		ss.canvas = json.RawMessage(left)
	}
	saved, err := s.cfg.Store.ApprovedRunPlan(ctx, project.ID)
	if err != nil {
		return State{}, err
	}
	trusted, _, err := s.cfg.Store.Setting(ctx, trustKey(project.ID))
	if err != nil {
		return State{}, err
	}
	ss.trusted = saved != "" || trusted != ""
	var approved runplan.Plan
	if saved != "" && json.Unmarshal([]byte(saved), &approved) == nil && len(approved.Processes) > 0 {
		now := refresh(project.Folder, approved, ss.plan)
		ss.approved = approved.Covers(now)
		if !ss.approved {
			ss.changedScripts = approved.ChangedScripts(now)
		}
		ss.plan = now
	}
	if err := s.readChecks(ctx, ss); err != nil {
		return State{}, err
	}
	if err := s.readSchedules(ctx, ss); err != nil {
		return State{}, err
	}
	ss.threads, err = agent.Open(ctx, agent.Options{
		Dir: project.Folder, UndoGit: filepath.Join(s.cfg.State, "undo", strconv.FormatInt(project.ID, 10)), Project: project.ID,
		Store: s.cfg.Store, Book: ss.book, Agents: s.agents, Send: s.tell, Terminal: s.showTerminal(ss),
		Control: &agent.Control{Address: strings.Replace(s.cfg.Origin, "localhost", "127.0.0.1", 1) + handsPath, Program: []string{s.cfg.Program, "tools"}, Known: s.knownTool, Takes: s.toolTakes},
		Behind: func(dir, command string) string {
			p := runplan.Process{Dir: dir, Command: command}
			runplan.Explain(project.Folder, &p)
			return p.Means
		},
		Checks:          s.checker(ss),
		OnWrite:         s.syncWrittenAsset(ss),
		Worktrees:       s.worktrees(ss),
		IncludeEnvFiles: s.includeEnvFiles,
	})
	if err != nil {
		return State{}, err
	}
	s.sweepWorktrees(ctx, ss)
	s.mu.Lock()
	s.session = ss
	s.mu.Unlock()
	s.watch(ss)
	if ss.approved {
		s.startAll(ss)
	}
	return s.current(ctx)
}

// refresh brings an approved plan up to date with the project: what its commands stand for, and what is missing.
func refresh(folder string, approved, found runplan.Plan) runplan.Plan {
	now := runplan.Plan{Processes: append([]runplan.Process(nil), approved.Processes...)}
	for i := range now.Processes {
		p := &now.Processes[i]
		runplan.Explain(folder, p)
		p.Setup = ""
		for _, f := range found.Processes {
			if f.Dir == p.Dir && f.FoundIn == p.FoundIn && f.FoundIn != "" {
				p.Setup = f.Setup
			}
		}
	}
	now.Scripts = runplan.ScriptHashes(folder, now)
	return now
}

// lookAtRun makes of what an agent proposes what the person can read. Nothing of it is kept or runs.
func (s *Server) lookAtRun(r *http.Request, ss *session) (any, error) {
	var in struct {
		Processes []runplan.Process `json:"processes"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	out := []runplan.Process{}
	for _, p := range in.Processes {
		p = runplan.Process{Name: strings.TrimSpace(p.Name), Command: strings.TrimSpace(p.Command), Dir: cleanDir(p.Dir), Pages: p.Pages}
		if unseen.MatchString(p.Name + p.Command + p.Dir) {
			return nil, httpError{http.StatusBadRequest, "A command that your agent proposes holds characters that can't be seen, so weft does not take it."}
		}
		runplan.Explain(ss.project.Folder, &p)
		out = append(out, p)
	}
	return map[string]any{"processes": out}, nil
}

// run saves the plan as the person approved it, changes included, and starts it.
func (s *Server) run(r *http.Request) (any, error) {
	var in struct {
		Project   int64 `json:"project"`
		Processes []struct {
			runplan.Process
			Typed bool `json:"typed"` // by the person, so they know what it is
		} `json:"processes"`
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	s.mu.Lock()
	ss := s.session
	s.mu.Unlock()
	if ss == nil || ss.project.ID != in.Project {
		return nil, httpError{http.StatusConflict, "Another project is open now."}
	}
	if len(in.Processes) == 0 || len(in.Processes) > 20 {
		return nil, httpError{http.StatusBadRequest, "There is no command to run."}
	}
	list := []runplan.Process{}
	for i := range in.Processes {
		p := &in.Processes[i].Process
		p.Name, p.Command = strings.TrimSpace(p.Name), strings.TrimSpace(p.Command)
		p.Dir = strings.Trim(path.Clean("/"+filepath.ToSlash(p.Dir)), "/")
		if p.Command == "" && !p.Static {
			return nil, httpError{http.StatusBadRequest, "One of the commands is empty."}
		}
		if p.Name == "" {
			p.Name = "Command"
		}
		if strings.ContainsAny(p.Command+p.Setup, "\r\n\x00") {
			return nil, httpError{http.StatusBadRequest, "A command has to fit on one line."}
		}
		seen := p.Means
		runplan.Explain(ss.project.Folder, p)
		if p.Means != seen && !(seen == "" && in.Processes[i].Typed) {
			return nil, httpError{http.StatusConflict, "This runs something else than you were shown. Look at it again."}
		}
		list = append(list, *p)
	}
	plan := runplan.Plan{Processes: runplan.Number(list)}
	plan.Scripts = runplan.ScriptHashes(ss.project.Folder, plan)
	text, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	if err := s.cfg.Store.ApproveRunPlan(r.Context(), ss.project.ID, string(text)); err != nil {
		return nil, err
	}
	s.stopAll(ss, false)
	s.mu.Lock()
	ss.plan, ss.changedScripts, ss.approved, ss.trusted = plan, nil, true, true
	s.mu.Unlock()
	s.setApp("") // what is on the canvas came from the commands of before
	s.startAll(ss)
	return s.current(r.Context())
}

func (s *Server) named(r *http.Request) (*session, []*proc, error) {
	var in struct {
		ID string `json:"id"` // "" for all
	}
	if err := readJSON(r, &in); err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil || !s.session.approved {
		return nil, nil, httpError{http.StatusConflict, "Nothing runs yet."}
	}
	var list []*proc
	for _, p := range s.session.procs {
		if !p.Own && (in.ID == "" || p.ID == in.ID) {
			list = append(list, p)
		}
	}
	return s.session, list, nil
}

func (s *Server) restart(r *http.Request) (any, error) {
	s.opening.Lock()
	defer s.opening.Unlock()
	ss, list, err := s.named(r)
	if err != nil {
		return nil, err
	}
	s.end(list)
	for _, p := range list {
		if !p.extra {
			s.start(ss, p)
		}
	}
	return s.current(r.Context())
}

func (s *Server) stop(r *http.Request) (any, error) {
	s.opening.Lock()
	defer s.opening.Unlock()
	_, list, err := s.named(r)
	if err != nil {
		return nil, err
	}
	s.end(list)
	return s.current(r.Context())
}

// Close stops everything that runs.
func (s *Server) Close() {
	s.closeExternalMCP()
	if s.remote != nil {
		s.remote.Close()
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	s.closeSession()
}

func (s *Server) closeSession() {
	s.mu.Lock()
	ss := s.session
	s.session = nil
	s.mu.Unlock()
	if ss != nil {
		if ss.stop != nil {
			ss.stop()
		}
		ss.planned.stop()
		// At the same time: when the computer shuts down there is not much of it.
		var both sync.WaitGroup
		both.Go(func() { s.stopAll(ss, true) })
		both.Go(ss.threads.Close)
		both.Wait()
		go ss.code.forget()
	}
	s.setApp("")
}

// stopAll ends what runs. The person's own terminals only go with the project.
func (s *Server) stopAll(ss *session, own bool) {
	s.mu.Lock()
	list := slices.DeleteFunc(slices.Clone(ss.procs), func(p *proc) bool { return p.Own && !own })
	s.mu.Unlock()
	s.end(list)
}

// end stops processes at the same time and waits for them.
func (s *Server) end(list []*proc) {
	done := make(chan struct{})
	n := 0
	for _, p := range list {
		s.mu.Lock()
		halt := p.halt
		p.stopped = true
		p.halt = nil
		p.flow.release() // it ends at once, also if the window is far behind
		s.mu.Unlock()
		if halt != nil {
			n++
			go func() { halt(); done <- struct{}{} }()
		}
	}
	for range n {
		<-done
	}
}

func (s *Server) startAll(ss *session) {
	s.mu.Lock()
	mine := slices.DeleteFunc(slices.Clone(ss.procs), func(p *proc) bool { return !p.Own })
	ss.procs = nil
	ss.routes, ss.sources = nil, map[string]string{}
	for _, p := range ss.plan.Processes {
		ss.procs = append(ss.procs, &proc{Process: p})
		if p.Pages {
			list, files := runplan.Sources(ss.project.Folder, p)
			ss.routes = append(ss.routes, list...)
			maps.Copy(ss.sources, files)
		}
	}
	list := slices.Clone(ss.procs)
	ss.procs = append(ss.procs, mine...)
	s.mu.Unlock()
	for _, p := range list {
		s.start(ss, p)
	}
}

func (s *Server) start(ss *session, p *proc) {
	s.mu.Lock()
	p.run++
	run := p.run
	p.stopped, p.Status, p.Ready, p.Stage, p.Code, p.Address, p.Problem, p.said, p.boxes, p.past, p.term = false, waiting, false, "Starting", 0, "", "", "", nil, nil, nil
	p.flow, p.printed = nil, 0
	s.send(message{Type: "clear", ID: p.ID})
	s.mu.Unlock()
	switch {
	case p.Static:
		s.serveFolder(ss, p, run)
	case p.Setup != "":
		s.exec(ss, p, run, p.Setup, setup, func(code int) {
			if code == 0 {
				s.exec(ss, p, run, p.Command, running, nil)
			}
		})
	default:
		s.exec(ss, p, run, p.Command, running, nil)
	}
}

// exec runs one command of a process. next is told when it ended by itself.
func (s *Server) exec(ss *session, p *proc, run int, command, status string, next func(code int)) {
	env := term.Env() // the first time this asks the person's shell, which can take a moment
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.run != run || p.stopped {
		return
	}
	s.output(p, []byte("\x1b[1m$ "+command+"\x1b[0m\r\n"))
	looking := status == running
	tool := ""
	if looking {
		tool = boxes(ss.project.Folder, p)
	}
	var tail []byte
	t, err := term.Start(command, filepath.Join(ss.project.Folder, filepath.FromSlash(p.Dir)), env, term.Events{
		Output: func(b []byte) {
			defer s.slow(p)
			s.mu.Lock()
			defer s.mu.Unlock()
			if p.run != run {
				return
			}
			s.output(p, b)
			if !looking {
				return
			}
			tail = append(tail, b...)
			if st := detectStage(tail); st != "" && st != p.Stage && !p.Ready {
				p.Stage = st
				s.changed()
			}
			// An address at the very end may still be coming.
			if a := term.Address(tail[:lastBreak(tail)]); a != "" {
				if origin, err := AppOrigin(a); err == nil {
					looking = false
					if tool != "" {
						p.said = origin
						return
					}
					p.Address, p.Problem, p.Stage = origin, "", "Waiting for HTTP"
					s.changed()
					go s.whenAnswering(p, run, origin)
				}
			}
			// Some go on without their port, and wait for a change of the code. Others look for another port and then say it.
			if port, ok := term.PortTaken(tail); ok && looking && p.Problem == "" {
				p.Problem = portTaken(port)
				s.changed()
			}
			if len(tail) > 8<<10 {
				tail = append([]byte(nil), tail[len(tail)-4<<10:]...)
			}
		},
		Exit: func(code int) {
			s.mu.Lock()
			if p.run != run {
				s.mu.Unlock()
				return
			}
			if p.stopped {
				code, p.Problem = 0, "" // the person ended it, whatever it says about that
			}
			p.Status, p.Ready, p.Stage, p.Code, p.halt, p.term = ended, false, "", code, nil, nil
			if port, ok := term.PortTaken(p.past); ok && code != 0 {
				p.Problem = portTaken(port)
			}
			if tool != "" && code != 0 && noDocker.Match(p.past) {
				p.Problem = "Docker is not running on this computer. Start it, then start this again."
			}
			again := next != nil && !p.stopped
			s.changed()
			s.mu.Unlock()
			if again {
				next(code)
			}
		},
	})
	if err != nil {
		p.Status, p.Ready, p.Stage, p.Code, p.Problem = ended, false, "", -1, "The command could not start: "+err.Error()
		s.output(p, []byte(p.Problem+"\r\n"))
	} else {
		p.Status, p.term, p.halt = status, t, t.Stop
		if status == setup {
			p.Stage = "Installing dependencies"
		} else if p.Stage == "" {
			p.Stage = "Starting"
		}
		if status == running && isJVMProcess(p) {
			go s.watchStaticResources(ss, p, run)
		}
		if tool != "" {
			began := time.Now()
			p.halt = func() { s.endBoxes(ss, p, t, tool, began) }
			go s.findBoxes(ss, p, run, tool)
		}
	}
	s.changed()
}

func detectStage(tail []byte) string {
	low := strings.ToLower(term.Plain(tail[max(0, len(tail)-2048):]))
	switch {
	case strings.Contains(low, "started ") && strings.Contains(low, " in ") && strings.Contains(low, "seconds"):
		return "Starting server"
	case strings.Contains(low, "tomcat initialized") || strings.Contains(low, "netty") || strings.Contains(low, "jetty"):
		return "Starting server"
	case strings.Contains(low, "starting ") && (strings.Contains(low, "application") || strings.Contains(low, "tomcat") || strings.Contains(low, "spring")):
		return "Starting Spring Boot"
	case strings.Contains(low, "compiling") || strings.Contains(low, "maven-compiler") || strings.Contains(low, "compilejava") || strings.Contains(low, "building ") || strings.Contains(low, "bundling"):
		return "Compiling"
	case strings.Contains(low, "downloading") || strings.Contains(low, "resolving"):
		return "Installing dependencies"
	}
	return ""
}

// watchStaticResources keeps Maven/Gradle classpath static resources in sync while a JVM server runs so static
// CSS/HTML/JS edits take effect immediately without a full JVM restart.
func (s *Server) watchStaticResources(ss *session, p *proc, run int) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		alive := s.session == ss && p.run == run && !p.stopped && p.Status != ended
		dir := p.Dir
		folder := ss.project.Folder
		s.mu.Unlock()
		if !alive {
			return
		}
		ss.staticSync.syncTree(folder, dir)
	}
}

// syncWrittenAsset returns an agent write hook that immediately mirrors changed static resources
// while static sync is active for the session.
func (s *Server) syncWrittenAsset(ss *session) func(rel string) {
	return func(rel string) {
		s.mu.Lock()
		active := s.staticSyncActive(ss)
		folder := ss.project.Folder
		s.mu.Unlock()
		if !active {
			return
		}
		if _, err := ss.staticSync.syncAsset(folder, rel); err != nil {
			log.Printf("[weft] static sync %s: %v", rel, err)
		}
	}
}

func portTaken(port string) string {
	return "Another program already uses " + port + ". End that one and start again, or type its address above the canvas to work with what runs there."
}

func lastBreak(b []byte) int {
	for i := len(b); i > 0; i-- {
		if c := b[i-1]; c <= ' ' && c != 0x1b {
			return i
		}
	}
	return 0
}

// whenAnswering puts the app on the canvas as soon as its HTTP server actually answers requests.
func (s *Server) whenAnswering(p *proc, run int, origin string) {
	u, err := url.Parse(origin)
	if err != nil {
		return
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	client := &http.Client{
		Timeout: 1200 * time.Millisecond,
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, // loopback dev server only
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	tcpNonHTTP := 0
	tcpTimeouts := 0
	for end := time.Now().Add(answerWait); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		s.mu.Lock()
		over := p.run != run || p.stopped || p.Status == ended
		s.mu.Unlock()
		if over {
			return
		}
		if p.Pages {
			req, reqErr := http.NewRequest(http.MethodGet, origin+"/", nil)
			if reqErr != nil {
				return
			}
			res, err := client.Do(req)
			if err != nil {
				var ne net.Error
				isTimeout := errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
				// Only fall back to TCP readiness quickly for non-HTTP responses (e.g. EOF/malformed).
				// Timeouts usually mean an HTTP server is still booting, so keep waiting longer for real HTTP.
				if c, derr := net.DialTimeout("tcp", net.JoinHostPort("localhost", port), 200*time.Millisecond); derr == nil {
					_ = c.Close()
					if isTimeout {
						tcpTimeouts++
						if tcpTimeouts < 5 {
							continue
						}
					} else {
						tcpNonHTTP++
						if tcpNonHTTP < 2 {
							continue
						}
					}
				} else {
					tcpNonHTTP = 0
					tcpTimeouts = 0
					continue
				}
			} else {
				_ = res.Body.Close()
			}
		} else {
			c, err := net.DialTimeout("tcp", net.JoinHostPort("localhost", port), time.Second)
			if err != nil {
				continue
			}
			_ = c.Close()
		}
		s.mu.Lock()
		if p.run != run || p.stopped || p.Status == ended {
			s.mu.Unlock()
			return
		}
		p.Ready = true
		p.Stage = "Ready on :" + port
		if p.Pages && origin != s.cfg.Origin && s.session != nil && s.app != origin {
			s.app = origin
			s.cfg.AppChanged(origin)
		}
		s.changed()
		s.mu.Unlock()
		return
	}
}

// serveFolder shows a project that is only files.
func (s *Server) serveFolder(ss *session, p *proc, run int) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	var root *os.Root
	if err == nil {
		// A root can't be left, also not through links.
		if root, err = os.OpenRoot(filepath.Join(ss.project.Folder, filepath.FromSlash(p.Dir))); err != nil {
			_ = ln.Close()
		}
	}
	s.mu.Lock()
	if err != nil {
		p.Status, p.Code, p.Problem = ended, -1, "The folder could not be shown: "+err.Error()
		s.output(p, []byte(p.Problem+"\r\n"))
		s.changed()
		s.mu.Unlock()
		return
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	origin := "http://localhost:" + port
	files := http.FileServerFS(root.FS())
	srv := &http.Server{ReadHeaderTimeout: 30 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only by this name, so that another site can't point its own name here. Hidden files and symlinks stay blocked.
		if r.Host != "localhost:"+port || strings.Contains(r.URL.Path, "/.") || strings.Contains(r.URL.Path, "\\") {
			http.NotFound(w, r)
			return
		}
		if !serveFolderAllowed(root, strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		files.ServeHTTP(w, r)
	})}
	p.Status, p.Address = running, origin
	p.halt = func() {
		_ = srv.Close()
		_ = root.Close()
		s.mu.Lock()
		if p.run == run {
			p.Status, p.Ready = ended, false
			s.changed()
		}
		s.mu.Unlock()
	}
	s.output(p, []byte("weft shows this folder at "+origin+"\r\n"))
	s.mu.Unlock()
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[weft] site: %v", err)
		}
	}()
	go s.whenAnswering(p, run, origin)
}

// output keeps and sends what a process printed. s.mu is held.
func (s *Server) output(p *proc, b []byte) {
	p.past = append(p.past, b...)
	p.printed += len(b)
	if len(p.past) > keepOutput+keepOutput/4 {
		copy(p.past, p.past[len(p.past)-keepOutput:])
		p.past = p.past[:keepOutput]
	}
	s.flowOut(p, b)
}

// serveFolderAllowed reports whether serving name from root would traverse or
// return a symlink (including index.html when serving a directory).
func serveFolderAllowed(root *os.Root, name string) bool {
	if name == "" {
		if info, err := root.Lstat("index.html"); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return false
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		return true
	}
	cur := ""
	for _, part := range strings.Split(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return false
		}
		if cur == "" {
			cur = part
		} else {
			cur += "/" + part
		}
		info, err := root.Lstat(filepath.FromSlash(cur))
		if errors.Is(err, fs.ErrNotExist) {
			return true
		}
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return false
		}
		if cur == name && info.IsDir() {
			if idx, err := root.Lstat(filepath.FromSlash(cur + "/index.html")); err == nil && idx.Mode()&fs.ModeSymlink != 0 {
				return false
			} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return false
			}
		}
	}
	return true
}
