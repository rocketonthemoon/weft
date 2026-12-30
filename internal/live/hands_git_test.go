package live

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
)

func TestGitTools(t *testing.T) {
	d := newDeck(t, nil)
	dir := d.s.session.project.Folder
	d.has(d.ask("tool git_status"), "This project has no git history.")
	d.has(d.ask(`tool git_change {"do":"push"}`), "This project has no git history.")

	far := filepath.Join(t.TempDir(), "far.git")
	gitIn(t, filepath.Dir(far), "init", "-q", "--bare", "-b", "main", far)
	d.call("POST", "/live/git/start", struct{}{}, nil, 200) // the lock is free after what went wrong
	gitIn(t, dir, "checkout", "-q", "-B", "main")
	gitIn(t, dir, "config", "user.name", "Ada")
	gitIn(t, dir, "config", "user.email", "ada@example.com")
	gitIn(t, dir, "config", "core.autocrlf", "false")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}

	// A commit is usual. What rarely belongs in a history stays out.
	write("a.txt", "one\n")
	write("b.txt", "one\n")
	write(".env", "KEY=abc\n")
	d.has(d.ask(`tool git_commit {"message":"First"}`), "Committed.", ".env")
	if got := gitIn(t, dir, "ls-files"); strings.Contains(got, ".env") || !strings.Contains(got, "a.txt") {
		t.Errorf("in the commit: %s", got)
	}
	write("a.txt", "two\n")
	write("b.txt", "two\n")
	gitIn(t, dir, "add", "b.txt")
	d.has(d.ask(`tool git_commit {"message":"Only a","files":["a.txt"]}`), "Other files are staged: b.txt")
	gitIn(t, dir, "reset", "-q")
	d.has(d.ask(`tool git_commit {"message":"Only a","files":["a.txt"]}`), "Committed.")
	d.has(d.ask("tool git_status"), "Branch: main", "Not pushed yet", "changed b.txt", "Only a (Ada)")

	// Marks of a conflict don't get into a commit.
	write("a.txt", "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	d.has(d.ask(`tool git_commit {"message":"Marks","files":["a.txt"]}`), "a.txt still has lines with <<<<<<<")
	write("a.txt", "two\n")

	// Pushing asks, and says how much goes where.
	d.has(d.ask(`tool git_change {"do":"push"}`), "no remote to push to")
	gitIn(t, dir, "remote", "add", "origin", far)
	d.send(`tool git_change {"do":"push"}`)
	if w := d.answer("yes"); w != "Push the new branch main to origin/main ("+far+"):\nOnly a\nFirst" {
		t.Errorf("%q", w)
	}
	d.has(d.said(d.until(d.thread, agent.Idle)), "Pushed.")
	d.has(d.ask(`tool git_change {"do":"push"}`), "There is nothing to push")
	d.has(d.ask(`tool git_commit {"message":"Then b"}`), "Committed.")

	// Something else would go by the time that the person says yes.
	d.send(`tool git_change {"do":"push"}`)
	d.card()
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "Another")
	if w := d.answer("yes"); w != "Push 1 commit to origin/main ("+far+"):\nThen b" {
		t.Errorf("%q", w)
	}
	d.has(d.said(d.until(d.thread, agent.Idle)), "Meanwhile something changed")
	if got := gitIn(t, far, "log", "--format=%s", "main"); strings.Contains(got, "Then b") {
		t.Error("it was pushed all the same")
	}
	d.send(`tool git_change {"do":"push"}`)
	if w := d.answer("weft:always"); w != "Push 2 commits to origin/main ("+far+"):\nAnother\nThen b" {
		t.Errorf("%q", w)
	}
	d.has(d.said(d.until(d.thread, agent.Idle)), "Pushed.")

	// The other side has more: nothing is forced.
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", far, other)
	if err := os.WriteFile(filepath.Join(other, "c.txt"), []byte("theirs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, other, "add", ".")
	gitIn(t, other, "-c", "user.name=Bo", "-c", "user.email=bo@example.com", "commit", "-q", "-m", "From Bo")
	gitIn(t, other, "push", "-q")
	write("a.txt", "three\n")
	d.has(d.ask(`tool git_commit {"message":"Mine","files":["a.txt"]}`), "Committed.")
	d.has(d.ask(`tool git_change {"do":"push"}`), "Pull first") // allowed always, so nobody is asked
	d.access(agent.Full)
	d.has(d.ask(`tool git_change {"do":"pull"}`), "Pulled.")
	if read("c.txt") != "theirs\n" {
		t.Error("the pull brought nothing")
	}

	// Branches, and changes that are in the way.
	d.has(d.ask(`tool git_change {"do":"create","branch":"try"}`), "Now on the new branch try")
	write("a.txt", "on try\n")
	d.has(d.ask(`tool git_commit {"message":"Try","files":["a.txt"]}`), "Committed.")
	write("a.txt", "not committed\n")
	d.has(d.ask(`tool git_change {"do":"switch","branch":"main"}`), "in the way, so nothing was switched")
	d.has(d.ask(`tool git_change {"do":"switch","branch":"nowhere"}`), "no such branch")

	// What is thrown away can come back, by the person.
	d.has(d.ask(`tool git_change {"do":"discard","files":["zz.txt"]}`), "zz.txt has no changes")
	d.access(agent.AskRisky)
	d.send(`tool git_change {"do":"discard","files":["a.txt"]}`)
	if w := d.answer("yes"); w != "Discard the changes in 1 file:\na.txt\nYou can bring them back." {
		t.Errorf("%q", w)
	}
	d.has(d.said(d.until(d.thread, agent.Idle)), "Discarded.")
	if read("a.txt") != "on try\n" {
		t.Errorf("a.txt: %q", read("a.txt"))
	}
	var st gitState
	d.call("POST", "/live/git", struct{}{}, &st, 200)
	if st.Thrown != 1 {
		t.Errorf("the window hears of %d discarded files", st.Thrown)
	}
	d.call("POST", "/live/git/discard/undo", struct{}{}, nil, 200)
	if read("a.txt") != "not committed\n" {
		t.Errorf("a.txt: %q", read("a.txt"))
	}
	gitIn(t, dir, "checkout", "-q", "a.txt")

	// Not under another agent that works.
	mine := d.thread
	d.thread = d.begin()
	d.send("wait")
	busy := d.thread
	d.thread = mine
	d.access(agent.Full)
	d.has(d.ask(`tool git_change {"do":"switch","branch":"main"}`), "Another agent is working in these files")
	d.has(d.ask(`tool git_change {"do":"create","branch":"other"}`), "Another agent is working in these files")
	write("a.txt", "dirty\n")
	d.has(d.ask(`tool git_change {"do":"discard","files":["a.txt"]}`), "Another agent is working in these files")
	gitIn(t, dir, "checkout", "-q", "a.txt")
	d.call("POST", "/live/threads/stop", map[string]string{"thread": busy}, nil, 200)
	d.until(busy, agent.Idle)
	d.has(d.ask(`tool git_change {"do":"switch","branch":"main"}`), "Now on main.")
	d.has(d.ask(`tool git_change {"do":"request","branch":"main","title":"Try"}`), "does not know how the place")

	// Absolute paths outside the project folder are rejected cleanly.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	d.has(d.ask(`tool git_commit {"message":"Outside","files":["`+filepath.ToSlash(outside)+`"]}`), "no:", "outside the project folder")
	d.has(d.ask(`tool git_change {"do":"discard","files":["`+filepath.ToSlash(outside)+`"]}`), "no:", "outside the project folder")
}
