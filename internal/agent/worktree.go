package agent

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tree is a helper thread's own checkout of the project's git repository.
type Tree struct {
	Work   string // the project's folder inside the worktree
	Dir    string // the top of the worktree
	Branch string // temporary branch, e.g. weft/helper-<id>
	Base   string // commit it started from
	Keep   bool   // true for "branch": keep the branch when the worktree is removed
}

// Worktrees creates, commits, diffs, applies, and removes isolated helper git worktrees.
type Worktrees struct {
	Add    func(ctx context.Context, id string, keep bool) (Tree, error)
	Remove func(ctx context.Context, tree Tree, keep bool) error
	Commit func(ctx context.Context, tree Tree, message string) (string, error)
	Patch  func(ctx context.Context, tree Tree, from, to string) ([]byte, error)
	Apply  func(ctx context.Context, patch []byte, check bool) error
}

// dirOf returns the working folder for t: its isolated worktree if it has one, otherwise the project folder. m.mu is held.
func (m *Manager) dirOf(t *thread) string {
	if t != nil && t.h != nil && t.h.tree != nil {
		return t.h.tree.Work
	}
	return m.dir
}

// rootsOf returns the allowed folder roots for t. m.mu is held.
func (m *Manager) rootsOf(t *thread) []string {
	if t != nil && t.h != nil && len(t.h.roots) > 0 {
		return t.h.roots
	}
	return m.roots
}

// isolated reports whether t runs in an isolated git worktree. m.mu is held.
func (m *Manager) isolated(t *thread) bool {
	return t != nil && t.h != nil && t.h.tree != nil
}

// insideForLocked turns an absolute path into a relative path inside t's workspace. m.mu is held.
func (m *Manager) insideForLocked(t *thread, path string) (rel string, ok bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	path = filepath.Clean(path)
	for _, root := range m.rootsOf(t) {
		if rel, err := filepath.Rel(root, path); err == nil && filepath.IsLocal(rel) {
			return rel, true
		}
	}
	return "", false
}

// insideFor turns an absolute path from an agent in thread t into a relative path inside t's workspace.
func (m *Manager) insideFor(t *thread, path string) (rel string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.insideForLocked(t, path)
}

// nameForLocked formats a path as project-relative inside t's workspace. m.mu is held.
func (m *Manager) nameForLocked(t *thread, path string) string {
	if rel, ok := m.insideForLocked(t, path); ok {
		return filepath.ToSlash(rel)
	}
	return path
}

// nameFor formats a path as project-relative inside t's workspace.
func (m *Manager) nameFor(t *thread, path string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nameForLocked(t, path)
}

// folderForLocked returns a command's folder relative to t's workspace, "" for the workspace root. m.mu is held.
func (m *Manager) folderForLocked(t *thread, dir string) string {
	if dir == "" {
		return ""
	}
	if !filepath.IsAbs(dir) {
		if osIsPathSep(dir[0]) || filepath.VolumeName(dir) != "" {
			return dir
		}
		dir = filepath.Join(m.dirOf(t), dir)
	}
	dir = filepath.Clean(dir)
	if name := m.nameForLocked(t, dir); name != "." {
		return name
	}
	return ""
}

// folderFor returns a command's folder relative to t's workspace, "" for the workspace root.
func (m *Manager) folderFor(t *thread, dir string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.folderForLocked(t, dir)
}

func osIsPathSep(b byte) bool {
	return b == '/' || b == '\\' || b == filepath.Separator
}

// takeTree detaches a helper's worktree from t so it can be cleaned up without holding m.mu. m.mu is held.
func (m *Manager) takeTree(t *thread) *Tree {
	if t == nil || t.h == nil || t.h.tree == nil {
		return nil
	}
	tr := t.h.tree
	t.h.tree = nil
	t.h.roots = nil
	return tr
}

// cancelDeps abandons any pending waitsOn wait on t. m.mu is held.
func (m *Manager) cancelDeps(t *thread) {
	if t == nil || t.h == nil {
		return
	}
	had := len(t.h.deps) > 0
	t.h.gen++
	t.h.deps = nil
	if had {
		m.poke()
	}
}

// MergeOutcome describes what happened when a helper's isolated worktree finished a turn.
type MergeOutcome struct {
	Merged   bool
	NoChange bool
	Branch   string
	Reason   string
	Failing  []string
}

