// Command weft-core is the part of weft that works with files, processes and git. The desktop shell starts it.
//
// They talk over standard input and output. The shell sends one line, {"secret": "..."}, and then keeps the input
// open: when it closes, because the shell quit or crashed, weft-core stops too. weft-core writes one JSON object a
// line: {"url": "..."} once it listens, and {"app": "..."} when the shell should let another app in.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/rocketonthemoon/weft/internal/live"
	"github.com/rocketonthemoon/weft/internal/store"
	"github.com/rocketonthemoon/weft/internal/term"
)

func main() {
	uiDir := flag.String("ui", "public", "folder of the built interface")
	stateDir := flag.String("state", "", "folder for weft's own state (default: weft in the user's settings folder)")
	port := flag.Int("port", 0, "port to listen on (default: a free one)")
	flag.Parse()
	if err := run(*uiDir, *stateDir, *port, os.Stdin, os.Stdout); err != nil {
		log.Fatalf("[weft-core] %v", err)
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
	go func() {
		_, _ = io.Copy(io.Discard, in)
		stop()
	}()

	term.CleanUp(filepath.Join(stateDir, "running")) // what a weft that was killed left behind
	st, err := store.Open(ctx, filepath.Join(stateDir, "weft.db"))
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	// The name matters: see live.AppOrigin.
	origin := "http://localhost:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	say := json.NewEncoder(stdout)
	handler, err := live.New(live.Config{Origin: origin, Secret: hello.Secret, Store: st, State: stateDir, UI: os.DirFS(uiDir),
		AppChanged: func(app string) { _ = say.Encode(map[string]string{"app": app}) }})
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer handler.Close() // stops what runs
	// ReadTimeout is for reading a request: an answer that still streams is not cut off by it.
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 30 * time.Second, ReadTimeout: 5 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	done := make(chan error, 1)
	if err := say.Encode(map[string]string{"url": origin + "/"}); err != nil {
		_ = ln.Close()
		return err
	}
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(shut); err != nil {
		_ = srv.Close()
	}
	return nil
}
