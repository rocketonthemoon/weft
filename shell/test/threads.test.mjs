// The threads beside the one that is open, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, windowOf, withRightPane } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-threads-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win;
const wrong = []; // what broke in the page
const shoot = async (name) => {
  if (!process.env.WEFT_SHOTS) return;
  await new Promise((r) => setTimeout(r, 500)); // it has come to rest
  await win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) });
};
const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 100; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last) ?? last})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<title>Harbor</title><h1>Harbor</h1>");
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  win.on("pageerror", (e) => wrong.push(e.message));
  await withRightPane(win);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await button("Add an agent").click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await button("Save").click();
  await win.locator(".mine", { hasText: "Skipper" }).waitFor();
  await button("Close the settings").click();
  await win.locator(".composer textarea").waitFor();
  await pickModel(win);
  for (const text of ["say The harbor is blue", "say The ferry leaves at nine", "say Tickets are sold out"]) {
    if (text !== "say The harbor is blue") { await button("New thread").click(); await pickModel(win); }
    await win.locator(".composer textarea").fill(text);
    await win.locator(".composer textarea").press("Enter");
    await win.locator(".thread > .says", { hasText: text.slice(4) }).waitFor();
  }
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

const size = async (width, height) => {
  await weft.evaluate(({ BrowserWindow }, [width, height]) => BrowserWindow.fromId(1).setBounds({ width, height }), [width, height]);
  await until(() => win.evaluate((w) => Math.abs(innerWidth - w) < 40, width), "the window has its size");
};
const list = () => win.getByRole("region", { name: "Threads" });
const box = (l) => l.boundingBox();
const rest = () => until(async () => !(await win.evaluate(() => document.querySelector(".right").getAnimations({ subtree: true }).some((a) => a.playState === "running" && a.effect.getTiming().iterations === 1))), "nothing moves");

test("the right pane grows by the threads, and the one that is open stays beside them", async () => {
  await size(1440, 900);
  const talk = win.locator(".agent .composer");
  const [before, at] = [await box(talk), await box(button("Threads"))];
  await button("Threads").click();
  await list().waitFor();
  await rest();
  const [now, is, threads] = [await box(talk), await box(button("Threads")), await box(list())];
  assert.ok(Math.abs(now.width - before.width) < 2, "the thread is as wide as before");
  assert.ok(threads.x >= now.x + now.width, "the list stands at the edge of the window");
  assert.ok(Math.abs(is.x - at.x) < 2 && Math.abs(is.y - at.y) < 2, "its button is where it was");
  assert.equal(await list().locator(".pick").count(), 3);
  await shoot("threads-beside");
  await list().locator(".pick", { hasText: "harbor is blue" }).click();
  await win.locator(".thread > .says", { hasText: "The harbor is blue" }).waitFor();
  assert.equal(await list().locator('[aria-current="true"]').innerText().then((t) => /harbor/.test(t)), true);
  await shoot("threads-other");
});

test("it stays with the Design tab, and brings the thread back", async () => {
  await win.getByRole("tab", { name: "Design" }).click();
  await list().waitFor();
  await shoot("threads-design");
  await list().locator(".pick", { hasText: "ferry" }).click();
  await win.locator(".thread > .says", { hasText: "The ferry leaves" }).waitFor();
});

test("search, arrows, Escape, and a thread that is deleted", async () => {
  const look = list().getByRole("searchbox", { name: "Search threads" });
  await look.fill("TICKETS");
  assert.equal(await list().locator(".pick").count(), 1);
  await look.fill("nowhere");
  await list().getByText("No thread has that in its name.").waitFor();
  await look.press("Escape");
  await until(async () => (await look.inputValue()) === "", "Escape empties it");
  await look.press("ArrowDown");
  await until(() => win.evaluate(() => document.activeElement.matches(".column .pick")), "the arrow goes into the list");
  await win.keyboard.press("Escape");
  await until(() => win.evaluate(() => document.activeElement.matches(".composer textarea")), "Escape goes to the message");
  await list().locator(".two", { hasText: "Tickets" }).hover();
  await list().getByRole("button", { name: /^Delete .*Tickets/ }).click();
  await shoot("threads-delete");
  await win.getByRole("group", { name: "Delete this thread?" }).getByRole("button", { name: "Delete" }).click();
  await until(async () => (await list().locator(".pick").count()) === 2, "it is gone");
});

test("its edge makes the thread wider, and not the list", async () => {
  const [edge, was, threads] = [await box(win.getByRole("separator", { name: /right pane/ })), await box(win.locator(".agent")), await box(list())];
  await win.mouse.move(edge.x + edge.width / 2, 400);
  await win.mouse.down();
  await win.mouse.move(edge.x + edge.width / 2 - 60, 400, { steps: 4 });
  await win.mouse.up();
  await until(async () => Math.abs((await box(win.locator(".agent"))).width - was.width - 60) < 3, "the thread is 60 wider");
  assert.ok(Math.abs((await box(list())).width - threads.width) < 2);
});

test("in a narrow window it is a menu, and weft remembers that it was there", async () => {
  const left = await box(win.getByRole("separator", { name: /left pane/ }));
  await win.mouse.move(left.x + left.width / 2, 400);
  await win.mouse.down();
  await win.mouse.move(left.x + 220, 400, { steps: 4 });
  await win.mouse.up();
  await size(1100, 700); // it gets no narrower. With a wide pane on the left there is no room
  await list().waitFor({ state: "detached" });
  await button("Threads").click();
  await win.locator(".menu .pick").first().waitFor();
  await win.keyboard.press("Escape");
  await size(1440, 900);
  await list().waitFor();
  await win.reload();
  await list().waitFor();
  await button("Threads").click();
  await list().waitFor({ state: "detached" });
  await until(() => win.evaluate(() => document.activeElement.getAttribute("aria-label") === "Threads"), "its button has the keyboard");
  await rest();
  await shoot("threads-gone");
  assert.deepEqual(wrong, []);
});
