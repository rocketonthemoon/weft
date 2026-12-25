package agent

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Reject and bring back many files: small ones, a large one, one with the same text as another, new and deleted ones.
func TestRejectMany(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the agent uses sh")
	}
	b := newBench(t, nil)
	n := 500
	large := strings.Repeat("a long line of a large file\n", 60_000)
	old := func(i int) string {
		switch {
		case i == 7:
			return large
		case i < 5:
			return "the same\n"
		}
		return fmt.Sprintf("file %d\n", i)
	}
	name := func(i int) string { return fmt.Sprintf("src/s%d/f%d.txt", i%20, i) }
	for i := range n {
		b.write(name(i), old(i))
	}
	b.start()
	b.must(b.m.Ask(b.thread, Request{Text: "run for f in src/*/*.txt; do echo changed >> $f; done; rm src/s3/f3.txt src/s3/f23.txt; echo new > src/s0/new.txt; mkdir made; echo new > made/a"}))
	_, list := b.until(Asking)
	e := list[len(list)-1]
	b.must(b.m.Answer(b.thread, e.ID, e.Tool.Choices[0].ID, nil))
	b.until(Idle)
	from := time.Now()
	left, err := b.m.Reject(t.Context(), b.thread, "")
	t.Log("reject", time.Since(from).Round(time.Millisecond))
	if err != nil || len(left) > 0 {
		t.Fatal(left, err)
	}
	for i := range n {
		b.is(name(i), old(i))
	}
	b.is("src/s0/new.txt", "(none)")
	b.is("made/a", "(none)")
	from = time.Now()
	b.must(b.m.Unreject(t.Context(), b.thread))
	t.Log("bring back", time.Since(from).Round(time.Millisecond))
	for i := range n {
		want := old(i) + "changed\n"
		if i == 3 || i == 23 {
			want = "(none)"
		}
		b.is(name(i), want)
	}
	b.is("made/a", "new\n")
}
