package source

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Want is a change that a person made on the page.
type Want struct {
	Property string `json:"property"` // as in CSS: border-radius
	Value    string `json:"value"`    // 24px, #0b655e
	Variable string `json:"variable"` // the project's name for the value, if the person chose one: --brand
	Now      string `json:"now"`      // what the property is on the page without the change

	// The rule that decides the property now. The page says it.
	Inline   bool     `json:"inline"` // it is the element's own style attribute
	Selector string   `json:"selector"`
	Media    []string `json:"media"`
	Declared string   `json:"declared"` // the value in that rule
	Rem      float64  `json:"rem"`      // how many pixels a rem is on the page
	Others   int      `json:"others"`   // how many elements on the pages the rule styles besides the ones meant
	Wide     bool     `json:"wide"`     // the person said that those may change too
}

// Edit replaces the text between From and To of a file.
type Edit struct {
	File string
	From int
	To   int
	Text string
}

// No says why weft does not make a change by itself. An agent can still do it.
type No struct {
	Why    string
	Others int // more than 0: it could, but that many other elements would change as well
}

func (n No) Error() string { return n.Why }

// Plan finds the one place where a change belongs. The tag must be found exactly.
func (x *Index) Plan(tag *Tag, w Want) (Edit, error) {
	value, err := w.value()
	if err != nil {
		return Edit{}, err
	}
	switch {
	case w.Inline:
		return x.inline(tag, w, value)
	case w.Selector != "":
		if e, ok, err := x.utility(tag, w, value); ok || err != nil {
			return e, err
		}
		e, err := x.declared(tag, w, value)
		if err == errElsewhere && x.usesTailwind() {
			return x.addUtility(tag, w) // its base styles say how elements look without any class
		} else if err == errElsewhere {
			err = No{Why: "The rule “" + short60(w.Selector) + "” is not in a file of this project."}
		}
		return e, err
	}
	// Nothing sets it yet.
	if x.usesTailwind() {
		return x.addUtility(tag, w)
	}
	return x.addDeclaration(tag, w, value)
}

// Rule changes the one declaration of the style sheet rule that decides the property now. It is for elements whose place in
// the code is only likely: the rule is found by its selector, so the tag, if there is one, is only a hint. The rule must
// be in one file of the project, and styles no others, or weft leaves it to the agent.
func (x *Index) Rule(tag *Tag, w Want) (Edit, error) {
	value, err := w.value()
	if err != nil {
		return Edit{}, err
	}
	if w.Inline || w.Selector == "" || w.Property == "words" {
		return Edit{}, No{Why: "weft is not sure enough where this is in the code."}
	}
	e, err := x.declared(tag, w, value)
	if err == errElsewhere {
		err = No{Why: "The rule “" + short60(w.Selector) + "” is not in a file of this project."}
	}
	return e, err
}

var (
	length   = regexp.MustCompile(`^-?\d+(?:\.\d+)?(?:px|rem|em|%|vh|vw|ch)?$`)
	hex      = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
	variable = regexp.MustCompile(`^--[\w-]+$`)
	word     = regexp.MustCompile(`^[a-z-]+$`)
)

// Properties that weft changes by itself.
var known = map[string]string{
	"padding-inline": "length", "padding-block": "length",
	"width": "length", "height": "length", "border-radius": "length", "gap": "length", "padding": "length", "font-size": "length", "border-width": "length",
	"font-weight": "number", "background-color": "colour", "color": "colour", "border-color": "colour", "text-align": "word", "border-style": "word",
}

func (w Want) value() (string, error) {
	kind := known[w.Property]
	if w.Variable != "" && variable.MatchString(w.Variable) && kind != "" {
		return "var(" + w.Variable + ")", nil
	}
	if kind == "length" && length.MatchString(w.Value) || kind == "colour" && hex.MatchString(w.Value) || kind == "number" && length.MatchString(w.Value) || kind == "word" && word.MatchString(w.Value) {
		return w.Value, nil
	}
	if w.Value == "auto" && (w.Property == "width" || w.Property == "height") || w.Value == "transparent" && kind == "colour" {
		return w.Value, nil
	}
	return "", No{Why: "weft can't write this value by itself."}
}

func (x *Index) read(file string) (string, error) {
	b, err := os.ReadFile(filepath.Join(x.Dir, filepath.FromSlash(file)))
	return string(b), err
}

