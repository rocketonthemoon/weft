package live

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rocketonthemoon/weft/internal/source"
)

// code is what weft knows of the code of the open project.
type code struct {
	mu    sync.Mutex // one change at a time
	look  sync.Mutex // guards the rest: who wants both, takes mu first
	index *source.Index
	files []string
	read  time.Time
	rest  *time.Timer
}

// What is known of the code of a very large project takes hundreds of megabytes. After a while without a question they are given back.
var codeRests = 5 * time.Minute

const codeWorth = 200_000 // tags; reading fewer again gives nothing worth it

func (c *code) used() {
	if c.rest != nil {
		c.rest.Reset(codeRests)
		return
	}
	c.rest = time.AfterFunc(codeRests, c.forget)
}

func (c *code) forget() {
	c.look.Lock()
	defer c.look.Unlock()
	if c.index != nil && c.index.Rest(codeWorth) {
		debug.FreeOSMemory()
	}
}

const maxAsked = 600

// node is an element of a page. Up is the place in the list of the element around it, or -1.
type node struct {
	source.Element
	Up int `json:"up"`
}

func around(nodes []node, i int) []source.Element {
	var out []source.Element
	for ; i >= 0 && i < len(nodes) && len(out) < 100; i = nodes[i].Up {
		out = append(out, nodes[i].Element)
	}
	return out
}

type place struct {
	Sure  source.Sure `json:"sure"`
	File  string      `json:"file,omitempty"`
	Line  int         `json:"line,omitempty"`
	Col   int         `json:"col,omitempty"`
	Name  string      `json:"name,omitempty"` // the component, if this is the outermost tag of one
	Also  int         `json:"also,omitempty"`
	Class string      `json:"class,omitempty"`
	Words string      `json:"words,omitempty"` // whether weft can change what it says
}

// inProject answers a request about the open project, one at a time.
func inProject[T any](s *Server, path string, fn func(context.Context, *session, T) (any, error)) {
	lookInProject(s, path, func(ctx context.Context, ss *session, in T) (any, error) {
		ss.code.mu.Lock()
		defer ss.code.mu.Unlock()
		return fn(ctx, ss, in)
	})
}

// lookInProject is for requests that only look. They wait for nothing and hold up nothing: a search through a large
// project must not keep the person from opening a file. fn uses nothing that ss.code.mu guards. What tells the window how an
// open file is now is not for it: seen in the middle of a save, the window's own change would look like somebody else's.
func lookInProject[T any](s *Server, path string, fn func(context.Context, *session, T) (any, error)) {
	s.handle("POST "+path, func(r *http.Request) (any, error) {
		var in T
		if err := readJSON(r, &in); err != nil {
			return nil, err
		}
		s.mu.Lock()
		ss := s.session
		s.mu.Unlock()
		if ss == nil || strconv.FormatInt(ss.project.ID, 10) != r.URL.Query().Get("project") {
			return nil, httpError{http.StatusConflict, "Another project is open now."}
		}
		return fn(r.Context(), ss, in)
	})
}

// source gives the index of the project's code. The list of files is read again after a few seconds. c.look is held.
func (s *Server) source(ctx context.Context, ss *session) *source.Index {
	c := &ss.code
	c.used()
	if c.index == nil {
		c.index = &source.Index{Dir: ss.project.Folder, Files: func() ([]string, error) { return c.files, nil }}
	}
	if time.Since(c.read) > 3*time.Second {
		listed := s.listed(ctx, ss, 3*time.Second)
		files := make([]string, 0, len(listed))
		for _, f := range listed {
			if !made(f) {
				files = append(files, f)
			}
		}
		if ctx.Err() == nil || c.files == nil { // given up, it may not be all of them
			c.files, c.read = files, time.Now()
		}
		if ctx.Err() != nil {
			c.read = time.Time{}
		}
	}
	return c.index
}

// made tells files that tools write, in projects that do not tell git to ignore them. They look like the code they come from.
func made(name string) bool {
	parts := strings.Split(name, "/")
	return slices.ContainsFunc(parts[:len(parts)-1], func(p string) bool {
		return strings.HasPrefix(p, ".") || p == "node_modules" || p == "dist" || p == "coverage" || p == "venv" || p == "vendor"
	})
}

// isTokenChar reports whether c is part of an HTML/CSS/JS identifier or class token.
func isTokenChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

