package agent

import (
	"encoding/json"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"
)

func TestSteeringCapabilityDetection(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"init meta object", map[string]string{"FAKE_STEER": "1"}, true},
		{"agent capabilities meta bool", map[string]string{"FAKE_STEER": "cap"}, true},
		{"session response meta", map[string]string{"FAKE_STEER": "session"}, true},
		{"unsupported", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, tc.env)
			b.start()
			h, _ := b.look()
			if h.Midway != tc.want {
				t.Errorf("Midway = %v, want %v", h.Midway, tc.want)
			}
		})
	}
}

func TestSteerMidTurnAndFallback(t *testing.T) {
	t.Parallel()
	t.Run("steers mid-turn without aborting", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, map[string]string{"FAKE_STEER": "session"})
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 600\nsay first\nstep 600\nsay second"}))
		b.waitFor("working", func(_ Head, l []Entry) bool { return len(l) > 1 })

		steered, err := b.m.Steer(b.thread, Request{Text: "say steered"})
		b.must(err)
		if !steered {
			t.Fatalf("expected Steer to inject mid-turn")
		}
		h, list := b.until(Idle)
		got := inOrder(list)
		if strings.Contains(got, "Stopped") {
			t.Errorf("steer should not stop the turn: %s", got)
		}
		if !strings.Contains(got, "> say steered") || !strings.Contains(got, "steered") {
			t.Errorf("steered message missing from thread: %s", got)
		}
		if h.Turns != 1 || len(h.Queue) != 0 {
			t.Errorf("want 1 turn and empty queue, got %d turns, %+v", h.Turns, h.Queue)
		}
	})

	t.Run("falls back to queue when unsupported", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 400\nsay first"}))
		b.waitFor("working", func(_ Head, l []Entry) bool { return len(l) > 1 })

		steered, err := b.m.Steer(b.thread, Request{Text: "say queued"})
		b.must(err)
		if steered {
			t.Fatalf("expected Steer to return false when unsupported")
		}
		h, _ := b.look()
		if len(h.Queue) != 1 || h.Queue[0].Given || h.Queue[0].Text != "say queued" {
			t.Fatalf("expected message queued without given, got %+v", h.Queue)
		}
		h, list := b.waitFor("both turns done", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
		if got := inOrder(list); !strings.HasSuffix(got, "> say queued | queued") || h.Turns != 2 {
			t.Errorf("unexpected result (%d turns): %s", h.Turns, got)
		}
	})

	t.Run("falls back when agent refuses steering", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, map[string]string{"FAKE_STEER": "no"})
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 400\nsay first"}))
		b.waitFor("working", func(_ Head, l []Entry) bool { return len(l) > 1 })

		steered, err := b.m.Steer(b.thread, Request{Text: "say fallback"})
		b.must(err)
		if steered {
			t.Fatalf("expected Steer to return false when agent refuses")
		}
		h, list := b.waitFor("fallback completes", func(h Head, _ []Entry) bool { return h.Status == Idle && len(h.Queue) == 0 })
		if got := inOrder(list); !strings.HasSuffix(got, "> say fallback | fallback") || h.Turns != 2 {
			t.Errorf("unexpected result (%d turns): %s", h.Turns, got)
		}
	})

	t.Run("steer queued item", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, map[string]string{"FAKE_STEER": "1"})
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "step 700\nstep 500\nsay end"}))
		b.waitFor("working", func(_ Head, l []Entry) bool { return len(l) > 1 })
		b.must(b.m.Ask(b.thread, Request{Text: "say later"}))
		h, _ := b.waitFor("queued", func(h Head, _ []Entry) bool { return len(h.Queue) == 1 })
		steered, err := b.m.SteerQueued(b.thread, h.Queue[0].ID)
		b.must(err)
		if !steered {
			t.Fatalf("expected SteerQueued to inject mid-turn")
		}
		h, list := b.until(Idle)
		if h.Turns != 1 || !strings.Contains(inOrder(list), "later") {
			t.Errorf("turns=%d order=%s", h.Turns, inOrder(list))
		}
	})
}

