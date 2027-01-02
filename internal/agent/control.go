package agent

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// How much an agent may do with weft's tools without a question.
const (
	AskAlways = "ask"
	AskRisky  = "risky"
	Full      = "full"
)

// Control tells the agents about weft's tools.
type Control struct {
	Address string   // where they are, for agents that can use HTTP
	Program []string // passes standard input on to that address, for the others
	// Known says what weft calls a tool, and whether it can change files of the project. "" for no tool of weft.
	Known func(tool string) (label string, changes bool)
	Takes func(tool, name string) bool // whether it has an input of that name
}

// servers is what a new session is given. m.mu is not held.
func (m *Manager) servers(t *thread, p *process) []acp.McpServer {
	c := m.Control
	if c == nil {
		return []acp.McpServer{}
	}
	m.mu.Lock()
	key := t.key
	t.mcpOffered = true
	m.mu.Unlock()
	if p.init.AgentCapabilities.McpCapabilities.Http {
		return []acp.McpServer{{Http: &acp.McpServerHttpInline{Type: "http", Name: "weft", Url: c.Address,
			Headers: []acp.HttpHeader{{Name: "Authorization", Value: "Bearer " + key}}}}}
	}
	return []acp.McpServer{{Stdio: &acp.McpServerStdio{Name: "weft", Command: c.Program[0], Args: c.Program[1:],
		Env: []acp.EnvVariable{{Name: "WEFT_TOOLS", Value: c.Address}, {Name: "WEFT_TOOLS_KEY", Value: key}}}}}
}

// weftTool finds out whether a tool call is one of weft's own tools. Agents put the names together in their own ways:
// mcp__weft__git_push, weft.git_push, git_push (weft MCP Server). Anything else is not taken for one.
func (m *Manager) weftTool(title, kind string) (name, label string, changes bool) {
	if m.Control == nil || slices.Contains([]string{"execute", "edit", "delete", "move"}, kind) || len(title) > 80 {
		return "", "", false
	}
	s := strings.ToLower(strings.TrimSpace(title))
	if rest, ok := strings.CutSuffix(s, " (weft mcp server)"); ok {
		name = rest
	} else {
		s = strings.TrimPrefix(s, "mcp__")
		rest, ok := strings.CutPrefix(s, "weft")
		name = strings.TrimLeft(rest, "_./:- ")
		if !ok || name == rest {
			return "", "", false
		}
	}
	if label, changes = m.Control.Known(name); label == "" {
		return "", "", false
	}
	return name, label, changes
}

// Hand is a thread whose agent uses weft's tools.
type Hand struct {
	m *Manager
	t *thread
}

// Hand finds the thread that a key belongs to.
func (m *Manager) Hand(key string) *Hand {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *Hand
	for _, t := range m.threads {
		if t.key != "" && subtle.ConstantTimeCompare([]byte(t.key), []byte(key)) == 1 && !m.closed {
			found = &Hand{m, t}
		}
	}
	return found
}

// Thread is the id of the thread, and the name of its agent.
func (h *Hand) Thread() (id, name string) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	name = h.t.head.Agent
	if a, err := h.m.Agents.Get(name); err == nil {
		name = a.Name
	}
	return h.t.head.ID, name
}

// Agent is the id of the agent.
func (h *Hand) Agent() string { return h.t.head.Agent }

// Access says how much the thread may do.
func (h *Hand) Access() string {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.t.head.Access
}

// SetFocus updates the thread's live phase/focus display line.
func (h *Hand) SetFocus(text string) string {
	text = middleOut(Plain(strings.TrimSpace(text)), 120)
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	if h.t.head.Focus != text {
		h.t.head.Focus = text
		h.m.headChanged(h.t)
	}
	return text
}

// Work ends when the person stops the agent, or when its turn is over. Between turns an agent does nothing in weft.
func (h *Hand) Work() (context.Context, error) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	if !h.t.inTurn || h.t.stopping || h.t.doing == nil {
		return nil, Refused("The person has not asked for anything now, so weft does nothing.")
	}
	return h.t.doing, nil
}

// manyUses is when the person hears that an agent uses weft a lot.
const manyUses = 100

