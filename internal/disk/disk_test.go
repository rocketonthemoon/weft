package disk

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestFree(t *testing.T) {
	if n, err := Free(t.TempDir()); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if _, ok := Least(filepath.Join(t.TempDir(), "nothing")); !ok {
		t.Fatal("no room for a folder that is not there yet")
	}
	defer func(f func(string) (uint64, error)) { Free = f }(Free)
	Free = func(d string) (uint64, error) {
		if d == "bad" {
			return 0, errors.New("no")
		}
		return uint64(len(d)), nil
	}
	if n, ok := Least("aaa", "bad", "aa"); n != 2 || !ok {
		t.Fatal(n, ok)
	}
	if a, b := Words(300<<20), Words(3<<29); a != "300 MB" || b != "1.5 GB" {
		t.Fatal(a, b)
	}
}
