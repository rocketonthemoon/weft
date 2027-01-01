package live

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"io/fs"
	"os"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/term"
)

const maxAsk = 40 << 20 // a request with pictures

func (s *Server) agentRoutes() {
	s.handle("GET /live/agents", func(r *http.Request) (any, error) { return s.agentList(r.Context()) })
	s.handle("GET /live/agents/registry", func(r *http.Request) (any, error) { return s.registry.Offers(r.Context()) })
	route(s, "/live/agents/save", func(ctx context.Context, in struct {
		Agent  agent.Config      `json:"agent"`
		Values map[string]string `json:"values"`
	}) (any, error) {
		if _, err := s.agents.Save(ctx, in.Agent, in.Values); err != nil {
			return nil, err
		}
		return s.agentList(ctx)
	})
	route(s, "/live/agents/install", func(ctx context.Context, in struct{ Source, ID string }) (any, error) {
		if _, err := s.registry.Install(ctx, in.Source, in.ID); err != nil {
			return nil, err
		}
		return s.agentList(ctx)
	})
	route(s, "/live/agents/remove", func(ctx context.Context, in struct{ ID string }) (any, error) {
		if err := s.agents.Remove(ctx, in.ID); err != nil {
			return nil, err
		}
		return s.agentList(ctx)
	})
	route(s, "/live/agents/default", func(ctx context.Context, in struct{ ID string }) (any, error) {
		if err := s.agents.SetDefault(ctx, in.ID); err != nil {
			return nil, err
		}
		return s.agentList(ctx)
	})
	route(s, "/live/agents/try", func(ctx context.Context, in struct{ ID string }) (any, error) {
		dir, err := os.MkdirTemp("", "weft-try-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		name, err := s.agents.Try(ctx, in.ID, dir)
		return map[string]string{"name": name}, err
	})

	type thread struct {
		Thread string `json:"thread"`
	}
	done := map[string]bool{"ok": true}
	s.handle("GET /live/threads", s.withThreads(func(_ *http.Request, m *agent.Manager) (any, error) { return m.List(), nil }))
	s.handle("GET /live/thread", s.withThreads(func(r *http.Request, m *agent.Manager) (any, error) {
		h, list, err := m.Read(r.Context(), r.URL.Query().Get("id"))
		return map[string]any{"thread": h, "entries": list}, err
	}))
	s.handle("GET /live/review", s.withThreads(func(r *http.Request, m *agent.Manager) (any, error) {
		return m.Review(r.Context(), r.URL.Query().Get("id"))
	}))
	s.handle("GET /live/allowed", s.withThreads(func(r *http.Request, m *agent.Manager) (any, error) {
		return s.cfg.Store.Allowed(r.Context(), m.Project)
	}))
	threads(s, "/live/disallow", func(ctx context.Context, m *agent.Manager, in struct{ Rule string }) (any, error) {
		return done, s.cfg.Store.Disallow(ctx, m.Project, in.Rule)
	})
	threads(s, "/live/threads/new", func(_ context.Context, m *agent.Manager, in struct{ Agent string }) (any, error) {
		return m.New(in.Agent)
	})
	threads(s, "/live/threads/ask", func(_ context.Context, m *agent.Manager, in struct {
		thread
		agent.Request
	}) (any, error) {
		in.From = "" // the window only sends what the person wrote
		return done, m.Ask(in.Thread, in.Request)
	})
	threads(s, "/live/threads/steer", func(_ context.Context, m *agent.Manager, in struct {
		thread
		agent.Request
	}) (any, error) {
		in.From = "" // the window only sends what the person wrote
		steered, err := m.Steer(in.Thread, in.Request)
		return map[string]bool{"ok": true, "steered": steered}, err
	})
	threads(s, "/live/threads/goal", func(_ context.Context, m *agent.Manager, in struct {
		thread
		Do string
	}) (any, error) {
		return done, m.SetGoal(in.Thread, in.Do)
	})
	threads(s, "/live/threads/usage", func(ctx context.Context, m *agent.Manager, in thread) (any, error) {
		told, err := m.Quota(ctx, in.Thread)
		return map[string]bool{"told": told}, err
	})
	threads(s, "/live/threads/stop", func(_ context.Context, m *agent.Manager, in thread) (any, error) { return done, m.Stop(in.Thread) })
	threads(s, "/live/threads/stop-sub", func(_ context.Context, m *agent.Manager, in struct {
		thread
		Sub string
	}) (any, error) {
		return done, m.StopSub(in.Thread, in.Sub)
	})
	s.handle("GET /live/threads/printed", s.withThreads(func(r *http.Request, m *agent.Manager) (any, error) {
		entry, _ := strconv.Atoi(r.URL.Query().Get("entry"))
		text, err := m.Printed(r.URL.Query().Get("id"), entry)
		return map[string]string{"text": text}, err
	}))
	threads(s, "/live/threads/remove", func(ctx context.Context, m *agent.Manager, in thread) (any, error) {
		return done, m.Remove(ctx, in.Thread)
	})
	threads(s, "/live/threads/answer", func(_ context.Context, m *agent.Manager, in struct {
		thread
		Entry   int
		Choice  string
		Instead *agent.Request
		Values  map[string]any `json:"values,omitempty"`
	}) (any, error) {
		if in.Choice == "elicit:accept" {
			return done, m.AnswerElicitation(in.Thread, in.Entry, in.Choice, in.Values)
		}
		return done, m.Answer(in.Thread, in.Entry, in.Choice, in.Instead)
	})
	threads(s, "/live/threads/option", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Option, Value string
	}) (any, error) {
		return done, m.SetOption(ctx, in.Thread, in.Option, in.Value)
	})
	threads(s, "/live/threads/access", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Access string
	}) (any, error) {
		return done, m.SetAccess(ctx, in.Thread, in.Access)
	})
	threads(s, "/live/threads/queue", func(_ context.Context, m *agent.Manager, in struct {
		thread
		Waiting int
		Send    bool
		Steer   bool
	}) (any, error) {
		if in.Steer {
			steered, err := m.SteerQueued(in.Thread, in.Waiting)
			return map[string]bool{"ok": true, "steered": steered}, err
		}
		if in.Send {
			return done, m.SendNow(in.Thread, in.Waiting)
		}
		return m.Take(in.Thread, in.Waiting)
	})
	threads(s, "/live/threads/signin", func(_ context.Context, m *agent.Manager, in struct {
		thread
		Way string
	}) (any, error) {
		return done, m.SignIn(in.Thread, in.Way)
	})
	threads(s, "/live/threads/logout", func(_ context.Context, m *agent.Manager, in thread) (any, error) {
		return done, m.Logout(in.Thread)
	})
	threads(s, "/live/threads/keep", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Path string
	}) (any, error) {
		return done, m.Keep(ctx, in.Thread, in.Path)
	})
	threads(s, "/live/threads/reject", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Path string
	}) (any, error) {
		files, err := m.Reject(ctx, in.Thread, in.Path)
		if err == nil && len(files) >= 0 {
			s.oldChecks(m)
		}
		return left(files, err)
	})
	threads(s, "/live/threads/unreject", func(ctx context.Context, m *agent.Manager, in thread) (any, error) {
		err := m.Unreject(ctx, in.Thread)
		if err == nil {
			s.oldChecks(m)
		}
		return done, err
	})
	threads(s, "/live/threads/undo", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Entry int
	}) (any, error) {
		files, err := m.Undo(ctx, in.Thread, in.Entry)
		if err == nil {
			s.oldChecks(m)
		}
		return left(files, err)
	})
	threads(s, "/live/threads/hunk", func(ctx context.Context, m *agent.Manager, in struct {
		thread
		Path, Rev string
		At        int
		Keep      bool
	}) (any, error) {
		if err := m.Hunk(ctx, in.Thread, in.Path, in.Rev, in.At, in.Keep); err != nil {
			return nil, err
		}
		if !in.Keep {
			s.oldChecks(m)
		}
		return m.Review(context.WithoutCancel(ctx), in.Thread)
	})
	s.handle("GET /live/files", s.withSession(func(r *http.Request, ss *session) (any, error) {
		q := r.URL.Query().Get("q")
		if found := findFiles(s.listed(r.Context(), ss, 30*time.Second), q); len(found) > 0 {
			return found, nil
		}
		return findFiles(s.listed(r.Context(), ss, time.Second), q), nil // it may be new
	}))
	s.handle("GET /live/output", s.withSession(func(r *http.Request, ss *session) (any, error) {
		return s.lastOutputFor(ss, r.URL.Query().Get("id"))
	}))
}

