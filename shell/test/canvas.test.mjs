// The whole window: weft's shell and core with a real app on the canvas. Needs a screen (xvfb-run on a server).
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { openFolder, shut, windowOf, withTerminal } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const state = mkdtempSync(path.join(os.tmpdir(), "weft-canvas-"));
let checks, origin, weft, win;

before(async () => {
  checks = spawn(process.execPath, [path.join(shellDir, "..", "test/fixtures/apps/checks/server.mjs")], { env: { ...process.env, PORT: "0" }, stdio: ["ignore", "pipe", "inherit"] });
  origin = await new Promise((ok) => checks.stdout.once("data", (d) => ok(String(d).match(/http\S+/)[0])));
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: state } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await win.waitForSelector("#address");
});
after(async () => {
  await shut(weft, state);
  checks?.kill();
  rmSync(state, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

const open = async (address) => {
  await win.fill("#address", address);
  await win.press("#address", "Enter");
};
const tabs = () => win.locator(".world .tab .name span").allTextContents();
/** The live page on the artboard of this path. */
async function board(p) {
  const el = await win.waitForSelector(`iframe[aria-label]:not([aria-label=""])[src]`, { state: "attached" }).then(() => win.evaluateHandle((name) => {
    const tab = [...document.querySelectorAll(".world .tab")].find((t) => t.querySelector(".name span").textContent === name);
    return [...document.querySelectorAll("iframe")].find((f) => tab && f.style.left === tab.style.left && f.style.top === tab.style.top);
  }, p));
  return el.asElement().contentFrame();
}
const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await Promise.race([fn(), new Promise((_, no) => setTimeout(no, 8000, new Error("no answer in 8 s")))]))) return last; } catch (e) { last = e; if (/no answer/.test(e.message)) break; }
    await new Promise((r) => setTimeout(r, 100));
  }
  assert.fail(`${what} (last: ${last})`);
};
/** Goes to the artboard of this path and clicks there with the real mouse. Playwright's own click misjudges zoomed frames. */
async function click(p, selector) {
  await win.locator("aside button.row", { has: win.getByText(p, { exact: true }) }).click();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  const page = await board(p);
  await page.waitForSelector(selector);
  // The canvas can still be on its way, or make room for what came in. A click goes where the page stands.
  await win.waitForFunction((name) => new Promise((ok) => { const r = () => JSON.stringify(document.getElementsByName(name)[0].getBoundingClientRect()); const a = r(); setTimeout(() => ok(a === r() && !document.querySelector(".world.gliding")), 250); }), await (await page.frameElement()).getAttribute("name"));
  const spot = await page.evaluate((q) => { const r = document.querySelector(q).getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; }, selector);
  const [box, zoom] = await win.evaluate((name) => { const f = document.getElementsByName(name)[0]; const r = f.getBoundingClientRect(); return [{ x: r.x, y: r.y }, r.width / f.offsetWidth]; }, await (await page.frameElement()).getAttribute("name"));
  await win.mouse.click(box.x + spot[0] * zoom, box.y + spot[1] * zoom);
}
const at = (p, address) => until(async () => (await board(p)).url() === origin + address, `${p} shows ${address}`);

test("an app works on the canvas as in a browser", async () => {
  await open(origin.replace("localhost", "127.0.0.1")); // what many tools print
  const page = await until(async () => { const f = await board("/"); return (await f.evaluate("window.finished")) && f; }, "the checks finish");
  const results = await page.evaluate("results");
  assert.deepEqual(results, { storage: "works", "session cookie": "works", socket: "works", database: "works" });

  const popup = weft.waitForEvent("window");
  await click("/", "#popup");
  const second = await popup.catch(async (e) => { throw new Error(`${e.message}\nThe page: ${await page.evaluate("document.activeElement.outerHTML.slice(0, 300)")}\nweft: ${(await win.locator("main").innerText()).slice(0, 1500)}`); });
  await second.waitForSelector("h1");
  assert.equal(await second.evaluate("typeof weftShell + typeof require"), "undefinedundefined");
  await second.close();

  const saved = weft.evaluate(({ session }) => new Promise((ok) => session.defaultSession.once("will-download", (e, item) => { ok(item.getFilename()); e.preventDefault(); })));
  await click("/", "#file");
  assert.equal(await saved, "trips.csv");
});

