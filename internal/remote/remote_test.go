package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/store"
)

type fakeHost struct {
	files       map[string]string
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
	sentImages  []ImageAttachment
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

// A film of 200 bytes and a text with a key in it.
func (f *fakeHost) HandedFile(_ context.Context, threadID string, entryID, idx int) (OpenedFile, error) {
	film := append([]byte{0, 0, 0, 0x20}, []byte("ftypisom")...)
	film = append(film, bytes.Repeat([]byte{7}, 188)...)
	text := []byte("API_KEY=abcdef1234567890abcdef\nhello\n")
	switch {
	case threadID != "t1" || entryID != 4:
		return OpenedFile{}, os.ErrNotExist
	case idx == 0:
		return OpenedFile{Name: "a film.mp4", Size: 200, Reader: seekable{bytes.NewReader(film)}}, nil
	case idx == 1:
		return OpenedFile{Name: "notes.txt", Size: int64(len(text)), Reader: seekable{bytes.NewReader(text)}, Temp: true}, nil
	}
	return OpenedFile{}, ErrForbiddenPath
}

type seekable struct{ *bytes.Reader }

func (seekable) Close() error { return nil }

func (f *fakeHost) SiteIcon(_ context.Context, threadID, site string) ([]byte, string, error) {
	switch {
	case threadID != "t1":
	case site == "logo.example.com":
		return []byte("logo"), "image/png", nil
	case site == "plain.example.com":
		return nil, "", nil
	}
	return nil, "", os.ErrNotExist
}

func (f *fakeHost) ThreadImage(_ context.Context, threadID string, entryID, idx int, step bool) ([]byte, string, error) {
	if step != (entryID == 3) {
		return nil, "", os.ErrNotExist
	}
	if threadID == "t1" && (entryID == 1 || entryID == 3) && idx == 0 {
		return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}, "image/png", nil
	}
	if threadID == "t1" && entryID == 2 && idx == 0 {
		return []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), "image/svg+xml", nil
	}
	return nil, "", os.ErrNotExist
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

func (f *fakeHost) StopSub(_ context.Context, id, sub string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id+"/"+sub)
	return nil
}

func (f *fakeHost) Printed(_ context.Context, id string, entry int, _ bool) (string, error) {
	return fmt.Sprintf("%s %d", id, entry), nil
}

func (f *fakeHost) StopThread(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	return nil
}

func (f *fakeHost) RefreshQuota(_ context.Context, id string, _ bool) (ThreadUsageResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	pct := 42.0
	return ThreadUsageResponse{
		Told: true,
		Thread: ThreadSummary{
			ID:     id,
			Status: "idle",
			Used:   32000,
			Size:   200000,
			Quota: &agent.Quota{Pools: []agent.Pool{{
				ID:     "plan",
				Label:  "Plan",
				Meters: []agent.Meter{{ID: "5h", Label: "5-hour window", Percent: &pct, Status: "ok"}},
			}}},
		},
	}, nil
}

func (f *fakeHost) SetThreadOption(_ context.Context, id, option, value string, _ bool) (ThreadSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ThreadSummary{
		ID:     id,
		Status: "idle",
		Options: []agent.Option{{
			ID:       option,
			Name:     "Model",
			Category: "model",
			Value:    value,
			Values:   []agent.OptionValue{{Value: value, Name: value}},
		}},
	}, nil
}

func (f *fakeHost) SetThreadAccess(_ context.Context, id, access string, _ bool) (ThreadSummary, error) {
	if access == agent.Full {
		return ThreadSummary{}, ErrForbiddenAction
	}
	return ThreadSummary{ID: id, Status: "idle", Access: access}, nil
}

func (f *fakeHost) NewThread(_ context.Context, agentID, text string, images []ImageAttachment, files []string) (ThreadSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newThreads = append(f.newThreads, agentID+":"+text+strings.Join(files, ","))
	f.sentImages = append(f.sentImages, images...)
	return ThreadSummary{ID: "t-new", Agent: agentID, Title: text, Status: "starting"}, nil
}

func (f *fakeHost) SendThread(_ context.Context, id, text string, images []ImageAttachment, files []string, now bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	flag := ""
	if now {
		flag = "[now]"
	}
	f.sentPrompts = append(f.sentPrompts, id+":"+text+strings.Join(files, ",")+flag)
	f.sentImages = append(f.sentImages, images...)
	return nil
}

func (f *fakeHost) QueueTake(_ context.Context, id string, waiting int, _ bool) (TakenMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sentPrompts = append(f.sentPrompts, fmt.Sprintf("queue:%s:%d:edit", id, waiting))
	return TakenMessage{Text: "what waited"}, nil
}

func (f *fakeHost) QueueAction(_ context.Context, id string, waiting int, send bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	action := "take"
	if send {
		action = "send"
	}
	f.sentPrompts = append(f.sentPrompts, fmt.Sprintf("queue:%s:%d:%s", id, waiting, action))
	return nil
}

func (f *fakeHost) ListFiles(_ context.Context, query string) ([]FileItem, error) {
	all := []FileItem{{Path: "src/app.ts"}, {Path: "README.md"}, {Path: ".env.local", Risky: true}}
	if query == "" {
		return all, nil
	}
	var out []FileItem
	for _, it := range all {
		if strings.Contains(strings.ToLower(it.Path), strings.ToLower(query)) {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeHost) ReadProjectImage(_ context.Context, relPath string) ([]byte, error) {
	switch relPath {
	case "shots/landing.png":
		return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}, nil
	case "shots/icon.svg":
		return []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>"), nil
	case "shots/huge.png":
		return nil, ErrProjectImageTooLarge
	default:
		return nil, os.ErrNotExist
	}
}

func (f *fakeHost) ReadThreadReferencedImage(_ context.Context, threadID, absPath string) ([]byte, error) {
	if threadID != "t1" {
		return nil, os.ErrNotExist
	}
	switch absPath {
	case "/Users/alice/Desktop/Screenshot 2026-12-30 at 15.10.22.png":
		return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}, nil
	case "/Users/alice/Desktop/icon.svg":
		return []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), nil
	case "/Users/alice/Desktop/unreferenced.png", "/etc/outside.png":
		return nil, ErrForbiddenPath
	default:
		return nil, os.ErrNotExist
	}
}

func (f *fakeHost) ReadDocument(_ context.Context, threadID, filePath string, _ int64) ([]byte, string, error) {
	if threadID != "" {
		if threadID == "t1" && filePath == "/Users/alice/Desktop/notes.md" {
			return []byte("# Notes\n\nAPI key: sk-ant-abcdefghijklmnop1234\n"), "notes.md", nil
		}
		return nil, "", ErrForbiddenPath
	}
	switch filePath {
	case "docs/guide.md":
		return []byte("# Guide\n\ntoken=ghp_123456789012345678901234\n"), "guide.md", nil
	case "docs/report.pdf":
		return []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n"), "report.pdf", nil
	case "docs/fake.pdf":
		return []byte("<html>not a pdf</html>"), "fake.pdf", nil
	case "docs/spec.docx":
		return []byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}, "spec.docx", nil
	default:
		return nil, "", os.ErrNotExist
	}
}

