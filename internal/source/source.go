// Package source finds the place in a project's code that made an element of a page.
//
// It reads the tags out of the project's templates and compares them with what the page shows. That needs nothing
// from the framework, so it works for a Django template as for a React component.
package source

import (
	"html"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Attr is an attribute as it stands in the code.
type Attr struct {
	Name  string
	Value string // the text between the quotes, or the expression
	Fixed bool   // the value is all text: the page shows exactly this
	From  int    // of Value in the file
	To    int
}

// Run is a piece of text in the code, without its quotes.
type Run struct {
	From  int
	To    int
	Quote byte // 0 in markup
}

// Tag is an opening tag in the code.
type Tag struct {
	File  string
	Line  int
	Col   int
	From  int // of "<"
	To    int // after ">"
	Name  string
	Attrs []Attr
	Rest  bool // it may get attributes that are not written here: {...props}
	Up    *Tag // the tag around it in the same file
	Kids  []*Tag
	Nth   int // how many tags of the same name stand before it in Up
	Texts []string
	Runs  []Run  // where the Texts stand
	Says  bool   // it also shows text that is worked out
	Vary  bool   // conditions or loops decide which tags are in it
	Owner string // the function that it is in, if that can be a component

	ready atomic.Bool
	once  sync.Once
	seen  look
}

// Attr gives an attribute by its name.
func (t *Tag) Attr(name string) *Attr {
	for i := range t.Attrs {
		if t.Attrs[i].Name == name {
			return &t.Attrs[i]
		}
	}
	return nil
}

// Class is the class attribute, however the language spells it.
func (t *Tag) Class() *Attr {
	if a := t.Attr("class"); a != nil {
		return a
	}
	return t.Attr("className")
}

// component tells tags that stand for something else than an element: <Link>, <motion.div>, <my:thing>.
func (t *Tag) component() bool {
	return t.Name == "" || t.Name[0] >= 'A' && t.Name[0] <= 'Z' || strings.ContainsAny(t.Name, ".:")
}

var kinds = map[string]string{
	".jsx": "jsx", ".tsx": "jsx", ".js": "jsx", ".mjs": "jsx",
	".html": "html", ".htm": "html", ".vue": "html", ".svelte": "html", ".astro": "html", ".erb": "html", ".ejs": "html",
	".hbs": "html", ".handlebars": "html", ".njk": "html", ".jinja": "html", ".jinja2": "html", ".j2": "html", ".twig": "html",
	".liquid": "html", ".php": "html", ".cshtml": "html", ".razor": "html", ".gohtml": "html", ".tmpl": "html", ".heex": "html",
	".eex": "html", ".mustache": "html", ".mdx": "html",
}

const tooLarge = 1 << 20

// Index holds the tags of a project. It reads a file again only when that changed.
type Index struct {
	Dir   string
	Files func() ([]string, error) // the project's own files, with / between folders

	mu    sync.Mutex
	files map[string]*file
	set   *Set // of all of them, as long as none changes
}

type file struct {
	size int64
	time time.Time
	tags []*Tag
}

// Rest gives the memory back, and reports whether that was worth it. Everything is read again when it is needed.
func (x *Index) Rest(least int) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.set == nil || len(x.set.tags) < least {
		return false
	}
	x.files, x.set = nil, nil
	return true
}

// Tags gives every tag of the project.
func (x *Index) Tags() ([]*Tag, error) {
	s, err := x.Set()
	if err != nil {
		return nil, err
	}
	return s.tags, nil
}

// Set gives every tag of the project, sorted.
func (x *Index) Set() (*Set, error) {
	names, err := x.Files()
	if err != nil {
		return nil, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	list := make([]*file, len(names))
	var next atomic.Int64
	var changed atomic.Bool
	var all sync.WaitGroup
	for range max(1, min(8, runtime.NumCPU(), len(names)/50)) {
		all.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(names) {
					return
				}
				name := names[i]
				if kindOf(name) == "" || strings.HasSuffix(name, ".min.js") {
					continue
				}
				full := filepath.Join(x.Dir, filepath.FromSlash(name))
				info, err := os.Lstat(full)
				if err != nil || !info.Mode().IsRegular() || info.Size() > tooLarge {
					continue
				}
				f := x.files[name]
				if f == nil || f.size != info.Size() || !f.time.Equal(info.ModTime()) {
					text, err := os.ReadFile(full)
					if err != nil {
						continue
					}
					f = &file{size: info.Size(), time: info.ModTime(), tags: Scan(name, string(text))}
					changed.Store(true)
				}
				list[i] = f
			}
		})
	}
	all.Wait()
	now := make(map[string]*file, len(list))
	n := 0
	for i, f := range list {
		if f != nil {
			now[names[i]] = f
			n += len(f.tags)
		}
	}
	if x.set != nil && !changed.Load() && len(now) == len(x.files) { // none is new, and none went
		return x.set, nil
	}
	tags := make([]*Tag, 0, n)
	for _, f := range list {
		if f != nil {
			tags = append(tags, f.tags...)
		}
	}
	x.files, x.set = now, Sorted(tags)
	return x.set, nil
}

// Scan reads the tags of one file. The name tells the language.
func Scan(name, text string) []*Tag {
	s := &scanner{file: name, text: text, left: 100_000 + 40*len(text)}
	switch kinds[strings.ToLower(filepath.Ext(name))] {
	case "jsx":
		s.code(false)
	case "html":
		s.vue = strings.HasSuffix(name, ".vue")
		s.braces = strings.HasSuffix(name, ".svelte") || strings.HasSuffix(name, ".astro") || strings.HasSuffix(name, ".mdx")
		s.markup()
	}
	if s.left < 0 {
		return nil
	}
	line, start, at := 1, 0, 0
	for _, t := range s.tags {
		for ; at < t.From; at++ {
			if text[at] == '\n' {
				line++
				start = at + 1
			}
		}
		t.Line, t.Col = line, t.From-start+1
	}
	count(s.tags)
	return s.tags
}

// count finds the place of each tag among its neighbours.
func count(tags []*Tag) {
	type place struct {
		up   *Tag
		name string
	}
	seen := map[place]int{}
	for _, t := range tags {
		p := place{t.Up, t.Name}
		t.Nth = seen[p]
		seen[p]++
		if t.Up != nil {
			t.Up.Kids = append(t.Up.Kids, t)
		}
	}
}

func clean(s string) string { return strings.Join(strings.Fields(html.UnescapeString(s)), " ") }

func hasLetter(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0
}
