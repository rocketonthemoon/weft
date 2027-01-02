package remote

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type slowHost struct{ *fakeHost }
type endless struct{}

func (endless) Read(p []byte) (int, error) {
	time.Sleep(5 * time.Millisecond)
	return len(p), nil
}
func (endless) Close() error { return nil }

func (slowHost) HandedFile(context.Context, string, int, int) (OpenedFile, error) {
	film := "\x00\x00\x00\x20ftypisom" + strings.Repeat("x", 600)
	return OpenedFile{Name: "f.mp4", Size: 1 << 40, Reader: struct {
		io.Reader
		io.Closer
	}{io.MultiReader(strings.NewReader(film), endless{}), endless{}}}, nil
}

// A device that loses its access gets no more of a film that is on its way.
func TestRevokeAndLockEndADownload(t *testing.T) {
	for _, how := range []string{"revoke", "lock"} {
		mgr, _, host, _, _ := newTestEnv(t)
		tok, id := pairAndApprove(t, mgr, ScopeRead, "phone")
		mgr.cfg.Host = slowHost{host}
		srv := httptest.NewServer(mgr.Handler())
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/remote/api/thread/file?threadId=t1&entryId=4&idx=0", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.CopyN(io.Discard, res.Body, 1<<16); err != nil || res.StatusCode != 200 {
			t.Fatal(how, res.StatusCode, n, err)
		}
		if how == "revoke" {
			_, err = mgr.RevokeDevice(t.Context(), id)
		} else {
			_, err = mgr.Lock(t.Context(), "desktop")
		}
		if err != nil {
			t.Fatal(err)
		}
		if n, err := io.CopyN(io.Discard, res.Body, 64<<20); err == nil {
			t.Errorf("after %s another %d bytes came", how, n)
		}
		_ = res.Body.Close()
		srv.CloseClientConnections()
		srv.Close()
	}
}

func TestStrangersDoNotFillTheAuditLog(t *testing.T) {
	mgr, st, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	for range 300 {
		if rr := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": "AAAA0000", "label": "x"}, nil); rr.Code != http.StatusForbidden {
			t.Fatal(rr.Code)
		}
	}
	if rows, _ := st.RemoteAudit(t.Context(), 200); len(rows) > pairIPRateMax+5 {
		t.Error(len(rows), "rows")
	}
	if err := os.WriteFile(mgr.AuditFilePath(), make([]byte, maxAuditBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.audit.Record(t.Context(), "a", "b", "c", "d", "e")
	if i, err := os.Stat(mgr.AuditFilePath()); err != nil || i.Size() > 1000 {
		t.Error("the log goes on and on", i, err)
	}
}

func TestReaderGetsNoNonce(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	reader, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	approver, _ := pairAndApprove(t, mgr, ScopeApprove, "phone")
	host.mu.Lock()
	host.state.PendingGates = []GateView{{ProjectID: 1, ThreadID: "t1", EntryID: 1, Words: "run", Choices: []GateChoice{{ID: "a", Name: "Allow", Kind: "allow_once"}}}}
	host.mu.Unlock()
	for tok, want := range map[string]bool{reader: false, approver: true} {
		rr := doReq(mgr.Handler(), http.MethodGet, "/remote/api/state", tok, nil, nil)
		if body := rr.Body.String(); !strings.Contains(body, `"allow_once"`) || strings.Contains(body, `"nonce"`) != want {
			t.Errorf("nonce %v: %s", want, body)
		}
	}
}
