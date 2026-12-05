package checkpoint

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/rocketonthemoon/weft/internal/model"
	"github.com/rocketonthemoon/weft/internal/types"
)

// pushHost is a git HTTP host whose receive-pack requests (pushes) are counted and can be made to fail.
type pushHost struct {
	url, gitDir string
	pushes      atomic.Int32
	failFrom    atomic.Int32 // receive-pack requests from this one on answer 500 (0: never)
}

func newPushHost(t *testing.T) *pushHost {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}
	root := t.TempDir()
	h := &pushHost{gitDir: filepath.Join(root, "design.git")}
	for _, args := range [][]string{{"init", "--bare", "-q", "-b", "main", h.gitDir}, {"--git-dir", h.gitDir, "config", "http.receivepack", "true"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	inner := startGitHTTPHost(t, root, "tok")
	t.Cleanup(inner.Close)
	target, _ := url.Parse(inner.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	outer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			n := h.pushes.Add(1)
			if f := h.failFrom.Load(); f > 0 && n >= f {
				w.WriteHeader(500)
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(outer.Close)
	h.url = outer.URL + "/design.git"
	return h
}

func (h *pushHost) main(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("git", "--git-dir", h.gitDir, "rev-parse", "--verify", "-q", "refs/heads/main").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// newBigRepo makes a repo whose every checkpoint adds a new 40 KB file, connected to h.
func newBigRepo(t *testing.T, h *pushHost, name string) (*Repo, *types.Doc, func(n int)) {
	t.Helper()
	dir := t.TempDir()
	repo := NewRepo(filepath.Join(dir, name+".git"), filepath.Join(dir, name+".remote.json"))
	var mu sync.Mutex
	var files []File
	repo.SetReadableFiles(func(types.Checkpoint, Snapshot) []File {
		mu.Lock()
		defer mu.Unlock()
		return append([]File(nil), files...)
	})
	if _, err := repo.SetRemote(SetRemoteParams{URL: strPtr(h.url), Token: strPtr("tok")}); err != nil {
		t.Fatal(err)
	}
	doc := model.EmptyProject(name, name)
	commits := 0
	commit := func(n int) {
		for i := 0; i < n; i++ {
			data := make([]byte, 40<<10)
			_, _ = rand.Read(data)
			mu.Lock()
			files = append(files, File{Path: fmt.Sprintf("assets/%s-%d.bin", name, commits), Data: data})
			mu.Unlock()
			cp := types.Checkpoint{ID: fmt.Sprintf("%s%d", name, commits), Name: "Edit", Kind: "manual", At: "2026-02-01T10:00:00.000Z"}
			if _, err := repo.Commit(cp, DocToSnapshot(&doc)); err != nil {
				t.Fatal(err)
			}
			commits++
		}
	}
	return repo, &doc, commit
}

func smallParts(t *testing.T) {
	prev := PushPartBytes
	PushPartBytes = 100 << 10
	t.Cleanup(func() { PushPartBytes = prev })
}

func TestPushGoesUpInParts(t *testing.T) {
	t.Setenv(AllowPrivateRemotesEnv, "1")
	smallParts(t)
	h := newPushHost(t)
	repo, _, commit := newBigRepo(t, h, "a")
	commit(12)

	var progress []string
	res, err := repo.PushWithProgress(context.Background(), func(done, total int) { progress = append(progress, fmt.Sprintf("%d/%d", done, total)) })
	if err != nil {
		t.Fatal(err)
	}
	head, _ := repo.Head()
	if !res.Pushed || res.Commit != head || h.main(t) != head {
		t.Fatalf("pushed %+v; remote main %s, local %s", res, h.main(t), head)
	}
	if n := h.pushes.Load(); n < 4 {
		t.Fatalf("12 checkpoints of 40 KB in 100 KB parts went up in %d pushes", n)
	}
	if len(progress) != int(h.pushes.Load())+1 || progress[0] != fmt.Sprintf("0/%d", h.pushes.Load()) {
		t.Fatalf("progress %v for %d parts", progress, h.pushes.Load())
	}
	if out, err := exec.Command("git", "--git-dir", h.gitDir, "fsck", "--strict").CombinedOutput(); err != nil {
		t.Fatalf("remote fsck: %v\n%s", err, out)
	}

	// Nothing new: no push at all.
	before := h.pushes.Load()
	if res, err := repo.Push(context.Background()); err != nil || !res.Pushed {
		t.Fatalf("up-to-date push: %+v, %v", res, err)
	}
	if h.pushes.Load() != before {
		t.Fatal("an up-to-date push sent a pack")
	}

	// A small change is one part.
	commit(1)
	before = h.pushes.Load()
	if _, err := repo.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := h.pushes.Load() - before; n != 1 {
		t.Fatalf("one new checkpoint went up in %d pushes", n)
	}
}

func TestPushCutShortKeepsTheSentPartsAndResumes(t *testing.T) {
	t.Setenv(AllowPrivateRemotesEnv, "1")
	smallParts(t)
	h := newPushHost(t)
	repo, _, commit := newBigRepo(t, h, "a")
	commit(12)

	h.failFrom.Store(3) // the third part fails
	_, err := repo.Push(context.Background())
	if err == nil || !strings.Contains(err.Error(), "2 of ") || !strings.Contains(err.Error(), "push again") {
		t.Fatalf("expected a partial push error, got %v", err)
	}
	head, _ := repo.Head()
	partial := h.main(t)
	if partial == "" || partial == head {
		t.Fatalf("remote main after a cut-short push: %q (local %s)", partial, head)
	}
	if err := exec.Command("git", "--git-dir", h.gitDir, "cat-file", "-e", partial+"^{commit}").Run(); err != nil {
		t.Fatalf("remote main %s is not a complete commit", partial)
	}

	h.failFrom.Store(0)
	sent := h.pushes.Load()
	if _, err := repo.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	if h.main(t) != head {
		t.Fatalf("resumed push left remote at %s, want %s", h.main(t), head)
	}
	if n := h.pushes.Load() - sent; n < 1 || n >= sent {
		t.Fatalf("resumed push sent %d parts after %d: it should send only the rest", n, sent)
	}
}

// After a pull merges the remote's checkpoints, the parts still fast-forward the remote: a part can't end at a
// local checkpoint from before the merge, which doesn't have the remote's main in its history.
func TestPushInPartsAfterAPullMerge(t *testing.T) {
	t.Setenv(AllowPrivateRemotesEnv, "1")
	smallParts(t)
	h := newPushHost(t)
	a, _, commitA := newBigRepo(t, h, "a")
	commitA(3)
	if _, err := a.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, _, commitB := newBigRepo(t, h, "b")
	if _, err := b.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	commitB(2)
	if _, err := b.Push(context.Background()); err != nil {
		t.Fatal(err)
	}

	commitA(6) // offline work: the remote has moved on
	if _, err := a.Push(context.Background()); err == nil {
		t.Fatal("pushing over the remote's new checkpoints should be refused")
	} else if ge, ok := err.(*GitError); !ok || ge.Status != 409 {
		t.Fatalf("expected 409, got %v", err)
	}
	if _, err := a.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	commitA(6)
	if _, err := a.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	head, _ := a.Head()
	if h.main(t) != head {
		t.Fatalf("remote main %s, want %s", h.main(t), head)
	}
	if out, err := exec.Command("git", "--git-dir", h.gitDir, "fsck", "--strict").CombinedOutput(); err != nil {
		t.Fatalf("remote fsck: %v\n%s", err, out)
	}
}

// When someone else pushes while a push is between parts, the next part is refused (it would overwrite their
// checkpoints) and the remote keeps theirs.
func TestPushStopsWhenTheRemoteMovesBetweenParts(t *testing.T) {
	t.Setenv(AllowPrivateRemotesEnv, "1")
	smallParts(t)
	h := newPushHost(t)
	a, _, commitA := newBigRepo(t, h, "a")
	commitA(2)
	if _, err := a.Push(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, _, commitB := newBigRepo(t, h, "b")
	if _, err := b.Pull(context.Background()); err != nil {
		t.Fatal(err)
	}
	commitA(12)

	var theirs string
	_, err := a.PushWithProgress(context.Background(), func(done, total int) {
		if done == 1 { // after the first part: b catches up and pushes its own checkpoint
			if _, err := b.Pull(context.Background()); err != nil {
				t.Error(err)
			}
			commitB(1)
			if _, err := b.Push(context.Background()); err != nil {
				t.Error(err)
			}
			theirs, _ = b.Head()
		}
	})
	if ge, ok := err.(*GitError); !ok || ge.Status != 409 || !strings.Contains(ge.Message, "1 of ") {
		t.Fatalf("expected a 409 after one part, got %v", err)
	}
	if theirs == "" || h.main(t) != theirs {
		t.Fatalf("remote main %s, want b's %s", h.main(t), theirs)
	}
}
