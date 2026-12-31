package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/store"
)

// cutOff ends weft in the middle of a turn, as if it was killed: what is saved stays as it was at that moment.
func (b *bench) cutOff() {
	b.Helper()
	body, err := b.store.ThreadBody(b.Context(), b.thread)
	b.must(err)
	list, err := b.store.ThreadEntries(b.Context(), b.thread)
	b.must(err)
	b.m.Close()
	b.must(b.store.RemoveThread(b.Context(), b.thread))
	b.must(b.store.SaveThread(b.Context(), b.opts.Project, store.Thread{ID: b.thread, Agent: b.agent, Title: "cut", Updated: 1, Body: body, Entries: list}))
	b.open()
}

func (b *bench) wait(name, want string) {
	b.Helper()
	for range 500 {
		if got, _ := os.ReadFile(filepath.Join(b.dir, name)); string(got) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.Fatalf("%s never became %q", name, want)
}

func TestCutOffTurn(t *testing.T) {
	b := newBench(t, nil)
	b.write("a", "old")
	b.write("mine", "one")
	b.write("later", "one")
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "write a agent\nwrite new/b agent\nwrite later agent\nwait"}))
	b.wait("later", "agent")
	b.cutOff()
	b.write("mine", "two") // the agent never said that it changes this
	b.write("later", "the person's")
	future := time.Now().Add(time.Minute)
	b.must(os.Chtimes(filepath.Join(b.dir, "later"), future, future))

	h, _ := b.until(Idle)
	_, list := b.until(Idle)
	if last := list[len(list)-1]; last.Type != "note" || !strings.Contains(last.Text, "weft was closed while the agent worked") || !strings.Contains(last.Text, "2 files") {
		t.Fatalf("%+v", last)
	}
	for _, e := range list {
		if e.Tool != nil && (e.Tool.Status == "pending" || e.Tool.Status == "in_progress") {
			t.Errorf("a tool still runs: %+v", e.Tool)
		}
	}
	if len(h.Files) != 2 {
		t.Fatalf("%+v", h.Files)
	}
	left, err := b.m.Undo(t.Context(), b.thread, 1)
	if err != nil || left != nil {
		t.Fatal(left, err)
	}
	b.is("a", "old")
	b.is("new/b", "(none)")
	b.is("mine", "two")
	b.is("later", "the person's")
	// It is looked at once, and the thread goes on.
	b.m.Close()
	b.open()
	if _, again := b.until(Idle); len(again) != len(list)+1 { // the note about undoing
		t.Fatalf("%d entries, then %d", len(list), len(again))
	}
	if got := b.ask("tell"); !strings.Contains(got, "cut off") {
		t.Error(got)
	}
}

func TestCutOffBeforeAnythingHappened(t *testing.T) {
	b := newBench(t, nil)
	b.write("a", "old")
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "wait"}))
	b.until(Working)
	b.cutOff()
	b.ask("write a new") // the first thing that happens to the thread
	b.is("a", "new")
	if _, err := b.m.Undo(t.Context(), b.thread, 1); err != nil {
		t.Fatal(err)
	}
	b.is("a", "old")
}

// Undo goes through the history, keeps rights, and works for links and programs.
func TestUndoKeepsKindOfFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("rights and links work differently there")
	}
	b := newBench(t, nil)
	b.m.IncludeEnvFiles = func() bool { return true }
	b.write(".env", "KEY=1")
	b.write("run.sh", "old")
	b.write("tool", "x")
	b.must(os.Chmod(filepath.Join(b.dir, "run.sh"), 0o755))
	b.must(os.Symlink("tool", filepath.Join(b.dir, "link")))
	b.write(".gitignore", ".env\n")
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "run rm .env run.sh link && ln -s nowhere link && chmod +x tool"}))
	_, list := b.until(Asking)
	e := list[len(list)-1]
	b.must(b.m.Answer(b.thread, e.ID, e.Tool.Choices[0].ID, nil))
	b.until(Idle)
	b.is(".env", "(none)")
	left, err := b.m.Undo(t.Context(), b.thread, 1)
	if err != nil || left != nil {
		t.Fatal(left, err)
	}
	modes := map[string]os.FileMode{}
	for _, n := range []string{".env", "run.sh", "tool"} {
		i, err := os.Stat(filepath.Join(b.dir, n))
		b.must(err)
		modes[n] = i.Mode().Perm() & 0o755
	}
	if want := map[string]os.FileMode{".env": 0o600, "run.sh": 0o755, "tool": 0o644}; !reflect.DeepEqual(modes, want) {
		t.Errorf("%v", modes)
	}
	b.is(".env", "KEY=1")
	if to, err := os.Readlink(filepath.Join(b.dir, "link")); to != "tool" {
		t.Error(to, err)
	}
	versions, err := b.opts.Book.Versions(t.Context(), ".env")
	if err != nil || len(versions) == 0 {
		t.Error("the undo is not in the history", err)
	}
}

func TestHalfDownloadsGo(t *testing.T) {
	r := &Registry{Dir: t.TempDir()}
	for _, d := range []string{halfName + "abc", "good"} {
		if err := os.MkdirAll(filepath.Join(r.Dir, d, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r.Tidy()
	list, _ := os.ReadDir(r.Dir)
	if len(list) != 1 || list[0].Name() != "good" {
		t.Fatal(list)
	}
}
