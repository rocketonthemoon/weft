// What becomes of files when something goes wrong, in the whole window.
import assert from "node:assert/strict";
import { execFile, execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-failures-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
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
/** Opens a file, and waits until it is in front: what is typed before that goes into the file that was. */
async function openFile(name) {
  await file(name).click();
  await win.waitForFunction((n) => document.querySelector('.tab [aria-selected="true"]')?.textContent.includes(n), name);
}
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
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  win.on("dialog", (d) => d.dismiss().catch(() => {})); // Electron answers "leave this page?" before Playwright does
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
}

/** Moves a folder of weft's own. Windows refuses that while a file in it is open, such as one that weft writes at this moment. */
const move = async (from, to) => {
  for (let i = 1; ; i++) {
    try { return renameSync(from, to); } catch (e) {
      if (process.platform !== "win32" || i === 60 || !["EPERM", "EACCES", "EBUSY"].includes(e.code)) throw e;
      await new Promise((ok) => setTimeout(ok, 50));
    }
  }
};

before(async () => {
  mkdirSync(full("web"), { recursive: true });
  writeFileSync(full("index.html"), page);
  writeFileSync(full("notes.txt"), "one\n");
  for (const n of ["a", "b", "c"]) writeFileSync(full(`web/${n}.txt`), `ferry ${n}\n`);
  git("init", "--quiet");
  git("add", ".");
  git("commit", "--quiet", "-m", "First");
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  await start();
  await withRightPane(win);
  await win.getByRole("button", { name: "Open a folder" }).first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").waitFor();
  await button("Files").click();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("an earlier version of a file comes back from its history", async () => {
  await openFile("notes.txt");
  await type("tw");
  await save();
  await until(() => read("notes.txt") === "one\ntw", "it is saved");
  await type("o\n"); // saved within 10 seconds: one version
  await save();
  await until(() => read("notes.txt") === "one\ntwo\n", "it is saved");
  await new Promise((r) => setTimeout(r, 10_200));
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
  await win.getByRole("button", { name: /^Trash/ }).click();
  await win.getByText("web/new.txt").waitFor();
  await shoot("deleted");
  await button("Bring web/new.txt back").click();
  await until(() => read("web/new.txt") === "never committed\n", "it is back");
  await win.getByText("Trash is empty").waitFor();
  await win.getByRole("button", { name: /^Files/ }).click();
});

test("a file that is protected stays as it is, and weft says why", { skip: process.getuid?.() === 0 && "root may write everything" }, async () => {
  const { chmodSync } = await import("node:fs");
  await openFile("notes.txt");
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
  await weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).close());
  await over;
}
const again = async () => {
  await start();
  await win.getByRole("button", { name: /harbor/ }).first().click();
  await win.getByText(/^Layers of /).waitFor();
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
  await move(drafts, `${drafts}-away`);
  writeFileSync(drafts, "in the way");
  await button("Files").click();
  await openFile("notes.txt");
  await type("?");
  await says(/weft can't keep what you did not save/);
  const asked = await weft.evaluate(({ dialog, BrowserWindow }) => new Promise((ok) => {
    dialog.showMessageBoxSync = (w, o) => { ok(o.message); return 1; };
    BrowserWindow.fromId(1).close();
  }));
  assert.equal(asked, "Close without saving?");
  rmSync(drafts);
  await move(`${drafts}-away`, drafts);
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
  await win.locator(".files .tab", { hasText: "index.html" }).click();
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
  await openFile("notes.txt");
  await type("thrown away by mistake");
  await win.getByRole("button", { name: /^Close notes.txt/ }).click();
  await button("Don't save").click();
  await until(async () => (await win.getByRole("button", { name: /^Close notes.txt/ }).count()) === 0, "the tab is closed");
  await openFile("notes.txt");
  await button("History").click();
  await win.getByRole("option", { name: /Closed, not saved/ }).click();
  await button("Bring this version back").click();
  await until(() => read("notes.txt").includes("thrown away by mistake"), "it is back");
  await button("History").click();
});

/** The core that this weft started. */
async function corePid() {
  const me = await weft.evaluate(() => process.pid); // on Windows a shell can be in between
  const list = process.platform === "win32"
    ? execFileSync("powershell", ["-NoProfile", "-Command", `Get-CimInstance Win32_Process -Filter "ParentProcessId=${me}" | ForEach-Object { "$($_.ProcessId) $($_.Name)" }`]).toString()
    : execFileSync("ps", ["-A", "-o", "pid=,ppid=,command="]).toString().split("\n").map((l) => l.trim().split(/\s+/)).filter((f) => f[1] === String(me)).map((f) => `${f[0]} ${f.slice(2).join(" ")}`).join("\n");
  return Number(/^(\d+) .*weft-core/m.exec(list)?.[1]);
}

test("the core is killed while an agent works: weft starts it again, and nothing is lost", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
  await win.getByRole("combobox", { name: /^Message/ }).fill("write web/a.txt by the agent\nwait");
  await win.keyboard.press("Enter");
  await until(() => read("web/a.txt") === "by the agent", "the agent wrote");
  await type(" typed before");
  const old = await corePid();
  assert.ok(old > 0);
  // The person saves while nothing answers, and once more when a new core is there that does not have the project yet.
  // Neither works, but that is over soon, so it must not hide what weft says then.
  let early = 0;
  await win.route("**/live/state", async (r) => {
    early++;
    const answer = win.waitForResponse(/file\/save/);
    await save();
    assert.equal((await answer).status(), 409);
    await r.continue();
  }, { times: 1 });
  process.kill(old, "SIGKILL");
  await save();
  await says(/A part of weft stopped, so weft started it again/);
  assert.notEqual(await corePid(), old);
  assert.equal(early, 1);
  await unsaved();
  await editorSays("typed before");
  await says(/weft was closed while the agent worked.*changed 1 file/);
  await shoot("core-back");
  await win.locator("iframe").first().waitFor();
  await save();
  await until(() => read("notes.txt").includes("typed before"), "saving works again");
  await win.getByRole("button", { name: /^Undo/ }).first().click();
  await until(() => read("web/a.txt") === "ferry a\n", "what the agent did is undone");
  assert.match(readFileSync(path.join(tmp, "state", "logs", "weft.log"), "utf8"), /the core stopped/);
});

