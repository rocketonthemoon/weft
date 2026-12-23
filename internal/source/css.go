package source

import (
	"path/filepath"
	"regexp"
	"strings"
)

// decl is a declaration in a style sheet of the project.
type decl struct {
	file     string
	selector string   // tidied
	media    []string // the conditions around it, from the outside in
	prop     string
	from, to int // of the value
	rule     int // which rule of the file it is in
}

// rule is a rule in a style sheet, with the place where a declaration can be added.
type rule struct {
	file     string
	selector string
	media    []string
	end      int // of the last declaration, or of the opening brace
	bare     bool
	decls    []decl
}

func sheetKind(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".css", ".pcss", ".postcss", ".scss":
		return true
	}
	return false
}

var styles = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style`)

// scanCSS reads the rules of a style sheet, or of the <style> elements in markup.
func scanCSS(file, text string) []rule {
	if sheetKind(file) {
		return parseCSS(file, text, 0)
	}
	var all []rule
	if kindOf(file) == "html" {
		for _, m := range styles.FindAllStringSubmatchIndex(text, -1) {
			all = append(all, parseCSS(file, text[m[2]:m[3]], m[2])...)
		}
	}
	return all
}

type block struct {
	selector string
	media    []string
	rule     int // -1 for @media and the like
}

func parseCSS(file, s string, base int) []rule {
	var out []rule
	var open []block
	start := 0 // of the prelude or declaration that is being read
	top := func() block {
		if len(open) == 0 {
			return block{rule: -1}
		}
		return open[len(open)-1]
	}
	declare := func(end int) {
		b := top()
		if b.rule < 0 {
			return
		}
		piece := blank(s[start:end])
		colon := strings.IndexByte(piece, ':')
		if colon < 0 || strings.TrimSpace(piece[:colon]) == "" {
			return
		}
		value := piece[colon+1:]
		from := start + colon + 1 + len(value) - len(strings.TrimLeft(value, " \t\r\n"))
		to := from + len(strings.TrimSpace(value))
		r := &out[b.rule]
		r.decls = append(r.decls, decl{file: file, selector: r.selector, media: r.media, prop: strings.ToLower(strings.TrimSpace(piece[:colon])), from: base + from, to: base + to, rule: b.rule})
		r.end, r.bare = base+to, false
	}
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case strings.HasPrefix(s[i:], "/*"):
			if n := strings.Index(s[i:], "*/"); n >= 0 {
				i += n + 2
			} else {
				i = len(s)
			}
		case c == '"' || c == '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
			i++
		case c == '(':
			// url(data:...;...) holds what would end a declaration.
			for deep := 0; i < len(s); i++ {
				if s[i] == '(' {
					deep++
				} else if s[i] == ')' {
					if deep--; deep == 0 {
						i++
						break
					}
				}
			}
		case c == ';':
			declare(i)
			i++
			start = i
		case c == '{':
			prelude := strings.TrimSpace(blank(s[start:i]))
			up := top()
			b := block{media: up.media, rule: -1, selector: up.selector}
			i++
			switch {
			case strings.HasPrefix(prelude, "@"):
				word := strings.ToLower(strings.FieldsFunc(prelude, func(r rune) bool { return r == ' ' || r == '(' || r == '\n' })[0])
				if word == "@media" || word == "@container" || word == "@supports" {
					b.media = append(append([]string(nil), up.media...), Condition(prelude[len(word):]))
				} else if word != "@layer" {
					b.media = append(append([]string(nil), up.media...), word) // never the same as a condition of a page
				}
				if up.rule >= 0 { // a condition inside a rule: its declarations belong to the same selector
					out = append(out, rule{file: file, selector: up.selector, media: b.media, end: base + i, bare: true})
					b.rule = len(out) - 1
				}
			default:
				b.selector = nest(up.selector, prelude)
				out = append(out, rule{file: file, selector: Selector(b.selector), media: b.media, end: base + i, bare: true})
				b.rule = len(out) - 1
			}
			open = append(open, b)
			start = i
		case c == '}':
			declare(i)
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
			i++
			start = i
		default:
			i++
		}
	}
	return out
}

var comments = regexp.MustCompile(`(?s)/\*.*?\*/`)

// blank puts spaces where comments are, so that every other place stays the same.
func blank(s string) string {
	return comments.ReplaceAllStringFunc(s, func(c string) string { return strings.Repeat(" ", len(c)) })
}

func nest(up, own string) string {
	if up == "" {
		return own
	}
	var all []string
	for _, u := range strings.Split(up, ",") {
		for _, o := range strings.Split(own, ",") {
			u, o := strings.TrimSpace(u), strings.TrimSpace(o)
			if strings.Contains(o, "&") {
				all = append(all, strings.ReplaceAll(o, "&", u))
			} else {
				all = append(all, u+" "+o)
			}
		}
	}
	return strings.Join(all, ", ")
}

var (
	// What tools add to a selector: Svelte's and Vue's own marks.
	marked  = regexp.MustCompile(`(?::where\()?\.svelte-[a-z0-9]+\)?|\[data-v-[0-9a-f]+\]`)
	modular = regexp.MustCompile(`\.(?:[A-Za-z0-9]+(?:-module)?_+)?([A-Za-z][\w-]*?)__[\w-]{5,}|\._([A-Za-z][\w-]*?)_[a-z0-9]{5,}_\d+`)
	around  = regexp.MustCompile(`\s*([>+~,])\s*`)
	spaces  = regexp.MustCompile(`\s+`)
)

// Selector tidies a selector, so that the one of a page and the one in the code can be compared.
func Selector(s string) string {
	s = marked.ReplaceAllString(s, "")
	s = around.ReplaceAllString(spaces.ReplaceAllString(strings.TrimSpace(s), " "), "$1")
	s = strings.ReplaceAll(s, "::before", ":before")
	return strings.ReplaceAll(s, "::after", ":after")
}

// plainSelector also takes away what CSS modules add. It fits only files that are modules.
func plainSelector(s string) string { return modular.ReplaceAllString(s, ".$1$2") }

// Condition tidies what stands behind @media.
func Condition(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "").Replace(s))
}
