import assert from "node:assert/strict";
import { test } from "node:test";
import { decodeEntities, parts, type Part } from "../ui/src/live/designText.ts";

const page = (body: string) => `<!doctype html>\n<!-- a -->\n<html lang="en">\n<head><title>x</title><style>a { color: red }</style></head>\n<!-- b -->\n<body class="x">${body}</body>\n<!-- c -->\n</html>\n`;
const all = (l: Part[]): string => l.map((p) => (p.kind !== "element" || !p.kids.length ? p.raw : p.open + all(p.kids) + p.close)).join("");
const names = (l: Part[]): string => l.filter((p) => p.kind === "element").map((p) => p.name + (p.kids.some((k) => k.kind === "element") ? `(${names(p.kids)})` : "")).join(" ");

test("the parts together are the text, whatever stands in it", () => {
  for (const body of [
    "", "\n  <section data-board=\"A\">\n    <div style='background: url(\"a b.png\")'>1 < 2 &amp; 3</div>\n  </section>\n",
    '<section><br><img src=a.png alt=""><input disabled><p>a<b>c</b></p><!-- x > y --></section>',
    '<section><svg viewBox="0 0 1 1"><path d="M0 0"/><g><circle r="1" /></g><title>t</title></svg><script>if (a < b) "</div>"</script></section>',
    "<ul><li>a<li>b</ul><SECTION>x</SECTION >",
  ]) {
    const t = page(body);
    const p = parts(t);
    assert.equal(p.no, "", body);
    assert.equal(p.before + all(p.kids) + p.after, t);
    assert.equal(all(p.kids), body);
  }
  assert.equal(names(parts(page("<ul><li>a<p>b<li>c</ul><p>d<div>e</div><p>f<table><tbody><tr><td>1<td>2<tr><td>3</table>")).kids), "ul(li(p) li) p div p table(tbody(tr(td td) tr(td)))");
  assert.equal(names(parts(page('<section><svg><path/><path/></svg><br><div></div></section><section></section>')).kids), "section(svg(path path) br div) section");
});

test("a file without a body of its own", () => {
  const t = '<section data-board="A"></section>\n<section data-board="B"></section>\n';
  const p = parts(t);
  assert.equal(p.before, "");
  assert.equal(names(p.kids), "section section");
});

test("code that is not finished is not edited, and the person hears where", () => {
  for (const [body, no] of [
    ["<section><script>a</section><section></section>", "<script> is not closed"],
    ["<section></section><!-- a <section></section>", "A comment is not closed"],
    ["<section><iframe></section><section></section>", "<iframe> is not closed"],
    ["<section><div></section><section></section>", "<div> is not closed"],
    ["<section><div /></section>", "<div> is not closed"],
    ["<noscript><p>a</noscript><section></section>", "<p> is not closed"],
    ["<section><span><li>a</span></section>", "<li> is not closed"],
    ["<section></div></section>", "</div> has no start"],
    ['<section style="a><div class="b"></div></section>', "<section> is not finished"],
    ["<section>", "<section> is not closed"],
  ]) assert.equal(parts(page(body)).no, no, body);
  const css = parts("<html><head>\n<style>a { }\n</head><body><section></section></body></html>");
  assert.deepEqual([css.no, css.line], ["<style> is not closed", 2]);
  assert.notEqual(parts(`${page("<section></section>")}<section></section>`).no, "");
});

test("decodeEntities decodes valid entities and leaves out-of-range code points untouched", () => {
  assert.equal(decodeEntities("&lt;A &amp; B&gt; &quot;hi&quot; &#39;ok&#39; &#x41; &#65; &#x1f600;"), "<A & B> \"hi\" 'ok' A A 😀");
  assert.equal(decodeEntities("&#x110000;"), "&#x110000;");
  assert.equal(decodeEntities("&#999999999;"), "&#999999999;");
  assert.equal(decodeEntities("&#x10ffff;"), String.fromCodePoint(0x10ffff));
});
