// Places that the person marks on the pages for the agent, in the whole window.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, afterEach, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { LIST, openThreads, ownAgent, pickModel, settled, shut, windowOf, withRightPane } from "./panes.mjs";

const shellDir = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-marks-"));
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
const page = async () => (await win.locator('iframe[aria-label="Harbor"]:not(.old)').elementHandle()).contentFrame();
const box = () => win.getByRole("combobox", { name: /^Message/ });
const rows = () => win.locator(".composer .marks li");
const tool = () => win.locator(".tools").getByRole("button", { name: "Comment" });
const html = (more = "") => `<!doctype html>\n<title>Harbor</title>\n<style>body { margin: 40px } .far { margin-top: 1400px }</style>\n${more}<h1>Split to Hvar</h1>\n<p>The ferry leaves at 08:15.</p>\n<a href="/prices.html">Prices</a>\n<p class="far">Bring your ticket.</p>\n`;

/** Where an element of the page is on the screen. */
async function where(selector) {
  const [f, el, i] = [await win.locator('iframe[aria-label="Harbor"]').boundingBox(), await (await page()).evaluate(([css, n]) => { const r = document.querySelectorAll(css)[n].getBoundingClientRect(); return [r.x, r.y, r.width, r.height]; }, [selector.split(" ")[0], Number(selector.split(" ")[1] ?? 0)]), 1280];
  const [x, y, width, height] = el.map((v) => (v * f.width) / i);
  return { x: f.x + x, y: f.y + y, width, height };
}
/** The outline n is around an element of the page. */
const around = (n, selector) => until(async () => {
  const [m, el] = [await win.locator(".world .mark").nth(n).boundingBox({ timeout: 100 }), await where(selector)];
  const off = [m.x - el.x, m.y - el.y, m.width - el.width, m.height - el.height];
  if (off.every((v) => Math.abs(v) < 3)) return true;
  throw new Error(JSON.stringify(off));
}, `the outline ${n + 1} is around ${selector}`);

