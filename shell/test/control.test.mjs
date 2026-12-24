// An agent that uses weft: the app's programs and pages, terminals, git and other agents, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-control-"));
const project = path.join(tmp, "ferry");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;

const say = async (text) => {
  await win.getByRole("combobox", { name: /^Message/ }).fill(text);
  await win.keyboard.press("Enter");
};
const idle = () => win.waitForFunction(() => document.querySelector(".composer") && !document.querySelector(".note.busy"));
/** Asks the agent and gives what it said to that. */
const ask = async (text) => {
  const n = await win.locator(".thread .says").count();
  await say(text);
  await win.waitForFunction((n) => document.querySelectorAll(".thread .says").length > n, n);
  await idle();
  return win.locator(".thread .says").last().textContent();
};
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project);
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1><a href='book.html'>Book</a>");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(10000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await win.getByRole("button", { name: "Add an agent" }).click();
  await win.getByRole("button", { name: "Add your own by its command" }).click();
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save" }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
});
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("the agent sees what runs, and the person chooses when weft asks", async () => {
  assert.match(await ask("tool weft_state"), /"mayRun": true[\s\S]*"access": "risky"/);
  await win.getByLabel("What the agent may do in weft").selectOption("ask");
  await say("tool app_restart");
  const asks = win.getByRole("group", { name: "The agent asks" });
  await asks.waitFor();
  await win.locator(".thread .card").getByText(/^Restart /).waitFor();
  await shoot("asks");
  await asks.getByRole("button", { name: "Reject" }).click();
  await win.getByText(/The person said no to this/).waitFor();
  await idle();
  await win.getByLabel("What the agent may do in weft").selectOption("full");
  assert.match(await ask("tool app_restart"), /running at http/);
});
