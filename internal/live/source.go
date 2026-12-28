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
		return strings.HasPrefix(p, ".") || p == "node_modules" || p == "dist" || p == "coverage" || p == "venv"
	})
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
		f := tags.Find(in.Page, around(in.Nodes, len(in.Nodes)-1), in.Codes...)
		if f.Sure != source.Exact {
			return no{No: "weft is not sure where this is in the code."}, nil
		}
		var e source.Edit
		if in.Want.Property == "words" {
			e, err = x.Say(f.Tag, in.Nodes[len(in.Nodes)-1].Text, in.Want.Value)
		} else {
			e, err = x.Plan(f.Tag, in.Want)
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
