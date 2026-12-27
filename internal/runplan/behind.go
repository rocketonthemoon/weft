package runplan

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// What a command stands for: the scripts that a package manager runs, the recipes of make, and so on. The person reads
// that before weft runs it, and weft asks again when it is another one. So nothing may be missing: what weft does not
// understand, it shows whole.

const (
	mostBehind = 40       // files that are looked at for one command
	longBehind = 64 << 10 // characters that are shown; a change after them still counts
)

const allOfIt = "weft can't tell what of this runs, so here is all of it."

type behind struct {
	d     *detector
	first []string // what the command itself runs
	more  []string // what that runs in turn
	raw   []string // files that are shown whole
	seen  map[string]bool
	files int
}

// behind says what a command in a folder of the project stands for now, or "" if it is what it says.
func (d *detector) behind(dir, command string) string {
	b := &behind{d: d, seen: map[string]bool{}}
	b.follow(path.Clean("./"+dir), command, true, "")
	out := strings.Join(b.first, " && ")
	for _, s := range b.more {
		out += "\n" + s
	}
	if len(b.raw) > 0 {
		out += "\n" + allOfIt + "\n" + strings.Join(b.raw, "\n")
	}
	return visible(strings.TrimSpace(out))
}

// visible shows signs that would hide or turn the text around, and shortens what is very long.
func visible(s string) string {
	var out strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			out.WriteRune(r)
		case r == '\t':
			out.WriteString("  ")
		case r == '\r':
		case unicode.Is(unicode.C, r) || r == unicode.ReplacementChar:
			fmt.Fprintf(&out, "<U+%04X>", r)
		default:
			out.WriteRune(r)
		}
	}
	if r := []rune(out.String()); len(r) > longBehind {
		return fmt.Sprintf("%s\n… %d more characters, with the fingerprint %x", string(r[:longBehind]), len(r)-longBehind, sha256.Sum256([]byte(s)))
	}
	return out.String()
}

var (
	between  = regexp.MustCompile("[\\s;&|()<>'\"`=,{}\\[\\]]+")
	makeSelf = regexp.MustCompile(`\$[({]MAKE[)}]`)
	varAsRun = regexp.MustCompile(`\brun(-script)?\s+["']?[$%]`)

	nodeTools = []string{"npm", "npx", "pnpm", "pnpx", "yarn", "bun", "bunx", "corepack", "npm-run-all", "npm-run-all2", "run-s", "run-p", "concurrently", "turbo", "nx", "lerna", "wireit", "ultra", "wsrun"}
	inAll     = []string{"turbo", "nx", "lerna", "wsrun", "ultra", "-w", "-ws", "--workspace", "--workspaces", "workspace", "workspaces", "-r", "--recursive", "recursive", "--filter", "-F", "foreach"}
	installs  = []string{"install", "i", "ci", "add"}
	// Others keep all of it in one file, which weft shows whole.
	oneFile = map[string][]string{
		"task": {"Taskfile.yml", "Taskfile.yaml", "taskfile.yml", "taskfile.yaml"}, "rake": {"Rakefile", "rakefile", "Rakefile.rb"},
		"tox": {"tox.ini"}, "nox": {"noxfile.py"}, "mise": {"mise.toml", ".mise.toml"}, "deno": {"deno.json", "deno.jsonc"}, "poe": {"pyproject.toml"},
		"pdm": {"pyproject.toml"}, "hatch": {"pyproject.toml", "hatch.toml"}, "invoke": {"tasks.py"}, "inv": {"tasks.py"}, "cargo-make": {"Makefile.toml"},
		"ant": {"build.xml"}, "lefthook": {"lefthook.yml"}, "pre-commit": {".pre-commit-config.yaml"},
	}
)

