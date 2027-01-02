package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"

	"github.com/rocketonthemoon/weft/internal/term"
)

const maxShown = 64 << 10 // of a command's output in the thread

func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	m, t, u := c.m, c.t, n.Update
	var diffs []Diff
	var seen []Image
	if u.ToolCall != nil {
		diffs, seen = m.diffs(t, u.ToolCall.Content), pictures(u.ToolCall.Content)
	} else if u.ToolCallUpdate != nil {
		v, _ := u.ToolCallUpdate.Content.Value()
		diffs, seen = m.diffs(t, v), pictures(v)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	of := "" // the subagent that this is from
	if t.subs[string(n.SessionId)] != nil {
		of = string(n.SessionId)
	}
	switch {
	case of != "": // its settings are not those of the thread
	case u.AvailableCommandsUpdate != nil:
		t.head.Commands = []Command{}
		for _, x := range u.AvailableCommandsUpdate.AvailableCommands {
			cmd := Command{Name: x.Name, About: x.Description}
			if x.Input != nil && x.Input.Unstructured != nil {
				cmd.Hint = x.Input.Unstructured.Hint
			}
			t.head.Commands = append(t.head.Commands, cmd)
		}
		m.headChanged(t)
	case u.CurrentModeUpdate != nil:
		for i := range t.head.Options {
			if o := &t.head.Options[i]; o.Category == "mode" {
				o.Value = string(u.CurrentModeUpdate.CurrentModeId)
			}
		}
		m.heldBack(t)
		m.headChanged(t)
	case u.ConfigOptionUpdate != nil:
		t.setOptions(options(nil, u.ConfigOptionUpdate.ConfigOptions))
		m.heldBack(t)
		m.headChanged(t)
	case u.SessionInfoUpdate != nil:
		if s, ok := u.SessionInfoUpdate.Title.Value(); ok && !t.titleLocked && !isInternalTitle(s) {
			if title := short(s); title != "" {
				t.head.Title = title
				m.headChanged(t)
			}
		}
	case u.UsageUpdate != nil:
		t.head.Used, t.head.Size = u.UsageUpdate.Used, u.UsageUpdate.Size
		if u.UsageUpdate.Cost != nil { // agents tell what it cost once they are done
			t.tells = true
			t.heardFrom(true)
		}
		m.headChanged(t)
	}
	if t.replay { // the agent tells an old thread again; weft has its own copy
		return nil
	}
	if of == "" {
		if (!t.inTurn || t.stopping) && time.Now().Before(t.hush) && (u.AgentMessageChunk != nil || u.AgentThoughtChunk != nil || u.ToolCall != nil) {
			// It would go on by itself, because its subagents were stopped. The person stopped it too.
			if p := t.proc; p != nil && time.Since(t.hushed) > time.Second {
				t.hushed = time.Now()
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = p.conn.Cancel(ctx, acp.CancelNotification{SessionId: n.SessionId})
				}()
			}
			return nil
		}
		defer m.hand(t)
		if u.AgentMessageChunk != nil || u.AgentThoughtChunk != nil || u.ToolCall != nil {
			if !t.open || u.ToolCall != nil || !t.saying(u) { // not within a sentence
				m.tellOver(t)
			}
			if t.timely() { // a timer that it set itself, such as for a reminder
				t.backAt = time.Now().Add(-time.Millisecond)
			}
			if t.heardFrom(false); !t.inTurn && time.Since(t.backAt) < 2*time.Minute { // it took longer to begin
				m.goesOn(t, ending{words: "The agent goes on by itself"})
			}
		}
	}
	switch {
	case u.SubagentUpdate != nil:
		m.subagent(t, of, u.SubagentUpdate)
	case u.SessionMessage != nil:
		if of != "" {
			m.letter(t, of, u.SessionMessage)
		}
	case u.AgentMessageChunk != nil:
		if of == "" {
			m.hears(t, chunkOf(u.AgentMessageChunk.MessageId), false)
		}
		m.say(t, of, "text", chunkOf(u.AgentMessageChunk.MessageId), u.AgentMessageChunk.Content)
	case u.AgentThoughtChunk != nil:
		if of == "" {
			m.hears(t, "", false)
		}
		m.say(t, of, "thought", "", u.AgentThoughtChunk.Content)
	case u.ToolCall != nil:
		x := u.ToolCall
		if of == "" {
			m.hears(t, "", true)
		}
		e := t.tool(of, string(x.ToolCallId))
		set := acp.ToolCallUpdate{ToolCallId: x.ToolCallId, Title: acp.PatchSet(x.Title)}
		if x.Kind != "" {
			set.Kind = acp.PatchSet(x.Kind)
		}
		if x.Status != "" {
			set.Status = acp.PatchSet(x.Status)
		}
		if x.Content != nil {
			set.Content = acp.PatchSet(x.Content)
		}
		if x.Locations != nil {
			set.Locations = acp.PatchSet(x.Locations)
		}
		if x.RawInput != nil {
			set.RawInput = acp.PatchSet(x.RawInput)
		}
		m.patch(t, e, set, diffs)
		m.looked(t, e, seen)
		m.entryChanged(t, e)
	case u.ToolCallUpdate != nil:
		x := u.ToolCallUpdate
		meta, _ := x.Meta.Value()
		e := t.behind(of, string(x.ToolCallId))
		if e != nil && e.Tool.Status == "completed" { // it goes on after its turn
			if m.prints(t, e, meta) {
				m.goesOn(t, ending{e.Tool.ended(), e.ID})
				m.save(t)
			}
			return nil
		}
		e = t.tool(of, string(x.ToolCallId))
		m.prints(t, e, meta)
		m.patch(t, e, acp.ToolCallUpdate{ToolCallId: x.ToolCallId, Title: x.Title, Kind: x.Kind, Status: x.Status, Content: x.Content, Locations: x.Locations, RawInput: x.RawInput}, diffs)
		m.looked(t, e, seen)
		m.entryChanged(t, e)
	case u.CompactionUpdate != nil:
		x := u.CompactionUpdate
		e := m.compacts(t, of, string(x.CompactionId))
		if s, ok := x.Summary.Value(); ok {
			e.Text = ""
			for _, b := range s {
				e.keeps(b)
			}
		}
		why, _ := x.Error.Value()
		e.Compact.Error = short(Plain(why))
		switch x.Status {
		case acp.CompactionStatusInProgress:
			e.Compact.Is = "running"
		case acp.CompactionStatusCompleted:
			e.Compact.Is = "done"
		case acp.CompactionStatusFailed:
			e.Compact.Is = "failed"
		default:
			e.Compact.Is = "stopped"
		}
		if e.Compact.Is != "running" && e.Ended == 0 {
			e.Ended = time.Now().UnixMilli()
		}
		m.entryChanged(t, e)
	case u.CompactionSummaryChunk != nil:
		x := u.CompactionSummaryChunk
		e := m.compacts(t, of, string(x.CompactionId))
		e.keeps(x.Content)
		m.entryChanged(t, e)
	case u.Plan != nil:
		e := t.last(of, "plan")
		if e == nil {
			e = t.add(&Entry{Type: "plan", Of: of})
		}
		e.Plan = nil
		for _, p := range u.Plan.Entries {
			e.Plan = append(e.Plan, PlanItem{Text: p.Content, Status: string(p.Status)})
		}
		m.entryChanged(t, e)
	}
	return nil
}

