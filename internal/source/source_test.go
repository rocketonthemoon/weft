package source

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func project(t *testing.T, files map[string]string) *Index {
	t.Helper()
	dir := t.TempDir()
	var names []string
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return &Index{Dir: dir, Files: func() ([]string, error) { return names, nil }}
}

func words(tags []*Tag) string {
	var out []string
	for _, t := range tags {
		up := "-"
		if t.Up != nil {
			up = t.Up.Name
		}
		out = append(out, t.Name+"<"+up)
	}
	return strings.Join(out, " ")
}

func TestScanJSX(t *testing.T) {
	tags := Scan("a.tsx", `// <no>
import x from "y";
const less = a <b && c> d, s = "<no>", r = useState<string>("<no>");
function pick<T,>(v: T) { return v as Array<T>; }
export function Row({ a }: Props) {
  return (
    <Link href={`+"`/t/${a.id}`"+`} className="trip big" {...rest}>
      {/* <no/> */}
      <b title='it&apos;s'>{a.from} to you</b>
      {a.items.map((i) => <li key={i}>{i > 3 ? <em>don't</em> : "x"}</li>)}
      <><i /> <motion.div className={"one"} /></>
    </Link>
  );
}
const Other = () => <p>{"Fixed text"}</p>;
`)
	if got := words(tags); got != "Link<- b<Link li<Link em<li i<Link motion.div<Link p<-" {
		t.Fatal(got)
	}
	link, b, p := tags[0], tags[1], tags[6]
	if link.Owner != "Row" || p.Owner != "Other" || !link.Rest || !link.Vary || link.Line != 7 || link.Col != 5 {
		t.Errorf("%+v", link)
	}
	if c := link.Class(); !c.Fixed || c.Value != "trip big" || link.Attr("href").Fixed {
		t.Errorf("%+v", c)
	}
	if !b.Says || len(b.Texts) != 1 || b.Texts[0] != "to you" || p.Texts[0] != "Fixed text" || !tags[5].Class().Fixed {
		t.Errorf("%+v %+v", b, p)
	}
}

func TestScanMarkup(t *testing.T) {
	tags := Scan("a.html", `<!doctype html><script>"<no>"</script><!-- <no> --><ul class="a {% if x %}on{% else %}off{% endif %} b-{{ n }}">
{% for i in list %}<li>{{ i }}<li>two{% endfor %}</ul><img src=x><p>one<p>two<br>three`)
	if got := words(tags); got != "script<- ul<- li<ul li<ul img<- p<- p<- br<p" {
		t.Fatal(got)
	}
	ul := tags[1]
	if ul.Class().Fixed || !ul.Vary {
		t.Errorf("%+v", ul)
	}
	always, sometimes := split(ul.Class().Value)
	if strings.Join(always, " ") != "a" || strings.Join(sometimes, " ") != "on off" {
		t.Error(always, sometimes)
	}
	tags = Scan("a.svelte", `<script>let a = "<no>"</script>{#each list as x (x.id)}<Row {x} class="r {x.big ? 'big' : ''}" on:click={() => go("<no>")} />{/each}<b class:hot={y} {...z}>{x}</b>`)
	if got := words(tags); got != "script<- Row<- b<-" || !tags[2].Rest || !tags[2].Says {
		t.Error(got, tags[2])
	}
	tags = Scan("a.vue", `<template><div :class="['x', y]" v-if="z" @click="a > b"><slot name="n"/>{{ t }}</div></template><style>.x{}</style>`)
	if got := words(tags); !strings.HasPrefix(got, "template<- div<template slot<div") {
		t.Error(got)
	}
}