// ---- The style attribute.

var (
	jsxStyleCache sync.Map
	jsxPaddingRe  = regexp.MustCompile(`(?:^|[{,\s])["']?padding["']?\s*:\s*("[^"]*"|'[^']*'|\d+(?:\.\d+)?)\s*(?:[,}]|$)`)
	unescapeRe    = regexp.MustCompile(`\\(.)`)
	nonSpaceRe    = regexp.MustCompile(`\S+`)
)

func jsxStyleRe(key string) *regexp.Regexp {
	if re, ok := jsxStyleCache.Load(key); ok {
		return re.(*regexp.Regexp)
	}
	re := regexp.MustCompile(`(?:^|[{,\s])["']?` + key + `["']?\s*:\s*(?:"([^"]*)"|'([^']*)'|(-?\d+(?:\.\d+)?))\s*(?:[,}]|$)`)
	jsxStyleCache.Store(key, re)
	return re
}

func (x *Index) inline(tag *Tag, w Want, value string) (Edit, error) {
	a := tag.Attr("style")
	if a == nil {
		return Edit{}, No{Why: "The style is set by a script, not in the markup."}
	}
	if kindOf(tag.File) == "jsx" {
		// style={{ width: 20, color: "red" }}
		key := camel(w.Property)
		m := jsxStyleRe(key).FindAllStringSubmatchIndex(a.Value, -1)
		if len(m) == 0 && paddings[w.Property] != nil {
			// padding: "0 20px", or padding: 20
			m = jsxPaddingRe.FindAllStringSubmatchIndex(a.Value, -1)
			if len(m) == 1 {
				old := a.Value[m[0][2]:m[0][3]]
				if quoted := strings.Trim(old, `"'`); quoted != old {
					old = quoted
				} else {
					old += "px"
				}
				if all, ok := w.side(old, value); ok {
					return Edit{tag.File, a.From + m[0][2], a.From + m[0][3], strconv.Quote(all)}, nil
				}
			}
		}
		if len(m) != 1 {
			return Edit{}, No{Why: "The style is worked out in the code."}
		}
		for i := 2; i < 8; i += 2 {
			if from, to := m[0][i], m[0][i+1]; from >= 0 {
				if i == 6 {
					value = `"` + value + `"`
					if n, ok := strings.CutSuffix(value, `px"`); ok {
						value = n[1:]
					}
				}
				return Edit{tag.File, a.From + from, a.From + to, value}, nil
			}
		}
	}
	if !a.Fixed {
		return Edit{}, No{Why: "The style is worked out in the code."}
	}
	rules := parseCSS(tag.File, "x{"+a.Value+"}", a.From-2)
	return pick(rules[0].decls, a.Value, a.From, w, value)
}

func camel(s string) string {
	parts := strings.Split(s, "-")
	for i := 1; i < len(parts); i++ {
		parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
	}
	return strings.Join(parts, "")
}

// Shorthands that can hold a property.
var short = map[string][]string{
	"background-color": {"background"}, "border-width": {"border"}, "border-color": {"border"}, "border-style": {"border"}, "font-size": {"font"}, "font-weight": {"font"},
	"width": {"inline-size"}, "height": {"block-size"}, "gap": {"grid-gap"},
}

var sides = regexp.MustCompile(`^border-(?:top|right|bottom|left|inline|block)$`)

var token = regexp.MustCompile(`(?:[a-zA-Z-]+\((?:[^()]|\([^()]*\))*\)|[^\s/,]+)`)