// compacts finds or begins what shows that the agent sums up the talk. The caller holds m.mu.
func (m *Manager) compacts(t *thread, of, id string) *Entry {
	for _, e := range slices.Backward(t.entries) {
		if e.Of == of && e.Compact != nil && e.Compact.id == id {
			return e
		}
	}
	e := &Entry{Type: "compact", Of: of, Began: time.Now().UnixMilli(), Compact: &Compact{id: id, Is: "running"}}
	if of == "" {
		m.hears(t, "", true)
		e.Compact.From = t.head.Used
	}
	return t.add(e)
}

// keeps adds to what the agent keeps of the talk.
func (e *Entry) keeps(b acp.ContentBlock) {
	if b.Text != nil && len(e.Text)+len(b.Text.Text) <= mostSaid {
		e.Text += b.Text.Text
	}
}

const (
	mostSaid = 2 << 20 // of one answer
	tooLong  = "\n\n(This answer is longer than weft can show. The rest is left out.)"
)

var tooLongBytes = []byte(tooLong)

func (m *Manager) say(t *thread, of, kind, message string, b acp.ContentBlock) {
	text := ""
	var img *Image
	switch {
	case b.Text != nil:
		text = b.Text.Text
	case b.Image != nil:
		img = &Image{Data: b.Image.Data, Mime: b.Image.MimeType}
	case b.ResourceLink != nil:
		text = "[" + b.ResourceLink.Name + "](" + b.ResourceLink.Uri + ")"
	default:
		return
	}
	var e *Entry
	for _, x := range slices.Backward(t.entries) { // others can work at the same time
		if x.Of == of && x.Sub == nil {
			if x.Type == kind && !x.another(message) && (of != "" || t.inTurn || t.answered.IsZero() || time.Since(t.answered) < lateWords) { // else it is no part of what it said then
				e = x
			}
			break
		}
	}
	if e == nil {
		if text == "" && img == nil {
			return
		}
		e = t.add(&Entry{Type: kind, Of: of})
	}
	if message != "" {
		e.message = message
	}
	if text != "" {
		if len(e.textBuf) == 0 && e.Text != "" {
			e.textBuf = append(e.textBuf, e.Text...)
			e.Text = ""
		}
		if len(e.textBuf)+len(text) > mostSaid {
			if bytes.HasSuffix(e.textBuf, tooLongBytes) {
				return
			}
			text = tooLong
		}
		e.textBuf = append(e.textBuf, text...)
	}
	e.Ended = now()
	if img != nil {
		e.Images = append(e.Images, *img)
		m.entryChanged(t, e)
		return
	}
	m.changed(t, e)
}

