package agent

import (
	"testing"
)

func testControl() *Control {
	return &Control{
		Address: "http://127.0.0.1:0/agent/mcp",
		Program: []string{"weft-mcp", "tools"},
		Known:   func(string) (string, bool) { return "", false },
		Takes:   func(string, string) bool { return false },
	}
}

func TestToolReachHintTriggersOnceWithoutMCP(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.m.Control = testControl()
	b.start()

	// Turn 1: tools were offered, agent never connected or called MCP -> hint triggers once.
	b.ask("say hello")
	h, _ := b.until(Idle)
	if h.ToolReach == nil || !h.ToolReach.Offered || h.ToolReach.Connected || h.ToolReach.Calls != 0 || !h.ToolReach.Hint {
		t.Fatalf("expected one-time ToolReach hint after turn 1, got %+v", h.ToolReach)
	}

	// Turn 2: still no MCP -> hint stays silent (never noisy).
	b.ask("say again")
	h, _ = b.until(Idle)
	if h.ToolReach == nil || h.ToolReach.Hint {
		t.Fatalf("expected ToolReach hint not to re-trigger on turn 2, got %+v", h.ToolReach)
	}
}

func TestToolReachSilentWhenConnectedOrCalled(t *testing.T) {
	t.Parallel()
	t.Run("connected", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.m.Control = testControl()
		b.start()

		x := b.of(b.thread)
		b.m.mu.Lock()
		key := x.key
		b.m.mu.Unlock()
		hand := b.m.Hand(key)
		if hand == nil {
			t.Fatal("expected hand for active thread key")
		}
		hand.Connected()

		b.ask("say hello")
		h, _ := b.until(Idle)
		if h.ToolReach == nil || !h.ToolReach.Offered || !h.ToolReach.Connected || h.ToolReach.Hint {
			t.Fatalf("expected silent connected ToolReach, got %+v", h.ToolReach)
		}
	})

	t.Run("called_clears_hint", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.m.Control = testControl()
		b.start()

		b.ask("say hello")
		h, _ := b.until(Idle)
		if h.ToolReach == nil || !h.ToolReach.Hint {
			t.Fatalf("expected initial hint, got %+v", h.ToolReach)
		}

		x := b.of(b.thread)
		b.m.mu.Lock()
		key := x.key
		b.m.mu.Unlock()
		b.m.Hand(key).Count()

		h, _, err := b.m.Read(t.Context(), b.thread)
		b.must(err)
		if h.ToolReach == nil || !h.ToolReach.Connected || h.ToolReach.Calls != 1 || h.ToolReach.Hint {
			t.Fatalf("expected call to mark connected and clear hint, got %+v", h.ToolReach)
		}

		b.ask("say next")
		h, _ = b.until(Idle)
		if h.ToolReach == nil || !h.ToolReach.Connected || h.ToolReach.Calls != 1 || h.ToolReach.Hint {
			t.Fatalf("expected silent ToolReach after call, got %+v", h.ToolReach)
		}
	})

	t.Run("disabled_control_and_slash_command", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.ask("say hello")
		h, _ := b.until(Idle)
		if h.ToolReach != nil {
			t.Fatalf("expected nil ToolReach when Control is disabled, got %+v", h.ToolReach)
		}

		b2 := newBench(t, nil)
		b2.m.Control = testControl()
		b2.start()
		b2.ask("/tidy")
		h, _ = b2.until(Idle)
		if h.ToolReach != nil && h.ToolReach.Hint {
			t.Fatalf("expected slash command not to trigger ToolReach hint, got %+v", h.ToolReach)
		}
	})
}

func TestToolReachStdioFallbackIntact(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_STDIO": "1"})
	ctrl := testControl()
	b.m.Control = ctrl
	b.start()

	x := b.of(b.thread)
	b.m.mu.Lock()
	offered := x.mcpOffered
	p := x.proc
	b.m.mu.Unlock()
	if !offered {
		t.Fatal("expected mcpOffered=true for stdio bridge fallback")
	}
	got := b.m.servers(x, p)
	if len(got) != 1 || got[0].Stdio == nil || got[0].Stdio.Command != ctrl.Program[0] {
		t.Fatalf("expected stdio fallback intact, got %+v", got)
	}
}
