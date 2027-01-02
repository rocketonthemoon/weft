// weft's desktop window.
import { app, BrowserWindow, dialog, ipcMain, Menu, nativeImage, Notification, powerMonitor, protocol, session, screen, shell, webFrameMain, WebContentsView } from "electron";
import { randomBytes } from "node:crypto";
import { existsSync, realpathSync } from "node:fs";
import { constants, copyFile, mkdtemp, rm, statfs, writeFile } from "node:fs/promises";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { getCliStatus, installCli, resolveLaunchFolder, uninstallCli } from "./cli-install.mjs";
import { startCore } from "./core.mjs";
import { Drafts } from "./drafts.mjs";
import { capturePage, film, isHidden, make, pictureOf, Trouble } from "./export.mjs";
import { guard, isLoopbackOrigin, mayOpen, originOf } from "./guard.mjs";
import { hands } from "./hands.mjs";
import { Log } from "./log.mjs";
import { look } from "./look.mjs";
import { readAstroHint, readPreactHint, readSvelteHint } from "./framework-hints.mjs";
import { maps, unravel } from "./made.mjs";
import { trace } from "./pick.mjs";
import { forcedPopupWindowOptions, guardPopups } from "./popups.mjs";
import { newer, page } from "./update.mjs";
import { watch } from "./watch.mjs";
import { web, WEB_PARTITION, wipeSession, within } from "./web.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.join(here, "..", "..");
const exe = process.platform === "win32" ? ".exe" : "";
const coreBin = app.isPackaged ? path.join(process.resourcesPath, `weft-core${exe}`)
  : process.env.WEFT_CORE_BIN || path.join(root, "shell", "bin", `weft-core${exe}`);
const uiDir = app.isPackaged ? path.join(process.resourcesPath, "ui") : path.join(root, "public");
// The browser keeps its things in a folder of its own, next to what weft-core keeps.
const stateDir = process.env.WEFT_STATE_DIR || path.join(app.getPath("appData"), "weft");
app.setPath("userData", path.join(stateDir, "browser"));

const log = new Log(path.join(stateDir, "logs"));
const say = (text) => { process.stderr.write(`${text}\n`); log.writeAsync("weft", text); };
log.writeAsync("weft", `${app.getVersion()} starts on ${process.platform} ${os.release()} ${process.arch}`);
process.on("uncaughtExceptionMonitor", (e) => log.write("weft", `broke: ${e?.stack ?? e}`)); // Electron shows it
process.on("unhandledRejection", (e) => say(`not handled: ${e?.stack ?? e}`));

// The system sandbox for every page, also in windows that the app opens. enableSandbox undoes --no-sandbox, which
// containers need where they run as root; there each window still asks for it itself.
if (!app.commandLine.hasSwitch("no-sandbox")) app.enableSandbox();
// A page on the canvas can't take the keyboard while the person types something into weft. See the iframe in Live.svelte.
app.commandLine.appendSwitch("enable-blink-features", "BlockingFocusWithoutUserActivation");
// Many pages of the app are there at once. One that waits for news from its server (live reload by EventSource) holds a connection for itself, and
// the browser gives a server six: with more pages than that, nothing gets through any more.
app.commandLine.appendSwitch("ignore-connections-limit", "localhost");
// An app with https on this computer has a certificate that somebody made at home. That is fine for the app on the canvas
// and for nothing else: the core only lets in apps on localhost, so what is sent never leaves the computer.
app.on("certificate-error", (e, contents, url, error, certificate, answer) => {
  const home = contents === win?.webContents && appOrigin && isLoopbackOrigin(appOrigin) && originOf(url.replace(/^wss:/, "https:")) === appOrigin;
  if (home) e.preventDefault();
  answer(Boolean(home));
});
const popupGuards = new WeakMap();
app.on("web-contents-created", (_, contents) => {
  popupGuards.set(contents, guardPopups(contents, {
    stops: (url) => contents === win?.webContents && agentHands?.stops(url),
    coreOrigin: () => core?.origin ?? "",
  }));
});

// A question of weft holds everything up until it is answered. The log says which one it was.
for (const kind of ["showMessageBox", "showMessageBoxSync", "showErrorBox"]) {
  const show = dialog[kind].bind(dialog);
  dialog[kind] = (...a) => {
    log.write("weft", `asks: ${typeof a[0] === "string" ? a[0] : a.at(-1).message}`);
    return show(...a);
  };
}

let core;
let win;
let agentHands;
let webTabs;
let appOrigin = "";
let previewPreloadId;
let captureAbort = new AbortController();

/** Registers the minimal isolated preview preload strictly for the approved loopback app origin. */
function syncPreviewPreload(origin) {
  const ses = win?.webContents?.isDestroyed() === false ? win.webContents.session : undefined;
  if (!ses || !core) return;
  if (previewPreloadId) {
    try { ses.unregisterPreloadScript(previewPreloadId); } catch { /* already gone */ }
    previewPreloadId = undefined;
  }
  if (!origin || origin === core.origin || !isLoopbackOrigin(origin)) return;
  // Use includeGlobs/excludeGlobs instead of Chrome match patterns because ports (:5173) and IPv6 ([::1]) require glob matching.
  // Also, in Electron 45, registerPreloadScript({ type: "frame" }) only runs inside subframes when
  // nodeIntegrationInSubFrames is true — which is safe ONLY because webPreferences.preload is NOT set
  // on the BrowserWindow; weft's privileged preload.cjs is registered with excludeGlobs for subframes
  // and gated to top-level core.origin via includeGlobs below.
  previewPreloadId = ses.registerPreloadScript({
    type: "frame",
    filePath: path.join(here, "preview-preload.cjs"),
    includeGlobs: [`${origin}/*`],
    excludeGlobs: [`${core.origin}/*`, core.origin],
  });
}

/** Starts the core. A new one after a crash gets the port of the one before, so that the window can stay as it is. */
async function runCore(port = 0) {
  const secret = randomBytes(32).toString("hex");
  log.hide(secret);
  const c = await startCore({
    bin: coreBin,
    args: ["-ui", uiDir, "-state", stateDir, ...(port ? ["-port", String(port)] : [])],
    secret,
    onApp: (origin) => { appOrigin = origin; syncPreviewPreload(origin); },
    onSay: (text) => { process.stderr.write(text.replaceAll(secret, "…")); log.writeAsync("core", text); },
    onExit: (code, signal) => { coreGone(code, signal).catch((e) => say(`restart: ${e?.stack ?? e}`)); },
  });
  if (core) Object.assign(core, c); // whoever has it, has the new one
  else core = c;
}

// The core stopped by itself. The window still has everything, so a new core is enough. If that stops too, weft asks:
// it could go on like this forever.
let lastStop = 0;
let quitting = false;
async function coreGone(code, signal) {
  log.write("weft", `the core stopped (code ${code}, signal ${signal})`);
  if (quitting) return;
  const often = Date.now() - lastStop < 60_000;
  lastStop = Date.now();
  if (often) {
    choose("ending"); // what is not saved is kept
    const { response } = await dialog.showMessageBox({ type: "error", message: "weft stopped again", detail: "The part of weft that works with your files stopped twice in a short time. Your files are whole, and what you did not save is kept for the next time. Help > Show the Log has the details.", buttons: ["Start again", "Show the log", "Quit"], defaultId: 0, cancelId: 2 });
    if (response === 1) shell.showItemInFolder(log.file);
    if (response === 2) return app.quit();
  }
  try {
    await runCore(Number(new URL(core.url).port));
    alive.fresh();
  } catch (e) { // something else has the port now
    say(`the core did not start again: ${e?.message ?? e}`);
    app.relaunch();
    app.quit();
  }
}

// The core and the pages on the canvas can also hang.
const alive = watch({
  ask: async () => { if (core) await fetch(`${core.url}live/alive`, { headers: { "X-Weft-Secret": core.secret }, signal: AbortSignal.timeout(20_000) }); },
  gone: async () => {
    if (quitting) return;
    say("the core does not answer");
    const { response } = await dialog.showMessageBox({ type: "warning", message: "weft does not answer", detail: "The part of weft that works with your files is stuck. You can wait, or start it again. Your files are whole and what you typed stays, but what runs in weft's terminals ends.", buttons: ["Wait", "Start it again"], defaultId: 0, cancelId: 0 });
    if (response === 1) {
      lastStop = 0;
      core.kill();
    }
    alive.fresh();
  },
});
const canvasFrames = () => {
  const main = win?.webContents.mainFrame;
  return main && !main.detached ? main.frames : [];
};
const frameGone = (f) => { try { return !f.url && !f.name && f.detached; } catch { return true; } }; // its process ended
let health = "fine";
function tellHealth(now) {
  if (now === health || !win) return;
  health = now;
  if (now !== "fine") say(`the app on the canvas: ${now}`);
  win.webContents.mainFrame.send("page", { kind: "health", name: "", now });
}
// All pages of the app share a process. This is the last one that was seen.
let appProcess = 0;
let calm = 0;
/**
 * A page that hangs and is loaded again has no address: it waits for its process, and that never gets to it.
 * On a busy computer that process gets only a part of a processor, and one measurement can miss it. Two don't.
 */