func (f *fakeHost) OpenFile(ctx context.Context, threadID, filePath string) (OpenedFile, error) {
	if of, ok := f.plain(filePath); ok {
		return of, nil
	}
	// Synthetic large/generic fixtures so >10 MiB and >100 MiB tests run instantly in memory.
	pngHdr := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R'}
	pdfHdr := []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\n")
	docxHdr := []byte{'P', 'K', 0x03, 0x04, 0x14, 0x00, 0x00, 0x00}
	if threadID == "" {
		switch filePath {
		case "shots/big.png":
			return OpenedFile{Name: "big.png", Size: InlineFileMaxBytes + 4096, Reader: io.NopCloser(bytes.NewReader(pngHdr))}, nil
		case "shots/huge.png":
			return OpenedFile{Name: "huge.png", Size: DownloadFileMaxBytes + 4096, Reader: io.NopCloser(bytes.NewReader(pngHdr))}, nil
		case "docs/big.pdf":
			return OpenedFile{Name: "big.pdf", Size: InlineFileMaxBytes + 4096, Reader: io.NopCloser(bytes.NewReader(pdfHdr))}, nil
		case "docs/big.docx":
			return OpenedFile{Name: "big.docx", Size: InlineFileMaxBytes + 4096, Reader: io.NopCloser(bytes.NewReader(docxHdr))}, nil
		case "exports/archive.zip":
			return OpenedFile{Name: "archive.zip", Size: 12, Reader: io.NopCloser(bytes.NewReader([]byte("PK\x03\x04zipdata!")))}, nil
		case "exports/data.csv":
			return OpenedFile{Name: "data.csv", Size: 8, Reader: io.NopCloser(bytes.NewReader([]byte("a,b\n1,2\n")))}, nil
		}
		switch strings.ToLower(filepath.Ext(filePath)) {
		case ".png", ".jpg", ".jpeg", ".webp", ".svg":
			b, err := f.ReadProjectImage(ctx, filePath)
			if err != nil {
				return OpenedFile{}, err
			}
			return OpenedFile{Name: filepath.Base(filePath), Size: int64(len(b)), Reader: io.NopCloser(bytes.NewReader(b))}, nil
		default:
			b, name, err := f.ReadDocument(ctx, "", filePath, DownloadFileMaxBytes)
			if err != nil {
				return OpenedFile{}, err
			}
			return OpenedFile{Name: name, Size: int64(len(b)), Reader: io.NopCloser(bytes.NewReader(b))}, nil
		}
	}
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".svg":
		b, err := f.ReadThreadReferencedImage(ctx, threadID, filePath)
		if err != nil {
			return OpenedFile{}, err
		}
		return OpenedFile{Name: filepath.Base(filePath), Size: int64(len(b)), Reader: io.NopCloser(bytes.NewReader(b))}, nil
	default:
		b, name, err := f.ReadDocument(ctx, threadID, filePath, DownloadFileMaxBytes)
		if err != nil {
			return OpenedFile{}, err
		}
		return OpenedFile{Name: name, Size: int64(len(b)), Reader: io.NopCloser(bytes.NewReader(b))}, nil
	}
}

func (f *fakeHost) SaveUpload(_ context.Context, name string, data []byte) (UploadResult, error) {
	return UploadResult{Path: ".weft/uploads/" + name, Name: name, Size: len(data)}, nil
}

func (f *fakeHost) ListFolders(_ context.Context, _ string) (FolderListResponse, error) {
	return FolderListResponse{
		Current: "/Users/dev/projects",
		Parent:  "/Users/dev",
		CanGoUp: true,
		Entries: []FolderEntry{{Name: "demo", Path: "/Users/dev/projects/demo"}},
	}, nil
}

func (f *fakeHost) CreateProject(_ context.Context, parent, name string) (RemoteState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := parent + "/" + name
	f.state.Project = &store.Project{ID: 99, Folder: p, Name: name}
	return f.state, nil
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
		"sw.js":                 {Data: []byte(`const build = "__BUILD__"; self.addEventListener("fetch", () => {});`)},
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
	req.Host = "127.0.0.1:4747"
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

func TestPhoneLearnsOfANewBuild(t *testing.T) {
	sw := func(page string) string {
		m := &Manager{cfg: Config{UI: fstest.MapFS{"remote.html": {Data: []byte(page)}, "sw.js": {Data: []byte(`const C = "shell-__BUILD__"`)}}}}
		mux := http.NewServeMux()
		m.mountPWA(mux)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
		return rr.Body.String()
	}
	one := sw("/assets/remote-1.js")
	if strings.Contains(one, "__BUILD__") || one != sw("/assets/remote-1.js") || one == sw("/assets/remote-2.js") {
		t.Fatalf("the worker is not one for each build: %s", one)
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
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/new", promptTok, map[string]string{"agentId": "a1"}, nil); rr.Code != http.StatusOK {
		t.Fatalf("blank /thread/new = %d %s", rr.Code, rr.Body.String())
	}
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
	// Tailscale check is always safe and returns a serve command targeting loopback.
	ts := tailscaleStatusWithRunner(t.Context(), osTailscaleRunner{}, 4747, nil, 0)
	if !strings.Contains(ts.ServeCmd, "http://127.0.0.1:4747") || !strings.HasPrefix(ts.ServeCmd, "tailscale serve --bg") {
		t.Fatalf("unexpected serveCmd: %q", ts.ServeCmd)
	}
}

type fakeTSRunner struct {
	mu          sync.Mutex
	installed   bool
	statusJSON  string
	serveJSON   string
	calls       [][]string
	onServeArgs func(args []string)
}

func (r *fakeTSRunner) LookPath() (string, error) {
	if !r.installed {
		return "", os.ErrNotExist
	}
	return "/usr/local/bin/tailscale", nil
}

func (r *fakeTSRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, append([]string(nil), args...))
	if len(args) >= 2 && args[0] == "status" && args[1] == "--json" {
		return []byte(r.statusJSON), nil
	}
	if len(args) >= 3 && args[0] == "serve" && args[1] == "status" && args[2] == "--json" {
		return []byte(r.serveJSON), nil
	}
	if r.onServeArgs != nil {
		r.onServeArgs(args)
	}
	return []byte("{}"), nil
}

func TestTailscaleEnvSetsBeCLI(t *testing.T) {
	got := tailscaleEnv([]string{"PATH=/usr/bin:/bin", "TAILSCALE_BE_CLI=0", "HOME=/Users/test"})
	var count int
	var last string
	for _, entry := range got {
		if strings.HasPrefix(entry, "TAILSCALE_BE_CLI=") {
			count++
			last = entry
		}
	}
	if count != 1 || last != "TAILSCALE_BE_CLI=1" {
		t.Fatalf("expected single TAILSCALE_BE_CLI=1, got count=%d last=%q in %v", count, last, got)
	}
}

func TestTailscaleServeOwnershipConflictAndSafety(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	runner := &fakeTSRunner{
		installed:  true,
		statusJSON: `{"BackendState":"Running","CertDomains":["mac.tail123.ts.net"],"Self":{"DNSName":"mac.tail123.ts.net.","HostName":"mac"}}`,
		serveJSON:  `{}`,
	}
	runner.onServeArgs = func(args []string) {
		if slices.Contains(args, "reset") {
			t.Errorf("tailscale serve reset MUST NEVER be called: %v", args)
		}
		if slices.Contains(args, "off") {
			runner.serveJSON = `{}`
		} else {
			runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:4747"}}}}}`
		}
	}

	mgr, err := New(Config{Store: st, StateDir: dir, Host: &fakeHost{}, Tailscale: runner})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// 1. Refuse overwrite when / already points to another service.
	runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9999"}}}}}`
	if _, err := mgr.SetTailscaleServe(t.Context(), true, 443); err == nil {
		t.Fatal("expected conflict error when / serves another app")
	}
	stConflict, _ := mgr.DesktopStatus(t.Context())
	if !stConflict.Tailscale.ServeConflict || stConflict.Tailscale.ServeTarget != "http://127.0.0.1:9999" {
		t.Fatalf("expected serve conflict status, got %+v", stConflict.Tailscale)
	}

	// 2. Enable when clear -> saves ownership marker and reports ServeActive/ServeOwned.
	runner.serveJSON = `{}`
	stOn, err := mgr.SetTailscaleServe(t.Context(), true, 443)
	if err != nil {
		t.Fatalf("enable tailscale serve failed: %v", err)
	}
	if !stOn.Tailscale.ServeActive || !stOn.Tailscale.ServeOwned || stOn.Tailscale.ServeURL != "https://mac.tail123.ts.net" {
		t.Fatalf("unexpected enabled tailscale status: %+v", stOn.Tailscale)
	}

	// 3. Detect Funnel warning if AllowFunnel is enabled externally (after cache expires).
	runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:4747"}}}},"AllowFunnel":{"mac.tail123.ts.net:443":true}}`
	mgr.invalidateTailscaleCache()
	stFunnel, _ := mgr.DesktopStatus(t.Context())
	if !stFunnel.Tailscale.FunnelEnabled {
		t.Fatalf("expected FunnelEnabled warning: %+v", stFunnel.Tailscale)
	}

	// 4. Warn on local port mismatch while still owned.
	newPort := 4848
	stMismatch, err := mgr.SetPrefs(t.Context(), nil, nil, nil, &newPort)
	if err != nil {
		t.Fatal(err)
	}
	if stMismatch.Tailscale.ServeError == "" {
		t.Fatalf("expected port mismatch warning, got %+v", stMismatch.Tailscale)
	}

	// 5. External modification clears ownership marker WITHOUT calling `serve off` or `reset`.
	runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8080"}}}}}`
	callsBefore := len(runner.calls)
	stExt, err := mgr.SetTailscaleServe(t.Context(), false, 443)
	if err != nil {
		t.Fatalf("disable after external modification errored: %v", err)
	}
	if stExt.Tailscale.ServeOwned || stExt.Tailscale.ServeError == "" {
		t.Fatalf("expected ownership cleared with warning, got %+v", stExt.Tailscale)
	}
	for _, args := range runner.calls[callsBefore:] {
		if slices.Contains(args, "off") || slices.Contains(args, "reset") {
			t.Fatalf("must not touch external route, ran: %v", args)
		}
	}

	// 6. Clean enable + disable owned route uses `--https=443 off`, never `reset`.
	p4747 := 4747
	_, _ = mgr.SetPrefs(t.Context(), nil, nil, nil, &p4747)
	runner.serveJSON = `{}`
	if _, err := mgr.SetTailscaleServe(t.Context(), true, 443); err != nil {
		t.Fatal(err)
	}
	callsBeforeOff := len(runner.calls)
	if _, err := mgr.SetTailscaleServe(t.Context(), false, 443); err != nil {
		t.Fatal(err)
	}
	foundOff := false
	for _, args := range runner.calls[callsBeforeOff:] {
		if slices.Contains(args, "reset") {
			t.Fatalf("tailscale serve reset must never be called: %v", args)
		}
		if strings.Join(args, " ") == "serve --https=443 off" {
			foundOff = true
		}
	}
	if !foundOff {
		t.Fatalf("expected exact unserve cmd 'serve --https=443 off' in %v", runner.calls[callsBeforeOff:])
	}
}