// news is what the interface does not have yet of an entry: of a text that only grew, the new end.
func (e *Entry) news() ([]byte, error) {
	from, at := e.shown, e.shownAt
	if e.Type != "text" && e.Type != "thought" {
		return json.Marshal(e)
	}
	if len(e.textBuf) > 0 {
		for i := from; i < len(e.textBuf); { // places are counted as the interface counts them
			r, size := utf8.DecodeRune(e.textBuf[i:])
			i += size
			if e.shownAt++; r > 0xffff {
				e.shownAt++
			}
		}
		if e.shown = len(e.textBuf); from == 0 {
			e.shownAt -= at
			return json.Marshal(e)
		}
		return json.Marshal(struct {
			ID   int    `json:"id"`
			V    int64  `json:"v"`
			At   int    `json:"at"`
			More string `json:"more"`
			End  int64  `json:"ended"`
		}{e.ID, int64(e.V), at, string(e.textBuf[from:]), e.Ended})
	}
	for _, r := range e.Text[from:] { // places are counted as the interface counts them
		if e.shownAt++; r > 0xffff {
			e.shownAt++
		}
	}
	if e.shown = len(e.Text); from == 0 {
		e.shownAt -= at
		return json.Marshal(e)
	}
	return json.Marshal(struct {
		ID   int    `json:"id"`
		V    int64  `json:"v"`
		At   int    `json:"at"`
		More string `json:"more"`
		End  int64  `json:"ended"`
	}{e.ID, int64(e.V), at, e.Text[from:], e.Ended})
}

// diffs compares what a tool call changes. Large files take a second, so m.mu is not held.
func (m *Manager) diffs(t *thread, content []acp.ToolCallContent) (list []Diff) {
	for _, c := range content {
		if c.Diff != nil {
			list = append(list, Compare(m.nameFor(t, c.Diff.Path), deref(c.Diff.OldText), c.Diff.NewText))
		}
	}
	return list
}

