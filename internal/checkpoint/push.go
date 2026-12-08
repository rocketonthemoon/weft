package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp/capability"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
)

// PushPartBytes is about how much new data one part of a push carries. A push of many checkpoints goes up in
// parts, each a fast-forward of the remote's main to one checkpoint, so each request stays small enough to pack
// and send within its time limit, and a push cut short keeps the parts already sent.
var PushPartBytes int64 = 4 << 20

// pushPartMinRate is the slowest upload, in bytes per second, a part's time limit allows for: a part gets
// RemoteTimeout plus its size at this rate (one checkpoint can be larger than PushPartBytes, such as the first,
// which carries every uploaded asset).
const pushPartMinRate = 128 << 10

// PushProgress reports a push in parts: done of total parts sent. It is called before the first part and after
// each one.
type PushProgress func(done, total int)

// pushPart moves the remote's main from old to commit, sending objects (what the remote lacks for it).
type pushPart struct {
	old, commit plumbing.Hash
	objects     []plumbing.Hash
	bytes       int64
}

// Push uploads local `main` commits to the configured origin remote.
func (r *Repo) Push(ctx context.Context) (PushResult, error) {
	return r.PushWithProgress(ctx, nil)
}

// PushWithProgress uploads local `main` commits to the origin remote, in parts when there is much to send (see
// PushPartBytes). The repo lock is held for each part, not between parts, so checkpoints can be committed while a
// long push runs; the push sends main as it was when the push started.
func (r *Repo) PushWithProgress(ctx context.Context, progress PushProgress) (PushResult, error) {
	parts, hasToken, res, err := r.planPush(ctx)
	if err != nil || parts == nil {
		return res, err
	}
	report := func(done int) {
		if progress != nil && len(parts) > 1 {
			progress(done, len(parts))
		}
	}
	report(0)
	for i, part := range parts {
		if err := r.pushPart(ctx, part); err != nil {
			ge := remoteError(err, "push", hasToken)
			if i > 0 {
				ge = NewGitError(ge.Status, ge.Message+" "+pushedSoFar(i, len(parts)))
			}
			r.noteRemote(func(c *RemoteConfig) {
				msg := ge.Message
				c.LastError = &msg
			})
			return PushResult{}, ge
		}
		report(i + 1)
	}
	return r.notePushed(parts[len(parts)-1].commit), nil
}

func pushedSoFar(done, total int) string {
	return fmt.Sprintf("(%d of %d parts were pushed; push again to send the rest.)", done, total)
}

func (r *Repo) notePushed(head plumbing.Hash) PushResult {
	at := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	r.noteRemote(func(c *RemoteConfig) {
		c.LastPushAt = &at
		c.LastError = nil
	})
	return PushResult{Pushed: true, Commit: head.String(), At: at}
}

// planPush asks the remote where its main is and splits the local commits it lacks into parts. It returns nil
// parts when there is nothing to send (with the result to report).
func (r *Repo) planPush(ctx context.Context) ([]pushPart, bool, PushResult, error) {
	ctx, cancel := context.WithTimeout(ctx, RemoteTimeout)
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, false, PushResult{}, ErrClosed
	}
	repo, cfg, auth, err := r.remoteOptsLocked()
	if err != nil {
		return nil, false, PushResult{}, err
	}
	defer closeGitRepo(repo)
	hasToken := cfg.Token != ""
	fail := func(err error) ([]pushPart, bool, PushResult, error) {
		ge := remoteError(err, "push", hasToken)
		r.noteRemote(func(c *RemoteConfig) {
			msg := ge.Message
			c.LastError = &msg
		})
		return nil, hasToken, PushResult{}, ge
	}
	head, ok := r.headLocked(repo)
	if !ok {
		return nil, hasToken, PushResult{Pushed: false, Reason: "No checkpoints to push yet"}, nil
	}
	sess, ar, err := receivePackSession(ctx, cfg.URL, auth)
	if err != nil {
		return fail(err)
	}
	_ = sess.Close()
	remoteHead := remoteMain(ar)
	if remoteHead == head {
		return nil, hasToken, r.notePushed(head), nil
	}
	parts, err := planParts(r.gitdir, repo, head, remoteHead, PushPartBytes)
	if err != nil {
		return fail(err)
	}
	return parts, hasToken, PushResult{}, nil
}