func makePNGWithText(t *testing.T, w, h int, secretText string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	// Insert a tEXt chunk right before IEND (last 12 bytes).
	payload := append([]byte("Comment\x00"), []byte(secretText)...)
	var chunk bytes.Buffer
	_ = binary.Write(&chunk, binary.BigEndian, uint32(len(payload)))
	chunk.WriteString("tEXt")
	chunk.Write(payload)
	_ = binary.Write(&chunk, binary.BigEndian, uint32(0)) // dummy CRC (stripper drops by type)
	var out bytes.Buffer
	out.Write(raw[:len(raw)-12])
	out.Write(chunk.Bytes())
	out.Write(raw[len(raw)-12:])
	return out.Bytes()
}

func makeJPEGWithAPP1(t *testing.T, w, h int, exifSecret string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	// Insert APP1 segment right after SOI (FF D8).
	app1Data := append([]byte("Exif\x00\x00"), []byte(exifSecret)...)
	var seg bytes.Buffer
	seg.Write([]byte{0xff, 0xe1})
	_ = binary.Write(&seg, binary.BigEndian, uint16(len(app1Data)+2))
	seg.Write(app1Data)
	var out bytes.Buffer
	out.Write(raw[:2])
	out.Write(seg.Bytes())
	out.Write(raw[2:])
	return out.Bytes()
}

func makeWebPWithEXIF(secret string) []byte {
	var vp8x [10]byte
	vp8x[0] = 0x0c // EXIF + XMP flags set
	// width = 2 (stored as 1), height = 2 (stored as 1)
	vp8x[4] = 1
	vp8x[7] = 1
	exif := []byte(secret)
	var body bytes.Buffer
	body.WriteString("WEBP")
	body.WriteString("VP8X")
	_ = binary.Write(&body, binary.LittleEndian, uint32(len(vp8x)))
	body.Write(vp8x[:])
	body.WriteString("EXIF")
	_ = binary.Write(&body, binary.LittleEndian, uint32(len(exif)))
	body.Write(exif)
	if len(exif)&1 == 1 {
		body.WriteByte(0)
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}

func TestImageValidationStrippingAndRouteBodyLimit(t *testing.T) {
	mgr, _, host, _, dir := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "camera-phone")

	// Reject SVG, HTML, GIF, HEIC even if client spoofs mime: "image/png".
	for _, bad := range []struct {
		name string
		data []byte
	}{
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"html", []byte(`<!DOCTYPE html><html><body>hi</body></html>`)},
		{"gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")},
		{"heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00")},
	} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{
			"id":     "t1",
			"text":   "check",
			"images": []map[string]string{{"data": base64.StdEncoding.EncodeToString(bad.data), "mime": "image/png", "name": bad.name}},
		}, nil)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s spoofed as PNG returned %d, want 400: %s", bad.name, rr.Code, rr.Body.String())
		}
	}

	// Reject > 4 images.
	pngBytes := makePNGWithText(t, 4, 4, "GPS_SECRET_PNG")
	pngB64 := base64.StdEncoding.EncodeToString(pngBytes)
	five := make([]map[string]string, 5)
	for i := range five {
		five[i] = map[string]string{"data": pngB64, "mime": "image/png"}
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "images": five}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("5 images returned %d, want 400", rr.Code)
	}

	// Reject > 4096 dimension.
	hugePNG := makePNGWithText(t, 4100, 2, "ok")
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{
		"id": "t1", "images": []map[string]string{{"data": base64.StdEncoding.EncodeToString(hugePNG)}},
	}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("4100px image returned %d, want 400", rr.Code)
	}

	// Accept valid PNG + JPEG + WebP with empty text; verify metadata stripped and magic MIME sniffed!
	jpgBytes := makeJPEGWithAPP1(t, 8, 8, "GPS_SECRET_JPEG")
	webpBytes := makeWebPWithEXIF("GPS_SECRET_WEBP")
	rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{
		"id": "t1",
		"images": []map[string]string{
			{"data": pngB64, "mime": "image/jpeg", "name": "dir/shot.png"},
			{"data": base64.StdEncoding.EncodeToString(jpgBytes), "mime": "image/png", "name": "cam.jpg"},
			{"data": base64.StdEncoding.EncodeToString(webpBytes), "mime": "image/png", "name": "clip.webp"},
		},
	}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("valid images rejected: %d %s", rr.Code, rr.Body.String())
	}
	host.mu.Lock()
	got := append([]ImageAttachment(nil), host.sentImages...)
	host.mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("expected 3 images forwarded, got %d", len(got))
	}
	if got[0].Mime != "image/png" || got[1].Mime != "image/jpeg" || got[2].Mime != "image/webp" {
		t.Fatalf("MIME sniffing failed: %q, %q, %q", got[0].Mime, got[1].Mime, got[2].Mime)
	}
	for i, secret := range []string{"GPS_SECRET_PNG", "GPS_SECRET_JPEG", "GPS_SECRET_WEBP"} {
		dec, _ := base64.StdEncoding.DecodeString(got[i].Data)
		if bytes.Contains(dec, []byte(secret)) {
			t.Errorf("image %d leaked metadata %q after stripping", i, secret)
		}
	}
	if got[0].Name != "shot.png" {
		t.Errorf("expected basename shot.png, got %q", got[0].Name)
	}
	// Audit log records count + bytes only (no base64!).
	auditBytes, _ := os.ReadFile(filepath.Join(dir, "logs", "remote-audit.jsonl"))
	auditStr := string(auditBytes)
	if !strings.Contains(auditStr, "images=3 bytes=") || strings.Contains(auditStr, pngB64[:20]) {
		t.Fatalf("audit log format unexpected: %s", auditStr)
	}
	// Ensure non-image route still enforces 256 KiB cap (rejects >300 KiB payload).
	bigFolder := strings.Repeat("a", 300<<10)
	if rr := doReq(h, http.MethodPost, "/remote/api/project/open", tok, map[string]string{"folder": bigFolder}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("oversized non-image route returned %d, want 400", rr.Code)
	}
}

