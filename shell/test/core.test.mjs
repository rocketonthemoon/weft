import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { chmodSync, closeSync, existsSync, mkdirSync, mkdtempSync, openSync, readdirSync, rmSync, writeFileSync, writeSync } from "node:fs";
import { once } from "node:events";
import { createServer } from "node:http";
import { connect } from "node:net";
import os from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";
import { DatabaseSync } from "node:sqlite";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";
import { startCore } from "../src/core.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const bin = path.join(here, "..", "bin", `weft-core${process.platform === "win32" ? ".exe" : ""}`);
const ui = path.join(here, "..", "..", "public");
const state = mkdtempSync(path.join(os.tmpdir(), "weft-core-"));
test.after(() => rmSync(state, { recursive: true, force: true, maxRetries: 5 }));

const alive = (pid) => { try { process.kill(pid, 0); return true; } catch { return false; } };
async function goneSoon(pid) {
  for (let i = 0; i < 50 && alive(pid); i++) await new Promise((r) => setTimeout(r, 100));
  return !alive(pid);
}

test("the core starts, answers only with the secret, and stops", async () => {
  const core = await startCore({ bin, args: ["-ui", ui, "-state", path.join(state, "a")] });
  assert.equal((await fetch(`${core.url}live/state`)).status, 403);
  assert.equal((await fetch(`${core.url}live/state`, { headers: { "X-Weft-Secret": core.secret } })).status, 200);
  await core.stop();
  assert.ok(await goneSoon(core.pid));
});

test("a connection that nobody used does not hold up the end", async () => {
  const core = await startCore({ bin, args: ["-ui", ui, "-state", path.join(state, "spare")] });
  const spare = connect(Number(new URL(core.url).port), "localhost");
  spare.on("error", () => {});
  await new Promise((ok) => spare.once("connect", ok));
  await new Promise((ok) => setTimeout(ok, 200));
  const from = Date.now();
  await core.stop();
  assert.ok(Date.now() - from < 1500, `${Date.now() - from} ms`);
});

test("the core stops when the shell is killed", async () => {
  const js = `import { startCore } from ${JSON.stringify(pathToFileURL(path.join(here, "../src/core.mjs")).href)};
    const c = await startCore(${JSON.stringify({ bin, args: ["-ui", ui, "-state", path.join(state, "b")] })}); console.log(c.pid); setInterval(() => {}, 1000);`;
  const shell = spawn(process.execPath, ["--input-type=module", "-e", js], { stdio: ["ignore", "pipe", "inherit"] });
  const pid = Number(await new Promise((ok) => shell.stdout.once("data", (d) => ok(String(d)))));
  assert.ok(alive(pid));
  shell.kill("SIGKILL");
  assert.ok(await goneSoon(pid));
});

test("the window hears of another app only once the shell lets it in", async () => {
  const app = createServer((_, r) => r.end("harbor")).listen(0, "127.0.0.1");
  await once(app, "listening");
  const secret = "s".repeat(64);
  const core = spawn(bin, ["-ui", ui, "-state", path.join(state, "app")], { stdio: ["pipe", "pipe", "ignore"] });
  const lines = createInterface({ input: core.stdout })[Symbol.asyncIterator]();
  const next = async () => JSON.parse((await lines.next()).value);
  try {
    core.stdin.write(`${JSON.stringify({ secret })}\n`);
    const { url } = await next();
    let told = false;
    const open = fetch(`${url}live/app`, { method: "POST", headers: { "X-Weft-Secret": secret, "Content-Type": "application/json", Origin: new URL(url).origin }, body: JSON.stringify({ address: `http://localhost:${app.address().port}/` }) }).then((r) => { told = true; return r.status; });
    const { app: origin } = await next();
    assert.equal(origin, `http://localhost:${app.address().port}`);
    await new Promise((ok) => setTimeout(ok, 400));
    assert.equal(told, false, "it waits for the shell");
    core.stdin.write(`${JSON.stringify({ app: origin })}\n`);
    const from = Date.now();
    assert.equal(await open, 200);
    assert.ok(Date.now() - from < 1000, `${Date.now() - from} ms`);
  } finally {
    core.stdin.end();
    app.close();
    app.closeAllConnections();
  }
  assert.ok(await goneSoon(core.pid));
});

test("a core that can't start is an error, not a wait", async () => {
  await assert.rejects(startCore({ bin: process.execPath, args: ["-e", "process.exit(3)"] }), /code 3/);
  await assert.rejects(startCore({ bin: path.join(state, "missing") }), /ENOENT/);
});

const ask = (core, what) => fetch(`${core.url}live/${what}`, { headers: { "X-Weft-Secret": core.secret } }).then((r) => r.json());
const until = async (fn) => { for (let i = 0; i < 50 && !fn(); i++) await new Promise((r) => setTimeout(r, 100)); assert.ok(fn()); };

