package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	keepBackups = 5
	backupEvery = 24 * time.Hour

	sqlitePerm     = 3
	sqliteReadOnly = 8
	sqliteCantOpen = 14
	sqliteFull     = 13
	sqliteCorrupt  = 11
	sqliteNotADB   = 26
)

// Mended tells what OpenOrMend had to do. Without trouble it is empty.
type Mended struct {
	Aside string    // where the damaged file is now, "" if it was gone
	From  time.Time // when the backup was made that took its place, zero if there was none
}

func code(err error) int {
	var e interface{ Code() int }
	if errors.As(err, &e) {
		return e.Code() & 0xff
	}
	return 0
}

// Damaged tells whether an error means that the state file is broken.
func Damaged(err error) bool { c := code(err); return c == sqliteCorrupt || c == sqliteNotADB }

// Busy tells whether another program holds the state file.
func Busy(err error) bool { return code(err) == sqliteBusy }

// ReadOnly tells whether weft may not write the state file.
func ReadOnly(err error) bool {
	c := code(err)
	return c == sqliteReadOnly || c == sqliteCantOpen || c == sqlitePerm
}

// Full tells whether there was no room to save something.
func Full(err error) bool { return code(err) == sqliteFull }

// OpenOrMend opens the state file. If it is damaged or gone, the newest good backup takes its place. The damaged file is
// put aside, never deleted.
func OpenOrMend(ctx context.Context, file string) (*Store, *Mended, error) {
	return openOrMend(ctx, file, time.Now())
}

func openOrMend(ctx context.Context, file string, now time.Time) (*Store, *Mended, error) {
	backups := backupsOf(file)
	info, err := os.Stat(file)
	missing := errors.Is(err, os.ErrNotExist) || err == nil && info.Size() == 0
	if !missing || len(backups) == 0 {
		s, err := openWhole(ctx, file)
		if err == nil || !Damaged(err) {
			return s, nil, err
		}
	}
	var m Mended
	if !missing {
		m.Aside = fmt.Sprintf("%s.damaged-%s", file, now.Format("20060102-150405"))
	}
	for _, end := range []string{"", "-wal", "-shm"} {
		if missing { // what is left of a file that is gone does not fit to the backup
			err = os.Remove(file + end)
		} else {
			err = os.Rename(file+end, m.Aside+end)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
	}
	for _, b := range backups {
		info, err := os.Stat(b)
		if err != nil || copyWhole(b, file) != nil {
			continue
		}
		s, err := openWhole(ctx, file)
		if err == nil {
			m.From = info.ModTime()
			return s, &m, nil
		}
		for _, end := range []string{"", "-wal", "-shm"} {
			_ = os.Remove(file + end) // only the copy of a backup that is no good
		}
	}
	s, err := Open(ctx, file)
	return s, &m, err
}

// openWhole opens the file and looks at all of it.
func openWhole(ctx context.Context, file string) (*Store, error) {
	s, err := Open(ctx, file)
	if err != nil {
		return nil, err
	}
	var said string
	if err = s.db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&said); err == nil && said != "ok" {
		err = damaged(said)
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

type damaged string

func (d damaged) Error() string { return "the state file is damaged: " + string(d) }
func (d damaged) Code() int     { return sqliteCorrupt }

func backupDir(file string) string { return filepath.Join(filepath.Dir(file), "backups") }

// backupsOf lists the backups, the newest first.
func backupsOf(file string) []string {
	daily, _ := os.ReadDir(backupDir(file))
	var list []string
	for _, e := range daily {
		if strings.HasPrefix(e.Name(), "weft-") && strings.HasSuffix(e.Name(), ".db") {
			list = append(list, filepath.Join(backupDir(file), e.Name()))
		}
	}
	upgrades, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range upgrades {
		if strings.HasPrefix(e.Name(), filepath.Base(file)+".v") && strings.HasSuffix(e.Name(), ".bak") {
			list = append(list, filepath.Join(filepath.Dir(file), e.Name()))
		}
	}
	made := map[string]time.Time{}
	for _, f := range list {
		if i, err := os.Stat(f); err == nil {
			made[f] = i.ModTime()
		}
	}
	slices.SortFunc(list, func(a, b string) int { return made[b].Compare(made[a]) })
	return list
}

func copyWhole(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	temp := to + ".new"
	out, err := os.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Sync(), out.Close()); err == nil {
		err = os.Rename(temp, to)
	}
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}

// BackUp makes a backup if the last one is older than a day, and keeps the newest ones.
func (s *Store) BackUp(ctx context.Context, file string) error {
	dir, now := backupDir(file), s.now()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	daily := slices.DeleteFunc(backupsOf(file), func(f string) bool { return filepath.Dir(f) != dir })
	if len(daily) > 0 {
		// The clock can have been wrong: a backup of the future is no reason to wait.
		if i, err := os.Stat(daily[0]); err == nil && now.Sub(i.ModTime()).Abs() < backupEvery {
			return nil
		}
	}
	temp := filepath.Join(dir, "new.db")
	if err := os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", temp); err != nil { // it reads all, so a damaged file makes no backup
		_ = os.Remove(temp)
		return err
	}
	f, err := os.OpenFile(temp, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(0o600), f.Sync(), f.Close(), os.Chtimes(temp, now, now)); err != nil {
		return err
	}
	name := filepath.Join(dir, "weft-"+now.UTC().Format("20060102-150405")+".db")
	if err := os.Rename(temp, name); err != nil {
		return err
	}
	daily = append([]string{name}, daily...)
	for _, old := range daily[min(keepBackups, len(daily)):] {
		_ = os.Remove(old)
	}
	return nil
}
