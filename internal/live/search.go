package live

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rocketonthemoon/weft/internal/disk"
	"github.com/rocketonthemoon/weft/internal/history"
)

const (
	maxHits    = 2000 // that are listed
	searchTime = 10 * time.Second
)

type query struct {
	Text  string `json:"text"`
	Case  bool   `json:"case"`
	Word  bool   `json:"word"`
	Regex bool   `json:"regex"`

	re *regexp.Regexp
}

type hit struct {
	Line   int    `json:"line"`
	N      int    `json:"n"` // which hit of its file
	Before string `json:"before"`
	Text   string `json:"text"`
	After  string `json:"after"`
}

type foundFile struct {
	Path  string `json:"path"`
	Rev   string `json:"rev"`
	Count int    `json:"count"`
	Hits  []hit  `json:"hits"`
}

func (q *query) ready() error {
	text := q.Text
	if !q.Regex {
		text = regexp.QuoteMeta(text)
	}
	if !q.Case {
		text = "(?i)" + text
	}
	var err error
	if q.re, err = regexp.Compile(text); err != nil {
		return httpError{http.StatusBadRequest, "That is not a complete regular expression yet."}
	}
	return nil
}

func inWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// each finds the hits in a text, line by line.
func (q *query) each(text []byte, fn func(line int, row []byte, at []int)) {
	for i := 1; len(text) > 0; i++ {
		row, rest, _ := bytes.Cut(text, []byte("\n"))
		text = rest
		row = bytes.TrimSuffix(row, []byte("\r"))
		for _, at := range q.re.FindAllSubmatchIndex(row, -1) {
			if at[0] == at[1] {
				continue
			}
			if q.Word {
				before, _ := utf8.DecodeLastRune(row[:at[0]])
				after, _ := utf8.DecodeRune(row[at[1]:])
				if inWord(before) || inWord(after) {
					continue
				}
			}
			fn(i, row, at)
		}
	}
}

// short cuts a text to n characters, at its start or its end.
func short(b []byte, n int, end bool) string {
	// Long rows are cut before they are read as characters.
	if end {
		b = b[max(0, len(b)-4*n-4):]
	} else {
		b = b[:min(len(b), 4*n+4)]
	}
	r := []rune(strings.ToValidUTF8(string(b), ""))
	if len(r) <= n {
		return string(r)
	}
	if end {
		return "…" + string(r[len(r)-n:])
	}
	return string(r[:n]) + "…"
}

// readPlain reads a file that is text. Links are left out, so that no file is found or written twice.
func readPlain(root *os.Root, name string) ([]byte, bool) {
	info, err := root.Lstat(filepath.FromSlash(name))
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxText {
		return nil, false
	}
	b, err := root.ReadFile(filepath.FromSlash(name))
	return b, err == nil && utf8.Valid(b) && !bytes.Contains(b[:min(len(b), 8000)], []byte{0})
}

