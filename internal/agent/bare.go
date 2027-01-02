package agent

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Some agents name only the tool that they use, such as "bash" or "write", and put what it does into the input alone.
// The person has to see that, above all when they are asked.

var bareName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

var bareKinds = map[string]string{
	"bash": "execute", "sh": "execute", "shell": "execute", "pwsh": "execute", "powershell": "execute", "exec": "execute", "terminal": "execute", "run_command": "execute",
	"read": "read", "read_file": "read", "read_image": "read", "write": "edit", "write_file": "edit", "edit": "edit", "edit_file": "edit",
	"multi_edit": "edit", "create": "edit", "grep": "search", "glob": "search", "web_search": "fetch", "web_fetch": "fetch",
}

// bare fills in what a tool does from its input if the title is only the tool's name and the kind says nothing.
func (m *Manager) bare(x *Tool, input json.RawMessage) {
	if x.guess != "" { // more of the input came
		x.Title = x.guess
		if x.Kind == "" || x.Kind == "other" || x.Kind == bareKinds[strings.ToLower(x.guess)] {
			x.Kind = "other"
		}
		x.guess = ""
	}
	if x.weft != "" || x.Kind != "" && x.Kind != "other" || !bareName.MatchString(x.Title) {
		return
	}
	var in map[string]any
	if json.Unmarshal(input, &in) != nil {
		return
	}
	one := func(names ...string) string {
		for _, n := range names {
			if s, ok := in[n].(string); ok && strings.TrimSpace(s) != "" {
				return Plain(s)
			}
		}
		return ""
	}
	name := x.Title
	kind := bareKinds[strings.ToLower(name)]
	if kind == "execute" {
		c := one("command", "cmd", "script")
		if c == "" {
			for _, n := range []string{"command", "cmd", "script"} {
				if arr, ok := in[n].([]any); ok && len(arr) > 0 {
					var parts []string
					for _, el := range arr {
						if s, ok := el.(string); ok {
							parts = append(parts, s)
						}
					}
					if len(parts) > 0 {
						c = Plain(strings.Join(parts, " "))
						break
					}
				}
			}
		}
		if c != "" {
			x.Title, x.Kind, x.guess = c, kind, name
		}
		return
	}
	switch what := one("file_path", "path", "pattern", "query", "url", "description", "name", "prompt"); {
	case what == "":
		return
	case kind == "read" || kind == "edit":
		p := one("file_path", "path")
		if p == "" {
			return
		}
		x.Files = []Place{{Path: m.name(p)}}
		x.Title = name + " " + x.Files[0].Path
	case kind == "search":
		q := one("pattern", "query", "path")
		if q == "" {
			return
		}
		x.Title = name + " " + q
	default:
		x.Title = name + ": " + short(what)
	}
	if kind != "" {
		x.Kind = kind
	}
	x.guess = name
}

// about gives what an agent says that its command is for, in one line.
func about(input json.RawMessage) string {
	var in struct {
		Description any `json:"description"`
	}
	_ = json.Unmarshal(input, &in)
	s, _ := in.Description.(string)
	s = Plain(strings.Join(strings.Fields(s), " "))
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// reason gives why an agent wants to do something, in its own words, and whether it would leave its sandbox for it.
func reason(input json.RawMessage) (why string, outside bool) {
	var in struct {
		Justification any `json:"justification"`
		Reason        any `json:"reason"`
		Sandbox       any `json:"sandbox_permissions"`
	}
	if json.Unmarshal(input, &in) != nil {
		return "", false
	}
	for _, v := range []any{in.Reason, in.Justification} {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			why = Plain(strings.Join(strings.Fields(s), " "))
		}
	}
	if r := []rune(why); len(r) > 300 {
		why = string(r[:300]) + "…"
	}
	return why, in.Sandbox == "danger-full-access" || in.Sandbox == "require_escalated"
}
