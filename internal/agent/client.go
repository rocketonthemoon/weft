package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	acp "github.com/coder/acp-go-sdk"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/term"
)

// client answers what the agent of one thread asks for.
type client struct {
	m *Manager
	t *thread
}

var _ acp.Client = (*client)(nil)

// inside turns a path of the agent into one inside the project. ok is false for a path outside.
func (m *Manager) inside(path string) (rel string, ok bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	path = filepath.Clean(path)
	for _, root := range m.roots {
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			return rel, true
		}
	}
	return "", false
}

// name is a path as people read it.
func (m *Manager) name(path string) string {
	if rel, ok := m.inside(path); ok {
		return filepath.ToSlash(rel)
	}
	return path
}

func outside(path string) error {
	return acp.NewInvalidParams(map[string]string{"error": path + " is outside of the project"})
}

const maxFile = 16 << 20

func (c *client) ReadTextFile(_ context.Context, r acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	var none acp.ReadTextFileResponse
	rel, ok := c.m.inside(r.Path)
	if !ok {
		return none, outside(r.Path)
	}
	root, err := os.OpenRoot(c.m.dir) // links that lead outside are refused
	if err != nil {
		return none, err
	}
	defer func() { _ = root.Close() }()
	if i, err := root.Stat(rel); err == nil && i.Size() > maxFile {
		return none, acp.NewInvalidParams(map[string]string{"error": "the file is too large"})
	}
	b, err := root.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return none, acp.NewRequestError(-32002, "Resource not found: "+r.Path, nil)
	}
	if err != nil {
		return none, err
	}
	text := string(b)
	if r.Line != nil || r.Limit != nil {
		lines := split(text)
		from := 0
		if r.Line != nil {
			from = int(min(max(*r.Line-1, 0), int64(len(lines))))
		}
		to := len(lines)
		if r.Limit != nil {
			to = from + int(min(max(*r.Limit, 0), int64(len(lines)-from)))
		}
		text = strings.Join(lines[from:to], "")
	}
	return acp.ReadTextFileResponse{Content: text}, nil
}

// notNow is the answer to an agent that goes on after its turn, or after the person stopped it. Nobody would see it.
var notNow = acp.NewInvalidRequest(map[string]string{"error": "there is no request to work on, or the person stopped it"})

func (c *client) WriteTextFile(ctx context.Context, r acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	var none acp.WriteTextFileResponse
	rel, ok := c.m.inside(r.Path)
	if !ok || safe.InGit(rel) {
		return none, outside(r.Path)
	}
	rel = filepath.ToSlash(rel)
	if err := c.may(ctx, []string{"edit " + rel}, func() Wish {
		old, _ := c.ReadTextFile(ctx, acp.ReadTextFileRequest{Path: r.Path})
		rule, _ := json.Marshal(Rule{Kind: "edit", Files: []string{rel}})
		return Wish{Words: "Write " + rel, Rule: string(rule), Always: "changes to " + rel, Diffs: []Diff{Compare(rel, old.Content, r.Content)}}
	}); err != nil {
		return none, err
	}
	c.m.mu.Lock()
	if !c.t.inTurn || c.t.stopping {
		c.m.mu.Unlock()
		return none, notNow
	}
	c.m.touch(c.t, false, rel)
	name := c.t.head.Agent
	c.m.mu.Unlock()
	if a, err := c.m.Agents.Get(name); err == nil {
		name = a.Name
	}
	_, _, err := c.m.Book.Text(ctx, "agent", name, rel, history.Any, []byte(r.Content))
	return none, err
}

// may asks the person about what an agent does through weft, if they want to be asked about everything. Many agents ask by
// themselves first; what the person just said yes to there is not asked twice.
func (c *client) may(ctx context.Context, names []string, wish func() Wish) error {
	m, t := c.m, c.t
	m.mu.Lock()
	if !t.inTurn || t.stopping {
		m.mu.Unlock()
		return notNow
	}
	ask := t.head.Access == AskAlways
	for _, n := range names {
		if ask && t.agreed[n] > 0 {
			t.agreed[n]--
			ask = false
		}
	}
	m.mu.Unlock()
	if !ask {
		return nil
	}
	if err := (&Hand{m, t}).May(ctx, wish()); err != nil {
		return acp.NewInvalidRequest(map[string]string{"error": err.Error()})
	}
	return nil
}

// agree remembers what the person said yes to when the agent asked by itself. m.mu is held.
func (t *thread) agree(x *Tool, u acp.ToolCallUpdate) {
	if t.agreed == nil {
		t.agreed = map[string]int{}
	}
	rule, _ := ruleFor(x, u)
	var r Rule
	if json.Unmarshal([]byte(rule), &r) != nil {
		return
	}
	for _, f := range r.Files {
		t.agreed["edit "+f] = 1
	}
	if r.Command != "" {
		t.agreed["run "+r.Command] = 1
	}
}

