package runplan

import (
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Pages lists the routes that the files of a process show, such as /trips/[id]. Frameworks that keep their routes in
// code give none: their pages are found through links.
func Pages(folder string, p Process) []string {
	fsys, done := inside(folder)
	defer done()
	list := pages(fsys, p)
	if p.Static || !inContainers.MatchString(p.Command) {
		return list
	}
	// The command says nothing about what is in the containers, so the project's own files do.
	if found, err := Detect(folder); err == nil {
		for _, f := range found.Processes {
			if f.Pages && !f.Static {
				for _, r := range pages(fsys, f) {
					if !slices.Contains(list, r) {
						list = append(list, r)
					}
				}
			}
		}
	}
	return list
}

var inContainers = regexp.MustCompile(`\b(?:docker|podman)\b`)

func pages(fsys fs.FS, p Process) []string {
	dir := p.Dir
	if dir == "" {
		dir = "."
	}
	set := map[string]bool{}
	if p.Static {
		walk(fsys, dir, func(f string) {
			if strings.HasSuffix(f, ".html") {
				set[strings.TrimSuffix("/"+f, "index.html")] = true
			}
		})
	}
	if strings.HasSuffix(p.FoundIn, "package.json") {
		for _, r := range []struct {
			root string
			file *regexp.Regexp
		}{
			{"app", regexp.MustCompile(`^(?:(.*)/)?page\.(?:[jt]sx?|mdx?)$`)},
			{"src/app", regexp.MustCompile(`^(?:(.*)/)?page\.(?:[jt]sx?|mdx?)$`)},
			{"src/routes", regexp.MustCompile(`^(?:(.*)/)?\+page\.svelte$`)},
			{"pages", regexp.MustCompile(`^(.*)\.(?:[jt]sx?|mdx?|vue)$`)},
			{"src/pages", regexp.MustCompile(`^(.*)\.(?:[jt]sx?|mdx?|astro|html)$`)},
		} {
			walk(fsys, path.Join(dir, r.root), func(f string) {
				if m := r.file.FindStringSubmatch(f); m != nil {
					if route, ok := route(m[1]); ok {
						set[route] = true
					}
				}
			})
		}
	}
	list := make([]string, 0, len(set))
	for r := range set {
		if r = strings.TrimSuffix(r, "/"); r == "" {
			r = "/"
		}
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b string) int {
		if n := strings.Count(strings.TrimSuffix(a, "/"), "/") - strings.Count(strings.TrimSuffix(b, "/"), "/"); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	})
	return slices.Compact(list)
}

func walk(fsys fs.FS, root string, file func(string)) {
	n := 0
	_ = fs.WalkDir(fsys, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if e != nil && e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			if p != root && (strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules") {
				return fs.SkipDir
			}
			return nil
		}
		if n++; n > 20000 {
			return fs.SkipAll
		}
		if root != "." {
			p = strings.TrimPrefix(p, root+"/")
		}
		file(p)
		return nil
	})
}

func route(dir string) (string, bool) {
	var parts []string
	for s := range strings.SplitSeq(dir, "/") {
		switch {
		case s == "" || s == "index" || (strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")): // a group has no address
			continue
		case s == "api" && len(parts) == 0, strings.HasPrefix(s, "_"), strings.HasPrefix(s, "@"), strings.HasPrefix(s, "(."),
			s == "404", s == "500":
			return "", false // not a page of its own
		}
		parts = append(parts, s)
	}
	return "/" + strings.Join(parts, "/"), true
}
