package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

const (
	maxFile       = 16 << 20
	mostTerminals = 30 // commands of one thread at the same time
)

func (c *client) ReadTextFile(_ context.Context, r acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	var none acp.ReadTextFileResponse
	rel, ok := c.m.insideFor(c.t, r.Path)
	if !ok {
		return none, outside(r.Path)
	}
	c.m.mu.Lock()
	dir := c.m.dirOf(c.t)
	c.m.mu.Unlock()
	root, err := os.OpenRoot(dir) // links that lead outside are refused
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
	rel, ok := c.m.insideFor(c.t, r.Path)
	if !ok || safe.InGit(rel) {
		return none, outside(r.Path)
	}
	c.m.mu.Lock()
	dir := c.m.dirOf(c.t)
	iso := c.m.isolated(c.t)
	c.m.mu.Unlock()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return none, err
	}
	resolved, err := safe.Resolve(root, rel)
	_ = root.Close()
	if err != nil {
		return none, outside(r.Path)
	}
	rel = filepath.ToSlash(resolved)
	if safe.InGit(rel) {
		return none, outside(r.Path)
	}
	old, err := c.ReadTextFile(ctx, acp.ReadTextFileRequest{Path: filepath.Join(dir, resolved)})
	if err != nil {
		var reqErr *acp.RequestError
		if !errors.As(err, &reqErr) || reqErr.Code != -32002 {
			return none, err
		}
		old.Content = ""
	}
	if err := c.may(ctx, safe.RunsLater(rel), func(a agreed) bool { return a.file == rel && a.makes(old.Content, r.Content) }, func() Wish {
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
	if iso {
		wroot, err := os.OpenRoot(dir)
		if err != nil {
			return none, err
		}
		defer func() { _ = wroot.Close() }()
		if parent := filepath.Dir(resolved); parent != "." && parent != "" {
			if err := wroot.MkdirAll(parent, 0o755); err != nil {
				return none, err
			}
		}
		mode := os.FileMode(0o644)
		if info, err := wroot.Stat(resolved); err == nil && info.Mode().IsRegular() {
			mode = info.Mode().Perm()
		}
		return none, wroot.WriteFile(resolved, []byte(r.Content), mode)
	}
	_, _, err = c.m.Book.Text(ctx, "agent", name, rel, history.Any, []byte(r.Content))
	if err == nil && c.m.OnWrite != nil {
		c.m.OnWrite(rel)
	}
	return none, err
}

// agreed is something that the person just said yes to when the agent asked by itself.
type agreed struct {
	file    string
	was, is string // the part of the file that they saw, or all of it
	command string // as words or as a line, with its folder
}

// makes reports whether an edit that the person saw makes this of a file.
func (a agreed) makes(old, content string) bool {
	return a.is == content || a.was != "" && (strings.Replace(old, a.was, a.is, 1) == content || strings.ReplaceAll(old, a.was, a.is) == content)
}

// may asks the person about what an agent does through weft: at "Ask for risky" about what is risky, at "Ask always" about
// everything. Many agents ask by themselves first; what the person just said yes to there is not asked twice.
func (c *client) may(ctx context.Context, risky bool, same func(agreed) bool, wish func() Wish) error {
	m, t := c.m, c.t
	m.mu.Lock()
	if !t.inTurn || t.stopping {
		m.mu.Unlock()
		return notNow
	}
	ask := t.head.Access == AskAlways || risky && t.head.Access != Full
	if i := slices.IndexFunc(t.agreed, same); i >= 0 {
		t.agreed = slices.Delete(t.agreed, i, i+1)
		ask = false
	}
	m.mu.Unlock()
	if !ask {
		return nil
	}
	w := wish()
	w.Risky = risky
	if err := (&Hand{m, t}).May(ctx, w); err != nil {
		return acp.NewInvalidRequest(map[string]string{"error": err.Error()})
	}
	return nil
}

// agree remembers what the person said yes to when the agent asked by itself. m.mu is held.
func (m *Manager) agree(t *thread, u acp.ToolCallUpdate) {
	content, _ := u.Content.Value()
	for _, c := range content {
		if c.Diff != nil {
			t.agreed = append(t.agreed, agreed{file: m.nameForLocked(t, c.Diff.Path), was: deref(c.Diff.OldText), is: c.Diff.NewText})
		}
	}
	if d, ok := asksFor(u); ok {
		t.agreed = append(t.agreed, agreed{command: d.line + "\x00" + m.folderForLocked(t, d.dir)})
	}
	t.agreed = t.agreed[max(0, len(t.agreed)-20):]
}

// folder is where a command runs, inside the project with /, "" for the project itself.
func (m *Manager) folder(dir string) string {
	if dir == "" {
		return ""
	}
	if !filepath.IsAbs(dir) {
		// On Windows "/home/me" and "C:x" name no whole path, but are not in the project either: they stay as the agent wrote them.
		if os.IsPathSeparator(dir[0]) || filepath.VolumeName(dir) != "" {
			return dir
		}
		dir = filepath.Join(m.dir, dir)
	}
	dir = filepath.Clean(dir)
	if name := m.name(dir); name != "." {
		return name
	}
	return ""
}

func (c *client) RequestPermission(ctx context.Context, r acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	no := acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{Outcome: "cancelled"}}}
	m, t := c.m, c.t
	content, _ := r.ToolCall.Content.Value()
	diffs := m.diffs(t, content)
	behind := ""
	if d, ok := asksFor(r.ToolCall); ok {
		behind = m.behind(d.dir, d.line)
	}
	m.mu.Lock()
	if t.stopping || !t.inTurn {
		m.mu.Unlock()
		return no, nil
	}
	of := ""
	if t.subs[string(r.SessionId)] != nil {
		of = string(r.SessionId)
	}
	e := t.tool(of, string(r.ToolCall.ToolCallId))
	if t.asked[e.ID] != nil { // the answer to one question must not count for another
		m.mu.Unlock()
		return no, nil
	}
	m.patch(t, e, r.ToolCall, diffs)
	rule, words := ruleFor(e.Tool, r.ToolCall, behind)
	once, never, plainOnes := standard(r.Options)
	// A tool of weft asks by itself, if it has to.
	if plainOnes && (t.head.Access == Full || e.Tool.weft != "" && !m.odd(e.Tool.weft, r.ToolCall) || rule != "" && m.allowed(rule)) {
		m.agree(t, r.ToolCall)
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
			e.Tool.Choices = append(e.Tool.Choices, Choice{ID: string(o.OptionId), Name: choiceName(o), Kind: string(o.Kind)})
		}
	}
	defer m.mu.Unlock()
	id, instead := m.askPerson(ctx, t, e)
	if instead != nil { // the agent only hears yes or no now, and the rest right after its turn
		t.wait(*instead, true)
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
	if slices.ContainsFunc(r.Options, func(o acp.PermissionOption) bool {
		return string(o.OptionId) == id && strings.HasPrefix(string(o.Kind), "allow")
	}) {
		m.agree(t, r.ToolCall)
	}
	return selected(id), nil
}

