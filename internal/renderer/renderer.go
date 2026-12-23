// Package renderer drives a single headless Chrome/Chromium instance over CDP WebSocket
// (no external browser automation daemon) for screenshots, DOM audits, and computed styles.
package renderer

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/rocketonthemoon/weft/internal/audit"
)

const (
	defaultStartTimeout       = 15 * time.Second
	defaultSendTimeout        = 30 * time.Second
	defaultIdleDuration       = 15 * time.Minute
	defaultNativeIdleDuration = 10 * time.Minute
	defaultLowMemoryDelay     = 5 * time.Second
	pagePollAttempts          = 40
	pagePollInterval          = 150 * time.Millisecond
	pageLoadTimeout           = 8 * time.Second
	maxWSMessageBytes         = 64 * 1024 * 1024
)

var reDevToolsListening = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// ConnectionLostError signals that Chrome exited or the CDP WebSocket dropped;
// a queued job receiving this on its first attempt may safely retry on a fresh browser.
type ConnectionLostError struct {
	Msg string
}

func (e *ConnectionLostError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return "connection lost to Chrome"
}

// Retryable implements retry classification for ConnectionLostError.
func (e *ConnectionLostError) Retryable() bool { return true }

func isConnectionLost(err error) bool {
	var cl *ConnectionLostError
	return errors.As(err, &cl)
}

// DefaultCandidates returns Chrome/Chromium/Edge binary paths in priority order.
func DefaultCandidates(chromePathEnv string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	add(chromePathEnv)
	add(`C:/Program Files/Google/Chrome/Application/chrome.exe`)
	add(`C:/Program Files (x86)/Google/Chrome/Application/chrome.exe`)
	add(`C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe`)
	add(`C:/Program Files/Microsoft/Edge/Application/msedge.exe`)
	add(`/usr/local/bin/chrome-headless-shell`)
	add(`/usr/bin/chromium-headless-shell`)
	add(`/usr/bin/google-chrome`)
	add(`/usr/bin/google-chrome-stable`)
	add(`/usr/bin/chromium`)
	add(`/usr/bin/chromium-browser`)
	add(`/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`)
	return out
}

// Opts configures a Renderer instance. Zero globals are used.
type Opts struct {
	// ContentKey returns a cache key for artboardID and whether caching is enabled.
	// Returning ok=false disables page reuse (equivalent to returning null in JS).
	ContentKey func(artboardID string) (key string, ok bool)
	// Candidates overrides the browser binary search list when non-empty.
	Candidates []string
	// ChromePath is prepended to Candidates (falls back to CHROME_PATH env when empty and Candidates is nil).
	ChromePath string
	// ChromeFlags appends extra CLI flags to the Chrome invocation.
	ChromeFlags []string
	// IdleDuration shuts down an idle Chrome process after no jobs (defaults to 15m or RENDER_IDLE_MS).
	IdleDuration time.Duration
	// StartTimeout bounds Chrome startup and CDP connection (defaults to 15s).
	StartTimeout time.Duration
	// SendTimeout bounds individual CDP commands (defaults to 30s).
	SendTimeout time.Duration
	// LogWarn optionally logs non-fatal warnings such as browser fallback.
	LogWarn func(msg string)
	// Disabled turns headless rendering off (also WEFT_RENDERER=off): Available reports false and jobs fail.
	Disabled bool
	// NewPage, when set, opens the page to render in instead of launching headless Chrome (the desktop app's
	// built-in web engine). The page is opened on the first job and closed by Stop or after IdleDuration.
	NewPage func(ctx context.Context) (Page, error)
}

type shownPage struct {
	key           string
	artboardID    string
	url           string
	width         int
	height        int
	widthOverride int
}

type cdpResponse struct {
	id     int64
	result json.RawMessage
	err    error
}

// Viewport defines an artboard-relative crop rectangle for Screenshot.
type Viewport struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ScreenshotOpts configures Renderer.Screenshot.
type ScreenshotOpts struct {
	ArtboardID      string
	NodeID          string
	Width           float64
	Height          float64
	Scale           float64 // defaults to 1 when <= 0
	MaxSize         float64 // defaults to 1600 when <= 0
	WidthOverride   int
	UseWidthQuery   bool
	ReuseDOM        bool
	Diagnostics     bool
	CheckContrast   bool
	CheckTapTargets *bool
	Viewport        *Viewport
	// Fast trades PNG size for speed where the engine supports it: see ScreenshotResult.FastPNG.
	Fast bool
	// Image asks for ScreenshotResult.Image instead of a PNG where the engine can give one, to skip encoding a
	// PNG that the caller would only decode again.
	Image bool
	// SettleAnimations fast-forwards finite entrance animations to their finished state before capture (defaults to true).
	SettleAnimations *bool
	// AnimationTimeMs, when non-nil, pauses all animations and scrubs them to this timestamp in milliseconds before capture.
	AnimationTimeMs *float64
}

// ScreenshotResult contains the rendered PNG bytes, pixel dimensions, effective scale, and optional audit diagnostics.
type ScreenshotResult struct {
	PNG         []byte         `json:"-"`
	Image       image.Image    `json:"-"` // set instead of PNG when ScreenshotOpts.Image asked for it and the engine can
	FastPNG     bool           `json:"-"` // PNG is lightly compressed (ScreenshotOpts.Fast): worth recompressing to keep
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	Scale       float64        `json:"scale"`
	Diagnostics map[string]any `json:"diagnostics,omitempty"`
}

// AuditOpts configures Renderer.Audit.
type AuditOpts struct {
	ArtboardID      string
	Width           float64
	Height          float64
	WidthOverride   int
	CheckContrast   bool
	CheckTapTargets *bool
}

// ComputedOpts configures Renderer.Computed.
type ComputedOpts struct {
	ArtboardID string
	NodeIDs    []string
	Width      float64
	Height     float64
	Properties []string
}

// ComputedBox holds pixel coordinates relative to the artboard root.
type ComputedBox struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// ComputedNode contains measured bounding box and non-default computed CSS properties for a layer.
type ComputedNode struct {
	Box    ComputedBox       `json:"box"`
	Styles map[string]string `json:"styles"`
}

