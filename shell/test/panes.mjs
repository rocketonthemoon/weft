import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import path from "node:path";
// In a narrow window, such as on a small test machine, weft starts with only the pages. These tests are about what is in the panes.

/**
 * The window of weft, deaf to the computer's own mouse. Several test files run on one screen: a window that opens or closes
 * there takes the pointer from another one, and then a name or a drag is gone. Playwright's mouse goes to the page directly.
 */
export async function windowOf(weft, state) {
  const win = await weft.firstWindow({ timeout: 30000 }).catch(async (e) => { throw new Error(`${e.message}\n${await since(weft, state)}`); });
  await weft.evaluate(({ BrowserWindow }) => { for (const w of BrowserWindow.getAllWindows()) w.setIgnoreMouseEvents(true); });
  // For half a second after it appears or moves, a question takes no click. A person sees that, and so does a test.
  await win.addLocatorHandler(win.locator('[data-settled="false"]').first(), () => {});
  // The browser never confirms a move over a page that just goes away, about once in some thousand. The pointer is there all
  // the same, and what the test looks for next says whether weft took it. Without an end, the whole file would stand still.
  const move = win.mouse.move.bind(win.mouse);
  win.mouse.move = (...to) => {
    let timer;
    return Promise.race([move(...to), new Promise((ok) => { timer = setTimeout(ok, 3000); })]).finally(() => clearTimeout(timer));
  };
  return win;
}

/** Remembers what the window asks its core, so that a test that fails can say what had no answer yet. */
export function asked(win, state) {
  const open = new Map();
  const slow = [];
  const name = (r) => `${r.method()} ${new URL(r.url()).pathname}`;
  win.on("request", (r) => { if (r.url().includes("/live/")) open.set(r, Date.now()); });
  const done = (r) => {
    const took = Date.now() - open.get(r);
    if (open.delete(r) && took > 2000) slow.push(`${name(r)} ${took} ms`);
  };
  win.on("requestfinished", done);
  win.on("requestfailed", done);
  win.on("framenavigated", (f) => { if (f === win.mainFrame()) open.clear(); });
  return () => {
    let log = "";
    try { log = readFileSync(path.join(state, "logs", "weft.log"), "utf8").slice(-2000); } catch (e) { log = e.message; }
    return `no answer yet: ${[...open].map(([r, t]) => `${name(r)} for ${Date.now() - t} ms`).join(", ")}; slow before: ${slow.join(", ")}\n${log}`;
  };
}

/** How far weft came: what its main program says now, and what it wrote down. */
async function since(weft, stateDir) {
  let timer;
  const now = await Promise.race([
    weft.evaluate(({ app, BrowserWindow }) => JSON.stringify({ ready: app.isReady(), windows: BrowserWindow.getAllWindows().map((w) => [w.webContents.getURL(), w.webContents.isLoading()]), programs: app.getAppMetrics().map((m) => m.type), after: Math.round(process.uptime() * 1000), state: process.env.WEFT_STATE_DIR })),
    new Promise((ok) => { timer = setTimeout(ok, 5000, "its main program does not answer"); }),
  ]).catch((e) => e.message);
  clearTimeout(timer);
  let log = "";
  let dir = stateDir;
  if (!dir) { try { dir = JSON.parse(now).state; } catch { dir = ""; } }
  try { log = dir ? readFileSync(path.join(dir, "logs", "weft.log"), "utf8").slice(-3000) : "no state dir"; } catch (e) { log = `no log: ${e.message}`; }
  return `Now: ${now}\n${log}`;
}

/** Opens a folder from the menu, which is there on every screen. */
export const openFolder = (weft) => weft.evaluate(({ Menu }) => {
  const items = Menu.getApplicationMenu()?.items.flatMap((m) => m.submenu?.items ?? []) ?? [];
  const item = items.find((i) => i.label === "Open Folder…");
  if (!item || !item.enabled) throw new Error(`Open Folder… menu item missing or disabled (saw: ${items.map((i) => i.label).filter(Boolean).join(", ")})`);
  item.click();
});

