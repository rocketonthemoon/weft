// Package disk tells how much room is left.
package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

const (
	// Low is when weft warns.
	Low = 1 << 30
	// None is when weft starts nothing that needs room to be undone.
	None = 200 << 20
)

// Free tells how many bytes this user can still write in the folder's disk. Tests replace it.
var Free = free

// Least is the smallest room of these folders. One that is not there yet counts as the folder it will be in. Folders that can't be asked don't count: saving tells what is wrong there.
func Least(dirs ...string) (n uint64, ok bool) {
	for _, d := range dirs {
		f, err := Free(d)
		for errors.Is(err, fs.ErrNotExist) && filepath.Dir(d) != d {
			d = filepath.Dir(d)
			f, err = Free(d)
		}
		if err == nil && (!ok || f < n) {
			n, ok = f, true
		}
	}
	return n, ok
}

// Words writes a size for people.
func Words(n uint64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}