// pick finds the last declaration of the property, or the part of a shorthand that means it. The text starts at base.
func pick(list []decl, text string, base int, w Want, value string) (Edit, error) {
	for i := len(list) - 1; i >= 0; i-- {
		d := list[i]
		if d.prop == w.Property {
			from, to := d.from, d.to
			old := text[from-base : to-base]
			if j := strings.Index(old, "!important"); j >= 0 {
				to = from + len(strings.TrimRight(old[:j], " "))
			}
			return Edit{d.file, from, to, w.unit(text[from-base:to-base], value)}, nil
		}
		if own := paddings[w.Property]; own != nil {
			if slices.Contains(own, d.prop) {
				return Edit{}, No{Why: "The sides are set one by one."}
			}
			if d.prop != "padding" {
				continue
			}
			from, to := d.from, d.to
			if j := strings.Index(text[from-base:to-base], "!important"); j >= 0 {
				to = from + len(strings.TrimRight(text[from-base:from-base+j], " "))
			}
			if all, ok := w.side(text[from-base:to-base], value); ok {
				return Edit{d.file, from, to, all}, nil
			}
			return Edit{}, No{Why: "“padding: " + text[from-base:to-base] + "” is worked out in the code."}
		}
		if !slices.Contains(short[w.Property], d.prop) {
			// border-top-width decides a part of it.
			if sides.MatchString(d.prop) && strings.HasPrefix(w.Property, "border-") && w.Property != "border-radius" || strings.HasPrefix(d.prop, w.Property+"-") && w.Property != "font-size" || strings.HasPrefix(d.prop, "border-") && strings.HasSuffix(w.Property, d.prop[strings.LastIndexByte(d.prop, '-'):]) && strings.HasPrefix(w.Property, "border-") {
				return Edit{}, No{Why: "The sides are set one by one."}
			}
			continue
		}
		var fits [][]int
		old := text[d.from-base : d.to-base]
		for _, m := range token.FindAllStringIndex(old, -1) {
			if means(w.Property, old[m[0]:m[1]]) {
				fits = append(fits, m)
			}
		}
		if len(fits) != 1 {
			return Edit{}, No{Why: "“" + d.prop + ": " + old + "” sets several things at once."}
		}
		return Edit{d.file, d.from + fits[0][0], d.from + fits[0][1], w.unit(old[fits[0][0]:fits[0][1]], value)}, nil
	}
	return Edit{}, No{Why: "weft did not find where it is set."}
}

var paddings = map[string][]string{
	"padding-inline": {"padding-left", "padding-right", "padding-inline-start", "padding-inline-end"},
	"padding-block":  {"padding-top", "padding-bottom", "padding-block-start", "padding-block-end"},
}

// side changes two sides that face each other in the short form: top, right, bottom, left. The others stay as they are written.
func (w Want) side(old, value string) (string, bool) {
	p := token.FindAllString(old, -1)
	if len(p) == 0 || len(p) > 4 || strings.Join(p, " ") != strings.Join(strings.Fields(old), " ") || len(p) == 1 && strings.HasPrefix(p[0], "var(") {
		return "", false // one variable can hold several sides
	}
	for i := len(p); i < 4; i++ {
		p = append(p, p[max(0, i-2)])
	}
	at := 0
	if w.Property == "padding-inline" {
		at = 1
	}
	p[at] = w.unit(p[at], value)
	p[at+2] = p[at]
	switch {
	case p[1] == p[3] && p[0] == p[2] && p[0] == p[1]:
		p = p[:1]
	case p[1] == p[3] && p[0] == p[2]:
		p = p[:2]
	case p[1] == p[3]:
		p = p[:3]
	}
	return strings.Join(p, " "), true
}

// unit writes a size as the code did it before: in rem, if it was one.
func (w Want) unit(old, value string) string {
	px, ok := strings.CutSuffix(value, "px")
	n, err := strconv.ParseFloat(px, 64)
	if !ok || err != nil || w.Rem <= 0 || !length.MatchString(old) || !strings.HasSuffix(old, "rem") {
		return value
	}
	return strconv.FormatFloat(math.Round(n/w.Rem*10000)/10000, 'f', -1, 64) + "rem"
}

var colourish = regexp.MustCompile(`^(?:#[0-9a-fA-F]{3,8}|(?:rgb|rgba|hsl|hsla|oklch|oklab|lab|lch|hwb|color|color-mix)\(.*\))$`)

var lines = map[string]bool{"solid": true, "dashed": true, "dotted": true, "double": true, "none": true, "groove": true, "ridge": true, "inset": true, "outset": true, "hidden": true}

