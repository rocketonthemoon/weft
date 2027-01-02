import assert from "node:assert/strict";
import { test } from "node:test";
import { find, langOf, nameOf, parts } from "../ui/src/remote/changes.ts";
import { highlightCode } from "../ui/src/live/markdown.ts";

test("the phone counts the lines of a change, and those between", () => {
  const p = parts("@@ -10 +10 @@\n a\n-b\n+B\n+--- c\n d\n@@ -40 +41 @@\n e\n--- old\n… (truncated)");
  assert.deepEqual(p.map((x) => x.gap), [9, 27]);
  assert.deepEqual(p[0].lines.map((l) => [l.op, l.n, l.text]), [[" ", "10", "a"], ["-", "11", "b"], ["+", "11", "B"], ["+", "12", "--- c"], [" ", "13", "d"]]);
  assert.deepEqual(p[1].lines.map((l) => [l.op, l.n, l.text]), [[" ", "41", "e"], ["-", "41", "-- old"]]);
  assert.equal(parts("@@ -0 +1 @@\n+first")[0].gap, 0);
  assert.deepEqual(parts(""), []);
});

test("two changes that touch are one, without a line twice", () => {
  const p = parts("@@ -74 +76 @@\n-a\n+A\n x\n@@ -75 +77 @@\n x\n-b\n+B\n y");
  assert.equal(p.length, 1);
  assert.deepEqual(p[0].lines.map((l) => l.op + l.n + l.text), ["-74a", "+76A", " 77x", "-76b", "+78B", " 79y"]);
});

test("after something hidden no number is made up", () => {
  const p = parts("@@ -1 +1 @@\n a\n+[REDACTED PRIVATE KEY]\n b\n@@ -50 +60 @@\n c");
  assert.deepEqual(p[0].lines.map((l) => l.n), ["1", "", ""]);
  assert.equal(p[1].gap, 0);
  assert.equal(p[1].lines[0].n, "60");
});

test("a file is found by the end of its path, and has its name, folder and language", () => {
  const list = ["web/a.ts", "a.ts", "web/src/b.css"].map((path) => ({ path, added: 0, removed: 0, patch: "" }));
  assert.equal(find(list, "a.ts")?.path, "a.ts");
  assert.equal(find(list, "/home/me/web/src/b.css")?.path, "web/src/b.css");
  assert.equal(find(list, ""), undefined);
  assert.deepEqual(nameOf("web\\src\\b.css"), { name: "b.css", folder: "web/src" });
  assert.deepEqual(["x.md", "a.test.ts", "Dockerfile", ".env"].map(langOf), ["", "ts", "", "env"]);
});

test("a colour or a private field is no comment", () => {
  assert.ok(!highlightCode("color: #fff;", "css").some((t) => t.kind === "com"));
  assert.ok(!highlightCode("this.#n = 1", "ts").some((t) => t.kind === "com"));
  assert.ok(!highlightCode(".go { color: var(--soft) }", "css").some((t) => t.kind === "kw"));
  assert.ok(highlightCode("x = 1 # note", "py").some((t) => t.kind === "com"));
});
