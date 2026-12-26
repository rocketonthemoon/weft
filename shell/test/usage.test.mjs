// What the agent did, step by step with its time, and what it all used.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-usage-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;

const box = () => win.getByRole("combobox", { name: /^Message/ });
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
const ask = async (text) => { await box().fill(text); await win.keyboard.press("Enter"); };
const details = () => weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.find((i) => i.label === "View").submenu.items.find((i) => i.label.startsWith("Details")).click());
async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(15000);
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1><script src=trips.js></script>");
  writeFileSync(path.join(project, "trips.js"), "const trips = 3;\n");
  await start();
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await withRightPane(win);
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save" }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("each step shows with its time, and the turn with what it used", async () => {
  await ask("think What do they need?\nrun node -p 40+2\nwrite trips.js const trips = 4;\nused 1000 200 5000 0.25\nsay Done, it has four now.");
  const card = win.getByRole("button", { name: "Allow", exact: true });
  const ended = win.locator(".says", { hasText: "Done, it has four now." });
  await card.or(ended).first().waitFor();
  if (await card.count()) await card.click();
  await ended.waitFor();
  assert.equal(await win.locator(".time").count(), 0, "short until asked");
  await details();
 
  await win.getByText(/^Worked for .* s.*6\.2K tokens: 1K in, 200 out, 5K from the cache\. \$0\.25\.$/).waitFor();
  assert.ok(await win.locator(".time time").count() >= 4);
  await win.locator(".thinking", { hasText: "What do they need?" }).waitFor(); // the thought is open
  await shoot("details");
  await win.getByRole("searchbox", { name: "Find a step" }).fill("trips.js");
  await ended.waitFor({ state: "detached" });
  await win.getByRole("button", { name: "Failed", exact: true }).click();
  await win.getByText("No step has that in it.").waitFor();
  await win.getByRole("button", { name: "Hide the details" }).click();
  await ended.waitFor();
  assert.equal(await win.locator(".time").count(), 0);
});

test("/usage shows what the agents used, and never what they did not tell", async () => {
  await ask("say Nothing is told here.");
  await win.getByText("Nothing is told here.").last().waitFor();
  await box().fill("/us");
  await win.getByRole("option", { name: /usage/ }).click();
  const page = win.getByRole("region", { name: "Settings" });
  await page.getByRole("heading", { name: "Usage" }).waitFor();
  await page.getByText(/This thread 2 turns, .* of work, 6\.2K tokens, \$0\.25/).waitFor();
  await page.getByRole("button", { name: "Tokens 6.2K" }).click();
  await page.getByText("Agents told them for 1 of 2 turns.").waitFor();
  await page.getByRole("row", { name: /Skipper Small .* 2 6\.2K \$0\.25/ }).waitFor();
  await shoot("usage");
  await page.getByRole("button", { name: "12 months" }).click();
  await page.getByText(/^Most: 6\.2K tokens/).waitFor();
  await page.getByRole("checkbox", { name: "Only this project" }).check();
  await page.getByRole("row", { name: /Skipper/ }).waitFor();
});