func TestElicitationCreate(t *testing.T) {
	t.Parallel()

	findElicit := func(b *bench) Entry {
		b.Helper()
		_, list := b.waitFor("elicitation card", func(h Head, l []Entry) bool {
			return h.Status == Asking && len(l) > 0 && l[len(l)-1].Tool != nil && l[len(l)-1].Tool.Elicitation != nil
		})
		return list[len(list)-1]
	}

	t.Run("accept with validation", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "elicit"}))
		e := findElicit(b)
		el := e.Tool.Elicitation
		if el.Title != "Deploy settings" || len(el.Fields) != 5 {
			t.Fatalf("unexpected elicitation: %+v", el)
		}
		// Reject invalid values and keep the form open.
		if err := b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "a", "env": "prod"}); err == nil {
			t.Error("expected minLength validation error")
		}
		if err := b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "api", "env": "nope"}); err == nil {
			t.Error("expected enum validation error")
		}
		if err := b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "api", "env": "prod", "replicas": 99}); err == nil {
			t.Error("expected integer max validation error")
		}
		if err := b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "api", "env": "prod", "ratio": 0.5}); err == nil {
			t.Error("expected number min validation error")
		}
		if err := b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{"service": "api", "env": "prod", "extra": true}); err == nil {
			t.Error("expected unknown field error")
		}
		if err := b.m.Answer(b.thread, e.ID, elicitAccept, nil); err == nil {
			t.Error("expected bare Answer accept to require values")
		}
		// Now submit valid values.
		b.must(b.m.AnswerElicitation(b.thread, e.ID, "accept", map[string]any{
			"service":  "api",
			"env":      "staging",
			"replicas": 3,
			"ratio":    2.5,
			"dryRun":   true,
		}))
		_, list := b.until(Idle)
		last := list[len(list)-1].Text
		if !strings.HasPrefix(last, "accept:") {
			t.Fatalf("expected accept response, got %q", last)
		}
		var got map[string]any
		b.must(json.Unmarshal([]byte(strings.TrimPrefix(last, "accept:")), &got))
		if got["service"] != "api" || got["env"] != "staging" || got["replicas"] != float64(3) || got["ratio"] != 2.5 || got["dryRun"] != true {
			t.Errorf("unexpected content: %+v", got)
		}
	})

	t.Run("decline", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "elicit"}))
		e := findElicit(b)
		b.must(b.m.AnswerElicitation(b.thread, e.ID, "decline", nil))
		_, list := b.until(Idle)
		if got := list[len(list)-1].Text; got != "decline" {
			t.Errorf("got %q, want decline", got)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "elicit"}))
		e := findElicit(b)
		b.must(b.m.Answer(b.thread, e.ID, elicitCancel, nil))
		_, list := b.until(Idle)
		if got := list[len(list)-1].Text; got != "cancel" {
			t.Errorf("got %q, want cancel", got)
		}
	})

	t.Run("turn abort cleanup", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "elicit"}))
		e := findElicit(b)
		b.must(b.m.Stop(b.thread))
		h, list := b.until(Idle)
		if h.Status != Idle {
			t.Fatalf("expected Idle, got %s", h.Status)
		}
		var found *Entry
		for i := range list {
			if list[i].ID == e.ID {
				found = &list[i]
			}
		}
		if found == nil || found.Tool == nil || len(found.Tool.Choices) != 0 || found.Tool.Elicitation.Action != "cancel" {
			t.Fatalf("expected elicitation cancelled and choices cleared, got %+v", found)
		}
	})

	t.Run("rejects invalid schema and url mode", func(t *testing.T) {
		t.Parallel()
		b := newBench(t, nil)
		b.start()
		b.must(b.m.Ask(b.thread, Request{Text: "elicit invalid"}))
		_, list := b.until(Idle)
		if got := list[len(list)-1].Text; !strings.HasPrefix(got, "err:") {
			t.Errorf("expected schema error, got %q", got)
		}
		b.must(b.m.Ask(b.thread, Request{Text: "elicit url"}))
		_, list = b.until(Idle)
		if got := list[len(list)-1].Text; !strings.HasPrefix(got, "err:") {
			t.Errorf("expected url-mode error, got %q", got)
		}
	})

	t.Run("parses multiselect and titled enum", func(t *testing.T) {
		t.Parallel()
		el, err := parseElicitationForm(&acp.CreateElicitationForm{
			Mode:    "form",
			Message: "Pick targets",
			RequestedSchema: acp.ElicitationSchema{
				Type: acp.ElicitationSchemaType("object"),
				Properties: map[string]acp.ElicitationPropertySchema{
					"region": {String: &acp.ElicitationPropertySchemaString{
						Type:  "string",
						OneOf: []acp.EnumOption{{Const: "us", Title: "US East"}, {Const: "eu", Title: "EU West"}},
					}},
					"tags": {Array: &acp.ElicitationPropertySchemaArray{
						Type:     "array",
						MinItems: acp.Ptr(int64(1)),
						MaxItems: acp.Ptr(int64(2)),
						Items:    acp.MultiSelectItems{String: &acp.MultiSelectItemsString{Type: "string", Enum: []string{"web", "api", "worker"}}},
					}},
				},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, _, err := validateElicitationValues(el, map[string]any{"tags": []any{}}); err == nil {
			t.Error("expected minItems error")
		}
		if _, _, err := validateElicitationValues(el, map[string]any{"tags": []any{"web", "api", "worker"}}); err == nil {
			t.Error("expected maxItems error")
		}
		clean, content, err := validateElicitationValues(el, map[string]any{"region": "eu", "tags": []any{"web", "api"}})
		if err != nil {
			t.Fatalf("unexpected validation error: %v", err)
		}
		if clean["region"] != "eu" || content["tags"].StringArray == nil || len(*content["tags"].StringArray) != 2 {
			t.Errorf("unexpected validated output: %+v %+v", clean, content)
		}
	})
}
