package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func openTest(t *testing.T, file string) *Store {
	t.Helper()
	s, err := Open(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestProjectsAndSettingsSurviveReopen(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a folder with # and ?", "weft.db")
	if runtime.GOOS == "windows" {
		file = filepath.Join(t.TempDir(), "a folder with #", "weft.db")
	}
	s := openTest(t, file)
	clock := time.UnixMilli(1000)
	s.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	dir := t.TempDir()
	first, err := s.OpenProject(t.Context(), filepath.Join(dir, "harbor"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenProject(t.Context(), filepath.Join(dir, "atlas")); err != nil {
		t.Fatal(err)
	}
	again, err := s.OpenProject(t.Context(), filepath.Join(dir, "harbor"))
	if err != nil || again.ID != first.ID {
		t.Fatalf("opening again made another project: %+v %v", again, err)
	}
	for _, plan := range []string{"one", "two"} {
		if err := s.ApproveRunPlan(t.Context(), first.ID, plan); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.ApprovedRunPlan(t.Context(), first.ID); p != "two" || err != nil {
		t.Fatalf("approved plan = %q, %v", p, err)
	}
	if p, err := s.ApprovedRunPlan(t.Context(), 99); p != "" || err != nil {
		t.Fatalf("a plan nobody approved = %q, %v", p, err)
	}
	if err := s.SetSetting(t.Context(), "layout", "a"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(t.Context(), "layout", "b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTest(t, file)
	list, err := s.Projects(t.Context())
	if err != nil || len(list) != 2 || list[0].Name != "harbor" || list[1].Name != "atlas" {
		t.Fatalf("projects = %+v, %v", list, err)
	}
	if v, ok, err := s.Setting(t.Context(), "layout"); v != "b" || !ok || err != nil {
		t.Fatalf("setting = %q %v %v", v, ok, err)
	}
	if _, ok, err := s.Setting(t.Context(), "never set"); ok || err != nil {
		t.Fatalf("missing setting = %v %v", ok, err)
	}
	if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("others can read the file: %v %v", info.Mode(), err)
	}
}

func TestUpgradeKeepsDataAndABackup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "weft.db")
	s := openTest(t, file)
	if _, err := s.OpenProject(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	// A step that fails changes nothing.
	bad := append(append([]string{}, steps...), "CREATE TABLE extra (a TEXT) STRICT; SELECT nonsense FROM nowhere")
	if _, err := open(t.Context(), file, bad); err == nil {
		t.Fatal("a broken step was accepted")
	}
	good := append(append([]string{}, steps...), "CREATE TABLE extra (a TEXT) STRICT")
	s, err := open(t.Context(), file, good)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.Projects(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("projects after the upgrade = %v, %v", list, err)
	}
	_ = s.Close()

	// The backup is a complete file of the old version.
	old := openTest(t, fmt.Sprintf("%s.v%d.bak", file, len(steps)))
	if list, err := old.Projects(t.Context()); err != nil || len(list) != 1 {
		t.Fatalf("projects in the backup = %v, %v", list, err)
	}
	// An older weft leaves a newer file alone.
	if _, err := Open(t.Context(), file); !errors.Is(err, ErrNewer) {
		t.Fatalf("opening a newer file: %v", err)
	}
}

func TestTwoWindowsWriteAtOnce(t *testing.T) {
	file := filepath.Join(t.TempDir(), "weft.db")
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for w := range 2 {
		wg.Go(func() {
			s, err := Open(context.Background(), file) // both also create the tables
			if err != nil {
				errs <- err
				return
			}
			defer func() { _ = s.Close() }()
			for i := range 50 {
				if err := s.SetSetting(context.Background(), fmt.Sprintf("%d-%d", w, i), "x"); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
