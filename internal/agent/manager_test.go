package agent

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
	"github.com/rocketonthemoon/weft/internal/agent/fakeagent"
	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/zalando/go-keyring"
)

// The test program is also the agent.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_AGENT") != "" {
		fakeagent.Run()
		return
	}
	keyring.MockInit()
	os.Exit(m.Run())
}

type bench struct {
	*testing.T
	dir    string
	agent  string
	thread string
	m      *Manager
	store  *store.Store
	opts   Options
}

func newBench(t *testing.T, env map[string]string) *bench {
	t.Helper()
	b := &bench{T: t, dir: t.TempDir()}
	state := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(state, "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	b.store = st
	p, err := st.OpenProject(t.Context(), b.dir)
	if err != nil {
		t.Fatal(err)
	}
	agents := &Agents{Store: st}
	set := map[string]string{"FAKE_AGENT": "1"}
	for k, v := range env {
		set[k] = v
	}
	c, err := agents.Save(t.Context(), Config{Name: "Fake", Command: os.Args[0], Env: set}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.agent = c.ID
	b.opts = Options{Dir: b.dir, UndoGit: filepath.Join(state, "undo"), Project: p.ID, Store: st, Book: history.Open(st, p.ID, b.dir, filepath.Join(state, "history")), Agents: agents, Send: func(string, any) {}}
	b.open()
	t.Cleanup(func() { b.m.Close(); _ = st.Close() })
	return b
}

func (b *bench) open() {
	b.Helper()
	m, err := Open(b.Context(), b.opts)
	if err != nil {
		b.Fatal(err)
	}
	b.m = m
}

func (b *bench) must(err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

func (b *bench) start() string {
	b.Helper()
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	b.until(Idle)
	return h.ID
}

func (b *bench) until(status string) (Head, []Entry) {
	b.Helper()
	var h Head
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var raw []json.RawMessage
		var err error
		h, raw, err = b.m.Read(b.Context(), b.thread)
		b.must(err)
		if h.Status == status {
			list := make([]Entry, len(raw))
			for i := range raw {
				b.must(json.Unmarshal(raw[i], &list[i]))
			}
			return h, list
		}
	}
	b.Fatalf("never became %s: %+v", status, h)
	return h, nil
}

// ask sends a request, waits for the end and returns the last entry's text.
func (b *bench) ask(text string) string {
	b.Helper()
	b.must(b.m.Ask(b.thread, Request{Text: text}))
	_, list := b.until(Idle)
	return list[len(list)-1].Text
}

func (b *bench) write(name, text string) {
	b.Helper()
	f := filepath.Join(b.dir, name)
	b.must(os.MkdirAll(filepath.Dir(f), 0o755))
	b.must(os.WriteFile(f, []byte(text), 0o644))
}

func (b *bench) is(name, want string) {
	b.Helper()
	got, err := os.ReadFile(filepath.Join(b.dir, name))
	if err != nil {
		got = []byte("(none)")
	}
	if string(got) != want {
		b.Errorf("%s = %q, want %q", name, got, want)
	}
}

func (b *bench) files() string {
	b.Helper()
	h, _, err := b.m.Read(b.Context(), b.thread)
	b.must(err)
	var out []string
	for _, f := range h.Files {
		out = append(out, f.Kind+" "+f.Path)
	}
	return strings.Join(out, ", ")
}

func TestAConversation(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.write("a.txt", "one\ntwo\n")
	b.start()
	if got := b.ask("think hm\nplan first, second\nread a.txt\nsay and that is all"); got != "and that is all" {
		t.Errorf("answer %q", got)
	}
	h, list := b.until(Idle)
	var kinds []string
	for _, e := range list {
		kinds = append(kinds, e.Type)
	}
	if want := []string{"user", "thought", "plan", "tool", "text", "text"}; !reflect.DeepEqual(kinds, want) { // two messages
		t.Errorf("entries %v", kinds)
	}
	if list[3].Tool.Status != "completed" || list[3].Tool.Files[0].Path != "a.txt" || len(list[2].Plan) != 2 {
		t.Errorf("%+v", list)
	}
	if h.Title != "think hm plan first, second read a.txt say and that is all" || len(h.Commands) != 1 || !h.Images {
		t.Errorf("%+v", h)
	}
	b.must(b.m.SetOption(t.Context(), b.thread, "model", "large"))
	b.must(b.m.SetOption(t.Context(), b.thread, "mode", "auto"))
	h, _ = b.until(Idle)
	if len(h.Options) != 3 || h.Options[0].Value != "auto" || h.Options[2].Value != "large" || h.Options[1].Category != "thought_level" {
		t.Errorf("%+v", h.Options)
	}

	// All that belongs to a request arrives.
	b.must(b.m.Ask(b.thread, Request{Text: "tell", Images: []Image{{Data: "aGk=", Mime: "image/png"}}, Files: []string{"a.txt", "../x"},
		About: &About{Page: "/trips", Address: "/trips?x=1", Element: "row 1043", Source: "TripRow.tsx"}}))
	_, list = b.until(Idle)
	got := list[len(list)-1].Text
	for _, want := range []string{"aGk=", "/trips?x=1", "row 1043", "TripRow.tsx", "file://", "a.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in %s", want, got)
		}
	}
	if strings.Contains(got, "../x") {
		t.Error("a file outside went along")
	}

	// Several marked places, each with its own picture right behind it.
	b.must(b.m.Ask(b.thread, Request{Text: "tell", Marks: []Mark{
		{About: About{Page: "/trips", Element: "row 1043", Source: "TripRow.tsx"}, Label: "Row", Image: &Image{Data: "b25l", Mime: "image/png"}},
		{About: About{Page: "/prices", Element: "the total"}, Label: "Text", Image: &Image{Data: "dHdv", Mime: "image/png"}},
	}}))
	_, list = b.until(Idle)
	got = list[len(list)-1].Text
	at := -1
	for _, want := range []string{"Place 1 of 2", "/trips", "row 1043", "TripRow.tsx", "b25l", "Place 2 of 2", "/prices", "the total", "dHdv"} {
		if next := strings.Index(got, want); next <= at {
			t.Errorf("%q is not in its place in %s", want, got)
		} else {
			at = next
		}
	}
	if e := list[len(list)-2]; len(e.Marks) != 2 || e.Marks[1].Label != "Text" || e.Marks[1].Image == nil {
		t.Errorf("the thread does not have the marks: %+v", e)
	}
}

