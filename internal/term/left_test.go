package term

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestPortTaken(t *testing.T) {
	for out, want := range map[string]string{
		"Error: listen EADDRINUSE: address already in use :::3000":                                     "port 3000",
		"\x1b[31mPort 5173 is already in use\x1b[0m":                                                   "port 5173",
		"listen tcp 127.0.0.1:8080: bind: address already in use":                                      "port 8080",
		"Error: That port is already in use.":                                                          "the port that this one needs",
		"listen tcp :80: bind: Only one usage of each socket address (protocol/network) is permitted.": "the port that this one needs",
		"ready on http://localhost:3000":                                                               "",
	} {
		if got, ok := PortTaken([]byte(out)); got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v", out, got, ok)
		}
	}
}

// A server that a killed weft left behind is ended. A program that only has the same number is not.
func TestLeftovers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ends them with weft")
	}
	run := func(mark string) *exec.Cmd {
		cmd := exec.Command("/bin/sh", "-c", "trap '' HUP; sleep 60 & sleep 61")
		if p, err := exec.LookPath("python3"); err == nil && runtime.GOOS == "darwin" { // there the system hides the environment of its own programs
			cmd = exec.Command(p, "-c", "import time; time.sleep(60)")
		}
		detach(cmd)
		cmd.Env = append(os.Environ(), markName+"="+mark)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { newTree(cmd.Process.Pid).kill() })
		return cmd
	}
	ours, other := run("old"), run("another")
	gone := make(chan struct{})
	go func() { _ = ours.Wait(); close(gone) }()
	file := filepath.Join(t.TempDir(), "running")
	b, _ := json.Marshal(leftover{"old", []int{ours.Process.Pid, other.Process.Pid}})
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // it is another program until exec
	CleanUp(file)
	defer func() { notes.file = "" }()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("it still runs")
	}
	if list := groups()[other.Process.Pid]; len(list) == 0 {
		t.Fatal("another program was ended")
	}
	if list := groups()[ours.Process.Pid]; len(list) != 0 {
		t.Fatal("a part still runs", list)
	}
}

func TestRunningIsNoted(t *testing.T) {
	file := filepath.Join(t.TempDir(), "running")
	CleanUp(file)
	defer func() { notes.file = "" }()
	read := func() (l leftover) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	term, err := Start("exit 0", t.TempDir(), Env(), Events{Output: func([]byte) {}, Exit: func(int) {}})
	if err != nil {
		t.Fatal(err)
	}
	if l := read(); l.Mark != notes.mark {
		t.Fatalf("%+v", l)
	}
	<-term.Done()
	if l := read(); len(l.Pids) != 0 {
		t.Fatalf("%+v", l)
	}
}
