package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/rocketonthemoon/weft/internal/store"
)

type fakeHost struct {
	mu          sync.Mutex
	state       RemoteState
	thread      ThreadDetail
	gate        GateView
	hasGate     bool
	diffs       []RawDiff
	png         []byte
	shotErr     error
	answers     []GateAnswerInput
	stopped     []string
	newThreads  []string
	sentPrompts []string
	opened      []string
}

func (f *fakeHost) State(context.Context) (RemoteState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, nil
}

func (f *fakeHost) OpenProject(_ context.Context, folder string) (RemoteState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = append(f.opened, folder)
	return f.state, nil
}

func (f *fakeHost) Thread(_ context.Context, id string, redact bool) (ThreadDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := f.thread
	if f.hasGate {
		g := f.gate
		g.Words, _ = RedactText(g.Words, redact)
		cp.Gates = []GateView{g}
	}
	return cp, nil
}

func (f *fakeHost) PendingGate(_ context.Context, projectID int64, threadID string, entryID int, _ bool) (GateView, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasGate || f.gate.ProjectID != projectID || f.gate.ThreadID != threadID || f.gate.EntryID != entryID {
		return GateView{}, false, nil
	}
	return f.gate, true, nil
}

func (f *fakeHost) AnswerGate(_ context.Context, in GateAnswerInput) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, in)
	f.hasGate = false
	return nil
}

func (f *fakeHost) StopThread(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	return nil
}

func (f *fakeHost) NewThread(_ context.Context, agentID, text string) (ThreadSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newThreads = append(f.newThreads, agentID+":"+text)
	return ThreadSummary{ID: "t-new", Agent: agentID, Title: text, Status: "starting"}, nil
}

func (f *fakeHost) SendThread(_ context.Context, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sentPrompts = append(f.sentPrompts, id+":"+text)
	return nil
}

func (f *fakeHost) Diffs(_ context.Context, _ string) ([]RawDiff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.diffs, nil
}

func (f *fakeHost) Screenshot(context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.shotErr != nil {
		return nil, f.shotErr
	}
	return f.png, nil
}