func TestFilesStayInside(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	out := t.TempDir()
	b.must(os.WriteFile(filepath.Join(out, "secret"), []byte("SECRET"), 0o600))
	b.write("a.txt", "x")
	links := os.Symlink(out, filepath.Join(b.dir, "link")) == nil
	b.start()
	try := []string{filepath.Join(out, "secret"), "../" + filepath.Base(out) + "/secret", "a.txt/../../" + filepath.Base(out) + "/secret"}
	if links {
		try = append(try, "link/secret")
	}
	for _, p := range try {
		if got := b.ask("read " + p); !strings.HasPrefix(got, "no: ") || strings.Contains(got, "SECRET") {
			t.Errorf("read %s: %q", p, got)
		}
		if got := b.ask("write " + p + " owned"); !strings.HasPrefix(got, "no: ") {
			t.Errorf("write %s: %q", p, got)
		}
	}
	if got := b.ask("write .git/hooks/pre-commit owned"); !strings.HasPrefix(got, "no: ") {
		t.Errorf("write into .git: %q", got)
	}
	if s, _ := os.ReadFile(filepath.Join(out, "secret")); string(s) != "SECRET" {
		t.Error("the file outside changed")
	}
}

func TestPermission(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	answer := func(kind string) *Tool {
		t.Helper()
		_, list := b.until(Asking)
		e := list[len(list)-1]
		i := slices.IndexFunc(e.Tool.Choices, func(c Choice) bool { return c.Kind == kind })
		if i < 0 {
			t.Fatalf("no %s in %+v", kind, e.Tool)
		}
		b.must(b.m.Answer(b.thread, e.ID, e.Tool.Choices[i].ID, nil))
		return e.Tool
	}
	command := "echo x>made"
	b.must(b.m.Ask(b.thread, Request{Text: "run " + command}))
	if x := answer("reject_once"); x.Always != command {
		t.Errorf("always would cover %q", x.Always)
	}
	_, list := b.until(Idle)
	b.is("made", "(none)")
	if list[1].Tool.Status != "rejected" {
		t.Errorf("%+v", list[1].Tool)
	}

	b.must(b.m.Ask(b.thread, Request{Text: "run " + command}))
	answer("allow_always")
	b.until(Idle)
	if _, err := os.Stat(filepath.Join(b.dir, "made")); err != nil {
		t.Error("an allowed command did not run")
	}
	b.ask("run " + command) // does not ask any more
	// But anything else does, however alike.
	b.must(b.m.Ask(b.thread, Request{Text: "run " + command + " && echo more"}))
	x := answer("allow_once")
	_, list = b.until(Idle)
	if last := list[len(list)-1]; x.Always == command || last.Tool.Output != "more\n" && last.Tool.Output != "more\r\n" || last.Tool.Status != "completed" {
		t.Errorf("%+v", last.Tool)
	}

	b.must(b.m.Ask(b.thread, Request{Text: "choose"}))
	_, list = b.until(Asking)
	e := list[len(list)-1]
	if len(e.Tool.Choices) != 2 || e.Tool.Choices[1].Name != "Right" {
		t.Errorf("%+v", e.Tool)
	}
	if err := b.m.Answer(b.thread, e.ID, "r", &Request{Text: "say other"}); err == nil {
		t.Error("words went with an answer that is no no")
	}
	b.must(b.m.Answer(b.thread, e.ID, "r", nil))
	if _, list = b.until(Idle); list[len(list)-1].Text != "r" {
		t.Errorf("%+v", list[len(list)-1])
	}

	// A no with words: the agent hears them right after its turn, before what waited already.
	b.must(b.m.Ask(b.thread, Request{Text: "run echo y>made"}))
	b.until(Asking)
	b.must(b.m.Ask(b.thread, Request{Text: "say later"}))
	_, list = b.until(Asking)
	e = list[len(list)-1]
	b.must(b.m.Answer(b.thread, e.ID, e.Tool.Choices[len(e.Tool.Choices)-1].ID, &Request{Text: "say instead"}))
	var texts []string
	for range 200 {
		h, now := b.until(Idle)
		if texts = nil; len(h.Queue) > 0 {
			time.Sleep(20 * time.Millisecond)
			continue
		}
		for _, e := range now[len(list):] {
			texts = append(texts, e.Type+" "+e.Text)
		}
		if slices.Contains(texts, "text later") {
			break
		}
	}
	if i, j := slices.Index(texts, "user say instead"), slices.Index(texts, "user say later"); i < 0 || j < i {
		t.Errorf("%q", texts)
	}
}

func TestKeepRejectUndo(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	b.write("a", "1\n2\n3\n4\n5\n")
	b.write("b", "old")
	b.write("mine", "mine")
	b.start()
	b.ask(`write a ONE\n2\n3\n4\nFIVE\n` + "\nwrite new/file hello\nsneak b agent")
	if got := b.files(); got != "changed a, changed b, added new/file" {
		t.Fatal(got)
	}
	// Reject one change of two: the other stays. Then undo the turn.
	list, err := b.m.Review(ctx, b.thread)
	b.must(err)
	if len(list[0].Hunks) != 2 {
		t.Fatalf("%+v", list[0])
	}
	b.must(b.m.Hunk(ctx, b.thread, "a", list[0].Rev, 0, false))
	b.is("a", "1\n2\n3\n4\nFIVE\n")
	if err := b.m.Hunk(ctx, b.thread, "a", list[0].Rev, 0, false); err == nil {
		t.Error("a change was rejected that the person did not look at")
	}
	if got := b.ask("tell"); !strings.Contains(got, "rejected a part of your changes to a.") {
		t.Errorf("the agent was not told: %s", got)
	}
	b.write("mine", "changed by the person")
	b.ask("write a 9\nwrite b two")
	left, err := b.m.Undo(ctx, b.thread, 1)
	if err != nil || left != nil {
		t.Fatal(left, err)
	}
	b.is("a", "1\n2\n3\n4\n5\n")
	b.is("b", "old")
	b.is("new/file", "(none)")
	b.is("mine", "changed by the person")
	if got := b.files(); got != "" {
		t.Error(got)
	}
	if _, err := b.m.Undo(ctx, b.thread, 1); err == nil {
		t.Error("undid twice")
	}

	// Undo only the later request, and keep what the person did since.
	b.ask("write a A\nwrite b B")
	_, entries := b.until(Idle)
	b.ask("write a AA\nwrite b BB\nwrite c C")
	_, entries2 := b.until(Idle)
	second := entries2[len(entries)].ID
	b.write("b", "the person's")
	left, err = b.m.Undo(ctx, b.thread, second)
	if err != nil || !reflect.DeepEqual(left, []string{"b"}) {
		t.Fatal(left, err)
	}
	b.is("a", "A")
	b.is("b", "the person's")
	b.is("c", "(none)")
	left, err = b.m.Reject(ctx, b.thread, "")
	if err != nil || !reflect.DeepEqual(left, []string{"b"}) {
		t.Fatal(left, err)
	}
	b.is("a", "1\n2\n3\n4\n5\n")
	b.must(b.m.Keep(ctx, b.thread, ""))
	b.is("b", "the person's")
	if got := b.files(); got != "" {
		t.Error(got)
	}
}