func left(files []string, err error) (any, error) {
	if files == nil {
		files = []string{}
	}
	return map[string]any{"left": files}, err
}

func route[T any](s *Server, path string, fn func(context.Context, T) (any, error)) {
	s.handle("POST "+path, func(r *http.Request) (any, error) {
		var in T
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		return fn(r.Context(), in)
	})
}

func threads[T any](s *Server, path string, fn func(context.Context, *agent.Manager, T) (any, error)) {
	s.handle("POST "+path, s.withThreads(func(r *http.Request, m *agent.Manager) (any, error) {
		var in T
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		return fn(r.Context(), m, in)
	}))
}

// withThreads answers a request about the open project's threads. The window names the project it means, so that a
// late click never reaches another one.
func (s *Server) withThreads(fn func(*http.Request, *agent.Manager) (any, error)) func(*http.Request) (any, error) {
	return s.withSession(func(r *http.Request, ss *session) (any, error) { return fn(r, ss.threads) })
}

func (s *Server) withSession(fn func(*http.Request, *session) (any, error)) func(*http.Request) (any, error) {
	return func(r *http.Request) (any, error) {
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		if ss == nil || strconv.FormatInt(ss.project.ID, 10) != r.URL.Query().Get("project") {
			return nil, httpError{http.StatusConflict, "Another project is open now."}
		}
		return fn(r, ss)
	}
}