const busyForever = () => {
  if (!appProcess) return false;
  const m = app.getAppMetrics().find((x) => x.pid === appProcess);
  calm = m && m.cpu.percentCPUUsage * os.cpus().length > 40 ? 0 : calm + 1; // it is given as a part of all processors
  return !!m && calm < 2;
};
const pages = watch({
  every: 2000, most: 12_000,
  ask: async () => {
    if (!win || win.isDestroyed() || win.isMinimized() || !win.isVisible()) return;
    const list = canvasFrames();
    if (!list.length) return tellHealth("fine");
    if (list.some(frameGone)) return tellHealth("gone");
    // All pages of the app share a process, so the first one tells it for all.
    const f = appOrigin && list.find((x) => x.origin === appOrigin);
    if (f?.url) {
      appProcess = f.osProcessId;
      // One question each time: a frame that goes away meanwhile never answers.
      await Promise.race([f.executeJavaScript("1").catch((e) => { if (frameGone(f)) throw e; }), new Promise((_, no) => setTimeout(no, 1900))]);
    } else if (busyForever()) throw new Error("no answer");
    tellHealth("fine");
  },
  gone: () => tellHealth(canvasFrames().some(frameGone) ? "gone" : "stuck"),
});
/** Ends the process of the app's pages. weft's own page has another one. */
ipcMain.handle("end-pages", async (e) => {
  if (!fromWeft(e)) return;
  const main = win.webContents.mainFrame;
  const ids = new Set(canvasFrames().filter((f) => !frameGone(f)).map((f) => f.osProcessId));
  if (app.getAppMetrics().some((m) => m.pid === appProcess)) ids.add(appProcess);
  for (const id of ids) {
    if (!id || id === main.osProcessId) continue;
    try { process.kill(id, "SIGKILL"); } catch { /* it is gone already */ }
  }
  // A page that is loaded while its process ends goes away with it.
  ids.delete(main.osProcessId);
  for (let i = 0; i < 60 && app.getAppMetrics().some((m) => ids.has(m.pid)); i++) await new Promise((r) => setTimeout(r, 50));
  appProcess = 0;
  health = "fine";
  pages.fresh();
});

const forWeb = () => session.fromPartition(WEB_PARTITION); // in-memory only, apart from weft, the app on the canvas, and its sign-ins

/** Starts the first core. What keeps it from starting is often something that the person can put right. */
async function firstCore() {
  for (;;) {
    try {
      return await runCore();
    } catch (e) {
      say(`the core did not start: ${e?.message ?? e} ${e?.why ?? ""}`);
      const { response } = await dialog.showMessageBox({ type: "error", title: "weft", message: "weft can't start", detail: `${e?.why || `A part of weft did not start: ${e?.message ?? e}`}\n\nThe files of your projects are not touched. weft's own folder is ${stateDir}`, buttons: ["Try again", "Show the folder", "Quit"], defaultId: 0, cancelId: 2 });
      if (response === 1) await shell.openPath(stateDir);
      if (response === 2) return void app.exit(1);
    }
  }
}

/** Smaller than this the panes and the pages get in each other's way. A screen that is smaller itself still shows all of the window. */
const least = { width: 1100, height: 700 };
function smallest() {
  if (!win || win.isDestroyed()) return;
  const { width, height } = screen.getDisplayMatching(win.getBounds()).workArea;
  win.setMinimumSize(Math.min(least.width, width), Math.min(least.height, height));
}

ipcMain.on("is-weft-origin", (e) => {
  e.returnValue = Boolean(core?.origin && win && e.senderFrame === win.webContents.mainFrame && e.senderFrame.origin === core.origin);
});

/** What the system draws for weft's title on Windows: as high as the title is at this text size, in the colours of live.css. */
const titleBar = (zoom) => ({ color: "#131313", symbolColor: "#dadad8", height: Math.round(36 * zoom) });

async function start() {
  const coreReady = firstCore();
  const isMac = process.platform === "darwin", isWin = process.platform === "win32";
  win = new BrowserWindow({
    width: 1440, height: 900, show: false, backgroundColor: "#131313", title: "weft",
    ...(isMac ? { titleBarStyle: "hidden", trafficLightPosition: { x: 14, y: 12 } } : {}),
    // On Windows weft's own title is the bar of the window. The system lays its buttons over the right end of it.
    ...(isWin ? { titleBarStyle: "hidden", titleBarOverlay: titleBar(1) } : {}),
    webPreferences: {
      // On macOS a window needs a second to fill the screen, and a page that leaves in that time is never told that it is out.
      // So there a page fills weft's window, and the window stays as it is.
      disableHtmlFullscreenWindowResize: isMac,
      // Intentionally omit webPreferences.preload so preload.cjs never runs in subframes.
      // Instead, registerPreloadScript loads preload.cjs strictly on core.origin (top-level only)
      // and preview-preload.cjs strictly on the approved loopback app origin.
      nodeIntegrationInSubFrames: true, // required by Electron 45 for session.registerPreloadScript to execute inside app <iframe>s; Node.js itself stays off
      nodeIntegration: false, contextIsolation: true, sandbox: true, webSecurity: true, webviewTag: false,
      additionalArguments: [`--weft-version=${app.getVersion()}`],
    },
  });
  smallest();
  win.on("moved", smallest);
  win.on("restore", () => pages.fresh());
  win.on("show", () => pages.fresh());
  win.on("enter-full-screen", () => win?.webContents.mainFrame.send("page", { kind: "fullscreen", name: "", on: true }));
  win.on("leave-full-screen", () => win?.webContents.mainFrame.send("page", { kind: "fullscreen", name: "", on: false }));
  screen.on("display-metrics-changed", smallest);
  // Text that is not saved is kept for the next time, so closing asks nothing. Only if it could not be kept, weft asks.
  // The app on the canvas can't hold up weft either.
  win.webContents.on("will-prevent-unload", (e) => {
    if (!lost || ending) return e.preventDefault(); // here that means: leave anyway
    const go = dialog.showMessageBoxSync(win, { type: "warning", message: "Close without saving?", detail: "There are changes that are not saved, and weft could not keep them for the next time. They will be lost.", buttons: ["Close without saving", "Go back"], defaultId: 1, cancelId: 1 });
    if (go === 0) e.preventDefault();
  });
  // weft's own page ran out of memory or broke. The core still has the project and what runs.
  let broke = 0;
  win.webContents.on("did-start-loading", () => { rendererReady = false; });
  win.webContents.on("render-process-gone", (_, { reason }) => {
    rendererReady = false;
    if (reason === "clean-exit") return;
    say(`the window broke: ${reason}`);
    if (Date.now() - broke > 30_000) win.reload();
    else dialog.showErrorBox("weft's window broke", "It did again right after it was loaded. Close weft and open it again.");
    broke = Date.now();
  });
  let asking = false;
  win.webContents.on("unresponsive", async () => {
    if (asking || quitting) return;
    asking = true;
    say("the window does not answer");
    const { response } = await dialog.showMessageBox({ type: "warning", message: "weft's window does not answer", detail: "You can wait, or load it again. Your files are whole, and what you typed is kept.", buttons: ["Wait", "Load it again"], defaultId: 0, cancelId: 0 });
    asking = false;
    if (response === 1) win?.webContents.forcefullyCrashRenderer(); // then it is loaded again, as after a crash
  });
  win.webContents.on("console-message", (e) => {
    if (e.level === "error" && e.frame === win?.webContents.mainFrame) log.writeAsync("window", e.message);
  });
  win.once("ready-to-show", () => { log.writeAsync("weft", `the window shows after ${Math.round(performance.now())} ms`); win.show(); });
  // Windows shuts down or the person logs off. There is no time for questions.
  win.on("query-session-end", hurry);
  win.on("session-end", () => { hurry(); core?.stop(shutdownWait); });
  win.on("closed", () => { unstill(); captureAbort.abort(); win = undefined; });
  await coreReady;
  if (!core || !win || win.isDestroyed()) return;
  log.writeAsync("weft", `the core runs after ${Math.round(performance.now())} ms`);
  syncPreviewPreload(appOrigin);
  // Register weft's privileged preload strictly for core.origin (and guard top-level inside preload.cjs).
  // It is never attached via webPreferences.preload and never executes on non-core origins.
  win.webContents.session.registerPreloadScript({
    type: "frame",
    filePath: path.join(here, "preload.cjs"),
    includeGlobs: [`${core.origin}/*`, core.origin],
  });
  agentHands = hands({ win, app: () => appOrigin, tell: (m) => win?.webContents.mainFrame.send("page", m), ask: (name, what, args) => askPage(pageNamed(name), what, args) });
  const webSession = forWeb();
  await wipeSession(webSession);
  if (!core || !win || win.isDestroyed()) return;
  webTabs = web({ win, session: webSession, View: WebContentsView, tell: (m) => win?.webContents.mainFrame.send("page", m), call: () => { win?.webContents.focus(); choose("commands"); }, leave: (back) => { win?.webContents.focus(); choose(back ? "part-before" : "part-next"); } });
  const follow = followFrames();
  guard({
    win, core, app: () => appOrigin, isFile: follow.isFile, quiet: isHidden,
    ask: async (origin, what) => {
      const { response } = await dialog.showMessageBox(win, {
        type: "question", message: `Allow ${origin} to ${what}?`, detail: "This is the app on your canvas, not weft.",
        buttons: ["Allow", "Don't allow"], defaultId: 1, cancelId: 1,
      });
      return response === 0;
    },
  });
  // A page that is exported saves nothing by itself.
  win.webContents.session.on("will-download", (e, _, contents) => { if (isHidden(contents)) e.preventDefault(); });
  // An app that once ran at this address could have left a page or a worker for it. That would be weft's own page now.
  // Keep Chromium's HTTP/V8 bytecode cache intact so Vite content-hashed assets stay warm across launches.
  const { session } = win.webContents;
  await session.clearStorageData({ origin: core.origin, storages: ["serviceworkers", "cachestorage", "indexdb", "localstorage", "filesystem"] }); // not cookies: they are the apps'
  // Closing the window while it loads is not an error. weft ends then, as at any other time.
  if (!win) return;
  await win.loadURL(core.url).catch(async (e) => {
    await new Promise((ok) => setTimeout(ok, 200)); // the load fails a moment before the window is closed
    if (win && !quitting) throw e;
  });
}

