// The home screen, and the panes around the canvas: their size, shutting them, and what is kept.
import assert from "node:assert/strict";
import { mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { shut, withTerminal, windowOf } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-home-"));
let weft, win;

const until = async (fn, what) => {
  let last;
  for (let i = 0; i < 80; i++) {
    try { if ((last = await fn())) return last; } catch (e) { last = e; }
    await new Promise((r) => setTimeout(r, 100));
  }
  const seen = await win.evaluate(() => window.seen?.join("; ")).catch(() => ""); // of the last pull
  assert.fail(`${what} (last: ${String(last)})${seen ? `. The window saw: ${seen}` : ""}`);
};
async function start() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
  await win.waitForSelector(".home");
}
const button = (name) => win.getByRole("button", { name, exact: true });
const edge = (name) => win.getByRole("separator", { name: `Size of ${name}` });
const width = async (selector) => { const b = await win.locator(selector).boundingBox(); return Math.round(b?.width ?? 0); };
const menu = (label) => weft.evaluate(({ Menu }, l) => { for (const m of Menu.getApplicationMenu().items) m.submenu?.items.find((i) => i.label === l)?.click(); }, label);
/**
 * Brings the mouse to an edge. Where a pane has just opened, the page below still gets the mouse for a moment. weft's own page is
 * told too when the mouse enters a page, so its first move there and the hover prove nothing. The next move does.
 */
async function rest(name) {
  let x, y;
  await until(async () => {
    const b = await edge(name).boundingBox(); // each time, as its pane can still be on its way
    [x, y] = [b.x + b.width / 2, b.y + b.height / 2];
    await win.mouse.move(x - 1, y);
    await edge(name).evaluate((e) => { window.felt = false; e.onpointermove = () => (window.felt = true); });
    await win.mouse.move(x, y);
    return win.evaluate(() => window.felt);
  }, `the mouse is on the edge of ${name}`);
  return [x, y];
}
/** Writes down what the window hears of the mouse from now on. */
const listen = () => win.evaluate(() => {
  if (!window.seen) for (const t of ["pointerdown", "pointermove", "pointerup", "pointercancel", "lostpointercapture", "gotpointercapture", "blur"]) addEventListener(t, (e) => window.seen.push(`${t} ${e.buttons} ${e.clientX},${e.clientY} on ${e.target.className ?? "window"}`), true);
  window.seen = [];
});
/** The edge has the mouse. */
const held = () => win.waitForSelector(".sash.held").catch(async (e) => {
  throw new Error(`${e.message}\nThe window saw: ${await win.evaluate(() => `${window.seen.join("; ")}. It has the focus: ${document.hasFocus()}`)}`);
});
async function pull(name, dx, dy) {
  await listen();
  const [x, y] = await rest(name);
  await win.mouse.down();
  // A hand is never so fast: the window needs a moment to keep the mouse when it is over a page.
  await held();
  await new Promise((r) => setTimeout(r, 100));
  await win.mouse.move(x + dx / 2, y + dy / 2);
  await win.mouse.move(x + dx, y + dy);
  await win.mouse.up();
}

before(async () => {
  for (const name of ["atlas", "harbor"]) {
    mkdirSync(path.join(tmp, name, ".git"), { recursive: true });
    writeFileSync(path.join(tmp, name, ".git", "HEAD"), `ref: refs/heads/${name}-prices\n`);
    writeFileSync(path.join(tmp, name, "index.html"), `<title>${name}</title><h1>${name}</h1>`);
  }
  await start();
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("the first start says what to do, without tools that have nothing to work on", async () => {
  assert.equal(await win.getByRole("heading", { name: "weft", level: 2 }).count(), 1);
  assert.equal(await win.getByRole("heading", { name: "Recent", exact: true }).count(), 0);
  assert.equal(await button("Export").count(), 0);
  assert.equal(await win.locator(".weft > .right").count(), 0);
  assert.equal(await button("Right pane").isDisabled(), true);
  for (const name of ["Files", "Search", "Images", "Run", "Source Control", "Pages and layers"]) {
    await win.locator("nav").getByRole("button", { name, exact: true }).click();
    assert.match(await win.locator(".weft > aside").textContent(), /Open a project folder/, name);
  }
});

test("a project that was opened is on the home screen, with its branch", async () => {
  for (const name of ["atlas", "harbor"]) {
    await weft.evaluate(({ dialog }, d) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [d] }); }, path.join(tmp, name));
    await win.locator(".home").getByRole("button", { name: "Open a folder" }).click();
    await win.waitForSelector(`h1:has-text('${name}')`);
    await button("Home").click();
    await win.waitForSelector(".home");
  }
  const rows = win.locator(".recent .one");
  await until(async () => (await rows.allTextContents()).join().includes("HTML"), "what the projects are made with");
  assert.deepEqual(await rows.locator(".name").allTextContents(), ["harbor", "atlas"]);
  assert.match(await rows.first().textContent(), /Today/);
  assert.match(await win.locator(".facts").textContent(), /harbor-prices/);
  await win.getByLabel("Project", { exact: true }).selectOption({ label: "atlas" });
  await until(async () => /atlas-prices/.test(await win.locator(".facts").textContent()), "the chosen project");
  await button("Search projects").click();
  await win.waitForFunction(() => document.activeElement?.classList.contains("find"));
  await win.keyboard.type("atl");
  assert.deepEqual(await rows.locator(".name").allTextContents(), ["atlas"]);
  await win.keyboard.press("Escape");
});

