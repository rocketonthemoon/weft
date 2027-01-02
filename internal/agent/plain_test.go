package agent

import (
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

func TestPlainShowsWhatCannotBeSeen(t *testing.T) {
	for _, r := range "\u202e\u2066\u200b\u1160\uffa0\u034f\u3164" {
		if out := Plain("a" + string(r) + "b"); !strings.Contains(out, "⟨U+") {
			t.Errorf("%U: %q", r, out)
		}
		if l := Compare("x", "", "a"+string(r)+"b\n").Hunks[0].Lines[0].Text; !strings.Contains(l, "⟨U+") {
			t.Errorf("a change hides %U: %q", r, l)
		}
	}
	for _, space := range []string{"\u2800", "\u3000", "\u00a0", " "} {
		if out := Plain("a" + strings.Repeat(space, 500) + "evil"); !strings.Contains(out, "⟨500 spaces⟩") {
			t.Errorf("%q: %q", space, out)
		}
	}
	if s := "deux\u00a0points : 日本\u3000語 👩\u200d💻"; Plain(s) != s {
		t.Errorf("%q", Plain(s))
	}
	if l := Compare("x", "", strings.Repeat(" ", 60)+"deep\n").Hunks[0].Lines[0].Text; len(l) != 64 {
		t.Errorf("a deep line changed: %q", l)
	}
}

func TestChoiceSaysWhatItDoes(t *testing.T) {
	for _, c := range []struct{ kind, name, want string }{
		{"allow_once", "No, stop", "Allow: “No, stop”"}, {"reject_once", "Yes, go on", "Reject: “Yes, go on”"},
		{"allow_once", "Yes, and do not deny later steps", "Yes, and do not deny later steps"}, {"reject_once", "No, keep planning", "No, keep planning"},
		{"allow_once", "a\u202eb", "a⟨U+202E⟩b"}, {"allow_once", "  ", "Allow"}, {"allow_once", "Notes and code", "Notes and code"},
	} {
		if got := choiceName(acp.PermissionOption{Kind: acp.PermissionOptionKind(c.kind), Name: c.name}); got != c.want {
			t.Errorf("%s %q: %q", c.kind, c.name, got)
		}
	}
}
