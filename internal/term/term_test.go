package term

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type log struct {
	mu   sync.Mutex
	out  bytes.Buffer
	exit chan int
}

func (l *log) events() Events {
	l.exit = make(chan int, 2)
	return Events{Output: func(b []byte) { l.mu.Lock(); l.out.Write(b); l.mu.Unlock() }, Exit: func(c int) { l.exit <- c }}
}

func (l *log) text() string { l.mu.Lock(); defer l.mu.Unlock(); return l.out.String() }

func (l *log) wait(t *testing.T, what string) {
	t.Helper()
	for range 200 {
		if strings.Contains(l.text(), what) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %q in %q", what, l.text())
}

// TestMain is also the program that the tests run: a server that starts a child, on any system.
func TestMain(m *testing.M) {
	if mode := os.Getenv("TERM_TEST"); mode != "" {
		helper(mode)
		return
	}
	os.Exit(m.Run())
}

func helperCommand(t *testing.T, mode, file string) (string, []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return `"` + exe + `" 1`, append(os.Environ(), "TERM_TEST="+mode, "TERM_FILE="+file)
}

func TestOutputInputAndExit(t *testing.T) {
	var l log
	cmd, env := helperCommand(t, "echo", "")
	term, err := Start(cmd, t.TempDir(), env, l.events())
	if err != nil {
		t.Fatal(err)
	}
	l.wait(t, "ready")
	if err := term.Resize(90, 20); err != nil {
		t.Fatal(err)
	}
	if term.Resize(0, 0) == nil {
		t.Error("an impossible size was accepted")
	}
	if _, err := term.Write([]byte("hi\r")); err != nil {
		t.Fatal(err)
	}
	l.wait(t, "got hi")
	select {
	case code := <-l.exit:
		if code != 7 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it never ended")
	}
	term.Stop() // after the end: nothing to do, and no wait
}

func TestStartsInTheSizeOfTheLast(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stty is not there")
	}
	var one, two log
	first, err := Start("cat", t.TempDir(), os.Environ(), one.events())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Stop()
	if err := first.Resize(93, 21); err != nil {
		t.Fatal(err)
	}
	if _, err := Start("stty size", t.TempDir(), os.Environ(), two.events()); err != nil {
		t.Fatal(err)
	}
	two.wait(t, "21 93")
}

// Every process writes to its own file while it lives. After Stop no file grows any more.
func TestStopLeavesNothingBehind(t *testing.T) {
	modes := []string{"parent"}
	if runtime.GOOS != "windows" {
		modes = append(modes, "parent-newgroup", "parent-deaf", "parent-deaf-newgroup")
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "beat")
			var l log
			cmd, env := helperCommand(t, mode, file)
			term, err := Start(cmd, t.TempDir(), env, l.events())
			if err != nil {
				t.Fatal(err)
			}
			size := func() int64 {
				if i, err := os.Stat(file); err == nil {
					return i.Size()
				}
				return 0
			}
			for i := 0; size() == 0; i++ {
				if i > 200 {
					t.Fatalf("the child never started: %s", l.text())
				}
				time.Sleep(50 * time.Millisecond)
			}
			term.Stop()
			before := size()
			time.Sleep(400 * time.Millisecond)
			if size() != before {
				t.Error("a process that the command started still runs")
			}
		})
	}
}

func TestStartFails(t *testing.T) {
	if _, err := Start("echo", filepath.Join(t.TempDir(), "missing"), nil, Events{}); err == nil {
		t.Fatal("a missing folder was accepted")
	}
}

func TestAddress(t *testing.T) {
	for in, want := range map[string]string{
		"  \x1b[32m➜\x1b[39m  Local:   \x1b[36mhttp://localhost:\x1b[1m5173\x1b[22m/\x1b[39m\r\n": "http://localhost:5173/",
		"- Local:         http://localhost:3001\n- Network: http://10.0.0.2:3001":                 "http://localhost:3001",
		"Starting development server at http://127.0.0.1:8000/\r\nQuit":                           "http://127.0.0.1:8000/",
		"listening on http://0.0.0.0:8080.":                                                       "http://0.0.0.0:8080",
		"docs: https://nextjs.org/docs localhost:3000":                                            "",
	} {
		if got := Address([]byte(in)); got != want {
			t.Errorf("Address(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnvHasAPath(t *testing.T) {
	for _, kv := range Env() {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "PATH") && v != "" {
			return
		}
	}
	t.Error("no PATH")
}

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"a\r\nb":                      "a\nb",
		"\x1b[31mred\x1b[0m":          "red",
		"no\n\\\x1b[1G\x1b[0K":        "no\n",
		"10%\r50%\r100% done":         "100% done",
		"long line\r\x1b[Kshort\nend": "short\nend",
		"s\bsleep 1.5; echo la''te":   "sleep 1.5; echo la''te",
		"abc\b\bX":                    "aXc",
	} {
		if got := Plain([]byte(in)); got != want {
			t.Errorf("%q is %q, not %q", in, got, want)
		}
	}
}