test("a link moves to the artboard of its page, and what you did goes along", async () => {
  await click("/", 'a[href="/second"]');
  await at("/second", "/second");
  await at("/", "/");
  await until(async () => (await tabs()).join() === "/,/second", "a link to a file is no page"); // known once it answers
  await until(async () => (await win.locator(".row.on .m").first().textContent()).trim() === "/second", "the list marks the page");

  // A route inside the page: the same live page moves, with its memory.
  let page = await board("/");
  await page.evaluate("window.kept = 7");
  await click("/", "#route");
  await at("/thanks", "/thanks");
  assert.equal(await (await board("/thanks")).evaluate("window.kept"), 7);
  await at("/", "/");

  // A form that ends on a page that is already there uses that artboard.
  page = await board("/");
  await page.fill("#field", "x");
  await click("/", "#send");
  await at("/", "/");
  await until(async () => (await (await board("/thanks")).evaluate("window.kept")) === undefined, "the sent form arrives");
  assert.deepEqual(await tabs(), ["/", "/second", "/thanks"]);
});

test("a redirect stays on its artboard and says where it went", async () => {
  await open(`${origin}/moved`);
  await at("/moved", "/second");
  await win.locator(".world .tab", { hasText: "/moved" }).getByText("shows /second").waitFor();
});

test("a page that does not load says so, and can be loaded again", async () => {
  await open(`${origin}/dead`);
  await win.locator(".world .tab", { hasText: "/dead" }).getByText("did not load").waitFor();
  await win.getByRole("heading", { name: "/dead did not load" }).waitFor();
  await win.getByRole("button", { name: "Load again", exact: true }).click();
  await win.getByRole("heading", { name: "/dead did not load" }).waitFor({ state: "detached" });
  await win.getByRole("heading", { name: "/dead did not load" }).waitFor(); // it still gives no answer
  await win.getByRole("button", { name: "Take /dead off the canvas" }).click();
  await win.getByText("Not on the canvas").waitFor();
});

test("a page that leaves the app opens in its own window", async () => {
  const other = weft.waitForEvent("window");
  await click("/second", "#away");
  const w = await other;
  await w.waitForURL(/127\.0\.0\.1/);
  await at("/second", "/second");
  await w.close();
});

test("Ctrl and the wheel over a live page zoom the canvas, not the page", async () => {
  const zoom = () => win.locator(".percent").textContent();
  // Not while the canvas still glides: the place would be next to the page, or next to the canvas.
  let box;
  await until(async () => {
    const was = JSON.stringify(box);
    box = await win.locator("iframe.on").boundingBox();
    return JSON.stringify(box) === was;
  }, "the canvas rests");
  const before = await zoom();
  const at = [box.x + 50, box.y + 50];
  assert.equal(await win.evaluate(([x, y]) => document.elementFromPoint(x, y)?.tagName, at), "IFRAME");
  await win.mouse.move(...at);
  await win.keyboard.down("Control");
  await until(async () => { await win.mouse.wheel(0, 60); await new Promise((r) => setTimeout(r, 200)); return (await zoom()) !== before; }, "the zoom changes");
  await win.keyboard.up("Control");
  assert.equal(await win.evaluate("visualViewport.scale"), 1);
});

test("a page that scrolls to something moves itself, never the canvas", async () => {
  const path = (await tabs())[0];
  const page = await board(path);
  const view = await win.locator(".view").boundingBox();
  await win.locator(".tools").getByRole("button", { name: "Move the canvas" }).click();
  await win.mouse.move(view.x + view.width / 2, view.y + 20);
  await win.mouse.down();
  await win.mouse.move(view.x + view.width / 2, view.y + view.height - 20, { steps: 3 });
  await win.mouse.up();
  await win.locator(".tools").getByRole("button", { name: "Use the app" }).click();
  await page.evaluate(() => { const at = document.createElement("i"); at.style.cssText = "position:absolute;top:1150px"; document.body.append(at); at.scrollIntoView({ block: "end" }); });
  await win.waitForTimeout(400);
  assert.deepEqual(await win.locator(".view").evaluate((v) => [v.scrollLeft, v.scrollTop]), [0, 0]);
  await win.getByRole("button", { name: "Show all pages" }).click();
});

test("a link that comes right after another change is found", async () => {
  const page = await board((await tabs())[0]);
  await page.evaluate(async () => {
    document.body.append(document.createElement("i"));
    await new Promise((ok) => setTimeout(ok, 200)); // weft looks away for a moment after each change
    const a = document.createElement("a");
    a.href = "/later";
    document.body.append(a);
  });
  await until(async () => (await tabs()).includes("/later"), "the page of the link is there");
});