func newTestEnv(t *testing.T) (*Manager, *store.Store, *fakeHost, *time.Time, string) {
	t.Helper()
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "weft.db")
	st, err := store.Open(t.Context(), dbFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	host := &fakeHost{
		state: RemoteState{
			Project:    &store.Project{ID: 1, Name: "demo", Folder: "/tmp/demo"},
			Projects:   []store.Project{{ID: 1, Name: "demo", Folder: "/tmp/demo"}},
			Threads:    []ThreadSummary{{ID: "t1", Title: "Fix bug", Status: "asking", Pending: true, PendingGates: 1}},
			AppRunning: true,
		},
		thread: ThreadDetail{
			Thread:  ThreadSummary{ID: "t1", Title: "Fix bug", Status: "asking"},
			Entries: []EntryView{{ID: 1, Type: "user", Text: "hello"}},
		},
		gate: GateView{
			ProjectID:   1,
			ThreadID:    "t1",
			EntryID:     7,
			Kind:        "permission",
			Action:      "Run go test",
			Command:     "go test ./...",
			Words:       "Run go test ./...",
			WordsSHA256: HashWords("Run go test ./..."),
			Choices: []GateChoice{
				{ID: "yes", Name: "Allow", Kind: "allow_once"},
				{ID: "always", Name: "Always allow", Kind: "allow_always"},
				{ID: "no", Name: "Reject", Kind: "reject_once"},
			},
		},
		hasGate: true,
	}
	pngStub := []byte{0x89, 0x50, 0x4e, 0x47}
	ui := fstest.MapFS{
		"remote.html":           {Data: []byte("<html>remote pwa</html>")},
		"live.html":             {Data: []byte("<html>DESKTOP SECRET</html>")},
		"manifest.webmanifest":  {Data: []byte(`{"name":"weft remote"}`)},
		"remote-icon.svg":       {Data: []byte(`<svg></svg>`)},
		"apple-touch-icon.png":  {Data: pngStub},
		"icon-192.png":          {Data: pngStub},
		"icon-512.png":          {Data: pngStub},
		"icon-512-maskable.png": {Data: pngStub},
		"sw.js":                 {Data: []byte(`self.addEventListener("fetch", () => {});`)},
		"assets/app.js":         {Data: []byte("console.log('remote')")},
	}
	mgr, err := New(Config{
		Store:    st,
		StateDir: dir,
		UI:       ui,
		Host:     host,
		Now:      func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(mgr.Close)
	return mgr, st, host, &now, dir
}

func doReq(h http.Handler, method, target, token string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPost {
		req.Header.Set(CSRFHeader, "1")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func pairAndApprove(t *testing.T, mgr *Manager, scope, label string) (string, string) {
	t.Helper()
	h := mgr.Handler()
	st, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rr := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{
		"code":  st.Pairing.Code,
		"label": label,
	}, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("pair submit = %d %s", rr.Code, rr.Body.String())
	}
	var pr PairResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &pr); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.DecidePairing(t.Context(), pr.PendingID, true, label, scope); err != nil {
		t.Fatal(err)
	}
	ps := doReq(h, http.MethodGet, "/remote/api/pair/status?id="+pr.PendingID, pr.PollToken, nil, nil)
	if ps.Code != http.StatusOK {
		t.Fatalf("pair status = %d %s", ps.Code, ps.Body.String())
	}
	var resp PairStatusResponse
	if err := json.Unmarshal(ps.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.State != "approved" || resp.Token == "" || resp.Device == nil {
		t.Fatalf("unexpected pair status: %+v", resp)
	}
	return resp.Token, resp.Device.ID
}

func TestLoopbackOnlyBind(t *testing.T) {
	for _, bad := range []string{
		"0.0.0.0:4747",
		"[::]:4747",
		"192.168.1.5:4747",
		"localhost:4747",
		"127.0.0.1:80",
		"127.0.0.1:70000",
		":4747",
	} {
		if _, _, err := ValidateLoopbackAddr(bad); err == nil {
			t.Errorf("expected ValidateLoopbackAddr(%q) to fail", bad)
		}
	}
	for _, good := range []string{"127.0.0.1:4747", "[::1]:4747", "127.0.0.1:1024", "127.0.0.1:65535"} {
		if _, _, err := ValidateLoopbackAddr(good); err != nil {
			t.Errorf("expected ValidateLoopbackAddr(%q) to succeed, got %v", good, err)
		}
	}
	mgr, _, _, _, _ := newTestEnv(t)
	if err := mgr.ListenOn("0.0.0.0:4747"); err == nil {
		t.Fatal("ListenOn accepted 0.0.0.0")
	}
	if err := mgr.ListenOn("127.0.0.1:0"); err == nil {
		t.Fatal("ListenOn accepted port 0")
	}
}

func TestPWAIsolationNeverServesDesktopUI(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	for _, tc := range []struct {
		path string
		code int
		want string
	}{
		{"/", http.StatusOK, "remote pwa"},
		{"/remote.html", http.StatusOK, "remote pwa"},
		{"/manifest.webmanifest", http.StatusOK, "weft remote"},
		{"/remote-icon.svg", http.StatusOK, "<svg>"},
		{"/apple-touch-icon.png", http.StatusOK, "PNG"},
		{"/icon-192.png", http.StatusOK, "PNG"},
		{"/icon-512.png", http.StatusOK, "PNG"},
		{"/icon-512-maskable.png", http.StatusOK, "PNG"},
		{"/sw.js", http.StatusOK, "addEventListener"},
		{"/assets/app.js", http.StatusOK, "remote"},
		{"/live.html", http.StatusNotFound, ""},
		{"/live/state", http.StatusNotFound, ""},
		{"/agent/mcp", http.StatusNotFound, ""},
	} {
		rr := doReq(h, http.MethodGet, tc.path, "", nil, nil)
		if rr.Code != tc.code {
			t.Errorf("GET %s = %d, want %d", tc.path, rr.Code, tc.code)
		}
		if tc.want != "" && !strings.Contains(rr.Body.String(), tc.want) {
			t.Errorf("GET %s body %q missing %q", tc.path, rr.Body.String(), tc.want)
		}
		if strings.Contains(rr.Body.String(), "DESKTOP SECRET") {
			t.Fatalf("GET %s leaked live.html!", tc.path)
		}
	}
}

func TestPairingLockoutExpiryTrustAndTokenHashing(t *testing.T) {
	mgr, st, _, now, _ := newTestEnv(t)
	h := mgr.Handler()

	// Start pairing and burn code with 5 failed attempts globally.
	st1, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(st1.Pairing.Code) != PairingCodeLen {
		t.Fatalf("code length = %d, want %d", len(st1.Pairing.Code), PairingCodeLen)
	}
	for i := range MaxPairingFails {
		rr := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": "00000000", "label": "bad"}, nil)
		want := http.StatusForbidden
		if i == MaxPairingFails-1 {
			want = http.StatusTooManyRequests
		}
		if rr.Code != want {
			t.Fatalf("fail #%d code = %d, want %d", i+1, rr.Code, want)
		}
	}
	// Even the real code now fails because it was burned.
	rr := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": st1.Pairing.Code, "label": "late"}, nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("burned code accepted: %d", rr.Code)
	}

	// Expiry after 5 minutes.
	st2, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(PairingTTL + time.Second)
	rr = doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": st2.Pairing.Code, "label": "expired"}, nil)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expired code accepted: %d", rr.Code)
	}

	// Valid pairing waits for explicit desktop Trust confirmation; default scope is "read".
	st3, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	spaced := st3.Pairing.Code[:4] + "-" + strings.ToLower(st3.Pairing.Code[4:])
	rr = doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": spaced, "label": "iPhone"}, nil)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("valid pair = %d %s", rr.Code, rr.Body.String())
	}
	var pr PairResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &pr)
	// Still pending until desktop approves!
	ps := doReq(h, http.MethodGet, "/remote/api/pair/status?id="+pr.PendingID, pr.PollToken, nil, nil)
	var pendingResp PairStatusResponse
	_ = json.Unmarshal(ps.Body.Bytes(), &pendingResp)
	if pendingResp.State != "pending" || pendingResp.Token != "" {
		t.Fatalf("expected pending without token, got %+v", pendingResp)
	}
	// Trust with empty scope -> defaults to "read".
	if _, err := mgr.DecidePairing(t.Context(), pr.PendingID, true, "My iPhone", ""); err != nil {
		t.Fatal(err)
	}
	// HTTPS reverse proxy sets Secure cookie.
	ps = doReq(h, http.MethodGet, "/remote/api/pair/status?id="+pr.PendingID, pr.PollToken, nil, map[string]string{
		"X-Forwarded-Proto": "https",
	})
	var approvedResp PairStatusResponse
	_ = json.Unmarshal(ps.Body.Bytes(), &approvedResp)
	if approvedResp.State != "approved" || approvedResp.Token == "" || approvedResp.Device.Scope != ScopeRead {
		t.Fatalf("unexpected approved response: %+v", approvedResp)
	}
	setCookie := ps.Header().Get("Set-Cookie")
	for _, part := range []string{"weft_remote_session=", "HttpOnly", "SameSite=Strict", "Secure"} {
		if !strings.Contains(setCookie, part) {
			t.Errorf("Set-Cookie %q missing %q", setCookie, part)
		}
	}
	// Polling a second time must NOT re-emit the raw token.
	ps2 := doReq(h, http.MethodGet, "/remote/api/pair/status?id="+pr.PendingID, pr.PollToken, nil, nil)
	var again PairStatusResponse
	_ = json.Unmarshal(ps2.Body.Bytes(), &again)
	if again.Token != "" {
		t.Fatal("raw token was delivered more than once")
	}
	// Verify ONLY SHA-256 hash is stored in SQLite, never raw token.
	dev, ok, err := st.RemoteDeviceByID(t.Context(), approvedResp.Device.ID)
	if err != nil || !ok {
		t.Fatalf("device missing in store: %v %v", ok, err)
	}
	if dev.TokenHash == approvedResp.Token || dev.TokenHash != HashToken(approvedResp.Token) {
		t.Fatalf("token hash mismatch: stored=%q", dev.TokenHash)
	}
}