// means tells whether a part of a shorthand is the one for a property.
func means(property, s string) bool {
	switch property {
	case "background-color":
		return colourish.MatchString(s) || strings.HasPrefix(s, "var(") || names[strings.ToLower(s)]
	case "border-color":
		return colourish.MatchString(s) || strings.HasPrefix(s, "var(") || names[strings.ToLower(s)]
	case "border-width", "font-size":
		return length.MatchString(s) && (s == "0" || strings.Trim(s, "0123456789.-") != "")
	case "border-style":
		return lines[s]
	case "font-weight":
		return s == "bold" || s == "bolder" || s == "lighter" || (len(s) == 3 && s[0] >= '1' && s[0] <= '9' && s[1] == '0' && s[2] == '0')
	}
	return false
}

var names = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Fields("transparent currentcolor black white red green blue yellow orange purple pink brown gray grey silver navy teal olive maroon lime aqua cyan magenta fuchsia gold beige ivory coral salmon tomato crimson indigo violet plum orchid khaki lavender tan wheat linen snow azure mintcream aliceblue ghostwhite whitesmoke seashell gainsboro lightgray lightgrey darkgray darkgrey dimgray dimgrey slategray slategrey lightblue skyblue steelblue royalblue dodgerblue darkblue midnightblue lightgreen darkgreen seagreen forestgreen darkred firebrick darkorange rebeccapurple") {
		m[n] = true
	}
	return m
}()

// ---- Rules in style sheets.

func (x *Index) rules() (map[string]string, []rule, error) {
	files, err := x.Files()
	if err != nil {
		return nil, nil, err
	}
	texts := map[string]string{}
	var all []rule
	for _, f := range files {
		if !sheetKind(f) && kindOf(f) != "html" || strings.HasSuffix(f, ".min.css") {
			continue
		}
		info, err := os.Lstat(filepath.Join(x.Dir, filepath.FromSlash(f)))
		if err != nil || !info.Mode().IsRegular() || info.Size() > tooLarge {
			continue
		}
		text, err := x.read(f)
		if err != nil {
			continue
		}
		if r := scanCSS(f, text); len(r) > 0 {
			texts[f] = text
			all = append(all, r...)
		}
	}
	return texts, all, nil
}

func same(r rule, selector string, media []string) bool {
	if len(r.media) != len(media) {
		return false
	}
	for i := range media {
		if Condition(media[i]) != r.media[i] {
			return false
		}
	}
	s := Selector(selector)
	return r.selector == s || strings.Contains(r.file, ".module.") && r.selector == plainSelector(s)
}

var errElsewhere = errors.New("the rule is not in the project")

func (x *Index) declared(tag *Tag, w Want, value string) (Edit, error) {
	texts, rules, err := x.rules()
	if err != nil {
		return Edit{}, err
	}
	var found []Edit
	var files []string
	no := errElsewhere
	for _, r := range rules {
		if !same(r, w.Selector, w.Media) {
			continue
		}
		e, err := pick(r.decls, texts[r.file], 0, w, value)
		if err != nil {
			if !strings.Contains(err.Error(), "did not find") {
				no = err
			}
			continue
		}
		// Of several rules alike in one file, the last one counts.
		if n := len(files); n > 0 && files[n-1] == r.file {
			found[n-1] = e
			continue
		}
		found, files = append(found, e), append(files, r.file)
	}
	// Vue and Svelte mark the styles that belong to one component. The outermost tag of a component in Vue also has
	// the mark of the one around it, so there it stays open.
	if tag != nil {
		if i := slices.Index(files, tag.File); i >= 0 && len(files) > 1 && marked.MatchString(w.Selector) && tag.Up != nil && (tag.Up.Name != "template" || tag.Up.Up != nil) {
			found, files = found[i:i+1], files[i:i+1]
		}
	}
	switch {
	case len(found) == 0:
		return Edit{}, no
	case len(found) > 1:
		return Edit{}, No{Why: "“" + short60(w.Selector) + "” stands in several files: " + strings.Join(files, ", ") + "."}
	case w.Others > 0 && !w.Wide:
		return Edit{}, No{Why: fmt.Sprintf("The rule “%s” in %s also styles %s.", short60(w.Selector), files[0], others(w.Others)), Others: w.Others}
	}
	return found[0], nil
}

func others(n int) string {
	if n == 1 {
		return "1 other element"
	}
	return strconv.Itoa(n) + " other elements"
}

func short60(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}