// Connected records that the thread's agent reached weft's MCP server/bridge.
func (h *Hand) Connected() {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	if !h.t.mcpConnected {
		h.t.mcpConnected = true
		h.m.syncToolReach(h.t)
	}
}

// syncToolReach updates t.head.ToolReach to reflect MCP connectivity, clearing any stale hint once reached.
// m.mu is held.
func (m *Manager) syncToolReach(t *thread) {
	tr := ToolReach{
		Offered:   t.mcpOffered,
		Connected: t.mcpConnected,
		Calls:     t.mcpCalls,
	}
	if t.head.ToolReach == nil || *t.head.ToolReach != tr {
		t.head.ToolReach = &tr
		m.headChanged(t)
	}
}

// Count counts the uses in a turn. An agent can go round in circles, and that costs its plan.
func (h *Hand) Count() {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.t.mcpCalls++
	h.t.mcpConnected = true
	if h.t.head.ToolReach == nil || !h.t.head.ToolReach.Connected || h.t.head.ToolReach.Hint {
		h.m.syncToolReach(h.t)
	} else {
		h.t.head.ToolReach.Calls = h.t.mcpCalls
	}
	if h.t.uses++; h.t.uses%manyUses == 0 && h.t.inTurn {
		h.t.head.Uses = h.t.uses
		h.m.headChanged(h.t)
		h.m.note(h.t, fmt.Sprintf("The agent used weft %d times for this request. If it goes round in circles, stop it.", h.t.uses))
	}
}

// Wish is what an agent wants to do with a tool.
type Wish struct {
	Tool   string
	Words  string // exactly what will happen
	Looks  bool   // it changes nothing
	Risky  bool
	Each   bool            // the person is asked each time, with full access too
	Rule   string          // what "always" would remember; "" if it is asked each time
	Always string          // the same in words
	Diffs  []Diff          // what a file would be like
	Design string          // the design file that it gives the person
	Input  json.RawMessage // what the agent gave the tool: it tells uses of one tool at the same time apart
	// A command, its folder in the project, and what else belongs to it.
	Command, Dir, More string
}

// May shows what the agent does in its thread, and asks the person if that is needed.
func (h *Hand) May(ctx context.Context, w Wish) error {
	m, t := h.m, h.t
	m.mu.Lock()
	ask := !w.Looks && (w.Each || t.head.Access == AskAlways || w.Risky && t.head.Access != Full)
	if ask && !w.Each && w.Rule != "" && m.allowed(w.Rule) {
		ask = false
	}
	e := h.entry(w.Tool, w.Input)
	if e == nil && ask { // the agent tells its thread on another line, which can be a little later
		m.mu.Unlock()
		select {
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
		}
		m.mu.Lock()
		e = h.entry(w.Tool, w.Input)
	}
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return Refused("The person stopped this.")
	}
	own := false
	if e == nil {
		if !ask {
			t.early = append(t.early, early{w.Tool, Plain(w.Words), Plain(w.Design), w.Input, time.Now()}) // the agent tells its thread in a moment
			return nil
		}
		own = true
		e = t.add(&Entry{Type: "tool", Tool: &Tool{ID: "weft:" + rand.Text(), Kind: "other", Status: "in_progress"}})
	}
	e.Tool.Words, e.Tool.Weft, e.Tool.Design = Plain(w.Words), w.Tool, Plain(w.Design)
	if !ask {
		m.entryChanged(t, e)
		return nil
	}
	e.Tool.Command, e.Tool.Dir, e.Tool.More = Plain(w.Command), Plain(w.Dir), Plain(w.More)
	if own && w.Command != "" {
		e.Tool.Kind = "execute"
	}
	e.Tool.Diffs = w.Diffs // else the words say it, and nothing stands in front of them
	e.Tool.Choices = []Choice{{ID: "yes", Name: "Allow", Kind: "allow_once"}}
	if w.Rule != "" {
		e.Tool.Always = Plain(w.Always)
		e.Tool.Choices = append(e.Tool.Choices, Choice{ID: alwaysID, Name: "Always allow", Kind: "allow_always"})
	}
	e.Tool.Choices = append(e.Tool.Choices, Choice{ID: "no", Name: "Reject", Kind: "reject_once"})
	id, instead := m.askPerson(ctx, t, e)
	if own && e.Tool.Status == "in_progress" {
		e.Tool.Status = "completed"
		if id == "" {
			e.Tool.Status = "stopped"
		}
		m.entryChanged(t, e)
	}
	switch id {
	case "yes":
		return nil
	case alwaysID:
		if err := m.Store.Allow(context.WithoutCancel(ctx), m.Project, w.Rule); err != nil {
			t.head.Problem = "weft could not remember that: " + err.Error()
		}
		return nil
	case "no":
		if r := instead; r != nil && len(r.Images) == 0 && len(r.Files) == 0 && len(r.Marks) == 0 && r.About == nil {
			m.note(t, "You said: "+r.Text)
			return Refused("The person said no to this. They said: " + r.Text)
		} else if r != nil {
			t.wait(*r, true)
			m.headChanged(t)
			m.save(t)
			return Refused("The person said no to this. What they want instead comes as their next message, so end your turn now.")
		}
		return Refused("The person said no to this. Do not try to do it in another way. Ask them what they want instead.")
	}
	return Refused("The person stopped this.")
}

