package source

import (
	"regexp"
	"strings"
)

type scanner struct {
	file   string
	text   string
	at     int
	tags   []*Tag
	open   []*Tag // the tags around the place where we are; nil for a fragment
	owner  string
	vue    bool
	braces bool // { } holds code: Svelte, Astro
	depth  int
	left   int // how much work is left; a file made to go round and round has none in the end
}

// on reports whether there is more to read, and counts the work.
func (s *scanner) on() bool {
	if s.left--; s.left < 0 {
		s.at = len(s.text)
	}
	return s.at < len(s.text)
}

func (s *scanner) rest(with string) bool { return strings.HasPrefix(s.text[s.at:], with) }
func (s *scanner) more() bool            { return s.at < len(s.text) }

func (s *scanner) up() *Tag {
	for i := len(s.open) - 1; i >= 0; i-- {
		if s.open[i] != nil {
			return s.open[i]
		}
	}
	return nil
}

// past moves behind the next end, or to the end of the file.
func (s *scanner) past(end string) {
	if i := strings.Index(s.text[s.at:], end); i >= 0 {
		s.at += i + len(end)
	} else {
		s.at = len(s.text)
	}
}

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func wordy(c byte) bool  { return letter(c) || c >= '0' && c <= '9' || c == '_' || c == '$' }

func (s *scanner) name() string {
	from := s.at
	for s.more() && (wordy(s.text[s.at]) || strings.IndexByte("-.:", s.text[s.at]) >= 0) {
		s.at++
	}
	return s.text[from:s.at]
}

func (s *scanner) space() {
	for s.more() && strings.IndexByte(" \t\r\n\f", s.text[s.at]) >= 0 {
		s.at++
	}
}

func (s *scanner) say(from, to int, quote byte) {
	if t := s.up(); t != nil {
		if c := clean(s.text[from:to]); hasLetter(c) {
			t.Texts, t.Runs = append(t.Texts, c), append(t.Runs, Run{from, to, quote})
		}
	}
}

func (s *scanner) works() {
	if t := s.up(); t != nil {
		t.Says = true
	}
}

// ---- Code with tags in it: JSX and TSX.

// Before a tag stands something that a value can follow. After a name or a bracket "<" is "less than" or a type.
func before(text string) bool {
	if text == "" || strings.IndexByte("([{},;=?:&|!>", text[len(text)-1]) >= 0 {
		return true
	}
	i := len(text)
	for i > 0 && text[i-1] != '$' && wordy(text[i-1]) {
		i--
	}
	switch text[i:] {
	case "return", "default", "yield", "await", "case", "do", "else", "typeof", "in", "of":
		return true
	}
	return false
}

var functions = regexp.MustCompile(`^(?:function\s*\*?\s*([A-Z][\w$]*)|(?:const|let|var|class)\s+([A-Z][\w$]*))`)

// code reads until the end of the file, or until the } that ends an expression.
func (s *scanner) code(inside bool) {
	s.depth++
	defer func() { s.depth-- }()
	if s.depth > 200 {
		s.at = len(s.text)
		return
	}
	start, deep := s.at, 0
	for s.on() {
		c := s.text[s.at]
		switch {
		case s.rest("//"):
			s.past("\n")
		case s.rest("/*"):
			s.past("*/")
		case c == '"' || c == '\'':
			s.quoted(c)
		case c == '`':
			s.template()
		case c == '{':
			deep++
			s.at++
		case c == '}':
			s.at++
			if deep--; deep < 0 && inside {
				return
			}
		case c == '<' && s.at+1 < len(s.text) && (letter(s.text[s.at+1]) || s.text[s.at+1] == '>') && before(strings.TrimRight(s.text[max(start, s.at-200):s.at], " \t\r\n")):
			s.tree()
		case wordy(c):
			if !inside && s.depth == 1 && deep == 0 && strings.IndexByte("fclv", c) >= 0 {
				if m := functions.FindStringSubmatch(s.text[s.at:min(len(s.text), s.at+200)]); m != nil {
					s.owner = m[1] + m[2]
				}
			}
			for s.more() && wordy(s.text[s.at]) {
				s.at++
			}
		default:
			s.at++
		}
	}
}

func (s *scanner) quoted(q byte) {
	for s.at++; s.more(); s.at++ {
		switch s.text[s.at] {
		case '\\':
			s.at++
		case q, '\n':
			s.at++
			return
		}
	}
	s.at = min(s.at, len(s.text))
}

