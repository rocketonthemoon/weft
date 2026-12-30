package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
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
	t.h.gen++
	t.h.deps = nil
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
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
		var results []Check
		var failing []string
		var rerr error
		rerr = m.Checks.Run(ctx, CheckRun{Dir: tree.Work, Began: began}, func(c Check) {
			if c.Status == CheckRuns || c.Status == "" {
				return
			}
			c.Output = end(c.Output)
			if i := slices.IndexFunc(results, func(x Check) bool { return x.Name == c.Name }); i >= 0 {
				results[i] = c
			} else {
				results = append(results, c)
			}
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
			msg := fmt.Sprintf("Worktree changes on %s were NOT merged because checks failed: %s. The parent project was left untouched.", tree.Branch, strings.Join(failing, ", "))
			m.failMerge(t, tree, msg, failing)
			return
		}
	}

	// Verify the patch applies cleanly to the parent before mutating anything.
	m.files.Lock()
	checkErr := m.Worktrees.Apply(ctx, patch, true)
	var applyErr error
	if checkErr == nil {
		applyErr = m.Worktrees.Apply(ctx, patch, false)
	}
	m.files.Unlock()

	if checkErr != nil {
		msg := fmt.Sprintf("Merge conflict: worktree changes on %s could not be applied cleanly to the parent project (%s). The parent project was left untouched.", tree.Branch, plain(checkErr))
		m.failMerge(t, tree, msg, nil)
		return
	}
	if applyErr != nil {
		msg := fmt.Sprintf("Merge aborted: worktree changes on %s could not be applied (%s). The parent project was left untouched.", tree.Branch, plain(applyErr))
		m.failMerge(t, tree, msg, nil)
		return
	}

	m.mu.Lock()
	if t.h != nil {
		t.h.applied = commit
	}
	t.head.Failing = nil
	m.mu.Unlock()

	note := fmt.Sprintf("Merged worktree changes from %s into the project.", tree.Branch)
	if tree.Keep {
		note = fmt.Sprintf("Merged worktree changes from %s into the project (branch kept).", tree.Branch)
	}
	m.finishTree(t, tree, tree.Keep, note)
}

func (m *Manager) failMerge(t *thread, tree Tree, msg string, failing []string) {
	m.mu.Lock()
	t.head.Failing = slices.Clone(failing)
	m.note(t, msg)
	m.headChanged(t)
	m.save(t)
	m.mu.Unlock()
	// Remove the temporary worktree on failure too so no stale worktree leaks on disk.
	// If the caller requested workspace "branch", keep the branch for inspection/cherry-pick.
	m.finishTree(t, tree, tree.Keep, "")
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
