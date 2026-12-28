// The log, and noticing what does not answer.
import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { Log } from "../src/log.mjs";
import { watch } from "../src/watch.mjs";

const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-log-"));
after(() => rmSync(tmp, { recursive: true, force: true }));
const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));

test("the log leaves out secrets, and has a limit", () => {
  const log = new Log(path.join(tmp, "a"), { most: 1000, keep: 3 });
  log.hide("s3cret");
  log.write("core", "it said s3cret at https://me:pw@example.com/in?code=abc#x and http://localhost:1/a?b\nnext\n");
  const text = readFileSync(log.file, "utf8");
  assert.match(text, /^\S+ core: it said … at https:\/\/…@example\.com\/in\?… and http:\/\/localhost:1\/a\?…\n\S+ core: next\n$/);
  for (let i = 0; i < 100; i++) log.write("x", `line ${i} ${"y".repeat(80)}`);
  assert.deepEqual(readdirSync(path.join(tmp, "a")).sort(), ["weft.1.log", "weft.2.log", "weft.log"]);
  assert.ok(readFileSync(log.file, "utf8").includes("line 99 "));
  log.write("x", "z".repeat(1e5));
  assert.ok(readFileSync(log.file, "utf8").length < 3500);
  const start = Date.now();
  log.write("x", "http://".repeat(15_000));
  assert.ok(Date.now() - start < 2000, "repeated scheme redaction must stay linear");
  const ctrlLog = new Log(path.join(tmp, "ctrl"), { most: 200, keep: 2 });
  ctrlLog.write("core", "a\x1b[31mred\x1b[0m\x1b]0;title\x07\x00\tb https://u:p@ss@example.com/@me?k=v#h");
  const ctrlText = readFileSync(ctrlLog.file, "utf8");
  assert.match(ctrlText, /core: ared\tb https:\/\/…@example\.com\/@me\?…\n$/);
  ctrlLog.write("core", "é".repeat(150));
  ctrlLog.write("core", "next");
  assert.deepEqual(readdirSync(path.join(tmp, "ctrl")).sort(), ["weft.1.log", "weft.log"]);
});

test("a log that can't be written stops nothing", () => {
  writeFileSync(path.join(tmp, "file"), "");
  const log = new Log(path.join(tmp, "file"));
  log.write("x", "y");
  assert.ok(!existsSync(path.join(tmp, "file", "weft.log")));
});

test("what does not answer is told once, and when it is back", async () => {
  let hangs = false;
  const said = [];
  const w = watch({ ask: () => (hangs ? new Promise(() => {}) : 1), gone: () => said.push("gone"), back: () => said.push("back"), every: 20, most: 200 });
  await wait(400);
  assert.deepEqual(said, []);
  hangs = true;
  await wait(500);
  assert.deepEqual(said, ["gone"]);
  hangs = false;
  w.fresh();
  await wait(300);
  assert.deepEqual(said, ["gone"]);
  w.stop();
});

test("something slow comes back by itself", async () => {
  let answer;
  const said = [];
  const w = watch({ ask: () => new Promise((ok) => { answer = ok; }), gone: () => said.push("gone"), back: () => said.push("back"), every: 20, most: 100 });
  await wait(300);
  answer();
  await wait(50);
  w.stop();
  assert.deepEqual(said, ["gone", "back"]);
});

test("sleep does not count", async () => {
  let ahead = 0;
  const said = [];
  const w = watch({ ask: () => new Promise(() => {}), gone: () => said.push("gone"), every: 50, most: 1000, now: () => Date.now() + ahead });
  await wait(120);
  ahead = 3600_000;
  await wait(300);
  w.stop();
  assert.deepEqual(said, []);
});
