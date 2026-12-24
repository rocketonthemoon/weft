package live

import (
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/rocketonthemoon/weft/internal/pdfutil"
	"github.com/rocketonthemoon/weft/internal/videoutil"
)

const maxExport = 1 << 30 // what the window sends to be put together into one file

// The window takes the pictures and prints the pages; here they become one file.
func (s *Server) exportRoutes() {
	s.mux.HandleFunc("POST /live/export/pdf", exported("application/pdf", joinPDF))
	s.mux.HandleFunc("POST /live/export/webm", exported("video/webm", joinWebM))
}

func exported(kind string, fn func(r *http.Request, parts [][]byte) ([]byte, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		parts, err := readParts(r.Body)
		var out []byte
		if err == nil {
			out, err = fn(r, parts)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", kind)
		_, _ = w.Write(out)
	}
}

// readParts reads parts that each follow their length in four bytes.
func readParts(r io.Reader) ([][]byte, error) {
	body, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for len(body) > 0 {
		if len(body) < 4 || uint64(binary.BigEndian.Uint32(body)) > uint64(len(body)-4) {
			return nil, errors.New("the parts are cut off")
		}
		n := binary.BigEndian.Uint32(body)
		out = append(out, body[4:4+n])
		body = body[4+n:]
	}
	if len(out) == 0 {
		return nil, errors.New("there is nothing to export")
	}
	return out, nil
}

// joinPDF joins printed pages. Each part starts with the width and height it should have, in points.
func joinPDF(_ *http.Request, parts [][]byte) ([]byte, error) {
	pdfs := make([][]byte, len(parts))
	sizes := make([]pdfutil.Size, len(parts))
	for i, p := range parts {
		if len(p) < 8 {
			return nil, errors.New("a page is cut off")
		}
		sizes[i] = pdfutil.Size{Width: float64(binary.BigEndian.Uint32(p)) / 100, Height: float64(binary.BigEndian.Uint32(p[4:])) / 100}
		pdfs[i] = p[8:]
	}
	out := pdfs[0]
	if len(pdfs) > 1 {
		var err error
		if out, err = pdfutil.Merge(pdfs); err != nil {
			return nil, err
		}
	}
	return pdfutil.FitPages(out, sizes), nil
}

// joinWebM puts encoded frames into a film. Each part starts with 1 for a whole frame, and the time in microseconds.
func joinWebM(r *http.Request, parts [][]byte) ([]byte, error) {
	number := func(name string) int {
		n, _ := strconv.Atoi(r.URL.Query().Get(name))
		return n
	}
	chunks := make([]videoutil.Chunk, len(parts))
	for i, p := range parts {
		if len(p) < 9 {
			return nil, errors.New("a frame is cut off")
		}
		chunks[i] = videoutil.Chunk{Keyframe: p[0] == 1, TimestampUs: int64(binary.BigEndian.Uint64(p[1:])), Data: p[9:]} //nolint:gosec // microseconds of a short film
	}
	return videoutil.MuxWebM(videoutil.WebMConfig{Width: number("width"), Height: number("height"), FPS: number("fps"), Codec: videoutil.VideoCodec(r.URL.Query().Get("codec"))}, chunks)
}
