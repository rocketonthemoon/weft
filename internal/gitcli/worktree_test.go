package gitcli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorktreeAddCommitPatchApplyRemove(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()

	wtDir := filepath.Join(t.TempDir(), "wt-1")
	branch := "weft/helper-test1"
	base, err := r.WorktreeAdd(ctx, wtDir, branch)
	if err != nil {
		t.Fatalf("WorktreeAdd: %v", err)
	}
	if base == "" {
		t.Fatal("expected non-empty base commit")
	}

	// Edit in worktree without touching parent repo.
	put(t, wtDir, "a b.txt", "one\ntwo-edited\nthree\n")
	wtRepo, err := Open(ctx, wtDir, clean)
	if err != nil {
		t.Fatalf("Open worktree: %v", err)
	}
	commit, err := wtRepo.CommitAll(ctx, "helper edit")
	if err != nil {
		t.Fatalf("CommitAll: %v", err)
	}
	if commit == base {
		t.Fatal("expected new commit after edit")
	}
	parentData, _ := os.ReadFile(filepath.Join(dir, "a b.txt"))
	if string(parentData) != "one\ntwo\nthree\n" {
		t.Fatalf("parent mutated before apply: %q", parentData)
	}

	// Diff and apply cleanly to parent.
	patch, err := wtRepo.Patch(ctx, base, commit)
	if err != nil {
		t.Fatalf("Patch: %v", err)
	}
	if err := r.ApplyPatch(ctx, patch, true); err != nil {
		t.Fatalf("ApplyPatch --check: %v", err)
	}
	if err := r.ApplyPatch(ctx, patch, false); err != nil {
		t.Fatalf("ApplyPatch: %v", err)
	}
	parentData, _ = os.ReadFile(filepath.Join(dir, "a b.txt"))
	if string(parentData) != "one\ntwo-edited\nthree\n" {
		t.Fatalf("unexpected parent after apply: %q", parentData)
	}

	// Remove worktree and branch.
	if err := r.WorktreeRemove(ctx, wtDir, branch, false); err != nil {
		t.Fatalf("WorktreeRemove: %v", err)
	}
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree dir removed, got err=%v", err)
	}
	branches := git(t, dir, "branch", "--list", branch)
	if strings.TrimSpace(branches) != "" {
		t.Fatalf("expected branch deleted, got %q", branches)
	}
}

func TestWorktreeParallelAndConflictAndKeepBranch(t *testing.T) {
	r, dir := repo(t)
	ctx := t.Context()

	wt1 := filepath.Join(t.TempDir(), "wt-1")
	wt2 := filepath.Join(t.TempDir(), "wt-2")
	b1, b2 := "weft/helper-p1", "weft/helper-p2"
	base1, err := r.WorktreeAdd(ctx, wt1, b1)
	if err != nil {
		t.Fatalf("add wt1: %v", err)
	}
	base2, err := r.WorktreeAdd(ctx, wt2, b2)
	if err != nil {
		t.Fatalf("add wt2: %v", err)
	}

	// Both edit the exact same file independently without colliding.
	put(t, wt1, "a b.txt", "one-from-1\ntwo\nthree\n")
	put(t, wt2, "a b.txt", "one-from-2\ntwo\nthree\n")

	r1, err := Open(ctx, wt1, clean)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := Open(ctx, wt2, clean)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := r1.CommitAll(ctx, "edit 1")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := r2.CommitAll(ctx, "edit 2")
	if err != nil {
		t.Fatal(err)
	}
	p1, err := r1.Patch(ctx, base1, c1)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := r2.Patch(ctx, base2, c2)
	if err != nil {
		t.Fatal(err)
	}

	// First patch applies cleanly.
	if err := r.ApplyPatch(ctx, p1, false); err != nil {
		t.Fatalf("apply p1: %v", err)
	}
	// Second patch conflicts cleanly on --check and leaves parent untouched.
	if err := r.ApplyPatch(ctx, p2, true); err == nil {
		t.Fatal("expected conflict on overlapping p2")
	}
	parentData, _ := os.ReadFile(filepath.Join(dir, "a b.txt"))
	if string(parentData) != "one-from-1\ntwo\nthree\n" {
		t.Fatalf("parent corrupted on conflict: %q", parentData)
	}

	// Keep branch for wt2, delete for wt1.
	if err := r.WorktreeRemove(ctx, wt1, b1, false); err != nil {
		t.Fatalf("remove wt1: %v", err)
	}
	if err := r.WorktreeRemove(ctx, wt2, b2, true); err != nil {
		t.Fatalf("remove wt2: %v", err)
	}
	if strings.TrimSpace(git(t, dir, "branch", "--list", b1)) != "" {
		t.Fatalf("expected %s deleted", b1)
	}
	if strings.TrimSpace(git(t, dir, "branch", "--list", b2)) == "" {
		t.Fatalf("expected %s kept", b2)
	}
}

func TestParseNumstatZAndRollbackSnapshots(t *testing.T) {
	raw := []byte("1\t0\ta b.txt\x002\t1\t\x00old name.txt\x00new name.txt\x00-\t-\timg.png\x00")
	got := parseNumstatZ(raw)
	want := []string{"a b.txt", "old name.txt", "new name.txt", "img.png"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("parseNumstatZ = %v, want %v", got, want)
	}

	dir := t.TempDir()
	orig := filepath.Join(dir, "orig.txt")
	if err := os.WriteFile(orig, []byte("before"), 0o755); err != nil {
		t.Fatal(err)
	}
	created := filepath.Join(dir, "created.txt")
	snaps := []fileSnap{
		{rel: "orig.txt", exists: true, mode: 0o755, data: []byte("before")},
		{rel: "created.txt", exists: false},
	}
	// Simulate partial apply mutations.
	_ = os.WriteFile(orig, []byte("mutated"), 0o644)
	_ = os.WriteFile(created, []byte("leftover"), 0o644)

	if errs := restoreSnapshots(dir, snaps); len(errs) != 0 {
		t.Fatalf("restoreSnapshots errors: %v", errs)
	}
	if data, _ := os.ReadFile(orig); string(data) != "before" {
		t.Fatalf("orig not restored: %q", data)
	}
	if info, err := os.Stat(orig); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0) {
		t.Fatalf("orig mode not restored: err=%v mode=%v", err, info.Mode())
	}
	if _, err := os.Stat(created); !os.IsNotExist(err) {
		t.Fatalf("created file should be removed, err=%v", err)
	}
}
