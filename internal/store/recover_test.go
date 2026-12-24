package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func (s *Store) must(t *testing.T, folder string) {
	t.Helper()
	if _, err := s.OpenProject(t.Context(), folder); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, s *Store) (out []string) {
	t.Helper()
	list, err := s.Projects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		out = append(out, p.Name)
	}
	return out
}

func TestDamagedFileIsReplacedByABackup(t *testing.T) {
	for name, harm := range map[string]func(t *testing.T, file string){
		"scrambled": func(t *testing.T, file string) {
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for i := 5000; i < len(b); i += 7 {
				b[i] ^= 0x5a
			}
			if err := os.WriteFile(file, b, 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"not a database": func(t *testing.T, file string) {
			if err := os.WriteFile(file, []byte("this is something else entirely, and long enough to be read as a header of a file\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"cut": func(t *testing.T, file string) {
			i, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Truncate(file, i.Size()/2); err != nil {
				t.Fatal(err)
			}
		},
		"gone": func(t *testing.T, file string) {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		},
		"empty": func(t *testing.T, file string) {
			if err := os.Truncate(file, 0); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "weft.db")
			s, m, err := OpenOrMend(t.Context(), file)
			if err != nil || m != nil {
				t.Fatal(m, err)
			}
			s.must(t, "/harbor")
			if err := s.BackUp(t.Context(), file); err != nil {
				t.Fatal(err)
			}
			s.must(t, "/later")
			_ = s.Close()
			// The newest backup is no good either.
			bad := filepath.Join(backupDir(file), "weft-29990101-000000.db")
			if err := os.WriteFile(bad, []byte("half a backup, but not a good one"), 0o600); err != nil {
				t.Fatal(err)
			}
			soon := time.Now().Add(time.Hour)
			if err := os.Chtimes(bad, soon, soon); err != nil {
				t.Fatal(err)
			}
			harm(t, file)
			s, m, err = OpenOrMend(t.Context(), file)
			if err != nil || m == nil || m.From.IsZero() {
				t.Fatal(m, err)
			}
			defer func() { _ = s.Close() }()
			if got := names(t, s); len(got) != 1 || got[0] != "harbor" {
				t.Fatal(got)
			}
			if aside := m.Aside != ""; aside != (name != "gone" && name != "empty") {
				t.Fatal(m)
			} else if aside {
				if _, err := os.Stat(m.Aside); err != nil {
					t.Fatal("the damaged file is lost", err)
				}
			}
			s.must(t, "/again") // it can be written
		})
	}
}

func TestDamagedWithoutABackup(t *testing.T) {
	file := filepath.Join(t.TempDir(), "weft.db")
	if err := os.WriteFile(file, []byte("something else entirely, long enough to be read as the header of a database file, and more\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, m, err := OpenOrMend(t.Context(), file)
	if err != nil || m == nil || m.Aside == "" || !m.From.IsZero() {
		t.Fatal(m, err)
	}
	defer func() { _ = s.Close() }()
	s.must(t, "/harbor")
}

// What is no damage must not be treated as one.
func TestOtherTroubleIsNotDamage(t *testing.T) {
	file := filepath.Join(t.TempDir(), "weft.db")
	s, err := open(t.Context(), file, append(append([]string{}, steps...), "CREATE TABLE later (a TEXT) STRICT"))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if _, m, err := OpenOrMend(t.Context(), file); !errors.Is(err, ErrNewer) || m != nil {
		t.Fatal(m, err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("a newer file was moved")
	}
}

func TestBackUps(t *testing.T) {
	file := filepath.Join(t.TempDir(), "weft.db")
	s := openTest(t, file)
	clock := time.Now().Add(-240 * time.Hour)
	s.now = func() time.Time { return clock }
	count := func() int { l, _ := os.ReadDir(backupDir(file)); return len(l) }
	for day := range 8 {
		for range 2 { // the second one the same day does nothing
			if err := s.BackUp(t.Context(), file); err != nil {
				t.Fatal(err)
			}
		}
		if got, want := count(), min(day+1, keepBackups); got != want {
			t.Fatalf("day %d: %d backups, want %d", day, got, want)
		}
		clock = clock.Add(25 * time.Hour)
	}
	clock = clock.Add(-1000 * time.Hour) // the clock was wrong
	if err := s.BackUp(t.Context(), file); err != nil || count() != keepBackups {
		t.Fatal(err, count())
	}
}