func TestBringBackWhatWasRejected(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	b.write("a", "1")
	b.start()
	b.ask("write a 2\nwrite new/file hello")
	before := b.files()
	reject := func() {
		t.Helper()
		if left, err := b.m.Reject(ctx, b.thread, ""); err != nil || left != nil {
			t.Fatal(left, err)
		}
		b.is("a", "1")
		b.is("new/file", "(none)")
	}
	reject()
	b.must(b.m.Unreject(ctx, b.thread))
	b.is("a", "2")
	b.is("new/file", "hello")
	if got := b.files(); got != before {
		t.Errorf("files %q, were %q", got, before)
	}
	if b.m.Unreject(ctx, b.thread) == nil {
		t.Error("brought back twice")
	}
	if got := b.ask("tell"); strings.Contains(got, "rejected") {
		t.Errorf("the agent was told: %s", got)
	}
	// It can still be undone, and rejected again.
	reject()
	b.write("a", "mine")
	if b.m.Unreject(ctx, b.thread) == nil {
		t.Error("the person's text was written over")
	}
	b.is("a", "mine")
	b.is("new/file", "(none)")
	b.write("a", "1")
	b.ask("say on")
	if b.m.Unreject(ctx, b.thread) == nil {
		t.Error("brought back after another request")
	}
}

func TestKeepOnePlace(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	b.write("a", "1\n2\n3\n")
	b.start()
	b.ask(`write a ONE\n2\nTHREE\n` + "\nwrite n x")
	list, err := b.m.Review(ctx, b.thread)
	b.must(err)
	b.must(b.m.Hunk(ctx, b.thread, "a", list[0].Rev, 0, true))
	b.is("a", "ONE\n2\nTHREE\n")
	b.must(b.m.Hunk(ctx, b.thread, "n", list[1].Rev, 0, false))
	b.is("n", "(none)")
	if left, err := b.m.Reject(ctx, b.thread, "a"); err != nil || left != nil {
		t.Fatal(left, err)
	}
	b.is("a", "ONE\n2\n3\n") // what was kept is kept
}

func TestStopAndQueue(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.write("a", "1")
	b.start()
	b.ask("write a first")
	b.must(b.m.Ask(b.thread, Request{Text: "write a second\nwait"}))
	b.must(b.m.Ask(b.thread, Request{Text: "say later"}))
	h, _ := b.until(Working)
	if len(h.Queue) != 1 || h.Queue[0].Text != "say later" {
		t.Errorf("queue %v", h.Queue)
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if s, _ := os.ReadFile(filepath.Join(b.dir, "a")); string(s) == "second" {
			break
		}
	}
	b.must(b.m.Stop(b.thread))
	h, list := b.until(Idle)
	b.is("a", "second") // stopping takes nothing back, least of all what an earlier request did
	if list[len(list)-1].Type != "note" || len(h.Queue) != 1 {
		t.Errorf("%+v %+v", h, list[len(list)-1])
	}
	b.must(b.m.SendNow(b.thread, h.Queue[0].ID))
	if _, list := b.until(Idle); list[len(list)-1].Text != "later" {
		t.Errorf("%+v", list[len(list)-1])
	}
}

func TestAnAgentThatDiesOrHangs(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_MEMORY": filepath.Join(t.TempDir(), "memory")})
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "die"}))
	h, _ := b.until(Broken)
	if !strings.Contains(h.Problem, "out of memory") {
		t.Errorf("%q", h.Problem)
	}
	if got := b.ask("say again"); got != "again" {
		t.Errorf("%q", got)
	}
	b.must(b.m.Ask(b.thread, Request{Text: "hang"}))
	time.Sleep(200 * time.Millisecond)
	b.must(b.m.Stop(b.thread))
	b.until(Idle)
	if got := b.ask("say back"); got != "back" {
		t.Errorf("%q", got)
	}
}

func TestThreadsStay(t *testing.T) {
	t.Parallel()
	for _, memory := range []bool{true, false} {
		env := map[string]string{}
		if memory {
			env["FAKE_MEMORY"] = filepath.Join(t.TempDir(), "memory")
		}
		b := newBench(t, env)
		b.write("a", "1")
		b.start()
		b.ask("write a 2")
		b.m.Close()
		b.open()
		if l := b.m.List(); len(l) != 1 || l[0].Title != "write a 2" {
			t.Fatalf("%+v", l)
		}
		if got := b.files(); got != "changed a" {
			t.Errorf("files %q", got)
		}
		b.ask("say on")
		_, list := b.until(Idle)
		forgot := slices.ContainsFunc(list, func(e Entry) bool { return e.Type == "note" })
		told := slices.ContainsFunc(list, func(e Entry) bool { return strings.Contains(e.Text, "before") })
		if forgot == memory || told {
			t.Errorf("memory %v: %+v", memory, list)
		}
		if _, err := b.m.Reject(t.Context(), b.thread, "a"); err != nil {
			t.Fatal(err)
		}
		b.is("a", "1")
		b.must(b.m.Remove(t.Context(), b.thread))
		b.m.Close()
		b.open()
		if l := b.m.List(); len(l) != 0 {
			t.Errorf("%+v", l)
		}
	}
}

