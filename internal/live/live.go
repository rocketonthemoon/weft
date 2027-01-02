// Package live serves weft's interface for a running project, and the routes that it uses.
//
// The project's own pages run next to that interface in the same window. They are other people's code, so every
// request here must prove that it comes from weft: it carries the secret that the desktop shell made for this
// launch, which no page can read, and it comes from weft's own origin.
package live

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/gitcli"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/remote"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
)

// SecretHeader carries the launch secret. The shell adds it to the requests of weft's own page.
const SecretHeader = "X-Weft-Secret"

const maxBody = 1 << 20

// Config is what a Server needs.
type Config struct {
	Origin  string // weft's own origin, such as http://localhost:41234
	Secret  string
	Store   *store.Store
	State   string // folder for what does not belong into the store
	Program string // this program, which agents may start to reach weft's tools
	Mended  string // what happened to a damaged state file, for the person
	UI      fs.FS
	Web     string // the service that searches the web; "" for the usual one
	// AppChanged is told the origin of the project's app, or "" for none. The shell lets only that one in.
	AppChanged func(origin string)
}

// Server answers weft's interface.
type Server struct {
	cfg Config
	mux *http.ServeMux

	mu      sync.Mutex
	launch  string // tells the window that this is another core than before
	app     string
	session *session
	rev     int
	windows map[*window]struct{}
	errands map[string]*errand
	icons   *siteIcons
	silent  time.Duration // after that a terminal says nothing more, if nobody can tell whether its command is over

	agents   *agent.Agents
	registry *agent.Registry
	remote   *remote.Manager

	hands    []*hand // what agents can do in weft
	group    string  // of the tools that are being added
	groupMu  sync.Mutex
	webMu    sync.Mutex
	webFound map[string][]string // by thread: addresses that its searches gave
	webRead  map[string]lastRead // what each thread read last
	jobs     jobs
	now      func() time.Time

	opening  sync.Mutex // one project opens, runs or stops at a time
	choosing sync.Mutex // one choice of the checks at a time
}

// New makes a Server.
func New(cfg Config) (*Server, error) {
	if len(cfg.Secret) < 32 {
		return nil, errors.New("the launch secret is missing or too short")
	}
	if cfg.AppChanged == nil {
		cfg.AppChanged = func(string) {}
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), launch: rand.Text(), windows: map[*window]struct{}{}, errands: map[string]*errand{}, now: time.Now, silent: 800 * time.Millisecond, icons: newSiteIcons()}
	s.mux.Handle("GET /", http.FileServerFS(cfg.UI))
	s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, cfg.UI, "live.html")
	})
	s.handle("GET /live/state", s.state)
	s.handle("GET /live/alive", func(*http.Request) (any, error) { // the shell asks whether weft hangs
		s.mu.Lock()
		defer s.mu.Unlock()
		return struct{}{}, nil
	})
	s.handle("POST /live/projects", s.openProject)
	s.handle("POST /live/projects/close", s.closeProject)
	s.handle("GET /live/home", s.home)
	s.handle("POST /live/shells", s.openShell)
	s.handle("POST /live/shells/close", s.closeShell)
	s.handle("POST /live/app", s.openApp)
	s.handle("POST /live/run", s.run)
	s.handle("POST /live/run/look", s.withSession(s.lookAtRun))
	s.handle("POST /live/restart", s.restart)
	s.handle("POST /live/stop", s.stop)
	s.agents = &agent.Agents{Store: cfg.Store}
	s.registry = &agent.Registry{URL: agent.RegistryURL, Dir: filepath.Join(cfg.State, "agents"), Agents: s.agents, Client: &http.Client{Timeout: 10 * time.Minute}}
	s.registry.Tidy()
	s.agentRoutes()
	s.groupRoutes()
	s.variationRoutes()
	s.webRoutes()
	s.sourceRoutes()
	s.fileRoutes()
	s.moveRoutes()
	s.gitRoutes()
	s.exportRoutes()
	s.searchRoutes()
	s.imageRoutes()
	s.handedRoute()
	s.iconRoute()
	s.historyRoutes()
	s.checkRoutes()
	s.scheduleRoutes()
	s.canvasRoutes()
	s.prefRoutes()
	if err := s.initRemote(); err != nil {
		return nil, err
	}
	s.remoteRoutes()
	if s.cfg.Web == "" {
		s.cfg.Web = WebSearch
	}
	s.handTools()
	s.mux.HandleFunc("GET /live/ws", s.socket)
	return s, nil
}

