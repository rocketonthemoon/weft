package live

import (
	"crypto/rand"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/store"
)

// A real disk that is full. CI makes a small one and names it in WEFT_SMALL_DISK.
func TestFullDisk(t *testing.T) {
	small := os.Getenv("WEFT_SMALL_DISK")
	if small == "" {
		t.Skip("there is no small disk")
	}
	if n, err := disk.Free(small); err != nil || n > 64<<20 {
		t.Fatal("that disk is not small", n, err)
	}
	for _, where := range []string{"all", "project", "weft"} { // what is on the full disk
		t.Run(where, func(t *testing.T) {
			full, err := os.MkdirTemp(small, "t")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(full) })
			dir, state := filepath.Join(t.TempDir(), "harbor"), t.TempDir()
			if where != "weft" {
				dir = filepath.Join(full, "harbor")
			}
			if where != "project" {
				state = filepath.Join(full, "state")
			}
			st, err := store.Open(t.Context(), filepath.Join(state, "weft.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			s, err := New(Config{Origin: origin, Secret: secret, Store: st, State: state, UI: os.DirFS(".")})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Close)
			old := strings.Repeat("the old version\n", 4000)
			file(t, filepath.Join(dir, "a.txt"), old)
			q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)

			ballast := filepath.Join(full, "ballast")
			f, err := os.Create(ballast)
			if err != nil {
				t.Fatal(err)
			}
			for err == nil { // to the last byte
				_, err = f.Write(make([]byte, 4096))
			}
			_ = f.Close()

			now := rand.Text() + strings.Repeat(rand.Text(), 10000)
			save := map[string]string{"path": "a.txt", "text": now, "rev": revOf([]byte(old))}
			var said struct{ Error string }
			ask(t, s, "POST", "/live/file/save"+q, save, &said, http.StatusConflict)
			if !strings.Contains(said.Error, "The disk is full") {
				t.Fatal(said.Error)
			}
			if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != old {
				t.Fatalf("the old version is not whole: %d bytes, %v", len(b), err)
			}
			if list, _ := os.ReadDir(dir); len(list) != 1 {
				t.Fatalf("something was left in the project: %v", list)
			}

			if err := os.Remove(ballast); err != nil {
				t.Fatal(err)
			}
			ask(t, s, "POST", "/live/file/save"+q, save, nil, 200)
			if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != now {
				t.Fatalf("it is not saved when there is room again: %d bytes, %v", len(b), err)
			}
		})
	}
}

// Saving is safe, but the person must not notice how.
func TestSavingIsQuick(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	text := strings.Repeat("a line of a normal file\n", 1000)
	file(t, filepath.Join(dir, "a.txt"), text)
	q := "?project=" + strconv.FormatInt(post2(t, s, dir).Project.ID, 10)
	// Saving makes the disk really write seven or eight times. How long one takes differs a lot between disks, so it is measured too.
	best, plain := time.Hour, time.Hour
	for range 10 {
		next := text + rand.Text()
		began := time.Now()
		ask(t, s, "POST", "/live/file/save"+q, map[string]string{"path": "a.txt", "text": next, "rev": revOf([]byte(text))}, nil, 200)
		best, text = min(best, time.Since(began)), next

		began = time.Now()
		f, err := os.Create(filepath.Join(dir, "plain-"+rand.Text()))
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(next)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			t.Fatal(err)
		}
		plain = min(plain, time.Since(began))
	}
	t.Logf("%v, and %v without weft", best, plain)
	if most := 100*time.Millisecond + 10*plain; best > most {
		t.Fatalf("saving took %v, and at most %v is fine on this disk", best, most)
	}
}
