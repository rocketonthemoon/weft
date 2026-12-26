package safe

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A program that holds a file for a moment, as a virus scanner does, is waited for.
func TestSumOfHeldFile(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.css")
	if err := os.WriteFile(p, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(d)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	want, err := Sum(root, "a.css")
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0) // shared with nobody
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(200*time.Millisecond, func() { _ = windows.CloseHandle(h) })
	if got, err := Sum(root, "a.css"); err != nil || got != want {
		t.Fatalf("%q %v", got, err)
	}
}
