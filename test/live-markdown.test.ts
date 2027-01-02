import test from "node:test";
import assert from "node:assert/strict";
import { checkBlock, checkName, extractQuickChoices, fileLink, growing, highlightCode, inline, linked, markdown, parseCarousel, parseMermaid, parseRemoteImageUrl, runBlock } from "../ui/src/live/markdown.ts";
import { reaches } from "../ui/src/live/away.ts";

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

test("GitHub-style alerts parse semantically and never allow raw HTML", () => {
  const input = [
    "> [!NOTE]",
    "> Plain note with **bold** and <script>alert(1)</script>",
    "",
    "> [!TIP] Inline tip",
    "",
    "> [!IMPORTANT]\n> \n> Key requirement",
    "",
    "> [!WARNING]\n> Watch out",
    "",
    "> [!CAUTION]\n> <img src=x onerror=alert(1)>",
  ].join("\n");
  const blocks = markdown(input);
  assert.deepEqual(
    blocks.map((b) => (b.kind === "alert" ? b.alert : b.kind)),
    ["note", "tip", "important", "warning", "caution"],
  );
  const note = blocks[0];
  assert.equal(note.kind, "alert");
  if (note.kind === "alert") {
    assert.ok(note.parts.some((p) => p.kind === "text" && p.text.includes("<script>alert(1)</script>")));
  }
  const caution = blocks[4];
  if (caution.kind === "alert") {
    assert.deepEqual(caution.parts, [{ kind: "text", text: "<img src=x onerror=alert(1)>" }]);
  }
  assert.equal(markdown("> [!UNKNOWN] nope")[0].kind, "quote");
});

test("carousel blocks split slides safely, ignore markers in inner fences, and escape HTML", () => {
  const src = [
    "````carousel",
    "# Slide One",
    "Hello <script>x</script>",
    "```html",
    "<!-- slide -->",
    "```",
    "<!-- slide -->",
    "Slide Two with **strong**",
    "````",
  ].join("\n");
  const blocks = markdown(src);
  assert.equal(blocks.length, 1);
  assert.equal(blocks[0].kind, "carousel");
  if (blocks[0].kind === "carousel") {
    assert.equal(blocks[0].slides.length, 2);
    assert.equal(blocks[0].slides[0][0].kind, "heading");
    assert.equal(blocks[0].slides[0][2].kind, "code");
    const slideText = blocks[0].slides[0][1];
    assert.ok(slideText.kind === "text" && slideText.parts.some((p) => p.kind === "text" && p.text.includes("<script>x</script>")));
    assert.equal(blocks[0].slides[1][0].kind, "text");
  }
  assert.equal(parseCarousel("only one slide").length, 1);
});

test("mermaid parser produces safe structured flowcharts, state, and sequence diagrams", () => {
  const flow = parseMermaid('flowchart LR\n  A["Start <img onerror=1>"] --> B{Check}\n  B -->|yes| C((Done))');
  assert.ok(flow && flow.kind === "flowchart");
  if (flow && flow.kind === "flowchart") {
    assert.equal(flow.direction, "LR");
    assert.equal(flow.nodes.length, 3);
    assert.equal(flow.edges.length, 2);
    assert.equal(flow.nodes[0].label, "Start <img onerror=1>");
    assert.equal(flow.nodes[1].shape, "diamond");
    assert.equal(flow.nodes[2].shape, "circle");
    assert.equal(flow.edges[1].label, "yes");
  }

  const seq = parseMermaid("sequenceDiagram\n  participant U as User\n  participant A as Agent\n  U->>A: Plan\n  A-->>U: <script>hi</script>");
  assert.ok(seq && seq.kind === "sequence");
  if (seq && seq.kind === "sequence") {
    assert.equal(seq.participants.length, 2);
    assert.deepEqual(seq.participants.map((p) => p.id), ["U", "A"]);
    assert.equal(seq.messages.length, 2);
    assert.equal(seq.messages[1].dashed, true);
    assert.equal(seq.messages[1].label, "<script>hi</script>");
  }

  const st = parseMermaid("stateDiagram-v2\n  [*] --> Idle\n  Idle --> Working : start");
  assert.ok(st && st.kind === "flowchart");
  if (st && st.kind === "flowchart") {
    assert.equal(st.nodes.length, 3);
    assert.equal(st.edges[1].label, "start");
  }

  assert.equal(parseMermaid("erDiagram\n  A ||--o{ B : has"), null);
  assert.equal(parseMermaid(""), null);

  const long = parseMermaid('flowchart TD\n  A["This node label is definitely longer than thirty four characters"]');
  assert.ok(long && long.kind === "flowchart" && long.nodes[0].label.endsWith("…") && long.nodes[0].label.length === 34);
});

