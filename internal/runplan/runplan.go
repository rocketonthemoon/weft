// Package runplan works out how to run a project by reading its files. It never runs anything.
package runplan

import (
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Process is one command of a project.
type Process struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Dir     string `json:"dir"`             // inside the project, with /
	Setup   string `json:"setup,omitempty"` // runs first, because something is not installed yet
	FoundIn string `json:"foundIn,omitempty"`
	Means   string `json:"means,omitempty"`  // what the command stands for, such as the script in package.json
	Pages   bool   `json:"pages"`            // its address goes on the canvas
	Static  bool   `json:"static,omitempty"` // no command: weft serves the folder itself
}

// Plan is everything that has to run.
type Plan struct {
	Processes []Process         `json:"processes"`
	Scripts   map[string]string `json:"scripts,omitempty"` // SHA-256 hashes of lifecycle scripts in package.json
}

// Covers reports whether a person who approved p also approved now: the same commands that mean the same,
// with the same pinned lifecycle script hashes. A setup that is no longer needed changes nothing; a new one does.
// An old approval without recorded script hashes re-prompts once when now has lifecycle scripts.
func (p Plan) Covers(now Plan) bool {
	if !slices.EqualFunc(p.Processes, now.Processes, func(a, b Process) bool {
		if b.Setup == "" {
			a.Setup = ""
		}
		return a == b
	}) {
		return false
	}
	return maps.Equal(p.Scripts, now.Scripts)
}

// Explain fills in what a command stands for now, such as the script that a package manager would run.
func Explain(folder string, p *Process) {
	fsys, done := inside(folder)
	defer done()
	explain(fsys, p)
}

func explain(fsys fs.FS, p *Process) {
	d := detector{fsys: fsys}
	p.Means = SanitizeDisplay(d.behind(p.Dir, p.Command))
}

const maxDepth = 3

var skip = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true, "target": true,
	"venv": true, "env": true, "__pycache__": true, "test": true, "tests": true, "testdata": true, "fixtures": true,
	"examples": true, "docs": true, "public": true, "static": true, "templates": true, "coverage": true}

// Detect reads the project in dir.
func Detect(dir string) (Plan, error) {
	if _, err := os.ReadDir(dir); err != nil {
		return Plan{}, err
	}
	fsys, done := inside(dir)
	defer done()
	d := detector{fsys: fsys}
	d.folders(d.folder)
	for _, name := range []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"} { // the order that Docker has
		if !d.has(name) {
			continue
		}
		// Next to other ways to start it, such a file is often only the database, or how the app runs on a server.
		if len(d.found) == 0 || d.develops(d.read(name)) {
			d.found = []Process{{Name: "Containers", Command: "docker compose up", FoundIn: name, Pages: true}}
		}
		break
	}
	plan := d.plan()
	plan.Scripts = scriptHashes(d.fsys, plan)
	return plan, nil
}

// folders calls fn for each folder that can hold a part of the project.
func (d *detector) folders(fn func(dir string)) {
	_ = fs.WalkDir(d.fsys, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if e != nil && e.IsDir() {
				return fs.SkipDir
			}
			return nil // unreadable: the rest still counts
		}
		if !e.IsDir() {
			return nil
		}
		if p != "." && (strings.HasPrefix(e.Name(), ".") || skip[e.Name()] || strings.Count(p, "/") >= maxDepth) {
			return fs.SkipDir
		}
		fn(p)
		return nil
	})
}

var mounts = regexp.MustCompile(`(?:-\s*|\[\s*|,\s*|source:\s*)["']?(\.{1,2}(?:/[^:"'\s,\]]*)?)["']?(?::|\s*(?:\n|$))`)

// develops tells whether containers get the code itself, so that a change shows while they run.
func (d *detector) develops(compose string) bool {
	for _, m := range mounts.FindAllStringSubmatch(compose, -1) {
		at := path.Clean(m[1])
		if !fs.ValidPath(at) {
			continue
		}
		if i, err := fs.Stat(d.fsys, at); err != nil || !i.IsDir() {
			continue
		}
		if slices.ContainsFunc(d.found, func(p Process) bool {
			dir := path.Clean(p.Dir)
			return at == dir || at == "." || slices.Contains([]string{"src", "app", "pages"}, path.Base(at)) && path.Dir(at) == dir
		}) {
			return true
		}
	}
	return false
}

