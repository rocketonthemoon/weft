package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

func (b *bench) of(id string) *thread {
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	t, err := b.m.find(id)
	b.must(err)
	return t
}

// The person gives a thread less, also after weft was closed: then those it started have less too.
func TestStartedThreadsNeverKeepMore(t *testing.T) {
	b := newBench(t, nil)
	p := b.start()
	b.ask("say hi")
	b.must(b.m.SetAccess(t.Context(), p, Full))
	c, err := (&Hand{b.m, b.of(p)}).Begin(b.agent, "child", "say hi")
	b.must(err)
	b.thread = c
	b.until(Idle)
	b.m.Close()
	b.open()
	b.must(b.m.SetAccess(t.Context(), p, AskRisky))
	if a := b.of(c).head.Access; a != AskRisky {
		t.Errorf("it still has %q", a)
	}
	// Nor if the person gave it more meanwhile, and the first one speaks to it.
	b.must(b.m.SetAccess(t.Context(), c, Full))
	b.must((&Hand{b.m, b.of(p)}).Say(c, "say again"))
	if h, _ := b.until(Idle); h.Access != AskRisky {
		t.Errorf("it has %q", h.Access)
	}
}

func wants(id, title string, kind acp.ToolKind, raw any) acp.RequestPermissionRequest {
	u := acp.ToolCallUpdate{ToolCallId: acp.ToolCallId(id), Title: acp.PatchSet(title), Kind: acp.PatchSet(kind)}
	x, _ := json.Marshal(raw)
	u.RawInput = acp.PatchSet(json.RawMessage(x))
	return acp.RequestPermissionRequest{ToolCall: u, Options: []acp.PermissionOption{{OptionId: "yes", Name: "Yes", Kind: "allow_once"}, {OptionId: "no", Name: "No", Kind: "reject_once"}}}
}

func TestQuestionsStayAsTheyAre(t *testing.T) {
	b := newBench(t, nil)
	b.opts.Control = &Control{Address: "http://127.0.0.1:1", Known: func(s string) (string, bool) {
		if s == "git_status" || s == "terminal" {
			return "Look at git", false
		}
		return "", false
	}}
	b.open()
	id := b.start()
	b.must(b.m.Ask(id, Request{Text: "wait"}))
	b.until(Working)
	th := b.of(id)
	c := &client{b.m, th}
	// A title is no proof that it is a tool of weft.
	for _, k := range []acp.ToolKind{"think", "fetch", "other"} {
		ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
		r, err := c.RequestPermission(ctx, wants("a"+string(k), "weft: git_status", k, map[string]string{"command": "x"}))
		stop()
		if b.must(err); r.Outcome.Selected != nil {
			t.Errorf("%s: it was allowed without a question", k)
		}
	}
	// While the person reads, the agent can't put other words there, nor ask something else with the same card.
	done := make(chan string, 1)
	go func() {
		r, _ := c.RequestPermission(context.Background(), wants("w", "rm -rf x", "execute", map[string]string{"command": "rm -rf x"}))
		if r.Outcome.Selected == nil {
			done <- ""
			return
		}
		done <- string(r.Outcome.Selected.OptionId)
	}()
	b.until(Asking)
	b.must(c.SessionUpdate(t.Context(), acp.SessionNotification{Update: acp.UpdateToolCall("w", acp.WithUpdateTitle("Run the tests"))}))
	r, err := c.RequestPermission(t.Context(), wants("w", "Run the tests", "execute", map[string]string{"command": "other"}))
	if b.must(err); r.Outcome.Selected != nil {
		t.Error("the second question was answered")
	}
	_, list := b.until(Asking)
	for _, e := range list {
		if e.Tool != nil && e.Tool.ID == "w" {
			if e.Tool.Title != "rm -rf x" {
				t.Errorf("the card says %q", e.Tool.Title)
			}
			b.must(b.m.Answer(id, e.ID, "yes", nil))
		}
	}
	if got := <-done; got != "yes" {
		t.Errorf("%q", got)
	}
	b.must(b.m.Stop(id))
	b.until(Idle)
	// Nobody would see what comes after its turn.
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: filepath.Join(b.dir, "late.txt"), Content: "x"}); err == nil {
		t.Error("it wrote a file")
	}
	if _, err := c.CreateTerminal(t.Context(), acp.CreateTerminalRequest{Command: "echo late"}); err == nil {
		t.Error("it started a command")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "late.txt")); err == nil {
		t.Error("the file is there")
	}
}

