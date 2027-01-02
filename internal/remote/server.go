package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/rocketonthemoon/weft/internal/store"
)

const (
	keyEnabled          = "enabled"
	keyPort             = "port"
	keyLocked           = "locked"
	keyRedactSecrets    = "redact_secrets"
	keyAllowScreenshots = "allow_screenshots"
	keyMaxDiffLines     = "max_diff_lines"

	maxRemoteBody       = 256 << 10
	maxPendingPairs     = 16
	maxConcurrentImages = 2
	idempotencyTTL      = 10 * time.Minute
	touchThrottleMS     = 30_000
	pairIPRateWindow    = time.Minute
	pairIPRateMax       = 15
	wsPingInterval      = 25 * time.Second
	wsPingTimeout       = 10 * time.Second
)

type idempotencyEntry struct {
	fingerprint string
	expiresAt   int64
	response    any
	done        chan struct{}
}

type ipRateWindow struct {
	resetAt int64
	count   int
}

type wsClient struct {
	deviceID string
	out      chan []byte
	final    chan []byte // single terminal event (locked/revoked) flushed BEFORE cancelling Read ctx
	shutdown chan struct{}
	done     chan struct{}
	once     sync.Once
	cancel   context.CancelFunc
}

func (c *wsClient) closeWith(b []byte) {
	if len(b) > 0 {
		select {
		case c.final <- b:
		default:
		}
	}
	c.once.Do(func() {
		close(c.shutdown)
	})
}

// Manager runs the isolated loopback HTTP/WS server and manages pairing, device auth, nonces, and auditing.
type Manager struct {
	cfg   Config
	now   func() time.Time
	audit *auditLog

	baseCtx    context.Context
	baseCancel context.CancelFunc

	lifecycleMu sync.Mutex // serializes SetEnabled/SetPrefs/ListenOn
	tsMu        sync.Mutex // serializes SetTailscaleServe
	imageSem    chan struct{}

	mu          sync.Mutex
	enabled     bool
	locked      bool
	prefs       Prefs
	lastErr     string
	ln          net.Listener
	srv         *http.Server
	boundAddr   string
	pairing     *PairingSession
	pending     map[string]*pendingRequest
	clients     map[*wsClient]struct{}
	revokeGen   map[string]uint64
	prunedAt    time.Time // when old nonces were last deleted
	idempotency map[string]*idempotencyEntry
	pairIPRate  map[string]ipRateWindow
	lastTouch   map[string]int64
	tsCache     *TailscaleStatus
	tsCacheAt   time.Time
	tsCachePort int
	closed      bool
}

func (m *Manager) baseCtxOr(fallback context.Context) context.Context {
	if m.baseCtx != nil {
		return m.baseCtx
	}
	if fallback != nil {
		return fallback
	}
	return context.Background()
}

// New creates a Manager, restores persisted settings (including lock state), and starts listening if enabled.
func New(cfg Config) (*Manager, error) {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	m := &Manager{
		cfg:         cfg,
		now:         now,
		audit:       newAuditLog(cfg.StateDir, cfg.Store, now),
		baseCtx:     baseCtx,
		baseCancel:  baseCancel,
		imageSem:    make(chan struct{}, maxConcurrentImages),
		prefs:       Prefs{RedactSecrets: true, AllowScreenshots: false, MaxDiffLines: DefaultMaxDiffLines, Port: DefaultPort},
		pending:     map[string]*pendingRequest{},
		clients:     map[*wsClient]struct{}{},
		revokeGen:   map[string]uint64{},
		idempotency: map[string]*idempotencyEntry{},
		pairIPRate:  map[string]ipRateWindow{},
		lastTouch:   map[string]int64{},
	}
	if err := m.loadSettings(context.Background()); err != nil {
		baseCancel()
		return nil, err
	}
	if m.enabled {
		if err := m.startListener(); err != nil {
			m.mu.Lock()
			m.lastErr = err.Error()
			m.mu.Unlock()
		}
	}
	return m, nil
}

func (m *Manager) loadSettings(ctx context.Context) error {
	if m.cfg.Store == nil {
		return nil
	}
	readBool := func(key string, def bool) (bool, error) {
		v, ok, err := m.cfg.Store.RemoteSetting(ctx, key)
		if err != nil || !ok {
			return def, err
		}
		return v == "1" || strings.EqualFold(v, "true"), nil
	}
	readInt := func(key string, def int) (int, error) {
		v, ok, err := m.cfg.Store.RemoteSetting(ctx, key)
		if err != nil || !ok {
			return def, err
		}
		n, perr := strconv.Atoi(v)
		if perr != nil {
			return def, nil
		}
		return n, nil
	}
	var err error
	if m.enabled, err = readBool(keyEnabled, false); err != nil {
		return err
	}
	if m.locked, err = readBool(keyLocked, false); err != nil {
		return err
	}
	if m.prefs.RedactSecrets, err = readBool(keyRedactSecrets, true); err != nil {
		return err
	}
	if m.prefs.AllowScreenshots, err = readBool(keyAllowScreenshots, false); err != nil {
		return err
	}
	maxDiff, err := readInt(keyMaxDiffLines, DefaultMaxDiffLines)
	if err != nil {
		return err
	}
	m.prefs.MaxDiffLines = ClampDiffLines(maxDiff)
	port, err := readInt(keyPort, DefaultPort)
	if err != nil {
		return err
	}
	if port < MinPort || port > MaxPort {
		port = DefaultPort
	}
	m.prefs.Port = port
	return nil
}

func (m *Manager) saveBool(ctx context.Context, key string, val bool) error {
	if m.cfg.Store == nil {
		return nil
	}
	s := "0"
	if val {
		s = "1"
	}
	return m.cfg.Store.SetRemoteSetting(ctx, key, s)
}

func (m *Manager) saveInt(ctx context.Context, key string, val int) error {
	if m.cfg.Store == nil {
		return nil
	}
	return m.cfg.Store.SetRemoteSetting(ctx, key, strconv.Itoa(val))
}

// BoundAddr returns the active loopback listener address (e.g. "127.0.0.1:4747"), or "" when stopped.
func (m *Manager) BoundAddr() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.boundAddr
}

// AuditFilePath returns the path to the append-only remote audit JSONL file.
func (m *Manager) AuditFilePath() string {
	return m.audit.FilePath()
}

// Handler builds the isolated HTTP handler for tests and the loopback server.
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	m.mountPWA(mux)
	m.mountAPI(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if IsTailscaleFunnel(r) {
			http.Error(w, "weft can't be reached from the public internet. Turn off Tailscale Funnel, and use Tailscale on this device.", http.StatusForbidden)
			return
		}
		if !knownHost(r.Host) && !knownHost(r.Host, m.tailnetNames(r.Context())...) {
			http.Error(w, "weft does not answer to this name.", http.StatusForbidden)
			return
		}
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data: blob:; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
		if r.Body != nil {
			limit := int64(maxRemoteBody)
			if r.Method == http.MethodPost && (r.URL.Path == "/remote/api/thread/send" || r.URL.Path == "/remote/api/thread/new") {
				limit = int64(MaxImageRequestBody)
			} else if r.Method == http.MethodPost && r.URL.Path == "/remote/api/file/upload" {
				limit = 16 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		// Apply per-route read/write deadlines (clear before websocket.Accept in handleWS).
		if r.URL.Path != "/remote/ws" {
			rc := http.NewResponseController(w)
			now := time.Now()
			switch {
			case r.Method == http.MethodPost && (r.URL.Path == "/remote/api/thread/send" || r.URL.Path == "/remote/api/thread/new"):
				_ = rc.SetReadDeadline(now.Add(120 * time.Second))
				_ = rc.SetWriteDeadline(now.Add(30 * time.Second))
			case r.URL.Path == "/remote/api/screenshot":
				_ = rc.SetReadDeadline(now.Add(15 * time.Second))
				_ = rc.SetWriteDeadline(now.Add(45 * time.Second))
			case r.URL.Path == "/remote/api/file/doc" || r.URL.Path == "/remote/api/file/raw" || r.URL.Path == "/remote/api/thread/file":
				_ = rc.SetReadDeadline(now.Add(15 * time.Second))
				_ = rc.SetWriteDeadline(now.Add(120 * time.Second))
			default:
				_ = rc.SetReadDeadline(now.Add(30 * time.Second))
				_ = rc.SetWriteDeadline(now.Add(30 * time.Second))
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (m *Manager) mountPWA(mux *http.ServeMux) {
	if m.cfg.UI == nil {
		return
	}
	serveExact := func(name, contentType string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b, err := fs.ReadFile(m.cfg.UI, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
		}
	}
	// Strictly allowlist PWA assets only; NEVER serve live.html or arbitrary UI files.
	mux.HandleFunc("GET /{$}", serveExact("remote.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /remote.html", serveExact("remote.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /manifest.webmanifest", serveExact("manifest.webmanifest", "application/manifest+json; charset=utf-8"))
	mux.HandleFunc("GET /remote-icon.svg", serveExact("remote-icon.svg", "image/svg+xml"))
	mux.HandleFunc("GET /apple-touch-icon.png", serveExact("apple-touch-icon.png", "image/png"))
	mux.HandleFunc("GET /icon-192.png", serveExact("icon-192.png", "image/png"))
	mux.HandleFunc("GET /icon-512.png", serveExact("icon-512.png", "image/png"))
	mux.HandleFunc("GET /icon-512-maskable.png", serveExact("icon-512-maskable.png", "image/png"))
	// A phone keeps the app open for days, and looks for a new one only when this file is another. So the page is part of it.
	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		sw, err := fs.ReadFile(m.cfg.UI, "sw.js")
		page, perr := fs.ReadFile(m.cfg.UI, "remote.html")
		if err != nil || perr != nil {
			http.NotFound(w, r)
			return
		}
		sum := sha256.Sum256(page)
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		_, _ = w.Write(bytes.ReplaceAll(sw, []byte("__BUILD__"), []byte(hex.EncodeToString(sum[:8]))))
	})
	if assets, err := fs.Sub(m.cfg.UI, "assets"); err == nil {
		assetServer := http.StripPrefix("/assets/", http.FileServerFS(assets))
		mux.HandleFunc("GET /assets/", func(w http.ResponseWriter, r *http.Request) {
			rel := strings.TrimPrefix(r.URL.Path, "/assets/")
			if rel == "" || strings.HasSuffix(rel, "/") || strings.Contains(rel, "..") {
				http.NotFound(w, r)
				return
			}
			if info, err := fs.Stat(assets, rel); err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			// Their names change with what is in them, so the browser never needs to ask for one again.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			assetServer.ServeHTTP(w, r)
		})
	}
}

func (m *Manager) startListener() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("remote server is closed")
	}
	port := m.prefs.Port
	if m.srv != nil {
		m.mu.Unlock()
		return nil
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	if _, _, err := ValidateLoopbackAddr(addr); err != nil {
		m.mu.Unlock()
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		m.mu.Unlock()
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           m.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	m.ln = ln
	m.srv = srv
	m.boundAddr = ln.Addr().String()
	m.lastErr = ""
	m.mu.Unlock()

	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.mu.Lock()
			if m.srv == srv {
				m.lastErr = err.Error()
				m.srv = nil
				m.ln = nil
				m.boundAddr = ""
			}
			m.mu.Unlock()
		}
	}()
	return nil
}

func (m *Manager) stopListener() {
	m.mu.Lock()
	srv := m.srv
	m.srv = nil
	m.ln = nil
	m.boundAddr = ""
	clients := make([]*wsClient, 0, len(m.clients))
	for c := range m.clients {
		clients = append(clients, c)
	}
	m.clients = map[*wsClient]struct{}{}
	m.mu.Unlock()

	for _, c := range clients {
		c.cancel()
	}
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
	}
}

// Close shuts down the isolated remote listener, cancels in-flight Tailscale commands, and closes all active WS clients.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	cancel := m.baseCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.stopListener()
}

// ListenOn validates addr strictly as loopback-only and starts the server bound to it.
func (m *Manager) ListenOn(addr string) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	host, port, err := ValidateLoopbackAddr(addr)
	if err != nil {
		return err
	}
	m.stopListener()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return errors.New("remote server is closed")
	}
	target := net.JoinHostPort(host, strconv.Itoa(port))
	ln, err := net.Listen("tcp", target)
	if err != nil {
		m.lastErr = err.Error()
		m.mu.Unlock()
		return err
	}
	srv := &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	m.prefs.Port = port
	m.ln = ln
	m.srv = srv
	m.boundAddr = ln.Addr().String()
	m.lastErr = ""
	m.mu.Unlock()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.mu.Lock()
			if m.srv == srv {
				m.lastErr = err.Error()
				m.srv = nil
				m.ln = nil
				m.boundAddr = ""
			}
			m.mu.Unlock()
		}
	}()
	return nil
}

