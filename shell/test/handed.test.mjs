// What an agent hands over shows at once, in weft's window and on the phone: a picture as it is, a film in weft's own player.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { fileURLToPath } from "node:url";
import { _electron } from "playwright-core";
import { ownAgent, pickModel, shut, windowOf, withRightPane } from "./panes.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const shellDir = path.join(here, "..");
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-handed-"));
const project = path.join(tmp, "harbor");
const fake = path.join(tmp, `fake-agent${process.platform === "win32" ? ".exe" : ""}`);
let weft, win, phone;
const wrong = []; // what broke in the two pages
const shoot = async (name, page = win) => {
  if (!process.env.WEFT_SHOTS) return;
  await new Promise((r) => setTimeout(r, 500)); // it has come to rest
  await page.screenshot({ path: path.join(process.env.WEFT_SHOTS, `${name}.png`) });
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
  mkdirSync(path.join(project, "shots"), { recursive: true });
  writeFileSync(path.join(project, "index.html"), "<title>Harbor</title><h1>Harbor</h1>");
  copyFileSync(path.join(here, "tour.webm"), path.join(project, "shots", "harbor-tour.webm"));
  copyFileSync(path.join(shellDir, "..", "ui", "public", "icon-512.png"), path.join(project, "shots", "front.png"));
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
  await win.locator(".composer textarea").fill("hand shots/front.png, shots/harbor-tour.webm, index.html, shots/never.mp4 | The front page, and a tour of the rest.");
  await win.locator(".composer textarea").press("Enter");
  await win.locator(".thread .given").waitFor();
});
after(async () => { await shut(weft, path.join(tmp, "state")); rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 300 }); });

const card = (page, name) => page.locator(".given .card", { hasText: name });
const viewer = (page, name) => (page === win ? page.locator("main").getByRole("region", { name, exact: true }) : page.getByRole("dialog", { name }));
/** Plays the film and goes on in it. On the phone's page it closes it with Escape. */
async function watches(page, shot) {
  const open = page.getByRole("button", { name: "Open Harbor tour", exact: true });
  await open.click();
  const d = viewer(page, "Harbor tour");
  const video = d.locator("video");
  const at = () => video.evaluate((v) => v.currentTime);
  await d.getByText("0:00 / 0:08").waitFor();
  assert.equal(await video.evaluate((v) => v.paused), true, "it does not play by itself");
  await shoot(shot, page);
  await d.getByRole("button", { name: "Play", exact: true }).click();
  await until(async () => (await at()) > 0.3, "the film plays");
  await until(() => d.locator(".film").evaluate((f) => f.classList.contains("quiet")), "the controls go away while it plays");
  assert.equal(await page.evaluate(() => !!document.fullscreenElement), false, "nothing fills the screen by itself");
  await page.keyboard.press("k");
  await until(() => video.evaluate((v) => v.paused), "a key stops it");
  const bar = d.getByRole("slider");
  const b = await bar.boundingBox();
  await page.mouse.click(b.x + b.width * 0.75, b.y + b.height / 2);
  await until(async () => Math.abs((await at()) - 6) < 0.3, "it goes to where one pressed on the line");
  assert.match(await bar.getAttribute("aria-valuetext"), /^[56] seconds of 8 seconds$/);
  await page.keyboard.press("ArrowLeft");
  await until(async () => Math.abs((await at()) - 1) < 0.3, "five seconds back");
  if (page === win) return;
  await page.keyboard.press("Escape");
  await d.waitFor({ state: "detached" });
  assert.equal(await open.evaluate((o) => o === document.activeElement), true, "the focus is back on the card");
}

