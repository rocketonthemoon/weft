package history

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
)

// ErrNoFolder means that the project's folder is not there: renamed, deleted, or on a drive that is gone.
var ErrNoFolder = errors.New("the folder of the project is gone")

// ErrOtherFolder means that another folder has its place now, such as the empty one that a drive leaves behind.
var ErrOtherFolder = errors.New("another folder is in the place of the project")

// Here tells whether the folder is still the one that was opened. Nothing is written into another one.
func (b *Book) Here() error {
	now, err := os.Stat(b.folder)
	switch {
	case err != nil || !now.IsDir():
		return ErrNoFolder
	case b.was != nil && !os.SameFile(b.was, now):
		return ErrOtherFolder
	}
	return nil
}

// maxRemembered is the largest file that is kept only in case.
const maxRemembered = 50 << 20

// Remember keeps files as they are now, before something else than weft may change them. must names those that will be
// overwritten: without a copy of them it is an error.
func (b *Book) Remember(ctx context.Context, before string, files, must []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var list []store.OpFile
	seen := map[string]bool{}
	add := func(p string, needed bool) error {
		if seen[p] {
			return nil
		}
		seen[p] = true
		root, name, err := b.at(p)
		if err != nil {
			return err
		}
		i, err := root.Lstat(name)
		_ = root.Close()
		if errors.Is(err, fs.ErrNotExist) || err == nil && (!i.Mode().IsRegular() || i.Size() > maxRemembered && !needed) {
			return nil
		}
		sum, mode, err := b.copy(p)
		if err == nil && sum != "" {
			list = append(list, store.OpFile{Path: p, Before: sum, After: sum, Mode: uint32(mode)})
		}
		return err
	}
	for _, p := range must {
		if err := add(p, true); err != nil {
			return Failed{p, err}
		}
	}
	for _, p := range files {
		if err := add(p, false); err != nil && (safe.Full(err) || errors.Is(err, ErrNoFolder) || errors.Is(err, ErrOtherFolder)) {
			return Failed{p, err} // one that can't be read, git can't change either
		}
	}
	if len(list) == 0 {
		return nil
	}
	id, err := b.store.BeginOp(ctx, b.project, store.Op{What: "before", Who: before, Files: list})
	if err != nil {
		return err
	}
	return b.store.EndOp(ctx, id, list)
}