func (c *client) RequestPermission(ctx context.Context, r acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	no := acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{Outcome: "cancelled"}}}
	m, t := c.m, c.t
	content, _ := r.ToolCall.Content.Value()
	diffs := m.diffs(content)
	m.mu.Lock()
	if t.stopping || !t.inTurn {
		m.mu.Unlock()
		return no, nil
	}
	e := t.tool(string(r.ToolCall.ToolCallId))
	if t.asked[e.ID] != nil { // the answer to one question must not count for another
		m.mu.Unlock()
		return no, nil
	}
	m.patch(t, e, r.ToolCall, diffs)
	rule, words := ruleFor(e.Tool, r.ToolCall)
	once, never, plainOnes := standard(r.Options)
	// A tool of weft asks by itself, if it has to.
	if plainOnes && (t.head.Access == Full || e.Tool.weft != "" && !runs(r.ToolCall) || rule != "" && m.allowed(rule)) {
		t.agree(e.Tool, r.ToolCall)
		m.entryChanged(t, e)
		m.mu.Unlock()
		return selected(once), nil
	}
	if plainOnes {
		e.Tool.Choices = []Choice{{ID: once, Name: "Allow", Kind: "allow_once"}}
		if rule != "" {
			e.Tool.Always = Plain(words)
			e.Tool.Choices = append(e.Tool.Choices, Choice{ID: alwaysID, Name: "Always allow", Kind: "allow_always"})
		}
		e.Tool.Choices = append(e.Tool.Choices, Choice{ID: never, Name: "Reject", Kind: "reject_once"})
	} else { // it asks something of its own
		for _, o := range r.Options {
			e.Tool.Choices = append(e.Tool.Choices, Choice{ID: string(o.OptionId), Name: o.Name, Kind: string(o.Kind)})
		}
	}
	defer m.mu.Unlock()
	id, instead := m.askPerson(ctx, t, e)
	if instead != nil { // the agent only hears yes or no now, and the rest right after its turn
		t.queue = slices.Insert(t.queue, 0, *instead)
		m.headChanged(t)
		m.save(t)
	}
	switch id {
	case "":
		return no, nil
	case alwaysID:
		if err := m.Store.Allow(context.WithoutCancel(ctx), m.Project, rule); err != nil {
			t.head.Problem = "weft could not remember that: " + err.Error()
		}
		id = once
	}
	if plainOnes && id == once {
		t.agree(e.Tool, r.ToolCall)
	}
	return selected(id), nil
}

// askPerson shows the choices of an entry and waits. It gives the chosen one, "" for none, and what the person wants instead. m.mu is held, but not while
// it waits.
func (m *Manager) askPerson(ctx context.Context, t *thread, e *Entry) (id string, instead *Request) {
	answer := make(chan said, 1)
	t.asked[e.ID] = answer
	t.head.Status = Asking
	m.entryChanged(t, e)
	m.headChanged(t)
	over := t.waits(e)
	m.mu.Unlock()
	select {
	case a := <-answer:
		id, instead = a.choice, a.instead
	case <-ctx.Done():
	}
	m.mu.Lock()
	over()
	delete(t.asked, e.ID)
	for _, o := range e.Tool.Choices {
		if o.ID == id && strings.HasPrefix(o.Kind, "reject") {
			e.Tool.Status = "rejected"
		}
	}
	e.Tool.Choices, e.Tool.Always = nil, ""
	if len(t.asked) == 0 && t.head.Status == Asking {
		t.head.Status = Working
	}
	m.entryChanged(t, e)
	m.headChanged(t)
	return id, instead
}

const alwaysID = "weft:always"

func selected(id string) acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
		Selected: &acp.RequestPermissionOutcomeSelected{Outcome: "selected", OptionId: acp.PermissionOptionId(id)}}}
}

// standard says whether the agent only asks for yes or no, and which of its answers are that.
func standard(list []acp.PermissionOption) (once, never string, ok bool) {
	seen := map[acp.PermissionOptionKind]string{}
	for _, o := range list {
		if _, twice := seen[o.Kind]; twice {
			return "", "", false
		}
		seen[o.Kind] = string(o.OptionId)
	}
	once, never = seen[acp.PermissionOptionKindAllowOnce], seen[acp.PermissionOptionKindRejectOnce]
	return once, never, once != "" && never != ""
}

// runs reports whether a tool call holds a command. None of weft's own tools takes one by such a name.
func runs(u acp.ToolCallUpdate) bool {
	raw, _ := u.RawInput.Value()
	var in map[string]json.RawMessage
	_ = json.Unmarshal(raw, &in)
	for _, k := range []string{"command", "cmd", "script"} {
		if in[k] != nil {
			return true
		}
	}
	return false
}

