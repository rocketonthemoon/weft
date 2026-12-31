package fakeagent

import (
	"context"
	"encoding/json"

	acp "github.com/coder/acp-go-sdk"
)

func (a *Agent) elicit(ctx context.Context, session acp.SessionId, spec string, say func(string)) {
	var req acp.CreateElicitationRequest
	switch spec {
	case "invalid":
		minLen, maxLen := int64(10), int64(2)
		req = acp.CreateElicitationRequest{Form: &acp.CreateElicitationForm{
			Mode:    "form",
			Message: "Broken schema",
			Session: &acp.ElicitationSessionScope{SessionId: session},
			RequestedSchema: acp.ElicitationSchema{
				Type: acp.ElicitationSchemaType("object"),
				Properties: map[string]acp.ElicitationPropertySchema{
					"name": {String: &acp.ElicitationPropertySchemaString{Type: "string", MinLength: &minLen, MaxLength: &maxLen}},
				},
			},
		}}
	case "url":
		req = acp.CreateElicitationRequest{Url: &acp.CreateElicitationUrl{
			Mode:          "url",
			ElicitationId: "u1",
			Message:       "Visit URL",
			Url:           "https://example.com",
		}}
	default:
		title := "Deploy settings"
		minLen, maxLen := int64(2), int64(20)
		minNum, maxNum := 1.0, 10.0
		req = acp.CreateElicitationRequest{Form: &acp.CreateElicitationForm{
			Mode:    "form",
			Message: "Enter deploy details",
			Session: &acp.ElicitationSessionScope{SessionId: session},
			RequestedSchema: acp.ElicitationSchema{
				Type:     acp.ElicitationSchemaType("object"),
				Title:    &title,
				Required: []string{"service", "env"},
				Properties: map[string]acp.ElicitationPropertySchema{
					"service":  {String: &acp.ElicitationPropertySchemaString{Type: "string", Title: acp.Ptr("Service"), MinLength: &minLen, MaxLength: &maxLen}},
					"replicas": {Integer: &acp.ElicitationPropertySchemaInteger{Type: "integer", Title: acp.Ptr("Replicas"), Minimum: acp.Ptr(int64(1)), Maximum: acp.Ptr(int64(10))}},
					"ratio":    {Number: &acp.ElicitationPropertySchemaNumber{Type: "number", Title: acp.Ptr("Ratio"), Minimum: &minNum, Maximum: &maxNum}},
					"dryRun":   {Boolean: &acp.ElicitationPropertySchemaBoolean{Type: "boolean", Title: acp.Ptr("Dry run"), Default: acp.Ptr(false)}},
					"env":      {String: &acp.ElicitationPropertySchemaString{Type: "string", Title: acp.Ptr("Environment"), Enum: []string{"staging", "prod"}}},
				},
			},
		}}
	}
	res, err := a.conn.CreateElicitation(ctx, req)
	if err != nil {
		say("err:" + err.Error())
		return
	}
	switch {
	case res.Accept != nil:
		b, _ := json.Marshal(res.Accept.Content)
		say("accept:" + string(b))
	case res.Decline != nil:
		say("decline")
	case res.Cancel != nil:
		say("cancel")
	default:
		say("unknown")
	}
}