func (s *Server) agentList(ctx context.Context) (any, error) {
	list, err := s.agents.List(ctx)
	if err != nil {
		return nil, err
	}
	first, err := s.agents.Default(ctx)
	return map[string]any{"agents": list, "default": first}, err
}

// tell passes on what happens in the threads of a project.
func (s *Server) tell(kind string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.send(message{Type: kind, Value: b})
	s.mu.Unlock()
	// Fan out to remote PWA clients outside s.mu without blocking.
	s.notifyRemote(kind, v)
}

// showTerminal runs a command of an agent where the person can type into it.
func (s *Server) showTerminal(ss *session) func(name, command string, args, env []string, done func(int)) error {
	return func(name, command string, args, env []string, done func(int)) error {
		return s.extra(ss, name, ss.project.Folder, env, nil, func(code int, _ string) { done(code) }, append([]string{command}, args...)...)
	}
}

const quietFor = 1500 * time.Millisecond

// extra runs a command that is not from the plan in a terminal of its own. It goes away when it went well. With
// known it is only shown if it takes long, because then it may ask something, or if it fails in a way that weft does
// not know, and so can't explain itself.
func (s *Server) extra(ss *session, name, dir string, env []string, known func(out string) bool, done func(code int, out string), args ...string) error {
	if len(args) == 0 {
		return agent.Refused("There is no command to run.")
	}
	parts := make([]string, len(args))
	for i, a := range args {
		q, err := quoteArg(a, runtime.GOOS == "windows")
		if err != nil {
			return err
		}
		parts[i] = q
	}
	shown := strings.Join(parts, " ")
	line := shown
	if bin, err := term.Find(args[0], env); err == nil && runtime.GOOS == "windows" { // there a program in the project's folder would come first
		q, err := quoteArg(bin, true)
		if err != nil {
			return err
		}
		parts[0] = q
		line = strings.Join(parts, " ")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != ss {
		return agent.Refused("Another project is open now.")
	}
	p := &proc{Status: running, extra: true, Quiet: known != nil}
	p.ID, p.Name, p.Command = "x"+strconv.FormatInt(time.Now().UnixNano(), 36), name, shown
	p.past = []byte("\x1b[1m$ " + shown + "\x1b[0m\r\n")
	t, err := term.Start(line, dir, env, term.Events{
		Output: func(b []byte) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.output(p, b)
		},
		Exit: func(code int) {
			s.mu.Lock()
			p.Status, p.Code, p.Quiet, p.halt, p.term = ended, code, false, nil, nil
			out := term.Plain(p.past)
			if code == 0 || known != nil && known(out) {
				ss.procs = slices.DeleteFunc(ss.procs, func(x *proc) bool { return x == p })
			}
			s.changed()
			s.mu.Unlock()
			go done(code, out)
		},
	})
	if err != nil {
		return err
	}
	if known != nil {
		time.AfterFunc(quietFor, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if p.Quiet {
				p.Quiet = false
				s.changed()
			}
		})
	}
	p.term, p.halt = t, t.Stop
	ss.procs = append(slices.DeleteFunc(ss.procs, func(x *proc) bool { return x.extra && x.Status == ended }), p)
	s.changed()
	return nil
}

func quote(s string) string {
	if q, err := quoteArg(s, runtime.GOOS == "windows"); err == nil {
		return q
	}
	return ""
}