/** Tells weft's page what happens in the frames of the canvas. A frame is known by the name it was made with. */
function followFrames() {
  const wc = win.webContents;
  const known = new Map(); // frame tree node -> its name, path+search, last title, and whether the person used it since it last arrived
  const titleTimers = new Map(); // frame tree node -> delayed SPA title refresh timer
  const clearTitleTimer = (id) => {
    const timer = titleTimers.get(id);
    if (timer) {
      clearTimeout(timer);
      titleTimers.delete(id);
    }
  };
  const clearAllTitleTimers = () => {
    for (const timer of titleTimers.values()) clearTimeout(timer);
    titleTimers.clear();
  };
  const pruneKnown = () => {
    const main = wc.mainFrame;
    const live = new Set(main && !main.detached ? main.frames.map((f) => f.frameTreeNodeId) : []);
    for (const id of known.keys()) {
      if (!live.has(id)) {
        known.delete(id);
        clearTitleTimer(id);
      }
    }
    for (const id of titleTimers.keys()) if (!live.has(id)) clearTitleTimer(id);
  };
  const entry = (frame) => {
    if (!frame || frame.parent !== wc.mainFrame || !appOrigin || frame.origin !== appOrigin) return undefined;
    if (!known.has(frame.frameTreeNodeId) && /^weft-\d+$/.test(frame.name)) {
      if (known.size >= 32) pruneKnown();
      known.set(frame.frameTreeNodeId, { name: frame.name, used: false, path: "", title: "" });
    }
    return known.get(frame.frameTreeNodeId);
  };
  wc.on("did-navigate", pruneKnown);
  wc.on("render-process-gone", () => { clearAllTitleTimers(); known.clear(); });
  wc.once("destroyed", clearAllTitleTimers);
  // The colour behind a page. Only a plain colour, as the page says it.
  const paperOf = (c) => (typeof c === "string" && /^rgba?\([\d., ]{5,40}\)$/.test(c) ? c : undefined);
  const tell = (m) => { if (!wc.isDestroyed() && !wc.mainFrame.detached) wc.mainFrame.send("page", m); };
  const arrived = (frame, address, title, paper) => {
    const k = entry(frame);
    const u = URL.parse(address);
    if (!k || !u || originOf(address) !== appOrigin) return;
    clearTitleTimer(frame.frameTreeNodeId);
    const path = u.pathname + u.search;
    tell({ kind: "moved", name: k.name, address, title, used: k.used, paper: paperOf(paper) });
    if (path !== k.path) k.used = false;
    k.path = path;
    k.title = title;
  };
  ipcMain.on("writing", (e, on) => { if (fromWeft(e)) agentHands.writes(on === true); });
  ipcMain.on("frame", (e, m) => {
    if (e.sender !== wc) return;
    if (m?.kind === "inner") { // in a page inside of a page
      let top = e.senderFrame;
      while (top?.parent && top.parent !== wc.mainFrame) top = top.parent;
      if (top && !agentHands.acts(top.name)) agentHands.touch(top.name);
      if (m.key !== true) agentHands.pressed();
      return;
    }
    const f = e.senderFrame;
    const k = entry(f);
    if (!k) return;
    if (m?.kind === "ready") arrived(f, f.url, String(m.title ?? "").slice(0, 300), m.paper); // the address comes from the browser
    else if (m?.kind === "press") {
      k.used = true;
      popupGuards.get(wc)?.limiter.recordGesture();
      const mine = agentHands.mine(k.name, m);
      if (!mine) agentHands.touch(k.name);
      tell({ kind: "press", name: k.name, agent: mine });
    } else if (m?.kind === "links" && Array.isArray(m.links)) {
      tell({ kind: "links", name: k.name, links: m.links.slice(0, 200).filter((l) => typeof l === "string" && l.length < 2048 && originOf(l) === appOrigin) });
    } else if (m?.kind === "alt") {
      tell({ kind: "alt", name: k.name, on: m.on === true });
    } else if (m?.kind === "chord" && ["v", "s", "h", "c"].includes(m.key)) {
      if (!agentHands.acts(k.name)) tell({ kind: "chord", name: k.name, key: m.key });
    } else if (m?.kind === "hover") {
      if (agentHands.acts(k.name)) return;
      const b = where(m.box);
      const pb = where(m.parentBox);
      tell({ kind: "hover", name: k.name, id: b ? Number(m.id) || 0 : 0, label: String(m.label ?? "").slice(0, 40), box: b, parentBox: pb, place: Array.isArray(m.place) ? m.place.slice(0, 1000).map(Number).filter(Number.isInteger) : [] });
    } else if (m?.kind === "boxes" && Array.isArray(m.boxes)) {
      tell({ kind: "boxes", name: k.name, boxes: m.boxes.slice(0, 500).map((b) => ({ id: Number(b?.id) || 0, ...where(b), round: String(b?.round ?? "").slice(0, 100) })).filter((b) => b.width !== undefined) });
    } else if (m?.kind === "pins" && Array.isArray(m.pins)) {
      tell({ kind: "pins", name: k.name, pins: m.pins.slice(0, 200).map((p) => ({ id: Number(p?.id), x: Number(p?.x), y: Number(p?.y) })).filter((p) => [p.id, p.x, p.y].every(Number.isFinite)) });
    } else if (m?.kind === "changed") tell({ kind: "changed", name: k.name, paper: paperOf(m.paper) });
    else if (m?.kind === "answer") {
      const a = asked.get(m.n);
      if (a?.frameId === f.frameTreeNodeId) a.done(plain(m.value));
    } else if (m?.kind === "wheel") {
      const n = [m.dx, m.dy, m.x, m.y].map(Number);
      if (n.every(Number.isFinite)) tell({ kind: "wheel", name: k.name, dx: n[0], dy: n[1], x: n[2], y: n[3], zoom: m.zoom === true });
    }
  });
  wc.on("did-navigate-in-page", (_, url, isMain, processId, routingId) => {
    if (isMain || wc.isDestroyed() || !wc.mainFrame || wc.mainFrame.detached) return;
    const frame = wc.mainFrame.frames.find((x) => x.processId === processId && x.routingId === routingId);
    if (!frame) return;
    arrived(frame, url, "");
    const frameId = frame.frameTreeNodeId;
    const timer = setTimeout(() => {
      titleTimers.delete(frameId);
      if (wc.isDestroyed() || frame.detached || frameGone(frame)) return;
      const k = entry(frame);
      if (!k || frame.url !== url || originOf(frame.url) !== appOrigin) return;
      try {
        frame.executeJavaScript("String(document.title ?? '').slice(0, 300)", false).then((t) => {
          if (wc.isDestroyed() || frame.detached || frameGone(frame) || frame.url !== url) return;
          const nextTitle = typeof t === "string" ? t.slice(0, 300) : "";
          if (!nextTitle || nextTitle === k.title) return;
          k.title = nextTitle;
          tell({ kind: "moved", name: k.name, address: frame.url, title: nextTitle, used: false });
        }).catch(() => {});
      } catch {
        // frame disappeared between check and execution
      }
    }, 150);
    timer.unref?.();
    titleTimers.set(frameId, timer);
  });
  // A page that leaves the app, such as a sign-in at another company, gets a window of its own. It shares the
  // app's cookies, and many such pages refuse to be shown inside another page anyway.
  const leave = (e) => {
    if (e.isMainFrame || !appOrigin || originOf(e.url) === appOrigin || !/^https?:/i.test(e.url)) return;
    if (!e.frame || e.frame.parent !== wc.mainFrame) return;
    e.preventDefault();
    if (agentHands.stops(e.url)) return;
    const pg = popupGuards.get(wc);
    if (pg && !pg.limiter.allow({ openCount: pg.openWindows.size })) return;
    openWindow(e.url, { trackIn: pg?.openWindows });
  };
  wc.on("will-frame-navigate", leave);
  wc.on("will-redirect", leave);
  return {
    // weft opened a link by itself to show the page, and it is a file: nobody asked to save it.
    isFile(frame) {
      if (frame.parent !== wc.mainFrame || !/^weft-\d+$/.test(frame.name) || known.get(frame.frameTreeNodeId)?.path) return false;
      tell({ kind: "file", name: frame.name });
      return true;
    },
  };
}

function openWindow(url, { trackIn } = {}) {
  if (!mayOpen(url) || originOf(url) === core.origin) return null;
  const w = new BrowserWindow({ width: 1000, height: 760, ...forcedPopupWindowOptions() });
  if (trackIn) {
    trackIn.add(w);
    w.once("closed", () => trackIn.delete(w));
  }
  w.loadURL(url).catch(() => {}); // the window shows what went wrong
  return w;
}

