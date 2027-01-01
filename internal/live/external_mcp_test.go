package live

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func extCall(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, method, path, body, nil)
}

func extMCPPost(t *testing.T, h http.Handler, host, token, body string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "http://"+host+extPath, strings.NewReader(body))
	r.Host = host
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if mutate != nil {
		mutate(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestExternalMCPDefaultOffAndNonLoopbackRefused(t *testing.T) {
	s, _ := server(t)
	t.Cleanup(s.Close)

	w := extCall(t, s, http.MethodGet, "/live/external-mcp", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var st extStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Enabled || st.Running {
		t.Fatalf("expected default off, got enabled=%v running=%v", st.Enabled, st.Running)
	}
	if st.Addr != extDefaultAddr {
		t.Fatalf("default addr = %q, want %q", st.Addr, extDefaultAddr)
	}
	if st.Token != "" {
		t.Fatal("token must not be returned while disabled")
	}

	// Requests while disabled are refused.
	rw := extMCPPost(t, s.ext, extDefaultAddr, "anything", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil)
	if rw.Code != http.StatusNotFound {
		t.Fatalf("disabled POST status = %d, want 404", rw.Code)
	}

	for _, bad := range []string{"0.0.0.0:29417", "[::]:29417", "192.168.1.10:29417", "example.com:29417", "127.0.0.1:80", "127.0.0.1:99999"} {
		body, _ := json.Marshal(map[string]any{"enabled": true, "addr": bad})
		bw := extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", string(body))
		if bw.Code != http.StatusBadRequest {
			t.Errorf("addr %q: status = %d, want 400 (%s)", bad, bw.Code, bw.Body.String())
		}
	}
}

func TestExternalMCPAuthRotateAndTokenPermissions(t *testing.T) {
	s, _ := server(t)
	t.Cleanup(s.Close)

	w := extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", `{"enabled":true,"addr":"127.0.0.1:0"}`)
	// Port 0 is rejected by ValidateLoopbackAddr (must be 1024..65535); use an ephemeral port in range.
	if w.Code != http.StatusBadRequest {
		t.Fatalf("port 0 expected 400, got %d", w.Code)
	}
	addr := "127.0.0.1:" + strconv.Itoa(freePort(t))
	body, _ := json.Marshal(map[string]any{"enabled": true, "addr": addr})
	w = extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	var st extStatus
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || !st.Running || st.Token == "" {
		t.Fatalf("unexpected enabled status: %+v", st)
	}

	// Token file must exist with 0600 permissions.
	tokPath := filepath.Join(s.cfg.State, extTokenFile)
	fi, err := os.Stat(tokPath)
	if err != nil {
		t.Fatalf("token file missing: %v", err)
	}
	if perm := fi.Mode().Perm(); runtime.GOOS != "windows" && perm != 0o600 {
		t.Fatalf("token file perm = %o, want 0600", perm)
	}

	// Missing and wrong bearer tokens -> 401.
	for name, tok := range map[string]string{"missing": "", "wrong": "wrong-token"} {
		rw := extMCPPost(t, s.ext, addr, tok, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil)
		if rw.Code != http.StatusUnauthorized {
			t.Errorf("%s token: status = %d, want 401", name, rw.Code)
		}
	}

	// Valid token -> 200 over real TCP listener.
	resp, err := httpPostJSON("http://"+addr+extPath, addr, st.Token, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if err != nil {
		t.Fatalf("live listener ping failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid token status = %d, want 200", resp.StatusCode)
	}

	// Rotate token -> old token immediately rejected, new token works.
	oldTok := st.Token
	rw := extCall(t, s, http.MethodPost, "/live/external-mcp/rotate", `{}`)
	if rw.Code != http.StatusOK {
		t.Fatalf("rotate failed: %d %s", rw.Code, rw.Body.String())
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Token == "" || st.Token == oldTok {
		t.Fatal("rotate did not produce a new token")
	}
	if w := extMCPPost(t, s.ext, addr, oldTok, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("old token after rotate: status = %d, want 401", w.Code)
	}
	if w := extMCPPost(t, s.ext, addr, st.Token, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil); w.Code != http.StatusOK {
		t.Fatalf("new token after rotate: status = %d, want 200", w.Code)
	}
}

func TestExternalMCPHostHeaderAndFunnelRefusal(t *testing.T) {
	s, _ := server(t)
	t.Cleanup(s.Close)

	port := freePort(t)
	addr := "127.0.0.1:" + strconv.Itoa(port)
	tsHost := "my-mac.tailnet.ts.net"
	body, _ := json.Marshal(map[string]any{"enabled": true, "addr": addr, "tailscaleHost": tsHost})
	w := extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	var st extStatus
	_ = json.Unmarshal(w.Body.Bytes(), &st)

	// Spoofed Host headers -> 403.
	for _, badHost := range []string{"evil.example.com", "evil.example.com:" + strconv.Itoa(port), "127.0.0.1:9999", "other.tailnet.ts.net", "my-mac.tailnet.ts.net:9999"} {
		rw := extMCPPost(t, s.ext, badHost, st.Token, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil)
		if rw.Code != http.StatusForbidden {
			t.Errorf("host %q: status = %d, want 403", badHost, rw.Code)
		}
	}

	// Browser headers -> 403.
	for name, mut := range map[string]func(*http.Request){
		"Origin":         func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"Sec-Fetch-Site": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"Funnel":         func(r *http.Request) { r.Header.Set("Tailscale-Funnel-Request", "?1") },
	} {
		rw := extMCPPost(t, s.ext, tsHost, st.Token, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, mut)
		if rw.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403", name, rw.Code)
		}
	}

	// Allowed hosts -> 200.
	for _, okHost := range []string{addr, "localhost:" + strconv.Itoa(port), tsHost, tsHost + ":443"} {
		rw := extMCPPost(t, s.ext, okHost, st.Token, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, nil)
		if rw.Code != http.StatusOK {
			t.Errorf("allowed host %q: status = %d, want 200 (%s)", okHost, rw.Code, rw.Body.String())
		}
	}
}

func TestExternalMCPToolAllowlist(t *testing.T) {
	s, _ := server(t)
	t.Cleanup(s.Close)

	port := freePort(t)
	addr := "127.0.0.1:" + strconv.Itoa(port)
	body, _ := json.Marshal(map[string]any{"enabled": true, "addr": addr})
	w := extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	var st extStatus
	_ = json.Unmarshal(w.Body.Bytes(), &st)

	lw := extMCPPost(t, s.ext, addr, st.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, nil)
	if lw.Code != http.StatusOK {
		t.Fatalf("tools/list failed: %d %s", lw.Code, lw.Body.String())
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(lw.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(resp.Result.Tools))
	for _, tool := range resp.Result.Tools {
		got = append(got, tool.Name)
	}
	want := []string{"page_read", "page_picture", "page_audit", "selection_get", "feedback_wait", "resolve_picks"}
	if !slices.Equal(got, want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}

	// Ensure disallowed shell/git/file-write tools cannot be invoked.
	for _, forbidden := range []string{"page_run", "git_commit", "terminal", "file_write", "run_start", "weft_state"} {
		cw := extMCPPost(t, s.ext, addr, st.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+forbidden+`","arguments":{}}}`, nil)
		if !bytes.Contains(cw.Body.Bytes(), []byte(`"error"`)) {
			t.Errorf("forbidden tool %q unexpectedly succeeded: %s", forbidden, cw.Body.String())
		}
	}
}

func TestExternalMCPConcurrentFeedbackWaitSameJSONRPCID(t *testing.T) {
	s, _ := server(t)
	t.Cleanup(s.Close)

	port := freePort(t)
	addr := "127.0.0.1:" + strconv.Itoa(port)
	body, _ := json.Marshal(map[string]any{"enabled": true, "addr": addr})
	w := extCall(t, s, http.MethodPost, "/live/external-mcp/toggle", string(body))
	if w.Code != http.StatusOK {
		t.Fatalf("enable failed: %d %s", w.Code, w.Body.String())
	}
	var st extStatus
	_ = json.Unmarshal(w.Body.Bytes(), &st)

	// Start 3 concurrent feedback_wait clients all using identical JSON-RPC numeric id: 1.
	const clients = 3
	type result struct {
		status int
		body   string
		err    error
	}
	results := make([]result, clients)
	var wg sync.WaitGroup
	ctxA, cancelA := context.WithCancel(t.Context())
	defer cancelA()

	for i := range clients {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			ctx := t.Context()
			if idx == 0 {
				ctx = ctxA
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+extPath, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"feedback_wait","arguments":{"seconds":5}}}`))
			if err != nil {
				results[idx].err = err
				return
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+st.Token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				results[idx].err = err
				return
			}
			defer resp.Body.Close()
			b, rerr := io.ReadAll(resp.Body)
			results[idx] = result{status: resp.StatusCode, body: string(b), err: rerr}
		}(i)
	}

	// Wait until all 3 waiters are registered.
	deadline := time.Now().Add(2 * time.Second)
	for s.ext.board.waits() < clients && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.ext.board.waits(); got != clients {
		t.Fatalf("waiting count = %d, want %d", got, clients)
	}

	// Cancel client 0: clients 1 and 2 must remain waiting (no collision / cross-cancellation).
	cancelA()
	deadline = time.Now().Add(2 * time.Second)
	for s.ext.board.waits() != clients-1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := s.ext.board.waits(); got != clients-1 {
		t.Fatalf("after cancelling client 0, waiting count = %d, want %d", got, clients-1)
	}

	// Submit design feedback: both remaining waiters receive it with id: 1.
	pw := extCall(t, s, http.MethodPost, "/live/external-mcp/picks", `{"submit":true,"message":"Tighten padding","picks":[{"id":"p1","tag":"button","selector":".cta","text":"Buy"}]}`)
	if pw.Code != http.StatusOK {
		t.Fatalf("picks submit failed: %d %s", pw.Code, pw.Body.String())
	}

	wg.Wait()
	for _, idx := range []int{1, 2} {
		r := results[idx]
		if r.err != nil {
			t.Fatalf("client %d error: %v", idx, r.err)
		}
		if r.status != http.StatusOK {
			t.Fatalf("client %d status = %d, want 200: %s", idx, r.status, r.body)
		}
		if !strings.Contains(r.body, `"id":1`) || !strings.Contains(r.body, "Tighten padding") || !strings.Contains(r.body, `\"p1\"`) {
			t.Errorf("client %d unexpected body: %s", idx, r.body)
		}
		if strings.Contains(r.body, `"isError":true`) {
			t.Errorf("client %d got error result: %s", idx, r.body)
		}
	}

	// Resolve pick and confirm selection_get is empty.
	rw := extMCPPost(t, s.ext, addr, st.Token, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"resolve_picks","arguments":{"ids":["p1"]}}}`, nil)
	if rw.Code != http.StatusOK || !strings.Contains(rw.Body.String(), `\"resolved\":1`) {
		t.Fatalf("resolve_picks unexpected: %d %s", rw.Code, rw.Body.String())
	}
	sw := extMCPPost(t, s.ext, addr, st.Token, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"selection_get","arguments":{}}}`, nil)
	if sw.Code != http.StatusOK || !strings.Contains(sw.Body.String(), "Nothing is picked") {
		t.Fatalf("selection_get after resolve unexpected: %d %s", sw.Code, sw.Body.String())
	}
}

func httpPostJSON(url, host, token, body string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}
