package live

import (
	"context"
	"io"
	"net/http"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
)

// maxCompared is how much of a version is compared line by line.
const maxCompared = 2 << 20

// historyRoutes are about what weft and agents did to files, and how to take it back.
func (s *Server) historyRoutes() {
	type at struct {
		Path string `json:"path"`
		Sum  string `json:"sum"`
	}
	type one struct {
		ID     int64 `json:"id"`
		Finish bool  `json:"finish"`
	}
	lookInProject(s, "/live/history", func(ctx context.Context, ss *session, in at) (any, error) {
		name, err := s.historyPath(ss, in.Path)
		if err != nil {
			return nil, err
		}
		return ss.book.Versions(ctx, name)
	})
	// What is different between two versions. "" is no file.
	lookInProject(s, "/live/history/change", func(_ context.Context, ss *session, in struct {
		Path string `json:"path"`
		From string `json:"from"`
		To   string `json:"to"`
	}) (any, error) {
		type change struct {
			Plus   int          `json:"plus"`
			Minus  int          `json:"minus"`
			Binary bool         `json:"binary,omitempty"`
			Hunks  []agent.Hunk `json:"hunks"`
		}
		a, okA, err := version(ss.book, in.From)
		if err != nil {
			return nil, err
		}
		b, okB, err := version(ss.book, in.To)
		if err != nil {
			return nil, err
		}
		if !okA || !okB {
			return change{Binary: true, Hunks: []agent.Hunk{}}, nil
		}
		d := agent.Compare(in.Path, a, b)
		return change{Plus: d.Plus, Minus: d.Minus, Hunks: append([]agent.Hunk{}, d.Hunks...)}, nil
	})
	inProject(s, "/live/history/bring", func(ctx context.Context, ss *session, in at) (any, error) {
		name, err := s.historyPath(ss, in.Path)
		if err != nil {
			return nil, err
		}
		list, err := ss.book.Versions(ctx, name)
		if err != nil {
			return nil, err
		}
		// Only a file that weft wrote before, and only what was in it.
		if in.Sum == "" || !slices.ContainsFunc(list, func(v history.Version) bool { return v.Sum == in.Sum }) {
			return nil, history.ErrGone
		}
		return struct{}{}, ss.book.Bring(ctx, name, in.Sum)
	})
	// What was typed into a file that the person closed without saving.
	inProject(s, "/live/history/draft", func(ctx context.Context, ss *session, in struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}) (any, error) {
		name, err := within(in.Path)
		if err != nil {
			return nil, err
		}
		return struct{}{}, ss.book.Note(ctx, "draft", name, []byte(in.Text))
	})
	inProject(s, "/live/history/undo", func(ctx context.Context, ss *session, in one) (any, error) {
		left, err := ss.book.Undo(ctx, in.ID)
		return map[string][]string{"left": left}, err
	})
	lookInProject(s, "/live/history/gone", func(ctx context.Context, ss *session, _ struct{}) (any, error) {
		list, err := ss.book.Gone(ctx)
		out := []at{}
		for _, f := range list {
			out = append(out, at{f.Path, f.Before})
		}
		return out, err
	})
	inProject(s, "/live/history/cut", func(ctx context.Context, ss *session, _ struct{}) (any, error) { return ss.book.CutOff(ctx) })
	inProject(s, "/live/history/settle", func(ctx context.Context, ss *session, in one) (any, error) {
		return struct{}{}, ss.book.Settle(ctx, in.ID, in.Finish)
	})
	lookInProject(s, "/live/history/size", func(_ context.Context, ss *session, _ struct{}) (any, error) {
		return map[string]int64{"size": ss.book.Size()}, nil
	})
	// Of each file, so many versions stay. The window asks for this when a project opens, as it knows the person's settings.
	inProject(s, "/live/history/trim", func(ctx context.Context, ss *session, in struct {
		Most int `json:"most"`
	}) (any, error) {
		if in.Most < 1 {
			return nil, httpError{http.StatusBadRequest, "At least one version of each file has to stay."}
		}
		return struct{}{}, ss.book.Trim(ctx, in.Most)
	})
	inProject(s, "/live/history/forget", func(ctx context.Context, ss *session, in struct {
		Path string `json:"path"`
	}) (any, error) {
		norm := strings.ReplaceAll(in.Path, "\\", "/")
		if in.Path == "" || strings.HasPrefix(norm, "/") || filepath.IsAbs(in.Path) {
			return nil, httpError{http.StatusBadRequest, "weft can't open that."}
		}
		rest := norm
		for strings.HasPrefix(rest, "../") {
			rest = rest[3:]
		}
		if slices.Contains(strings.Split(rest, "/"), "..") {
			return nil, httpError{http.StatusBadRequest, "weft can't open that."}
		}
		name, err := s.historyPath(ss, in.Path)
		if err != nil {
			return nil, err
		}
		ok, err := ss.book.Forget(ctx, name)
		if err != nil {
			return nil, err
		}
		n := 0
		if ok {
			n = 1
		}
		return map[string]int{"removed": n}, nil
	})
	inProject(s, "/live/history/empty-trash", func(ctx context.Context, ss *session, _ struct{}) (any, error) {
		n, err := ss.book.EmptyTrash(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]int{"removed": n}, nil
	})
	inProject(s, "/live/history/clear", func(ctx context.Context, ss *session, _ struct{}) (any, error) {
		ss.written = 0
		return struct{}{}, ss.book.Clear(ctx)
	})
}

// version reads one as text. ok is false if it is not text, or too long.
func version(b *history.Book, sum string) (text string, ok bool, err error) {
	if sum == "" {
		return "", true, nil
	}
	r, err := b.Read(sum)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = r.Close() }()
	t, err := io.ReadAll(io.LimitReader(r, maxCompared+1))
	return string(t), len(t) <= maxCompared && !strings.Contains(string(t), "\x00"), err
}

// historyPath validates a path for /live/history and /live/history/bring.
// Leading "../" segments are allowed only up to the open git repository root
// so monorepo subprojects can still inspect and restore repo-root history.
func (s *Server) historyPath(ss *session, raw string) (string, error) {
	norm := strings.ReplaceAll(raw, "\\", "/")
	if !strings.HasPrefix(norm, "../") {
		return within(raw)
	}
	s.mu.Lock()
	depth := strings.Count(ss.git.repo.Prefix, "/")
	s.mu.Unlock()
	p, n := norm, 0
	for strings.HasPrefix(p, "../") {
		p, n = p[3:], n+1
	}
	clean := path.Clean(p)
	if n == 0 || n > depth || p == "" || !filepath.IsLocal(filepath.FromSlash(p)) || !filepath.IsLocal(filepath.FromSlash(clean)) || safe.InGit(p) || safe.InGit(clean) {
		return "", httpError{http.StatusBadRequest, "weft can't open that."}
	}
	return strings.Repeat("../", n) + clean, nil
}