// Questions to the helper in a page of the app that wait for their answer.
const asked = new Map();
let question = 0;
let askSweep;
function sweepAsked() {
  for (const a of [...asked.values()]) {
    if (a.frame.detached || frameGone(a.frame)) a.done(null); // a page that loads again never answers
  }
  if (!asked.size && askSweep) {
    clearInterval(askSweep);
    askSweep = undefined;
  }
}
const where = (b) => {
  const n = [b?.x, b?.y, b?.width, b?.height].map(Number);
  return n.every(Number.isFinite) ? { x: n[0], y: n[1], width: n[2], height: n[3] } : undefined;
};
/** Only plain values, and not too many. */
function plain(v) {
  try {
    const text = JSON.stringify(v ?? null);
    return text === undefined || text.length > 4 << 20 ? null : JSON.parse(text);
  } catch {
    return null;
  }
}
const pageNamed = (name) => {
  if (!/^weft-\d+$/.test(name) || !win || win.isDestroyed() || win.webContents.isDestroyed()) return undefined;
  const main = win.webContents.mainFrame;
  if (!main || main.detached) return undefined;
  return main.frames.find((f) => f.name === name && f.origin === appOrigin);
};
const frameNamed = (e, name) => (fromWeft(e) ? pageNamed(name) : undefined);

ipcMain.handle("ask-page", (e, name, what, args) => askPage(frameNamed(e, name), what, args));
function askPage(frame, what, args) {
  if (!frame) return null;
  const n = ++question;
  return new Promise((ok) => {
    const done = (v) => {
      clearTimeout(late);
      asked.delete(n);
      if (!asked.size && askSweep) {
        clearInterval(askSweep);
        askSweep = undefined;
      }
      ok(v);
    };
    const late = setTimeout(done, 3000, null);
    asked.set(n, { frameId: frame.frameTreeNodeId, frame, done });
    if (!askSweep) {
      askSweep = setInterval(sweepAsked, 100);
      askSweep.unref?.();
    }
    try {
      frame.send("ask", { n, what: String(what), args });
    } catch {
      done(null);
    }
  });
}

// Bounded in-memory baseline PNG ring for page_picture diffing (zero-dependency BGRA bitmap diff).
const MAX_BASELINES = 20;
const MAX_BASELINE_BYTES = 64 * 1024 * 1024;
const MAX_DIFF_PIXELS = 6_000_000;
const baselines = new Map();
let baselinesBytes = 0;
function saveBaseline(slot, pngBuf) {
  const key = String(slot || "default").slice(0, 200);
  if (baselines.has(key)) {
    baselinesBytes -= baselines.get(key).length;
    baselines.delete(key);
  }
  baselines.set(key, pngBuf);
  baselinesBytes += pngBuf.length;
  while (baselines.size > MAX_BASELINES || (baselines.size > 1 && baselinesBytes > MAX_BASELINE_BYTES)) {
    const oldestKey = baselines.keys().next().value;
    baselinesBytes -= baselines.get(oldestKey).length;
    baselines.delete(oldestKey);
  }
  return key;
}
function diffBitmaps(beforeBuf, afterBuf) {
  let imgA = nativeImage.createFromBuffer(beforeBuf);
  let imgB = nativeImage.createFromBuffer(afterBuf);
  if (imgA.isEmpty() || imgB.isEmpty()) throw new Error("Invalid PNG data for diff.");
  const origA = imgA.getSize();
  const origB = imgB.getSize();
  const sizeMismatch = origA.width !== origB.width || origA.height !== origB.height;
  let scaleMismatch = false;
  if (sizeMismatch && origA.width > 0 && origA.height > 0 && origB.width > 0 && origB.height > 0) {
    const rw = origB.width / origA.width;
    const rh = origB.height / origA.height;
    const isNear = (v, target) => Math.abs(v - target) / target < 0.05;
    const scaleLike = rw > 1.2 || rw < 1 / 1.2 || isNear(rw, 2) || isNear(rw, 0.5) || isNear(rw, 3) || isNear(rw, 1 / 3);
    if (Math.abs(rw - rh) < 0.01 && rw > 0 && scaleLike) {
      scaleMismatch = true;
      if (rw > 1) imgB = imgB.resize({ width: origA.width, height: origA.height, quality: "best" });
      else imgA = imgA.resize({ width: origB.width, height: origB.height, quality: "best" });
    }
  }
  let szA = imgA.getSize();
  let szB = imgB.getSize();
  let W = Math.max(szA.width, szB.width);
  let H = Math.max(szA.height, szB.height);
  if (W * H > MAX_DIFF_PIXELS) {
    const f = Math.sqrt(MAX_DIFF_PIXELS / (W * H));
    imgA = imgA.resize({ width: Math.max(1, Math.round(szA.width * f)), height: Math.max(1, Math.round(szA.height * f)), quality: "good" });
    imgB = imgB.resize({ width: Math.max(1, Math.round(szB.width * f)), height: Math.max(1, Math.round(szB.height * f)), quality: "good" });
    szA = imgA.getSize();
    szB = imgB.getSize();
    W = Math.max(szA.width, szB.width);
    H = Math.max(szA.height, szB.height);
  }
  const bmA = imgA.toBitmap();
  const bmB = imgB.toBitmap();
  const out = Buffer.alloc(W * H * 4);
  const cell = W < 128 || H < 128 ? 16 : 32;
  const cols = Math.ceil(W / cell);
  const cellBounds = new Map();
  const tol = 8;
  let changed = 0;
  for (let y = 0; y < H; y++) {
    const inAY = y < szA.height;
    const inBY = y < szB.height;
    const rowA = y * szA.width * 4;
    const rowB = y * szB.width * 4;
    const rowOut = y * W * 4;
    for (let x = 0; x < W; x++) {
      const inA = inAY && x < szA.width;
      const inB = inBY && x < szB.width;
      const oi = rowOut + x * 4;
      let diff = false;
      if (inA && inB) {
        const ai = rowA + x * 4;
        const bi = rowB + x * 4;
        if (
          Math.abs(bmA[ai] - bmB[bi]) > tol ||
          Math.abs(bmA[ai + 1] - bmB[bi + 1]) > tol ||
          Math.abs(bmA[ai + 2] - bmB[bi + 2]) > tol ||
          Math.abs(bmA[ai + 3] - bmB[bi + 3]) > tol
        ) diff = true;
        if (!diff) {
          const gray = Math.round((bmB[bi] * 0.114 + bmB[bi + 1] * 0.587 + bmB[bi + 2] * 0.299) * 0.3);
          out[oi] = gray; out[oi + 1] = gray; out[oi + 2] = gray; out[oi + 3] = 255;
        } else {
          out[oi] = 255; out[oi + 1] = 0; out[oi + 2] = 255; out[oi + 3] = 255;
        }
      } else {
        diff = true;
        out[oi] = 64; out[oi + 1] = 0; out[oi + 2] = 255; out[oi + 3] = 255;
      }
      if (diff) {
        changed++;
        const ci = Math.floor(y / cell) * cols + Math.floor(x / cell);
        let b = cellBounds.get(ci);
        if (!b) cellBounds.set(ci, b = { x1: x, y1: y, x2: x + 1, y2: y + 1 });
        else {
          if (x < b.x1) b.x1 = x;
          if (y < b.y1) b.y1 = y;
          if (x + 1 > b.x2) b.x2 = x + 1;
          if (y + 1 > b.y2) b.y2 = y + 1;
        }
      }
    }
  }
  const total = W * H;
  const changedPct = changed === 0 ? 0 : Math.max(0.01, Math.round((changed / total) * 10000) / 100);
  if (changed === 0) {
    return { changedPct: 0, dirtyRects: [], sizeMismatch, scaleMismatch, baselineSize: [origA.width, origA.height], currentSize: [origB.width, origB.height] };
  }
  // O(M) union-find over occupied grid cells (8-neighborhood covers gap <= cell >= 16),
  // followed by a sorted x-sweep merge for overlapping component bounding boxes.
  const keys = [...cellBounds.keys()];
  const indexOf = new Map(keys.map((k, i) => [k, i]));
  const parent = Int32Array.from({ length: keys.length }, (_, i) => i);
  const find = (i) => {
    let r = i;
    while (parent[r] !== r) r = parent[r];
    while (parent[i] !== r) { const p = parent[i]; parent[i] = r; i = p; }
    return r;
  };
  const unite = (a, b) => {
    const ra = find(a), rb = find(b);
    if (ra !== rb) parent[rb] = ra;
  };
  const gap = 16;
  for (let i = 0; i < keys.length; i++) {
    const ci = keys[i];
    const cx = ci % cols;
    const cy = Math.floor(ci / cols);
    const a = cellBounds.get(ci);
    for (let dy = -1; dy <= 1; dy++) {
      const ny = cy + dy;
      if (ny < 0) continue;
      for (let dx = -1; dx <= 1; dx++) {
        if (dx === 0 && dy === 0) continue;
        const nx = cx + dx;
        if (nx < 0 || nx >= cols) continue;
        const ni = indexOf.get(ny * cols + nx);
        if (ni === undefined || ni <= i) continue;
        const b = cellBounds.get(keys[ni]);
        if (a.x1 <= b.x2 + gap && b.x1 <= a.x2 + gap && a.y1 <= b.y2 + gap && b.y1 <= a.y2 + gap) unite(i, ni);
      }
    }
  }
  const comps = new Map();
  for (let i = 0; i < keys.length; i++) {
    const r = find(i);
    const b = cellBounds.get(keys[i]);
    const c = comps.get(r);
    if (!c) comps.set(r, { x1: b.x1, y1: b.y1, x2: b.x2, y2: b.y2 });
    else {
      if (b.x1 < c.x1) c.x1 = b.x1;
      if (b.y1 < c.y1) c.y1 = b.y1;
      if (b.x2 > c.x2) c.x2 = b.x2;
      if (b.y2 > c.y2) c.y2 = b.y2;
    }
  }
  const rects = [...comps.values()].map((c) => ({ x: c.x1, y: c.y1, w: c.x2 - c.x1, h: c.y2 - c.y1 }));
  rects.sort((a, b) => a.x - b.x || a.y - b.y);
  const merged = [];
  for (const r of rects) {
    let hit = null;
    for (let i = merged.length - 1; i >= 0; i--) {
      const m = merged[i];
      if (m.x + m.w + gap < r.x) continue;
      if (m.x <= r.x + r.w + gap && m.y <= r.y + r.h + gap && r.y <= m.y + m.h + gap) {
        if (!hit) {
          const x = Math.min(m.x, r.x), y = Math.min(m.y, r.y);
          m.w = Math.max(m.x + m.w, r.x + r.w) - x;
          m.h = Math.max(m.y + m.h, r.y + r.h) - y;
          m.x = x; m.y = y;
          hit = m;
        } else {
          const x = Math.min(hit.x, m.x), y = Math.min(hit.y, m.y);
          hit.w = Math.max(hit.x + hit.w, m.x + m.w) - x;
          hit.h = Math.max(hit.y + hit.h, m.y + m.h) - y;
          hit.x = x; hit.y = y;
          merged.splice(i, 1);
        }
      }
    }
    if (!hit) merged.push(r);
  }
  merged.sort((a, b) => b.w * b.h - a.w * a.h);
  const png = nativeImage.createFromBitmap(out, { width: W, height: H }).toPNG().toString("base64");
  return {
    changedPct,
    dirtyRects: merged.slice(0, 8),
    sizeMismatch,
    scaleMismatch,
    baselineSize: [origA.width, origA.height],
    currentSize: [origB.width, origB.height],
    png,
  };
}

