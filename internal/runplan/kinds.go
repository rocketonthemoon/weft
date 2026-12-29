package runplan

import (
	"encoding/json"
	"path"
	"slices"
	"strings"
)

// frameworks by the package that a project has when it uses one. The first that fits wins, so what is built on
// another comes before it.
var frameworks = [][2]string{{"next", "Next.js"}, {"nuxt", "Nuxt"}, {"astro", "Astro"}, {"@sveltejs/kit", "SvelteKit"},
	{"@remix-run/dev", "Remix"}, {"@react-router/dev", "React Router"}, {"@angular/core", "Angular"}, {"gatsby", "Gatsby"},
	{"@11ty/eleventy", "Eleventy"}, {"svelte", "Svelte"}, {"vue", "Vue"}, {"solid-js", "Solid"}, {"react", "React"},
	{"vite", "Vite"}}

// Kinds says in a few words what the parts of a project are made with, the part with the pages first.
func Kinds(folder string, p Plan) []string {
	fsys, done := inside(folder)
	defer done()
	var pages, rest []string
	d := detector{fsys: fsys}
	for _, x := range p.Processes {
		kind := ""
		switch file := path.Base(x.FoundIn); {
		case x.Static:
			kind = "HTML"
		case file == "manage.py":
			kind = "Django"
		case file == "package.json":
			kind = "Node.js"
			var pkg packageJSON
			_ = json.Unmarshal([]byte(d.read(x.FoundIn)), &pkg)
			for _, f := range frameworks {
				if pkg.Dependencies[f[0]] != "" || pkg.DevDependencies[f[0]] != "" {
					kind = f[1]
					break
				}
			}
		case strings.Contains(file, "compose."):
			kind = "Docker"
		case strings.HasSuffix(file, ".go"), file == "Makefile":
			kind = "Go"
		case file == "pom.xml" || strings.HasPrefix(file, "build.gradle"):
			kind = "Spring Boot"
		}
		if kind == "" || slices.Contains(pages, kind) || slices.Contains(rest, kind) {
			continue
		}
		if x.Pages {
			pages = append(pages, kind)
		} else {
			rest = append(rest, kind)
		}
	}
	return append(pages, rest...)
}
