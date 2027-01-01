package live

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestRemoteRedactToolDiffs(t *testing.T) {
	// Risky path should be redacted and marked Redacted=true.
	risky := redactToolDiffs([]agent.Diff{{
		Path:  ".env.local",
		Plus:  1,
		Minus: 0,
		Hunks: []agent.Hunk{{OldLine: 1, NewLine: 1, Lines: []agent.Line{{Op: "+", Text: "API_KEY=secret"}}}},
	}}, true)
	if len(risky) != 1 || !risky[0].Redacted || risky[0].Truncated {
		t.Fatalf("expected risky diff Redacted=true Truncated=false, got %+v", risky)
	}
	if len(risky[0].Hunks) != 1 || !strings.Contains(risky[0].Hunks[0].Lines[0].Text, "redacted") {
		t.Fatalf("expected redacted placeholder line, got %+v", risky[0].Hunks)
	}

	// Normal small diff should set neither Redacted nor Truncated.
	small := redactToolDiffs([]agent.Diff{{
		Path:  "ui/app.ts",
		Plus:  1,
		Minus: 1,
		Hunks: []agent.Hunk{{OldLine: 1, NewLine: 1, Lines: []agent.Line{{Op: "-", Text: "old"}, {Op: "+", Text: "new"}}}},
	}}, true)
	if len(small) != 1 || small[0].Redacted || small[0].Truncated {
		t.Fatalf("expected small diff Redacted=false Truncated=false, got %+v", small)
	}

	// Diff exceeding 24 lines should set Truncated=true and cap lines at 24.
	many := make([]agent.Line, 30)
	for i := range many {
		many[i] = agent.Line{Op: "+", Text: fmt.Sprintf("line %d", i)}
	}
	large := redactToolDiffs([]agent.Diff{{
		Path:  "internal/big.go",
		Plus:  30,
		Hunks: []agent.Hunk{{OldLine: 1, NewLine: 1, Lines: many}},
	}}, true)
	if len(large) != 1 || !large[0].Truncated || large[0].Redacted {
		t.Fatalf("expected large diff Truncated=true Redacted=false, got %+v", large)
	}
	if got := len(large[0].Hunks[0].Lines); got != 24 {
		t.Fatalf("expected 24 capped lines, got %d", got)
	}

	// Secret scrubbing inside non-risky paths remains active, and DTO shadows Diffs in JSON.
	secret := redactToolDiffs([]agent.Diff{{
		Path:  "config.txt",
		Plus:  1,
		Hunks: []agent.Hunk{{OldLine: 1, NewLine: 1, Lines: []agent.Line{{Op: "+", Text: "token=sk-1234567890abcdefghijklmnop"}}}},
	}}, true)
	if strings.Contains(secret[0].Hunks[0].Lines[0].Text, "sk-1234567890") {
		t.Fatalf("expected secret token scrubbed, got %q", secret[0].Hunks[0].Lines[0].Text)
	}
	dto := remoteToolDTO{Tool: agent.Tool{ID: "t1", Kind: "edit"}, Diffs: risky}
	b, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal dto: %v", err)
	}
	if !strings.Contains(string(b), `"redacted":true`) {
		t.Fatalf("expected JSON to include redacted:true, got %s", b)
	}
}

func TestStepsHideSecretsAndPictures(t *testing.T) {
	in := redactInput(json.RawMessage(`{"password":"hunter2hunter2","n":12345678901234567890,"env":{"api_key":"abcdefgh1234"},"files":{".env":"A=1"},"list":["token=abcdef123456"],"page":"/liked"}`), true)
	for _, bad := range []string{"hunter2", "abcdefgh1234", "A=1", "abcdef123456"} {
		if strings.Contains(string(in), bad) {
			t.Errorf("%s is still there: %s", bad, in)
		}
	}
	for _, good := range []string{`"page":"/liked"`, "12345678901234567890"} {
		if !strings.Contains(string(in), good) {
			t.Errorf("%s is gone: %s", good, in)
		}
	}
	if off := string(redactInput(json.RawMessage(`{"password":"hunter2hunter2"}`), false)); !strings.Contains(off, "hunter2") {
		t.Errorf("hidden although the person switched that off: %s", off)
	}
	b, err := json.Marshal(remoteToolDTO{Tool: agent.Tool{ID: "t", Images: []agent.Image{{Data: "cGljdHVyZQ==", Mime: "image/png"}}}, Pictures: 1})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "cGljdHVyZQ") || !strings.Contains(string(b), `"pictures":1`) {
		t.Errorf("the picture itself is sent along: %s", b)
	}
}

func TestRemoteForbiddenModeValues(t *testing.T) {
	for _, val := range []string{"bypassPermissions", "full", "full-access", "full_access", "yolo", "dontAsk", "dangerously-skip-permissions"} {
		if !isForbiddenModeValue("mode", "mode", val) {
			t.Fatalf("expected mode %q to be forbidden", val)
		}
	}
	for _, val := range []string{"default", "acceptEdits", "plan"} {
		if isForbiddenModeValue("mode", "mode", val) {
			t.Fatalf("expected mode %q to be allowed", val)
		}
	}
	if isForbiddenModeValue("model", "model", "full") {
		t.Fatal("non-mode option should not be blocked by mode filter")
	}
}

func TestPhoneShowsThePlanItApproves(t *testing.T) {
	tool := &agent.Tool{ID: "1", Kind: "switch_mode", Title: "Approve Plan", Output: "# Faster ferry\n1. Cut the list",
		Choices: []agent.Choice{{ID: "all", Name: "Yes, and bypass permissions", Kind: "allow_always"}, {ID: "yes", Name: "Yes, manually approve edits", Kind: "allow_once"}, {ID: "no", Name: "No, keep planning", Kind: "reject_once"}}}
	g, ok := buildGateView(1, agent.Head{ID: "t"}, agent.Entry{ID: 2, Type: "tool", Tool: tool}, true)
	if !ok || g.Text != tool.Output || g.Verb != "switch_mode" || len(g.Choices) != 2 {
		t.Errorf("%v %+v", ok, g)
	}
	tool.Kind, tool.Command, tool.Output = "execute", "npm test", "earlier output"
	if g, _ = buildGateView(1, agent.Head{}, agent.Entry{Tool: tool}, true); g.Text != "" {
		t.Errorf("a command shows %q", g.Text)
	}
}