test("GFM task list items parse checked state safely", () => {
  const blocks = markdown("- [x] Done item\n- [ ] Open item\n- Plain item");
  assert.equal(blocks.length, 1);
  assert.equal(blocks[0].kind, "list");
  if (blocks[0].kind === "list") {
    assert.deepEqual(
      blocks[0].items.map((it) => ({ checked: it.checked, text: it.parts[0].text })),
      [
        { checked: true, text: "Done item" },
        { checked: false, text: "Open item" },
        { checked: undefined, text: "Plain item" },
      ],
    );
  }
});

test("streaming alerts, carousels, and mermaid match full markdown parse", () => {
  const doc = [
    "> [!NOTE]",
    "> First line",
    "> Second line",
    "",
    "````carousel",
    "One",
    "<!-- slide -->",
    "Two",
    "````",
    "",
    "```mermaid",
    "flowchart TD",
    "  A --> B",
    "```",
  ].join("\n");
  const read = growing();
  for (let at = 1; at <= doc.length; at += 3) {
    assert.deepEqual(read(doc.slice(0, at)), markdown(doc.slice(0, at)));
  }
  assert.deepEqual(read(doc), markdown(doc));
});

test("3-backtick carousel with nested code fences stays whole in markdown() and growing()", () => {
  const doc = [
    "```carousel",
    "# Slide One",
    "```js",
    "const x = 1;",
    "```",
    "<!-- slide -->",
    "# Slide Two",
    "```",
    "",
    "After carousel",
  ].join("\n");
  const full = markdown(doc);
  assert.deepEqual(full.map((b) => b.kind), ["carousel", "text"]);
  if (full[0].kind === "carousel") {
    assert.equal(full[0].slides.length, 2);
    assert.equal(full[0].slides[0][1].kind, "code");
    assert.equal(full[0].slides[1][0].kind, "heading");
  }
  const read = growing();
  for (let at = 1; at <= doc.length; at++) {
    assert.deepEqual(read(doc.slice(0, at)), markdown(doc.slice(0, at)), `mismatch at ${at}`);
  }
});

test("mermaid caps oversized diagrams above 60 nodes", () => {
  const chain = ["flowchart LR", ...Array.from({ length: 61 }, (_, i) => `N${i} --> N${i + 1}`)].join("\n");
  assert.equal(parseMermaid(chain), null);
  const seq = ["sequenceDiagram", ...Array.from({ length: 61 }, (_, i) => `participant P${i}`)].join("\n");
  assert.equal(parseMermaid(seq), null);
  const self = parseMermaid("flowchart TD\n  A --> A");
  assert.ok(self && self.kind === "flowchart" && self.edges[0].from === "A" && self.edges[0].to === "A");
});

