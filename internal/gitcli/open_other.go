//go:build !windows

package gitcli

import "os"

// openShared opens a file that git may replace meanwhile.
func openShared(name string) (*os.File, error) { return os.Open(name) }