// An agent uses a page that the person sees. weft's page decides when, and says it to the person.
ipcMain.handle("hands", async (e, what, name, m) => {
  if (!fromWeft(e)) return null;
  if (what === "returned") return agentHands.returned(String(name));
  if (what === "took") return agentHands.took();
  if (what === "came") return agentHands.came(String(name));
  if (what === "rest") return agentHands.rest();
  if (what === "log") return agentHands.log(String(name), m && typeof m === "object" ? m : undefined);
  if (what === "errors") return agentHands.errors(String(name), m && typeof m === "object" ? m : {});
  if (what === "variation") return agentHands.variation(String(name), m && typeof m === "object" ? m : {});
  if (what === "diff-picture") {
    try {
      const action = m?.action;
      const slot = String(m?.slot || name || "default").slice(0, 200);
      const currBuf = typeof m?.png === "string" && m.png ? Buffer.from(m.png, "base64") : null;
      if (!currBuf || !currBuf.length) return { no: "Missing PNG data." };
      if (action === "save") {
        const img = nativeImage.createFromBuffer(currBuf);
        if (img.isEmpty()) return { no: "Invalid PNG data." };
        const sz = img.getSize();
        const savedSlot = saveBaseline(slot, currBuf);
        return { is: { slot: savedSlot, saved: true, size: [sz.width, sz.height], slots: baselines.size } };
      }
      if (action === "compare") {
        let baseBuf;
        if (typeof m?.comparePng === "string" && m.comparePng) {
          baseBuf = Buffer.from(m.comparePng, "base64");
        } else {
          baseBuf = baselines.get(slot);
          if (!baseBuf) return { no: `No baseline saved for "${slot}". Save one with baseline:"save".` };
          baselines.delete(slot);
          baselines.set(slot, baseBuf);
        }
        return { is: { slot, ...diffBitmaps(baseBuf, currBuf) } };
      }
      return { no: `Unknown diff-picture action: ${String(action)}` };
    } catch (err) {
      return { no: String(err?.message ?? err).slice(0, 300) };
    }
  }
  const frame = frameNamed(e, name);
  if (!frame) return { no: "That page does not answer." };
  if (what === "act") return agentHands.act(name, m ?? {});
  if (what === "motion") return agentHands.motion(name, m ?? {});
  if (what !== "run") return null;
  // The code runs among the page's own scripts, like in a browser's console.
  const serializeResult = (value) => {
    const MAX_DEPTH = 16;
    const MAX_NODES = 10_000;
    let nodes = 0;
    const safeStr = (v) => {
      try { return String(v); } catch { return "[Unstringifiable]"; }
    };
    const describeNode = (el) => {
      try {
        if (!el || el.nodeType !== 1) return el?.nodeName ? `[${safeStr(el.nodeName)}]` : "[Node]";
        const id = el.id ? `#${safeStr(el.id)}` : "";
        const cls = typeof el.className === "string" ? el.className.trim().split(/\s+/).filter(Boolean).slice(0, 3).map((c) => `.${c}`).join("") : "";
        return `<${safeStr(el.localName || el.nodeName).toLowerCase()}${id}${cls}>`;
      } catch {
        return "[Node]";
      }
    };
    const encode = (v, stack, depth) => {
      if (++nodes > MAX_NODES) return "[Truncated]";
      if (v === null || typeof v === "boolean" || typeof v === "number" || typeof v === "string") return v;
      if (typeof v === "bigint") return `${safeStr(v)}n`;
      if (typeof v === "symbol") return safeStr(v);
      if (typeof v === "function") {
        let name = "anonymous";
        try { name = safeStr(v.name || "anonymous"); } catch { /* ignore */ }
        return `[Function: ${name}]`;
      }
      if (v === undefined) return undefined;
      if (depth >= MAX_DEPTH) return "[Max depth]";
      try {
        if (typeof Node !== "undefined" && v instanceof Node) return describeNode(v);
        if (v instanceof Date) return Number.isNaN(v.getTime()) ? "Invalid Date" : v.toISOString();
        if (v instanceof RegExp) return safeStr(v);
        if (v instanceof Error) return { name: safeStr(v.name), message: safeStr(v.message), ...(v.stack ? { stack: safeStr(v.stack) } : {}) };
      } catch {
        return "[Unreadable]";
      }
      if (stack.has(v)) return "[Circular]";
      stack.add(v);
      try {
        if (v instanceof Map) {
          const entries = [];
          for (const [k, val] of v.entries()) {
            if (nodes >= MAX_NODES) break;
            entries.push([encode(k, stack, depth + 1), encode(val, stack, depth + 1)]);
          }
          return { $type: "Map", entries };
        }
        if (v instanceof Set) {
          const values = [];
          for (const val of v.values()) {
            if (nodes >= MAX_NODES) break;
            values.push(encode(val, stack, depth + 1));
          }
          return { $type: "Set", values };
        }
        if (Array.isArray(v)) {
          const arr = [];
          for (let i = 0; i < v.length; i++) {
            if (nodes >= MAX_NODES) { arr.push("[Truncated]"); break; }
            try { arr.push(encode(v[i], stack, depth + 1)); } catch { arr.push("[Unreadable]"); }
          }
          return arr;
        }
        try {
          if (typeof v.toJSON === "function") {
            const j = v.toJSON();
            return j === v ? {} : encode(j, stack, depth + 1);
          }
        } catch {
          return "[Unreadable]";
        }
        const obj = {};
        let keys;
        try {
          keys = Object.keys(v);
        } catch {
          return "[Unreadable]";
        }
        for (const k of keys) {
          if (nodes >= MAX_NODES) { obj.__truncated = true; break; }
          try {
            obj[k] = encode(v[k], stack, depth + 1);
          } catch {
            obj[k] = "[Unreadable]";
          }
        }
        return obj;
      } catch {
        return "[Unreadable]";
      } finally {
        stack.delete(v);
      }
    };
    if (value === undefined) return "undefined";
    try {
      const out = JSON.stringify(encode(value, new WeakSet(), 0));
      if (out === undefined) return "undefined";
      return out.length > 100_000 ? `${out.slice(0, 100_000)}… (${out.length} characters in all)` : out;
    } catch {
      return safeStr(value).slice(0, 100_000);
    }
  };
  const code = String(m?.code ?? "");
  let runTimer;
  const late = new Promise((ok) => { runTimer = setTimeout(ok, 15_000, { no: "The code did not end within 15 seconds." }); runTimer.unref?.(); });
  // Prefer AsyncFunction so syntax errors return cleanly without leaking to console; fall back on strict CSP EvalError.
  const runPrimary = `(() => {
    const __weftSerialize = ${serializeResult};
    const __weftErr = (e) => { try { return String(e?.stack ?? e).slice(0, 2000); } catch { return "[Thrown value]"; } };
    const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
    let fn;
    try {
      fn = new AsyncFunction(${JSON.stringify(code)});
    } catch (e) {
      if (e instanceof EvalError) return { __csp: true };
      return { no: __weftErr(e) };
    }
    return Promise.resolve().then(() => fn()).then(
      (v) => { try { return { is: __weftSerialize(v) }; } catch (e) { return { no: __weftErr(e) }; } },
      (e) => ({ no: __weftErr(e) })
    );
  })()`;
  const runFallback = `(() => {
    const __weftSerialize = ${serializeResult};
    const __weftErr = (e) => { try { return String(e?.stack ?? e).slice(0, 2000); } catch { return "[Thrown value]"; } };
    return Promise.resolve().then(async () => {
${code}
    }).then(
      (v) => { try { return { is: __weftSerialize(v) }; } catch (e) { return { no: __weftErr(e) }; } },
      (e) => ({ no: __weftErr(e) })
    );
  })()`;
  // The page can go away in the middle, and then the code never ends.
  const node = frame.frameTreeNodeId;
  let gone;
  const left = new Promise((ok) => {
    gone = (_, _url, _code, _status, _main, process, routing) => {
      if (webFrameMain.fromId(process, routing)?.frameTreeNodeId === node) ok({ no: "The page loaded again or went away, which ended the code." });
    };
    win.webContents.on("did-frame-navigate", gone);
  });
  try {
    let result = await Promise.race([frame.executeJavaScript(runPrimary).catch((err) => ({ no: String(err?.message ?? err).slice(0, 2000) })), left, late]);
    if (result?.__csp) {
      result = await Promise.race([frame.executeJavaScript(runFallback).catch((err) => ({ no: String(err?.message ?? err).slice(0, 2000) })), left, late]);
    }
    return plain(result);
  } finally {
    clearTimeout(runTimer);
    if (win && !win.isDestroyed()) win.webContents.off("did-frame-navigate", gone);
  }
});