// ---- Desktop Control API ----

// DesktopStatus returns the full remote control snapshot for desktop Settings.
func (m *Manager) DesktopStatus(ctx context.Context) (DesktopStatus, error) {
	m.pruneExpiredLocked()
	m.mu.Lock()
	enabled := m.enabled
	locked := m.locked
	prefs := m.prefs
	lastErr := m.lastErr
	boundAddr := m.boundAddr
	listening := m.srv != nil
	var pairing *PairingSession
	if m.pairing != nil {
		cp := *m.pairing
		pairing = &cp
	}
	pending := make([]PendingPair, 0, len(m.pending))
	for _, p := range m.pending {
		if p.state == "pending" {
			pending = append(pending, PendingPair{
				ID:          p.id,
				Label:       p.label,
				Addr:        p.addr,
				UserAgent:   p.ua,
				RequestedAt: p.createdAt,
				ExpiresAt:   p.expiresAt,
			})
		}
	}
	m.mu.Unlock()

	if boundAddr == "" {
		boundAddr = fmt.Sprintf("127.0.0.1:%d", prefs.Port)
	}
	devices := []Device{}
	audit := []AuditEntry{}
	hasOlderAudit := false
	if m.cfg.Store != nil {
		drows, err := m.cfg.Store.RemoteDevices(ctx)
		if err != nil {
			return DesktopStatus{}, err
		}
		for _, d := range drows {
			devices = append(devices, deviceView(d))
		}
		arows, err := m.cfg.Store.RemoteAudit(ctx, 21)
		if err != nil {
			return DesktopStatus{}, err
		}
		if len(arows) > 20 {
			hasOlderAudit = true
			arows = arows[:20]
		}
		for _, r := range arows {
			audit = append(audit, AuditEntry{
				ID:     r.ID,
				At:     r.TS,
				Actor:  r.Actor,
				Action: r.Action,
				Target: r.Target,
				Result: r.Result,
				Detail: r.Detail,
			})
		}
	}
	runState := "off"
	switch {
	case locked:
		runState = "locked"
	case lastErr != "":
		runState = "error"
	case listening:
		runState = "listening"
	}
	ts := m.getTailscaleStatusCached(ctx, prefs.Port, false)
	return DesktopStatus{
		Enabled:       enabled,
		State:         runState,
		Running:       listening,
		Listening:     listening,
		Locked:        locked,
		Addr:          boundAddr,
		Port:          prefs.Port,
		Error:         lastErr,
		Prefs:         prefs,
		Tailscale:     ts,
		Pairing:       pairing,
		Pending:       pending,
		Devices:       devices,
		Audit:         audit,
		HasOlderAudit: hasOlderAudit,
	}, nil
}

// SetEnabled enables or disables the remote listener (and optionally updates the loopback port).
func (m *Manager) SetEnabled(ctx context.Context, enabled bool, port int) (DesktopStatus, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if port != 0 {
		if port < MinPort || port > MaxPort {
			return DesktopStatus{}, errBadPort
		}
	}
	m.mu.Lock()
	oldPort := m.prefs.Port
	if port != 0 {
		m.prefs.Port = port
	}
	curPort := m.prefs.Port
	m.enabled = enabled
	if !enabled {
		m.lastErr = ""
	}
	m.mu.Unlock()

	if err := m.saveBool(ctx, keyEnabled, enabled); err != nil {
		return DesktopStatus{}, err
	}
	if port != 0 {
		if err := m.saveInt(ctx, keyPort, port); err != nil {
			return DesktopStatus{}, err
		}
		if port != oldPort && enabled {
			m.stopListener()
		}
	}
	if enabled {
		if err := m.startListener(); err != nil {
			m.mu.Lock()
			m.lastErr = err.Error()
			m.mu.Unlock()
			m.audit.Record(ctx, "desktop", "enable", fmt.Sprintf("127.0.0.1:%d", curPort), "error", err.Error())
		} else {
			m.audit.Record(ctx, "desktop", "enable", fmt.Sprintf("127.0.0.1:%d", curPort), "ok", "")
		}
	} else {
		m.stopListener()
		m.cancelPairingInternal()
		m.audit.Record(ctx, "desktop", "disable", fmt.Sprintf("127.0.0.1:%d", curPort), "ok", "")
	}
	return m.DesktopStatus(ctx)
}

// SetPrefs updates privacy and listener preferences.
func (m *Manager) SetPrefs(ctx context.Context, redactSecrets, allowScreenshots *bool, maxDiffLines, port *int) (DesktopStatus, error) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if port != nil && (*port < MinPort || *port > MaxPort) {
		return DesktopStatus{}, errBadPort
	}
	if maxDiffLines != nil && (*maxDiffLines < MinMaxDiffLines || *maxDiffLines > MaxMaxDiffLines) {
		return DesktopStatus{}, fmt.Errorf("maxDiffLines must be between %d and %d", MinMaxDiffLines, MaxMaxDiffLines)
	}
	m.mu.Lock()
	oldPort := m.prefs.Port
	wasEnabled := m.enabled
	if redactSecrets != nil {
		m.prefs.RedactSecrets = *redactSecrets
	}
	if allowScreenshots != nil {
		m.prefs.AllowScreenshots = *allowScreenshots
	}
	if maxDiffLines != nil {
		m.prefs.MaxDiffLines = *maxDiffLines
	}
	if port != nil {
		m.prefs.Port = *port
	}
	prefs := m.prefs
	m.mu.Unlock()

	if redactSecrets != nil {
		_ = m.saveBool(ctx, keyRedactSecrets, prefs.RedactSecrets)
	}
	if allowScreenshots != nil {
		_ = m.saveBool(ctx, keyAllowScreenshots, prefs.AllowScreenshots)
	}
	if maxDiffLines != nil {
		_ = m.saveInt(ctx, keyMaxDiffLines, prefs.MaxDiffLines)
	}
	if port != nil {
		_ = m.saveInt(ctx, keyPort, prefs.Port)
		m.invalidateTailscaleCache()
		if wasEnabled && *port != oldPort {
			m.stopListener()
			if err := m.startListener(); err != nil {
				m.mu.Lock()
				m.lastErr = err.Error()
				m.mu.Unlock()
			}
		}
	}
	m.Notify("prefs", nil) // a phone that is open shows the same at once
	m.audit.Record(ctx, "desktop", "prefs", "", "ok", fmt.Sprintf("redact=%t screenshots=%t maxDiff=%d port=%d", prefs.RedactSecrets, prefs.AllowScreenshots, prefs.MaxDiffLines, prefs.Port))
	return m.DesktopStatus(ctx)
}

// StartPairing generates a fresh 8-char Crockford base32 pairing code (5-min TTL, max 5 failed attempts).
func (m *Manager) StartPairing(ctx context.Context) (DesktopStatus, error) {
	m.mu.Lock()
	locked := m.locked
	m.mu.Unlock()
	if locked {
		return DesktopStatus{}, errors.New("remote access is locked; unlock it first")
	}
	code, err := GeneratePairingCode()
	if err != nil {
		return DesktopStatus{}, err
	}
	exp := m.now().Add(PairingTTL).UnixMilli()
	m.mu.Lock()
	m.pairing = &PairingSession{Code: code, ExpiresAt: exp, FailedAttempts: 0, MaxAttempts: MaxPairingFails}
	m.mu.Unlock()
	m.audit.Record(ctx, "desktop", "pair/start", "", "ok", "")
	return m.DesktopStatus(ctx)
}

// CancelPairing cancels the active pairing code and expires any pending requests.
func (m *Manager) CancelPairing(ctx context.Context) (DesktopStatus, error) {
	m.cancelPairingInternal()
	m.audit.Record(ctx, "desktop", "pair/cancel", "", "ok", "")
	return m.DesktopStatus(ctx)
}

func (m *Manager) cancelPairingInternal() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pairing = nil
	for _, p := range m.pending {
		if p.state == "pending" {
			p.state = "expired"
		}
	}
}

// DecidePairing explicitly trusts or denies a pending pairing request on the desktop. Default scope is "read".
func (m *Manager) DecidePairing(ctx context.Context, pendingID string, trust bool, label, scope string) (DesktopStatus, error) {
	m.pruneExpiredLocked()
	m.mu.Lock()
	req := m.pending[pendingID]
	if req == nil || req.state != "pending" {
		m.mu.Unlock()
		return DesktopStatus{}, errors.New("pairing request is no longer pending")
	}
	if !trust {
		req.state = "denied"
		m.mu.Unlock()
		m.audit.Record(ctx, "desktop", "pair/deny", FormatMaskedID(pendingID), "ok", req.label)
		return m.DesktopStatus(ctx)
	}
	if scope == "" {
		scope = ScopeRead
	}
	if !ValidScope(scope) {
		m.mu.Unlock()
		return DesktopStatus{}, fmt.Errorf("invalid scope %q", scope)
	}
	finalLabel := strings.TrimSpace(label)
	if finalLabel == "" {
		finalLabel = req.label
	}
	if finalLabel == "" {
		finalLabel = "Remote device"
	}
	rawToken, tokenHash, err := GenerateToken()
	if err != nil {
		m.mu.Unlock()
		return DesktopStatus{}, err
	}
	devID := rand.Text()
	nowMS := m.now().UnixMilli()
	row := store.RemoteDevice{
		ID:        devID,
		Label:     finalLabel,
		TokenHash: tokenHash,
		Scope:     scope,
		State:     "active",
		Addr:      req.addr,
		UA:        req.ua,
		CreatedAt: nowMS,
		LastSeen:  nowMS,
	}
	m.mu.Unlock()

	if m.cfg.Store != nil {
		if err := m.cfg.Store.SaveRemoteDevice(ctx, row); err != nil {
			return DesktopStatus{}, err
		}
	}
	dev := deviceView(row)
	m.mu.Lock()
	locked := m.locked
	prefs := m.prefs
	me := &MeResponse{
		ID:               dev.ID,
		Label:            dev.Label,
		Scope:            dev.Scope,
		Locked:           locked,
		AllowScreenshots: prefs.AllowScreenshots,
		RedactSecrets:    prefs.RedactSecrets,
	}
	cur := m.pending[pendingID]
	approved := cur != nil && cur.state == "pending" && !locked
	if approved {
		cur.state = "approved"
		cur.token = rawToken
		cur.device = me
		// Burn pairing code AND expire all other pending submissions (one code = one device!).
		m.pairing = nil
		for otherID, other := range m.pending {
			if otherID != pendingID && other.state == "pending" {
				other.state = "expired"
			}
		}
	}
	m.mu.Unlock()

	if !approved {
		if m.cfg.Store != nil {
			_, _ = m.cfg.Store.RevokeRemoteDevice(ctx, dev.ID, nowMS)
		}
		return DesktopStatus{}, errors.New("pairing request was canceled or locked")
	}

	m.audit.Record(ctx, "desktop", "pair/trust", dev.MaskedID, "ok", fmt.Sprintf("label=%q scope=%s", dev.Label, dev.Scope))
	return m.DesktopStatus(ctx)
}

