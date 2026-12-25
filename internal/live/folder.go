package live

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/history"
)

// wide says why a folder is rarely meant as a project, "" if it may be one. weft keeps copies of what is in a project
// and lets agents work there, so such a folder is only opened after a question.
func wide(folder, state string) string {
	folder = real(folder)
	holds := func(p string) bool { // folder is p, or p is in it
		rel, err := filepath.Rel(folder, real(p))
		return p != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	home, _ := os.UserHomeDir()
	switch {
	case filepath.Dir(folder) == folder:
		return "This is a whole disk."
	case home != "" && real(home) == folder:
		return "This is your home folder, with everything you have."
	case holds(home):
		return "This folder holds the home folders of this computer."
	case holds(state):
		return "This folder holds weft's own data."
	}
	system := []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/opt", "/proc", "/root", "/sbin", "/sys", "/usr", "/var"}
	if runtime.GOOS == "darwin" {
		system = append(system, "/Applications", "/Library", "/System", "/private", "/Volumes")
	} else if runtime.GOOS == "windows" {
		system = []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramData")}
	}
	if slices.ContainsFunc(system, func(p string) bool { return p != "" && real(p) == folder }) {
		return "This folder belongs to the system."
	}
	return ""
}

func real(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// noFolder says what is wrong with the folder of the open project, "" if nothing is.
func noFolder(err error) string {
	switch {
	case errors.Is(err, history.ErrNoFolder):
		return "The folder of this project is gone, so nothing was changed. It may have been renamed or moved, or its drive is not connected."
	case errors.Is(err, history.ErrOtherFolder):
		return "Another folder is in the place of this project, so nothing was changed. Open it again if that is right."
	}
	return ""
}
