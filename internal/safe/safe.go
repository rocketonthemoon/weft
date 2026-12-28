// Package safe writes files so that they are always whole: the old version or the new one, never a part.
//
// A new version is written beside the file, flushed to the disk, and then takes the file's name in one step. A crash,
// a full disk or a power cut on the way leaves the old version as it was.
package safe

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	// ErrChanged means that the file is not what the caller saw. Nothing was written.
	ErrChanged = errors.New("the file changed meanwhile")
	// ErrNotFile means that there is a folder, a device or the like at that place.
	ErrNotFile = errors.New("that is not a normal file")
)

// errBusy is for when the system says no and does not say that it is because another program has the file open.
var errBusy = errors.New("another program is using the file")

// busyWait is how long to wait for another program, such as a virus scanner, to let go of a file.
const busyWait = time.Second

// ErrGit is the answer when a write would go into git's own files. Their settings can name programs that git runs.
var ErrGit = errors.New("that belongs to git, and weft leaves it alone")

var shortGit = regexp.MustCompile(`^git~\d+$`)

// InGit reports whether a path leads into a folder of git, in any way that a system reads such a name.
func InGit(name string) bool {
	for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
		part, _, _ = strings.Cut(part, ":") // Windows: a stream of it
		part = strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) { // a Mac does not see these
				return -1
			}
			return unicode.ToLower(r)
		}, part)
		if part = strings.TrimRight(part, ". "); part == ".git" || shortGit.MatchString(part) {
			return true
		}
	}
	return false
}

var (
	runDirs  = []string{".husky", ".githooks", ".vscode", ".idea", ".cargo", ".devcontainer", ".yarn", ".mvn", ".claude", ".codex", ".gemini", ".cursor", ".weft"}
	runFiles = []string{".gitconfig", ".gitmodules", ".bashrc", ".bash_profile", ".bash_login", ".bash_aliases", ".bash_logout", ".zshrc", ".zprofile", ".zshenv", ".zlogin", ".zlogout", ".profile", ".envrc",
		".npmrc", ".yarnrc", ".yarnrc.yml", ".pnp.cjs", ".pnp.loader.mjs", ".pnpmfile.cjs", "bunfig.toml", ".bunfig.toml", ".bazelrc", ".bazelversion", ".bazeliskrc",
		".pre-commit-config.yaml", ".pre-commit-config.yml", "lefthook.yml", "lefthook.yaml", ".lefthook.yml", ".lefthook.yaml",
		"gradle-wrapper.properties", "maven-wrapper.properties", ".devcontainer.json", ".mcp.json", ".claude.json"}
)

// Hook reports whether git's hooks are usually kept in a file, or set up by it.
func Hook(name string) bool {
	name = strings.ToLower(filepath.ToSlash(name))
	base := name[strings.LastIndex(name, "/")+1:]
	return strings.HasPrefix(name, ".husky/") || strings.Contains(name, "/.husky/") || strings.HasPrefix(name, ".githooks/") ||
		strings.HasPrefix(strings.TrimPrefix(base, "."), "pre-commit-config.") || strings.HasPrefix(strings.TrimPrefix(base, "."), "lefthook.")
}

// RunsLater reports whether other programs run what is in a file without a question, such as git its hooks and shells their
// settings. Claude Code asks before it writes the same files.
func RunsLater(name string) bool {
	parts := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return r == '/' || r == '\\' })
	for i, part := range parts {
		part, _, _ = strings.Cut(part, ":")
		part = strings.TrimRight(part, ". ")
		if last := i == len(parts)-1; last && slices.Contains(runFiles, part) || !last && slices.Contains(runDirs, part) {
			return true
		}
	}
	return false
}

// step is called between the parts of a write. Tests stop there.
var step = func(string) {}

var copyBufs = sync.Pool{New: func() any { b := make([]byte, 32<<10); return &b }}