test("a new core gets the port of the one before", async () => {
  const args = ["-ui", ui, "-state", path.join(state, "c")];
  const first = await startCore({ bin, args });
  first.kill();
  assert.ok(await goneSoon(first.pid));
  const next = await startCore({ bin, args: [...args, "-port", new URL(first.url).port] });
  assert.equal(next.url, first.url);
  const { launch } = await ask(next, "state");
  assert.ok(launch);
  await next.stop();
});

test("damaged data is replaced by its last copy, and the person is told", async () => {
  const dir = path.join(state, "d");
  const args = ["-ui", ui, "-state", dir];
  const first = await startCore({ bin, args });
  assert.equal((await ask(first, "state")).mended, "");
  await until(() => existsSync(path.join(dir, "backups")) && readdirSync(path.join(dir, "backups")).some((f) => /^weft-.*\.db$/.test(f)));
  await first.stop();
  writeFileSync(path.join(dir, "weft.db"), "nothing that could be read as a database, but long enough to have a header. ".repeat(20));
  const next = await startCore({ bin, args });
  const { mended } = await ask(next, "state");
  assert.match(mended, /It is back as of .* are missing\. Your project files are fine\. The damaged file is kept: .*weft\.db\.damaged-/);
  assert.ok(existsSync(/kept: (.*)$/.exec(mended)[1]));
  await next.stop();
});

test("what keeps weft from opening its data is said in words", async () => {
  const dir = path.join(state, "e");
  mkdirSync(dir);
  const db = new DatabaseSync(path.join(dir, "weft.db"));
  db.exec("PRAGMA user_version = 9999; CREATE TABLE a (b TEXT)");
  db.close();
  const why = (d) => startCore({ bin, args: ["-ui", ui, "-state", d], onSay: () => {} }).then(() => "it started", (e) => e.why);
  assert.match(await why(dir), /newer version of weft/);
  if (process.platform === "win32" || process.getuid() === 0) return;
  const shut = path.join(state, "f");
  mkdirSync(shut);
  chmodSync(shut, 0o500);
  assert.match(await why(shut), /may not write into its own folder/);
  chmodSync(shut, 0o700);
});

test("a full disk is said in words, and weft starts once there is room", { skip: !process.env.WEFT_SMALL_DISK && "there is no small disk" }, async () => {
  const [old, fresh] = ["old-", "new-"].map((n) => mkdtempSync(path.join(process.env.WEFT_SMALL_DISK, n)));
  const go = (dir) => startCore({ bin, args: ["-ui", ui, "-state", dir], onSay: () => {} });
  await (await go(old)).stop();
  const ballast = path.join(process.env.WEFT_SMALL_DISK, "ballast");
  const f = openSync(ballast, "w");
  try { for (;;) writeSync(f, Buffer.alloc(4096)); } catch (e) { assert.equal(e.code, "ENOSPC"); }
  closeSync(f);
  try {
    // With data that is there it may start, if nothing has to be written. Then the window warns.
    for (const dir of [old, fresh]) {
      const why = await go(dir).then(async (c) => { await c.stop(); return "it started"; }, (e) => e.why);
      assert.match(why, dir === old ? /The disk is full|it started/ : /The disk is full/);
    }
  } finally {
    rmSync(ballast);
  }
  for (const dir of [old, fresh]) {
    const core = await go(dir);
    const { mended } = await ask(core, "state").finally(() => core.stop());
    assert.equal(mended, "", "a full disk is no damage");
    rmSync(dir, { recursive: true, force: true });
  }
});

test("a core that stopped is noticed, also while a program that it started holds its output open", async () => {
  const file = path.join(state, "holds.mjs");
  writeFileSync(file, `import { spawn } from "node:child_process";
const p = spawn(process.execPath, ["-e", "setTimeout(() => {}, 20000)"], { stdio: ["ignore", "inherit", "inherit"], detached: true });
p.unref();
console.log(JSON.stringify({ url: "http://127.0.0.1:1/" }));
console.log(JSON.stringify({ app: String(p.pid) }));
setTimeout(() => {}, 20000);`);
  let left = 0;
  let stopped;
  const exit = new Promise((ok) => { stopped = ok; });
  const core = await startCore({ bin: process.execPath, args: [file], onApp: (pid) => { left = Number(pid); }, onExit: () => stopped("noticed") });
  try {
    for (let i = 0; i < 100 && !left; i++) await new Promise((r) => setTimeout(r, 50));
    core.kill();
    assert.equal(await Promise.race([exit, new Promise((r) => setTimeout(r, 6000, "not noticed"))]), "noticed");
  } finally {
    if (left) process.kill(left, "SIGKILL");
  }
});
