// Ctrl+K drops down a list with all that weft can do now.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-commands-"));
const project = path.join(tmp, "trips");
let weft, win;
const list = () => win.getByRole("dialog", { name: "All commands" });
const names = () => list().getByRole("option").evaluateAll((all) => all.map((o) => o.querySelector("span").textContent));
const front = () => win.locator(".files").getByRole("tab", { selected: true }).innerText();
const press = (k) => win.keyboard.press(k);
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `commands-${name}.png`) }) : undefined);

before(async () => {
  mkdirSync(project);
  writeFileSync(path.join(project, "index.html"), "<!doctype html><title>Trips</title><h1>Trips</h1>");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(10000);
  await win.waitForSelector("footer");
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("without a project it has only what can be done then", async () => {
  await press("ControlOrMeta+k");
  await list().waitFor();
  const all = await names();
  assert.ok(all.includes("Open a folder") && all.includes("Keyboard shortcuts"), String(all));
  for (const n of ["Go to a file", "Export", "Save", "New terminal"]) assert.ok(!all.includes(n), n);
  await press("ControlOrMeta+k"); // the same keys shut it
  await list().waitFor({ state: "detached" });
});

test("type, and Enter does it", async () => {
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await press("ControlOrMeta+k");
  await win.keyboard.type("open a fol");
  assert.deepEqual(await names(), ["Open a folder"]);
  await press("Enter");
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await win.getByRole("button", { name: "Left pane" }).focus();
  await press("ControlOrMeta+k");
  await shoot("list");
  assert.ok((await names()).includes("Show all pages"));
  await win.keyboard.type("source");
  await press("Enter");
  await win.locator('nav button[aria-label^="Source Control"][aria-pressed="true"]').waitFor();
  // By its keys, and with one that only shows when it is looked for.
  await press("ControlOrMeta+k");
  await win.keyboard.type(process.platform === "darwin" ? "cmd p" : "ctrl p");
  assert.equal((await names())[0], "Go to a file");
  await win.getByRole("combobox", { name: "What do you want to do?" }).fill("settings term");
  await press("Enter");
  await win.getByRole("region", { name: "Settings" }).getByRole("heading", { name: "Terminal" }).waitFor();
  await press("ControlOrMeta+k");
  for (const [word, name] of [["undo", "Take a change back"], ["theme", "Settings: Look"], ["commit", "Show Source Control"]]) {
    await win.getByRole("combobox", { name: "What do you want to do?" }).fill(word);
    assert.ok((await names()).includes(name), word);
  }
  await win.getByRole("combobox", { name: "What do you want to do?" }).fill("zzz");
  await win.getByText("weft has no command like this.").waitFor();
  await press("Escape");
  await list().waitFor({ state: "detached" });
});

test("Ctrl+S after it opens the list of keys", async () => {
  await press("ControlOrMeta+k");
  await list().waitFor();
  await press("ControlOrMeta+s");
  await list().waitFor({ state: "detached" });
  await win.getByRole("heading", { name: "Keyboard shortcuts" }).waitFor();
});

test("in the code editor and in a terminal the keys are theirs, and the menu opens it all the same", async () => {
  await press("ControlOrMeta+p");
  await win.keyboard.type("index");
  await win.getByRole("option", { name: /index\.html/ }).waitFor();
  await press("Enter");
  await win.locator(".monaco-editor textarea, .monaco-editor .native-edit-context").first().waitFor({ state: "attached" });
  await win.locator(".monaco-editor .view-lines").click();
  await press("ControlOrMeta+k");
  await win.waitForTimeout(300);
  assert.equal(await list().count(), 0);
  await press("Escape");
  const menu = () => weft.evaluate(({ Menu }) => { for (const m of Menu.getApplicationMenu().items) m.submenu?.items.find((i) => i.label === "All Commands…")?.click(); });
  await menu();
  await list().waitFor();
  assert.ok((await names()).includes("Save"));
  await win.keyboard.type("new term");
  await press("Enter");
  await win.locator(".term .xterm-helper-textarea").last().waitFor({ state: "attached" });
  await win.waitForFunction(() => !!document.activeElement?.closest(".term"));
  await press("Control+k");
  await win.waitForTimeout(300);
  assert.equal(await list().count(), 0);
  await menu();
  await win.keyboard.type("back to the canvas");
  await press("Enter");
  assert.equal(await front(), "Canvas");
});