test("remote http(s) and protocol-relative markdown images are blocked with safe metadata", () => {
  assert.deepEqual(inline("![alt](https://evil.example/leak?x=1)"), [
    { kind: "blockedImage", text: "alt", to: "https://evil.example/leak?x=1", host: "evil.example" },
  ]);
  assert.deepEqual(inline("![](https://attacker.tld/leak?token=secret)"), [
    { kind: "blockedImage", text: "", to: "https://attacker.tld/leak?token=secret", host: "attacker.tld" },
  ]);
  assert.deepEqual(inline("![pixel](http://evil.example/pixel.png)"), [
    { kind: "blockedImage", text: "pixel", to: "http://evil.example/pixel.png", host: "evil.example" },
  ]);
  assert.deepEqual(inline("![proto](//evil.example/x.png)"), [
    { kind: "blockedImage", text: "proto", to: "https://evil.example/x.png", host: "evil.example" },
  ]);
  assert.deepEqual(inline("![upper](HTTPS://EVIL.EXAMPLE:8443/leak)"), [
    { kind: "blockedImage", text: "upper", to: "https://evil.example:8443/leak", host: "evil.example:8443" },
  ]);
  assert.deepEqual(inline('![titled](<https://evil.example/x.png> "hover")'), [
    { kind: "blockedImage", text: "titled", to: "https://evil.example/x.png", host: "evil.example" },
  ]);
  assert.deepEqual(inline("![cred](https://user:pass@evil.example/leak)"), [
    { kind: "blockedImage", text: "cred", to: "https://evil.example/leak", host: "evil.example" },
  ]);
  assert.deepEqual(inline("![bad](https://[invalid)"), [
    { kind: "blockedImage", text: "bad", to: "", host: "[invalid" },
  ]);
  assert.deepEqual(inline("**bold ![in-bold](https://evil.example/b.png)**"), [
    {
      kind: "bold",
      text: "bold ![in-bold](https://evil.example/b.png)",
      parts: [
        { kind: "text", text: "bold " },
        { kind: "blockedImage", text: "in-bold", to: "https://evil.example/b.png", host: "evil.example" },
      ],
    },
  ]);

  // Code spans stay literal code, never blockedImage or img.
  assert.deepEqual(inline("`![alt](https://evil.example/x.png)`"), [
    { kind: "code", text: "![alt](https://evil.example/x.png)" },
  ]);

  // Raw HTML img tags remain inert text.
  assert.deepEqual(inline('<img src="https://evil.example/pixel.png">'), [
    { kind: "text", text: '<img src="https://evil.example/pixel.png">' },
  ]);

  // Helper checks.
  assert.deepEqual(parseRemoteImageUrl("https:evil.example/x.png"), { href: "https://evil.example/x.png", host: "evil.example" });
  assert.deepEqual(parseRemoteImageUrl("///evil.example/x.png"), { href: "https://evil.example/x.png", host: "evil.example" });
  assert.deepEqual(parseRemoteImageUrl("http://"), { href: "", host: "unknown host" });
  assert.equal(parseRemoteImageUrl("./local.png"), null);
  assert.equal(parseRemoteImageUrl("images/pic.png"), null);
  assert.equal(parseRemoteImageUrl("file:///proj/pic.png"), null);
  assert.equal(parseRemoteImageUrl("data:image/png;base64,AAAA"), null);
  assert.equal(parseRemoteImageUrl("blob:https://example.com/123"), null);

  // Streaming parses match full markdown parse at every byte boundary.
  const doc = "Before ![leak](https://evil.example/x.png?a=1) and ![rel](./local.png) and ![](//cdn.evil.example/p.gif)\n\nDone.";
  const read = growing();
  for (let at = 1; at <= doc.length; at++) {
    assert.deepEqual(read(doc.slice(0, at)), markdown(doc.slice(0, at)), `mismatch at ${at}`);
  }
});

test("local and relative markdown images continue to behave as before", () => {
  assert.deepEqual(inline("![local](./shots/a.png)"), [
    { kind: "text", text: "!" },
    { kind: "link", text: "local", to: "./shots/a.png" },
  ]);
  assert.deepEqual(inline("![shot](file:///proj/shots/a.png)"), [
    { kind: "text", text: "!" },
    { kind: "link", text: "shot", to: "file:///proj/shots/a.png" },
  ]);
  assert.deepEqual(inline("![inline](data:image/png;base64,iVBOR)"), [
    { kind: "text", text: "!" },
    { kind: "link", text: "inline", to: "data:image/png;base64,iVBOR" },
  ]);
  assert.deepEqual(inline("![](./shots/a.png)"), [
    { kind: "text", text: "![](./shots/a.png)" },
  ]);
});

