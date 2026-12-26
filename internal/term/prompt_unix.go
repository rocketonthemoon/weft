//go:build unix

package term

import (
	"github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/unix"
)

// AtPrompt says whether the shell itself has the terminal, and no command that it started.
func (t *Term) AtPrompt() bool {
	u, ok := t.tty.(pty.UnixPty)
	if !ok || !t.hangs {
		return false
	}
	group := 0
	err := u.Control(func(fd uintptr) { group, _ = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) })
	return err == nil && group == t.cmd.Process.Pid
}