// SetDeviceScope changes an active paired device's scope.
func (m *Manager) SetDeviceScope(ctx context.Context, id, scope string) (DesktopStatus, error) {
	if !ValidScope(scope) {
		return DesktopStatus{}, fmt.Errorf("invalid scope %q", scope)
	}
	if m.cfg.Store == nil {
		return DesktopStatus{}, errors.New("store unavailable")
	}
	prevScope := ""
	if prev, ok, err := m.cfg.Store.RemoteDeviceByID(ctx, id); err == nil && ok {
		prevScope = prev.Scope
	}
	ok, err := m.cfg.Store.SetRemoteDeviceScope(ctx, id, scope)
	if err != nil {
		return DesktopStatus{}, err
	}
	if !ok {
		return DesktopStatus{}, errors.New("device not found")
	}
	// If scope was downgraded, expire unused nonces and push state refresh over WS.
	if prevScope != "" && !ScopeAllows(scope, prevScope) {
		_ = m.cfg.Store.ExpireRemoteNoncesForDevice(ctx, id, m.now().UnixMilli())
	}
	m.notifyDevice(id, WSMessage{Type: "scope", Data: map[string]string{"scope": scope}})
	m.audit.Record(ctx, "desktop", "device/scope", FormatMaskedID(id), "ok", scope)
	return m.DesktopStatus(ctx)
}

// RevokeDevice revokes a paired device, invalidates its unused nonces, and drops its WebSocket connections.
func (m *Manager) RevokeDevice(ctx context.Context, id string) (DesktopStatus, error) {
	if m.cfg.Store == nil {
		return DesktopStatus{}, errors.New("store unavailable")
	}
	nowMS := m.now().UnixMilli()
	ok, err := m.cfg.Store.RevokeRemoteDevice(ctx, id, nowMS)
	if err != nil {
		return DesktopStatus{}, err
	}
	if !ok {
		return DesktopStatus{}, errors.New("device not found")
	}
	m.mu.Lock()
	m.revokeGen[id]++
	m.mu.Unlock()
	_ = m.cfg.Store.ExpireRemoteNoncesForDevice(ctx, id, nowMS)
	m.disconnectDevice(id, WSMessage{Type: "revoked", Data: map[string]string{"id": id}})
	m.audit.Record(ctx, "desktop", "device/revoke", FormatMaskedID(id), "ok", "")
	return m.DesktopStatus(ctx)
}

// Lock immediately locks remote access, persists lock state across restart, cancels pairing, expires all nonces, and disconnects WS clients.
func (m *Manager) Lock(ctx context.Context, actor string) (DesktopStatus, error) {
	if actor == "" {
		actor = "desktop"
	}
	m.mu.Lock()
	m.locked = true
	m.mu.Unlock()
	if err := m.saveBool(ctx, keyLocked, true); err != nil {
		return DesktopStatus{}, err
	}
	m.cancelPairingInternal()
	if m.cfg.Store != nil {
		_ = m.cfg.Store.ExpireAllRemoteNonces(ctx, m.now().UnixMilli())
	}
	m.broadcastAndClose(WSMessage{Type: "locked", Data: map[string]bool{"locked": true}})
	m.audit.Record(ctx, actor, "lock", "remote", "ok", "")
	return m.DesktopStatus(ctx)
}

// Unlock clears the persisted remote lock (desktop-only!).
func (m *Manager) Unlock(ctx context.Context) (DesktopStatus, error) {
	m.mu.Lock()
	m.locked = false
	m.mu.Unlock()
	if err := m.saveBool(ctx, keyLocked, false); err != nil {
		return DesktopStatus{}, err
	}
	m.audit.Record(ctx, "desktop", "unlock", "remote", "ok", "")
	return m.DesktopStatus(ctx)
}

// ClearAudit removes older SQLite audit preview rows while keeping keepLatest (default 20). The JSONL file remains append-only.
func (m *Manager) ClearAudit(ctx context.Context, keepLatest int) (DesktopStatus, error) {
	if m.cfg.Store != nil {
		if _, err := m.cfg.Store.ClearRemoteAudit(ctx, keepLatest); err != nil {
			return DesktopStatus{}, err
		}
	}
	m.audit.Record(ctx, "desktop", "audit/clear", "", "ok", fmt.Sprintf("keep=%d", keepLatest))
	return m.DesktopStatus(ctx)
}

// Notify broadcasts an event to all connected remote WebSocket clients without blocking.
func (m *Manager) Notify(kind string, data any) {
	b, err := json.Marshal(WSMessage{Type: kind, Data: data})
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for c := range m.clients {
		select {
		case c.out <- b:
		default:
			c.cancel()
		}
	}
}

// ExpireEntry invalidates unused nonces for a specific thread entry (e.g., when answered on desktop).
func (m *Manager) ExpireEntry(threadID string, entryID int) {
	if m.cfg.Store != nil {
		_ = m.cfg.Store.ExpireRemoteNoncesForEntry(context.Background(), threadID, entryID, m.now().UnixMilli())
	}
}

// ExpireThread invalidates unused nonces for a thread (e.g., when stopped or finished).
func (m *Manager) ExpireThread(threadID string) {
	if m.cfg.Store != nil {
		_ = m.cfg.Store.ExpireRemoteNoncesForThread(context.Background(), threadID, m.now().UnixMilli())
	}
}

func (m *Manager) notifyDevice(deviceID string, msg WSMessage) {
	b, err := json.Marshal(msg)
	if err != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for c := range m.clients {
		if c.deviceID == deviceID {
			select {
			case c.out <- b:
			default:
			}
		}
	}
}

func waitClientsDone(drop []*wsClient, maxWait time.Duration) {
	if len(drop) == 0 {
		return
	}
	timer := time.NewTimer(maxWait)
	defer timer.Stop()
	for _, c := range drop {
		select {
		case <-c.done:
		case <-timer.C:
			return
		}
	}
}

func (m *Manager) disconnectDevice(deviceID string, msg WSMessage) {
	b, _ := json.Marshal(msg)
	m.mu.Lock()
	var drop []*wsClient
	for c := range m.clients {
		if c.deviceID == deviceID {
			drop = append(drop, c)
		}
	}
	m.mu.Unlock()
	for _, c := range drop {
		c.closeWith(b)
	}
	waitClientsDone(drop, 250*time.Millisecond)
}

func (m *Manager) broadcastAndClose(msg WSMessage) {
	b, _ := json.Marshal(msg)
	m.mu.Lock()
	drop := make([]*wsClient, 0, len(m.clients))
	for c := range m.clients {
		drop = append(drop, c)
	}
	m.clients = map[*wsClient]struct{}{}
	m.mu.Unlock()
	for _, c := range drop {
		c.closeWith(b)
	}
	waitClientsDone(drop, 250*time.Millisecond)
}

func (m *Manager) pruneExpiredLocked() {
	nowMS := m.now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairing != nil && m.pairing.ExpiresAt <= nowMS {
		m.pairing = nil
	}
	for id, p := range m.pending {
		if p.expiresAt <= nowMS {
			if p.state == "pending" {
				p.state = "expired"
			}
			// Drop stale entries 10 minutes past expiry to bound memory.
			if p.expiresAt+10*60*1000 <= nowMS {
				delete(m.pending, id)
			}
		}
	}
}

// ---- Remote HTTP/WS API ----

func (m *Manager) mountAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /remote/api/health", m.handleHealth)
	mux.HandleFunc("POST /remote/api/pair", m.handlePair)
	mux.HandleFunc("GET /remote/api/pair/status", m.handlePairStatus)
	mux.HandleFunc("GET /remote/api/me", m.handleMe)
	mux.HandleFunc("POST /remote/api/lock", m.handleLock)
	mux.HandleFunc("POST /remote/api/logout", m.handleLogout)
	mux.HandleFunc("GET /remote/api/state", m.handleState)
	mux.HandleFunc("POST /remote/api/project/open", m.handleProjectOpen)
	mux.HandleFunc("POST /remote/api/project/create", m.handleProjectCreate)
	mux.HandleFunc("GET /remote/api/folders", m.handleFolders)
	mux.HandleFunc("GET /remote/api/thread", m.handleThread)
	mux.HandleFunc("GET /remote/api/thread/image", m.handleThreadImage)
	mux.HandleFunc("GET /remote/api/thread/file", m.handleThreadFile)
	mux.HandleFunc("GET /remote/api/thread/site-icon", m.handleSiteIcon)
	mux.HandleFunc("GET /remote/api/thread/printed", m.handlePrinted)
	mux.HandleFunc("POST /remote/api/thread/stop-sub", m.handleStopSub)
	mux.HandleFunc("POST /remote/api/gate/answer", m.handleGateAnswer)
	mux.HandleFunc("POST /remote/api/thread/stop", m.handleThreadStop)
	mux.HandleFunc("POST /remote/api/thread/usage", m.handleThreadUsage)
	mux.HandleFunc("POST /remote/api/thread/option", m.handleThreadOption)
	mux.HandleFunc("POST /remote/api/thread/access", m.handleThreadAccess)
	mux.HandleFunc("POST /remote/api/thread/new", m.handleThreadNew)
	mux.HandleFunc("POST /remote/api/thread/send", m.handleThreadSend)
	mux.HandleFunc("POST /remote/api/thread/queue", m.handleThreadQueue)
	mux.HandleFunc("GET /remote/api/diffs", m.handleDiffs)
	mux.HandleFunc("GET /remote/api/files", m.handleFiles)
	mux.HandleFunc("GET /remote/api/file/raw", m.handleFileRaw)
	mux.HandleFunc("GET /remote/api/file/doc", m.handleFileDoc)
	mux.HandleFunc("POST /remote/api/file/upload", m.handleFileUpload)
	mux.HandleFunc("GET /remote/api/screenshot", m.handleScreenshot)
	mux.HandleFunc("GET /remote/ws", m.handleWS)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeRemoteJSON(r *http.Request, v any) error {
	if ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); strings.TrimSpace(ct) != "application/json" {
		return errors.New("send JSON")
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	// Reject trailing garbage or second JSON document.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing data in JSON body")
	}
	return nil
}

