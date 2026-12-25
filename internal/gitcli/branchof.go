package gitcli

import (
	"os"
	"path/filepath"
	"strings"
)

// BranchOf reads which branch a folder is on, without running git: that would do what the repository's own settings
// say, and the person has not opened it yet. It is "" without a repository, and a short id for an old commit.
func BranchOf(folder string) string {
	for dir := folder; ; dir = filepath.Dir(dir) {
		at := filepath.Join(dir, ".git")
		info, err := os.Stat(at)
		if err != nil {
			if filepath.Dir(dir) == dir {
				return ""
			}
			continue
		}
		if !info.IsDir() { // a worktree or submodule: the file says where the rest is
			to, ok := strings.CutPrefix(small(at), "gitdir: ")
			if !ok || strings.HasPrefix(to, "//") || strings.HasPrefix(to, `\\`) { // no other computer is asked
				return ""
			}
			if at = filepath.FromSlash(to); !filepath.IsAbs(at) {
				at = filepath.Join(dir, at)
			}
		}
		head := small(filepath.Join(at, "HEAD"))
		if branch, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
			return branch
		}
		if isCommit(head) {
			return head[:7]
		}
		return ""
	}
}

func small(name string) string {
	if i, err := os.Stat(name); err != nil || !i.Mode().IsRegular() || i.Size() > 4096 {
		return ""
	}
	b, _ := os.ReadFile(name)
	return strings.TrimSpace(string(b))
}
