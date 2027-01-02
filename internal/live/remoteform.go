package live

import (
	"strconv"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/remote"
)

// placeOf names an option by its place, where its value is not for a phone.
const placeOf = "option #"

// phoneForm is a form of an agent as a phone may see it: without secrets, if those are left out.
func phoneForm(el *agent.Elicitation, redact bool) *agent.Elicitation {
	clean := func(s string) string { s, _ = remote.RedactText(s, redact); return s }
	out := *el
	out.Message, out.Title, out.Description = clean(el.Message), clean(el.Title), clean(el.Description)
	out.Fields = make([]agent.ElicitationField, len(el.Fields))
	for i, f := range el.Fields {
		f.Title, f.Description = clean(f.Title), clean(f.Description)
		value := func(v any) (any, bool) { // and whether it is as it was
			s, text := v.(string)
			if !text {
				return v, true
			}
			for j, o := range f.Options {
				if o.Value == s {
					if clean(s) == s {
						return s, true
					}
					return placeOf + strconv.Itoa(j), true
				}
			}
			return clean(s), clean(s) == s
		}
		if list, ok := f.Default.([]any); ok {
			kept := make([]any, len(list))
			for j, v := range list {
				kept[j], _ = value(v)
			}
			f.Default = kept
		} else if v, same := value(f.Default); same {
			f.Default = v
		} else {
			f.Default = nil // sent back, it would be the words without the secret
		}
		options := make([]agent.ElicitationOption, len(f.Options))
		for j, o := range f.Options {
			v, _ := value(o.Value)
			options[j] = agent.ElicitationOption{Value: v.(string), Title: clean(o.Title), Description: clean(o.Description)}
		}
		f.Options = options
		out.Fields[i] = f
	}
	if el.Values != nil {
		out.Values = make(map[string]any, len(el.Values))
		for k, v := range el.Values {
			switch v := v.(type) {
			case string:
				out.Values[k] = clean(v)
			case []any:
				list := make([]any, len(v))
				for i, x := range v {
					if s, ok := x.(string); ok {
						x = clean(s)
					}
					list[i] = x
				}
				out.Values[k] = list
			default:
				out.Values[k] = v
			}
		}
	}
	return &out
}

// formValues turns what a phone answered back into the values of the form.
func formValues(el *agent.Elicitation, in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	for _, f := range el.Fields {
		back := func(v any) any {
			s, _ := v.(string)
			at, ok := strings.CutPrefix(s, placeOf)
			if i, err := strconv.Atoi(at); ok && err == nil && i >= 0 && i < len(f.Options) {
				return f.Options[i].Value
			}
			return v
		}
		if len(f.Options) == 0 {
			continue
		}
		if list, ok := out[f.Name].([]any); ok {
			turned := make([]any, len(list))
			for i, v := range list {
				turned[i] = back(v)
			}
			out[f.Name] = turned
		} else if v, ok := out[f.Name]; ok {
			out[f.Name] = back(v)
		}
	}
	return out
}