func (m *Manager) allowPairIPAttempt(remoteAddr string) bool {
	ip := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		ip = h
	}
	nowMS := m.now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.pairIPRate[ip]
	if w.resetAt <= nowMS {
		w = ipRateWindow{resetAt: nowMS + pairIPRateWindow.Milliseconds(), count: 0}
	}
	if w.count >= pairIPRateMax {
		m.pairIPRate[ip] = w
		return false
	}
	w.count++
	m.pairIPRate[ip] = w
	return true
}

type idemStatus int

const (
	idemProceed idemStatus = iota
	idemHit
	idemConflict
	idemCanceled
)

func writeHashField(h hash.Hash, s string) {
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(s)))
	_, _ = h.Write(lenBuf[:])
	_, _ = io.WriteString(h, s)
}

func requestFingerprint(endpoint, targetID, text string, files []string, images []RemoteImageInput, now bool) string {
	h := sha256.New()
	writeHashField(h, endpoint)
	writeHashField(h, targetID)
	writeHashField(h, text)
	var countBuf [8]byte
	binary.BigEndian.PutUint64(countBuf[:], uint64(len(files)))
	_, _ = h.Write(countBuf[:])
	for _, f := range files {
		writeHashField(h, f)
	}
	binary.BigEndian.PutUint64(countBuf[:], uint64(len(images)))
	_, _ = h.Write(countBuf[:])
	for _, img := range images {
		writeHashField(h, img.Data)
		writeHashField(h, img.Mime)
		writeHashField(h, img.Name)
	}
	if now {
		_, _ = h.Write([]byte{1})
	} else {
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (m *Manager) beginIdempotency(ctx context.Context, deviceID, key, fingerprint string) (any, idemStatus, func(any, bool)) {
	if key == "" {
		return nil, idemProceed, func(any, bool) {}
	}
	full := deviceID + "\x00" + key
	for {
		nowMS := m.now().UnixMilli()
		m.mu.Lock()
		ent, ok := m.idempotency[full]
		if ok && ent.done == nil && ent.expiresAt <= nowMS {
			delete(m.idempotency, full)
			ok = false
		}
		if !ok {
			if len(m.idempotency) > 256 {
				for k, v := range m.idempotency {
					if v.done == nil && v.expiresAt <= nowMS {
						delete(m.idempotency, k)
					}
				}
			}
			ent = &idempotencyEntry{
				fingerprint: fingerprint,
				done:        make(chan struct{}),
			}
			m.idempotency[full] = ent
			m.mu.Unlock()
			var once sync.Once
			return nil, idemProceed, func(resp any, succeeded bool) {
				once.Do(func() {
					m.mu.Lock()
					if succeeded {
						ent.response = resp
						ent.expiresAt = m.now().UnixMilli() + idempotencyTTL.Milliseconds()
					} else if m.idempotency[full] == ent {
						delete(m.idempotency, full)
					}
					ch := ent.done
					ent.done = nil
					close(ch)
					m.mu.Unlock()
				})
			}
		}
		if ent.fingerprint != fingerprint {
			m.mu.Unlock()
			return nil, idemConflict, func(any, bool) {}
		}
		ch := ent.done
		if ch == nil {
			cached := ent.response
			m.mu.Unlock()
			return cached, idemHit, func(any, bool) {}
		}
		m.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			return nil, idemCanceled, func(any, bool) {}
		}
	}
}

func (m *Manager) deviceRevokeGen(deviceID string) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revokeGen[deviceID]
}

func (m *Manager) authDevice(w http.ResponseWriter, r *http.Request, needScope string, allowLocked bool, requireCSRF bool) (store.RemoteDevice, bool) {
	if requireCSRF && !checkCSRF(r, m.trustedTailscaleHost()) {
		writeErr(w, http.StatusForbidden, "Missing or invalid CSRF header or origin.")
		return store.RemoteDevice{}, false
	}
	tok := extractToken(r)
	if tok == "" {
		writeErr(w, http.StatusUnauthorized, "Authentication required.")
		return store.RemoteDevice{}, false
	}
	if m.cfg.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "Store unavailable.")
		return store.RemoteDevice{}, false
	}
	dev, ok, err := m.cfg.Store.RemoteDeviceByTokenHash(r.Context(), HashToken(tok))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to verify device.")
		return store.RemoteDevice{}, false
	}
	if !ok {
		writeErr(w, http.StatusUnauthorized, "Invalid or revoked device token.")
		return store.RemoteDevice{}, false
	}
	m.mu.Lock()
	locked := m.locked
	nowMS := m.now().UnixMilli()
	shouldTouch := nowMS-m.lastTouch[dev.ID] >= touchThrottleMS
	if shouldTouch {
		m.lastTouch[dev.ID] = nowMS
	}
	m.mu.Unlock()
	if locked && !allowLocked {
		writeErr(w, http.StatusLocked, "Remote access is locked. Unlock from weft on your computer.")
		return store.RemoteDevice{}, false
	}
	if needScope != "" && !ScopeAllows(dev.Scope, needScope) {
		m.audit.Record(r.Context(), dev.Label, r.Method+" "+r.URL.Path, needScope, "denied", "insufficient scope: "+dev.Scope)
		writeErr(w, http.StatusForbidden, "Device scope does not allow this action.")
		return store.RemoteDevice{}, false
	}
	if shouldTouch {
		_ = m.cfg.Store.TouchRemoteDevice(r.Context(), dev.ID, nowMS)
	}
	return dev, true
}

func (m *Manager) handleHealth(w http.ResponseWriter, _ *http.Request) {
	m.pruneExpiredLocked()
	m.mu.Lock()
	locked := m.locked
	pairingOpen := m.pairing != nil && !locked
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, HealthResponse{OK: true, Locked: locked, PairingOpen: pairingOpen})
}

func (m *Manager) handlePair(w http.ResponseWriter, r *http.Request) {
	if !checkCSRF(r, m.trustedTailscaleHost()) {
		writeErr(w, http.StatusForbidden, "Missing or invalid CSRF header or origin.")
		return
	}
	m.pruneExpiredLocked()
	var in struct {
		Code  string `json:"code"`
		Label string `json:"label"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	code, validFormat := NormalizePairingCode(in.Code)

	m.mu.Lock()
	if m.locked {
		m.mu.Unlock()
		writeErr(w, http.StatusLocked, "Remote access is locked.")
		return
	}
	if m.pairing == nil {
		m.mu.Unlock()
		if m.allowPairIPAttempt(r.RemoteAddr) { // else anybody in the tailnet could fill the disk with this
			m.audit.Record(r.Context(), r.RemoteAddr, "pair", "", "denied", "no active pairing code")
		}
		writeErr(w, http.StatusForbidden, "Pairing is not open. Start pairing in Settings › Remote on your computer.")
		return
	}
	m.mu.Unlock()

	// Syntactically invalid input (e.g. typo/emoji/I/O) is rate-limited per IP and does NOT burn the global 5-fail code.
	if !validFormat {
		if !m.allowPairIPAttempt(r.RemoteAddr) {
			writeErr(w, http.StatusTooManyRequests, "Too many pairing attempts. Wait a minute and try again.")
			return
		}
		m.audit.Record(r.Context(), r.RemoteAddr, "pair", "", "denied", "invalid code format")
		writeErr(w, http.StatusBadRequest, "Enter an 8-character pairing code.")
		return
	}

	m.mu.Lock()
	if m.locked {
		m.mu.Unlock()
		writeErr(w, http.StatusLocked, "Remote access is locked.")
		return
	}
	if m.pairing == nil {
		m.mu.Unlock()
		writeErr(w, http.StatusForbidden, "Pairing is not open.")
		return
	}
	match := subtle.ConstantTimeCompare([]byte(code), []byte(m.pairing.Code)) == 1
	if !match {
		m.pairing.FailedAttempts++
		fails := m.pairing.FailedAttempts
		burned := fails >= m.pairing.MaxAttempts
		if burned {
			m.pairing = nil
		}
		m.mu.Unlock()
		if burned {
			m.audit.Record(r.Context(), r.RemoteAddr, "pair", "", "locked", "too many failed attempts; code burned")
			writeErr(w, http.StatusTooManyRequests, "Too many failed pairing attempts. Generate a new code on your computer.")
			return
		}
		m.audit.Record(r.Context(), r.RemoteAddr, "pair", "", "denied", fmt.Sprintf("invalid code (%d/%d)", fails, MaxPairingFails))
		writeErr(w, http.StatusForbidden, "Invalid pairing code.")
		return
	}
	activePending := 0
	for _, p := range m.pending {
		if p.state == "pending" {
			activePending++
		}
	}
	if activePending >= maxPendingPairs {
		m.mu.Unlock()
		writeErr(w, http.StatusTooManyRequests, "Too many pending pairing requests. Approve or cancel one on your computer.")
		return
	}
	pollToken, pollHash, err := GenerateToken()
	if err != nil {
		m.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, "Failed to generate pairing session.")
		return
	}
	nowMS := m.now().UnixMilli()
	exp := m.pairing.ExpiresAt
	label := cleanRuneLimit(in.Label, 64)
	if label == "" {
		label = "Remote device"
	}
	ua := cleanRuneLimit(r.UserAgent(), 160)
	pendingID := rand.Text()
	m.pending[pendingID] = &pendingRequest{
		id:        pendingID,
		label:     label,
		addr:      r.RemoteAddr,
		ua:        ua,
		pollHash:  pollHash,
		createdAt: nowMS,
		expiresAt: exp,
		state:     "pending",
	}
	m.mu.Unlock()

	m.audit.Record(r.Context(), r.RemoteAddr, "pair/request", FormatMaskedID(pendingID), "pending", label)
	writeJSON(w, http.StatusAccepted, PairResponse{PendingID: pendingID, PollToken: pollToken, ExpiresAt: exp})
}

func (m *Manager) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	m.pruneExpiredLocked()
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	tok := extractToken(r)
	if id == "" || tok == "" {
		writeErr(w, http.StatusUnauthorized, "Missing pairing id or poll token.")
		return
	}
	gotHash := HashToken(tok)
	m.mu.Lock()
	req := m.pending[id]
	if req == nil || subtle.ConstantTimeCompare([]byte(gotHash), []byte(req.pollHash)) != 1 {
		m.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, "Invalid pairing session.")
		return
	}
	resp := PairStatusResponse{State: req.state}
	if req.state == "approved" && req.token != "" {
		resp.Token = req.token
		resp.Device = req.device
		req.token = "" // deliver raw token exactly once
	}
	m.mu.Unlock()
	if resp.Token != "" {
		setSessionCookie(w, r, resp.Token)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (m *Manager) handleMe(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, true, false)
	if !ok {
		return
	}
	m.mu.Lock()
	locked := m.locked
	prefs := m.prefs
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, MeResponse{
		ID:               dev.ID,
		Label:            dev.Label,
		Scope:            dev.Scope,
		Locked:           locked,
		AllowScreenshots: prefs.AllowScreenshots,
		RedactSecrets:    prefs.RedactSecrets,
	})
}

func (m *Manager) handleLock(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, true, true)
	if !ok {
		return
	}
	if _, err := m.Lock(r.Context(), dev.Label); err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to lock remote access.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "locked": true})
}

func (m *Manager) handleLogout(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, true, true)
	if !ok {
		return
	}
	nowMS := m.now().UnixMilli()
	_, _ = m.cfg.Store.RevokeRemoteDevice(r.Context(), dev.ID, nowMS)
	m.mu.Lock()
	m.revokeGen[dev.ID]++
	m.mu.Unlock()
	_ = m.cfg.Store.ExpireRemoteNoncesForDevice(r.Context(), dev.ID, nowMS)
	m.disconnectDevice(dev.ID, WSMessage{Type: "revoked", Data: map[string]string{"id": dev.ID}})
	clearSessionCookie(w, r)
	m.audit.Record(r.Context(), dev.Label, "logout", FormatMaskedID(dev.ID), "ok", "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) mintGateNonces(ctx context.Context, dev store.RemoteDevice, gates []GateView) ([]GateView, error) {
	deviceID, answers := dev.ID, ScopeAllows(dev.Scope, ScopeApprove) // one that only reads needs no nonce
	out := make([]GateView, 0, len(gates))
	now := m.now()
	m.mu.Lock()
	old := now.Sub(m.prunedAt) >= time.Hour
	if old {
		m.prunedAt = now
	}
	m.mu.Unlock()
	if old && m.cfg.Store != nil {
		_ = m.cfg.Store.PruneRemoteNonces(ctx, now.Add(-time.Hour).UnixMilli())
	}
	exp := now.Add(NonceTTL).UnixMilli()
	for _, g := range gates {
		if g.Forbidden {
			continue
		}
		if g.WordsSHA256 == "" {
			g.WordsSHA256 = HashWords(g.Words)
		}
		choices := make([]GateChoice, 0, len(g.Choices))
		for _, c := range g.Choices {
			if IsChoiceForbidden(c.Kind) || IsChoiceForbidden(c.ID) {
				continue
			}
			if !answers {
				choices = append(choices, c)
				continue
			}
			nonce, _, err := GenerateToken()
			if err != nil {
				return nil, err
			}
			if m.cfg.Store != nil {
				if err := m.cfg.Store.PutRemoteNonce(ctx, store.RemoteNonce{
					Nonce:       nonce,
					DeviceID:    deviceID,
					ProjectID:   g.ProjectID,
					ThreadID:    g.ThreadID,
					EntryID:     g.EntryID,
					ChoiceID:    c.ID,
					WordsSHA256: g.WordsSHA256,
					ExpiresAt:   exp,
				}); err != nil {
					return nil, err
				}
			}
			c.Nonce = nonce
			choices = append(choices, c)
		}
		if len(choices) == 0 {
			continue
		}
		g.Choices = choices
		g.Nonce = choices[0].Nonce
		g.ExpiresAt = exp
		out = append(out, g)
	}
	return out, nil
}

func (m *Manager) handleState(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	if m.cfg.Host == nil {
		writeErr(w, http.StatusServiceUnavailable, "Host unavailable.")
		return
	}
	st, err := m.cfg.Host.State(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	for i := range st.PendingGates {
		st.PendingGates[i].Words, _ = RedactText(st.PendingGates[i].Words, redact)
		st.PendingGates[i].Command, _ = RedactText(st.PendingGates[i].Command, redact)
		st.PendingGates[i].Action, _ = RedactText(st.PendingGates[i].Action, redact)
	}
	st.PendingGates, err = m.mintGateNonces(r.Context(), dev, st.PendingGates)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to mint nonces.")
		return
	}
	if st.Projects == nil {
		st.Projects = []store.Project{}
	}
	if st.Threads == nil {
		st.Threads = []ThreadSummary{}
	}
	if st.PendingGates == nil {
		st.PendingGates = []GateView{}
	}
	writeJSON(w, http.StatusOK, st)
}

func (m *Manager) handleProjectOpen(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		Folder string `json:"folder"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	if strings.TrimSpace(in.Folder) == "" {
		writeErr(w, http.StatusBadRequest, "Missing project folder.")
		return
	}
	st, err := m.cfg.Host.OpenProject(r.Context(), in.Folder)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "project/open", in.Folder, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "project/open", in.Folder, "ok", "")
	writeJSON(w, http.StatusOK, st)
}

