// The frame around the pages, in a small window: the pages keep their room, one bar at a time, and the keyboard.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-frame-"));
const project = path.join(tmp, "harbor");
const read = (f) => readFileSync(path.join(project, f), "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const file = (name) => win.getByRole("treeitem", { name, exact: true });
const menu = (label) => weft.evaluate(({ Menu }, l) => { for (const m of Menu.getApplicationMenu().items) m.submenu?.items.find((i) => i.label === l)?.click(); }, label);
const high = async (selector) => Math.round((await win.locator(selector).boundingBox())?.height ?? 0);
const focused = () => win.evaluate(() => document.activeElement?.closest("dialog") ? "dialog" : document.activeElement?.getAttribute("aria-label"));
async function type(text) {
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+End");
  await win.keyboard.type(text);
}

before(async () => {
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<!doctype html>\n<title>Harbor</title>\n<h1>Ferry</h1>\n");
  for (const n of ["one", "two", "three", "four", "five", "six", "seven", "eight"]) writeFileSync(path.join(project, `${n}-with-a-long-name.txt`), `${n}\nferry\n`);
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  // It can't be made so small that the panes and the pages get in each other's way. Only a small screen makes it smaller.
  // The room of a Mac changes by itself while windows open: its Dock gets wider and lower. weft hears of it a moment later.
  let size, least;
  await until(async () => {
    [size, least] = await weft.evaluate(({ BrowserWindow, screen }) => {
      const w = BrowserWindow.fromId(1);
      const { width, height } = screen.getDisplayMatching(w.getBounds()).workArea;
      return [w.getMinimumSize(), [Math.min(1100, width), Math.min(700, height)]];
    });
    return `${size}` === `${least}`;
  }, "it has a least size").catch(() => assert.deepEqual(size, least));
  await weft.evaluate(({ BrowserWindow }) => { const w = BrowserWindow.fromId(1); w.unmaximize(); w.setMinimumSize(1, 1); w.setSize(940, 620); });
  await win.waitForFunction(() => innerWidth < 1000);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("in a narrow window the page has the room", async () => {
  await until(async () => !(await win.getByRole("region", { name: "Terminal" }).count()), "the terminal shuts when the page is there");
  assert.equal(await win.locator(".weft > .right").count(), 0);
  // The page takes the new room in a moment, and glides there.
  await until(async () => {
    const [view, page] = [await win.locator(".view").boundingBox(), await win.locator("iframe").boundingBox()];
    return page.width > view.width * 0.7 || page.height > view.height * 0.7;
  }, "the page takes the room");
  await shoot("frame-small");
  // What the person opens stays.
  await button("Bottom pane").click();
  const kept = win.waitForResponse((r) => r.url().endsWith("/live/layout") && r.request().method() === "POST" && r.request().postDataJSON().rightSet); // not that of the bottom pane
  await button("Right pane").click();
  await win.locator(".weft > .right").waitFor();
  await kept;
  await win.reload();
  await win.locator("iframe").waitFor();
  await win.locator(".weft > .right").waitFor();
  await button("Right pane").click();
});

test("the page fits again when the window changes, until the person moves it", async () => {
  const wide = async () => (await win.locator("iframe").boundingBox()).width;
  await button("Bottom pane").click(); // so that it is the height that counts
  const height = (h) => weft.evaluate(({ BrowserWindow }, h) => { BrowserWindow.fromId(1).setSize(1100, h); }, h);
  await height(700);
  await win.waitForFunction(() => innerWidth <= 1100);
  const low = await win.evaluate(() => innerHeight);
  let was = 0;
  await until(async () => { const now = await wide(); const same = now === was; was = now; return same; }, "the page holds still");
  await height(840);
  const more = await win.waitForFunction((low) => innerHeight > low + 50, low, { timeout: 2000 }).catch(() => null); // a small screen has no more
  if (more) await until(async () => (await wide()) > was + 20, "the page is larger");
  await height(700);
  await until(async () => Math.abs((await wide()) - was) < 20, "and smaller again");
  await button("Bottom pane").click();
});

test("saving and closing work wherever the focus is", async () => {
  await button("Files").click();
  await file("one-with-a-long-name.txt").click();
  await type("mine");
  await file("one-with-a-long-name.txt").focus();
  await win.keyboard.press("ControlOrMeta+s");
  await until(() => read("one-with-a-long-name.txt") === "one\nferry\nmine", "it is saved");
  await type("!");
  await menu("Save All");
  await until(() => read("one-with-a-long-name.txt").endsWith("mine!"), "it is saved from the menu");
  await win.getByText("Saved", { exact: true }).waitFor();
  // The answer to a save can take long. What is typed and saved until then is no change by someone else.
  await win.evaluate(() => {
    const real = window.fetch;
    let slow = 1;
    window.fetch = async (...a) => {
      const r = await real(...a);
      if (String(a[0]).includes("/file/save") && slow-- > 0) { await new Promise((ok) => setTimeout(ok, 1000)); window.fetch = real; }
      return r;
    };
  });
  await type("?");
  await menu("Save");
  await until(() => read("one-with-a-long-name.txt").endsWith("mine!?"), "the first one is written");
  await type("#");
  await menu("Save");
  await until(() => read("one-with-a-long-name.txt").endsWith("mine!?#"), "the second one is written");
  await win.getByText("Saved", { exact: true }).waitFor();
  assert.equal(await win.getByText("changed outside of this tab").count(), 0);
  await file("one-with-a-long-name.txt").focus();
  await win.keyboard.press("ControlOrMeta+w");
  await win.getByRole("region", { name: "Code" }).waitFor({ state: "detached" });
  await win.keyboard.press("ControlOrMeta+w");
  await menu("Close File");
  assert.equal(await win.evaluate(() => 1 + 1), 2); // weft is still there
  const keys = await weft.evaluate(({ Menu }) => Menu.getApplicationMenu().items.flatMap((m) => m.submenu?.items ?? []).filter((i) => i.role === "close" || i.label === "Close File").map((i) => i.accelerator));
  assert.deepEqual(keys, ["CommandOrControl+W", "CommandOrControl+Shift+W"]);
});

test("the tab of the open file is always in sight", async () => {
  for (const n of ["one", "two", "three", "four", "five", "six", "seven", "eight"]) await file(`${n}-with-a-long-name.txt`).click();
  const inside = () => win.evaluate(() => {
    const [row, tab] = [document.querySelector(".files"), document.querySelector(".files .tab.on")].map((e) => e.getBoundingClientRect());
    return tab.left >= row.left - 1 && tab.right <= row.right + 1;
  });
  await until(async () => (await win.locator(".files .tab").count()) === 10 /* with the canvas and artifact */ && (await inside()), "the last tab");
  await file("one-with-a-long-name.txt").click();
  await until(inside, "the first tab");
});

test("one bar at a time, and the canvas and the code keep their room", async () => {
  await file("two-with-a-long-name.txt").click();
  await type("typed");
  await win.getByText("Not saved", { exact: true }).waitFor();
  await button("Search").click();
  await win.getByLabel("Search in files and pages").fill("ferry");
  await button("Replace").click();
  await win.getByLabel("Replace with").fill("boat");
  await win.getByRole("button", { name: /^Replace \d+ in/ }).click();
  const why = win.getByText(/Save two-with-a-long-name.txt first/);
  await why.waitFor();
  // The folder goes away: that is worse, so it is in front, and the other one is a click away.
  if (process.platform !== "win32") {
    renameSync(project, `${project}-moved`);
    await win.getByText(/The folder of harbor is gone/).waitFor();
    await why.waitFor({ state: "detached" });
    assert.ok(await win.getByRole("button", { name: "Save", exact: true }).isDisabled());
    await button("1 more").click();
    await why.waitFor();
    assert.ok((await high(".view")) >= 120, `the canvas is ${await high(".view")} high`);
    const code = await win.getByRole("region", { name: "Code" }).boundingBox();
    const foot = await win.locator("footer").boundingBox();
    assert.ok(code.y + code.height <= foot.y + 1, "nothing is pushed out of the window");
    await shoot("frame-bars");
    renameSync(`${project}-moved`, project);
    await win.getByText(/The folder of harbor is gone/).waitFor({ state: "detached" });
  }
  // What stood in the way is done, so nothing talks about it any more.
  await why.waitFor();
  await win.keyboard.press("ControlOrMeta+s");
  await why.waitFor({ state: "detached" });
});

test("a word that something went well goes by itself, and not while the person is on it", async () => {
  await button("History").click();
  await win.locator(".history [role=option]").last().click();
  await win.locator(".history").getByRole("button", { name: /Bring/ }).click();
  const toast = win.locator(".toast");
  await toast.waitFor();
  await shoot("frame-toast");
  await toast.hover();
  await new Promise((r) => setTimeout(r, 6500));
  assert.equal(await toast.count(), 1);
  await win.mouse.move(5, 5);
  await toast.waitFor({ state: "detached", timeout: 9000 });
});

test("the window for export has the keyboard, and gives it back", async () => {
  await win.getByRole("tab", { name: "Canvas" }).click();
  await button("Export").click();
  const dialog = win.getByRole("dialog", { name: "Export" });
  await dialog.waitFor();
  await until(async () => (await focused()) === "dialog", "the focus is in it");
  for (let i = 0; i < 12; i++) {
    await win.keyboard.press("Tab");
    assert.notEqual(await win.evaluate(() => document.activeElement?.closest(".weft main .bar, nav, aside") && "outside"), "outside");
  }
  await win.keyboard.press("Escape");
  await dialog.waitFor({ state: "detached" });
  assert.equal(await focused(), "Export");
});
