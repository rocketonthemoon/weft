// Command weft-core is the part of weft that works with files, processes and git. The desktop shell starts it.
//
// They talk over standard input and output. The shell sends one line, {"secret": "..."}, and then keeps the input
// open: when it closes, because the shell quit or crashed, weft-core stops too. weft-core writes one JSON object a
// line: {"url": "..."} once it listens, {"app": "..."} when the shell should let another app in, and
// {"problem": "..."} if it can't start, for a reason that the person can do something about. The shell repeats the line
// about the app once it lets it in.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/live"
	"github.com/rocketonthemoon/weft/internal/safe"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/term"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "tools" {
		if err := passTools(); err != nil {
			log.Fatalf("[weft-core] %v", err)
		}
		return
	}
	uiDir := flag.String("ui", "public", "folder of the built interface")
	stateDir := flag.String("state", "", "folder for weft's own state (default: weft in the user's settings folder)")
	port := flag.Int("port", 0, "port to listen on (default: a free one)")
	flag.Parse()
	if err := run(*uiDir, *stateDir, *port, os.Stdin, os.Stdout); err != nil {
		var p problem
		if errors.As(err, &p) { // the shell shows it
			_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"problem": p.text})
		}
		log.Fatalf("[weft-core] %v", err)
	}
}

// problem is why weft can't start, in words for the person.
type problem struct {
	text string
	err  error
}

func (p problem) Error() string { return p.err.Error() }
func (p problem) Unwrap() error { return p.err }

// explain finds words for what keeps weft from opening its own data.
func explain(err error, stateDir string) error {
	why := safe.Explain(err)
	room, known := disk.Least(stateDir)
	switch {
	case errors.Is(err, store.ErrNewer):
		why = "Its data was saved by a newer version of weft, and this one would damage it. Install the newer version again."
	case store.Full(err) || safe.Full(err) || known && room < 1<<20: // SQLite does not always see that this is the reason
		why = "The disk is full. Make some room, then try again."
	case store.Busy(err):
		why = "Another program is using weft's data. Close it, then try again."
	case store.ReadOnly(err) || errors.Is(err, fs.ErrPermission):
		why = "weft may not write into its own folder. Allow it, then try again."
	case why == "":
		why = "weft can't open its own data: " + err.Error()
	}
	return problem{why, err}
}

// mended says what became of weft's data, "" if nothing was wrong.
func mended(m *store.Mended) string {
	if m == nil {
		return ""
	}
	text := "weft's own data was damaged or gone. "
	if m.From.IsZero() {
		text += "There was no copy, so weft starts with none: open your projects and add your agents again."
	} else {
		text += "It is back as of " + m.From.Format("2 January, 15:04") + "; later threads, comments and agents are missing."
	}
	text += " Your project files are fine."
	if m.Aside != "" {
		text += " The damaged file is kept: " + m.Aside
	}
	return text
}