// Renderer manages one persistent headless Chrome process + tab and serializes CDP jobs onto it.
type Renderer struct {
	baseURL      string
	contentKey   func(string) (string, bool)
	candidates   []string
	chromeFlags  []string
	idleDuration time.Duration
	startTimeout time.Duration
	sendTimeout  time.Duration
	logWarn      func(string)

	jobSem chan struct{}

	stateMu        sync.Mutex
	activeCancel   context.CancelFunc
	activeOwner    any // WithOwner value of the running job's context, nil when it has none
	activeDone     chan struct{}
	proc           *exec.Cmd
	procGuard      *procGuard
	procDone       chan struct{}
	procAlive      bool
	stopSeq        uint64
	nextStartID    uint64
	startCancels   map[uint64]context.CancelFunc
	cleanups       map[chan struct{}]struct{}
	conn           *websocket.Conn
	seq            atomic.Int64
	pending        map[int64]chan cdpResponse
	loadWait       chan struct{}
	shown          *shownPage
	profile        string
	idleTimer      *time.Timer
	lowMemTimer    *time.Timer
	lowMemoryDelay time.Duration
	pageLowMemory  bool
	exe            string
	disabled       bool
	newPage        func(context.Context) (Page, error)
	page           Page // open page from newPage
	viewW          int
	viewH          int
}

// errDisabled is returned by every job while headless rendering is turned off.
var errDisabled = errors.New("headless rendering is turned off (WEFT_RENDERER=off)")

// New constructs a Renderer targeting baseURL (e.g. "http://127.0.0.1:4123").
func New(baseURL string, opts Opts) *Renderer {
	candidates := opts.Candidates
	if len(candidates) == 0 {
		chromeEnv := opts.ChromePath
		if chromeEnv == "" {
			chromeEnv = os.Getenv("CHROME_PATH")
		}
		candidates = DefaultCandidates(chromeEnv)
	}
	flags := opts.ChromeFlags
	if len(flags) == 0 {
		if raw := strings.TrimSpace(os.Getenv("CHROME_FLAGS")); raw != "" {
			flags = strings.Fields(raw)
		}
	}
	idle := opts.IdleDuration
	if idle <= 0 {
		if raw := strings.TrimSpace(os.Getenv("RENDER_IDLE_MS")); raw != "" {
			if ms, err := strconv.Atoi(raw); err == nil && ms > 0 {
				idle = time.Duration(ms) * time.Millisecond
			}
		}
		if idle <= 0 {
			if opts.NewPage != nil {
				idle = defaultNativeIdleDuration
			} else {
				idle = defaultIdleDuration
			}
		}
	}
	startTimeout := opts.StartTimeout
	if startTimeout <= 0 {
		startTimeout = defaultStartTimeout
	}
	sendTimeout := opts.SendTimeout
	if sendTimeout <= 0 {
		sendTimeout = defaultSendTimeout
	}
	return &Renderer{
		baseURL:        strings.TrimRight(baseURL, "/"),
		contentKey:     opts.ContentKey,
		candidates:     append([]string(nil), candidates...),
		chromeFlags:    append([]string(nil), flags...),
		idleDuration:   idle,
		lowMemoryDelay: defaultLowMemoryDelay,
		startTimeout:   startTimeout,
		sendTimeout:    sendTimeout,
		logWarn:        opts.LogWarn,
		jobSem:         make(chan struct{}, 1),
		pending:        map[int64]chan cdpResponse{},
		cleanups:       map[chan struct{}]struct{}{},
		disabled:       opts.Disabled || strings.EqualFold(strings.TrimSpace(os.Getenv("WEFT_RENDERER")), "off"),
		newPage:        opts.NewPage,
	}
}

// Available reports whether at least one candidate browser executable exists on disk.
func (r *Renderer) Available() bool {
	if r.disabled {
		return false
	}
	if r.newPage != nil {
		return true
	}
	for _, p := range r.candidates {
		if fileExists(p) {
			return true
		}
	}
	return false
}

// Executable returns the resolved browser executable path once one has launched, or "".
func (r *Renderer) Executable() string {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.exe
}

// Connected reports whether both the Chrome process and CDP WebSocket are currently live.
func (r *Renderer) Connected() bool {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.page != nil || (r.conn != nil && r.proc != nil && r.procAlive)
}

// Pid returns the running Chrome process PID, or 0 if no process is live (used for diagnostics/tests).
func (r *Renderer) Pid() int {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if r.proc != nil && r.proc.Process != nil && r.procAlive {
		return r.proc.Process.Pid
	}
	return 0
}