test("in weft's window", async () => {
  const given = win.locator(".thread .given");
  await given.getByText("The front page, and a tour of the rest.").waitFor();
  assert.match(await card(win, "Harbor tour").innerText(), /WEBM · \d+ KB/);
  assert.match(await card(win, "index.html").innerText(), /HTML · \d+ B/);
  await card(win, "Never").getByText("This file is not there anymore.").waitFor();
  assert.equal(await win.getByRole("button", { name: "Open Never" }).isDisabled(), true);
  await given.locator(".picture img").evaluate((i) => i.decode());
  await shoot("given-window");
  await watches(win, "film-window");
  const tab = (name) => win.locator("main").getByRole("tab", { name, exact: true });
  assert.equal(await tab("Harbor tour").getAttribute("aria-selected"), "true", "it is a tab, and the talk stays beside it");
  assert.equal(await win.getByRole("dialog").count(), 0);
  await win.getByRole("button", { name: "Open Front", exact: true }).click();
  const d = viewer(win, "Front");
  await d.locator("img").evaluate((i) => i.decode());
  await d.getByRole("button", { name: "Actual size" }).click();
  await until(async () => (await d.locator("img").boundingBox()).width >= 511, "the picture has its own size");
  await shoot("picture-window");
  await tab("Harbor tour").click();
  await until(() => viewer(win, "Harbor tour").locator("video").evaluate((v) => Math.abs(v.currentTime - 1) < 0.3), "the film is where one left it");
  await win.getByRole("button", { name: "Open Front", exact: true }).click();
  assert.equal(await tab("Front").count(), 1, "the same file has one tab");
  for (const name of ["Front", "Harbor tour"]) { await win.getByRole("button", { name: `Close ${name}`, exact: true }).click(); await tab(name).waitFor({ state: "detached" }); }
  await win.getByRole("button", { name: "Open index.html", exact: true }).click();
  await win.getByRole("tab", { name: /index\.html/ }).waitFor();
});

test("a film in the project plays in its tab", async () => {
  await win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: /^Files/ }).click();
  await win.locator("aside .row", { hasText: "shots" }).first().click();
  await win.locator("aside .row", { hasText: "harbor-tour.webm" }).first().dblclick();
  const film = win.locator(".film video").first();
  await win.getByRole("button", { name: "Play", exact: true }).click();
  await until(() => film.evaluate((v) => v.currentTime > 0.2), "it plays");
  await shoot("film-tab");
  await win.keyboard.press("k");
});

