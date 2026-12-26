// The settings: a tab beside the canvas, and settings.json, in the whole window.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-settings-"));
const project = path.join(tmp, "harbor");
const state = path.join(tmp, "state");
const file = path.join(state, "settings.json");
const read = () => readFileSync(file, "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last}; file: ${(() => { try { return read(); } catch (e) { return e.message; } })()})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const tab = (name) => win.getByRole("tab", { name, exact: true });
const part = (name) => win.getByRole("navigation", { name: "Parts of the settings" }).getByRole("button", { name }).click();
const gear = () => win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: "Settings" });
const menu = (label) => weft.evaluate(({ Menu }, l) => { for (const m of Menu.getApplicationMenu().items) m.submenu?.items.find((i) => i.label === l)?.click(); }, label);
const variable = (name) => win.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);
const codeSize = () => win.locator(".view-line").first().evaluate((e) => getComputedStyle(e).fontSize);
const front = () => win.evaluate(() => dispatchEvent(new Event("focus")));
const zoom = async () => (await win.locator(".percent").textContent()).trim();

async function open() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: state } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
}

before(async () => {
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html>\n<title>Harbor</title>\n<h1>Ferry</h1>\n");
  await open();
});
after(async () => {
  await shut(weft, state);
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

test("the settings are a tab of their own, also without a project", async () => {
  await gear().click();
  assert.equal(await tab("Settings").getAttribute("aria-selected"), "true");
  await tab("Welcome").click();
  await win.getByRole("textbox", { name: "What should happen with the project" }).waitFor();
  await win.getByLabel("Settings", { exact: true }).and(win.locator("section")).waitFor({ state: "detached" });
  await tab("Settings").click();
  await shoot("settings-home");
  await button("Close the settings").click();
  assert.equal(await tab("Settings").count(), 0);
  await menu("Settings…");
  await tab("Settings").waitFor();
  await menu("Close File");
  await tab("Settings").waitFor({ state: "detached" });
  assert.throws(read, "nothing was set, so there is no file");
});

test("the keyboard shortcuts are a part of the settings, two keys away", async () => {
  await win.keyboard.press("ControlOrMeta+k");
  await win.keyboard.press("ControlOrMeta+s");
  await win.getByRole("heading", { name: "Keyboard shortcuts" }).waitFor();
  const keys = (name) => win.locator("dl > div", { has: win.getByText(name, { exact: true }) }).locator("kbd").allTextContents();
  assert.deepEqual(await keys("Go to a file"), [process.platform === "darwin" ? "⌘" : "Ctrl", "P"]);
  await shoot("settings-keys");
  await win.getByRole("searchbox", { name: "Search settings" }).fill("new term");
  await until(async () => (await win.locator("dl > div").count()) === 1, "only what fits");
  assert.equal((await keys("New terminal")).at(-1), "`");
  await win.getByRole("searchbox", { name: "Search settings" }).fill("nothing like it");
  await win.getByText("No setting has “nothing like it” in it.").waitFor();
  await button("Close the settings").click();
  await menu("Keyboard Shortcuts");
  await win.getByRole("heading", { name: "Keyboard shortcuts" }).waitFor();
  await button("Close the settings").click();
});

test("a setting takes effect at once, and stands in the file only while it differs", async () => {
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await win.keyboard.press("ControlOrMeta+,");
  await part("Look");
  await button("Accent colour: Violet").click();
  await until(async () => (await variable("--blue")) === "#7c5cd6", "the accent is violet");
  await until(() => read().includes('"look.accentColor": "#7c5cd6"'), "it stands in the file");
  await shoot("settings-look");
  await button("Set Accent colour back to Linen").click();
  await until(async () => (await variable("--blue")) === "#f1f0ed", "the accent is linen");
  await until(() => !read().includes("accentColor"), "it is out of the file");

  await part("Canvas");
  await button("Background: Night blue").click();
  await until(() => win.locator(".view").evaluate((e) => getComputedStyle(e).backgroundColor === "rgb(26, 34, 48)"), "the canvas is blue");
  await part("Code editor");
  const size = win.getByRole("spinbutton", { name: "Text size" });
  await size.fill("90");
  await size.press("Enter");
  await win.getByText("Text size is a whole number from 8 to 32.").waitFor();
  assert.equal(await size.inputValue(), "13");
  await size.fill("20");
  await size.press("Enter");
  await until(() => read().includes('"editor.fontSize": 20'), "the size stands in the file");
  assert.equal(await win.getByText("Text size is a whole number").count(), 0);
  await shoot("settings-editor");
});

test("search finds settings in every part", async () => {
  const search = win.getByRole("searchbox", { name: "Search settings" });
  await search.fill("text size");
  assert.equal(await win.getByRole("spinbutton", { name: "Text size" }).count(), 2);
  await shoot("settings-search");
  await search.fill("exa");
  await button("Web search").last().click();
  await win.getByRole("heading", { name: "Web search for agents" }).waitFor();
  assert.equal(await search.inputValue(), "");
  await search.fill("nothing like this");
  await win.getByText("No setting has “nothing like this” in it.").waitFor();
  await search.fill("");
});

test("settings.json is edited in the tab, and a mistake in it takes nothing away", async () => {
  await button("Open settings.json").click();
  await until(async () => (await codeSize()) === "20px", "the code has the size that was set");
  await win.getByText(file).waitFor();
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+a");
  await win.keyboard.insertText('// mine\n{\n  "editor.fontSize": 16\n  "canvas.wheel": "zoom"\n}\n');
  await win.getByText("Line 4 of settings.json: A comma is missing.").waitFor();
  assert.equal(await codeSize(), "20px");
  await shoot("settings-json-wrong");
  await until(() => read().includes("// mine"), "what was typed is saved all the same");
  await button("Show the controls").click();
  await part("Code editor");
  await win.getByRole("checkbox", { name: "Wrap long lines" }).click();
  await win.getByText("Mend that first").waitFor();
  assert.equal(await win.getByRole("checkbox", { name: "Wrap long lines" }).isChecked(), false);
  assert.ok(!read().includes("wordWrap"));
  await button("Show it").click();
  await until(async () => (await win.locator(".line-numbers.active-line-number").textContent()) === "4", "it shows the line");
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+a");
  await win.keyboard.insertText('// mine\n{\n  "editor.fontSize": 16,\n  "canvas.wheel": "zoom",\n}\n');
  await until(async () => (await codeSize()) === "16px", "the new size counts");
  assert.equal(await win.getByText(/^Line \d+ of settings.json/).count(), 0);
  await shoot("settings-json");
});

test("the names and values are offered while typing", async () => {
  await win.keyboard.press("ControlOrMeta+a");
  await win.keyboard.insertText('// mine\n{\n  "editor.minimap": true // no comma here\n  \n}\n');
  await win.keyboard.press(process.platform === "darwin" ? "Meta+ArrowUp" : "Control+Home"); // to the top
  for (let i = 0; i < 3; i++) await win.keyboard.press("ArrowDown");
  await win.keyboard.press("End");
  await win.keyboard.type('"canvas.wh', { delay: 40 });
  await win.locator(".suggest-widget.visible").getByText("canvas.wheel").first().waitFor();
  await shoot("settings-json-offer");
  await win.waitForTimeout(400); // the list takes no Enter right after it opens
  await win.keyboard.press("Enter");
  await until(() => /"canvas\.wheel": "move",/.test(read()), "the name is put in with its value");
  assert.match(read(), /"editor\.minimap": true, \/\/ no comma here/);
  assert.equal(await win.getByText(/^Line \d+ of settings.json/).count(), 0);
});

test("another program's change is taken over, and not overwritten", async () => {
  await tab("Canvas").click();
  await tab("Settings").click(); // the file is still shown
  writeFileSync(file, '{\n  // from outside\n  "canvas.wheel": "zoom",\n  "editor.fontSize": 24\n}\n');
  await front();
  await until(async () => (await codeSize()) === "24px", "the change from outside counts");
  await button("Show the controls").click();
  writeFileSync(file, '{\n  // from outside, again\n  "canvas.wheel": "zoom"\n}\n');
  await part("Terminal");
  await win.getByRole("checkbox", { name: "Blinking cursor" }).click();
  await win.getByText("settings.json was changed by another program meanwhile.").waitFor();
  assert.ok(read().includes("again") && !read().includes("Blink"));
  await win.getByRole("checkbox", { name: "Blinking cursor" }).click();
  await until(() => read().includes('"terminal.cursorBlink": true') && read().includes("// from outside, again"), "now it is set");
});

test("the wheel zooms the canvas, and the settings are there after a new start", async () => {
  await tab("Canvas").click();
  const before = await zoom();
  const v = await win.locator(".view").boundingBox();
  await win.mouse.move(v.x + v.width - 30, v.y + 60);
  await win.mouse.wheel(0, 100);
  await until(async () => (await zoom()) !== before, "the wheel zooms");
  await shut(weft, state);
  writeFileSync(file, read().replace('"terminal.cursorBlink": true', '"terminal.cursorBlink": true,\n  "look.accentColor": "#1f7a45"'));
  await open();
  await until(async () => (await variable("--blue")) === "#1f7a45", "the accent is green from the start");
});

test("how long to wait before saving is asked only when weft waits", async () => {
  if (!(await tab("Settings").count()) || (await tab("Settings").getAttribute("aria-selected")) !== "true") await gear().click();
  if (await button("Show the controls").count()) await button("Show the controls").click();
  await part(/^Files/);
  const how = win.getByLabel("Save by itself", { exact: true });
  const wait = win.getByLabel("Wait before saving", { exact: true });
  await how.selectOption({ label: "Never" });
  await wait.waitFor({ state: "detached" });
  await how.selectOption({ label: "A moment after you stop typing" });
  await wait.waitFor();
  assert.equal(await wait.inputValue(), "1000");
  await shoot("settings-wait");
  await how.selectOption({ label: "When you leave the file" });
  await wait.waitFor({ state: "detached" });
  await how.selectOption({ label: "Never" });
});
