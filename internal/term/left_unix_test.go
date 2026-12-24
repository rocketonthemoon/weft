//go:build !windows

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

// A server that a killed weft left behind is ended. A program that only has the same number is not.
func TestLeftovers(t *testing.T) {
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
