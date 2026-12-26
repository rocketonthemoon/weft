// Text that was not saved is kept whole.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { chmodSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { Drafts } from "../src/drafts.mjs";

const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-drafts-"));
after(() => rmSync(tmp, { recursive: true, force: true }));

test("keeps, replaces and forgets", async () => {
  const d = new Drafts(path.join(tmp, "a"));
  assert.equal(d.read("/p"), null);
  await d.keep("/p", '{"a":1}');
  assert.deepEqual(d.read("/p"), { a: 1 });
  assert.equal(d.read("/q"), null);
  d.keepNow("/p", '{"a":2}');
  assert.deepEqual(new Drafts(path.join(tmp, "a")).read("/p"), { a: 2 });
  await d.keep("/p", "");
  assert.equal(d.read("/p"), null);
  assert.deepEqual(readdirSync(path.join(tmp, "a")), []);
});

test("a slow write never takes the place of a later one", async () => {
  const d = new Drafts(path.join(tmp, "b"));
  const slow = [1, 2, 3, 4].map((n) => d.keep("/p", JSON.stringify({ n, text: "x".repeat(3e6) })));
  d.keepNow("/p", '{"n":"last"}');
  await Promise.all(slow);
  assert.deepEqual(d.read("/p"), { n: "last" });
  assert.equal(readdirSync(path.join(tmp, "b")).length, 1);
});

test("a damaged one is put aside", async () => {
  const dir = path.join(tmp, "c");
  const d = new Drafts(dir);
  await d.keep("/p", '{"a":1}');
  writeFileSync(path.join(dir, readdirSync(dir)[0]), '{"a":');
  assert.throws(() => d.read("/p"), /damaged/);
  assert.equal(d.read("/p"), null);
  assert.match(readdirSync(dir)[0], /damaged/);
});

test("it says when it can't keep something", { skip: (process.platform === "win32" || process.getuid?.() === 0) && "rights work differently here" }, async () => {
  const dir = path.join(tmp, "d");
  const d = new Drafts(dir);
  await d.keep("/p", '{"a":1}');
  chmodSync(dir, 0o500);
  await assert.rejects(d.keep("/p", '{"a":2}'));
  assert.throws(() => d.keepNow("/p", '{"a":2}'));
  chmodSync(dir, 0o700);
  assert.deepEqual(d.read("/p"), { a: 1 });
});

// As a virus scanner does. Without waiting for it weft would ask the person whether to close, and the text would be old.
test("a file that another program holds for a moment", { skip: process.platform !== "win32" && "only Windows keeps others out" }, async () => {
  const dir = path.join(tmp, "e");
  const d = new Drafts(dir);
  await d.keep("/p", '{"a":1}');
  const file = path.join(dir, readdirSync(dir)[0]);
  // Not Start-Sleep: PowerShell first looks for the module it is in, and on a busy computer holds the file for longer than weft waits.
  const held = async (what) => {
    const other = spawn("powershell.exe", ["-NoProfile", "-Command", `$f = [IO.File]::Open('${file}', 'Open', 'Read', 'None'); 'held'; [Threading.Thread]::Sleep(1200); $f.Close()`]);
    const over = once(other, "exit"); // it can end before what() does
    await once(other.stdout, "data");
    await what();
    await over;
  };
  await held(() => d.keepNow("/p", '{"a":2}'));
  assert.deepEqual(d.read("/p"), { a: 2 });
  await held(() => d.keep("/p", '{"a":3}'));
  assert.deepEqual(d.read("/p"), { a: 3 });
  await held(() => d.keepNow("/p", ""));
  assert.equal(d.read("/p"), null);
});
