// Package term runs commands in terminals, and stops them with everything they started.
package term

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	pty "github.com/aymanbagabas/go-pty"
)

const stopWait = 4 * time.Second

// size is what the last terminal was shown in, as columns and rows. The next one most likely gets the same: a shell that
// starts in another size draws its first line twice.
var size = struct {
	sync.Mutex
	cols, rows int
}{cols: 120, rows: 30}

// Events is told what a terminal does. Calls for one terminal come one at a time.
type Events struct {
	Output func(data []byte)
	// Exit is called once, after the last output. code is -1 if a signal ended it.
	Exit func(code int)
}

// Term is a command that runs in a terminal.
type Term struct {
	tty  pty.Pty
	cmd  *pty.Cmd
	tree *tree
	done chan struct{}

	hangs bool // a shell: it does not end when it is asked, only when its terminal goes away
	stop  sync.Once
}

// Start runs command with the system's shell in dir.
func Start(command, dir string, env []string, ev Events) (*Term, error) {
	return start(command, dir, env, ev, false)
}

func start(command, dir string, env []string, ev Events, hangs bool) (*Term, error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, errors.New("the folder of this command is missing")
	}
	tty, err := pty.New()
	if err != nil {
		return nil, err
	}
	size.Lock()
	_ = tty.Resize(size.cols, size.rows)
	size.Unlock()
	t := &Term{tty: tty, done: make(chan struct{}), hangs: hangs}
	t.cmd = shell(tty, command)
	t.cmd.Dir = dir
	t.cmd.Env = marked(append(append([]string{}, env...), "TERM=xterm-256color", "COLORTERM=truecolor"))
	if err := t.cmd.Start(); err != nil {
		_ = tty.Close()
		return nil, err
	}
	pid := t.cmd.Process.Pid
	t.tree = newTree(pid)
	note(pid, true)
	if u, ok := tty.(pty.UnixPty); ok {
		_ = u.Slave().Close() // so that reading ends when the last process has gone
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		buf := make([]byte, 32<<10)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				ev.Output(append([]byte(nil), buf[:n]...))
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		_ = t.cmd.Wait()
		code := -1
		if t.cmd.ProcessState != nil {
			code = t.cmd.ProcessState.ExitCode()
		}
		// The command is over. What it left behind goes too, then the terminal.
		t.tree.kill()
		select {
		case <-read:
		case <-time.After(500 * time.Millisecond):
		}
		_ = tty.Close()
		<-read
		t.tree.close()
		note(pid, false)
		ev.Exit(code)
		close(t.done)
	}()
	return t, nil
}

// BrowserEnv is Env for what may open the person's browser, such as a sign-in.
func BrowserEnv() []string {
	env := slices.DeleteFunc(slices.Clone(Env()), func(kv string) bool { return kv == "BROWSER=none" })
	if b := os.Getenv("BROWSER"); b != "" {
		env = append(env, "BROWSER="+b)
	}
	return env
}

// Shell starts the person's own shell in dir. name is what they call it.
func Shell(dir string, ev Events) (t *Term, name string, err error) {
	command := ""
	if runtime.GOOS == "windows" {
		// With its whole path: cmd.exe looks in the project's folder first.
		bin, err := Find("pwsh.exe", nil)
		if name = "pwsh"; err != nil {
			name = "powershell"
			if bin, err = Find("powershell.exe", nil); err != nil {
				return nil, name, err
			}
		}
		command = `"` + bin + `" -NoLogo`
	} else {
		sh := ""
		for _, p := range []string{os.Getenv("SHELL"), "/bin/zsh", "/bin/bash", "/bin/sh"} {
			if i, err := os.Stat(p); err == nil && !i.IsDir() && i.Mode()&0o111 != 0 && !(p == "/bin/zsh" && runtime.GOOS != "darwin") {
				sh = p
				break
			}
		}
		name, command = filepath.Base(sh), "exec '"+strings.ReplaceAll(sh, "'", `'\''`)+"'"
		if runtime.GOOS == "darwin" {
			command += " -l" // as terminals do there; otherwise it misses what the person set up
		}
	}
	t, err = start(command, dir, BrowserEnv(), ev, true) // the person typed it, so it may open the browser
	return t, name, err
}

