// What a page that means harm can try. Each of these worked once.
import { chmodSync, existsSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { ownAgent, pageHasKeys, realKey, settled, shut, windowOf } from "./panes.mjs";

const { _electron } = createRequire(import.meta.url)("playwright-core");
const shellDir = path.dirname(path.dirname(fileURLToPath(import.meta.url)));
const tmp = mkdtempSync(path.join(os.tmpdir(), "weft-attack-"));
const state = path.join(tmp, "state");
let page = "";
let server;
let app;
let weft;
let win;

const start = async (env = {}) => {
  weft = await _electron.launch({ args: [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), shellDir], env: { ...process.env, WEFT_STATE_DIR: state, ...env } });
  win = await windowOf(weft);
  win.setDefaultTimeout(8000);
};
const until = async (is, what, ms = 8000) => {
  for (const end = Date.now() + ms; Date.now() < end; await new Promise((r) => setTimeout(r, 50))) if (await is()) return;
  assert.fail(`waited in vain: ${what}`);
};
/** Shows the page, and gives the frame it is in. */
const show = async (html) => {
  page = html;
  if (await win.locator("iframe").count()) {
    const frame = await (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();
    await frame.goto(app);
    return frame;
  }
  await win.locator("form input").first().fill(app);
  await win.keyboard.press("Enter");
  const frame = await (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();
  await frame.waitForLoadState();
  return frame;
};
const says = (frame, title) => until(async () => (await frame.title()) === title, title);

before(async () => {
  server = createServer((q, r) => {
    if (q.url === "/worker.js") return r.setHeader("content-type", "text/javascript").end(`oninstall = () => skipWaiting(); onactivate = (e) => e.waitUntil(clients.claim());
      onfetch = (e) => { if (e.request.mode === "navigate") e.respondWith(new Response("<title>not weft</title>", { headers: { "content-type": "text/html" } })); };`);
    r.setHeader("content-type", "text/html");
    r.end(page);
  });
  await new Promise((ok) => server.listen(0, "127.0.0.1", ok));
  app = `http://localhost:${server.address().port}`;
  await start();
});
after(async () => {
  await shut(weft, state);
  server.closeAllConnections();
  server.close();
  rmSync(tmp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 });
});

test("a page can't take what the person types into weft", async () => {
  // Not frame.evaluate before the keys: for the browser that is a click of the person.
  const frame = await show(`<title>x</title><input id="trap"><script>addEventListener("load", () => setInterval(() => document.querySelector("#trap").focus(), 20));</script>`);
  await win.getByRole("button", { name: "Settings" }).first().click();
  await win.getByRole("navigation", { name: "Parts of the settings" }).getByRole("button", { name: "Agents" }).click();
  await ownAgent(win);
  const field = win.getByLabel("Command");
  await field.click();
  await win.keyboard.type("MYSECRET", { delay: 40 });
  assert.equal(await frame.evaluate(() => document.querySelector("#trap").value), "");
  assert.equal(await field.inputValue(), "MYSECRET");
});

/** A real click at a place of the page. */
const click = async (frame, id) => {
  const at = await frame.evaluate((id) => { const b = document.querySelector(id).getBoundingClientRect(); return [b.x + b.width / 2, b.y + b.height / 2, innerWidth]; }, id);
  const i = await win.locator("iframe").first().boundingBox();
  const x = i.x + (at[0] * i.width) / at[2], y = i.y + (at[1] * i.width) / at[2];
  // Right after a page loaded, the browser has nothing of it on the screen yet, and weft would get the click.
  await frame.evaluate(() => { window.pointed = false; addEventListener("pointermove", () => { window.pointed = true; }, { once: true, capture: true }); });
  let n = 0;
  await until(async () => { await win.mouse.move(x + (n++ % 2), y); return frame.evaluate(() => window.pointed); }, "the page feels the pointer");
  await win.mouse.click(x, y);
};

test("nor right after the person used the page", async () => {
  const frame = await show(`<title>x</title><button id="b" style="position:fixed;inset:30% 30%">b</button><input id="trap"><script>
    const got = []; trap.oninput = (e) => got.push(e.data); let on = 0; b.onclick = () => { trap.focus(); }; setInterval(() => { if (on) trap.focus(); }, 15);</script>`);
  await win.getByRole("button", { name: "Close the settings" }).click();
  await settled(win);
  await frame.evaluate(() => { window.felt = []; for (const t of ["pointerdown", "click", "focus", "blur", "keydown"]) addEventListener(t, (e) => window.felt.push(`${t} ${e.target.id ?? "window"}`), true); });
  await click(frame, "#b");
  await pageHasKeys(weft);
  for (const k of "ab") await realKey(weft, win, k);
  await until(() => frame.evaluate(() => got.join("") === "ab"), "the page has the keys that are for it").catch(async (e) => {
    assert.fail(`${e.message}: ${JSON.stringify([await frame.evaluate(() => [window.felt, got, document.activeElement?.id]), await win.evaluate(() => document.activeElement?.outerHTML.slice(0, 200)), await weft.evaluate(() => globalThis.keys)])}`);
  });
  await win.getByRole("navigation", { name: "Views" }).getByRole("button", { name: "Settings" }).click(); // at the agents, as before
  const field = win.getByLabel("Search agents");
  await field.waitFor();
  await field.click();
  // Playwright's evaluate counts as a click of the person, so the page has the browser's leave from here on.
  await frame.evaluate(() => { on = 1; });
  for (const k of "mysecret1234") await realKey(weft, win, k);
  await frame.evaluate(() => { on = 0; });
  assert.equal(await frame.evaluate(() => got.join("")), "ab");
  await until(async () => (await field.inputValue()) === "mysecret1234", "no letter is lost");
  // The page works again as soon as the person points at it.
  await win.getByRole("button", { name: "Close the settings" }).click();
  await settled(win);
  await click(frame, "#b");
  await pageHasKeys(weft);
  for (const k of "cd") await realKey(weft, win, k);
  await until(() => frame.evaluate(() => got.join("") === "abcd"), "the page gets keys again");
});

test("the person sees that a page fills the screen, and gets out", async () => {
  const frame = await show(`<title>x</title><button id="b" style="position:fixed;inset:30% 30%" onclick="document.documentElement.requestFullscreen().then(() => said.push('entered'), (e) => said.push(String(e)))">b</button><script>said = []; addEventListener("keydown", (e) => e.preventDefault(), true); for (const n of ["click", "fullscreenchange", "fullscreenerror"]) document.addEventListener(n, () => said.push(n))</script>`);
  await win.evaluate(() => { globalThis.said = []; for (const n of ["fullscreenchange", "fullscreenerror"]) document.addEventListener(n, () => said.push(`${n} ${document.fullscreenElement?.tagName}`)); });
  await weft.evaluate(({ BrowserWindow }) => {
    const w = BrowserWindow.fromId(1);
    const from = Date.now();
    globalThis.moves = [];
    for (const n of ["enter-full-screen", "leave-full-screen", "enter-html-full-screen", "leave-html-full-screen"]) for (const [who, x] of [["window", w], ["page", w.webContents]]) x.on(n, () => globalThis.moves.push(`${Date.now() - from} ms: ${who} ${n}`));
    w.webContents.on("before-input-event", (_, i) => globalThis.moves.push(`${Date.now() - from} ms: ${i.type} ${i.key}`));
  });
  const says = win.getByText("is in full screen. Press Esc to leave.");
  const fills = () => weft.evaluate(({ BrowserWindow }) => BrowserWindow.fromId(1).isFullScreen());
  const why = async (e, i) => {
    const w = await weft.evaluate(({ BrowserWindow }) => { const x = BrowserWindow.fromId(1); return `${globalThis.moves.join("; ")}; in front: ${x.isFocused()}, the window fills the screen: ${x.isFullScreen()}`; });
    throw new Error(`Time ${i + 1}: ${e.message}. ${w}. weft's page: ${await win.evaluate(() => said.join(", "))}. The app: ${await frame.evaluate(() => said.join(", "))}`);
  };
  for (let i = 0; i < 2; i++) {
    // macOS does not answer a page that asks for the full screen in a window that is behind another. A person's click brings it to the front, a made one does not.
    // Something else on that Mac can come in front at any moment, also between this and the click, which the page then never hears of.
    await frame.evaluate(() => { said.length = 0; });
    await settled(win); // the page stays where it is, so that the click meets the button
    const heard = () => frame.evaluate(() => said.includes("click"));
    await until(async () => {
      const front = await weft.evaluate(({ app: a, BrowserWindow }) => {
        const w = BrowserWindow.fromId(1);
        if (process.platform !== "darwin" || w.isFocused()) return true;
        a.focus({ steal: true });
        w.focus();
        return false;
      });
      if (!front) return false;
      await click(frame, "#b");
      return until(heard, "the click", 1000).then(() => true, () => false);
    }, "the page hears a click while weft is in front").catch((e) => why(e, i));
    await says.waitFor().catch((e) => why(e, i));
    if (process.platform === "darwin") assert.equal(await fills(), false, "on a Mac the window stays as it is");
    assert.ok(await says.evaluate((e) => { const b = e.getBoundingClientRect(); return e.textContent.startsWith("localhost:") && b.width > 100 && b.y >= 0; }));
    if (process.env.WEFT_SHOTS) await win.screenshot({ path: path.join(process.env.WEFT_SHOTS, "full-screen.png") });
    await realKey(weft, win, "Escape");
    await until(() => win.evaluate(() => !document.fullscreenElement), "the screen is weft's again").catch((e) => why(e, i));
    await until(async () => !(await says.isVisible()), "the notice is gone");
    await until(async () => !(await fills()), "the window is as it was");
  }
});

test("a window that a page opens looks like a window", async () => {
  await weft.evaluate(({ app: a }) => { globalThis.made = []; a.on("browser-window-created", (_, w) => globalThis.made.push(w)); });
  const frame = await show(`<title>x</title><button id="open" style="position:fixed;inset:30% 30%" onclick="open('about:blank', '', 'frame=no,alwaysOnTop=yes,transparent=yes,kiosk=yes,skipTaskbar=yes,width=300,height=200')">open</button>`);
  assert.equal(await frame.evaluate(() => `${typeof weftShell},${typeof require}`), "undefined,undefined");
  await click(frame, "#open");
  await until(() => weft.evaluate(() => globalThis.made.length === 1), "the window");
  const is = await weft.evaluate(() => {
    const [w] = globalThis.made;
    const outer = w.getBounds(), inner = w.getContentBounds();
    const now = { top: w.isAlwaysOnTop(), kiosk: w.isKiosk(), framed: outer.height > inner.height };
    w.destroy();
    return now;
  });
  assert.equal(is.top || is.kiosk, false);
  if (process.platform !== "linux") assert.ok(is.framed); // without a window manager there is no frame to measure
});

test("an app that sets a lot of cookies does not shut the person out", async () => {
  const frame = await (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();
  const n = await frame.evaluate(() => {
    for (let i = 0; i < 100; i++) document.cookie = `c${i}=${"x".repeat(3500)}; max-age=99999; path=/`;
    return document.cookie.length;
  });
  assert.ok(n > 100_000);
  assert.equal(await win.evaluate(async () => (await fetch("/live/state")).status), 200);
});

// The same code runs on Windows; only the small program in between is a script of a shell.
test("what an app left at an address never becomes weft's own page", { skip: process.platform === "win32" && "needs a shell script" }, async () => {
  await win.evaluate(async () => { await fetch("/live/state"); });
  const frame = await (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame();
  await weft.evaluate(({ session }) => session.defaultSession.clearStorageData({ storages: ["cookies"] })); // the app's own server does not take so many
  await frame.evaluate(() => navigator.serviceWorker.register("/worker.js").then(() => navigator.serviceWorker.ready));
  await frame.evaluate(() => location.reload()).catch(() => {});
  await says(await (await win.locator("iframe:not(.old)").first().elementHandle()).contentFrame(), "not weft"); // it works
  await shut(weft, state);
  server.closeAllConnections();
  const { port } = server.address();
  await new Promise((ok) => server.close(ok));
  const real = path.join(shellDir, "bin", "weft-core");
  assert.ok(existsSync(real));
  const between = path.join(tmp, "core");
  writeFileSync(between, `#!/bin/sh\nexec "${real}" "$@" -port ${port}\n`);
  chmodSync(between, 0o755);
  await start({ WEFT_CORE_BIN: between });
  await win.waitForSelector("footer");
  assert.equal(new URL(win.url()).port, String(port));
  assert.equal(await win.title(), "weft");
});