// mergeWorktree commits changes in t's isolated worktree, runs approved checks inside the worktree
// when configured, and applies the patch back into the parent working tree only if checks pass and
// the patch applies cleanly. On conflict or check regression it leaves the parent untouched and notes
// why on the thread.
func (m *Manager) mergeWorktree(t *thread) {
	m.mu.Lock()
	if m.Worktrees == nil || t.h == nil || t.h.tree == nil {
		m.mu.Unlock()
		return
	}
	tree := *t.h.tree
	applied := t.h.applied
	began := t.began
	title := short(t.head.Title)
	if title == "" {
		title = t.head.ID
	}
	was := m.outcome
	hasChecks := m.Checks != nil
	runChecks := false
	if hasChecks {
		runChecks, _ = m.Checks.Now()
	}
	doing := t.doing
	if doing == nil {
		doing = context.Background()
	}
	aborted := t.stopping || m.closed
	m.mu.Unlock()

	if aborted || doing.Err() != nil {
		m.failMerge(t, tree, "Worktree changes were not merged because the thread was stopped.", nil)
		return
	}

	ctx, cancel := context.WithTimeout(doing, 2*time.Minute)
	defer cancel()

	commit, err := m.Worktrees.Commit(ctx, tree, "weft helper: "+title)
	if err != nil {
		m.failMerge(t, tree, "Could not commit worktree changes: "+plain(err), nil)
		return
	}
	if commit == applied {
		// No changes made; leave parent untouched and clean up the unused worktree.
		m.finishTree(t, tree, tree.Keep, "")
		return
	}
	patch, err := m.Worktrees.Patch(ctx, tree, applied, commit)
	if err != nil {
		m.failMerge(t, tree, "Could not diff worktree changes: "+plain(err), nil)
		return
	}
	if len(strings.TrimSpace(string(patch))) == 0 {
		m.finishTree(t, tree, tree.Keep, "")
		return
	}

	// Check-gated merge: run approved checks inside the isolated worktree before touching the parent.
	if runChecks {
		if !m.oneCheck.lock(ctx) {
			m.failMerge(t, tree, "Worktree changes were not merged because checks were canceled.", nil)
			return
		}
		var rmu sync.Mutex
		var results []Check
		var failing []string
		rerr := m.Checks.Run(ctx, CheckRun{Dir: tree.Work, Began: began}, func(c Check) {
			if c.Status == CheckRuns || c.Status == "" {
				return
			}
			c.Output = end(c.Output)
			rmu.Lock()
			if i := slices.IndexFunc(results, func(x Check) bool { return x.Name == c.Name }); i >= 0 {
				results[i] = c
			} else {
				results = append(results, c)
			}
			rmu.Unlock()
		})
		m.oneCheck.unlock()
		if rerr != nil {
			m.failMerge(t, tree, "Worktree changes were not merged because checks failed to run: "+plain(rerr), nil)
			return
		}
		for i := range results {
			c := &results[i]
			if c.Status == CheckFailed && !c.Fresh && was != nil && was.known[c.Name] && was.fails(c.Name) {
				c.Status = CheckBefore
			} else if c.Status == CheckFailed {
				failing = append(failing, c.Name)
			}
		}
		m.mu.Lock()
		t.lastChecks = slices.Clone(results)
		m.mu.Unlock()
		if len(failing) > 0 {
			msg := fmt.Sprintf("Worktree changes on %s were NOT merged because checks failed: %s. The parent project was left untouched; branch %s was kept.", tree.Branch, strings.Join(failing, ", "), tree.Branch)
			m.failMerge(t, tree, msg, failing)
			return
		}
	}

	// Verify the patch applies cleanly to the parent before mutating anything.
	relPaths := patchPaths(patch, tree)
	m.files.Lock()
	m.mu.Lock()
	aborted = t.stopping || m.closed
	m.mu.Unlock()
	if aborted || ctx.Err() != nil {
		m.files.Unlock()
		m.failMerge(t, tree, "Worktree changes were not merged because the thread was stopped.", nil)
		return
	}
	checkErr := m.Worktrees.Apply(ctx, patch, true)
	var applyErr error
	if checkErr == nil {
		applyErr = m.Worktrees.Apply(ctx, patch, false)
	}
	m.files.Unlock()

	if checkErr != nil {
		msg := fmt.Sprintf("Merge conflict: worktree changes on %s could not be applied cleanly to the parent project (%s). The parent project was left untouched; branch %s was kept.", tree.Branch, plain(checkErr), tree.Branch)
		m.failMerge(t, tree, msg, nil)
		return
	}
	if applyErr != nil {
		errText := plain(applyErr)
		var msg string
		if strings.Contains(errText, "could not restore") {
			msg = fmt.Sprintf("Merge failed: worktree changes on %s could not be applied (%s). Some files in the parent project may have been modified; branch %s was kept.", tree.Branch, errText, tree.Branch)
		} else {
			msg = fmt.Sprintf("Merge aborted: worktree changes on %s could not be applied (%s). The parent project was left untouched; branch %s was kept.", tree.Branch, errText, tree.Branch)
		}
		m.failMerge(t, tree, msg, nil)
		return
	}

	m.mu.Lock()
	if len(relPaths) > 0 {
		m.touch(t, false, relPaths...)
	}
	if t.h != nil {
		t.h.applied = commit
	}
	t.head.Failing = nil
	inTurn := t.inTurn && t.before != ""
	m.mu.Unlock()
	if inTurn {
		_ = m.look(t)
	}

	note := fmt.Sprintf("Merged worktree changes from %s into the project.", tree.Branch)
	if tree.Keep {
		note = fmt.Sprintf("Merged worktree changes from %s into the project (branch kept).", tree.Branch)
	}
	if risky := riskyWorktreePaths(relPaths); len(risky) > 0 {
		note += " Warning: merged changes include possible secret or build-artifact files (" + strings.Join(risky, ", ") + "). Review them before committing."
	}
	m.finishTree(t, tree, tree.Keep, note)
}