/** The right pane is open, as if the person had opened it the last time. */
export async function withRightPane(win) {
  await win.waitForSelector("footer"); // it is all there, and does not load any more
  await win.waitForLoadState();
  const pane = win.locator("header").getByRole("button", { name: "Right pane", exact: true });
  if (await pane.isEnabled()) {
    await win.waitForTimeout(300); // the sizes of the last time have come
    if ((await pane.getAttribute("aria-pressed")) === "false") {
      await pane.click();
      await settled(win); // it may lie over a page
    }
    return;
  }
  // No project is open. Windows gives a window that loaded again no made keys any more, so a test that makes them opens its project first.
  await win.evaluate(async () => {
    const layout = await (await fetch("/live/layout")).json();
    const r = await fetch("/live/layout", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...layout, rightShut: false, rightSet: true }) });
    if (!r.ok) throw new Error(await r.text());
  });
  await win.reload();
}

/** The terminal is open. weft shuts it by itself once, when the first page is there. */
export async function withTerminal(win) {
  await win.locator("iframe").first().waitFor();
  await win.waitForTimeout(500);
  const pane = win.getByRole("button", { name: "Bottom pane", exact: true });
  if ((await pane.getAttribute("aria-pressed")) === "false") await pane.click();
}

/**
 * Something new lies over the pages of the app, and the mouse can be used on it. Each page is drawn by a process of its own.
 * For a moment, on a slow machine longer, the browser still gives them the clicks. People are never that quick.
 */
export const settled = (win) => win.evaluate(() => new Promise((ok) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(ok, 400)))));

/** Opens the form for an agent of one's own, in the settings. */
export async function ownAgent(win) {
  const button = win.getByRole("button", { name: "Add your own by its command" });
  await button.waitFor();
  await settled(win);
  await button.click();
}

/** Chooses when weft asks before the agent uses it: "Ask always", "Ask for risky" or "Full access". */
export async function access(win, name) {
  await win.getByRole("button", { name: /^What the agent may do in weft/ }).click();
  await win.getByRole("menuitemradio", { name }).click();
  await win.getByRole("button", { name: `What the agent may do in weft: ${name}` }).waitFor();
}

/** Selects the first model when a fresh thread shows the explicit Choose model gate. */
export async function pickModel(win) {
  const picked = win.locator(".composer").getByRole("button", { name: /^Model: (?!Choose model)/ });
  if (await picked.isVisible().catch(() => false)) return;
  const start = win.locator(".composer").getByRole("button", { name: "Choose model", exact: true });
  const pick = win.locator(".composer").getByRole("button", { name: /^Model: Choose model/ });
  const which = await Promise.race([
    pick.waitFor({ state: "visible", timeout: 15000 }).then(() => "pick"),
    start.waitFor({ state: "visible", timeout: 15000 }).then(() => "start"),
  ]).catch(() => "");
  if (!which) return;
  const menu = win.getByRole("menu", { name: "Model" });
  if (which === "start") {
    // Models may arrive while clicking "Choose model", replacing it with "Model: Choose model".
    await start.click({ timeout: 2000 }).catch(() => {});
    const opened = await Promise.race([
      menu.waitFor({ state: "visible", timeout: 15000 }).then(() => "menu"),
      pick.waitFor({ state: "visible", timeout: 15000 }).then(() => "pick"),
      picked.waitFor({ state: "visible", timeout: 15000 }).then(() => "picked"),
    ]).catch(() => "");
    if (!opened || opened === "picked") return;
    // The menu opens by itself once the models are there. A second click at that moment would close it.
    if (opened === "pick") await menu.waitFor({ timeout: 2000 }).catch(() => pick.click());
  } else {
    // The same: a click just when it opens by itself would close it.
    for (let i = 0; i < 3 && !(await menu.isVisible()); i++) {
      await pick.click();
      await menu.waitFor({ timeout: 2000 }).catch(() => {});
    }
  }
  await menu.waitFor();
  await menu.locator("button").first().click();
  await picked.waitFor();
}

