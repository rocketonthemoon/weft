// Comments on the pages, in the whole window.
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
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-comments-"));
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
const button = (name, exact = true) => win.getByRole("button", { name, exact });
const page = async () => (await win.locator('iframe[aria-label="Harbor"]').elementHandle()).contentFrame();
const pin = (n) => win.getByRole("button", { name: `Comment ${n}:` });
const html = (more = "") => `<!doctype html>\n<title>Harbor</title>\n<style>body { margin: 40px } .far { margin-top: 1400px }</style>\n${more}<h1>Split to Hvar</h1>\n<p>The ferry leaves at 08:15.</p>\n<a href="/prices.html">Prices</a>\n<p class="far">Bring your ticket.</p>\n`;

/** Where an element of the page is on the screen. */
async function where(selector) {
  const [f, el, i] = [await win.locator('iframe[aria-label="Harbor"]').boundingBox(), await (await page()).evaluate(([css, n]) => { const r = document.querySelectorAll(css)[n].getBoundingClientRect(); return [r.x, r.y, r.width, r.height]; }, [selector.split(" ")[0], Number(selector.split(" ")[1] ?? 0)]), 1280];
  const [x, y, width, height] = el.map((v) => (v * f.width) / i);
  return { x: f.x + x, y: f.y + y, width, height };
}
/** Where the tip of a pin and an element of the page are on the screen. */
async function apart(n, selector) {
  const [p, el] = [await pin(n).boundingBox(), await where(selector)];
  return { x: p.x - el.x, y: p.y + p.height - el.y, width: el.width, height: el.height };
}
const on = (n, selector) => until(async () => {
  const d = await apart(n, selector);
  if (d.x >= -2 && d.y >= -2 && d.x <= d.width + 2 && d.y <= d.height + 2) return true;
  throw new Error(JSON.stringify(d));
}, `the pin ${n} is on ${selector}`);

async function open() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  win.on("pageerror", (e) => assert.fail(`weft broke: ${e.stack}`));
}
async function place(selector, text) {
  await button("Comment").click();
  let was = "";
  await until(async () => {
    const now = JSON.stringify(await where(selector));
    return now === was || void (was = now);
  }, "the canvas is still");
  const el = JSON.parse(was);
  await win.mouse.click(el.x + Math.min(20, el.width / 2), el.y + el.height / 2);
  await win.getByLabel("Comment", { exact: true }).and(win.locator("textarea")).waitFor();
  if (text === undefined) return;
  await win.locator("textarea[aria-label=Comment]").fill(text);
  await win.keyboard.press("Enter");
}

before(async () => {
  execFileSync("go", ["build", "-o", fake, "./internal/agent/fakeagent/fake-agent"], { cwd: path.join(shellDir, "..") });
  mkdirSync(project, { recursive: true });
  writeFileSync(path.join(project, "index.html"), html());
  writeFileSync(path.join(project, "prices.html"), "<!doctype html>\n<title>Prices</title>\n<h1>Prices</h1>\n<b>12 euro</b>\n");
  await open();
  await weft.evaluate(({ dialog }, dir) => { dialog.showOpenDialog = async () => ({ canceled: false, filePaths: [dir] }); }, project);
  await button("Open a folder").first().click();
  await win.locator(".card").getByRole("button", { name: "Run", exact: true }).click();
  await win.locator("iframe").first().waitFor();
  await until(async () => (await page()).evaluate(() => !!document.querySelector(".far")), "the page is there");
  await win.locator("iframe").nth(1).waitFor(); // the page that it links to
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a comment stays at its element: when the page scrolls, loads again, and changes", async () => {
  await place("h1", "Say the day too.");
  await on(1, "h1");
  await pin(1).click();
  await win.getByRole("dialog", { name: "Comment 1" }).getByText("Say the day too.").waitFor();
  await shoot("comment");
  await pin(1).click();
  await (await page()).evaluate(() => scrollTo(0, 30));
  await on(1, "h1");
  await (await page()).evaluate(() => scrollTo(0, 900));
  await until(async () => !(await pin(1).count()), "it is out of view with its element");
  await (await page()).evaluate(() => scrollTo(0, 0));
  await on(1, "h1");
  // Something new comes before it.
  writeFileSync(path.join(project, "index.html"), html("<h1>Ferries</h1>\n<p>All summer</p>\n"));
  await button("Load / again").click();
  await until(async () => (await page()).evaluate(() => document.querySelectorAll("h1").length === 2), "the page has a new heading");
  await on(1, "h1 1");
});

test("the list brings a comment into view, also on a page that is not on the canvas", async () => {
  await (await page()).evaluate(() => scrollTo(0, 1400));
  await place(".far", "Which ticket?");
  await (await page()).evaluate(() => scrollTo(0, 0));
  await button("Comments, 2 open").click();
  await shoot("comments");
  await win.getByRole("article", { name: "Comment 2" }).getByTitle("Show it on the page").click();
  await on(2, ".far");
  await win.getByRole("dialog", { name: "Comment 2" }).waitFor();
});

