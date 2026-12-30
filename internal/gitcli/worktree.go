package gitcli

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A helper agent that works at the same time as others gets a checkout of its own: a git worktree on a branch of its own.
// What it did comes back as a patch, which is only applied when it fits and the checks agree.

// noHooks stops what a repository says to run around a commit.
var noHooks = []string{"-c", "core.hooksPath=" + os.DevNull}

// Head is the commit that the repository is at.
func (r *Repo) Head(ctx context.Context) (string, error) {
	out, err := r.run(ctx, nil, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return "", Error("This project has no commit yet, so a helper can't get a worktree of its own. Commit once first.")
	}
	return strings.TrimSpace(string(out)), nil
}

// WorktreeAdd checks the current commit out into a new folder, on a new branch. It gives the commit.
func (r *Repo) WorktreeAdd(ctx context.Context, dir, branch string) (string, error) {
	if badArg(dir) || badArg(branch) {
		return "", Error("That is not a name for a worktree.")
	}
	head, err := r.Head(ctx)
	if err != nil {
		return "", err
	}
	if _, err := r.run(ctx, nil, slices.Concat(noHooks, []string{"worktree", "add", "-q", "--no-track", "-b", branch, dir, head})...); err != nil {
		return "", err
	}
	return head, nil
}

// WorktreeRemove takes a worktree away, and its branch unless keep.
func (r *Repo) WorktreeRemove(ctx context.Context, dir, branch string, keep bool) error {
	_, err := r.run(ctx, nil, "worktree", "remove", "--force", dir)
	if err != nil {
		if rmErr := os.RemoveAll(dir); rmErr == nil { // what git could not take away
			err = nil
		}
	}
	_, _ = r.run(ctx, nil, "worktree", "prune")
	if !keep && !badArg(branch) {
		if _, berr := r.run(ctx, nil, "branch", "-D", branch); berr != nil && err == nil && !strings.Contains(berr.Error(), "not found") {
			err = berr
		}
	}
	return err
}

