package live

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"regexp/syntax"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

	re  *regexp.Regexp
	has needle // what every hit holds; no text if that is not known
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
	if tree, err := syntax.Parse(text, syntax.Perl); err == nil {
		q.has = needleOf(tree.Simplify())
	}
	if strings.ContainsAny(q.has.text, "\n\r") {
		q.has = needle{}
	}
	return nil
}

func inWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// each finds the hits in a text, line by line.
func (q *query) each(text []byte, fn func(line int, row []byte, at []int)) {
	line, at := 1, 0 // at begins this line
	next := [2]int{}
	if q.has.text == "" {
		for ; at < len(text); line++ {
			end := len(text)
			if n := bytes.IndexByte(text[at:], '\n'); n >= 0 {
				end = at + n
			}
			q.row(line, bytes.TrimSuffix(text[at:end], []byte("\r")), fn)
			at = end + 1
		}
		return
	}
	for at < len(text) {
		i := q.has.in(text, at, &next)
		if i < 0 {
			return
		}
		line += bytes.Count(text[at:i], []byte("\n"))
		at += bytes.LastIndexByte(text[at:i], '\n') + 1
		end := len(text)
		if n := bytes.IndexByte(text[i:], '\n'); n >= 0 {
			end = i + n
		}
		q.row(line, bytes.TrimSuffix(text[at:end], []byte("\r")), fn)
		at = end + 1
		line++
	}
}

func (q *query) row(line int, row []byte, fn func(line int, row []byte, at []int)) {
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
		fn(line, row, at)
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

// reader reads many files of a project, one after the other. The folder of the last one stays open: files come folder by
// folder, and a root walks through all folders above a file each time.
type reader struct {
	root *os.Root
	dir  string
	in   *os.Root
	buf  []byte
}

func (r *reader) close() {
	if r.in != nil {
		_ = r.in.Close()
	}
	r.in = nil
}

// read gives what is in a file until the next one is read. Links are left out, as in readPlain.
func (r *reader) read(name string) ([]byte, bool) {
	dir, base := path.Split(name)
	in := r.root
	if dir != "" {
		if r.in == nil || r.dir != dir {
			r.close()
			var err error
			if r.in, err = r.root.OpenRoot(filepath.FromSlash(dir)); err != nil {
				r.in = nil
				return nil, false
			}
			r.dir = dir
		}
		in = r.in
	}
	info, err := in.Lstat(base)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxText {
		return nil, false
	}
	f, err := in.Open(base)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	r.buf = slices.Grow(r.buf[:0], int(info.Size())+512)
	for {
		if len(r.buf) == cap(r.buf) {
			r.buf = slices.Grow(r.buf, 64<<10)
		}
		n, err := f.Read(r.buf[len(r.buf):cap(r.buf)])
		r.buf = r.buf[:len(r.buf)+n]
		if err == io.EOF {
			return r.buf, true
		} else if err != nil {
			return nil, false
		}
	}
}

func isText(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) < 0 && utf8.Valid(b) }

// search looks through the project's own files.
func (s *Server) search(ctx context.Context, ss *session, root *os.Root, q query) (any, error) {
	if err := q.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, searchTime)
	defer cancel()
	names, all := listFiles(ctx, ss.project.Folder, s.trusts(ss)) // each time: a file that is new is found too
	found := make([]foundFile, len(names))
	var next atomic.Int64
	var enough atomic.Bool
	var work sync.WaitGroup
	// The first hits are listed. Once all files up to one are read and have more than those, the others change nothing.
	var order sync.Mutex
	done, upTo, sum := make([]bool, len(names)), 0, 0
	read := func(from, to int) {
		order.Lock()
		defer order.Unlock()
		for i := from; i < to; i++ {
			done[i] = true
		}
		for ; upTo < len(names) && done[upTo]; upTo++ {
			sum += found[upTo].Count
		}
		if sum > maxHits {
			enough.Store(true)
		}
	}
	const some = 32 // files that one worker takes at a time: neighbours, mostly of one folder
	for range max(4, min(8, runtime.NumCPU())) {
		work.Go(func() {
			r := reader{root: root}
			defer r.close()
			for i, from, end := 0, 0, 0; ; i++ {
				if i == end {
					read(from, end)
					from = int(next.Add(some)) - some
					i, end = from, min(from+some, len(names))
				}
				if i >= len(names) || enough.Load() || ctx.Err() != nil {
					return
				}
				b, ok := r.read(names[i])
				if !ok || q.has.text != "" && q.has.in(b, 0, &[2]int{}) < 0 || !isText(b) {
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
	work.Wait()
	out := struct {
		Files []foundFile `json:"files"`
		Count int         `json:"count"`
		More  bool        `json:"more"` // than are listed
	}{Files: []foundFile{}, More: ctx.Err() != nil || !all}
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
		var texts [][]byte
		size := 0
		flushed := false
		keep := func(attachData bool) error {
			if len(texts) == 0 {
				return nil
			}
			sums, err := ss.book.KeepAllBytes(texts)
			if err != nil {
				return err
			}
			start := len(list) - len(sums)
			for i, sum := range sums {
				list[start+i].To = sum
				if attachData {
					list[start+i].Data = texts[i]
				}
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
				texts = append(texts, now)
				if size += len(now); size > keepAtOnce {
					flushed = true
					if err := keep(false); err != nil {
						return nil, err
					}
				}
			}
		}
		if err := keep(!flushed); err != nil {
			return nil, err
		}
		if n, ok := disk.Least(s.cfg.State, ss.project.Folder); ok && n < disk.None {
			return nil, httpError{http.StatusConflict, "Only " + disk.Words(n) + " is free on this disk, so weft can't keep the earlier files. Nothing was replaced. Make some room and try again."}
		}
		id, err := ss.book.Do(ctx, "replace", "", list, nil)
		if err != nil {
			return nil, err
		}
		ss.revs.clear()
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
		ss.revs.clear()
		ss.written = 0
		return left, nil
	})
}