test("a page of the app that never ends does not stop weft, and is loaded again", async () => {
  const inPage = (code) => weft.evaluate(({ BrowserWindow }, c) => { BrowserWindow.fromId(1).webContents.mainFrame.frames[0].executeJavaScript(c).catch(() => {}); }, code);
  const banner = win.getByText(/A page of your app is stuck/);
  writeFileSync(full("second.html"), page);
  // What was undone before is a change that weft sees at its next look at git, and then it loads the pages once more.
  await (await win.waitForRequest(/\/live\/git\?/, { timeout: 60_000 })).response();
  const isNew = () => weft.evaluate(({ BrowserWindow }) => Promise.race([
    BrowserWindow.fromId(1).webContents.mainFrame.frames[0].executeJavaScript("location.protocol === 'http:' && !window.before && document.readyState === 'complete'").catch(() => false),
    new Promise((ok) => setTimeout(ok, 1000, false)),
  ]));
  const renewed = () => until(isNew, "the page is new");
  // First the person waits. Then they load the page again before weft has noticed. For the only page of an app that is enough if
  // the process that hangs is gone by then; if not, weft notices as before. With a second page both share that process.
  for (const how of ["wait", "again", "again with two"]) {
    if (how === "again with two") {
      await win.getByRole("tab", { name: "Canvas" }).click();
      await win.locator("#address").fill("/second.html");
      await win.locator("#address").press("Enter");
      await until(() => weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).webContents.mainFrame.frames.filter((f) => f.url.startsWith("http")).length === 2), "both pages are there");
    }
    // What came before loads the pages again. The one that hangs must be the last.
    const still = () => weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).webContents.mainFrame.frames[0].executeJavaScript("window.before"));
    await until(async () => {
      await inPage("window.before = 1");
      await new Promise((r) => setTimeout(r, 2500));
      return Promise.race([still(), new Promise((ok) => setTimeout(ok, 1000))]); // a page that goes away never answers
    }, "the page stays");
    // A frame that is just being loaded is empty and shares weft's own process, which must not hang.
    await until(() => weft.evaluate(({ BrowserWindow }) => Promise.race([
      BrowserWindow.fromId(1).webContents.mainFrame.frames[0].executeJavaScript("location.protocol === 'http:' && document.readyState === 'complete' && !!setTimeout(() => { for (;;); }, 10)").catch(() => false),
      new Promise((ok) => setTimeout(ok, 1000, false)),
    ])), "the page hangs");
    if (how !== "wait") {
      await new Promise((r) => setTimeout(r, 300));
      await win.getByRole("button", { name: /^Load .* again$/ }).first().evaluate((b) => b.click());
    }
    if (how === "again") {
      let fine = false;
      for (const end = Date.now() + 40_000; Date.now() < end && !(fine = await isNew()) && !(await banner.isVisible());) await new Promise((r) => setTimeout(r, 200));
      if (fine) continue;
    }
    await banner.waitFor({ timeout: 40000 }).catch(async (e) => {
      const now = await weft.evaluate(({ app, BrowserWindow }) => JSON.stringify([BrowserWindow.fromId(1).webContents.mainFrame.frames.map((f) => [f.url, f.osProcessId]), app.getAppMetrics().map((m) => [m.pid, m.type, m.cpu.percentCPUUsage])]));
      throw new Error(`${e.message}\nThe bars: ${await win.locator(".bars").innerText()}\nThe pages and programs: ${now}\n${readFileSync(path.join(tmp, "state", "logs", "weft.log"), "utf8").slice(-3000)}`);
    });
    await shoot("stuck");
    await button("Load again").click();
    await banner.waitFor({ state: "detached" });
    await renewed();
  }
});