// Sum names the contents of a file, "" if there is none.
func Sum(root *os.Root, name string) (string, error) {
	f, err := Open(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	buf := copyBufs.Get().(*[]byte)
	_, err = io.CopyBuffer(h, f, *buf)
	copyBufs.Put(buf)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Open opens a normal file for reading. Anything else, such as a pipe that would never end, is refused.
func Open(root *os.Root, name string) (*os.File, error) {
	var i fs.FileInfo
	err := patiently(func() (err error) { i, err = root.Stat(name); return err })
	if err != nil {
		return nil, err
	}
	if !i.Mode().IsRegular() {
		return nil, &fs.PathError{Op: "open", Path: name, Err: ErrNotFile}
	}
	var f *os.File
	err = patiently(func() (err error) { f, err = root.Open(name); return err })
	return f, err
}

// Write gives a file new contents. was is what Sum said of the file that the caller saw; if it is something else by now,
// nothing is written. perm is for a file that is new; others keep theirs. A link stays, and what it leads to is written.
func Write(root *os.Root, name string, from io.Reader, was string, perm fs.FileMode) error {
	_, err := write(root, name, from, was, perm, true)
	return err
}

// WriteBatch is Write without syncing the parent directory; if it returns a non-empty dir and nil error, the caller must call FlushDir(root, dir).
func WriteBatch(root *os.Root, name string, from io.Reader, was string, perm fs.FileMode) (string, error) {
	return write(root, name, from, was, perm, false)
}

// FlushDir syncs dir inside root so renames and directory creation in it are durable.
func FlushDir(root *os.Root, dir string) {
	flushDir(root, dir)
}

func write(root *os.Root, name string, from io.Reader, was string, perm fs.FileMode, syncDir bool) (string, error) {
	name, err := follow(root, name)
	if err != nil {
		return "", err
	}
	if InGit(name) {
		return "", ErrGit
	}
	dir := filepath.Dir(name)
	var old fs.FileInfo
	err = patiently(func() (err error) { old, err = root.Stat(name); return err })
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if was != "" {
			return "", ErrChanged
		}
		old = nil
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case !old.Mode().IsRegular():
		return "", &fs.PathError{Op: "write", Path: name, Err: ErrNotFile}
	default:
		// Taking its name needs no right to write the file itself. A file that is protected stays as it is.
		if err := patiently(func() error {
			f, err := root.OpenFile(name, os.O_WRONLY, 0)
			if err == nil {
				err = f.Close()
			}
			return err
		}); err != nil {
			return "", err
		}
		if shared(old) {
			return "", over(root, name, from, was)
		}
	}
	temp := filepath.Join(dir, ".weft-"+rand.Text()+".tmp")
	step("create")
	mode := perm.Perm()
	if old != nil {
		mode = 0o600 // until it has the right one
	}
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		if old != nil && errors.Is(err, fs.ErrPermission) {
			return "", over(root, name, from, was) // no new files in this folder
		}
		return "", err
	}
	done := false
	defer func() {
		if !done {
			_ = root.Remove(temp)
		}
	}()
	step("write")
	if _, ok := from.(io.WriterTo); ok {
		_, err = io.Copy(f, from)
	} else {
		buf := copyBufs.Get().(*[]byte)
		_, err = io.CopyBuffer(f, from, *buf)
		copyBufs.Put(buf)
	}
	if err == nil && old != nil && runtime.GOOS != "windows" {
		err = f.Chmod(old.Mode().Perm())
	}
	step("flush")
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	step("check")
	if now, err := Sum(root, name); err != nil {
		return "", err
	} else if now != was {
		return "", ErrChanged
	}
	step("rename")
	if err := patiently(func() error {
		err := root.Rename(temp, name)
		if old != nil && denied(err) { // the file itself may be written, as was tried above
			err = fmt.Errorf("%w: %w", errBusy, err)
		}
		return err
	}); err != nil {
		return "", err
	}
	done = true
	step("renamed")
	if syncDir {
		flushDir(root, dir)
		return "", nil
	}
	return dir, nil
}

// Linked reports whether a file has more names on the disk, or belongs to somebody else. Such a file is written in place.
func Linked(i fs.FileInfo) bool { return shared(i) }