// Rule is something that agents may always do in this project.
type Rule struct {
	Kind    string   `json:"kind"`
	Command string   `json:"command,omitempty"`
	Dir     string   `json:"dir,omitempty"`
	Files   []string `json:"files,omitempty"`
	More    string   `json:"more,omitempty"` // what else was asked for, such as an environment
}

// These say nothing about what a command does, and differ each time.
var idle = []string{"command", "args", "cwd", "workdir", "description", "reason", "justification", "timeout", "timeout_ms", "call_id", "turn_id", "id", "title", "parsed_cmd"}

// ruleFor is what "always" covers: this very command, or changes to these files. "" if the agent does not say exactly
// what it wants to do. Its title is not enough: it can be shortened, so that two commands look the same.
func ruleFor(x *Tool, u acp.ToolCallUpdate) (rule, words string) {
	if x.guess != "" { // weft only takes it for that
		return "", ""
	}
	r := Rule{Kind: x.Kind}
	switch x.Kind {
	case "execute":
		raw, _ := u.RawInput.Value()
		var in struct {
			Command json.RawMessage `json:"command"`
			Args    []string        `json:"args"`
			Cwd     string          `json:"cwd"`
			Workdir string          `json:"workdir"`
		}
		if json.Unmarshal(raw, &in) != nil || len(in.Command) == 0 {
			return "", ""
		}
		var line string
		var list []string
		if json.Unmarshal(in.Command, &line) != nil {
			if json.Unmarshal(in.Command, &list) != nil {
				return "", ""
			}
		} else if len(in.Args) > 0 {
			list = append([]string{line}, in.Args...)
		}
		words = line
		if list != nil {
			b, _ := json.Marshal(list) // where one word ends matters
			line, words = string(b), strings.Join(list, " ")
		}
		if strings.TrimSpace(line) == "" {
			return "", ""
		}
		r.Command, r.Dir = line, in.Cwd+in.Workdir
		var all map[string]json.RawMessage
		_ = json.Unmarshal(raw, &all)
		for _, k := range idle {
			delete(all, k)
		}
		if len(all) > 0 {
			b, _ := json.Marshal(all)
			r.More = string(b)
			words += " with " + r.More
		}
	case "edit":
		for _, f := range x.Files {
			r.Files = append(r.Files, f.Path)
		}
		for _, d := range x.Diffs {
			r.Files = append(r.Files, d.Path)
		}
		slices.Sort(r.Files)
		r.Files = slices.Compact(r.Files)
		if len(r.Files) == 0 {
			return "", ""
		}
		words = "changes to " + strings.Join(r.Files, ", ")
	default:
		return "", ""
	}
	b, _ := json.Marshal(r)
	return string(b), words
}

func (m *Manager) allowed(rule string) bool {
	list, err := m.Store.Allowed(context.Background(), m.Project)
	return err == nil && slices.Contains(list, rule)
}

func (c *client) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{}, acp.NewMethodNotFound("elicitation/create")
}

func (c *client) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

// terminal is a command that an agent runs through weft.
type terminal struct {
	mu    sync.Mutex
	out   []byte
	limit int
	cut   bool
	group *term.Group
	done  chan struct{}
	code  int
	told  func()
}

func (t *terminal) Write(b []byte) (int, error) {
	t.mu.Lock()
	t.out = append(t.out, b...)
	if len(t.out) > 2*t.limit { // not with every piece, as each time all of the rest is copied
		t.out, t.cut = append([]byte(nil), t.out[len(t.out)-t.limit:]...), true
	}
	t.mu.Unlock()
	t.told()
	return len(b), nil
}

// text is what the command printed, as far as the agent wants it, and whether that is not all.
func (t *terminal) text() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.last(t.limit), t.cut || len(t.out) > t.limit
}

// shown is the end of it for the thread.
func (t *terminal) shown() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return end(t.last(maxShown + 1))
}

func (t *terminal) last(n int) string {
	out := t.out
	if len(out) > n || t.cut {
		out = out[max(0, len(out)-n):]
		for len(out) > 0 && !utf8.RuneStart(out[0]) {
			out = out[1:]
		}
	}
	return strings.ToValidUTF8(string(out), "�")
}

func (t *terminal) end() {
	select {
	case <-t.done:
		return
	default:
	}
	t.group.Ask()
	select {
	case <-t.done:
	case <-time.After(2 * time.Second):
		t.group.Kill()
		<-t.done
	}
}

