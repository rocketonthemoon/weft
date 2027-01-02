package live

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/rocketonthemoon/weft/internal/history"
	"github.com/rocketonthemoon/weft/internal/safe"
)

const (
	maxImage  = 50 << 20
	maxImages = 3000
)

// The kinds of pictures that browsers show.
var pictures = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".svg": "image/svg+xml", ".ico": "image/x-icon", ".bmp": "image/bmp",
}

// What else a design can show. weft gives these out as they are, and neither lists nor adds them.
var films = map[string]string{
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".woff2": "font/woff2", ".woff": "font/woff", ".ttf": "font/ttf", ".otf": "font/otf",
}

func pictureKind(name string) string { return pictures[strings.ToLower(path.Ext(name))] }

// looksLike tells whether the content is of the kind that the name says, so that no page gets a broken picture.
func looksLike(kind string, b []byte) bool {
	starts := func(p string) bool { return bytes.HasPrefix(b, []byte(p)) }
	switch kind {
	case "image/png":
		return starts("\x89PNG\r\n\x1a\n")
	case "image/jpeg":
		return starts("\xff\xd8\xff")
	case "image/gif":
		return starts("GIF8")
	case "image/webp":
		return starts("RIFF") && len(b) > 12 && string(b[8:12]) == "WEBP"
	case "image/avif":
		return len(b) > 12 && string(b[4:8]) == "ftyp"
	case "image/svg+xml":
		return bytes.Contains(b[:min(len(b), 64<<10)], []byte("<svg"))
	case "image/x-icon":
		return starts("\x00\x00\x01\x00")
	case "image/bmp":
		return starts("BM")
	}
	return false
}

func (s *Server) imageRoutes() {
	lookInFolder(s, "/live/designs", func(ctx context.Context, ss *session, root *os.Root, _ struct{}) (any, error) {
		out := []string{}
		for _, name := range s.projectFiles(ctx, ss) {
			if !strings.EqualFold(path.Ext(name), ".weft") || len(out) >= maxImages {
				continue
			}
			if info, err := root.Stat(filepath.FromSlash(name)); err == nil && info.Mode().IsRegular() {
				out = append(out, name)
			}
		}
		return out, nil
	})
	lookInFolder(s, "/live/images", func(ctx context.Context, ss *session, root *os.Root, _ struct{}) (any, error) {
		type picture struct {
			Path string `json:"path"`
			Size int64  `json:"size"`
			Rev  string `json:"rev"` // changes when the file does
		}
		out := []picture{}
		for _, name := range s.projectFiles(ctx, ss) {
			if pictureKind(name) == "" || len(out) >= maxImages {
				continue
			}
			if info, err := root.Stat(filepath.FromSlash(name)); err == nil && info.Mode().IsRegular() {
				out = append(out, picture{name, info.Size(), strconv.FormatInt(info.ModTime().UnixNano(), 36) + "-" + strconv.FormatInt(info.Size(), 36)})
			}
		}
		return out, nil
	})
	s.mux.HandleFunc("GET /live/image", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		name, err := within(r.URL.Query().Get("path"))
		kind := pictureKind(name)
		if kind == "" {
			kind = films[strings.ToLower(path.Ext(name))]
		}
		if err != nil || kind == "" || ss == nil || strconv.FormatInt(ss.project.ID, 10) != r.URL.Query().Get("project") {
			http.NotFound(w, r)
			return
		}
		root, err := os.OpenRoot(ss.project.Folder)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = root.Close() }()
		f, err := safe.Open(root, filepath.FromSlash(name))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		// An SVG can hold scripts. It comes from weft's own address, so it must never run as a page.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; sandbox")
		w.Header().Set("Content-Type", kind)
		http.ServeContent(w, r, "", info.ModTime(), f) // a film can be entered anywhere
	})
	// Puts a picture into the project. The body is the file. With "over", it takes the place of the one that is there.
	s.handle("POST /live/image", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		name, err := within(q.Get("path"))
		if err != nil {
			return nil, err
		}
		kind := pictureKind(name)
		if t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "" || t != "application/octet-stream" {
			return nil, httpError{http.StatusBadRequest, "weft can add PNG, JPEG, GIF, WebP, AVIF, SVG, ICO and BMP files."}
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, httpError{http.StatusRequestEntityTooLarge, path.Base(name) + " is larger than 50 MB."}
		}
		if !looksLike(kind, b) {
			return nil, httpError{http.StatusConflict, "The new picture has to be " + strings.ToUpper(strings.TrimPrefix(path.Ext(name), ".")) + " too, because the pages ask for " + path.Base(name) + "."}
		}
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		if ss == nil || strconv.FormatInt(ss.project.ID, 10) != q.Get("project") {
			return nil, httpError{http.StatusConflict, "Another project is open now."}
		}
		ss.code.mu.Lock()
		defer ss.code.mu.Unlock()
		root, err := os.OpenRoot(ss.project.Folder)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		if q.Get("over") == "" {
			ext := path.Ext(name)
			for n, stem := 2, strings.TrimSuffix(name, ext); ; n++ {
				if _, err := root.Lstat(filepath.FromSlash(name)); err != nil {
					break
				}
				name = stem + "-" + strconv.Itoa(n) + ext
			}
		}
		if ss.written, _, err = ss.book.Text(r.Context(), "picture", "", name, history.Any, b); err != nil {
			return nil, err
		}
		return map[string]string{"path": name}, nil
	})
}
