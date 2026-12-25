package agent

import (
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTerminalText(t *testing.T) {
	x := &terminal{limit: 100, told: func() {}}
	_, _ = x.Write([]byte("é"))
	if s, cut := x.text(); s != "é" || cut {
		t.Error(s, cut)
	}
	for range 400 {
		_, _ = x.Write([]byte("aé"))
		if s, _ := x.text(); len(s) > 100 || len(x.out) > 203 || !utf8.ValidString(s) || strings.Contains(s, "�") {
			t.Fatal(s)
		}
	}
	if s, cut := x.text(); len(s) < 99 || !cut {
		t.Error(s, cut)
	}
	y := &terminal{limit: 1 << 20, told: func() {}}
	all := strings.Repeat("a line\n", 50_000)
	_, _ = y.Write([]byte(all))
	if y.shown() != end(all) {
		t.Error("another end")
	}
}

// What a command prints comes into the thread, all of it by the end.
func TestCommandOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("another shell")
	}
	b := newBench(t, nil)
	b.start()
	h := b.of(b.thread)
	b.m.mu.Lock()
	h.head.Access = Full
	b.m.mu.Unlock()
	b.ask("run i=0; while [ $i -lt 3000 ]; do echo line $i; i=$((i+1)); done")
	_, list := b.until(Idle)
	for _, e := range list {
		if e.Tool != nil {
			if !strings.HasSuffix(e.Tool.Output, "line 2999\n") || e.Tool.Status != "completed" {
				t.Fatalf("%q", e.Tool.Output[max(0, len(e.Tool.Output)-100):])
			}
			return
		}
	}
	t.Fatal("no command")
}