func TestCSRFAndScopes(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	approveTok, _ := pairAndApprove(t, mgr, ScopeApprove, "approver")
	promptTok, _ := pairAndApprove(t, mgr, ScopePrompt, "prompter")

	// Missing X-Weft-Remote header rejected.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/stop", approveTok, map[string]string{"id": "t1"}, map[string]string{CSRFHeader: ""}); rr.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF header = %d, want 403", rr.Code)
	}
	// Cross-site Origin / Sec-Fetch-Site rejected.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/stop", approveTok, map[string]string{"id": "t1"}, map[string]string{
		"Origin": "https://evil.example",
	}); rr.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/stop", approveTok, map[string]string{"id": "t1"}, map[string]string{
		"Sec-Fetch-Site": "cross-site",
	}); rr.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site = %d, want 403", rr.Code)
	}

	// Read scope can read state, denied on approve/prompt actions.
	if rr := doReq(h, http.MethodGet, "/remote/api/state", readTok, nil, nil); rr.Code != http.StatusOK {
		t.Fatalf("read /state = %d", rr.Code)
	}
	for _, path := range []string{"/remote/api/project/open", "/remote/api/thread/stop", "/remote/api/thread/new", "/remote/api/thread/send"} {
		if rr := doReq(h, http.MethodPost, path, readTok, map[string]string{"id": "t1", "folder": "/tmp/demo", "text": "hi"}, nil); rr.Code != http.StatusForbidden {
			t.Errorf("read scope POST %s = %d, want 403", path, rr.Code)
		}
	}

	// Approve scope can open project and stop thread, denied on prompt actions.
	if rr := doReq(h, http.MethodPost, "/remote/api/project/open", approveTok, map[string]string{"folder": "/tmp/demo"}, nil); rr.Code != http.StatusOK {
		t.Fatalf("approve /project/open = %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/stop", approveTok, map[string]string{"id": "t1"}, nil); rr.Code != http.StatusOK {
		t.Fatalf("approve /thread/stop = %d %s", rr.Code, rr.Body.String())
	}
	for _, path := range []string{"/remote/api/thread/new", "/remote/api/thread/send"} {
		if rr := doReq(h, http.MethodPost, path, approveTok, map[string]string{"id": "t1", "text": "hi"}, nil); rr.Code != http.StatusForbidden {
			t.Errorf("approve scope POST %s = %d, want 403", path, rr.Code)
		}
	}

	// Prompt scope can create and send threads.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/new", promptTok, map[string]string{"text": "build feature"}, nil); rr.Code != http.StatusOK {
		t.Fatalf("prompt /thread/new = %d %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", promptTok, map[string]string{"id": "t1", "text": "continue"}, nil); rr.Code != http.StatusOK {
		t.Fatalf("prompt /thread/send = %d %s", rr.Code, rr.Body.String())
	}
}

