package term

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	pty "github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/windows"
)

// tree is a job object: Windows ends everything in it when the job is ended or weft goes away.
type tree struct {
	job  windows.Handle
	mark string // the job knows without it
}

func newTree(pid int) *tree {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return &tree{}
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
		LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
	}}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return &tree{}
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err == nil {
		_ = windows.AssignProcessToJobObject(job, p)
		_ = windows.CloseHandle(p)
	}
	return &tree{job: job}
}

// ask ends the job: Windows has no way to ask a program in another console.
func (t *tree) ask() { t.kill() }

func (t *tree) hang() { t.kill() }

func (t *tree) look() {} // the job holds all of it

func (t *tree) alive() map[int]string { return nil }

func (t *tree) kill() {
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
	}
}

func (t *tree) close() {
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
	}
}

func detach(cmd *exec.Cmd) {}

// Quote gives cmd.exe a command as it is: it has quoting rules of its own, and with /s it takes everything between the
// outer quotes unchanged.
func Quote(cmd *exec.Cmd, sh, command string) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdLine(sh, command)}
}

func cmdLine(sh, command string) string { return `"` + sh + `" /d /s /c "` + command + `"` }

func windowsShell(tty pty.Pty, command string) *pty.Cmd {
	sh := os.Getenv("ComSpec")
	if sh == "" {
		sh = "cmd.exe"
	}
	c := tty.Command(sh)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdLine(sh, command)}
	return c
}