func TestFilesAgentsAndFoldersAPI(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "phone")
	hdr := map[string]string{"X-Weft-Remote": "1"}

	if rr := doReq(h, http.MethodGet, "/remote/api/files?q=app", tok, nil, nil); rr.Code != http.StatusOK {
		t.Fatalf("/remote/api/files = %d (%s)", rr.Code, rr.Body.String())
	} else if !strings.Contains(rr.Body.String(), "src/app.ts") {
		t.Fatalf("expected src/app.ts in files response: %s", rr.Body.String())
	}
	// Traversal / absolute / backslash / >10 files must be rejected cleanly.
	for _, bad := range [][]string{{"../etc/passwd"}, {"/etc/passwd"}, {"src\\a.ts"}, {"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k"}} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "text": "", "files": bad}, hdr)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad files %v, got %d (%s)", bad, rr.Code, rr.Body.String())
		}
	}
	// Files-only prompt works when path is valid.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "text": "", "files": []string{"src/app.ts"}}, hdr); rr.Code != http.StatusOK {
		t.Fatalf("files-only send = %d (%s)", rr.Code, rr.Body.String())
	}
	// Folder browse works for approve+ scope.
	if rr := doReq(h, http.MethodGet, "/remote/api/folders", tok, nil, nil); rr.Code != http.StatusOK {
		t.Fatalf("/remote/api/folders = %d (%s)", rr.Code, rr.Body.String())
	}
	// Project create rejects hidden/traversal/slash names.
	for _, badName := range []string{"", ".hidden", "../escape", "a/b", "a\\b"} {
		rr := doReq(h, http.MethodPost, "/remote/api/project/create", tok, map[string]string{"parent": "/Users/dev/projects", "name": badName}, hdr)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad folder name %q, got %d (%s)", badName, rr.Code, rr.Body.String())
		}
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/project/create", tok, map[string]string{"parent": "/Users/dev/projects", "name": "new-app"}, hdr); rr.Code != http.StatusOK {
		t.Fatalf("project create = %d (%s)", rr.Code, rr.Body.String())
	}
	// External file upload rejects traversal/blocked executables and accepts safe files.
	if rr := doReq(h, http.MethodPost, "/remote/api/file/upload", tok, map[string]string{"name": "payload.exe", "data": "AA=="}, hdr); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for blocked exe upload, got %d", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/file/upload", tok, map[string]string{"name": "../evil.txt", "data": "AA=="}, hdr); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal upload, got %d", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/file/upload", tok, map[string]string{"name": "notes.md", "data": "aGVsbG8="}, hdr); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), ".weft/uploads/notes.md") {
		t.Fatalf("safe upload = %d (%s)", rr.Code, rr.Body.String())
	}
}

func TestSubagentStripAndNoRemoteSpawn(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "phone")

	host.mu.Lock()
	host.thread.Parent = &SubagentSummary{ID: "p0", Title: "Main task", Status: "working"}
	host.thread.Children = []SubagentSummary{{ID: "c1", Title: "Helper", Status: "asking", Scope: []string{"internal/remote"}, PendingGates: 1}}
	host.mu.Unlock()

	rr := doReq(h, http.MethodGet, "/remote/api/thread?id=t1", tok, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET thread = %d", rr.Code)
	}
	var detail ThreadDetail
	if err := json.Unmarshal(rr.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Parent == nil || detail.Parent.ID != "p0" || len(detail.Children) != 1 || detail.Children[0].ID != "c1" {
		t.Fatalf("subagent strip fields missing: parent=%+v children=%+v", detail.Parent, detail.Children)
	}
	// Confirm NO remote subagent spawn endpoint exists.
	if rr := doReq(h, http.MethodPost, "/remote/api/subagents/new", tok, map[string]string{}, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("unexpected subagent spawn route status: %d", rr.Code)
	}
}

func TestHardeningSecurityAndEdgeCases(t *testing.T) {
	mgr, _, host, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "phone")

	// 1. Spoofed X-Forwarded-Host must NOT bypass CSRF / Origin check.
	rr := doReq(h, http.MethodPost, "/remote/api/thread/stop", tok, map[string]string{"id": "t1"}, map[string]string{
		"Origin":            "https://evil.example",
		"X-Forwarded-Proto": "https",
		"X-Forwarded-Host":  "evil.example",
	})
	if rr.Code != http.StatusForbidden {
		t.Fatalf("spoofed X-Forwarded-Host accepted: %d", rr.Code)
	}

	// 2. Directory listing on /assets/ returns 404.
	if rr := doReq(h, http.MethodGet, "/assets/", "", nil, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/ = %d, want 404", rr.Code)
	}

	// 3. DisallowUnknownFields and trailing JSON garbage rejected.
	rawUnknown := httptest.NewRequest(http.MethodPost, "/remote/api/thread/stop", strings.NewReader(`{"id":"t1","extra":1}`))
	rawUnknown.Host = "127.0.0.1:4747"
	rawUnknown.Header.Set("Content-Type", "application/json")
	rawUnknown.Header.Set(CSRFHeader, "1")
	rawUnknown.Header.Set("Authorization", "Bearer "+tok)
	recU := httptest.NewRecorder()
	h.ServeHTTP(recU, rawUnknown)
	if recU.Code != http.StatusBadRequest {
		t.Fatalf("unknown field accepted: %d", recU.Code)
	}
	rawTrail := httptest.NewRequest(http.MethodPost, "/remote/api/thread/stop", strings.NewReader(`{"id":"t1"}{"id":"t2"}`))
	rawTrail.Host = "127.0.0.1:4747"
	rawTrail.Header.Set("Content-Type", "application/json")
	rawTrail.Header.Set(CSRFHeader, "1")
	rawTrail.Header.Set("Authorization", "Bearer "+tok)
	recT := httptest.NewRecorder()
	h.ServeHTTP(recT, rawTrail)
	if recT.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON accepted: %d", recT.Code)
	}

	// 4. Sibling pending requests expire when first device is approved (1 code = 1 device).
	ps, err := mgr.StartPairing(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Invalid format does NOT burn global 5-fail counter.
	for range 6 {
		bad := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": "IO!@#", "label": "typo"}, nil)
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("invalid format status = %d, want 400", bad.Code)
		}
	}
	r1 := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": ps.Pairing.Code, "label": "tab1"}, nil)
	r2 := doReq(h, http.MethodPost, "/remote/api/pair", "", map[string]string{"code": ps.Pairing.Code, "label": "tab2"}, nil)
	if r1.Code != http.StatusAccepted || r2.Code != http.StatusAccepted {
		t.Fatalf("pair submits = %d, %d", r1.Code, r2.Code)
	}
	var p1, p2 PairResponse
	_ = json.Unmarshal(r1.Body.Bytes(), &p1)
	_ = json.Unmarshal(r2.Body.Bytes(), &p2)
	if _, err := mgr.DecidePairing(t.Context(), p1.PendingID, true, "tab1", ScopeRead); err != nil {
		t.Fatal(err)
	}
	s2 := doReq(h, http.MethodGet, "/remote/api/pair/status?id="+p2.PendingID, p2.PollToken, nil, nil)
	var st2 PairStatusResponse
	_ = json.Unmarshal(s2.Body.Bytes(), &st2)
	if st2.State != "expired" {
		t.Fatalf("sibling pending state = %q, want expired", st2.State)
	}

	// 5. Idempotency-Key deduplicates duplicate thread/send retries.
	host.mu.Lock()
	host.sentPrompts = nil
	host.mu.Unlock()
	for range 2 {
		r := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "text": "retry me"}, map[string]string{
			"Idempotency-Key": "msg-abc-123",
		})
		if r.Code != http.StatusOK {
			t.Fatalf("idempotent send = %d %s", r.Code, r.Body.String())
		}
	}
	host.mu.Lock()
	count := len(host.sentPrompts)
	host.mu.Unlock()
	if count != 1 {
		t.Fatalf("idempotent send executed %d times, want 1", count)
	}

	// 6. Explicit invalid maxDiffLines returns error instead of silently clamping.
	badDiff := 9999
	if _, err := mgr.SetPrefs(t.Context(), nil, nil, &badDiff, nil); err == nil {
		t.Fatal("expected error for out-of-range maxDiffLines")
	}

	// 7. Reject truncated PNG/JPEG and animated WebP.
	truncPNG := makePNGWithText(t, 4, 4, "x")
	truncPNG = truncPNG[:len(truncPNG)-12] // drop IEND
	var animVP8X [10]byte
	animVP8X[0] = 0x02 // animation bit
	animVP8X[4], animVP8X[7] = 1, 1
	var animBody bytes.Buffer
	animBody.WriteString("WEBP")
	animBody.WriteString("VP8X")
	_ = binary.Write(&animBody, binary.LittleEndian, uint32(len(animVP8X)))
	animBody.Write(animVP8X[:])
	var animWebP bytes.Buffer
	animWebP.WriteString("RIFF")
	_ = binary.Write(&animWebP, binary.LittleEndian, uint32(animBody.Len()))
	animWebP.Write(animBody.Bytes())
	for _, tc := range []struct {
		name string
		data []byte
	}{
		{"trunc-png", truncPNG},
		{"anim-webp", animWebP.Bytes()},
	} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{
			"id":     "t1",
			"images": []map[string]string{{"data": base64.StdEncoding.EncodeToString(tc.data), "name": tc.name}},
		}, nil)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("%s accepted: %d %s", tc.name, rr.Code, rr.Body.String())
		}
	}
}

