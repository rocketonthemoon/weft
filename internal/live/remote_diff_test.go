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
