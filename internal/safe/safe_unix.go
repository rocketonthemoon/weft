//go:build !windows

package safe

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// shared tells whether replacing the file would change more than its contents: its other names, or its owner.
func shared(i fs.FileInfo) bool {
	s, ok := i.Sys().(*syscall.Stat_t)
	return ok && (s.Nlink > 1 || int(s.Uid) != os.Geteuid())
}

func inUse(err error) bool { return errors.Is(err, syscall.ETXTBSY) }

func denied(error) bool { return false } // an open file can be replaced here

// Full tells whether there is no room left.
func Full(err error) bool { return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) }

func readOnly(err error) bool { return errors.Is(err, syscall.EROFS) }

func badName(err error) bool {
	return errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EILSEQ)
}