func (c *client) CreateTerminal(ctx context.Context, r acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	var none acp.CreateTerminalResponse
	dir := c.m.dir
	if r.Cwd != nil && *r.Cwd != "" {
		rel, ok := c.m.inside(*r.Cwd)
		if !ok {
			return none, outside(*r.Cwd)
		}
		dir = filepath.Join(c.m.dir, rel)
	}
	env := slices.Clone(term.Env())
	for _, v := range r.Env {
		env = append(env, v.Name+"="+v.Value)
	}
	name, args := r.Command, r.Args
	if len(args) == 0 && strings.ContainsAny(name, " \t|&;<>$") { // a whole line for the shell
		if runtime.GOOS == "windows" {
			name, args = "cmd.exe", []string{"/d", "/c", r.Command}
		} else {
			name, args = "/bin/sh", []string{"-c", r.Command}
		}
	}
	bin, err := term.Find(name, env)
	if err != nil {
		return none, acp.NewInvalidParams(map[string]string{"error": err.Error()})
	}
	// Agents write the same command in different ways: as a line, as words, or as a line for a shell.
	line, names := r.Command, []string{"run " + r.Command}
	if len(r.Args) > 0 {
		list := append([]string{r.Command}, r.Args...)
		b, _ := json.Marshal(list)
		line = strings.Join(list, " ")
		names = []string{"run " + string(b), "run " + line}
		if n := len(r.Args); n > 1 && slices.Contains([]string{"-c", "-lc", "/c"}, r.Args[n-2]) {
			names = append(names, "run "+r.Args[n-1])
		}
	}
	if err := c.may(ctx, names, func() Wish {
		rule := Rule{Kind: "execute", Command: strings.TrimPrefix(names[0], "run ")}
		if r.Cwd != nil {
			rule.Dir = *r.Cwd
		}
		words := line
		if len(r.Env) > 0 {
			b, _ := json.Marshal(r.Env)
			rule.More = string(b)
			words += " with " + rule.More
		}
		b, _ := json.Marshal(rule)
		return Wish{Words: "Run: " + words, Rule: string(b), Always: words}
	}); err != nil {
		return none, err
	}
	x := &terminal{limit: 1 << 20, done: make(chan struct{})}
	if r.OutputByteLimit != nil && *r.OutputByteLimit > 0 && *r.OutputByteLimit < int64(x.limit) {
		x.limit = int(*r.OutputByteLimit)
	}
	c.m.mu.Lock()
	if !c.t.inTurn || c.t.stopping {
		c.m.mu.Unlock()
		return none, notNow
	}
	c.m.next++
	id := "t" + strconv.Itoa(c.m.next)
	c.m.mu.Unlock()
	x.told = func() { c.m.terminalChanged(c.t, id) }
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = dir, env, x, x, time.Second
	if x.group, err = term.StartGroup(cmd); err != nil {
		return none, err
	}
	c.m.mu.Lock()
	c.t.terminals[id] = x
	c.m.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		x.code = cmd.ProcessState.ExitCode()
		x.group.Kill()
		x.group.Close()
		close(x.done)
		x.told()
	}()
	return acp.CreateTerminalResponse{TerminalId: acp.TerminalId(id)}, nil
}

func (c *client) terminal(id acp.TerminalId) (*terminal, error) {
	c.m.mu.Lock()
	defer c.m.mu.Unlock()
	if t := c.t.terminals[string(id)]; t != nil {
		return t, nil
	}
	return nil, acp.NewInvalidParams(map[string]string{"error": "there is no such terminal"})
}

func (c *client) TerminalOutput(_ context.Context, r acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	t, err := c.terminal(r.TerminalId)
	if err != nil {
		return acp.TerminalOutputResponse{}, err
	}
	var out acp.TerminalOutputResponse
	out.Output, out.Truncated = t.text()
	select {
	case <-t.done:
		out.ExitStatus = &acp.TerminalExitStatus{ExitCode: acp.Ptr(int64(max(t.code, 0)))}
	default:
	}
	return out, nil
}

func (c *client) WaitForTerminalExit(ctx context.Context, r acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	t, err := c.terminal(r.TerminalId)
	if err != nil {
		return acp.WaitForTerminalExitResponse{}, err
	}
	select {
	case <-t.done:
		return acp.WaitForTerminalExitResponse{ExitCode: acp.Ptr(int64(max(t.code, 0)))}, nil
	case <-ctx.Done():
		return acp.WaitForTerminalExitResponse{}, ctx.Err()
	}
}

func (c *client) KillTerminal(_ context.Context, r acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	t, err := c.terminal(r.TerminalId)
	if err == nil {
		t.end()
	}
	return acp.KillTerminalResponse{}, err
}

func (c *client) ReleaseTerminal(_ context.Context, r acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	t, err := c.terminal(r.TerminalId)
	if err != nil {
		return acp.ReleaseTerminalResponse{}, err
	}
	t.end()
	c.m.mu.Lock()
	c.m.printOut(c.t) // its output stays in the thread
	delete(c.t.terminals, string(r.TerminalId))
	c.m.mu.Unlock()
	return acp.ReleaseTerminalResponse{}, nil
}
