package source

import (
	"strings"
	"testing"
)

const app = `export function Row({ name, big }) {
  return <li>{name}</li>;
}
export function List({ all, on }) {
  if (!all) return on ? <p>{on}</p> : <p>{all}</p>;
  return (
    <ul>
      <li>{all[0]}</li>
      {/* 😀 */ all.map((a) => <li>{a}</li>)}
    </ul>
  );
}
`

func TestWritten(t *testing.T) {
	place := func(code, tag string, nth int) (int, int) { // as JavaScript counts
		at := 0
		for ; ; nth-- {
			at += strings.Index(code[at:], tag)
			if nth == 0 {
				break
			}
			at++
		}
		line := strings.Count(code[:at], "\n")
		col := 1
		for _, r := range code[strings.LastIndexByte(code[:at], '\n')+1 : at] {
			col++
			if r > 0xffff {
				col++
			}
		}
		return line + 1, col
	}
	li := Element{Tag: "li", Text: "Oslo"}
	p := Element{Tag: "p", Text: "Oslo"}
	for _, c := range []struct {
		name, now, tag string
		e              Element
		nth            int
		sure           bool
		file           string
		want           string // what stands before the tag, or nothing if weft must not be sure
	}{
		{name: "one of three alike, after a sign of two units", now: app, tag: "<li>", nth: 2, e: li, sure: true, want: "=> "},
		{name: "another", now: app, tag: "<li>", nth: 1, e: li, sure: true, want: "<ul>\n      "},
		{name: "the outermost element of a component", now: app, tag: "<li>", nth: 0, e: li, want: "return "},
		{name: "one of two that a component can be", now: app, tag: "<p>", nth: 1, e: p},
		{name: "the same, as React made it last", now: app, tag: "<p>", nth: 1, e: p, sure: true, want: " : "},
		{name: "not the outermost, from an old place", now: app, tag: "<li>", nth: 1, e: li},
		{name: "lines came before it", now: "// one\n// two\n" + app, tag: "<li>", nth: 2, e: li, sure: true, want: "=> "},
		{name: "tags came before it", now: "const X = () => <b>x</b>;\n" + app, tag: "<li>", nth: 2, e: li, sure: true, want: "=> "},
		{name: "the same tag came beside it: it could be either", now: strings.Replace(app, "<li>{all[0]}</li>", "<li>{all[0]}</li><li>{all[0]}</li>", 1), tag: "<li>", nth: 1, e: li, sure: true},
		{name: "it says something else now", now: strings.Replace(app, "=> <li>", "=> <li id=\"a\">", 1), tag: "<li>", nth: 2, e: Element{Tag: "li", Text: "Oslo", Attrs: map[string]string{"id": "b"}}, sure: true},
		{name: "a file of a library", now: app, tag: "<li>", nth: 2, e: li, sure: true, file: "/app/node_modules/x/other.jsx"},
		{name: "another element", now: app, tag: "<li>", nth: 2, e: Element{Tag: "td", Text: "Oslo"}, sure: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.e
			line, col := place(app, c.tag, c.nth)
			if c.file == "" {
				c.file = "file:///home/me/app/src/app.jsx"
			}
			e.Made = []Made{{File: c.file, Line: line, Col: col, Sure: c.sure}}
			got := Sorted(append(Scan("app.jsx", "<td>no</td>"), Scan("src/app.jsx", c.now)...)).written(e, []string{app})
			if c.want == "" {
				if got != nil {
					t.Fatalf("weft is sure of line %d", got.Line)
				}
				return
			}
			if got == nil || got.File != "src/app.jsx" || !strings.HasSuffix(c.now[:got.From], c.want) {
				t.Fatalf("got %+v", got)
			}
		})
	}
	// The page can say anything.
	for _, m := range []Made{{File: "src/app.jsx", Line: 1 << 30, Col: 1}, {File: "src/app.jsx", Line: -1, Col: -5}, {File: "src/app.jsx", Line: 2, Col: 1 << 30}, {File: "src/app.jsx", Code: 7}, {File: "src/app.jsx", Code: -1}, {File: ""}} {
		m.Sure = true
		e := li
		e.Made = []Made{m}
		if got := Sorted(Scan("src/app.jsx", app)).written(e, []string{app}); got != nil {
			t.Fatalf("%+v: line %d", m, got.Line)
		}
	}
	// Older versions of React name the place itself.
	line, _ := place(app, "<li>", 2)
	tag := Scan("src/app.jsx", app)
	e := li
	e.Made = []Made{{File: "/home/me/app/src/app.jsx", Line: line, Col: tag[len(tag)-1].Col, Sure: true, Code: -1}}
	if got := Sorted(tag).Find("/", []Element{e}, app); got.Sure != Exact || got.Tag != tag[len(tag)-1] {
		t.Fatalf("got %+v", got)
	}
}
