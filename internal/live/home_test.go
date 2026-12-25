package live

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestHome(t *testing.T) {
	s, _ := server(t)
	defer s.Close()
	dir := t.TempDir()
	harbor, atlas := filepath.Join(dir, "harbor"), filepath.Join(dir, "atlas")
	file(t, filepath.Join(harbor, "package.json"), `{"scripts":{"dev":"next"},"dependencies":{"next":"1","react":"1"}}`)
	file(t, filepath.Join(harbor, "api", "go.mod"), "module x")
	file(t, filepath.Join(harbor, "api", "main.go"), "package main\nimport \"net/http\"\n")
	file(t, filepath.Join(harbor, ".git", "HEAD"), "ref: refs/heads/feature/prices\n")
	file(t, filepath.Join(atlas, "index.html"), "<h1>Atlas</h1>")
	post(t, s, "/live/projects", map[string]string{"folder": atlas}, 200)
	post(t, s, "/live/projects", map[string]string{"folder": harbor}, 200)

	st := post(t, s, "/live/projects/close", map[string]string{}, 200)
	if st.Project != nil || len(st.Projects) != 2 {
		t.Fatalf("after closing: %+v", st)
	}
	if err := os.RemoveAll(atlas); err != nil {
		t.Fatal(err)
	}
	var list []about
	ask(t, s, "GET", "/live/home", nil, &list, http.StatusOK)
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	h, a := list[0], list[1]
	if h.Gone || h.Branch != "feature/prices" || len(h.Kinds) != 2 || h.Kinds[0] != "Next.js" || h.Kinds[1] != "Go" ||
		len(h.Commands) != 2 || len(h.Reads) != 2 || h.ID != st.Projects[0].ID {
		t.Errorf("harbor = %+v", h)
	}
	if !a.Gone {
		t.Errorf("a folder that was deleted = %+v", a)
	}
	home := filepath.Join(dir, "me")
	file(t, filepath.Join(home, "code", "x", "design.weft"), "")
	if got := tellAbout(filepath.Join(home, "code", "x"), home).Place; got != filepath.Join("~", "code", "x") {
		t.Errorf("place = %q", got)
	}
	if got := tellAbout(filepath.Join(home, "code", "x"), home).Kinds; len(got) != 1 || got[0] != "Design" {
		t.Errorf("kinds of a folder with a design = %q", got)
	}
	file(t, filepath.Join(home, "code", "y", ".weft", "project.json"), "{}") // weft 0.4 had such a folder
	if got := tellAbout(filepath.Join(home, "code", "y"), home).Kinds; len(got) != 0 {
		t.Errorf("kinds of a folder without a design = %q", got)
	}
}
