// Files, code tabs, and what happens when a file changes elsewhere, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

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
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  win.on("dialog", (d) => d.dismiss().catch(() => {})); // weft's own shell answers this one
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await win.getByRole("button", { name: "Files", exact: true }).click();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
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
  await until(async () => (await (await win.locator("iframe:not(.old)").elementHandle()).contentFrame()).evaluate(() => !!document.querySelector("footer")), "the page has it");
});

test("a file has the whole height beside the canvas, and the page goes on below it", async () => {
  const tab = (name) => win.getByRole("tab", { name, exact: true });
  const page = async () => (await win.locator("iframe:not(.old)").elementHandle()).contentFrame();
  await (await page()).evaluate(() => { window.mine = 1; });
  if (!await win.locator(".term").count()) await win.getByRole("button", { name: "Terminal", exact: true }).click();
  const [code, main, terminal] = await Promise.all([win.getByRole("region", { name: "Code" }), win.locator("main"), win.locator(".term").first()].map((l) => l.boundingBox()));
  assert.ok(code.y <= main.y + 40 && code.x === main.x && code.width === main.width, "right below the tabs");
  assert.ok(terminal.y >= code.y + code.height, "the terminal alone is at the bottom");
  await shoot("tabs");
  await tab("Canvas").click();
  await win.getByRole("region", { name: "Code" }).waitFor({ state: "detached" });
  assert.equal(await (await page()).evaluate(() => window.mine), 1, "the page did not load again");
  await tab("Row.jsx").click();
  await shows("return <b>row</b>");
  await tab("index.html").click();
  await shows("Split to Hvar");
  await win.getByRole("button", { name: "Terminal", exact: true }).click();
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
  await win.getByRole("button", { name: "Compare" }).click();
  const differs = win.getByRole("region", { name: "What is different" });
  await differs.locator(".del", { hasText: "theirs" }).waitFor();
  await differs.locator(".add", { hasText: "mine" }).waitFor();
  await shoot("changed");
  await win.getByRole("button", { name: "Take the other one" }).click();
  await shows("theirs");
  await win.getByRole("button", { name: "History", exact: true }).click();
  await win.getByRole("option", { name: /Closed, not saved|not saved/ }).first().waitFor(); // what was typed
  // The versions show for this file only.
  await win.locator(".files .tab", { hasText: "index.html" }).locator(".name").click();
  await shows("Split to Brac");
  await win.locator(".files .tab", { hasText: "notes.txt" }).locator(".name").click();
  await win.getByRole("button", { name: "History", exact: true }).click();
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

test("closing a tab asks before typed text goes away", async () => {
  await type("!");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await win.getByText("Save your changes to notes.txt?").waitFor();
  await win.getByRole("button", { name: "Cancel" }).click();
  await shows("mine!");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await win.getByRole("button", { name: "Don't save" }).click();
  assert.equal(read("notes.txt"), "one\ntwo\nmine");
  await until(async () => (await win.getByRole("button", { name: /^Close notes.txt/ }).count()) === 0, "the tab is closed");
});

test("a new file, by its folder and name", async () => {
  await win.getByRole("button", { name: "New file" }).click();
  const name = win.getByLabel("Name of the new file, with its folder");
  await until(() => name.evaluate((i) => i === document.activeElement), "the keyboard is in the field");
  await name.fill("web/new/a.css");
  await win.keyboard.press("Enter");
  await file("a.css").waitFor();
  await until(() => read("web/new/a.css") === "", "it exists");
});

test("a file is found by its name", async () => {
  await file("a.css").focus();
  await win.keyboard.press("ControlOrMeta+p");
  await win.getByLabel("Name of the file").fill("row");
  await win.getByRole("option", { name: /Row.jsx/ }).waitFor();
  await shoot("goto");
  await win.keyboard.press("Enter");
  await shows("export function Row");
});

test("files are renamed and deleted, with what is typed in them, and come back", async () => {
  await type("// typed");
  await file("Row.jsx").click({ button: "right" });
  await win.getByRole("menuitem", { name: "Copy path" }).waitFor();
  await shoot("file-menu");
  await win.getByRole("menuitem", { name: /^Rename/ }).click();
  const name = win.getByLabel("New name of Row.jsx");
  assert.equal(await name.evaluate((i) => i.value.slice(i.selectionStart, i.selectionEnd)), "Row");
  await name.fill("Line.jsx");
  await name.press("Enter");
  await file("Line.jsx").waitFor();
  await until(() => read("web/parts/Line.jsx").startsWith("export function Row") && !existsSync(full("web/parts/Row.jsx")), "it has another name");
  await shows("// typed");
  await win.getByText("Not saved", { exact: true }).waitFor();
  await win.getByText("Row.jsx is now Line.jsx.").waitFor();
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await until(() => existsSync(full("web/parts/Row.jsx")) && !existsSync(full("web/parts/Line.jsx")), "the old name");
  await shows("// typed");
  // A whole folder, with the keys.
  await file("web").focus();
  await win.keyboard.press("Delete");
  await win.getByRole("dialog").getByRole("button", { name: "Delete", exact: true }).click();
  await until(() => !existsSync(full("web")), "the folder is deleted");
  await win.getByText("web is deleted, with 2 files.").waitFor();
  await win.getByText("This file was deleted or moved").waitFor(); // what was typed there is still here
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await until(() => read("web/parts/Row.jsx").startsWith("export function Row") && existsSync(full("web/new/a.css")), "it is back");
  await win.getByRole("button", { name: /^Close Row.jsx/ }).click();
  await win.getByRole("button", { name: "Don't save" }).click();
});

test("a slow answer about a folder does not take files out of the list", async () => {
  await win.evaluate(() => {
    const own = window.fetch;
    window.fetch = async (address, o) => {
      const r = await own(address, o);
      if (!String(address).includes("/live/tree") || window.letGo) return r;
      await new Promise((ok) => (window.letGo = ok)); // it was read before the file was there
      window.fetch = own;
      return r;
    };
  });
  const again = win.getByRole("button", { name: "Read the folders again" });
  await again.click();
  await until(() => win.evaluate(() => !!window.letGo), "the first answer waits");
  writeFileSync(full("late.txt"), "late\n");
  await again.click();
  await file("late.txt").focus();
  await win.evaluate(() => window.letGo());
  await win.waitForTimeout(300);
  assert.equal(await file("late.txt").evaluate((e) => e === document.activeElement), true, "it went away, and the keys with it");
  rmSync(full("late.txt"));
  await again.click();
  await file("late.txt").waitFor({ state: "detached" });
});

test("a file has the focus under its new name, also when its folder is read again meanwhile", async () => {
  writeFileSync(full("early.txt"), "early\n");
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("early.txt").focus();
  await win.evaluate(() => {
    const own = window.fetch;
    let n = 0;
    window.fetch = async (address, o) => {
      const r = await own(address, o);
      if (String(address).includes("/live/tree")) await new Promise((ok) => setTimeout(ok, ++n * 200)); // the newest answer comes last
      return r;
    };
    window.sooner = () => (window.fetch = own);
  });
  await win.keyboard.press("F2");
  await win.getByLabel("New name of early.txt").fill("later.txt");
  await win.keyboard.press("Enter");
  await until(() => file("later.txt").evaluate((e) => e === document.activeElement, null, { timeout: 500 }), "the keys go on there");
  await win.evaluate(() => window.sooner());
  rmSync(full("later.txt"));
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("later.txt").waitFor({ state: "detached" });
});

test("a design stays on the canvas when it gets another name, and comes back when its deletion is undone", async () => {
  const design = (name) => win.getByRole("region", { name: `Design ${name}` });
  writeFileSync(full("plan.weft"), '<!doctype html>\n<html><head></head><body>\n<section data-board="One" style="position: absolute; width: 300px; height: 200px"></section>\n</body></html>\n');
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("plan.weft").click();
  await design("plan.weft").waitFor();
  await file("plan.weft").focus();
  await win.keyboard.press("F2");
  await win.getByLabel("New name of plan.weft").fill("trip.weft");
  await win.keyboard.press("Enter");
  await design("trip.weft").waitFor();
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await design("plan.weft").waitFor();
  await file("plan.weft").focus();
  await win.keyboard.press("Delete");
  await win.getByRole("dialog").getByRole("button", { name: "Delete", exact: true }).click();
  await design("plan.weft").waitFor({ state: "detached" });
  await win.getByRole("button", { name: "Undo", exact: true }).click();
  await design("plan.weft").waitFor();
  await win.getByRole("button", { name: "App", exact: true }).click();
  await win.getByRole("tab", { name: "Agent" }).click();
});

test("deleting asks first, until the person does not want that", async () => {
  writeFileSync(full("one.txt"), "1");
  writeFileSync(full("two.txt"), "2");
  await win.getByRole("button", { name: "Read the folders again" }).click();
  const ask = win.getByRole("dialog", { name: "Delete one.txt?" });
  await file("one.txt").focus();
  await win.keyboard.press("Delete");
  await ask.waitFor();
  await shoot("delete");
  await win.keyboard.press("Escape");
  await ask.waitFor({ state: "detached" });
  assert.equal(read("one.txt"), "1");
  assert.equal(await win.evaluate(() => document.activeElement.dataset.file), "one.txt");
  await win.keyboard.press("Delete");
  await ask.getByLabel("Don't ask again").check();
  await ask.getByRole("button", { name: "Delete", exact: true }).click();
  await until(() => !existsSync(full("one.txt")), "it is deleted");
  await until(() => win.evaluate(() => document.activeElement.dataset.file), "another row has the focus");
  await file("two.txt").focus();
  await win.keyboard.press("Delete");
  await until(() => !existsSync(full("two.txt")), "it is deleted without a question");
  assert.match(readFileSync(path.join(tmp, "state", "settings.json"), "utf8"), /"files.confirmDelete": false/);
  // Who goes to another file while the list is read again stays there: the next Delete is for that one.
  for (const f of ["go-1.txt", "go-2.txt", "go-3.txt"]) writeFileSync(full(f), f);
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("go-3.txt").waitFor();
  await win.route("**/live/files?**", async (r) => { await new Promise((ok) => setTimeout(ok, 700)); await r.continue(); });
  await file("go-1.txt").focus();
  await win.keyboard.press("Delete");
  await until(() => !existsSync(full("go-1.txt")), "the first is deleted");
  await file("go-3.txt").focus();
  await file("go-1.txt").waitFor({ state: "detached" });
  await win.waitForTimeout(200);
  assert.equal(await win.evaluate(() => document.activeElement.dataset.file), "go-3.txt");
  await win.unroute("**/live/files?**");
});

test("a file that is opened again while it closes without saving stays open", async () => {
  writeFileSync(full("again.txt"), "as it was");
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("again.txt").click();
  await shows("as it was");
  await type(" and more");
  await win.getByRole("button", { name: /^Close again.txt/ }).click();
  const slow = "**/live/history/draft?**";
  let kept = false;
  await win.route(slow, async (r) => { await new Promise((ok) => setTimeout(ok, 700)); kept = true; await r.continue(); });
  await win.getByRole("button", { name: "Don't save" }).click();
  await file("again.txt").click();
  await until(() => kept, "what was typed is kept first");
  await until(async () => (await lines()) === "as it was", "it is open again, without what was typed");
  await new Promise((r) => setTimeout(r, 600));
  assert.equal(await lines(), "as it was", "and stays open");
  await win.unroute(slow);
  await win.getByRole("button", { name: /^Close again.txt/ }).click();
});

test("files save themselves if the person wants that, but never over a change from elsewhere", async () => {
  const want = async (how) => {
    await win.getByRole("button", { name: "Settings", exact: true }).click();
    await win.getByRole("navigation", { name: "Parts of the settings" }).getByRole("button", { name: "Files" }).click();
    await win.getByLabel("Save by itself", { exact: true }).selectOption({ label: how });
    await shoot("files-settings");
    await win.getByRole("button", { name: "Close the settings" }).click();
  };
  writeFileSync(full("auto.txt"), "a");
  writeFileSync(full("other.txt"), "o");
  await want("A moment after you stop typing");
  await win.getByRole("button", { name: "Read the folders again" }).click();
  await file("auto.txt").click();
  await shows("a");
  await type("b");
  await until(() => read("auto.txt") === "ab", "it is saved a moment later");
  // Closing a tab at once saves too, and asks nothing.
  await type("c");
  await win.getByRole("button", { name: /^Close auto.txt/ }).click();
  await until(() => read("auto.txt") === "abc", "it is saved when it is closed");
  await until(async () => !(await win.getByRole("button", { name: /^Close auto.txt/ }).count()), "it is closed");

  // Something else changed it: both texts stay, and the person decides.
  await file("auto.txt").click();
  await shows("abc");
  await type("d");
  writeFileSync(full("auto.txt"), "from elsewhere");
  await new Promise((r) => setTimeout(r, 2500));
  assert.equal(read("auto.txt"), "from elsewhere");
  await shows("abcd");
  await win.getByRole("button", { name: /^Close auto.txt/ }).click();
  await win.getByRole("button", { name: "Don't save" }).click();

  await want("When you leave the file");
  await file("auto.txt").click();
  await shows("from elsewhere");
  await type("!");
  await new Promise((r) => setTimeout(r, 1500));
  assert.equal(read("auto.txt"), "from elsewhere");
  await file("other.txt").click();
  await until(() => read("auto.txt") === "from elsewhere!", "it is saved when another file is in front");
  await want("Never");
});

test("following the agent opens what it changes", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
  await win.getByRole("button", { name: "Follow the agent" }).click();
  await win.getByRole("combobox", { name: /^Message/ }).fill("write notes.txt one\\ntwo\\nagent");
  await win.keyboard.press("Enter");
  await until(() => win.evaluate(() => document.querySelector('.tab [aria-selected="true"]')?.textContent.includes("notes.txt")), "the file it changed is in front");
  await shoot("follow");
});