// What the app's frameworks and markup tell of some elements. It runs among the page's own scripts, so nothing in the answer is trusted.
ipcMain.handle("trace", async (e, name, places, words) => {
  const frame = frameNamed(e, name);
  // Words that are only tried: the code is found by the ones that the page had.
  const had = Array.isArray(words) ? words.slice(0, 500).filter((w) => Array.isArray(w?.place) && w.place.every(Number.isInteger)).map((w) => ({ place: w.place, text: String(w.text) })) : [];
  if (!frame || !Array.isArray(places) || !places.every((p) => Array.isArray(p) && p.every(Number.isInteger))) return null;
  let traceTimer;
  const late = new Promise((ok) => { traceTimer = setTimeout(ok, 4000, null); traceTimer.unref?.(); });
  try {
    const capped = places.slice(0, 600);
    const astro = await Promise.race([askPage(frame, "astroSources", [capped]).catch(() => []), late]);
    const hints = `{ readAstroHint: ${readAstroHint}, readPreactHint: ${readPreactHint}, readSvelteHint: ${readSvelteHint} }`;
    const got = plain(await Promise.race([frame.executeJavaScript(`(${trace})(${JSON.stringify(capped)}, ${JSON.stringify(had)}, ${JSON.stringify(Array.isArray(astro) ? astro : [])}, ${hints})`).catch(() => null), late]));
    if (!Array.isArray(got?.nodes)) return got;
    const codes = await unravel(got.nodes, Array.isArray(got.scripts) ? got.scripts : [], (scripts) => Promise.race([frame.executeJavaScript(`(${maps})(${JSON.stringify(scripts)})`).catch(() => null), late]));
    return { nodes: got.nodes, ask: got.ask, codes };
  } finally {
    clearTimeout(traceTimer);
  }
});

const fromWeft = (e) => Boolean(core?.origin && win && e.senderFrame === win.webContents.mainFrame && e.senderFrame.origin === core.origin);
const box = (r) => {
  const n = [r?.x, r?.y, r?.width, r?.height].map((v) => Math.round(Number(v)));
  return n.every(Number.isFinite) && n[2] > 0 && n[3] > 0 ? { x: n[0], y: n[1], width: n[2], height: n[3] } : null;
};

// Something needs the person while they do something else.
function toFront() {
  if (!win) return;
  if (win.isMinimized()) win.restore();
  win.show();
  app.focus({ steal: true });
  win.focus();
}
const told = new Set(); // a notification that nobody holds loses its click
ipcMain.handle("notify", (e, m) => {
  if (!fromWeft(e) || win.isFocused() || !Notification.isSupported()) return;
  const n = new Notification({ title: String(m?.title ?? "").slice(0, 100), body: String(m?.body ?? "").slice(0, 200) });
  told.add(n);
  n.on("close", () => told.delete(n));
  n.on("click", () => {
    told.delete(n);
    if (!win) return;
    toFront();
    win.webContents.mainFrame.send("called", String(m?.thread ?? ""));
  });
  n.show();
  win.flashFrame(true);
  win.once("focus", () => win?.flashFrame(false));
});

// In a session of its own, which is only kept in memory: the request carries nothing of the person or of their app.
ipcMain.handle("newer", (e) => (fromWeft(e) && app.isPackaged ? newer(app.getVersion(), (...a) => session.fromPartition("updates").fetch(...a)) : ""));
ipcMain.handle("get-newer", (e) => { if (fromWeft(e)) return shell.openExternal(page); });

// A page of the app outside the canvas, for one that does not work inside another page.
ipcMain.handle("open-page", (e, address) => {
  if (fromWeft(e) && typeof address === "string" && appOrigin && originOf(address) === appOrigin) openWindow(address);
});
ipcMain.handle("clear-cache", async (e) => {
  if (fromWeft(e) && win && !win.isDestroyed()) await win.webContents.session.clearCache();
});

// The tabs with pages of the web that agents open.
ipcMain.handle("web", async (e, what, id, m) => {
  if (!fromWeft(e)) return null;
  if (what === "end") return webTabs.end();
  if (what === "forget") return webTabs.forget();
  if (!webTabs.good(id)) return null;
  if (what === "open") return webTabs.open(id, String(m));
  if (what === "read") return webTabs.read(id, m === true);
  if (what === "show") { const r = box(m); return webTabs.show(id, r && real(r)); }
  if (what === "picture") return webTabs.picture(id);
  if (what === "soon") return webTabs.soon(m);
  if (what === "rest") return webTabs.rest(id);
  if (what === "sound") return webTabs.sound(id, m === true);
  if (what === "close") return webTabs.close(id);
  if (["back", "forward", "again", "go"].includes(what)) return webTabs.go(id, what, String(m ?? ""));
  return null;
});

// The person was in the browser, to sign in: weft comes back to the front.
ipcMain.handle("front", (e) => { if (fromWeft(e)) toFront(); });
// Opens a page of the web in the person's browser.
ipcMain.handle("open-web", (e, address) => {
  if (fromWeft(e) && typeof address === "string" && /^https?:$/.test(URL.parse(address)?.protocol)) return shell.openExternal(address);
});

// For a sharp picture weft shows a part of a page larger for a moment. The person is not to see that: until it is over, a
// picture of the window as it was lies on top. `capture` takes what is below it.
// What is clicked on it meanwhile is done when it is gone.
let still;
let stillTimer;
let clicked = [];
let stillOver = () => {};
function unstill() {
  clearTimeout(stillTimer);
  stillOver();
  const [was, clicks] = [still, clicked];
  [still, clicked] = [undefined, []];
  if (!was) return;
  const there = win && !win.isDestroyed();
  const focus = there && was.webContents?.isFocused();
  if (there) win.contentView.removeChildView(was);
  was.webContents?.close(); // gone already if the window was closed
  if (focus) win.webContents.focus();
  if (there) for (const c of clicks) win.webContents.sendInputEvent(c);
}
ipcMain.handle("still", async (e, on) => {
  if (!fromWeft(e)) return;
  unstill();
  if (on !== true) return;
  // Whatever happens, the window comes back, and who asked goes on: a view that is closed meanwhile never answers.
  const over = new Promise((ok) => { stillOver = ok; });
  stillTimer = setTimeout(unstill, 3000);
  await Promise.race([over, cover()]);
});
async function cover() {
  const mine = (still = new WebContentsView({ webPreferences: { session: session.fromPartition("still"), nodeIntegration: false, contextIsolation: true, sandbox: true } }));
  const { width, height } = win.getContentBounds();
  mine.setBackgroundColor("#00000000"); // nothing of it shows before the picture is there
  mine.webContents.on("before-mouse-event", (ev, m) => {
    if (still !== mine || (m.type !== "mouseDown" && m.type !== "mouseUp")) return;
    ev.preventDefault();
    clicked.push({ type: m.type, x: m.x, y: m.y, button: m.button, clickCount: m.clickCount, modifiers: m.modifiers });
  });
  mine.setBounds({ x: 0, y: 0, width, height });
  const [image] = await Promise.all([win.webContents.capturePage(), mine.webContents.loadURL("about:blank")]);
  if (still !== mine || image.isEmpty() || !win || win.isDestroyed() || mine.webContents.isDestroyed()) {
    if (still === mine) unstill();
    return;
  }
  win.contentView.addChildView(mine);
  await mine.webContents.executeJavaScript(`(async () => {
    document.body.style.cssText = "margin:0;overflow:hidden";
    const i = new Image();
    i.src = ${JSON.stringify(image.toDataURL())};
    await i.decode();
    i.style.cssText = "display:block;width:100vw;height:100vh";
    document.body.append(i);
  })()`);
  // It answers when the cover is drawn. Keep the readback barrier so the compositor commits the cover before the underlying page scales.
  if (still === mine && !mine.webContents.isDestroyed()) await mine.webContents.capturePage();
  if (still === mine && !mine.webContents.isDestroyed()) await mine.webContents.executeJavaScript("new Promise((ok) => { let n = 6; const f = () => (n-- ? requestAnimationFrame(f) : ok()); f(); })");
}

/** Where a place of weft's page is in the window, when its text is larger or smaller than usual. */
const real = (r) => { const z = win.webContents.getZoomFactor(); const [x, y] = [Math.round(r.x * z), Math.round(r.y * z)]; return { x, y, width: Math.round((r.x + r.width) * z) - x, height: Math.round((r.y + r.height) * z) - y }; };
ipcMain.handle("text-size", (e, percent) => {
  if (!fromWeft(e) || !Number.isFinite(percent)) return;
  const zoom = Math.min(200, Math.max(80, percent)) / 100;
  win.webContents.setZoomFactor(zoom);
  if (process.platform === "win32") win.setTitleBarOverlay(titleBar(zoom));
});
// The menu in weft's own title on Windows. Its keys work as before, as it is still the menu of the app.
const menus = () => Menu.getApplicationMenu()?.items.filter((m) => m.visible && m.submenu) ?? [];
ipcMain.handle("menus", (e) => (fromWeft(e) && process.platform === "win32" ? menus().map((m) => m.label.replaceAll("&", "")) : []));
ipcMain.handle("open-menu", (e, at, x, y) => {
  const menu = fromWeft(e) && Number.isInteger(at) && Number.isFinite(x) && Number.isFinite(y) && menus()[at]?.submenu;
  if (!menu) return;
  const zoom = win.webContents.getZoomFactor();
  return new Promise((callback) => menu.popup({ window: win, x: Math.round(x * zoom), y: Math.round(y * zoom), callback }));
});