func TestNonceSingleUseReplayRaceAndTOCTOU(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tokA, _ := pairAndApprove(t, mgr, ScopeApprove, "phoneA")
	tokB, _ := pairAndApprove(t, mgr, ScopeApprove, "phoneB")

	// Fetch thread as phoneA to mint nonces.
	rr := doReq(h, http.MethodGet, "/remote/api/thread?id=t1", tokA, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET thread = %d %s", rr.Code, rr.Body.String())
	}
	var detail ThreadDetail
	_ = json.Unmarshal(rr.Body.Bytes(), &detail)
	if len(detail.Gates) != 1 {
		t.Fatalf("expected 1 gate, got %d", len(detail.Gates))
	}
	// allow_always MUST have been stripped!
	for _, c := range detail.Gates[0].Choices {
		if c.Kind == "allow_always" || c.ID == "always" {
			t.Fatalf("allow_always leaked in gate choices: %+v", detail.Gates[0].Choices)
		}
	}
	nonce := detail.Gates[0].Choices[0].Nonce

	// Wrong device cannot consume phoneA's nonce.
	if rr := doReq(h, http.MethodPost, "/remote/api/gate/answer", tokB, map[string]string{"nonce": nonce}, nil); rr.Code != http.StatusConflict {
		t.Fatalf("other device used nonce = %d, want 409", rr.Code)
	}

	// Concurrent double-tap: exactly one wins, second gets 409.
	var okCount, conflictCount atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			r := doReq(h, http.MethodPost, "/remote/api/gate/answer", tokA, map[string]string{"nonce": nonce}, nil)
			switch r.Code {
			case http.StatusOK:
				okCount.Add(1)
			case http.StatusConflict:
				conflictCount.Add(1)
			}
		})
	}
	wg.Wait()
	if okCount.Load() != 1 || conflictCount.Load() != 1 {
		t.Fatalf("double-tap counts: ok=%d conflict=%d, want 1 and 1", okCount.Load(), conflictCount.Load())
	}

	// TOCTOU: if gate words change after nonce minting, reject answer!
	host.mu.Lock()
	host.hasGate = true
	host.gate.Words = "Run rm -rf /"
	host.gate.WordsSHA256 = HashWords("Run rm -rf /")
	host.mu.Unlock()
	rr = doReq(h, http.MethodGet, "/remote/api/thread?id=t1", tokA, nil, nil)
	_ = json.Unmarshal(rr.Body.Bytes(), &detail)
	nonce2 := detail.Gates[0].Choices[0].Nonce
	host.mu.Lock()
	host.gate.Words = "Run DIFFERENT command"
	host.gate.WordsSHA256 = HashWords("Run DIFFERENT command")
	host.mu.Unlock()
	if rr := doReq(h, http.MethodPost, "/remote/api/gate/answer", tokA, map[string]string{"nonce": nonce2}, nil); rr.Code != http.StatusConflict {
		t.Fatalf("TOCTOU changed gate = %d, want 409", rr.Code)
	}
}