test("a change of several files that was cut off can be finished or taken back", async () => {
  await close();
  // As if weft had been killed between the second and the third file.
  const { DatabaseSync } = await import("node:sqlite");
  const db = new DatabaseSync(path.join(tmp, "state", "weft.db"));
  const sum = (text) => db.prepare("SELECT after FROM history_files WHERE path = ? AND after != '' ORDER BY op_id DESC").get(text)?.after;
  const [a, notes] = [sum("web/a.txt"), sum("notes.txt")];
  assert.ok(a && notes);
  const project = db.prepare("SELECT id FROM projects").get().id;
  const { id } = db.prepare("INSERT INTO history_ops (project_id, what, who, made_at) VALUES (?, 'replace', '', ?) RETURNING id").get(project, Date.now());
  const add = db.prepare("INSERT INTO history_files (op_id, path, before, after, mode) VALUES (?, ?, ?, ?, 420)");
  add.run(id, "notes.txt", a, notes); // done
  add.run(id, "web/a.txt", a, notes); // not done
  db.close();
  await again();
  await win.getByText("weft was stopped in the middle of a change").waitFor();
  await shoot("cut-off");
  await button("Finish it").click();
  await until(() => read("web/a.txt") === read("notes.txt"), "the rest is done");
  await win.getByText("The change is finished.").waitFor();
  assert.equal(await win.getByText("weft was stopped in the middle").count(), 0);
});

test("a file with different line endings: weft says what saving does", async () => {
  await button("Files").click();
  writeFileSync(full("mixed.txt"), "a\nb\nc\r\nd\n");
  await button("Read the folders again").click();
  await openFile("mixed.txt");
  await type("!");
  await win.getByText("This file has different kinds of line endings. Saving gives every line LF").waitFor();
  await save();
  await until(() => read("mixed.txt") === "a\nb\nc\nd\n!", "every line has the same");
  await win.getByText("different kinds of line endings").waitFor({ state: "detached" });
  await openFile("notes.txt");
});