func (s *scanner) template() {
	for s.at++; s.more(); {
		switch {
		case s.text[s.at] == '\\':
			s.at = min(s.at+2, len(s.text))
		case s.text[s.at] == '`':
			s.at++
			return
		case s.rest("${"):
			s.at += 2
			s.code(true)
		default:
			s.at++
		}
	}
}

// tree reads a tag with everything in it.
func (s *scanner) tree() {
	depth := len(s.open)
	from, had := s.at, len(s.tags)
	for first := true; first || len(s.open) > depth; first = false {
		if !s.on() {
			s.open = s.open[:depth]
			return
		}
		switch {
		case s.rest("</"):
			s.past(">")
			s.open = s.open[:len(s.open)-1]
		case s.rest("<>"):
			s.at += 2
			s.open = append(s.open, nil)
		case s.text[s.at] == '<' && s.at+1 < len(s.text) && letter(s.text[s.at+1]):
			if !s.jsxTag() {
				// A type after all, such as <T,>(x: T) => x.
				s.open, s.tags, s.at = s.open[:depth], s.tags[:had], from+1
				return
			}
		case s.text[s.at] == '{':
			s.at++
			s.braced()
		default:
			i := strings.IndexAny(s.text[s.at:], "<{")
			if i == 0 {
				i = 1
			}
			if i < 0 {
				i = len(s.text) - s.at
			}
			s.say(s.at, s.at+i, 0)
			s.at += i
		}
	}
}

var onlyText = regexp.MustCompile("^\\s*(?:\"([^\"\\\\{}]*)\"|'([^'\\\\{}]*)'|`([^`\\\\${}]*)`)\\s*\\}")

// words looks for a text in quotes and nothing else before the next }, within so many bytes.
func (s *scanner) words(most int) []int {
	text := s.text[s.at:min(len(s.text), s.at+most)]
	if t := strings.TrimLeft(text, " \t\r\n\f"); t == "" || strings.IndexByte("\"'`", t[0]) < 0 {
		return nil // most often, and quicker to see than with the pattern
	}
	return onlyText.FindStringSubmatchIndex(text)
}

// braced reads what stands between { and } among the children of a tag.
func (s *scanner) braced() {
	if m := s.words(500); m != nil {
		for i := 2; i < 8; i += 2 {
			if m[i] >= 0 {
				s.say(s.at+m[i], s.at+m[i+1], s.text[s.at+m[i]-1])
			}
		}
		s.at += m[1]
		return
	}
	from, had := s.at, len(s.tags)
	s.code(true)
	if strings.HasPrefix(strings.TrimSpace(s.text[from:s.at]), "/*") && len(s.tags) == had {
		return
	}
	s.works()
	if len(s.tags) > had && s.up() != nil {
		s.up().Vary = true
	}
}

func (s *scanner) jsxTag() bool {
	t := &Tag{File: s.file, From: s.at, Up: s.up(), Owner: s.owner}
	s.at++
	t.Name = s.name()
	s.tags = append(s.tags, t)
	for {
		s.space()
		switch {
		case !s.on():
			return false
		case s.rest("/>"):
			s.at += 2
			t.To = s.at
			return true
		case s.text[s.at] == '>':
			s.at++
			t.To = s.at
			s.open = append(s.open, t)
			return true
		case s.rest("/*"):
			s.past("*/")
		case s.rest("//"):
			s.past("\n")
		case s.text[s.at] == '{':
			s.at++
			s.code(true)
			t.Rest = true
		case letter(s.text[s.at]) || s.text[s.at] == '_':
			a := Attr{Name: s.name(), Fixed: true}
			s.space()
			if s.more() && s.text[s.at] == '=' {
				s.at++
				s.space()
				if !s.more() {
					return false
				}
				switch q := s.text[s.at]; q {
				case '"', '\'':
					a.From = s.at + 1
					end := strings.IndexByte(s.text[a.From:], q)
					if end < 0 {
						return false
					}
					a.To = a.From + end
					s.at = a.To + 1
				case '{':
					s.at++
					a.From, a.Fixed = s.at, false
					if m := s.words(2000); m != nil {
						for i := 2; i < 8; i += 2 {
							if m[i] >= 0 {
								a.From, a.To, a.Fixed = s.at+m[i], s.at+m[i+1], true
							}
						}
						s.at += m[1]
					} else {
						s.code(true)
						a.To = max(a.From, s.at-1)
					}
				default:
					return false
				}
				a.Value = s.text[a.From:a.To]
			}
			t.Attrs = append(t.Attrs, a)
		default:
			return false
		}
	}
}

