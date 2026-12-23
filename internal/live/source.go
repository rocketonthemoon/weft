package live

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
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
	index *source.Index
	files []string
	read  time.Time
	edits []edited
}

// edited is a change that weft wrote, so that it can be taken back.
type edited struct {
	id            int
	file          string
	before, after string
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
}

func inProject[T any](s *Server, path string, fn func(context.Context, *session, T) (any, error)) {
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
		ss.code.mu.Lock()
		defer ss.code.mu.Unlock()
		return fn(r.Context(), ss, in)
	})
}

// source gives the index of the project's code. The list of files is read again after a few seconds.
func (ss *session) source(ctx context.Context) *source.Index {
	c := &ss.code
	if c.index == nil {
		c.index = &source.Index{Dir: ss.project.Folder, Files: func() ([]string, error) { return c.files, nil }}
	}
	if time.Since(c.read) > 3*time.Second {
		c.files, c.read = slices.DeleteFunc(projectFiles(ctx, ss.project.Folder), made), time.Now()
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
	inProject(s, "/live/source", func(ctx context.Context, ss *session, in struct {
		Page  string `json:"page"`
		Nodes []node `json:"nodes"`
		Ask   []int  `json:"ask"`
	}) (any, error) {
		tags, err := ss.source(ctx).Tags()
		if err != nil {
			return nil, err
		}
		out := []place{}
		for _, p := range in.Ask[:min(len(in.Ask), maxAsked)] {
			f := source.Find(tags, in.Page, around(in.Nodes, p))
			l := place{Sure: f.Sure, Also: f.Also}
			if t := f.Tag; t != nil {
				l.File, l.Line, l.Col = t.File, t.Line, t.Col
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
		Want  source.Want `json:"want"`
	}) (any, error) {
		x := ss.source(ctx)
		tags, err := x.Tags()
		if err != nil {
			return nil, err
		}
		f := source.Find(tags, in.Page, around(in.Nodes, len(in.Nodes)-1))
		if f.Sure != source.Exact {
			return no{No: "weft is not sure where this is in the code."}, nil
		}
		e, err := x.Plan(f.Tag, in.Want)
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
		if after != before {
			if err := root.WriteFile(name, []byte(after), 0o644); err != nil {
				return nil, err
			}
		}
		c := &ss.code
		id := 1
		if n := len(c.edits); n > 0 {
			id = c.edits[n-1].id + 1
		}
		c.edits = append(c.edits[max(0, len(c.edits)-199):], edited{id, e.File, before, after})
		line := 1
		for _, r := range before[:e.From] {
			if r == '\n' {
				line++
			}
		}
		return map[string]any{"id": id, "file": e.File, "line": line}, nil
	})

	inProject(s, "/live/edit/undo", func(_ context.Context, ss *session, in struct {
		ID int `json:"id"`
	}) (any, error) {
		for _, e := range ss.code.edits {
			if e.id != in.ID {
				continue
			}
			root, err := os.OpenRoot(ss.project.Folder)
			if err != nil {
				return nil, err
			}
			defer func() { _ = root.Close() }()
			name := filepath.FromSlash(e.file)
			b, err := root.ReadFile(name)
			if err != nil || string(b) != e.after {
				return nil, httpError{http.StatusConflict, e.file + " changed since, so weft left it alone."}
			}
			return map[string]bool{"ok": true}, root.WriteFile(name, []byte(e.before), 0o644)
		}
		return nil, httpError{http.StatusNotFound, "That change is not known any more."}
	})
}
