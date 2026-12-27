import assert from "node:assert/strict";
import { test } from "node:test";
import type { Entry } from "../ui/src/live/agentTypes.ts";
import { asMarkdown } from "../ui/src/live/threadText.ts";

test("a thread as Markdown", () => {
  const list: Entry[] = [
    { id: 1, v: 1, type: "user", text: "Make it blue", about: { page: "/", source: "a.css:3" }, began: 0, ended: 3000 },
    { id: 2, v: 1, type: "thought", text: "One\n\ntwo" },
    { id: 3, v: 1, type: "tool", tool: { id: "a", kind: "execute", title: "cat x.md", status: "failed", output: "```\ncode\n```" } },
    { id: 4, v: 1, type: "tool", tool: { id: "b", kind: "edit", title: "Edit a.css", status: "completed", diffs: [{ path: "a.css", plus: 1, minus: 1, hunks: [{ oldLine: 3, newLine: 3, lines: [{ op: "-", text: "red" }, { op: "+", text: "blue" }] }] }] } },
    { id: 7, v: 1, type: "tool", tool: { id: "c", kind: "other", title: "mcp__weft__goal", words: "Say how the goal stands", status: "completed" } },
    { id: 5, v: 1, type: "text", text: "Done." },
    { id: 6, v: 1, type: "user", auto: "checks", text: "It failed" },
  ];
  assert.equal(asMarkdown("Make it\nblue", "Skipper", list, { used: 100, size: 200 }), `# Make it blue

Agent: Skipper. Context: 50% full, 100 of 200 tokens

## You

- About the page /
- In the code: a.css:3

Make it blue

## Skipper

### Thought

> One
>
> two

### cat x.md (failed)

\`\`\`\`
\`\`\`
code
\`\`\`
\`\`\`\`

### Edit a.css

a.css (+1 -1)

\`\`\`diff
-red
+blue
\`\`\`

### Say how the goal stands

Done.

## weft

It failed
`);
});
