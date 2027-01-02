//go:build !windows

package live

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe has nothing to read until somebody writes to it, so a request for it must not wait.
func TestPipeIsNoFile(t *testing.T) {
	d := newDeck(t, nil)
	tmp := filepath.Join(t.TempDir(), "p.mp4")
	for _, p := range []string{filepath.Join(d.dir, "pipe.png"), tmp} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Skip(err)
		}
	}
	d.ask("hand " + tmp + " | x")
	_, list := d.read(d.thread)
	entry := 0
	for _, e := range list {
		if e.Tool != nil && e.Tool.HandsOver() {
			entry = e.ID
		}
	}
	h := remoteHost{s: d.s}
	for name, open := range map[string]func() error{
		"project": func() error { _, err := h.openProjectFile("pipe.png"); return err },
		"handed":  func() error { _, err := h.HandedFile(t.Context(), d.thread, entry, 0); return err },
	} {
		done := make(chan error, 1)
		go func() { done <- open() }()
		select {
		case err := <-done:
			if err == nil {
				t.Error(name, "opened a pipe")
			}
		case <-time.After(5 * time.Second):
			t.Error(name, "waits for a pipe")
		}
	}
}
