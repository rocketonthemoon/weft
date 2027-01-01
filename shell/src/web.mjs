// Pages of the web that agents open. Each agent's thread has one tab: a page of its own that lies in weft's window, in a session
// apart from weft, the app on the canvas and the person's browser. Such a page gets nothing: no preload, no permission, no
// download, no other window, and nothing of this computer or its network.
import { BlockList, isIP } from "node:net";

/** In-memory (non-persistent) Electron partition used for external web tabs. */
export const WEB_PARTITION = "web";

/** Wipes cookies, storage, HTTP cache, and auth cache from a web session. */
export async function wipeSession(session) {
  await session.clearStorageData?.();
  await session.clearCache?.();
  await session.clearAuthCache?.();
}

const ID = /^[\w-]{1,64}$/;
const WORLD = 1000; // weft reads a page beside the page's own scripts, which so can't change how it reads
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
export const within = (ms, p, late = null) => {
  let timer;
  return Promise.race([p, new Promise((ok) => { timer = setTimeout(ok, ms, late); })]).finally(() => clearTimeout(timer));
};

const near = new BlockList();
for (const [net, bits] of [["0.0.0.0", 8], ["10.0.0.0", 8], ["100.64.0.0", 10], ["127.0.0.0", 8], ["169.254.0.0", 16], ["172.16.0.0", 12], ["192.0.0.0", 24], ["192.168.0.0", 16], ["198.18.0.0", 15], ["224.0.0.0", 3]]) near.addSubnet(net, bits, "ipv4");
for (const [net, bits] of [["::", 96], ["64:ff9b::", 96], ["64:ff9b:1::", 48], ["2001::", 32], ["2002::", 16], ["fc00::", 7], ["fe80::", 10], ["ff00::", 8]]) near.addSubnet(net, bits, "ipv6");
/** Whether an IP address is one of this computer or its network. */
export function isNear(ip) {
  const v = isIP(ip);
  return v > 0 && near.check(ip, v === 4 ? "ipv4" : "ipv6");
}
/** Whether an address says by itself that it is on the public web. What its name leads to is another question. */
export function isPublic(address) {
  const u = URL.parse(address);
  if (!u || !/^(https?|wss?):$/.test(u.protocol)) return false;
  const host = u.hostname.replace(/^\[|\]$/g, "").replace(/\.$/, "").toLowerCase();
  if (isIP(host)) return !isNear(host);
  return host.includes(".") && !/\.(local|localhost|internal)$/.test(host);
}
/** What a person typed as an address. */
export function typed(text) {
  const t = String(text).trim();
  if (!t || /\s/.test(t)) return "";
  const u = URL.parse(/^[a-z][a-z\d+.-]*:\/\//i.test(t) ? t : `https://${t}`);
  return u && /^https?:$/.test(u.protocol) && !u.username && isPublic(u.href) ? u.href : "";
}

/** Reads the page. It runs in the page, so it uses nothing from here. */
/* global document, getComputedStyle, Node, location */
export function read(search) {
  const text = (e) => (e?.textContent ?? "").replace(/\s+/g, " ").trim();
  const seen = (e) => { const b = e.getBoundingClientRect(); return b.width > 20 && b.height > 20 && getComputedStyle(e).visibility !== "hidden"; };
  const all = document.body?.innerText ?? "";
  // A site that asks whether a person is there. Many of these pages show nothing else.
  const check = [...document.querySelectorAll('.anomaly-modal__modal, #challenge-form, #challenge-stage, #cf-challenge-running, iframe[src*="challenges.cloudflare.com"], iframe[src*="recaptcha/api2/bframe"], iframe[src*="hcaptcha.com"][src*="challenge"], #px-captcha')].some(seen)
    || (all.length < 1500 && /(verif|confirm|prove|check|make sure)\w*[^.\n]{0,60}\b(human|not a (ro)?bot|a person|isn.t a (ro)?bot)\b|\bare you (a )?(human|robot|bot)\b|\bi.?m not a robot\b|unusual traffic/i.test(`${document.title}\n${all}`))
    || (all.length < 1500 && /^just a moment/i.test(document.title));
  const out = { address: location.href, title: document.title.slice(0, 300), check, length: all.length, found: [], text: "",
    file: !/^(text\/|application\/(json|xml|xhtml|.*\+(xml|json)))/.test(document.contentType), plain: document.contentType !== "text/html" };
  if (out.file) return out;
  if (search) {
    // Links that lead away from the search engine, each with the words around it. Its advertisements lead over the engine itself.
    const home = location.hostname.split(".").slice(-2).join(".");
    const had = new Set();
    for (const h of document.querySelectorAll("h2, h3")) {
      const a = h.querySelector("a[href]") ?? h.closest("a[href]");
      if (!a || !/^https?:$/.test(a.protocol) || a.hostname === home || a.hostname.endsWith(`.${home}`) || had.has(a.href) || !text(h)) continue;
      had.add(a.href);
      const box = h.closest("article, li, .result") ?? h.parentElement;
      const says = (box.innerText ?? "").split("\n").map((l) => l.trim()).filter((l) => l.length > 40 && l !== text(h)).join(" ");
      out.found.push({ address: a.href, title: text(h).slice(0, 300), says: says.slice(0, 600) });
      if (out.found.length === 8) break;
    }
  }
  // The part with the text. Without one that is marked, or if that holds little of it, all of the page.
  const says = new Map([...document.querySelectorAll("article, main, [role=main]")].map((e) => [e, e.innerText.length]));
  const parts = [...says.keys()].sort((a, b) => says.get(b) - says.get(a));
  let root = parts[0] && says.get(parts[0]) > all.length * 0.3 ? parts[0] : document.body;
  // One inside it that holds most of its text, such as what a project says about itself below the list of its files.
  if (root !== document.body) for (const p of parts) if (p !== root && root.contains(p) && says.get(p) > says.get(root) * 0.6) root = p;
  let menus = false; // lists of links to other pages: only if there is nothing else
  const linked = new Set();
  let lines = [""];
  const say = (s) => { lines[lines.length - 1] += s; };
  const line = (start = "") => { if (lines.at(-1).trim()) lines.push(start); else lines[lines.length - 1] = start; };
  const gone = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "SVG", "CANVAS", "IFRAME", "BUTTON", "SELECT", "DIALOG"]);
  const room = 400_000;
  let size = 0;
  /** Code whose lines are blocks of their own comes with an empty line after each. */
  const code = (s) => { const l = s.trimEnd().split("\n"); return (l.length > 2 && l.every((x, i) => i % 2 === 0 || !x.trim()) ? l.filter((_, i) => i % 2 === 0) : l).join("\n"); };
  const go = (n) => {
    if (size > room) return;
    if (n.nodeType === Node.TEXT_NODE) { const s = n.data.replace(/\s+/g, " "); size += s.length; return say(lines.at(-1).endsWith(" ") ? s.trimStart() : s); }
    if (n.nodeType !== Node.ELEMENT_NODE) return;
    const tag = n.tagName.toUpperCase();
    if (gone.has(tag) || (!menus && (tag === "NAV" || n.getAttribute("role") === "navigation")) || (root === document.body && tag === "FOOTER")) return;
    const look = getComputedStyle(n);
    if (look.display === "none" || look.visibility === "hidden" || n.getAttribute("aria-hidden") === "true") return;
    if (tag === "BR") return line();
    if (tag === "PRE") { size += n.innerText.length; line(); lines[lines.length - 1] = `\`\`\`\n${code(n.innerText)}\n\`\`\``; return void lines.push(""); }
    if (tag === "IMG") return n.alt ? say(` [picture: ${n.alt.slice(0, 200)}] `) : undefined;
    if (tag === "A" && /^https?:$/.test(n.protocol) && text(n) && !n.querySelector("p, div, li, h1, h2, h3, h4") && n.href.split("#")[0] !== location.href.split("#")[0]) {
      if (linked.has(n.href)) return say(text(n)); // its address was said already
      linked.add(n.href);
      const to = n.href.length > 200 && n.hostname !== location.hostname ? n.href.split(/[?#]/)[0] : n.href; // the rest only says where the person came from
      size += to.length;
      return say(`[${text(n)}](${to})`);
    }
    if (tag === "CODE") return say(`\`${text(n)}\``);
    const head = /^H([1-6])$/.exec(tag);
    const block = head || !/^(inline|contents|table-cell)/.test(look.display);
    if (block) line(head ? `${"#".repeat(Number(head[1]))} ` : tag === "LI" ? "- " : "");
    for (const c of (n.shadowRoot ?? n).childNodes) go(c);
    if (tag === "TD" || tag === "TH") say(" | ");
    if (block) line();
  };
  const got = () => { if (root) go(root); return lines.map((l) => (l.startsWith("```") ? l : l.trim())).filter((l) => l && l !== "-" && !/^#+$/.test(l)).join("\n").slice(0, room); };
  out.text = got();
  if (out.text.length < 200 && all.length > 1000) {
    menus = true;
    lines = [""];
    linked.clear();
    out.text = got();
  }
  return out;
}

const why = (e) => {
  const code = /ERR_\w+/.exec(String(e?.message ?? e))?.[0] ?? "";
  if (code === "ERR_BLOCKED_BY_CLIENT") return "That leads to this computer or its network, and not to the public web.";
  if (/NAME_NOT_RESOLVED|INTERNET_DISCONNECTED/.test(code)) return "There is no such site, or this computer is offline.";
  if (/CERT|SSL/.test(code)) return "The site can't prove that it is the right one, so it was not opened.";
  return `The page did not load${code ? ` (${code})` : ""}.`;
};

/**
 * @param {{ win: Electron.BrowserWindow, session: Electron.Session, View: typeof Electron.WebContentsView, tell: (m: object) => void, call: () => void }} options
 */
export function web({ win, session, View, tell, call, leave }) {
  const tabs = new Map();
  const coming = new Map(); // code and data that a page waits for: it may say more once they are here
  const beside = new Set(); // pages that are read while the person sees another one: their web contents

  const hosts = new Map(); // whether a name leads to this computer or its network, for a minute
  async function leadsNear(address) {
    const host = new URL(address).hostname.replace(/^\[|\]$/g, "").replace(/\.$/, "").toLowerCase();
    if (isIP(host)) return false; // it was looked at already
    const known = hosts.get(host);
    if (known && Date.now() - known.at < 60_000) {
      hosts.delete(host);
      hosts.set(host, known);
      return known.is;
    }
    const entry = { at: Date.now(), is: null };
    entry.is = (async () => {
      // With a proxy the names are looked up there, and this computer can't tell.
      if ((await session.resolveProxy(address)) !== "DIRECT") return false;
      const { endpoints } = await session.resolveHost(host);
      return endpoints.some((x) => isNear(x.address));
    })().catch(() => {
      if (hosts.get(host) === entry) hosts.delete(host);
      return true; // fail closed on lookup error without caching the failure
    });
    if (hosts.size >= 500) {
      for (const k of hosts.keys()) {
        hosts.delete(k);
        if (hosts.size <= 400) break;
      }
    }
    hosts.set(host, entry);
    return entry.is;
  }
  session.webRequest.onBeforeRequest({ urls: ["<all_urls>"] }, (d, done) => {
    if (/^(data|blob|about):/i.test(d.url)) return done({});
    if (!isPublic(d.url)) return done({ cancel: true });
    // Nobody sees such a page, and its words do not need them.
    if (beside.has(d.webContentsId) && /^(image|media|font)$/.test(d.resourceType)) return done({ cancel: true });
    if (/^(xhr|script)$/.test(d.resourceType)) { if (!coming.has(d.webContentsId)) coming.set(d.webContentsId, new Set()); coming.get(d.webContentsId).add(d.id); }
    leadsNear(d.url).then((is) => done({ cancel: is }));
  });
  const came = (d) => coming.get(d.webContentsId)?.delete(d.id);
  session.webRequest.onCompleted(came);
  session.webRequest.onErrorOccurred(came);
  // The browser's own reader of PDFs does not work here. As a file, weft knows what it is.
  session.webRequest.onHeadersReceived((d, done) => {
    const h = d.responseHeaders ?? {};
    const is = (name) => Object.entries(h).find(([k]) => k.toLowerCase() === name)?.[1]?.[0] ?? "";
    done(d.resourceType === "mainFrame" && /^application\/pdf/i.test(is("content-type")) ? { responseHeaders: { ...Object.fromEntries(Object.entries(h).filter(([k]) => k.toLowerCase() !== "content-disposition")), "content-disposition": ["attachment"] } } : {});
  });
  session.setPermissionRequestHandler((_, __, done) => done(false));
  session.setPermissionCheckHandler(() => false);
  // Block hardware device APIs (Bluetooth, HID, USB, serial) on external web pages.
  session.setDevicePermissionHandler?.(() => false);
  session.setBluetoothPairingHandler?.((_details, cb) => cb({ confirmed: false }));
  session.on("select-hid-device", (e, _details, cb) => { e.preventDefault(); cb(""); });
  session.on("select-usb-device", (e, _details, cb) => { e.preventDefault(); cb(""); });
  session.on("select-serial-port", (e, _portList, _wc, cb) => { e.preventDefault(); cb(""); });
  session.on("will-download", (e, _, contents) => {
    e.preventDefault();
    for (const t of tabs.values()) if (t.wc === contents) { t.file = true; t.no = "That is a file. weft keeps no files from the web."; t.now(); }
  });

  function make(id) {
    const view = new View({ webPreferences: { session, preload: undefined, nodeIntegration: false, nodeIntegrationInSubFrames: false, contextIsolation: true, sandbox: true, webSecurity: true, webviewTag: false, disableDialogs: true, navigateOnDragDrop: false, backgroundThrottling: false, focusOnNavigation: false } });
    const wc = view.webContents;
    const t = { id, view, wc, file: false, busy: true, awake: true, resting: undefined, pressed: 0, shown: false, came: false, no: "", now: () => {} };
    tabs.set(id, t);
    if (/-r\d$/.test(id)) beside.add(wc.id);
    view.setBackgroundColor("#ffffff");
    // Not before there is something: a page that is not here yet is a white area.
    t.place = () => {
      clearTimeout(t.resting);
      if (t.shown || t.busy) wake(t);
      view.setVisible(t.shown && t.came && !t.no);
      if (!t.shown && !t.busy) t.resting = setTimeout(() => rest(t), 1000); // not at once: weft's list of commands lies over it only for a moment
    };
    view.setBounds({ x: 0, y: 0, width: 1100, height: 760 }); // until it is shown; a page looks at how wide it is
    view.setVisible(false);
    win.contentView.addChildView(view);
    wc.setAudioMuted(true);
    wc.setWebRTCIPHandlingPolicy("disable_non_proxied_udp");
    wc.on("select-bluetooth-device", (e, _devices, cb) => { e.preventDefault(); cb(""); });
    wc.on("select-client-certificate", (e, _url, _list, cb) => { e.preventDefault(); cb(); });
    wc.on("will-attach-webview", (e) => e.preventDefault());
    const now = () => {
      if (wc.isDestroyed()) return;
      const h = wc.navigationHistory;
      tell({ kind: "web", name: id, address: wc.getURL(), title: wc.getTitle(), back: h.canGoBack(), forward: h.canGoForward(), loading: wc.isLoadingMainFrame(), no: t.no });
    };
    t.now = () => { t.place(); now(); };
    wc.on("did-start-navigation", (e) => { if (e.isMainFrame && !e.isSameDocument) t.no = ""; });
    wc.on("did-navigate", () => { t.came = true; t.place(); });
    wc.on("did-fail-load", (_, code, name, __, main) => { if (main && code !== -3) { t.no = why({ message: name }); t.now(); } });
    for (const e of ["did-navigate", "did-navigate-in-page", "page-title-updated", "did-start-loading", "did-stop-loading"]) wc.on(e, now);
    const outside = (e) => { if (!/^https?:/i.test(e.url)) e.preventDefault(); };
    wc.on("will-navigate", outside);
    wc.on("will-redirect", outside);
    // What would open another window goes on in this tab, if the person clicked on it.
    wc.setWindowOpenHandler(({ url }) => {
      if (Date.now() - t.pressed < 1000 && isPublic(url)) wc.loadURL(url).catch(() => {});
      return { action: "deny" };
    });
    wc.on("will-prevent-unload", (e) => e.preventDefault()); // a page can't hold on to its tab
    // The keys for weft's list of commands work here, too. F6 leaves the page.
    wc.on("before-input-event", (e, k) => {
      if (k.type === "keyDown" && k.key === "F6" && !k.control && !k.meta && !k.alt) { e.preventDefault(); return leave(k.shift); }
      if (k.type !== "keyDown" || k.isAutoRepeat || k.key.toLowerCase() !== "k" || k.alt || k.shift || !(process.platform === "darwin" ? k.meta && !k.control : k.control && !k.meta)) return;
      e.preventDefault();
      call();
    });
    wc.on("input-event", (_, input) => {
      if (input.type !== "mouseDown" && input.type !== "rawKeyDown" && input.type !== "keyDown") return;
      t.pressed = Date.now();
      tell({ kind: "web-press", name: id });
    });
    wc.on("render-process-gone", () => { close(id); tell({ kind: "web-gone", name: id }); });
    return t;
  }

  // What nobody sees and no agent reads costs next to nothing: a hidden page draws nothing, its clocks go slowly, and its films stand still.
  const media = (t, what) => { if (!t.wc.isDestroyed() && t.came) t.wc.executeJavaScriptInIsolatedWorld(WORLD, [{ code: what }]).catch(() => {}); };
  function rest(t) {
    if (!t.awake || win.isDestroyed() || t.wc.isDestroyed()) return;
    t.awake = false;
    t.wc.setBackgroundThrottling(true); // only so does the page count as hidden
    if (t.wc.isAudioMuted()) media(t, `globalThis.still = [...document.querySelectorAll("video, audio")].filter((m) => !m.paused); still.forEach((m) => m.pause())`);
  }
  function wake(t) {
    if (t.awake || win.isDestroyed()) return;
    t.awake = true;
    t.wc.setBackgroundThrottling(false);
    media(t, `globalThis.still?.forEach((m) => m.play().catch(() => {})); globalThis.still = null`);
  }

  function close(id) {
    const t = tabs.get(id);
    if (!t) return;
    show(id, null);
    tabs.delete(id);
    beside.delete(t.wc.id);
    coming.delete(t.wc.id);
    clearTimeout(t.resting);
    if (!win.isDestroyed()) win.contentView.removeChildView(t.view);
    if (!t.wc.isDestroyed()) t.wc.close();
  }

  /** Lays the page of one tab over a part of the window. The others are not seen. */
  function show(id, rect) {
    for (const t of tabs.values()) {
      const on = t.id === id && !!rect;
      if (on) t.view.setBounds(rect);
      if (on === t.shown) continue;
      // Keys never go to a page that nobody sees.
      if (!on && t.wc.isFocused() && !win.isDestroyed()) win.webContents.focus();
      t.shown = on;
      t.place();
    }
  }

  /** Asks the page something, in a world of weft's own. Electron answers that only once everything has loaded, pictures as well; the other way does it before. */
  const ask = (t, code) => (t.wc.isDestroyed() ? null : within(4000, (t.wc.isLoadingMainFrame() ? early(t.wc, code) : t.wc.executeJavaScriptInIsolatedWorld(WORLD, [{ code }])).catch(() => null)));
  async function early(wc, code) {
    const mine = !wc.debugger.isAttached();
    if (mine) wc.debugger.attach("1.3");
    try {
      const { frameTree } = await wc.debugger.sendCommand("Page.getFrameTree");
      const { executionContextId: contextId } = await wc.debugger.sendCommand("Page.createIsolatedWorld", { frameId: frameTree.frame.id });
      return (await wc.debugger.sendCommand("Runtime.evaluate", { expression: code, contextId, returnByValue: true })).result.value ?? null;
    } finally {
      if (mine && !wc.isDestroyed() && wc.debugger.isAttached()) wc.debugger.detach();
    }
  }
  const look = (t, search) => ask(t, `(${read})(${!!search})`);

  /** Goes to an address and says if that did not work. A page that never ends to load is not waited for. */
  async function open(id, address) {
    if (!isPublic(address)) return { no: "That is not on the public web." };
    const t = tabs.get(id) ?? make(id);
    t.file = false;
    t.busy = true;
    t.place();
    const { wc } = t;
    let came = false; // the browser's own page about a failure says that it is ready, too
    let ready;
    const comes = () => { came = true; };
    const there = new Promise((ok) => { ready = () => { if (came) ok({}); }; wc.on("dom-ready", ready); });
    wc.on("did-navigate", comes);
    try {
      const r = await within(25_000, Promise.race([there, wc.loadURL(address).then(() => ({}), async (e) => {
        await sleep(150);
        if (t.file) return { file: true };
        // The page went on somewhere else by itself.
        return /ERR_ABORTED/.test(String(e?.message)) ? there : { no: why(e) };
      })]), { no: "The page did not load in time." });
      return tabs.has(id) ? r : null;
    } finally {
      if (!wc.isDestroyed()) wc.off("dom-ready", ready).off("did-navigate", comes);
    }
  }

  /** What the page says, once it does not grow any more. null: the tab is closed. */
  async function readPage(id, search) {
    // How much it says, since when, and whether it said something else before.
    let [size, since, grew] = [-1, 0, false];
    let r = null;
    let debugWc = null;
    const ensureDebug = (wc) => {
      if (!debugWc && !wc.isDestroyed() && wc.isLoadingMainFrame() && !wc.debugger.isAttached()) {
        try {
          wc.debugger.attach("1.3");
          debugWc = wc;
        } catch { /* another caller attached or wc is closing */ }
      }
    };
    try {
      for (const start = Date.now(); Date.now() - start < 8000; await sleep(60)) {
        const t = tabs.get(id);
        if (!t) return null;
        ensureDebug(t.wc);
        const now = await ask(t, "document.readyState === 'loading' ? -1 : document.body?.innerText.length ?? 0");
        if (now === null || now < 0) continue;
        if (now !== size) [grew, size, since] = [size >= 0, now, Date.now()];
        // A question for a person, a file and the results of a search are known at once. All else is read when it does not change any more.
        if (search || size < 1500) {
          r = (await look(t, search)) ?? r;
          if (r?.check || (search && r?.found.length)) return r;
          if (r?.file) { t.no = "That is a file. weft shows only pages of the web."; t.now(); }
          if (r?.file || (r?.plain && r.length)) return r;
        }
        // While pictures and the like still load, more words can come. A page that says little may only have begun.
        const quiet = size < 200 ? 1900 : t.wc.isLoadingMainFrame() || (beside.has(t.wc.id) && coming.get(t.wc.id)?.size) ? 1000 : beside.has(t.wc.id) ? 400 : grew ? 250 : 120;
        if (size > 0 && Date.now() - since >= quiet) return (await look(t, search)) ?? r;
      }
      const t = tabs.get(id);
      if (t) ensureDebug(t.wc);
      r = (t && (await look(t, search))) ?? r;
      return r ?? { no: "The page does not answer." };
    } finally {
      if (debugWc && !debugWc.isDestroyed() && debugWc.debugger.isAttached()) {
        try { debugWc.debugger.detach(); } catch { /* already detached */ }
      }
    }
  }

  return {
    open, close, show,
    read: readPage,
    /** The person uses the bar above the page. */
    async go(id, what, address) {
      const t = tabs.get(id);
      if (!t) return {};
      const h = t.wc.navigationHistory;
      if (what === "back") h.goBack();
      else if (what === "forward") h.goForward();
      else if (what === "again") t.wc.reload();
      else {
        const to = typed(address);
        if (!to) return { no: "That is not an address on the web. Your own app is on the canvas." };
        t.wc.loadURL(to).catch(() => {}); // the page says why
        t.wc.focus();
      }
      return {};
    },
    /** An agent is done with the page. */
    rest(id) { const t = tabs.get(id); if (t) { t.busy = false; t.place(); } },
    /** Finds the way to pages that are opened soon. */
    async soon(list) {
      for (const a of Array.isArray(list) ? list.slice(0, 5) : []) if (typeof a === "string" && isPublic(a) && !(await leadsNear(a))) session.preconnect({ url: a });
    },
    sound(id, on) { tabs.get(id)?.wc.setAudioMuted(!on); },
    async picture(id) {
      const t = tabs.get(id);
      const image = t && (await within(700, t.wc.capturePage().catch(() => null)));
      return image && !image.isEmpty() ? `data:image/jpeg;base64,${image.toJPEG(85).toString("base64")}` : null;
    },
    end() { for (const id of [...tabs.keys()]) close(id); },
    /** Everything that sites have stored. The pages that are open load again without it. */
    async forget() {
      await wipeSession(session);
      for (const t of tabs.values()) t.wc.reload();
    },
    good: (id) => typeof id === "string" && ID.test(id),
  };
}
