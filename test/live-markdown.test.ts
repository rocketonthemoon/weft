import test from "node:test";
import assert from "node:assert/strict";
import { inline, markdown, runBlock } from "../ui/src/live/markdown.ts";

test("an agent's text becomes parts, never markup", () => {
  assert.deepEqual(inline("a **b** `c*d*` *e* 2*3*4 [f](https://x.y)"), [
    { kind: "text", text: "a " }, { kind: "bold", text: "b" }, { kind: "text", text: " " }, { kind: "code", text: "c*d*" }, { kind: "text", text: " " },
    { kind: "italic", text: "e" }, { kind: "text", text: " 2*3*4 " }, { kind: "link", text: "f", to: "https://x.y" },
  ]);
  assert.deepEqual(inline("<img onerror=x>"), [{ kind: "text", text: "<img onerror=x>" }]);
});

test("blocks: heading, list, table, and code that is still being written", () => {
  const b = markdown("# One\ntext\nmore\n\n- a\n  - b\n1. c\n\n| x | y |\n| --- | --- |\n| 1 | 2 |\n\n```js\nlet a");
  assert.deepEqual(b.map((x) => x.kind), ["heading", "text", "list", "table", "code"]);
  assert.equal(b[2].kind === "list" && b[2].items.map((i) => `${i.depth}${i.mark}`).join(), "0•,1•,01.");
  assert.equal(b[3].kind === "table" && b[3].rows.length, 2);
  assert.deepEqual(b[4], { kind: "code", lang: "js", text: "let a" });
});

test("a proposed way to run is taken only when it is whole", () => {
  assert.deepEqual(runBlock('[{"command":" npm run dev "},{"name":"API","command":"go run .","dir":"api","pages":false}]'), [
    { name: "App", command: "npm run dev", dir: "", pages: true }, { name: "API", command: "go run .", dir: "api", pages: false },
  ]);
  for (const bad of ["", "{}", "[]", "[{}]", '[{"command":1}]', "null", "[null]"]) assert.equal(runBlock(bad), null);
});
