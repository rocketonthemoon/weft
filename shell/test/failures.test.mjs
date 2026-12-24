// What becomes of files when something goes wrong, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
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