func TestFind(t *testing.T) {
	x := project(t, map[string]string{
		"list.jsx": `export function List({ rows }) { return <ul className="list">{rows.map((r) => <li key={r}><a href={r} className="row">{r}</a></li>)}</ul>; }`,
		"nav.jsx":  `export function Nav() { return <nav><a href="/">Home</a><a href="/help">Help</a></nav>; }`,
		"twin.jsx": `export function A() { return <div className="card"><p>{x}</p></div>; } export function B() { return <div className="card"><p>{x}</p></div>; }`,
	})
	tags, err := x.Tags()
	if err != nil {
		t.Fatal(err)
	}
	body := Element{Tag: "body"}
	find := func(path ...Element) string {
		f := Sorted(tags).Find("/", append(path, body))
		if f.Tag == nil {
			return string(f.Sure)
		}
		return string(f.Sure) + " " + f.Tag.File + " " + f.Tag.Name + " " + f.Tag.Owner
	}
	ul := Element{Tag: "ul", Classes: []string{"list"}, Kids: []string{"li"}}
	li := Element{Tag: "li", Kids: []string{"a"}}
	for _, c := range []struct{ got, want string }{
		{find(Element{Tag: "a", Classes: []string{"row"}, Attrs: map[string]string{"href": "x"}, Text: "x"}, li, ul), "exact list.jsx a List"},
		{find(Element{Tag: "a", Attrs: map[string]string{"href": "/help"}, Text: "Help", Nth: 1}, Element{Tag: "nav", Kids: []string{"a", "a"}}), "exact nav.jsx a Nav"},
		{find(Element{Tag: "div", Classes: []string{"card"}, Kids: []string{"p"}}), "unknown"},
		{find(Element{Tag: "div", Classes: []string{"card"}, Kids: []string{"p"}, Owners: []string{"B"}}), "exact twin.jsx div B"},
		{find(Element{Tag: "section", Classes: []string{"other"}}), "unknown"},
		{find(Element{Tag: "a", Attrs: map[string]string{"href": "/away"}, Text: "Away"}), "unknown"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

func TestPlan(t *testing.T) {
	css := `/* .trip { gap: 1px } */
.trip { display: flex; gap: 14px; border: 1px solid #d5dfe2; padding: 0 20px; border-radius: 12px }
.wide {
  color: red;
  background: url("data:a;b") no-repeat #fff;
}
@media (min-width: 600px) { .trip { gap: 20px; } }
.tall { height: 3rem; }
.pad { padding: 1rem 20px 2px !important }
.odd { padding: 4px; padding-left: 9px }
.card { .title { font: 600 20px/1.2 serif; } &:hover { color: blue } }
`
	plain := project(t, map[string]string{"app.css": css, "a.jsx": `const A = () => <div className="trip" style={{ width: 20, height: "3em" }}><p className="wide">x</p><i style={z} /></div>;`, "e.jsx": `const E = () => <p style={{ padding: "0 20px" }}><b style={{ padding: 20, gap: 1 }}>x</b></p>;`, "b.html": `<p style="color: red; width: 10px">x</p>`, "c.vue": "<template><div><h3 class=\"t\">x</h3></div></template><style scoped>h3 { gap: 1px }</style>", "d.vue": "<template><h3>y</h3></template><style scoped>h3 { gap: 5px }</style>", "a.module.css": ".row { gap: 2px }"})
	tail := project(t, map[string]string{"app.css": `@import "tailwindcss"; .mine { gap: 3px }`, "a.jsx": "const A = () => <div className=\"flex rounded-xl px-5 bg-surface/50 h-[68px]\"><p>x</p><b className={`gap-2 ${y}`} /><Box /></div>;"})
	for _, c := range []struct {
		x    *Index
		file string
		tag  int
		w    Want
		want string // the changed part of the file, or the reason
	}{
		{plain, "a.jsx", 0, Want{Property: "border-radius", Value: "24px", Selector: ".trip"}, "border-radius: 24px }"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "8px", Selector: ".trip"}, "display: flex; gap: 8px; border"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "8px", Selector: ".trip", Media: []string{"(min-width: 600px)"}}, "600px) { .trip { gap: 8px; }"},
		{plain, "a.jsx", 0, Want{Property: "border-color", Value: "#000", Selector: ".trip"}, "border: 1px solid #000;"},
		{plain, "a.jsx", 0, Want{Property: "border-width", Value: "3px", Selector: ".trip"}, "border: 3px solid"},
		{plain, "a.jsx", 0, Want{Property: "background-color", Variable: "--brand", Selector: ".wide"}, `url("data:a;b") no-repeat var(--brand);`},
		{plain, "a.jsx", 0, Want{Property: "font-size", Value: "22px", Selector: ".card .title"}, "font: 600 22px/1.2 serif"},
		{plain, "a.jsx", 0, Want{Property: "color", Value: "#111", Selector: ".card:hover"}, "&:hover { color: #111 }"},
		{plain, "a.jsx", 0, Want{Property: "color", Value: "#111", Selector: ".wide.svelte-1abc2"}, "color: #111;\n"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "4px", Selector: ".a-module__x1y2z__row"}, "is not in a file"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "4px", Selector: "._row_1abcd_3"}, ".row { gap: 4px }"},
		{plain, "a.jsx", 0, Want{Property: "height", Value: "40px", Selector: ".tall", Rem: 16}, "height: 2.5rem;"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "4px", Selector: ".trip", Others: 2}, "also styles 2 other elements"},
		{plain, "a.jsx", 0, Want{Property: "gap", Value: "4px", Selector: ".trip", Others: 2, Wide: true}, "gap: 4px;"},
		{plain, "a.jsx", 0, Want{Property: "color", Value: "red; } body { display: none", Selector: ".trip"}, "can't write this value"},
		{plain, "a.jsx", 0, Want{Property: "width", Value: "40px", Inline: true}, `width: 40, height`},
		{plain, "a.jsx", 0, Want{Property: "height", Value: "40px", Inline: true}, `height: "40px"`},
		{plain, "a.jsx", 2, Want{Property: "height", Value: "40px", Inline: true}, "worked out in the code"},
		{plain, "a.jsx", 0, Want{Property: "padding-inline", Value: "16px", Selector: ".trip"}, "padding: 0 16px;"},
		{plain, "a.jsx", 0, Want{Property: "padding-block", Value: "20px", Selector: ".trip"}, "padding: 20px;"},
		{plain, "a.jsx", 0, Want{Property: "padding-block", Value: "8px", Selector: ".pad", Rem: 16}, "padding: 0.5rem 20px !important"},
		{plain, "a.jsx", 0, Want{Property: "padding-inline", Value: "8px", Selector: ".pad", Rem: 16}, "padding: 1rem 8px 2px !important"},
		{plain, "a.jsx", 0, Want{Property: "padding-inline", Value: "8px", Selector: ".odd"}, "one by one"},
		{plain, "a.jsx", 0, Want{Property: "width", Value: "auto", Inline: true}, `width: "auto", height`},
		{plain, "a.jsx", 0, Want{Property: "background-color", Value: "transparent", Selector: ".wide"}, `no-repeat transparent;`},
		{plain, "e.jsx", 0, Want{Property: "padding-inline", Value: "8px", Inline: true}, `padding: "0 8px" }`},
		{plain, "e.jsx", 1, Want{Property: "padding-block", Value: "8px", Inline: true}, `padding: "8px 20px", gap`},
		{plain, "c.vue", 2, Want{Property: "gap", Value: "4px", Selector: "h3[data-v-e17ea971]"}, "<style scoped>h3 { gap: 4px }"},
		{plain, "d.vue", 1, Want{Property: "gap", Value: "4px", Selector: "h3[data-v-e17ea971]"}, "several files: "},
		{plain, "b.html", 0, Want{Property: "width", Value: "40px", Inline: true}, `style="color: red; width: 40px"`},
		{plain, "a.jsx", 0, Want{Property: "width", Value: "40px"}, "border-radius: 12px; width: 40px }"},
		{plain, "a.jsx", 1, Want{Property: "width", Value: "40px"}, "#fff;\n  width: 40px;\n}"},
		{plain, "a.jsx", 2, Want{Property: "width", Value: "40px"}, "no style of its own"},
		{tail, "a.jsx", 0, Want{Property: "border-radius", Value: "24px", Selector: ".rounded-xl"}, "flex rounded-[24px] px-5"},
		{tail, "a.jsx", 0, Want{Property: "height", Value: "80px", Selector: `.h-\[68px\]`}, `h-20"`},
		{tail, "a.jsx", 0, Want{Property: "background-color", Variable: "--color-brand", Selector: `.bg-surface\/50`}, "px-5 bg-brand h-"},
		{tail, "a.jsx", 1, Want{Property: "padding", Value: "10px", Selector: "*, ::before"}, `<p className="p-[10px]">`},
		{tail, "a.jsx", 0, Want{Property: "padding-inline", Value: "16px", Selector: ".px-5"}, "rounded-xl px-4 bg"},
		{tail, "a.jsx", 0, Want{Property: "height", Value: "auto", Selector: `.h-\[68px\]`}, `h-auto"`},
		{tail, "a.jsx", 0, Want{Property: "gap", Value: "14px"}, `h-[68px] gap-[14px]"`},
		{tail, "a.jsx", 1, Want{Property: "color", Value: "#fff"}, `<p className="text-[#fff]">`},
		{tail, "a.jsx", 2, Want{Property: "gap", Value: "8px", Selector: ".gap-2"}, "worked out in the code"},
		{tail, "a.jsx", 3, Want{Property: "gap", Value: "8px"}, "somewhere else"},
		{tail, "a.jsx", 0, Want{Property: "height", Value: "8px", Selector: `.md\:h-4`, Media: []string{"(width >= 48rem)"}}, "only in some cases"},
	} {
		all, err := c.x.Tags()
		if err != nil {
			t.Fatal(err)
		}
		var mine []*Tag
		for _, tag := range all {
			if tag.File == c.file {
				mine = append(mine, tag)
			}
		}
		e, err := c.x.Plan(mine[c.tag], c.w)
		got := ""
		if err != nil {
			got = err.Error()
		} else {
			text, _ := c.x.read(e.File)
			got = text[:e.From] + e.Text + text[e.To:]
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%+v\n got %s\nwant %s", c.w, got, c.want)
		}
	}
}