func shell(tty pty.Pty, command string) *pty.Cmd {
	if runtime.GOOS == "windows" {
		return windowsShell(tty, command)
	}
	return tty.Command("/bin/sh", "-c", command)
}

// Write types into the terminal.
func (t *Term) Write(p []byte) (int, error) { return t.tty.Write(p) }

// Resize sets the size of the terminal in characters.
func (t *Term) Resize(cols, rows int) error {
	if cols < 2 || rows < 1 || cols > 1000 || rows > 1000 {
		return errors.New("that is not a size for a terminal")
	}
	size.Lock()
	size.cols, size.rows = cols, rows
	size.Unlock()
	return t.tty.Resize(cols, rows)
}

// Done is closed when the command and everything it started has ended.
func (t *Term) Done() <-chan struct{} { return t.done }

// Stop asks the command and everything it started to end, then ends what is left. It returns when all is over.
func (t *Term) Stop() {
	t.stop.Do(func() {
		if t.hangs {
			t.tree.hang()
		} else {
			t.tree.ask()
		}
		select {
		case <-t.done:
		case <-time.After(stopWait):
			t.tree.kill()
		}
	})
	<-t.done
}

const groupMark = "WEFT_GROUP"

// Group is a program without a terminal, together with everything it starts.
type Group struct {
	t   *tree
	pid int
}

// StartGroup starts cmd so that it can be ended with everything it starts.
func StartGroup(cmd *exec.Cmd) (*Group, error) {
	detach(cmd)
	mark := groupMark + "=" + rand.Text() // a program that leaves its group and its parents still has it
	cmd.Env = append(marked(slices.Clone(cmd.Environ())), mark)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	note(pid, true)
	t := newTree(pid)
	t.mark = mark
	return &Group{t, pid}, nil
}

// Look remembers what the program has started so far, so that it can still be ended once the program is gone.
func (g *Group) Look() { g.t.look() }

// Alive names what the program has started and that still runs, by process id. On Windows weft does not know.
func (g *Group) Alive() map[int]string { return g.t.alive() }

// Ask asks all of it to end.
func (g *Group) Ask() { g.t.ask() }

// Kill ends all of it. After the program has ended, call Kill for what it left behind, then Close.
func (g *Group) Kill() { g.t.kill() }

// Close frees what the system keeps for the group.
func (g *Group) Close() {
	g.t.close()
	note(g.pid, false)
}

var (
	envOnce sync.Once
	envList []string
)

// Env is the environment for commands of a project. An app that starts from a desktop icon has a short PATH, so the
// person's shell is asked for theirs, once.
func Env() []string {
	envOnce.Do(func() {
		set := map[string]string{"BROWSER": "none"} // tools open the app in the browser; here it opens on the canvas
		if sh := os.Getenv("SHELL"); runtime.GOOS != "windows" && sh != "" {
			if p := shellPath(sh); p != "" {
				set["PATH"] = p
			}
		}
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			if _, ok := set[k]; !ok && !strings.HasPrefix(k, "ELECTRON_") && !strings.HasPrefix(k, "WEFT_") {
				envList = append(envList, kv)
			}
		}
		for k, v := range set {
			envList = append(envList, k+"="+v)
		}
	})
	return envList
}

type findKey struct{ path, name string }

var findCache sync.Map

