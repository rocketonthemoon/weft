package source

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// Made is where a page says that a tag was written.
type Made struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`  // from 1, in the units of JavaScript
	Sure bool   `json:"sure"` // it is the place of now, not only the one where the element was first made
	Code int    `json:"code"` // the file as it was then, or -1
}

// written gives the tag that a page says it made the element of. It is nil when anything speaks against that: the
// file may have changed since then, and a wrong place would change the wrong code.
func written(tags []*Tag, e Element, codes []string) *Tag {
	for _, m := range e.Made {
		var now []*Tag // of that file
		for _, t := range tags {
			if isFile(m.File, t.File) && (len(now) == 0 || len(t.File) >= len(now[0].File)) {
				if len(now) > 0 && t.File != now[0].File {
					now = nil // src/a.jsx ends like a.jsx too
				}
				now = append(now, t)
			}
		}
		if len(now) == 0 {
			continue // of a library
		}
		t := now[0]
		if m.Code >= 0 {
			if m.Code >= len(codes) {
				return nil
			}
			t = since(Scan(now[0].File, codes[m.Code]), now, offset(codes[m.Code], m.Line, m.Col))
		} else if i := slices.IndexFunc(now, func(t *Tag) bool { return t.Line == m.Line && t.Col == m.Col }); i >= 0 {
			t = now[i]
		} else {
			return nil
		}
		if t == nil {
			return nil
		}
		if _, _, ok := alike(t, e); !ok {
			if t.component() {
				continue // a component of the project, whose own tag was not found
			}
			return nil
		}
		// "a ? <p/> : <p/>" becomes the same element, which keeps the first place.
		if !m.Sure && (t.Up != nil || t.Owner == "" || slices.ContainsFunc(now, func(o *Tag) bool {
			return o != t && o.Up == nil && o.Owner == t.Owner && o.Name == t.Name
		})) {
			return nil
		}
		return t
	}
	return nil
}

// since finds the tag at a place of the old file in the new one.
func since(old, now []*Tag, at int) *Tag {
	i := -1
	for n, t := range old {
		if t.From <= at && at < t.To {
			i = n // the innermost one comes last
		}
	}
	if i < 0 {
		return nil
	}
	name := func(a, b *Tag) bool { return a.Name == b.Name }
	if slices.EqualFunc(old, now, name) {
		return now[i]
	}
	// Tags came or went. Those before the first change and after the last one are still the same.
	same := func(a, b *Tag) bool {
		return a.Name == b.Name && slices.EqualFunc(a.Attrs, b.Attrs, func(x, y Attr) bool { return x.Name == y.Name && x.Value == y.Value }) && slices.Equal(a.Texts, b.Texts)
	}
	before, after := 0, 0
	for before < min(len(old), len(now)) && same(old[before], now[before]) {
		before++
	}
	for after < min(len(old), len(now)) && same(old[len(old)-1-after], now[len(now)-1-after]) {
		after++
	}
	first, last := i < before, len(old)-1-i < after
	switch {
	case first && last: // one of several that are written the same: which one came is not known
		return nil
	case first:
		return now[i]
	case last:
		return now[len(now)-len(old)+i]
	}
	return nil
}

// offset finds a line and a column, as JavaScript counts them.
func offset(text string, line, col int) int {
	at := 0
	for ; line > 1; line-- {
		n := strings.IndexByte(text[at:], '\n')
		if n < 0 {
			return -1
		}
		at += n + 1
	}
	for ; col > 1 && at < len(text) && text[at] != '\n'; col-- {
		r, n := utf8.DecodeRuneInString(text[at:])
		if r > 0xffff {
			col--
		}
		at += n
	}
	return at
}