// ---- Markup with code in it: HTML, templates, Vue and Svelte.

var alone = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

// Tags that the browser closes when one of these begins.
var ends = map[string]string{"li": " li ", "dt": " dt dd ", "dd": " dt dd ", "tr": " tr td th ", "td": " td th ", "th": " td th ", "option": " option ", "tbody": " thead tbody tr td th ", "p": " p "}

// The marks between which templates hold code.
var marks = [][2]string{{"{{!--", "--}}"}, {"{#", "#}"}, {"{%", "%}"}, {"{{", "}}"}, {"<%", "%>"}, {"<?", "?>"}}

// mark steps over code of the template. It tells whether that can show text.
func (s *scanner) mark() (found, shows bool) {
	for _, m := range marks {
		if !s.rest(m[0]) || m[0] == "{#" && s.braces {
			continue
		}
		code := s.text[s.at+len(m[0]):]
		s.at += len(m[0])
		s.past(m[1])
		word := strings.TrimSpace(code)
		if m[0] == "{%" && strings.HasPrefix(word, "comment") {
			s.past("endcomment")
			s.past("%}")
		}
		return true, m[0] == "{{" && !strings.HasPrefix(code, "!") || m[0] == "<%" && strings.HasPrefix(code, "=") || m[0] == "<?" || m[0] == "{%" && !flow.MatchString(word)
	}
	return false, false
}

var flow = regexp.MustCompile(`^-?\s*(?:if|elif|elsif|else|end\w*|for|empty|block|extends|load|with|include|csrf_token|comment|set|macro|import|from|call|unless|case|when|autoescape|spaceless|verbatim)\b`)

func (s *scanner) markup() {
	for s.on() {
		if found, shows := s.mark(); found {
			if shows {
				s.works()
			} else if t := s.up(); t != nil {
				t.Vary = true
			}
			continue
		}
		switch {
		case s.rest("<!--"):
			s.past("-->")
		case s.rest("<!"):
			s.past(">")
		case s.rest("---") && strings.HasSuffix(s.file, ".astro") && s.at == 0:
			s.at += 3
			s.past("\n---")
		case s.rest("</"):
			s.at += 2
			name := s.name()
			s.past(">")
			for i := len(s.open) - 1; i >= 0; i-- {
				s.left--
				if strings.EqualFold(s.open[i].Name, name) {
					s.open = s.open[:i]
					break
				}
			}
		case s.text[s.at] == '<' && s.at+1 < len(s.text) && letter(s.text[s.at+1]):
			s.htmlTag()
		case s.text[s.at] == '{' && s.braces:
			from := s.at
			s.at++
			if s.more() && strings.IndexByte("#:/@", s.text[s.at]) >= 0 {
				s.brace()
				if t := s.up(); t != nil {
					t.Vary = true
				}
				if strings.HasPrefix(s.text[from:], "{@html") || strings.HasPrefix(s.text[from:], "{@render") {
					s.works()
				}
				break
			}
			s.braced()
		default:
			i := strings.IndexAny(s.text[s.at+1:], "<{")
			if i < 0 {
				i = len(s.text) - s.at - 1
			}
			s.say(s.at, s.at+1+i, 0)
			s.at += 1 + i
		}
	}
}

// brace steps over { } with code that shows nothing itself.
func (s *scanner) brace() {
	had := len(s.tags)
	s.code(true)
	s.tags = s.tags[:had]
}