func TestHardDeniesEvenInPromptScope(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "prompt-phone")

	for _, action := range []string{
		"SetAccess(full)", "weft:always", "allow_always", "disallow",
		"git/trust", "settings", "agents/save", "agents/remove",
		"history/forget", "history/empty-trash", "remote/device", "schedule",
	} {
		if !IsHardDeniedAction(action) {
			t.Errorf("expected IsHardDeniedAction(%q) == true", action)
		}
	}
	if !IsGateActionForbidden("terminal", "term-1", "risky") {
		t.Error("expected terminal stdin to existing session to be forbidden")
	}
	if !IsGateActionForbidden("file_write", "", "full") {
		t.Error("expected full access to be forbidden")
	}

	// Submitting allow_always directly to gate/answer returns 403.
	if rr := doReq(h, http.MethodPost, "/remote/api/gate/answer", tok, map[string]string{"nonce": "abc", "choice": "allow_always"}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("allow_always POST = %d, want 403", rr.Code)
	}

	// Forbidden gates are filtered from thread responses.
	host.mu.Lock()
	host.hasGate = true
	host.gate.Forbidden = true
	host.mu.Unlock()
	rr := doReq(h, http.MethodGet, "/remote/api/thread?id=t1", tok, nil, nil)
	var detail ThreadDetail
	_ = json.Unmarshal(rr.Body.Bytes(), &detail)
	if len(detail.Gates) != 0 {
		t.Fatalf("expected forbidden gate to be hidden, got %+v", detail.Gates)
	}
}