// receivePackSession opens a push session to url and reads the remote's refs.
func receivePackSession(ctx context.Context, url string, auth transport.AuthMethod) (transport.ReceivePackSession, *packp.AdvRefs, error) {
	ep, err := transport.NewEndpoint(url)
	if err != nil {
		return nil, nil, err
	}
	c, err := client.NewClient(ep)
	if err != nil {
		return nil, nil, err
	}
	sess, err := c.NewReceivePackSession(ep, auth)
	if err != nil {
		return nil, nil, err
	}
	ar, err := sess.AdvertisedReferencesContext(ctx)
	if err != nil {
		_ = sess.Close()
		return nil, nil, err
	}
	return sess, ar, nil
}

// remoteMain is the remote's main commit, or zero when it has none.
func remoteMain(ar *packp.AdvRefs) plumbing.Hash {
	if h, ok := ar.References[mainRefName.String()]; ok {
		return h
	}
	return plumbing.ZeroHash
}

// planParts splits what head has and remoteHead (zero: an empty remote) lacks into parts of about budget bytes of
// new objects. A part ends at a commit of main's first-parent chain that has remoteHead in its history, so each
// part fast-forwards the remote; each part lists exactly the objects it adds, so no part walks what earlier ones
// sent. When the remote's main is not in head's history (the remote moved on), it returns git.ErrForceNeeded.
func planParts(gitdir string, repo *git.Repository, head, remoteHead plumbing.Hash, budget int64) ([]pushPart, error) {
	sent := newObjectSet(repo)
	if !remoteHead.IsZero() {
		rc, err := repo.CommitObject(remoteHead)
		if err != nil {
			return nil, git.ErrForceNeeded // the remote has a checkpoint this project doesn't
		}
		hc, err := repo.CommitObject(head)
		if err != nil {
			return nil, err
		}
		if ok, err := rc.IsAncestor(hc); err != nil || !ok {
			return nil, git.ErrForceNeeded
		}
		if err := sent.addCommit(remoteHead, nil); err != nil {
			return nil, err
		}
	}

	// Main's first-parent chain back to what the remote has, newest first.
	var chain []*object.Commit
	for h := head; !sent.has(h); {
		c, err := repo.CommitObject(h)
		if err != nil {
			return nil, err
		}
		chain = append(chain, c)
		if c.NumParents() == 0 {
			break
		}
		h = c.ParentHashes[0]
	}
	inChain := map[plumbing.Hash]bool{}
	for _, c := range chain {
		inChain[c.Hash] = true
	}
	ff := map[plumbing.Hash]bool{} // the commit has remoteHead in its history, so the remote can move to it
	var parts []pushPart
	cur := pushPart{old: remoteHead}
	for i := len(chain) - 1; i >= 0; i-- {
		c := chain[i]
		reaches := remoteHead.IsZero()
		for _, p := range c.ParentHashes {
			if reaches {
				break
			}
			switch {
			case p == remoteHead, inChain[p] && ff[p]:
				reaches = true
			case !inChain[p] && !sent.has(p):
				// A merged-in commit (from a pull): it may have the remote's main in its history.
				if rc, err := repo.CommitObject(remoteHead); err == nil {
					if pc, err := repo.CommitObject(p); err == nil {
						reaches, _ = rc.IsAncestor(pc)
					}
				}
			}
		}
		ff[c.Hash] = reaches
		n := len(cur.objects)
		if err := sent.addCommit(c.Hash, &cur.objects); err != nil {
			return nil, err
		}
		for _, h := range cur.objects[n:] {
			if size, err := encodedObjectSize(gitdir, repo, h); err == nil {
				cur.bytes += size
			}
		}
		if reaches && (cur.bytes >= budget || i == 0) {
			cur.commit = c.Hash
			parts = append(parts, cur)
			cur = pushPart{old: c.Hash}
		}
	}
	if len(parts) == 0 || parts[len(parts)-1].commit != head {
		return nil, git.ErrForceNeeded
	}
	return parts, nil
}

// objectSet is the objects the remote has (or will have once the parts so far are sent). It is closed under
// reachability: a commit or tree in it has everything it points to in it too, so walks stop at the first one.
type objectSet struct {
	repo *git.Repository
	m    map[plumbing.Hash]bool
}

func newObjectSet(repo *git.Repository) *objectSet {
	return &objectSet{repo: repo, m: map[plumbing.Hash]bool{}}
}