async function open() {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), ...(process.env.WEFT_SHOTS ? ["--force-device-scale-factor=2"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: path.join(tmp, "state") } });
  win = await windowOf(weft);
  win.setDefaultTimeout(6000);
  await withRightPane(win);
  win.on("pageerror", (e) => assert.fail(`weft broke: ${e.stack}`));
}
async function still(selector) {
  let was = "";
  await until(async () => {
    const now = JSON.stringify(await where(selector));
    return now === was || void (was = now);
  }, "the canvas is still");
  return JSON.parse(was);
}
async function click(selector) {
  const el = await still(selector);
  await win.mouse.click(el.x + Math.min(20, el.width / 2), el.y + el.height / 2);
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
// A test that fails says what weft showed then: the next ones start from there.
afterEach(async (t) => {
  if (t.passed) return;
  const shown = await win.evaluate(() => ({
    size: [innerWidth, innerHeight],
    top: document.querySelector("header")?.innerText,
    right: document.querySelector(".weft > .right")?.innerText.slice(-600) ?? "no right pane",
    chosen: [...document.querySelectorAll('[aria-selected="true"], [aria-pressed="true"]')].map((e) => e.getAttribute("aria-label") || e.textContent),
    dialogs: [...document.querySelectorAll("dialog[open], [role=dialog]")].map((e) => e.innerText.slice(0, 200)),
    keyboard: document.activeElement?.outerHTML.slice(0, 200),
  })).catch((e) => e.message);
  console.log(`weft showed ${JSON.stringify(shown)}`);
});
after(async () => {
  await shut(weft, path.join(tmp, "state"));
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a click marks an element, and its outline stays with it when the page scrolls, loads again and changes", async () => {
  await win.getByRole("button", { name: "Add an agent" }).click();
  await ownAgent(win);
  await win.getByLabel("Name", { exact: true }).fill("Skipper");
  await win.getByLabel("Command").fill(fake);
  await win.getByRole("button", { name: "Save", exact: true }).click();
  await win.getByRole("button", { name: "Close the settings" }).click();
  await pickModel(win);
  await tool().click();
  const h = await still("h1");
  await win.mouse.move(h.x + 20, h.y + h.height / 2);
  await win.locator(".tag.fixed", { hasText: "Heading" }).or(win.locator(".clip .same")).first().waitFor(); // what a click would take
  await click("h1");
  await win.keyboard.type("Say the day too."); // at once
  assert.equal(await box().inputValue(), "Say the day too.");
  await rows().locator("img").waitFor();
  await rows().getByText("index.html:4").waitFor();
  assert.match(await rows().innerText(), /Heading “Split to Hvar”/);
  assert.equal(await tool().getAttribute("aria-pressed"), "false");
  assert.equal(await win.locator(".marks b, .mark b, .mark-badge .num").count(), 0, "one place has no number");
  await around(0, "h1");
  await shoot("marked");
  await (await page()).evaluate(() => scrollTo(0, 30));
  await around(0, "h1");
  await (await page()).evaluate(() => scrollTo(0, 0));
  writeFileSync(path.join(project, "index.html"), html("<h1>Ferries</h1>\n<p>All summer</p>\n")); // something new comes before it
  await button("Load / again").click();
  await until(async () => (await page()).evaluate(() => document.querySelectorAll("h1").length === 2), "the page has a new heading");
  await around(0, "h1 1");
});

test("with Shift the person marks several, takes one out, and all go in one message", async () => {
  await tool().click();
  await win.keyboard.down("Shift");
  await click("a");
  await rows().nth(1).waitFor();
  assert.equal(await tool().getAttribute("aria-pressed"), "true", "the next click marks too");
  await until(async () => (await win.locator(".world .mark-badge .num").count()) === 2, "both are outlined at once");
  await click("p");
  await win.keyboard.up("Shift");
  await until(async () => (await rows().locator("img").count()) === 3, "three pictures");
  assert.equal(await tool().getAttribute("aria-pressed"), "false");
  await until(() => win.evaluate(() => document.activeElement.matches(".composer textarea")), "the person can write");
  assert.deepEqual(await rows().locator("b").allTextContents(), ["1", "2", "3"]);
  await until(async () => (await win.locator(".world .mark-badge .num").allTextContents()).sort().join() === "1,2,3", "the numbers are on the page");
  await shoot("marked-several");
  for (let i = 0; i < 3; i++) { // a number covers nothing of what is marked, also at the top of a page that is shown small
    const [m, b] = [await win.locator(".world .mark").nth(i).boundingBox(), await win.locator(".world .mark-badge .num").nth(i).boundingBox()];
    assert.ok(b.y + b.height <= m.y + 3 || b.y >= m.y + m.height - 3, JSON.stringify({ m, b }));
  }
  await rows().nth(1).getByRole("button", { name: /^Remove/ }).click();
  await until(async () => (await rows().count()) === 2 && (await win.locator(".world .mark").count()) === 2, "it is taken out in both places");
  await box().fill("tell");
  await win.keyboard.press("Enter");
  await rows().first().waitFor({ state: "detached" });
  await until(async () => !(await win.locator(".world .mark").count()), "the outlines are gone with it");
  const said = win.locator(".thread .says").last();
  await until(async () => /Place 2 of 2/.test(await said.textContent()), "the agent has both");
  const text = await said.textContent();
  assert.match(text, /Place 1 of 2[^]*Split to Hvar[^]*image[^]*Place 2 of 2[^]*08:15|Place 1 of 2[^]*Split to Hvar[^]*Place 2 of 2/);
  assert.equal(await win.locator(".thread .request .marks li").count(), 2);
  await shoot("marked-sent");
});

test("places without words wait for them, and are there the next time", async () => {
  await tool().click();
  await click("h1");
  await rows().locator("img").waitFor();
  await box().press("Enter");
  await win.getByText("Write what should change there.").waitFor();
  await box().fill("Half a thou");
  await win.waitForTimeout(700);
  await weft.close();
  await open();
  await win.locator(".recent .one").first().click();
  await until(async () => (await box().inputValue()) === "Half a thou" && (await rows().locator("img").count()) === 1, "both are there");
  await rows().getByRole("button", { name: /^Remove/ }).click();
  await win.locator("iframe").first().waitFor();
  await tool().click();
  await win.keyboard.press("Escape");
  assert.equal(await tool().getAttribute("aria-pressed"), "false");
});

test("a place from before a restart and a new one do not get in each other's way", async () => {
  await tool().click();
  await click("h1");
  await rows().locator("img").waitFor();
  await win.waitForTimeout(700);
  await weft.close();
  await open();
  await win.locator(".recent .one").first().click();
  await rows().locator("img").waitFor();
  await win.locator("iframe").first().waitFor();
  await until(async () => (await win.locator(".world .mark").count()) === 1, "its outline is back");
  await tool().click();
  await click("p");
  await until(async () => (await rows().locator("img").count()) === 2 && (await win.locator(".world .mark").count()) === 2, "both are there");
  // The same one again is no second place. With Shift it is taken out.
  await tool().click();
  await click("p");
  await win.waitForTimeout(500);
  assert.equal(await rows().count(), 2);
  await tool().click();
  await win.keyboard.down("Shift");
  await click("p");
  await until(async () => (await rows().count()) === 1, "it is out again");
  await win.keyboard.up("Shift");
});

test("letting go of Shift at once, or while dragging, ends it, and Shift does nothing later", async () => {
  await box().fill("");
  await tool().click();
  const a = await still("a");
  await win.keyboard.down("Shift");
  await win.mouse.click(a.x + 10, a.y + a.height / 2);
  await win.keyboard.up("Shift");
  await win.keyboard.type("Colour c"); // the mouse has not moved
  await until(async () => (await rows().locator("img").count()) === 2, "the place is there");
  assert.equal(await box().inputValue(), "Colour c");
  assert.equal(await tool().getAttribute("aria-pressed"), "false");
  await tool().click();
  const p = await still("p");
  await win.keyboard.down("Shift");
  await win.mouse.move(p.x + 4, p.y + 60);
  await win.mouse.down();
  await win.mouse.move(p.x + 60, p.y + 90, { steps: 4 });
  await win.keyboard.up("Shift");
  await win.mouse.move(p.x + 90, p.y + 120, { steps: 4 });
  await win.mouse.up();
  await until(async () => (await rows().locator("img").count()) === 3, "the area is there");
  assert.equal(await tool().getAttribute("aria-pressed"), "false");
  await button("Files").first().focus();
  await win.keyboard.press("Shift");
  await win.waitForTimeout(200);
  assert.equal(await win.evaluate(() => document.activeElement.matches("textarea")), false, "the message took the keyboard");
});

test("a picture arrives where it belongs, also if the person goes to another thread meanwhile", async () => {
  const had = await rows().count();
  const other = async () => { await openThreads(win); await win.locator(`${LIST} .item:not(.on) .pick`).first().click(); };
  await button("New thread").first().click(); // what is in the message comes along
  await win.locator(".right").getByText("New thread", { exact: true }).first().waitFor();
  await pickModel(win);
  await tool().click();
  await click("p");
  await rows().nth(had).waitFor();
  await other();
  await until(async () => (await rows().count()) === 0, "the other thread has none");
  await win.waitForTimeout(1500);
  await other();
  await until(async () => (await rows().count()) === had + 1 && (await rows().locator("img").count()) === had + 1, "all have their pictures");
});

test("a click counts also in the moment that weft takes the picture of a place", async () => {
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click(); // a marked place gets no second picture
  const more = button("More").first();
  const at = await more.boundingBox();
  const [x, y] = [at.x + at.width / 2, at.y + at.height / 2];
  const shut = async () => { await win.keyboard.press("Escape"); await until(async () => (await more.getAttribute("aria-expanded")) === "false", "the menu is shut"); };
  const taken = () => until(async () => (await rows().count()) === (await rows().locator("img").count()), "the picture is there");
  const mark = async (selector) => { await taken(); await tool().click(); await click(selector); };
  // On the page of weft, as a program for people who can't see sends it.
  await win.evaluate(([x, y]) => {
    window.hit = new Promise((ok) => new MutationObserver((_, o) => { if (document.querySelector(".view.closeUp")) { o.disconnect(); ok(document.elementFromPoint(x, y)?.closest("button")?.getAttribute("aria-label")); } }).observe(document.querySelector(".view"), { attributes: true, attributeFilter: ["class"] }));
  }, [x, y]);
  await mark("a");
  const hit = await win.evaluate(() => Promise.race([window.hit, new Promise((ok) => setTimeout(ok, 8000, "no picture was taken"))]));
  assert.equal(hit, "More", `${await win.locator(".composer").innerText()} | pictures: ${await rows().locator("img").count()} | ${await win.locator(".problem").allTextContents()} | ${await win.evaluate(() => JSON.stringify([...document.querySelectorAll(".view, .world")].map((e) => [e.className, e.style.cssText])))}`);
  await taken();
  // On what lies over the window meanwhile.
  const clicked = weft.evaluate(async ({ BrowserWindow }, [x, y]) => {
    const w = BrowserWindow.getAllWindows().find((w) => w.isVisible());
    for (let i = 0; i < 600; i++) {
      const over = w.contentView.children.find((v) => v.webContents && v.webContents !== w.webContents && v.webContents.getURL() === "about:blank" && v.getBounds().width === w.getContentBounds().width);
      if (over) {
        for (const type of ["mouseDown", "mouseUp"]) over.webContents.sendInputEvent({ type, x, y, button: "left", clickCount: 1 });
        return true;
      }
      await new Promise((ok) => setTimeout(ok, 5));
    }
    return false;
  }, [Math.round(x), Math.round(y)]);
  await mark("h1");
  assert.equal(await clicked, true, "nothing lay over the window");
  await until(async () => (await more.getAttribute("aria-expanded")) === "true", "the menu opened");
  await shut();
  await taken();
});

test("the picture of a place does not wait for what weft still looks up about an earlier one", async () => {
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
  await weft.evaluate(({ ipcMain }) => {
    const ask = ipcMain._invokeHandlers.get("ask-page");
    const held = new Promise((ok) => { globalThis.letGo = ok; });
    ipcMain.removeHandler("ask-page");
    let first = true;
    ipcMain.handle("ask-page", async (e, name, what, args) => {
      if (what === "spot" && first) { first = false; await held; }
      return ask(e, name, what, args);
    });
  });
  try {
    for (const [i, selector] of ["h1", "a"].entries()) {
      await tool().click();
      await click(selector);
      await until(async () => (await rows().locator("img").count()) === i + 1, `place ${i + 1} has its picture`);
    }
  } finally { await weft.evaluate(() => globalThis.letGo()); }
  await until(async () => (await rows().getByText(/index\.html:\d/).count()) === 2, "weft says where both are in the code");
});

test("a picture that the system never gives holds nothing up", async () => {
  for (const silent of [0, 1]) { // the one that lies over the window, and the one of the place
    while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
    await weft.evaluate(({ BrowserWindow }, silent) => {
      const wc = BrowserWindow.fromId(1).webContents;
      let n = 0;
      wc.capturePage = function (...a) {
        if (n++ < silent) return Object.getPrototypeOf(this).capturePage.apply(this, a);
        delete this.capturePage;
        return new Promise(() => {});
      };
    }, silent);
    await tool().click();
    await click("h1");
    await until(async () => (await rows().locator("img").count()) === 1, "the place has its picture");
    await until(async () => !(await win.locator(".view.closeUp").count()), "the pages are as they were");
  }
});

test("a new thread stands in the list while it is being made, and nothing in the list moves when it is there", async () => {
  const names = () => win.locator(`${LIST} .item .pick > span`).evaluateAll((l) => l.map((e) => e.firstChild.textContent));
  const list = async () => { await openThreads(win); await win.locator(`${LIST} .item`).first().waitFor(); };
  const old = () => win.locator(`${LIST} .item:not(.on) .pick`).first().click();
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
  await box().fill("tell");
  await box().press("Enter");
  await win.locator(".thread .says").last().waitFor();
  await until(async () => (await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).count()) === 0, "it is done");
  let go;
  const held = new Promise((ok) => (go = ok));
  const made = /\/live\/threads\/new/;
  await win.route(made, async (r) => { await held; await r.continue(); });
  await button("New thread").first().click();
  await box().fill("for the new one");
  await list();
  const before = await names();
  assert.equal(before[0], "New thread");
  await old();
  await until(async () => (await box().inputValue()) === "", "the old thread has none of it");
  await list();
  assert.deepEqual(await names(), before);
  await win.locator(`${LIST} .item .pick`).first().click();
  await until(async () => (await box().inputValue()) === "for the new one", "back at the new one");
  await list();
  await old();
  await list();
  go();
  await win.locator(`${LIST} .item`, { hasText: "Not sent" }).getByRole("button", { name: /^Delete/ }).waitFor(); // it is there now
  assert.deepEqual(await names(), before);
  await win.locator(`${LIST} .item .pick`).first().click();
  await until(async () => (await box().inputValue()) === "for the new one", "what was written is in it");
  await win.unroute(made);
  await box().fill("");
});

