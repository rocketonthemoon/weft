package history

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderIsGone(t *testing.T) {
	d := open(t)
	d.put("a.txt", "one")
	away := d.dir + "-away"
	save := func() error {
		_, _, err := d.b.Text(t.Context(), "save", "", "a.txt", Any, []byte("two"))
		return err
	}
	d.ok(os.Rename(d.dir, away))
	if err := save(); !errors.Is(err, ErrNoFolder) {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("weft made the folder anew")
	}
	d.ok(os.Mkdir(d.dir, 0o755)) // what a drive leaves behind
	if err := save(); !errors.Is(err, ErrOtherFolder) {
		t.Fatal(err)
	}
	if list, _ := os.ReadDir(d.dir); len(list) != 0 {
		t.Fatal("weft wrote into another folder")
	}
	d.ok(os.Remove(d.dir))
	d.ok(os.Rename(away, d.dir))
	d.ok(save())
	d.is("a.txt", "two")
}

func TestRemember(t *testing.T) {
	d := open(t)
	d.put("a.txt", "typed for hours")
	d.put("sub/b.txt", "b")
	d.ok(os.MkdirAll(filepath.Join(d.dir, "folder"), 0o755))
	d.ok(d.b.Remember(t.Context(), "switching to main", []string{"a.txt", "gone.txt", "folder", "a.txt"}, []string{"sub/b.txt"}))
	d.put("a.txt", "something else")
	v, err := d.b.Versions(t.Context(), "a.txt")
	d.ok(err)
	if len(v) == 0 || v[0].What != "before" || v[0].Who != "switching to main" || v[0].Files != 2 {
		t.Fatalf("%+v", v)
	}
	d.ok(d.b.Bring(t.Context(), "a.txt", v[0].Sum))
	d.is("a.txt", "typed for hours")
	if c, err := d.b.CutOff(t.Context()); err != nil || len(c) != 0 {
		t.Fatal(c, err)
	}
}
