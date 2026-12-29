import assert from "node:assert/strict";
import { test } from "node:test";
import { change, fontName, read, settings, usual, withTemplate, wrong } from "../ui/src/live/settings.ts";

test("every setting starts with a value that can be", () => {
  for (const s of settings) assert.equal(wrong(s, s.is), "", s.id);
  assert.equal(new Set(settings.map((s) => s.id)).size, settings.length);
  for (const s of settings) if (s.kind === "colour") for (const [c] of s.of) assert.equal(wrong(s, c), "", `${s.id} ${c}`);
});

test("a file with comments and a last comma is read", () => {
  const r = read('\ufeff// mine\n{\n  "editor.fontSize": 15, // larger\n  "canvas.wheel": "zoom",\n}\n');
  assert.deepEqual(r.troubles, []);
  assert.equal(r.values!["editor.fontSize"], 15);
  assert.equal(r.values!["canvas.wheel"], "zoom");
  assert.deepEqual([...r.own], ["editor.fontSize", "canvas.wheel"]);
  assert.deepEqual(read("").values, usual);
});

test("a wrong value is weft's own instead, and the others count", () => {
  const text = '{ "editor.fontSize": 900, "editor.wordWrap": true, "editor.fontsize": 3, "canvas.background": "#ffffff", "terminal.fontFamily": "x; } body {" }';
  const r = read(text);
  assert.equal(r.values!["editor.fontSize"], usual["editor.fontSize"]);
  assert.equal(r.values!["editor.wordWrap"], true);
  assert.equal(r.values!["canvas.background"], usual["canvas.background"]);
  assert.deepEqual(r.troubles.map((t) => text.slice(t.from, t.to)), ["900", '"editor.fontsize"', '"#ffffff"', '"x; } body {"']);
  assert.match(r.troubles[0].says, /from 8 to 32/);
});

test("a file with a mistake says where, and gives nothing", () => {
  const text = '{\n  "editor.fontSize": 15\n  "editor.wordWrap": true\n}';
  const r = read(text);
  assert.equal(r.values, null);
  assert.equal(r.troubles[0].says, "A comma is missing");
  assert.equal(text.slice(0, r.troubles[0].from).split("\n").length, 3);
  for (const bad of ["[]", "{", "5", '{"a": }']) assert.equal(read(bad).values, null, bad);
});

test("a change keeps comments, order and what weft does not know", () => {
  const text = '// mine\r\n{\r\n  "other.thing": [1, 2], // keep\r\n  "editor.fontSize": 15,\r\n}\r\n';
  const next = change(text, "editor.fontSize", 18);
  assert.equal(next, text.replace("15", "18"));
  const more = change(next, "canvas.wheel", "zoom");
  assert.equal(read(more).values!["canvas.wheel"], "zoom");
  assert.ok(more.includes("// keep") && more.startsWith("// mine\r\n") && !/[^\r]\n/.test(more));
  const less = change(more, "editor.fontSize", undefined);
  assert.ok(!less.includes("fontSize") && less.includes("// keep"));
  assert.equal(read(less).values!["canvas.wheel"], "zoom");
  assert.equal(change(text, "editor.wordWrap", undefined), text);
  for (const empty of ["", "// only this\n", "// x\n{\n}\n"]) assert.equal(read(change(empty, "editor.wordWrap", true)).values?.["editor.wordWrap"], true, JSON.stringify(empty));
});

test("fonts are put in quotes", () => {
  assert.equal(fontName("JetBrains Mono, 'Fira Code'"), '"JetBrains Mono", "Fira Code", ');
  assert.equal(fontName(" "), "");
});

test("withTemplate inserts commented-out defaults without breaking JSONC or duplicating entries", () => {
  const empty = withTemplate("");
  const r = read(empty);
  assert.deepEqual(r.troubles, []);
  assert.equal(r.own.size, 0);
  assert.deepEqual(r.values, usual);
  for (const s of settings) assert.ok(empty.includes(`// "${s.id}":`), s.id);
  assert.equal(withTemplate(empty), empty);

  const partial = '// mine\n{\n  "editor.fontSize": 18,\n}\n';
  const filled = withTemplate(partial);
  const rp = read(filled);
  assert.deepEqual(rp.troubles, []);
  assert.equal(rp.values!["editor.fontSize"], 18);
  assert.ok(filled.includes("// mine"));
  assert.ok(!filled.includes('// "editor.fontSize":'));
  assert.ok(filled.includes('// "canvas.wheel": "move",'));
  assert.equal(withTemplate(filled), filled);
});
