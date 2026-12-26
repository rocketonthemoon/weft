package source

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Element is what a page shows of an element.
type Element struct {
	Tag     string            `json:"tag"`
	Classes []string          `json:"classes"`
	Attrs   map[string]string `json:"attrs"` // without class and style
	Text    string            `json:"text"`  // its own text, without that of the elements in it
	Kids    []string          `json:"kids"`  // the tags of the elements in it
	Nth     int               `json:"nth"`   // how many of the same tag stand before it in its parent

	// What the framework tells in development. Most pages have none of it.
	At     string   `json:"at"`     // file:line:column
	Files  []string `json:"files"`  // of the components around it, from the inside out
	Owners []string `json:"owners"` // the names of those components
	Made   []Made   `json:"made"`   // where the element was written, then the components that it is the outermost element of

	note *note
}

// note is what was found out about an element that is looked at again and again: a long list is around each of its items.
type note struct {
	kids  map[string]int // how many of each tag are in it
	alike map[*Tag]fit   // no tag: they are not alike
	text  string         // its own, tidied
	says  bool
}

// Remember keeps what is found out about this element, for as long as neither it nor the code changes. Copies share it.
func (e *Element) Remember() {
	text := clean(e.Text)
	e.note = &note{tally(e.Kids), map[*Tag]fit{}, text, letters.MatchString(text)}
}

func tally(names []string) map[string]int {
	n := map[string]int{}
	for _, s := range names {
		n[s]++
	}
	return n
}

// Sure says how sure a place is.
type Sure string

// Exact means that no other place in the project could have made the element.
const (
	Exact   Sure = "exact"
	Likely  Sure = "likely"
	Unknown Sure = "unknown"
)

// Found is where an element comes from.
type Found struct {
	Sure Sure
	Tag  *Tag
	Also int // how many other places would fit as well
}

type fit struct {
	tag    *Tag
	points int
	wrong  int // things that speak against it
}

// Find looks for the place that made path[0]. The rest of path are the elements around it, from the inside out.
// The page is its address without the host; pages of plain files can be told apart by it.
// The codes are the files as they were when the page got them.
func Find(tags []*Tag, page string, path []Element, codes ...string) Found {
	return Sorted(tags).Find(page, path, codes...)
}

// Find is the function Find for tags that are sorted already.
func (x *Set) Find(page string, path []Element, codes ...string) Found {
	if len(path) == 0 {
		return Found{Sure: Unknown}
	}
	if at := path[0].At; at != "" {
		for _, t := range x.filesOf(at[:max(0, strings.LastIndexByte(at[:max(0, strings.LastIndexByte(at, ':'))], ':'))]) {
			if s, ok := strings.CutSuffix(at, ":"+strconv.Itoa(t.Line)+":"+strconv.Itoa(t.Col)); ok && isFile(s, t.File) {
				return Found{Sure: Exact, Tag: t}
			}
		}
	}
	if t := x.written(path[0], codes); t != nil {
		return Found{Sure: Exact, Tag: t}
	}
	var fits []fit
	// Only those with the fewest things against them count, so a comparison ends once it has more.
	fewest := math.MaxInt
	for _, t := range x.could(path[0]) {
		if f, ok := compare(t, path, fewest); ok {
			if f.wrong < fewest {
				fits, fewest = fits[:0], f.wrong
			}
			fits = append(fits, f)
		}
	}
	if len(fits) == 0 {
		return Found{Sure: Unknown}
	}
	slices.SortStableFunc(fits, func(a, b fit) int {
		if a.wrong != b.wrong {
			return a.wrong - b.wrong
		}
		return b.points - a.points
	})
	best := fits[0]
	// Copies of the same navigation stand in many files. Then the file that is this page is the one.
	if n := slices.IndexFunc(fits, func(f fit) bool { return f.wrong == best.wrong && f.points == best.points && serves(f.tag.File, page) }); best.wrong == 0 && n >= 0 {
		best = fits[n]
		fits = slices.DeleteFunc(fits, func(f fit) bool { return f.tag != best.tag && isPage(f.tag) })
	}
	same := 0
	for _, f := range fits {
		if f.tag != best.tag && f.wrong == best.wrong && f.points == best.points {
			same++
		}
	}
	rivals := 0 // others with nothing against them
	for _, f := range fits {
		if f.tag != best.tag && f.wrong == 0 {
			rivals++
		}
	}
	switch {
	case best.wrong == 0 && rivals == 0 && best.points >= 2:
		return Found{Sure: Exact, Tag: best.tag}
	case best.wrong <= 2 && best.points > 0 && same == 0 && (rivals == 0 || clear(fits, best)):
		return Found{Sure: Likely, Tag: best.tag, Also: rivals}
	}
	return Found{Sure: Unknown, Also: same + 1}
}