test("a wish without an agent opens the project and asks for an agent", async () => {
  await win.fill("#wish", "Make the headline larger");
  await win.press("#wish", "Enter");
  await win.waitForSelector("h1:has-text('atlas')");
  await win.waitForSelector(".over");
  await win.getByText("Add an agent. What you wrote waits for it.").waitFor();
  await win.getByRole("button", { name: "Close the settings" }).click();
});

test("the edges of the panes can be pulled, and pulled shut and open again", async () => {
  const left = await width(".weft > aside");
  await pull("the left pane", 40, 0);
  await until(async () => (await width(".weft > aside")) === left + 40, "its width is left + 40");
  const right = await width(".weft > .right");
  await pull("the right pane", -30, 0); // on a screen 1024 wide the canvas leaves it no more than 35
  await until(async () => (await width(".weft > .right")) === right + 30, "its width is right + 30");
  await pull("the left pane", -(left + 30), 0);
  await until(async () => !(await win.locator(".weft > aside").isVisible()), "the left pane is shut");
  assert.equal(await button("Left pane").getAttribute("aria-pressed"), "false");
  await pull("the left pane", 260, 0);
  await until(async () => Math.abs((await width(".weft > aside")) - 260) < 4, "the left pane is back");
  await edge("the left pane").dblclick();
  await until(async () => (await width(".weft > aside")) === left, "its width is left");
  await edge("the left pane").press("ArrowRight");
  await until(async () => (await width(".weft > aside")) === left + 10, "its width is left + 10");
  await pull("the right pane", 5000, 0);
  await until(async () => (await win.locator(".weft > .right").count()) === 0, "the right pane is shut");
  await button("Right pane").click();
  await win.waitForSelector(".weft > .right");
});

test("the canvas always keeps room", async () => {
  await pull("the left pane", 5000, 0);
  await pull("the right pane", -5000, 0);
  assert.ok((await width("main")) >= 300);
  for (const p of ["the left pane", "the right pane"]) await edge(p).dblclick();
});

test("a view's own button, the menu and the title bar shut and open the panes", async () => {
  await button("Files").click();
  assert.equal(await button("Files").getAttribute("aria-pressed"), "true");
  await button("Files").click();
  await until(async () => !(await win.locator(".weft > aside").isVisible()), "the view's own button shuts the left pane");
  await button("Pages and layers").click();
  assert.equal(await win.locator(".weft > aside").isVisible(), true);
  await menu("Left Pane");
  await until(async () => !(await win.locator(".weft > aside").isVisible()), "the menu shuts the left pane");
  // The title has one line there, not that of the edge and that of nav side by side. On Windows it has none.
  const lined = (part) => win.locator(`.weft > ${part}`).evaluate((e) => getComputedStyle(e, "::before").display !== "none");
  assert.equal(await lined(".edge.up"), false);
  assert.equal(await lined("nav"), process.platform === "linux");
  await button("Left pane").click();
  assert.equal(await win.locator(".weft > aside").isVisible(), true);
  await menu("Right Pane");
  await until(async () => (await win.locator(".weft > .right").count()) === 0, "the menu shuts the right pane");
});

test("the terminal can be pulled, and pulled shut", async () => {
  await win.locator(".empty").getByRole("button", { name: "Run", exact: true }).click();
  const panel = win.getByRole("region", { name: "Terminal" });
  // The page of the app comes up right where the edge is pulled. It must be there, or it takes the mouse halfway.
  await win.frameLocator("iframe").first().locator("body").waitFor();
  await withTerminal(win);
  await panel.waitFor();
  const before = (await panel.boundingBox()).height;
  await pull("the terminal", 0, -90);
  let now;
  await until(async () => (now = (await panel.boundingBox()).height) === before + 90, "the terminal is higher").catch((e) => { throw new Error(`${e.message}: from ${before} to ${now}`); });
  await pull("the terminal", 0, 5000);
  await until(async () => (await panel.count()) === 0, "the terminal is shut");
  await button("Bottom pane").click();
  await panel.waitFor();
});