/** A picture of the window. The system can fail to give one and never say so: then weft asks once more, and does not wait for ever. */
async function seen(...r) {
  for (const ms of [2000, 3000]) {
    const image = win && !win.isDestroyed() ? await within(ms, win.webContents.capturePage(...r)) : null;
    if (image) return image;
  }
  return null;
}
// A picture of a part of the window.
ipcMain.handle("capture", async (e, rect) => {
  const r = box(rect);
  if (!fromWeft(e) || !r || !win || win.isDestroyed() || win.isMinimized() || !win.isVisible()) return null;
  let image = await seen(real(r));
  if (!image) return null;
  if (image.getSize().width > 1600) image = image.resize({ width: 1600, quality: "best" });
  return image.isEmpty() ? null : image.toPNG().toString("base64");
});

// A picture of the entire weft desktop window (used by remote access).
ipcMain.handle("capture-window", async (e) => {
  if (!fromWeft(e) || !win || win.isDestroyed() || win.isMinimized() || !win.isVisible()) return null;
  let image = await seen();
  if (!image) return null;
  if (image.getSize().width > 1600) image = image.resize({ width: 1600, quality: "best" });
  return image.isEmpty() ? null : image.toPNG().toString("base64");
});

const captureScale = (v) => (Number.isFinite(Number(v)) && Number(v) >= 2 ? 2 : 1);
async function handleCapturePage(opts, fallbackUrl) {
  const raw = opts && typeof opts === "object" ? opts : {};
  const url = typeof raw.url === "string" && raw.url ? raw.url : fallbackUrl;
  if (!url || !appOrigin || originOf(url) !== appOrigin) return { no: "That is not a page of the app that runs in weft." };
  const vp = raw.viewport && typeof raw.viewport === "object" ? raw.viewport : undefined;
  const viewport = vp && Number.isFinite(Number(vp.width)) && Number.isFinite(Number(vp.height))
    ? { width: Math.round(between(vp.width, 200, 4000, 1280)), height: Math.round(between(vp.height, 200, 4000, 800)) }
    : undefined;
  const rawRect = box(raw.rect);
  const rect = rawRect ? { x: Math.max(0, rawRect.x), y: Math.max(0, rawRect.y), width: rawRect.width, height: rawRect.height } : undefined;
  const selector = typeof raw.selector === "string" && raw.selector.trim() ? raw.selector.trim().slice(0, 1000) : undefined;
  const scale = captureScale(raw.scale);
  try {
    const png = await capturePage({ url, viewport, fullPage: raw.fullPage === true, selector, rect, scale, origin: appOrigin, signal: captureAbort.signal });
    return { is: png.toString("base64") };
  } catch (err) {
    if (err instanceof Trouble) return { no: err.message };
    say(`capture-page: ${err?.stack ?? err}`);
    return { no: `No picture could be taken: ${String(err?.message ?? err).split("\n")[0].slice(0, 300)}` };
  }
}
ipcMain.handle("capture-page", async (e, opts) => {
  if (!fromWeft(e)) return { no: "Not allowed." };
  const fallbackUrl = typeof opts?.name === "string" ? pageNamed(opts.name)?.url : undefined;
  return handleCapturePage(opts, fallbackUrl);
});

// What the app has at a place of one of its pages. The answer comes from the app and is only shown as text.
ipcMain.handle("describe", async (e, name, rect) => {
  const r = box(rect);
  const frame = frameNamed(e, name);
  if (!frame || !r) return null;
  let descTimer;
  const late = new Promise((ok) => { descTimer = setTimeout(ok, 2000, null); descTimer.unref?.(); });
  try {
    const got = await Promise.race([frame.executeJavaScript(`(${look})(${JSON.stringify(r)})`).catch(() => null), late]);
    const text = (v, n) => (typeof v === "string" ? v.slice(0, n) : "");
    return got && typeof got === "object" ? { element: text(got.element, 1500), component: text(got.component, 100), file: text(got.file, 500), place: Array.isArray(got.place) && got.place.length < 500 && got.place.every(Number.isInteger) ? got.place : [] } : null;
  } finally {
    clearTimeout(descTimer);
  }
});

// Files made of the app's pages. One at a time; the person says where each goes.
let exporting;
let exported = "";
const kinds = { png: ["Picture", "png"], pdf: ["PDF", "pdf"], video: ["Film", "webm"], canvas: ["Picture", "png"] };
const between = (v, a, b, or) => (Number.isFinite(Number(v)) ? Math.min(b, Math.max(a, Number(v))) : or);
ipcMain.handle("export", async (e, job) => {
  if (!fromWeft(e) || exporting) return { problem: "weft is still busy with another export." };
  const pages = (Array.isArray(job?.pages) ? job.pages : []).slice(0, 200).map((p) => (typeof p?.html === "string" ? { html: p.html, path: String(p.path) } : { address: String(p?.address), path: String(p?.path) })).filter((p) => p.html || originOf(p.address) === appOrigin);
  const el = job?.element;
  const clean = {
    kind: String(job?.kind), pages, whole: job?.whole === true, scale: between(job?.scale, 1, 3, 1), width: Math.round(between(job?.width, 200, 4000, 1200)), height: Math.round(between(job?.height, 200, 4000, 800)),
    seconds: between(job?.seconds, 1, 60, 5), fps: Math.round(between(job?.fps, 10, 60, 30)),
    element: el && Array.isArray(el.place) && el.place.every(Number.isInteger) ? { place: el.place, tag: String(el.tag) } : undefined,
  };
  const { kind } = clean;
  if (!pages.length || !kinds[kind] || (kind === "video" && pages.some((p) => p.html))) return { problem: "There is nothing to export." };
  exporting = new AbortController();
  const { signal } = exporting;
  let temp;
  try {
    const name = String(job.name ?? "").replace(/[^\p{L}\p{N} ._-]+/gu, "-").replace(/^[. ]+/, "").slice(0, 80) || "page";
    const many = kind === "png" && pages.length > 1;
    const [label, ext] = kinds[kind];
    const r = many ? await dialog.showOpenDialog(win, { title: "Choose a folder for the pictures", buttonLabel: "Save here", properties: ["openDirectory", "createDirectory"] })
      : await dialog.showSaveDialog(win, { defaultPath: path.join(exported ? path.dirname(exported) : app.getPath("downloads"), `${name}.${ext}`), filters: [{ name: label, extensions: [ext] }] });
    const to = many ? r.filePaths?.[0] : r.filePath;
    if (r.canceled || !to) return { stopped: true };
    if (kind === "canvas") {
      // The window has just taken this picture itself.
      const data = Buffer.from(String(job.data), "base64");
      if (!data.subarray(0, 8).equals(Buffer.from("\x89PNG\r\n\x1a\n", "latin1"))) return { problem: "There is no picture to save." };
      await writeFile(to, data);
      return { saved: (exported = to), count: 1 };
    }
    for (const dir of [os.tmpdir(), many ? to : path.dirname(to)]) {
      const s = await statfs(dir).catch(() => undefined); // if that can't be told, writing tells
      if (s && s.bavail * s.bsize < 200 * 2 ** 20) return { problem: `There is too little room on the disk of ${dir} for an export. Make some room and try again.` };
    }
    // Nothing is written to the chosen place before all of it is ready.
    temp = await mkdtemp(path.join(os.tmpdir(), "weft-export-"));
    const files = [];
    let told = 0;
    await make(clean, {
      origin: appOrigin, core, signal,
      tell: (done, total) => {
        if (Date.now() - told < 100 && done < total) return;
        told = Date.now();
        if (win && !win.isDestroyed()) win.webContents.mainFrame.send("page", { kind: "export", done, total });
      },
      save: async (as, data) => {
        const file = path.join(temp, String(files.length));
        files.push({ file, as });
        await writeFile(file, data);
      },
    });
    signal.throwIfAborted();
    if (!many) await copyFile(files[0].file, to);
    else {
      for (const f of files) {
        for (let i = 1; ; i++) {
          try {
            await copyFile(f.file, (exported = path.join(to, `${f.as}${i > 1 ? ` ${i}` : ""}.png`)), constants.COPYFILE_EXCL); // never over a file that is there
            break;
          } catch (err) {
            if (err.code !== "EEXIST" || i > 999) throw err;
          }
        }
      }
    }
    if (!many) exported = to;
    return { saved: exported, count: files.length };
  } catch (err) {
    if (signal.aborted) return { stopped: true };
    if (!(err instanceof Trouble)) say(`export: ${err?.stack ?? err}`);
    return { problem: err instanceof Trouble ? err.message : `The export did not work: ${String(err?.message ?? err).split("\n")[0].slice(0, 300)}` };
  } finally {
    exporting = undefined;
    if (temp) await rm(temp, { recursive: true, force: true }).catch(() => {});
  }
});
ipcMain.handle("draw", async (e, html, name, scale) => (fromWeft(e) ? (await pictureOf(String(html), String(name), captureScale(scale))).toString("base64") : null));
ipcMain.handle("stop-export", (e) => { if (fromWeft(e)) exporting?.abort(); });
ipcMain.handle("show-export", (e) => { if (fromWeft(e) && exported) shell.showItemInFolder(exported); });
ipcMain.handle("reveal-path", (e, rootDir, rel) => {
  if (!fromWeft(e) || typeof rootDir !== "string" || typeof rel !== "string" || !rootDir || !rel) return false;
  if (path.isAbsolute(rel) || rootDir.includes("\0") || rel.includes("\0")) return false;
  try {
    const realRoot = realpathSync(rootDir);
    const candidate = path.resolve(realRoot, rel);
    const realTarget = realpathSync(candidate);
    const relative = path.relative(realRoot, realTarget);
    const inside = relative === "" || (relative !== ".." && !relative.startsWith(`..${path.sep}`) && !path.isAbsolute(relative));
    if (!inside || !existsSync(realTarget)) return false;
    shell.showItemInFolder(realTarget);
    return true;
  } catch {
    return false;
  }
});