test("a hostile page gets nothing of weft", async () => {
  await open(`${origin}/hostile`);
  const page = await until(async () => { const f = await board("/hostile"); return (await f.evaluate("window.finished")) && f; }, "the attempts finish");
  const results = await page.evaluate("results");
  assert.equal(Object.keys(results).length, 6);
  for (const [what, how] of Object.entries(results)) assert.equal(how, "refused", what);
  assert.equal(await win.locator("footer span").first().textContent().then((t) => t.trim()), origin.replace("http://", ""));
  assert.match(win.url(), /^http:\/\/localhost:\d+\/$/);
  // A window of the app that goes to weft's address is denied before opening.
  const before = weft.windows().length;
  const opened = await page.evaluate((u) => window.open(u) !== null, win.url());
  assert.equal(opened, false, "weft refuses the window");
  await new Promise((ok) => setTimeout(ok, 200));
  assert.equal(weft.windows().length, before, "no popup opened for weft's address");
});

test("a page that was opened by its address can be exported too", async () => {
  const file = path.join(state, "page.png");
  await weft.evaluate(({ dialog }, to) => { dialog.showSaveDialog = async () => ({ canceled: false, filePath: to }); }, file);
  await win.getByRole("button", { name: "Export", exact: true }).first().click();
  const dialog = win.getByRole("dialog", { name: "Export" });
  await dialog.getByRole("button", { name: "Export", exact: true }).click();
  await dialog.getByRole("status").waitFor({ timeout: 30_000 });
  assert.equal(readFileSync(file).subarray(1, 4).toString(), "PNG");
  await dialog.getByRole("button", { name: "Close" }).click();
});

test("a project: read, approve, and its pages are there", async () => {
  const dir = path.join(state, "shop");
  mkdirSync(dir);
  cpSync(path.join(shellDir, "..", "test/fixtures/apps/checks/server.mjs"), path.join(dir, "server.mjs"));
  writeFileSync(path.join(dir, "package.json"), JSON.stringify({ type: "module", scripts: { dev: "node server.mjs 0" } }));
  await weft.evaluate(({ dialog }, folder) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [folder] }); }, dir);
  await openFolder(weft);
  await win.locator(".card h2", { hasText: "Run shop" }).waitFor();
  assert.equal(await win.inputValue(".command"), "npm run dev");
  assert.match(await win.locator(".card").textContent(), /node server\.mjs 0/);
  assert.equal(await win.locator("iframe").count(), 0);

  await win.click(".card .go");
  await until(async () => (await tabs()).includes("/second"), "the pages it links to are found");
  await until(async () => (await tabs()).join() === "/,/second", "a link to a file is no page");
  const app = await win.locator("footer span").first().textContent().then((t) => `http://${t.trim()}`);
  assert.notEqual(app, origin);
  await withTerminal(win);
  assert.match(await win.locator(".term").textContent(), /Checks on http/);
  assert.equal(await win.locator(".says").textContent(), "Running");

  await win.click("[aria-label^='Stop ']");
  await until(async () => (await win.locator(".says").textContent()) !== "Running", "it stops");
  await assert.rejects(fetch(app, { signal: AbortSignal.timeout(8000) }), (e) => e.name !== "TimeoutError");
  await win.click("[aria-label^='Restart ']");
  await until(async () => (await win.locator("footer span").first().textContent().then((t) => `http://${t.trim()}`)) !== app && (await tabs()).length === 2, "its pages come back");

  // Opened again, it runs without a question. With another script it asks.
  const address = () => win.locator("footer span").first().textContent();
  const last = await address();
  await openFolder(weft);
  await until(async () => ![last, ""].includes(await address()) && (await tabs()).length === 2, "it runs by itself");
  await withTerminal(win); // in a narrow window weft has shut it
  assert.equal(await win.locator(".says").textContent(), "Running");
  writeFileSync(path.join(dir, "package.json"), JSON.stringify({ type: "module", scripts: { dev: "node other.mjs" } }));
  await openFolder(weft);
  await win.locator(".card", { hasText: "node other.mjs" }).waitFor();
  assert.equal(await win.locator("iframe").count(), 0);
});

test("the window leaves nothing running", async () => {
  const pid = await weft.evaluate(() => process.pid);
  await weft.close();
  weft = undefined;
  await until(() => { try { process.kill(pid, 0); return false; } catch { return true; } }, "weft stops");
});
