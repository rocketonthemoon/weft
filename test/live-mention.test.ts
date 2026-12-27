import test from "node:test";
import assert from "node:assert/strict";
import { fitting, mention, mentions } from "../ui/src/live/mention.ts";

test("a file is named in the message, and is known there again", () => {
  assert.equal(mention("docs/a.md"), "@docs/a.md");
  assert.equal(mention("docs/my size.md"), '@"docs/my size.md"');
  for (const s of ["see @app.ts", "(@app.ts).", "@app.ts, then", "@app.tsx and @app.ts"]) assert.ok(mentions(s, "app.ts"), s);
  for (const s of ["see @app.tsx", "app.ts", "@app.ts.bak", "@app.ts/x"]) assert.ok(!mentions(s, "app.ts"), s);
  assert.ok(mentions('is @"my size.md"?', "my size.md"));
  assert.ok(mentions("compare @/ with", "/") && !mentions("compare @/about", "/"));
});

test("the command that is typed comes first", () => {
  const names = (q: string) => fitting(["goal", "security-review", "code-review", "review", "review-branch", "preview"].map((name) => ({ name })), q).map((c) => c.name);
  assert.deepEqual(names("review"), ["review", "review-branch", "security-review", "code-review", "preview"]);
  assert.deepEqual(names("Rev"), ["review", "review-branch", "security-review", "code-review", "preview"]);
  assert.equal(names("").length, 6);
  assert.equal(names("")[0], "goal");
  assert.deepEqual(names("none"), []);
});
