package remote

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/rocketonthemoon/weft/internal/store"
)

// FileAbout is what a card says of a file before anybody opens it.
type FileAbout struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type,omitempty"` // of a picture or a film that can be shown
	Temp bool   `json:"temp,omitempty"` // it lies in the computer's folder for temporary files
}

// patient gives a file as much time as it needs, as long as some of it goes through now and then.
type patient struct{ http.ResponseWriter }

func (p patient) Unwrap() http.ResponseWriter { return p.ResponseWriter }
func (p patient) Write(b []byte) (int, error) {
	_ = http.NewResponseController(p.ResponseWriter).SetWriteDeadline(time.Now().Add(2 * time.Minute))
	return p.ResponseWriter.Write(b)
}

// guarded ends what is being sent to a device once its access is taken back, or all remote access is locked.
type guarded struct {
	http.ResponseWriter
	m   *Manager
	dev string
	gen uint64
}

func (m *Manager) guard(w http.ResponseWriter, dev store.RemoteDevice) http.ResponseWriter {
	m.mu.Lock()
	defer m.mu.Unlock()
	return guarded{w, m, dev.ID, m.revokeGen[dev.ID]}
}

func (g guarded) Unwrap() http.ResponseWriter { return g.ResponseWriter }
func (g guarded) Write(b []byte) (int, error) {
	g.m.mu.Lock()
	over := g.m.locked || g.m.revokeGen[g.dev] != g.gen
	g.m.mu.Unlock()
	if over {
		return 0, ErrForbiddenAction
	}
	return g.ResponseWriter.Write(b)
}

// MediaType names a picture or a film by its first bytes, or is "" for what is not shown.
func MediaType(head []byte) string {
	switch {
	case len(head) < 12:
		return ""
	case string(head[:4]) == "GIF8":
		return "image/gif"
	case string(head[4:8]) == "ftyp":
		switch brand := string(head[8:12]); {
		case brand == "qt  ":
			return "video/quicktime"
		case brand == "avif":
			return "image/avif"
		case strings.HasPrefix(brand, "iso"), strings.HasPrefix(brand, "mp4"), strings.HasPrefix(brand, "avc"), strings.HasPrefix(brand, "M4V"), brand == "dash", brand == "MSNV":
			return "video/mp4"
		}
		return ""
	case bytes.HasPrefix(head, []byte{0x1a, 0x45, 0xdf, 0xa3}) && bytes.Contains(head[:min(64, len(head))], []byte("webm")):
		return "video/webm"
	}
	return sniffAllowedImageMIME(head)
}

// ServeFile sends a picture or a film to be shown, or any file to be kept. A film can be entered anywhere.
func ServeFile(w http.ResponseWriter, r *http.Request, of OpenedFile, head []byte, keep bool) {
	kind := MediaType(head)
	if kind == "" && !keep {
		writeErr(w, http.StatusUnsupportedMediaType, "weft can't show this kind of file.")
		return
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Security-Policy", "sandbox")
	if kind == "" {
		kind = "application/octet-stream"
	}
	h.Set("Content-Type", kind)
	if keep {
		h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeContentDispositionName(of.Name, strings.TrimPrefix(path.Ext(of.Name), "."))))
	}
	if f, ok := of.Reader.(io.ReadSeeker); ok {
		http.ServeContent(patient{w}, r, "", time.Time{}, f)
		return
	}
	h.Set("Content-Length", strconv.FormatInt(of.Size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(patient{w}, io.MultiReader(bytes.NewReader(head), of.Reader))
}

// ServeHanded answers for a file that the agent handed over: what it is (about), the picture or film itself, or the file to
// keep (download). With redact, a text goes without its secrets.
func ServeHanded(w http.ResponseWriter, r *http.Request, of OpenedFile, redact bool) {
	head, err := sniffPrefix(of.Reader, 512)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Could not read the file.")
		return
	}
	q := r.URL.Query()
	if q.Get("about") == "1" {
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, http.StatusOK, FileAbout{Name: of.Name, Size: of.Size, Type: MediaType(head), Temp: of.Temp})
		return
	}
	keep := q.Get("download") == "1"
	if keep && redact && MediaType(head) == "" && bytes.IndexByte(head, 0) < 0 {
		if of.Size > DownloadFileMaxBytes {
			writeTooLarge(w, "This text is larger than 100 MB.", of.Size, "")
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "private, no-store")
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeContentDispositionName(of.Name, strings.TrimPrefix(path.Ext(of.Name), "."))))
		w.WriteHeader(http.StatusOK)
		_ = copyHidden(patient{w}, io.MultiReader(bytes.NewReader(head), of.Reader))
		return
	}
	ServeFile(w, r, of, head, keep)
}

// WriteHandedErr says why a file that was handed over can't be had.
func WriteHandedErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrForbiddenPath):
		writeErr(w, http.StatusForbidden, "This file stays on your computer.")
	case errors.Is(err, os.ErrNotExist):
		writeErr(w, http.StatusNotFound, "This file is not there anymore.")
	default:
		writeErr(w, http.StatusBadRequest, "Could not open the file.")
	}
}

func (m *Manager) handleThreadFile(w http.ResponseWriter, r *http.Request) {
	dev, ok := m.authDevice(w, r, ScopeRead, false, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	threadID := strings.TrimSpace(q.Get("threadId"))
	entryID, errE := strconv.Atoi(q.Get("entryId"))
	idx, errI := strconv.Atoi(q.Get("idx"))
	if threadID == "" || errE != nil || entryID < 0 || errI != nil || idx < 0 {
		writeErr(w, http.StatusBadRequest, "Invalid thread file parameters.")
		return
	}
	of, err := m.cfg.Host.HandedFile(r.Context(), threadID, entryID, idx)
	if err != nil {
		WriteHandedErr(w, err)
		return
	}
	defer func() { _ = of.Reader.Close() }()
	m.mu.Lock()
	redact := m.prefs.RedactSecrets
	m.mu.Unlock()
	ServeHanded(m.guard(w, dev), r, of, redact)
}