// quoteArg quotes a single argument for the platform shell. On Windows, cmd.exe
// interprets %, ! (with delayed expansion), CR/LF/NUL, and embedded quotes in
// ways that break out of double-quoted strings, so those are rejected outright.
func quoteArg(s string, windows bool) (string, error) {
	if windows {
		if strings.ContainsAny(s, "\r\n\x00%\"!") {
			return "", agent.Refused("This command holds characters that Windows can't pass safely.")
		}
		if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@=+,\\", r))
		}) {
			return s, nil
		}
		// Double trailing backslashes so CommandLineToArgvW doesn't treat the closing quote as escaped.
		trimmed := strings.TrimRight(s, `\`)
		return `"` + s + strings.Repeat(`\`, len(s)-len(trimmed)) + `"`, nil
	}
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@=+,/", r))
	}) {
		return s, nil
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'", nil
}

// lastOutputFor is the end of what a process printed, for a request to an agent.
func (s *Server) lastOutputFor(ss *session, id string) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ss != nil {
		for _, p := range ss.procs {
			if p.ID == id {
				b := p.past[max(0, len(p.past)-6<<10):]
				return map[string]string{"text": strings.ToValidUTF8(term.Plain(b), "")}, nil
			}
		}
	}
	return nil, httpError{http.StatusNotFound, "That does not run any more."}
}

// projectFiles lists the project's own files: not what git ignores, and no installed packages. git is only asked if the
// person trusts the project, as it runs what the project's settings name.
func (s *Server) projectFiles(ctx context.Context, ss *session) []string {
	names, _ := listFiles(ctx, ss.project.Folder, s.trusts(ss))
	return names
}

// madeIn are the folders of what is made or installed. git would say so, but it is not asked yet.
var madeIn = map[string]bool{"dist": true, "build": true, "out": true, "target": true, "vendor": true, "coverage": true, "venv": true, "__pycache__": true}

// listFiles also says whether these are all: a slow disk or a very large project can take too long.
func listFiles(ctx context.Context, dir string, withGit bool) ([]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var all []string
	cmd := exec.CommandContext(ctx, term.Path("git"), "-c", "safe.bareRepository=explicit", "-c", "core.quotePath=false", "-c", "core.fsmonitor=false", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = dir
	var out []byte
	err := error(errNoHistory)
	if withGit {
		out, err = cmd.Output()
	}
	truncated := false
	if err == nil {
		all = strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	} else {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if len(all) > 50_000 {
				truncated = true
				return fs.SkipAll
			}
			if err != nil {
				return nil
			}
			if d.IsDir() && p != dir && (strings.HasPrefix(d.Name(), ".") || !withGit && madeIn[d.Name()] || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			if rel, err := filepath.Rel(dir, p); err == nil && d.Type().IsRegular() {
				all = append(all, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	return slices.DeleteFunc(all, func(f string) bool { return f == "" }), ctx.Err() == nil && !truncated
}

// listing is the list of files as it was read last. Reading it means looking into every folder.
type listing struct {
	mu      sync.Mutex
	names   []string // never changed, only replaced
	read    time.Time
	reading atomic.Bool
}

// listed is projectFiles that may be a little old. After three seconds it is read again: right away if it is older than
// most, or else while the old one is used.
func (s *Server) listed(ctx context.Context, ss *session, most time.Duration) []string {
	l := &ss.list
	l.mu.Lock()
	defer l.mu.Unlock()
	age := time.Since(l.read)
	if l.names == nil || age > most {
		from := time.Now()
		names, all := listFiles(ctx, ss.project.Folder, s.trusts(ss))
		if !all {
			return names
		}
		l.names, l.read = names, from
	} else if age > 3*time.Second && !l.reading.Swap(true) {
		go func() {
			defer l.reading.Store(false)
			from := time.Now()
			names, all := listFiles(context.Background(), ss.project.Folder, s.trusts(ss))
			l.mu.Lock()
			defer l.mu.Unlock()
			if all && from.After(l.read) {
				l.names, l.read = names, from
			}
		}()
	}
	return l.names
}

// findFiles looks for files of the project by parts of their path, the shortest first.
func findFiles(all []string, q string) []string {
	words := strings.Fields(strings.ToLower(q))
	const most = 30
	type hit struct {
		name  string
		score int
	}
	best := make([]hit, 0, most+1)
next:
	for _, f := range all {
		score := len(f)
		if len(words) > 0 {
			low := strings.ToLower(f)
			for _, w := range words {
				if !strings.Contains(low, w) {
					continue next
				}
			}
			if strings.Contains(low[strings.LastIndexByte(low, '/')+1:], words[len(words)-1]) {
				score -= 1000 // in the name itself
			}
		} else if base := f[strings.LastIndexByte(f, '/')+1:]; base[:min(1, len(base))] == "." || strings.Contains(base, "-lock.") || strings.HasSuffix(base, ".lock") {
			score += 1000 // nobody writes in these
		}
		if len(best) == most && best[most-1].score <= score {
			continue
		}
		at, _ := slices.BinarySearchFunc(best, score, func(h hit, n int) int { return cmp.Or(cmp.Compare(h.score, n), -1) })
		best = slices.Insert(best, at, hit{f, score})
		best = best[:min(len(best), most)]
	}
	out := []string{}
	for _, h := range best {
		out = append(out, h.name)
	}
	return out
}
