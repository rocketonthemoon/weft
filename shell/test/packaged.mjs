// Checks the finished program: node test/packaged.mjs <program>. It has to work without the repository.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { chromium } from "playwright-core";

const program = path.resolve(process.argv[2]);
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-packaged-"));
const project = path.join(tmp, "harbor");
mkdirSync(project);
writeFileSync(path.join(project, "index.html"), "<title>Harbor</title><h1>The harbor is open</h1>");
const root = process.getuid?.() === 0 ? ["--no-sandbox"] : [];

// Nobody can run their own code as weft.
const node = spawnSync(program, [...root, "-e", "console.log('ran as node')", "--version"], { env: { ...process.env, ELECTRON_RUN_AS_NODE: "1", WEFT_STATE_DIR: path.join(tmp, "node") }, encoding: "utf8", timeout: 8000, killSignal: "SIGKILL" });
assert.ok(!node.error || node.error.code === "ETIMEDOUT", `${program} does not start: ${node.error}`);
assert.ok(!node.stdout.includes("ran as node"), "the program runs as Node.js");

const weft = spawn(program, [...root, "--remote-debugging-port=0"], { cwd: tmp, env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") }, stdio: ["ignore", "inherit", "pipe"] });
const over = new Promise((ok) => weft.once("exit", ok));
let browser;
try {
  const address = await new Promise((ok, fail) => {
    let said = "";
    weft.stderr.on("data", (d) => { said += d; const m = /DevTools listening on (ws:\S+)/.exec(said); if (m) ok(m[1]); });
    over.then((code) => fail(new Error(`weft ended with ${code}:\n${said}`)));
    setTimeout(() => fail(new Error(`weft did not start:\n${said}`)), 30_000).unref();
  });
  browser = await chromium.connectOverCDP(address);
  const context = browser.contexts()[0];
  const win = context.pages()[0] ?? await context.waitForEvent("page", { timeout: 20_000 });
  await win.getByRole("button", { name: "Open a folder" }).first().waitFor({ timeout: 20_000 });
  const opened = await win.evaluate(async (folder) => (await fetch("/live/projects", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ folder }) })).status, project);
  assert.equal(opened, 200);
  await win.reload(); // the choice was not made in the window
  await win.locator('.card[data-settled="true"]').getByRole("button", { name: "Run", exact: true }).click();
  await win.frameLocator("iframe").getByText("The harbor is open").waitFor({ timeout: 20_000 });
  console.log(`${path.basename(program)} works`);
} finally {
  await browser?.close().catch(() => {});
  weft.kill();
  if (await Promise.race([over, new Promise((ok) => setTimeout(ok, 15_000, "late").unref())]) === "late") weft.kill("SIGKILL");
  // Windows lets go of a folder a little after its programs ended. Node.js does not try again for the folder itself.
  for (let i = 1; ; i++) {
    try {
      rmSync(tmp, { recursive: true, force: true, maxRetries: 5 });
      break;
    } catch (e) {
      if (i === 40) throw e;
      await new Promise((r) => setTimeout(r, 250));
    }
  }
}