// CommitAll commits everything in the repository, which has to be a worktree, and gives the commit. Nothing new is no commit.
func (r *Repo) CommitAll(ctx context.Context, message string) (string, error) {
	if _, err := r.run(ctx, nil, "add", "-A"); err != nil {
		return "", err
	}
	out, err := r.run(ctx, nil, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if len(bytes.TrimSpace(out)) > 0 {
		args := slices.Concat(noHooks, []string{"-c", "user.name=weft", "-c", "user.email=weft@localhost", "-c", "commit.gpgsign=false", "commit", "-q", "--no-verify", "-m", message})
		if _, err := r.run(ctx, nil, args...); err != nil {
			return "", err
		}
	}
	return r.Head(ctx)
}

// Patch is what changed from one commit to the other, inside the project's folder of the repository.
func (r *Repo) Patch(ctx context.Context, from, to string) ([]byte, error) {
	if badArg(from) || badArg(to) {
		return nil, Error("That is not a commit.")
	}
	args := []string{"diff", "--binary", "--full-index", "--no-ext-diff", "--no-textconv", from, to}
	if r.Prefix != "" {
		args = append(args, "--", r.Prefix)
	}
	return r.run(ctx, nil, args...)
}

// ApplyPatch puts a patch onto the files of the working tree, only if all of it fits. With check it only looks.
// On a partial failure during apply, it restores affected files to their prior state.
func (r *Repo) ApplyPatch(ctx context.Context, patch []byte, check bool) error {
	if check {
		_, err := r.run(ctx, bytes.NewReader(patch), "apply", "--whitespace=nowarn", "--check", "-")
		return err
	}
	snaps, unbacked := r.snapshotPatchFiles(ctx, patch)
	_, err := r.run(ctx, bytes.NewReader(patch), "apply", "--whitespace=nowarn", "-")
	if err == nil {
		return nil
	}
	restoreErrs := restoreSnapshots(r.Dir, snaps)
	if len(restoreErrs) > 0 || len(unbacked) > 0 {
		var parts []string
		if len(unbacked) > 0 {
			parts = append(parts, "unbacked: "+strings.Join(unbacked, ", "))
		}
		parts = append(parts, restoreErrs...)
		return fmt.Errorf("%w (could not restore all files: %s)", err, strings.Join(parts, "; "))
	}
	return err
}

type fileSnap struct {
	rel    string
	exists bool
	mode   fs.FileMode
	link   string
	data   []byte
}

// patchFiles returns repo-relative paths affected by patch using git apply --numstat -z.
func (r *Repo) patchFiles(ctx context.Context, patch []byte) ([]string, error) {
	out, err := r.run(ctx, bytes.NewReader(patch), "apply", "--numstat", "-z", "-")
	if err != nil {
		return nil, err
	}
	return parseNumstatZ(out), nil
}

func parseNumstatZ(out []byte) []string {
	var paths []string
	seen := map[string]bool{}
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for len(out) > 0 {
		tab1 := bytes.IndexByte(out, '\t')
		if tab1 < 0 {
			break
		}
		rest := out[tab1+1:]
		tab2 := bytes.IndexByte(rest, '\t')
		if tab2 < 0 {
			break
		}
		rest = rest[tab2+1:]
		if len(rest) == 0 {
			break
		}
		if rest[0] == 0 {
			// Rename format: "\0old\0new\0"
			rest = rest[1:]
			nul1 := bytes.IndexByte(rest, 0)
			if nul1 < 0 {
				break
			}
			oldPath := string(rest[:nul1])
			rest = rest[nul1+1:]
			nul2 := bytes.IndexByte(rest, 0)
			if nul2 < 0 {
				break
			}
			newPath := string(rest[:nul2])
			add(oldPath)
			add(newPath)
			out = rest[nul2+1:]
		} else {
			nul := bytes.IndexByte(rest, 0)
			if nul < 0 {
				break
			}
			add(string(rest[:nul]))
			out = rest[nul+1:]
		}
	}
	return paths
}

func (r *Repo) snapshotPatchFiles(ctx context.Context, patch []byte) (snaps []fileSnap, unbacked []string) {
	paths, err := r.patchFiles(ctx, patch)
	if err != nil {
		return nil, []string{"could not list patch files"}
	}
	for _, rel := range paths {
		if !filepath.IsLocal(filepath.FromSlash(rel)) {
			unbacked = append(unbacked, rel)
			continue
		}
		full := filepath.Join(r.Dir, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if os.IsNotExist(err) {
			snaps = append(snaps, fileSnap{rel: rel, exists: false})
			continue
		}
		if err != nil {
			unbacked = append(unbacked, rel)
			continue
		}
		snap := fileSnap{rel: rel, exists: true, mode: info.Mode()}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(full)
			if err != nil {
				unbacked = append(unbacked, rel)
				continue
			}
			snap.link = target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(full)
			if err != nil {
				unbacked = append(unbacked, rel)
				continue
			}
			snap.data = data
		default:
			unbacked = append(unbacked, rel)
			continue
		}
		snaps = append(snaps, snap)
	}
	return snaps, unbacked
}

func restoreSnapshots(dir string, snaps []fileSnap) []string {
	var errs []string
	for _, s := range snaps {
		full := filepath.Join(dir, filepath.FromSlash(s.rel))
		if !s.exists {
			if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
				errs = append(errs, s.rel+": "+err.Error())
			}
			continue
		}
		if s.mode&os.ModeSymlink != 0 {
			_ = os.Remove(full)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				errs = append(errs, s.rel+": "+err.Error())
				continue
			}
			if err := os.Symlink(s.link, full); err != nil {
				errs = append(errs, s.rel+": "+err.Error())
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			errs = append(errs, s.rel+": "+err.Error())
			continue
		}
		_ = os.Remove(full)
		if err := os.WriteFile(full, s.data, s.mode.Perm()); err != nil {
			errs = append(errs, s.rel+": "+err.Error())
		}
	}
	return errs
}