// Not parallel: a program that another test starts meanwhile holds a copy of the agent's input until it runs. Then what is
// sent to an agent that listens no more does not fail, and nobody reads it.
func TestAgentEndsBeforeItGetsTheMessage(t *testing.T) {
	for _, after := range []string{"1", "2"} { // before its session is opened, and before the first message
		b := newBench(t, map[string]string{"FAKE_FAINT": filepath.Join(t.TempDir(), "once"), "FAKE_FAINT_AFTER": after})
		b.write("a", "1")
		b.start()
		b.ask("write a 2")
		b.is("a", "2")
		_, list := b.until(Idle)
		if n := len(slices.DeleteFunc(list, func(e Entry) bool { return e.Type != "user" })); n != 1 {
			t.Errorf("after %s: the message is there %d times", after, n)
		}
	}
}

func TestTwoThreadsAtOnce(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.write("a", "1")
	b.write("b", "1")
	one := b.start()
	two := b.start()
	b.must(b.m.Ask(two, Request{Text: "write b two\nsneak c two\nwait"}))
	b.must(b.m.Ask(one, Request{Text: "write a one\nwait"}))
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) { // a busy Windows takes long to start two programs
		x, _ := os.ReadFile(filepath.Join(b.dir, "a"))
		y, _ := os.ReadFile(filepath.Join(b.dir, "c"))
		if string(x) == "one" && string(y) == "two" {
			break
		}
	}
	b.must(b.m.Stop(one))
	b.must(b.m.Stop(two))
	b.thread = one
	_, list := b.until(Idle)
	if got := b.files(); got != "changed a" {
		t.Errorf("one: %q, and it said %q", got, list[len(list)-1].Text)
	}
	b.thread = two
	b.until(Idle)
	if got := b.files(); got != "changed b, added c" {
		t.Errorf("two: %q", got)
	}
}

func TestSignIn(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_SIGNIN": filepath.Join(t.TempDir(), "in")})
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	if h, _ = b.until(SignIn); len(h.Ways) != 1 {
		t.Fatalf("%+v", h)
	}
	b.must(b.m.Ask(b.thread, Request{Text: "say hello"}))
	b.must(b.m.SignIn(b.thread, "easy"))
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, list := b.until(Idle)
		if len(list) == 2 && list[1].Text == "hello" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%+v", list)
		}
	}
}

// A subscription: the agent says only at the first request that it wants a sign-in, and that happens in a terminal.
func TestSignInWithTerminal(t *testing.T) {
	t.Setenv("BROWSER", "")
	in := filepath.Join(t.TempDir(), "in")
	b := newBench(t, map[string]string{"FAKE_SIGNIN": in, "FAKE_LATE": "1"})
	b.m.Close()
	code, ran := 1, make(chan []string, 2)
	b.opts.Terminal = func(name, command string, args, env []string, done func(int)) error {
		if name != "Sign in to Fake" || slices.Contains(env, "BROWSER=none") {
			t.Errorf("%s, with a browser: %v", name, !slices.Contains(env, "BROWSER=none"))
		}
		if h, _, _ := b.m.Read(t.Context(), b.thread); h.Signing != "terminal" {
			t.Errorf("signing in: %q", h.Signing)
		}
		if code == 0 {
			b.must(os.WriteFile(in, nil, 0o600))
		}
		ran <- args
		go done(code)
		return nil
	}
	b.open()
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	b.until(Idle)
	b.must(b.m.Ask(b.thread, Request{Text: "say hello"}))
	b.until(SignIn)
	b.must(b.m.SignIn(b.thread, "term"))
	if args := <-ran; !slices.Equal(args, []string{"--login"}) {
		t.Errorf("args %q", args)
	}
	if h, _ = b.until(SignIn); h.Problem == "" || h.Signing != "" {
		t.Errorf("after a sign-in that did not finish: %+v", h)
	}
	code = 0
	b.must(b.m.SignIn(b.thread, "term"))
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		_, list := b.until(Idle)
		if len(list) == 2 && list[1].Text == "hello" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the request that waited: %+v", list)
		}
	}
}

// Nobody comes back from the browser: the person can give up, and try again.
func TestSignInGivenUp(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{"FAKE_SIGNIN": filepath.Join(t.TempDir(), "in"), "FAKE_SLOW": "1"})
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	b.until(SignIn)
	for range 2 {
		b.must(b.m.SignIn(b.thread, "easy"))
		if h, _, _ := b.m.Read(t.Context(), b.thread); h.Signing != "browser" {
			t.Errorf("signing in: %+v", h)
		}
		b.must(b.m.SignIn(b.thread, ""))
		if h, _ := b.until(SignIn); h.Signing != "" || h.Problem != "" {
			t.Errorf("after giving up: %+v", h)
		}
	}
}

func TestTerminalAuthArgsAndRetry(t *testing.T) {
	t.Parallel()
	if got := terminalAuthArgs([]string{"--acp"}, []string{"login"}); !slices.Equal(got, []string{"login"}) {
		t.Fatalf("expected --acp stripped: %q", got)
	}
	if got := terminalAuthArgs([]string{"-y", "@pkg/agent", "acp"}, []string{"auth", "login"}); !slices.Equal(got, []string{"-y", "@pkg/agent", "auth", "login"}) {
		t.Fatalf("expected trailing acp stripped: %q", got)
	}
	if got := terminalAuthArgs([]string{"-y", "@pkg/agent"}, []string{"--login"}); !slices.Equal(got, []string{"-y", "@pkg/agent", "--login"}) {
		t.Fatalf("expected package args kept: %q", got)
	}
	if got := terminalAuthArgs([]string{"--acp"}, nil); len(got) != 0 {
		t.Fatalf("expected --acp stripped even without extra args: %q", got)
	}
	if got := terminalAuthArgs([]string{"acp", "--process-per-session"}, []string{"login"}); !slices.Equal(got, []string{"--process-per-session", "login"}) {
		t.Fatalf("expected non-trailing acp stripped: %q", got)
	}
	if got := terminalAuthArgs([]string{"acp", "--process-per-session"}, nil); !slices.Equal(got, []string{"--process-per-session"}) {
		t.Fatalf("expected non-trailing acp stripped without extra args: %q", got)
	}
	in := filepath.Join(t.TempDir(), "in")
	b := newBench(t, map[string]string{"FAKE_SIGNIN": in})
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	b.until(SignIn)
	// Simulate signing in externally via terminal, then clicking "I've signed in — retry".
	b.must(os.WriteFile(in, nil, 0o600))
	b.must(b.m.SignIn(b.thread, "retry"))
	b.until(Idle)
}

