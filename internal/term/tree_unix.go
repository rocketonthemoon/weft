//go:build !windows

package term

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	pty "github.com/aymanbagabas/go-pty"
)

// tree is a command with everything it started. The terminal gives the command a process group of its own; what it
// starts normally stays in it. Programs that made another group are found through their parents.
type tree struct {
	pid  int
	mark string // in the environment of all that it started, or ""
	mu   sync.Mutex
	seen map[int]bool // found outside of the group: once their parents are gone they can't be found again
}

func newTree(pid int) *tree { return &tree{pid: pid, seen: map[int]bool{}} }

func (t *tree) close() {}

// Quote is only needed for the shell of Windows.
func Quote(*exec.Cmd, string, string) {}

func (t *tree) ask() { t.signal(syscall.SIGTERM) }

// hang tells all of it that the terminal is gone.
func (t *tree) hang() { t.signal(syscall.SIGHUP) }

func (t *tree) kill() {
	for range 20 {
		if t.signal(syscall.SIGKILL) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// signal returns how many processes are left to be told.
func (t *tree) signal(s syscall.Signal) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, pid := range t.others() { // before the parents die, and with them the way to their children
		t.seen[pid] = true
	}
	if syscall.Kill(-t.pid, s) == nil {
		n++
	}
	for pid := range t.seen {
		if syscall.Kill(pid, s) == nil {
			n++
		} else {
			delete(t.seen, pid)
		}
	}
	return n
}

func (t *tree) look() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, pid := range t.others() {
		t.seen[pid] = true
	}
}

// others lists running descendants that are outside of the group.
func (t *tree) others() []int {
	var found []int
	for pid, p := range t.all() {
		if p.group != t.pid {
			found = append(found, pid)
		}
	}
	return found
}

func (t *tree) alive() map[int]string {
	out := map[int]string{}
	for pid, p := range t.all() {
		out[pid] = p.command
	}
	return out
}

type running struct {
	group   int
	command string
}

// all lists what runs of the group and what descends from the command, without the command itself.
func (t *tree) all() map[int]running {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,stat=,args=").Output()
	if err != nil {
		return nil
	}
	children, every, found := map[int][]int{}, map[int]running{}, map[int]running{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 5 || strings.HasPrefix(f[3], "Z") {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		parent, _ := strconv.Atoi(f[1])
		group, _ := strconv.Atoi(f[2])
		children[parent] = append(children[parent], pid)
		every[pid] = running{group, strings.Join(f[4:], " ")}
		if group == t.pid && pid != t.pid {
			found[pid] = every[pid]
		}
	}
	if t.mark != "" {
		for _, pid := range withMark(t.mark) {
			if p, ok := every[pid]; ok && pid != t.pid {
				found[pid] = p
			}
		}
	}
	todo := []int{t.pid}
	for len(todo) > 0 {
		next := children[todo[0]]
		todo = append(todo[1:], next...)
		for _, pid := range next {
			if p, ok := every[pid]; ok {
				found[pid] = p
			}
		}
	}
	return found
}

// detach keeps a shell that thinks it is interactive away from weft's own terminal.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func windowsShell(pty.Pty, string) *pty.Cmd { panic("not Windows") }