// indexToken finds needle in text at token boundaries (so "btn" does not match "play-btn").
func indexToken(text, needle string, wholeToken bool) int {
	if !wholeToken {
		return strings.Index(text, needle)
	}
	for off := 0; off < len(text); {
		i := strings.Index(text[off:], needle)
		if i < 0 {
			return -1
		}
		pos := off + i
		beforeOK := pos == 0 || !isTokenChar(text[pos-1])
		after := pos + len(needle)
		afterOK := after == len(text) || !isTokenChar(text[after])
		if beforeOK && afterOK {
			return pos
		}
		off = pos + 1
	}
	return -1
}

// findInTemplates locates dynamically rendered elements (such as HTML built inside JS template literals)
// by matching their id or distinctive class names in project source files. Returns Likely (never Exact).
func findInTemplates(dir string, files []string, el source.Element) (string, int) {
	type query struct {
		needle     string
		wholeToken bool
	}
	var queries []query
	if id := strings.TrimSpace(el.Attrs["id"]); len(id) >= 2 {
		queries = append(queries,
			query{`id="` + id + `"`, false},
			query{`id='` + id + `'`, false},
			query{`"` + id + `"`, false},
			query{`'` + id + `'`, false},
			query{"#" + id, true},
		)
	}
	classes := make([]string, 0, len(el.Classes))
	for _, cls := range el.Classes {
		if len(cls) >= 3 && !strings.ContainsAny(cls, " :[]/()") {
			classes = append(classes, cls)
		}
	}
	// Prefer more specific classes (hyphenated/underscored, then longer) over generic ones like "box" or "active".
	slices.SortStableFunc(classes, func(a, b string) int {
		aSpec := strings.ContainsAny(a, "-_")
		bSpec := strings.ContainsAny(b, "-_")
		if aSpec != bSpec {
			if aSpec {
				return -1
			}
			return 1
		}
		return len(b) - len(a)
	})
	for _, cls := range classes {
		queries = append(queries, query{cls, true})
	}
	if len(queries) == 0 {
		return "", 0
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", 0
	}
	defer func() { _ = root.Close() }()
	// Prefer markup/script files where elements are created over stylesheets, skipping compiled output and vendored trees.
	rank := func(f string) int {
		parts := strings.Split(f, "/")
		for _, p := range parts[:len(parts)-1] {
			if p == "target" || p == "build" || p == "out" || p == "vendor" {
				return 3
			}
		}
		switch strings.ToLower(filepath.Ext(f)) {
		case ".html", ".htm", ".svelte", ".vue", ".jsx", ".tsx", ".astro", ".jsp", ".ftl", ".gohtml", ".hbs", ".ejs":
			return 0
		case ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts":
			return 1
		case ".css", ".scss":
			return 2
		default:
			return 3
		}
	}
	markup := make([]string, 0, len(files))
	styles := make([]string, 0)
	for _, f := range files {
		switch r := rank(f); r {
		case 0, 1:
			markup = append(markup, f)
		case 2:
			styles = append(styles, f)
		}
	}
	slices.SortStableFunc(markup, func(a, b string) int { return rank(a) - rank(b) })
	cache := make(map[string]string, len(markup)+len(styles))
	readOnce := func(f string) (string, bool) {
		if text, ok := cache[f]; ok {
			return text, text != ""
		}
		info, err := root.Stat(filepath.FromSlash(f))
		if err != nil || !info.Mode().IsRegular() || info.Size() > 512<<10 {
			cache[f] = ""
			return "", false
		}
		b, err := root.ReadFile(filepath.FromSlash(f))
		if err != nil {
			cache[f] = ""
			return "", false
		}
		text := string(b)
		cache[f] = text
		return text, text != ""
	}
	search := func(list []string) (string, int) {
		for _, q := range queries {
			for _, f := range list {
				text, ok := readOnce(f)
				if !ok {
					continue
				}
				idx := indexToken(text, q.needle, q.wholeToken)
				if idx < 0 {
					continue
				}
				return f, 1 + strings.Count(text[:idx], "\n")
			}
		}
		return "", 0
	}
	if f, line := search(markup); f != "" {
		return f, line
	}
	return search(styles)
}