// clear tells whether the best one is well ahead of the others.
func clear(fits []fit, best fit) bool {
	for _, f := range fits {
		if f.tag != best.tag && f.wrong <= best.wrong && f.points+3 > best.points {
			return false
		}
	}
	return true
}

// serves tells whether a plain file is the page at an address.
func serves(file, page string) bool {
	page = strings.Trim(page, "/")
	file = strings.TrimPrefix(file, "public/")
	return file == page || file == page+".html" || file == strings.TrimPrefix(page+"/index.html", "/")
}

// isPage tells whether a tag stands in a whole page, and not in a part or a template that others use.
func isPage(t *Tag) bool {
	for t.Up != nil {
		t = t.Up
	}
	return t.Name == "html"
}

var tokens = regexp.MustCompile(`[^\s"'` + "`" + `{}(),;$?&|+=<>]+`)
var literals = regexp.MustCompile("\"[^\"]*\"|'[^']*'|`[^`]*`")

// Attributes that frameworks and weft's own page helper add.
var added = regexp.MustCompile(`^(?:data-|aria-current$|style$|loading$|decoding$|fetchpriority$|srcset$|sizes$)`)

// What components of the common frameworks become.
var becomes = map[string]string{"Link": "a", "NextLink": "a", "NavLink": "a", "RouterLink": "a", "router-link": "a", "NuxtLink": "a", "Image": "img", "NuxtImg": "img", "Form": "form", "Script": "script"}

var renamed = map[string]string{"className": "class", "htmlFor": "for", "tabIndex": "tabindex", "readOnly": "readonly", "autoFocus": "autofocus", "autoComplete": "autocomplete", "maxLength": "maxlength", "minLength": "minlength", "srcSet": "srcset", "defaultValue": "value", "defaultChecked": "checked", "colSpan": "colspan", "rowSpan": "rowspan", "to": "href", "strokeWidth": "stroke-width", "strokeLinecap": "stroke-linecap", "strokeLinejoin": "stroke-linejoin", "crossOrigin": "crossorigin"}

// stands is the element that a tag becomes, "" if nobody can say.
func (t *Tag) becomes() (name string, other bool) {
	if !t.component() && becomes[t.Name] == "" {
		return t.Name, false
	}
	name = becomes[t.Name]
	if strings.HasPrefix(t.Name, "motion.") || strings.HasPrefix(t.Name, "svelte:") {
		name = t.Name[strings.IndexAny(t.Name, ".:")+1:]
	}
	return name, true
}

// look is what comparing a tag needs to know, worked out once.
type look struct {
	name  string   // the element that it becomes, "" if nobody can say
	other bool     // it has another name in the code
	part  bool     // it stands for something else than an element
	fixed []string // classes that are always there
	may   []string
	free  bool // the page may show classes that are not written here
}

func (t *Tag) look() *look {
	if t.ready.Load() {
		return &t.seen
	}
	t.once.Do(func() {
		t.seen.name, t.seen.other = t.becomes()
		t.seen.part = t.component()
		t.seen.free = t.Rest || t.seen.other
		for _, a := range t.Attrs {
			if a.Name != "class" && a.Name != "className" {
				continue
			}
			if a.Fixed {
				t.seen.fixed = append(t.seen.fixed, strings.Fields(a.Value)...)
				continue
			}
			if a.From > 0 && looksLikeText(t, a) {
				// "row {% if x %}big{% endif %}": words outside the marks are always there.
				out, in := split(a.Value)
				t.seen.fixed = append(t.seen.fixed, out...)
				t.seen.may = append(t.seen.may, in...)
				t.seen.free = t.seen.free || strings.Contains(a.Value, "{{") || strings.Contains(a.Value, "<%=") || strings.Contains(a.Value, "{")
				continue
			}
			for _, l := range literals.FindAllString(a.Value, -1) {
				t.seen.may = append(t.seen.may, tokens.FindAllString(l, -1)...)
			}
			t.seen.free = true
		}
		t.ready.Store(true)
	})
	return &t.seen
}

