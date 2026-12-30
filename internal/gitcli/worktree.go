package gitcli

import (
	"bytes"
	"context"
	"os"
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
func (r *Repo) ApplyPatch(ctx context.Context, patch []byte, check bool) error {
	args := []string{"apply", "--whitespace=nowarn"}
	if check {
		args = append(args, "--check")
	}
	_, err := r.run(ctx, bytes.NewReader(patch), append(args, "-")...)
	return err
}