func fileExists(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// Start ensures a Chrome browser is running and CDP-connected.
func (r *Renderer) Start(ctx context.Context) error {
	if r.disabled {
		return errDisabled
	}
	if r.Connected() {
		return nil
	}
	startCtx, startCancel := context.WithCancel(ctx)
	r.stateMu.Lock()
	seq := r.stopSeq
	r.nextStartID++
	startID := r.nextStartID
	if r.startCancels == nil {
		r.startCancels = map[uint64]context.CancelFunc{}
	}
	r.startCancels[startID] = startCancel
	r.stateMu.Unlock()
	defer func() {
		startCancel()
		r.stateMu.Lock()
		delete(r.startCancels, startID)
		r.stateMu.Unlock()
	}()

	if r.newPage != nil {
		pg, err := r.newPage(startCtx)
		if err != nil {
			return err
		}
		r.stateMu.Lock()
		if r.stopSeq != seq {
			r.stateMu.Unlock()
			pg.Close()
			return &ConnectionLostError{Msg: "Renderer stopped"}
		}
		r.page = pg
		r.shown = nil
		r.stateMu.Unlock()
		return nil
	}
	r.stateMu.Lock()
	remembered := r.exe
	r.stateMu.Unlock()

	var exes []string
	if remembered != "" && fileExists(remembered) {
		exes = []string{remembered}
	} else {
		seen := map[string]bool{}
		for _, p := range r.candidates {
			if !seen[p] && fileExists(p) {
				seen[p] = true
				exes = append(exes, p)
			}
		}
	}
	if len(exes) == 0 {
		return errors.New("no Chrome/Chromium/Edge found for rendering — set CHROME_PATH")
	}

	var lastErr error
	for i, exe := range exes {
		err := r.launch(startCtx, exe)
		if err == nil {
			r.stateMu.Lock()
			stopped := r.stopSeq != seq
			var prevExe string
			if !stopped {
				prevExe = r.exe
				r.exe = exe
			}
			r.stateMu.Unlock()
			if stopped {
				r.stop(false)
				return &ConnectionLostError{Msg: "Renderer stopped"}
			}
			if prevExe != exe && len(exes) > 1 && i > 0 && r.logWarn != nil {
				r.logWarn(fmt.Sprintf("[weft renderer] using %s (%s did not start)", exe, exes[0]))
			}
			return nil
		}
		r.stateMu.Lock()
		stopped := r.stopSeq != seq
		r.stateMu.Unlock()
		if stopped {
			return &ConnectionLostError{Msg: "Renderer stopped"}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = err
		if remembered != "" {
			r.stateMu.Lock()
			r.exe = ""
			r.stateMu.Unlock()
			return r.Start(ctx)
		}
	}
	return fmt.Errorf("%v (tried: %s; set CHROME_PATH to a working Chrome/Chromium)", lastErr, strings.Join(exes, ", "))
}

func (r *Renderer) launch(ctx context.Context, exe string) error {
	r.stop(false)
	profile, err := os.MkdirTemp("", "weft-render-")
	if err != nil {
		return err
	}

	args := make([]string, 0, 14+len(r.chromeFlags))
	if !strings.Contains(filepath.Base(exe), "headless") {
		args = append(args, "--headless=new")
	}
	args = append(args,
		"--disable-gpu",
		"--remote-debugging-port=0",
		"--user-data-dir="+profile,
		"--hide-scrollbars",
		"--force-device-scale-factor=1",
		"--no-first-run",
		"--no-default-browser-check",
		"about:blank",
	)
	args = append(args, r.chromeFlags...)

	cmd := exec.Command(exe, args...)
	configureProcAttr(cmd)
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.RemoveAll(profile)
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(profile)
		return err
	}
	guard := attachProcessTree(cmd)

	procDone := make(chan struct{})
	r.stateMu.Lock()
	r.proc = cmd
	r.procGuard = guard
	r.procDone = procDone
	r.procAlive = true
	r.profile = profile
	r.shown = nil
	r.stateMu.Unlock()

	wsCh := make(chan string, 1)
	errCh := make(chan error, 2)

	go func() {
		scanner := bufio.NewScanner(stderrPipe)
		scanner.Buffer(make([]byte, 4096), 256*1024)
		for scanner.Scan() {
			if m := reDevToolsListening.FindStringSubmatch(scanner.Text()); m != nil {
				select {
				case wsCh <- m[1]:
				default:
				}
				// Drain remaining stderr so child never blocks writing to stderr.
				_, _ = io.Copy(io.Discard, stderrPipe)
				return
			}
		}
		if err := scanner.Err(); err != nil {
			select {
			case errCh <- err:
			default:
			}
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		guard.close()
		var cleanupDone chan struct{}
		r.stateMu.Lock()
		isCurrent := r.proc == cmd
		if isCurrent {
			r.proc = nil
			r.procGuard = nil
			r.procDone = nil
			r.procAlive = false
			if r.conn != nil {
				_ = r.conn.CloseNow()
				r.conn = nil
			}
			if r.profile == profile {
				r.profile = ""
				cleanupDone = make(chan struct{})
				r.cleanups[cleanupDone] = struct{}{}
			}
		}
		r.stateMu.Unlock()
		close(procDone)

		if isCurrent {
			r.failPending(&ConnectionLostError{Msg: "Chrome exited while rendering"})
		}
		select {
		case errCh <- fmt.Errorf("Chrome exited during startup: %w", waitErr):
		default:
		}
		if cleanupDone != nil {
			removeProfileDir(profile)
			r.stateMu.Lock()
			delete(r.cleanups, cleanupDone)
			r.stateMu.Unlock()
			close(cleanupDone)
		}
	}()

	startTimer := time.NewTimer(r.startTimeout)
	defer startTimer.Stop()

	var wsURL string
	select {
	case wsURL = <-wsCh:
	case e := <-errCh:
		r.stop(false)
		return e
	case <-startTimer.C:
		r.stop(false)
		return fmt.Errorf("Chrome did not start within %v", r.startTimeout)
	case <-ctx.Done():
		r.stop(false)
		return ctx.Err()
	}

	parsed, err := url.Parse(wsURL)
	if err != nil || parsed.Port() == "" {
		r.stop(false)
		return fmt.Errorf("invalid DevTools URL %q", wsURL)
	}
	port := parsed.Port()

	debuggerURL, err := r.waitForPageTarget(ctx, port)
	if err != nil {
		r.stop(false)
		return err
	}

	dialCtx, dialCancel := context.WithTimeout(ctx, r.startTimeout)
	defer dialCancel()
	conn, _, err := websocket.Dial(dialCtx, debuggerURL, nil)
	if err != nil {
		r.stop(false)
		return fmt.Errorf("CDP connect failed: %w", err)
	}
	conn.SetReadLimit(maxWSMessageBytes)

	r.stateMu.Lock()
	// Make sure Stop() didn't run while we were dialing.
	if r.proc != cmd || !r.procAlive {
		r.stateMu.Unlock()
		_ = conn.CloseNow()
		return &ConnectionLostError{Msg: "Chrome stopped during connect"}
	}
	r.conn = conn
	r.stateMu.Unlock()

	go r.readLoop(conn)

	if _, err := r.send(ctx, "Page.enable", nil); err != nil {
		r.stop(false)
		return err
	}
	return nil
}

func (r *Renderer) waitForPageTarget(ctx context.Context, port string) (string, error) {
	endpoint := fmt.Sprintf("http://127.0.0.1:%s/json/list", port)
	client := &http.Client{Timeout: 2 * time.Second}

	for i := 0; i < pagePollAttempts; i++ {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		resp, err := client.Do(req)
		if err == nil {
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			decErr := json.NewDecoder(resp.Body).Decode(&targets)
			_ = resp.Body.Close()
			if decErr == nil {
				for _, t := range targets {
					if t.Type == "page" && t.WebSocketDebuggerURL != "" {
						return t.WebSocketDebuggerURL, nil
					}
				}
			}
		}
		if i < pagePollAttempts-1 {
			select {
			case <-time.After(pagePollInterval):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	}
	return "", errors.New("Chrome page target not found")
}

func (r *Renderer) readLoop(conn *websocket.Conn) {
	for {
		_, data, err := conn.Read(context.Background())
		if err != nil {
			r.stateMu.Lock()
			isCurrent := r.conn == conn
			if isCurrent {
				r.conn = nil
			}
			r.stateMu.Unlock()
			if isCurrent {
				r.failPending(&ConnectionLostError{Msg: "Lost connection to Chrome"})
			}
			return
		}
		var msg struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if jsonErr := json.Unmarshal(data, &msg); jsonErr != nil {
			continue
		}
		if msg.ID > 0 {
			r.stateMu.Lock()
			ch, ok := r.pending[msg.ID]
			if ok {
				delete(r.pending, msg.ID)
			}
			r.stateMu.Unlock()
			if ok {
				var cErr error
				if msg.Error != nil {
					cErr = errors.New(msg.Error.Message)
				}
				ch <- cdpResponse{id: msg.ID, result: msg.Result, err: cErr}
			}
		} else if msg.Method == "Page.loadEventFired" {
			r.stateMu.Lock()
			lw := r.loadWait
			if lw != nil {
				r.loadWait = nil
			}
			r.stateMu.Unlock()
			if lw != nil {
				close(lw)
			}
		}
	}
}

func (r *Renderer) failPending(err error) {
	r.stateMu.Lock()
	all := make([]chan cdpResponse, 0, len(r.pending))
	for _, ch := range r.pending {
		all = append(all, ch)
	}
	clear(r.pending)
	lw := r.loadWait
	r.loadWait = nil
	r.stateMu.Unlock()

	if lw != nil {
		close(lw)
	}
	for _, ch := range all {
		select {
		case ch <- cdpResponse{err: err}:
		default:
		}
	}
}

func (r *Renderer) send(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	id := r.seq.Add(1)
	ch := make(chan cdpResponse, 1)

	r.stateMu.Lock()
	if r.conn == nil || r.proc == nil || !r.procAlive {
		r.stateMu.Unlock()
		return nil, &ConnectionLostError{Msg: "Chrome is not connected"}
	}
	conn := r.conn
	r.pending[id] = ch
	r.stateMu.Unlock()

	payload, err := json.Marshal(map[string]any{
		"id":     id,
		"method": method,
		"params": params,
	})
	if err != nil {
		r.stateMu.Lock()
		delete(r.pending, id)
		r.stateMu.Unlock()
		return nil, err
	}

	writeCtx, cancelWrite := context.WithTimeout(ctx, r.sendTimeout)
	err = conn.Write(writeCtx, websocket.MessageText, payload)
	cancelWrite()
	if err != nil {
		r.stateMu.Lock()
		delete(r.pending, id)
		r.stateMu.Unlock()
		return nil, &ConnectionLostError{Msg: fmt.Sprintf("CDP write failed: %v", err)}
	}

	timer := time.NewTimer(r.sendTimeout)
	defer timer.Stop()

	select {
	case resp := <-ch:
		return resp.result, resp.err
	case <-timer.C:
		r.stateMu.Lock()
		delete(r.pending, id)
		r.stateMu.Unlock()
		r.Stop()
		return nil, fmt.Errorf("Chrome did not answer %s within %v", method, r.sendTimeout)
	case <-ctx.Done():
		r.stateMu.Lock()
		delete(r.pending, id)
		r.stateMu.Unlock()
		return nil, ctx.Err()
	}
}

func (r *Renderer) evaluate(ctx context.Context, expression string, out any) error {
	if pg := r.openPage(); pg != nil {
		val, err := pg.Eval(ctx, expression)
		if err != nil {
			return err
		}
		if out == nil || len(val) == 0 || string(val) == "null" {
			return nil
		}
		return json.Unmarshal(val, out)
	}
	raw, err := r.send(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"awaitPromise":  true,
		"returnByValue": true,
	})
	if err != nil {
		return err
	}
	val, err := EvaluateResult(raw)
	if err != nil {
		return err
	}
	if out == nil || string(val) == "null" {
		return nil
	}
	return json.Unmarshal(val, out)
}

// EvaluateResult turns a DevTools Runtime.evaluate result (returnByValue) into the value's JSON ("null" for
// undefined), or the thrown exception's description as an error. Shared with Chromium-based Page engines.
func EvaluateResult(raw json.RawMessage) (json.RawMessage, error) {
	var res struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	if res.ExceptionDetails != nil {
		msg := "evaluate failed"
		if res.ExceptionDetails.Exception != nil && res.ExceptionDetails.Exception.Description != "" {
			msg = res.ExceptionDetails.Exception.Description
		}
		return nil, errors.New(msg)
	}
	if len(res.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return res.Result.Value, nil
}

func (r *Renderer) sem() chan struct{} {
	r.stateMu.Lock()
	if r.jobSem == nil {
		r.jobSem = make(chan struct{}, 1)
	}
	sem := r.jobSem
	r.stateMu.Unlock()
	return sem
}

type ownerKey struct{}

// WithOwner marks renderer jobs run with ctx as belonging to owner (a comparable value), for CancelOwned.
func WithOwner(ctx context.Context, owner any) context.Context {
	return context.WithValue(ctx, ownerKey{}, owner)
}

// CancelOwned is CancelActive for a job that belongs to owner. Any other running job is left alone.
func (r *Renderer) CancelOwned(owner any, resetAfter time.Duration) {
	r.cancelActive(resetAfter, func(active any) bool { return owner != nil && active == owner })
}

// CancelActive cancels any in-flight renderer job and waits up to resetAfter for it to unwind.
// If resetAfter > 0 and the active job stays wedged (for example in a synchronous browser call), Stop
// tears down the page so queued jobs can proceed cleanly.
func (r *Renderer) CancelActive(resetAfter time.Duration) {
	r.cancelActive(resetAfter, func(any) bool { return true })
}

func (r *Renderer) cancelActive(resetAfter time.Duration, matches func(owner any) bool) {
	r.stateMu.Lock()
	if !matches(r.activeOwner) {
		r.stateMu.Unlock()
		return
	}
	cancel := r.activeCancel
	done := r.activeDone
	r.stateMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done == nil || resetAfter <= 0 {
		return
	}
	t := time.NewTimer(resetAfter)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		r.Stop()
		t2 := time.NewTimer(500 * time.Millisecond)
		defer t2.Stop()
		select {
		case <-done:
		case <-t2.C:
		}
	}
}

func (r *Renderer) run(ctx context.Context, job func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sem := r.sem()
	select {
	case sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}

	jobCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	r.stateMu.Lock()
	r.activeCancel = cancel
	r.activeDone = done
	r.activeOwner = ctx.Value(ownerKey{})
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	if r.lowMemTimer != nil {
		r.lowMemTimer.Stop()
		r.lowMemTimer = nil
	}
	pgWake := r.page
	wasLow := r.pageLowMemory
	r.pageLowMemory = false
	r.stateMu.Unlock()
	if pgWake != nil && wasLow {
		if mh, ok := pgWake.(MemoryHintPage); ok {
			mh.SetLowMemory(false)
		}
	}

	defer func() {
		cancel()
		r.stateMu.Lock()
		if r.activeDone == done {
			r.activeCancel = nil
			r.activeDone = nil
			r.activeOwner = nil
		}
		if r.idleTimer != nil {
			r.idleTimer.Stop()
		}
		r.idleTimer = time.AfterFunc(r.idleDuration, func() {
			r.Stop()
		})
		if r.lowMemTimer != nil {
			r.lowMemTimer.Stop()
			r.lowMemTimer = nil
		}
		pgIdle := r.page
		delay := r.lowMemoryDelay
		if pgIdle != nil && delay > 0 && delay < r.idleDuration {
			if _, ok := pgIdle.(MemoryHintPage); ok {
				r.lowMemTimer = time.AfterFunc(delay, func() {
					select {
					case sem <- struct{}{}:
					default:
						return
					}
					defer func() { <-sem }()
					r.stateMu.Lock()
					cur := r.page
					alreadyLow := r.pageLowMemory
					if cur == pgIdle && !alreadyLow {
						r.pageLowMemory = true
					} else {
						cur = nil
					}
					r.stateMu.Unlock()
					if cur != nil {
						if mh, ok := cur.(MemoryHintPage); ok {
							mh.SetLowMemory(true)
						}
					}
				})
			}
		}
		r.stateMu.Unlock()
		close(done)
		<-sem
	}()

	for attempt := 0; ; attempt++ {
		if jobCtx.Err() != nil {
			return jobCtx.Err()
		}
		if err := r.Start(jobCtx); err != nil {
			return err
		}
		err := job(jobCtx)
		if err == nil {
			return nil
		}
		if !isConnectionLost(err) || attempt > 0 || jobCtx.Err() != nil {
			return err
		}
		r.Stop()
	}
}

// openPage returns the page from Opts.NewPage while one is open, else nil (headless Chrome over CDP).
func (r *Renderer) openPage() Page {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.page
}

// Warm pre-starts the background renderer when available so upcoming exports avoid cold launch latency.
func (r *Renderer) Warm(ctx context.Context) {
	if !r.Available() || r.Connected() {
		return
	}
	_ = r.run(ctx, func(context.Context) error { return nil })
}

func (r *Renderer) setViewport(ctx context.Context, w, h int) error {
	r.stateMu.Lock()
	unchanged := r.viewW == w && r.viewH == h
	r.stateMu.Unlock()
	if unchanged {
		return nil
	}
	if pg := r.openPage(); pg != nil {
		if err := pg.SetViewport(ctx, w, h); err != nil {
			return err
		}
		r.stateMu.Lock()
		r.viewW, r.viewH = w, h
		r.stateMu.Unlock()
		return nil
	}
	_, err := r.send(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             w,
		"height":            h,
		"deviceScaleFactor": 1,
		"mobile":            false,
	})
	if err == nil {
		r.stateMu.Lock()
		r.viewW, r.viewH = w, h
		r.stateMu.Unlock()
	}
	return err
}

// navigate loads url and waits for its load event, or pageLoadTimeout, whichever comes first.
func (r *Renderer) navigate(ctx context.Context, url string) error {
	if pg := r.openPage(); pg != nil {
		return pg.Navigate(ctx, url)
	}
	r.stateMu.Lock()
	lw := make(chan struct{})
	r.loadWait = lw
	r.stateMu.Unlock()

	if _, err := r.send(ctx, "Page.navigate", map[string]any{"url": url}); err != nil {
		return err
	}
	loadTimer := time.NewTimer(pageLoadTimeout)
	defer loadTimer.Stop()
	select {
	case <-lw:
	case <-loadTimer.C:
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// capture returns a PNG of clip. With fast, headless Chrome compresses it lightly (about twice as fast, about four
// times as large); fastUsed reports whether it did, so the caller can recompress it off the render path. Other page
// engines ignore fast.
func (r *Renderer) capture(ctx context.Context, clip Clip, scale float64, fast bool) (png []byte, fastUsed bool, err error) {
	if pg := r.openPage(); pg != nil {
		png, err = pg.Capture(ctx, clip, scale)
		return png, false, err
	}
	rawShot, err := r.send(ctx, "Page.captureScreenshot", map[string]any{
		"format":                "png",
		"optimizeForSpeed":      fast,
		"captureBeyondViewport": true,
		"clip": map[string]any{
			"x":      clip.X,
			"y":      clip.Y,
			"width":  clip.Width,
			"height": clip.Height,
			"scale":  scale,
		},
	})
	if err != nil {
		return nil, false, err
	}
	var shotData struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(rawShot, &shotData); err != nil {
		return nil, false, err
	}
	png, err = base64.StdEncoding.DecodeString(shotData.Data)
	return png, fast, err
}

type loadOpts struct {
	widthOverride  int
	useWidthQuery  bool
	reuseDOM       bool
	beforeNavigate func() error
}

func (r *Renderer) load(ctx context.Context, artboardID string, width, height float64, opts loadOpts) error {
	useWidthQuery := opts.widthOverride > 0 || opts.useWidthQuery
	effectiveWidth := width
	if opts.widthOverride > 0 {
		effectiveWidth = float64(opts.widthOverride)
	}
	w := int(math.Max(1, math.Ceil(effectiveWidth)))
	h := int(math.Max(1, math.Ceil(height)))

	renderURL := fmt.Sprintf("%s/render/%s", r.baseURL, url.PathEscape(artboardID))
	if useWidthQuery {
		renderURL += fmt.Sprintf("?width=%d", w)
	}

	var key string
	var hasKey bool
	if r.contentKey != nil {
		key, hasKey = r.contentKey(artboardID)
	}

	r.stateMu.Lock()
	prev := r.shown
	r.stateMu.Unlock()

	if hasKey && prev != nil && prev.key == key && prev.url == renderURL && prev.width == w && prev.height == h {
		return nil
	}

	if hasKey && prev != nil && prev.key == key && prev.artboardID == artboardID &&
		(opts.reuseDOM || opts.widthOverride > 0 || prev.widthOverride > 0) {
		r.stateMu.Lock()
		r.shown = nil
		r.stateMu.Unlock()

		if err := r.setViewport(ctx, w, h); err != nil {
			return err
		}

		widthCSS := ""
		if useWidthQuery {
			widthCSS = fmt.Sprintf(`body>[data-layer="%s"]{width:%dpx!important}`, artboardID, w)
		}
		fullCSS := "html,body{margin:0;background:transparent}" + widthCSS
		fullCSSJSON, _ := json.Marshal(fullCSS)
		widthCSSJSON, _ := json.Marshal(widthCSS)
		expr := fmt.Sprintf(`(() => {
			const renderSt = document.getElementById("weft-render-style");
			if (renderSt) {
				renderSt.textContent = %s;
			} else {
				let st = document.getElementById("weft-width-override");
				if (!st) {
					st = document.createElement("style");
					st.id = "weft-width-override";
					document.head.appendChild(st);
				}
				st.textContent = %s;
			}
			return new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
		})()`, string(fullCSSJSON), string(widthCSSJSON))
		if err := r.evaluate(ctx, expr, nil); err != nil {
			return err
		}
		r.stateMu.Lock()
		r.shown = &shownPage{
			key:           key,
			artboardID:    artboardID,
			url:           renderURL,
			width:         w,
			height:        h,
			widthOverride: opts.widthOverride,
		}
		r.stateMu.Unlock()
		return nil
	}

	if err := r.setViewport(ctx, w, h); err != nil {
		return err
	}

	canSwap := prev != nil &&
		strings.HasPrefix(prev.url, r.baseURL+"/render/") &&
		strings.HasPrefix(renderURL, r.baseURL+"/render/")
	swapped := false
	if canSwap {
		var swapErr error
		swapped, swapErr = r.swapArtboardShell(ctx, renderURL)
		if swapErr != nil && ctx.Err() != nil {
			return swapErr
		}
	}

	r.stateMu.Lock()
	r.shown = nil
	r.stateMu.Unlock()

	if !swapped {
		if opts.beforeNavigate != nil {
			if err := opts.beforeNavigate(); err != nil {
				return err
			}
		}
		if err := r.navigate(ctx, renderURL); err != nil {
			return err
		}
		if err := r.evaluate(ctx, `document.fonts.ready.then(() => window.__weftShadersReady || true)`, nil); err != nil {
			return err
		}
	}

	r.stateMu.Lock()
	r.shown = &shownPage{
		key:           key,
		artboardID:    artboardID,
		url:           renderURL,
		width:         w,
		height:        h,
		widthOverride: opts.widthOverride,
	}
	r.stateMu.Unlock()
	return nil
}

func (r *Renderer) applyAnimationState(ctx context.Context, animationTimeMs *float64, settle bool) error {
	if animationTimeMs != nil {
		r.stateMu.Lock()
		r.shown = nil
		r.stateMu.Unlock()
		expr := fmt.Sprintf(`(() => {
			const t = %g;
			if (document.getAnimations) {
				for (const a of document.getAnimations()) {
					try { a.pause(); a.currentTime = t; } catch {}
				}
			}
			if (typeof window.__weftSetShaderTime === "function") {
				try { window.__weftSetShaderTime(t / 1000); } catch {}
			}
			return new Promise((res) => requestAnimationFrame(() => requestAnimationFrame(res)));
		})()`, *animationTimeMs)
		return r.evaluate(ctx, expr, nil)
	}
	if !settle {
		return nil
	}
	const settleExpr = `(() => {
		if (document.getAnimations) {
			let settled = false;
			for (const a of document.getAnimations()) {
				try {
					const timing = a.effect && a.effect.getComputedTiming ? a.effect.getComputedTiming() : null;
					if (timing && timing.iterations !== Infinity && Number.isFinite(timing.endTime) && a.playState !== "finished") {
						a.finish();
						settled = true;
					}
				} catch {}
			}
			if (settled) return new Promise((res) => requestAnimationFrame(() => requestAnimationFrame(res)));
		}
		return true;
	})()`
	return r.evaluate(ctx, settleExpr, nil)
}

// swapArtboardShell replaces style#weft-render-style and document.body in-place from renderURL
// so multi-artboard exports keep loaded fonts, images, and runtime state warm instead of doing full navigations.
func (r *Renderer) swapArtboardShell(ctx context.Context, renderURL string) (bool, error) {
	urlJSON, _ := json.Marshal(renderURL)
	expr := fmt.Sprintf(`(async () => {
		const curStyle = document.getElementById("weft-render-style");
		if (!curStyle || !document.body) return false;
		const res = await fetch(%s, { credentials: "same-origin", cache: "no-store" });
		if (!res.ok) return false;
		const html = await res.text();
		const doc = new DOMParser().parseFromString(html, "text/html");
		const nextStyle = doc.getElementById("weft-render-style");
		if (!nextStyle || !doc.body) return false;
		const extScript = doc.body.querySelector("script[src]");
		if (extScript) return false;
		delete window.__weftSetShaderTime;
		delete window.__weftShadersReady;
		curStyle.textContent = nextStyle.textContent;
		const extraWidth = document.getElementById("weft-width-override");
		if (extraWidth) extraWidth.remove();
		document.body.innerHTML = doc.body.innerHTML;
		for (const oldScript of document.body.querySelectorAll("script")) {
			const s = document.createElement("script");
			s.textContent = oldScript.textContent || "";
			oldScript.replaceWith(s);
		}
		const imgs = Array.from(document.querySelectorAll("img"));
		if (imgs.length) {
			await Promise.all(imgs.map((img) => {
				if (img.complete) return img.decode ? img.decode().catch(() => {}) : Promise.resolve();
				return new Promise((resolve) => {
					const done = () => {
						img.removeEventListener("load", done);
						img.removeEventListener("error", done);
						if (img.decode) img.decode().catch(() => {}).then(resolve);
						else resolve();
					};
					img.addEventListener("load", done, { once: true });
					img.addEventListener("error", done, { once: true });
				});
			}));
		}
		await document.fonts.ready;
		if (window.__weftShadersReady) await window.__weftShadersReady;
		return true;
	})()`, string(urlJSON))
	var ok bool
	if err := r.evaluate(ctx, expr, &ok); err != nil {
		return false, err
	}
	return ok, nil
}

// Screenshot renders an artboard or node inside headless Chrome and returns a PNG + metadata.
func (r *Renderer) Screenshot(ctx context.Context, opts ScreenshotOpts) (ScreenshotResult, error) {
	var out ScreenshotResult
	err := r.run(ctx, func(ctx context.Context) error {
		if err := r.load(ctx, opts.ArtboardID, opts.Width, opts.Height, loadOpts{
			widthOverride: opts.WidthOverride,
			useWidthQuery: opts.UseWidthQuery,
			reuseDOM:      opts.ReuseDOM,
		}); err != nil {
			return err
		}
		settle := opts.SettleAnimations == nil || *opts.SettleAnimations

		type clipRect struct {
			X float64 `json:"x"`
			Y float64 `json:"y"`
			W float64 `json:"w"`
			H float64 `json:"h"`
		}
		var clip clipRect
		if opts.AnimationTimeMs == nil && opts.Viewport == nil {
			nodeID := opts.NodeID
			if nodeID == "" {
				nodeID = opts.ArtboardID
			}
			idJSON, _ := json.Marshal(nodeID)
			expr := fmt.Sprintf(`(() => {
				let settled = false;
				if (%t && document.getAnimations) {
					for (const a of document.getAnimations()) {
						try {
							const t = a.effect && a.effect.getComputedTiming ? a.effect.getComputedTiming() : null;
							if (t && t.iterations !== Infinity && Number.isFinite(t.endTime) && a.playState !== "finished") {
								a.finish();
								settled = true;
							}
						} catch {}
					}
				}
				const measure = () => {
					const id = %s;
					const el = document.querySelector('[data-layer="' + id + '"], .layer-' + id);
					if (!el) return null;
					const r = el.getBoundingClientRect();
					return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height };
				};
				if (settled) return new Promise((res) => requestAnimationFrame(() => requestAnimationFrame(() => res(measure()))));
				return measure();
			})()`, settle, string(idJSON))
			var got *clipRect
			if err := r.evaluate(ctx, expr, &got); err != nil {
				return err
			}
			if got == nil || got.W < 1 || got.H < 1 {
				return errors.New("Node has no visible box to capture")
			}
			clip = *got
		} else {
			if err := r.applyAnimationState(ctx, opts.AnimationTimeMs, settle); err != nil {
				return err
			}
			if opts.Viewport != nil {
				abJSON, _ := json.Marshal(opts.ArtboardID)
				expr := fmt.Sprintf(`(() => {
					const ab = %s;
					const r = document.querySelector('[data-layer="' + ab + '"], .layer-' + ab).getBoundingClientRect();
					return { x: r.left + scrollX, y: r.top + scrollY };
				})()`, string(abJSON))
				var offset struct {
					X float64 `json:"x"`
					Y float64 `json:"y"`
				}
				if err := r.evaluate(ctx, expr, &offset); err != nil {
					return err
				}
				clip = clipRect{
					X: offset.X + opts.Viewport.X,
					Y: offset.Y + opts.Viewport.Y,
					W: opts.Viewport.Width,
					H: opts.Viewport.Height,
				}
			} else {
				nodeID := opts.NodeID
				if nodeID == "" {
					nodeID = opts.ArtboardID
				}
				idJSON, _ := json.Marshal(nodeID)
				expr := fmt.Sprintf(`(() => {
					const id = %s;
					const el = document.querySelector('[data-layer="' + id + '"], .layer-' + id);
					if (!el) return null;
					const r = el.getBoundingClientRect();
					return { x: r.left + scrollX, y: r.top + scrollY, w: r.width, h: r.height };
				})()`, string(idJSON))
				var got *clipRect
				if err := r.evaluate(ctx, expr, &got); err != nil {
					return err
				}
				if got == nil || got.W < 1 || got.H < 1 {
					return errors.New("Node has no visible box to capture")
				}
				clip = *got
			}
		}

		scale := opts.Scale
		if scale <= 0 {
			scale = 1
		}
		maxSize := opts.MaxSize
		if maxSize <= 0 {
			maxSize = 1600
		}
		dimMax := math.Max(clip.W, clip.H)
		if dimMax > 0 {
			scale = math.Min(scale, maxSize/dimMax)
		}

		var (
			pngBytes []byte
			img      image.Image
			fastUsed bool
			err      error
		)
		shotClip := Clip{X: clip.X, Y: clip.Y, Width: clip.W, Height: clip.H}
		if ic, ok := r.openPage().(ImageCapturer); ok && opts.Image {
			img, err = ic.CaptureImage(ctx, shotClip, scale)
		} else {
			pngBytes, fastUsed, err = r.capture(ctx, shotClip, scale, opts.Fast)
		}
		if err != nil {
			return err
		}

		var diag map[string]any
		if opts.Diagnostics {
			effectiveWidth := int(math.Round(opts.Width))
			if opts.WidthOverride > 0 {
				effectiveWidth = opts.WidthOverride
			}
			script := audit.BuildDomAuditScript(audit.DomAuditOptions{
				ArtboardID:      opts.ArtboardID,
				Width:           effectiveWidth,
				CheckContrast:   opts.CheckContrast,
				CheckTapTargets: opts.CheckTapTargets,
			})
			if err := r.evaluate(ctx, script, &diag); err != nil {
				return err
			}
		}

		out = ScreenshotResult{
			PNG:         pngBytes,
			Image:       img,
			FastPNG:     fastUsed,
			Width:       int(math.Round(clip.W * scale)),
			Height:      int(math.Round(clip.H * scale)),
			Scale:       math.Round(scale*1000) / 1000,
			Diagnostics: diag,
		}
		return nil
	})
	return out, err
}

// Audit executes DOM and visual health checks on an artboard in headless Chrome.
func (r *Renderer) Audit(ctx context.Context, opts AuditOpts) (map[string]any, error) {
	var out map[string]any
	err := r.run(ctx, func(ctx context.Context) error {
		if err := r.load(ctx, opts.ArtboardID, opts.Width, opts.Height, loadOpts{
			widthOverride: opts.WidthOverride,
		}); err != nil {
			return err
		}
		if err := r.applyAnimationState(ctx, nil, true); err != nil {
			return err
		}
		effectiveWidth := int(math.Round(opts.Width))
		if opts.WidthOverride > 0 {
			effectiveWidth = opts.WidthOverride
		}
		script := audit.BuildDomAuditScript(audit.DomAuditOptions{
			ArtboardID:      opts.ArtboardID,
			Width:           effectiveWidth,
			CheckContrast:   opts.CheckContrast,
			CheckTapTargets: opts.CheckTapTargets,
		})
		return r.evaluate(ctx, script, &out)
	})
	return out, err
}

// Computed returns measured layout boxes (artboard-relative) and non-default CSS property values for nodeIDs.
func (r *Renderer) Computed(ctx context.Context, opts ComputedOpts) (map[string]*ComputedNode, error) {
	var out map[string]*ComputedNode
	err := r.run(ctx, func(ctx context.Context) error {
		if err := r.load(ctx, opts.ArtboardID, opts.Width, opts.Height, loadOpts{}); err != nil {
			return err
		}
		abJSON, _ := json.Marshal(opts.ArtboardID)
		idsJSON, _ := json.Marshal(opts.NodeIDs)
		propsJSON, _ := json.Marshal(opts.Properties)
		script := fmt.Sprintf(`(() => {
			const ab = %s;
			const root = document.querySelector('[data-layer="' + ab + '"], .layer-' + ab).getBoundingClientRect();
			const out = {};
			for (const id of %s) {
				const el = document.querySelector('[data-layer="' + id + '"], .layer-' + id);
				if (!el) { out[id] = null; continue; }
				const cs = getComputedStyle(el), r = el.getBoundingClientRect(), styles = {};
				for (const p of %s) {
					const v = cs.getPropertyValue(p);
					if (v && v !== 'none' && v !== 'normal' && v !== 'auto' && v !== '0px' && v !== 'rgba(0, 0, 0, 0)') styles[p] = v;
				}
				out[id] = {
					box: { x: Math.round(r.left - root.left), y: Math.round(r.top - root.top), width: Math.round(r.width), height: Math.round(r.height) },
					styles
				};
			}
			return out;
		})()`, string(abJSON), string(idsJSON), string(propsJSON))
		return r.evaluate(ctx, script, &out)
	})
	return out, err
}

// MeasureArtboard loads artboardID inside the renderer using fallbackWidth×fallbackHeight as the initial viewport
// and returns the rendered artboard root's bounding box dimensions in CSS pixels.
func (r *Renderer) MeasureArtboard(ctx context.Context, artboardID string, fallbackWidth, fallbackHeight float64) (float64, float64, error) {
	var w, h float64
	err := r.run(ctx, func(ctx context.Context) error {
		if err := r.load(ctx, artboardID, fallbackWidth, fallbackHeight, loadOpts{}); err != nil {
			return err
		}
		idJSON, _ := json.Marshal(artboardID)
		expr := fmt.Sprintf(`(() => {
			const id = %s;
			const el = document.querySelector('[data-layer="' + id + '"], .layer-' + id);
			if (!el) return null;
			const r = el.getBoundingClientRect();
			return { w: r.width, h: r.height };
		})()`, string(idJSON))
		var got *struct {
			W float64 `json:"w"`
			H float64 `json:"h"`
		}
		if err := r.evaluate(ctx, expr, &got); err != nil {
			return err
		}
		if got == nil || got.W < 1 || got.H < 1 {
			return errors.New("Artboard has no visible box to measure")
		}
		w = got.W
		h = got.H
		return nil
	})
	return w, h, err
}

// Stop terminates Chrome immediately, closes the CDP socket, fails pending RPCs, and removes temp profiles before returning.
func (r *Renderer) Stop() {
	r.stop(true)
}

func (r *Renderer) stop(cancelStart bool) {
	r.stateMu.Lock()
	var cancels []context.CancelFunc
	if cancelStart {
		r.stopSeq++
		for _, cancel := range r.startCancels {
			cancels = append(cancels, cancel)
		}
	}
	if pg := r.page; pg != nil {
		r.page = nil
		r.shown = nil
		r.viewW, r.viewH = 0, 0
		r.pageLowMemory = false
		if r.idleTimer != nil {
			r.idleTimer.Stop()
			r.idleTimer = nil
		}
		if r.lowMemTimer != nil {
			r.lowMemTimer.Stop()
			r.lowMemTimer = nil
		}
		r.stateMu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		pg.Close()
		return
	}
	conn := r.conn
	proc := r.proc
	guard := r.procGuard
	procDone := r.procDone
	alive := r.procAlive
	profile := r.profile
	var stopCleanup chan struct{}
	if r.idleTimer != nil {
		r.idleTimer.Stop()
		r.idleTimer = nil
	}
	if r.lowMemTimer != nil {
		r.lowMemTimer.Stop()
		r.lowMemTimer = nil
	}
	r.conn = nil
	r.proc = nil
	r.procGuard = nil
	r.procDone = nil
	r.procAlive = false
	r.profile = ""
	r.shown = nil
	r.viewW, r.viewH = 0, 0
	if profile != "" {
		stopCleanup = make(chan struct{})
		r.cleanups[stopCleanup] = struct{}{}
	}
	r.stateMu.Unlock()

	for _, cancel := range cancels {
		cancel()
	}
	if conn != nil {
		_ = conn.CloseNow()
	}
	if proc != nil && alive {
		killProcessTree(proc, guard)
	} else {
		guard.close()
	}
	r.failPending(&ConnectionLostError{Msg: "Renderer stopped"})
	if procDone != nil {
		select {
		case <-procDone:
		case <-time.After(2 * time.Second):
		}
	}
	if stopCleanup != nil {
		removeProfileDir(profile)
		r.stateMu.Lock()
		delete(r.cleanups, stopCleanup)
		r.stateMu.Unlock()
		close(stopCleanup)
	}
	r.stateMu.Lock()
	var waits []chan struct{}
	for ch := range r.cleanups {
		waits = append(waits, ch)
	}
	r.stateMu.Unlock()
	for _, ch := range waits {
		<-ch
	}
}

func removeProfileDir(dir string) {
	if dir == "" {
		return
	}
	for _, delay := range []time.Duration{
		0,
		25 * time.Millisecond,
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		300 * time.Millisecond,
		400 * time.Millisecond,
		500 * time.Millisecond,
	} {
		if delay > 0 {
			time.Sleep(delay)
		}
		if err := os.RemoveAll(dir); err == nil {
			return
		}
	}
}
