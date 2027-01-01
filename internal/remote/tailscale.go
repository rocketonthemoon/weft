package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const keyTailscaleServeRoute = "tailscale_serve_route"

// TailscaleRunner abstracts CLI discovery and execution for testing.
type TailscaleRunner interface {
	LookPath() (string, error)
	Run(ctx context.Context, bin string, args ...string) ([]byte, error)
}

type osTailscaleRunner struct{}

func (osTailscaleRunner) LookPath() (string, error) {
	if bin, err := exec.LookPath("tailscale"); err == nil {
		return bin, nil
	}
	for _, candidate := range []string{
		"/opt/homebrew/bin/tailscale",
		"/usr/local/bin/tailscale",
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", exec.ErrNotFound
}

// tailscaleEnv ensures the macOS Tailscale.app dual-mode binary runs as a CLI
// rather than attempting to launch a second GUI instance when spawned from a GUI app.
func tailscaleEnv(base []string) []string {
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, "TAILSCALE_BE_CLI=") {
			continue
		}
		out = append(out, entry)
	}
	return append(out, "TAILSCALE_BE_CLI=1")
}

// Run captures stdout and stderr separately so warnings on stderr never corrupt JSON parsing on stdout.
func (osTailscaleRunner) Run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = tailscaleEnv(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return stdout.Bytes(), fmt.Errorf("%s: %w", msg, err)
		}
		return stdout.Bytes(), err
	}
	return stdout.Bytes(), nil
}

// ownedServeRoute tracks the exact Tailscale Serve route created by weft so disabling never resets external config.
type ownedServeRoute struct {
	Host      string `json:"host"`
	HTTPSPort int    `json:"httpsPort"`
	Path      string `json:"path"`
	Target    string `json:"target"`
}

func normalizeProxyTarget(raw string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimRight(raw, "/")))
}

func joinHostPortSafe(host string, port int) string {
	h := strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), ".")
	if h == "" {
		return ""
	}
	return net.JoinHostPort(strings.ToLower(h), strconv.Itoa(port))
}

