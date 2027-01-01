package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"
)

const (
	elicitAccept  = "elicit:accept"
	elicitDecline = "elicit:decline"
	elicitCancel  = "elicit:cancel"

	maxElicitationFields     = 32
	maxElicitationOptions    = 100
	maxElicitationStringLen  = 10000
	maxElicitationMessageLen = 4000
	maxElicitationNameLen    = 128
	maxElicitationTitleLen   = 256
	maxElicitationDescLen    = 2000
)

func clipText(s string, maxLen int) string {
	s = Plain(strings.TrimSpace(s))
	if utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	r := []rune(s)
	return string(r[:maxLen])
}

func invalidElicit(msg string) error {
	return acp.NewInvalidParams(map[string]string{"error": msg})
}

func parseElicitationForm(form *acp.CreateElicitationForm) (*Elicitation, error) {
	if form == nil {
		return nil, invalidElicit("elicitation form payload is required")
	}
	msg := strings.TrimSpace(form.Message)
	if msg == "" {
		return nil, invalidElicit("elicitation message is required")
	}
	if utf8.RuneCountInString(msg) > maxElicitationMessageLen {
		return nil, invalidElicit(fmt.Sprintf("elicitation message exceeds %d characters", maxElicitationMessageLen))
	}
	schema := form.RequestedSchema
	if schema.Type != "" && schema.Type != "object" {
		return nil, invalidElicit(fmt.Sprintf("unsupported elicitation schema type %q", schema.Type))
	}
	if len(schema.Properties) > maxElicitationFields {
		return nil, invalidElicit(fmt.Sprintf("elicitation form has too many fields (max %d)", maxElicitationFields))
	}
	reqSet := make(map[string]bool, len(schema.Required))
	for _, name := range schema.Required {
		if _, ok := schema.Properties[name]; !ok {
			return nil, invalidElicit(fmt.Sprintf("required field %q is not defined in properties", name))
		}
		reqSet[name] = true
	}

	names := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		if strings.TrimSpace(name) == "" || len(name) > maxElicitationNameLen {
			return nil, invalidElicit(fmt.Sprintf("invalid elicitation field name %q", name))
		}
		names = append(names, name)
	}
	slices.Sort(names)

	fields := make([]ElicitationField, 0, len(names))
	for _, name := range names {
		prop := schema.Properties[name]
		f, err := parseElicitationField(name, prop, reqSet[name])
		if err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}

	el := &Elicitation{
		Message: clipText(msg, maxElicitationMessageLen),
		Fields:  fields,
	}
	if schema.Title != nil {
		el.Title = clipText(*schema.Title, maxElicitationTitleLen)
	}
	if schema.Description != nil {
		el.Description = clipText(*schema.Description, maxElicitationDescLen)
	}
	return el, nil
}

