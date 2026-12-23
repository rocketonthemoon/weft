import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import os from "node:os";
import path from "node:path";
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

test("the core stops when the shell is killed", async () => {
  const js = `import { startCore } from ${JSON.stringify(pathToFileURL(path.join(here, "../src/core.mjs")).href)};
    const c = await startCore(${JSON.stringify({ bin, args: ["-ui", ui, "-state", path.join(state, "b")] })}); console.log(c.pid); setInterval(() => {}, 1000);`;
  const shell = spawn(process.execPath, ["--input-type=module", "-e", js], { stdio: ["ignore", "pipe", "inherit"] });
  const pid = Number(await new Promise((ok) => shell.stdout.once("data", (d) => ok(String(d)))));
  assert.ok(alive(pid));
  shell.kill("SIGKILL");
  assert.ok(await goneSoon(pid));
});

test("a core that can't start is an error, not a wait", async () => {
  await assert.rejects(startCore({ bin: process.execPath, args: ["-e", "process.exit(3)"] }), /code 3/);
  await assert.rejects(startCore({ bin: path.join(state, "missing") }), /ENOENT/);
});