// alike compares one tag with one element, without what is around them.
func alike(t *Tag, e Element, most int) (points, wrong int, ok bool) {
	l := t.look()
	name, other := l.name, l.other
	if name == "" || !strings.EqualFold(name, e.Tag) {
		return 0, 0, false
	}
	stands := ""
	if other {
		stands = name
	}
	fixed, may, free := l.fixed, l.may, l.free
	for _, c := range fixed {
		if !slices.Contains(e.Classes, c) {
			return 0, 0, false
		}
		points += 2
	}
	has := map[string]bool{}
	for _, a := range t.Attrs {
		name := a.Name
		if n := renamed[name]; n != "" {
			name = n
		}
		has[name] = true
		if name != "class" {
			shown, there := e.Attrs[strings.ToLower(name)]
			switch {
			case strings.HasPrefix(name, "on") || name == "key" || name == "ref" || added.MatchString(name):
			case !a.Fixed:
				if there {
					points++
				} else if kindOf(t.File) == "html" && looksLikeText(t, a) && !strings.Contains(a.Value, "{%") {
					wrong++ // a template always writes it, a component may leave it out
				}
			case !there:
				if stands == "" && a.Value != "" && !changes[name] {
					wrong++
				}
			case clean(a.Value) == clean(shown), len(shown) >= 500 && strings.HasPrefix(a.Value, shown):
				points += 2
			case !changes[name]:
				return 0, 0, false
			}
			continue
		}
	}
	for _, c := range e.Classes {
		switch {
		case slices.Contains(fixed, c) || strings.HasPrefix(c, "svelte-"):
		case slices.Contains(may, c):
			points += 2
		case !free:
			wrong++
		}
	}
	for name := range e.Attrs {
		if !has[name] && !t.Rest && !added.MatchString(name) && stands == "" {
			wrong++
		}
	}

	text, says := "", false
	if e.note != nil {
		text, says = e.note.text, e.note.says
	} else {
		text = clean(e.Text)
		says = letters.MatchString(text)
	}
	for _, w := range t.Texts {
		if !strings.Contains(text, w) {
			wrong += 2
		} else {
			points += 2 + min(4, len(w)/8)
		}
	}
	if says && len(t.Texts) == 0 && !t.Says && !slices.ContainsFunc(t.Kids, func(k *Tag) bool { return see[k.Name] }) {
		wrong += 2
	}
	if wrong > most {
		return points, wrong, false
	}
	p, w := inside(t, e)
	return points + p, wrong + w, true
}

// alikeAgain is alike for the elements around others, which are compared with the same few tags each time.
func alikeAgain(t *Tag, e Element) (points, wrong int, ok bool) {
	if e.note == nil {
		return alike(t, e, math.MaxInt)
	}
	f, there := e.note.alike[t]
	if !there {
		if points, wrong, ok := alike(t, e, math.MaxInt); ok {
			f = fit{t, points, wrong}
		}
		e.note.alike[t] = f
	}
	return f.points, f.wrong, f.tag != nil
}

// inside compares what is in a tag with what is in an element.
func inside(t *Tag, e Element) (points, wrong int) {
	// Frameworks and extensions put things of their own into the whole page.
	if t.look().part || t.Name == "svg" || t.Name == "html" || t.Name == "body" || t.Name == "head" {
		return 0, 0
	}
	var kids map[string]int
	if e.note != nil {
		kids = e.note.kids
	} else {
		kids = tally(e.Kids)
	}
	used := map[string]int{}
	open := t.Vary || t.Says || t.Rest
	for _, k := range t.Kids {
		name := strings.ToLower(k.Name)
		if see[name] || k.look().part || strings.Contains(name, "-") {
			open = true
			continue
		}
		if used[name] < kids[name] {
			used[name]++
			points++
		} else if !t.Vary {
			wrong++
		}
	}
	if !open && len(e.Kids) > points {
		wrong++
	}
	return min(points, 4), min(wrong, 2)
}

// Attributes that a page changes while it is used.
var changes = map[string]bool{"value": true, "checked": true, "open": true, "src": true, "disabled": true, "selected": true, "aria-expanded": true, "aria-selected": true, "aria-current": true, "aria-hidden": true, "aria-pressed": true, "hidden": true, "tabindex": true}

