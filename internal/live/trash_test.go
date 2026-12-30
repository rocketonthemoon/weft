package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rocketonthemoon/weft/internal/history"
)

func TestTrashEndpoints(t *testing.T) {
	dir := t.TempDir()
	const shared = "shared-live-and-trash"
	file(t, filepath.Join(dir, "live.txt"), shared)
	file(t, filepath.Join(dir, "t1.txt"), shared)
	file(t, filepath.Join(dir, "t2.txt"), "only-t2")
	file(t, filepath.Join(dir, "sub", "t3.txt"), "only-t3")
	file(t, filepath.Join(dir, "recreated.txt"), "was-here")

	s, _ := server(t)
	defer s.Close()
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type m = map[string]any
	type removedRes struct {
		Removed int `json:"removed"`
	}

	// Edit live.txt so shared becomes an earlier version.
	var got struct{ Rev string }
	ask(t, s, "POST", "/live/file"+q, m{"path": "live.txt"}, &got, http.StatusOK)
	ask(t, s, "POST", "/live/file/save"+q, m{"path": "live.txt", "text": "live-v2", "rev": got.Rev}, nil, http.StatusOK)

	// Delete files through weft so they appear in Trash.
	for _, p := range []string{"t1.txt", "t2.txt", "sub/t3.txt", "recreated.txt"} {
		ask(t, s, "POST", "/live/file/remove"+q, m{"path": p}, nil, http.StatusOK)
	}
	// Recreate recreated.txt outside of weft.
	file(t, filepath.Join(dir, "recreated.txt"), "back-on-disk")

	// Forgetting a live file or recreated file returns removed: 0 and preserves history.
	var r removedRes
	ask(t, s, "POST", "/live/history/forget"+q, m{"path": "live.txt"}, &r, http.StatusOK)
	if r.Removed != 0 {
		t.Fatalf("forget live.txt removed = %d, want 0", r.Removed)
	}
	ask(t, s, "POST", "/live/history/forget"+q, m{"path": "recreated.txt"}, &r, http.StatusOK)
	if r.Removed != 0 {
		t.Fatalf("forget recreated.txt removed = %d, want 0", r.Removed)
	}
	var liveVers []history.Version
	ask(t, s, "POST", "/live/history"+q, m{"path": "live.txt"}, &liveVers, http.StatusOK)
	if len(liveVers) != 2 {
		t.Fatalf("live.txt versions = %+v, want 2", liveVers)
	}

	// Forget t1.txt (shares blob with live.txt's earlier version).
	ask(t, s, "POST", "/live/history/forget"+q, m{"path": "t1.txt"}, &r, http.StatusOK)
	if r.Removed != 1 {
		t.Fatalf("forget t1.txt removed = %d, want 1", r.Removed)
	}
	// Second forget returns 0.
	ask(t, s, "POST", "/live/history/forget"+q, m{"path": "t1.txt"}, &r, http.StatusOK)
	if r.Removed != 0 {
		t.Fatalf("second forget t1.txt removed = %d, want 0", r.Removed)
	}

	// Empty Trash removes t2.txt and sub/t3.txt only.
	ask(t, s, "POST", "/live/history/empty-trash"+q, m{}, &r, http.StatusOK)
	if r.Removed != 2 {
		t.Fatalf("empty-trash removed = %d, want 2", r.Removed)
	}
	var gone []struct{ Path string }
	ask(t, s, "POST", "/live/history/gone"+q, m{}, &gone, http.StatusOK)
	if len(gone) != 0 {
		t.Fatalf("gone = %+v, want empty", gone)
	}

	// Earlier version of live.txt (shared with forgotten t1.txt) is still restorable.
	sharedSum := history.SumOf([]byte(shared))
	ask(t, s, "POST", "/live/history/bring"+q, m{"path": "live.txt", "sum": sharedSum}, nil, http.StatusOK)
	b, err := os.ReadFile(filepath.Join(dir, "live.txt"))
	if err != nil || string(b) != shared {
		t.Fatalf("live.txt = %q, %v; want %q", b, err, shared)
	}

	// EmptyTrash when already empty returns 0.
	ask(t, s, "POST", "/live/history/empty-trash"+q, m{}, &r, http.StatusOK)
	if r.Removed != 0 {
		t.Fatalf("second empty-trash removed = %d, want 0", r.Removed)
	}
}

func TestTrashForgetPathValidation(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	for _, bad := range []string{
		"",
		"/etc/passwd",
		`\etc\passwd`,
		"../README.md",
		"../../etc/passwd",
		"sub/../../etc/passwd",
		"sub/../a.txt",
		".git/config",
		"sub/.git/config",
	} {
		ask(t, s, "POST", "/live/history/forget"+q, map[string]string{"path": bad}, nil, http.StatusBadRequest)
	}
	// Wrong project returns 409 Conflict.
	ask(t, s, "POST", "/live/history/forget?project=999999", map[string]string{"path": "a.txt"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/history/empty-trash?project=999999", map[string]any{}, nil, http.StatusConflict)
}
