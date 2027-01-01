package live

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/rocketonthemoon/weft/internal/remote"
)

// A phone opens what is known already, and what it can find from the home folder on. Nothing hidden, nothing elsewhere.
func TestPhoneOpensOnlyWhatItMayLookAt(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	for _, d := range []string{"app", ".aws", ".config/tool"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := newDeck(t, nil)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	h := remoteHost{s: d.s}
	elsewhere := t.TempDir()
	if err := os.Symlink(filepath.Join(home, ".aws"), filepath.Join(home, "link")); err != nil {
		t.Logf("no links here: %v", err)
	}
	for _, folder := range []string{elsewhere, filepath.Join(home, ".aws"), filepath.Join(home, ".config", "tool"), filepath.Join(home, "link"), "app", ""} {
		if _, err := h.OpenProject(t.Context(), folder); err == nil {
			t.Errorf("a phone opened %q", folder)
		}
	}
	for _, folder := range []string{filepath.Join(home, ".aws"), filepath.Join(home, ".config")} {
		if _, err := h.ListFolders(t.Context(), folder); err == nil {
			t.Errorf("a phone looked into %q", folder)
		}
		if _, err := h.CreateProject(t.Context(), folder, "new"); err == nil {
			t.Errorf("a phone made a folder in %q", folder)
		}
	}
	if _, err := h.OpenProject(t.Context(), filepath.Join(home, "app")); err != nil {
		t.Errorf("a folder in the home folder: %v", err)
	}
	if _, err := h.OpenProject(t.Context(), d.dir); err != nil {
		t.Errorf("a project that weft knows: %v", err)
	}
}

// A link with a harmless name does not lead a phone to what it may not read.
func TestPhoneDoesNotFollowALinkToASecret(t *testing.T) {
	d := newDeck(t, nil)
	file(t, filepath.Join(d.dir, ".env"), "KEY=abc")
	file(t, filepath.Join(d.dir, ".git", "config"), "[remote]")
	h := remoteHost{s: d.s}
	for name, to := range map[string]string{"notes-link.txt": ".env", "folder": ".git"} {
		if err := os.Symlink(to, filepath.Join(d.dir, name)); err != nil {
			t.Skipf("no links here: %v", err)
		}
	}
	for _, p := range []string{"notes-link.txt", "folder/config", ".env", ".git/config"} {
		if of, err := h.OpenFile(t.Context(), "", p); !errors.Is(err, remote.ErrForbiddenPath) {
			if err == nil {
				_ = of.Reader.Close()
			}
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := os.Symlink("notes.txt", filepath.Join(d.dir, "fine.txt")); err != nil {
		t.Fatal(err)
	}
	of, err := h.OpenFile(t.Context(), "", "fine.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = of.Reader.Close() }()
	if b, _ := io.ReadAll(of.Reader); string(b) != "notes" {
		t.Errorf("fine.txt = %q", b)
	}
}