func parseElicitationField(name string, prop acp.ElicitationPropertySchema, required bool) (ElicitationField, error) {
	f := ElicitationField{Name: name, Required: required}
	switch {
	case prop.String != nil:
		s := prop.String
		if s.Title != nil {
			f.Title = clipText(*s.Title, maxElicitationTitleLen)
		}
		if s.Description != nil {
			f.Description = clipText(*s.Description, maxElicitationDescLen)
		}
		if len(s.OneOf) > 0 {
			if len(s.OneOf) > maxElicitationOptions {
				return f, invalidElicit(fmt.Sprintf("field %q has too many options (max %d)", name, maxElicitationOptions))
			}
			f.Type = "enum"
			for _, o := range s.OneOf {
				if o.Const == "" && o.Title == "" {
					return f, invalidElicit(fmt.Sprintf("field %q has an empty enum option", name))
				}
				title := o.Title
				if title == "" {
					title = o.Const
				}
				opt := ElicitationOption{Value: o.Const, Title: clipText(title, maxElicitationTitleLen)}
				if o.Description != nil {
					opt.Description = clipText(*o.Description, maxElicitationDescLen)
				}
				f.Options = append(f.Options, opt)
			}
		} else if len(s.Enum) > 0 {
			if len(s.Enum) > maxElicitationOptions {
				return f, invalidElicit(fmt.Sprintf("field %q has too many options (max %d)", name, maxElicitationOptions))
			}
			f.Type = "enum"
			for _, v := range s.Enum {
				f.Options = append(f.Options, ElicitationOption{Value: v, Title: clipText(v, maxElicitationTitleLen)})
			}
		} else {
			f.Type = "string"
			if s.MinLength != nil {
				if *s.MinLength < 0 || *s.MinLength > maxElicitationStringLen {
					return f, invalidElicit(fmt.Sprintf("field %q has invalid minLength", name))
				}
				v := *s.MinLength
				f.MinLength = &v
			}
			if s.MaxLength != nil {
				if *s.MaxLength < 0 || *s.MaxLength > maxElicitationStringLen {
					return f, invalidElicit(fmt.Sprintf("field %q has invalid maxLength (max %d)", name, maxElicitationStringLen))
				}
				v := *s.MaxLength
				f.MaxLength = &v
			}
			if f.MinLength != nil && f.MaxLength != nil && *f.MinLength > *f.MaxLength {
				return f, invalidElicit(fmt.Sprintf("field %q minLength exceeds maxLength", name))
			}
			if s.Pattern != nil && *s.Pattern != "" {
				if len(*s.Pattern) > 512 {
					return f, invalidElicit(fmt.Sprintf("field %q pattern is too long", name))
				}
				if _, err := regexp.Compile(*s.Pattern); err != nil {
					return f, invalidElicit(fmt.Sprintf("field %q has invalid pattern: %v", name, err))
				}
				f.Pattern = *s.Pattern
			}
			if s.Format != nil {
				f.Format = string(*s.Format)
			}
		}
		if s.Default != nil {
			f.Default = *s.Default
		}
		return f, nil

	case prop.Number != nil:
		n := prop.Number
		f.Type = "number"
		if n.Title != nil {
			f.Title = clipText(*n.Title, maxElicitationTitleLen)
		}
		if n.Description != nil {
			f.Description = clipText(*n.Description, maxElicitationDescLen)
		}
		if n.Minimum != nil {
			if math.IsNaN(*n.Minimum) || math.IsInf(*n.Minimum, 0) {
				return f, invalidElicit(fmt.Sprintf("field %q has invalid minimum", name))
			}
			v := *n.Minimum
			f.Minimum = &v
		}
		if n.Maximum != nil {
			if math.IsNaN(*n.Maximum) || math.IsInf(*n.Maximum, 0) {
				return f, invalidElicit(fmt.Sprintf("field %q has invalid maximum", name))
			}
			v := *n.Maximum
			f.Maximum = &v
		}
		if f.Minimum != nil && f.Maximum != nil && *f.Minimum > *f.Maximum {
			return f, invalidElicit(fmt.Sprintf("field %q minimum exceeds maximum", name))
		}
		if n.Default != nil {
			f.Default = *n.Default
		}
		return f, nil

	case prop.Integer != nil:
		n := prop.Integer
		f.Type = "integer"
		if n.Title != nil {
			f.Title = clipText(*n.Title, maxElicitationTitleLen)
		}
		if n.Description != nil {
			f.Description = clipText(*n.Description, maxElicitationDescLen)
		}
		if n.Minimum != nil {
			v := float64(*n.Minimum)
			f.Minimum = &v
		}
		if n.Maximum != nil {
			v := float64(*n.Maximum)
			f.Maximum = &v
		}
		if f.Minimum != nil && f.Maximum != nil && *f.Minimum > *f.Maximum {
			return f, invalidElicit(fmt.Sprintf("field %q minimum exceeds maximum", name))
		}
		if n.Default != nil {
			f.Default = *n.Default
		}
		return f, nil

	case prop.Boolean != nil:
		b := prop.Boolean
		f.Type = "boolean"
		if b.Title != nil {
			f.Title = clipText(*b.Title, maxElicitationTitleLen)
		}
		if b.Description != nil {
			f.Description = clipText(*b.Description, maxElicitationDescLen)
		}
		if b.Default != nil {
			f.Default = *b.Default
		}
		return f, nil

	case prop.Array != nil:
		a := prop.Array
		f.Type = "multiselect"
		if a.Title != nil {
			f.Title = clipText(*a.Title, maxElicitationTitleLen)
		}
		if a.Description != nil {
			f.Description = clipText(*a.Description, maxElicitationDescLen)
		}
		switch {
		case a.Items.String != nil:
			for _, v := range a.Items.String.Enum {
				f.Options = append(f.Options, ElicitationOption{Value: v, Title: clipText(v, maxElicitationTitleLen)})
			}
		case a.Items.Titled != nil:
			for _, o := range a.Items.Titled.AnyOf {
				title := o.Title
				if title == "" {
					title = o.Const
				}
				opt := ElicitationOption{Value: o.Const, Title: clipText(title, maxElicitationTitleLen)}
				if o.Description != nil {
					opt.Description = clipText(*o.Description, maxElicitationDescLen)
				}
				f.Options = append(f.Options, opt)
			}
		default:
			return f, invalidElicit(fmt.Sprintf("field %q has unsupported array items schema", name))
		}
		if len(f.Options) > maxElicitationOptions {
			return f, invalidElicit(fmt.Sprintf("field %q has too many options (max %d)", name, maxElicitationOptions))
		}
		if a.MinItems != nil {
			if *a.MinItems < 0 {
				return f, invalidElicit(fmt.Sprintf("field %q has invalid minItems", name))
			}
			v := *a.MinItems
			f.MinItems = &v
		}
		if a.MaxItems != nil {
			if *a.MaxItems < 0 {
				return f, invalidElicit(fmt.Sprintf("field %q has invalid maxItems", name))
			}
			v := *a.MaxItems
			f.MaxItems = &v
		}
		if f.MinItems != nil && f.MaxItems != nil && *f.MinItems > *f.MaxItems {
			return f, invalidElicit(fmt.Sprintf("field %q minItems exceeds maxItems", name))
		}
		if a.Default != nil {
			f.Default = slices.Clone(a.Default)
		}
		return f, nil

	default:
		return f, invalidElicit(fmt.Sprintf("field %q has unsupported property type", name))
	}
}

