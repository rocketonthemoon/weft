package fakeagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// crew is what the fake agent does behind the talk: subagents, and commands in the background.
type crew struct {
	shows bool // the program shows subagents by themselves
	stops map[acp.SessionId]context.CancelFunc
}

func tells(v any) (u acp.SessionUpdate) {
	b, _ := json.Marshal(v)
	if err := json.Unmarshal(b, &u); err != nil {
		panic(err)
	}
	return u
}

type obj = map[string]any

// helper starts a subagent that works for a while. Lines that it does are after "; ": "note TEXT", "write PATH TEXT" or "elicit".
func (a *Agent) helper(session acp.SessionId, rest string) {
	parts := strings.Split(rest, "; ")
	first, name, _ := strings.Cut(parts[0], " ")
	ms, _ := strconv.Atoi(first)
	a.calls++
	child := acp.SessionId(fmt.Sprintf("%s-sub%d", session, a.calls))
	ctx, stop := context.WithCancel(context.Background())
	a.mid.Lock()
	if a.crew.stops == nil {
		a.crew.stops = map[acp.SessionId]context.CancelFunc{}
	}
	a.crew.stops[child] = stop
	a.mid.Unlock()
	send := func(to acp.SessionId, v any) {
		_ = a.conn.SessionUpdate(context.Background(), acp.SessionNotification{SessionId: to, Update: tells(v)})
	}
	letter := func(from, to acp.SessionId, id, text string) {
		for _, s := range []acp.SessionId{session, child} {
			send(s, obj{"sessionUpdate": "session_message", "messageId": id, "senderSessionId": from, "recipientSessionId": to, "content": []obj{{"type": "text", "text": text}}})
		}
	}
	send(session, obj{"sessionUpdate": "subagent_update", "sessionId": child, "title": name, "description": "general-purpose", "capabilities": obj{"cancel": obj{}}, "state": obj{"state": "running"}})
	letter(session, child, "task"+string(child), "Your work: "+name)
	go func() {
		defer stop()
		send(child, obj{"sessionUpdate": "available_commands_update", "availableCommands": []obj{}})
		send(child, obj{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": obj{"type": "text", "text": name + " begins. "}})
		for i, p := range parts[1:] {
			what, body, _ := strings.Cut(p, " ")
			id := fmt.Sprintf("s%d", i)
			switch what {
			case "note":
				send(child, obj{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": obj{"type": "text", "text": body}})
			case "elicit":
				a.elicit(ctx, child, body, func(s string) {
					send(child, obj{"sessionUpdate": "agent_message_chunk", "messageId": "m1", "content": obj{"type": "text", "text": s}})
				})
			case "write":
				path, text, _ := strings.Cut(body, " ")
				path = filepath.Join(a.dir, filepath.FromSlash(path))
				send(child, obj{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Write " + filepath.Base(path), "kind": "edit", "status": "in_progress", "locations": []obj{{"path": path}}})
				_, err := a.conn.WriteTextFile(ctx, acp.WriteTextFileRequest{SessionId: child, Path: path, Content: text})
				is := "completed"
				if err != nil {
					is = "failed"
				}
				send(child, obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": is})
			}
		}
		send(child, obj{"sessionUpdate": "tool_call", "toolCallId": "long", "title": "Look around", "kind": "search", "status": "in_progress"})
		select {
		case <-ctx.Done():
			send(session, obj{"sessionUpdate": "subagent_update", "sessionId": child, "state": obj{"state": "idle", "stopReason": "cancelled"}})
		case <-time.After(time.Duration(ms) * time.Millisecond):
			send(child, obj{"sessionUpdate": "tool_call_update", "toolCallId": "long", "status": "completed"})
			letter(child, session, "report"+string(child), name+" found it.")
			send(session, obj{"sessionUpdate": "subagent_update", "sessionId": child, "state": obj{"state": "idle", "stopReason": "end_turn"}})
		}
		a.after(session, name+" is back.")
	}()
}

// after is what the agent says by itself, when something behind the talk ended.
func (a *Agent) after(session acp.SessionId, text string) {
	time.Sleep(50 * time.Millisecond)
	for _, v := range []obj{
		{"sessionUpdate": "agent_message_chunk", "messageId": "after" + text, "content": obj{"type": "text", "text": text}},
		{"sessionUpdate": "usage_update", "used": 100, "size": 1000, "cost": obj{"amount": 0.1, "currency": "USD"}},
	} {
		_ = a.conn.SessionUpdate(context.Background(), acp.SessionNotification{SessionId: session, Update: tells(v)})
	}
}

// background starts a command that goes on after the turn. It prints a line at once, and ends with a code.
func (a *Agent) background(session acp.SessionId, id acp.ToolCallId, rest string) {
	first, rest, _ := strings.Cut(rest, " ")
	code, command, _ := strings.Cut(rest, " ")
	ms, _ := strconv.Atoi(first)
	send := func(v any) {
		_ = a.conn.SessionUpdate(context.Background(), acp.SessionNotification{SessionId: session, Update: tells(v)})
	}
	dir, _ := os.MkdirTemp("", "weft-fake")
	file := filepath.Join(dir, "task1.output")
	_ = os.WriteFile(file, []byte("begins\n"), 0o600)
	send(obj{"sessionUpdate": "tool_call", "toolCallId": id, "title": command, "kind": "execute", "status": "pending",
		"rawInput": obj{"command": command, "run_in_background": true}, "content": []obj{{"type": "terminal", "terminalId": id}}})
	send(obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "_meta": obj{"claudeCode": obj{"toolResponse": obj{"backgroundTaskId": "task1", "backgroundOutputPath": file}}}})
	send(obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed", "_meta": obj{"terminal_output_delta": obj{"terminal_id": id, "data": "Command running in background with ID: task1"}}})
	go func() {
		time.Sleep(time.Duration(ms) * time.Millisecond)
		out := "begins\nends\n"
		if code != "0" {
			out += "\n[exited with code " + code + "]\n"
		}
		send(obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "_meta": obj{"terminal_output": obj{"terminal_id": id, "data": out}}})
		send(obj{"sessionUpdate": "tool_call_update", "toolCallId": id, "_meta": obj{"terminal_exit": obj{"terminal_id": id, "exit_code": nil, "signal": nil}}})
		_ = os.RemoveAll(dir)
		a.after(session, command+" is over.")
	}()
}
