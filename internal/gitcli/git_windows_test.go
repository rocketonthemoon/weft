package gitcli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rocketonthemoon/weft/internal/term"
)

// Windows looks for a program in the folder first. What a project calls git.exe there must not run.
func TestGitIsNotTheProjects(t *testing.T) {
	dir := t.TempDir()
	if err := Start(t.Context(), dir, os.Environ()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "whoami.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "git.exe"), b, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir) // also if weft itself was started there
	r, err := Open(t.Context(), dir, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(t.Context(), nil, "status"); err != nil {
		t.Errorf("another program ran: %v", err)
	}
	if bin, err := term.Find("git", os.Environ()); err != nil || !filepath.IsAbs(bin) || filepath.Dir(bin) == dir {
		t.Errorf("%q %v", bin, err)
	}
}