test("the folder of the project goes away and comes back", async (t) => {
  await type(" while it was away");
  try {
    renameSync(project, `${project}-away`);
  } catch (e) {
    if (process.platform === "win32") return t.skip(`Windows itself keeps the folder: ${e.code}`);
    throw e;
  }
  await win.getByText(/The folder of harbor is gone/).waitFor();
  await shoot("folder-gone");
  assert.ok(await button("Save").isDisabled());
  await save();
  assert.equal(existsSync(project), false);
  await editorSays("while it was away");
  renameSync(`${project}-away`, project);
  await win.getByText(/The folder of harbor is gone/).waitFor({ state: "detached" });
  await save();
  await until(() => read("notes.txt").includes("while it was away"), "it is saved when the folder is back");
});

test("of each file the last versions stay, as many as the person wants", async () => {
  const { DatabaseSync } = await import("node:sqlite");
  const most = () => { const db = new DatabaseSync(path.join(tmp, "state", "weft.db"), { readOnly: true }); try { return db.prepare("SELECT max(n) AS n FROM (SELECT count(*) AS n FROM history_files GROUP BY path)").get().n; } finally { db.close(); } };
  assert.ok(most() > 2);
  const files = [read("notes.txt"), read("index.html")];
  await close();
  writeFileSync(path.join(tmp, "state", "settings.json"), '{ "files.versions": 2, }');
  await again();
  await until(() => most() === 2, "the older ones are gone");
  assert.deepEqual([read("notes.txt"), read("index.html")], files);
});

test("a shutdown is never held up, not even by text that can't be kept", async () => {
  const drafts = path.join(tmp, "state", "drafts");
  await move(drafts, `${drafts}-away`);
  writeFileSync(drafts, "in the way");
  await type("?");
  await says(/weft can't keep what you did not save/);
  const began = Date.now();
  const over = weft.waitForEvent("close", { timeout: 9000 });
  if (process.platform === "win32") await weft.evaluate(({ BrowserWindow, app }) => { BrowserWindow.fromId(1).emit("query-session-end"); app.quit(); });
  else weft.process().kill("SIGTERM");
  await over;
  assert.ok(Date.now() - began < 8000);
  weft = null;
});

test("weft's own data is damaged: the last copy takes its place, and the project is whole", async () => {
  const before = read("notes.txt");
  assert.ok(readdirSync(path.join(tmp, "state", "backups")).length, "there is a copy");
  writeFileSync(path.join(tmp, "state", "weft.db"), "not a database any more. ".repeat(400));
  await start();
  await says(/weft's own data was damaged or gone\. It is back as of/);
  await shoot("mended");
  assert.equal(read("notes.txt"), before);
  assert.ok(readdirSync(path.join(tmp, "state")).some((f) => f.startsWith("weft.db.damaged-")), "the damaged file is kept");
});

test("weft is closed while it starts: it ends, and calls nothing an error", async (t) => {
  // This is there before weft itself loads, so the window closes in its first moment on every computer.
  const hook = path.join(tmp, "closes-early.cjs");
  writeFileSync(hook, `const { dialog, BrowserWindow } = require("electron");
dialog.showErrorBox = () => {}; // it would wait for a person
const load = BrowserWindow.prototype.loadURL;
BrowserWindow.prototype.loadURL = function (...a) {
  require("node:fs").writeFileSync(${JSON.stringify(path.join(tmp, "closed"))}, "");
  setTimeout(() => this.close(), 10);
  return load.apply(this, a);
};`);
  const state = path.join(tmp, "closed-early");
  const early = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), "-r", hook, shellDir], env: { ...process.env, WEFT_STATE_DIR: state } });
  const child = early.process();
  t.after(() => { try { child.kill("SIGKILL"); } catch { /* it ended */ } });
  let late;
  if (child.exitCode === null) await Promise.race([new Promise((ok) => child.once("exit", ok)), new Promise((_, no) => { late = setTimeout(no, 15_000, new Error("weft did not end")); })]).finally(() => clearTimeout(late));
  assert.ok(existsSync(path.join(tmp, "closed")), "the window was closed while it loaded");
  const log = readFileSync(path.join(state, "logs", "weft.log"), "utf8");
  assert.doesNotMatch(log, /could not start/);
  assert.match(log, /weft: ends/);
});
