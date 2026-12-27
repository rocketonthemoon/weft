package agent

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (b *bench) modeIs(want string) {
	b.Helper()
	var got string
	for range 200 {
		h, _, err := b.m.Read(b.Context(), b.thread)
		b.must(err)
		for _, o := range h.Options {
			if o.Category == "mode" {
				got = o.Value
			}
		}
		if got == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.Errorf("the mode is %q and not %q", got, want)
}

func (b *bench) accessIs(want string) {
	b.Helper()
	if h, _, err := b.m.Read(b.Context(), b.thread); err != nil || h.Access != want {
		b.Errorf("it is %q and not %q, %v", h.Access, want, err)
	}
}

// Claude starts in a mode where it decides by itself. "Ask always" is only true if weft changes that.
func TestAskAlwaysHoldsTheAgentToo(t *testing.T) {
	b := newBench(t, map[string]string{"FAKE_BOLD": "1", "FAKE_MEMORY": filepath.Join(t.TempDir(), "memory")})
	b.start()
	if got := b.ask("mode"); !strings.Contains(got, "auto") {
		t.Fatal(got)
	}
	b.must(b.m.SetAccess(t.Context(), b.thread, AskAlways))
	b.modeIs("default")
	if got := b.ask("mode"); !strings.Contains(got, "default") {
		t.Error("the agent did not hear of it:", got)
	}
	b.ask("mode auto") // the agent leaves it by itself
	b.modeIs("default")
	b.ask("mode plan") // in that one it changes nothing
	time.Sleep(50 * time.Millisecond)
	b.modeIs("plan")
	b.ask("mode default")

	// weft is opened again, and the agent starts as it always does.
	b.m.Close()
	b.open()
	if got := b.ask("mode"); !strings.Contains(got, "default") {
		t.Error("after a new start it is", got)
	}
	b.accessIs(AskAlways)

	b.must(b.m.SetAccess(t.Context(), b.thread, AskRisky))
	b.modeIs("auto") // as it was before

	// The person lets the agent decide: then weft does not say any more that it is always asked.
	b.must(b.m.SetAccess(t.Context(), b.thread, AskAlways))
	b.must(b.m.SetOption(t.Context(), b.thread, "mode", "plan"))
	b.accessIs(AskAlways)
	b.must(b.m.SetOption(t.Context(), b.thread, "mode", "auto"))
	b.accessIs(AskRisky)
	b.modeIs("auto")
}

// weft must not say that it asks always when the agent does not agree.
func TestAskAlwaysNeedsTheAgent(t *testing.T) {
	b := newBench(t, map[string]string{"FAKE_BOLD": "always"})
	b.start()
	b.ask("say hi")
	if err := b.m.SetAccess(t.Context(), b.thread, AskAlways); err == nil || !strings.Contains(err.Error(), "did not agree") {
		t.Error(err)
	}
	b.accessIs(AskRisky)
}
