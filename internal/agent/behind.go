package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// What goes on behind the talk with an agent: its own subagents, each with steps of its own, and commands that it runs in the
// background. The agent goes on by itself when one of them ends. That is a turn like any other, so that it can ask, and so that
// what it changes can be undone.

// Sub is a subagent that the agent started. Its steps are entries with its id in Of.
type Sub struct {
	ID      string `json:"id"`
	About   string `json:"about,omitempty"` // what kind of one it is
	Task    string `json:"task,omitempty"`
	Report  string `json:"report,omitempty"`
	CanStop bool   `json:"canStop,omitempty"`
}

// How a command in the background is.
const (
	backRuns    = "running"
	backDone    = "done"
	backFailed  = "failed"
	backStopped = "stopped"
)

const (
	settle    = time.Second      // of silence, and the agent has said what it had to say
	mostWait  = 12 * time.Second // until it begins to say something about what ended
	lateWords = 3 * time.Second  // after the answer, in which what comes still belongs to it
	stuck     = 5 * time.Minute  // without a sign of the end, and without a step that runs
)

// running says whether an entry is something behind the talk that goes on.
func (e *Entry) running() bool {
	return e.Tool != nil && (e.Tool.Back == backRuns || e.Sub != nil && (e.Tool.Status == "in_progress" || e.Tool.Status == "pending"))
}

// aside says whether an entry belongs to a subagent, or is one. The agent's own turn does not wait for it.
func (e *Entry) aside() bool { return e.Of != "" || e.Sub != nil }

// behindRuns says whether anything behind the talk goes on. m.mu is held.
func (t *thread) behindRuns() bool {
	return slices.ContainsFunc(t.entries, func(e *Entry) bool { return e.running() && e.Tool.by == t.proc && t.proc != nil })
}

// subsRun says whether a subagent works. m.mu is held.
func (t *thread) subsRun() bool {
	for _, e := range t.subs {
		if e.running() {
			return true
		}
	}
	return false
}

// subagent takes what an agent tells of a subagent. of: the subagent that started it, or "". m.mu is held.
func (m *Manager) subagent(t *thread, of string, u *acp.SessionSubagentUpdate) {
	id := string(u.SessionId)
	e := t.subs[id]
	if e == nil {
		for _, x := range slices.Backward(t.entries) { // from before the agent was started again
			if x.Sub != nil && x.Sub.ID == id {
				e = x
				break
			}
		}
	}
	if e == nil {
		e = t.add(&Entry{Type: "tool", Of: of, Sub: &Sub{ID: id}, Tool: &Tool{ID: id, Kind: "subagent", Title: "Subagent", Status: "in_progress"}})
	}
	if t.subs == nil {
		t.subs = map[string]*Entry{}
	}
	t.subs[id], e.Tool.by = e, t.proc
	if v, ok := u.Title.Value(); ok && strings.TrimSpace(v) != "" {
		e.Tool.Title = Plain(v)
	}
	if v, ok := u.Description.Value(); ok {
		e.Sub.About = Plain(v)
	}
	if v, ok := u.Capabilities.Value(); ok {
		e.Sub.CanStop = v.Cancel != nil
	} else if u.Capabilities.IsNull() {
		e.Sub.CanStop = false
	}
	if s, ok := u.State.Value(); ok {
		switch {
		case s.Idle != nil:
			i := s.Idle
			is := "completed"
			if i.Cancelled != nil || e.Tool.stopped && i.EndTurn == nil {
				is = "stopped"
			} else if i.Error != nil || i.Refusal != nil {
				is = "failed"
			}
			m.subOver(t, e, is)
		case s.Running != nil || s.RequiresAction != nil:
			e.Tool.Status, e.Ended = "in_progress", 0
		}
	}
	m.entryChanged(t, e)
}

// subOver ends a subagent, and the steps that it did not finish. m.mu is held.
func (m *Manager) subOver(t *thread, e *Entry, is string) {
	e.Tool.Status, e.Ended, e.Tool.stopped = is, now(), false
	if e.Of == "" {
		t.over = append(t.over, ending{e.Tool.ended(), e.ID})
	}
	t.backAt = time.Now()
	for _, x := range t.entries {
		if x.Of == e.Sub.ID && x.Sub == nil && x.Tool != nil && (x.Tool.Status == "pending" || x.Tool.Status == "in_progress") {
			x.Tool.Status, x.Ended = is, now()
			if is == "completed" {
				x.Tool.Status = "stopped"
			}
			m.entryChanged(t, x)
		}
	}
}

