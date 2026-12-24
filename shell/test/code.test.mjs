// Files, code tabs, and what happens when a file changes elsewhere, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-code-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const page = `<!doctype html>\n<title>Harbor</title>\n<h1>Split to Hvar</h1>\n<p class="soft">Friday 14 June</p>\n`;
const full = (f) => path.join(project, f);
const read = (f) => readFileSync(full(f), "utf8");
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
const file = (name) => win.getByRole("treeitem", { name, exact: true });
const lines = () => win.locator(".view-line").allTextContents().then((l) => l.map((x) => x.replaceAll("\u00a0", " ")).join("\n"));
const shows = (text) => until(async () => (await lines()).includes(text), `the editor shows ${text}`);
/** Types at the end of the file. */
async function type(text) {
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+End");
  await win.keyboard.type(text);
}
const save = () => win.keyboard.press("ControlOrMeta+s");

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(full("web/parts"), { recursive: true });
  writeFileSync(full("index.html"), page);
  writeFileSync(full("notes.txt"), "one\ntwo\n");
  writeFileSync(full("web/parts/Row.jsx"), "export function Row() {\n  return <b>row</b>;\n}\n");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await weft.firstWindow({ timeout: 15000 });
  win.setDefaultTimeout(6000);
  win.on("dialog", (d) => d.dismiss().catch(() => {})); // weft's own shell answers this one
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await win.getByRole("button", { name: "Files", exact: true }).click();
});
after(async () => {
  await weft?.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a file opens from its folder, and what is typed is saved and shown on the page", async () => {
  await file("web").click();
  await file("parts").click();
  await file("Row.jsx").click();
  await shows("return <b>row</b>");
  await shoot("code");
  await file("index.html").click();
  await shows("Split to Hvar");
  await type("<footer>Typed here</footer>");
  await win.getByText("Not saved", { exact: true }).waitFor();
  assert.equal(read("index.html"), page);
  await save();
  await win.getByText("Saved", { exact: true }).waitFor();
  assert.equal(read("index.html"), `${page}<footer>Typed here</footer>`);
  await until(async () => (await (await win.locator("iframe").elementHandle()).contentFrame()).evaluate(() => !!document.querySelector("footer")), "the page has it");
});

test("a change made elsewhere is there at once, as long as nothing was typed", async () => {
  writeFileSync(full("index.html"), page.replace("Hvar", "Brac"));
  await shows("Split to Brac");
  await win.getByText("Saved", { exact: true }).waitFor();
});

test("no text is lost when a file changes elsewhere while you type", async () => {
  await file("notes.txt").click();
  await shows("two");
  await type("mine");
  writeFileSync(full("notes.txt"), "one\ntheirs\n");
  await save(); // at once, before weft looked at the file by itself
  await win.getByText("This file changed outside of this tab").waitFor();
  assert.equal(read("notes.txt"), "one\ntheirs\n");
  await shows("mine");
  await shoot("changed");
  await win.getByRole("button", { name: "Take the other one" }).click();
  await shows("theirs");
  // What was typed can be brought back.
  await win.locator(".view-lines").click();
  await win.keyboard.press("ControlOrMeta+z");
  await shows("mine");
  await win.getByText("Not saved", { exact: true }).waitFor();
  await save();
  await until(() => read("notes.txt") === "one\ntwo\nmine", "it is saved");
});

test("a deleted file keeps its text here, and can be saved again", async () => {
  rmSync(full("notes.txt"));
  await win.getByText("This file was deleted or moved").waitFor();
  await win.getByRole("button", { name: "Save it again" }).click();
  await until(() => read("notes.txt") === "one\ntwo\nmine", "it is there again");
});

test("closing asks before typed text goes away: a tab, the window", async () => {
  await type("!");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await win.getByText("Save your changes to notes.txt?").waitFor();
  await win.getByRole("button", { name: "Cancel" }).click();
  const asked = await weft.evaluate(({ dialog, BrowserWindow }) => new Promise((ok) => {
    dialog.showMessageBoxSync = (w, o) => { ok(o.message); return 1; };
    BrowserWindow.getAllWindows()[0].close();
  }));
  assert.equal(asked, "Close without saving?");
  await shows("mine!");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await win.getByRole("button", { name: "Don't save" }).click();
  assert.equal(read("notes.txt"), "one\ntwo\nmine");
  assert.equal(await win.getByRole("button", { name: /^Close notes.txt/ }).count(), 0);
});

test("a new file, by its folder and name", async () => {
  await win.getByRole("button", { name: "New file" }).click();
  await win.getByLabel("Name of the new file, with its folder").fill("web/new/a.css");
  await win.keyboard.press("Enter");
  await file("a.css").waitFor();
  await until(() => read("web/new/a.css") === "", "it exists");
});

test("following the agent opens what it changes", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await win.getByRole("button", { name: "Add your own by its command" }).click();
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await win.getByRole("button", { name: "Follow the agent" }).click();
  await win.getByRole("combobox", { name: /^Message/ }).fill("write notes.txt one\\ntwo\\nagent");
  await win.keyboard.press("Enter");
  await until(() => win.evaluate(() => document.querySelector('.tab [aria-current="true"]')?.textContent.includes("notes.txt")), "the file it changed is in front");
  await shoot("follow");
});