func TestQuestionToolFallbackDetection(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"Run ask_question", "AskUserQuestion", "ask_user_question"} {
		if !isQuestionTool(title) {
			t.Errorf("expected %q to be detected as question tool", title)
		}
	}
	if isQuestionTool("grep -rn foo") {
		t.Error("did not expect grep to be detected as question tool")
	}
}

func TestAgentSettings(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	a := b.opts.Agents
	c, err := a.Save(ctx, Config{Name: " Second ", Command: os.Args[0], Env: map[string]string{"FAKE_AGENT": "1"}, Secrets: []string{"FAKE_KEY"}}, map[string]string{"FAKE_KEY": "s3cret"})
	b.must(err)
	texts, err := b.store.Agents(ctx)
	b.must(err)
	if strings.Contains(strings.Join(texts, ""), "s3cret") {
		t.Error("the secret is in the database")
	}
	if name, err := a.Try(ctx, c.ID, t.TempDir()); err != nil || name != "fake 1" {
		t.Error(name, err)
	}
	if d, _ := a.Default(ctx); d != "" {
		t.Errorf("weft chose %q by itself", d)
	}
	b.must(a.SetDefault(ctx, c.ID))
	if d, _ := a.Default(ctx); d != c.ID {
		t.Errorf("default %q", d)
	}
	c.Name = "Renamed"
	if c, err = a.Save(ctx, c, nil); err != nil {
		t.Fatal(err)
	}
	if v, err := a.Secret(c.ID, "FAKE_KEY"); v != "s3cret" {
		t.Error(v, err)
	}
	b.must(a.Remove(ctx, c.ID))
	if _, err := a.Secret(c.ID, "FAKE_KEY"); err == nil {
		t.Error("the secret stayed")
	}
	for _, bad := range []Config{{Name: "x"}, {Command: "x"}, {Name: "x", Command: "x", Env: map[string]string{"a b": ""}}, {Name: "x", Command: "x", Secrets: []string{"KEY"}}} {
		if _, err := a.Save(ctx, bad, nil); err == nil {
			t.Errorf("%+v was saved", bad)
		}
	}
	missing, err := a.Save(ctx, Config{Name: "x", Command: "no-such-agent"}, nil)
	b.must(err)
	if _, err := a.Try(ctx, missing.ID, t.TempDir()); err == nil || runtime.GOOS != "windows" && !strings.Contains(err.Error(), "not installed") {
		t.Error(err)
	}
}

func TestOnce(t *testing.T) {
	b := newBench(t, nil)
	b.write("a.txt", "old")
	got, err := b.m.Once(t.Context(), b.agent, "Write the message for a git commit\nwrite a.txt new")
	if err != nil || got != "Round the corners" {
		t.Errorf("%q %v", got, err)
	}
	// It has no way to the project's files.
	if got, err = b.m.Once(t.Context(), b.agent, "write a.txt new"); err != nil || got == "" {
		t.Errorf("%q %v", got, err)
	}
	b.is("a.txt", "old")
	if len(b.m.List()) != 0 {
		t.Error("a question became a thread")
	}
	if _, err := b.m.Once(t.Context(), b.agent, "die"); err == nil {
		t.Error("an agent that ended gave an answer")
	}
}

// A look that was started during a turn and comes after its end must not take what the person does then for the agent's.
func TestLateLook(t *testing.T) {
	b := newBench(t, nil)
	b.write("b", "old")
	b.start()
	b.ask("write b agent")
	b.write("b", "the person's")
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)
	b.must(b.m.look(x))
	// The same if the turn ends only while it looks.
	b.m.mu.Lock()
	x.inTurn = true
	b.m.mu.Unlock()
	b.m.looking = func() { b.m.mu.Lock(); x.inTurn = false; b.m.mu.Unlock() }
	b.must(b.m.look(x))
	b.m.looking = nil
	left, err := b.m.Undo(t.Context(), b.thread, 1)
	if err != nil || !reflect.DeepEqual(left, []string{"b"}) {
		now, _ := os.ReadFile(filepath.Join(b.dir, "b"))
		t.Fatalf("%v %v, it holds %q; the turn changed %+v, lost %v", left, err, now, x.changes, x.lost)
	}
	b.is("b", "the person's")
}