var shorthand = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s*\}`)

func (s *scanner) htmlTag() {
	t := &Tag{File: s.file, From: s.at}
	s.at++
	t.Name = s.name()
	low := strings.ToLower(t.Name)
	if shut := ends[low]; shut != "" {
		for i := len(s.open) - 1; i >= 0 && strings.Contains(shut, " "+strings.ToLower(s.open[i].Name)+" "); i-- {
			s.open = s.open[:i]
		}
	}
	t.Up = s.up()
	if s.vue && t.Name == "template" && t.Up != nil || t.Name == "slot" {
		t.Rest = true
	}
	closed := false
	for !closed {
		s.space()
		if !s.more() {
			return
		}
		from := s.at
		if found, _ := s.mark(); found {
			t.Rest = t.Rest || !flow.MatchString(strings.TrimLeft(s.text[from:], "{%<?= "))
			continue
		}
		switch c := s.text[s.at]; {
		case s.rest("/>"):
			s.at += 2
			t.To, closed = s.at, true
		case c == '>':
			s.at++
			t.To = s.at
			if !alone[low] {
				s.open = append(s.open, t)
			}
			closed = true
			s.add(t)
			s.raw(low)
			return
		case c == '{' && s.braces:
			s.at++
			name := shorthand.FindStringSubmatch(s.text[s.at:min(len(s.text), s.at+100)])
			at := s.at
			s.brace()
			if name != nil {
				t.Attrs = append(t.Attrs, Attr{Name: name[1], Value: s.text[at:max(at, s.at-1)], From: at, To: max(at, s.at-1)})
			} else {
				t.Rest = true
			}
		case c == '/' || c == '"' || c == '\'' || c == '=':
			s.at++
		default:
			s.attr(t)
		}
	}
	s.add(t)
}

func (s *scanner) add(t *Tag) { s.tags = append(s.tags, t) }

func (s *scanner) attr(t *Tag) {
	from := s.at
	for s.more() && strings.IndexByte(" \t\r\n\f/>=\"'", s.text[s.at]) < 0 {
		s.at++
	}
	if s.at == from {
		s.at++
		return
	}
	a := Attr{Name: s.text[from:s.at], Fixed: true}
	s.space()
	if s.more() && s.text[s.at] == '=' {
		s.at++
		s.space()
		if !s.more() {
			return
		}
		q := s.text[s.at]
		if q == '"' || q == '\'' {
			s.at++
			a.From = s.at
			for s.more() && s.text[s.at] != q {
				if found, _ := s.mark(); found {
					a.Fixed = false
				} else if s.braces && s.text[s.at] == '{' {
					s.at++
					s.brace()
					a.Fixed = false
				} else {
					s.at++
				}
			}
			a.To = min(s.at, len(s.text))
			s.at = min(s.at+1, len(s.text))
		} else if q == '{' && s.braces {
			s.at++
			a.From, a.Fixed = s.at, false
			s.brace()
			a.To = max(a.From, s.at-1)
		} else {
			a.From = s.at
			for s.more() && strings.IndexByte(" \t\r\n\f>", s.text[s.at]) < 0 {
				if found, _ := s.mark(); found {
					a.Fixed = false
				} else {
					s.at++
				}
			}
			a.To = s.at
		}
		a.Value = s.text[a.From:a.To]
	}
	switch {
	case strings.HasPrefix(a.Name, ":") || strings.HasPrefix(a.Name, "v-bind:"):
		a.Name, a.Fixed = a.Name[strings.IndexByte(a.Name, ':')+1:], false
	case strings.HasPrefix(a.Name, "class:"):
		a.Name, a.Value, a.From, a.To, a.Fixed = "class", "'"+a.Name[len("class:"):]+"'", 0, 0, false
	case a.Name == "v-if" || a.Name == "v-for" || strings.HasPrefix(a.Name, "v-else") || a.Name == "v-show":
		if t.Up != nil {
			t.Up.Vary = true
		}
		return
	case a.Name == "v-bind" || a.Name == "v-html" || a.Name == "v-text":
		t.Rest, t.Says = true, true
		return
	case strings.IndexByte("@#", a.Name[0]) >= 0 || strings.HasPrefix(a.Name, "v-") || strings.HasPrefix(a.Name, "on:") || strings.HasPrefix(a.Name, "bind:") || strings.HasPrefix(a.Name, "use:"):
		return
	}
	t.Attrs = append(t.Attrs, a)
}

// raw steps over scripts and styles.
func (s *scanner) raw(name string) {
	if name != "script" && name != "style" && name != "textarea" && name != "title" {
		return
	}
	from := s.at
	if i := strings.Index(strings.ToLower(s.text[s.at:]), "</"+name); i >= 0 {
		s.at += i
	} else {
		s.at = len(s.text)
	}
	if name == "title" {
		s.say(from, s.at, 0)
	}
}
