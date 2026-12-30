package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWakeupLowLatency(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	h := b.hand()

	// Create an in-memory working thread so we measure pure wakeup channel latency
	// (safetyWake is 2s; old polling slept 100ms per iteration).
	wt := newThread("wake-target", b.agent)
	wt.loaded = true
	wt.inTurn = true
	wt.head.Status = Working
	b.m.mu.Lock()
	b.m.threads = append(b.m.threads, wt)
	b.m.mu.Unlock()

	done := make(chan struct{}, 1)
	go func() {
		_, _, err := h.Told(t.Context(), wt.head.ID, false, true)
		if err != nil {
			t.Errorf("Told: %v", err)
		}
		done <- struct{}{}
	}()

	// Give Told a moment to park on wakeCh, then transition state and measure wake latency.
	time.Sleep(25 * time.Millisecond)
	flippedAt := time.Now()
	b.m.mu.Lock()
	wt.inTurn = false
	wt.head.Status = Idle
	b.m.headChanged(wt)
	b.m.mu.Unlock()

	<-done
	elapsed := time.Since(flippedAt)
	if elapsed > 50*time.Millisecond {
		t.Fatalf("expected reactive low-latency wakeup (<50ms), got %v", elapsed)
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func TestScopeOverlapWarning(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	h := b.hand()

	id1, warns1, err := h.BeginPlan(b.agent, "One", "wait", Plan{Scope: []string{"src/api"}})
	b.must(err)
	if len(warns1) != 0 {
		t.Fatalf("unexpected warnings for first helper: %v", warns1)
	}

	id2, warns2, err := h.BeginPlan(b.agent, "Two", "wait", Plan{Scope: []string{"src/api/users.go"}})
	b.must(err)
	if len(warns2) == 0 || !strings.Contains(warns2[0], "overlaps") {
		t.Fatalf("expected non-fatal overlap warning, got %v", warns2)
	}

	// Non-overlapping scope produces no warning.
	id3, warns3, err := h.BeginPlan(b.agent, "Three", "wait", Plan{Scope: []string{"web/*.css"}})
	b.must(err)
	if len(warns3) != 0 {
		t.Fatalf("unexpected warnings for disjoint scope: %v", warns3)
	}

	// Invalid scope is refused.
	if _, _, err := h.BeginPlan(b.agent, "Bad", "tell", Plan{Scope: []string{"../outside"}}); err == nil {
		t.Fatal("expected traversal scope to be refused")
	}

	for _, id := range []string{id1, id2, id3} {
		_ = h.End(id)
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func TestDeadlockCycleDetection(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	h := b.hand()

	idA, _, err := h.BeginPlan(b.agent, "A", "wait", Plan{})
	b.must(err)
	idB, _, err := h.BeginPlan(b.agent, "B", "wait", Plan{WaitsOn: []string{idA}})
	b.must(err)

	// Making A wait on B creates a cycle A -> B -> A and must be refused with deadlock/cycle.
	if _, err := h.SayPlan(idA, "go", Plan{WaitsOn: []string{idB}}); err == nil || !strings.Contains(err.Error(), "deadlock") {
		t.Fatalf("expected deadlock error, got %v", err)
	}

	// Self-wait cycle is also rejected.
	if _, err := h.SayPlan(idA, "go", Plan{WaitsOn: []string{idA}}); err == nil || !strings.Contains(err.Error(), "deadlock") {
		t.Fatalf("expected self-cycle deadlock error, got %v", err)
	}

	_ = h.End(idA)
	_ = h.End(idB)
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func TestForkFromAndBoard(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	h := b.hand()

	// Create a source thread with content.
	src, err := h.Begin(b.agent, "Source", "tell")
	b.must(err)
	_, _, err = h.Told(t.Context(), src, false, true)
	b.must(err)

	// Forking from a missing thread is refused.
	if _, _, err := h.BeginPlan(b.agent, "BadFork", "tell", Plan{ForkFrom: "no-such-thread"}); err == nil {
		t.Fatal("expected missing forkFrom error")
	}

	// Forking from a valid thread seeds context bounded to mostForked chars.
	child, _, err := h.BeginPlan(b.agent, "Child", "tell", Plan{ForkFrom: src})
	b.must(err)
	_, full, err := h.Told(t.Context(), child, true, true)
	b.must(err)
	if !strings.Contains(full, "Context from thread") || !strings.Contains(full, "Source") {
		t.Fatalf("expected forkFrom context in child thread, got %q", full)
	}

	// Board is append-only and bounded to mostNotes (200).
	for i := range mostNotes + 25 {
		b.must(h.Post(fmt.Sprintf("note %d", i)))
	}
	notes, total := h.Board(0)
	if total != mostNotes || len(notes) != mostNotes {
		t.Fatalf("expected board capped at %d, got total=%d len=%d", mostNotes, total, len(notes))
	}
	if notes[0].Text != "note 25" || notes[len(notes)-1].Text != fmt.Sprintf("note %d", mostNotes+24) {
		t.Fatalf("unexpected board window: first=%q last=%q", notes[0].Text, notes[len(notes)-1].Text)
	}

	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func runGit(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Weft", "GIT_AUTHOR_EMAIL=weft@localhost",
		"GIT_COMMITTER_NAME=Weft", "GIT_COMMITTER_EMAIL=weft@localhost",
	)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

func TestWorktreeCheckGatedMerge(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable:", err)
	}
	b := newBench(t, nil)
	ctx := t.Context()
	if out, err := runGit(ctx, b.dir, nil, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(b.dir, "app.txt"), []byte("initial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runGit(ctx, b.dir, nil, "add", "-A"); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	if out, err := runGit(ctx, b.dir, nil, "commit", "-q", "-m", "init"); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}

	wtRoot := t.TempDir()
	var added []Tree
	var removed []string
	var checksFail bool
	var checksDirSeen string

	b.opts.Worktrees = &Worktrees{
		Add: func(ctx context.Context, id string, keep bool) (Tree, error) {
			headOut, err := runGit(ctx, b.dir, nil, "rev-parse", "--verify", "HEAD")
			if err != nil {
				return Tree{}, fmt.Errorf("%v: %s", err, headOut)
			}
			head := strings.TrimSpace(string(headOut))
			dir := filepath.Join(wtRoot, id)
			branch := "weft/helper-" + strings.ToLower(id)
			if out, err := runGit(ctx, b.dir, nil, "worktree", "add", "-q", "--no-track", "-b", branch, dir, head); err != nil {
				return Tree{}, fmt.Errorf("%v: %s", err, out)
			}
			tr := Tree{Work: dir, Dir: dir, Branch: branch, Base: head, Keep: keep}
			added = append(added, tr)
			return tr, nil
		},
		Remove: func(ctx context.Context, tree Tree, keep bool) error {
			removed = append(removed, tree.Dir)
			_, _ = runGit(ctx, b.dir, nil, "worktree", "remove", "--force", tree.Dir)
			_, _ = runGit(ctx, b.dir, nil, "worktree", "prune")
			if !keep {
				_, _ = runGit(ctx, b.dir, nil, "branch", "-D", tree.Branch)
			}
			return nil
		},
		Commit: func(ctx context.Context, tree Tree, message string) (string, error) {
			if out, err := runGit(ctx, tree.Dir, nil, "add", "-A"); err != nil {
				return "", fmt.Errorf("%v: %s", err, out)
			}
			st, err := runGit(ctx, tree.Dir, nil, "status", "--porcelain")
			if err != nil {
				return "", err
			}
			if len(bytes.TrimSpace(st)) > 0 {
				if out, err := runGit(ctx, tree.Dir, nil, "commit", "-q", "-m", message); err != nil {
					return "", fmt.Errorf("%v: %s", err, out)
				}
			}
			out, err := runGit(ctx, tree.Dir, nil, "rev-parse", "--verify", "HEAD")
			return strings.TrimSpace(string(out)), err
		},
		Patch: func(ctx context.Context, tree Tree, from, to string) ([]byte, error) {
			return runGit(ctx, tree.Dir, nil, "diff", "--binary", "--full-index", from, to)
		},
		Apply: func(ctx context.Context, patch []byte, check bool) error {
			args := []string{"apply", "--whitespace=nowarn"}
			if check {
				args = append(args, "--check")
			}
			args = append(args, "-")
			out, err := runGit(ctx, b.dir, patch, args...)
			if err != nil {
				return fmt.Errorf("%s", strings.TrimSpace(string(out)))
			}
			return nil
		},
	}
	b.opts.Checks = &Checker{
		Now: func() (bool, bool) { return true, false },
		Run: func(ctx context.Context, how CheckRun, tell func(Check)) error {
			checksDirSeen = how.Dir
			status := CheckPassed
			if checksFail {
				status = CheckFailed
			}
			tell(Check{Name: "unit", Status: status, Output: "boom"})
			return nil
		},
	}
	b.open()
	b.start()
	h := b.hand()

	// Case 1: passing check merges cleanly and removes worktree.
	id1, _, err := h.BeginPlan(b.agent, "Pass", "wait", Plan{Workspace: "share"})
	b.must(err)
	if len(added) != 1 {
		t.Fatalf("expected 1 worktree added, got %d", len(added))
	}
	tr1 := added[0]
	if err := os.WriteFile(filepath.Join(tr1.Work, "app.txt"), []byte("from-pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.m.mu.Lock()
	t1, err := b.m.find(id1)
	b.must(err)
	b.m.mu.Unlock()
	b.m.mergeWorktree(t1)

	if checksDirSeen != tr1.Work {
		t.Fatalf("expected checks to run inside worktree %q, got %q", tr1.Work, checksDirSeen)
	}
	got, _ := os.ReadFile(filepath.Join(b.dir, "app.txt"))
	if string(got) != "from-pass\n" {
		t.Fatalf("expected merged content in parent, got %q", got)
	}
	if _, err := os.Stat(tr1.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree cleaned up after merge")
	}
	_ = h.End(id1)

	// Case 2: failing check blocks merge, leaves parent untouched, reports failing check, cleans up worktree.
	checksFail = true
	id2, _, err := h.BeginPlan(b.agent, "Fail", "wait", Plan{Workspace: "share"})
	b.must(err)
	tr2 := added[1]
	if err := os.WriteFile(filepath.Join(tr2.Work, "app.txt"), []byte("bad-change\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.m.mu.Lock()
	t2, err := b.m.find(id2)
	b.must(err)
	b.m.mu.Unlock()
	b.m.mergeWorktree(t2)

	got, _ = os.ReadFile(filepath.Join(b.dir, "app.txt"))
	if string(got) != "from-pass\n" {
		t.Fatalf("parent must remain untouched when check fails, got %q", got)
	}
	_, said, err := h.Told(t.Context(), id2, true, false)
	b.must(err)
	if !strings.Contains(said, "NOT merged") || !strings.Contains(said, "unit") {
		t.Fatalf("expected check-gated failure note, got %q", said)
	}
	if _, err := os.Stat(tr2.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree cleaned up after failed check")
	}
	_ = h.End(id2)

	// Case 3: merge conflict aborts cleanly and leaves parent untouched.
	checksFail = false
	id3, _, err := h.BeginPlan(b.agent, "Conflict", "wait", Plan{Workspace: "share"})
	b.must(err)
	tr3 := added[2]
	if err := os.WriteFile(filepath.Join(tr3.Work, "app.txt"), []byte("conflicting\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.m.mu.Lock()
	t3, err := b.m.find(id3)
	b.must(err)
	b.m.mu.Unlock()
	b.m.mergeWorktree(t3)

	got, _ = os.ReadFile(filepath.Join(b.dir, "app.txt"))
	if string(got) != "from-pass\n" {
		t.Fatalf("parent must remain untouched on merge conflict, got %q", got)
	}
	_, said, err = h.Told(t.Context(), id3, true, false)
	b.must(err)
	if !strings.Contains(said, "Merge conflict") {
		t.Fatalf("expected merge conflict note, got %q", said)
	}
	if _, err := os.Stat(tr3.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree cleaned up after conflict")
	}
	_ = h.End(id3)

	if len(removed) != 3 {
		t.Fatalf("expected 3 worktrees cleaned up, got %d", len(removed))
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}
