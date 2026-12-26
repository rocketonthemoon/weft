// What a key, a click or a restart must not do: change what the person did not mean to change, or bring back what they put away.
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-fields-"));
const project = path.join(tmp, "harbor");
const file = path.join(project, "card.weft");
const shot = path.join(tmp, "card.png");
const app = createServer((q, r) => { r.setHeader("content-type", "text/html"); r.end("<!doctype html><title>Other</title><h1>Another app</h1>"); });
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last}; bars: ${await win.locator(".bars").allTextContents()})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const field = (name) => win.locator(".panel").getByLabel(name, { exact: true });
const text = () => readFileSync(file, "utf8");
const terminal = () => win.getByRole("region", { name: "Terminal" }).count();
const drawing = () => win.getByRole("region", { name: "Design card.weft" });

before(async () => {
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), `<!doctype html><title>Harbor</title><h1>Ferry</h1><a href="/about.html">About</a>`);
  writeFileSync(path.join(project, "about.html"), `<!doctype html><title>About</title><a href="/index.html">Home</a>`);
  writeFileSync(file, `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><style>[data-board] { position: absolute; background: #ffffff; } * { box-sizing: border-box; }</style></head>
<body>
  <section data-board="Card" style="left: 0px; top: 0px; width: 600px; height: 400px;">
    <div style="position: absolute; left: 40px; top: 40px; width: 200px; height: 100px; display: flex; flex-direction: row; padding: 4px 24px; background-color: #0b655e;" data-name="Bar"><div style="width: 40px; height: 40px; background-color: #ffffff;"></div></div>
  </section>
</body></html>
`);
  await new Promise((ok) => app.listen(0, "127.0.0.1", ok));
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await withRightPane(win);
  await weft.evaluate(({ dialog }, [dir, to]) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] });
    dialog.showSaveDialog = async () => ({ canceled: false, filePath: to });
  }, [project, shot]);
});
after(async () => {
  app.close();
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("an app without a project has a way back to the home screen, and no tools that do nothing", async () => {
  await win.getByLabel("Address of your running app").fill(`localhost:${app.address().port}`);
  await win.keyboard.press("Enter");
  await win.locator("iframe").first().waitFor();
  // Comments and pictures for an agent belong to a project.
  assert.deepEqual(await win.locator(".tools button").evaluateAll((l) => l.map((b) => b.getAttribute("aria-label"))), ["Use the app", "Move the canvas"]);
  await button("Move the canvas").click();
  assert.equal(await button("Move the canvas").getAttribute("aria-pressed"), "true");
  await button("Home").click();
  // The field for the address is always there, so it says nothing about the home screen.
  await until(async () => !(await win.locator("iframe").count()), "the app's page is gone");
  await button("Open a folder").first().waitFor();
  assert.equal(await button("Home").count(), 0);
});

test("the index file is the same page as its folder", async () => {
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  const page = await until(() => win.frames().find((f) => /localhost:\d+\/$/.test(f.url()) && f !== win.mainFrame()), "the first page is there");
  await page.getByRole("link", { name: "About" }).evaluate((a) => a.click());
  const about = await until(() => win.frames().find((f) => f.url().endsWith("/about.html")), "the link goes to its page");
  await about.getByRole("link", { name: "Home" }).evaluate((a) => a.click());
  const pages = win.locator("aside .row", { hasText: /^\// });
  await until(async () => /^\/(?!about)/.test((await pages.and(win.locator(".on")).locator(".m").textContent()).trim()), "the first page is the one in use again");
  const paths = (await pages.locator(".m").allTextContents()).map((t) => t.trim());
  assert.equal(paths.length, 2, paths.join(" | "));
  assert.ok(!paths.some((n) => n.startsWith("/index.html")), paths.join(" | "));
});

test("a terminal that was put away stays away", async () => {
  const pane = button("Bottom pane");
  if ((await pane.getAttribute("aria-pressed")) === "false") await pane.click();
  await until(terminal, "the terminal is there");
  const kept = win.waitForResponse((r) => r.url().endsWith("/live/layout") && r.request().method() === "POST" && r.request().postDataJSON().bottomShut);
  await pane.click();
  await kept;
  await win.reload();
  await win.locator("iframe").first().waitFor();
  await win.waitForTimeout(500);
  assert.equal(await terminal(), 0);
  await button("Bottom pane").click();
  await until(terminal, "and it comes when it is asked for");
});

test("Esc in a field puts back what was there", async () => {
  await win.locator("aside .row", { hasText: /^\s*card\s*$/ }).click();
  await drawing().waitFor();
  const before = text();
  await until(() => win.frames().find((f) => f.url() === "about:srcdoc")?.locator("[data-board] > div").count(), "the layer is there");
  await win.getByRole("treeitem", { name: "Bar" }).click();
  await until(async () => (await field("W").inputValue()) === "200", "the layer is chosen");
  await field("W").fill("999");
  await win.keyboard.press("Escape");
  assert.equal(await field("W").inputValue(), "200");
  await field("Fill, as #RRGGBB").fill("#ff0000");
  await win.keyboard.press("Escape");
  assert.equal(await field("Fill, as #RRGGBB").inputValue(), "#0B655E");
  // One number would say what is only true of the top.
  assert.equal(await field("Padding").inputValue(), "");
  assert.equal(await field("Padding").getAttribute("placeholder"), "Mixed");
  await win.waitForTimeout(700);
  assert.equal(text(), before);
});

test("keys do nothing to what lies behind a window", async () => {
  const before = text();
  await button("Export").click();
  const dialog = win.getByRole("dialog", { name: "Export" });
  await dialog.getByRole("button", { name: "Export", exact: true }).click();
  await until(() => existsSync(shot), "the picture is written");
  await dialog.getByText("card.png").waitFor();
  await until(() => win.evaluate(() => !!document.activeElement.closest("dialog")), "the keys are for the window again");
  await win.evaluate(() => document.activeElement.blur());
  await win.keyboard.press("Delete");
  await win.keyboard.press("Backspace");
  await win.waitForTimeout(700);
  assert.equal(text(), before);
  await win.keyboard.press("Escape");
  await dialog.waitFor({ state: "detached" });
  assert.equal(await field("W").inputValue(), "200"); // and it is still chosen
});

test("a number in the settings can be left as it was", async () => {
  await button("Settings").first().click();
  const settings = win.getByRole("region", { name: "Settings" });
  await settings.getByRole("button", { name: /^Code editor/ }).first().click();
  const size = settings.locator("input[type=number]").first();
  const was = await size.inputValue();
  await size.fill("31");
  await win.keyboard.press("Escape");
  assert.equal(await size.inputValue(), was);
  assert.equal(await settings.count(), 1); // Esc was for the field, not for the settings
});

test("what a key closes gives the keyboard to its neighbour", async () => {
  const tabs = win.getByRole("tablist", { name: "Open tabs" });
  const close = tabs.getByRole("button", { name: "Close the settings" });
  await close.focus();
  await win.keyboard.press("Enter");
  await close.waitFor({ state: "detached" });
  await until(() => tabs.evaluate((t) => t.contains(document.activeElement)), "the keyboard is still in the row of tabs");
});