func TestTailscaleFunnelRefusalPortConflictAndSiblings(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	runner := &fakeTSRunner{
		installed:  true,
		statusJSON: `{"BackendState":"Running","CertDomains":["mac.tail123.ts.net"],"Self":{"DNSName":"mac.tail123.ts.net.","HostName":"mac"}}`,
	}
	mgr, err := New(Config{Store: st, StateDir: dir, Host: &fakeHost{}, Tailscale: runner})
	if err != nil {
		t.Fatal(err)
	}
	defer mgr.Close()

	// Refuse enabling Serve when Funnel is active on requested port.
	runner.serveJSON = `{"AllowFunnel":{"mac.tail123.ts.net:443":true}}`
	if _, err := mgr.SetTailscaleServe(t.Context(), true, 443); err == nil {
		t.Fatal("expected refusal when Funnel is active on port 443")
	}

	// Port-specific conflict on :8443 even when :443 is clear.
	runner.serveJSON = `{"Web":{"mac.tail123.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:9000"}}}}}`
	if _, err := mgr.SetTailscaleServe(t.Context(), true, 8443); err == nil {
		t.Fatal("expected conflict error when :8443 / serves another app")
	}

	// When disabling with sibling subpath handler (/other), use --set-path=/ off (never wipe port).
	runner.serveJSON = `{}`
	runner.onServeArgs = func(args []string) {
		if slices.Contains(args, "off") {
			runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/other":{"Proxy":"http://127.0.0.1:7777"}}}}}`
		} else {
			runner.serveJSON = `{"Web":{"mac.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:4747"},"/other":{"Proxy":"http://127.0.0.1:7777"}}}}}`
		}
	}
	if _, err := mgr.SetTailscaleServe(t.Context(), true, 443); err != nil {
		t.Fatal(err)
	}
	callsBefore := len(runner.calls)
	if _, err := mgr.SetTailscaleServe(t.Context(), false, 443); err != nil {
		t.Fatal(err)
	}
	foundSetPathOff := false
	for _, args := range runner.calls[callsBefore:] {
		if strings.Join(args, " ") == "serve --https=443 --set-path=/ off" {
			foundSetPathOff = true
		}
	}
	if !foundSetPathOff {
		t.Fatalf("expected --set-path=/ off to preserve sibling handler, got: %v", runner.calls[callsBefore:])
	}

	// Verify osTailscaleRunner keeps stderr separate from stdout JSON.
	if runtime.GOOS != "windows" {
		script := filepath.Join(dir, "fake-ts.sh")
		if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'warn: noisy stderr' >&2\necho '{\"ok\":true}'\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		out, err := (osTailscaleRunner{}).Run(t.Context(), script)
		if err != nil {
			t.Fatalf("osTailscaleRunner failed: %v", err)
		}
		if strings.TrimSpace(string(out)) != `{"ok":true}` {
			t.Fatalf("stderr leaked into stdout: %q", string(out))
		}
	}
}

func TestThreadUsageRoute(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")

	// Missing CSRF header -> 403.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/usage", readTok, map[string]string{"id": "t1"}, map[string]string{CSRFHeader: ""}); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF header, got %d", rr.Code)
	}
	// Missing thread id -> 400.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/usage", readTok, map[string]string{"id": ""}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty id, got %d", rr.Code)
	}
	// Read scope succeeds with CSRF header and returns real quota/context fields.
	rr := doReq(h, http.MethodPost, "/remote/api/thread/usage", readTok, map[string]string{"id": "t1"}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var out ThreadUsageResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode usage response: %v", err)
	}
	if !out.Told || out.Thread.ID != "t1" || out.Thread.Size != 200000 || out.Thread.Quota == nil || len(out.Thread.Quota.Pools) != 1 {
		t.Fatalf("unexpected usage payload: %+v", out)
	}
}

func TestThreadOptionAndAccessRoutes(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	approveTok, _ := pairAndApprove(t, mgr, ScopeApprove, "approver")
	promptTok, _ := pairAndApprove(t, mgr, ScopePrompt, "prompter")

	// Read scope cannot mutate option or access.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/option", readTok, map[string]string{"id": "t1", "option": "model", "value": "sonnet"}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("read /thread/option = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/access", readTok, map[string]string{"id": "t1", "access": "ask"}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("read /thread/access = %d, want 403", rr.Code)
	}

	// CSRF required.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/option", approveTok, map[string]string{"id": "t1", "option": "model", "value": "sonnet"}, map[string]string{CSRFHeader: ""}); rr.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF /thread/option = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/access", approveTok, map[string]string{"id": "t1", "access": "ask"}, map[string]string{CSRFHeader: ""}); rr.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF /thread/access = %d, want 403", rr.Code)
	}

	// full access is hard-denied even for ScopePrompt.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/access", promptTok, map[string]string{"id": "t1", "access": "full"}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("prompt /thread/access full = %d, want 403", rr.Code)
	}

	// Invalid access -> 400.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/access", approveTok, map[string]string{"id": "t1", "access": "yolo"}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid /thread/access = %d, want 400", rr.Code)
	}

	// Valid ask/risky and option succeed for ScopeApprove and return updated ThreadSummary.
	for _, acc := range []string{"ask", "risky"} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/access", approveTok, map[string]string{"id": "t1", "access": acc}, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("approve /thread/access %s = %d: %s", acc, rr.Code, rr.Body.String())
		}
		var sum ThreadSummary
		if err := json.Unmarshal(rr.Body.Bytes(), &sum); err != nil || sum.Access != acc {
			t.Fatalf("unexpected access summary: %+v err=%v", sum, err)
		}
	}
	rr := doReq(h, http.MethodPost, "/remote/api/thread/option", approveTok, map[string]string{"id": "t1", "option": "model", "value": "sonnet-4"}, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("approve /thread/option = %d: %s", rr.Code, rr.Body.String())
	}
	var sum ThreadSummary
	if err := json.Unmarshal(rr.Body.Bytes(), &sum); err != nil || len(sum.Options) != 1 || sum.Options[0].Value != "sonnet-4" {
		t.Fatalf("unexpected option summary: %+v err=%v", sum, err)
	}
}

func TestThreadInterruptAndQueueRoutes(t *testing.T) {
	mgr, _, fake, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	approveTok, _ := pairAndApprove(t, mgr, ScopeApprove, "approver")
	promptTok, _ := pairAndApprove(t, mgr, ScopePrompt, "prompter")

	// Queue requires ScopePrompt and CSRF header.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", readTok, map[string]any{"id": "t1", "waiting": 1, "send": true}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("read /thread/queue = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", approveTok, map[string]any{"id": "t1", "waiting": 1, "send": false}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("approve /thread/queue = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 1, "send": true}, map[string]string{CSRFHeader: ""}); rr.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF /thread/queue = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": -1, "send": true}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("negative waiting id /thread/queue = %d, want 400", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 0, "send": false}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("remove waiting=0 /thread/queue = %d, want 400", rr.Code)
	}

	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", approveTok, map[string]any{"id": "t1", "waiting": 9, "edit": true}, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("approve edit = %d, want 403", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 9, "edit": true, "send": true}, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("edit and send = %d, want 400", rr.Code)
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 9, "edit": true}, nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "what waited") {
		t.Fatalf("edit = %d: %s", rr.Code, rr.Body.String())
	}

	// Send with now: true forwards interrupt flag.
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", promptTok, map[string]any{"id": "t1", "text": "stop that", "now": true}, nil); rr.Code != http.StatusOK {
		t.Fatalf("send now=true = %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 0, "send": true}, nil); rr.Code != http.StatusOK {
		t.Fatalf("queue send all = %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 7, "send": true}, nil); rr.Code != http.StatusOK {
		t.Fatalf("queue send = %d: %s", rr.Code, rr.Body.String())
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/queue", promptTok, map[string]any{"id": "t1", "waiting": 8, "send": false}, nil); rr.Code != http.StatusOK {
		t.Fatalf("queue remove = %d: %s", rr.Code, rr.Body.String())
	}

	fake.mu.Lock()
	got := strings.Join(fake.sentPrompts, "|")
	fake.mu.Unlock()
	for _, want := range []string{"t1:stop that[now]", "queue:t1:0:send", "queue:t1:7:send", "queue:t1:8:take", "queue:t1:9:edit"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in sentPrompts %q", want, got)
		}
	}
}

