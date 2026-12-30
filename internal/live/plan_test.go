package live

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/gitcli"
)

func TestThreadBoardAndScopeAndWorktreeTools(t *testing.T) {
	d := newDeck(t, nil)
	d.access(agent.Full)

	// Board starts empty, accepts posts, and returns notes via thread_read.
	d.has(d.ask(`tool thread_read {"board":true}`), "Board is empty.")
	d.has(d.ask(`tool thread_read {"post":"API contract ready"}`), "Posted.")
	d.has(d.ask(`tool thread_read {"board":true}`), "API contract ready", "handoff board")

	// Missing all of thread, board, post returns a clear mistake.
	d.has(d.ask(`tool thread_read {}`), "Give thread, board, or post.")

	// Combining post with thread is rejected instead of silently ignoring thread.
	d.has(d.ask(`tool thread_read {"post":"note","thread":"`+d.thread+`"}`), "cannot be combined with thread")

	// Scope overlap warning is non-fatal via thread_ask.
	out1 := d.ask(`tool thread_ask {"agent":"Skipper","title":"S1","text":"wait","scope":["src/ui"]}`)
	d.has(out1, "It works in thread ")
	out2 := d.ask(`tool thread_ask {"agent":"Skipper","title":"S2","text":"wait","scope":["src/ui/button.svelte"]}`)
	d.has(out2, "It works in thread ", "overlaps")

	// Clean up helpers.
	d.call("POST", "/live/threads/stop", map[string]string{"thread": d.thread}, nil, 200)
	d.until(d.thread, agent.Idle)
}

func TestWorktreesServerIntegration(t *testing.T) {
	d := newDeck(t, nil)
	ctx := t.Context()
	if err := gitcli.Start(ctx, d.dir, os.Environ()); err != nil {
		t.Skip("git unavailable:", err)
	}
	if err := os.WriteFile(filepath.Join(d.dir, "hello.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := gitcli.Open(ctx, d.dir, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CommitAll(ctx, "init"); err != nil {
		t.Fatal(err)
	}
	d.s.mu.Lock()
	ss := d.s.session
	d.s.mu.Unlock()
	if err := d.s.trust(ctx, ss); err != nil {
		t.Fatal(err)
	}

	wt := d.s.worktrees(ss)
	tr, err := wt.Add(ctx, "TESTID1", false)
	if err != nil {
		t.Fatalf("wt.Add: %v", err)
	}
	if !strings.HasPrefix(tr.Branch, "weft/helper-") {
		t.Fatalf("unexpected branch %q", tr.Branch)
	}
	if err := os.WriteFile(filepath.Join(tr.Work, "hello.txt"), []byte("isolated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commit, err := wt.Commit(ctx, tr, "helper change")
	if err != nil {
		t.Fatalf("wt.Commit: %v", err)
	}
	patch, err := wt.Patch(ctx, tr, tr.Base, commit)
	if err != nil {
		t.Fatalf("wt.Patch: %v", err)
	}
	if err := wt.Apply(ctx, patch, true); err != nil {
		t.Fatalf("wt.Apply --check: %v", err)
	}
	if err := wt.Apply(ctx, patch, false); err != nil {
		t.Fatalf("wt.Apply: %v", err)
	}
	got, _ := os.ReadFile(filepath.Join(d.dir, "hello.txt"))
	if strings.ReplaceAll(string(got), "\r\n", "\n") != "isolated\n" {
		t.Fatalf("expected isolated change applied, got %q", got)
	}
	if err := wt.Remove(ctx, tr, false); err != nil {
		t.Fatalf("wt.Remove: %v", err)
	}
	if _, err := os.Stat(tr.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree dir removed")
	}

	// Stale orphaned worktree left on disk is swept while preserving its branch.
	stale, err := wt.Add(ctx, "STALE1", false)
	if err != nil {
		t.Fatalf("wt.Add stale: %v", err)
	}
	d.s.sweepWorktrees(ctx, ss)
	if _, err := os.Stat(stale.Dir); !os.IsNotExist(err) {
		t.Fatalf("expected stale worktree dir swept, err=%v", err)
	}
	if _, err := r.Branches(ctx); err != nil {
		t.Fatalf("r.Branches: %v", err)
	}

	// Peer board display strips ANSI escapes, control chars, and bidi overrides.
	d.access(agent.Full)
	out := d.ask("tool thread_read " + `{"post":"\u001b[31mhello\u001b[0m\u202e\u0007world","board":true}`)
	if strings.ContainsAny(out, "\x1b\x07\u202e") || !strings.Contains(out, "helloworld") {
		t.Fatalf("expected ANSI/bidi stripped from board display, got %q", out)
	}
}

func TestTaskPlanLinesAndChooseRole(t *testing.T) {
	got := taskPlanLines("share", []string{"src/api", "ui/*.ts"}, []string{"t1"}, "t0")
	for _, want := range []string{"Workspace: share", "Scope: src/api, ui/*.ts", "Waits on: t1", "Fork from: t0"} {
		if !strings.Contains(got, want) {
			t.Fatalf("taskPlanLines missing %q in %q", want, got)
		}
	}
	if empty := taskPlanLines("", nil, nil, ""); empty != "" {
		t.Fatalf("expected empty taskPlanLines, got %q", empty)
	}
	if msg := (step{Do: "choose", Role: "combobox", Text: "Dark"}).check(); msg != "" {
		t.Fatalf("expected role-only choose allowed, got %q", msg)
	}
	if msg := (step{Do: "choose", Text: "Dark"}).check(); msg == "" {
		t.Fatal("expected choose without target rejected")
	}
}