// over writes into the file itself. This is for a file with several names, or in a folder where no file can be made.
// A crash can leave a part, so the caller must have kept the old contents.
func over(root *os.Root, name string, from io.Reader, was string) error {
	if now, err := Sum(root, name); err != nil {
		return err
	} else if now != was {
		return ErrChanged
	}
	f, err := root.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	step("over")
	n, err := io.Copy(f, from)
	if err == nil {
		err = f.Truncate(n)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Remove deletes a file that is still as the caller saw it, and the folders that are empty without it.
func Remove(root *os.Root, name, was string) error {
	if at, err := follow(root, filepath.Dir(name)); err != nil {
		return err
	} else if InGit(filepath.Join(at, filepath.Base(name))) {
		return ErrGit
	}
	if now, err := Sum(root, name); err != nil {
		return err
	} else if now != was {
		return ErrChanged
	}
	if err := patiently(func() error { return root.Remove(name) }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(name)
	flushDir(root, dir)
	for ; dir != "."; dir = filepath.Dir(dir) {
		if root.Remove(dir) != nil { // not empty
			break
		}
	}
	return nil
}

var leftover = regexp.MustCompile(`^\.weft-[A-Z2-7]{26}\.tmp$`)

// Tidy removes what a write that was cut off left in a folder.
func Tidy(root *os.Root, dir string) {
	f, err := root.Open(dir)
	if err != nil {
		return
	}
	names, _ := f.Readdirnames(-1)
	_ = f.Close()
	for _, n := range names {
		if leftover.MatchString(n) {
			_ = root.Remove(filepath.Join(dir, n))
		}
	}
}

// Resolve returns the path that name stands for inside root after following any symlinks.
// The target itself need not exist.
func Resolve(root *os.Root, name string) (string, error) { return follow(root, name) }

func isAbsOrDrive(p string) bool {
	return filepath.IsAbs(p) || filepath.VolumeName(p) != "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`)
}

// follow finds the file that a name stands for when parts of it are links. The file itself need not exist.
func follow(root *os.Root, name string) (string, error) {
	if isAbsOrDrive(name) {
		return "", fmt.Errorf("%s leads out of the project", name)
	}
	todo := strings.Split(filepath.Clean(name), string(filepath.Separator))
	at := "."
	for links := 0; len(todo) > 0; {
		next := todo[0]
		todo = todo[1:]
		if next == "" || next == "." {
			continue
		}
		if next == ".." {
			if at == "." {
				return "", fmt.Errorf("%s leads out of the project", name)
			}
			at = filepath.Dir(at)
			continue
		}
		here := filepath.Join(at, next)
		var i fs.FileInfo
		err := patiently(func() (err error) { i, err = root.Lstat(here); return err })
		if err != nil || i.Mode()&fs.ModeSymlink == 0 {
			at = here // what is wrong with it shows when it is used
			continue
		}
		if links++; links > 40 {
			return "", fmt.Errorf("%s is a link that never ends", name)
		}
		to, err := root.Readlink(here)
		if err != nil {
			return "", err
		}
		if isAbsOrDrive(to) {
			return "", fmt.Errorf("%s leads out of the project", name)
		}
		todo = append(strings.Split(filepath.Clean(to), string(filepath.Separator)), todo...)
	}
	return at, nil
}

func busy(err error) bool { return errors.Is(err, errBusy) || inUse(err) }

// patiently tries again while another program holds the file. Only Windows has that.
func patiently(do func() error) error {
	for end := time.Now().Add(busyWait); ; time.Sleep(25 * time.Millisecond) {
		err := do()
		if err == nil || !busy(err) || time.Now().After(end) {
			return err
		}
	}
}

func flushDir(root *os.Root, dir string) {
	if runtime.GOOS == "windows" { // it keeps names by itself
		return
	}
	if d, err := root.Open(dir); err == nil {
		_ = d.Sync() // some file systems can't
		_ = d.Close()
	}
}

// Explain says in plain words why a file could not be written, "" if this is not known.
func Explain(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrChanged):
		return "The file changed in the meantime, so weft left it alone."
	case errors.Is(err, ErrGit):
		return "That belongs to git, so weft left it alone."
	case errors.Is(err, ErrNotFile):
		return "That is not a normal file, so weft left it alone."
	case Full(err):
		return "The disk is full, so nothing was changed. Make some room and try again."
	case readOnly(err):
		return "This disk can only be read, so nothing was changed."
	case busy(err):
		return "Another program is using the file, so nothing was changed. Close it there and try again."
	case badName(err):
		return "This computer does not allow a file with that name."
	case errors.Is(err, fs.ErrPermission):
		return "The file is protected, or you have no right to change it. Nothing was changed."
	}
	return ""
}
