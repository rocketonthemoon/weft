//go:build windows

package renderer

import (
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type procGuard struct {
	mu  sync.Mutex
	job windows.Handle
}

func configureProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// attachProcessTree binds cmd's started process to a Windows Job Object configured with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so all descendant browser/GPU/renderer processes exit
// immediately if weft exits or crashes.
func attachProcessTree(cmd *exec.Cmd) *procGuard {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil || job == 0 {
		return nil
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil || proc == 0 {
		_ = windows.CloseHandle(job)
		return nil
	}
	err = windows.AssignProcessToJobObject(job, proc)
	_ = windows.CloseHandle(proc)
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil
	}
	return &procGuard{job: job}
}

func (g *procGuard) terminate() bool {
	if g == nil {
		return false
	}
	g.mu.Lock()
	job := g.job
	g.job = 0
	g.mu.Unlock()
	if job == 0 {
		return false
	}
	err := windows.TerminateJobObject(job, 1)
	_ = windows.CloseHandle(job)
	return err == nil
}

func (g *procGuard) close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	job := g.job
	g.job = 0
	g.mu.Unlock()
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func killProcessTree(cmd *exec.Cmd, guard *procGuard) {
	if guard.terminate() {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		return
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		tk := exec.Command("taskkill", "/pid", strconv.Itoa(pid), "/T", "/F")
		tk.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = tk.Run()
	}
	_ = cmd.Process.Kill()
}