func tailscaleStatusWithRunner(ctx context.Context, runner TailscaleRunner, port int, owned *ownedServeRoute, checkHTTPSPort int) TailscaleStatus {
	if port <= 0 {
		port = DefaultPort
	}
	if runner == nil {
		runner = osTailscaleRunner{}
	}
	desiredTarget := fmt.Sprintf("http://127.0.0.1:%d", port)
	httpsPort := checkHTTPSPort
	if httpsPort <= 0 {
		if owned != nil && owned.HTTPSPort > 0 {
			httpsPort = owned.HTTPSPort
		} else {
			httpsPort = 443
		}
	}
	st := TailscaleStatus{
		ServeCmd:       fmt.Sprintf("tailscale serve --bg --https=%d %s", httpsPort, desiredTarget),
		ServePort:      port,
		ServeHTTPSPort: httpsPort,
		UnserveCmd:     fmt.Sprintf("tailscale serve --https=%d off", httpsPort),
	}
	bin, err := runner.LookPath()
	if err != nil {
		return st
	}
	st.Installed = true

	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := runner.Run(cctx, bin, "status", "--json")
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			st.Installed = false
		}
		return st
	}
	var parsed struct {
		BackendState string   `json:"BackendState"`
		CertDomains  []string `json:"CertDomains"`
		Self         struct {
			DNSName  string `json:"DNSName"`
			HostName string `json:"HostName"`
		} `json:"Self"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return st
	}
	st.BackendState = strings.TrimSpace(parsed.BackendState)
	st.Running = strings.EqualFold(st.BackendState, "Running")
	st.CertsEnabled = len(parsed.CertDomains) > 0
	dns := strings.TrimSuffix(strings.TrimSpace(parsed.Self.DNSName), ".")
	if dns != "" {
		st.Hostname = dns
		if st.Running {
			st.URL = "https://" + dns
		}
	} else if h := strings.TrimSpace(parsed.Self.HostName); h != "" {
		st.Hostname = h
	}

	if !st.Running {
		return st
	}
	// Read-only inspect of current Tailscale Serve configuration.
	sctx, scancel := context.WithTimeout(ctx, 3*time.Second)
	defer scancel()
	serveOut, serr := runner.Run(sctx, bin, "serve", "status", "--json")
	if serr != nil || len(serveOut) == 0 {
		return st
	}
	parseServeJSON(serveOut, httpsPort, desiredTarget, owned, &st)
	return st
}

type rawServeStatus struct {
	Web map[string]struct {
		Handlers map[string]struct {
			Proxy string `json:"Proxy"`
		} `json:"Handlers"`
	} `json:"Web"`
	AllowFunnel map[string]bool `json:"AllowFunnel"`
}

func parseServeJSON(raw []byte, httpsPort int, desiredTarget string, owned *ownedServeRoute, st *TailscaleStatus) {
	var sv rawServeStatus
	if json.Unmarshal(raw, &sv) != nil {
		return
	}
	host := strings.ToLower(strings.TrimSuffix(st.Hostname, "."))
	hostPort := joinHostPortSafe(host, httpsPort)
	// Check Funnel on matching host:port entry (or any entry if host is unknown).
	for k, enabled := range sv.AllowFunnel {
		if !enabled {
			continue
		}
		if hostPort == "" || strings.EqualFold(k, hostPort) {
			st.FunnelEnabled = true
			break
		}
	}
	var proxy string
	var matchedKey string
	for k, entry := range sv.Web {
		if hostPort != "" && !strings.EqualFold(k, hostPort) {
			continue
		}
		if h, ok := entry.Handlers["/"]; ok && strings.TrimSpace(h.Proxy) != "" {
			proxy = strings.TrimSpace(h.Proxy)
			matchedKey = k
			break
		}
	}
	if proxy == "" {
		if owned != nil {
			st.ServeError = "The Tailscale Serve route created by weft was removed outside weft."
		}
		return
	}
	st.ServeTarget = proxy
	normProxy := normalizeProxyTarget(proxy)
	normDesired := normalizeProxyTarget(desiredTarget)

	isOwnedMatch := owned != nil && normProxy == normalizeProxyTarget(owned.Target)
	isDesiredMatch := normProxy == normDesired

	if isOwnedMatch || isDesiredMatch {
		st.ServeActive = true
		st.ServeOwned = owned != nil && isOwnedMatch
		if host != "" {
			if httpsPort == 443 {
				st.ServeURL = "https://" + host
			} else {
				st.ServeURL = "https://" + joinHostPortSafe(host, httpsPort)
			}
		} else if matchedKey != "" {
			st.ServeURL = "https://" + matchedKey
		}
		if owned != nil && isOwnedMatch && normProxy != normDesired {
			st.ServeError = fmt.Sprintf("Tailscale Serve points to %s, which does not match current port %d.", proxy, st.ServePort)
		}
		return
	}
	// Root "/" points to something else — report conflict instead of overwriting!
	st.ServeConflict = true
	st.ServeError = fmt.Sprintf("Another app is already served at / (%s).", proxy)
}

// CheckTailscale inspects local Tailscale state read-only using `tailscale status --json`.
// It never runs privileged or mutating Tailscale commands.
func CheckTailscale(ctx context.Context, port int) TailscaleStatus {
	return tailscaleStatusWithRunner(ctx, osTailscaleRunner{}, port, nil, 0)
}

func (m *Manager) readOwnedRoute(ctx context.Context) *ownedServeRoute {
	if m.cfg.Store == nil {
		return nil
	}
	raw, ok, err := m.cfg.Store.RemoteSetting(ctx, keyTailscaleServeRoute)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	var r ownedServeRoute
	if json.Unmarshal([]byte(raw), &r) != nil || r.Target == "" {
		return nil
	}
	if r.Path == "" {
		r.Path = "/"
	}
	if r.HTTPSPort <= 0 {
		r.HTTPSPort = 443
	}
	return &r
}

func (m *Manager) saveOwnedRoute(ctx context.Context, route *ownedServeRoute) error {
	if m.cfg.Store == nil {
		return nil
	}
	if route == nil {
		return m.cfg.Store.SetRemoteSetting(ctx, keyTailscaleServeRoute, "")
	}
	b, err := json.Marshal(route)
	if err != nil {
		return err
	}
	return m.cfg.Store.SetRemoteSetting(ctx, keyTailscaleServeRoute, string(b))
}

func (m *Manager) tsRunner() TailscaleRunner {
	if m.cfg.Tailscale != nil {
		return m.cfg.Tailscale
	}
	return osTailscaleRunner{}
}

func (m *Manager) getTailscaleStatusCached(ctx context.Context, port int, force bool) TailscaleStatus {
	now := m.now()
	m.mu.Lock()
	if !force && m.tsCache != nil && m.tsCachePort == port && now.Sub(m.tsCacheAt) < 10*time.Second {
		cp := *m.tsCache
		m.mu.Unlock()
		return cp
	}
	m.mu.Unlock()

	owned := m.readOwnedRoute(ctx)
	st := tailscaleStatusWithRunner(m.baseCtxOr(ctx), m.tsRunner(), port, owned, 0)

	// Clear stale ownership marker if tailnet hostname changed after rename.
	if owned != nil && st.Running && st.Hostname != "" && !strings.EqualFold(strings.TrimSuffix(owned.Host, "."), strings.TrimSuffix(st.Hostname, ".")) {
		_ = m.saveOwnedRoute(context.Background(), nil)
		st.ServeOwned = false
		st.ServeError = "Tailscale hostname changed; cleared previous weft Serve ownership marker."
	}

	m.mu.Lock()
	cp := st
	m.tsCache = &cp
	m.tsCacheAt = now
	m.tsCachePort = port
	m.mu.Unlock()
	return st
}

func (m *Manager) invalidateTailscaleCache() {
	m.mu.Lock()
	m.tsCache = nil
	m.mu.Unlock()
}

// tailnetNames are the names of this computer in a tailnet that does not use ts.net.
func (m *Manager) tailnetNames(ctx context.Context) []string {
	var names []string
	if h := m.trustedTailscaleHost(); h != "" {
		names = append(names, h)
	}
	if r := m.readOwnedRoute(ctx); r != nil && r.Host != "" {
		names = append(names, r.Host)
	}
	return names
}

func (m *Manager) trustedTailscaleHost() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tsCache == nil || !m.tsCache.Running {
		return ""
	}
	return m.tsCache.Hostname
}

// SetTailscaleServe enables or disables the weft-owned Tailscale Serve route (desktop-only!).
// It NEVER runs `tailscale serve reset` and NEVER enables or proxies over Funnel.
func (m *Manager) SetTailscaleServe(ctx context.Context, enabled bool, httpsPort int) (DesktopStatus, error) {
	m.tsMu.Lock()
	defer m.tsMu.Unlock()

	if httpsPort == 0 {
		httpsPort = 443
	}
	if httpsPort < 1 || httpsPort > 65535 {
		return DesktopStatus{}, fmt.Errorf("invalid HTTPS port %d", httpsPort)
	}
	m.mu.Lock()
	localPort := m.prefs.Port
	m.mu.Unlock()
	if localPort < MinPort || localPort > MaxPort {
		localPort = DefaultPort
	}
	runner := m.tsRunner()
	owned := m.readOwnedRoute(ctx)
	target := fmt.Sprintf("http://127.0.0.1:%d", localPort)
	baseCtx := m.baseCtxOr(ctx)

	bin, err := runner.LookPath()
	if err != nil {
		return DesktopStatus{}, errors.New("Tailscale is not installed on this computer")
	}

	if enabled {
		// Inspect conflicts and Funnel specifically against the requested httpsPort!
		st := tailscaleStatusWithRunner(baseCtx, runner, localPort, owned, httpsPort)
		if !st.Running || st.Hostname == "" {
			return DesktopStatus{}, errors.New("Tailscale is not running or signed in")
		}
		if st.FunnelEnabled {
			m.audit.Record(ctx, "desktop", "tailscale/serve", target, "denied", "funnel enabled on target port")
			return DesktopStatus{}, fmt.Errorf("refusing to enable: Tailscale Funnel (public internet sharing) is active on port %d — turn off Funnel first", httpsPort)
		}
		if st.ServeConflict {
			m.audit.Record(ctx, "desktop", "tailscale/serve", target, "conflict", st.ServeTarget)
			return DesktopStatus{}, fmt.Errorf("cannot enable: %s", st.ServeError)
		}
		cctx, cancel := context.WithTimeout(baseCtx, 15*time.Second)
		defer cancel()
		args := []string{"serve", "--bg", "--https=" + strconv.Itoa(httpsPort), target}
		if _, err := runner.Run(cctx, bin, args...); err != nil {
			m.audit.Record(ctx, "desktop", "tailscale/serve", target, "error", err.Error())
			return DesktopStatus{}, fmt.Errorf("tailscale serve failed: %w", err)
		}
		route := &ownedServeRoute{
			Host:      st.Hostname,
			HTTPSPort: httpsPort,
			Path:      "/",
			Target:    target,
		}
		if err := m.saveOwnedRoute(context.Background(), route); err != nil {
			return DesktopStatus{}, err
		}
		m.invalidateTailscaleCache()
		m.audit.Record(ctx, "desktop", "tailscale/serve", target, "ok", fmt.Sprintf("https=%d", httpsPort))
		return m.DesktopStatus(ctx)
	}

	// Disable: NEVER run `tailscale serve reset`. Only remove our exact owned route if unmodified externally.
	if owned == nil {
		return DesktopStatus{}, errors.New("no weft-managed Tailscale Serve route to turn off")
	}
	statusCtx, statusCancel := context.WithTimeout(baseCtx, 15*time.Second)
	serveOut, err := runner.Run(statusCtx, bin, "serve", "status", "--json")
	statusCancel()
	if err != nil {
		return DesktopStatus{}, fmt.Errorf("could not verify Tailscale Serve status: %w", err)
	}
	var sv rawServeStatus
	if err := json.Unmarshal(serveOut, &sv); err != nil {
		return DesktopStatus{}, fmt.Errorf("could not parse Tailscale Serve status: %w", err)
	}
	hostPort := joinHostPortSafe(owned.Host, owned.HTTPSPort)
	var currentProxy string
	siblingCount := 0
	for k, entry := range sv.Web {
		if !strings.EqualFold(k, hostPort) {
			continue
		}
		for p, h := range entry.Handlers {
			if p == owned.Path {
				currentProxy = strings.TrimSpace(h.Proxy)
			} else if strings.TrimSpace(h.Proxy) != "" {
				siblingCount++
			}
		}
		break
	}
	if currentProxy == "" || normalizeProxyTarget(currentProxy) != normalizeProxyTarget(owned.Target) {
		_ = m.saveOwnedRoute(context.Background(), nil)
		m.invalidateTailscaleCache()
		msg := fmt.Sprintf("Tailscale Serve route was changed outside weft (found %q); cleared ownership without modifying Tailscale.", currentProxy)
		m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "warning", msg)
		st, serr := m.DesktopStatus(ctx)
		if serr == nil {
			st.Tailscale.ServeError = msg
		}
		return st, serr
	}
	// Separate 15s context for off command; avoid wiping sibling subpath handlers!
	offCtx, offCancel := context.WithTimeout(baseCtx, 15*time.Second)
	defer offCancel()
	var offArgs []string
	if siblingCount > 0 {
		offArgs = []string{"serve", "--https=" + strconv.Itoa(owned.HTTPSPort), "--set-path=" + owned.Path, "off"}
	} else {
		offArgs = []string{"serve", "--https=" + strconv.Itoa(owned.HTTPSPort), "off"}
	}
	if _, err := runner.Run(offCtx, bin, offArgs...); err != nil {
		m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "error", err.Error())
		return DesktopStatus{}, fmt.Errorf("tailscale serve off failed: %w", err)
	}
	_ = m.saveOwnedRoute(context.Background(), nil)
	m.invalidateTailscaleCache()
	m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "ok", fmt.Sprintf("https=%d", owned.HTTPSPort))
	return m.DesktopStatus(ctx)
}
