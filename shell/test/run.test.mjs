// What runs, what happens when it stops, settings and notifications, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, settled, shut, withRightPane, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-run-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
const shoot = (name) => (process.env.WEFT_SHOTS ? win.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) }) : undefined);
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${JSON.stringify(last) ?? last}; weft says: ${await win.locator(".problem").allTextContents()})`);
};
const button = (name) => win.getByRole("button", { name, exact: true });
const view = () => win.getByRole("complementary");
const page = async () => (await win.locator("iframe").first().elementHandle()).contentFrame();
const says = (text) => until(async () => (await (await page()).evaluate(() => document.body.innerText)).includes(text), `the page says ${text}`);
/** The notifications of the system since the last time. */
const heard = () => weft.evaluate(() => globalThis.shown.splice(0).map((n) => `${n.title}: ${n.body}`));

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "package.json"), JSON.stringify({ type: "module", scripts: { dev: "node server.js" } }));
  writeFileSync(path.join(project, "server.js"), `import { createServer } from "node:http";
const start = Date.now();
createServer((q, r) => {
  if (q.url === "/crash") { console.error("Error: the harbor is closed"); process.exit(3); }
  r.setHeader("Content-Type", "text/html");
  r.end("<title>Harbor</title><h1>Started " + start + "</h1><p>" + (process.argv[2] ?? "plain") + "</p>");
}).listen(process.env.PORT_FOR_TEST, "127.0.0.1", function () { console.log("http://localhost:" + this.address().port); });
`);
  const { createServer } = await import("node:net");
  const port = await new Promise((ok) => { const s = createServer().listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => ok(port)); }); });
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, PORT_FOR_TEST: String(port), WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  await weft.evaluate(({ dialog, BrowserWindow, Notification }, dir) => {
    dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] });
    globalThis.shown = [];
    globalThis.front = false;
    BrowserWindow.fromId(1).isFocused = () => globalThis.front;
    Notification.isSupported = () => true;
    Notification.prototype.show = function () { globalThis.shown.push(this); globalThis.last = this; };
  }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await says("plain");
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("the Run view shows what runs, and stops and starts it", async () => {
  await win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: "Run" }).click();
  await view().getByText("Running").waitFor();
  await view().getByText("npm run dev").waitFor();
  await shoot("run");
  const first = await (await page()).evaluate(() => document.querySelector("h1").textContent);
  await view().getByRole("button", { name: /^Stop / }).click();
  await win.getByText("harbor is stopped, so its pages don't answer.").waitFor();
  await view().getByText("Stopped").waitFor();
  assert.deepEqual(await heard(), []); // the person did it
  await win.getByRole("main").getByRole("button", { name: "Start", exact: true }).click();
  await view().getByText("Running").waitFor();
  await until(async () => (await (await page()).evaluate(() => document.querySelector("h1").textContent)) !== first, "the page is of the new start");
});

test("a crash says so, on the canvas and outside of weft, and starts again", async () => {
  await (await page()).evaluate(() => { fetch("/crash").catch(() => {}); });
  await win.getByRole("alert").getByText("stopped with an error").waitFor();
  await view().getByText("It ended with code").waitFor();
  await shoot("crash");
  await until(async () => (await win.locator("nav .badge.bad").count()) === 1, "the view is marked");
  const n = await heard();
  assert.equal(n.length, 1);
  assert.match(n[0], /stopped with an error: harbor$/);
  await win.getByRole("alert").getByRole("button", { name: "Start again" }).click();
  await view().getByText("Running").waitFor();
  await says("plain");
  assert.equal(await win.getByRole("alert").count(), 0);
});

test("the commands can be changed while they run", async () => {
  await button("Change the commands").click();
  const command = win.getByRole("textbox", { name: /^Command of/ });
  await command.fill("node server.js changed");
  await shoot("change");
  await button("Cancel").click();
  await says("plain");
  await button("Change the commands").click();
  await command.fill("node server.js changed");
  await settled(win); // the card lies over the page
  await win.locator(".card").getByRole("button", { name: "Run" }).click();
  await win.locator(".card").waitFor({ state: "detached" });
  await says("changed");
  await view().getByText("node server.js changed").waitFor();
});

test("the person hears of the agent only while weft is not in front, and only if they want", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await button("Save").click();
  await button("Close the settings").click();
  const send = async (text) => {
    await win.getByRole("combobox", { name: /^Message/ }).fill(text);
    await win.keyboard.press("Enter");
  };
  await heard();
  await send("write notes.txt one");
  await until(() => weft.evaluate(() => globalThis.shown.length), "it is told");
  assert.match((await heard())[0], /^Skipper is done: /);
  // A click on it brings the thread to the front.
  await win.getByRole("tab", { name: "Design" }).click();
  await weft.evaluate(() => { globalThis.last.emit("click"); });
  await until(async () => (await win.getByRole("tab", { name: "Agent" }).getAttribute("aria-selected")) === "true", "the agent is shown");

  await weft.evaluate(() => { globalThis.front = true; });
  await send("write notes.txt two");
  await win.getByText("two").first().waitFor();
  await until(async () => !(await win.getByText("Working", { exact: true }).count()), "it is done");
  assert.deepEqual(await heard(), []);

  await weft.evaluate(() => { globalThis.front = false; });
  await win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: "Settings" }).click();
  await win.getByRole("navigation", { name: "Parts of the settings" }).getByRole("button", { name: "Notifications" }).click();
  await win.getByRole("checkbox", { name: "Notifications of the system" }).uncheck();
  await button("Close the settings").click();
  await send("write notes.txt three");
  await win.getByText("three").first().waitFor();
  await until(async () => !(await win.getByText("Working", { exact: true }).count()), "it is done");
  assert.deepEqual(await heard(), []);
});

// Bun with --hot does this, for example: it says the error and waits for a change of the code.
test("a program that goes on without its port says which port is taken, and starts when it is free", async (t) => {
  const { createServer } = await import("node:http");
  const other = createServer((q, r) => r.end("other"));
  t.after(() => { other.closeAllConnections(); other.close(); }); // else a failure keeps this file from ending
  const port = await new Promise((ok) => other.listen(0, "127.0.0.1", () => ok(other.address().port)));
  const second = path.join(tmp, "stubborn");
  mkdirSync(second);
  writeFileSync(path.join(second, "package.json"), JSON.stringify({ type: "module", scripts: { dev: "node server.js" } }));
  writeFileSync(path.join(second, "server.js"), `import { createServer } from "node:http";
setInterval(() => {}, 1000);
createServer((q, r) => { r.setHeader("Content-Type", "text/html"); r.end("<h1>here at last</h1>"); })
  .on("error", (e) => console.error("Failed to start server. Is port ${port} in use? " + e.code))
  .listen(${port}, "127.0.0.1", () => console.log("http://localhost:${port}"));
`);
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, second);
  await win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: "Canvas" }).click();
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.getByRole("heading", { name: "stubborn can't start" }).waitFor({ timeout: 15000 });
  await win.getByText(`Another program already uses port ${port}.`).first().waitFor();
  await shoot("run-port-taken");
  other.closeAllConnections();
  await new Promise((ok) => other.close(ok));
  await button("Start again").first().click();
  await says("here at last");
});
