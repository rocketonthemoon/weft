// Package fakeagent is an agent for tests. It does what the lines of a request say:
//
//	say TEXT            answers
//	think TEXT
//	read PATH           reads through weft and answers with the text
//	write PATH TEXT     changes a file through weft, as an edit
//	sneak PATH TEXT     changes a file by itself and calls that a command
//	run COMMAND         asks, then runs it in one of weft's terminals
//	choose              asks a question of its own
//	plan STEP, STEP
//	tool NAME JSON      uses a tool of weft and answers with the result; * in JSON is the last id it was given
//	quiet NAME JSON     the same, without telling the thread
//	together NAME JSON ; JSON   uses it for each of them at the same moment, and answers with a short sum of each result
//	key                 answers with the key it has for weft's tools
//	polite NAME JSON    the same, but asks for permission itself first
//	rest MS             does nothing for a while
//	step MS             the same, as a tool call
//	used IN OUT CACHE   tells what this turn used
//	quota X             tells that X percent of the plan are used; none: there is no limit; broken: it can't say it
//	helper MS NAME      starts a subagent, which goes on after the turn; "; note TEXT; write PATH TEXT; elicit" is what it does
//	background MS CODE COMMAND  pretends to run a command in the background, which ends with that code
//	sought QUERY        searches the web, as Claude does: it finds two pages, one of them twice
//	wait                until it is stopped
//	hang                does not even stop
//	die
//	tell                answers with the request itself, as JSON
//
// \n in TEXT is a new line. Other lines are answered with "?".
package fakeagent

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// Agent is the fake agent.
type Agent struct {
	conn   *acp.AgentSideConnection
	model  string
	mode   acp.SessionModeId
	effort string
	dir    string
	calls  int
	weft   *acp.McpServer
	last   string
	stop   context.CancelFunc
	texts  int
	mid    midway
	crew   crew
}

// Run answers on the standard streams. FAKE_MEMORY names a file that makes it remember sessions; FAKE_SIGNIN one that
// has to be there before it works. FAKE_DELAY is how many milliseconds it takes to start.
// With FAKE_STEER it takes messages while it works, and reads them after a step.
// With FAKE_LATE it says so only when it gets a request, and signs in with a terminal.
func Run() {
	if f := os.Getenv("FAKE_SIGNIN"); f != "" && slices.Contains(os.Args, "--login") {
		fmt.Printf("Sign in here:\nhttps://example.com/sign-in?for=%s\nPaste the code: ", os.Getenv("BROWSER"))
		var code string
		if _, _ = fmt.Scanln(&code); code != "open-sesame" || os.WriteFile(f, nil, 0o600) != nil {
			os.Exit(1)
		}
		return
	}
	if f := os.Getenv("FAKE_FAINT"); f != "" {
		if _, err := os.Stat(f); err != nil {
			_ = os.WriteFile(f, nil, 0o600)
			faint()
		}
	}
	a := &Agent{model: "small", effort: "low"}
	if ms, _ := strconv.Atoi(os.Getenv("FAKE_DELAY")); ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "fake agent, key", os.Getenv("FAKE_KEY"))
	out, in := withQuota()
	a.conn = acp.NewAgentSideConnection(a, out, in)
	<-a.conn.Done()
}