func (m *Manager) handleThread(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id.")
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	detail, err := m.cfg.Host.Thread(r.Context(), id, redact)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	detail.Gates, err = m.mintGateNonces(r.Context(), dev, detail.Gates)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to mint nonces.")
		return
	}
	if detail.Entries == nil {
		detail.Entries = []EntryView{}
	}
	if detail.Gates == nil {
		detail.Gates = []GateView{}
	}
	writeJSON(w, http.StatusOK, detail)
}

func sniffAllowedImageMIME(data []byte) string {
	if len(data) < 12 {
		return ""
	}
	if data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' && data[4] == 0x0d && data[5] == 0x0a && data[6] == 0x1a && data[7] == 0x0a {
		return "image/png"
	}
	if data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	return ""
}

func (m *Manager) handleThreadImage(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	// What a step gave is a picture of what is on the screen, so it needs the same yes as one of the window.
	step := r.URL.Query().Get("step") == "1"
	m.mu.Lock()
	allowed := m.prefs.AllowScreenshots
	m.mu.Unlock()
	if step && !allowed {
		m.audit.Record(r.Context(), dev.Label, "screenshot", "", "denied", "disabled")
		writeErr(w, http.StatusForbidden, "Screenshots are disabled in Settings → Remote.")
		return
	}
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	entryID, errE := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("entryId")))
	idx, errI := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("idx")))
	if threadID == "" || errE != nil || entryID < 0 || errI != nil || idx < 0 {
		writeErr(w, http.StatusBadRequest, "Invalid thread image parameters.")
		return
	}
	data, _, err := m.cfg.Host.ThreadImage(r.Context(), threadID, entryID, idx, step)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "Image not found.")
			return
		}
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	mime := sniffAllowedImageMIME(data)
	if mime == "" {
		writeErr(w, http.StatusUnsupportedMediaType, "Unsupported image format.")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (m *Manager) handleSiteIcon(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.authDevice(w, r, ScopeRead, false, false); !ok {
		return
	}
	data, kind, err := m.cfg.Host.SiteIcon(r.Context(), r.URL.Query().Get("threadId"), r.URL.Query().Get("site"))
	ServeIcon(w, data, kind, err)
}

// ServeIcon sends the logo of a site. That a site has none is no fault.
func ServeIcon(w http.ResponseWriter, data []byte, kind string, err error) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("Cache-Control", "private, no-store")
	if err != nil {
		writeErr(w, http.StatusNotFound, "There is no such source.")
		return
	}
	if len(data) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.Set("Cache-Control", "private, max-age=3600")
	h.Set("Content-Type", kind)
	_, _ = w.Write(data)
}

func (m *Manager) handleGateAnswer(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		Nonce    string         `json:"nonce"`
		Choice   string         `json:"choice"`
		Text     string         `json:"text"`
		Selected []string       `json:"selected"`
		Values   map[string]any `json:"values"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	if strings.TrimSpace(in.Nonce) == "" {
		writeErr(w, http.StatusBadRequest, "Missing approval nonce.")
		return
	}
	if IsChoiceForbidden(in.Choice) || IsHardDeniedAction(in.Choice) {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", in.Choice, "denied", "forbidden choice")
		writeErr(w, http.StatusForbidden, "This choice is forbidden over remote access.")
		return
	}
	nowMS := m.now().UnixMilli()
	rec, consumed, err := m.cfg.Store.ConsumeRemoteNonce(r.Context(), in.Nonce, dev.ID, nowMS)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Failed to consume nonce.")
		return
	}
	if !consumed {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", FormatMaskedID(in.Nonce), "denied", "nonce invalid, expired, or already used")
		writeErr(w, http.StatusConflict, "This approval link has expired or was already used.")
		return
	}
	if IsChoiceForbidden(rec.ChoiceID) || (in.Choice != "" && in.Choice != rec.ChoiceID) {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", rec.ThreadID, "denied", "choice mismatch or forbidden")
		writeErr(w, http.StatusForbidden, "Approval choice does not match nonce binding.")
		return
	}

	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	gate, exists, err := m.cfg.Host.PendingGate(r.Context(), rec.ProjectID, rec.ThreadID, rec.EntryID, redact)
	if err != nil || !exists {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", rec.ThreadID, "denied", "gate gone")
		writeErr(w, http.StatusConflict, "This request is no longer waiting for an answer.")
		return
	}
	if gate.Forbidden {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", rec.ThreadID, "denied", "hard-denied action")
		writeErr(w, http.StatusForbidden, "This action is forbidden over remote access.")
		return
	}
	if gate.WordsSHA256 == "" {
		gate.WordsSHA256 = HashWords(gate.Words)
	}
	if gate.WordsSHA256 != rec.WordsSHA256 {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", rec.ThreadID, "denied", "prompt hash mismatch (TOCTOU)")
		writeErr(w, http.StatusConflict, "The pending request changed before your answer arrived.")
		return
	}

	if !slices.ContainsFunc(gate.Choices, func(c GateChoice) bool { return c.ID == rec.ChoiceID }) {
		m.audit.Record(r.Context(), dev.Label, "gate/answer", rec.ThreadID, "denied", "not offered here")
		writeErr(w, http.StatusConflict, "This can only be answered on your computer.")
		return
	}

	err = m.cfg.Host.AnswerGate(r.Context(), GateAnswerInput{
		ProjectID:   rec.ProjectID,
		ThreadID:    rec.ThreadID,
		EntryID:     rec.EntryID,
		ChoiceID:    rec.ChoiceID,
		WordsSHA256: rec.WordsSHA256,
		Text:        in.Text,
		Selected:    in.Selected,
		Values:      in.Values,
	})
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, ErrForbiddenAction) {
			status = http.StatusForbidden
		}
		m.audit.Record(r.Context(), dev.Label, "gate/answer", fmt.Sprintf("%s#%d", rec.ThreadID, rec.EntryID), "error", err.Error())
		writeErr(w, status, err.Error())
		return
	}
	_ = m.cfg.Store.ExpireRemoteNoncesForEntry(r.Context(), rec.ThreadID, rec.EntryID, nowMS)
	m.audit.Record(r.Context(), dev.Label, "gate/answer", fmt.Sprintf("%s#%d", rec.ThreadID, rec.EntryID), "ok", rec.ChoiceID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) handlePrinted(w http.ResponseWriter, r *http.Request) {
	if _, ok := m.authDevice(w, r, ScopeRead, false, false); !ok {
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	entry, err := strconv.Atoi(r.URL.Query().Get("entry"))
	if id == "" || err != nil {
		writeErr(w, http.StatusBadRequest, "Missing thread or step.")
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	text, err := m.cfg.Host.Printed(r.Context(), id, entry, redact)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

func (m *Manager) handleStopSub(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		ID  string `json:"id"`
		Sub string `json:"sub"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" || in.Sub == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread or subagent.")
		return
	}
	if err := m.cfg.Host.StopSub(r.Context(), in.ID, in.Sub); err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/stop-sub", in.ID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "thread/stop-sub", in.ID, "ok", "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) handleThreadStop(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id.")
		return
	}
	if err := m.cfg.Host.StopThread(r.Context(), in.ID); err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/stop", in.ID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.ExpireThread(in.ID)
	m.audit.Record(r.Context(), dev.Label, "thread/stop", in.ID, "ok", "")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) handleThreadUsage(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, true)
	if !ok {
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id.")
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := m.cfg.Host.RefreshQuota(ctx, strings.TrimSpace(in.ID), redact)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/usage", in.ID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "thread/usage", in.ID, "ok", fmt.Sprintf("told=%t", res.Told))
	writeJSON(w, http.StatusOK, res)
}

