package live

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestAFormOnAPhone(t *testing.T) {
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	el := &agent.Elicitation{ID: "elicit:1", Message: "Which token? " + secret, Fields: []agent.ElicitationField{
		{Name: "q", Type: "enum", Title: "Token", Default: secret, Options: []agent.ElicitationOption{
			{Value: "none", Title: "None", Description: "Without " + secret}, {Value: secret, Title: secret},
		}},
		{Name: "many", Type: "multiselect", Options: []agent.ElicitationOption{{Value: "a", Title: "A"}, {Value: secret, Title: "B"}}},
		{Name: "note", Type: "string", Default: "use " + secret},
	}, Values: map[string]any{"note": secret, "many": []any{"a", secret}}}
	before, _ := json.Marshal(el)

	got := phoneForm(el, true)
	if b, _ := json.Marshal(got); strings.Contains(string(b), secret) {
		t.Fatalf("a secret goes to the phone: %s", b)
	}
	if b, _ := json.Marshal(el); string(b) != string(before) {
		t.Error("the form itself changed")
	}
	if got.Fields[0].Options[0].Value != "none" || got.Fields[2].Default != nil {
		t.Errorf("%+v", got.Fields)
	}
	back := formValues(el, map[string]any{
		"q": got.Fields[0].Options[1].Value, "many": []any{"a", got.Fields[1].Options[1].Value}, "note": placeOf + "0",
	})
	if want := map[string]any{"q": secret, "many": []any{"a", secret}, "note": placeOf + "0"}; !reflect.DeepEqual(back, want) {
		t.Errorf("%v", back)
	}
	if b, _ := json.Marshal(phoneForm(el, false)); string(b) != string(before) {
		t.Errorf("nothing is left out when nothing should be: %s", b)
	}
}

func TestAnAnswerHoldsForTheFormItWasGivenTo(t *testing.T) {
	gate := func(option string) string {
		g, ok := buildGateView(1, agent.Head{ID: "t"}, agent.Entry{ID: 3, Tool: &agent.Tool{
			Words:       "Input requested",
			Choices:     []agent.Choice{{ID: "elicit:accept", Name: "Submit", Kind: "elicitation_accept"}},
			Elicitation: &agent.Elicitation{Message: "Which?", Fields: []agent.ElicitationField{{Name: "q", Type: "enum", Options: []agent.ElicitationOption{{Value: option, Title: "Yes"}}}}},
		}}, true)
		if !ok || g.Kind != "form" || g.Form == nil {
			t.Fatalf("%+v", g)
		}
		return g.WordsSHA256
	}
	first, again, other := gate("a"), gate("a"), gate("b")
	if first != again || first == other {
		t.Error("the answer is not bound to the options")
	}
}
