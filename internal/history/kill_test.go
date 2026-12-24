package history

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/store"
)

const inKill = 60 // files

// TestMain can be the program that gets killed: it changes all files, again and again.
func TestMain(m *testing.M) {
	dir := os.Getenv("HISTORY_TEST_DIR")
	if dir == "" {
		os.Exit(m.Run())
	}
	st, err := store.Open(context.Background(), filepath.Join(dir, "weft.db"))
	if err != nil {
		panic(err)
	}
	id, _ := strconv.ParseInt(os.Getenv("HISTORY_TEST_PROJECT"), 10, 64)
	b := Open(st, id, filepath.Join(dir, "p"), filepath.Join(dir, "h"))
	round, _ := strconv.Atoi(os.Getenv("HISTORY_TEST_ROUND"))
	var edits []Edit
	for i := range inKill {
		sum, err := b.KeepBytes([]byte(inRound(round, i)))
		if err != nil {
			panic(err)
		}
		edits = append(edits, Edit{Path: fmt.Sprintf("f%d", i), Was: Any, To: sum})
	}
	fmt.Println("go")
	if _, err := b.Do(context.Background(), "replace", "", edits, nil); err != nil {
		panic(err)
	}
	fmt.Println("done")
	select {}
}

func inRound(round, i int) string { return fmt.Sprintf("round %d file %d\n", round, i) }

// A program that is ended in the middle, without a chance to clean up, again and again.
func TestKilled(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), filepath.Join(dir, "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	p, err := st.OpenProject(t.Context(), filepath.Join(dir, "p"))
	if err != nil {
		t.Fatal(err)
	}
	b := Open(st, p.ID, p.Folder, filepath.Join(dir, "h"))
	text := func(i int) string {
		c, err := os.ReadFile(filepath.Join(dir, "p", fmt.Sprintf("f%d", i)))
		if err != nil {
			return ""
		}
		return string(c)
	}
	have, halves := 0, 0
	for round := 1; round <= 12; round++ {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "HISTORY_TEST_DIR="+dir, "HISTORY_TEST_PROJECT="+strconv.FormatInt(p.ID, 10), "HISTORY_TEST_ROUND="+strconv.Itoa(round))
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		_, _ = out.Read(make([]byte, 3))
		if round > 1 { // after a different part of the files each time
			for end := time.Now().Add(5 * time.Second); text(rand.IntN(inKill)) != inRound(round, 0) && time.Now().Before(end); {
				if n := rand.IntN(inKill); text(n) == inRound(round, n) {
					break
				}
			}
		}
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		was := func(i int) string {
			if have == 0 {
				return ""
			}
			return inRound(have, i)
		}
		for i := range inKill {
			if now := text(i); now != was(i) && now != inRound(round, i) {
				t.Fatalf("round %d: file %d holds %q", round, i, now)
			}
		}
		cut, err := b.CutOff(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cut {
			halves++
			if err := b.Settle(t.Context(), c.ID, round%2 == 0); err != nil {
				t.Fatal(err)
			}
		}
		if text(0) == inRound(round, 0) {
			have = round
		}
		for i := range inKill { // all of one round
			if text(i) != was(i) {
				t.Fatalf("round %d: file %d holds %q, the first one is of round %d", round, i, text(i), have)
			}
		}
		names, _ := os.ReadDir(filepath.Join(dir, "p"))
		if slices.ContainsFunc(names, func(e os.DirEntry) bool { return e.Name()[0] == '.' }) {
			t.Fatal("something is left over", names)
		}
	}
	t.Logf("%d of 12 were cut off with a part written", halves)
	if halves == 0 {
		t.Error("none was cut off in the middle, so this proves nothing")
	}
}