test("a bare web address can be opened, without what ends the sentence", () => {
  const link = (to: string) => ({ kind: "link", text: to, to });
  const text = (text: string) => ({ kind: "text", text });
  assert.deepEqual(inline("See https://example.com/a_(b)?x=1. Then go on"), [text("See "), link("https://example.com/a_(b)?x=1"), text(". Then go on")]);
  assert.deepEqual(inline("(at http://localhost:3000/)"), [text("(at "), link("http://localhost:3000/"), text(")")]);
  assert.deepEqual(inline("https:// and xhttps://a.b"), [text("https:// and xhttps://a.b")]);
  assert.deepEqual(inline("`https://example.com`"), [{ kind: "code", text: "https://example.com" }]);
});

test("a web address in any text can be opened", () => {
  const links = (s: string) => linked(s).flatMap((p) => (p.kind === "link" ? [`${p.text} ${p.to}`] : []));
  const whole = (s: string) => linked(s).map((p) => p.text).join("");
  for (const [s, want] of [
    ["see https://a.example/x?y=1#z.", ["https://a.example/x?y=1#z https://a.example/x?y=1#z"]],
    ["(www.a.example/b_(c)), http://localhost:3000/", ["www.a.example/b_(c) https://www.a.example/b_(c)", "http://localhost:3000/ http://localhost:3000/"]],
    ['{"url":"https://a.example/x","y":"https://b.example\\nmore"}', ["https://a.example/x https://a.example/x", "https://b.example https://b.example"]],
    ["見て https://a.example/x。次へ、（https://b.example/y）", ["https://a.example/x https://a.example/x", "https://b.example/y https://b.example/y"]],
    ["**https://a.example**", ["https://a.example https://a.example"]],
    ["URL=https://a.example", ["https://a.example https://a.example"]],
    ["me@www.a.example, javascript:alert(1), www.x, file:///etc/passwd, https://", []],
    ["\x1b[36mhttps://a.example\x1b[0m", ["https://a.example https://a.example"]],
  ] as [string, string[]][]) {
    assert.deepEqual(links(s), want, s);
    assert.equal(whole(s), s);
  }
  assert.deepEqual(inline("go to www.a.example"), [{ kind: "text", text: "go to " }, { kind: "link", text: "www.a.example", to: "https://www.a.example" }]);
  const long = `https://a.example/${")".repeat(200_000)}`;
  const began = performance.now();
  assert.equal(whole(long), long);
  assert.ok(performance.now() - began < 500);
});

test("a link with a name may have brackets and a title in its address", () => {
  const link = { kind: "link", text: "Wiki", to: "https://a.example/Split_(city)" };
  assert.deepEqual(inline("[Wiki](https://a.example/Split_(city))"), [link]);
  assert.deepEqual(inline('[Wiki](https://a.example/Split_(city) "The city")'), [link]);
  assert.deepEqual(inline("[Wiki](<https://a.example/Split_(city)>)"), [link]);
});

test("what leads to this computer is a link only here", () => {
  assert.equal(reaches("http://localhost:3000/", "localhost"), true);
  assert.equal(reaches("http://localhost:3000/", "harbor.tail1.ts.net"), false);
  assert.equal(reaches("http://[::1]:3000/", "192.168.1.4"), false);
  assert.equal(reaches("https://a.example", "harbor.tail1.ts.net"), true);
});

test("a text that is made to take long does not", () => {
  const began = performance.now();
  inline("![".repeat(40_000));
  inline("**".repeat(4_000));
  assert.equal(parseMermaid(`sequenceDiagram\nA->>B${" :".repeat(40_000)}`), null);
  assert.ok(performance.now() - began < 800);
});