// ServeHTTP checks the request, then answers it.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == handsPath {
		s.handRequests(w, r)
		return
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// Ask the browser to keep weft's page in its own process, away from other ports of localhost.
	h.Set("Origin-Agent-Cluster", "?1")
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; font-src 'self' data: blob:; "+
		"frame-src http: https:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
	if !s.fromWeft(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	limit := int64(maxBody)
	if r.URL.Path == "/live/threads/ask" {
		limit = maxAsk
	} else if strings.HasPrefix(r.URL.Path, "/live/export/") {
		limit = maxExport
	} else if r.URL.Path == "/live/image" {
		limit = maxImage
	} else if r.URL.Path == "/live/file/save" || r.URL.Path == "/live/file/compare" {
		limit = 6*maxText + maxBody // JSON writes some characters as six
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	s.mux.ServeHTTP(w, r)
}

func (s *Server) fromWeft(r *http.Request) bool {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(SecretHeader)), []byte(s.cfg.Secret)) != 1 {
		return false
	}
	if "http://"+r.Host != s.cfg.Origin {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && o != s.cfg.Origin {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}

type httpError struct {
	status  int
	message string
}

func (e httpError) Error() string { return e.message }

func (s *Server) handle(pattern string, fn func(r *http.Request) (any, error)) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		status := http.StatusOK
		if err != nil {
			text, known := said(err)
			if !known {
				log.Printf("[weft] %s: %v", pattern, err)
			}
			status = http.StatusInternalServerError
			var he httpError
			if errors.As(err, &he) {
				status = he.status
			} else if known {
				status = http.StatusConflict
			}
			v = map[string]string{"error": text}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	})
}

// said is an error in words for the person. known is false if weft has no better ones than that it does not know.
func said(err error) (text string, known bool) {
	var he httpError
	var no agent.Refused
	var git gitcli.Error
	switch {
	case errors.As(err, &he):
		return he.message, true
	case errors.As(err, &no):
		return string(no), true
	case errors.As(err, &git):
		return string(git), true
	}
	if why := explain(err); why != "" {
		log.Printf("[weft] %v", err)
		return why, true
	}
	return "Something went wrong in weft. The log has the details.", false
}

// explain says what a problem with a file is, "" if weft doesn't know.
func explain(err error) string {
	var other history.Changed
	var file history.Failed
	if errors.Is(err, history.ErrGone) {
		return "That change is not known any more."
	} else if errors.As(err, &other) {
		return other.Error()
	}
	if why := noFolder(err); why != "" {
		return why
	}
	if store.Full(err) {
		return "The disk is full, so weft can't remember this. Make some room and try again."
	} else if store.Damaged(err) {
		return "weft's own data is damaged. Close weft and open it again: it then takes its last good copy. Your files are not affected."
	} else if store.Busy(err) || store.ReadOnly(err) {
		return "weft can't write into its own folder right now. Another program may be using it. Try again."
	}
	why := safe.Explain(err)
	if why != "" && errors.As(err, &file) {
		return file.Path + ": " + why
	}
	return why
}

func readJSON(r *http.Request, v any) error {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); ct != "application/json" {
		return httpError{http.StatusUnsupportedMediaType, "Send JSON."}
	}
	var large *http.MaxBytesError
	if err := json.NewDecoder(r.Body).Decode(v); errors.As(err, &large) {
		return httpError{http.StatusRequestEntityTooLarge, "That is too large for weft."}
	} else if err != nil {
		return httpError{http.StatusBadRequest, "That request could not be read."}
	}
	return nil
}

// openApp puts an app that is already running on the canvas.
func (s *Server) openApp(r *http.Request) (any, error) {
	var in struct {
		Address string `json:"address"`
		Look    bool   `json:"look"` // only whether an app answers there
	}
	if err := readJSON(r, &in); err != nil {
		return nil, err
	}
	origin, err := AppOrigin(in.Address)
	if err != nil {
		return nil, err
	}
	if origin == s.cfg.Origin {
		return nil, httpError{http.StatusBadRequest, "That is weft itself. Give the address of your app."}
	}
	if !listens(r.Context(), origin) {
		return nil, httpError{http.StatusConflict, "Nothing answers at " + strings.TrimPrefix(strings.TrimPrefix(origin, "http://"), "https://") + "."}
	}
	if in.Look {
		return map[string]string{"app": origin}, nil
	}
	s.setApp(origin)
	return s.current(r.Context())
}

// listens tells whether something listens at an origin.
func listens(ctx context.Context, origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	port := u.Port()
	if port == "" {
		port = u.Scheme
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	host := u.Hostname()
	if strings.HasSuffix(host, ".localhost") {
		host = "localhost" // as browsers do
	}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func (s *Server) setApp(origin string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.app != origin {
		s.app = origin
		s.cfg.AppChanged(origin) // first the shell, then the window: the page must be let in when it is asked for
	}
}

// AppOrigin turns an address that an app printed into the origin that weft opens.
//
// weft runs on localhost. An app on the same name counts as the same site, so its sign-in cookies work inside
// weft's window. Many tools print 127.0.0.1 or 0.0.0.0 for the same address, which would count as another site.
func AppOrigin(address string) (string, error) {
	address = strings.TrimSpace(address)
	if address != "" && !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", httpError{http.StatusBadRequest, "That is not a web address. It looks like http://localhost:3000."}
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	switch {
	case host == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified())):
		host = "localhost"
	case strings.HasSuffix(host, ".localhost"):
	default:
		return "", httpError{http.StatusBadRequest, "weft opens apps that run on this computer. That address is somewhere else."}
	}
	if p := u.Port(); p != "" && !(u.Scheme == "http" && p == "80") && !(u.Scheme == "https" && p == "443") {
		host += ":" + p
	}
	return u.Scheme + "://" + host, nil
}