test("a comment goes to the agent as a message with its place and picture", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await win.getByRole("article", { name: "Comment 1" }).getByRole("button", { name: "Ask agent" }).click();
  await until(async () => (await win.getByRole("combobox", { name: /^Message/ }).inputValue()) === "On /, Heading “Split to Hvar”: Say the day too.", "the message has its text");
  await win.locator('.right img[src^="data:"]').first().waitFor();
  const data = await win.locator('.right img[src^="data:"]').first().getAttribute("src");
  if (process.env.WEFT_SHOTS) writeFileSync(path.join(process.env.WEFT_SHOTS, "asked.png"), Buffer.from(data.split(",")[1], "base64"));
  // A second one keeps the place and the picture of the first.
  await win.getByRole("article", { name: "Comment 2" }).getByRole("button", { name: "Ask agent" }).click();
  await until(async () => (await win.getByRole("combobox", { name: /^Message/ }).inputValue()).endsWith("\nOn /, Text “Bring your ticket.”: Which ticket?"), "both are in the message");
  await until(async () => (await win.locator('.right img[src^="data:"]').count()) === 2, "two pictures");
  await shoot("asked-window");
  await win.getByRole("combobox", { name: /^Message/ }).press("Enter");
  await win.getByRole("article", { name: "Comment 1" }).getByRole("button", { name: /^Asked Skipper/ }).waitFor();
  await win.getByRole("article", { name: "Comment 2" }).getByRole("button", { name: "Ask again" }).waitFor();
  await shoot("asked-list");
});

test("what is typed is not lost, and a comment can be changed", async () => {
  await (await page()).evaluate(() => scrollTo(0, 0));
  await place("p", undefined);
  const box = win.getByLabel("Comment", { exact: true }).and(win.locator("textarea"));
  await box.fill("Half a thou");
  // News of the core, such as a new terminal, does not end the writing.
  const terminal = win.locator("footer").getByRole("button", { name: "Terminal" });
  if ((await terminal.getAttribute("aria-pressed")) !== "true") await terminal.click();
  await win.getByRole("button", { name: /^New terminal/ }).click();
  await win.locator(".term").waitFor();
  await win.waitForTimeout(500);
  await terminal.click();
  assert.equal(await box.inputValue(), "Half a thou");
  await box.focus();
  await win.keyboard.press("Escape");
  await box.waitFor({ state: "detached" });
  await place("p", undefined);
  assert.equal(await box.inputValue(), "Half a thou");
  await win.keyboard.press("Escape");
  await win.getByRole("article", { name: "Comment 1" }).getByTitle("Show it on the page").click();
  const card = win.getByRole("dialog", { name: "Comment 1" });
  await card.getByRole("button", { name: "Edit" }).click();
  await box.fill("Say the date too.");
  await win.keyboard.press("Enter");
  await card.getByText("Say the date too.").waitFor();
  await win.getByRole("article", { name: "Comment 1" }).getByText(/^Asked Skipper/).waitFor();
});

test("resolving, opening again, deleting, and all is there the next time", async () => {
  await win.getByRole("article", { name: "Comment 2" }).getByRole("button", { name: "Resolve" }).click();
  await button("Comments, 1 open").waitFor();
  await button("Open comment 2 again").click();
  await button("Comments, 2 open").waitFor();
  await win.getByRole("article", { name: "Comment 2" }).getByRole("button", { name: "Resolve" }).click();
  await button("Delete comment 2").click();
  await until(async () => !(await button("Delete comment 2").count()), "it is deleted");
  await weft.close();
  await open();
  await win.locator(".recent .one").first().click();
  await button("Comments, 1 open").click();
  await on(1, "h1 1");
  await button("Comment").click();
  await win.keyboard.press("Escape");
  await until(async () => !(await win.getByText("Click on the place").count()), "Escape stops it");
});

test("the tools: move the canvas over a page, and drag with Comment to ask about an area", async () => {
  const at = () => win.locator("iframe").first().boundingBox();
  const drag = async (from, to) => {
    await win.mouse.move(...from);
    await win.mouse.down();
    await win.mouse.move((from[0] + to[0]) / 2, (from[1] + to[1]) / 2);
    await win.mouse.move(...to);
    await win.mouse.up();
  };
  await win.keyboard.press("Escape");
  await button("Show all pages").click();
  await win.waitForFunction(() => !document.querySelector(".world.gliding"));
  await button("Move the canvas").click();
  await settled(win);
  const was = await at();
  await drag([was.x + 100, was.y + 60], [was.x + 130, was.y + 80]);
  const now = await at();
  assert.deepEqual([now.x - was.x, now.y - was.y].map(Math.round), [30, 20]);
  await shoot("tools");
  await win.locator(".tools").getByRole("button", { name: "Move the canvas" }).press("c");
  assert.equal(await win.locator(".tools").getByRole("button", { name: "Comment" }).getAttribute("aria-pressed"), "true");
  await settled(win);
  await shoot("tools-comment");
  const count = await win.locator('.right img[src^="data:"]').count();
  await drag([now.x + 10, now.y + 10], [now.x + 130, now.y + 70]);
  await until(async () => (await win.locator('.composer img[src^="data:"]').count()) > 0 && (await win.locator('.right img[src^="data:"]').count()) > count, "the picture is in the message");
  await win.locator(".composer .chip", { hasText: "/" }).first().waitFor();
  assert.equal(await win.locator("textarea[aria-label=Comment]").count(), 0); // it is not a comment
  assert.equal(await win.locator(".tools").getByRole("button", { name: "Use the app" }).getAttribute("aria-pressed"), "true");
  await shoot("tools-asked");
});
