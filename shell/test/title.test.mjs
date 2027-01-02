// The title of weft. On Windows it is the bar of the window as well: the menus stand in it, and the system lays its buttons over its end.
import assert from "node:assert/strict";
import { mkdtempSync, rmSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-title-"));
const onWindows = { skip: process.platform !== "win32" && "only Windows has this bar" };
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last instanceof Error ? last : JSON.stringify(last)})`);
};
const item = (name) => win.getByRole("menuitem", { name, exact: true });
const focused = () => win.evaluate(() => document.activeElement?.textContent);
/** Where things are in the title, and what the system leaves free of it. */
const places = () => win.evaluate(() => {
  const at = (s) => document.querySelector(s).getBoundingClientRect();
  const free = navigator.windowControlsOverlay.getTitlebarAreaRect();
  const h1 = document.querySelector("h1");
  const box = h1.getBoundingClientRect(), pad = parseFloat(getComputedStyle(h1).paddingLeft);
  const words = box.width > 1 ? { left: box.left + pad, right: box.right - pad } : { left: at(".menus").right, right: at(".panes").left }; // not shown where there is no room
  return { shown: navigator.windowControlsOverlay.visible, free: free.right, high: free.height, header: at("header").height, menus: at(".menus").right, left: words.left, right: words.right, panes: at(".panes").left, end: at(".panes").right };
});
const fits = (p) => p.menus <= p.left && p.right <= p.panes && p.end <= p.free;

before(async () => {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await win.waitForSelector(".home");
});
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 200 });
});

test("only on Windows the menus stand in the title", async () => {
  if (process.platform === "win32") await item("File").waitFor();
  const names = await win.locator(".menus button").allTextContents();
  const all = await weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.map((m) => m.label.replaceAll("&", "")));
  assert.deepEqual(names, process.platform === "win32" ? all : []);
});

test("a name opens its menu below it, and shows that it is open", onWindows, async () => {
  await weft.evaluate(({ Menu }) => {
    const menu = Menu.getApplicationMenu().items.find((m) => m.label === "File").submenu;
    globalThis.opened = 0;
    menu.once("menu-will-show", () => { globalThis.opened++; });
  });
  await item("File").click();
  await until(() => weft.evaluate(() => globalThis.opened === 1), "the File menu opens");
  assert.equal(await item("File").getAttribute("aria-expanded"), "true");
  await weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.find((m) => m.label === "File").submenu.closePopup());
  await until(async () => (await item("File").getAttribute("aria-expanded")) === "false", "the File menu is shut");
});

test("Alt alone goes to the menus, and the arrows go through them", onWindows, async () => {
  await win.keyboard.press("Alt");
  assert.equal(await focused(), "File");
  await win.keyboard.press("ArrowRight");
  assert.equal(await focused(), "Edit");
  await win.keyboard.press("ArrowLeft");
  await win.keyboard.press("ArrowLeft");
  assert.equal(await focused(), "Help");
  await win.keyboard.press("Escape");
  await win.keyboard.press("Alt+x"); // the keys of something else
  assert.notEqual(await focused(), "File");
});

test("the menus leave the person where they were, as what they do is for there", onWindows, async () => {
  const text = win.locator(".home textarea");
  const inText = () => text.evaluate((e) => e === document.activeElement);
  const edit = (what) => weft.evaluate(({ Menu, BrowserWindow }, w) => { const m = Menu.getApplicationMenu().items.find((i) => i.role === "editmenu").submenu, b = BrowserWindow.getAllWindows()[0]; if (w === "shut") m.closePopup(); else m.items.find((i) => i.role === w).click({}, b, b.webContents); }, what);
  const open = () => until(async () => (await item("Edit").getAttribute("aria-expanded")) === "true", "the Edit menu is open");
  const shut = async () => { await edit("shut"); await until(async () => (await item("Edit").getAttribute("aria-expanded")) === "false", "the Edit menu is shut"); };
  await text.fill("some words");
  await item("Edit").click();
  await open();
  assert.equal(await inText(), true, "a click on a menu");
  await shut();
  await edit("selectall");
  await until(() => text.evaluate((e) => e.selectionStart === 0 && e.selectionEnd === e.value.length), "Select All chooses the text");
  for (const key of ["Alt", "ArrowRight", "Enter"]) await win.keyboard.press(key);
  await open();
  assert.equal(await inText(), true, "a menu with the keys");
  await shut();
  for (const key of ["Alt", "Alt"]) await win.keyboard.press(key);
  assert.equal(await inText(), true, "Alt goes back as well");
  // Held, or with the mouse, Alt is for something else.
  await win.keyboard.down("Alt");
  await win.waitForTimeout(600);
  await win.keyboard.up("Alt");
  assert.equal(await inText(), true, "Alt was held");
  await win.keyboard.down("Alt");
  await win.mouse.move(600, 400);
  await win.keyboard.up("Alt");
  assert.equal(await inText(), true, "Alt with the mouse");
  await text.fill("");
});

test("nothing in the title lies over something else, at each text size and in a large window", onWindows, async () => {
  // The home button stands before the menus once a project is open, and its name can be long.
  await win.evaluate(() => { document.querySelector(".menu-of").classList.add("beside"); document.querySelector("h1").textContent = "a-project-with-quite-a-long-name ".repeat(8); });
  await weft.evaluate(({ BrowserWindow }) => { const b = BrowserWindow.getAllWindows()[0]; b.setSize(...b.getMinimumSize()); });
  const dots = () => win.evaluate(() => devicePixelRatio);
  const usual = await dots();
  for (const size of [80, 100, 125, 150, 200]) {
    await win.evaluate((n) => window.weftShell.textSize(n), size);
    await until(async () => Math.abs((await dots()) / usual - size / 100) < 0.02, `the page has ${size}%`);
    // The system counts in whole pixels of the screen.
    await until(async () => { const p = await places(); return fits(p) && Math.abs(p.high - p.header) < 2 || Promise.reject(new Error(JSON.stringify(p))); }, `the title fits at ${size}%`);
  }
  await win.evaluate(() => window.weftShell.textSize(100));
  await until(async () => (await dots()) === usual, "the page has its usual size");
  // The page knows its new size a moment after the window has it. On a small screen the window fills it already.
  const whole = async (what, on) => {
    await weft.evaluate(({ BrowserWindow }, [w, o]) => { const b = BrowserWindow.getAllWindows()[0]; if (w === "full") b.setFullScreen(o); else if (o) b.maximize(); else b.unmaximize(); }, [what, on]);
    await until(async () => {
      const [is, wide, high] = await weft.evaluate(({ BrowserWindow }, w) => { const b = BrowserWindow.getAllWindows()[0], c = b.getContentBounds(); return [w === "full" ? b.isFullScreen() : b.isMaximized(), c.width, c.height]; }, what);
      const page = await win.evaluate(() => [innerWidth, innerHeight]);
      return is === on && Math.abs(page[0] - wide) < 2 && Math.abs(page[1] - high) < 2 || Promise.reject(new Error(JSON.stringify({ is, wide, high, page })));
    }, `the window changes its size (${what} ${on})`);
  };
  await whole("max", true);
  await until(async () => fits(await places()), "the title fits in a maximised window");
  await whole("max", false);
  await whole("full", true);
  await until(async () => { const p = await places(); return p.menus <= p.left && p.right <= p.panes && p.end <= (await win.evaluate(() => innerWidth)); }, "the title fits on the full screen");
  await whole("full", false);
  await until(async () => { const p = await places(); return p.shown && fits(p); }, "the buttons of the window are back");
});

test("the window is moved by its title, but not by what can be clicked there", onWindows, async () => {
  const region = (s) => win.locator(s).first().evaluate((e) => getComputedStyle(e).webkitAppRegion || getComputedStyle(e).getPropertyValue("-webkit-app-region") || getComputedStyle(e).getPropertyValue("app-region"));
  assert.equal(await region("header"), "drag");
  for (const s of [".menus button", ".panes button"]) assert.equal(await region(s), "no-drag");
  // The list of commands opens over the title, and a click there is for the list.
  await weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.find((m) => m.label === "View").submenu.items.find((i) => i.label === "All Commands…").click());
  await win.locator(".picker").waitFor();
  assert.equal(await region(".picker"), "no-drag");
  await win.keyboard.press("Escape");
});
