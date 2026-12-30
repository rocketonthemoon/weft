package live

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestFilesParityMkdir(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	file(t, filepath.Join(dir, "existing.txt"), "hi")
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type m = map[string]any

	var res struct {
		Path string `json:"path"`
	}
	ask(t, s, "POST", "/live/file/mkdir"+q, m{"path": "src/components/ui"}, &res, http.StatusOK)
	if res.Path != "src/components/ui" {
		t.Fatalf("got path %q", res.Path)
	}
	if info, err := os.Stat(filepath.Join(dir, "src", "components", "ui")); err != nil || !info.IsDir() {
		t.Fatalf("expected created directory, got %v, %v", info, err)
	}

	// Rejects empty, ".", "..", absolute, traversal, .git, and existing entries.
	for _, bad := range []string{"", "   ", ".", "..", "/abs", "a/../b", "../escape", ".git/sub", "src/.git"} {
		ask(t, s, "POST", "/live/file/mkdir"+q, m{"path": bad}, nil, http.StatusBadRequest)
	}
	ask(t, s, "POST", "/live/file/mkdir"+q, m{"path": "existing.txt"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/mkdir"+q, m{"path": "src/components"}, nil, http.StatusConflict)

	// Symlink escape must be rejected.
	if err := os.Symlink(outside, filepath.Join(dir, "outlink")); err == nil {
		ask(t, s, "POST", "/live/file/mkdir"+q, m{"path": "outlink/escape"}, nil, http.StatusBadRequest)
		if _, err := os.Stat(filepath.Join(outside, "escape")); err == nil {
			t.Fatal("mkdir escaped through symlink")
		}
	}
}

func TestFilesParityCopy(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	file(t, filepath.Join(dir, "app.ts"), "export const x = 1;\n")
	file(t, filepath.Join(dir, ".gitignore"), "node_modules\n")
	file(t, filepath.Join(dir, "parts", "a.txt"), "a")
	file(t, filepath.Join(dir, "parts", "deep", "b.txt"), "b")
	if err := os.MkdirAll(filepath.Join(dir, "parts", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "blank"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "parts", "link.txt"))

	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type m = map[string]any
	type copyRes struct {
		Path string `json:"path"`
		ID   int64  `json:"id"`
	}

	// Duplicate file twice -> "app copy.ts", then "app copy 2.ts", and undo works.
	var r1, r2 copyRes
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "app.ts"}, &r1, http.StatusOK)
	if r1.Path != "app copy.ts" || r1.ID == 0 {
		t.Fatalf("r1 = %+v", r1)
	}
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "app.ts"}, &r2, http.StatusOK)
	if r2.Path != "app copy 2.ts" || r2.ID == 0 {
		t.Fatalf("r2 = %+v", r2)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "app copy.ts")); err != nil || string(b) != "export const x = 1;\n" {
		t.Fatalf("copied content mismatch: %q, %v", b, err)
	}
	ask(t, s, "POST", "/live/history/undo"+q, m{"id": r2.ID}, nil, http.StatusOK)
	if _, err := os.Stat(filepath.Join(dir, "app copy 2.ts")); err == nil {
		t.Fatal("undo did not remove copied file")
	}

	// Dotfile copy preserves leading dot.
	var rd copyRes
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": ".gitignore"}, &rd, http.StatusOK)
	if rd.Path != ".gitignore copy" {
		t.Fatalf("dotfile copy = %q", rd.Path)
	}

	// Directory copy skips escaping symlinks, preserves empty subdirs, and is undoable.
	var rp copyRes
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "parts"}, &rp, http.StatusOK)
	if rp.Path != "parts copy" || rp.ID == 0 {
		t.Fatalf("folder copy = %+v", rp)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "parts copy", "deep", "b.txt")); err != nil || string(b) != "b" {
		t.Fatalf("copied nested file mismatch: %q, %v", b, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "parts copy", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty subdir not preserved: %v, %v", info, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "parts copy", "link.txt")); err == nil {
		t.Fatal("escaping symlink should have been skipped")
	}
	ask(t, s, "POST", "/live/history/undo"+q, m{"id": rp.ID}, nil, http.StatusOK)
	if _, err := os.Stat(filepath.Join(dir, "parts copy", "deep", "b.txt")); err == nil {
		t.Fatal("undo did not remove copied folder files")
	}

	// Empty folder copy returns id 0 and creates sibling folder.
	var rb copyRes
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "blank"}, &rb, http.StatusOK)
	if rb.Path != "blank copy" || rb.ID != 0 {
		t.Fatalf("empty dir copy = %+v", rb)
	}
	if info, err := os.Stat(filepath.Join(dir, "blank copy")); err != nil || !info.IsDir() {
		t.Fatalf("blank copy missing: %v, %v", info, err)
	}

	// Validation & error cases.
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "missing.txt"}, nil, http.StatusNotFound)
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "../outside"}, nil, http.StatusBadRequest)
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": ".git/HEAD"}, nil, http.StatusBadRequest)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "top-link.txt")); err == nil {
		ask(t, s, "POST", "/live/file/copy"+q, m{"path": "top-link.txt"}, nil, http.StatusConflict)
	}
	file(t, filepath.Join(dir, "subrepo", ".git", "HEAD"), "ref: refs/heads/main\n")
	ask(t, s, "POST", "/live/file/copy"+q, m{"path": "subrepo"}, nil, http.StatusConflict)
}