// inside is the project's folder. A link that leads out of it, such as to a device or another computer, is refused.
func inside(dir string) (fsys fs.FS, done func()) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nothing{}, func() {}
	}
	return root.FS(), func() { _ = root.Close() }
}

type nothing struct{}

func (nothing) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

type detector struct {
	fsys    fs.FS
	found   []Process
	jsRoots []string // folders whose package.json already runs the packages below
}

func (d *detector) read(p ...string) string {
	name := path.Join(p...)
	if i, err := fs.Stat(d.fsys, name); err != nil || !i.Mode().IsRegular() || i.Size() > 1<<20 {
		return ""
	}
	f, err := d.fsys.Open(name)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return string(b)
}

func (d *detector) has(p ...string) bool {
	_, err := fs.Stat(d.fsys, path.Join(p...))
	return err == nil
}

func (d *detector) add(p Process) {
	if p.Dir == "." {
		p.Dir = ""
	}
	d.found = append(d.found, p)
}

func (d *detector) folder(dir string) {
	n := len(d.found)
	d.node(dir)
	d.django(dir)
	d.golang(dir)
	d.java(dir)
	if len(d.found) == n && d.asItIs(dir) && d.has(dir, "index.html") && !d.inside(dir) {
		d.add(Process{Name: "Site", Dir: dir, FoundIn: path.Join(dir, "index.html"), Pages: true, Static: true})
	}
}

// asItIs: a browser can show the index.html without a tool that builds it. A package.json can be there for a linter alone.
func (d *detector) asItIs(dir string) bool {
	if !d.has(dir, "package.json") {
		return true
	}
	var pkg packageJSON
	if json.Unmarshal([]byte(d.read(dir, "package.json")), &pkg) != nil {
		return false
	}
	for name := range pkg.Scripts {
		if name = strings.ToLower(name); strings.Contains(name, "build") || strings.Contains(name, "start") || strings.Contains(name, "dev") || strings.Contains(name, "serve") {
			return false
		}
	}
	for _, name := range []string{"vite", "webpack", "parcel", "parcel-bundler", "rollup", "esbuild", "typescript", "react-scripts", "@angular/core", "snowpack"} {
		if pkg.Dependencies[name] != "" || pkg.DevDependencies[name] != "" {
			return false
		}
	}
	return !needsBuild.MatchString(d.read(dir, "index.html"))
}

var needsBuild = regexp.MustCompile(`(?i)<script[^>]+src=["']?[^"'>]+\.(tsx?|jsx|vue|svelte)\b`)

// inside: a folder above already runs, so this index.html belongs to it.
func (d *detector) inside(dir string) bool {
	return slices.ContainsFunc(d.found, func(p Process) bool {
		return p.Dir == "" || p.Dir == dir || strings.HasPrefix(dir, p.Dir+"/")
	})
}

type packageJSON struct {
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	PackageManager  string            `json:"packageManager"`
}

// UnmarshalJSON takes the names exactly. Go would also take "Scripts", which package managers do not know, and weft
// would show another command than the one that runs.
func (p *packageJSON) UnmarshalJSON(b []byte) error {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	for name, to := range map[string]any{"scripts": &p.Scripts, "dependencies": &p.Dependencies, "devDependencies": &p.DevDependencies, "packageManager": &p.PackageManager} {
		if v, ok := all[name]; ok {
			if err := json.Unmarshal(v, to); err != nil {
				return err
			}
		}
	}
	return nil
}

var frontends = []string{"next", "nuxt", "vite", "astro", "@sveltejs/kit", "@remix-run/dev", "@react-router/dev", "react-scripts",
	"@angular/core", "gatsby", "parcel", "webpack-dev-server", "@11ty/eleventy", "@vue/cli-service"}

