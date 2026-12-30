package live

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListFoldersFastPathAndSymlinks(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{
		filepath.Join(home, "zeta"),
		filepath.Join(home, "Alpha"),
		filepath.Join(home, ".hidden"),
		filepath.Join(home, "node_modules"),
		filepath.Join(home, "Library"),
		outside,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "notes.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Alpha"), filepath.Join(home, "link-in")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "link-out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "missing"), filepath.Join(home, "link-broken")); err != nil {
		t.Fatal(err)
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}

	var statCalls []string
	ops := folderBrowseOps{
		readTimeout:    time.Second,
		symlinkTimeout: time.Second,
		readDir:        os.ReadDir,
		evalSymlinks: func(p string) (string, error) {
			if p != realHome && filepath.Dir(p) == realHome {
				statCalls = append(statCalls, filepath.Base(p))
			}
			return filepath.EvalSymlinks(p)
		},
		stat: os.Stat,
	}

	res, err := listSingleFolder(t.Context(), realHome, realHome, ops)
	if err != nil {
		t.Fatalf("listSingleFolder: %v", err)
	}
	if res.CanGoUp || res.Parent != "" {
		t.Fatalf("expected home to have CanGoUp=false, got %+v", res)
	}
	wantNames := []string{"Alpha", "link-in", "zeta"}
	if len(res.Entries) != len(wantNames) {
		t.Fatalf("entries = %+v, want names %v", res.Entries, wantNames)
	}
	for i, w := range wantNames {
		if res.Entries[i].Name != w {
			t.Fatalf("entry[%d] = %q, want %q", i, res.Entries[i].Name, w)
		}
	}
	// Real directories and regular files must never trigger EvalSymlinks.
	for _, name := range statCalls {
		if name == "Alpha" || name == "zeta" || name == "notes.txt" {
			t.Fatalf("unexpected EvalSymlinks call on non-symlink entry %q (calls=%v)", name, statCalls)
		}
	}
}

func TestListFoldersHungSymlinkDoesNotBlockRealDirs(t *testing.T) {
	home := t.TempDir()
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(realHome, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realHome, "projects"), filepath.Join(realHome, "slow-link")); err != nil {
		t.Fatal(err)
	}

	unblock := make(chan struct{})
	t.Cleanup(func() { close(unblock) })
	ops := folderBrowseOps{
		readTimeout:    500 * time.Millisecond,
		symlinkTimeout: 40 * time.Millisecond,
		readDir:        os.ReadDir,
		evalSymlinks: func(p string) (string, error) {
			if filepath.Base(p) == "slow-link" {
				<-unblock
			}
			return filepath.EvalSymlinks(p)
		},
		stat: os.Stat,
	}

	res, err := listSingleFolder(t.Context(), realHome, realHome, ops)
	if err != nil {
		t.Fatalf("expected real dirs despite hung symlink, got err: %v", err)
	}
	if len(res.Entries) != 1 || res.Entries[0].Name != "projects" {
		t.Fatalf("entries = %+v, want [projects]", res.Entries)
	}
}

func TestListFoldersFallbackToHomeAndExplicitErrors(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	desktop := filepath.Join(home, "Desktop")
	if err := os.MkdirAll(desktop, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "code"), 0o755); err != nil {
		t.Fatal(err)
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	realDesktop, err := filepath.EvalSymlinks(desktop)
	if err != nil {
		t.Fatal(err)
	}

	unblock := make(chan struct{})
	t.Cleanup(func() { close(unblock) })
	ops := folderBrowseOps{
		readTimeout:    40 * time.Millisecond,
		symlinkTimeout: 40 * time.Millisecond,
		readDir: func(p string) ([]os.DirEntry, error) {
			if p == realDesktop {
				<-unblock
			}
			return os.ReadDir(p)
		},
		evalSymlinks: filepath.EvalSymlinks,
		stat:         os.Stat,
	}

	// Empty requested dir falls back cleanly to $HOME when the default parent times out.
	res, err := listFoldersWithFallback(t.Context(), realHome, realDesktop, "", ops)
	if err != nil {
		t.Fatalf("expected fallback to home on timeout, got err: %v", err)
	}
	if res.Current != realHome {
		t.Fatalf("current = %q, want %q", res.Current, realHome)
	}

	// Explicit requested dir surfaces the clear timeout error instead of silently falling back.
	if _, err := listFoldersWithFallback(t.Context(), realHome, realDesktop, realDesktop, ops); !errors.Is(err, errFolderTimeout) {
		t.Fatalf("expected errFolderTimeout for explicit dir, got %v", err)
	}

	// Permission denied surfaces errFolderPermission for explicit dir.
	permOps := defaultFolderBrowseOps()
	permOps.readDir = func(string) ([]os.DirEntry, error) { return nil, os.ErrPermission }
	if _, err := listFoldersWithFallback(t.Context(), realHome, realDesktop, realDesktop, permOps); !errors.Is(err, errFolderPermission) {
		t.Fatalf("expected errFolderPermission for explicit dir, got %v", err)
	}
}

func TestListFoldersSortsBeforeCap(t *testing.T) {
	home := t.TempDir()
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxFolderEntries+10; i++ {
		name := fmt.Sprintf("dir-%03d", i)
		if err := os.MkdirAll(filepath.Join(realHome, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(realHome, "aaa-first"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, err := listSingleFolder(t.Context(), realHome, realHome, defaultFolderBrowseOps())
	if err != nil {
		t.Fatalf("listSingleFolder: %v", err)
	}
	if len(res.Entries) != maxFolderEntries {
		t.Fatalf("len = %d, want %d", len(res.Entries), maxFolderEntries)
	}
	if res.Entries[0].Name != "aaa-first" {
		t.Fatalf("first entry = %q, want aaa-first", res.Entries[0].Name)
	}
}