// AskQuestion shows an interactive multiple-choice question card to the person and waits for their answer.
func (h *Hand) AskQuestion(ctx context.Context, q Question) (string, error) {
	m, t := h.m, h.t
	m.mu.Lock()
	e := h.entry("ask_question", nil)
	if e == nil {
		m.mu.Unlock()
		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
		}
		m.mu.Lock()
		e = h.entry("ask_question", nil)
	}
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return "", Refused("The person stopped this.")
	}
	own := false
	if e == nil {
		own = true
		e = t.add(&Entry{Type: "tool", Tool: &Tool{ID: "weft:" + rand.Text(), Kind: "other", Status: "in_progress"}})
	}
	q.Text = Plain(q.Text)
	for i := range q.Options {
		q.Options[i] = Plain(q.Options[i])
	}
	e.Tool.Words, e.Tool.Weft = "Question for you", "ask_question"
	e.Tool.Question = &q
	choices := make([]Choice, 0, len(q.Options)+1)
	for i, opt := range q.Options {
		choices = append(choices, Choice{ID: fmt.Sprintf("opt:%d", i), Name: opt, Kind: "question_option"})
	}
	choices = append(choices, Choice{ID: "custom", Name: "Other", Kind: "question_custom"})
	e.Tool.Choices = choices
	id, instead := m.askPerson(ctx, t, e)
	answer := ""
	switch {
	case id == "":
		if own && e.Tool.Status == "in_progress" {
			e.Tool.Status = "stopped"
			m.entryChanged(t, e)
		}
		return "", Refused("The person stopped this.")
	case instead != nil && (len(instead.Images) > 0 || len(instead.Files) > 0 || len(instead.Marks) > 0 || instead.About != nil):
		t.wait(*instead, true)
		m.headChanged(t)
		m.save(t)
		if own && e.Tool.Status == "in_progress" {
			e.Tool.Status = "completed"
			m.entryChanged(t, e)
		}
		return "", Refused("The person sent a reply with attachments instead of picking an option. It comes as their next message, so end your turn now.")
	case instead != nil && strings.TrimSpace(instead.Text) != "":
		answer = strings.TrimSpace(instead.Text)
	case strings.HasPrefix(id, "opt:"):
		var idx int
		if _, err := fmt.Sscanf(id, "opt:%d", &idx); err != nil || idx < 0 || idx >= len(q.Options) {
			if own && e.Tool.Status == "in_progress" {
				e.Tool.Status = "stopped"
				m.entryChanged(t, e)
			}
			return "", Refused("That option does not exist.")
		}
		answer = q.Options[idx]
	case id == "custom":
		if own && e.Tool.Status == "in_progress" {
			e.Tool.Status = "completed"
			m.entryChanged(t, e)
		}
		return "", Refused("No answer was given.")
	default:
		answer = id
	}
	e.Tool.Question.Answer = answer
	if own && e.Tool.Status == "in_progress" {
		e.Tool.Status = "completed"
	}
	m.entryChanged(t, e)
	return answer, nil
}

// early is a use of weft's tool that the agent has not told its thread about yet.
type early struct {
	tool, words, design string
	input               json.RawMessage
	at                  time.Time
}

