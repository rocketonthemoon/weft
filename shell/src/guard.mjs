// The rules between weft's own page and the app that runs inside it. The app is other people's code: it may do
// everything a normal browser tab may do, and nothing with weft itself.

/** The app's headers without the ones that forbid showing it in a frame. All other rules stay. */
export function allowFraming(headers) {
  const out = {};
  for (const [name, values] of Object.entries(headers)) {
    const key = name.toLowerCase();
    if (key === "x-frame-options") continue;
    if (key !== "content-security-policy") {
      out[name] = values;
      continue;
    }
    // One header may hold several policies, separated by commas.
    const kept = values.map((v) => v.split(",").map((policy) => policy.split(";")
      .filter((rule) => !/^\s*frame-ancestors(\s|$)/i.test(rule)).join(";")).filter((p) => p.trim()).join(","))
      .filter(Boolean);
    if (kept.length) out[name] = kept;
  }
  return out;
}

/** Whether the browser would save this answer instead of showing it. */
export function savesFile(headers) {
  const get = (name) => Object.entries(headers).find(([k]) => k.toLowerCase() === name)?.[1]?.[0] ?? "";
  return /^\s*attachment/i.test(get("content-disposition")) || /^application\/(octet-stream|zip|gzip|x-)/i.test(get("content-type"));
}

export function originOf(url) {
  try {
    return new URL(url).origin;
  } catch {
    return "null";
  }
}

/** Addresses that a page may open in a window of its own. */
export const mayOpen = (url) => url === "" || url === "about:blank" || /^(https?|blob):/i.test(url);

// What a browser tab gets without a question, and what it has to ask for. Anything else is refused.
const FREE = new Set(["fullscreen", "pointerLock", "clipboard-sanitized-write", "background-sync"]);
const ASK = {
  media: "use the camera or microphone",
  geolocation: "know your location",
  notifications: "show notifications",
  midi: "use MIDI devices",
  midiSysex: "control MIDI devices",
  "clipboard-read": "read what you copied",
  "display-capture": "record your screen",
  "idle-detection": "know when you are away",
  "window-management": "place windows on your screens",
  "storage-access": "use its cookies here",
  "top-level-storage-access": "use its cookies here",
};
export const permission = (name) => (FREE.has(name) ? { free: true } : Object.hasOwn(ASK, name) ? { ask: ASK[name] } : {});

/**
 * Sets the rules on the window's session and pages.
 * @param {{ win: Electron.BrowserWindow, core: { origin: string, secret: string }, app: () => string,
 *           ask: (origin: string, what: string) => Promise<boolean>,
 *           quiet?: (contents: Electron.WebContents | null) => boolean,
 *           isFile?: (frame: Electron.WebFrameMain) => boolean }} options  isFile: a frame got a file to save; true stops it.
 *   quiet: a page that nobody sees, so it gets nothing that needs a question
 */