// looksLikeText tells class="a {{ b }}" from className={a}.
func looksLikeText(t *Tag, a Attr) bool {
	return kindOf(t.File) == "html" && !strings.HasPrefix(a.Value, "'") && !strings.ContainsAny(a.Value, "?[") || strings.Contains(a.Value, "{%")
}

func kindOf(file string) string {
	if i := strings.LastIndexByte(file, '.'); i >= 0 {
		return kinds[strings.ToLower(file[i:])]
	}
	return ""
}

var code = regexp.MustCompile(`\{%.*?%\}|\{\{.*?\}\}|<%.*?%>|<\?.*?\?>|\{[^{}]*\}`)

// split gives the words of a class attribute that are always there, and those between {% if %} and {% endif %}.
func split(v string) (always, sometimes []string) {
	deep, at := 0, 0
	take := func(s string) {
		if deep > 0 {
			sometimes = append(sometimes, strings.Fields(s)...)
		} else {
			always = append(always, strings.Fields(s)...)
		}
	}
	for _, m := range code.FindAllStringIndex(v, -1) {
		s := v[at:m[0]]
		// A word that touches the code is only a part: card-{{ size }}.
		if m[0] > at && !strings.HasPrefix(v[m[0]:], "{%") {
			s = s[:strings.LastIndexAny(s, " \t\r\n")+1]
		}
		take(s)
		at = m[1]
		word := strings.TrimLeft(v[m[0]:m[1]], "{%<?-= ")
		if strings.HasPrefix(word, "if") || strings.HasPrefix(word, "for") || strings.HasPrefix(word, "unless") {
			deep++
		} else if strings.HasPrefix(word, "end") {
			deep = max(0, deep-1)
		} else if !strings.HasPrefix(v[m[0]:], "{%") {
			if i := strings.IndexAny(v[at:], " \t\r\n"); i >= 0 {
				at += i
			} else {
				at = len(v)
			}
		}
		for _, l := range literals.FindAllString(v[m[0]:m[1]], -1) {
			sometimes = append(sometimes, tokens.FindAllString(l, -1)...)
		}
	}
	take(v[at:])
	return always, sometimes
}

func compare(t *Tag, path []Element, most int) (fit, bool) {
	points, wrong, ok := alike(t, path[0], most)
	if !ok {
		return fit{}, false
	}
	f := fit{t, points, wrong}
	if own := path[0].Owners; len(own) > 0 && t.Owner != "" {
		// What a component of a library became was written in the component around that.
		i := slices.Index(own, t.Owner)
		if i == 0 || i > 0 && t.component() {
			f.points += 2
		} else {
			f.wrong++
		}
	}
	if files := path[0].Files; len(files) > 0 {
		if !slices.ContainsFunc(files, func(s string) bool { return isFile(s, t.File) }) {
			f.wrong++
		} else if isFile(files[0], t.File) {
			f.points++
		}
	}
	// The tags around it have to be the elements around it.
	if f.wrong > most {
		return f, false
	}
	at := 1
	whole := true // nothing between t and up that could add elements
	for up := t.Up; up != nil && at < len(path); up = up.Up {
		if up.look().part && becomes[up.Name] == "" || see[up.Name] {
			whole = false
			continue // it may show elements of its own around its children
		}
		found := false
		for i := at; i < len(path) && (i == at || !whole); i++ {
			if p, w, ok := alikeAgain(up, path[i]); ok && w <= 2 {
				f.points += min(2, p)
				if f.wrong += w; f.wrong > most {
					return f, false
				}
				at, found = i+1, true
				break
			}
		}
		if !found {
			f.wrong += 2
			break
		}
		whole = true
	}
	// Neighbours that are all written out keep their order.
	if t.Up != nil && !t.Up.Vary && !t.Up.Says && !see[t.Up.Name] && len(path) > 1 && (!t.Up.look().part || becomes[t.Up.Name] != "") {
		if t.Nth == path[0].Nth {
			f.points++
		} else {
			f.wrong++
		}
	}
	return f, f.wrong <= most
}

// Tags of frameworks that are not elements themselves.
var see = map[string]bool{"template": true, "slot": true}

func isFile(says, file string) bool {
	says = strings.ReplaceAll(says, "\\", "/")
	return says == file || strings.HasSuffix(says, "/"+file)
}