// search looks through the project's own files.
func (s *Server) search(ctx context.Context, ss *session, root *os.Root, q query) (any, error) {
	if err := q.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	names := s.projectFiles(ctx, ss)
	found := make([]foundFile, len(names))
	next := make(chan int)
	var work sync.WaitGroup
	for range 4 {
		work.Go(func() {
			for i := range next {
				b, ok := readPlain(root, names[i])
				if !ok {
					continue
				}
				f := foundFile{Path: names[i]}
				q.each(b, func(line int, row []byte, at []int) {
					if f.Count < maxHits {
						f.Hits = append(f.Hits, hit{Line: line, N: f.Count, Before: strings.TrimLeft(short(row[:at[0]], 30, true), " \t"),
							Text: short(row[at[0]:at[1]], 200, false), After: short(row[at[1]:], 160, false)})
					}
					f.Count++
				})
				if f.Count > 0 {
					f.Rev = revOf(b)
					found[i] = f
				}
			}
		})
	}
	for i := range names {
		if ctx.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	work.Wait()
	out := struct {
		Files []foundFile `json:"files"`
		Count int         `json:"count"`
		More  bool        `json:"more"` // than are listed
	}{Files: []foundFile{}, More: ctx.Err() != nil}
	for _, f := range found {
		if f.Count == 0 {
			continue
		}
		if room := maxHits - out.Count; len(f.Hits) > room || room == 0 || f.Count > len(f.Hits) {
			out.More = true
			f.Hits = f.Hits[:max(0, min(len(f.Hits), room))]
			if len(f.Hits) == 0 {
				continue
			}
		}
		out.Count += len(f.Hits)
		out.Files = append(out.Files, f)
	}
	return out, nil
}

var dollar = regexp.MustCompile(`\$(\$|&|[0-9]{1,2})`)

// template turns what editors use ($1, $&, $$) into what Go's regexp expands. Any other $ is itself.
func template(with string) string {
	var b strings.Builder
	from := 0
	for _, at := range dollar.FindAllStringIndex(with, -1) {
		b.WriteString(strings.ReplaceAll(with[from:at[0]], "$", "$$"))
		switch what := with[at[0]+1 : at[1]]; what {
		case "$":
			b.WriteString("$$")
		case "&":
			b.WriteString("${0}")
		default:
			b.WriteString("${" + what + "}")
		}
		from = at[1]
	}
	b.WriteString(strings.ReplaceAll(with[from:], "$", "$$"))
	return b.String()
}

// replace writes another text in place of the hits: all, or only one.
func (q *query) replace(text []byte, with string, only *int) ([]byte, int) {
	var out []byte
	from, n, done := 0, 0, 0
	tpl := []byte(template(with))
	q.each(text, func(_ int, row []byte, at []int) {
		n++
		if only != nil && *only != n-1 {
			return
		}
		start := cap(text) - cap(row) // row is a part of text
		out = append(out, text[from:start+at[0]]...)
		if q.Regex {
			out = q.re.Expand(out, tpl, row, at)
		} else {
			out = append(out, with...)
		}
		from = start + at[1]
		done++
	})
	return append(out, text[from:]...), done
}

// keepAtOnce is how many bytes of new texts are in memory before they go to the disk.
var keepAtOnce = 32 << 20

func (s *Server) searchRoutes() {
	lookInFolder(s, "/live/search", func(ctx context.Context, ss *session, root *os.Root, q query) (any, error) {
		if q.Text == "" {
			return nil, httpError{http.StatusBadRequest, "Type what to look for."}
		}
		// Who types on does not want the answer for before any more.
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		s.mu.Lock()
		if ss.unsearch != nil {
			ss.unsearch()
		}
		ss.unsearch = stop
		s.mu.Unlock()
		return s.search(ctx, ss, root, q)
	})
	inFolder(s, "/live/replace", func(ctx context.Context, ss *session, root *os.Root, in struct {
		Query query  `json:"query"`
		With  string `json:"with"`
		Only  *int   `json:"only"` // one hit, when there is one file
		Files []struct {
			Path string `json:"path"`
			Rev  string `json:"rev"`
		} `json:"files"`
	}) (any, error) {
		if in.Query.Text == "" || len(in.Files) == 0 || in.Only != nil && len(in.Files) != 1 {
			return nil, httpError{http.StatusBadRequest, "There is nothing to replace."}
		}
		if err := in.Query.ready(); err != nil {
			return nil, err
		}
		var list []history.Edit
		// The new texts are kept side by side, as each waits for the disk. Only so much of them is in memory at a time.
		var texts []string
		size := 0
		keep := func() error {
			sums, err := ss.book.KeepAll(texts)
			if err != nil {
				return err
			}
			for i, sum := range sums {
				list[len(list)-len(sums)+i].To = sum
			}
			texts, size = nil, 0
			return nil
		}
		count := 0
		for _, f := range in.Files {
			name, err := within(f.Path)
			if err != nil {
				return nil, err
			}
			b, ok := readPlain(root, name)
			if !ok || revOf(b) != f.Rev {
				return nil, httpError{http.StatusConflict, name + " changed since the search, so nothing was replaced. Look at the results again."}
			}
			now, n := in.Query.replace(b, in.With, in.Only)
			count += n
			if !bytes.Equal(now, b) {
				list = append(list, history.Edit{Path: name, Was: f.Rev})
				texts = append(texts, string(now))
				if size += len(now); size > keepAtOnce {
					if err := keep(); err != nil {
						return nil, err
					}
				}
			}
		}
		if err := keep(); err != nil {
			return nil, err
		}
		if n, ok := disk.Least(s.cfg.State, ss.project.Folder); ok && n < disk.None {
			return nil, httpError{http.StatusConflict, "Only " + disk.Words(n) + " is free on this disk, so weft can't keep the earlier files. Nothing was replaced. Make some room and try again."}
		}
		id, err := ss.book.Do(ctx, "replace", "", list, nil)
		if err != nil {
			return nil, err
		}
		ss.written = id
		return map[string]int{"count": count, "files": len(list)}, nil
	})
	// Takes back what weft last wrote into several files, or into a picture.
	inFolder(s, "/live/unwrite", func(ctx context.Context, ss *session, _ *os.Root, _ struct{}) (any, error) {
		if ss.written == 0 {
			return []string{}, nil
		}
		left, err := ss.book.Undo(ctx, ss.written)
		if err != nil {
			return nil, err
		}
		ss.written = 0
		return left, nil
	})
}