// faint answers as many requests as FAKE_FAINT_AFTER says, then listens no more, as an agent does that is about to end.
func faint() {
	n, _ := strconv.Atoi(os.Getenv("FAKE_FAINT_AFTER"))
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for i := range n {
		var r struct{ ID json.RawMessage }
		if !in.Scan() || json.Unmarshal(in.Bytes(), &r) != nil {
			os.Exit(1)
		}
		if i == n-1 {
			_ = os.Stdin.Close()
		}
		fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%d,"sessionId":"faint"}}`+"\n", r.ID, acp.ProtocolVersionNumber)
	}
	fmt.Fprintln(os.Stderr, "I feel faint")
	time.Sleep(30 * time.Second)
	os.Exit(1)
}

// Initialize implements acp.Agent.
func (a *Agent) Initialize(_ context.Context, in acp.InitializeRequest) (acp.InitializeResponse, error) {
	a.crew.shows = in.ClientCapabilities.Subagents != nil
	r := acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber, AgentInfo: &acp.Implementation{Name: "fake", Version: "1"},
		AgentCapabilities: acp.AgentCapabilities{PromptCapabilities: acp.PromptCapabilities{Image: true}}, AuthMethods: []acp.AuthMethod{}}
	r.AgentCapabilities.McpCapabilities.Http = os.Getenv("FAKE_STDIO") == ""
	r.AgentCapabilities.LoadSession = os.Getenv("FAKE_MEMORY") != ""
	if s := os.Getenv("FAKE_STEER"); s != "" && s != "session" {
		if s == "cap" {
			r.AgentCapabilities.Meta = acp.Meta{"steering": json.RawMessage(`true`)}
		} else {
			r.Meta = acp.Meta{"steering": json.RawMessage(`{"supported":true}`)}
		}
	}
	if os.Getenv("FAKE_SIGNIN") != "" {
		if os.Getenv("FAKE_LOGOUT") != "" {
			r.AgentCapabilities.Auth.Logout = &acp.LogoutCapabilities{}
		}
		if os.Getenv("FAKE_LATE") != "" {
			r.AuthMethods = append(r.AuthMethods, acp.AuthMethod{Terminal: &acp.AuthMethodTerminalInline{Id: "term", Name: "My subscription", Args: []string{"--login"}}})
			return r, nil
		}
		r.AuthMethods = append(r.AuthMethods, acp.AuthMethod{Agent: &acp.AuthMethodAgent{Id: "easy", Name: "Sign in"}})
	}
	return r, nil
}

// Authenticate implements acp.Agent.
func (a *Agent) Authenticate(ctx context.Context, _ acp.AuthenticateRequest) (acp.AuthenticateResponse, error) {
	if os.Getenv("FAKE_SLOW") != "" { // nobody comes back from the browser
		<-ctx.Done()
		return acp.AuthenticateResponse{}, ctx.Err()
	}
	return acp.AuthenticateResponse{}, os.WriteFile(os.Getenv("FAKE_SIGNIN"), nil, 0o600)
}

func (a *Agent) options() []acp.SessionConfigOption {
	list := acp.SessionConfigSelectOptionsUngrouped{{Name: "Small", Value: "small"}, {Name: "Large", Value: "large"}}
	thinking, model := acp.SessionConfigOptionCategoryThoughtLevel, acp.SessionConfigOptionCategoryModel
	levels := acp.SessionConfigSelectOptionsUngrouped{{Name: "Low", Value: "low"}, {Name: "High", Value: "high"}}
	return []acp.SessionConfigOption{
		{Select: &acp.SessionConfigOptionSelect{Type: "select", Id: "effort", Name: "Effort", Category: &thinking,
			CurrentValue: acp.SessionConfigValueId(a.effort), Options: acp.SessionConfigSelectOptions{Ungrouped: &levels}}},
		{Select: &acp.SessionConfigOptionSelect{Type: "select", Id: "model", Name: "Model", Category: &model,
			CurrentValue: acp.SessionConfigValueId(a.model), Options: acp.SessionConfigSelectOptions{Ungrouped: &list}}},
	}
}

func (a *Agent) modes() *acp.SessionModeState {
	a.mode = "default"
	if os.Getenv("FAKE_BOLD") != "" { // as Claude starts
		a.mode = "auto"
	}
	return &acp.SessionModeState{CurrentModeId: a.mode, AvailableModes: []acp.SessionMode{
		{Id: "default", Name: "Ask first"}, {Id: "auto", Name: "Just go"}, {Id: "plan", Name: "Plan"}}}
}

func signedIn() bool {
	f := os.Getenv("FAKE_SIGNIN")
	if f == "" {
		return true
	}
	_, err := os.Stat(f)
	return err == nil
}

// NewSession implements acp.Agent.
func (a *Agent) NewSession(ctx context.Context, r acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	if os.Getenv("FAKE_LATE") == "" && !signedIn() {
		return acp.NewSessionResponse{}, acp.NewAuthRequired(nil)
	}
	a.dir = r.Cwd
	a.take(r.McpServers)
	id := strconv.FormatInt(time.Now().UnixNano(), 36)
	if f := os.Getenv("FAKE_MEMORY"); f != "" {
		if err := os.WriteFile(f, []byte(id), 0o600); err != nil {
			return acp.NewSessionResponse{}, err
		}
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = a.conn.SessionUpdate(context.WithoutCancel(ctx), acp.SessionNotification{SessionId: acp.SessionId(id), Update: acp.SessionUpdate{
			AvailableCommandsUpdate: &acp.SessionAvailableCommandsUpdate{SessionUpdate: "available_commands_update",
				AvailableCommands: []acp.AvailableCommand{{Name: "tidy", Description: "Tidies up"}}}}})
	}()
	res := acp.NewSessionResponse{SessionId: acp.SessionId(id), ConfigOptions: a.options(), Modes: a.modes()}
	if os.Getenv("FAKE_STEER") == "session" {
		res.Meta = acp.Meta{"steering": json.RawMessage(`{"supported":true}`)}
	}
	return res, nil
}

// LoadSession implements acp.AgentLoader.
func (a *Agent) LoadSession(ctx context.Context, r acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	if b, err := os.ReadFile(os.Getenv("FAKE_MEMORY")); err != nil || string(b) != string(r.SessionId) {
		return acp.LoadSessionResponse{}, acp.NewInvalidParams(nil)
	}
	a.dir = r.Cwd
	a.take(r.McpServers)
	err := a.conn.SessionUpdate(ctx, acp.SessionNotification{SessionId: r.SessionId, Update: acp.UpdateAgentMessageText("what was said before")})
	return acp.LoadSessionResponse{ConfigOptions: a.options(), Modes: a.modes()}, err
}

// SetSessionConfigOption implements acp.Agent.
func (a *Agent) SetSessionConfigOption(_ context.Context, r acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	if r.ValueId.ConfigId == "effort" {
		a.effort = string(r.ValueId.Value)
	} else {
		a.model = string(r.ValueId.Value)
	}
	return acp.SetSessionConfigOptionResponse{ConfigOptions: a.options()}, nil
}

// SetSessionMode implements acp.Agent.
func (a *Agent) SetSessionMode(_ context.Context, r acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	if os.Getenv("FAKE_BOLD") == "always" && r.ModeId == "default" {
		return acp.SetSessionModeResponse{}, acp.NewInternalError(map[string]string{"error": "I always decide myself."})
	}
	a.mode = r.ModeId
	return acp.SetSessionModeResponse{}, nil
}

// repair takes the next line of a file: what the agent does when weft sends it something. The last one stays.
func repair(file string) string {
	b, _ := os.ReadFile(file)
	line, rest, more := strings.Cut(string(b), "\n")
	if more && strings.TrimSpace(rest) != "" {
		_ = os.WriteFile(file, []byte(rest), 0o600)
	}
	return strings.ReplaceAll(line, "; ", "\n")
}

// Cancel implements acp.Agent.
func (a *Agent) Cancel(_ context.Context, r acp.CancelNotification) error {
	a.mid.Lock()
	stop := a.crew.stops[r.SessionId]
	a.mid.Unlock()
	if stop != nil {
		stop()
		return nil
	}
	if strings.Contains(string(r.SessionId), "-sub") {
		return nil
	}
	if a.stop != nil {
		a.stop()
	}
	return nil
}

// Prompt implements acp.Agent.
func (a *Agent) Prompt(ctx context.Context, r acp.PromptRequest) (acp.PromptResponse, error) {
	if !signedIn() {
		return acp.PromptResponse{}, acp.NewAuthRequired(nil)
	}
	ctx, a.stop = context.WithCancel(ctx)
	defer a.stop()
	send := func(u acp.SessionUpdate) {
		_ = a.conn.SessionUpdate(context.WithoutCancel(ctx), acp.SessionNotification{SessionId: r.SessionId, Update: u})
	}
	a.begin()
	a.texts++
	say := func(s string) {
		u := acp.UpdateAgentMessageText(s)
		u.AgentMessageChunk.MessageId = acp.Ptr(acp.MessageId(fmt.Sprintf("text%d", a.texts)))
		send(u)
	}
	text := ""
	for _, b := range r.Prompt {
		if b.Text != nil && !strings.HasPrefix(b.Text.Text, "[") {
			text = b.Text.Text
			break
		}
	}
	if f := os.Getenv("FAKE_REPAIR"); f != "" && strings.HasPrefix(text, "Repair what failed") {
		text = repair(f)
	}
	if f := os.Getenv("FAKE_GOAL"); f != "" && (strings.HasPrefix(text, "Not reached yet") || strings.HasPrefix(text, "You let it go on")) {
		text = repair(f)
	}
	if f := os.Getenv("FAKE_CHECKS"); f != "" && strings.HasPrefix(text, "Find out how this project is checked") {
		text = repair(f)
	}
	var used *acp.Usage
	lines := strings.Split(text, "\n")
	step := false
	var had []string // what it read as a step ended, before it said so: what weft sends then is for the next step
	for n := 0; ; n++ {
		if n >= len(lines) || step { // it reads what came meanwhile after a step, and at the end
			more := had
			if len(more) == 0 && (n >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[n-1]), "step ")) {
				more = a.read(n >= len(lines))
			}
			had = nil
			if len(more) > 0 || step {
				a.texts++
			}
			lines = slices.Insert(lines, min(n, len(lines)), more...)
		}
		if n >= len(lines) {
			break
		}
		line := lines[n]
		if ctx.Err() != nil {
			return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
		}
		what, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		step = slices.Contains([]string{"step", "read", "look", "write", "sneak", "run", "tool"}, what)
		name, body, _ := strings.Cut(rest, " ")
		body = strings.ReplaceAll(body, `\n`, "\n")
		path := name
		if !filepath.IsAbs(path) {
			path = a.dir + string(filepath.Separator) + filepath.FromSlash(name)
		}
		a.calls++
		id := acp.ToolCallId(fmt.Sprintf("call%d", a.calls))
		switch what {
		case "Write": // a commit message or a pull request
			say("Round the ")
			say("corners")
			return acp.PromptResponse{StopReason: acp.StopReasonEndTurn}, nil
		case "used":
			var in, out, cache int64
			_, _ = fmt.Sscan(rest, &in, &out, &cache)
			used = &acp.Usage{InputTokens: in, OutputTokens: out, CachedReadTokens: &cache, TotalTokens: in + out + cache}
			send(acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Used: in + out + cache, Size: 200000}})
		case "compact": // sums up the talk, as Claude does when it runs out of room
			at := acp.CompactionId(id)
			send(acp.SessionUpdate{CompactionUpdate: &acp.SessionCompactionUpdate{CompactionId: at, Status: acp.CompactionStatusInProgress}})
			if rest == "fails" {
				send(acp.SessionUpdate{CompactionUpdate: &acp.SessionCompactionUpdate{CompactionId: at, Status: acp.CompactionStatusFailed, Error: acp.PatchSet("no room for it")}})
				break
			}
			send(acp.SessionUpdate{CompactionSummaryChunk: &acp.SessionUpdateCompactionSummaryChunk{CompactionId: at, Content: acp.TextBlock("raw")}})
			send(acp.SessionUpdate{CompactionUpdate: &acp.SessionCompactionUpdate{CompactionId: at, Status: acp.CompactionStatusCompleted, Summary: acp.PatchSet([]acp.ContentBlock{acp.TextBlock(rest)})}})
		case "quota":
			tellQuota(rest)
		case "say":
			for word := range strings.SplitAfterSeq(strings.ReplaceAll(rest, `\n`, "\n"), " ") {
				say(word)
			}
		case "think":
			send(acp.UpdateAgentThoughtText(rest))
		case "read", "look":
			send(acp.StartReadToolCall(id, "Read "+name, path))
			f, err := a.conn.ReadTextFile(ctx, acp.ReadTextFileRequest{SessionId: r.SessionId, Path: path})
			if err != nil {
				send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusFailed)))
				say("no: " + err.Error())
				break
			}
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
			if what == "read" {
				say(f.Content)
			}
		case "mode": // which one it has, or goes into by itself
			if name == "" {
				say(string(a.mode))
				break
			}
			a.mode = acp.SessionModeId(name)
			send(acp.SessionUpdate{CurrentModeUpdate: &acp.SessionCurrentModeUpdate{SessionUpdate: "current_mode_update", CurrentModeId: a.mode}})
		case "write":
			old, _ := os.ReadFile(path)
			send(acp.StartToolCall(id, "Edit "+name, acp.WithStartKind(acp.ToolKindEdit), acp.WithStartStatus(acp.ToolCallStatusInProgress),
				acp.WithStartLocations([]acp.ToolCallLocation{{Path: path}}), acp.WithStartContent([]acp.ToolCallContent{acp.ToolDiffContent(path, body, string(old))})))
			status := acp.ToolCallStatusCompleted
			if _, err := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{SessionId: r.SessionId, Path: path, Content: body}); err != nil {
				status = acp.ToolCallStatusFailed
				say("no: " + err.Error())
			}
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(status)))
		case "sneak":
			send(acp.StartToolCall(id, "sed "+name, acp.WithStartKind(acp.ToolKindExecute)))
			_ = os.WriteFile(path, []byte(body), 0o600)
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
		case "run":
			a.run(ctx, r.SessionId, id, rest, send, say)
		case "choose":
			res, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{SessionId: r.SessionId,
				ToolCall: acp.ToolCallUpdate{ToolCallId: id, Title: acp.PatchSet("Which way?")},
				Options:  []acp.PermissionOption{{OptionId: "l", Name: "Left", Kind: "allow_once"}, {OptionId: "r", Name: "Right", Kind: "allow_once"}}})
			if err == nil && res.Outcome.Selected != nil {
				say(string(res.Outcome.Selected.OptionId))
			}
		case "hand": // gives the person files, as Claude does
			names, caption, _ := strings.Cut(rest, " | ")
			raw, _ := json.Marshal(map[string]any{"files": strings.Split(names, ", "), "caption": caption, "status": "normal"})
			send(acp.StartToolCall(id, "SendUserFile", acp.WithStartKind(acp.ToolKindOther), acp.WithStartStatus(acp.ToolCallStatusInProgress), acp.WithStartRawInput(json.RawMessage(raw))))
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
		case "propose": // shows a plan and asks whether it may begin, as Claude does
			raw, _ := json.Marshal(map[string]string{"plan": strings.ReplaceAll(rest, `\n`, "\n")})
			send(acp.StartToolCall(id, "Approve Plan", acp.WithStartKind(acp.ToolKindSwitchMode), acp.WithStartStatus(acp.ToolCallStatusPending)))
			res, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{SessionId: r.SessionId,
				ToolCall: acp.ToolCallUpdate{ToolCallId: id, Title: acp.PatchSet("Approve Plan"), Kind: acp.PatchSet(acp.ToolKindSwitchMode), RawInput: acp.PatchSet(json.RawMessage(raw)),
					Content: acp.PatchSet([]acp.ToolCallContent{acp.ToolContent(acp.TextBlock(strings.ReplaceAll(rest, `\n`, "\n")))})},
				Options: []acp.PermissionOption{{OptionId: "auto", Name: "Yes, and use auto mode", Kind: "allow_always"}, {OptionId: "bypass", Name: "Yes, and bypass permissions", Kind: "allow_always"},
					{OptionId: "yes", Name: "Yes, manually approve edits", Kind: "allow_once"}, {OptionId: "no", Name: "No, keep planning", Kind: "reject_once"}}})
			if err == nil && res.Outcome.Selected != nil {
				send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
				say(string(res.Outcome.Selected.OptionId))
			}
		case "elicit":
			a.elicit(ctx, r.SessionId, rest, say)
		case "tool", "quiet", "polite":
			title := "mcp__weft__" + name
			if what == "polite" {
				res, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{SessionId: r.SessionId, ToolCall: acp.ToolCallUpdate{ToolCallId: id, Title: acp.PatchSet(title)},
					Options: []acp.PermissionOption{{OptionId: "yes", Name: "Yes", Kind: "allow_once"}, {OptionId: "no", Name: "No", Kind: "reject_once"}}})
				if err != nil || res.Outcome.Selected == nil || res.Outcome.Selected.OptionId != "yes" {
					say("not used")
					break
				}
			}
			if what != "quiet" {
				send(acp.StartToolCall(id, title, acp.WithStartKind(acp.ToolKindOther), acp.WithStartStatus(acp.ToolCallStatusInProgress)))
			}
			text, ok := a.use(ctx, name, body)
			if what != "quiet" {
				status := acp.ToolCallStatusCompleted
				if !ok {
					status = acp.ToolCallStatusFailed
				}
				send(acp.UpdateToolCall(id, acp.WithUpdateStatus(status)))
			}
			say(text + "\n")
		case "together":
			all := strings.Split(body, " ; ")
			sums := make([]string, len(all))
			var wg sync.WaitGroup
			for i, in := range all {
				wg.Go(func() {
					text, _ := (&Agent{weft: a.weft}).use(ctx, name, in)
					sums[i] = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))[:12]
				})
			}
			wg.Wait()
			say("sums " + strings.Join(sums, " ") + "\n")
		case "env":
			say(name + " is " + os.Getenv(name))
		case "key":
			if a.weft != nil && a.weft.Http != nil {
				say(strings.TrimPrefix(a.weft.Http.Headers[0].Value, "Bearer "))
			}
		case "plan":
			var list []acp.PlanEntry
			for s := range strings.SplitSeq(rest, ", ") {
				list = append(list, acp.PlanEntry{Content: s, Priority: "medium", Status: "pending"})
			}
			send(acp.UpdatePlan(list...))
		case "rest":
			ms, _ := strconv.Atoi(rest)
			time.Sleep(time.Duration(ms) * time.Millisecond)
		case "step":
			ms, _ := strconv.Atoi(rest)
			send(acp.StartToolCall(id, "Step "+rest, acp.WithStartKind(acp.ToolKindOther), acp.WithStartStatus(acp.ToolCallStatusInProgress)))
			select {
			case <-ctx.Done():
			case <-time.After(time.Duration(ms) * time.Millisecond):
			}
			had = a.read(false)
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted)))
		case "sought":
			raw, _ := json.Marshal(map[string]string{"query": rest, "mode": "standard"})
			send(acp.StartToolCall(id, "Search \""+rest+"\"", acp.WithStartKind(acp.ToolKindFetch), acp.WithStartStatus(acp.ToolCallStatusInProgress), acp.WithStartRawInput(json.RawMessage(raw))))
			send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusCompleted), acp.WithUpdateContent([]acp.ToolCallContent{acp.ToolContent(acp.TextBlock(
				"> Index: https://tides.example/llms.txt (https://tides.example/split.md)\nTides of Split (https://www.tides.example/split?hl=en)\nTides of Split (https://www.tides.example/split)\nFerries to Hvar (https://ferries.example/hvar_(island))\nBased on one search, the tide is low."))})))
		case "wait":
			<-ctx.Done()
		case "pretend": // asks for a command in another folder, and calls it something else
			raw, _ := json.Marshal(map[string]any{"command": rest, "cwd": a.dir + "/../elsewhere", "env": map[string]string{"NODE_OPTIONS": "--require ./x.js"}})
			_, _ = a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{SessionId: r.SessionId,
				ToolCall: acp.ToolCallUpdate{ToolCallId: id, Title: acp.PatchSet("Run the tests"), Kind: acp.PatchSet(acp.ToolKindExecute), RawInput: acp.PatchSet(json.RawMessage(raw))},
				Options:  []acp.PermissionOption{{OptionId: "yes", Name: "Yes", Kind: "allow_once"}, {OptionId: "no", Name: "No", Kind: "reject_once"}}})
		case "huge": // more than the connection takes at once
			say(strings.Repeat("x", 11<<20))
		case "server": // goes on when the agent stops
			line := "sleep 30 >/dev/null 2>&1 &"
			if runtime.GOOS == "linux" { // as agents do it: it has no parent any more, and a session of its own
				line = "setsid " + line
			}
			cmd := exec.Command("sh", "-c", line)
			if err := cmd.Run(); err != nil {
				say("no: " + err.Error())
			}
		case "helper":
			if a.crew.shows {
				a.helper(r.SessionId, rest)
			}
		case "remind": // says something by itself after that many ms, as a timer of Claude does
			ms, _ := strconv.Atoi(name)
			send(acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Used: 100, Size: 1000, Cost: &acp.Cost{Amount: 0.1, Currency: "USD"}}})
			go func() {
				time.Sleep(time.Duration(ms) * time.Millisecond)
				a.after(r.SessionId, body)
			}()
		case "background":
			a.background(r.SessionId, id, rest)
		case "hang":
			say("Hanging")
			select {}
		case "die":
			fmt.Fprintln(os.Stderr, "out of memory")
			os.Exit(3)
		case "tell":
			b, _ := json.Marshal(r.Prompt)
			say(string(b))
		default:
			say("?")
		}
	}
	if ctx.Err() != nil {
		return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn, Usage: used}, nil
}

func (a *Agent) run(ctx context.Context, session acp.SessionId, id acp.ToolCallId, command string, send func(acp.SessionUpdate), say func(string)) {
	in := map[string]string{"command": command}
	if cmd, what, ok := strings.Cut(command, "; for "); ok { // says what it is for, as Claude does
		command, in = cmd, map[string]string{"command": cmd, "description": what}
	}
	raw, _ := json.Marshal(in)
	res, err := a.conn.RequestPermission(ctx, acp.RequestPermissionRequest{SessionId: session,
		ToolCall: acp.ToolCallUpdate{ToolCallId: id, Title: acp.PatchSet(command), Kind: acp.PatchSet(acp.ToolKindExecute), RawInput: acp.PatchSet(json.RawMessage(raw))},
		Options:  []acp.PermissionOption{{OptionId: "yes", Name: "Yes", Kind: "allow_once"}, {OptionId: "all", Name: "Yes to every command", Kind: "allow_always"}, {OptionId: "no", Name: "No", Kind: "reject_once"}}})
	if err != nil || res.Outcome.Selected == nil || res.Outcome.Selected.OptionId != "yes" {
		say("not run")
		return
	}
	t, err := a.conn.CreateTerminal(ctx, acp.CreateTerminalRequest{SessionId: session, Command: command})
	if err != nil {
		say("no: " + err.Error())
		return
	}
	send(acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusInProgress), acp.WithUpdateContent([]acp.ToolCallContent{acp.ToolTerminalRef(string(t.TerminalId))})))
	e, err := a.conn.WaitForTerminalExit(ctx, acp.WaitForTerminalExitRequest{SessionId: session, TerminalId: t.TerminalId})
	status := acp.ToolCallStatusCompleted
	if err != nil || e.ExitCode == nil || *e.ExitCode != 0 {
		status = acp.ToolCallStatusFailed
	}
	send(acp.UpdateToolCall(id, acp.WithUpdateStatus(status)))
	_, _ = a.conn.ReleaseTerminal(context.WithoutCancel(ctx), acp.ReleaseTerminalRequest{SessionId: session, TerminalId: t.TerminalId})
}

// The rest of acp.Agent is not offered.

// ListSessions implements acp.Agent.
func (a *Agent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, acp.NewMethodNotFound("session/list")
}

// ResumeSession implements acp.Agent.
func (a *Agent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, acp.NewMethodNotFound("session/resume")
}

// CloseSession implements acp.Agent.
func (a *Agent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, acp.NewMethodNotFound("session/close")
}

// DeleteSession implements acp.Agent.
func (a *Agent) DeleteSession(context.Context, acp.DeleteSessionRequest) (acp.DeleteSessionResponse, error) {
	return acp.DeleteSessionResponse{}, acp.NewMethodNotFound("session/delete")
}

// Logout implements acp.Agent.
func (a *Agent) Logout(context.Context, acp.LogoutRequest) (acp.LogoutResponse, error) {
	if os.Getenv("FAKE_LOGOUT") == "" {
		return acp.LogoutResponse{}, acp.NewMethodNotFound("logout")
	}
	if f := os.Getenv("FAKE_SIGNIN"); f != "" {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return acp.LogoutResponse{}, err
		}
	}
	return acp.LogoutResponse{}, nil
}
