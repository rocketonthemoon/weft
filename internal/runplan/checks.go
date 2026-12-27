package runplan

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Check is a command that says whether the project is still right, such as its type check or its tests.
type Check struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Dir     string `json:"dir"` // inside the project, with /
	FoundIn string `json:"foundIn,omitempty"`
	Means   string `json:"means,omitempty"` // what the command stands for, such as the script in package.json
	On      bool   `json:"on"`
	Own     bool   `json:"own,omitempty"`   // the person added it
	Agent   bool   `json:"agent,omitempty"` // an agent proposed it
}

// Same says whether two checks run the same, wherever that was found.
func (c Check) Same(o Check) bool {
	return c.Command == o.Command && c.Dir == o.Dir && c.Means == o.Means
}

// ExplainCheck fills in what the command of a check stands for now.
func ExplainCheck(folder string, c *Check) {
	fsys, done := inside(folder)
	defer done()
	d := detector{fsys: fsys}
	c.Means = d.behind(c.Dir, c.Command)
}

// The scripts that say whether a project is right, by what they do. The first that is there counts. What can take
// minutes is only proposed.
var checkScripts = []struct {
	name    string
	on      bool
	scripts []string
}{
	{"Types", true, []string{"typecheck", "type-check", "check-types", "check:types", "types", "tsc"}},
	{"Lint", true, []string{"lint"}},
	{"Check", true, []string{"check"}},
	{"Build", false, []string{"build"}},
	{"Tests", false, []string{"test", "test:unit"}},
}

var (
	noTests   = regexp.MustCompile(`no test specified`)
	forever   = regexp.MustCompile(`(^|\s)(--watch(All)?|-w|--ui)(\s|=true|$)`)
	onlyRefs  = regexp.MustCompile(`"files"\s*:\s*\[\s*\]`)
	mostFound = 20
)

// Checks finds what the project in dir offers to check itself.
func Checks(dir string) []Check {
	fsys, done := inside(dir)
	defer done()
	d := detector{fsys: fsys}
	list, seen := []Check{}, map[string][]string{} // what kind of check there is already, and for which folder
	add := func(c Check) {
		if c.Dir == "." {
			c.Dir = ""
		}
		list = append(list, c)
	}
	d.folders(func(at string) {
		covered := func(kind string) bool { // the package above does it for all below
			return slices.ContainsFunc(seen[kind], func(o string) bool { return o == "." || strings.HasPrefix(at, o+"/") })
		}
		found := func(kind string) { seen[kind] = append(seen[kind], at) }
		var p packageJSON
		if raw := d.read(at, "package.json"); raw != "" && json.Unmarshal([]byte(raw), &p) == nil {
			tool, _ := d.packageTool(at, p.PackageManager)
			from := path.Join(at, "package.json")
			for _, k := range checkScripts {
				if covered(k.name) {
					continue
				}
				for _, s := range k.scripts {
					if text := p.Scripts[s]; text == "" || noTests.MatchString(text) || forever.MatchString(text) {
						continue
					}
					c := Process{Command: tool + " run " + s, Dir: at}
					explain(d.fsys, &c)
					add(Check{Name: k.name, Command: c.Command, Dir: at, FoundIn: from, Means: c.Means, On: k.on})
					found(k.name)
					break
				}
			}
			// Many projects with TypeScript only find a wrong type when they are built.
			if (p.Dependencies["typescript"] != "" || p.DevDependencies["typescript"] != "") && !covered("Types") && !covered("Check") &&
				!slices.Contains(seen["Types"], at) && !slices.Contains(seen["Check"], at) {
				if ts := d.read(at, "tsconfig.json"); ts != "" && !onlyRefs.MatchString(ts) {
					run := "npx --no-install"
					switch tool {
					case "pnpm", "yarn":
						run = tool + " exec"
					case "bun":
						run = "bun x --no-install"
					}
					add(Check{Name: "Types", Command: run + " tsc --noEmit", Dir: at, FoundIn: path.Join(at, "tsconfig.json"), On: true})
					found("Types")
				}
			}
		}
		if d.has(at, "go.mod") {
			from := path.Join(at, "go.mod")
			add(Check{Name: "Go vet", Command: "go vet ./...", Dir: at, FoundIn: from, On: true})
			add(Check{Name: "Go tests", Command: "go test ./...", Dir: at, FoundIn: from})
		}
		if d.isDjango(at) {
			python, _ := d.python(at)
			from := path.Join(at, "manage.py")
			add(Check{Name: "Django check", Command: python + " manage.py check", Dir: at, FoundIn: from, On: true})
			add(Check{Name: "Django tests", Command: python + " manage.py test", Dir: at, FoundIn: from})
		}
	})
	if len(list) > mostFound {
		list = list[:mostFound]
	}
	return NumberChecks(list)
}

// NumberChecks gives each check an id, and names that are used twice their folder.
func NumberChecks(list []Check) []Check {
	count := map[string]int{}
	for _, c := range list {
		count[c.Name]++
	}
	for i := range list {
		c := &list[i]
		if count[c.Name] > 1 && c.Dir != "" {
			c.Name += " of " + path.Base(c.Dir)
		}
		c.ID = "c" + string(rune('1'+i%9))
		if i >= 9 {
			c.ID += string(rune('a' + i/9))
		}
	}
	return list
}