// patch puts what the agent said about a tool call into its entry. diffs are those of its content.
func (m *Manager) patch(t *thread, e *Entry, u acp.ToolCallUpdate, diffs []Diff) {
	x := e.Tool
	if len(x.Choices) > 0 { // what the person reads stays until they answered
		was := *x
		defer func() {
			x.Title, x.Kind, x.Words, x.weft, x.Files, x.Diffs, x.Output, x.Input = was.Title, was.Kind, was.Words, was.weft, was.Files, was.Diffs, was.Output, was.Input
			x.Why, x.Outside, x.guess, x.Question, x.QuestionFallback, x.Elicitation = was.Why, was.Outside, was.guess, was.Question, was.QuestionFallback, was.Elicitation
			x.Command, x.Dir, x.More, x.About = was.Command, was.Dir, was.More, was.About
		}()
	}
	if v, ok := u.Title.Value(); ok && (x.guess == "" || Plain(v) != x.guess) {
		x.Title, x.guess = Plain(v), ""
	}
	if v, ok := u.Kind.Value(); ok && (x.guess == "" || v != "other") {
		x.Kind = string(v)
	}
	changes := true
	if x.guess != "" { // an update of a step that is described from its input
	} else if name, label, writes := m.weftTool(x.Title, x.Kind); name != "" {
		changes = writes
		if x.weft = name; x.Words == "" {
			x.Words = label
			input, _ := u.RawInput.Value()
			if words, design := t.said(name, input); words != "" {
				x.Words, x.Weft, x.Design = words, name, design
			}
		}
	} else {
		x.weft, x.Words = "", ""
	}
	if v, ok := u.RawInput.Value(); ok {
		x.Why, x.Outside = reason(v)
		m.bare(x, v)
		x.Input = inputOf(v)
		if d, ok := asksFor(u); ok && x.weft == "" {
			x.Command, x.Dir, x.More = Plain(d.words), Plain(m.folderForLocked(t, d.dir)), Plain(d.more)
			x.About = about(v)
		}
	}
	if x.Command != "" || slices.Contains([]string{"edit", "delete", "move"}, x.Kind) {
		x.Input = nil // the command or the change says it
	}
	if x.Kind == "execute" && x.Command != "" && bareKinds[strings.ToLower(x.Title)] == "execute" {
		x.Title = x.Command
	}
	if v, ok := u.Status.Value(); ok && v != "pending" && v != "in_progress" && slices.Contains([]string{"pending", "in_progress", "rejected"}, x.Status) && e.Of == "" {
		t.stepped(x)
	}
	if v, ok := u.Status.Value(); ok && x.Status != "rejected" {
		if x.Status = string(v); x.Status == "failed" && (x.stopped || t.stopping) {
			x.Status = "stopped"
		}
		if x.weft == "" && x.Status == "failed" && isQuestionTool(x.Title) {
			x.QuestionFallback = true
		}
		if e.Ended = 0; x.Status != "pending" && x.Status != "in_progress" {
			e.Ended = now()
		}
		if x.Back == backRuns {
			e.Ended = 0
		}
	}
	if v, ok := u.Locations.Value(); ok {
		x.Files = nil
		for _, l := range v {
			p := Place{Path: m.nameForLocked(t, l.Path)}
			if l.Line != nil {
				p.Line = *l.Line
			}
			x.Files = append(x.Files, p)
		}
	}
	if x.weft == "" && x.Title == "SendUserFile" { // Claude hands over files: the person opens them here
		var in struct {
			Files []string `json:"files"`
		}
		if json.Unmarshal(x.Input, &in) == nil && len(in.Files) > 0 {
			x.Files = nil
			for _, f := range in.Files {
				x.Files = append(x.Files, Place{Path: m.nameForLocked(t, f)})
			}
		}
	}
	if v, ok := u.Content.Value(); ok {
		x.Diffs, x.Output = diffs, ""
		for _, c := range v {
			switch {
			case c.Terminal != nil:
				x.Terminal = string(c.Terminal.TerminalId)
			case c.Content != nil && c.Content.Content.Text != nil:
				x.Output += c.Content.Content.Text.Text
			}
		}
		if x.Kind == "switch_mode" && len(x.Output) > maxShown { // a plan is read from its start
			x.Output = strings.ToValidUTF8(x.Output[:maxShown], "") + "\n\n…"
		} else {
			x.Output = end(term.Plain([]byte(x.Output)))
		}
	}
	if of := t.terminals[x.Terminal]; of != nil {
		x.Output = of.shown()
	}
	for _, d := range x.Diffs {
		m.touch(t, false, d.Path)
	}
	if !changes {
		return
	}
	kind := x.Kind
	if x.guess != "" { // weft only takes it for that, so it counts as something that can change every file
		kind = "other"
	}
	switch kind {
	case "edit", "delete", "move":
		for _, f := range x.Files {
			m.touch(t, false, f.Path)
		}
		m.touch(t, len(x.Files) == 0 && len(x.Diffs) == 0)
	case "execute", "other":
		m.touch(t, true)
	}
	if x.Status == "completed" && kind != "read" && kind != "search" && kind != "think" && kind != "fetch" {
		m.lookSoon(t)
	}
}