func TestThreadImageRoute(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")

	// Unauthenticated -> 401.
	if rr := doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&entryId=1&idx=0", "", nil, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /thread/image = %d, want 401", rr.Code)
	}
	// Invalid index -> 400.
	if rr := doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&entryId=1&idx=-1", readTok, nil, nil); rr.Code != http.StatusBadRequest {
		t.Fatalf("negative idx = %d, want 400", rr.Code)
	}
	// Out of range -> 404.
	if rr := doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&entryId=1&idx=9", readTok, nil, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("missing idx = %d, want 404", rr.Code)
	}
	// SVG payload rejected -> 415.
	if rr := doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&entryId=2&idx=0", readTok, nil, nil); rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("svg /thread/image = %d, want 415", rr.Code)
	}
	// Valid PNG -> 200 with strict headers.
	rr := doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&entryId=1&idx=0", readTok, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("valid png = %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	if rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing private, no-store header")
	}
	if rr.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatal("missing sandbox CSP header")
	}
}

// A phone sees what an agent handed over: what it is, a part of a film, and a text only to keep, without its secrets.
func TestFileThatWasHandedOver(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	get := func(q, rng string) *httptest.ResponseRecorder {
		hdr := map[string]string{}
		if rng != "" {
			hdr["Range"] = rng
		}
		return doReq(h, http.MethodGet, "/remote/api/thread/file?threadId=t1&"+q, tok, nil, hdr)
	}
	if rr := doReq(h, http.MethodGet, "/remote/api/thread/file?threadId=t1&entryId=4&idx=0", "", nil, nil); rr.Code != http.StatusUnauthorized {
		t.Errorf("without signing in: %d", rr.Code)
	}
	for q, want := range map[string]int{"entryId=4&idx=0": 200, "entryId=4&idx=-1": 400, "entryId=x&idx=0": 400, "entryId=5&idx=0": 404, "entryId=4&idx=2": 403, "entryId=4&idx=1": 415} {
		if rr := get(q, ""); rr.Code != want {
			t.Errorf("%s: %d, want %d", q, rr.Code, want)
		}
	}
	var a FileAbout
	rr := get("entryId=4&idx=0&about=1", "")
	if err := json.Unmarshal(rr.Body.Bytes(), &a); err != nil || a != (FileAbout{Name: "a film.mp4", Size: 200, Type: "video/mp4"}) {
		t.Errorf("about: %+v %v", a, err)
	}
	rr = get("entryId=4&idx=0", "bytes=100-109")
	if rr.Code != http.StatusPartialContent || rr.Body.Len() != 10 || rr.Header().Get("Content-Range") != "bytes 100-109/200" || rr.Header().Get("Content-Type") != "video/mp4" ||
		rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Errorf("a part: %d %d %v", rr.Code, rr.Body.Len(), rr.Header())
	}
	rr = get("entryId=4&idx=0&download=1", "")
	if rr.Body.Len() != 200 || rr.Header().Get("Content-Disposition") != `attachment; filename="a film.mp4"` {
		t.Errorf("to keep: %d %v", rr.Body.Len(), rr.Header())
	}
	rr = get("entryId=4&idx=1&download=1", "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), "hello") || strings.Contains(rr.Body.String(), "abcdef1234567890") {
		t.Errorf("a text: %d %q", rr.Code, rr.Body.String())
	}
}

func TestMediaType(t *testing.T) {
	for head, want := range map[string]string{
		"\x00\x00\x00\x20ftypisom": "video/mp4", "\x00\x00\x00\x20ftypmp42": "video/mp4", "\x00\x00\x00\x14ftypqt  ": "video/quicktime", "\x00\x00\x00\x20ftypavif": "image/avif",
		"\x00\x00\x00\x20ftypheic": "", "\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm": "video/webm", "\x1a\x45\xdf\xa3\x9f\x42\x86\x81matroska": "",
		"GIF89a\x01\x00\x01\x00\x00\x00": "image/gif", "<svg xmlns='http://": "", "<!doctype html><script>": "", "short": "",
	} {
		if got := MediaType([]byte(head)); got != want {
			t.Errorf("%q = %q, want %q", head, got, want)
		}
	}
}

// What a step gave is a picture of the screen: it needs the yes to screenshots.
func TestPictureOfAStepNeedsTheYesToScreenshots(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	get := func(q string) int {
		return doReq(h, http.MethodGet, "/remote/api/thread/image?threadId=t1&idx=0&"+q, tok, nil, nil).Code
	}
	if c := get("entryId=3&step=1"); c != http.StatusForbidden {
		t.Errorf("without the yes = %d, want 403", c)
	}
	if c := get("entryId=3"); c != http.StatusNotFound {
		t.Errorf("a picture of a step asked for as one of a message = %d, want 404", c)
	}
	yes := true
	if _, err := mgr.SetPrefs(t.Context(), nil, &yes, nil, nil); err != nil {
		t.Fatal(err)
	}
	if c := get("entryId=3&step=1"); c != http.StatusOK {
		t.Errorf("with the yes = %d, want 200", c)
	}
}

func TestFileRawRoute(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")

	// Unauthenticated -> 401.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/landing.png", "", nil, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /file/raw = %d, want 401", rr.Code)
	}
	// Traversal, absolute, and backslash paths -> 400.
	for _, bad := range []string{"", "../secret.png", "shots/../../etc/passwd", "/etc/passwd", "shots\\landing.png", "./shots/landing.png", "shots/"} {
		if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path="+url.QueryEscape(bad), readTok, nil, nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("bad path %q = %d, want 400", bad, rr.Code)
		}
	}
	// Risky path -> 403.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=.env.local", readTok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("risky path = %d, want 403", rr.Code)
	}
	// Missing file -> 404.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/missing.png", readTok, nil, nil); rr.Code != http.StatusNotFound {
		t.Fatalf("missing path = %d, want 404", rr.Code)
	}
	// Oversized -> 413.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/huge.png", readTok, nil, nil); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized = %d, want 413", rr.Code)
	}
	// SVG payload rejected -> 415.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/icon.svg", readTok, nil, nil); rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("svg /file/raw = %d, want 415", rr.Code)
	}
	// Valid PNG -> 200 with strict headers.
	rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/landing.png", readTok, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("valid png = %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	if rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing private, no-store header")
	}
	if rr.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatal("missing sandbox CSP header")
	}
}

func TestFileRawThreadReferencedRoute(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")

	// Thread-referenced PNG in $HOME (with spaces) -> 200 with strict headers.
	ref := "/Users/alice/Desktop/Screenshot 2026-12-30 at 15.10.22.png"
	rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape(ref), readTok, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("referenced png = %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff header")
	}
	if rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("missing private, no-store header")
	}
	if rr.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatal("missing sandbox CSP header")
	}
	// Unreferenced PNG in $HOME -> 403.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape("/Users/alice/Desktop/unreferenced.png"), readTok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("unreferenced png = %d, want 403", rr.Code)
	}
	// Path outside $HOME -> 403.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape("/etc/outside.png"), readTok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("outside home = %d, want 403", rr.Code)
	}
	// Dotdir / risky paths -> 403.
	for _, blocked := range []string{"/Users/alice/.ssh/key.png", "/Users/alice/.aws/creds.png", "/Users/alice/Desktop/.env.local"} {
		if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape(blocked), readTok, nil, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("blocked path %q = %d, want 403", blocked, rr.Code)
		}
	}
	// Relative / traversal / backslash paths -> 400.
	for _, bad := range []string{"shots/landing.png", "/Users/alice/../etc/passwd", "/Users/alice\\Desktop\\a.png"} {
		if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape(bad), readTok, nil, nil); rr.Code != http.StatusBadRequest {
			t.Fatalf("bad abs path %q = %d, want 400", bad, rr.Code)
		}
	}
	// SVG -> 415.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?threadId=t1&path="+url.QueryEscape("/Users/alice/Desktop/icon.svg"), readTok, nil, nil); rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("svg = %d, want 415", rr.Code)
	}
}