// patchPaths extracts project-relative file paths touched by a unified git diff.
func patchPaths(patch []byte, tree Tree) []string {
	prefix := ""
	if tree.Dir != "" && tree.Work != "" && tree.Dir != tree.Work {
		if rel, err := filepath.Rel(tree.Dir, tree.Work); err == nil && rel != "." && filepath.IsLocal(rel) {
			prefix = filepath.ToSlash(rel) + "/"
		}
	}
	var out []string
	seen := map[string]bool{}
	add := func(raw string, trimAB bool) {
		raw = strings.TrimRight(raw, "\r")
		if i := strings.IndexByte(raw, '\t'); i >= 0 {
			raw = raw[:i]
		}
		if raw == "" || raw == "/dev/null" {
			return
		}
		if strings.HasPrefix(raw, `"`) {
			if u, err := strconv.Unquote(raw); err == nil {
				raw = u
			}
		}
		if trimAB && (strings.HasPrefix(raw, "a/") || strings.HasPrefix(raw, "b/")) {
			raw = raw[2:]
		}
		if raw == "" || raw == "/dev/null" {
			return
		}
		if prefix != "" {
			if !strings.HasPrefix(raw, prefix) {
				return
			}
			raw = strings.TrimPrefix(raw, prefix)
		}
		raw = path.Clean(raw)
		if raw == "." || raw == "" || strings.HasPrefix(raw, "/") || raw == ".." || strings.HasPrefix(raw, "../") {
			return
		}
		if !seen[raw] {
			seen[raw] = true
			out = append(out, raw)
		}
	}
	for _, line := range strings.Split(string(patch), "\n") {
		switch {
		case strings.HasPrefix(line, "--- "):
			add(line[4:], true)
		case strings.HasPrefix(line, "+++ "):
			add(line[4:], true)
		case strings.HasPrefix(line, "rename from "):
			add(line[len("rename from "):], false)
		case strings.HasPrefix(line, "rename to "):
			add(line[len("rename to "):], false)
		case strings.HasPrefix(line, "copy to "):
			add(line[len("copy to "):], false)
		}
	}
	return out
}

// riskyWorktreePaths flags obvious unignored secrets or build-artifact paths in a helper merge patch.
func riskyWorktreePaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		base := strings.ToLower(path.Base(p))
		isEnv := (base == ".env" || strings.HasPrefix(base, ".env.")) &&
			base != ".env.example" && base != ".env.sample" && base != ".env.template"
		isKey := strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") ||
			base == "id_rsa" || base == "id_ed25519"
		parts := strings.Split(strings.ToLower(p), "/")
		isArtifact := slices.ContainsFunc(parts[:len(parts)-1], func(seg string) bool {
			return seg == "node_modules" || seg == "dist" || seg == "target" || seg == ".next"
		})
		if isEnv || isKey || isArtifact {
			out = append(out, p)
		}
	}
	return out
}

func (m *Manager) failMerge(t *thread, tree Tree, msg string, failing []string) {
	m.mu.Lock()
	t.head.Failing = slices.Clone(failing)
	m.note(t, msg)
	m.headChanged(t)
	m.save(t)
	m.mu.Unlock()
	// Remove the temporary worktree on failure so no stale worktree leaks on disk,
	// but keep the branch (even for "share") so the helper's work can be inspected or cherry-picked.
	m.finishTree(t, tree, true, "")
}

func (m *Manager) finishTree(t *thread, tree Tree, keep bool, note string) {
	m.mu.Lock()
	if t.h != nil && t.h.tree != nil && t.h.tree.Dir == tree.Dir {
		t.h.tree = nil
		t.h.roots = nil
	}
	if note != "" {
		m.note(t, note)
		m.headChanged(t)
		m.save(t)
	}
	m.mu.Unlock()
	m.drop(&tree, keep)
}
