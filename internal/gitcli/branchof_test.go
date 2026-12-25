package gitcli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchOf(t *testing.T) {
	dir := t.TempDir()
	put := func(name, text string) {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("a/.git/HEAD", "ref: refs/heads/feature/x\n")
	put("a/web/index.html", "")
	put("a/.git/worktrees/b/HEAD", strings.Repeat("ab12", 10)+"\n")
	put("b/.git", "gitdir: ../a/.git/worktrees/b\n")
	put("c/.git", "nonsense")
	for folder, want := range map[string]string{"a": "feature/x", "a/web": "feature/x", "b": "ab12ab1", "c": ""} {
		if got := BranchOf(filepath.Join(dir, filepath.FromSlash(folder))); got != want {
			t.Errorf("%s = %q, want %q", folder, got, want)
		}
	}
}