func TestSay(t *testing.T) {
	x := project(t, map[string]string{
		"a.html":   "<h1>\n  Split to Hvar\n</h1><p>Tom &amp; Jo</p><p>a&nbsp;b</p><h2>Split to <em>Hvar</em></h2><p>one<b>two</b>three</p>{% for t in l %}<li>Book</li>{% endfor %}<i>{{ t.x }} now</i><s>{% trans \"a\" %}</s>",
		"b.jsx":    "const B = ({title}) => <div><button><svg/>Book</button><p>{\"Fixed\"}</p><p>{`It's`}</p><b>{title}</b><i>{t(\"a\")}</i></div>;",
		"c.vue":    "<template><p>Hi</p><p>{{ a }}</p></template>",
		"d.svelte": "<p>Hi</p><p>{a}</p>",
	})
	for _, c := range []struct {
		file      string
		tag       int
		now, says string
		want      string
	}{
		{"a.html", 0, "Split to Hvar", "Split\n to  Vis ", "<h1>\n  Split to Vis\n</h1>"},
		{"a.html", 1, "Tom & Jo", `Tom & "Jo" <3`, `<p>Tom &amp; "Jo" &lt;3</p>`},
		{"a.html", 2, "a\u00a0b", "c", "special spaces"},
		{"a.html", 3, "Split to", "Off to", "<h2>Off to <em>Hvar</em></h2>"},
		{"a.html", 4, "Hvar", "Vis", "<em>Vis</em>"},
		{"a.html", 5, "one three", "x", "several parts"},
		{"a.html", 7, "Book", "Buy", "<li>Buy</li>"},
		{"a.html", 7, "Else", "Buy", "something else than the code"},
		{"a.html", 7, "Book", " ", "without words"},
		{"a.html", 7, "Book", "a {b}", "{ and }"},
		{"a.html", 8, "5 now", "x", "data or code"},
		{"a.html", 9, "a", "x", "data or code"},
		{"b.jsx", 1, "Book", "Buy", "<svg/>Buy</button>"},
		{"b.jsx", 3, "Fixed", `a "b" \ & c`, `{"a \"b\" \\ & c"}`},
		{"b.jsx", 4, "It's", "a `b`", "{`a \\`b\\``}"},
		{"b.jsx", 5, "x", "y", "data or code"},
		{"b.jsx", 6, "x", "y", "data or code"},
		{"c.vue", 1, "Hi", "Ho", "<p>Ho</p><p>{{"},
		{"c.vue", 2, "x", "Ho", "data or code"},
		{"d.svelte", 0, "Hi", "Ho", "<p>Ho</p>"},
		{"d.svelte", 1, "x", "Ho", "data or code"},
	} {
		all, err := x.Tags()
		if err != nil {
			t.Fatal(err)
		}
		var mine []*Tag
		for _, tag := range all {
			if tag.File == c.file {
				mine = append(mine, tag)
			}
		}
		e, err := x.Say(mine[c.tag], c.now, c.says)
		got := ""
		if err != nil {
			got = err.Error()
		} else {
			text, _ := x.read(e.File)
			got = text[:e.From] + e.Text + text[e.To:]
		}
		if !strings.Contains(got, c.want) {
			t.Errorf("%s %d %s\n got %s\nwant %s", c.file, c.tag, words(mine[c.tag:c.tag+1]), got, c.want)
		}
	}
}

