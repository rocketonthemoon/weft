package live

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/gitcli"
	"github.com/rocketonthemoon/weft/internal/term"
)

// worktrees returns an agent.Worktrees backed by the project's git repository.
func (s *Server) worktrees(ss *session) *agent.Worktrees {
	openParent := func(ctx context.Context) (*gitcli.Repo, func(), error) {
		r, done, err := s.openGit(ctx, ss, true)
		if err != nil {
			if err == errNoTrust {
				return nil, done, agent.Refused("weft can't make a worktree yet because the person has not trusted this project in Source Control or Run.")
			}
			if err == errNoHistory {
				return nil, done, agent.Refused("This project has no git history, so a helper can't get a worktree of its own.")
			}
			return nil, done, err
		}
		return r, done, nil
	}
	return &agent.Worktrees{
		Add: func(ctx context.Context, id string, keep bool) (agent.Tree, error) {
			if id == "" || filepath.Base(id) != id || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
				return agent.Tree{}, agent.Refused("Invalid helper thread id for worktree.")
			}
			r, done, err := openParent(ctx)
			if err != nil {
				return agent.Tree{}, err
			}
			defer done()
			base := filepath.Join(s.cfg.State, "worktrees", strconv.FormatInt(ss.project.ID, 10))
			if err := os.MkdirAll(base, 0o700); err != nil {
				return agent.Tree{}, err
			}
			dir := filepath.Join(base, id)
			branch := "weft/helper-" + strings.ToLower(id)
			head, err := r.WorktreeAdd(ctx, dir, branch)
			if err != nil {
				return agent.Tree{}, err
			}
			work := dir
			if r.Prefix != "" {
				work = filepath.Join(dir, filepath.FromSlash(r.Prefix))
			}
			return agent.Tree{Work: work, Dir: dir, Branch: branch, Base: head, Keep: keep}, nil
		},
		Remove: func(ctx context.Context, tree agent.Tree, keep bool) error {
			r, done, err := openParent(ctx)
			if err != nil {
				return err
			}
			defer done()
			return r.WorktreeRemove(ctx, tree.Dir, tree.Branch, keep)
		},
		Commit: func(ctx context.Context, tree agent.Tree, message string) (string, error) {
			r, err := gitcli.Open(ctx, tree.Dir, term.Env())
			if err != nil {
				return "", err
			}
			return r.CommitAll(ctx, message)
		},
		Patch: func(ctx context.Context, tree agent.Tree, from, to string) ([]byte, error) {
			r, err := gitcli.Open(ctx, tree.Dir, term.Env())
			if err != nil {
				return nil, err
			}
			return r.Patch(ctx, from, to)
		},
		Apply: func(ctx context.Context, patch []byte, check bool) error {
			r, done, err := openParent(ctx)
			if err != nil {
				return err
			}
			defer done()
			return r.ApplyPatch(ctx, patch, check)
		},
	}
}

// sweepWorktrees removes orphaned helper worktree directories left behind by a crash or SIGKILL.
// Branches are kept so no unmerged commits are lost.
func (s *Server) sweepWorktrees(ctx context.Context, ss *session) {
	if !ss.trusted {
		return
	}
	base := filepath.Join(s.cfg.State, "worktrees", strconv.FormatInt(ss.project.ID, 10))
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) == 0 {
		return
	}
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	r, done, err := s.openGit(sctx, ss, true)
	if err != nil {
		log.Printf("[weft] sweep worktrees for project %d: %v", ss.project.ID, err)
		return
	}
	defer done()
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || id == "" || filepath.Base(id) != id || strings.Contains(id, "..") || strings.ContainsAny(id, `/\`) {
			continue
		}
		dir := filepath.Join(base, id)
		branch := "weft/helper-" + strings.ToLower(id)
		if err := r.WorktreeRemove(sctx, dir, branch, true); err != nil {
			log.Printf("[weft] sweep stale worktree %s (%s): %v", dir, branch, err)
		}
	}
}
