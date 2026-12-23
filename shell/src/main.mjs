// weft's desktop window.
import { app, BrowserWindow, dialog, ipcMain, Menu, shell } from "electron";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { startCore } from "./core.mjs";
import { guard, guardWindows, originOf } from "./guard.mjs";
import { look } from "./look.mjs";
import { trace } from "./pick.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.join(here, "..", "..");
const exe = process.platform === "win32" ? ".exe" : "";
const coreBin = app.isPackaged ? path.join(process.resourcesPath, `weft-core${exe}`)
  : process.env.WEFT_CORE_BIN || path.join(root, "shell", "bin", `weft-core${exe}`);
const uiDir = app.isPackaged ? path.join(process.resourcesPath, "ui") : path.join(root, "public");
if (process.env.WEFT_STATE_DIR) app.setPath("userData", path.join(process.env.WEFT_STATE_DIR, "browser"));

// The system sandbox for every page, also in windows that the app opens. enableSandbox undoes --no-sandbox, which
// containers need where they run as root; there each window still asks for it itself.
if (!app.commandLine.hasSwitch("no-sandbox")) app.enableSandbox();
app.on("web-contents-created", (_, contents) => guardWindows(contents));

let core;
let win;
let appOrigin = "";

async function start() {
  core = await startCore({
    bin: coreBin,
    args: ["-ui", uiDir, ...(process.env.WEFT_STATE_DIR ? ["-state", process.env.WEFT_STATE_DIR] : [])],
    onApp: (origin) => { appOrigin = origin; },
    onExit: () => {
      dialog.showErrorBox("weft stopped", "The part of weft that works with your files stopped unexpectedly. Your files are as they were. Start weft again to go on.");
      app.quit();
    },
  });
  win = new BrowserWindow({
    width: 1440, height: 900, minWidth: 900, minHeight: 600, show: false, backgroundColor: "#1f1f1f", title: "weft",
    webPreferences: {
      preload: path.join(here, "preload.cjs"),
      nodeIntegrationInSubFrames: true, // runs the preload in the app's frames too; Node.js itself stays off
      nodeIntegration: false, contextIsolation: true, sandbox: true, webSecurity: true, webviewTag: false,
      additionalArguments: [`--weft-origin=${core.origin}`],
    },
  });
  // Text that is not saved, in weft or in the app on the canvas.
  win.webContents.on("will-prevent-unload", (e) => {
    const go = dialog.showMessageBoxSync(win, { type: "warning", message: "Close without saving?", detail: "There are changes that are not saved. They will be lost.", buttons: ["Close without saving", "Go back"], defaultId: 1, cancelId: 1 });
    if (go === 0) e.preventDefault(); // here that means: leave anyway
  });
  const follow = followFrames();
  guard({
    win, core, app: () => appOrigin, isFile: follow.isFile,
    ask: async (origin, what) => {
      const { response } = await dialog.showMessageBox(win, {
        type: "question", message: `Allow ${origin} to ${what}?`, detail: "This is the app on your canvas, not weft.",
        buttons: ["Allow", "Don't allow"], defaultId: 1, cancelId: 1,
      });
      return response === 0;
    },
  });
  win.once("ready-to-show", () => win.show());
  win.on("closed", () => { win = undefined; });
  await win.loadURL(core.url);
}