// Text that is not saved.
const drafts = new Drafts(path.join(stateDir, "drafts"));
let lost = false; // what is not saved now could not be kept
const good = (e, folder, text) => fromWeft(e) && typeof folder === "string" && folder && typeof text === "string";
ipcMain.handle("keep-draft", async (e, folder, text) => { if (good(e, folder, text)) await drafts.keep(folder, text); });
ipcMain.on("keep-draft-now", (e, folder, text) => {
  try {
    if (!good(e, folder, text ?? "")) throw new Error("not from weft");
    if (text !== null) drafts.keepNow(folder, text);
    lost = false;
  } catch (err) {
    say(`draft: ${err}`);
    lost = true;
  }
  e.returnValue = !lost;
});
ipcMain.handle("read-draft", (e, folder) => (fromWeft(e) && typeof folder === "string" ? drafts.read(folder) : null));

// The computer shuts down, restarts, or the person logs off: weft asks nothing and stops soon.
const shutdownWait = 4000;
let ending = false;
function hurry() {
  ending = true;
  choose("ending"); // the window keeps what was typed last
  setTimeout(() => { ending = false; }, 60_000); // another program can stop a shutdown
}

let pendingFolder = resolveLaunchFolder(process.argv, { cwd: process.cwd(), appPath: app.isPackaged ? "" : app.getAppPath() });
let rendererReady = false;
ipcMain.handle("take-launch-folder", (e) => {
  if (!fromWeft(e)) return "";
  rendererReady = true;
  const folder = pendingFolder;
  pendingFolder = "";
  return folder;
});
ipcMain.handle("cli-status", (e) => (fromWeft(e) ? getCliStatus() : null));
ipcMain.handle("install-cli", (e) => (fromWeft(e) ? installCli() : null));
ipcMain.handle("uninstall-cli", (e) => (fromWeft(e) ? uninstallCli() : null));

async function installCliFromMenu() {
  try {
    const res = await installCli();
    await dialog.showMessageBox(win, { type: "info", message: "Installed 'weft' command", detail: res.message, buttons: ["OK"] });
  } catch (err) {
    dialog.showErrorBox("Could not install 'weft' command", String(err?.message ?? err));
  }
}

ipcMain.handle("choose-folder", async (e) => {
  if (!fromWeft(e)) return null;
  const r = await dialog.showOpenDialog(win, { title: "Choose the folder of the project", properties: ["openDirectory", "createDirectory"] });
  return r.canceled ? null : r.filePaths[0];
});

const choose = (what) => win?.webContents.mainFrame.send("menu", what);
if (!app.requestSingleInstanceLock()) app.quit();
else {
  Menu.setApplicationMenu(Menu.buildFromTemplate([
    ...(process.platform === "darwin" ? [{ role: "appMenu" }] : []),
    { label: "File", submenu: [
      { label: "Open Folder…", accelerator: "CommandOrControl+O", click: () => choose("open") },
      { label: "Go to File…", accelerator: "CommandOrControl+P", click: () => choose("goto") },
      { label: "Close Project", click: () => choose("home") }, { type: "separator" },
      { label: "Settings…", accelerator: "CommandOrControl+,", click: () => choose("settings") }, { type: "separator" },
      { label: "Save", accelerator: "CommandOrControl+S", click: () => choose("save") },
      { label: "Save All", accelerator: "CommandOrControl+Shift+S", click: () => choose("save-all") },
      { label: "Close File", accelerator: "CommandOrControl+W", click: () => choose("close-file") }] },
    { role: "editMenu" },
    { label: "View", submenu: [
      { label: "Comment on a Page", accelerator: "CommandOrControl+Shift+M", click: () => win?.webContents.mainFrame.send("comment") },
      { label: "All Commands…", accelerator: "CommandOrControl+Shift+P", click: () => { win?.webContents.focus(); choose("commands"); } },
      { label: "Search in Files and Pages", accelerator: "CommandOrControl+Shift+F", click: () => win?.webContents.mainFrame.send("search") },
      { label: "Export…", accelerator: "CommandOrControl+Shift+E", click: () => win?.webContents.mainFrame.send("export") }, { type: "separator" },
      // The keys only show here: as real menu keys they would take the "!" and "@" from every text field.
      ...[["Zoom to 100%", "zoom"], ["This Page", "page", "Shift+2"], ["All Pages", "pages", "Shift+1"]].map(([label, what, keys]) => ({ label, click: () => choose(what), ...(keys && process.platform !== "darwin" ? { accelerator: keys, registerAccelerator: false } : {}) })), { type: "separator" },
      { label: "Next Part of the Window", accelerator: "F6", click: () => { win?.webContents.focus(); choose("part-next"); } },
      { label: "Part Before It", accelerator: "Shift+F6", click: () => { win?.webContents.focus(); choose("part-before"); } }, { type: "separator" },
      { label: "Larger Text", accelerator: "CommandOrControl+=", click: () => choose("larger") },
      { label: "Larger Text", accelerator: "CommandOrControl+Plus", visible: false, acceleratorWorksWhenHidden: true, click: () => choose("larger") },
      { label: "Smaller Text", accelerator: "CommandOrControl+-", click: () => choose("smaller") },
      { label: "Usual Text Size", accelerator: "CommandOrControl+0", click: () => choose("usual") }, { type: "separator" },
      { label: "Left Pane", accelerator: "CommandOrControl+B", click: () => choose("left") },
      { label: "Bottom Pane", accelerator: "CommandOrControl+J", click: () => choose("bottom") },
      { label: "Right Pane", accelerator: "CommandOrControl+Alt+B", click: () => choose("right") },
      { label: "Write to the Agent", accelerator: "CommandOrControl+Shift+J", click: () => { win?.webContents.focus(); choose("write"); } },
      { label: "Details of the Agent's Work", accelerator: "CommandOrControl+Shift+O", click: () => choose("details") }, { type: "separator" },
      { role: "toggleDevTools" }, { type: "separator" }, { role: "togglefullscreen" }] },
    { label: "Terminal", submenu: [{ label: "New Terminal", accelerator: "Control+Shift+`", click: () => choose("terminal") }] },
    { label: "Window", role: "window", submenu: [{ role: "minimize" }, { role: "zoom" }, { role: "close", accelerator: "CommandOrControl+Shift+W" }, ...(process.platform === "darwin" ? [{ type: "separator" }, { role: "front" }] : [])] },
    { role: "help", submenu: [{ label: "Keyboard Shortcuts", click: () => choose("keys") }, { label: "Install 'weft' Command…", click: () => { installCliFromMenu().catch((e) => say(`cli: ${e?.message ?? e}`)); } }, { label: "Show the Log", click: () => shell.showItemInFolder(log.file) }, { label: "weft on GitHub", click: () => shell.openExternal("https://github.com/rocketonthemoon/weft") }] },
  ]));
  protocol.registerSchemesAsPrivileged([film]);
  app.on("second-instance", (_, commandLine, workingDirectory) => {
    const folder = resolveLaunchFolder(commandLine, { cwd: workingDirectory || process.cwd(), appPath: app.isPackaged ? "" : app.getAppPath() });
    if (folder) {
      if (rendererReady && win && !win.isDestroyed() && !win.webContents.isDestroyed()) {
        win.webContents.mainFrame.send("open-folder", folder);
      } else {
        pendingFolder = folder;
      }
    }
    win?.show();
    win?.focus();
  });
  app.whenReady().then(() => {
    log.writeAsync("weft", `ready after ${Math.round(performance.now())} ms`);
    // What a shutdown or a log-off sends on Linux and on a Mac. Not earlier: Electron would put its own in their place.
    for (const signal of ["SIGTERM", "SIGHUP"]) process.on(signal, () => { hurry(); app.quit(); });
    powerMonitor.on("shutdown", (e) => { // not on Windows
      e?.preventDefault?.();
      hurry();
      app.quit();
    });
    // Connections and files may have changed while the computer slept.
    powerMonitor.on("resume", () => {
      alive.fresh();
      pages.fresh();
      choose("woke");
    });
    return start();
  }).catch((err) => {
    say(`weft could not start: ${err?.stack ?? err}`);
    dialog.showErrorBox("weft could not start", String(err?.message ?? err));
    app.exit(1);
  });
  app.on("window-all-closed", () => app.quit());
  app.on("before-quit", () => captureAbort.abort());
  let stopped = false;
  app.on("will-quit", (e) => {
    quitting = true;
    if (stopped || !core) {
      log.flush();
      return;
    }
    e.preventDefault();
    core.stop(ending ? shutdownWait : undefined).finally(() => {
      log.write("weft", "ends");
      stopped = true;
      app.quit();
    });
  });
}