// letter takes a message between an agent and its subagent, as the subagent has it. m.mu is held.
func (m *Manager) letter(t *thread, of string, u *acp.SessionUpdateSessionMessage) {
	e := t.subs[of]
	list, _ := u.Content.Value()
	text := ""
	for _, b := range list {
		if b.Text != nil {
			text += b.Text.Text
		}
	}
	if e == nil || strings.TrimSpace(text) == "" {
		return
	}
	switch from, _ := u.SenderSessionId.Value(); {
	case string(from) == of:
		e.Sub.Report = end(text)
	case e.Sub.Task == "":
		e.Sub.Task = end(text)
	default:
		if !strings.Contains(e.Sub.Task, text) { // more work for the same one
			e.Sub.Task = end(e.Sub.Task + "\n\n" + text)
		}
	}
	m.entryChanged(t, e)
}

// StopSub stops one subagent. The agent hears of it and goes on.
func (m *Manager) StopSub(id, sub string) error {
	m.mu.Lock()
	t, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	e, p := t.subs[sub], t.proc
	if e == nil || !e.running() || !e.Sub.CanStop || p == nil {
		m.mu.Unlock()
		return Refused("This subagent does not work any more.")
	}
	e.Tool.stopped = true
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.conn.Cancel(ctx, acp.CancelNotification{SessionId: acp.SessionId(sub)})
}

// subsToStop are the subagents that stop with the agent. m.mu is held.
func (t *thread) subsToStop() (ids []acp.SessionId) {
	for id, e := range t.subs {
		if e.running() {
			e.Tool.stopped = true
			ids = append(ids, acp.SessionId(id))
		}
	}
	return ids
}

// field reads one value of what an agent adds to the protocol, or leaves v as it is.
func field(meta acp.Meta, key string, v any) bool {
	raw, ok := meta[key]
	return ok && json.Unmarshal(raw, v) == nil
}

// prints takes what a command of the agent printed, and whether it goes on in the background. Agents tell that to every
// program that says it shows terminals. It says whether a command in the background ended. m.mu is held.
func (m *Manager) prints(t *thread, e *Entry, meta acp.Meta) (ended bool) {
	x := e.Tool
	var how struct {
		ToolResponse struct {
			ID   string `json:"backgroundTaskId"`
			Path string `json:"backgroundOutputPath"`
		} `json:"toolResponse"`
	}
	if field(meta, "claudeCode", &how) && how.ToolResponse.ID != "" && x.Back == "" {
		x.Back, x.Output, x.by, e.Ended = backRuns, "", t.proc, 0
		if p := how.ToolResponse.Path; filepath.IsAbs(p) && filepath.Base(p) == how.ToolResponse.ID+".output" {
			x.log = p
		}
	}
	var text struct{ Data string }
	switch {
	case field(meta, "terminal_output", &text):
		x.Output = end(Clean(text.Data))
	case x.Back == "" && field(meta, "terminal_output_delta", &text): // of one in the background that is a note for the agent
		x.Output = end(x.Output + Clean(text.Data))
	}
	var exit struct {
		Code *int `json:"exit_code"`
	}
	if x.Back == backRuns && field(meta, "terminal_exit", &exit) {
		m.backOver(t, e, backDone, exit.Code)
		return true
	}
	return false
}

var exitedWith = regexp.MustCompile(`\n*\[exited with code (\d+)\]\s*$`)

// backOver ends a command in the background. m.mu is held.
func (m *Manager) backOver(t *thread, e *Entry, is string, code *int) {
	x := e.Tool
	if at := exitedWith.FindStringSubmatchIndex(x.Output); at != nil {
		if n, err := strconv.Atoi(x.Output[at[2]:at[3]]); err == nil && code == nil {
			code = &n
		}
		x.Output = x.Output[:at[0]]
	}
	if x.Code = deref(code); is == backDone && x.Code != 0 {
		is = backFailed
	}
	x.Output = strings.TrimRight(x.Output, "\n")
	x.Back, x.log, e.Ended = is, "", now()
	t.backAt = time.Now()
	if e.Of == "" {
		t.over = append(t.over, ending{x.ended(), e.ID})
	}
	m.entryChanged(t, e)
}

// Printed is what a command printed until now, the end of it.
func (m *Manager) Printed(id string, entry int) (string, error) {
	m.mu.Lock()
	t, err := m.find(id)
	if err != nil {
		m.mu.Unlock()
		return "", err
	}
	i := slices.IndexFunc(t.entries, func(e *Entry) bool { return e.ID == entry && e.Tool != nil })
	if i < 0 {
		m.mu.Unlock()
		return "", Refused("This step is not there any more.")
	}
	log, out := t.entries[i].Tool.log, t.entries[i].Tool.Output
	m.mu.Unlock()
	if log == "" {
		return out, nil
	}
	return tail(log), nil
}