export function guard({ win, core, app, ask, quiet = () => false, isFile = () => false }) {
  const wc = win.webContents;
  const { session } = wc;

  session.webRequest.onBeforeSendHeaders({ urls: [`${core.origin}/*`, `${core.origin.replace("http", "ws")}/*`] }, (d, done) => {
    // Cookies hold for every port of this computer. weft has none, and too many from an app would shut the person out.
    const headers = { ...d.requestHeaders };
    for (const k of Object.keys(headers)) if (["x-weft-secret", "cookie"].includes(k.toLowerCase())) delete headers[k];
    // Only weft's own page carries the secret: the window itself, never a page inside it or another window.
    const own = d.webContentsId === wc.id && (d.resourceType === "mainFrame" || (d.frame && d.frame === wc.mainFrame));
    if (own) headers["X-Weft-Secret"] = core.secret;
    done({ requestHeaders: headers });
  });

  session.webRequest.onHeadersReceived((d, done) => {
    const inCanvas = d.webContentsId === wc.id && d.resourceType === "subFrame" && app() && originOf(d.url) === app();
    // weft is http, so an app with https counts as another site inside it, and would lose its sign-in.
    const headers = app()?.startsWith("https:") && originOf(d.url) === app() ? anywhere(d.responseHeaders ?? {}) : d.responseHeaders ?? {};
    if (inCanvas && savesFile(d.responseHeaders ?? {}) && d.frame && isFile(d.frame)) return done({ cancel: true });
    done(inCanvas ? { responseHeaders: allowFraming(headers) } : headers === d.responseHeaders ? {} : { responseHeaders: headers });
  });

  // The app may not replace weft. weft itself never navigates its window.
  wc.on("will-navigate", (e) => {
    if (originOf(e.url) !== core.origin || e.initiator !== wc.mainFrame) e.preventDefault();
  });

  // weft's page hears of a full screen at once. The window says it only after macOS has moved everything into place.
  let full = false;
  wc.ipc.on("full", (e, on) => { if (e.senderFrame === wc.mainFrame) full = on === true; });
  wc.on("render-process-gone", () => { full = false; });
  let there = false;
  win.on("enter-full-screen", () => { there = true; });
  // While macOS moves the window, Chromium does not tell the page that the full screen is over, and nobody does so later.
  // A new size makes it tell the page again.
  const tell = async () => {
    for (let i = 0; process.platform === "darwin" && full && i < 5; i++) {
      await new Promise((ok) => setTimeout(ok, 150));
      if (!full || win.isDestroyed() || win.isFullScreen()) return;
      const b = win.getBounds();
      win.setBounds({ ...b, height: b.height - 1 });
      await new Promise((ok) => setTimeout(ok, 50));
      if (!win.isDestroyed()) win.setBounds(b);
    }
  };
  win.on("leave-full-screen", () => { there = false; tell(); });
  let leaving = false;
  const leave = async () => {
    if (leaving) return;
    leaving = true;
    const wait = () => new Promise((ok) => setTimeout(ok, 100));
    // macOS forgets a wish to leave while it still moves, and the page then waits for ever.
    for (let i = 0; process.platform === "darwin" && full && !there && i < 40; i++) await wait();
    for (let i = 0; full && i < 30 && !win.isDestroyed(); i++) {
      if (i % 10 === 0) wc.executeJavaScript("if (document.fullscreenElement) document.exitFullscreen().catch(() => {}); 0").catch(() => {});
      if (i === 15) win.setFullScreen(false); // the page does not get out by itself
      await wait();
    }
    leaving = false;
  };
  wc.on("before-input-event", (e, input) => {
    if (!full || input.key !== "Escape" || input.type !== "keyDown") return;
    e.preventDefault(); // the page can't keep the person in
    leave();
  });

  const remembered = new Map();
  // On the canvas weft says that a page fills the screen. Another window can't, so there the person is asked.
  const rule = (contents, name) => (name === "fullscreen" && contents !== wc ? { ask: "fill the whole screen" } : permission(name));
  const decide = async (contents, origin, name) => {
    const p = rule(contents, name);
    if (origin === core.origin || p.free) return Boolean(p.free);
    if (!p.ask) return false;
    const key = `${origin} ${name}`;
    if (!remembered.has(key)) remembered.set(key, ask(origin, p.ask));
    return remembered.get(key);
  };
  const granted = new Set();
  session.setPermissionRequestHandler((contents, name, done, details) => {
    if (quiet(contents)) return done(false);
    const origin = originOf(details.requestingUrl ?? "");
    decide(contents, origin, name).then((yes) => {
      if (yes) granted.add(`${origin} ${name}`);
      done(yes);
    }, () => done(false));
  });
  session.setPermissionCheckHandler((contents, name, origin) => rule(contents, name).free === true || granted.has(`${originOf(origin)} ${name}`));
}

/** Cookies that also hold inside a page of another site. Only for the person's own app on this computer. */
export function anywhere(headers) {
  return Object.fromEntries(Object.entries(headers).map(([k, v]) => [k, k.toLowerCase() !== "set-cookie" ? v
    : [v].flat().map((c) => `${c.split(";").filter((p, i) => !i || !/^\s*(samesite|secure)\b/i.test(p)).join(";")}; SameSite=None; Secure`)]));
}

/** Pages may open windows, as in a browser. Those windows get nothing of weft. */
export function guardWindows(contents, stops = () => false) {
  contents.setWindowOpenHandler(({ url }) => mayOpen(url) && !stops(url)
    ? {
        action: "allow",
        overrideBrowserWindowOptions: {
          autoHideMenuBar: true,
          // The page can ask for these, and could then look like a dialog of weft or of the system.
          frame: true, titleBarStyle: "default", transparent: false, alwaysOnTop: false, kiosk: false, fullscreen: false, skipTaskbar: false, opacity: 1,
          webPreferences: { preload: undefined, nodeIntegrationInSubFrames: false, nodeIntegration: false, contextIsolation: true, sandbox: true },
        },
      }
    : { action: "deny" });
  contents.on("will-attach-webview", (e) => e.preventDefault());
  // Without an answer Electron would take the first one by itself.
  contents.on("select-client-certificate", (e, _url, _list, answer) => { e.preventDefault(); answer(); });
  contents.on("select-bluetooth-device", (e, _list, answer) => { e.preventDefault(); answer(""); });
}
