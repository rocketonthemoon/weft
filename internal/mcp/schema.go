package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func boolPtr(b bool) *bool { return &b }

var (
	readAnnotations = &sdkmcp.ToolAnnotations{
		ReadOnlyHint:  true,
		OpenWorldHint: boolPtr(false),
	}
	writeAnnotations = &sdkmcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
	destructiveAnnotations = &sdkmcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(true),
		OpenWorldHint:   boolPtr(false),
	}
	openWorldWriteAnnotations = &sdkmcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(true),
	}
	openWorldDestructiveAnnotations = &sdkmcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(true),
		OpenWorldHint:   boolPtr(true),
	}
)

// Schema helper builders for JSON Schema 2020-12 tool input schemas.
func objSchema(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	out := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func strProp(desc string) map[string]any {
	m := map[string]any{"type": "string"}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func minStrProp(minLen int, desc string) map[string]any {
	m := strProp(desc)
	m["minLength"] = minLen
	return m
}

func enumProp(values []string, desc string) map[string]any {
	m := map[string]any{"type": "string", "enum": values}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func boolProp(desc string) map[string]any {
	m := map[string]any{"type": "boolean"}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func intProp(minVal, maxVal *int, desc string) map[string]any {
	m := map[string]any{"type": "integer"}
	if minVal != nil {
		m["minimum"] = *minVal
	}
	if maxVal != nil {
		m["maximum"] = *maxVal
	}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func numProp(minVal, maxVal *float64, exclusiveMin bool, desc string) map[string]any {
	m := map[string]any{"type": "number"}
	if minVal != nil {
		if exclusiveMin {
			m["exclusiveMinimum"] = *minVal
		} else {
			m["minimum"] = *minVal
		}
	}
	if maxVal != nil {
		m["maximum"] = *maxVal
	}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }

func arrProp(items map[string]any, minItems, maxItems *int, desc string) map[string]any {
	m := map[string]any{
		"type":  "array",
		"items": items,
	}
	if minItems != nil {
		m["minItems"] = *minItems
	}
	if maxItems != nil {
		m["maxItems"] = *maxItems
	}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func idsProp(desc string) map[string]any {
	return arrProp(map[string]any{"type": "string"}, intPtr(1), nil, desc)
}

func classesProp(desc string) map[string]any {
	if desc == "" {
		desc = `Shared classes from the root CSS, e.g. ["card", "card-elevated"]`
	}
	return arrProp(map[string]any{"type": "string"}, nil, intPtr(12), desc)
}

func styleMapProp(desc string) map[string]any {
	if desc == "" {
		desc = `camelCase CSS, e.g. {"backgroundColor":"#4c7dff","width":320}. Numbers become px; null removes.`
	}
	return map[string]any{
		"type":        "object",
		"description": desc,
		"additionalProperties": map[string]any{
			"oneOf": []any{
				map[string]any{"type": "string"},
				map[string]any{"type": "number"},
				map[string]any{"type": "null"},
			},
		},
	}
}

func nullableStrMapProp(desc string) map[string]any {
	m := map[string]any{
		"type": "object",
		"additionalProperties": map[string]any{
			"oneOf": []any{
				map[string]any{"type": "string"},
				map[string]any{"type": "null"},
			},
		},
	}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

func strMapProp(desc string) map[string]any {
	m := map[string]any{
		"type":                 "object",
		"additionalProperties": map[string]any{"type": "string"},
	}
	if desc != "" {
		m["description"] = desc
	}
	return m
}

// editDistance implements Levenshtein distance for closest-argument hints.
func editDistance(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	d := make([][]int, len(ar)+1)
	for i := range d {
		d[i] = make([]int, len(br)+1)
		d[i][0] = i
	}
	for j := 1; j <= len(br); j++ {
		d[0][j] = j
	}
	for i := 1; i <= len(ar); i++ {
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
		}
	}
	return d[len(ar)][len(br)]
}

func checkUnknownKeys(raw map[string]any, known []string) error {
	if len(raw) == 0 {
		return nil
	}
	knownSet := make(map[string]struct{}, len(known))
	for _, k := range known {
		knownSet[k] = struct{}{}
	}
	var unknown []string
	for k := range raw {
		if _, ok := knownSet[k]; !ok {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	expected := "(none)"
	if len(known) > 0 {
		expected = strings.Join(known, ", ")
	}
	msgs := make([]string, len(unknown))
	for i, k := range unknown {
		kl := strings.ToLower(k)
		best := ""
		bestDist := 1 << 30
		for _, n := range known {
			nl := strings.ToLower(n)
			d := editDistance(kl, nl)
			threshold := max(2, len(n)/3)
			if d <= threshold || strings.HasPrefix(nl, kl) || strings.HasPrefix(kl, nl) {
				if d < bestDist {
					bestDist = d
					best = n
				}
			}
		}
		hint := ""
		if best != "" {
			hint = fmt.Sprintf(` (did you mean %q?)`, best)
		}
		msgs[i] = fmt.Sprintf(`Unknown argument %q%s; expected one of: %s`, k, hint, expected)
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}

// decodeStrictArgs unmarshals raw JSON arguments, rejects any keys not in known,
// and unmarshals into dst (which should be a pointer to a struct).
func decodeStrictArgs(raw json.RawMessage, known []string, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		trimmed = "{}"
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return fmt.Errorf("Invalid arguments: %w", err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	if err := checkUnknownKeys(obj, known); err != nil {
		return err
	}
	if dst != nil {
		if err := json.Unmarshal([]byte(trimmed), dst); err != nil {
			return fmt.Errorf("Invalid arguments: %w", err)
		}
	}
	return nil
}

// decodeActionArgs validates top-level keys, resolves actionField (via explicit value
// or defaultActionFn), enforces per-action valid arguments, and unmarshals into dst.
func decodeActionArgs(
	raw json.RawMessage,
	allKnown []string,
	actionField string,
	byAction map[string][]string,
	defaultActionFn func(obj map[string]any) (string, error),
	dst any,
) (string, map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		trimmed = "{}"
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return "", nil, fmt.Errorf("Invalid arguments: %w", err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	if err := checkUnknownKeys(obj, allKnown); err != nil {
		return "", nil, err
	}

	allowedActions := make([]string, 0, len(byAction))
	for k := range byAction {
		allowedActions = append(allowedActions, k)
	}
	sort.Strings(allowedActions)

	var action string
	if rawAct, present := obj[actionField]; present && rawAct != nil {
		s, ok := rawAct.(string)
		if !ok {
			return "", nil, fmt.Errorf("%s must be a string", actionField)
		}
		action = s
	}
	if action != "" {
		if err := checkEnum(actionField, action, allowedActions...); err != nil {
			return "", nil, err
		}
	} else if defaultActionFn != nil {
		resolved, err := defaultActionFn(obj)
		if err != nil {
			return "", nil, err
		}
		action = resolved
		if err := checkEnum(actionField, action, allowedActions...); err != nil {
			return "", nil, err
		}
	} else {
		return "", nil, fmt.Errorf("%s is required; expected one of: %s", actionField, strings.Join(allowedActions, ", "))
	}

	validKeys := byAction[action]
	allowedSet := make(map[string]struct{}, len(validKeys)+1)
	allowedSet[actionField] = struct{}{}
	for _, k := range validKeys {
		allowedSet[k] = struct{}{}
	}
	var bad []string
	for k := range obj {
		if _, ok := allowedSet[k]; !ok {
			bad = append(bad, k)
		}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		expected := "(none)"
		if len(validKeys) > 0 {
			expected = strings.Join(validKeys, ", ")
		}
		return "", nil, fmt.Errorf("Argument %q is not valid for %s=%q; valid arguments: %s", bad[0], actionField, action, expected)
	}

	if dst != nil {
		if err := json.Unmarshal([]byte(trimmed), dst); err != nil {
			return "", nil, fmt.Errorf("Invalid arguments: %w", err)
		}
	}
	return action, obj, nil
}

// validateStrictRawObjects checks a slice of raw JSON objects against known keys.
func validateStrictRawObjects(items []json.RawMessage, known []string) error {
	for _, raw := range items {
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" || trimmed == "null" {
			return fmt.Errorf("Expected object")
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			return fmt.Errorf("Expected object")
		}
		if err := checkUnknownKeys(obj, known); err != nil {
			return err
		}
	}
	return nil
}

func validateStrictRawObject(raw json.RawMessage, known []string) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return fmt.Errorf("Expected object")
	}
	return checkUnknownKeys(obj, known)
}

func checkEnum(name, val string, allowed ...string) error {
	if val == "" {
		return nil
	}
	if !slices.Contains(allowed, val) {
		return fmt.Errorf(`Invalid %s %q; expected one of: %s`, name, val, strings.Join(allowed, ", "))
	}
	return nil
}