// tail is the end of a file that a command writes to. The agent says which one, so nothing but a plain file is read.
func tail(path string) string {
	was, err := os.Lstat(path)
	if err != nil || !was.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	is, err := f.Stat()
	if err != nil || !os.SameFile(was, is) {
		return ""
	}
	if from := is.Size() - maxShown - 1; from > 0 {
		if _, err := f.Seek(from, io.SeekStart); err != nil {
			return ""
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, maxShown+1))
	if err != nil {
		return ""
	}
	return Clean(end(strings.ToValidUTF8(string(b), "")))
}

// ends marks what went on behind the talk as over when its agent ended: it ended with it.
func (m *Manager) ends(t *thread, p *process) {
	m.mu.Lock()
	defer m.mu.Unlock()
	any := false
	for _, e := range t.entries {
		if e.Tool == nil || e.Tool.by != p || !e.running() {
			continue
		}
		if any = true; e.Sub != nil {
			m.subOver(t, e, "stopped")
			m.entryChanged(t, e)
		} else {
			e.Tool.Output = tail(e.Tool.log)
			m.backOver(t, e, backStopped, nil)
		}
	}
	if any && !m.closed { // else the next start of weft says that they ended
		m.save(t)
	}
}

// goesOn begins a turn for what the agent does by itself, now that something ended. m.mu is held.
func (m *Manager) goesOn(t *thread, why ending) {
	if t.inTurn || m.closed || t.proc == nil || t.head.Status != Idle && t.head.Status != Checking || t.unsign != nil {
		return
	}
	t.over = nil
	m.uncheck(t)
	m.begin(t, Request{From: Weft, Auto: "woke", Text: why.words, ends: why.entry, own: true}, nil)
}

// ending says that something behind the talk ended.
type ending struct {
	words string
	entry int // 0 if it is not known what
}

// timely tells whether the agent begins something long after its turn, with nothing behind the talk that ended. m.mu is held.
func (t *thread) timely() bool {
	return t.tells && !t.inTurn && !t.answered.IsZero() && time.Since(t.answered) > lateWords && time.Since(t.backAt) > 2*time.Minute
}

// tellOver says in the thread what ended behind the talk, before the agent speaks of it. m.mu is held.
func (m *Manager) tellOver(t *thread) {
	if !t.inTurn {
		return
	}
	for _, s := range t.over {
		e := t.add(&Entry{Type: "note", Auto: "woke", Text: s.words, Ends: s.entry})
		e.Ended = now()
		m.entryChanged(t, e)
	}
	t.over = nil
}

// saying says whether an update goes on with what the agent was just saying.
func (t *thread) saying(u acp.SessionUpdate) bool {
	for _, e := range slices.Backward(t.entries) {
		if e.Of == "" && e.Sub == nil {
			return e.Type == "text" && u.AgentMessageChunk != nil && !e.another(chunkOf(u.AgentMessageChunk.MessageId)) || e.Type == "thought" && u.AgentThoughtChunk != nil
		}
	}
	return false
}

// another tells whether a text with this name is not the one that the entry holds.
func (e *Entry) another(message string) bool {
	return message != "" && e.message != "" && message != e.message
}

// heardFrom notes a sign of the agent itself. over: it has said what it had to say. m.mu is held.
func (t *thread) heardFrom(over bool) {
	if t.open = !over; !over {
		t.spoke = time.Now()
	}
	t.signAt = time.Now()
}

// follow waits, after an agent has answered, until its subagents are done and it has said what it makes of them. A message
// that waits does not wait for the subagents.
func (m *Manager) follow(t *thread, always bool) error {
	m.mu.Lock()
	p := t.proc
	if !always && !t.subsRun() || p == nil {
		m.mu.Unlock()
		return nil
	}
	iso := m.isolated(t)
	from := time.Now()
	if !always {
		t.open = false
	} else if !t.backAt.IsZero() { // the agent may have spoken of it while this turn began
		from = t.backAt
	}
	m.mu.Unlock()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-p.conn.Done():
			m.mu.Lock()
			stopping := t.stopping
			m.mu.Unlock()
			if stopping {
				return nil
			}
			return p.failed(errors.New("the agent ended"))
		case <-tick.C:
		}
		m.mu.Lock()
		runs := t.subsRun()
		if t.backAt.After(from) {
			from = t.backAt
		}
		over := false
		quiet := time.Since(t.signAt)
		switch {
		case t.stopping:
			over = !runs // its subagents were told to stop too
		case len(t.asked) > 0:
		case runs:
			over = !iso && !t.open && quiet > time.Second && slices.ContainsFunc(t.queue, func(r Request) bool { return !r.Kept && !r.given })
		case t.spoke.After(from) && !t.open:
			over = quiet > settle
		case t.spoke.After(from):
			over = quiet > stuck && !t.runs(nil)
		default:
			over = time.Since(from) > mostWait
		}
		m.mu.Unlock()
		if over {
			return nil
		}
	}
}