// backUp keeps a copy of weft's data for every day.
func backUp(ctx context.Context, st *store.Store, file string) {
	for {
		if err := st.BackUp(ctx, file); err != nil && ctx.Err() == nil {
			log.Printf("[weft-core] back up: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Hour):
		}
	}
}

func run(uiDir, stateDir string, port int, stdin io.Reader, stdout io.Writer) error {
	if stateDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		stateDir = filepath.Join(dir, "weft")
	}
	in := bufio.NewReader(stdin)
	line, err := in.ReadBytes('\n')
	if err != nil {
		return errors.New("start weft from its window: this program needs the first message of the shell")
	}
	var hello struct {
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal(line, &hello); err != nil {
		return errors.New("the first message of the shell can't be read")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	letIn := make(chan string, 8)
	go func() {
		defer stop()
		for r := json.NewDecoder(in); ; {
			var m struct {
				App *string `json:"app"`
			}
			if r.Decode(&m) != nil {
				return
			}
			if m.App != nil {
				select {
				case letIn <- *m.App:
				default: // nobody waits for it any more
				}
			}
		}
	}()

	term.CleanUp(filepath.Join(stateDir, "running")) // what a weft that was killed left behind
	file := filepath.Join(stateDir, "weft.db")
	st, m, err := store.OpenOrMend(ctx, file)
	if err != nil {
		return explain(err, stateDir)
	}
	if m != nil {
		log.Printf("[weft-core] the state file was damaged or gone; it is kept as %q, and the copy is of %v", m.Aside, m.From)
	}
	var copying sync.WaitGroup
	defer func() { stop(); copying.Wait(); _ = st.Close() }()
	copying.Go(func() { backUp(ctx, st, file) })
	lines, err := listen(port)
	if err != nil {
		return err
	}
	hangUp := func() {
		for _, ln := range lines {
			_ = ln.Close()
		}
	}
	// The name matters: see live.AppOrigin.
	origin := "http://localhost:" + strconv.Itoa(lines[0].Addr().(*net.TCPAddr).Port)
	say := json.NewEncoder(stdout)
	program, err := os.Executable()
	if err != nil {
		return err
	}
	handler, err := live.New(live.Config{Program: program, Origin: origin, Secret: hello.Secret, Store: st, State: stateDir, Mended: mended(m), UI: os.DirFS(uiDir),
		AppChanged: func(app string) {
			if say.Encode(map[string]string{"app": app}) == nil {
				await(ctx, letIn, app, 2*time.Second)
			}
		}})
	if err != nil {
		hangUp()
		return err
	}
	defer handler.Close() // stops what runs
	// ReadTimeout is for reading a request: an answer that still streams is not cut off by it.
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 30 * time.Second, ReadTimeout: 5 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	unused := &spares{list: map[net.Conn]bool{}}
	srv.ConnState = unused.follow
	done := make(chan error, len(lines))
	if err := say.Encode(map[string]string{"url": origin + "/"}); err != nil {
		hangUp()
		return err
	}
	for _, ln := range lines {
		go func() { done <- srv.Serve(ln) }()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	unused.close()
	if err := srv.Shutdown(shut); err != nil {
		_ = srv.Close()
	}
	return nil
}

// await returns once the shell lets the app in. Before that the window must not hear of the app: the shell stops pages of
// any other address, and they would stay empty. A shell that doesn't answer holds nobody up for long.
func await(ctx context.Context, letIn <-chan string, app string, most time.Duration) {
	late := time.NewTimer(most)
	defer late.Stop()
	for {
		select {
		case now := <-letIn:
			if now == app {
				return
			}
		case <-late.C:
			log.Printf("[weft-core] the window did not say that it lets the app in")
			return
		case <-ctx.Done():
			return
		}
	}
}

// spares are the connections that the browser opened ahead of time and never used. The server would wait for them for some
// seconds before it ends, so weft would too.
type spares struct {
	mu   sync.Mutex
	list map[net.Conn]bool
}

func (s *spares) follow(c net.Conn, now http.ConnState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now == http.StateNew {
		s.list[c] = true
	} else {
		delete(s.list, c)
	}
}

func (s *spares) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.list {
		_ = c.Close()
	}
}

// listen takes a port. The core before may have ended just now, and then the system needs a moment to let go of its port.
// It takes it for both addresses of this computer: "localhost" can mean either, and another program must not get what is
// meant for weft.
func listen(port int) ([]net.Listener, error) {
	six, err := net.Listen("tcp6", "[::1]:0")
	if err == nil {
		_ = six.Close()
	}
	both := err == nil // not every computer has the second one
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		list := []net.Listener{ln}
		if err == nil && both {
			var six net.Listener
			if six, err = net.Listen("tcp6", "[::1]:"+strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)); err != nil {
				_ = ln.Close()
			} else {
				list = append(list, six)
			}
		}
		if err == nil {
			return list, nil
		} else if time.Now().After(end) {
			return nil, err
		}
	}
}