test("New thread makes one, also while the old one still loads", async () => {
  await pickModel(win);
  await openThreads(win);
  await win.locator(`${LIST} .item:not(.on) .pick`).first().click();
  await win.locator(".thread .says").last().waitFor();
  await button("New thread").first().click();
  await pickModel(win);
  const one = /\/live\/thread\?/;
  await win.route(one, async (r) => { await new Promise((ok) => setTimeout(ok, 800)); await r.continue().catch(() => {}); });
  await openThreads(win);
  await win.locator(`${LIST} .item:not(.on) .pick`).first().click();
  await button("New thread").first().click();
  await win.waitForTimeout(1500);
  assert.equal(await win.locator(".thread .says").count(), 0, "the old thread is still open");
  await win.unroute(one);
  await pickModel(win);
});

test("ten places fit, also in a small window, and all arrive", async () => {
  await weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).setBounds({ width: 960, height: 640 }));
  const had = await rows().count();
  await tool().click();
  const h = await still("body");
  await win.keyboard.down("Shift");
  for (let i = had; i < 11; i++) {
    await win.mouse.move(h.x + 8, h.y + 20 + i * 6);
    await win.mouse.down();
    await win.mouse.move(h.x + 60 + i * 4, h.y + 50 + i * 6, { steps: 3 });
    await win.mouse.up();
  }
  await win.getByText("10 places fit into one message.").first().waitFor();
  await win.keyboard.up("Shift");
  await until(async () => (await rows().locator("img").count()) === 10, "ten");
  const send = await win.locator(".composer").getByRole("button", { name: /^Send/ }).boundingBox();
  const top = await win.locator(".composer .marks").boundingBox();
  const high = await win.evaluate(() => innerHeight);
  assert.ok(top.y > 60 && send.y + send.height < high, JSON.stringify({ top, send, high }));
  await shoot("marked-ten");
  await box().fill("tell");
  await box().press("Enter");
  const said = win.locator(".thread .says").last();
  await until(async () => /Place 10 of 10/.test(await said.textContent()), "the agent has ten");
  assert.equal((await said.textContent()).match(/"type":\s*"image"/g)?.length, 10);
  await weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).setBounds({ width: 1440, height: 900 }));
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
  await drag([now.x + 10, now.y + 10], [now.x + 130, now.y + 70]);
  await rows().locator("img").waitFor();
  assert.match(await rows().innerText(), /Area/);
  assert.equal(await win.locator(".tools").getByRole("button", { name: "Use the app" }).getAttribute("aria-pressed"), "true");
  await shoot("tools-asked");
  // Leave draft clean for following tests.
  await rows().first().getByRole("button", { name: /^Remove/ }).click();
});