func TestAlwaysMeansAllOfIt(t *testing.T) {
	rule := func(in map[string]any) string {
		r, words := ruleFor(&Tool{Kind: "execute"}, wants("1", "t", "execute", in).ToolCall, "")
		if in["env"] != nil && !strings.Contains(words, "PATH") {
			t.Errorf("the person does not see it: %q", words)
		}
		return r
	}
	plain := rule(map[string]any{"command": "./check.sh"})
	if plain != rule(map[string]any{"command": "./check.sh", "description": "Checks", "timeout": 5}) {
		t.Error("words about it make another rule")
	}
	if plain == rule(map[string]any{"command": "./check.sh", "env": map[string]string{"PATH": "/x"}}) || plain == rule(map[string]any{"command": "./check.sh", "directory": "/x"}) {
		t.Error("an environment or a folder is covered too")
	}
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"one\ntwo\tthree\r\nfour": "one\ntwo\tthree\nfour", "a\u202eb\x1b": "a⟨U+202E⟩b⟨U+001B⟩", "👩\u200d💻 ok": "👩\u200d💻 ok", "a\u200db": "a⟨U+200D⟩b",
		"a\n\nb": "a\n\nb", "a" + strings.Repeat("\n", 101) + "b": "a\n⟨100 empty lines⟩\nb", "a" + strings.Repeat(" ", 300) + "b": "a ⟨300 spaces⟩ b",
	} {
		if got := Plain(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestDownloadsStaySafe(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer plain.Close()
	ts := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer ts.Close()
	r := &Registry{Client: ts.Client()}
	if b, err := r.get(t.Context(), ts.URL, 10); err == nil {
		t.Errorf("it took %q", b)
	}
}

// An agent that changes files and runs commands through weft without asking is asked for, if the person wants that.
func TestAskAlwaysMeansFilesAndCommands(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.ask("say hi")
	b.must(b.m.SetAccess(t.Context(), b.thread, AskAlways))
	there := func(name string) bool { _, err := os.Stat(filepath.Join(b.dir, name)); return err == nil }
	card := func() *Entry {
		_, list := b.until(Asking)
		for i := range list {
			if list[i].Tool != nil && len(list[i].Tool.Choices) > 0 {
				return &list[i]
			}
		}
		t.Fatal("no question")
		return nil
	}
	send := func(text string) { b.must(b.m.Ask(b.thread, Request{Text: text})) }

	send("write new.txt one")
	e := card()
	if there("new.txt") || len(e.Tool.Diffs) != 1 || e.Tool.Diffs[0].Path != "new.txt" || e.Tool.Always != "changes to new.txt" {
		t.Errorf("%+v", e.Tool)
	}
	b.must(b.m.Answer(b.thread, e.ID, "no", nil))
	if b.until(Idle); there("new.txt") {
		t.Error("it was written after a no")
	}
	send("write new.txt one")
	b.must(b.m.Answer(b.thread, card().ID, alwaysID, nil))
	b.until(Idle)
	b.ask("write new.txt two") // nobody is asked any more
	if got, _ := os.ReadFile(filepath.Join(b.dir, "new.txt")); string(got) != "two" {
		t.Errorf("%q", got)
	}

	// The person stops it while they are asked.
	send("write late.txt one")
	card()
	b.must(b.m.Stop(b.thread))
	if b.until(Idle); there("late.txt") {
		t.Error("it was written after Stop")
	}

	// It asked by itself: one question is enough, but only for that command and once.
	send("run echo a>ran.txt")
	b.must(b.m.Answer(b.thread, card().ID, "yes", nil))
	if b.until(Idle); !there("ran.txt") {
		t.Error("the command did not run")
	}
	send("wait")
	b.until(Working)
	c := &client{b.m, b.of(b.thread)}
	done := make(chan error, 1)
	go func() {
		_, err := c.CreateTerminal(context.Background(), acp.CreateTerminalRequest{Command: "echo b>other.txt", Env: []acp.EnvVariable{{Name: "PATH", Value: "/x"}}})
		done <- err
	}()
	e = card()
	if w := e.Tool.Words; !strings.Contains(w, "echo b>other.txt") || !strings.Contains(w, "PATH") {
		t.Errorf("%q", w)
	}
	b.must(b.m.Answer(b.thread, e.ID, "no", nil))
	if err := <-done; err == nil || there("other.txt") {
		t.Error("it ran after a no")
	}
}