// encodedObjectSize reads a loose object header with explicit file Close (working around
// go-git's filesystem.ObjectStorage.encodedObjectSizeFromUnpacked leaking loose object files).
func encodedObjectSize(gitdir string, repo *git.Repository, h plumbing.Hash) (int64, error) {
	hex := h.String()
	if f, err := os.Open(filepath.Join(gitdir, "objects", hex[:2], hex[2:])); err == nil {
		defer func() { _ = f.Close() }()
		or, err := objfile.NewReader(f)
		if err != nil {
			return 0, err
		}
		defer func() { _ = or.Close() }()
		_, size, err := or.Header()
		return size, err
	}
	return repo.Storer.EncodedObjectSize(h)
}

func (s *objectSet) has(h plumbing.Hash) bool { return s.m[h] }

// addCommit adds commit h and everything it reaches, appending the objects that were new to out (when not nil).
func (s *objectSet) addCommit(h plumbing.Hash, out *[]plumbing.Hash) error {
	stack := []plumbing.Hash{h}
	for len(stack) > 0 {
		h := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if s.m[h] {
			continue
		}
		c, err := s.repo.CommitObject(h)
		if err != nil {
			return err
		}
		s.m[h] = true
		if out != nil {
			*out = append(*out, h)
		}
		if err := s.addTree(c.TreeHash, out, 0); err != nil {
			return err
		}
		stack = append(stack, c.ParentHashes...)
	}
	return nil
}

func (s *objectSet) addTree(h plumbing.Hash, out *[]plumbing.Hash, depth int) error {
	if s.m[h] {
		return nil
	}
	if depth > 64 {
		return errors.New("tree too deep")
	}
	t, err := s.repo.TreeObject(h)
	if err != nil {
		return err
	}
	s.m[h] = true
	if out != nil {
		*out = append(*out, h)
	}
	for _, e := range t.Entries {
		switch {
		case e.Mode == filemode.Dir:
			if err := s.addTree(e.Hash, out, depth+1); err != nil {
				return err
			}
		case e.Mode == filemode.Submodule, s.m[e.Hash]:
		default:
			s.m[e.Hash] = true
			if out != nil {
				*out = append(*out, e.Hash)
			}
		}
	}
	return nil
}

// pushPart moves the remote's main from part.old to part.commit, sending part.objects, under the repo lock and
// within RemoteTimeout plus the part's size at pushPartMinRate.
func (r *Repo) pushPart(ctx context.Context, part pushPart) error {
	limit := RemoteTimeout + time.Duration(part.bytes/pushPartMinRate)*time.Second
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return ErrClosed
	}
	repo, cfg, auth, err := r.remoteOptsLocked()
	if err != nil {
		return err
	}
	defer closeGitRepo(repo)
	sess, ar, err := receivePackSession(ctx, cfg.URL, auth)
	if err != nil {
		return err
	}
	defer func() { _ = sess.Close() }()
	if remoteMain(ar) != part.old {
		return git.ErrForceNeeded // someone else pushed since this push started
	}
	// The host would take a non-fast-forward update (most allow force pushes), so never send one: the remote's
	// main must be in the part's history.
	if !part.old.IsZero() {
		oc, err := repo.CommitObject(part.old)
		if err != nil {
			return err
		}
		nc, err := repo.CommitObject(part.commit)
		if err != nil {
			return err
		}
		if ok, err := oc.IsAncestor(nc); err != nil || !ok {
			return git.ErrForceNeeded
		}
	}
	req := packp.NewReferenceUpdateRequestFromCapabilities(ar.Capabilities)
	req.Commands = []*packp.Command{{Name: mainRefName, Old: part.old, New: part.commit}}

	pr, pw := io.Pipe()
	req.Packfile = pr
	encoded := make(chan error, 1)
	go func() {
		window := uint(10)
		if c, err := repo.Config(); err == nil {
			window = c.Pack.Window
		}
		enc := packfile.NewEncoder(pw, repo.Storer, !ar.Capabilities.Supports(capability.OFSDelta))
		_, err := enc.Encode(part.objects, window)
		encoded <- pw.CloseWithError(err)
	}()
	rs, err := sess.ReceivePack(ctx, req)
	if err != nil {
		_ = pr.CloseWithError(err)
		<-encoded
		return err
	}
	if err := <-encoded; err != nil {
		return err
	}
	if rs != nil {
		return rs.Error()
	}
	return nil
}