func (m *Manager) handleThreadOption(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		ID     string `json:"id"`
		Option string `json:"option"`
		Value  string `json:"value"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" || strings.TrimSpace(in.Option) == "" || in.Value == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id, option, or value.")
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	sum, err := m.cfg.Host.SetThreadOption(r.Context(), strings.TrimSpace(in.ID), strings.TrimSpace(in.Option), in.Value, redact)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/option", in.ID, "error", err.Error())
		if errors.Is(err, ErrForbiddenAction) {
			writeErr(w, http.StatusForbidden, "This option cannot be changed over remote access.")
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "thread/option", in.ID, "ok", in.Option+"="+in.Value)
	writeJSON(w, http.StatusOK, sum)
}

func (m *Manager) handleThreadAccess(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeApprove, false, true)
	if !ok {
		return
	}
	var in struct {
		ID     string `json:"id"`
		Access string `json:"access"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id or access mode.")
		return
	}
	access := strings.TrimSpace(in.Access)
	if access == "full" {
		m.audit.Record(r.Context(), dev.Label, "thread/access", in.ID, "denied", "full")
		writeErr(w, http.StatusForbidden, "Full access cannot be enabled over remote access.")
		return
	}
	if access != "ask" && access != "risky" {
		writeErr(w, http.StatusBadRequest, "Access must be ask or risky.")
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	sum, err := m.cfg.Host.SetThreadAccess(r.Context(), strings.TrimSpace(in.ID), access, redact)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/access", in.ID, "error", err.Error())
		if errors.Is(err, ErrForbiddenAction) {
			writeErr(w, http.StatusForbidden, "Full access cannot be enabled over remote access.")
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "thread/access", in.ID, "ok", access)
	writeJSON(w, http.StatusOK, sum)
}

// MaxPromptFiles caps how many project file references can be attached per remote prompt.
const MaxPromptFiles = 10