// follow looks for tools that run something else than the text says. as is the tool that the text belongs to.
func (b *behind) follow(dir, text string, top bool, as string) {
	words := between.Split(makeSelf.ReplaceAllString(text, " make "), -1)
	words = slices.DeleteFunc(words, func(w string) bool { return w == "" })
	tool := func(names ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool {
			base := strings.ToLower(path.Base(strings.ReplaceAll(w, `\`, "/")))
			for _, end := range []string{".exe", ".cmd", ".bat"} {
				base = strings.TrimSuffix(base, end)
			}
			return slices.Contains(names, base)
		})
	}
	dirs := []string{dir}
	for _, w := range words { // --prefix web, -C web, cd web
		at := path.Join(dir, strings.ReplaceAll(w, `\`, "/"))
		if at == dir || !fs.ValidPath(at) || slices.Contains(dirs, at) {
			continue
		}
		if i, err := fs.Stat(b.d.fsys, at); err == nil && i.IsDir() {
			dirs = append(dirs, at)
		}
	}
	if as == "npm" || tool(nodeTools...) {
		at := dirs
		if slices.ContainsFunc(words, func(w string) bool { return slices.Contains(inAll, w) }) {
			at = slices.Clone(dirs)
			b.d.folders(func(p string) {
				if !slices.Contains(at, p) {
					at = append(at, p)
				}
			})
		}
		for _, p := range at {
			b.scripts(p, dir, text, words, top)
		}
	}
	if as == "composer" || tool("composer") {
		for _, p := range dirs {
			b.composer(p, words, top)
		}
	}
	if tool("make", "gmake", "mingw32-make") {
		for _, p := range dirs {
			if f := b.one(p, "GNUmakefile", "makefile", "Makefile"); f != "" {
				b.recipes(p, f, words, top, false)
			}
		}
		for i, w := range words { // -f other
			w = strings.TrimPrefix(w, "-f")
			if f := path.Join(dir, w); i > 0 && w != "" && fs.ValidPath(f) && b.d.read(f) != "" && !slices.Contains([]string{"GNUmakefile", "makefile", "Makefile"}, path.Base(f)) {
				b.whole(f)
			}
		}
	}
	if tool("just") {
		for _, p := range dirs {
			if f := b.one(p, "justfile", "Justfile", ".justfile"); f != "" {
				b.recipes(p, f, words, top, true)
			}
		}
	}
	for name, files := range oneFile {
		if tool(name) || name == "cargo-make" && tool("cargo") && slices.Contains(words, "make") {
			for _, p := range dirs {
				if f := b.one(p, files...); f != "" {
					b.whole(f)
				}
			}
		}
	}
}

func (b *behind) one(dir string, names ...string) string {
	for _, n := range names {
		if f := path.Join(dir, n); b.d.read(f) != "" {
			return f
		}
	}
	return ""
}

func (b *behind) once(what string) bool {
	if b.seen[what] || b.files >= 25*mostBehind {
		return false
	}
	b.seen[what] = true
	b.files++
	return true
}

// say adds a line of what runs. The name tells where a line that is not the first comes from.
func (b *behind) say(top bool, dir, from, name, text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	if top && dir == from {
		b.first = append(b.first, text)
		return
	}
	if dir != from && dir != "." {
		name = dir + "/" + name
	}
	b.more = append(b.more, name+": "+text)
}

// scripts are those of a package.json that a text names.
func (b *behind) scripts(dir, from, text string, words []string, top bool) {
	var pkg packageJSON
	if json.Unmarshal([]byte(b.d.read(dir, "package.json")), &pkg) != nil {
		return
	}
	var names []string
	add := func(n string) {
		if pkg.Scripts[n] != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	sorted := slices.Sorted(maps.Keys(pkg.Scripts))
	for _, w := range words {
		w = strings.TrimPrefix(w, "npm:")
		add(w)
		_, last, has := strings.Cut(w, "#") // web#lint
		if has {
			add(last)
		}
		if w == "t" || w == "tst" {
			add("test")
		}
		if slices.Contains(installs, w) {
			for _, n := range []string{"preinstall", "install", "postinstall", "prepare"} {
				add(n)
			}
		}
		for _, n := range sorted {
			if i := strings.IndexAny(w, "*?/"); i >= 0 && strings.HasPrefix(n, w[:i]) && strings.ContainsAny(w, "*?") || varAsRun.MatchString(text) {
				add(n)
			}
		}
	}
	if len(names) == 0 {
		return
	}
	for _, n := range names {
		if !b.once("script " + dir + " " + n) {
			continue
		}
		for _, n := range []string{"pre" + n, n, "post" + n} {
			b.say(top, dir, from, n, pkg.Scripts[n])
		}
		for _, n := range []string{"pre" + n, n, "post" + n} {
			if s := pkg.Scripts[n]; s != "" {
				b.follow(dir, s, false, "")
			}
		}
	}
	for l := range strings.Lines(b.d.read(dir, ".npmrc")) { // another program that runs the scripts
		if strings.Contains(l, "script-shell") || strings.Contains(l, "node-options") {
			if b.once("npmrc " + dir + l) {
				b.more = append(b.more, path.Join(dir, ".npmrc")+": "+strings.TrimSpace(l))
			}
		}
	}
}

func (b *behind) composer(dir string, words []string, top bool) {
	var all map[string]json.RawMessage // Go would take "Scripts" for "scripts", which composer does not know
	var scripts map[string]any
	if json.Unmarshal([]byte(b.d.read(dir, "composer.json")), &all) != nil || json.Unmarshal(all["scripts"], &scripts) != nil {
		return
	}
	for _, w := range words {
		w = strings.TrimPrefix(w, "@")
		var parts []string
		switch s := scripts[w].(type) {
		case string:
			parts = []string{s}
		case []any:
			for _, x := range s {
				if t, ok := x.(string); ok {
					parts = append(parts, t)
				}
			}
		}
		if len(parts) == 0 || !b.once("composer "+dir+" "+w) {
			continue
		}
		b.say(top, dir, dir, w, strings.Join(parts, " && "))
		for _, s := range parts {
			b.follow(dir, s, false, "composer")
		}
	}
}

var (
	recipeStart = regexp.MustCompile(`^@?([\w./-]+(?:\s+[\w./-]+)*)\s*::?(?:[^=:]|$)`)       // of make: lint test: needs
	justStart   = regexp.MustCompile(`^@?([\w-]+)((?:\s+[^:]*)?):(?:[^=]|$)`)                // of just: lint what='all': needs
	setsVar     = regexp.MustCompile(`^([\w.-]+)\s*(?:::?|[?+!])?=`)                         // X := 1
	usesVar     = regexp.MustCompile(`\$[({]([\w.-]+)|\$(\w)|\{\{[^}]*\}\}`)                 // $(X), $X or {{ x }}
	nameInJust  = regexp.MustCompile(`[A-Za-z_][\w-]*`)                                      // in {{ }}
	runsAlways  = regexp.MustCompile("\\$[({]shell|\\$[({]eval|!=|`|\\bshell\\(")            // a value that is a command
	alwaysCount = []string{"SHELL", ".SHELLFLAGS", "MAKEFLAGS", "GNUMAKEFLAGS", "MAKEFILES"} // they change how recipes run
)

// recipes are those of a Makefile or a justfile that a text names, with what they need. If there is anything in the file
// that weft does not know, all of it is shown.
func (b *behind) recipes(dir, file string, words []string, top, just bool) {
	type rule struct{ needs, does []string }
	rules, vars, first, now, strange := map[string]*rule{}, map[string][]string{}, "", []*rule(nil), false
	order := []string{}
	for line := range strings.Lines(strings.ReplaceAll(strings.ReplaceAll(b.d.read(file), "\r\n", "\n"), "\\\n", " ")) {
		line = strings.TrimRight(line, "\r\n")
		if s := strings.TrimSpace(line); s == "" || s[0] == '#' {
			continue
		}
		if line[0] == '\t' || just && line[0] == ' ' {
			if now == nil {
				strange = true
			}
			s := strings.Join(strings.Fields(strings.TrimLeft(strings.TrimSpace(line), "@-+")), " ")
			for _, r := range now {
				r.does = append(r.does, s)
			}
			continue
		}
		now = nil
		if words := strings.Fields(line); just && words[0] == "set" {
			vars["set"] = append(vars["set"], strings.TrimSpace(line))
			continue
		} else if len(words) > 1 && (words[0] == "export" || words[0] == "override") {
			line = strings.TrimSpace(strings.TrimPrefix(line, words[0]))
		} else if just && len(words) == 4 && words[0] == "alias" && words[2] == ":=" {
			rules[words[1]] = &rule{needs: words[3:]}
			continue
		}
		if m := setsVar.FindStringSubmatch(line); m != nil {
			if vars[m[1]] == nil {
				order = append(order, m[1])
			}
			vars[m[1]] = append(vars[m[1]], strings.TrimSpace(line))
			continue
		}
		start := recipeStart
		if just {
			start = justStart
		}
		m := start.FindStringSubmatch(line)
		if m == nil {
			strange = true // include, ifeq, define, import, a rule with a pattern
			continue
		}
		needs, does, _ := strings.Cut(line[strings.Index(line, ":")+1:], ";")
		if strings.Contains(needs, "=") || strings.ContainsAny(needs, "$%") {
			strange = true
		}
		targets := strings.Fields(m[1])
		for _, name := range targets {
			r := rules[name]
			if r == nil {
				r = &rule{}
				rules[name] = r
			}
			if first == "" && name[0] != '.' {
				first = name
			}
			r.needs = append(r.needs, between.Split(strings.TrimLeft(needs, ":"), -1)...)
			if does = strings.TrimSpace(does); does != "" {
				r.does = append(r.does, does)
			}
			now = append(now, r)
		}
	}
	var wants []string
	other := false // words that name nothing here
	for i, w := range words {
		if rules[w] != nil {
			wants = append(wants, w)
		} else if i > 0 && w[0] != '-' && !slices.Contains([]string{"make", "gmake", "just"}, path.Base(w)) {
			other = true
		}
	}
	if len(wants) == 0 {
		wants = []string{first}
		strange = strange || other || vars[".DEFAULT_GOAL"] != nil
	}
	if strange || vars[".RECIPEPREFIX"] != nil {
		b.whole(file)
	}
	var does []string
	var walk func(name string)
	walk = func(name string) { // what it needs runs first
		r := rules[name]
		if r == nil || !b.once("recipe "+file+" "+name) {
			return
		}
		for _, n := range r.needs {
			walk(n)
		}
		does = append(does, r.does...)
	}
	for _, w := range wants {
		walk(w)
	}
	text := strings.Join(does, " && ")
	b.say(top, dir, dir, path.Base(file), text)
	if !strange { // the values that count: used here, or commands themselves
		var value func(name string)
		used := func(s string) {
			for _, m := range usesVar.FindAllStringSubmatch(s, -1) {
				for _, n := range append(m[1:], nameInJust.FindAllString(m[0], -1)...) {
					value(n)
				}
			}
			if just { // a value names others without any sign
				for _, n := range nameInJust.FindAllString(s, -1) {
					value(n)
				}
			}
		}
		value = func(name string) {
			if vars[name] == nil || !b.once("value "+file+" "+name) {
				return
			}
			b.more = append(b.more, vars[name]...)
			for _, l := range vars[name] {
				used(l)
				b.follow(dir, l, false, "")
			}
		}
		used(text)
		if vars["set"] != nil {
			b.more = append(b.more, vars["set"]...)
		}
		for _, n := range order {
			if slices.Contains(alwaysCount, n) || runsAlways.MatchString(strings.Join(vars[n], "\n")) {
				value(n)
			}
		}
	}
	for _, s := range does {
		b.follow(dir, s, false, "")
	}
}

var includes = regexp.MustCompile(`^\s*(?:[-s]?include|import\??|mod\??)\s+(.+)$`)

// whole shows a file as it is, with those that it takes in.
func (b *behind) whole(file string) {
	if !b.once("whole "+file) || len(b.raw) >= mostBehind {
		return
	}
	text := b.d.read(file)
	b.raw = append(b.raw, file+":\n"+strings.TrimRight(text, "\n"))
	for line := range strings.Lines(text) {
		m := includes.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil {
			continue
		}
		for _, w := range between.Split(m[1], -1) {
			at := path.Join(path.Dir(file), w)
			for _, f := range []string{at, at + ".just", path.Join(at, "mod.just"), path.Join(at, "justfile")} {
				if w != "" && fs.ValidPath(f) && b.d.read(f) != "" {
					b.whole(f)
				}
			}
			if strings.ContainsAny(w, "$*?%") { // any of them can be meant
				b.d.folders(func(p string) {
					found, _ := fs.Glob(b.d.fsys, path.Join(p, "*.mk"))
					for _, f := range found {
						b.whole(f)
					}
				})
			}
		}
	}
	b.follow(path.Dir(file), text, false, "")
}