// Requests that wait when weft is closed are there again, but only the person sends them.
func TestQueueIsKept(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.ask("tell")
	b.must(b.m.Ask(b.thread, Request{Text: "wait"}))
	b.must(b.m.Ask(b.thread, Request{Text: "write a later"}))
	b.m.Close()
	b.open()
	h, _, err := b.m.Read(t.Context(), b.thread)
	b.must(err)
	if len(h.Queue) != 1 || h.Queue[0].Text != "write a later" {
		t.Fatalf("%+v", h.Queue)
	}
	b.ask("write b now") // another request does not take the old one along
	b.is("a", "(none)")
	b.is("b", "now")
	b.must(b.m.SendNow(b.thread, h.Queue[0].ID))
	for range 200 {
		if _, err := os.Stat(filepath.Join(b.dir, "a")); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.until(Idle)
	b.is("a", "later")
}

// Without room weft could not undo what the agent does, so the agent does not start.
func TestNoRoom(t *testing.T) {
	b := newBench(t, nil)
	b.write("a.txt", "mine")
	b.start()
	defer func(f func(string) (uint64, error)) { disk.Free = f }(disk.Free)
	disk.Free = func(string) (uint64, error) { return 100 << 20, nil }
	b.must(b.m.Ask(b.thread, Request{Text: "write a.txt by the agent"}))
	h, _ := b.until(Broken)
	b.is("a.txt", "mine")
	if !strings.Contains(h.Problem, "Only 100 MB is free") {
		t.Fatal(h)
	}
	disk.Free = func(string) (uint64, error) { return 10 << 30, nil }
	b.ask("write a.txt by the agent")
	b.is("a.txt", "by the agent")
}

// Custom "Other" replies on ask_question must be accepted by Answer and returned verbatim.
func TestAskQuestionCustomAnswer(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)

	h := &Hand{m: b.m, t: x}
	done := make(chan struct {
		ans string
		err error
	}, 1)
	go func() {
		ans, err := h.AskQuestion(t.Context(), Question{Text: "Which style?", Options: []string{"Blue", "Green"}})
		done <- struct {
			ans string
			err error
		}{ans, err}
	}()

	var entryID int
	for range 100 {
		b.m.mu.Lock()
		for _, e := range x.entries {
			if e.Tool != nil && e.Tool.Question != nil && len(e.Tool.Choices) == 3 {
				entryID = e.ID
			}
		}
		b.m.mu.Unlock()
		if entryID != 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if entryID == 0 {
		t.Fatal("ask_question entry did not appear")
	}

	b.must(b.m.Answer(b.thread, entryID, "custom", &Request{Text: "Craft with quiet precision"}))
	got := <-done
	if got.err != nil || got.ans != "Craft with quiet precision" {
		t.Fatalf("got (%q, %v), want custom reply", got.ans, got.err)
	}
}

// Attachment replies on ask_question are queued as the next message, and out-of-range opt:N returns an error.
func TestAskQuestionAttachmentsAndInvalidOption(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)
	h := &Hand{m: b.m, t: x}

	waitCard := func() int {
		for range 100 {
			b.m.mu.Lock()
			for _, e := range slices.Backward(x.entries) {
				if e.Tool != nil && e.Tool.Question != nil && len(e.Tool.Choices) == 3 && e.Tool.Status == "in_progress" {
					id := e.ID
					b.m.mu.Unlock()
					return id
				}
			}
			b.m.mu.Unlock()
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("ask_question entry did not appear")
		return 0
	}

	// 1. Out-of-range opt:N is rejected by Answer, and direct delivery to AskQuestion returns an error instead of ("", nil).
	done1 := make(chan error, 1)
	go func() {
		_, err := h.AskQuestion(t.Context(), Question{Text: "Pick one", Options: []string{"A", "B"}})
		done1 <- err
	}()
	card1 := waitCard()
	if err := b.m.Answer(b.thread, card1, "opt:99", nil); err == nil {
		t.Fatal("expected Answer to reject out-of-range opt:99")
	}
	b.m.mu.Lock()
	ch := x.asked[card1]
	delete(x.asked, card1)
	b.m.mu.Unlock()
	ch <- said{choice: "opt:99"}
	if err := <-done1; err == nil {
		t.Fatal("expected AskQuestion to return error for out-of-range opt:99")
	}

	// 2. Attachment reply queues the message on the thread instead of dropping it.
	done2 := make(chan error, 1)
	go func() {
		_, err := h.AskQuestion(t.Context(), Question{Text: "Which mockup?", Options: []string{"A", "B"}})
		done2 <- err
	}()
	card2 := waitCard()
	b.must(b.m.Answer(b.thread, card2, "custom", &Request{Files: []string{"design.png"}}))
	if err := <-done2; err == nil {
		t.Fatal("expected refusal telling agent to end turn for queued attachment reply")
	}
	b.m.mu.Lock()
	queued := len(x.queue)
	b.m.mu.Unlock()
	if queued != 1 {
		t.Fatalf("expected attachment reply queued (len=1), got %d", queued)
	}
}

// When Control (weft MCP tools) is attached, weft briefs each fresh session once on non-command prompts.
func TestWeftIntroSentOnceOnFreshSession(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.m.Control = &Control{
		Address: "http://127.0.0.1:0/agent/mcp",
		Program: []string{"weft-mcp"},
		Known:   func(string) (string, bool) { return "", false },
		Takes:   func(string, string) bool { return false },
	}
	b.start()
	first := b.ask("tell")
	if !strings.Contains(first, "weft MCP server") || !strings.Contains(first, "weft-checks") || !strings.Contains(first, "weft-run") || !strings.Contains(first, ".weft") {
		t.Fatalf("expected weftIntro on first prompt, got: %s", first)
	}
	if strings.HasPrefix(strings.TrimSpace(first), "[You are running inside weft") {
		t.Fatalf("expected user prompt before weftIntro so agents do not title threads with the preamble, got: %s", first)
	}
	if !isInternalTitle("[You are running inside weft, a desktop app…]") {
		t.Fatal("expected isInternalTitle to reject weftIntro")
	}
	if !isInternalTitle("[This is a goal: all tests pass]") {
		t.Fatal("expected isInternalTitle to reject aboutGoal")
	}
	for _, bad := range []string{"Weft MCP Server Guidelines", "Using weft MCP tools", "WEFT GUIDELINES"} {
		if !isInternalTitle(bad) {
			t.Errorf("expected isInternalTitle to reject %q", bad)
		}
	}
	if isInternalTitle("Fix login button") {
		t.Fatal("expected isInternalTitle to allow normal thread titles")
	}
	// Turn 1 title derived from a non-empty user request on a weftIntro turn stays locked against SessionInfoUpdate.
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)
	if !x.titleLocked || x.head.Title != "tell" {
		t.Fatalf("expected titleLocked=true with title \"tell\", got locked=%v title=%q", x.titleLocked, x.head.Title)
	}
	c := &client{m: b.m, t: x}
	_ = c.SessionUpdate(t.Context(), acp.SessionNotification{
		Update: acp.SessionUpdate{SessionInfoUpdate: &acp.SessionSessionInfoUpdate{Title: acp.PatchSet("Some Unrelated Preamble Summary")}},
	})
	if h, _, _ := b.m.Read(t.Context(), b.thread); h.Title != "tell" {
		t.Fatalf("expected locked turn-1 title to resist SessionInfoUpdate, got %q", h.Title)
	}
	// Prepended weft wrappers must appear after the user prompt block.
	b.m.mu.Lock()
	x.tell = []string{"something happened"}
	b.m.mu.Unlock()
	second := b.ask("tell")
	if strings.Contains(second, "weft MCP server") {
		t.Fatalf("expected weftIntro only once per session, got again: %s", second)
	}
	if !strings.Contains(second, "[Since your last answer: something happened]") || strings.HasPrefix(strings.TrimSpace(second), "[Since your last answer:") {
		t.Fatalf("expected Since-your-last-answer wrapper after user prompt, got: %s", second)
	}
	b.must(b.m.Ask(b.thread, Request{Text: "tell", From: "Reviewer", Plan: "Planner"}))
	_, entries := b.until(Idle)
	wrapped := entries[len(entries)-1].Text
	for _, w := range []string{"[This message is from Reviewer", "[weft sends this at a set time. Planner"} {
		if !strings.Contains(wrapped, w) || strings.HasPrefix(strings.TrimSpace(wrapped), w) {
			t.Fatalf("expected wrapper %q after user prompt, got: %s", w, wrapped)
		}
	}
	b.must(b.m.Ask(b.thread, Request{Text: "/goal all checks green\ntell"}))
	var goalResp string
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		_, raw, err := b.m.Read(t.Context(), b.thread)
		b.must(err)
		var buf strings.Builder
		for i := len(entries) + 1; i < len(raw); i++ {
			var e Entry
			b.must(json.Unmarshal(raw[i], &e))
			if e.Type == "text" {
				buf.WriteString(e.Text)
			}
		}
		if s := buf.String(); strings.Contains(s, "[This is a goal:") {
			goalResp = s
			break
		}
		goalResp = buf.String()
	}
	_ = b.m.SetGoal(b.thread, "clear")
	if !strings.Contains(goalResp, "[This is a goal:") || strings.HasPrefix(strings.TrimSpace(goalResp), "[This is a goal:") {
		t.Fatalf("expected goal wrapper after user prompt, got: %s", goalResp)
	}
}

