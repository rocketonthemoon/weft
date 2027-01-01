package remote

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/store"
)

// Crockford base32 alphabet (excludes I, L, O, U to prevent visual confusion).
var crockfordEncoding = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// GeneratePairingCode generates an 8-character CSPRNG Crockford base32 pairing code (40 bits exact, zero modulo bias).
func GeneratePairingCode() (string, error) {
	var b [5]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return crockfordEncoding.EncodeToString(b[:]), nil
}

// NormalizePairingCode uppercases and strips whitespace/dashes, returning ("", false) if invalid.
func NormalizePairingCode(raw string) (string, bool) {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == ' ' || r == '-' || r == '_' {
			continue
		}
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", r) {
			return "", false
		}
		b.WriteRune(r)
	}
	s := b.String()
	if len(s) != PairingCodeLen {
		return "", false
	}
	return s, true
}

// GenerateToken returns a 256-bit random base64url token and its lowercase hex SHA-256 hash.
func GenerateToken() (raw string, hashHex string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	return raw, HashToken(raw), nil
}

// HashToken returns the lowercase hex SHA-256 digest of a raw token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// HashWords returns the lowercase hex SHA-256 digest of normalized gate words.
func HashWords(words string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(words)))
	return hex.EncodeToString(sum[:])
}

// FormatMaskedID returns a short safe identifier for UI display.
func FormatMaskedID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:4] + "…" + id[len(id)-4:]
}

// ValidateLoopbackAddr strictly accepts only 127.0.0.1:<port> or [::1]:<port> with port in 1024..65535.
// Wildcard binds (0.0.0.0, [::]), hostnames, and non-loopback IPs are rejected.
func ValidateLoopbackAddr(addr string) (host string, port int, err error) {
	h, pStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", 0, fmt.Errorf("invalid listen address %q: %w", addr, err)
	}
	ip := net.ParseIP(h)
	if ip == nil || ip.IsUnspecified() || !ip.IsLoopback() {
		return "", 0, fmt.Errorf("remote server must bind to loopback only (got %q)", h)
	}
	p, err := strconv.Atoi(pStr)
	if err != nil || p < MinPort || p > MaxPort {
		return "", 0, fmt.Errorf("remote port must be between %d and %d (got %q)", MinPort, MaxPort, pStr)
	}
	return ip.String(), p, nil
}

// isHTTPS reports whether the request arrived over TLS or via Tailscale Serve on HTTPS. What X-Forwarded-Proto says only
// decides whether the cookie is for HTTPS alone; Handler has already refused every name that is not this computer's.
func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// isTrustedHost reports whether host (optionally with :port) equals r.Host or matches the known local Tailscale DNS hostname.
func isTrustedHost(host string, r *http.Request, trustedTailscaleHost string) bool {
	h := strings.TrimSpace(strings.ToLower(host))
	if h == "" {
		return false
	}
	if strings.EqualFold(h, strings.TrimSpace(r.Host)) {
		return true
	}
	tsHost := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(trustedTailscaleHost)), ".")
	if tsHost == "" {
		return false
	}
	if h == tsHost {
		return true
	}
	if onlyHost, _, err := net.SplitHostPort(h); err == nil && onlyHost == tsHost {
		return true
	}
	return false
}

// checkSameOrigin validates Origin and Sec-Fetch-Site strictly against r.Host (or the known local Tailscale DNS hostname over HTTPS).
// Arbitrary caller-supplied X-Forwarded-Host headers are NEVER trusted.
func checkSameOrigin(r *http.Request, trustedTailscaleHost string) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	o := strings.TrimSpace(r.Header.Get("Origin"))
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" {
		return false
	}
	return isTrustedHost(u.Host, r, trustedTailscaleHost)
}

// checkCSRF enforces X-Weft-Remote: 1 plus Origin / Sec-Fetch-Site validation on state-changing remote POSTs.
func checkCSRF(r *http.Request, trustedTailscaleHost string) bool {
	if r.Header.Get(CSRFHeader) != "1" {
		return false
	}
	return checkSameOrigin(r, trustedTailscaleHost)
}

