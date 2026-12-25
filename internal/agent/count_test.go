package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/restore"
)

// Many files are counted together, and only the ones that changed since are counted again.
func TestCountOfManyFiles(t *testing.T) {
	b := newBench(t, nil)
	b.start()
	b.ask("say hi")
	x := b.of(b.thread)
	b.must(b.m.openUndo(t.Context()))
	name := func(i int) string { return "many/" + strconv.Itoa(i) + ".txt" }
	b.must(os.MkdirAll(filepath.Join(b.dir, "many"), 0o700))
	put := func(i, lines int) {
		b.must(os.WriteFile(filepath.Join(b.dir, filepath.FromSlash(name(i))), []byte(strings.Repeat("a line\n", lines)), 0o600))
	}
	for i := range 120 {
		put(i, i+1)
	}
	take := func() map[string]restore.Entry {
		id, err := b.m.undo.Take(t.Context())
		b.must(err)
		var paths []string
		for i := range 120 {
			paths = append(paths, name(i))
		}
		all, err := b.m.undo.Entries(t.Context(), id, paths)
		b.must(err)
		return all
	}
	set := func(all map[string]restore.Entry) {
		b.m.mu.Lock()
		for p, e := range all {
			x.pending[p] = restore.Change{Path: p, New: e}
		}
		b.m.mu.Unlock()
		b.m.count(t.Context(), x)
	}
	set(take())
	if f := x.head.Files; len(f) != 120 || f[0].Path != name(0) || f[0].Plus != 1 || f[len(f)-1].Plus != 100 {
		t.Fatalf("%d %+v", len(f), f)
	}
	b.m.mu.Lock()
	for c, f := range x.counted { // to see which are counted again
		f.Minus = 7
		x.counted[c] = f
	}
	b.m.mu.Unlock()
	put(0, 5)
	set(take())
	if f := x.head.Files; f[0].Plus != 5 || f[0].Minus != 0 || f[1].Minus != 7 || len(x.counted) != 120 {
		t.Fatalf("%+v", f[:2])
	}
}