test("stacked marks do not cover each other's numbers", async () => {
  await tool().click();
  await win.keyboard.down("Shift");
  await click("h1");
  await rows().nth(0).waitFor();
  await click("p");
  await rows().nth(1).waitFor();
  await win.keyboard.up("Shift");
  await until(async () => (await rows().locator("img").count()) === 2, "both have their pictures"); // a picture is taken without the marks
  await until(async () => (await win.locator(".world .mark-badge .num").count()) === 2, "two badges");
  const b0 = await win.locator(".world .mark-badge .num").nth(0).boundingBox();
  const b1 = await win.locator(".world .mark-badge .num").nth(1).boundingBox();
  const hits = b0.x < b1.x + b1.width && b0.x + b0.width > b1.x && b0.y < b1.y + b1.height && b0.y + b0.height > b1.y;
  assert.equal(hits, false, JSON.stringify({ b0, b1 }));
  for (let i = 0; i < 2; i++) {
    const m = await win.locator(".world .mark").nth(i).boundingBox();
    const b = await win.locator(".world .mark-badge .num").nth(i).boundingBox();
    assert.ok(b.y + b.height <= m.y + 3 || b.y >= m.y + m.height - 3, JSON.stringify({ m, b }));
  }
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
});

test("marks with permission questions: empty hint, mark-while-asking, mark-before-question, and stop race", async () => {
  const asks = () => win.getByRole("group", { name: "The agent asks" });
  const idle = () => until(async () => !(await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).count()) && !(await asks().count()), "agent idle");

  // 1. Mark with no text while agent asks shows hint instead of silently doing nothing.
  await box().fill("run echo nope>mark-hint");
  await box().press("Enter");
  await asks().waitFor();
  await tool().click();
  await click("h1");
  await rows().locator("img").waitFor();
  await box().focus();
  await box().press("Enter");
  await win.getByText("Write what should change there.").waitFor();

  // 2. Marking while asking and immediately sending with text delivers both mark and image.
  await rows().first().getByRole("button", { name: /^Remove/ }).click();
  await tool().click();
  await click("h1");
  await box().fill("tell");
  await box().press("Enter");
  await until(async () => {
    const all = await win.locator(".thread .says").allTextContents();
    return all.some((t) => /Split to Hvar/.test(t) && /"type":\s*"image"/.test(t));
  }, "follow-up received mark and screenshot");
  await idle();

  // 3. A mark placed before a permission question arrives keeps Enter from rejecting.
  await box().fill('tool page_wait {"text":"never-there","seconds":2}\nrun echo ok>mark-later');
  await box().press("Enter");
  await tool().click();
  await click("h1");
  await rows().locator("img").waitFor();
  await asks().waitFor();
  await box().fill("say about the heading");
  await until(async () => !/first/.test((await button("Reject and say this").getAttribute("class")) || ""), "Reject and say this is not primary");
  // The card can move in the moment of the click, as the message got its text. Then the click does not count, and a person clicks again.
  await until(async () => {
    if (!(await asks().count())) return true;
    await asks().getByRole("button", { name: "Allow" }).click({ timeout: 2000 }).catch(() => {});
    await win.waitForTimeout(200);
    return !(await asks().count());
  }, "it is allowed");
  await idle();
  await box().fill("");
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();

  // 4. Stopping while a mark screenshot + reject is in flight throws no pageerror.
  await box().fill("run echo race>mark-race");
  await box().press("Enter");
  await asks().waitFor();
  await tool().click();
  await click("h1");
  await box().fill("tell");
  const press = box().press("Enter");
  await win.keyboard.press("Escape").catch(() => {});
  await press.catch(() => {});
  if (await asks().count()) await asks().getByRole("button", { name: "Reject" }).click().catch(() => {});
  await idle();
  for (let i = 0; i < 5 && (await rows().count()); i++) {
    await rows().first().getByRole("button", { name: /^Remove/ }).click({ timeout: 1000 }).catch(() => {});
  }
  assert.equal(await rows().count(), 0);
});

