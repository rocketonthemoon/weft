//go:build !windows

package renderer

import (
	"os/exec"
	"syscall"
)

type procGuard struct{}

func configureProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachProcessTree(*exec.Cmd) *procGuard { return nil }
func (*procGuard) close()                    {}

func killProcessTree(cmd *exec.Cmd, _ *procGuard) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
}