// workspaces are tools that start the packages of a repository together.
var workspaces = regexp.MustCompile(`\b(turbo|nx|lerna|concurrently|npm-run-all|run-p|wireit)\b|--(recursive|parallel|filter)\b|\s-r\b`)

func (d *detector) node(dir string) {
	raw := d.read(dir, "package.json")
	if raw == "" {
		return
	}
	for _, root := range d.jsRoots {
		if root == "." || strings.HasPrefix(dir, root+"/") {
			return
		}
	}
	var p packageJSON
	if json.Unmarshal([]byte(raw), &p) != nil {
		return
	}
	script := ""
	for _, s := range []string{"dev", "start:dev", "develop", "serve", "start"} {
		if p.Scripts[s] != "" {
			script = s
			break
		}
	}
	if script == "" {
		return
	}
	if workspaces.MatchString(p.Scripts[script]) {
		d.jsRoots = append(d.jsRoots, dir)
	}
	has := func(name string) bool { return p.Dependencies[name] != "" || p.DevDependencies[name] != "" }
	pages := slices.ContainsFunc(frontends, has) || workspaces.MatchString(p.Scripts[script])
	name := "Server"
	if pages {
		name = "Web app"
	}
	tool, home := d.packageTool(dir, p.PackageManager)
	setup := ""
	if len(p.Dependencies)+len(p.DevDependencies) > 0 && !d.has(dir, "node_modules") && !d.has(home, "node_modules") && !d.has(home, ".pnp.cjs") {
		setup = tool + " install"
	}
	proc := Process{Name: name, Command: tool + " run " + script, Dir: dir, Setup: setup, FoundIn: path.Join(dir, "package.json"), Pages: pages}
	explain(d.fsys, &proc)
	d.add(proc)
}

// packageTool finds the package manager by its lock file, here or in a folder above.
func (d *detector) packageTool(dir, declared string) (tool, home string) {
	locks := [][2]string{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}, {"package-lock.json", "npm"}}
	for at := dir; ; at = path.Dir(at) {
		for _, l := range locks {
			if d.has(at, l[0]) {
				return l[1], at
			}
		}
		if at == "." {
			break
		}
	}
	name, _, _ := strings.Cut(declared, "@")
	if name == "pnpm" || name == "yarn" || name == "bun" {
		return name, dir
	}
	return "npm", dir
}

func (d *detector) django(dir string) {
	if !d.isDjango(dir) {
		return
	}
	python, setup := d.python(dir)
	d.add(Process{Name: "Django", Command: python + " manage.py runserver", Dir: dir, Setup: setup, FoundIn: path.Join(dir, "manage.py"), Pages: true})
}

func (d *detector) isDjango(dir string) bool {
	return strings.Contains(d.read(dir, "manage.py"), "django")
}

// python is how a project runs it, and what installs what it needs if that is missing.
func (d *detector) python(dir string) (python, setup string) {
	bin, system := "bin/python", "python3"
	if runtime.GOOS == "windows" {
		bin, system = `Scripts\python.exe`, "python"
	}
	for _, v := range []string{".venv", "venv", "env"} {
		if d.has(dir, v) {
			return v + string(filepath.Separator) + bin, ""
		}
	}
	switch {
	case d.has(dir, "uv.lock"):
		return "uv run python", ""
	case d.has(dir, "poetry.lock"):
		return "poetry run python", ""
	case d.has(dir, "Pipfile.lock"):
		return "pipenv run python", ""
	case d.has(dir, "requirements.txt"):
		python = ".venv" + string(filepath.Separator) + bin
		return python, system + " -m venv .venv && " + python + " -m pip install -r requirements.txt"
	}
	return system, ""
}

var (
	makeTarget = regexp.MustCompile(`(?m)^([A-Za-z0-9_.-]+):[^=\n]*\n((?:\t[^\n]*\n?)+)`)
	goRun      = regexp.MustCompile(`^[@-]?\s*(go run [^&|;$]+)$`)
	goMain     = regexp.MustCompile(`(?m)^package main\b`)
	goServes   = regexp.MustCompile(`"net/http"|gin-gonic/gin|labstack/echo|gofiber/fiber|go-chi/chi`)
)