test("on the phone", async () => {
  const ask = (what, body = {}) => win.evaluate(async ([what, body]) => {
    const r = await fetch(`/live/remote/${what}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error(await r.text());
    return r.json();
  }, [what, body]);
  const port = await new Promise((ok) => { const s = createServer().listen(0, "127.0.0.1", () => { const { port: p } = s.address(); s.close(() => ok(p)); }); });
  await ask("enable", { enabled: true, port });
  const { code } = (await ask("pair/start")).pairing;
  const at = `http://127.0.0.1:${port}/`;
  await weft.evaluate(({ BrowserWindow }, url) => { new BrowserWindow({ width: 412, height: 800, useContentSize: true, webPreferences: { partition: "phone" } }).loadURL(url).catch(() => {}); }, `${at}#code=${code}`);
  phone = await until(() => weft.windows().find((w) => w.url().startsWith(at)), "the phone's page");
  phone.setDefaultTimeout(8000);
  phone.on("pageerror", (e) => wrong.push(e.message));
  await phone.locator("form input").last().fill("Phone");
  await phone.locator("form button").last().click();
  const id = await until(async () => (await win.evaluate(async () => (await (await fetch("/live/remote/status")).json()).pending?.[0]?.id)), "the phone asks");
  await ask("pair/decide", { id, trust: true, label: "Phone", scope: "read" });
  await phone.locator(".home-shell").waitFor();
  await phone.getByText("hand shots/front.png").first().click();
  await phone.locator(".given").waitFor();
  assert.match(await card(phone, "Harbor tour").innerText(), /WEBM · \d+ KB/);
  await phone.locator(".given .picture img").evaluate((i) => i.decode());
  await shoot("given-phone", phone);
  await watches(phone, "film-phone");
  // Back closes what is in front, and not the thread.
  await phone.getByRole("button", { name: "Open Front", exact: true }).click();
  await viewer(phone, "Front").locator("img").evaluate((i) => i.decode());
  await shoot("picture-phone", phone);
  await until(async () => {
    const [low, high] = [await viewer(phone, "Front").boundingBox(), await phone.evaluate(() => innerHeight)];
    return Math.abs(low.y + low.height - high) < 2 && low.y > high * 0.11;
  }, "it comes from below, and the thread stays in sight");
  await new Promise((r) => setTimeout(r, 300));
  await phone.evaluate(() => history.back());
  await viewer(phone, "Front").waitFor({ state: "detached" });
  assert.equal(await phone.locator(".given").count(), 1);
  await phone.getByRole("button", { name: "Open index.html", exact: true }).click();
  await phone.getByRole("link", { name: "Download" }).waitFor();
  await shoot("file-phone", phone);
});

test("the phone shares the file itself", async () => {
  await phone.addInitScript(() => {
    window.shared = [];
    navigator.canShare = () => true;
    navigator.share = async ({ files: [f] }) => {
      window.shared.push([f.name, f.type, f.size]);
      if (window.late) { window.late = false; throw new DOMException("too late", "NotAllowedError"); }
    };
  });
  await phone.reload();
  await phone.locator(".given").waitFor();
  const share = phone.getByRole("button", { name: "Share: Harbor tour" });
  await share.click();
  assert.deepEqual(await until(() => phone.evaluate(() => window.shared[0]), "it is shared"), ["harbor-tour.webm", "video/webm", 23112]);
  await shoot("share-phone", phone);
  await phone.evaluate(() => { window.late = true; });
  await share.click();
  await phone.getByText("It is ready. Press Share once more.").waitFor();
  await share.click();
  await until(() => phone.evaluate(() => window.shared.length === 3), "it is shared at the second press");
});

test("a search of the web, and the pages that the answer stands on", async () => {
  // One site has a logo, the other has none. No test asks the real web.
  const logo = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
  const asked = [];
  for (const p of [win, phone]) await p.route(/\/site-icon\?/, (r) => {
    const site = new URL(r.request().url()).searchParams.get("site");
    asked.push(site);
    return site === "www.tides.example" ? r.fulfill({ contentType: "image/png", body: logo }) : r.fulfill({ status: 204 });
  });
  await win.locator(".composer textarea").fill("sought tides of Split\nsay The tide is low.");
  await win.locator(".composer textarea").press("Enter");
  const here = win.locator(".thread").getByRole("button", { name: "2 sources" });
  await here.click();
  const list = win.locator(".thread").getByRole("list", { name: "Sources" });
  assert.deepEqual(await list.getByRole("link").allInnerTexts(), ["Tides of Split", "Ferries to Hvar"]);
  await win.locator(".thread").getByText("tides of Split", { exact: true }).first().waitFor();
  const has = (x) => x.locator("li").evaluateAll((l) => l.map((li) => !!li.querySelector("img")?.naturalWidth && !li.querySelector(".codicon-globe")));
  await until(async () => `${await has(list)}` === "true,false", "one logo, and a globe for the other");
  await until(async () => (await here.locator("b").count()) === 1, "its logo is on the button");
  assert.equal(await here.locator(".codicon-globe").count(), 0);
  await shoot("sources-window");
  // A link opens in the person's own browser.
  await weft.evaluate(({ shell }) => { globalThis.opened = []; shell.openExternal = async (a) => { globalThis.opened.push(a); }; });
  await list.getByRole("link").first().click();
  assert.deepEqual(await until(() => weft.evaluate(() => globalThis.opened.length && globalThis.opened), "it opens"), ["https://www.tides.example/split?hl=en"]);
  await phone.getByRole("button", { name: "2 sources" }).click();
  const sheet = phone.getByRole("dialog", { name: "Sources" });
  const links = sheet.getByRole("link");
  assert.equal(await links.count(), 2);
  assert.equal(await links.first().getAttribute("href"), "https://www.tides.example/split?hl=en");
  assert.equal(await links.first().getAttribute("rel"), "noopener noreferrer");
  await until(async () => `${await has(sheet)}` === "true,false", "one logo on the phone too");
  await shoot("sources-phone", phone);
  await sheet.getByRole("button", { name: "Close", exact: true }).click();
  await sheet.waitFor({ state: "detached" });
  // The search itself: what was asked, what it found, and all of it at a press.
  await phone.getByRole("button", { name: /^Searched the web/ }).last().click();
  const one = phone.getByRole("dialog", { name: "Searched the web" });
  await one.getByText("Request", { exact: true }).waitFor();
  await one.getByText("tides of Split", { exact: true }).waitFor();
  assert.equal(await one.getByRole("link").count(), 2);
  await shoot("search-phone", phone);
  await one.getByRole("button", { name: "Show all" }).click();
  await one.getByText(/Based on one search/).waitFor();
  await one.getByText("standard").waitFor();
  await one.getByRole("button", { name: "Close", exact: true }).click();
  await one.waitFor({ state: "detached" });
});

test("on a wide page it stands beside the thread", async () => {
  const at = new URL(phone.url()).origin;
  await weft.evaluate(({ BrowserWindow }, at) => BrowserWindow.getAllWindows().find((b) => b.webContents.getURL().startsWith(at)).setContentSize(1280, 800), at);
  await until(() => phone.evaluate(() => innerWidth === 1280), "the page is wide");
  await watches(phone, "film-wide");
  await phone.getByRole("button", { name: "Open Harbor tour", exact: true }).click();
  const d = viewer(phone, "Harbor tour");
  await until(async () => { const b = await d.boundingBox(); return Math.abs(b.x + b.width - 1280) < 2 && b.width < 640; }, "it is the pane at the right");
  assert.equal(await d.evaluate((x) => x.matches(":modal")), false, "the thread can be used beside it");
  await phone.getByRole("button", { name: "Open Front", exact: true }).click();
  await viewer(phone, "Front").locator("img").evaluate((i) => i.decode());
  await shoot("picture-wide", phone);
  assert.equal(await phone.getByRole("dialog").count(), 1, "one takes the place of the other");
  await viewer(phone, "Front").getByRole("button", { name: "Close", exact: true }).click();
  await viewer(phone, "Front").waitFor({ state: "detached" });
  assert.deepEqual(wrong, []);
});

test("a web address can be opened wherever it is in the text", async () => {
  await win.locator(".composer textarea").fill("say Look at `https://a.example/code` and www.b.example, please.\nrun echo '{\"url\":\"https://c.example/x\"}'");
  await win.locator(".composer textarea").press("Enter");
  const mine = ["https://a.example/code", "https://www.b.example", "https://c.example/x"];
  for (const [where, own] of [[win.locator(".thread"), ".request"], [phone.locator("main"), ".msg-body"]]) {
    const hrefs = (x) => x.locator("a").evaluateAll((l) => l.map((a) => a.getAttribute("href")));
    await until(async () => `${await hrefs(where.locator(own).last())}` === `${mine}`, `the links of ${own}`);
    await until(async () => (await hrefs(where)).filter((h) => h === mine[0]).length >= 2, "the link in the answer");
  }
  await shoot("links-window");
  await shoot("links-phone", phone);
});

const sayTo = async (text) => { await win.locator(".composer textarea").fill(text); await win.locator(".composer textarea").press("Enter"); };

test("a picture's tab stays when a terminal opens, and a long name keeps its ×", async () => {
  await win.getByRole("button", { name: "Open Front", exact: true }).first().click();
  await viewer(win, "Front").waitFor();
  const pane = win.getByRole("region", { name: "Terminal" }), toggle = win.getByRole("contentinfo").getByRole("button", { name: "Terminal" });
  if (!await pane.count()) await toggle.click(); // the app's own can still be open
  await pane.getByRole("button", { name: /New terminal/ }).click();
  await pane.locator(".term textarea").first().waitFor({ state: "attached" });
  await new Promise((r) => setTimeout(r, 800));
  assert.equal(await viewer(win, "Front").count(), 1);
  await shoot("terminal-keeps-tab");
  await win.getByRole("button", { name: "Close Front", exact: true }).click();
  await toggle.click();
});

test("on the phone each answer to a question can be chosen, and what is typed in stays above the keyboard", async () => {
  const at = new URL(phone.url()).origin;
  const size = (w, h) => weft.evaluate(({ BrowserWindow }, [at, w, h]) => BrowserWindow.getAllWindows().find((b) => b.webContents.getURL().startsWith(at)).setContentSize(w, h), [at, w, h]);
  // An iPhone's keyboard lies over the page.
  const keyboard = (k) => phone.evaluate((k) => { const v = visualViewport; if (k) Object.defineProperty(v, "height", { configurable: true, get: () => innerHeight - k }); else delete v.height; v.dispatchEvent(new Event("resize")); }, k);
  const inside = async (l, k) => { const b = await l.boundingBox(); return b.y >= 0 && b.y + b.height <= 740 - k + 1; };
  await win.evaluate(async () => {
    const { devices } = await (await fetch("/live/remote/status")).json();
    await fetch("/live/remote/device/scope", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id: devices[0].id, scope: "prompt" }) });
  });
  await size(360, 740);
  await until(() => phone.evaluate(() => innerWidth === 360), "the page is narrow");
  await sayTo("choose");
  const card = phone.locator(".gate-card").last();
  await card.getByRole("button", { name: "Left", exact: true }).waitFor();
  await shoot("choose-phone", phone);
  await card.getByRole("button", { name: "Right", exact: true }).click();
  await phone.locator("main").getByText("r", { exact: true }).waitFor();

  await sayTo("elicit form");
  const field = card.getByLabel(/service/i).first();
  await field.focus();
  await keyboard(300);
  await until(() => inside(field, 300), "the field is above the keyboard");
  await keyboard(0);
  // In the window its answers stay in sight, and what is missing stands at its field.
  const form = win.locator("form.ecard");
  await form.getByText("staging", { exact: true }).click();
  await form.getByRole("button", { name: "Send", exact: true }).click();
  await form.locator("[data-field=service]").getByRole("alert").waitFor();
  assert.equal(await form.getByLabel(/service/i).first().evaluate((x) => x === document.activeElement), true);
  await shoot("form-window");
  await form.getByRole("button", { name: "Decline", exact: true }).click();
  await form.waitFor({ state: "detached" });

  const idle = () => win.locator(".note.busy").waitFor({ state: "detached" });
  await idle();
  await sayTo("wait");
  await win.locator(".note.busy").waitFor();
  const box = phone.locator("textarea");
  for (const s of ["one", "two", "three", "four", "five", "six"]) { await box.fill(`say ${s}`); await phone.getByRole("button", { name: "Queue message" }).click(); await until(async () => (await box.inputValue()) === "", "it is sent"); }
  await phone.getByRole("button", { name: /6 messages/ }).first().click();
  await box.focus();
  await keyboard(300);
  await until(() => inside(box, 300), "the message box is above the keyboard");
  await phone.locator(".queue-rows").evaluate((x) => x.scrollTo(0, 9999));
  await phone.locator(".queued.hold").last().click();
  const menu = phone.getByRole("menu", { name: "This message" });
  await menu.waitFor();
  await until(() => inside(menu, 300), "the menu is on the screen");
  await shoot("queue-keyboard-phone", phone);
  await keyboard(0);
  assert.deepEqual(wrong, []);
});
