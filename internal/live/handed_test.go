package live

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rocketonthemoon/weft/internal/remote"
)

// Only what an agent handed over can be had through a step, and no secret, whoever hands it over.
func TestHandedOverFiles(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	for _, dir := range []string{"Films", ".config", ".ssh"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	d := newDeck(t, nil)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	temp := t.TempDir() // tests have their folders in the one for temporary files
	film := "\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01\x42\x82\x84webm" + strings.Repeat("x", 600)
	file(t, filepath.Join(d.dir, "shots", "a b.webm"), film)
	file(t, filepath.Join(d.dir, ".env"), "KEY=1")
	file(t, filepath.Join(home, "Films", "mine.webm"), film)
	file(t, filepath.Join(home, ".config", "x.webm"), film)
	file(t, filepath.Join(home, ".ssh", "id_rsa"), "secret")
	file(t, filepath.Join(temp, "made.webm"), film)
	all := []struct {
		name string
		err  error
		temp bool
	}{
		{"shots/a b.webm", nil, false},
		{filepath.Join(temp, "made.webm"), nil, true},
		{".env", remote.ErrForbiddenPath, false},
		{filepath.Join(home, ".ssh", "id_rsa"), remote.ErrForbiddenPath, false},
		{filepath.Join(temp, "never.webm"), os.ErrNotExist, false},
	}
	names := make([]string, len(all))
	for i, x := range all {
		names[i] = x.name
	}
	if err := os.Symlink(filepath.Join(home, ".ssh", "id_rsa"), filepath.Join(temp, "fine.webm")); err == nil {
		names = append(names, filepath.Join(temp, "fine.webm"))
		all = append(all, struct {
			name string
			err  error
			temp bool
		}{"a link to a key", remote.ErrForbiddenPath, false})
	}
	d.ask("hand " + strings.Join(names, ", ") + " | Here they are")
	_, list := d.read(d.thread)
	entry := 0
	for _, e := range list {
		if e.Tool != nil && e.Tool.HandsOver() {
			entry = e.ID
		}
	}
	h := remoteHost{s: d.s}
	for i, x := range all {
		of, err := h.HandedFile(t.Context(), d.thread, entry, i)
		if x.err != nil {
			if !errors.Is(err, x.err) {
				t.Errorf("%s: %v, want %v", x.name, err, x.err)
			}
			if err == nil {
				_ = of.Reader.Close()
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		b, _ := io.ReadAll(of.Reader)
		_ = of.Reader.Close()
		if string(b) != film || of.Size != int64(len(film)) || of.Temp != x.temp {
			t.Errorf("%s: %d bytes of %d, temp %v", x.name, len(b), of.Size, of.Temp)
		}
	}
	for _, at := range [][2]int{{entry, len(all)}, {entry, -1}, {entry - 1, 0}, {entry + 50, 0}} {
		if _, err := h.HandedFile(t.Context(), d.thread, at[0], at[1]); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("step %d, file %d: %v", at[0], at[1], err)
		}
	}
	get := func(project string) *http.Response {
		r, _ := http.NewRequest("GET", d.origin+"/live/handed?thread="+d.thread+"&entry="+strconv.Itoa(entry)+"&idx=0&project="+project, nil)
		r.Header.Set(SecretHeader, secret)
		r.Header.Set("Range", "bytes=10-19")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := get("99")
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("another project: %d", res.StatusCode)
	}
	res = get(d.project)
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || string(b) != film[10:20] || res.Header.Get("Content-Type") != "video/webm" {
		t.Errorf("a part in the window: %d, %q, %v", res.StatusCode, b, res.Header)
	}
}
