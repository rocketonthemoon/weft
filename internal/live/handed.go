package live

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/rocketonthemoon/weft/internal/agent"
	"github.com/rocketonthemoon/weft/internal/remote"
	"github.com/rocketonthemoon/weft/internal/safe"
)

// openHanded opens a file that an agent handed over. Only the step says which file it is. It lies in the project, in the
// person's own folder or in the one for temporary files, and is none that holds secrets or settings.
func (s *Server) openHanded(ctx context.Context, ss *session, threadID string, entryID, idx int) (remote.OpenedFile, error) {
	_, list, err := ss.threads.Read(ctx, threadID)
	if err != nil {
		return remote.OpenedFile{}, err
	}
	name := ""
	for _, raw := range list {
		var e agent.Entry
		if json.Unmarshal(raw, &e) == nil && e.ID == entryID && e.Tool != nil && e.Tool.HandsOver() && idx >= 0 && idx < len(e.Tool.Files) {
			name = e.Tool.Files[idx].Path
		}
	}
	if name == "" {
		return remote.OpenedFile{}, os.ErrNotExist
	}
	if !filepath.IsAbs(filepath.FromSlash(name)) {
		return (remoteHost{s}).openProjectFile(name)
	}
	real, err := filepath.EvalSymlinks(filepath.FromSlash(name))
	if err != nil {
		if os.IsNotExist(err) {
			return remote.OpenedFile{}, os.ErrNotExist
		}
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	if remote.IsRiskyPath(filepath.ToSlash(name)) || remote.IsRiskyPath(filepath.ToSlash(real)) {
		return remote.OpenedFile{}, remote.ErrForbiddenPath
	}
	type place struct {
		dir  string
		temp bool
	}
	places := []place{{os.TempDir(), true}, {"/tmp", true}}
	if home, err := allowedHomeDir(); err == nil {
		places = append(places, place{home, false})
	}
	for _, p := range places {
		dir, err := filepath.EvalSymlinks(p.dir)
		if err != nil || !isWithinDir(dir, real) {
			continue
		}
		rel, err := filepath.Rel(dir, real)
		if err != nil || hasDotSegment(rel) {
			continue
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			continue
		}
		f, err := safe.Open(root, rel)
		if err != nil {
			_ = root.Close()
			return remote.OpenedFile{}, err
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = f.Close()
			_ = root.Close()
			return remote.OpenedFile{}, os.ErrNotExist
		}
		return remote.OpenedFile{Name: filepath.Base(real), Size: info.Size(), Reader: rootFileCloser{f: f, root: root}, Temp: p.temp}, nil
	}
	return remote.OpenedFile{}, remote.ErrForbiddenPath
}

func (h remoteHost) HandedFile(ctx context.Context, threadID string, entryID, idx int) (remote.OpenedFile, error) {
	ss, err := h.currentSession()
	if err != nil {
		return remote.OpenedFile{}, err
	}
	return h.s.openHanded(ctx, ss, threadID, entryID, idx)
}

func (s *Server) handedRoute() {
	s.mux.HandleFunc("GET /live/handed", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		q := r.URL.Query()
		entry, errE := strconv.Atoi(q.Get("entry"))
		idx, errI := strconv.Atoi(q.Get("idx"))
		if ss == nil || errE != nil || errI != nil || strconv.FormatInt(ss.project.ID, 10) != q.Get("project") {
			http.NotFound(w, r)
			return
		}
		of, err := s.openHanded(r.Context(), ss, q.Get("thread"), entry, idx)
		if err != nil {
			remote.WriteHandedErr(w, err)
			return
		}
		defer func() { _ = of.Reader.Close() }()
		remote.ServeHanded(w, r, of, false)
	})
}