func sanitizeRemoteFiles(in []string) ([]string, error) {
	if len(in) > MaxPromptFiles {
		return nil, fmt.Errorf("You can attach up to %d files per message.", MaxPromptFiles)
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		f := strings.TrimSpace(raw)
		if f == "" {
			continue
		}
		if strings.ContainsRune(f, 0) || strings.Contains(f, "\\") || strings.HasPrefix(f, "/") {
			return nil, errors.New("Invalid file path.")
		}
		if len(f) > 512 {
			return nil, errors.New("File path is too long.")
		}
		clean := path.Clean(f)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
			return nil, errors.New("File path must stay inside the project.")
		}
		for _, seg := range strings.Split(clean, "/") {
			if seg == ".." || seg == "" {
				return nil, errors.New("File path must stay inside the project.")
			}
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out, nil
}

func (m *Manager) handleFolders(w http.ResponseWriter, r *http.Request) {
	_, ok := m.authDevice(w, r, ScopeApprove, false, false)
	if !ok {
		return
	}
	dir := strings.TrimSpace(r.URL.Query().Get("dir"))
	if len(dir) > 1024 {
		writeErr(w, http.StatusBadRequest, "Folder path is too long.")
		return
	}
	res, err := m.cfg.Host.ListFolders(r.Context(), dir)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if res.Entries == nil {
		res.Entries = []FolderEntry{}
	}
	writeJSON(w, http.StatusOK, res)
}

func (m *Manager) handleProjectCreate(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopePrompt, false, true)
	if !ok {
		return
	}
	var in struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, ".") ||
		strings.ContainsAny(name, `/\`) || strings.ContainsRune(name, 0) || len([]rune(name)) > 120 {
		writeErr(w, http.StatusBadRequest, "Choose a simple folder name without slashes or a leading dot.")
		return
	}
	state, err := m.cfg.Host.CreateProject(r.Context(), strings.TrimSpace(in.Parent), name)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "project/create", name, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "project/create", name, "ok", "")
	writeJSON(w, http.StatusOK, state)
}

// MaxExternalUploadBytes caps a single external file uploaded from a remote device (10 MiB decoded).
const MaxExternalUploadBytes = 10 << 20

var blockedUploadExts = map[string]bool{
	".app": true, ".dmg": true, ".pkg": true, ".exe": true, ".bat": true,
	".cmd": true, ".ps1": true, ".msi": true, ".scr": true, ".dll": true,
	".so": true, ".dylib": true, ".com": true, ".pif": true, ".lnk": true,
	".vbs": true, ".jar": true,
}

func sanitizeUploadFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if strings.ContainsRune(name, 0) || strings.ContainsAny(name, `/\`) {
		return "", errors.New("Invalid file name.")
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(strings.Join(strings.Fields(b.String()), "-"), ".-")
	if clean == "" {
		return "", errors.New("Invalid file name.")
	}
	if len(clean) > 96 {
		ext := path.Ext(clean)
		if len(ext) > 16 {
			ext = ""
		}
		clean = clean[:96-len(ext)] + ext
	}
	ext := strings.ToLower(path.Ext(clean))
	if blockedUploadExts[ext] {
		return "", errors.New("That file type cannot be uploaded remotely.")
	}
	return clean, nil
}

func (m *Manager) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopePrompt, false, true)
	if !ok {
		return
	}
	startGen := m.deviceRevokeGen(dev.ID)
	var in struct {
		Name string `json:"name"`
		Data string `json:"data"` // raw base64
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeErr(w, http.StatusRequestEntityTooLarge, "File exceeds 10 MiB limit.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	name, err := sanitizeUploadFileName(in.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rawB64 := stripASCIIWhitespace(in.Data)
	if rawB64 == "" {
		writeErr(w, http.StatusBadRequest, "File data is empty.")
		return
	}
	data, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Invalid base64 file data.")
		return
	}
	if len(data) == 0 || len(data) > MaxExternalUploadBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "File must be between 1 byte and 10 MiB.")
		return
	}
	m.mu.Lock()
	locked := m.locked
	curGen := m.revokeGen[dev.ID]
	m.mu.Unlock()
	if locked {
		writeErr(w, http.StatusLocked, "Remote access is locked.")
		return
	}
	if curGen != startGen {
		writeErr(w, http.StatusUnauthorized, "Device was revoked.")
		return
	}
	res, err := m.cfg.Host.SaveUpload(r.Context(), name, data)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "file/upload", name, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "file/upload", res.Path, "ok", fmt.Sprintf("bytes=%d", res.Size))
	writeJSON(w, http.StatusOK, res)
}

func validateProjectImageRelPath(raw string) (string, error) {
	if raw == "" || len(raw) > 512 {
		return "", errors.New("invalid file path")
	}
	if strings.ContainsRune(raw, 0) || strings.ContainsRune(raw, '\\') {
		return "", errors.New("invalid file path")
	}
	if strings.HasPrefix(raw, "/") || strings.HasSuffix(raw, "/") {
		return "", errors.New("invalid file path")
	}
	if len(raw) >= 2 && raw[1] == ':' {
		return "", errors.New("invalid file path")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == "" || seg == ".." || seg == "." {
			return "", errors.New("invalid file path")
		}
	}
	clean := path.Clean(raw)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
		return "", errors.New("invalid file path")
	}
	if IsRiskyPath(clean) {
		return "", ErrForbiddenPath
	}
	return clean, nil
}

func validateThreadReferencedImagePath(raw string) (string, error) {
	if raw == "" || len(raw) > 1024 {
		return "", errors.New("invalid file path")
	}
	if strings.ContainsRune(raw, 0) || strings.ContainsRune(raw, '\\') {
		return "", errors.New("invalid file path")
	}
	if !strings.HasPrefix(raw, "/") || strings.HasSuffix(raw, "/") {
		return "", errors.New("invalid file path")
	}
	for _, seg := range strings.Split(raw[1:], "/") {
		if seg == "" || seg == ".." || seg == "." {
			return "", errors.New("invalid file path")
		}
		if strings.HasPrefix(seg, ".") {
			return "", ErrForbiddenPath
		}
	}
	clean := path.Clean(raw)
	if clean == "/" || !strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "/..") {
		return "", errors.New("invalid file path")
	}
	if IsRiskyPath(clean) {
		return "", ErrForbiddenPath
	}
	return clean, nil
}

func writeTooLarge(w http.ResponseWriter, msg string, size int64, downloadURL string) {
	payload := map[string]any{
		"error": msg,
		"code":  "too_large",
		"size":  size,
	}
	if downloadURL != "" {
		payload["downloadUrl"] = downloadURL
	}
	writeJSON(w, http.StatusRequestEntityTooLarge, payload)
}

func buildDownloadURL(basePath, threadID, cleanPath string) string {
	q := url.Values{}
	if threadID != "" {
		q.Set("threadId", threadID)
	}
	q.Set("path", cleanPath)
	q.Set("download", "1")
	return basePath + "?" + q.Encode()
}

func sniffPrefix(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, n)
	read, err := io.ReadFull(r, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, err
	}
	return buf[:read], nil
}

func (m *Manager) handleFileRaw(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	w = m.guard(w, dev)
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	rawPath := r.URL.Query().Get("path")
	download := r.URL.Query().Get("download") == "1"

	var cleanPath string
	var verr error
	if threadID != "" {
		cleanPath, verr = validateThreadReferencedImagePath(rawPath)
	} else {
		cleanPath, verr = validateProjectImageRelPath(rawPath)
	}
	if verr != nil {
		if errors.Is(verr, ErrForbiddenPath) {
			writeErr(w, http.StatusForbidden, "This file cannot be previewed remotely.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Invalid file path.")
		return
	}
	of, err := m.cfg.Host.OpenFile(r.Context(), threadID, cleanPath)
	if err != nil {
		var tle *TooLargeError
		switch {
		case errors.Is(err, ErrForbiddenPath):
			writeErr(w, http.StatusForbidden, "This file cannot be previewed remotely.")
		case errors.As(err, &tle):
			writeTooLarge(w, "Image is larger than 100 MB.", tle.Size, "")
		case errors.Is(err, ErrProjectImageTooLarge):
			writeTooLarge(w, "Image is larger than 10 MB.", 0, buildDownloadURL("/remote/api/file/raw", threadID, cleanPath))
		case errors.Is(err, os.ErrNotExist):
			writeErr(w, http.StatusNotFound, "Image not found.")
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	defer func() { _ = of.Reader.Close() }()

	if of.Size > DownloadFileMaxBytes {
		writeTooLarge(w, "Image is larger than 100 MB.", of.Size, "")
		return
	}
	head, err := sniffPrefix(of.Reader, 512)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Could not read the file.")
		return
	}
	// A film comes in parts, as it is watched. A picture is there only once all of it is.
	if !download && of.Size > InlineFileMaxBytes && !strings.HasPrefix(MediaType(head), "video/") {
		writeTooLarge(w, "Image is larger than 10 MB. Download it to view on your device.", of.Size, buildDownloadURL("/remote/api/file/raw", threadID, cleanPath))
		return
	}
	if MediaType(head) == "" {
		writeErr(w, http.StatusUnsupportedMediaType, "Unsupported image format.")
		return
	}
	ServeFile(w, r, of, head, download)
}

func allowedDocKind(filePath string) string {
	switch strings.ToLower(path.Ext(filePath)) {
	case ".md", ".markdown":
		return "md"
	case ".pdf":
		return "pdf"
	case ".docx":
		return "docx"
	default:
		return ""
	}
}

func safeContentDispositionName(name, fallbackExt string) string {
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r > 0x7e || r == '"' || r == ';' || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= 120 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" || out == "." || out == ".." {
		if fallbackExt != "" {
			return "file." + fallbackExt
		}
		return "file.bin"
	}
	return out
}

func isByteZeroProbe(r *http.Request) bool {
	return strings.TrimSpace(r.Header.Get("Range")) == "bytes=0-0" || r.Method == http.MethodHead || r.URL.Query().Get("probe") == "1"
}

func writeByteZeroProbe(w http.ResponseWriter, r *http.Request, contentType string, size int64, head []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Accept-Ranges", "bytes")
	if r.Method == http.MethodHead || r.URL.Query().Get("probe") == "1" {
		if size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if len(head) == 0 {
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusOK)
		return
	}
	total := size
	if total <= 0 {
		total = int64(len(head))
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", total))
	w.Header().Set("Content-Length", "1")
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(head[:1])
}

// sendFile sends a file whose first bytes were read already. A text goes without its secrets, if the person wants that.
func (m *Manager) sendFile(w http.ResponseWriter, of OpenedFile, head []byte, text bool) {
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	w = patient{w}
	all := io.LimitReader(io.MultiReader(bytes.NewReader(head), of.Reader), DownloadFileMaxBytes)
	if redact && text && bytes.IndexByte(head, 0) < 0 {
		w.WriteHeader(http.StatusOK) // how long it is shows only at the end
		_ = copyHidden(w, all)
		return
	}
	if of.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(of.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, all)
}

func (m *Manager) handleFileDoc(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	w = m.guard(w, dev)
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	rawPath := r.URL.Query().Get("path")
	download := r.URL.Query().Get("download") == "1"
	wantJSON := r.URL.Query().Get("format") == "json"

	var cleanPath string
	var verr error
	if threadID != "" {
		cleanPath, verr = validateThreadReferencedImagePath(rawPath)
	} else {
		cleanPath, verr = validateProjectImageRelPath(rawPath)
	}
	if verr != nil {
		if errors.Is(verr, ErrForbiddenPath) {
			writeErr(w, http.StatusForbidden, "This file cannot be previewed remotely.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Invalid document path.")
		return
	}
	kind := allowedDocKind(cleanPath)
	// Inline preview keeps a strict allowlist; ?download=1 allows any non-risky file as an attachment.
	if !download && kind == "" {
		writeErr(w, http.StatusUnsupportedMediaType, "Unsupported document format.")
		return
	}
	of, err := m.cfg.Host.OpenFile(r.Context(), threadID, cleanPath)
	if err != nil {
		var tle *TooLargeError
		switch {
		case errors.Is(err, ErrForbiddenPath):
			writeErr(w, http.StatusForbidden, "This file cannot be previewed remotely.")
		case errors.As(err, &tle):
			writeTooLarge(w, "File is larger than 100 MB.", tle.Size, "")
		case errors.Is(err, ErrDocTooLarge), errors.Is(err, ErrProjectImageTooLarge):
			writeTooLarge(w, "File is too large to preview inline.", 0, buildDownloadURL("/remote/api/file/doc", threadID, cleanPath))
		case errors.Is(err, os.ErrNotExist):
			writeErr(w, http.StatusNotFound, "File not found.")
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	defer func() { _ = of.Reader.Close() }()

	if of.Size > DownloadFileMaxBytes {
		writeTooLarge(w, "File is larger than 100 MB.", of.Size, "")
		return
	}
	dlURL := buildDownloadURL("/remote/api/file/doc", threadID, cleanPath)
	dispName := safeContentDispositionName(of.Name, kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")

	// Generic attachment streaming path for ?download=1.
	if download && kind != "md" {
		head, herr := sniffPrefix(of.Reader, 512)
		if herr != nil {
			writeErr(w, http.StatusBadRequest, "Could not read file.")
			return
		}
		ct := "application/octet-stream"
		switch kind {
		case "pdf":
			if len(head) >= 5 && string(head[:5]) == "%PDF-" {
				ct = "application/pdf"
			} else {
				writeErr(w, http.StatusUnsupportedMediaType, "File is not a valid PDF document.")
				return
			}
		case "docx":
			if len(head) >= 4 && head[0] == 'P' && head[1] == 'K' && head[2] == 0x03 && head[3] == 0x04 {
				ct = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
			} else {
				writeErr(w, http.StatusUnsupportedMediaType, "File is not a valid Word document.")
				return
			}
		default:
			if imgMime := sniffAllowedImageMIME(head); imgMime != "" {
				ct = imgMime
			}
		}
		if isByteZeroProbe(r) {
			writeByteZeroProbe(w, r, ct, of.Size, head)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dispName))
		m.sendFile(w, of, head, ct == "application/octet-stream")
		return
	}

	switch kind {
	case "md":
		if of.Size > MaxDocTextBytes {
			if !download {
				writeTooLarge(w, "This file is too large to preview inline — download it to open on your device.", of.Size, dlURL)
				return
			}
			// Stream large Markdown files directly as attachment without buffering into RAM.
			head, herr := sniffPrefix(of.Reader, 512)
			if herr != nil {
				writeErr(w, http.StatusBadRequest, "Could not read file.")
				return
			}
			if bytes.IndexByte(head, 0) >= 0 {
				writeErr(w, http.StatusUnsupportedMediaType, "Document is not valid UTF-8 Markdown.")
				return
			}
			if isByteZeroProbe(r) {
				writeByteZeroProbe(w, r, "text/plain; charset=utf-8", of.Size, head)
				return
			}
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dispName))
			m.sendFile(w, of, head, true)
			return
		}
		if isByteZeroProbe(r) && !wantJSON {
			head, herr := sniffPrefix(of.Reader, 512)
			if herr != nil {
				writeErr(w, http.StatusBadRequest, "Could not read document.")
				return
			}
			if bytes.IndexByte(head, 0) >= 0 {
				writeErr(w, http.StatusUnsupportedMediaType, "Document is not valid UTF-8 Markdown.")
				return
			}
			writeByteZeroProbe(w, r, "text/plain; charset=utf-8", of.Size, head)
			return
		}
		data, rerr := io.ReadAll(io.LimitReader(of.Reader, MaxDocTextBytes+1))
		if rerr != nil {
			writeErr(w, http.StatusBadRequest, "Could not read document.")
			return
		}
		if int64(len(data)) > MaxDocTextBytes {
			writeTooLarge(w, "This file is too large to preview inline — download it to open on your device.", int64(len(data)), dlURL)
			return
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			writeErr(w, http.StatusUnsupportedMediaType, "Document is not valid UTF-8 Markdown.")
			return
		}
		m.mu.Lock()
		redact := m.prefs.RedactSecrets
		m.mu.Unlock()
		text, wasRedacted := RedactText(string(data), redact)
		if wantJSON && !download {
			writeJSON(w, http.StatusOK, map[string]any{
				"name":     path.Base(cleanPath),
				"size":     len(data),
				"text":     text,
				"redacted": wasRedacted,
			})
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if download {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dispName))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(text))
	case "pdf":
		if of.Size > InlineFileMaxBytes {
			writeTooLarge(w, "This PDF is larger than 10 MB — download it to open on your device.", of.Size, dlURL)
			return
		}
		head, herr := sniffPrefix(of.Reader, 5)
		if herr != nil {
			writeErr(w, http.StatusBadRequest, "Could not read PDF.")
			return
		}
		if len(head) < 5 || string(head[:5]) != "%PDF-" {
			writeErr(w, http.StatusUnsupportedMediaType, "File is not a valid PDF document.")
			return
		}
		if isByteZeroProbe(r) {
			writeByteZeroProbe(w, r, "application/pdf", of.Size, head)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		if of.Size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(of.Size, 10))
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, dispName))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(head)
		if rem := InlineFileMaxBytes - int64(len(head)); rem > 0 {
			_, _ = io.Copy(w, io.LimitReader(of.Reader, rem))
		}
	case "docx":
		head, herr := sniffPrefix(of.Reader, 4)
		if herr != nil {
			writeErr(w, http.StatusBadRequest, "Could not read document.")
			return
		}
		if len(head) < 4 || head[0] != 'P' || head[1] != 'K' || head[2] != 0x03 || head[3] != 0x04 {
			writeErr(w, http.StatusUnsupportedMediaType, "File is not a valid Word document.")
			return
		}
		if isByteZeroProbe(r) {
			writeByteZeroProbe(w, r, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", of.Size, head)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		if of.Size > 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(of.Size, 10))
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dispName))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(head)
		if rem := DownloadFileMaxBytes - int64(len(head)); rem > 0 {
			_, _ = io.Copy(w, io.LimitReader(of.Reader, rem))
		}
	}
}

func (m *Manager) handleFiles(w http.ResponseWriter, r *http.Request) {
	_, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 200 {
		q = q[:200]
	}
	files, err := m.cfg.Host.ListFiles(r.Context(), q)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if files == nil {
		files = []FileItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (m *Manager) handleThreadNew(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopePrompt, false, true)
	if !ok {
		return
	}
	startGen := m.deviceRevokeGen(dev.ID)
	var in struct {
		AgentID     string             `json:"agentId"`
		Text        string             `json:"text"`
		Images      []RemoteImageInput `json:"images"`
		Files       []string           `json:"files"`
		ClientMsgID string             `json:"clientMsgId"`
		Now         bool               `json:"now"`
		Interrupt   bool               `json:"interrupt"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeErr(w, http.StatusRequestEntityTooLarge, "Request exceeds 24 MiB limit.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	if len(in.Text) > MaxPromptTextBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "Message text exceeds 256 KiB limit.")
		return
	}
	files, err := sanitizeRemoteFiles(in.Files)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(in.ClientMsgID)
	}
	fp := requestFingerprint("thread/new", strings.TrimSpace(in.AgentID), in.Text, files, in.Images, in.Now || in.Interrupt)
	cached, idemState, finishIdem := m.beginIdempotency(r.Context(), dev.ID, idemKey, fp)
	switch idemState {
	case idemHit:
		writeJSON(w, http.StatusOK, cached)
		return
	case idemConflict:
		writeErr(w, http.StatusConflict, "Idempotency key was already used with a different request.")
		return
	case idemCanceled:
		writeErr(w, http.StatusRequestTimeout, "Request canceled.")
		return
	}
	defer finishIdem(nil, false)
	var imgs ValidatedImagesResult
	if len(in.Images) > 0 {
		select {
		case m.imageSem <- struct{}{}:
			defer func() { <-m.imageSem }()
		default:
			writeErr(w, http.StatusTooManyRequests, "Another photo upload is in progress. Try again shortly.")
			return
		}
		var err error
		imgs, err = ValidateAndStripImages(in.Images)
		if err != nil {
			m.audit.Record(r.Context(), dev.Label, "thread/new", in.AgentID, "denied", err.Error())
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	// Re-verify lock + revocation right before executing side effect (prevents revoke-during-upload TOCTOU).
	m.mu.Lock()
	locked := m.locked
	curGen := m.revokeGen[dev.ID]
	m.mu.Unlock()
	if locked {
		writeErr(w, http.StatusLocked, "Remote access is locked.")
		return
	}
	if curGen != startGen {
		writeErr(w, http.StatusUnauthorized, "Device was revoked.")
		return
	}
	th, err := m.cfg.Host.NewThread(r.Context(), in.AgentID, in.Text, imgs.Images, files)
	if err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/new", in.AgentID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	detail := ""
	if len(imgs.Images) > 0 {
		detail = fmt.Sprintf("images=%d bytes=%d", len(imgs.Images), imgs.TotalBytes)
	}
	m.audit.Record(r.Context(), dev.Label, "thread/new", th.ID, "ok", detail)
	resp := map[string]any{"thread": th}
	finishIdem(resp, true)
	writeJSON(w, http.StatusOK, resp)
}

func (m *Manager) handleThreadSend(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopePrompt, false, true)
	if !ok {
		return
	}
	startGen := m.deviceRevokeGen(dev.ID)
	var in struct {
		ID          string             `json:"id"`
		Text        string             `json:"text"`
		Images      []RemoteImageInput `json:"images"`
		Files       []string           `json:"files"`
		ClientMsgID string             `json:"clientMsgId"`
		Now         bool               `json:"now"`
		Interrupt   bool               `json:"interrupt"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			writeErr(w, http.StatusRequestEntityTooLarge, "Request exceeds 24 MiB limit.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Invalid JSON body.")
		return
	}
	if strings.TrimSpace(in.ID) == "" {
		writeErr(w, http.StatusBadRequest, "Missing thread id.")
		return
	}
	if len(in.Text) > MaxPromptTextBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "Message text exceeds 256 KiB limit.")
		return
	}
	files, err := sanitizeRemoteFiles(in.Files)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Images) == 0 && len(files) == 0 {
		writeErr(w, http.StatusBadRequest, "Provide a message, photo, or file.")
		return
	}
	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(in.ClientMsgID)
	}
	fp := requestFingerprint("thread/send", strings.TrimSpace(in.ID), in.Text, files, in.Images, in.Now || in.Interrupt)
	cached, idemState, finishIdem := m.beginIdempotency(r.Context(), dev.ID, idemKey, fp)
	switch idemState {
	case idemHit:
		writeJSON(w, http.StatusOK, cached)
		return
	case idemConflict:
		writeErr(w, http.StatusConflict, "Idempotency key was already used with a different request.")
		return
	case idemCanceled:
		writeErr(w, http.StatusRequestTimeout, "Request canceled.")
		return
	}
	defer finishIdem(nil, false)
	var imgs ValidatedImagesResult
	if len(in.Images) > 0 {
		select {
		case m.imageSem <- struct{}{}:
			defer func() { <-m.imageSem }()
		default:
			writeErr(w, http.StatusTooManyRequests, "Another photo upload is in progress. Try again shortly.")
			return
		}
		var err error
		imgs, err = ValidateAndStripImages(in.Images)
		if err != nil {
			m.audit.Record(r.Context(), dev.Label, "thread/send", in.ID, "denied", err.Error())
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	m.mu.Lock()
	locked := m.locked
	curGen := m.revokeGen[dev.ID]
	m.mu.Unlock()
	if locked {
		writeErr(w, http.StatusLocked, "Remote access is locked.")
		return
	}
	if curGen != startGen {
		writeErr(w, http.StatusUnauthorized, "Device was revoked.")
		return
	}
	if err := m.cfg.Host.SendThread(r.Context(), in.ID, in.Text, imgs.Images, files, in.Now || in.Interrupt); err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/send", in.ID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	detail := ""
	if len(imgs.Images) > 0 {
		detail = fmt.Sprintf("images=%d bytes=%d", len(imgs.Images), imgs.TotalBytes)
	}
	m.audit.Record(r.Context(), dev.Label, "thread/send", in.ID, "ok", detail)
	resp := map[string]bool{"ok": true}
	finishIdem(resp, true)
	writeJSON(w, http.StatusOK, resp)
}

func (m *Manager) handleThreadQueue(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopePrompt, false, true)
	if !ok {
		return
	}
	var in struct {
		ID      string `json:"id"`
		Waiting int    `json:"waiting"`
		Send    bool   `json:"send"`
		Edit    bool   `json:"edit"`
	}
	if err := decodeRemoteJSON(r, &in); err != nil || strings.TrimSpace(in.ID) == "" || in.Waiting < 0 || in.Send && in.Edit || (!in.Send && in.Waiting == 0) {
		writeErr(w, http.StatusBadRequest, "Missing thread id or waiting id.")
		return
	}
	if in.Edit {
		m.mu.Lock()
		redact := m.prefs.RedactSecrets
		m.mu.Unlock()
		taken, err := m.cfg.Host.QueueTake(r.Context(), strings.TrimSpace(in.ID), in.Waiting, redact)
		if err != nil {
			m.audit.Record(r.Context(), dev.Label, "thread/queue", in.ID, "error", err.Error())
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		m.audit.Record(r.Context(), dev.Label, "thread/queue", in.ID, "ok", fmt.Sprintf("waiting=%d action=edit", in.Waiting))
		writeJSON(w, http.StatusOK, taken)
		return
	}
	if err := m.cfg.Host.QueueAction(r.Context(), strings.TrimSpace(in.ID), in.Waiting, in.Send); err != nil {
		m.audit.Record(r.Context(), dev.Label, "thread/queue", in.ID, "error", err.Error())
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	action := "remove"
	if in.Send && in.Waiting == 0 {
		action = "send_all"
	} else if in.Send {
		action = "send"
	}
	m.audit.Record(r.Context(), dev.Label, "thread/queue", in.ID, "ok", fmt.Sprintf("waiting=%d action=%s", in.Waiting, action))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (m *Manager) handleDiffs(w http.ResponseWriter, r *http.Request) {
	_, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		writeErr(w, http.StatusBadRequest, "Missing threadId.")
		return
	}
	raw, err := m.cfg.Host.Diffs(r.Context(), threadID)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	maxLines := m.prefs.MaxDiffLines
	m.mu.Unlock()
	files := make([]DiffFileView, 0, len(raw))
	for _, f := range raw {
		patch, wasRedacted, truncated := RedactDiff(f.Path, f.Patch, maxLines, redact)
		files = append(files, DiffFileView{
			Path:      f.Path,
			Added:     f.Added,
			Removed:   f.Removed,
			Patch:     patch,
			Redacted:  wasRedacted,
			Truncated: truncated,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (m *Manager) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	m.mu.Lock()
	allowed := m.prefs.AllowScreenshots
	m.mu.Unlock()
	if !allowed {
		m.audit.Record(r.Context(), dev.Label, "screenshot", "", "denied", "disabled")
		writeErr(w, http.StatusForbidden, "Screenshots are disabled in Settings → Remote.")
		return
	}
	png, err := m.cfg.Host.Screenshot(r.Context())
	if err != nil {
		if errors.Is(err, ErrNoWindow) {
			writeErr(w, http.StatusConflict, "Weft's desktop window is not open.")
			return
		}
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	m.audit.Record(r.Context(), dev.Label, "screenshot", "", "ok", fmt.Sprintf("%d bytes", len(png)))
	w.Header().Set("Content-Type", "image/png")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

func (m *Manager) handleWS(w http.ResponseWriter, r *http.Request) {
	if !checkSameOrigin(r, m.trustedTailscaleHost()) {
		writeErr(w, http.StatusForbidden, "Origin not allowed.")
		return
	}
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	startGen := m.deviceRevokeGen(dev.ID)
	// Clear any HTTP deadlines before hijacking connection for WebSocket.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})

	opts := &websocket.AcceptOptions{InsecureSkipVerify: true} // checkSameOrigin strictly enforced above
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()

	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	cl := &wsClient{
		deviceID: dev.ID,
		out:      make(chan []byte, 128),
		final:    make(chan []byte, 1),
		shutdown: make(chan struct{}),
		done:     make(chan struct{}),
		cancel:   cancel,
	}
	defer close(cl.done)
	m.mu.Lock()
	if m.locked {
		m.mu.Unlock()
		b, _ := json.Marshal(WSMessage{Type: "locked", Data: map[string]bool{"locked": true}})
		wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = c.Write(wctx, websocket.MessageText, b)
		wcancel()
		_ = c.Close(websocket.StatusPolicyViolation, "remote locked")
		return
	}
	if m.revokeGen[dev.ID] != startGen {
		m.mu.Unlock()
		b, _ := json.Marshal(WSMessage{Type: "revoked", Data: map[string]string{"id": dev.ID}})
		wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = c.Write(wctx, websocket.MessageText, b)
		wcancel()
		_ = c.Close(websocket.StatusPolicyViolation, "device revoked")
		return
	}
	m.clients[cl] = struct{}{}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.clients, cl)
		m.mu.Unlock()
	}()

	go func() {
		defer cancel()
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	// Server heartbeat detects half-open mobile NAT drops and prevents leaked goroutines.
	go func() {
		ticker := time.NewTicker(wsPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-cl.shutdown:
				return
			case <-ticker.C:
				pctx, pcancel := context.WithTimeout(ctx, wsPingTimeout)
				err := c.Ping(pctx)
				if err == nil { // a page can't see a ping, and tells by this that the computer does not sleep
					err = c.Write(pctx, websocket.MessageText, []byte(`{"type":"alive"}`))
				}
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	flushFinal := func() {
		select {
		case b := <-cl.final:
			wctx, wcancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = c.Write(wctx, websocket.MessageText, b)
			wcancel()
			_ = c.Close(websocket.StatusPolicyViolation, "session ended")
		default:
		}
		cancel()
	}
	for {
		select {
		case <-cl.shutdown:
			flushFinal()
			return
		case <-ctx.Done():
			flushFinal()
			return
		case b := <-cl.out:
			wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
			err := c.Write(wctx, websocket.MessageText, b)
			wcancel()
			if err != nil {
				return
			}
		}
	}
}