func isQuestionTool(title string) bool {
	s := strings.ToLower(strings.TrimSpace(title))
	for _, k := range []string{"ask_question", "askuserquestion", "ask_user_question", "ask_user"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// inputOf is what a tool got, if it is small enough to be read.
func inputOf(raw json.RawMessage) json.RawMessage {
	var in map[string]any
	if len(raw) > 8<<10 || json.Unmarshal(raw, &in) != nil || len(in) == 0 {
		return nil
	}
	return raw
}

func end(s string) string {
	if len(s) <= maxShown {
		return s
	}
	s = s[len(s)-maxShown:]
	if _, rest, ok := strings.Cut(s, "\n"); ok {
		s = rest
	}
	return "…\n" + strings.ToValidUTF8(s, "")
}

// terminalChanged notes that a command printed something. It can come very often, so the thread gets it later.
func (m *Manager) terminalChanged(t *thread, id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.terminals[id] == nil {
		return
	}
	if m.printed[t] == nil {
		m.printed[t] = map[string]bool{}
	}
	m.printed[t][id] = true
	m.soon()
}

// printOut puts what commands printed since the last time into the thread. m.mu is held.
func (m *Manager) printOut(t *thread) {
	for id := range m.printed[t] {
		x := t.terminals[id]
		if x == nil {
			continue
		}
		for _, e := range slices.Backward(t.entries) {
			if e.Tool != nil && e.Tool.Terminal == id {
				e.Tool.Output = x.shown()
				m.entryChanged(t, e)
				break
			}
		}
	}
	delete(m.printed, t)
}

func (t *thread) add(e *Entry) *Entry {
	t.lastID++
	e.ID, e.Began = t.lastID, now()
	t.entries = append(t.entries, e)
	return e
}

// last returns the last entry of a type since the last request.
func (t *thread) last(of, kind string) *Entry {
	for _, e := range slices.Backward(t.entries) {
		if e.Type == kind && e.Of == of {
			return e
		}
		if e.Type == "user" && !e.Midway {
			return nil
		}
	}
	return nil
}

// behind is a command in the background that runs.
func (t *thread) behind(of, id string) *Entry {
	for _, e := range slices.Backward(t.entries) {
		if e.Of == of && e.Tool != nil && e.Tool.ID == id && e.Tool.Back == backRuns {
			return e
		}
	}
	return nil
}

// ended says how something behind the talk ended.
func (x *Tool) ended() string {
	name := short(cmp.Or(x.About, strings.SplitN(x.Title, "\n", 2)[0]))
	switch {
	case x.Back == backFailed || x.Back == "" && x.Status == "failed":
		return "Failed: " + name
	case x.Back == backStopped || x.Back == "" && x.Status == "stopped":
		return "Stopped: " + name
	}
	return "Finished: " + name
}

func (t *thread) tool(of, id string) *Entry {
	for _, e := range slices.Backward(t.entries) {
		if e.Of == of && e.Tool != nil && e.Tool.ID == id {
			return e
		}
		if of == "" && e.Type == "user" && !e.Midway {
			break
		}
	}
	return t.add(&Entry{Type: "tool", Of: of, Tool: &Tool{ID: id, Kind: "other", Status: "pending"}})
}

// setOptions keeps a mode that came the old way when the agent sends its other options.
func (t *thread) setOptions(list []Option) {
	if !slices.ContainsFunc(list, func(o Option) bool { return o.Category == "mode" }) {
		for _, o := range t.head.Options {
			if o.mode {
				list = append([]Option{o}, list...)
			}
		}
	}
	t.head.Options = list
}

func isInternalTitle(s string) bool {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[You are running inside weft") ||
		strings.HasPrefix(s, "[This is a goal:") ||
		strings.HasPrefix(s, "[Since your last answer:") ||
		strings.HasPrefix(s, "[This message is from ") ||
		strings.HasPrefix(s, "[weft sends this at a set time.") {
		return true
	}
	lower := strings.ToLower(s)
	for _, phrase := range []string{"weft mcp server", "weft mcp tool", "weft guidelines"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return strings.TrimSpace(string(r[:59])) + "…"
	}
	return s
}
