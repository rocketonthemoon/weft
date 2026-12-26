package live

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/rocketonthemoon/weft/internal/runplan"
	"github.com/rocketonthemoon/weft/internal/store"
)

// A program that prints a lot neither loses output nor cuts the window off, and waits for a window that is slow.
func TestMuchOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the terminal of Windows writes the output anew, so its bytes can't be counted")
	}
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ts := httptest.NewUnstartedServer(nil)
	base := "http://" + ts.Listener.Addr().String()
	s, err := New(Config{Origin: base, Secret: secret, Store: st, State: t.TempDir(), UI: os.DirFS(".")})
	if err != nil {
		t.Fatal(err)
	}
	ts.Config.Handler = s
	ts.Start()
	defer ts.Close()
	defer s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, base+"/live/ws", &websocket.DialOptions{HTTPHeader: http.Header{SecretHeader: {secret}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(-1)
	r := call2(t, base, "/live/projects", map[string]string{"folder": t.TempDir()})
	run := func(command string) {
		call2(t, base, "/live/run", map[string]any{"project": r.Project.ID, "processes": []runplan.Process{{Name: "Loud", Command: command}}})
	}

	const all = 10 << 20
	run("head -c 10485760 /dev/zero | tr '\\0' x")
	for got := 0; got < all; {
		kind, b, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("%v after %d bytes", err, got)
		}
		if kind != websocket.MessageBinary {
			continue
		}
		n := len(b) - 2 - int(b[1])
		for _, x := range b[2+int(b[1]):] {
			if x == 'x' {
				got++
			}
		}
		said, _ := json.Marshal(map[string]any{"type": "read", "id": string(b[2 : 2+int(b[1])]), "cols": n})
		if err := c.Write(ctx, websocket.MessageText, said); err != nil {
			t.Fatal(err)
		}
	}

	// This window takes it all and draws nothing. The program waits, and ends at once when it is stopped.
	run("yes")
	until(t, s, "the program waits", func(State) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		p := s.session.procs[0]
		return p.flow != nil && p.flow.room != nil
	})
	go func() { // the last output still comes
		for {
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()
	from := time.Now()
	call2(t, base, "/live/stop", map[string]any{"project": r.Project.ID})
	if took := time.Since(from); took > 3*time.Second {
		t.Errorf("stopping took %v", took)
	}
}
