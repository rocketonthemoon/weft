package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/coder/acp-go-sdk"
)

func TestAStepThatOnlyNamesItsTool(t *testing.T) {
	m, th := &Manager{dir: t.TempDir()}, &thread{}
	for _, c := range []struct{ name, kind, in, title, is string }{
		{"bash", "other", `{"command":"git push","description":"Push"}`, "git push", "execute"},
		{"write", "", `{"file_path":"a/b.txt","content":"x"}`, "write a/b.txt", "edit"},
		{"grep", "other", `{"pattern":"x y"}`, "grep x y", "search"},
		{"web_search", "other", `{"query":"weft"}`, "web_search: weft", "fetch"},
		{"todo_write", "other", `{"todos":[]}`, "todo_write", "other"},
		{"Read the plan", "other", `{"path":"plan.md"}`, "Read the plan", "other"},
		{"write", "execute", `{"command":"x"}`, "write", "execute"},
		{"mcp__other__run", "other", `{"command":"x"}`, "mcp__other__run", "other"},
	} {
		e := &Entry{Tool: &Tool{}}
		set := acp.ToolCallUpdate{Title: acp.PatchSet(c.name), RawInput: acp.PatchSet(json.RawMessage(c.in))}
		if c.kind != "" {
			set.Kind = acp.PatchSet(acp.ToolKind(c.kind))
		}
		m.patch(th, e, set, nil)
		m.patch(th, e, acp.ToolCallUpdate{Title: acp.PatchSet(c.name), Status: acp.PatchSet(acp.ToolCallStatusInProgress)}, nil)
		if e.Tool.Title != c.title || e.Tool.Kind != c.is {
			t.Errorf("%s %s: %q, %s", c.name, c.in, e.Tool.Title, e.Tool.Kind)
		}
	}
	// What a command is for shows beside it, never in its place, and can't hide how it is written.
	said := &Entry{Tool: &Tool{}}
	m.patch(th, said, acp.ToolCallUpdate{Title: acp.PatchSet("rm -r x"), Kind: acp.PatchSet(acp.ToolKindExecute), RawInput: acp.PatchSet(json.RawMessage(`{"command":"rm -r x","description":" List\n the\u202e files "}`))}, nil)
	if said.Tool.Command != "rm -r x" || said.Tool.About != "List the⟨U+202E⟩ files" {
		t.Errorf("%q, %q", said.Tool.Command, said.Tool.About)
	}
	// The input can come bit by bit.
	e := &Entry{Tool: &Tool{}}
	for _, in := range []string{`{}`, `{"command":"git"}`, `{"command":"git push"}`} {
		m.patch(th, e, acp.ToolCallUpdate{Title: acp.PatchSet("bash"), RawInput: acp.PatchSet(json.RawMessage(in))}, nil)
	}
	if e.Tool.Title != "git push" {
		t.Error(e.Tool.Title)
	}
}

func TestWhyAnAgentAsks(t *testing.T) {
	for in, want := range map[string]string{
		`{"command":"x","justification":"Save\n it","sandbox_permissions":"danger-full-access"}`: "Save it outside",
		`{"command":"x","reason":"To \u202e see","sandbox_permissions":"use_default"}`:           "To ⟨U+202E⟩ see",
		`{"command":"x","reason":5}`: "",
		`[]`:                         "",
	} {
		why, outside := reason(json.RawMessage(in))
		if outside {
			why += " outside"
		}
		if why != want {
			t.Errorf("%s: %q", in, why)
		}
	}
}

// Who puts a missing key into the settings of an agent goes on in the same thread.
func TestChangedSettingsCountAtOnce(t *testing.T) {
	b := newBench(t, map[string]string{"FAKE_MEMORY": t.TempDir() + "/session"})
	b.start()
	if s := b.ask("env FAKE_KEY"); !strings.HasSuffix(s, "is ") {
		t.Fatal(s)
	}
	c, err := b.opts.Agents.Get(b.agent)
	b.must(err)
	c.Name = "Other"
	_, err = b.opts.Agents.Save(t.Context(), c, nil)
	b.must(err)
	first := b.of(b.thread).proc
	b.ask("tell")
	if b.of(b.thread).proc != first {
		t.Error("another name started it again")
	}
	c.Env["FAKE_KEY"] = "there"
	_, err = b.opts.Agents.Save(t.Context(), c, nil)
	b.must(err)
	if s := b.ask("env FAKE_KEY"); !strings.HasSuffix(s, "is there") {
		t.Error(s)
	}
	_, list := b.until(Idle)
	for _, e := range list {
		if e.Type == "note" {
			t.Error("it forgot the thread: " + e.Text)
		}
	}
}
