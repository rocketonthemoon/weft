package safe

import (
	"errors"
	"io/fs"

	"golang.org/x/sys/windows"
)

// shared: Go does not tell how many names a file has here, and files with several are rare on Windows.
func shared(fs.FileInfo) bool { return false }

func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_USER_MAPPED_FILE)
}

// denied: Windows says this, and not that the file is in use, when a new file is to take the name of one that is open.
func denied(err error) bool { return errors.Is(err, windows.ERROR_ACCESS_DENIED) }

// Full tells whether there is no room left.
func Full(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) || errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}

func readOnly(err error) bool { return errors.Is(err, windows.ERROR_WRITE_PROTECT) }

func badName(err error) bool {
	return errors.Is(err, windows.ERROR_INVALID_NAME) || errors.Is(err, windows.ERROR_FILENAME_EXCED_RANGE)
}