func TestFilesParityMoveBatch(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "a.txt"), "a")
	file(t, filepath.Join(dir, "sub", "b.txt"), "b")
	file(t, filepath.Join(dir, "sub", "deep", "c.txt"), "c")
	file(t, filepath.Join(dir, "target", "keep.txt"), "keep")
	file(t, filepath.Join(dir, "collide", "dup.txt"), "d1")
	file(t, filepath.Join(dir, "dup.txt"), "d2")
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type m = map[string]any
	type moveRes struct {
		Moved []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"moved"`
		ID int64 `json:"id"`
	}

	// Dedupes redundant descendants ("sub/b.txt" under "sub") and moves atomically including empty dir.
	var res moveRes
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"a.txt", "sub/b.txt", "sub", "empty"}, "to": "target"}, &res, http.StatusOK)
	if len(res.Moved) != 3 || res.ID == 0 {
		t.Fatalf("unexpected move result: %+v", res)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "target", "a.txt")); err != nil || string(b) != "a" {
		t.Fatalf("target/a.txt = %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "target", "sub", "deep", "c.txt")); err != nil || string(b) != "c" {
		t.Fatalf("target/sub/deep/c.txt = %q, %v", b, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "target", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("target/empty missing: %v, %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "sub")); err == nil {
		t.Fatal("old sub folder still exists")
	}

	// Single undo restores all file-bearing moves in the batch.
	ask(t, s, "POST", "/live/history/undo"+q, m{"id": res.ID}, nil, http.StatusOK)
	if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "a" {
		t.Fatalf("undo did not restore a.txt: %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sub", "deep", "c.txt")); err != nil || string(b) != "c" {
		t.Fatalf("undo did not restore sub/deep/c.txt: %q, %v", b, err)
	}

	// Move to project root via "" and ".".
	var rootRes moveRes
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"target/keep.txt"}, "to": ""}, &rootRes, http.StatusOK)
	if len(rootRes.Moved) != 1 || rootRes.Moved[0].To != "keep.txt" {
		t.Fatalf("move to root = %+v", rootRes)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "keep.txt")); err != nil || string(b) != "keep" {
		t.Fatalf("keep.txt at root = %q, %v", b, err)
	}
	var noop moveRes
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"keep.txt"}, "to": "."}, &noop, http.StatusOK)
	if len(noop.Moved) != 0 || noop.ID != 0 {
		t.Fatalf("expected noop moving root item to root: %+v", noop)
	}

	// Blocks self/descendant, overwrite, batch-internal collision, missing dest, non-dir dest, empty list, traversal.
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"sub"}, "to": "sub/deep"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"sub"}, "to": "sub"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"collide/dup.txt"}, "to": ""}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"collide/dup.txt", "dup.txt"}, "to": "target"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"a.txt"}, "to": "nope"}, nil, http.StatusNotFound)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"a.txt"}, "to": "keep.txt"}, nil, http.StatusConflict)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{}, "to": "target"}, nil, http.StatusBadRequest)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"../x"}, "to": "target"}, nil, http.StatusBadRequest)
	ask(t, s, "POST", "/live/file/move-batch"+q, m{"paths": []string{"a.txt"}, "to": "../x"}, nil, http.StatusBadRequest)
}

func TestFilesParityRemoveBatch(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "one.txt"), "1")
	file(t, filepath.Join(dir, "two.txt"), "2")
	file(t, filepath.Join(dir, "dir", "inner.txt"), "3")
	file(t, filepath.Join(dir, "dir", "nested", "deep.txt"), "4")
	if err := os.MkdirAll(filepath.Join(dir, "blank"), 0o755); err != nil {
		t.Fatal(err)
	}
	s, _ := server(t)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	type m = map[string]any
	type rmRes struct {
		Removed []string `json:"removed"`
		ID      int64    `json:"id"`
	}

	var res rmRes
	ask(t, s, "POST", "/live/file/remove-batch"+q, m{"paths": []string{"dir/inner.txt", "dir", "one.txt", "one.txt", "blank"}}, &res, http.StatusOK)
	if len(res.Removed) != 3 || res.ID == 0 {
		t.Fatalf("unexpected remove result: %+v", res)
	}
	for _, gone := range []string{"one.txt", "dir", "blank"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); err == nil {
			t.Fatalf("%s still exists after remove-batch", gone)
		}
	}
	// two.txt untouched.
	if b, err := os.ReadFile(filepath.Join(dir, "two.txt")); err != nil || string(b) != "2" {
		t.Fatalf("two.txt changed: %q, %v", b, err)
	}

	// Single undo restores all removed files.
	ask(t, s, "POST", "/live/history/undo"+q, m{"id": res.ID}, nil, http.StatusOK)
	for name, want := range map[string]string{
		"one.txt":              "1",
		"dir/inner.txt":        "3",
		"dir/nested/deep.txt":  "4",
	} {
		if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name))); err != nil || string(b) != want {
			t.Fatalf("%s after undo = %q, %v", name, b, err)
		}
	}

	// Error cases.
	ask(t, s, "POST", "/live/file/remove-batch"+q, m{"paths": []string{}}, nil, http.StatusBadRequest)
	ask(t, s, "POST", "/live/file/remove-batch"+q, m{"paths": []string{"missing.txt"}}, nil, http.StatusNotFound)
	ask(t, s, "POST", "/live/file/remove-batch"+q, m{"paths": []string{".git/HEAD"}}, nil, http.StatusBadRequest)
	file(t, filepath.Join(dir, "subrepo", ".git", "HEAD"), "ref: refs/heads/main\n")
	ask(t, s, "POST", "/live/file/remove-batch"+q, m{"paths": []string{"subrepo"}}, nil, http.StatusConflict)
}