test("the thread from the list to the page is there only with the list, and never starts at the agent", async () => {
  await button("Right pane").click();
  await win.locator(".weft > .right").waitFor();
  const line = () => win.locator("svg.threads path:not(.agent, .cut)").count();
  await until(line, "a thread to the page");
  await button("Left pane").click();
  await until(async () => !(await line()), "no thread without the list");
  await button("Left pane").click();
  await until(line, "the thread is back");
  await button("Right pane").click();
  await until(async () => (await win.locator(".weft > .right").count()) === 0, "the right pane is shut");
});

test("a pull goes on when the hold on the mouse is lost halfway", async () => {
  await listen();
  const panel = win.getByRole("region", { name: "Terminal" });
  const [x, y] = await rest("the terminal");
  await win.evaluate(() => addEventListener("pointerdown", (e) => (window.finger = e.pointerId), { once: true, capture: true }));
  await win.mouse.down();
  await held();
  await win.mouse.move(x, y + 5);
  await edge("the terminal").evaluate((e) => e.releasePointerCapture(window.finger));
  await win.mouse.move(x, y + 300);
  assert.equal(await win.locator(".sash.held").count(), 1);
  await win.mouse.move(x, y + 2000);
  await win.mouse.up();
  await until(async () => (await panel.count()) === 0, "the terminal is shut");
  assert.equal(await win.locator(".sash.held").count(), 0);
  await button("Bottom pane").click();
  await panel.waitFor();
});

test("the person's own terminals open in the project, also next to what runs", async () => {
  const panel = win.getByRole("region", { name: "Terminal" });
  const windows = process.platform === "win32";
  const text = () => panel.locator(".xterm-rows").textContent();
  await button("New terminal").click();
  const close = panel.getByRole("button", { name: /^Close / });
  await close.waitFor();
  await until(async () => (await text()).trim(), "the shell is ready");
  await panel.locator(".xterm").click();
  await win.keyboard.type(windows ? "echo (6*7); (Get-Location).Path" : "echo $((6*7)); pwd");
  await win.keyboard.press("Enter");
  await until(async () => { const t = await text(); return t.includes("42") && t.includes("atlas"); }, "it answers from the project's folder");
  // Another start of the app leaves it alone.
  const mine = (await close.getAttribute("aria-label")).slice(6);
  await panel.locator(".row").first().click();
  await panel.getByRole("button", { name: /^Stop / }).click();
  await panel.getByRole("button", { name: /^Restart / }).click();
  await panel.getByText("Running").waitFor({ timeout: 15000 });
  await menu("New Terminal");
  await panel.getByText(`${mine} 2`, { exact: true }).waitFor({ timeout: 20000 });
  assert.equal(await panel.locator(".row").count(), 3);
  await close.click();
  await until(async () => (await panel.locator(".row").count()) === 2, "one is closed");
  await panel.locator(".row", { hasText: mine }).click();
  await panel.locator(".xterm").click();
  await win.keyboard.type("exit");
  await win.keyboard.press("Enter");
  await until(async () => (await panel.locator(".row").count()) === 1, "it goes away when its shell ends");
});

test("sizes and shut panes are kept until the next start", async () => {
  await pull("the left pane", 50, 0);
  const left = await width(".weft > aside");
  await new Promise((r) => setTimeout(r, 300));
  await weft.close();
  await start();
  assert.equal(await win.locator(".weft > aside").isVisible(), false, "Home has the whole window");
  await win.locator(".recent .one").first().click();
  await win.waitForSelector("iframe");
  await until(async () => (await width(".weft > aside")) === left, "the left pane has its size");
  assert.equal(await win.locator(".weft > .right").count(), 0);
  assert.equal(await button("Right pane").getAttribute("aria-pressed"), "false");
});

test("a folder with only designs opens with its design, which can get another name", async () => {
  const dir = path.join(tmp, "sketches");
  mkdirSync(dir);
  await button("Home").click();
  await win.waitForSelector(".home");
  await weft.evaluate(({ dialog }, d) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [d] }); }, dir);
  await button("New design").click();
  await win.getByRole("region", { name: "Design design.weft" }).waitFor();
  const row = win.locator("aside").getByRole("button", { name: "design", exact: true });
  await row.focus();
  await row.press("F2");
  await win.getByLabel("Name of the design").fill("Ferry");
  await win.keyboard.press("Enter");
  await win.getByRole("region", { name: "Design Ferry.weft" }).waitFor();
  assert.deepEqual(readdirSync(dir), ["Ferry.weft"]);
  await button("Home").click();
  await until(async () => /Design/.test(await win.locator(".recent .one").first().textContent()), "the folder says that it has a design");
  await win.locator(".recent .one").first().click();
  await win.getByRole("region", { name: "Design Ferry.weft" }).waitFor();
  assert.equal(await win.locator(".card").isVisible(), false);
});
