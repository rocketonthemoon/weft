package live

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/gitcli"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestGitOverTheRoutes(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	s, _ := server(t)
	defer s.Close()
	top := t.TempDir()
	dir := filepath.Join(top, "web") // the project is a part of the repository
	file(t, filepath.Join(dir, "index.html"), "<h1>one</h1>\n")
	file(t, filepath.Join(top, "api", "main.txt"), "x\n")
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, http.StatusOK)
	do := func(path string, in, into any, want int) {
		t.Helper()
		ask(t, s, "POST", "/live/git"+path+q, in, into, want)
	}
	none := map[string]string{}
	var st gitState
	do("", none, &st, 200)
	if st.Has != "no" {
		t.Skip("the temporary folder is inside a repository")
	}
	do("/log", none, nil, http.StatusConflict)
	gitIn(t, top, "init", "-q", "-b", "main")
	for k, v := range map[string]string{"user.name": "Ana", "user.email": "ana@example.com", "commit.gpgsign": "false", "core.autocrlf": "false"} {
		gitIn(t, top, "config", k, v)
	}
	file(t, filepath.Join(dir, ".env"), "TOKEN=1")
	do("", none, &st, 200)
	if st.Has != "yes" || st.Prefix != "web/" || len(st.Changes) != 3 || len(st.Doubtful) != 1 || st.Doubtful[0] != "web/.env" {
		t.Fatalf("%+v", st)
	}
	// Everything but what was left out.
	do("/commit", map[string]any{"message": "First 'pages'\n\n# kept", "skip": st.Doubtful}, nil, 200)
	if got := gitIn(t, top, "log", "-1", "--format=%B"); got != "First 'pages'\n\n# kept" {
		t.Errorf("%q", got)
	}
	do("", none, &st, 200)
	if len(st.Changes) != 1 || len(st.Staged) != 0 {
		t.Fatalf("%+v", st)
	}
	do("/commit", map[string]any{"message": " "}, nil, http.StatusBadRequest)

	// Only what is staged is committed.
	file(t, filepath.Join(dir, "index.html"), "<h1>two</h1>\n")
	file(t, filepath.Join(top, "api", "main.txt"), "y\n")
	do("/stage", map[string]any{"files": []string{"web/index.html"}}, nil, 200)
	do("/commit", map[string]any{"message": "Two"}, nil, 200)
	if got := gitIn(t, top, "show", "--name-only", "--format=", "HEAD"); got != "web/index.html" {
		t.Errorf("%q", got)
	}

	// Discard, and take it back. A file that changed after that is left alone.
	file(t, filepath.Join(top, "new", "deep", "a.txt"), "new\n")
	do("/discard", map[string]any{"files": []string{"api/main.txt", "new/deep/a.txt"}}, nil, 200)
	if b, _ := os.ReadFile(filepath.Join(top, "api", "main.txt")); string(b) != "x\n" {
		t.Errorf("%q", b)
	}
	if _, err := os.Stat(filepath.Join(top, "new")); err == nil {
		t.Error("the new file is still there")
	}
	file(t, filepath.Join(top, "api", "main.txt"), "later\n")
	var left struct{ Left []string }
	do("/discard/undo", none, &left, 200)
	if b, _ := os.ReadFile(filepath.Join(top, "new", "deep", "a.txt")); string(b) != "new\n" || len(left.Left) != 1 || left.Left[0] != "api/main.txt" {
		t.Errorf("%q %v", b, left)
	}
	do("/discard/undo", none, nil, http.StatusConflict)

	// Two discards one by one come back one by one.
	do("/discard", map[string]any{"files": []string{"api/main.txt"}}, nil, 200)
	do("/discard", map[string]any{"files": []string{"new/deep/a.txt"}}, nil, 200)
	do("/discard/undo", none, &left, 200)
	if do("", none, &st, 200); st.Thrown != 1 {
		t.Errorf("%d files can come back", st.Thrown)
	}
	do("/discard/undo", none, &left, 200)
	a, _ := os.ReadFile(filepath.Join(top, "new", "deep", "a.txt"))
	if b, _ := os.ReadFile(filepath.Join(top, "api", "main.txt")); string(b) != "later\n" || string(a) != "new\n" {
		t.Errorf("%q %q", a, b)
	}
	do("/discard/undo", none, nil, http.StatusConflict)

	// Branches: a change in the way, and what is set aside.
	do("/create", map[string]string{"name": "corners"}, nil, 200)
	do("/commit", map[string]any{"message": "Three", "skip": []string{"web/.env"}}, nil, 200)
	do("/create", map[string]string{"name": "a b"}, nil, http.StatusConflict)
	file(t, filepath.Join(top, "api", "main.txt"), "mine\n")
	var way struct{ InTheWay bool }
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "main"}}, &way, 200)
	if !way.InTheWay {
		t.Fatal("the change was not in the way")
	}
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "main"}, "aside": true}, &way, 200)
	do("", none, &st, 200)
	if st.Branch != "main" || len(st.Aside) != 1 || st.Aside[0].Branch != "corners" || way.InTheWay {
		t.Fatalf("%+v", st)
	}
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "corners"}}, &way, 200)
	do("/back", map[string]string{"id": st.Aside[0].ID}, nil, 200)
	if b, _ := os.ReadFile(filepath.Join(top, "api", "main.txt")); string(b) != "mine\n" {
		t.Errorf("%q", b)
	}

	// Conflicts: the marks can't get into a commit by a slip, neither from a file with a conflict nor from another one.
	gitIn(t, top, "commit", "-qam", "Mine")
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "main"}}, nil, 200)
	file(t, filepath.Join(top, "api", "main.txt"), "theirs\n")
	do("/commit", map[string]any{"message": "Theirs", "skip": []string{"web/.env"}}, nil, 200)
	merge := func(what, on string) {
		t.Helper()
		cmd := exec.Command("git", what, on)
		cmd.Dir = top
		if out, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("no conflict: %s", out)
		}
		do("", none, &st, 200)
		if len(st.Conflicts) != 1 || st.Marks["api/main.txt"] != 1 {
			t.Fatalf("%+v", st)
		}
	}
	one := map[string]any{"files": []string{"api/main.txt"}}
	merge("merge", "corners")
	do("/stage", one, nil, http.StatusPreconditionRequired)
	do("/cancel", none, nil, 200)
	if b, _ := os.ReadFile(filepath.Join(top, "api", "main.txt")); string(b) != "theirs\n" {
		t.Errorf("%q", b)
	}
	merge("merge", "corners")
	file(t, filepath.Join(top, "api", "main.txt"), "both\n")
	do("/stage", one, nil, 200)
	do("/commit", map[string]any{"message": ""}, nil, 200)
	file(t, filepath.Join(top, "api", "main.txt"), "Title\n=======\n")
	do("/commit", map[string]any{"message": "A line under a title", "skip": []string{"web/.env"}}, nil, 200)
	file(t, filepath.Join(top, "api", "main.txt"), "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> x\n")
	do("/commit", map[string]any{"message": "Marks", "skip": []string{"web/.env"}}, nil, http.StatusPreconditionRequired)
	do("", none, &st, 200)
	if len(st.Staged) != 0 {
		t.Errorf("%+v", st.Staged)
	}
	do("/commit", map[string]any{"message": "An example of marks", "skip": []string{"web/.env"}, "anyway": true}, nil, 200)
	// A rebase goes on, or is cancelled.
	do("/create", map[string]string{"name": "late"}, nil, 200)
	file(t, filepath.Join(top, "api", "main.txt"), "late\n")
	gitIn(t, top, "commit", "-qam", "Late")
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "main"}}, nil, 200)
	file(t, filepath.Join(top, "api", "main.txt"), "first\n")
	gitIn(t, top, "commit", "-qam", "First")
	do("/switch", map[string]any{"branch": gitcli.Branch{Name: "late"}}, nil, 200)
	merge("rebase", "main")
	do("/goon", none, nil, http.StatusConflict)
	do("/cancel", none, nil, 200)
	merge("rebase", "main")
	file(t, filepath.Join(top, "api", "main.txt"), "both again\n")
	do("/stage", one, nil, 200)
	do("/goon", none, nil, 200)
	st = gitState{}
	do("", none, &st, 200)
	if st.Branch != "late" || st.Doing != "" || gitIn(t, top, "log", "-2", "--format=%s") != "Late\nFirst" {
		t.Errorf("%+v", st)
	}

	// A message from the agent.
	var list struct{ Agents []agent.Config }
	ask(t, s, "POST", "/live/agents/save", map[string]any{"agent": agent.Config{Name: "Fake", Command: os.Args[0], Env: map[string]string{"FAKE_AGENT": "1"}}}, &list, 200)
	var said struct{ Title, Text string }
	do("/suggest", map[string]string{"agent": list.Agents[0].ID}, &said, 200)
	if said.Title != "Round the corners" {
		t.Errorf("%+v", said)
	}

	if runtime.GOOS != "windows" { // a hook says no: nothing stays staged, and the terminal has its words
		file(t, filepath.Join(top, ".git", "hooks", "pre-commit"), "#!/bin/sh\necho 'the tests fail'\nexit 1\n")
		_ = os.Chmod(filepath.Join(top, ".git", "hooks", "pre-commit"), 0o755)
		do("/commit", map[string]any{"message": "No"}, nil, http.StatusConflict)
		do("", none, &st, 200)
		if len(st.Staged) != 0 {
			t.Errorf("%+v", st.Staged)
		}
		now := until(t, s, "the terminal of the commit", func(st State) bool {
			return len(st.Processes) > 0 && st.Processes[len(st.Processes)-1].Name == "Commit"
		})
		p := now.Processes[len(now.Processes)-1]
		if p.Status != "ended" || p.Code == 0 || p.Quiet {
			t.Errorf("%+v", p)
		}
	}
}

func TestPlanAfterABranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	file(t, filepath.Join(dir, "package.json"), `{"scripts":{"dev":"echo one"}}`)
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.name", "Ana")
	gitIn(t, dir, "config", "user.email", "ana@example.com")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-qm", "One")
	gitIn(t, dir, "switch", "-qc", "other")
	file(t, filepath.Join(dir, "package.json"), `{"scripts":{"dev":"echo two"}}`)
	gitIn(t, dir, "commit", "-qam", "Two")
	gitIn(t, dir, "switch", "-q", "main")
	st := post2(t, s, dir)
	q := "?project=" + strconv.FormatInt(st.Project.ID, 10)
	ask(t, s, "POST", "/live/git/trust"+q, struct{}{}, nil, http.StatusOK)
	ask(t, s, "POST", "/live/git"+q, map[string]string{}, nil, 200)
	st = post(t, s, "/live/run", map[string]any{"project": st.Project.ID, "processes": st.Plan}, 200)
	if !st.Approved {
		t.Fatalf("%+v", st)
	}
	// In a terminal elsewhere.
	gitIn(t, dir, "switch", "-q", "other")
	ask(t, s, "POST", "/live/git"+q, map[string]string{}, nil, 200)
	until(t, s, "the plan to ask again", func(st State) bool { return !st.Approved && len(st.Plan) == 1 && st.Plan[0].Means == "echo two" })
}