// addDeclaration adds the property to the rule of a class that the tag has.
func (x *Index) addDeclaration(tag *Tag, w Want, value string) (Edit, error) {
	none := No{Why: "The element has no style of its own that weft could add this to."}
	class := tag.Class()
	if class == nil || !class.Fixed {
		return Edit{}, none
	}
	texts, rules, err := x.rules()
	if err != nil {
		return Edit{}, err
	}
	var fits []rule
	for _, c := range strings.Fields(class.Value) {
		for _, r := range rules {
			if len(r.media) == 0 && r.selector == "."+c {
				fits = append(fits, r)
			}
		}
	}
	if len(fits) != 1 || fits[0].bare {
		return Edit{}, none
	}
	r := fits[0]
	if w.Others > 0 && !w.Wide {
		return Edit{}, No{Why: fmt.Sprintf("The rule “%s” in %s also styles %s.", r.selector, r.file, others(w.Others)), Others: w.Others}
	}
	// Written like the declaration before it: on the same line, or on one of its own.
	text := texts[r.file]
	last := r.decls[len(r.decls)-1]
	line := text[strings.LastIndexByte(text[:last.from], '\n')+1 : last.from]
	between := " "
	if indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]; !strings.Contains(line, "{") && !strings.Contains(line, ";") {
		between = "\n" + indent
	}
	return Edit{r.file, r.end, r.end, ";" + between + w.Property + ": " + value}, nil
}

// ---- Classes that stand for one style each, such as Tailwind's.

type family struct {
	start string         // bg-
	own   *regexp.Regexp // the classes of the family
	exact map[string]string
}

var steps = `(?:\d+(?:\.\d+)?|px|\d+/\d+|full|screen|auto|fit|min|max|\[[^\]]+\]|\([^)]+\))`
var tone = `(?:[a-z]+-\d{2,3}|black|white|transparent|current|inherit|[a-z][a-z0-9-]*|\[[^\]]+\]|\([^)]+\))(?:/[\w.\[\]%]+)?`

var families = map[string]family{
	"width":            {start: "w-", own: regexp.MustCompile(`^w-` + steps + `$`), exact: map[string]string{"auto": "w-auto"}},
	"height":           {start: "h-", own: regexp.MustCompile(`^h-` + steps + `$`), exact: map[string]string{"auto": "h-auto"}},
	"padding-inline":   {start: "px-", own: regexp.MustCompile(`^px-` + steps + `$`)},
	"padding-block":    {start: "py-", own: regexp.MustCompile(`^py-` + steps + `$`)},
	"gap":              {start: "gap-", own: regexp.MustCompile(`^gap-` + steps + `$`)},
	"padding":          {start: "p-", own: regexp.MustCompile(`^p-` + steps + `$`)},
	"border-radius":    {start: "rounded-", own: regexp.MustCompile(`^rounded(?:-(?:none|xs|sm|md|lg|xl|2xl|3xl|4xl|full|\[[^\]]+\]|\([^)]+\)))?$`), exact: map[string]string{"0px": "rounded-none"}},
	"font-size":        {start: "text-", own: regexp.MustCompile(`^text-(?:xs|sm|base|lg|xl|\dxl|\[[^\]]+\]|\([^)]+\))(?:/\S+)?$`)},
	"font-weight":      {start: "font-", own: regexp.MustCompile(`^font-(?:thin|extralight|light|normal|medium|semibold|bold|extrabold|black|\[\d+\])$`), exact: map[string]string{"400": "font-normal", "500": "font-medium", "600": "font-semibold", "700": "font-bold", "300": "font-light", "800": "font-extrabold"}},
	"text-align":       {start: "text-", own: regexp.MustCompile(`^text-(?:left|center|right|justify|start|end)$`), exact: map[string]string{"left": "text-left", "center": "text-center", "right": "text-right", "justify": "text-justify"}},
	"background-color": {start: "bg-", own: regexp.MustCompile(`^bg-` + tone + `$`), exact: map[string]string{"transparent": "bg-transparent"}},
	"color":            {start: "text-", own: regexp.MustCompile(`^text-` + tone + `$`)},
	"border-color":     {start: "border-", own: regexp.MustCompile(`^border-` + tone + `$`)},
	"border-width":     {start: "border-", own: regexp.MustCompile(`^border(?:-(?:\d+|\[[^\]]+\]))?$`), exact: map[string]string{"1px": "border", "0px": "border-0", "2px": "border-2", "4px": "border-4"}},
}