/** Tells weft's page what happens in the frames of the canvas. A frame is known by the name it was made with. */
function followFrames() {
  const wc = win.webContents;
  const known = new Map(); // frame tree node -> its name, and whether the person used it since it last arrived
  const entry = (frame) => {
    if (!frame || frame.parent !== wc.mainFrame || !appOrigin || frame.origin !== appOrigin) return undefined;
    if (!known.has(frame.frameTreeNodeId) && /^weft-\d+$/.test(frame.name)) known.set(frame.frameTreeNodeId, { name: frame.name, used: false, path: "" });
    return known.get(frame.frameTreeNodeId);
  };
  const tell = (m) => wc.mainFrame.send("page", m);
  const arrived = (frame, address, title) => {
    const k = entry(frame);
    if (!k || originOf(address) !== appOrigin) return;
    const path = new URL(address).pathname;
    tell({ kind: "moved", name: k.name, address, title, used: k.used });
    if (path !== k.path) k.used = false;
    k.path = path;
  };
  ipcMain.on("frame", (e, m) => {
    if (e.sender !== wc) return;
    const f = e.senderFrame;
    const k = entry(f);
    if (!k) return;
    if (m?.kind === "ready") arrived(f, f.url, String(m.title ?? "").slice(0, 300)); // the address comes from the browser
    else if (m?.kind === "press") {
      k.used = true;
      tell({ kind: "press", name: k.name });
    } else if (m?.kind === "links" && Array.isArray(m.links)) {
      tell({ kind: "links", name: k.name, links: m.links.slice(0, 200).filter((l) => typeof l === "string" && l.length < 2048 && originOf(l) === appOrigin) });
    } else if (m?.kind === "alt") {
      tell({ kind: "alt", name: k.name, on: m.on === true });
    } else if (m?.kind === "hover") {
      const b = where(m.box);
      tell({ kind: "hover", name: k.name, id: b ? Number(m.id) || 0 : 0, label: String(m.label ?? "").slice(0, 40), box: b });
    } else if (m?.kind === "boxes" && Array.isArray(m.boxes)) {
      tell({ kind: "boxes", name: k.name, boxes: m.boxes.slice(0, 500).map((b) => ({ id: Number(b?.id) || 0, ...where(b), round: String(b?.round ?? "").slice(0, 100) })).filter((b) => b.width !== undefined) });
    } else if (m?.kind === "changed") tell({ kind: "changed", name: k.name });
    else if (m?.kind === "answer") {
      const a = asked.get(m.n);
      if (a?.frame === f.frameTreeNodeId) a.done(plain(m.value));
    } else if (m?.kind === "wheel") {
      const n = [m.dx, m.dy, m.x, m.y].map(Number);
      if (n.every(Number.isFinite)) tell({ kind: "wheel", name: k.name, dx: n[0], dy: n[1], x: n[2], y: n[3], zoom: m.zoom === true });
    }
  });
  wc.on("did-navigate-in-page", (_, url, isMain, processId, routingId) => {
    if (!isMain) arrived(wc.mainFrame.frames.find((x) => x.processId === processId && x.routingId === routingId), url, "");
  });
  // A page that leaves the app, such as a sign-in at another company, gets a window of its own. It shares the
  // app's cookies, and many such pages refuse to be shown inside another page anyway.
  const leave = (e) => {
    if (e.isMainFrame || !appOrigin || originOf(e.url) === appOrigin || !/^https?:/i.test(e.url)) return;
    if (!e.frame || e.frame.parent !== wc.mainFrame) return;
    e.preventDefault();
    openWindow(e.url);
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

function openWindow(url) {
  if (originOf(url) === core.origin) return;
  const w = new BrowserWindow({ width: 1000, height: 760, autoHideMenuBar: true, webPreferences: { nodeIntegration: false, contextIsolation: true, sandbox: true } });
  w.loadURL(url).catch(() => {}); // the window shows what went wrong
}

// Questions to the helper in a page of the app that wait for their answer.
const asked = new Map();
let question = 0;
const where = (b) => {
  const n = [b?.x, b?.y, b?.width, b?.height].map(Number);
  return n.every(Number.isFinite) ? { x: n[0], y: n[1], width: n[2], height: n[3] } : undefined;
};
/** Only plain values, and not too many. */
function plain(v) {
  const text = JSON.stringify(v ?? null);
  return text.length > 4 << 20 ? null : JSON.parse(text);
}
const frameNamed = (e, name) => (fromWeft(e) && /^weft-\d+$/.test(name) ? win.webContents.mainFrame.frames.find((f) => f.name === name && f.origin === appOrigin) : undefined);

ipcMain.handle("ask-page", (e, name, what, args) => {
  const frame = frameNamed(e, name);
  if (!frame) return null;
  const n = ++question;
  return new Promise((ok) => {
    const done = (v) => {
      clearTimeout(late);
      asked.delete(n);
      ok(v);
    };
    const late = setTimeout(done, 3000, null);
    asked.set(n, { frame: frame.frameTreeNodeId, done });
    frame.send("ask", { n, what: String(what), args });
  });
});

// What the app's frameworks and markup tell of some elements. It runs among the page's own scripts, so nothing in the answer is trusted.
ipcMain.handle("trace", async (e, name, places) => {
  const frame = frameNamed(e, name);
  if (!frame || !Array.isArray(places) || !places.every((p) => Array.isArray(p) && p.every(Number.isInteger))) return null;
  const late = new Promise((ok) => setTimeout(ok, 4000, null));
  return plain(await Promise.race([frame.executeJavaScript(`(${trace})(${JSON.stringify(places.slice(0, 600))})`).catch(() => null), late]));
});

const fromWeft = (e) => win && e.senderFrame === win.webContents.mainFrame && e.senderFrame.origin === core.origin;
const box = (r) => {
  const n = [r?.x, r?.y, r?.width, r?.height].map((v) => Math.round(Number(v)));
  return n.every(Number.isFinite) && n[2] > 0 && n[3] > 0 ? { x: n[0], y: n[1], width: n[2], height: n[3] } : null;
};

// A picture of a part of the window. With a scale it is drawn again larger, so that a page that is shown small can be read.
ipcMain.handle("capture", async (e, rect, scale) => {
  const r = box(rect);
  if (!fromWeft(e) || !r) return null;
  const wc = win.webContents;
  const larger = Math.min(Number(scale) || 1, 4, 1600 / r.width);
  if (larger > 1.05 && !wc.debugger.isAttached()) {
    try {
      wc.debugger.attach();
      const { data } = await wc.debugger.sendCommand("Page.captureScreenshot", { format: "png", clip: { ...r, scale: larger } });
      return data;
    } catch {
      // the picture as it is on the screen then
    } finally {
      try { wc.debugger.detach(); } catch { /* the window is gone */ }
    }
  }
  let image = await wc.capturePage(r);
  if (image.getSize().width > 1600) image = image.resize({ width: 1600, quality: "best" });
  return image.isEmpty() ? null : image.toPNG().toString("base64");
});

// What the app has at a place of one of its pages. The answer comes from the app and is only shown as text.
ipcMain.handle("describe", async (e, name, rect) => {
  const r = box(rect);
  const frame = fromWeft(e) && win.webContents.mainFrame.frames.find((f) => f.name === name && f.origin === appOrigin);
  if (!frame || !r) return null;
  const late = new Promise((ok) => setTimeout(ok, 2000, null));
  const got = await Promise.race([frame.executeJavaScript(`(${look})(${JSON.stringify(r)})`).catch(() => null), late]);
  const text = (v, n) => (typeof v === "string" ? v.slice(0, n) : "");
  return got && typeof got === "object" ? { element: text(got.element, 1500), component: text(got.component, 100), file: text(got.file, 500) } : null;
});

ipcMain.handle("choose-folder", async (e) => {
  if (!fromWeft(e)) return null;
  const r = await dialog.showOpenDialog(win, { title: "Open a project folder", properties: ["openDirectory"] });
  return r.canceled ? null : r.filePaths[0];
});

Menu.setApplicationMenu(Menu.buildFromTemplate([
  ...(process.platform === "darwin" ? [{ role: "appMenu" }] : []),
  { role: "editMenu" },
  { label: "View", submenu: [
    { label: "Mark an Area for the Agent", accelerator: "CommandOrControl+Shift+A", click: () => win?.webContents.mainFrame.send("mark") }, { type: "separator" },
    { role: "toggleDevTools" }, { type: "separator" }, { role: "togglefullscreen" }] },
  { role: "windowMenu" },
  { role: "help", submenu: [{ label: "weft on GitHub", click: () => shell.openExternal("https://github.com/rocketonthemoon/weft") }] },
]));

if (!app.requestSingleInstanceLock()) app.quit();
else {
  app.on("second-instance", () => { win?.show(); win?.focus(); });
  app.whenReady().then(start).catch((err) => {
    console.error(err);
    dialog.showErrorBox("weft could not start", String(err?.message ?? err));
    app.exit(1);
  });
  app.on("window-all-closed", () => app.quit());
  let stopped = false;
  app.on("will-quit", (e) => {
    if (stopped || !core) return;
    e.preventDefault();
    core.stop().finally(() => { stopped = true; app.quit(); });
  });
}
