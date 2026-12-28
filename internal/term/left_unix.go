//go:build !windows

package term

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func endLeftovers(old leftover) {
	mark := markName + "=" + old.Mark
	list := groups()
	var ours []*tree
	for _, pid := range old.Pids {
		if pid > 1 && slices.ContainsFunc(list[pid], func(p int) bool { return hasMark(p, mark) }) {
			ours = append(ours, newTree(pid))
		}
	}
	if len(ours) == 0 {
		return
	}
	for _, t := range ours {
		t.ask()
	}
	for range 40 { // two seconds
		if !slices.ContainsFunc(ours, func(t *tree) bool { return syscall.Kill(-t.pid, 0) == nil }) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, t := range ours {
		t.kill()
	}
}

// groups lists the running processes by their group.
func groups() map[int][]int {
	out, err := exec.Command("ps", "-A", "-o", "pid=,pgid=,stat=").Output()
	if err != nil {
		return nil
	}
	m := map[int][]int{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 3 || strings.HasPrefix(f[2], "Z") {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		group, _ := strconv.Atoi(f[1])
		m[group] = append(m[group], pid)
	}
	return m
}

// withMark lists the processes that started with it in their environment.
func withMark(mark string) []int {
	var out []int
	if runtime.GOOS == "linux" {
		list, _ := os.ReadDir("/proc")
		for _, d := range list {
			if pid, err := strconv.Atoi(d.Name()); err == nil && hasMark(pid, mark) {
				out = append(out, pid)
			}
		}
		return out
	}
	list, _ := exec.Command("ps", "-A", "-E", "-ww", "-o", "pid=,command=").Output()
	for line := range strings.Lines(string(list)) {
		if f := strings.Fields(line); slices.Contains(f, mark) {
			if pid, err := strconv.Atoi(f[0]); err == nil {
				out = append(out, pid)
			}
		}
	}
	return out
}

// hasMark looks into the environment that a process started with.
func hasMark(pid int, mark string) bool {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
		if err != nil {
			return false
		}
		target := []byte(mark)
		for len(b) >= len(target) {
			i := bytes.Index(b, target)
			if i < 0 {
				return false
			}
			end := i + len(target)
			if (i == 0 || b[i-1] == 0) && (end == len(b) || b[end] == 0) {
				return true
			}
			b = b[i+1:]
		}
		return false
	}
	out, err := exec.Command("ps", "-E", "-ww", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return err == nil && slices.Contains(strings.Fields(string(out)), mark)
}
