package live

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/remote"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
)

func (s *Server) initRemote() error {
	rm, err := remote.New(remote.Config{
		Store:    s.cfg.Store,
		StateDir: s.cfg.State,
		UI:       s.cfg.UI,
		Host:     remoteHost{s: s},
		Now:      s.now,
	})
	if err != nil {
		return err
	}
	s.remote = rm
	return nil
}

// remoteRoutes registers desktop-only remote control endpoints (protected by fromWeft + X-Weft-Secret).
func (s *Server) remoteRoutes() {
	s.handle("GET /live/remote/status", func(r *http.Request) (any, error) {
		return s.remote.DesktopStatus(r.Context())
	})
	route(s, "/live/remote/enable", func(ctx context.Context, in struct {
		Enabled bool `json:"enabled"`
		Port    *int `json:"port"`
	}) (any, error) {
		port := 0
		if in.Port != nil {
			if *in.Port < remote.MinPort || *in.Port > remote.MaxPort {
				return nil, httpError{http.StatusBadRequest, fmt.Sprintf("port must be between %d and %d", remote.MinPort, remote.MaxPort)}
			}
			port = *in.Port
		}
		st, err := s.remote.SetEnabled(ctx, in.Enabled, port)
		if err != nil {
			return nil, httpError{http.StatusBadRequest, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/prefs", func(ctx context.Context, in struct {
		RedactSecrets    *bool `json:"redactSecrets"`
		AllowScreenshots *bool `json:"allowScreenshots"`
		MaxDiffLines     *int  `json:"maxDiffLines"`
		Port             *int  `json:"port"`
	}) (any, error) {
		st, err := s.remote.SetPrefs(ctx, in.RedactSecrets, in.AllowScreenshots, in.MaxDiffLines, in.Port)
		if err != nil {
			return nil, httpError{http.StatusBadRequest, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/pair/start", func(ctx context.Context, _ struct{}) (any, error) {
		st, err := s.remote.StartPairing(ctx)
		if err != nil {
			return nil, httpError{http.StatusConflict, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/pair/cancel", func(ctx context.Context, _ struct{}) (any, error) {
		return s.remote.CancelPairing(ctx)
	})
	route(s, "/live/remote/pair/decide", func(ctx context.Context, in struct {
		ID    string `json:"id"`
		Trust bool   `json:"trust"`
		Label string `json:"label"`
		Scope string `json:"scope"`
	}) (any, error) {
		st, err := s.remote.DecidePairing(ctx, in.ID, in.Trust, in.Label, in.Scope)
		if err != nil {
			return nil, httpError{http.StatusConflict, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/device/scope", func(ctx context.Context, in struct {
		ID    string `json:"id"`
		Scope string `json:"scope"`
	}) (any, error) {
		st, err := s.remote.SetDeviceScope(ctx, in.ID, in.Scope)
		if err != nil {
			return nil, httpError{http.StatusBadRequest, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/device/revoke", func(ctx context.Context, in struct {
		ID string `json:"id"`
	}) (any, error) {
		st, err := s.remote.RevokeDevice(ctx, in.ID)
		if err != nil {
			return nil, httpError{http.StatusNotFound, err.Error()}
		}
		return st, nil
	})
	route(s, "/live/remote/lock", func(ctx context.Context, _ struct{}) (any, error) {
		return s.remote.Lock(ctx, "desktop")
	})
	route(s, "/live/remote/unlock", func(ctx context.Context, _ struct{}) (any, error) {
		return s.remote.Unlock(ctx)
	})
	route(s, "/live/remote/audit/clear", func(ctx context.Context, in struct {
		KeepLatest *int `json:"keepLatest"`
	}) (any, error) {
		keep := 20
		if in.KeepLatest != nil {
			keep = *in.KeepLatest
		}
		return s.remote.ClearAudit(ctx, keep)
	})
	route(s, "/live/remote/tailscale/serve", func(ctx context.Context, in struct {
		Enabled   bool `json:"enabled"`
		HTTPSPort *int `json:"httpsPort"`
	}) (any, error) {
		hp := 443
		if in.HTTPSPort != nil {
			if *in.HTTPSPort < 1 || *in.HTTPSPort > 65535 {
				return nil, httpError{http.StatusBadRequest, "httpsPort must be between 1 and 65535"}
			}
			hp = *in.HTTPSPort
		}
		st, err := s.remote.SetTailscaleServe(ctx, in.Enabled, hp)
		if err != nil {
			return nil, httpError{http.StatusConflict, err.Error()}
		}
		return st, nil
	})
}

// notifyRemote fans out agent events to connected remote PWA WebSockets outside s.mu and expires nonces when turns settle.
func (s *Server) notifyRemote(kind string, v any) {
	if s.remote == nil {
		return
	}
	switch kind {
	case "threads":
		s.remote.Notify("state", map[string]string{"reason": "threads"})
	case "thread":
		if h, ok := v.(agent.Head); ok {
			pending := 0
			s.mu.Lock()
			ss := s.session
			s.mu.Unlock()
			if h.Status != agent.Asking {
				s.remote.ExpireThread(h.ID)
			} else if ss != nil {
				if _, rawEntries, rerr := ss.threads.Read(context.Background(), h.ID); rerr == nil {
					for _, raw := range rawEntries {
						var e agent.Entry
						if json.Unmarshal(raw, &e) == nil {
							if g, ok := buildGateView(ss.project.ID, h, e, true); ok && !g.Forbidden {
								pending++
							}
						}
					}
				}
			}
			sum := remoteThreadSummary(h, pending, true)
			populateChildCounts(ss, &sum)
			s.remote.Notify("thread", sum)
			// Notify home view on child or gate state transitions so banners/pills stay accurate.
			if h.Parent != "" || h.Status == agent.Asking {
				s.remote.Notify("state", map[string]string{"reason": "thread", "threadId": h.ID})
			}
		} else {
			s.remote.Notify("thread", v)
		}
	case "entries":
		var threadID string
		resolvedGate := false
		if b, err := json.Marshal(v); err == nil {
			var ev struct {
				Thread  string `json:"thread"`
				Entries []struct {
					ID   int `json:"id"`
					Tool *struct {
						Choices []agent.Choice `json:"choices"`
						Status  string         `json:"status"`
					} `json:"tool"`
				} `json:"entries"`
			}
			if json.Unmarshal(b, &ev) == nil && ev.Thread != "" {
				threadID = ev.Thread
				hasGate := false
				for _, e := range ev.Entries {
					if e.Tool == nil {
						continue
					}
					if len(e.Tool.Choices) == 0 && e.Tool.Status != "" {
						s.remote.ExpireEntry(ev.Thread, e.ID)
						resolvedGate = true
					} else if len(e.Tool.Choices) > 0 {
						hasGate = true
					}
				}
				if hasGate {
					s.remote.Notify("gate", map[string]string{"threadId": ev.Thread})
				}
			}
		}
		// Notify clients with threadId so active thread views refresh cleanly.
		payload := map[string]string{"reason": "updated"}
		if threadID != "" {
			payload["threadId"] = threadID
		}
		s.remote.Notify("entries", payload)
		if resolvedGate {
			s.remote.Notify("state", map[string]string{"reason": "gate_resolved", "threadId": threadID})
		}
	}
}

type remoteHost struct {
	s *Server
}

func (h remoteHost) currentSession() (*session, error) {
	h.s.mu.Lock()
	ss := h.s.session
	h.s.mu.Unlock()
	if ss == nil {
		return nil, errors.New("no project is open on your computer")
	}
	return ss, nil
}

func sanitizeQuota(q *agent.Quota, redact bool) *agent.Quota {
	if q == nil {
		return nil
	}
	out := &agent.Quota{Pools: make([]agent.Pool, 0, len(q.Pools))}
	for _, p := range q.Pools {
		lbl, _ := remote.RedactText(p.Label, redact)
		about, _ := remote.RedactText(p.About, redact)
		url := p.URL
		if !strings.HasPrefix(url, "https://") {
			url = ""
		}
		meters := make([]agent.Meter, 0, len(p.Meters))
		for _, m := range p.Meters {
			ml, _ := remote.RedactText(m.Label, redact)
			cp := m
			cp.Label = ml
			meters = append(meters, cp)
		}
		out.Pools = append(out.Pools, agent.Pool{
			ID:     p.ID,
			Label:  lbl,
			About:  about,
			URL:    url,
			State:  p.State,
			Meters: meters,
		})
	}
	return out
}

var deniedRemoteCommands = map[string]bool{
	"schedule": true,
	"settings": true,
	"access":   true,
	"trust":    true,
	"trash":    true,
	"remote":   true,
	"agents":   true,
	"cost":     true,
	"goal":     true, // desktop-only loop control, matches HIDDEN_AGENT_COMMANDS in ThreadView.svelte
}

func sanitizeCommands(cmds []agent.Command, redact bool) []agent.Command {
	if len(cmds) == 0 {
		return []agent.Command{}
	}
	out := make([]agent.Command, 0, len(cmds))
	seen := make(map[string]bool, len(cmds))
	for _, c := range cmds {
		name := strings.TrimSpace(strings.TrimPrefix(c.Name, "/"))
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if deniedRemoteCommands[key] || seen[key] {
			continue
		}
		seen[key] = true
		about, _ := remote.RedactText(c.About, redact)
		hint, _ := remote.RedactText(c.Hint, redact)
		out = append(out, agent.Command{Name: name, About: about, Hint: hint})
	}
	if len(out) == 0 {
		return []agent.Command{}
	}
	return out
}

func sanitizeOptions(opts []agent.Option, redact bool) []agent.Option {
	if len(opts) == 0 {
		return []agent.Option{}
	}
	out := make([]agent.Option, 0, len(opts))
	for _, o := range opts {
		name, _ := remote.RedactText(o.Name, redact)
		vals := make([]agent.OptionValue, 0, len(o.Values))
		for _, v := range o.Values {
			vn, _ := remote.RedactText(v.Name, redact)
			va, _ := remote.RedactText(v.About, redact)
			vals = append(vals, agent.OptionValue{Value: v.Value, Name: vn, About: va, Locked: isForbiddenModeValue(o.Category, o.ID, v.Value)})
		}
		out = append(out, agent.Option{
			ID:       o.ID,
			Name:     name,
			Category: o.Category,
			Value:    o.Value,
			Values:   vals,
			Asks:     o.Asks,
		})
	}
	return out
}

func populateChildCounts(ss *session, sum *remote.ThreadSummary) {
	if ss == nil || sum == nil {
		return
	}
	sum.ChildCount = 0
	sum.ChildAsking = 0
	sum.ChildWorking = 0
	for _, other := range ss.threads.List() {
		if other.Parent != sum.ID {
			continue
		}
		sum.ChildCount++
		if other.Status == agent.Asking || other.Status == agent.SignIn {
			sum.ChildAsking++
		} else if other.Status == agent.Working || other.Status == agent.Checking || other.Status == agent.Starting {
			sum.ChildWorking++
		}
	}
}

func sanitizeQueue(q []agent.Waiting, redact bool) []agent.Waiting {
	if len(q) == 0 {
		return []agent.Waiting{}
	}
	out := make([]agent.Waiting, 0, len(q))
	for _, w := range q {
		txt, _ := remote.RedactText(w.Text, redact)
		out = append(out, agent.Waiting{
			ID:     w.ID,
			Text:   txt,
			Given:  w.Given,
			Kept:   w.Kept,
			From:   w.From,
			Marked: w.Marked || txt != w.Text,
		})
	}
	return out
}

func remoteThreadSummary(t agent.Head, pendingCount int, redact bool) remote.ThreadSummary {
	goal := ""
	if t.Goal != nil {
		goal, _ = remote.RedactText(t.Goal.Text, redact)
	}
	title, _ := remote.RedactText(t.Title, redact)
	focus, _ := remote.RedactText(t.Focus, redact)
	problem, _ := remote.RedactText(t.Problem, redact)
	plus, minus := 0, 0
	for _, f := range t.Files {
		plus, minus = plus+f.Plus, minus+f.Minus
	}
	return remote.ThreadSummary{
		Changed:        len(t.Files),
		Plus:           plus,
		Minus:          minus,
		ID:             t.ID,
		Agent:          t.Agent,
		Title:          title,
		Updated:        t.Updated,
		Status:         t.Status,
		Focus:          focus,
		Problem:        problem,
		Pending:        pendingCount > 0 || t.Status == agent.Asking,
		PendingGates:   pendingCount,
		Turns:          t.Turns,
		SupportsImages: t.Images,
		Met:            t.Met,
		ParentID:       t.Parent,
		Goal:           goal,
		Used:           t.Used,
		Size:           t.Size,
		Quota:          sanitizeQuota(t.Quota, redact),
		Commands:       sanitizeCommands(t.Commands, redact),
		Access:         t.Access,
		Options:        sanitizeOptions(t.Options, redact),
		Stopping:       t.Stopping,
		Queue:          sanitizeQueue(t.Queue, redact),
	}
}

func buildSubagentSummary(ctx context.Context, ss *session, t agent.Head, redact bool) remote.SubagentSummary {
	title, _ := remote.RedactText(t.Title, redact)
	focus, _ := remote.RedactText(t.Focus, redact)
	goalText := ""
	if t.Goal != nil {
		goalText, _ = remote.RedactText(t.Goal.Text, redact)
	}
	scope, waitsOn, _ := ss.threads.HelperMeta(t.ID)
	pending := 0
	if t.Status == agent.Asking {
		if _, rawEntries, rerr := ss.threads.Read(ctx, t.ID); rerr == nil {
			for _, raw := range rawEntries {
				var e agent.Entry
				if json.Unmarshal(raw, &e) == nil {
					if g, ok := buildGateView(ss.project.ID, t, e, redact); ok && !g.Forbidden {
						pending++
					}
				}
			}
		}
	}
	return remote.SubagentSummary{
		ID:           t.ID,
		Agent:        t.Agent,
		Title:        title,
		Status:       t.Status,
		Focus:        focus,
		Goal:         goalText,
		Scope:        scope,
		WaitsOn:      waitsOn,
		PendingGates: pending,
		Updated:      t.Updated,
	}
}

func toAgentImages(in []remote.ImageAttachment) []agent.Image {
	if len(in) == 0 {
		return nil
	}
	out := make([]agent.Image, len(in))
	for i, img := range in {
		out[i] = agent.Image{Data: img.Data, Mime: img.Mime, Name: img.Name}
	}
	return out
}

type remoteToolDiffDTO struct {
	Path      string       `json:"path"`
	Plus      int          `json:"plus,omitempty"`
	Minus     int          `json:"minus,omitempty"`
	Hunks     []agent.Hunk `json:"hunks,omitempty"`
	Redacted  bool         `json:"redacted,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
}

type remoteToolDTO struct {
	agent.Tool
	Diffs    []remoteToolDiffDTO `json:"diffs,omitempty"`
	Images   []struct{}          `json:"images,omitempty"`   // never sent along: the device asks for each one, if it may see them
	Pictures int                 `json:"pictures,omitempty"` // how many the step gave
}

// redactInput hides the secrets in what the agent gave a tool. A name can say that its value is one.
func redactInput(raw json.RawMessage, redact bool) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var in any
	if d.Decode(&in) != nil {
		return nil
	}
	b, err := json.Marshal(redactValue("", in, redact))
	if err != nil {
		return nil
	}
	return b
}

func redactValue(name string, v any, redact bool) any {
	switch v := v.(type) {
	case string:
		if redact && remote.IsRiskyPath(name) {
			return "[redacted: sensitive file path]"
		}
		if redact && len(v) >= 6 && remote.IsSecretName(name) {
			return "[REDACTED]"
		}
		if said, hid := remote.RedactText(name+": "+v, redact); hid && name != "" {
			if out, ok := strings.CutPrefix(said, name+": "); ok {
				return out
			}
			return "[REDACTED]"
		}
		out, _ := remote.RedactText(v, redact)
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = redactValue(name, x, redact)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = redactValue(k, x, redact)
		}
		return out
	}
	return v
}

// redactToolDiffs returns a sanitized, line-capped copy of inline tool diffs for the chat stream.
func redactToolDiffs(diffs []agent.Diff, redact bool) []remoteToolDiffDTO {
	const maxInlineLines = 24
	out := make([]remoteToolDiffDTO, 0, len(diffs))
	for _, d := range diffs {
		cp := remoteToolDiffDTO{Path: d.Path, Plus: d.Plus, Minus: d.Minus}
		if redact && remote.IsRiskyPath(d.Path) {
			cp.Redacted = true
			cp.Hunks = []agent.Hunk{{
				OldLine: 1,
				NewLine: 1,
				Lines:   []agent.Line{{Op: " ", Text: "[redacted: sensitive file path]"}},
			}}
			out = append(out, cp)
			continue
		}
		used := 0
		for hi, hk := range d.Hunks {
			if used >= maxInlineLines {
				cp.Truncated = true
				break
			}
			lines := make([]agent.Line, 0, len(hk.Lines))
			for li, ln := range hk.Lines {
				if used >= maxInlineLines {
					cp.Truncated = true
					break
				}
				txt, _ := remote.RedactText(ln.Text, redact)
				lines = append(lines, agent.Line{Op: ln.Op, Text: txt})
				used++
				if used == maxInlineLines && (li < len(hk.Lines)-1 || hi < len(d.Hunks)-1) {
					cp.Truncated = true
				}
			}
			if len(lines) > 0 {
				cp.Hunks = append(cp.Hunks, agent.Hunk{
					OldLine: hk.OldLine,
					NewLine: hk.NewLine,
					Lines:   lines,
					Yours:   hk.Yours,
				})
			}
		}
		out = append(out, cp)
	}
	return out
}

// What a question on a phone shows of a change. A longer one is for the computer.
const maxGateLines, maxGateBytes = 800, 64 << 10

// gateDiffs is what a change that waits for a yes would do. all is false if a part of it can't be shown.
func gateDiffs(diffs []agent.Diff, redact bool) (out []agent.Diff, all bool) {
	all = true
	lines, size := 0, 0
	for _, d := range diffs {
		cp := agent.Diff{Path: agent.Plain(d.Path), Plus: d.Plus, Minus: d.Minus, Hunks: []agent.Hunk{}}
		out = append(out, cp)
		if redact && remote.IsRiskyPath(d.Path) {
			all = false
			continue
		}
		for _, hk := range d.Hunks {
			h := agent.Hunk{OldLine: hk.OldLine, NewLine: hk.NewLine}
			for _, ln := range hk.Lines {
				if lines, size = lines+1, size+len(ln.Text); lines > maxGateLines || size > maxGateBytes {
					return out, false
				}
				text, whole := remote.RedactAsked(ln.Text, redact, false)
				all = all && whole
				h.Lines = append(h.Lines, agent.Line{Op: ln.Op, Text: text})
			}
			out[len(out)-1].Hunks = append(out[len(out)-1].Hunks, h)
		}
	}
	return out, all
}

func buildGateView(projectID int64, th agent.Head, e agent.Entry, redact bool) (remote.GateView, bool) {
	if e.Tool == nil || len(e.Tool.Choices) == 0 {
		return remote.GateView{}, false
	}
	tool := e.Tool
	kind := "permission"
	var q *remote.GateQuestion
	if tool.Question != nil {
		kind = "question"
		qText, _ := remote.RedactText(tool.Question.Text, redact)
		opts := make([]string, len(tool.Question.Options))
		for i, o := range tool.Question.Options {
			opts[i], _ = remote.RedactText(o, redact)
		}
		q = &remote.GateQuestion{
			Text:    qText,
			Options: opts,
			Multi:   tool.Question.Multi,
			Answer:  tool.Question.Answer,
		}
	}
	var form *agent.Elicitation
	if tool.Elicitation != nil {
		kind, form = "form", phoneForm(tool.Elicitation, redact)
	}
	choices := make([]remote.GateChoice, 0, len(tool.Choices))
	for _, c := range tool.Choices {
		if remote.IsChoiceForbidden(c.Kind) || remote.IsChoiceForbidden(c.ID) {
			continue
		}
		if strings.HasPrefix(c.Kind, "allow") && openWords.MatchString(modeSigns.ReplaceAllString(strings.ToLower(c.ID+" "+c.Name), "")) {
			continue // this yes would also be one to all that comes after
		}
		name, _ := remote.RedactText(c.Name, redact)
		choices = append(choices, remote.GateChoice{ID: c.ID, Name: name, Kind: c.Kind})
	}
	hidden := false
	shown := func(text string, command bool) string {
		out, whole := remote.RedactAsked(text, redact, command)
		hidden = hidden || !whole
		return out
	}
	rawWords := strings.TrimSpace(tool.Words)
	if rawWords == "" {
		rawWords = strings.TrimSpace(tool.Title)
	}
	if tool.Command != "" && !strings.Contains(rawWords, tool.Command) {
		rawWords = strings.TrimSpace(rawWords + "\n" + tool.Command)
	}
	words := shown(rawWords, tool.Command != "")
	asked := rawWords // an answer holds only for what was asked, to the last option
	if form != nil {
		whole, _ := json.Marshal(tool.Elicitation)
		asked += "\n" + string(whole)
	}
	cmd, more, dir := shown(tool.Command, true), shown(tool.More, true), shown(tool.Dir, true)
	why, _ := remote.RedactText(tool.Why, redact)
	title, _ := remote.RedactText(tool.Title, redact)
	thread, _ := remote.RedactText(th.Title, redact)
	diffs, all := gateDiffs(tool.Diffs, redact)
	hidden = hidden || !all
	text := ""
	if tool.Command == "" && len(tool.Diffs) == 0 && tool.Question == nil {
		text, _ = remote.RedactText(tool.Output, redact)
	}

	// Detect hard-denied remote actions: full access, schedule/settings/disallow/git-trust/agent CRUD, or stdin to existing terminal.
	forbidden := remote.IsGateActionForbidden(tool.Weft, "", "")
	if strings.EqualFold(tool.Weft, "terminal") && strings.HasPrefix(strings.TrimSpace(tool.Words), "Type in ") {
		forbidden = true
	}
	if strings.EqualFold(tool.Weft, "set_access") && strings.Contains(strings.ToLower(rawWords), "full") {
		forbidden = true
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(tool.Weft)), "trash") ||
		strings.Contains(strings.ToLower(tool.Weft), "forget") ||
		strings.Contains(strings.ToLower(tool.Weft), "empty-trash") {
		forbidden = true
	}

	pathVal := ""
	var paths []string
	for _, f := range tool.Files {
		if name := shown(f.Path, false); !slices.Contains(paths, name) {
			paths = append(paths, name)
		}
	}
	if len(paths) > 0 {
		pathVal = paths[0]
	}
	if len(paths) < 2 {
		paths = nil
	}
	rest, _ := json.Marshal([]any{tool.More, tool.Dir, tool.Files, tool.Diffs, tool.Choices})
	asked += "\n" + string(rest)
	if hidden && kind == "permission" {
		choices = slices.DeleteFunc(choices, func(c remote.GateChoice) bool { return !strings.HasPrefix(c.Kind, "reject") })
	}
	verb := tool.Kind
	if tool.Weft != "" {
		verb = tool.Weft
	}
	return remote.GateView{
		ProjectID:   projectID,
		ThreadID:    th.ID,
		ThreadTitle: thread,
		EntryID:     e.ID,
		Kind:        kind,
		Verb:        verb,
		Title:       title,
		Action:      title,
		Command:     cmd,
		Dir:         dir,
		More:        more,
		Path:        pathVal,
		Paths:       paths,
		Diffs:       diffs,
		Hidden:      hidden && kind == "permission",
		Why:         why,
		Text:        text,
		Outside:     tool.Outside,
		Words:       words,
		WordsSHA256: remote.HashWords(asked),
		Choices:     choices,
		Question:    q,
		Form:        form,
		Forbidden:   forbidden,
	}, true
}

func (h remoteHost) State(ctx context.Context) (remote.RemoteState, error) {
	projects, err := h.s.cfg.Store.Projects(ctx)
	if err != nil {
		return remote.RemoteState{}, err
	}
	h.s.mu.Lock()
	ss := h.s.session
	appRunning := h.s.app != ""
	h.s.mu.Unlock()
	out := remote.RemoteState{
		Projects:     projects,
		Agents:       []remote.AgentSummary{},
		Threads:      []remote.ThreadSummary{},
		PendingGates: []remote.GateView{},
		AppRunning:   appRunning,
	}
	defID, _ := h.s.agents.Default(ctx)
	if list, lerr := h.s.agents.List(ctx); lerr == nil {
		for _, a := range list {
			out.Agents = append(out.Agents, remote.AgentSummary{
				ID:        a.ID,
				Name:      a.Name,
				IsDefault: a.ID == defID,
			})
		}
	}
	if out.Projects == nil {
		out.Projects = []store.Project{}
	}
	if ss == nil {
		return out, nil
	}
	p := ss.project
	out.Project = &p
	heads := ss.threads.List()
	type childStat struct {
		count, asking, working int
	}
	childStats := map[string]childStat{}
	for _, th := range heads {
		if th.Parent == "" {
			continue
		}
		cs := childStats[th.Parent]
		cs.count++
		if th.Status == agent.Asking || th.Status == agent.SignIn {
			cs.asking++
		} else if th.Status == agent.Working || th.Status == agent.Checking || th.Status == agent.Starting {
			cs.working++
		}
		childStats[th.Parent] = cs
	}
	for _, th := range heads {
		pending := 0
		if th.Status == agent.Asking {
			if _, rawEntries, rerr := ss.threads.Read(ctx, th.ID); rerr == nil {
				for _, raw := range rawEntries {
					var e agent.Entry
					if json.Unmarshal(raw, &e) == nil {
						if g, ok := buildGateView(ss.project.ID, th, e, true); ok && !g.Forbidden {
							pending++
							out.PendingGates = append(out.PendingGates, g)
						}
					}
				}
			}
		}
		sum := remoteThreadSummary(th, pending, true)
		if cs, ok := childStats[th.ID]; ok {
			sum.ChildCount = cs.count
			sum.ChildAsking = cs.asking
			sum.ChildWorking = cs.working
		}
		out.Threads = append(out.Threads, sum)
	}
	return out, nil
}

func (h remoteHost) OpenProject(ctx context.Context, folder string) (remote.RemoteState, error) {
	folder, err := h.mayOpen(ctx, folder)
	if err != nil {
		return remote.RemoteState{}, err
	}
	// Never pass sure=true remotely so wide-folder safety confirmation remains desktop-only.
	if _, err := h.s.openProjectFolder(ctx, folder, false); err != nil {
		return remote.RemoteState{}, err
	}
	h.s.remote.Notify("state", map[string]string{"reason": "project"})
	return h.State(ctx)
}

// mayOpen gives the folder that a phone opens: a project that weft knows, or one that the phone can find by browsing.
func (h remoteHost) mayOpen(ctx context.Context, folder string) (string, error) {
	if !filepath.IsAbs(folder) {
		return "", errNoFolder
	}
	known, err := h.s.cfg.Store.Projects(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range known {
		if real(p.Folder) == real(folder) {
			return p.Folder, nil
		}
	}
	_, folder, err = h.resolveBrowseDir(ctx, folder)
	return folder, err
}

func (h remoteHost) Thread(ctx context.Context, id string, redact bool) (remote.ThreadDetail, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.ThreadDetail{}, err
	}
	head, rawEntries, err := ss.threads.Read(ctx, id)
	if err != nil {
		return remote.ThreadDetail{}, err
	}
	entries := make([]remote.EntryView, 0, len(rawEntries))
	gates := []remote.GateView{}
	for _, raw := range rawEntries {
		var e agent.Entry
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		ev := remote.EntryView{
			ID:    e.ID,
			Type:  e.Type,
			From:  e.From,
			Began: e.Began,
			Ended: e.Ended, Waited: e.Waited, Midway: e.Midway,
			Files: e.Files, Of: e.Of,
		}
		if e.Compact != nil {
			cp := *e.Compact
			cp.Error, _ = remote.RedactText(cp.Error, redact)
			ev.Compact, _ = json.Marshal(cp)
		}
		if e.Auto == "woke" {
			ev.Auto, ev.Ends = e.Auto, e.Ends
		}
		if e.Sub != nil {
			sub := *e.Sub
			sub.Task, _ = remote.RedactText(sub.Task, redact)
			sub.Report, _ = remote.RedactText(sub.Report, redact)
			if b, merr := json.Marshal(sub); merr == nil {
				ev.Sub = b
			}
		}
		if len(e.Images) > 0 {
			ev.ImageCount = len(e.Images)
			names := make([]string, 0, len(e.Images))
			for i, img := range e.Images {
				n := strings.Join(strings.Fields(agent.Clean(img.Name)), " ")
				if r := []rune(n); len(r) > 80 {
					n = string(r[:80])
				}
				if n != "" {
					names = append(names, n)
				} else {
					names = append(names, fmt.Sprintf("photo-%d", i+1))
				}
			}
			ev.ImageNames = names
		}
		ev.Text, _ = remote.RedactText(e.Text, redact)
		if e.Tool != nil {
			cp := *e.Tool
			cp.Title, _ = remote.RedactText(cp.Title, redact)
			cp.Command, _ = remote.RedactText(cp.Command, redact)
			cp.Output, _ = remote.RedactText(cp.Output, redact)
			cp.Words, _ = remote.RedactText(cp.Words, redact)
			cp.Why, _ = remote.RedactText(cp.Why, redact)
			cp.About, _ = remote.RedactText(cp.About, redact)
			if cp.Elicitation != nil {
				cp.Elicitation = phoneForm(cp.Elicitation, redact)
			}
			if cp.Question != nil {
				asked := *cp.Question
				asked.Text, _ = remote.RedactText(asked.Text, redact)
				asked.Answer, _ = remote.RedactText(asked.Answer, redact)
				asked.Options = slices.Clone(asked.Options)
				for i := range asked.Options {
					asked.Options[i], _ = remote.RedactText(asked.Options[i], redact)
				}
				cp.Question = &asked
			}
			// Never expose always-allow choices in serialized tool payload either.
			safeChoices := make([]agent.Choice, 0, len(cp.Choices))
			for _, c := range cp.Choices {
				if !remote.IsChoiceForbidden(c.Kind) && !remote.IsChoiceForbidden(c.ID) {
					c.Name, _ = remote.RedactText(c.Name, redact)
					safeChoices = append(safeChoices, c)
				}
			}
			cp.Choices = safeChoices
			cp.Always = ""
			cp.Input = redactInput(cp.Input, redact)
			toolPayload := remoteToolDTO{Tool: cp, Pictures: len(cp.Images)}
			if len(cp.Diffs) > 0 {
				toolPayload.Diffs = redactToolDiffs(cp.Diffs, redact)
			}
			if b, merr := json.Marshal(toolPayload); merr == nil {
				ev.Tool = b
			}
			if g, ok := buildGateView(ss.project.ID, head, e, redact); ok && !g.Forbidden {
				gates = append(gates, g)
			}
		}
		for i := range e.Plan {
			e.Plan[i].Text, _ = remote.RedactText(e.Plan[i].Text, redact)
		}
		for i := range e.Checks {
			e.Checks[i].Output, _ = remote.RedactText(e.Checks[i].Output, redact)
		}
		if len(e.Plan) > 0 {
			if b, merr := json.Marshal(e.Plan); merr == nil {
				ev.Plan = b
			}
		}
		if len(e.Checks) > 0 {
			if b, merr := json.Marshal(e.Checks); merr == nil {
				ev.Checks = b
			}
		}
		entries = append(entries, ev)
	}
	sum := remoteThreadSummary(head, len(gates), redact)
	if sum.Goal != "" {
		sum.Goal, _ = remote.RedactText(sum.Goal, redact)
	}
	var parent *remote.SubagentSummary
	var children []remote.SubagentSummary
	for _, other := range ss.threads.List() {
		if head.Parent != "" && other.ID == head.Parent {
			ps := buildSubagentSummary(ctx, ss, other, redact)
			parent = &ps
		}
		if other.Parent == head.ID {
			cs := buildSubagentSummary(ctx, ss, other, redact)
			children = append(children, cs)
			sum.ChildCount++
			if other.Status == agent.Asking || other.Status == agent.SignIn {
				sum.ChildAsking++
			} else if other.Status == agent.Working || other.Status == agent.Checking || other.Status == agent.Starting {
				sum.ChildWorking++
			}
		}
	}
	return remote.ThreadDetail{
		Thread:   sum,
		Entries:  entries,
		Gates:    gates,
		Parent:   parent,
		Children: children,
	}, nil
}

func (h remoteHost) ThreadImage(ctx context.Context, threadID string, entryID, idx int, step bool) ([]byte, string, error) {
	ss, err := h.currentSession()
	if err != nil {
		return nil, "", err
	}
	_, rawEntries, err := ss.threads.Read(ctx, threadID)
	if err != nil {
		return nil, "", err
	}
	for _, raw := range rawEntries {
		var e agent.Entry
		if json.Unmarshal(raw, &e) != nil || e.ID != entryID {
			continue
		}
		list := e.Images
		if step {
			list = nil
			if e.Tool != nil {
				list = e.Tool.Images
			}
		}
		if idx < 0 || idx >= len(list) {
			return nil, "", os.ErrNotExist
		}
		img := list[idx]
		b64 := strings.TrimSpace(img.Data)
		if comma := strings.IndexByte(b64, ','); strings.HasPrefix(b64, "data:") && comma > 0 {
			b64 = b64[comma+1:]
		}
		data, derr := base64.StdEncoding.DecodeString(b64)
		if derr != nil {
			data, derr = base64.RawStdEncoding.DecodeString(b64)
			if derr != nil {
				return nil, "", os.ErrNotExist
			}
		}
		return data, http.DetectContentType(data), nil
	}
	return nil, "", os.ErrNotExist
}

func (h remoteHost) PendingGate(ctx context.Context, projectID int64, threadID string, entryID int, redact bool) (remote.GateView, bool, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.GateView{}, false, err
	}
	if ss.project.ID != projectID {
		return remote.GateView{}, false, nil
	}
	head, rawEntries, err := ss.threads.Read(ctx, threadID)
	if err != nil {
		return remote.GateView{}, false, err
	}
	for _, raw := range rawEntries {
		var e agent.Entry
		if json.Unmarshal(raw, &e) == nil && e.ID == entryID {
			g, ok := buildGateView(ss.project.ID, head, e, redact)
			return g, ok, nil
		}
	}
	return remote.GateView{}, false, nil
}

func (h remoteHost) AnswerGate(ctx context.Context, in remote.GateAnswerInput) error {
	ss, err := h.currentSession()
	if err != nil {
		return err
	}
	if ss.project.ID != in.ProjectID {
		return remote.ErrGateGone
	}
	if remote.IsChoiceForbidden(in.ChoiceID) || remote.IsHardDeniedAction(in.ChoiceID) {
		return remote.ErrForbiddenAction
	}
	head, rawEntries, err := ss.threads.Read(ctx, in.ThreadID)
	if err != nil {
		return err
	}
	var target *agent.Entry
	for _, raw := range rawEntries {
		var e agent.Entry
		if json.Unmarshal(raw, &e) == nil && e.ID == in.EntryID {
			target = &e
			break
		}
	}
	if target == nil || target.Tool == nil {
		return remote.ErrGateGone
	}
	g, ok := buildGateView(ss.project.ID, head, *target, false)
	if !ok {
		return remote.ErrGateGone
	}
	if g.Forbidden {
		return remote.ErrForbiddenAction
	}
	if el := target.Tool.Elicitation; el != nil {
		return ss.threads.AnswerElicitation(in.ThreadID, in.EntryID, in.ChoiceID, formValues(el, in.Values))
	}
	var instead *agent.Request
	choiceID := in.ChoiceID
	trimmedText := strings.TrimSpace(in.Text)
	if len(in.Selected) > 0 {
		combined := strings.Join(in.Selected, ", ")
		if trimmedText != "" {
			combined = combined + ", " + trimmedText
		}
		instead = &agent.Request{Text: combined}
		foundCustom := false
		for _, c := range target.Tool.Choices {
			if c.Kind == "question_custom" {
				choiceID = c.ID
				foundCustom = true
				break
			}
		}
		if !foundCustom {
			return errors.New("this question does not support custom multi-select replies")
		}
	} else if trimmedText != "" {
		instead = &agent.Request{Text: in.Text}
		curKind := ""
		for _, c := range target.Tool.Choices {
			if c.ID == choiceID {
				curKind = c.Kind
				break
			}
		}
		if curKind != "reject_once" && curKind != "question_custom" {
			foundCustom := false
			for _, c := range target.Tool.Choices {
				if c.Kind == "question_custom" {
					choiceID = c.ID
					foundCustom = true
					break
				}
			}
			if !foundCustom {
				return errors.New("this prompt does not support custom text replies")
			}
		}
	}
	return ss.threads.Answer(in.ThreadID, in.EntryID, choiceID, instead)
}

func (h remoteHost) StopSub(_ context.Context, id, sub string) error {
	ss, err := h.currentSession()
	if err != nil {
		return err
	}
	return ss.threads.StopSub(id, sub)
}

func (h remoteHost) Printed(_ context.Context, id string, entry int, redact bool) (string, error) {
	ss, err := h.currentSession()
	if err != nil {
		return "", err
	}
	text, err := ss.threads.Printed(id, entry)
	text, _ = remote.RedactText(text, redact)
	return text, err
}

func (h remoteHost) StopThread(_ context.Context, id string) error {
	ss, err := h.currentSession()
	if err != nil {
		return err
	}
	return ss.threads.Stop(id)
}

func (h remoteHost) RefreshQuota(ctx context.Context, id string, redact bool) (remote.ThreadUsageResponse, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.ThreadUsageResponse{}, err
	}
	told, qerr := ss.threads.Quota(ctx, id)
	if qerr != nil {
		return remote.ThreadUsageResponse{}, qerr
	}
	head, rawEntries, err := ss.threads.Read(ctx, id)
	if err != nil {
		return remote.ThreadUsageResponse{}, err
	}
	pending := 0
	if head.Status == agent.Asking {
		for _, raw := range rawEntries {
			var e agent.Entry
			if json.Unmarshal(raw, &e) == nil {
				if g, ok := buildGateView(ss.project.ID, head, e, redact); ok && !g.Forbidden {
					pending++
				}
			}
		}
	}
	sum := remoteThreadSummary(head, pending, redact)
	populateChildCounts(ss, &sum)
	return remote.ThreadUsageResponse{
		Told:   told,
		Thread: sum,
	}, nil
}

// safeModes are the modes that a phone may choose, without signs and capitals. All of them ask or stay in the project. A mode with
// any other name is for the computer: agents rename theirs, and a list of the open ones would miss the next name.
var safeModes = map[string]bool{
	"default": true, "normal": true, "manual": true, "ask": true, "askalways": true, "suggest": true, "untrusted": true,
	"readonly": true, "plan": true, "planning": true, "architect": true, "chat": true, "review": true,
	"acceptedits": true, "autoedit": true, "workspacewrite": true, "auto": true, "agent": true, "build": true, "code": true, "edit": true,
}

var (
	modeSigns = regexp.MustCompile(`[^a-z0-9]+`)
	openWords = regexp.MustCompile(`fullaccess|bypass|yolo|dangerous|skippermission|dontask|permissionprofile|unrestricted|nosandbox`)
)

// isForbiddenModeValue says whether a value of an option lets the agent do all it likes, or may do so.
func isForbiddenModeValue(category, optionID, value string) bool {
	norm := modeSigns.ReplaceAllString(strings.ToLower(value), "")
	if openWords.MatchString(norm) {
		return true // whatever the agent calls the option
	}
	return (strings.EqualFold(category, "mode") || strings.EqualFold(optionID, "mode")) && !safeModes[norm]
}

func (h remoteHost) SetThreadOption(ctx context.Context, id, option, value string, redact bool) (remote.ThreadSummary, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	head, _, err := ss.threads.Read(ctx, id)
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	found := false
	category := ""
	for _, o := range head.Options {
		if o.ID != option {
			continue
		}
		category = o.Category
		for _, v := range o.Values {
			if v.Value == value {
				found = true
				break
			}
		}
		break
	}
	if !found {
		return remote.ThreadSummary{}, errors.New("unknown option or value for this thread")
	}
	if isForbiddenModeValue(category, option, value) {
		return remote.ThreadSummary{}, remote.ErrForbiddenAction
	}
	if err := ss.threads.SetOption(ctx, id, option, value); err != nil {
		return remote.ThreadSummary{}, err
	}
	head, rawEntries, err := ss.threads.Read(ctx, id)
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	pending := 0
	if head.Status == agent.Asking {
		for _, raw := range rawEntries {
			var e agent.Entry
			if json.Unmarshal(raw, &e) == nil {
				if g, ok := buildGateView(ss.project.ID, head, e, redact); ok && !g.Forbidden {
					pending++
				}
			}
		}
	}
	sum := remoteThreadSummary(head, pending, redact)
	populateChildCounts(ss, &sum)
	return sum, nil
}

func (h remoteHost) SetThreadAccess(ctx context.Context, id, access string, redact bool) (remote.ThreadSummary, error) {
	if access == agent.Full {
		return remote.ThreadSummary{}, remote.ErrForbiddenAction
	}
	if access != agent.AskAlways && access != agent.AskRisky {
		return remote.ThreadSummary{}, errors.New("access must be ask or risky")
	}
	ss, err := h.currentSession()
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	if err := ss.threads.SetAccess(ctx, id, access); err != nil {
		return remote.ThreadSummary{}, err
	}
	head, rawEntries, err := ss.threads.Read(ctx, id)
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	pending := 0
	if head.Status == agent.Asking {
		for _, raw := range rawEntries {
			var e agent.Entry
			if json.Unmarshal(raw, &e) == nil {
				if g, ok := buildGateView(ss.project.ID, head, e, redact); ok && !g.Forbidden {
					pending++
				}
			}
		}
	}
	sum := remoteThreadSummary(head, pending, redact)
	populateChildCounts(ss, &sum)
	return sum, nil
}

func (h remoteHost) NewThread(ctx context.Context, agentID, text string, images []remote.ImageAttachment, files []string) (remote.ThreadSummary, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		agentID, err = h.s.agents.Default(ctx)
		if err != nil {
			return remote.ThreadSummary{}, err
		}
	} else {
		list, lerr := h.s.agents.List(ctx)
		if lerr != nil {
			return remote.ThreadSummary{}, lerr
		}
		found := false
		for _, a := range list {
			if a.ID == agentID {
				found = true
				break
			}
		}
		if !found {
			return remote.ThreadSummary{}, errors.New("unknown agent")
		}
	}
	if agentID == "" {
		return remote.ThreadSummary{}, errors.New("no default agent is configured on your computer")
	}
	th, err := ss.threads.New(agentID)
	if err != nil {
		return remote.ThreadSummary{}, err
	}
	if strings.TrimSpace(text) != "" || len(images) > 0 || len(files) > 0 {
		if err := ss.threads.Ask(th.ID, agent.Request{Text: text, Images: toAgentImages(images), Files: files}); err != nil {
			_ = ss.threads.Remove(context.WithoutCancel(ctx), th.ID)
			return remote.ThreadSummary{}, err
		}
		if head, _, rerr := ss.threads.Read(ctx, th.ID); rerr == nil {
			th = head
		}
	}
	sum := remoteThreadSummary(th, 0, true)
	populateChildCounts(ss, &sum)
	return sum, nil
}

func (h remoteHost) SendThread(_ context.Context, id, text string, images []remote.ImageAttachment, files []string, now bool) error {
	ss, err := h.currentSession()
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" && len(images) == 0 && len(files) == 0 {
		return errors.New("message text is empty")
	}
	return ss.threads.Ask(id, agent.Request{Text: text, Images: toAgentImages(images), Files: files, Now: now})
}

func (h remoteHost) QueueAction(_ context.Context, id string, waiting int, send bool) error {
	ss, err := h.currentSession()
	if err != nil {
		return err
	}
	if send {
		return ss.threads.SendNow(id, waiting)
	}
	_, err = ss.threads.Take(id, waiting)
	return err
}

// QueueTake gives a message that waits back to the phone, to change it. What the phone does not have all of stays in line:
// sent again from there it would have holes.
func (h remoteHost) QueueTake(_ context.Context, id string, waiting int, redact bool) (remote.TakenMessage, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.TakenMessage{}, err
	}
	r, err := ss.threads.TakeIf(id, waiting, func(r agent.Request) error {
		if txt, _ := remote.RedactText(r.Text, redact); txt != r.Text || len(r.Marks) > 0 || r.About != nil || r.From != "" {
			return agent.Refused("Change this one on your computer.")
		}
		return nil
	})
	if err != nil {
		return remote.TakenMessage{}, err
	}
	out := remote.TakenMessage{Text: r.Text, Files: r.Files}
	for _, im := range r.Images {
		out.Images = append(out.Images, remote.TakenImage{Data: im.Data, Mime: im.Mime, Name: im.Name})
	}
	return out, nil
}

type rootFileCloser struct {
	f    *os.File
	root *os.Root
}

func (r rootFileCloser) Read(p []byte) (int, error) { return r.f.Read(p) }
func (r rootFileCloser) Seek(offset int64, whence int) (int64, error) {
	return r.f.Seek(offset, whence)
}
func (r rootFileCloser) Close() error {
	e1 := r.f.Close()
	e2 := r.root.Close()
	if e1 != nil {
		return e1
	}
	return e2
}

func (h remoteHost) openProjectFile(relPath string) (remote.OpenedFile, error) {
	if relPath == "" || len(relPath) > 512 ||
		strings.ContainsRune(relPath, 0) ||
		strings.ContainsRune(relPath, '\\') ||
		strings.HasPrefix(relPath, "/") ||
		strings.HasSuffix(relPath, "/") ||
		filepath.IsAbs(relPath) ||
		(len(relPath) >= 2 && relPath[1] == ':') {
		return remote.OpenedFile{}, errors.New("invalid project file path")
	}
	for _, seg := range strings.Split(relPath, "/") {
		if seg == "" || seg == ".." || seg == "." {
			return remote.OpenedFile{}, errors.New("invalid project file path")
		}
	}
	clean := path.Clean(relPath)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") {
		return remote.OpenedFile{}, errors.New("invalid project file path")
	}
	if remote.IsRiskyPath(clean) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	ss, err := h.currentSession()
	if err != nil {
		return remote.OpenedFile{}, err
	}
	root, err := os.OpenRoot(ss.project.Folder)
	if err != nil {
		return remote.OpenedFile{}, errors.New("could not access project folder")
	}
	// A link with a harmless name can lead to a file that is not.
	at, err := safe.Resolve(root, filepath.FromSlash(clean))
	if err != nil || remote.IsRiskyPath(filepath.ToSlash(at)) {
		_ = root.Close()
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	f, err := safe.Open(root, at) // a pipe would wait for somebody who writes
	if err != nil {
		_ = root.Close()
		return remote.OpenedFile{}, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		_ = root.Close()
		return remote.OpenedFile{}, err
	}
	if info.IsDir() {
		_ = f.Close()
		_ = root.Close()
		return remote.OpenedFile{}, os.ErrNotExist
	}
	return remote.OpenedFile{
		Name:   path.Base(clean),
		Size:   info.Size(),
		Reader: rootFileCloser{f: f, root: root},
	}, nil
}

func (h remoteHost) readProjectFile(relPath string, maxBytes int64, tooLargeErr error) ([]byte, error) {
	of, err := h.openProjectFile(relPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = of.Reader.Close() }()
	if of.Size > maxBytes {
		return nil, tooLargeErr
	}
	data, err := io.ReadAll(io.LimitReader(of.Reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, tooLargeErr
	}
	return data, nil
}

func (h remoteHost) ReadProjectImage(_ context.Context, relPath string) ([]byte, error) {
	return h.readProjectFile(relPath, remote.MaxProjectImageBytes, remote.ErrProjectImageTooLarge)
}

func isPathWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

func containsPathToken(haystack, needle string) bool {
	if haystack == "" || needle == "" {
		return false
	}
	off := 0
	for {
		idx := strings.Index(haystack[off:], needle)
		if idx < 0 {
			return false
		}
		start := off + idx
		end := start + len(needle)
		startOK := start == 0 || haystack[start-1] == '/' || !isPathWordByte(haystack[start-1])
		endOK := end == len(haystack)
		if !endOK {
			ch := haystack[end]
			endOK = !isPathWordByte(ch) && ch != '.' && ch != '/' && ch != '%'
		}
		if startOK && endOK {
			return true
		}
		off = start + 1
		if off >= len(haystack) {
			return false
		}
	}
}

func encodePathSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}

func entryReferencesImagePath(e agent.Entry, needles []string) bool {
	check := func(s string) bool {
		if s == "" {
			return false
		}
		for _, n := range needles {
			if containsPathToken(s, n) {
				return true
			}
		}
		if strings.ContainsRune(s, '%') {
			if decoded, err := url.PathUnescape(s); err == nil && decoded != s {
				for _, n := range needles {
					if containsPathToken(decoded, n) {
						return true
					}
				}
			}
		}
		return false
	}
	if check(e.Text) {
		return true
	}
	for _, f := range e.Files {
		if check(f) {
			return true
		}
	}
	if e.Tool != nil {
		if check(e.Tool.Title) || check(e.Tool.Words) || check(e.Tool.Output) || check(e.Tool.Command) {
			return true
		}
		for _, tf := range e.Tool.Files {
			if check(tf.Path) {
				return true
			}
		}
	}
	return false
}

func hasDotSegment(rel string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func (h remoteHost) openThreadReferencedFile(ctx context.Context, threadID, absPath string) (remote.OpenedFile, error) {
	if absPath == "" || len(absPath) > 1024 ||
		strings.ContainsRune(absPath, 0) ||
		strings.ContainsRune(absPath, '\\') ||
		!strings.HasPrefix(absPath, "/") ||
		strings.HasSuffix(absPath, "/") {
		return remote.OpenedFile{}, errors.New("invalid file path")
	}
	for _, seg := range strings.Split(absPath[1:], "/") {
		if seg == "" || seg == ".." || seg == "." {
			return remote.OpenedFile{}, errors.New("invalid file path")
		}
		if strings.HasPrefix(seg, ".") {
			return remote.OpenedFile{}, remote.ErrForbiddenPath
		}
	}
	clean := path.Clean(absPath)
	if clean == "/" || !strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "/..") || remote.IsRiskyPath(clean) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}

	home, err := allowedHomeDir()
	if err != nil {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	// Resolve symlinks on the target and confine strictly inside $HOME.
	realPath, err := filepath.EvalSymlinks(filepath.FromSlash(clean))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return remote.OpenedFile{}, os.ErrNotExist
		}
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	if !isWithinDir(home, realPath) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	relHome, err := filepath.Rel(home, realPath)
	if err != nil || relHome == "." || relHome == ".." || strings.HasPrefix(relHome, ".."+string(filepath.Separator)) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	if hasDotSegment(relHome) || remote.IsRiskyPath(relHome) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}

	ss, err := h.currentSession()
	if err != nil {
		return remote.OpenedFile{}, err
	}
	_, rawEntries, err := ss.threads.Read(ctx, threadID)
	if err != nil {
		return remote.OpenedFile{}, err
	}

	// Build exact candidate needles matching raw, realpath, file:// encoded, and ~/ forms.
	slashHomeRel := filepath.ToSlash(relHome)
	rawNeedles := []string{
		clean,
		encodePathSegments(clean),
		filepath.ToSlash(realPath),
		encodePathSegments(filepath.ToSlash(realPath)),
		"~/" + slashHomeRel,
		"~/" + encodePathSegments(slashHomeRel),
	}
	seen := make(map[string]bool, len(rawNeedles))
	needles := make([]string, 0, len(rawNeedles))
	for _, n := range rawNeedles {
		if n != "" && !seen[n] {
			seen[n] = true
			needles = append(needles, n)
		}
	}

	referenced := false
	for _, raw := range rawEntries {
		var e agent.Entry
		if json.Unmarshal(raw, &e) != nil {
			continue
		}
		if entryReferencesImagePath(e, needles) {
			referenced = true
			break
		}
	}
	if !referenced {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}

	root, err := os.OpenRoot(home)
	if err != nil {
		return remote.OpenedFile{}, errors.New("could not access home directory")
	}
	f, err := safe.Open(root, relHome)
	if err != nil {
		_ = root.Close()
		return remote.OpenedFile{}, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		_ = root.Close()
		return remote.OpenedFile{}, err
	}
	if info.IsDir() {
		_ = f.Close()
		_ = root.Close()
		return remote.OpenedFile{}, os.ErrNotExist
	}
	return remote.OpenedFile{
		Name:   path.Base(clean),
		Size:   info.Size(),
		Reader: rootFileCloser{f: f, root: root},
	}, nil
}

func (h remoteHost) readThreadReferencedFile(ctx context.Context, threadID, absPath string, maxBytes int64, tooLargeErr error) ([]byte, error) {
	of, err := h.openThreadReferencedFile(ctx, threadID, absPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = of.Reader.Close() }()
	if of.Size > maxBytes {
		return nil, tooLargeErr
	}
	data, err := io.ReadAll(io.LimitReader(of.Reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, tooLargeErr
	}
	return data, nil
}

func (h remoteHost) OpenFile(ctx context.Context, threadID, filePath string) (remote.OpenedFile, error) {
	if threadID != "" {
		return h.openThreadReferencedFile(ctx, threadID, filePath)
	}
	return h.openProjectFile(filePath)
}

func (h remoteHost) ReadThreadReferencedImage(ctx context.Context, threadID, absPath string) ([]byte, error) {
	return h.readThreadReferencedFile(ctx, threadID, absPath, remote.MaxProjectImageBytes, remote.ErrProjectImageTooLarge)
}

func (h remoteHost) ReadDocument(ctx context.Context, threadID, filePath string, maxBytes int64) ([]byte, string, error) {
	var (
		data []byte
		err  error
	)
	if threadID != "" {
		data, err = h.readThreadReferencedFile(ctx, threadID, filePath, maxBytes, remote.ErrDocTooLarge)
	} else {
		data, err = h.readProjectFile(filePath, maxBytes, remote.ErrDocTooLarge)
	}
	if err != nil {
		return nil, "", err
	}
	return data, path.Base(filePath), nil
}

func (h remoteHost) SaveUpload(ctx context.Context, name string, data []byte) (remote.UploadResult, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.UploadResult{}, err
	}
	root, err := os.OpenRoot(ss.project.Folder)
	if err != nil {
		return remote.UploadResult{}, errors.New("could not access project folder")
	}
	defer func() { _ = root.Close() }()
	// Ensure .weft and .weft/uploads exist strictly inside the project folder (symlink-safe).
	if err := root.Mkdir(".weft", 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return remote.UploadResult{}, errors.New("could not create .weft folder")
	}
	if err := root.Mkdir(filepath.Join(".weft", "uploads"), 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return remote.UploadResult{}, errors.New("could not create uploads folder")
	}
	finalName := name
	relPath := filepath.Join(".weft", "uploads", finalName)
	f, err := root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		finalName = fmt.Sprintf("%s-%d%s", base, time.Now().UnixMilli(), ext)
		relPath = filepath.Join(".weft", "uploads", finalName)
		f, err = root.OpenFile(relPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	}
	if err != nil {
		return remote.UploadResult{}, errors.New("could not save uploaded file")
	}
	n, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = root.Remove(relPath)
		return remote.UploadResult{}, errors.New("could not finish writing uploaded file")
	}
	return remote.UploadResult{
		Path: ".weft/uploads/" + finalName,
		Name: finalName,
		Size: n,
	}, nil
}

func (h remoteHost) ListFiles(ctx context.Context, query string) ([]remote.FileItem, error) {
	ss, err := h.currentSession()
	if err != nil {
		return nil, err
	}
	listed := h.s.listed(ctx, ss, 3*time.Second)
	matches := findFiles(listed, query)
	if len(matches) > 50 {
		matches = matches[:50]
	}
	out := make([]remote.FileItem, 0, len(matches))
	for _, f := range matches {
		out = append(out, remote.FileItem{
			Path:  f,
			Risky: remote.IsRiskyPath(f),
		})
	}
	return out, nil
}

// allowedHomeDir returns the resolved user home directory; remote folder browsing and creation are strictly confined inside it.
func allowedHomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("home directory is unavailable")
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		return real, nil
	}
	return filepath.Clean(home), nil
}

func isWithinDir(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// isHidden reports whether a folder is hidden or in one that is: that is where programs keep keys and sign-ins.
func isHidden(home, dir string) bool {
	rel, err := filepath.Rel(home, dir)
	return err != nil || rel != "." && hasDotSegment(rel)
}

const (
	maxFolderEntries     = 120
	folderReadTimeout    = 4 * time.Second
	folderSymlinkTimeout = 1500 * time.Millisecond
)

var (
	errFolderTimeout    = errors.New("this folder took too long to read (your computer may be asking for folder permission or waiting on cloud storage)")
	errNoFolder         = errors.New("folder not found")
	errFolderOutside    = errors.New("only folders inside your home directory can be opened remotely")
	errFolderHidden     = errors.New("hidden folders can only be opened on your computer")
	errFolderNot        = errors.New("that path is not a folder")
	errFolderPermission = errors.New("permission denied reading that folder (check folder permissions on your computer)")
)

type folderBrowseOps struct {
	readTimeout    time.Duration
	symlinkTimeout time.Duration
	readDir        func(string) ([]os.DirEntry, error)
	evalSymlinks   func(string) (string, error)
	stat           func(string) (os.FileInfo, error)
}

func defaultFolderBrowseOps() folderBrowseOps {
	return folderBrowseOps{
		readTimeout:    folderReadTimeout,
		symlinkTimeout: folderSymlinkTimeout,
		readDir:        os.ReadDir,
		evalSymlinks:   filepath.EvalSymlinks,
		stat:           os.Stat,
	}
}

func runWithTimeout[T any](ctx context.Context, timeout time.Duration, fn func() (T, error)) (T, bool, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, false, err
	}
	type result struct {
		val T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		v, err := fn()
		ch <- result{val: v, err: err}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.val, false, res.err
	case <-ctx.Done():
		var zero T
		return zero, false, ctx.Err()
	case <-timer.C:
		var zero T
		return zero, true, errFolderTimeout
	}
}

func formatFolderReadErr(err error, fallback string) error {
	if errors.Is(err, errFolderTimeout) {
		return errFolderTimeout
	}
	if errors.Is(err, os.ErrPermission) {
		return errFolderPermission
	}
	return errors.New(fallback)
}

func (h remoteHost) defaultBrowseDir(ctx context.Context, home string) string {
	h.s.mu.Lock()
	ss := h.s.session
	h.s.mu.Unlock()
	if ss != nil {
		return filepath.Dir(ss.project.Folder)
	}
	if projects, perr := h.s.cfg.Store.Projects(ctx); perr == nil && len(projects) > 0 {
		return filepath.Dir(projects[0].Folder)
	}
	return home
}

func (h remoteHost) resolveBrowseDir(ctx context.Context, requested string) (home string, target string, err error) {
	home, err = allowedHomeDir()
	if err != nil {
		return "", "", err
	}
	dir := strings.TrimSpace(requested)
	if dir == "" {
		dir = h.defaultBrowseDir(ctx, home)
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(home, dir)
	}
	ops := defaultFolderBrowseOps()
	realDir, err := resolveBrowseTarget(ctx, home, dir, ops)
	if err != nil {
		return "", "", err
	}
	return home, realDir, nil
}

func resolveBrowseTarget(ctx context.Context, home, dir string, ops folderBrowseOps) (string, error) {
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(home, dir)
	}
	clean := filepath.Clean(dir)
	realDir, timedOut, err := runWithTimeout(ctx, ops.readTimeout, func() (string, error) {
		resolved, rerr := ops.evalSymlinks(clean)
		if rerr != nil {
			return "", rerr
		}
		if !isWithinDir(home, resolved) {
			return "", errFolderOutside
		}
		if isHidden(home, resolved) {
			return "", errFolderHidden
		}
		info, serr := ops.stat(resolved)
		if serr != nil {
			return "", serr
		}
		if !info.IsDir() {
			return "", errFolderNot
		}
		return resolved, nil
	})
	if timedOut {
		return "", errFolderTimeout
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", err
		}
		if errors.Is(err, os.ErrPermission) {
			return "", errFolderPermission
		}
		if errors.Is(err, errFolderOutside) || errors.Is(err, errFolderHidden) || errors.Is(err, errFolderNot) {
			return "", err
		}
		return "", errNoFolder
	}
	return realDir, nil
}

func listSingleFolder(ctx context.Context, home, dir string, ops folderBrowseOps) (remote.FolderListResponse, error) {
	current, err := resolveBrowseTarget(ctx, home, dir, ops)
	if err != nil {
		return remote.FolderListResponse{}, err
	}
	rawEntries, timedOut, err := runWithTimeout(ctx, ops.readTimeout, func() ([]os.DirEntry, error) {
		return ops.readDir(current)
	})
	if timedOut {
		return remote.FolderListResponse{}, errFolderTimeout
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return remote.FolderListResponse{}, err
		}
		return remote.FolderListResponse{}, formatFolderReadErr(err, "could not read that folder")
	}

	entries := make([]remote.FolderEntry, 0, len(rawEntries))
	var pending []string
	for _, de := range rawEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" || name == "Library" {
			continue
		}
		typ := de.Type()
		// Fast path: non-symlink directories from readdir need no extra stat/EvalSymlinks
		// (crucial on macOS so listing ~ never touches TCC-protected or cloud subfolders).
		if typ.IsDir() && typ&os.ModeSymlink == 0 {
			entries = append(entries, remote.FolderEntry{Name: name, Path: filepath.Join(current, name)})
			continue
		}
		// Skip regular files (ModeType == 0), FIFOs, sockets, and devices without touching the filesystem.
		// Go's os.ReadDir already resolves DT_UNKNOWN entries via lstat.
		if typ&os.ModeSymlink == 0 {
			continue
		}
		pending = append(pending, name)
	}

	// Pass 2: resolve symlinks and unknown-type entries under a bounded budget so a single
	// hung symlink or cloud placeholder never stalls the real folders already collected.
	if len(pending) > 0 && ops.symlinkTimeout > 0 {
		sctx, scancel := context.WithTimeout(ctx, ops.symlinkTimeout)
		defer scancel()
		type symRes struct {
			entry remote.FolderEntry
			ok    bool
		}
		ch := make(chan symRes, len(pending))
		go func() {
			defer close(ch)
			for _, name := range pending {
				if sctx.Err() != nil {
					return
				}
				full := filepath.Join(current, name)
				realFull, rerr := ops.evalSymlinks(full)
				if rerr != nil || !isWithinDir(home, realFull) || isHidden(home, realFull) {
					continue
				}
				info, serr := ops.stat(realFull)
				if serr != nil || !info.IsDir() {
					continue
				}
				select {
				case ch <- symRes{entry: remote.FolderEntry{Name: name, Path: realFull}, ok: true}:
				case <-sctx.Done():
					return
				}
			}
		}()
	loop:
		for {
			select {
			case res, ok := <-ch:
				if !ok {
					break loop
				}
				if res.ok {
					entries = append(entries, res.entry)
				}
			case <-sctx.Done():
				break loop
			}
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	if len(entries) > maxFolderEntries {
		entries = entries[:maxFolderEntries]
	}

	canGoUp := current != home
	parent := ""
	if canGoUp {
		p := filepath.Dir(current)
		if isWithinDir(home, p) {
			parent = p
		} else {
			canGoUp = false
		}
	}
	return remote.FolderListResponse{
		Current: current,
		Parent:  parent,
		CanGoUp: canGoUp,
		Entries: entries,
	}, nil
}

func listFoldersWithFallback(ctx context.Context, home, defaultDir, requested string, ops folderBrowseOps) (remote.FolderListResponse, error) {
	dir := strings.TrimSpace(requested)
	if dir != "" {
		return listSingleFolder(ctx, home, dir, ops)
	}
	first := strings.TrimSpace(defaultDir)
	if first == "" {
		first = home
	}
	res, err := listSingleFolder(ctx, home, first, ops)
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return res, err
	}
	if filepath.Clean(first) == filepath.Clean(home) {
		return remote.FolderListResponse{}, err
	}
	// If the default parent folder of the current project is missing, outside $HOME,
	// blocked by permissions, or times out, fall back to $HOME so browsing still works.
	return listSingleFolder(ctx, home, home, ops)
}

func (h remoteHost) ListFolders(ctx context.Context, dir string) (remote.FolderListResponse, error) {
	home, err := allowedHomeDir()
	if err != nil {
		return remote.FolderListResponse{}, err
	}
	defaultDir := ""
	if strings.TrimSpace(dir) == "" {
		defaultDir = h.defaultBrowseDir(ctx, home)
	}
	return listFoldersWithFallback(ctx, home, defaultDir, dir, defaultFolderBrowseOps())
}

func (h remoteHost) CreateProject(ctx context.Context, parent, name string) (remote.RemoteState, error) {
	home, base, err := h.resolveBrowseDir(ctx, parent)
	if err != nil {
		return remote.RemoteState{}, err
	}
	relBase, err := filepath.Rel(home, base)
	if err != nil {
		return remote.RemoteState{}, errors.New("invalid parent folder")
	}
	// Use os.OpenRoot on home so symlinks cannot escape outside the user's home directory.
	root, err := os.OpenRoot(home)
	if err != nil {
		return remote.RemoteState{}, errors.New("could not access home directory")
	}
	defer func() { _ = root.Close() }()
	relTarget := filepath.Join(relBase, name)
	if relBase == "." {
		relTarget = name
	}
	if err := root.Mkdir(relTarget, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return remote.RemoteState{}, errors.New("a folder with that name already exists")
		}
		return remote.RemoteState{}, errors.New("could not create folder")
	}
	full := filepath.Join(base, name)
	// Still pass sure=false so wide-folder checks remain desktop-only.
	if _, err := h.s.openProjectFolder(ctx, full, false); err != nil {
		return remote.RemoteState{}, err
	}
	h.s.remote.Notify("state", map[string]string{"reason": "project"})
	return h.State(ctx)
}

func (h remoteHost) Diffs(ctx context.Context, threadID string) ([]remote.RawDiff, error) {
	ss, err := h.currentSession()
	if err != nil {
		return nil, err
	}
	reviews, err := ss.threads.Review(ctx, threadID)
	if err != nil {
		return nil, err
	}
	out := make([]remote.RawDiff, 0, len(reviews))
	for _, r := range reviews {
		var b strings.Builder
		for _, hk := range r.Hunks {
			fmt.Fprintf(&b, "@@ -%d +%d @@\n", hk.OldLine, hk.NewLine)
			for _, ln := range hk.Lines {
				b.WriteString(ln.Op)
				b.WriteString(ln.Text)
				if !strings.HasSuffix(ln.Text, "\n") {
					b.WriteByte('\n')
				}
			}
		}
		out = append(out, remote.RawDiff{
			Path:    r.Path,
			Added:   r.Plus,
			Removed: r.Minus,
			Patch:   b.String(),
		})
	}
	return out, nil
}

func (h remoteHost) Screenshot(ctx context.Context) ([]byte, error) {
	ss, err := h.currentSession()
	if err != nil {
		return nil, remote.ErrNoWindow
	}
	sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var got seen
	err = h.s.askWindow(sctx, ss, "", "remote", "window_picture", onPage{}, &got, nil)
	if err != nil {
		if errors.Is(err, noWindow) {
			return nil, remote.ErrNoWindow
		}
		return nil, err
	}
	if len(got.PNG) == 0 {
		return nil, remote.ErrNoWindow
	}
	return got.PNG, nil
}