// said takes the words of a use that came before the agent told about it, if there is one from just now: the one with the same
// input, or else the first. m.mu is held.
func (t *thread) said(tool string, input json.RawMessage) (words, design string) {
	t.early = slices.DeleteFunc(t.early, func(x early) bool { return time.Since(x.at) >= 5*time.Second })
	i := slices.IndexFunc(t.early, func(x early) bool { return x.tool == tool && sameInput(x.input, input) })
	if i < 0 {
		i = slices.IndexFunc(t.early, func(x early) bool { return x.tool == tool })
	}
	if i < 0 {
		return "", ""
	}
	x := t.early[i]
	t.early = slices.Delete(t.early, i, i+1)
	return x.words, x.design
}

// sameInput says whether an agent gave a tool the same twice. What it has not told yet is not the same as anything.
func sameInput(a, b json.RawMessage) bool {
	var x, y map[string]any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && len(x) > 0 && reflect.DeepEqual(x, y)
}

// entry is the running call of a tool in the thread, if the agent told about it. Of several at once it is the one with this input,
// or else the first that has not begun. Without an input it can be the last, too. m.mu is held.
func (h *Hand) entry(tool string, input json.RawMessage) *Entry {
	var same, next, last *Entry
	for _, e := range slices.Backward(h.t.entries) {
		if e.Type == "user" && !e.Midway {
			break
		}
		x := e.Tool
		if x == nil || x.weft != tool || len(x.Choices) > 0 || x.Status != "pending" && x.Status != "in_progress" {
			continue
		}
		if last == nil {
			last = e
		}
		if sameInput(x.Input, input) && (same == nil || x.Weft == "") {
			same = e
		}
		if x.Weft == "" {
			next = e
		}
	}
	if len(input) > 0 { // the last one has its words: this use is another, which the agent tells of in a moment
		last = nil
	}
	return cmp.Or(same, next, last)
}

// Stopped says that the person stopped a tool that runs. The agent only hears an error, and would call it a failure.
func (h *Hand) Stopped(tool string, input json.RawMessage) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	e := h.entry(tool, input)
	if e == nil { // the agent did not tell what it gave the tool
		e = h.entry(tool, nil)
	}
	if e != nil {
		e.Tool.stopped = true
	}
}

// Waits says that a tool that runs waits for the person in weft's window, or no longer does. Their phone can't see it otherwise.
func (h *Hand) Waits(tool string, input json.RawMessage, on bool) {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	e := h.entry(tool, input)
	if e == nil {
		e = h.entry(tool, nil)
	}
	if e != nil && e.Tool.Waits != on {
		e.Tool.Waits = on
		h.m.entryChanged(h.t, e)
	}
}

// ToolRule is what "always" remembers for a tool of weft. what narrows it, "" for every use.
func ToolRule(tool, what string) string {
	b, _ := json.Marshal(Rule{Kind: "weft:" + tool, Command: what})
	return string(b)
}

// SetAccess is the person's choice of how much the agent may do with weft.
func (m *Manager) SetAccess(ctx context.Context, id, access string) error {
	if access != AskAlways && access != AskRisky && access != Full {
		return Refused("weft does not know that choice.")
	}
	if err := m.ready(ctx, id); err != nil {
		return err
	}
	m.mu.Lock()
	t, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	was := map[*thread]string{t: t.head.Access}
	t.head.Access = access
	changed := []*thread{t}
	for _, x := range m.helpers(t) { // none may do more than the one that started it
		if m.load(x) == nil && rank(x.head.Access) > rank(access) {
			was[x] = x.head.Access
			x.head.Access = access
			changed = append(changed, x)
		}
	}
	for _, x := range changed {
		m.headChanged(x)
		m.save(x)
	}
	m.mu.Unlock()
	if access != AskAlways {
		m.free(ctx, t)
		return nil
	}
	var held []*thread
	for _, x := range changed {
		if herr := m.hold(x); herr != nil { // weft must not say that it asks always then
			err = herr
			break
		}
		held = append(held, x)
	}
	if err != nil {
		m.mu.Lock()
		for _, x := range changed {
			x.head.Access = was[x]
			m.headChanged(x)
			m.save(x)
		}
		m.mu.Unlock()
		for _, x := range held {
			if was[x] != AskAlways {
				m.free(ctx, x)
			}
		}
	}
	return err
}
