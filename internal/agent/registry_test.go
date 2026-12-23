package agent

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tgz(t *testing.T, files map[string]string, links map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	for name, text := range files {
		_ = w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(text)), Typeflag: tar.TypeReg})
		_, _ = w.Write([]byte(text))
	}
	for name, to := range links {
		_ = w.WriteHeader(&tar.Header{Name: name, Linkname: to, Typeflag: tar.TypeSymlink})
	}
	_ = w.Close()
	_ = g.Close()
	return b.Bytes()
}

func TestRegistry(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil)
	var zipped bytes.Buffer
	z := zip.NewWriter(&zipped)
	f, _ := z.Create("bin/agent")
	_, _ = f.Write([]byte("zipped"))
	_ = z.Close()
	files := map[string][]byte{
		"/good": tgz(t, map[string]string{"./bin/agent": "good", "../../evil": "x"}, map[string]string{"latest": "bin/agent"}),
		"/zip":  zipped.Bytes(), "/raw": []byte("raw"), "/empty": tgz(t, map[string]string{"other": ""}, nil),
		"/link": tgz(t, map[string]string{"bin/agent": ""}, map[string]string{"out": "../../../etc"}),
	}
	var list []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list" {
			_, _ = w.Write(list)
			return
		}
		_, _ = w.Write(files[r.URL.Path])
	}))
	defer ts.Close()
	entry := func(id string, sum bool) map[string]any {
		x := map[string]any{"archive": ts.URL + "/" + id, "cmd": "./bin/agent", "args": []string{"acp"}, "env": map[string]string{"A": "1"}}
		if sum {
			s := sha256.Sum256(files["/"+id])
			x["sha256"] = hex.EncodeToString(s[:])
		}
		return map[string]any{"id": id, "name": id, "version": "1.0", "distribution": map[string]any{"binary": map[string]any{platform(): x}}}
	}
	bad := entry("raw", true)
	bad["id"] = "changed"
	bad["distribution"].(map[string]any)["binary"].(map[string]any)[platform()].(map[string]any)["sha256"] = strings.Repeat("0", 64)
	npx := map[string]any{"id": "npx", "name": "Npx", "version": "2", "distribution": map[string]any{"npx": map[string]any{"package": "thing@2", "args": []string{"--acp"}}}}
	none := map[string]any{"id": "none", "name": "None", "version": "2", "distribution": map[string]any{"binary": map[string]any{"plan9-mips": map[string]any{}}}}
	list, _ = json.Marshal(map[string]any{"agents": []any{entry("good", true), entry("zip", true), entry("raw", false), entry("empty", true), entry("link", true), bad, npx, none,
		map[string]any{"id": "../up", "version": "1"}}})
	r := &Registry{URL: ts.URL + "/list", Dir: filepath.Join(t.TempDir(), "agents"), Agents: b.opts.Agents, Client: ts.Client()}
	offers, err := r.Offers(t.Context())
	b.must(err)
	if len(offers) != 8 || !offers[0].Checked || offers[2].Checked || offers[6].Runs != "npx -y thing@2 --acp" || offers[7].Missing == "" {
		t.Errorf("%+v", offers)
	}
	for id, want := range map[string]string{"good": "good", "zip": "zipped", "raw": "raw"} {
		c, err := r.Install(t.Context(), id, "")
		b.must(err)
		got, _ := os.ReadFile(c.Command)
		if string(got) != want || !strings.HasPrefix(c.Command, r.Dir) || c.Env["A"] != "1" || c.Args[0] != "acp" {
			t.Errorf("%s: %q %+v", id, got, c)
		}
	}
	for _, id := range []string{"empty", "link", "changed", "none", "unknown"} {
		if c, err := r.Install(t.Context(), id, ""); err == nil {
			t.Errorf("%s was installed: %+v", id, c)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(r.Dir), "evil")); err == nil {
		t.Error("a file got out of the folder")
	}
	// An update keeps what the person set.
	c, err := r.Install(t.Context(), "npx", "")
	b.must(err)
	c.Name, c.Env = "Mine", map[string]string{"B": "2"}
	_, err = b.opts.Agents.Save(t.Context(), c, nil)
	b.must(err)
	if up, err := r.Install(t.Context(), "npx", c.ID); err != nil || up.ID != c.ID || up.Name != "Mine" || up.Env["B"] != "2" {
		t.Errorf("%+v %v", up, err)
	}
}