func (s *Server) sourceRoutes() {
	// Where elements of a page come from.
	lookInProject(s, "/live/source", func(ctx context.Context, ss *session, in struct {
		Page  string   `json:"page"`
		Nodes []node   `json:"nodes"`
		Ask   []int    `json:"ask"`
		Codes []string `json:"codes"`
	}) (any, error) {
		ss.code.look.Lock()
		defer ss.code.look.Unlock()
		tags, err := s.source(ctx, ss).Set()
		if err != nil {
			return nil, err
		}
		out := []place{}
		for i := range in.Nodes {
			in.Nodes[i].Remember()
		}
		for _, p := range in.Ask[:min(len(in.Ask), maxAsked)] {
			f := tags.Find(in.Page, around(in.Nodes, p), in.Codes...)
			l := place{Sure: f.Sure, Also: f.Also}
			if t := f.Tag; t != nil {
				l.File, l.Line, l.Col, l.Words = t.File, t.Line, t.Col, t.Words()
				if t.Up == nil {
					l.Name = t.Owner
				}
				if a := t.Class(); a != nil && a.Fixed {
					l.Class = a.Value
				}
			} else if p >= 0 && p < len(in.Nodes) {
				if file, line := findInTemplates(ss.project.Folder, ss.code.files, in.Nodes[p].Element); file != "" {
					l.Sure, l.File, l.Line = source.Likely, file, line
				}
			}
			out = append(out, l)
		}
		return out, nil
	})

	type no struct {
		No     string `json:"no"`
		Others int    `json:"others,omitempty"`
	}
	inProject(s, "/live/edit", func(ctx context.Context, ss *session, in struct {
		Page  string      `json:"page"`
		Nodes []node      `json:"nodes"` // the element is the last one
		Codes []string    `json:"codes"`
		Want  source.Want `json:"want"`
	}) (any, error) {
		ss.code.look.Lock()
		defer ss.code.look.Unlock()
		x := s.source(ctx, ss)
		tags, err := x.Set()
		if err != nil {
			return nil, err
		}
		if len(in.Nodes) == 0 {
			return no{No: "weft is not sure where this is in the code."}, nil
		}
		f := tags.Find(in.Page, around(in.Nodes, len(in.Nodes)-1), in.Codes...)
		if f.Sure == source.Unknown { // an element that the page made, as in /live/source
			if file, _ := findInTemplates(ss.project.Folder, ss.code.files, in.Nodes[len(in.Nodes)-1].Element); file != "" {
				f.Sure = source.Likely
			}
		}
		var e source.Edit
		switch {
		case f.Sure == source.Exact && in.Want.Property == "words":
			e, err = x.Say(f.Tag, in.Nodes[len(in.Nodes)-1].Text, in.Want.Value)
		case f.Sure == source.Exact:
			e, err = x.Plan(f.Tag, in.Want)
		case f.Sure == source.Likely && in.Want.Property != "words" && !in.Want.Inline && in.Want.Selector != "":
			e, err = x.Rule(f.Tag, in.Want) // only a rule of a style sheet, found by its selector, is safe to change
		default:
			return no{No: "weft is not sure where this is in the code."}, nil
		}
		if n, ok := err.(source.No); ok {
			return no{No: n.Why, Others: n.Others}, nil
		} else if err != nil {
			return nil, err
		}
		root, err := os.OpenRoot(ss.project.Folder) // links that lead outside are refused
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		name := filepath.FromSlash(e.File)
		b, err := root.ReadFile(name)
		if err != nil {
			return nil, err
		}
		before := string(b)
		if e.To > len(before) {
			return no{No: "The file is being changed right now. Try again."}, nil
		}
		after := before[:e.From] + e.Text + before[e.To:]
		id, _, err := ss.book.Text(ctx, "design", "", filepath.ToSlash(e.File), revOf(b), []byte(after))
		if err != nil {
			return nil, err
		}
		line := 1
		for _, r := range before[:e.From] {
			if r == '\n' {
				line++
			}
		}
		return map[string]any{"id": id, "file": e.File, "line": line}, nil
	})

	// Takes a change back. The answer is the change that this made, which can be taken back in the same way.
	inProject(s, "/live/edit/undo", func(ctx context.Context, ss *session, in struct {
		ID int64 `json:"id"`
	}) (any, error) {
		if in.ID == 0 { // it was so already
			return map[string]int64{"id": 0}, nil
		}
		back, left, err := ss.book.Turn(ctx, in.ID)
		if err != nil {
			return nil, err
		}
		if len(left) > 0 {
			return nil, httpError{http.StatusConflict, left[0] + " changed since then, so weft can't take this back. Earlier versions are in its History."}
		}
		return map[string]int64{"id": back}, nil
	})
}