func TestSignInURLSelectionAndAsideCapture(t *testing.T) {
	t.Parallel()
	// Strips ANSI escapes and trailing sentence punctuation.
	got := signInURL("Open \x1b[36mhttps://accounts.example.com/oauth/authorize?client_id=abc\x1b[0m.")
	if got != "https://accounts.example.com/oauth/authorize?client_id=abc" {
		t.Fatalf("got %q", got)
	}
	// Prefers OAuth-like URLs over generic docs/error URLs even when the generic URL appears later.
	got = signInURL("Login at https://auth.example.com/device?code=1234! See docs https://docs.example.com/errors/auth.")
	if got != "https://auth.example.com/device?code=1234" {
		t.Fatalf("expected OAuth URL preferred, got %q", got)
	}
	// Falls back to the last non-OAuth URL with trailing punctuation stripped.
	got = signInURL("Help: https://example.com/one; more: https://example.com/two?!")
	if got != "https://example.com/two" {
		t.Fatalf("got %q", got)
	}
	// aside.note captures non-JSON stdout and JSON-RPC error payloads, ignoring ordinary JSON-RPC results.
	stream := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"result":{"text":"ignore https://example.com/normal"}}`,
		`{"jsonrpc":"2.0","id":2,"error":{"code":-32000,"message":"Visit https://auth.example.com/login."}}`,
		"Please open \x1b[32mhttps://accounts.example.com/o/oauth2/auth\x1b[0m;",
		"",
	}, "\n")
	a := newAside(strings.NewReader(stream), func(Quota) {})
	_, _ = io.ReadAll(bufio.NewReader(a))
	captured := a.text()
	if strings.Contains(captured, "example.com/normal") {
		t.Fatalf("ordinary JSON result should not be captured: %s", captured)
	}
	if !strings.Contains(captured, "auth.example.com/login") || !strings.Contains(captured, "accounts.example.com/o/oauth2/auth") {
		t.Fatalf("expected stdout error and non-JSON URLs captured, got: %s", captured)
	}
}

func TestOpenFallbackTitleForInternalTitle(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	cases := []struct {
		id, savedTitle, firstUser, want string
	}{
		{"t-goal", "Weft MCP Server Guidelines", "/goal all tests pass", "all tests pass"},
		{"t-cut", "[You are running inside weft, a desktop app]", "Fix navbar spacing\n\n---\ninternal context", "Fix navbar spacing"},
	}
	for i, tc := range cases {
		bodyJSON, _ := json.Marshal(body{LastID: 1})
		entryJSON, _ := json.Marshal(Entry{ID: 1, Type: "user", Text: tc.firstUser})
		b.must(b.store.SaveThread(ctx, b.opts.Project, store.Thread{
			ID:      tc.id,
			Agent:   b.agent,
			Title:   tc.savedTitle,
			Updated: int64(100 + i),
			Body:    string(bodyJSON),
			Entries: []store.ThreadEntry{{ID: 1, Body: string(entryJSON)}},
		}))
	}
	b.m.Close()
	b.open()
	titles := map[string]string{}
	for _, h := range b.m.List() {
		titles[h.ID] = h.Title
	}
	for _, tc := range cases {
		if titles[tc.id] != tc.want {
			t.Errorf("thread %s: got title %q, want %q", tc.id, titles[tc.id], tc.want)
		}
	}
}

func TestStopWhileSigningClearsStoppingFlag(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)

	cancelled := false
	b.m.mu.Lock()
	x.head.Status, x.inTurn = Starting, false
	x.head.Signing, x.head.SignInURL = "browser", "https://example.com/auth"
	x.unsign = func() { cancelled = true }
	x.queue = []Request{{ID: 1, Text: "queued"}}
	b.m.stop(x)
	stoppingWithSign := x.head.Stopping
	kept := x.queue[0].Kept
	signing, url := x.head.Signing, x.head.SignInURL
	b.m.mu.Unlock()
	if !cancelled || stoppingWithSign || !kept || signing != "" || url != "" {
		t.Fatalf("unexpected state after stop during sign-in: cancelled=%v stopping=%v kept=%v signing=%q url=%q", cancelled, stoppingWithSign, kept, signing, url)
	}

	// Without an active sign-in, Stopping stays true when queued messages wait.
	b.m.mu.Lock()
	x.head.Status, x.inTurn, x.unsign, x.head.Stopping = Starting, false, nil, false
	b.m.stop(x)
	stoppingWithoutSign := x.head.Stopping
	b.m.mu.Unlock()
	if !stoppingWithoutSign {
		t.Fatal("expected Stopping=true when queued messages wait without sign-in cancellation")
	}
}

func TestWriteTextFileReturnsReadErrorForOversizedFile(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	big := filepath.Join(b.dir, "huge.bin")
	f, err := os.Create(big)
	b.must(err)
	b.must(f.Truncate(maxFile + 1))
	b.must(f.Close())

	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)
	c := &client{m: b.m, t: x}
	if _, err := c.WriteTextFile(t.Context(), acp.WriteTextFileRequest{Path: big, Content: "small"}); err == nil {
		t.Fatal("expected WriteTextFile to fail when existing file cannot be read (>16 MB)")
	}
}

func TestLogout(t *testing.T) {
	t.Parallel()
	b := newBench(t, map[string]string{
		"FAKE_SIGNIN": filepath.Join(t.TempDir(), "in"),
		"FAKE_LOGOUT": "1",
	})
	h, err := b.m.New(b.agent)
	b.must(err)
	b.thread = h.ID
	h, _ = b.until(SignIn)
	if !h.CanLogout {
		t.Fatalf("expected CanLogout=true when agent advertises auth.logout")
	}
	b.must(b.m.SignIn(b.thread, "easy"))
	h, _ = b.until(Idle)
	if !h.CanLogout {
		t.Fatalf("expected CanLogout=true after sign-in")
	}
	b.must(b.m.Logout(b.thread))
	h, _ = b.until(SignIn)
	if h.Problem != "" {
		t.Fatalf("unexpected problem after logout: %q", h.Problem)
	}
}

// Retry must work even while browser sign-in is waiting (head.Status == Starting, Signing == "browser").
func TestSignInRetryDuringBrowserAuth(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	b.start()
	cancelled := false
	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.m.mu.Unlock()
	b.must(err)
	b.m.mu.Lock()
	x.head.Status, x.head.Signing, x.head.SignInURL = Starting, "browser", "https://example.com/auth"
	x.unsign = func() { cancelled = true }
	b.m.mu.Unlock()

	if err := b.m.SignIn(b.thread, "retry"); err != nil {
		t.Fatalf("retry during browser sign-in failed: %v", err)
	}
	if !cancelled {
		t.Fatal("expected pending browser auth to be cancelled")
	}
	b.until(Idle)
}

func TestKeepWhileWorking(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	ctx := t.Context()
	b.start()
	p := filepath.Join(b.dir, "a.txt")
	b.must(os.WriteFile(p, []byte("v0\n"), 0o600))
	b.must(b.m.openUndo(ctx))
	before, err := b.m.undo.Take(ctx)
	b.must(err)

	b.m.mu.Lock()
	x, err := b.m.find(b.thread)
	b.must(err)
	x.inTurn, x.turn, x.before = true, 1, before
	x.touched["a.txt"] = true
	b.m.mu.Unlock()
	t.Cleanup(func() {
		b.m.mu.Lock()
		x.inTurn = false
		b.m.mu.Unlock()
	})

	b.must(os.WriteFile(p, []byte("v1\n"), 0o600))
	b.must(b.m.look(x))
	files, err := b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("expected a.txt pending, got %+v", files)
	}

	b.must(b.m.Keep(ctx, b.thread, ""))
	files, err = b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 0 {
		t.Fatalf("expected no pending files after Keep, got %+v", files)
	}

	// Subsequent look without further edits must not bring a.txt back.
	b.must(b.m.look(x))
	files, err = b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 0 {
		t.Fatalf("expected a.txt to stay kept after look(), got %+v", files)
	}

	// A new edit later in the same turn shows up relative to the kept version (v1).
	b.must(os.WriteFile(p, []byte("v2\n"), 0o600))
	b.must(b.m.look(x))
	b.m.mu.Lock()
	x.inTurn = false
	b.m.mu.Unlock()
	files, err = b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("expected a.txt pending again after v2 edit, got %+v", files)
	}
	left, err := b.m.Reject(ctx, b.thread, "")
	b.must(err)
	if len(left) != 0 {
		t.Fatalf("unexpected files left on reject: %v", left)
	}
	got, err := os.ReadFile(p)
	b.must(err)
	if string(got) != "v1\n" {
		t.Fatalf("expected reject to roll back to kept v1, got %q", got)
	}

	// Single-path Keep followed by a same-turn revert back to v0 must surface the revert as pending (v1 -> v0).
	b.must(os.WriteFile(p, []byte("v0\n"), 0o600))
	before2, err := b.m.undo.Take(ctx)
	b.must(err)
	b.m.mu.Lock()
	x.inTurn, x.turn, x.before = true, 2, before2
	x.touched["a.txt"] = true
	b.m.mu.Unlock()
	b.must(os.WriteFile(p, []byte("v1b\n"), 0o600))
	b.must(b.m.look(x))
	b.must(b.m.Keep(ctx, b.thread, "a.txt"))
	b.must(os.WriteFile(p, []byte("v0\n"), 0o600))
	b.must(b.m.look(x))
	b.m.mu.Lock()
	x.inTurn = false
	b.m.mu.Unlock()
	files, err = b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("expected reverted a.txt pending after single-path Keep, got %+v", files)
	}
	left, err = b.m.Reject(ctx, b.thread, "a.txt")
	b.must(err)
	if len(left) != 0 {
		t.Fatalf("unexpected files left on reject: %v", left)
	}
	got, err = os.ReadFile(p)
	b.must(err)
	if string(got) != "v1b\n" {
		t.Fatalf("expected reject of revert to restore kept v1b, got %q", got)
	}

	// Deleting a file between look() and Keep() mid-turn must keep the deletion (not stale v1b).
	before3, err := b.m.undo.Take(ctx)
	b.must(err)
	b.m.mu.Lock()
	x.inTurn, x.turn, x.before = true, 3, before3
	x.touched["a.txt"] = true
	b.m.mu.Unlock()
	b.must(os.WriteFile(p, []byte("v3\n"), 0o600))
	b.must(b.m.look(x))
	b.must(os.Remove(p))
	b.must(b.m.Keep(ctx, b.thread, "a.txt"))
	b.must(b.m.look(x))
	b.m.mu.Lock()
	x.inTurn = false
	b.m.mu.Unlock()
	files, err = b.m.Review(ctx, b.thread)
	b.must(err)
	if len(files) != 0 {
		t.Fatalf("expected kept deletion not to bounce back, got %+v", files)
	}
}
