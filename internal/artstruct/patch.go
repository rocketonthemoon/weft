package artstruct

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PatchOp represents an atomic RFC 6902-compatible JSON Patch operation,
// optionally using ID selectors like `/layout/actors[@id='sitter']/contrastBudget`.
type PatchOp struct {
	Op    string `json:"op"`              // "replace" | "add" | "remove"
	Path  string `json:"path"`            // JSON pointer or [@id='...'] selector
	Value any    `json:"value,omitempty"` // ignored on remove
}

var reIDPred = regexp.MustCompile(`^([A-Za-z0-9_-]+)\[@id=['"]?([^'"\]]+)['"]?\]$`)

// ApplyPatch clones spec, enforces optional optimistic baseRev check, resolves ID predicates,
// applies all operations atomically, increments Rev, validates, and rolls back if invalid when strict=true.
func ApplyPatch(spec *Spec, ops []PatchOp, baseRev *int, strict bool) (*Spec, Report, error) {
	if spec == nil {
		return nil, Report{}, fmt.Errorf("spec is nil")
	}
	if baseRev != nil && *baseRev != spec.Rev {
		return nil, Report{}, fmt.Errorf("revision conflict: expected rev %d, current rev is %d", *baseRev, spec.Rev)
	}
	if len(ops) == 0 {
		rep := Validate(spec)
		return spec, rep, nil
	}

	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, Report{}, err
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, Report{}, err
	}

	for i, op := range ops {
		kind := strings.ToLower(strings.TrimSpace(op.Op))
		if kind != "replace" && kind != "add" && kind != "remove" {
			return nil, Report{}, fmt.Errorf("op[%d]: unsupported op %q (must be replace, add, or remove)", i, op.Op)
		}
		segs, err := parsePointerSegments(op.Path)
		if err != nil || len(segs) == 0 {
			return nil, Report{}, fmt.Errorf("op[%d]: invalid path %q", i, op.Path)
		}
		var normVal any
		if kind != "remove" {
			vb, err := json.Marshal(op.Value)
			if err != nil {
				return nil, Report{}, fmt.Errorf("op[%d]: invalid value: %w", i, err)
			}
			_ = json.Unmarshal(vb, &normVal)
		}
		if err := applySingleOp(&root, segs, kind, normVal); err != nil {
			return nil, Report{}, fmt.Errorf("op[%d] %s %s: %w", i, kind, op.Path, err)
		}
	}

	patchedBytes, err := json.Marshal(root)
	if err != nil {
		return nil, Report{}, err
	}
	var next Spec
	if err := json.Unmarshal(patchedBytes, &next); err != nil {
		return nil, Report{}, fmt.Errorf("patch broke schema types: %w", err)
	}
	next.Rev = spec.Rev + 1

	rep := Validate(&next)
	if strict && !rep.Valid {
		return nil, rep, fmt.Errorf("validation failed with %d error(s): %s", len(rep.Errors), rep.Errors[0].Message)
	}
	return &next, rep, nil
}

func parsePointerSegments(path string) ([]string, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("path must start with '/'")
	}
	parts := strings.Split(path[1:], "/")
	out := make([]string, len(parts))
	for i, p := range parts {
		p = strings.ReplaceAll(p, "~1", "/")
		p = strings.ReplaceAll(p, "~0", "~")
		out[i] = p
	}
	return out, nil
}

func applySingleOp(root *any, segs []string, op string, val any) error {
	// Resolve any [@id='...'] predicate steps before traversing parent -> leaf.
	resolved := make([]string, 0, len(segs)+1)
	cur := *root
	for idx, seg := range segs {
		isLeaf := idx == len(segs)-1
		if m := reIDPred.FindStringSubmatch(seg); m != nil {
			field, targetID := m[1], m[2]
			obj, ok := cur.(map[string]any)
			if !ok {
				return fmt.Errorf("expected object before %q", seg)
			}
			arr, ok := obj[field].([]any)
			if !ok {
				return fmt.Errorf("field %q is not an array", field)
			}
			foundIdx := -1
			for j, elem := range arr {
				if em, ok := elem.(map[string]any); ok {
					if idStr, _ := em["id"].(string); idStr == targetID {
						foundIdx = j
						cur = elem
						break
					}
				}
			}
			if foundIdx < 0 {
				return fmt.Errorf("no item with id=%q in %q", targetID, field)
			}
			resolved = append(resolved, field, strconv.Itoa(foundIdx))
			continue
		}
		resolved = append(resolved, seg)
		if !isLeaf {
			switch node := cur.(type) {
			case map[string]any:
				cur = node[seg]
			case []any:
				i, err := strconv.Atoi(seg)
				if err != nil || i < 0 || i >= len(node) {
					return fmt.Errorf("array index %q out of range", seg)
				}
				cur = node[i]
			default:
				return fmt.Errorf("cannot traverse past %q", seg)
			}
		}
	}

	// Mutate at resolved path.
	return setAtResolved(root, resolved, op, val)
}

func setAtResolved(node *any, segs []string, op string, val any) error {
	if len(segs) == 1 {
		key := segs[0]
		switch parent := (*node).(type) {
		case map[string]any:
			if op == "remove" {
				if _, ok := parent[key]; !ok {
					return fmt.Errorf("missing key %q", key)
				}
				delete(parent, key)
				return nil
			}
			if op == "replace" {
				if _, ok := parent[key]; !ok {
					// Allow optional fields cleanly when already defined on schema structs
					parent[key] = val
					return nil
				}
			}
			parent[key] = val
			return nil
		case []any:
			if key == "-" && op == "add" {
				*node = append(parent, val)
				return nil
			}
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i > len(parent) {
				return fmt.Errorf("invalid array index %q", key)
			}
			switch op {
			case "remove":
				if i >= len(parent) {
					return fmt.Errorf("index %d out of bounds", i)
				}
				*node = append(parent[:i], parent[i+1:]...)
			case "add":
				out := make([]any, 0, len(parent)+1)
				out = append(out, parent[:i]...)
				out = append(out, val)
				out = append(out, parent[i:]...)
				*node = out
			default:
				if i >= len(parent) {
					return fmt.Errorf("index %d out of bounds", i)
				}
				parent[i] = val
			}
			return nil
		default:
			return fmt.Errorf("leaf parent is neither object nor array")
		}
	}

	key := segs[0]
	switch parent := (*node).(type) {
	case map[string]any:
		child, exists := parent[key]
		if !exists {
			if op == "add" {
				child = map[string]any{}
				parent[key] = child
			} else {
				return fmt.Errorf("missing path segment %q", key)
			}
		}
		if err := setAtResolved(&child, segs[1:], op, val); err != nil {
			return err
		}
		parent[key] = child
		return nil
	case []any:
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(parent) {
			return fmt.Errorf("index %q out of range", key)
		}
		child := parent[i]
		if err := setAtResolved(&child, segs[1:], op, val); err != nil {
			return err
		}
		parent[i] = child
		return nil
	default:
		return fmt.Errorf("cannot traverse %q", key)
	}
}