func TestLockPersistsAcrossRestartAndRevokesWS(t *testing.T) {
	dir := t.TempDir()
	dbFile := filepath.Join(dir, "weft.db")
	st, err := store.Open(t.Context(), dbFile)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := New(Config{Store: st, StateDir: dir, Host: &fakeHost{}})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := pairAndApprove(t, mgr, ScopeApprove, "phone")
	defer mgr.Close()
	// Pick a free ephemeral loopback port (port >= 1024).
	tmpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ephemAddr := tmpLn.Addr().String()
	_ = tmpLn.Close()
	if err := mgr.ListenOn(ephemAddr); err != nil {
		t.Fatal(err)
	}
	wsCtx, wsCancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer wsCancel()
	conn, _, err := websocket.Dial(wsCtx, "ws://"+mgr.BoundAddr()+"/remote/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + tok}},
	})
	if err != nil {
		t.Fatalf("ws dial failed: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	if _, err := mgr.Lock(t.Context(), "phone"); err != nil {
		t.Fatal(err)
	}
	_, msg, err := conn.Read(wsCtx)
	if err != nil || !strings.Contains(string(msg), `"locked"`) {
		t.Fatalf("expected locked WS push, got %q err=%v", string(msg), err)
	}
	mgr.Close()
	_ = st.Close()

	// Simulate full process restart: lock state MUST persist!
	st2, err := store.Open(t.Context(), dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st2.Close() }()
	mgr2, err := New(Config{Store: st2, StateDir: dir, Host: &fakeHost{}})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr2.Close()
	h2 := mgr2.Handler()
	if rr := doReq(h2, http.MethodGet, "/remote/api/state", tok, nil, nil); rr.Code != http.StatusLocked {
		t.Fatalf("after restart /state = %d, want 423 Locked", rr.Code)
	}
	if rr := doReq(h2, http.MethodGet, "/remote/api/me", tok, nil, nil); rr.Code != http.StatusOK {
		t.Fatalf("after restart /me = %d, want 200", rr.Code)
	} else {
		var me MeResponse
		_ = json.Unmarshal(rr.Body.Bytes(), &me)
		if !me.Locked {
			t.Fatal("expected me.Locked == true after restart")
		}
	}
	// Desktop unlock restores access.
	if _, err := mgr2.Unlock(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rr := doReq(h2, http.MethodGet, "/remote/api/state", tok, nil, nil); rr.Code != http.StatusOK {
		t.Fatalf("after unlock /state = %d, want 200", rr.Code)
	}
}

func TestRedactionAndDiffTruncation(t *testing.T) {
	// Assemble synthetic prefixes at runtime so secret scanners don't flag redaction test fixtures.
	samples := []string{
		"AKIA" + "IOSFODNN7EXAMPLE",
		"ghp_" + strings.Repeat("a", 32),
		"sk-ant-" + "api03-" + strings.Repeat("b", 24),
		"sk-proj-" + strings.Repeat("c", 32),
		"sk_" + "live_" + strings.Repeat("1", 24),
		"xoxb-" + "1234567890-" + "abcdefghij",
		"Authorization: " + "Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9",
		"password=supersecretvalue123",
		"api_key: 'mysecretapikey999'",
		"https://admin:hunter2@db.internal/app",
		"https://example.com/hook?token=abcdef123456",
		"-----BEGIN RSA " + "PRIVATE KEY-----\nMIIEpAIBAAKCAQEA...\n-----END RSA " + "PRIVATE KEY-----",
	}
	for _, s := range samples {
		out, redacted := RedactText(s, true)
		if !redacted {
			t.Errorf("expected secret to be redacted: %q -> %q", s, out)
		}
		if strings.Contains(out, "AKIAIOSFODNN7EXAMPLE") || strings.Contains(out, "hunter2") || strings.Contains(out, "supersecretvalue123") || strings.Contains(out, "MIIEpAIBAAKCAQEA") {
			t.Errorf("secret leaked in redacted output: %q -> %q", s, out)
		}
	}
	// Bidi invisible characters are exposed via agent.Plain even when secret regexes don't fire.
	bidi, _ := RedactText("echo hi\u202Eevil", true)
	if !strings.Contains(bidi, "U+202E") {
		t.Errorf("expected bidi override to be surfaced: %q", bidi)
	}
	// Risky paths are masked entirely.
	envPatch, envRed, _ := RedactDiff(".env.local", "+FOO=bar\n", 120, true)
	if !envRed || strings.Contains(envPatch, "FOO=bar") {
		t.Fatalf(".env diff leaked: %q", envPatch)
	}
	// Safe template paths are not treated as risky.
	if IsRiskyPath(".env.example") {
		t.Error(".env.example should not be flagged as risky")
	}
	// Diff truncation caps lines.
	var big strings.Builder
	for i := range 200 {
		fmt.Fprintf(&big, "+line %d\n", i)
	}
	_, _, trunc := RedactDiff("main.go", big.String(), 40, true)
	if !trunc {
		t.Fatal("expected diff to be truncated")
	}
}

func TestScreenshotOptInAndAuditLog(t *testing.T) {
	mgr, _, host, _, dir := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopeRead, "viewer")

	// Default OFF -> 403.
	if rr := doReq(h, http.MethodGet, "/remote/api/screenshot", tok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("screenshot default OFF = %d, want 403", rr.Code)
	}
	// Enable screenshots, no window -> 409.
	on := true
	if _, err := mgr.SetPrefs(t.Context(), nil, &on, nil, nil); err != nil {
		t.Fatal(err)
	}
	host.shotErr = ErrNoWindow
	if rr := doReq(h, http.MethodGet, "/remote/api/screenshot", tok, nil, nil); rr.Code != http.StatusConflict {
		t.Fatalf("screenshot noWindow = %d, want 409", rr.Code)
	}
	// With PNG bytes -> 200 image/png.
	host.shotErr = nil
	host.png = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	rr := doReq(h, http.MethodGet, "/remote/api/screenshot", tok, nil, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("screenshot = %d %q", rr.Code, rr.Header().Get("Content-Type"))
	}

	// Append-only audit JSONL file exists with 0600 permissions.
	auditPath := filepath.Join(dir, "logs", "remote-audit.jsonl")
	info, err := os.Stat(auditPath)
	if err != nil {
		t.Fatalf("audit file missing: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("audit file mode = %o, want 0600", info.Mode().Perm())
	}
	data, _ := os.ReadFile(auditPath)
	if !strings.Contains(string(data), `"action":"screenshot"`) {
		t.Fatalf("audit log missing screenshot entry: %s", string(data))
	}
	// Tailscale check is always safe and returns exact serveCmd.
	ts := CheckTailscale(t.Context(), 4747)
	if ts.ServeCmd != "tailscale serve --bg http://127.0.0.1:4747" {
		t.Fatalf("unexpected serveCmd: %q", ts.ServeCmd)
	}
}