/** Ends weft. If it does not end, the test fails and says what weft did last, instead of waiting for ever. */
export async function shut(weft, state) {
  if (!weft) return;
  const within = (what, ms, late) => {
    let timer;
    return Promise.race([what, new Promise((ok) => { timer = setTimeout(ok, ms, late); })]).finally(() => clearTimeout(timer));
  };
  if ((await within(weft.close().then(() => "ended", (e) => `failed: ${e.message}`), 45_000, "late")) !== "late") return;
  const now = await within(weft.evaluate(({ app, BrowserWindow }) => JSON.stringify({
    windows: BrowserWindow.getAllWindows().map((w) => [w.webContents.getURL(), w.isVisible(), w.webContents.isLoading(), w.webContents.isCrashed(), w.webContents.isWaitingForResponse()]),
    programs: app.getAppMetrics().map((m) => [m.pid, m.type]),
  })).catch((e) => e.message), 5000, "its main program does not answer: a dialog of the system may be open");
  let log = "";
  try { log = readFileSync(path.join(state, "logs", "weft.log"), "utf8").slice(-3000); } catch (e) { log = e.message; }
  const pid = weft.process().pid;
  try {
    if (process.platform === "win32") execFileSync("taskkill", ["/T", "/F", "/PID", String(pid)]);
    else process.kill(pid, "SIGKILL");
  } catch { /* it is gone */ }
  throw new Error(`weft did not end.\nIt says: ${now}\n${log}`);
}

/** After a click into a page: the browser hears a moment later that the page has the keys, and until then a made key goes to weft. */
export async function pageHasKeys(weft) {
  for (const end = Date.now() + 5000; Date.now() < end; await new Promise((r) => setTimeout(r, 20)))
    if (await weft.evaluate(({ BrowserWindow }) => { const wc = BrowserWindow.fromId(1).webContents; return !!wc.focusedFrame && wc.focusedFrame !== wc.mainFrame; })) return;
  throw new Error("the click did not give the page the keys");
}

/** A key of the person. Made keys only go to weft's own page, so a real one's way into a page of the app is taken by hand. */
export async function realKey(weft, win, k) {
  await weft.evaluate(async ({ BrowserWindow }, k) => {
    const w = BrowserWindow.fromId(1); // the first that was made. The list of all windows has no fixed order
    const wc = w.webContents;
    // Made keys are lost if another window is in front.
    for (let i = 0; process.platform === "win32" && !w.isFocused(); i++) {
      if (i > 20) throw new Error("weft's window does not get the focus, so this test can't type");
      w.focus();
      await new Promise((ok) => setTimeout(ok, 50));
    }
    const keyCode = k === " " ? "Space" : k;
    let frame;
    let kept = false;
    let came = false;
    const look = (e, input) => { came = true; kept = e.defaultPrevented; (globalThis.keys ??= []).push(`${input.type} ${input.key} kept=${kept} frame=${JSON.stringify(frame?.name)}`); };
    // Windows can call a window focused and still drop its made keys. So this looks whether weft got the key at all.
    for (let i = 0; !came; i++) {
      if (i > 5) throw new Error(`weft gets no made keys: window ${w.isFocused()}, page ${wc.isFocused()}, frame ${JSON.stringify(wc.focusedFrame?.name)}`);
      if (i) {
        w.blur();
        w.focus();
        wc.focus();
        await new Promise((ok) => setTimeout(ok, 100));
      }
      frame = wc.focusedFrame;
      wc.on("before-input-event", look); // after weft's own
      wc.sendInputEvent({ type: "keyDown", keyCode });
      wc.off("before-input-event", look);
    }
    if (kept) return;
    if (k.length > 1) return wc.sendInputEvent({ type: "keyUp", keyCode });
    if (frame && frame !== wc.mainFrame) await frame.executeJavaScript(`document.execCommand("insertText", false, ${JSON.stringify(k)})`);
    else wc.sendInputEvent({ type: "char", keyCode: k });
    wc.sendInputEvent({ type: "keyUp", keyCode });
  }, k);
  await win.waitForTimeout(45);
}

/** What became of the last keys, for the message of a test that misses some. */
export const lastKeys = (weft) => weft.evaluate(({ BrowserWindow }) => {
  const all = BrowserWindow.getAllWindows().sort((a, b) => a.id - b.id); // weft's own is the first that was made
  return `the keys: ${(globalThis.keys ?? []).slice(-12).join(" | ")}; now in ${JSON.stringify(all[0].webContents.focusedFrame?.name)}; ${all[0].webContents.listenerCount("before-input-event")} listeners; windows: ${all.map((w) => `${w.webContents.getURL()} focused=${w.isFocused()} ${w.webContents.isFocused()}`).join(" | ")}`;
});

/** The list of the threads: beside the agent, or a menu where there is no room for that. */
export const LIST = ":is(.menu, .right .column)";
export async function openThreads(win) {
  if (await win.locator(".right .column").count()) return;
  await win.getByRole("button", { name: "Threads", exact: true }).first().click();
  await win.locator(`${LIST} .pick`).first().waitFor();
}