// write gives the class for a value.
func (f family) write(w Want) string {
	if c := f.exact[w.Value]; c != "" && w.Variable == "" {
		return c
	}
	if name, ok := strings.CutPrefix(w.Variable, "--color-"); ok && known[w.Property] == "colour" {
		return f.start + name // a colour of the theme has classes of its own
	}
	if w.Variable != "" {
		if known[w.Property] == "colour" {
			return f.start + "[" + "var(" + w.Variable + ")]"
		}
		return f.start + "[length:var(" + w.Variable + ")]"
	}
	// The usual steps are 4 px each, and quarters of them.
	if px, ok := strings.CutSuffix(w.Value, "px"); ok && (w.Property == "width" || w.Property == "height" || w.Property == "gap" || strings.HasPrefix(w.Property, "padding")) {
		if n, err := strconv.ParseFloat(px, 64); err == nil && math.Mod(n, 4) == 0 && n >= 0 && n <= 96 {
			return f.start + strconv.Itoa(int(n/4))
		}
	}
	return f.start + "[" + w.Value + "]"
}

var one = regexp.MustCompile(`^\.((?:\\.|[\w-])+)$`)

// utility replaces the class that sets the property now. ok is false if the rule is none of that kind.
func (x *Index) utility(tag *Tag, w Want, _ string) (Edit, bool, error) {
	m := one.FindStringSubmatch(marked.ReplaceAllString(w.Selector, ""))
	f, has := families[w.Property]
	if m == nil || !has || !x.usesTailwind() {
		return Edit{}, false, nil
	}
	class := unescapeRe.ReplaceAllString(m[1], "$1")
	if len(w.Media) > 0 || !f.own.MatchString(class) {
		if !strings.Contains(class, ":") && !f.own.MatchString(class) {
			return Edit{}, false, nil // a class of the project
		}
		return Edit{}, true, No{Why: "“" + class + "” sets it, and only in some cases."}
	}
	// A rule of the project can look like one: .p-4 { ... }
	if _, rules, err := x.rules(); err != nil || slices.ContainsFunc(rules, func(r rule) bool { return r.selector == Selector(w.Selector) }) {
		return Edit{}, false, err
	}
	a := tag.Class()
	if a == nil || !a.Fixed {
		return Edit{}, true, No{Why: "The classes are worked out in the code."}
	}
	var at [][]int
	for _, p := range nonSpaceRe.FindAllStringIndex(a.Value, -1) {
		if a.Value[p[0]:p[1]] == class {
			at = append(at, p)
		}
	}
	if len(at) != 1 {
		return Edit{}, true, No{Why: "“" + class + "” does not come from this tag."}
	}
	return Edit{tag.File, a.From + at[0][0], a.From + at[0][1], f.write(w)}, true, nil
}

var imports = regexp.MustCompile(`@import\s+(?:url\()?["']tailwindcss|@tailwind\s`)

func (x *Index) usesTailwind() bool {
	files, err := x.Files()
	if err != nil {
		return false
	}
	for _, f := range files {
		base := filepath.Base(f)
		if strings.HasPrefix(base, "tailwind.config.") {
			return true
		}
		if sheetKind(f) {
			if text, err := x.read(f); err == nil && len(text) < tooLarge && imports.MatchString(text) {
				return true
			}
		}
	}
	return false
}

func (x *Index) addUtility(tag *Tag, w Want) (Edit, error) {
	f, ok := families[w.Property]
	if !ok {
		return Edit{}, No{Why: "weft has no class for this."}
	}
	class := f.write(w)
	if a := tag.Class(); a != nil {
		if !a.Fixed || a.From == 0 {
			return Edit{}, No{Why: "The classes are worked out in the code."}
		}
		end := a.From + len(strings.TrimRight(a.Value, " \t\r\n"))
		if strings.TrimSpace(a.Value) != "" {
			class = " " + class
		}
		return Edit{tag.File, end, end, class}, nil
	}
	if tag.Rest || tag.component() {
		return Edit{}, No{Why: "The classes of this element come from somewhere else."}
	}
	name := "class"
	if kindOf(tag.File) == "jsx" {
		name = "className"
	}
	at := tag.From + 1 + len(tag.Name)
	return Edit{tag.File, at, at, " " + name + `="` + class + `"`}, nil
}
