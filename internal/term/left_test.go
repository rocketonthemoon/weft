package term

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPortTaken(t *testing.T) {
	for out, want := range map[string]string{
		"Error: listen EADDRINUSE: address already in use :::3000":                                     "port 3000",
		"\x1b[31mPort 5173 is already in use\x1b[0m":                                                   "port 5173",
		"listen tcp 127.0.0.1:8080: bind: address already in use":                                      "port 8080",
		"Error: That port is already in use.":                                                          "the port that this one needs",
		"listen tcp :80: bind: Only one usage of each socket address (protocol/network) is permitted.": "the port that this one needs",
		"ready on http://localhost:3000":                                                               "",
	} {
		if got, ok := PortTaken([]byte(out)); got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v", out, got, ok)
		}
	}
}

func TestRunningIsNoted(t *testing.T) {
	file := filepath.Join(t.TempDir(), "running")
	CleanUp(file)
	defer func() { notes.file = "" }()
	read := func() (l leftover) {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	term, err := Start("exit 0", t.TempDir(), Env(), Events{Output: func([]byte) {}, Exit: func(int) {}})
	if err != nil {
		t.Fatal(err)
	}
	if l := read(); l.Mark != notes.mark {
		t.Fatalf("%+v", l)
	}
	<-term.Done()
	if l := read(); len(l.Pids) != 0 {
		t.Fatalf("%+v", l)
	}
}