test("/goal pause and /goal clear preserve pending draft marks", async () => {
  const idle = () => until(async () => !(await win.locator(".composer").getByRole("button", { name: "Stop", exact: true }).count()), "agent idle");
  await box().fill("/goal make the ferry faster\nsay Working on goal");
  await box().press("Enter");
  await win.getByRole("region", { name: "Goal" }).waitFor();
  await idle();
  await tool().click();
  await click("h1");
  await rows().locator("img").waitFor();
  await box().fill("/goal pause");
  await box().press("Enter");
  await win.getByRole("region", { name: "Goal" }).getByText(/paused/i).waitFor();
  assert.equal(await rows().count(), 1, "/goal pause keeps draft marks");
  await box().fill("/goal clear");
  await box().press("Enter");
  await win.getByRole("region", { name: "Goal" }).waitFor({ state: "detached" });
  assert.equal(await rows().count(), 1, "/goal clear keeps draft marks");
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
});

test("the canvas is where the person left it, also if weft ends while it takes a picture", async () => {
  while (await rows().count()) await rows().first().getByRole("button", { name: /^Remove/ }).click();
  await still("h1");
  const cam = () => win.locator(".world").evaluate((e) => e.style.transform);
  const was = await cam();
  await weft.evaluate(({ ipcMain }) => {
    ipcMain.removeHandler("capture");
    ipcMain.handle("capture", () => new Promise(() => {})); // a slow computer
  });
  await tool().click();
  await click("h1");
  await win.locator(".view.closeUp").waitFor({ state: "attached" });
  await win.waitForTimeout(900); // longer than weft waits before it keeps the canvas
  assert.notEqual(await cam(), was, "the canvas did not move for the picture");
  await weft.close();
  await open();
  await win.locator(".recent .one").first().click();
  await win.locator("iframe").first().waitFor();
  await still("h1");
  assert.equal(await cam(), was);
});
