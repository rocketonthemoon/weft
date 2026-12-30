package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		"/Applications/Tailscale.app/Contents/MacOS/Tailscale",
		"/opt/homebrew/bin/tailscale",
		"/usr/local/bin/tailscale",
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", exec.ErrNotFound
}

func (osTailscaleRunner) Run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return out, fmt.Errorf("%s: %w", msg, err)
		}
		return out, err
	}
	return out, nil
}

// ownedServeRoute tracks the exact Tailscale Serve route created by weft so disabling never resets external config.
type ownedServeRoute struct {
	Host      string `json:"host"`
	HTTPSPort int    `json:"httpsPort"`
	Path      string `json:"path"`
	Target    string `json:"target"`
}

func normalizeProxyTarget(raw string) string {
	s := strings.TrimSpace(strings.TrimRight(raw, "/"))
	return strings.ToLower(s)
}

func tailscaleStatusWithRunner(ctx context.Context, runner TailscaleRunner, port int, owned *ownedServeRoute) TailscaleStatus {
	if port <= 0 {
		port = DefaultPort
	}
	if runner == nil {
		runner = osTailscaleRunner{}
	}
	desiredTarget := fmt.Sprintf("http://127.0.0.1:%d", port)
	httpsPort := 443
	if owned != nil && owned.HTTPSPort > 0 {
		httpsPort = owned.HTTPSPort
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
		BackendState string `json:"BackendState"`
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
	hostPort := ""
	if host != "" {
		hostPort = fmt.Sprintf("%s:%d", host, httpsPort)
	}
	// Check Funnel on any matching host:port entry.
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
				st.ServeURL = fmt.Sprintf("https://%s:%d", host, httpsPort)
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
	return tailscaleStatusWithRunner(ctx, osTailscaleRunner{}, port, nil)
}

// readOwnedRoute loads the persisted Tailscale Serve ownership marker from SQLite remote_settings.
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

// SetTailscaleServe enables or disables the weft-owned Tailscale Serve route (desktop-only!).
// It NEVER runs `tailscale serve reset` and NEVER enables Funnel.
func (m *Manager) SetTailscaleServe(ctx context.Context, enabled bool, httpsPort int) (DesktopStatus, error) {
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

	bin, err := runner.LookPath()
	if err != nil {
		return DesktopStatus{}, errors.New("Tailscale is not installed on this computer")
	}

	if enabled {
		st := tailscaleStatusWithRunner(ctx, runner, localPort, owned)
		if !st.Running || st.Hostname == "" {
			return DesktopStatus{}, errors.New("Tailscale is not running or signed in")
		}
		if st.ServeConflict {
			m.audit.Record(ctx, "desktop", "tailscale/serve", target, "conflict", st.ServeTarget)
			return DesktopStatus{}, fmt.Errorf("cannot enable: %s", st.ServeError)
		}
		// Never enable Funnel — strictly `tailscale serve --bg --https=<port> http://127.0.0.1:<localPort>`.
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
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
		if err := m.saveOwnedRoute(ctx, route); err != nil {
			return DesktopStatus{}, err
		}
		m.audit.Record(ctx, "desktop", "tailscale/serve", target, "ok", fmt.Sprintf("https=%d", httpsPort))
		return m.DesktopStatus(ctx)
	}

	// Disable: NEVER run `tailscale serve reset`. Only turn off our exact owned route if unmodified externally.
	if owned == nil {
		return DesktopStatus{}, errors.New("no weft-managed Tailscale Serve route to turn off")
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	serveOut, err := runner.Run(cctx, bin, "serve", "status", "--json")
	if err != nil {
		return DesktopStatus{}, fmt.Errorf("could not verify Tailscale Serve status: %w", err)
	}
	var sv rawServeStatus
	if err := json.Unmarshal(serveOut, &sv); err != nil {
		return DesktopStatus{}, fmt.Errorf("could not parse Tailscale Serve status: %w", err)
	}
	hostPort := fmt.Sprintf("%s:%d", strings.ToLower(strings.TrimSuffix(owned.Host, ".")), owned.HTTPSPort)
	currentProxy := ""
	for k, entry := range sv.Web {
		if strings.EqualFold(k, hostPort) {
			if h, ok := entry.Handlers[owned.Path]; ok {
				currentProxy = strings.TrimSpace(h.Proxy)
			}
			break
		}
	}
	if currentProxy == "" || normalizeProxyTarget(currentProxy) != normalizeProxyTarget(owned.Target) {
		_ = m.saveOwnedRoute(ctx, nil)
		msg := fmt.Sprintf("Tailscale Serve route was changed outside weft (found %q); cleared ownership without modifying Tailscale.", currentProxy)
		m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "warning", msg)
		st, serr := m.DesktopStatus(ctx)
		if serr == nil {
			st.Tailscale.ServeError = msg
		}
		return st, serr
	}
	// Safely remove ONLY our exact HTTPS port route.
	if _, err := runner.Run(cctx, bin, "serve", "--https="+strconv.Itoa(owned.HTTPSPort), "off"); err != nil {
		m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "error", err.Error())
		return DesktopStatus{}, fmt.Errorf("tailscale serve off failed: %w", err)
	}
	_ = m.saveOwnedRoute(ctx, nil)
	m.audit.Record(ctx, "desktop", "tailscale/unserve", owned.Target, "ok", fmt.Sprintf("https=%d", owned.HTTPSPort))
	return m.DesktopStatus(ctx)
}
