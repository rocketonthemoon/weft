package agent

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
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
			if _, err := runGit(ctx, b.dir, nil, "worktree", "remove", "--force", tree.Dir); err != nil {
				_ = os.RemoveAll(tree.Dir)
			}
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

	// Hold helpers in waitDeps so no agent subprocess opens tr.Work (Windows locks a process's cwd).
	blocker := newThread("wt-blocker", b.agent)
	blocker.loaded = true
	blocker.inTurn = true
	blocker.doing, blocker.endDoing = context.WithCancel(t.Context())
	blocker.head.Parent = b.thread
	blocker.head.Status = Working
	b.m.mu.Lock()
	b.m.threads = append(b.m.threads, blocker)
	b.m.mu.Unlock()
	defer func() {
		b.m.mu.Lock()
		blocker.inTurn = false
		blocker.head.Status = Idle
		end := blocker.endDoing
		b.m.poke()
		b.m.mu.Unlock()
		end()
	}()

	// Case 1: passing check merges cleanly and removes worktree.
	id1, _, err := h.BeginPlan(b.agent, "Pass", "wait", Plan{Workspace: "share", WaitsOn: []string{blocker.head.ID}})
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
	id2, _, err := h.BeginPlan(b.agent, "Fail", "wait", Plan{Workspace: "share", WaitsOn: []string{blocker.head.ID}})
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
	id3, _, err := h.BeginPlan(b.agent, "Conflict", "wait", Plan{Workspace: "share", WaitsOn: []string{blocker.head.ID}})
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

func TestBeginPlanCanceledWaitDepsDoesNotStart(t *testing.T) {
	b := newBench(t, nil)
	wtDir := t.TempDir()
	b.opts.Worktrees = &Worktrees{
		Add: func(ctx context.Context, id string, keep bool) (Tree, error) {
			d := filepath.Join(wtDir, id)
			if err := os.MkdirAll(d, 0o755); err != nil {
				return Tree{}, err
			}
			return Tree{Work: d, Dir: d, Branch: "weft/helper-" + strings.ToLower(id), Base: "abc", Keep: keep}, nil
		},
		Remove: func(ctx context.Context, tree Tree, keep bool) error {
			return os.RemoveAll(tree.Dir)
		},
	}
	b.open()
	b.start()
	h := b.hand()

	slowID, _, err := h.BeginPlan(b.agent, "Slow", "wait", Plan{})
	b.must(err)

	childID, _, err := h.BeginPlan(b.agent, "Dependent", "tell", Plan{
		WaitsOn:   []string{slowID},
		Workspace: "share",
	})
	b.must(err)

	// Stop the dependent helper while slowID is still working: waitDeps returns false,
	// its worktree is removed, and it must NEVER start in the parent project.
	b.must(b.m.Stop(childID))
	time.Sleep(100 * time.Millisecond)

	b.m.mu.Lock()
	child, err := b.m.find(childID)
	b.must(err)
	inTurn := child.inTurn
	status := child.head.Status
	proc := child.proc
	turns := child.head.Turns
	b.m.mu.Unlock()
	if inTurn || proc != nil || turns != 0 || status != Idle {
		t.Fatalf("stopped dependent helper must be Idle and never start (inTurn=%v proc=%v turns=%d status=%s)", inTurn, proc != nil, turns, status)
	}

	_ = h.End(slowID)
	_ = h.End(childID)
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func TestCleanScopeNormalization(t *testing.T) {
	cleaned, err := cleanScope([]string{"src/./api", "src//api/", "./src/api"})
	if err != nil {
		t.Fatalf("cleanScope: %v", err)
	}
	if len(cleaned) != 1 || cleaned[0] != "src/api" {
		t.Fatalf("expected deduplicated [src/api], got %v", cleaned)
	}
	for _, bad := range []string{"../outside", "src/../api", "/abs/path"} {
		if _, err := cleanScope([]string{bad}); err == nil {
			t.Errorf("expected %q to be refused", bad)
		}
	}
	if !scopesOverlap("src/api", cleaned[0]) {
		t.Fatalf("expected normalized scope %q to overlap src/api", cleaned[0])
	}
}

func TestWorktreeWriteTextFilePreservesExecMode(t *testing.T) {
	b := newBench(t, nil)
	b.open()
	wtDir := t.TempDir()
	script := filepath.Join(wtDir, "run.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.m.mu.Lock()
	th := newThread("wt-mode", b.agent)
	th.loaded = true
	th.inTurn = true
	th.head.Access = Full
	th.h = &helpState{
		tree:  &Tree{Work: wtDir, Dir: wtDir, Branch: "weft/helper-mode"},
		roots: []string{filepath.Clean(wtDir)},
	}
	b.m.threads = append(b.m.threads, th)
	b.m.mu.Unlock()
	t.Cleanup(func() {
		b.m.mu.Lock()
		th.inTurn = false
		b.m.mu.Unlock()
	})

	c := &client{m: b.m, t: th}
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: script, Content: "#!/bin/sh\necho new\n"}); err != nil {
		t.Fatalf("WriteTextFile: %v", err)
	}
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("expected executable mode preserved, got %#o", info.Mode().Perm())
	}
	got, _ := os.ReadFile(script)
	if string(got) != "#!/bin/sh\necho new\n" {
		t.Fatalf("unexpected content: %q", got)
	}
}