// ExtractBearer reads only an Authorization: Bearer <token> credential (never a cookie), or "" if there is none.
func ExtractBearer(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// HostAllowed reports whether a request's Host header (host or host:port) names this listener and nothing else:
// a loopback name or IP on the bound port, or the one configured Tailscale DNS name (bare, on the bound port, or on 443
// as Tailscale Serve sends it). It defeats DNS rebinding: an attacker's hostname never matches.
func HostAllowed(hostport string, boundPort int, tailscaleHost string) bool {
	h := strings.ToLower(strings.TrimSpace(hostport))
	if h == "" {
		return false
	}
	name, port := h, ""
	if n, p, err := net.SplitHostPort(h); err == nil {
		name, port = n, p
	} else if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		name = h[1 : len(h)-1]
	} else if strings.Contains(h, ":") && net.ParseIP(h) == nil {
		return false // a malformed host:port
	}
	if ts := strings.TrimSuffix(strings.TrimSpace(strings.ToLower(tailscaleHost)), "."); ts != "" && strings.TrimSuffix(name, ".") == ts {
		return port == "" || port == "443" || port == strconv.Itoa(boundPort)
	}
	if port != strconv.Itoa(boundPort) {
		return false
	}
	if name == "localhost" {
		return true
	}
	ip := net.ParseIP(name)
	return ip != nil && ip.IsLoopback() && !ip.IsUnspecified()
}

// knownHost reports whether a request names this computer: a loopback name, or its name in the tailnet. Any port will do, as
// Tailscale Serve and a forwarded port have their own. A page of another site can point its own name here (DNS rebinding), but
// not one of these: only Tailscale gives out names under ts.net.
func knownHost(hostport string, names ...string) bool {
	h := strings.ToLower(strings.TrimSpace(hostport))
	if n, _, err := net.SplitHostPort(h); err == nil {
		h = n
	}
	h = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(h, "["), "]"), ".")
	if h == "" {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	if strings.Contains(h, ":") {
		return false
	}
	return h == "localhost" || strings.HasSuffix(h, ".ts.net") || slices.ContainsFunc(names, func(n string) bool {
		return h == strings.TrimSuffix(strings.ToLower(strings.TrimSpace(n)), ".")
	})
}

// IsTailscaleFunnel reports whether the request came through Tailscale Funnel (the public internet) rather than
// through Tailscale Serve (the tailnet only). Funnel marks every request with Tailscale-Funnel-Request.
func IsTailscaleFunnel(r *http.Request) bool {
	_, ok := r.Header[http.CanonicalHeaderKey("Tailscale-Funnel-Request")]
	return ok
}

// extractToken reads a device token from Authorization: Bearer <token> or the weft_remote_session cookie.
func extractToken(r *http.Request) string {
	if tok := ExtractBearer(r); tok != "" {
		return tok
	}
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

// setSessionCookie sets the HttpOnly, SameSite=Strict device session cookie (Secure on HTTPS).
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   365 * 24 * 60 * 60,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

// deviceView converts a store.RemoteDevice into a safe public Device struct.
func deviceView(d store.RemoteDevice) Device {
	return Device{
		ID:        d.ID,
		MaskedID:  FormatMaskedID(d.ID),
		Label:     d.Label,
		Scope:     d.Scope,
		State:     d.State,
		Addr:      d.Addr,
		UserAgent: d.UA,
		CreatedAt: d.CreatedAt,
		LastSeen:  d.LastSeen,
		RevokedAt: d.RevokedAt,
	}
}

// auditLog appends JSONL entries to <stateDir>/logs/remote-audit.jsonl (0600) and mirrors them to SQLite remote_audit.
type auditLog struct {
	mu    sync.Mutex
	path  string
	store *store.Store
	now   func() time.Time
}

func newAuditLog(stateDir string, st *store.Store, now func() time.Time) *auditLog {
	p := ""
	if stateDir != "" {
		p = filepath.Join(stateDir, "logs", "remote-audit.jsonl")
	}
	return &auditLog{path: p, store: st, now: now}
}

func (a *auditLog) Record(ctx context.Context, actor, action, target, result, detail string) {
	ts := a.now().UnixMilli()
	row := store.RemoteAuditRow{
		TS:     ts,
		Actor:  actor,
		Action: action,
		Target: target,
		Result: result,
		Detail: detail,
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.path != "" {
		if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err == nil {
			f, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				line, merr := json.Marshal(AuditEntry{
					At:     ts,
					Actor:  actor,
					Action: action,
					Target: target,
					Result: result,
					Detail: detail,
				})
				if merr == nil {
					_, _ = f.Write(append(line, '\n'))
				}
				_ = f.Close()
			}
		}
	}
	if a.store != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		_, _ = a.store.AppendRemoteAudit(ctx, row)
	}
}

func (a *auditLog) FilePath() string {
	return a.path
}

// pendingRequest tracks an unapproved pairing submission strictly in memory.
type pendingRequest struct {
	id        string
	label     string
	addr      string
	ua        string
	pollHash  string
	createdAt int64
	expiresAt int64
	state     string // pending, approved, denied, expired
	token     string // returned once on approval poll
	device    *MeResponse
}

var errBadPort = errors.New("port must be between 1024 and 65535")