// Find finds a command on the PATH that commands of the person get, not on weft's own.
func Find(name string, env []string) (string, error) {
	if runtime.GOOS == "windows" || strings.ContainsRune(name, filepath.Separator) {
		bin, err := exec.LookPath(name)
		if !errors.Is(err, exec.ErrDot) {
			return bin, err
		}
		// Windows looks in the folder that weft was started in first. If that is a project, the program there is not the one that is meant.
		for _, d := range filepath.SplitList(os.Getenv("PATH")) {
			if bin, err := exec.LookPath(filepath.Join(d, name)); err == nil && filepath.IsAbs(bin) {
				return bin, nil
			}
		}
		return "", err
	}
	for _, kv := range slices.Backward(env) {
		if dirs, ok := strings.CutPrefix(kv, "PATH="); ok {
			key := findKey{dirs, name}
			if cached, ok := findCache.Load(key); ok {
				return cached.(string), nil
			}
			for _, d := range filepath.SplitList(dirs) {
				f := filepath.Join(d, name)
				if i, err := os.Stat(f); err == nil && !i.IsDir() && i.Mode()&0o111 != 0 {
					findCache.Store(key, f)
					return f, nil
				}
			}
			break
		}
	}
	return "", fmt.Errorf("%s is not installed, or not on the PATH", name)
}

// Path is what Find gives, or the name itself if there is no such command: starting that then says so.
func Path(name string) string {
	if bin, err := Find(name, Env()); err == nil {
		return bin
	}
	return name
}

func shellPath(sh string) string {
	const mark = "__weft_path__"
	cmd := exec.Command(sh, "-ilc", "printf '%s%s%s' "+mark+` "$(printenv PATH)" `+mark)
	cmd.Stdin = nil
	cmd.WaitDelay = time.Second
	detach(cmd)
	timer := time.AfterFunc(5*time.Second, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	defer timer.Stop()
	out, _ := cmd.Output()
	parts := strings.Split(string(out), mark)
	if len(parts) < 3 {
		return ""
	}
	return parts[1]
}

var (
	escapes    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
	address    = regexp.MustCompile(`https?://(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]|[a-z0-9.-]+\.localhost)(:\d{2,5})?(/[^\s"'<>),]*)?`)
	serverPort = regexp.MustCompile(`(?i)(?:tomcat|netty|jetty|undertow|server)\s+started\s+on\s+port(?:s)?:?\s+(\d{2,5})(?:\s*\((https?)\))?`)
)

// Plain is output as it stands on the screen, without colours and the like. What a program wrote over, such as each turn
// of a spinner, is gone there too.
func Plain(output []byte) string {
	text := strings.NewReplacer("\x1b[1G", "\r", "\x1b[G", "\r", "\x1b[K", "\x00", "\x1b[0K", "\x00", "\x1b[2K", "\r\x00").Replace(string(output))
	text = strings.ReplaceAll(escapes.ReplaceAllString(text, ""), "\r\n", "\n")
	if !strings.ContainsAny(text, "\r\x00\b") {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if !strings.ContainsAny(l, "\r\x00\b") {
			continue
		}
		var on []rune
		at := 0
		for _, r := range l {
			switch {
			case r == '\r':
				at = 0
			case r == '\b':
				if at > 0 {
					at--
				}
			case r == 0:
				on = on[:min(at, len(on))]
			case at < len(on):
				on[at] = r
				at++
			default:
				on = append(on, r)
				at++
			}
		}
		lines[i] = string(on)
	}
	return strings.Join(lines, "\n")
}

// Address finds the first address of a local server in output. Colours in the middle of it don't matter.
func Address(output []byte) string {
	clean := escapes.ReplaceAllString(string(output), "")
	if bytes.Contains(output, []byte("http")) {
		if a := strings.TrimRight(address.FindString(clean), "."); a != "" {
			return a
		}
	}
	if m := serverPort.FindStringSubmatch(clean); m != nil {
		scheme := strings.ToLower(m[2])
		if scheme == "" {
			scheme = "http"
		}
		return scheme + "://localhost:" + m[1]
	}
	return ""
}