func FuzzScan(f *testing.F) {
	f.Add("a.tsx", "const a = <b c={`${<d/>}`}>{x}</b>")
	f.Add("a.html", `<p class="{% if a %}b">{{ c }}<li>`)
	f.Add("a.svelte", `{#if a}<b {c} {...d}>{e}</b>{/if}`)
	f.Add("a.css", `a{b:c;d{e:f(;)}}@media x{g{h:i}}`)
	f.Fuzz(func(t *testing.T, name, text string) {
		for _, tag := range Scan(name, text) {
			for _, a := range tag.Attrs {
				if a.From > a.To || a.To > len(text) || a.From > 0 && text[a.From:a.To] != a.Value {
					t.Fatalf("%+v", a)
				}
			}
			for i, r := range tag.Runs {
				if clean(text[r.From:r.To]) != tag.Texts[i] {
					t.Fatalf("%+v", tag)
				}
			}
			if tag.From >= len(text) || text[tag.From] != '<' {
				t.Fatalf("%+v", tag)
			}
			if c := tag.Class(); c != nil {
				split(c.Value)
			}
		}
		for _, r := range append(scanCSS(name, text), parseCSS(name, text, 0)...) {
			for _, d := range r.decls {
				if d.from > d.to || d.to > len(text) {
					t.Fatalf("%+v", d)
				}
			}
		}
	})
}

// A file that is made to go round and round is left out, and the others are still read.
func TestScanEnds(t *testing.T) {
	began := time.Now()
	for name, text := range map[string]string{
		"a.jsx": strings.Repeat("(<a x={", 60), "b.html": strings.Repeat("<a>", 60_000) + strings.Repeat("</b>", 60_000),
	} {
		Scan(name, text)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("it took %v", d)
	}
	if tags := Scan("c.jsx", strings.Repeat("const A = () => <p className=\"x\">{list.map((x) => <b>{x}</b>)}</p>;\n", 5000)); len(tags) != 10_000 {
		t.Errorf("%d tags in a long file", len(tags))
	}
}
