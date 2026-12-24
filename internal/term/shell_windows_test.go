package term

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cmd.exe looks in the folder first. What a project calls powershell.exe there must not run.
func TestShellIsNotTheProjects(t *testing.T) {
	dir := t.TempDir()
	from, err := os.Open(filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe"))
	if err != nil {
		t.Skip(err)
	}
	b, err := io.ReadAll(from)
	_ = from.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"powershell.exe", "pwsh.exe"} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir) // also if weft itself was started there
	x, _, err := Shell(dir, Events{Output: func([]byte) {}, Exit: func(int) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer x.Stop()
	if line := x.cmd.SysProcAttr.CmdLine; !strings.Contains(line, `:\`) || strings.Contains(line, dir) {
		t.Errorf("%s", line)
	}
	select {
	case <-x.Done():
		t.Error("something else ran, and ended at once")
	case <-time.After(3 * time.Second):
	}
}
