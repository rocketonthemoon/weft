package agent

import (
	"fmt"
	"strings"
	"testing"
)

func TestGoalWordsBudget(t *testing.T) {
	g := &Goal{Text: "all tests pass", Turns: 1, still: 2, idle: 1}
	got := goalWords(g, "Not reached yet.", "", nil)
	want := fmt.Sprintf("Turn %d (still: %d/%d, idle: %d/%d)", 2, 2, stillTurns, 1, idleTurns)
	if !strings.Contains(got, want) {
		t.Fatalf("expected %q in goalWords output:\n%s", want, got)
	}
	if !strings.Contains(got, "all tests pass") {
		t.Errorf("expected goal text in output:\n%s", got)
	}

	g0 := &Goal{Text: "ship it"}
	got0 := goalWords(g0, "Not reached yet.", "", nil)
	want0 := fmt.Sprintf("Turn 1 (still: 0/%d, idle: 0/%d)", stillTurns, idleTurns)
	if !strings.Contains(got0, want0) {
		t.Fatalf("expected %q in goalWords output:\n%s", want0, got0)
	}
}
