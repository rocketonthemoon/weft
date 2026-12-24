// What becomes of files when something goes wrong, in the whole window.
import assert from "node:assert/strict";
import { execFile, execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { _electron } from "playwright-core";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-failures-"));
const project = path.join(tmp, "harbor");
const page = `<!doctype html>\n<title>Harbor</title>\n<h1>Split to Hvar</h1>\n<p class="soft">Friday 14 June</p>\n`;
const full = (f) => path.join(project, f);
const read = (f) => readFileSync(full(f), "utf8");
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last})`);
};
const file = (name) => win.getByRole("treeitem", { name, exact: true });
const button = (name) => win.getByRole("button", { name, exact: true });
const says = (text) => win.getByText(text).first().waitFor();
const git = (...args) => execFileSync("git", ["-c", "user.name=Ada", "-c", "user.email=ada@example.com", ...args], { cwd: project });
async function type(text) {
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+End");
  await win.keyboard.type(text);
}
const save = () => win.keyboard.press("ControlOrMeta+s");

async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(8000);
  win.on("dialog", (d) => d.dismiss().catch(() => {})); // Electron answers "leave this page?" before Playwright does
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
}

before(async () => {
  mkdirSync(full("web"), { recursive: true });
  writeFileSync(full("index.html"), page);
  writeFileSync(full("notes.txt"), "one\n");
  for (const n of ["a", "b", "c"]) writeFileSync(full(`web/${n}.txt`), `ferry ${n}\n`);
  git("init", "--quiet");
  git("add", ".");
  git("commit", "--quiet", "-m", "First");
  await start();
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await button("Files").click();
});
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("an earlier version of a file comes back from its history", async () => {
  await file("notes.txt").click();
  await type("two\n");
  await save();
  await until(() => read("notes.txt") === "one\ntwo\n", "it is saved");
  await type("three\n");
  await save();
  await until(() => read("notes.txt") === "one\ntwo\nthree\n", "it is saved again");
  await button("History").click();
  const versions = win.getByRole("listbox", { name: "Versions of notes.txt" }).getByRole("option");
  await until(async () => (await versions.count()) === 3, "three versions");
  await shoot("history");
  await versions.nth(1).click();
  await win.locator(".history .add", { hasText: "two" }).waitFor();
  await button("Bring this version back").click();
  await until(() => read("notes.txt") === "one\ntwo\n", "the second version is back");
  await until(async () => (await versions.count()) === 4, "the one before is kept too");
  await button("History").click();
  await until(async () => !(await win.locator(".view-lines").innerText()).includes("three"), "the editor shows it");
});

test("a file that was discarded comes back", async () => {
  writeFileSync(full("web/new.txt"), "never committed\n");
  await win.getByRole("button", { name: /^Source Control/ }).click();
  await win.locator(".row", { hasText: "new.txt" }).hover();
  await win.getByRole("button", { name: "Discard the changes to web/new.txt" }).click();
  await until(() => !existsSync(full("web/new.txt")), "it is gone");
  await button("Files").click();
  await win.getByText("Deleted in weft").waitFor();
  await shoot("deleted");
  await button("Bring web/new.txt back").click();
  await until(() => read("web/new.txt") === "never committed\n", "it is back");
  await win.getByText("Deleted in weft").waitFor({ state: "detached" });
});

test("a file that is protected stays as it is, and weft says why", { skip: process.getuid?.() === 0 && "root may write everything" }, async () => {
  const { chmodSync } = await import("node:fs");
  await file("notes.txt").click();
  chmodSync(full("notes.txt"), 0o444);
  await type("more");
  await save();
  await says(/protected, or you have no right/);
  assert.equal(read("notes.txt"), "one\ntwo\n");
  chmodSync(full("notes.txt"), 0o644);
  await save();
  await until(() => read("notes.txt").endsWith("more"), "it is saved now");
});

const unsaved = () => win.getByText("Not saved", { exact: true }).waitFor();
const editorSays = (text) => until(async () => (await win.locator(".view-lines").innerText()).replaceAll("\u00a0", " ").includes(text), `the editor shows ${text}`);
/** Everything that weft would ask the person, which should be nothing. */
const watchDialogs = () => weft.evaluate(({ dialog }) => { globalThis.asked = []; dialog.showMessageBoxSync = (...a) => { globalThis.asked.push(a.at(-1).message); return 1; }; });
async function close() {
  const over = weft.waitForEvent("close");
  await weft.evaluate(({ BrowserWindow }) => BrowserWindow.getAllWindows()[0].close());
  await over;
}
const again = async () => {
  await start();
  await win.getByRole("button", { name: /harbor/ }).first().click();
  await win.getByText("Layers", { exact: true }).waitFor();
};

test("the window breaks: text that was not saved is there again", async () => {
  await close();
  const { stdout } = await promisify(execFile)(process.execPath, [path.join(shellDir, "test", "crash-window.mjs"), shellDir, "index.html", "<!-- half a tho"], { env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") }, timeout: 60000 });
  const shows = JSON.parse(stdout.trim().split("\n").at(-1));
  assert.match(shows.text.replaceAll("\u00a0", " "), /<!-- half a tho/);
  assert.equal(shows.notSaved, true);
  assert.equal(read("index.html"), page);
  await again();
  await unsaved();
});

test("closing asks nothing, and the text is there the next time, still not saved", async () => {
  await type("ught -->");
  await watchDialogs();
  await close();
  await again();
  await unsaved();
  await editorSays("<!-- half a thought -->");
  await shoot("restored");
  assert.equal(read("index.html"), page);
  assert.equal(await win.getByRole("button", { name: "Close notes.txt" }).count(), 1, "the other tab too");
});

test("only if the text can't be kept, closing asks", { skip: process.platform === "win32" && "a folder can't be made to refuse so simply there" }, async () => {
  const drafts = path.join(tmp, "state", "drafts");
  await until(() => existsSync(drafts), "drafts are kept");
  renameSync(drafts, `${drafts}-away`);
  writeFileSync(drafts, "in the way");
  await button("Files").click();
  await file("notes.txt").click();
  await type("?");
  await says(/weft can't keep what you did not save/);
  const asked = await weft.evaluate(({ dialog, BrowserWindow }) => new Promise((ok) => {
    dialog.showMessageBoxSync = (w, o) => { ok(o.message); return 1; };
    BrowserWindow.getAllWindows()[0].close();
  }));
  assert.equal(asked, "Close without saving?");
  rmSync(drafts);
  renameSync(`${drafts}-away`, drafts);
  await win.keyboard.press("Backspace");
  await until(async () => (await win.getByText(/weft can't keep what/).count()) === 0, "it is kept again");
});

test("the file changed while weft was closed: the person decides", async () => {
  const over = weft.waitForEvent("close");
  if (process.platform === "win32") await weft.evaluate(({ app }) => app.quit());
  else weft.process().kill("SIGTERM"); // what a shutdown sends
  await over;
  writeFileSync(full("index.html"), page.replace("Hvar", "Vis"));
  await again();
  await win.locator(".tab", { hasText: "index.html" }).click();
  await says("This file changed outside of this tab, and you changed it here too.");
  assert.ok(read("index.html").includes("Vis"));
  await button("Keep mine").click();
  await until(() => read("index.html").includes("half a thought"), "mine is saved");
  await button("History").click();
  await until(async () => (await win.getByRole("option").count()) >= 2, "the other one is in the history");
  await button("History").click();
});

test("a file that is closed without saving can still be found in its history", async () => {
  await button("Files").click();
  await file("notes.txt").click();
  await type("thrown away by mistake");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await button("Don't save").click();
  await until(async () => (await win.getByRole("button", { name: /^Close notes.txt/ }).count()) === 0, "the tab is closed");
  await file("notes.txt").click();
  await button("History").click();
  await win.getByRole("option", { name: /Closed, not saved/ }).click();
  await button("Bring this version back").click();
  await until(() => read("notes.txt").includes("thrown away by mistake"), "it is back");
  await button("History").click();
});

test("a shutdown is never held up, not even by text that can't be kept", async () => {
  const drafts = path.join(tmp, "state", "drafts");
  renameSync(drafts, `${drafts}-away`);
  writeFileSync(drafts, "in the way");
  await type("?");
  await says(/weft can't keep what you did not save/);
  const began = Date.now();
  const over = weft.waitForEvent("close", { timeout: 9000 });
  if (process.platform === "win32") await weft.evaluate(({ BrowserWindow, app }) => { BrowserWindow.getAllWindows()[0].emit("query-session-end"); app.quit(); });
  else weft.process().kill("SIGTERM");
  await over;
  assert.ok(Date.now() - began < 8000);
  weft = null;
});