func (d *detector) golang(dir string) {
	if !d.has(dir, "go.mod") {
		return
	}
	n := len(d.found)
	for _, m := range makeTarget.FindAllStringSubmatch(d.read(dir, "Makefile")+"\n", -1) {
		lines := strings.Split(strings.TrimSpace(m[2]), "\n")
		if g := goRun.FindStringSubmatch(strings.TrimSpace(lines[len(lines)-1])); g != nil && len(lines) == 1 {
			d.add(Process{Name: serverName(m[1]), Command: strings.TrimSpace(g[1]), Dir: dir, FoundIn: path.Join(dir, "Makefile")})
		}
	}
	if len(d.found) > n {
		return
	}
	places := []string{"."}
	if list, err := fs.ReadDir(d.fsys, path.Join(dir, "cmd")); err == nil {
		for _, e := range list {
			if e.IsDir() {
				places = append(places, "cmd/"+e.Name())
			}
		}
	}
	for _, at := range places {
		src := d.read(dir, at, "main.go")
		if !goMain.MatchString(src) || !goServes.MatchString(src) {
			continue
		}
		name, command := "Server", "go run ."
		if at != "." {
			name, command = serverName(path.Base(at)), "go run ./"+at
		}
		d.add(Process{Name: name, Command: command, Dir: dir, FoundIn: path.Join(dir, at, "main.go")})
	}
}

func (d *detector) java(dir string) {
	if pom := d.read(dir, "pom.xml"); strings.Contains(pom, "spring-boot") {
		cmd := "mvn spring-boot:run"
		if runtime.GOOS == "windows" && d.has(dir, "mvnw.cmd") {
			cmd = "mvnw.cmd spring-boot:run"
		} else if runtime.GOOS != "windows" && d.has(dir, "mvnw") {
			cmd = "./mvnw spring-boot:run"
		}
		d.add(Process{Name: "Spring Boot", Command: cmd, Dir: dir, FoundIn: path.Join(dir, "pom.xml"), Pages: true})
		return
	}
	for _, gradle := range []string{"build.gradle", "build.gradle.kts"} {
		if body := d.read(dir, gradle); strings.Contains(body, "spring-boot") {
			cmd := "gradle bootRun"
			if runtime.GOOS == "windows" && d.has(dir, "gradlew.bat") {
				cmd = "gradlew.bat bootRun"
			} else if runtime.GOOS != "windows" && d.has(dir, "gradlew") {
				cmd = "./gradlew bootRun"
			}
			d.add(Process{Name: "Spring Boot", Command: cmd, Dir: dir, FoundIn: path.Join(dir, gradle), Pages: true})
			return
		}
	}
}

func serverName(s string) string {
	switch s {
	case "api":
		return "API"
	case "run", "dev", "start", "serve", "server":
		return "Server"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (d *detector) plan() Plan {
	list := d.found
	// Servers first, what people see last.
	slices.SortStableFunc(list, func(a, b Process) int {
		switch {
		case a.Pages == b.Pages:
			return 0
		case b.Pages:
			return -1
		}
		return 1
	})
	if !slices.ContainsFunc(list, func(p Process) bool { return p.Pages }) && len(list) > 0 {
		list[0].Pages = true
	}
	return Plan{Processes: Number(list)}
}

// Number gives each process an id, and names that are used twice their folder.
func Number(list []Process) []Process {
	count := map[string]int{}
	for _, p := range list {
		count[p.Name]++
	}
	for i := range list {
		if count[list[i].Name] > 1 && list[i].Dir != "" {
			list[i].Name = path.Base(list[i].Dir)
		}
		list[i].ID = "p" + string(rune('1'+i%9))
		if i >= 9 {
			list[i].ID += string(rune('a' + i/9))
		}
	}
	if list == nil {
		list = []Process{}
	}
	return list
}