func TestFileDocRoute(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	readTok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")

	// Unauthenticated -> 401.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/guide.md", "", nil, nil); rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /file/doc = %d, want 401", rr.Code)
	}
	// Valid .md JSON -> 200 redacted.
	rr := doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/guide.md&format=json", readTok, nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("md json = %d: %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "ghp_") {
		t.Fatalf("expected secret redacted, got %s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"redacted":true`) {
		t.Fatalf("expected redacted:true, got %s", rr.Body.String())
	}
	// Valid thread-referenced .md in $HOME -> 200 redacted.
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?threadId=t1&path="+url.QueryEscape("/Users/alice/Desktop/notes.md")+"&format=json", readTok, nil, nil)
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "sk-ant-") {
		t.Fatalf("thread md = %d %s", rr.Code, rr.Body.String())
	}
	// Unreferenced $HOME .md -> 403.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?threadId=t1&path="+url.QueryEscape("/Users/alice/Desktop/secret.md"), readTok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("unreferenced md = %d, want 403", rr.Code)
	}
	// Valid .pdf -> 200 inline application/pdf with strict headers.
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/report.pdf", readTok, nil, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("valid pdf = %d ct=%q", rr.Code, rr.Header().Get("Content-Type"))
	}
	// Range: bytes=0-0 probe returns 206 with 1 byte + Content-Range + Accept-Ranges; >10 MiB still returns 413.
	prr := doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/report.pdf", readTok, nil, map[string]string{"Range": "bytes=0-0"})
	if prr.Code != http.StatusPartialContent || prr.Body.Len() != 1 || prr.Header().Get("Accept-Ranges") != "bytes" || !strings.HasPrefix(prr.Header().Get("Content-Range"), "bytes 0-0/") {
		t.Fatalf("pdf range probe = %d len=%d ar=%q cr=%q", prr.Code, prr.Body.Len(), prr.Header().Get("Accept-Ranges"), prr.Header().Get("Content-Range"))
	}
	prr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/guide.md", readTok, nil, map[string]string{"Range": "bytes=0-0"})
	if prr.Code != http.StatusPartialContent || prr.Body.Len() != 1 || !strings.HasPrefix(prr.Header().Get("Content-Range"), "bytes 0-0/") {
		t.Fatalf("md range probe = %d len=%d cr=%q", prr.Code, prr.Body.Len(), prr.Header().Get("Content-Range"))
	}
	prr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/big.pdf", readTok, nil, map[string]string{"Range": "bytes=0-0"})
	if prr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("big pdf range probe = %d, want 413", prr.Code)
	}
	if !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "inline;") {
		t.Fatalf("pdf disposition = %q, want inline", rr.Header().Get("Content-Disposition"))
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Content-Security-Policy") != "sandbox" {
		t.Fatal("missing security headers on pdf")
	}
	// Fake .pdf with wrong magic bytes -> 415.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/fake.pdf", readTok, nil, nil); rr.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("fake pdf = %d, want 415", rr.Code)
	}
	// Valid .docx -> 200 ALWAYS attachment.
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/spec.docx", readTok, nil, nil)
	if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.wordprocessingml.document" {
		t.Fatalf("valid docx = %d ct=%q", rr.Code, rr.Header().Get("Content-Type"))
	}
	if !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("docx disposition = %q, want attachment", rr.Header().Get("Content-Disposition"))
	}
	// Disallowed extensions (.html, .svg) without download=1 -> 415.
	for _, bad := range []string{"docs/page.html", "docs/icon.svg", "docs/run.js"} {
		if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?path="+url.QueryEscape(bad), readTok, nil, nil); rr.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("disallowed doc %q = %d, want 415", bad, rr.Code)
		}
	}
	// Image >10 MiB inline -> 413 JSON with too_large + downloadUrl; ?download=1 -> 200 attachment.
	rr = doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/big.png", readTok, nil, nil)
	if rr.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rr.Body.String(), `"code":"too_large"`) || !strings.Contains(rr.Body.String(), `"downloadUrl"`) {
		t.Fatalf("big png inline = %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/big.png&download=1", readTok, nil, nil)
	if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "attachment;") || rr.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("big png download = %d cd=%q ct=%q", rr.Code, rr.Header().Get("Content-Disposition"), rr.Header().Get("Content-Type"))
	}
	// PDF >10 MiB inline -> 413 JSON; ?download=1 -> 200 attachment.
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/big.pdf", readTok, nil, nil)
	if rr.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rr.Body.String(), `"code":"too_large"`) {
		t.Fatalf("big pdf inline = %d %s", rr.Code, rr.Body.String())
	}
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/big.pdf&download=1", readTok, nil, nil)
	if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "attachment;") || rr.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("big pdf download = %d cd=%q ct=%q", rr.Code, rr.Header().Get("Content-Disposition"), rr.Header().Get("Content-Type"))
	}
	// DOCX >10 MiB -> 200 attachment.
	rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path=docs/big.docx&download=1", readTok, nil, nil)
	if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("big docx download = %d cd=%q", rr.Code, rr.Header().Get("Content-Disposition"))
	}
	// File >100 MiB -> 413 even with download=1.
	if rr := doReq(h, http.MethodGet, "/remote/api/file/raw?path=shots/huge.png&download=1", readTok, nil, nil); rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("huge png download = %d, want 413", rr.Code)
	}
	// Generic non-risky files (.zip, .csv) with download=1 -> 200 attachment application/octet-stream + nosniff + sandbox.
	for _, gen := range []string{"exports/archive.zip", "exports/data.csv"} {
		rr = doReq(h, http.MethodGet, "/remote/api/file/doc?path="+url.QueryEscape(gen)+"&download=1", readTok, nil, nil)
		if rr.Code != http.StatusOK || rr.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(rr.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("generic download %q = %d ct=%q cd=%q", gen, rr.Code, rr.Header().Get("Content-Type"), rr.Header().Get("Content-Disposition"))
		}
		if rr.Header().Get("X-Content-Type-Options") != "nosniff" || rr.Header().Get("Content-Security-Policy") != "sandbox" {
			t.Fatalf("missing security headers on %q", gen)
		}
	}
	// Risky / dotdir files still blocked with 403 even with download=1.
	for _, blocked := range []string{".env", "certs/server.pem"} {
		if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?path="+url.QueryEscape(blocked)+"&download=1", readTok, nil, nil); rr.Code != http.StatusForbidden {
			t.Fatalf("risky download %q = %d, want 403", blocked, rr.Code)
		}
	}
	if rr := doReq(h, http.MethodGet, "/remote/api/file/doc?threadId=t1&path="+url.QueryEscape("/Users/alice/.ssh/id_rsa")+"&download=1", readTok, nil, nil); rr.Code != http.StatusForbidden {
		t.Fatalf("ssh key download = %d, want 403", rr.Code)
	}
}