func validateElicitationValues(el *Elicitation, raw map[string]any) (map[string]any, map[string]acp.ElicitationContentValue, error) {
	byName := make(map[string]ElicitationField, len(el.Fields))
	for _, f := range el.Fields {
		byName[f.Name] = f
	}
	for k := range raw {
		if _, ok := byName[k]; !ok {
			return nil, nil, fmt.Errorf("unknown field %q", k)
		}
	}
	clean := make(map[string]any, len(raw))
	content := make(map[string]acp.ElicitationContentValue, len(raw))
	for _, f := range el.Fields {
		label := f.Title
		if label == "" {
			label = f.Name
		}
		v, present := raw[f.Name]
		if !present || v == nil {
			if f.Required {
				return nil, nil, fmt.Errorf("%s is required", label)
			}
			continue
		}
		switch f.Type {
		case "string":
			s, ok := v.(string)
			if !ok {
				return nil, nil, fmt.Errorf("%s must be text", label)
			}
			n := int64(utf8.RuneCountInString(s))
			if n > maxElicitationStringLen {
				return nil, nil, fmt.Errorf("%s is too long (max %d characters)", label, maxElicitationStringLen)
			}
			if f.Required && s == "" {
				return nil, nil, fmt.Errorf("%s is required", label)
			}
			if f.MinLength != nil && n < *f.MinLength {
				return nil, nil, fmt.Errorf("%s must be at least %d characters", label, *f.MinLength)
			}
			if f.MaxLength != nil && n > *f.MaxLength {
				return nil, nil, fmt.Errorf("%s must be at most %d characters", label, *f.MaxLength)
			}
			if f.Pattern != "" {
				re, err := regexp.Compile(f.Pattern)
				if err != nil || !re.MatchString(s) {
					return nil, nil, fmt.Errorf("%s does not match the required format", label)
				}
			}
			clean[f.Name] = s
			sv := acp.ElicitationContentValueString(s)
			content[f.Name] = acp.ElicitationContentValue{String: &sv}

		case "enum":
			s, ok := v.(string)
			if !ok {
				return nil, nil, fmt.Errorf("%s must be a valid option", label)
			}
			if !slices.ContainsFunc(f.Options, func(o ElicitationOption) bool { return o.Value == s }) {
				return nil, nil, fmt.Errorf("%s must be one of the offered options", label)
			}
			clean[f.Name] = s
			sv := acp.ElicitationContentValueString(s)
			content[f.Name] = acp.ElicitationContentValue{String: &sv}

		case "number":
			num, ok := toFloat(v)
			if !ok || math.IsNaN(num) || math.IsInf(num, 0) {
				return nil, nil, fmt.Errorf("%s must be a valid number", label)
			}
			if f.Minimum != nil && num < *f.Minimum {
				return nil, nil, fmt.Errorf("%s must be at least %v", label, *f.Minimum)
			}
			if f.Maximum != nil && num > *f.Maximum {
				return nil, nil, fmt.Errorf("%s must be at most %v", label, *f.Maximum)
			}
			clean[f.Name] = num
			nv := acp.ElicitationContentValueNumber(num)
			content[f.Name] = acp.ElicitationContentValue{Number: &nv}

		case "integer":
			num, ok := toFloat(v)
			if !ok || math.IsNaN(num) || math.IsInf(num, 0) || math.Trunc(num) != num {
				return nil, nil, fmt.Errorf("%s must be a whole number", label)
			}
			if f.Minimum != nil && num < *f.Minimum {
				return nil, nil, fmt.Errorf("%s must be at least %v", label, *f.Minimum)
			}
			if f.Maximum != nil && num > *f.Maximum {
				return nil, nil, fmt.Errorf("%s must be at most %v", label, *f.Maximum)
			}
			iv := int64(num)
			clean[f.Name] = iv
			ev := acp.ElicitationContentValueInteger(iv)
			content[f.Name] = acp.ElicitationContentValue{Integer: &ev}

		case "boolean":
			b, ok := v.(bool)
			if !ok {
				return nil, nil, fmt.Errorf("%s must be true or false", label)
			}
			clean[f.Name] = b
			bv := acp.ElicitationContentValueBoolean(b)
			content[f.Name] = acp.ElicitationContentValue{Boolean: &bv}

		case "multiselect":
			list, ok := toStringSlice(v)
			if !ok {
				return nil, nil, fmt.Errorf("%s must be a list of options", label)
			}
			seen := make(map[string]bool, len(list))
			uniq := make([]string, 0, len(list))
			for _, item := range list {
				if !slices.ContainsFunc(f.Options, func(o ElicitationOption) bool { return o.Value == item }) {
					return nil, nil, fmt.Errorf("%s contains an invalid option", label)
				}
				if !seen[item] {
					seen[item] = true
					uniq = append(uniq, item)
				}
			}
			if f.MinItems != nil && int64(len(uniq)) < *f.MinItems {
				return nil, nil, fmt.Errorf("%s requires at least %d selection(s)", label, *f.MinItems)
			}
			if f.MaxItems != nil && int64(len(uniq)) > *f.MaxItems {
				return nil, nil, fmt.Errorf("%s allows at most %d selection(s)", label, *f.MaxItems)
			}
			clean[f.Name] = uniq
			av := acp.ElicitationContentValueStringArray(uniq)
			content[f.Name] = acp.ElicitationContentValue{StringArray: &av}
		}
	}
	return clean, content, nil
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func toStringSlice(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

func (c *client) CreateElicitation(ctx context.Context, r acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	cancelResp := acp.CreateElicitationResponse{Cancel: &acp.CreateElicitationCancel{Action: "cancel"}}
	if r.Form == nil {
		return acp.CreateElicitationResponse{}, invalidElicit("only form elicitation is supported")
	}
	m, t := c.m, c.t
	m.mu.Lock()
	session := t.session
	stopping := t.stopping || m.closed || !t.inTurn
	doing := t.doing
	of := "" // the subagent that asks, if it is one
	if r.Form.Session != nil && t.subs[string(r.Form.Session.SessionId)] != nil {
		of = string(r.Form.Session.SessionId)
	}
	m.mu.Unlock()

	if r.Form.Session != nil && r.Form.Session.SessionId != "" && session != "" && string(r.Form.Session.SessionId) != session && of == "" {
		return acp.CreateElicitationResponse{}, invalidElicit("elicitation sessionId does not match active session")
	}
	el, err := parseElicitationForm(r.Form)
	if err != nil {
		return acp.CreateElicitationResponse{}, err
	}
	if stopping {
		return cancelResp, nil
	}

	el.ID = "elicit:" + rand.Text()
	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	if doing != nil {
		stopAfter := context.AfterFunc(doing, cancelWait)
		defer stopAfter()
	}

	m.mu.Lock()
	if t.stopping || m.closed || !t.inTurn {
		m.mu.Unlock()
		return cancelResp, nil
	}
	e := t.add(&Entry{
		Type: "tool",
		Of:   of,
		Tool: &Tool{
			ID:          el.ID,
			Kind:        "other",
			Status:      "in_progress",
			Words:       "Input requested",
			Elicitation: el,
			Choices: []Choice{
				{ID: elicitAccept, Name: "Submit", Kind: "elicitation_accept"},
				{ID: elicitDecline, Name: "Decline", Kind: "elicitation_decline"},
				{ID: elicitCancel, Name: "Cancel", Kind: "elicitation_cancel"},
			},
		},
	})
	answer := make(chan said, 1)
	t.asked[e.ID] = answer
	t.head.Status = Asking
	m.entryChanged(t, e)
	m.headChanged(t)
	over := t.waits(e)
	m.mu.Unlock()

	var got said
	select {
	case got = <-answer:
	case <-waitCtx.Done():
	}

	m.mu.Lock()
	over()
	delete(t.asked, e.ID)
	e.Tool.Choices, e.Tool.Always = nil, ""
	if len(t.asked) == 0 && t.head.Status == Asking {
		t.head.Status = Working
	}
	var resp acp.CreateElicitationResponse
	switch got.choice {
	case elicitAccept:
		clean, content, verr := validateElicitationValues(el, got.values)
		if verr != nil {
			el.Action = "cancel"
			e.Tool.Status = "stopped"
			resp = cancelResp
		} else {
			el.Action = "accept"
			el.Values = clean
			e.Tool.Status = "completed"
			resp = acp.CreateElicitationResponse{Accept: &acp.CreateElicitationAccept{Action: "accept", Content: content}}
		}
	case elicitDecline:
		el.Action = "decline"
		e.Tool.Status = "rejected"
		resp = acp.CreateElicitationResponse{Decline: &acp.CreateElicitationDecline{Action: "decline"}}
	default:
		el.Action = "cancel"
		e.Tool.Status = "stopped"
		resp = cancelResp
	}
	m.entryChanged(t, e)
	m.headChanged(t)
	m.mu.Unlock()
	return resp, nil
}

func (c *client) CompleteElicitation(_ context.Context, n acp.CompleteElicitationNotification) error {
	m, t := c.m, c.t
	target := string(n.ElicitationId)
	if target == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range t.entries {
		if e.Tool != nil && e.Tool.Elicitation != nil && e.Tool.Elicitation.ID == target {
			if ch := t.asked[e.ID]; ch != nil {
				delete(t.asked, e.ID)
				ch <- said{choice: elicitCancel}
			}
			break
		}
	}
	return nil
}

// AnswerElicitation answers a pending ACP elicitation.create form entry.
// When action is "accept" (or "elicit:accept"), values are validated against the schema before resolving;
// validation errors return a Refused error and leave the form open for the user to correct.
func (m *Manager) AnswerElicitation(id string, entry int, action string, values map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.find(id)
	if err != nil {
		return err
	}
	answer := t.asked[entry]
	i := slices.IndexFunc(t.entries, func(e *Entry) bool { return e.ID == entry })
	if answer == nil || i < 0 || t.entries[i].Tool == nil || t.entries[i].Tool.Elicitation == nil {
		return Refused("The agent does not wait for that any more.")
	}
	el := t.entries[i].Tool.Elicitation
	switch action {
	case "accept", elicitAccept:
		clean, _, verr := validateElicitationValues(el, values)
		if verr != nil {
			return Refused(verr.Error())
		}
		delete(t.asked, entry)
		answer <- said{choice: elicitAccept, values: clean}
		return nil
	case "decline", elicitDecline:
		delete(t.asked, entry)
		answer <- said{choice: elicitDecline}
		return nil
	case "cancel", elicitCancel:
		delete(t.asked, entry)
		answer <- said{choice: elicitCancel}
		return nil
	default:
		return Refused("The agent does not wait for that any more.")
	}
}
