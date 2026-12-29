import test from "node:test";
import assert from "node:assert/strict";
import { checkBlock, checkName, extractQuickChoices, fileLink, growing, highlightCode, inline, markdown, runBlock } from "../ui/src/live/markdown.ts";

test("an agent's text becomes parts, never markup", () => {
  assert.deepEqual(inline("a **b** `c*d*` *e* 2*3*4 [f](https://x.y)"), [
    { kind: "text", text: "a " }, { kind: "bold", text: "b", parts: [{ kind: "text", text: "b" }] }, { kind: "text", text: " " }, { kind: "code", text: "c*d*" }, { kind: "text", text: " " },
    { kind: "italic", text: "e" }, { kind: "text", text: " 2*3*4 " }, { kind: "link", text: "f", to: "https://x.y" },
  ]);
  assert.deepEqual(inline("**`a.ts:4`**: b"), [{ kind: "bold", text: "`a.ts:4`", parts: [{ kind: "code", text: "a.ts:4" }] }, { kind: "text", text: ": b" }]);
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

test("proposed checks are taken only when they are whole, and slow ones are off", () => {
  assert.deepEqual(checkBlock('[{"name":"Types","command":" cargo check "},{"command":"cargo test","dir":"api","slow":true}]'), [
    { name: "Types", command: "cargo check", dir: "", on: true }, { name: "cargo test", command: "cargo test", dir: "api", on: false },
  ]);
  for (const bad of ["", "{}", "[]", "[{}]", '[{"command":" "}]', "null", "[null]"]) assert.equal(checkBlock(bad), null);
  assert.deepEqual(checkBlock('{"command":"cargo check"}'), [{ name: "cargo check", command: "cargo check", dir: "", on: true }], "one alone needs no list");
  for (const [command, name] of [["python3 -c \"import app\"", "python3"], ["npm run lint", "npm run lint"], ["./scripts/check.sh --all", "check.sh"], ["go test ./...", "go test"], ["FOO=1 make x", "make x"]]) assert.equal(checkName(command), name);
});

test("an answer that comes in pieces is read as if it came at once", () => {
  let seed = 7;
  const any = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
  const parts = ["# One", "text **bold** `x`", "- a", "  - b", "1. c", "", "", "```js", "let a = 1;", "```", "~~~", "| x | y |", "| --- | --- |", "| 1 | 2 |", "> said", "---", "[a](https://b.c)", "   more"];
  for (let i = 0; i < 1500; i++) {
    const text = Array.from({ length: 2 + any(14) }, () => parts[any(parts.length)]).join("\n");
    const read = growing();
    for (let at = 0; at < text.length;) {
      at = Math.min(text.length, at + 1 + any(12));
      assert.deepEqual(read(text.slice(0, at)), markdown(text.slice(0, at)), JSON.stringify(text.slice(0, at)));
    }
  }
});

test("table separator parsing avoids catastrophic backtracking and matches exact rules", () => {
  const start = performance.now();
  const longBad = `| a | b |\n${"-".repeat(50_000)}x`;
  assert.deepEqual(markdown(longBad).map((x) => x.kind), ["text"]);
  const longGood = `| a | b |\n${"-".repeat(50_000)}|`;
  assert.deepEqual(markdown(longGood).map((x) => x.kind), ["table"]);
  assert.ok(performance.now() - start < 1000, "table separator check took too long");
  assert.equal(markdown("| a | b |\n--- | ---")[0].kind, "table");
  assert.equal(markdown("| a | b |\n| --- | nope")[0].kind, "text");
});

test("headings, blockquotes, dividers, strikethrough, file chips, and code tokens", () => {
  const b = markdown("## Sub\n\n> quoted line\n> second\n\n---\n\n~~old~~ text");
  assert.deepEqual(b.map((x) => x.kind), ["heading", "quote", "hr", "text"]);
  assert.equal(b[0].kind === "heading" && b[0].level, 2);
  assert.deepEqual(inline("~~gone~~"), [{ kind: "strike", text: "gone" }]);

  assert.deepEqual(fileLink("file:///proj/src/styles.css#L687-L702"), { path: "/proj/src/styles.css", line: 687, label: "styles.css:687-702" });
  assert.deepEqual(fileLink("file:///C:/app/main.go#L12"), { path: "C:/app/main.go", line: 12, label: "main.go:12" });
  assert.equal(fileLink("https://example.com/a.ts"), null);
  assert.equal(fileLink("javascript:alert(1)"), null);

  const toks = highlightCode('const x = "hi"; // note', "ts");
  assert.ok(toks.some((t) => t.kind === "kw" && t.text === "const"));
  assert.ok(toks.some((t) => t.kind === "str" && t.text === '"hi"'));
  assert.ok(toks.some((t) => t.kind === "com" && t.text === "// note"));
  assert.deepEqual(highlightCode("const x = 1", "diff"), [{ kind: "plain", text: "const x = 1" }]);
  assert.deepEqual(highlightCode("const x = 1", "log"), [{ kind: "plain", text: "const x = 1" }]);
  assert.deepEqual(highlightCode("const x = 1", ""), [{ kind: "plain", text: "const x = 1" }]);

  const q = extractQuickChoices("Which one would you like changed to `48px`?\n\n- [1] Playlist cover artwork\n- [2] Now Playing artwork\n- [3] Library thumbnail icons");
  assert.deepEqual(q, {
    question: "Which one would you like changed to 48px?",
    options: ["Playlist cover artwork", "Now Playing artwork", "Library thumbnail icons"],
  });
  assert.equal(extractQuickChoices("Summary of changes:\n\n- Updated CSS\n- Fixed bug"), null);
  assert.equal(extractQuickChoices("Next steps:\n\n1. Run tests\n2. Ship it"), null);
});

test("non-http links stay structured AST nodes and block validators cap size and types", () => {
  for (const url of ["javascript:void", "data:text/html,hi", "vbscript:test"]) {
    assert.deepEqual(inline(`[x](${url})`), [{ kind: "link", text: "x", to: url }]);
  }
  const tooMany = JSON.stringify(Array.from({ length: 21 }, (_, i) => ({ name: `c${i}`, command: "npm test" })));
  assert.equal(runBlock(tooMany), null);
  assert.equal(checkBlock(tooMany), null);
  assert.equal(runBlock('[{"command":" "}]'), null);
  assert.equal(checkBlock('[{"command":123}]'), null);
});