func TestThreadSummaryZeroValueSerialization(t *testing.T) {
	raw, err := json.Marshal(ThreadSummary{
		ID:       "t-zero",
		Agent:    "a1",
		Title:    "Zero",
		Status:   "idle",
		Commands: []agent.Command{},
		Options:  []agent.Option{},
		Queue:    []agent.Waiting{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"focus":        `""`,
		"problem":      `""`,
		"pending":      `false`,
		"pendingGates": `0`,
		"childCount":   `0`,
		"childAsking":  `0`,
		"childWorking": `0`,
		"commands":     `[]`,
		"options":      `[]`,
		"stopping":     `false`,
		"queue":        `[]`,
	}
	for k, want := range checks {
		v, ok := m[k]
		if !ok {
			t.Errorf("ThreadSummary JSON missing key %q: %s", k, raw)
			continue
		}
		got, _ := json.Marshal(v)
		if string(got) != want {
			t.Errorf("ThreadSummary.%s = %s, want %s", k, got, want)
		}
	}
}

func TestEmptyThreadSendAndHasOlderAudit(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "phone")

	// Empty /thread/send must return 400 (not 409) and blank /thread/new remains 200.
	for _, body := range []map[string]any{
		{"id": "t1", "text": ""},
		{"id": "t1", "text": "   \n\t  "},
		{"id": "t1", "text": "", "files": []string{"  "}},
	} {
		if rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, body, map[string]string{"Idempotency-Key": "k-empty"}); rr.Code != http.StatusBadRequest {
			t.Errorf("empty /thread/send %v = %d, want 400 (%s)", body, rr.Code, rr.Body.String())
		}
	}
	if rr := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": ""}, nil); rr.Code != http.StatusOK {
		t.Fatalf("blank /thread/new = %d, want 200 (%s)", rr.Code, rr.Body.String())
	}

	// DesktopStatus sets HasOlderAudit=false at <=20 rows and true at >20 rows, trimming Audit to 20.
	for i := range 25 {
		mgr.audit.Record(t.Context(), "test", "act", fmt.Sprintf("%d", i), "ok", "")
	}
	st, err := mgr.DesktopStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !st.HasOlderAudit || len(st.Audit) != 20 {
		t.Fatalf("HasOlderAudit=%v len(Audit)=%d, want true and 20", st.HasOlderAudit, len(st.Audit))
	}
}

type idempotencyTestHost struct {
	*fakeHost
	mu          sync.Mutex
	newCalls    int
	sendCalls   int
	failNextNew bool
	blockNew    chan struct{}
	newEntered  chan struct{}
}

func (f *idempotencyTestHost) NewThread(ctx context.Context, agentID, text string, images []ImageAttachment, files []string) (ThreadSummary, error) {
	f.mu.Lock()
	f.newCalls++
	entered := f.newEntered
	block := f.blockNew
	fail := f.failNextNew
	f.failNextNew = false
	f.mu.Unlock()
	if entered != nil {
		select {
		case entered <- struct{}{}:
		default:
		}
	}
	if block != nil {
		<-block
	}
	if fail {
		return ThreadSummary{}, fmt.Errorf("transient failure")
	}
	return f.fakeHost.NewThread(ctx, agentID, text, images, files)
}

func (f *idempotencyTestHost) SendThread(ctx context.Context, id, text string, images []ImageAttachment, files []string, now bool) error {
	f.mu.Lock()
	f.sendCalls++
	f.mu.Unlock()
	return f.fakeHost.SendThread(ctx, id, text, images, files, now)
}

func TestIdempotencyFingerprintAndSingleflight(t *testing.T) {
	mgr, _, baseFake, _, _ := newTestEnv(t)
	host := &idempotencyTestHost{fakeHost: baseFake}
	mgr.cfg.Host = host
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopePrompt, "idem-phone")

	// /thread/new: first call succeeds, identical replay hits cache, different payload returns 409.
	hdr := map[string]string{"Idempotency-Key": "k-new-1"}
	r1 := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": ""}, hdr)
	if r1.Code != http.StatusOK {
		t.Fatalf("first blank /thread/new = %d: %s", r1.Code, r1.Body.String())
	}
	r2 := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": ""}, hdr)
	if r2.Code != http.StatusOK {
		t.Fatalf("replay blank /thread/new = %d: %s", r2.Code, r2.Body.String())
	}
	for _, diff := range []map[string]any{
		{"agentId": "a1", "text": "now with prompt"},
		{"agentId": "a2", "text": ""},
		{"agentId": "a1", "text": "", "files": []string{"README.md"}},
		{"agentId": "a1", "text": "", "now": true},
	} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, diff, hdr)
		if rr.Code != http.StatusConflict {
			t.Errorf("reused key with %v = %d, want 409 (%s)", diff, rr.Code, rr.Body.String())
		}
	}
	host.mu.Lock()
	if host.newCalls != 1 {
		t.Fatalf("expected 1 NewThread call, got %d", host.newCalls)
	}
	host.mu.Unlock()

	// /thread/send: identical replay hits cache; changed text/files/now returns 409.
	shdr := map[string]string{"Idempotency-Key": "k-send-1"}
	s1 := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "text": "hi"}, shdr)
	if s1.Code != http.StatusOK {
		t.Fatalf("first /thread/send = %d: %s", s1.Code, s1.Body.String())
	}
	s2 := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, map[string]any{"id": "t1", "text": "hi"}, shdr)
	if s2.Code != http.StatusOK {
		t.Fatalf("replay /thread/send = %d: %s", s2.Code, s2.Body.String())
	}
	for _, diff := range []map[string]any{
		{"id": "t1", "text": "hi edited"},
		{"id": "t2", "text": "hi"},
		{"id": "t1", "text": "hi", "files": []string{"main.go"}},
		{"id": "t1", "text": "hi", "now": true},
	} {
		rr := doReq(h, http.MethodPost, "/remote/api/thread/send", tok, diff, shdr)
		if rr.Code != http.StatusConflict {
			t.Errorf("reused send key with %v = %d, want 409 (%s)", diff, rr.Code, rr.Body.String())
		}
	}
	host.mu.Lock()
	if host.sendCalls != 1 {
		t.Fatalf("expected 1 SendThread call, got %d", host.sendCalls)
	}
	host.mu.Unlock()

	// Failed leader releases reservation so retry can succeed.
	host.mu.Lock()
	host.failNextNew = true
	host.newCalls = 0
	host.mu.Unlock()
	fhdr := map[string]string{"Idempotency-Key": "k-fail-retry"}
	f1 := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": "retry me"}, fhdr)
	if f1.Code != http.StatusConflict {
		t.Fatalf("failing leader = %d, want 409", f1.Code)
	}
	f2 := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": "retry me"}, fhdr)
	if f2.Code != http.StatusOK {
		t.Fatalf("retry after failed leader = %d: %s", f2.Code, f2.Body.String())
	}

	// Concurrent duplicate requests execute host once; conflicting concurrent payload gets 409 immediately.
	host.mu.Lock()
	host.newCalls = 0
	host.blockNew = make(chan struct{})
	host.newEntered = make(chan struct{}, 2)
	host.mu.Unlock()
	chdr := map[string]string{"Idempotency-Key": "k-singleflight"}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rr := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": "once"}, chdr)
			codes[idx] = rr.Code
		}(i)
	}
	<-host.newEntered
	// While leader is in flight, a different payload with the same key must get 409 immediately.
	conflictRR := doReq(h, http.MethodPost, "/remote/api/thread/new", tok, map[string]any{"agentId": "a1", "text": "different"}, chdr)
	if conflictRR.Code != http.StatusConflict {
		t.Errorf("in-flight key conflict = %d, want 409", conflictRR.Code)
	}
	close(host.blockNew)
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Fatalf("concurrent duplicate codes = %v, want [200 200]", codes)
	}
	host.mu.Lock()
	if host.newCalls != 1 {
		t.Fatalf("expected singleflight 1 NewThread call, got %d", host.newCalls)
	}
	host.mu.Unlock()
}

func TestSiteIconForAPhone(t *testing.T) {
	mgr, _, _, _, _ := newTestEnv(t)
	h := mgr.Handler()
	tok, _ := pairAndApprove(t, mgr, ScopeRead, "reader")
	for _, c := range []struct {
		q, tok, kind string
		want         int
	}{{"threadId=t1&site=logo.example.com", "", "", 401}, {"threadId=t1&site=logo.example.com", tok, "image/png", 200}, {"threadId=t1&site=plain.example.com", tok, "", 204}, {"threadId=t2&site=logo.example.com", tok, "", 404}, {"threadId=t1&site=evil.example.com", tok, "", 404}} {
		rr := doReq(h, http.MethodGet, "/remote/api/thread/site-icon?"+c.q, c.tok, nil, nil)
		if rr.Code != c.want || c.kind != "" && rr.Header().Get("Content-Type") != c.kind || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v", c.q, rr.Code, rr.Header())
		}
	}
}