var (
	saysNo  = regexp.MustCompile(`(?i)^\W*(?:no|not|don['’]?t|do not|reject|deny|decline|cancel|stop|never)\b`)
	saysYes = regexp.MustCompile(`(?i)^\W*(?:yes|ok|okay|allow|accept|approve|proceed|run)\b`)
)

// choiceName is an agent's own name for a choice. If it sounds like the opposite of what it does, it says what it does.
func choiceName(o acp.PermissionOption) string {
	name := Plain(strings.Join(strings.Fields(o.Name), " "))
	allows := strings.HasPrefix(string(o.Kind), "allow")
	switch {
	case name == "" && allows:
		return "Allow"
	case name == "":
		return "Reject"
	case allows && saysNo.MatchString(name):
		return "Allow: “" + name + "”"
	case !allows && saysYes.MatchString(name):
		return "Reject: “" + name + "”"
	}
	return name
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
			e.Tool.Status, e.Tool.Never = "rejected", true
		}
	}
	if id == "" {
		e.Tool.Never = true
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

// odd reports whether a tool call holds something that weft's tool of that name does not take, so that it is another one.
func (m *Manager) odd(tool string, u acp.ToolCallUpdate) bool {
	if m.Control == nil || m.Control.Takes == nil {
		return true
	}
	raw, ok := u.RawInput.Value()
	if !ok {
		return false // some agents omit rawInput on MCP pre-flight checks; /agent/mcp prompts with exact details
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(raw, &in); err != nil || in == nil {
		return true
	}
	for k, v := range in {
		if m.Control.Takes(tool, k) {
			continue
		}
		if k == "server" || k == "server_name" {
			var s string
			if json.Unmarshal(v, &s) != nil || !strings.EqualFold(strings.TrimSpace(s), "weft") {
				return true
			}
			continue
		}
		if k == "tool" || k == "tool_name" || k == "name" {
			var s string
			if json.Unmarshal(v, &s) != nil {
				return true
			}
			s = strings.TrimSpace(s)
			if n, _, _ := m.weftTool(s, ""); !strings.EqualFold(s, tool) && n != tool {
				return true
			}
			continue
		}
		if slices.Contains(idle[4:], k) {
			continue
		}
		// Some agents nest a tool's arguments in a wrapper object alongside server/tool metadata.
		if slices.Contains([]string{"arguments", "args", "input", "params", "parameters"}, k) {
			var nested map[string]json.RawMessage
			if json.Unmarshal(v, &nested) == nil && nested != nil {
				for sk := range nested {
					if !m.Control.Takes(tool, sk) && !slices.Contains(idle[4:], sk) {
						return true
					}
				}
				continue
			}
		}
		return true
	}
	return false
}

// doing is a command that an agent asks for.
type doing struct {
	line  string // or a JSON list of words: where one ends matters
	words string // for people
	dir   string // as the agent wrote it
	more  string // what else it asks for, such as an environment, as JSON
}

func asksFor(u acp.ToolCallUpdate) (d doing, ok bool) {
	raw, _ := u.RawInput.Value()
	var in struct {
		Command json.RawMessage `json:"command"`
		Cmd     json.RawMessage `json:"cmd"`
		Script  json.RawMessage `json:"script"`
		Args    []string        `json:"args"`
		Cwd     string          `json:"cwd"`
		Workdir string          `json:"workdir"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return d, false
	}
	for _, c := range []json.RawMessage{in.Cmd, in.Script} {
		if len(in.Command) == 0 {
			in.Command = c
		}
	}
	var line string
	var list []string
	if len(in.Command) == 0 || json.Unmarshal(in.Command, &line) != nil && json.Unmarshal(in.Command, &list) != nil {
		return d, false
	}
	if line != "" && len(in.Args) > 0 {
		list = append([]string{line}, in.Args...)
	}
	d.line, d.words, d.dir = line, line, in.Cwd
	if d.dir == "" {
		d.dir = in.Workdir
	}
	if list != nil {
		b, _ := json.Marshal(list)
		d.line, d.words = string(b), strings.Join(list, " ")
	}
	var all map[string]json.RawMessage
	_ = json.Unmarshal(raw, &all)
	for _, k := range idle {
		delete(all, k)
	}
	if len(all) > 0 {
		b, _ := json.Marshal(all)
		d.more = string(b)
	}
	return d, strings.TrimSpace(d.words) != ""
}

// behind is a fingerprint of the scripts that a command stands for, "" for none. "Always" must not go on to cover others.
func (m *Manager) behind(dir, line string) string {
	if m.Behind == nil {
		return ""
	}
	dir = m.folder(dir)
	if dir != "" && !filepath.IsLocal(dir) {
		return ""
	}
	s := m.Behind(dir, line)
	if s == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:32]
}

// Rule is something that agents may always do in this project.
type Rule struct {
	Kind    string   `json:"kind"`
	Command string   `json:"command,omitempty"`
	Dir     string   `json:"dir,omitempty"`
	Files   []string `json:"files,omitempty"`
	More    string   `json:"more,omitempty"`   // what else was asked for, such as an environment
	Behind  string   `json:"behind,omitempty"` // a fingerprint of the scripts that the command stands for
}

// These say nothing about what a command does, and differ each time.
var idle = []string{"command", "args", "cwd", "workdir", "description", "reason", "justification", "timeout", "timeout_ms", "call_id", "turn_id", "id", "title", "parsed_cmd"}

// ruleFor is what "always" covers: this very command, or changes to these files. "" if the agent does not say exactly
// what it wants to do. Its title is not enough: it can be shortened, so that two commands look the same.
func ruleFor(x *Tool, u acp.ToolCallUpdate, behind string) (rule, words string) {
	if x.guess != "" { // weft only takes it for that
		return "", ""
	}
	r := Rule{Kind: x.Kind}
	switch x.Kind {
	case "execute":
		d, ok := asksFor(u)
		if !ok {
			return "", ""
		}
		r.Command, r.Dir, r.More, r.Behind = d.line, d.dir, d.more, behind
		if words = d.words; d.more != "" {
			words += " with " + d.more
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
	return end(term.Plain([]byte(t.last(maxShown + 1))))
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
	c.m.mu.Lock()
	base := c.m.dirOf(c.t)
	c.m.mu.Unlock()
	dir := base
	if r.Cwd != nil && *r.Cwd != "" {
		rel, ok := c.m.insideFor(c.t, *r.Cwd)
		if !ok {
			return none, outside(*r.Cwd)
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return none, err
		}
		resolved, err := safe.Resolve(root, rel)
		_ = root.Close()
		if err != nil {
			return none, outside(*r.Cwd)
		}
		dir = filepath.Join(base, resolved)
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
	line, names := r.Command, []string{r.Command}
	if len(r.Args) > 0 {
		list := append([]string{r.Command}, r.Args...)
		b, _ := json.Marshal(list)
		line = strings.Join(list, " ")
		names = []string{string(b), line}
		if inner, ok := forShell(list); ok {
			names = append(names, inner)
		}
	}
	rel := c.m.folderFor(c.t, dir)
	strange := slices.DeleteFunc(slices.Clone(r.Env), harmless)
	if err := c.may(ctx, true, func(a agreed) bool {
		return len(strange) == 0 && slices.ContainsFunc(names, func(n string) bool { return a.command == n+"\x00"+rel })
	}, func() Wish {
		rule := Rule{Kind: "execute", Command: names[0], Dir: rel, Behind: c.m.behind(rel, names[len(names)-1])}
		words, more := line, ""
		if len(strange) > 0 {
			b, _ := json.Marshal(strange)
			more, rule.More = string(b), string(b)
			words += " with " + more
		}
		b, _ := json.Marshal(rule)
		return Wish{Words: "Run: " + words, Command: line, Dir: rel, More: more, Rule: string(b), Always: words}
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
	running := 0
	for _, o := range c.t.terminals {
		if !closed(o.done) {
			running++
		}
	}
	if running >= mostTerminals {
		c.m.mu.Unlock()
		return none, acp.NewInvalidRequest(map[string]string{"error": "too many commands run already: wait for some of them, or end them"})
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
	if !c.t.inTurn || c.t.stopping || c.m.closed {
		c.m.mu.Unlock()
		x.group.Kill()
		x.group.Close()
		_ = cmd.Wait()
		close(x.done)
		return none, notNow
	}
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

var (
	shells     = regexp.MustCompile(`^(/(usr/)?(local/)?bin/|/opt/homebrew/bin/|(?i:C:\\Windows\\System32\\(WindowsPowerShell\\v1\.0\\)?))?(sh|bash|zsh|dash|ksh|fish|cmd|pwsh|powershell)(\.exe)?$`)
	quietNames = regexp.MustCompile(`^(CI|TERM|NO_COLOR|FORCE_COLOR|COLORTERM|COLUMNS|LINES|LANG|LANGUAGE|LC_[A-Z]+|TZ|PAGER|GIT_PAGER|GH_PAGER|GIT_TERMINAL_PROMPT|CLAUDECODE|GEMINI_CLI)$`)
	quietWords = regexp.MustCompile(`^([\w.:-]{0,40})$`)
)

// forShell takes the line out of a call of a shell such as sh -c "npm test".
func forShell(list []string) (string, bool) {
	n := len(list)
	if n < 3 || !shells.MatchString(list[0]) || !slices.Contains([]string{"-c", "-lc", "/c", "-Command"}, list[n-2]) {
		return "", false
	}
	for _, a := range list[1 : n-2] {
		if !slices.Contains([]string{"-l", "--login", "/d", "/s", "-NoProfile", "-NonInteractive"}, a) {
			return "", false
		}
	}
	return list[n-1], true
}

// harmless variables say how to print, and not what runs. Agents set them for every command.
func harmless(v acp.EnvVariable) bool {
	if strings.HasSuffix(v.Name, "PAGER") {
		return quietNames.MatchString(v.Name) && (v.Value == "" || v.Value == "cat")
	}
	return quietNames.MatchString(v.Name) && quietWords.MatchString(v.Value)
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
