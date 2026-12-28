//go:build !windows

package term

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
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

func (t *tree) ask() { t.signal(syscall.SIGTERM, nil, false) }

// hang tells all of it that the terminal is gone.
func (t *tree) hang() { t.signal(syscall.SIGHUP, nil, false) }

func (t *tree) kill() {
	var marked []int
	hasMarked := false
	if t.mark != "" {
		marked = withMark(t.mark)
		hasMarked = true
	}
	for range 20 {
		if t.signal(syscall.SIGKILL, marked, hasMarked) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// signal returns how many processes are left to be told.
func (t *tree) signal(s syscall.Signal, marked []int, hasMarked bool) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, pid := range t.others(marked, hasMarked) { // before the parents die, and with them the way to their children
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
	for _, pid := range t.others(nil, false) {
		t.seen[pid] = true
	}
}

// others lists running descendants that are outside of the group.
func (t *tree) others(marked []int, hasMarked bool) []int {
	var found []int
	for pid, p := range t.all(marked, hasMarked, false) {
		if p.group != t.pid {
			found = append(found, pid)
		}
	}
	return found
}

func (t *tree) alive() map[int]string {
	out := map[int]string{}
	for pid, p := range t.all(nil, false, true) {
		out[pid] = p.command
	}
	return out
}

type running struct {
	group   int
	command string
}

// all lists what runs of the group and what descends from the command, without the command itself.
func (t *tree) all(marked []int, hasMarked, needCmd bool) map[int]running {
	children, every, found := map[int][]int{}, map[int]running{}, map[int]running{}
	if runtime.GOOS == "linux" {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return nil
		}
		for _, d := range entries {
			pid, err := strconv.Atoi(d.Name())
			if err != nil {
				continue
			}
			b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
			if err != nil {
				continue
			}
			end := bytes.LastIndexByte(b, ')')
			if end < 0 || end+2 >= len(b) {
				continue
			}
			state, ppid, pgid, ok := parseProcStat(b[end+2:])
			if !ok || state == 'Z' {
				continue
			}
			children[ppid] = append(children[ppid], pid)
			r := running{group: pgid}
			every[pid] = r
			if pgid == t.pid && pid != t.pid {
				found[pid] = r
			}
		}
	} else {
		out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,stat=,args=").Output()
		if err != nil {
			return nil
		}
		for line := range strings.Lines(string(out)) {
			pid, parent, group, stat, args, ok := parsePSLine(line)
			if !ok || strings.HasPrefix(stat, "Z") {
				continue
			}
			children[parent] = append(children[parent], pid)
			every[pid] = running{group, args}
			if group == t.pid && pid != t.pid {
				found[pid] = every[pid]
			}
		}
	}
	if !hasMarked && t.mark != "" {
		marked = withMark(t.mark)
	}
	for _, pid := range marked {
		if p, ok := every[pid]; ok && pid != t.pid {
			found[pid] = p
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
	if needCmd && runtime.GOOS == "linux" {
		for pid, p := range found {
			if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline"); err == nil {
				p.command = strings.TrimSpace(string(bytes.ReplaceAll(b, []byte{0}, []byte{' '})))
				found[pid] = p
			}
		}
	}
	return found
}

// parseProcStat parses "<state> <ppid> <pgrp> ..." from /proc/<pid>/stat after ") ".
func parseProcStat(rest []byte) (state byte, ppid, pgid int, ok bool) {
	if len(rest) < 2 || rest[1] != ' ' {
		return 0, 0, 0, false
	}
	state = rest[0]
	var n int
	ppid, n = parseInt(rest[2:])
	if n == 0 {
		return 0, 0, 0, false
	}
	rest = rest[2+n:]
	if len(rest) == 0 || rest[0] != ' ' {
		return 0, 0, 0, false
	}
	pgid, n = parseInt(rest[1:])
	return state, ppid, pgid, n > 0
}

func parseInt(b []byte) (val, consumed int) {
	for consumed < len(b) && b[consumed] >= '0' && b[consumed] <= '9' {
		val = val*10 + int(b[consumed]-'0')
		consumed++
	}
	return val, consumed
}

func parsePSLine(line string) (pid, ppid, pgid int, stat, args string, ok bool) {
	s := strings.TrimLeft(line, " \t")
	take := func() (string, bool) {
		if s == "" {
			return "", false
		}
		i := strings.IndexAny(s, " \t\r\n")
		if i < 0 {
			tok := s
			s = ""
			return tok, true
		}
		tok := s[:i]
		s = strings.TrimLeft(s[i:], " \t")
		return tok, true
	}
	p0, ok0 := take()
	p1, ok1 := take()
	p2, ok2 := take()
	p3, ok3 := take()
	if !ok0 || !ok1 || !ok2 || !ok3 {
		return 0, 0, 0, "", "", false
	}
	pid, _ = strconv.Atoi(p0)
	ppid, _ = strconv.Atoi(p1)
	pgid, _ = strconv.Atoi(p2)
	return pid, ppid, pgid, p3, strings.TrimRight(s, "\r\n"), true
}

// detach keeps a shell that thinks it is interactive away from weft's own terminal.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func windowsShell(pty.Pty, string) *pty.Cmd { panic("not Windows") }
