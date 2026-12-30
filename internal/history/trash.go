package history

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"strings"

	"github.com/rocketonthemoon/weft/internal/safe"
)

// Forget removes a trashed (deleted-in-weft, still absent on disk) file's history
// entries and deletes any content blobs that are no longer referenced anywhere in
// the project. It returns (true, nil) if the path was in Trash and forgotten, or
// (false, nil) if it is not currently in Trash.
func (b *Book) Forget(ctx context.Context, name string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	candidates, ok, err := b.forgetOne(ctx, name)
	if err != nil || !ok {
		return false, err
	}
	if err := b.gcUnreferenced(ctx, candidates); err != nil {
		return true, err
	}
	return true, nil
}

// EmptyTrash forgets every file currently in Trash (as returned by Gone), leaving
// live file histories untouched, and garbage-collects unreferenced blobs once at
// the end. It returns the number of trashed paths removed.
func (b *Book) EmptyTrash(ctx context.Context) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	removed := 0
	candidates := map[string]struct{}{}
	for {
		list, err := b.Gone(ctx)
		if err != nil {
			if len(candidates) > 0 {
				_ = b.gcUnreferenced(context.WithoutCancel(ctx), candidates)
			}
			return removed, err
		}
		if len(list) == 0 {
			break
		}
		progressed := false
		for _, f := range list {
			c, ok, err := b.forgetOne(ctx, f.Path)
			if err != nil {
				if len(candidates) > 0 {
					_ = b.gcUnreferenced(context.WithoutCancel(ctx), candidates)
				}
				return removed, err
			}
			if ok {
				removed++
				progressed = true
				for sum := range c {
					candidates[sum] = struct{}{}
				}
			}
		}
		if !progressed {
			break
		}
	}
	if len(candidates) > 0 {
		if err := b.gcUnreferenced(context.WithoutCancel(ctx), candidates); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// forgetOne removes all closed history_files rows for name if name is currently
// in Trash (absent on disk and its latest closed op is a non-rename deletion).
// Caller must hold b.mu.
func (b *Book) forgetOne(ctx context.Context, name string) (map[string]struct{}, bool, error) {
	now, err := b.Sum(name)
	if err != nil {
		if errors.Is(err, safe.ErrNotFile) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if now != "" {
		return nil, false, nil
	}
	ops, err := b.store.OpsOf(ctx, b.project, name)
	if err != nil {
		return nil, false, err
	}
	if len(ops) == 0 {
		return nil, false, nil
	}
	last := ops[len(ops)-1]
	if last.Files[0].After != "" || last.What == "rename" {
		return nil, false, nil
	}
	ctx = context.WithoutCancel(ctx) // finish removing this trashed file's records together
	candidates := map[string]struct{}{}
	addSum := func(sum string) {
		if validSum(sum) {
			candidates[sum] = struct{}{}
		}
	}
	for _, o := range ops {
		full, ok, err := b.store.Op(ctx, b.project, o.ID)
		if err != nil {
			return candidates, false, err
		}
		if !ok || full.Open {
			continue
		}
		keep := full.Files[:0]
		changed := false
		for _, f := range full.Files {
			if f.Path == name {
				addSum(f.Before)
				addSum(f.After)
				changed = true
				continue
			}
			keep = append(keep, f)
		}
		if !changed {
			continue
		}
		if err := b.store.EndOp(ctx, o.ID, keep); err != nil {
			return candidates, false, err
		}
	}
	return candidates, true, nil
}

// gcUnreferenced removes candidate blobs that are no longer referenced by any
// remaining op (open or closed) in this project. Caller must hold b.mu.
func (b *Book) gcUnreferenced(ctx context.Context, candidates map[string]struct{}) error {
	if len(candidates) == 0 {
		return nil
	}
	// TrimHistory with math.MaxInt64 deletes no history entries and returns every
	// blob sum still referenced by any op (open or closed) in b.project.
	named, err := b.store.TrimHistory(context.WithoutCancel(ctx), b.project, math.MaxInt64)
	if err != nil {
		return err
	}
	b.keeping.Lock()
	defer b.keeping.Unlock()
	for sum := range candidates {
		if named[sum] || !validSum(sum) {
			continue
		}
		if err := os.Remove(b.file(sum)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func validSum(sum string) bool {
	return len(sum) == 64 && strings.Trim(sum, "0123456789abcdef") == ""
}