func TestWorktreeRiskyPathsAndFailMergeKeepsBranch(t *testing.T) {
	risky := riskyWorktreePaths([]string{"src/main.go", ".env", ".env.example", "certs/server.key", "node_modules/a/index.js", "dist/app.js"})
	want := []string{".env", "certs/server.key", "node_modules/a/index.js", "dist/app.js"}
	if strings.Join(risky, ",") != strings.Join(want, ",") {
		t.Fatalf("riskyWorktreePaths = %v, want %v", risky, want)
	}
	// Spaces in patch paths and subdir prefix stripping.
	patch := []byte("diff --git a/sub/a b.txt b/sub/a b.txt\n--- a/sub/a b.txt\n+++ b/sub/a b.txt\n")
	paths := patchPaths(patch, Tree{Dir: "/repo", Work: "/repo/sub"})
	if len(paths) != 1 || paths[0] != "a b.txt" {
		t.Fatalf("patchPaths = %v, want [a b.txt]", paths)
	}

	b := newBench(t, nil)
	var keptPassed bool
	b.opts.Worktrees = &Worktrees{
		Remove: func(ctx context.Context, tree Tree, keep bool) error {
			keptPassed = keep
			return nil
		},
	}
	b.open()
	b.m.mu.Lock()
	th := newThread("fail-keep", b.agent)
	th.loaded = true
	th.h = &helpState{tree: &Tree{Work: "/w", Dir: "/w", Branch: "weft/helper-keep", Keep: false}}
	b.m.threads = append(b.m.threads, th)
	b.m.mu.Unlock()
	b.m.failMerge(th, *th.h.tree, "failed", nil)
	if !keptPassed {
		t.Fatal("expected failMerge to preserve branch (keep=true) even for workspace share")
	}
}

func TestBoardStripsANSIAndBidi(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	h := b.hand()
	b.must(h.Post("\x1b[31mhi\x1b[0m\x1b]52;c;evil\x07\u202Espoof\u2066!\x07"))
	notes, total := h.Board(10)
	if total != 1 || len(notes) != 1 {
		t.Fatalf("unexpected board: total=%d len=%d", total, len(notes))
	}
	if strings.ContainsAny(notes[0].Text, "\x1b\x07\u202E\u2066") {
		t.Fatalf("unsafe runes leaked into stored board note: %q", notes[0].Text)
	}
	if notes[0].Text != "hispoof!" {
		t.Fatalf("unexpected cleaned note: %q", notes[0].Text)
	}
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
}

func TestMergeWorktreeConcurrentChecksAndStopCancellation(t *testing.T) {
	b := newBench(t, nil)
	applyCalled := false
	wtDir := t.TempDir()
	b.opts.Worktrees = &Worktrees{
		Commit: func(ctx context.Context, tree Tree, message string) (string, error) {
			return "commit-2", nil
		},
		Patch: func(ctx context.Context, tree Tree, from, to string) ([]byte, error) {
			return []byte("diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n"), nil
		},
		Apply: func(ctx context.Context, patch []byte, check bool) error {
			applyCalled = true
			return nil
		},
		Remove: func(ctx context.Context, tree Tree, keep bool) error {
			return nil
		},
	}
	b.opts.Checks = &Checker{
		Now: func() (bool, bool) { return true, false },
		Run: func(ctx context.Context, how CheckRun, tell func(Check)) error {
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() {
					tell(Check{Name: fmt.Sprintf("check-%d", i%3), Status: CheckPassed})
				})
			}
			wg.Wait()
			return nil
		},
	}
	b.open()
	b.m.mu.Lock()
	th := newThread("merge-race", b.agent)
	th.loaded = true
	th.inTurn = true
	th.doing, th.endDoing = context.WithCancel(t.Context())
	th.h = &helpState{tree: &Tree{Work: wtDir, Dir: wtDir, Branch: "weft/helper-race"}, applied: "commit-1"}
	b.m.threads = append(b.m.threads, th)
	b.m.mu.Unlock()

	b.m.mergeWorktree(th)
	if !applyCalled {
		t.Fatal("expected Apply called when checks pass and thread is active")
	}

	// Now verify Stop during checks cancels merge and skips Apply.
	applyCalled = false
	b.m.mu.Lock()
	th.doing, th.endDoing = context.WithCancel(t.Context())
	th.stopping = false
	th.h = &helpState{tree: &Tree{Work: wtDir, Dir: wtDir, Branch: "weft/helper-stop"}, applied: "commit-1"}
	b.m.mu.Unlock()
	b.opts.Checks.Run = func(ctx context.Context, how CheckRun, tell func(Check)) error {
		b.m.mu.Lock()
		th.stopping = true
		end := th.endDoing
		b.m.mu.Unlock()
		end()
		tell(Check{Name: "unit", Status: CheckPassed})
		return nil
	}
	b.m.mergeWorktree(th)
	if applyCalled {
		t.Fatal("expected Apply skipped after thread stop")
	}
	b.m.mu.Lock()
	th.inTurn = false
	th.endDoing()
	b.m.mu.Unlock()
}

func TestCreateTerminalRejectsSymlinkCwdEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks may require elevated privileges on Windows")
	}
	b := newBench(t, nil)
	b.open()
	outsideDir := t.TempDir()
	linkPath := filepath.Join(b.dir, "escape-link")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	b.m.mu.Lock()
	th := newThread("term-sym", b.agent)
	th.loaded = true
	th.inTurn = true
	th.head.Access = Full
	b.m.threads = append(b.m.threads, th)
	b.m.mu.Unlock()
	t.Cleanup(func() {
		b.m.mu.Lock()
		th.inTurn = false
		b.m.mu.Unlock()
	})

	c := &client{m: b.m, t: th}
	_, err := c.CreateTerminal(t.Context(), acp.CreateTerminalRequest{Command: "echo hi", Cwd: &linkPath})
	if err == nil {
		t.Fatal("expected CreateTerminal to reject symlink CWD escaping project root")
	}
}
