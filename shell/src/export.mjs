// Turns pages of the running app into files: pictures, a PDF, a film, or plain code.
//
// Each page is opened again in a window that nobody sees. It shares the sign-in with the canvas, so it shows the same,
// and the canvas does not move meanwhile.
import { BrowserWindow, nativeImage } from "electron";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { clock } from "./clock.mjs";
import { element, page as wholePage, tools } from "./copy.mjs";
import { originOf } from "./guard.mjs";
import { zip } from "./zip.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
const hidden = new Set();
/** Whether this is a page that nobody sees. */
export const isHidden = (contents) => hidden.has(contents);

const TILE = 8000; // the most pixels of one picture; larger ones are put together
const MOST = 120e6; // pixels of a whole picture

/** Says something that the person can do something about. */
export class Trouble extends Error {}

class Page {
  #busy = new Map(); // requests that are on their way
  #slow = new Set(); // those that nobody waits for any more

  constructor({ width, height, scale, origin, signal }) {
    Object.assign(this, { width, height, scale, origin, signal });
    this.win = new BrowserWindow({
      show: false, width, height, useContentSize: true, skipTaskbar: true,
      webPreferences: { nodeIntegration: false, contextIsolation: true, sandbox: true, backgroundThrottling: false, disableDialogs: true },
    });
    const wc = (this.contents = this.win.webContents);
    hidden.add(wc);
    wc.once("destroyed", () => hidden.delete(wc));
    wc.setAudioMuted(true);
    wc.setWindowOpenHandler(() => ({ action: "deny" }));
    this.close = () => { if (!this.win.isDestroyed()) this.win.destroy(); };
    signal.addEventListener("abort", this.close, { once: true });
  }

  async send(method, params) {
    this.signal.throwIfAborted();
    let late;
    try {
      return await Promise.race([this.contents.debugger.sendCommand(method, params), new Promise((_, no) => { late = setTimeout(no, 60_000, new Trouble("The page does not answer any more.")); })]);
    } finally {
      clearTimeout(late);
      this.signal.throwIfAborted();
    }
  }

  async js(code) {
    const r = await this.send("Runtime.evaluate", { expression: code, awaitPromise: true, returnByValue: true });
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
    return r.result.value;
  }
  call = (fn, ...args) => this.js(`(${fn})(${args.map((a) => JSON.stringify(a)).join(", ")})`);

  async start(film) {
    await this.contents.loadURL("about:blank");
    const d = this.contents.debugger;
    d.attach("1.3");
    d.on("message", (_, method, p) => {
      if (method === "Network.requestWillBeSent" && !/^(data|blob):/.test(p.request.url)) this.#busy.set(p.requestId, Date.now());
      else if (method === "Network.loadingFinished" || method === "Network.loadingFailed") this.#busy.delete(p.requestId), this.#slow.delete(p.requestId);
      // An answer that has no end, as many tools use to tell the page of changes.
      else if (method === "Network.responseReceived" && p.type === "EventSource") this.#busy.delete(p.requestId);
    });
    await this.send("Network.enable");
    await this.send("Page.enable");
    await this.send("Page.setBypassCSP", { enabled: true });
    await this.send("Emulation.setScrollbarsHidden", { hidden: true });
    await this.resize(this.height);
    if (film) await this.send("Page.addScriptToEvaluateOnNewDocument", { source: `(${clock})()` });
    return this;
  }

  resize(height) {
    this.shown = height;
    return this.send("Emulation.setDeviceMetricsOverride", { width: this.width, height, deviceScaleFactor: this.scale, mobile: false });
  }

  /** Waits until everything that the page asked for is there. A request that takes very long is not waited for again. */
  async quiet(still = 500, most = 10_000) {
    const from = Date.now();
    let since = Date.now();
    for (;;) {
      this.signal.throwIfAborted();
      const open = [...this.#busy].filter(([id]) => !this.#slow.has(id));
      if (open.length) since = Date.now();
      if (Date.now() - since >= still) return;
      if (Date.now() - from > most) return void open.forEach(([id]) => this.#slow.add(id));
      await wait(open.length ? 20 : Math.max(5, Math.min(50, still)));
    }
  }

  async open({ address, path: name }, film) {
    if (this.shown !== this.height) await this.resize(this.height);
    this.#busy.clear();
    let late;
    const loaded = this.contents.loadURL(address).catch((e) => {
      this.signal.throwIfAborted();
      if (e.code !== "ERR_ABORTED") throw new Trouble(`${name} does not load. Does the app still run?`); // aborted: it went on to another page by itself
    });
    await Promise.race([loaded, new Promise((ok) => { late = setTimeout(ok, 30_000); })]);
    clearTimeout(late);
    this.signal.throwIfAborted();
    await this.quiet();
    if (originOf(this.contents.getURL()) !== this.origin) throw new Trouble(`${name} leads away from the app, so there is nothing to export.`);
    await this.call(async (overlays, scroll) => {
      const rest = (ms) => new Promise((ok) => setTimeout(ok, ms));
      const style = new CSSStyleSheet();
      style.replaceSync(`${overlays} { display: none !important }`);
      document.adoptedStyleSheets = [...document.adoptedStyleSheets, style];
      if (!scroll) return;
      // What comes only when it is reached: pictures, and parts that appear.
      const most = Math.min(document.documentElement.scrollHeight, 60_000);
      for (let y = innerHeight / 2; y < most; y += innerHeight * 0.7) {
        scrollTo({ top: y, behavior: "instant" });
        await rest(30);
      }
      scrollTo({ top: 0, behavior: "instant" });
      await rest(30);
    }, tools({}).overlays, !film);
    await this.quiet(film ? 50 : 200, 5000);
    await this.js(`Promise.race([Promise.all([document.fonts.ready, ...[...document.images].map((i) => i.decode().catch(() => {}))]).then(() => 1)${film ? "" : ", new Promise((ok) => setTimeout(ok, 5000))"}])`);
    if (!film) await this.js("for (const a of document.getAnimations()) if (a.timeline === document.timeline && a.playState === 'running' && isFinite(a.effect?.getComputedTiming().endTime)) try { a.finish() } catch {}");
  }

  /** Makes room for everything on the page, and returns its height. */
  async whole() {
    const more = await this.call(() => {
      const d = document.documentElement;
      if (Math.max(d.scrollHeight, document.body?.scrollHeight ?? 0) > innerHeight + 1) return 0;
      // Many apps keep the page as high as the window, and scroll a part in the middle.
      let most = 0;
      for (const e of document.querySelectorAll("body *")) {
        if (e.clientHeight < innerHeight * 0.6 || e.clientWidth < innerWidth * 0.5 || e.scrollHeight <= e.clientHeight + 1) continue;
        if (/auto|scroll/.test(getComputedStyle(e).overflowY)) most = Math.max(most, e.scrollHeight - e.clientHeight);
      }
      return most;
    });
    if (more) {
      await this.resize(Math.min(this.height + more, 30_000));
      await this.quiet(200, 3000);
    }
    return this.call(() => Math.ceil(Math.max(innerHeight, document.documentElement.scrollHeight)));
  }

  /** Where an element is on the page. It must still be what the person chose. */
  async find({ place, tag }) {
    const r = await this.call((way, tag) => {
      let e = document.documentElement;
      for (const i of way) e = e?.children[i];
      if (e?.localName !== tag) return null;
      const b = e.getBoundingClientRect();
      const [x, y] = [Math.round(b.left + scrollX), Math.round(b.top + scrollY)];
      return { x, y, width: Math.round(b.right + scrollX) - x, height: Math.round(b.bottom + scrollY) - y };
    }, place, tag);
    if (!r) throw new Trouble("The chosen element is not there when the page opens again. Choose the whole page, or take the picture from the canvas.");
    if (r.width < 1 || r.height < 1) throw new Trouble("The chosen element has no size.");
    return r;
  }

  async picture(r) {
    const s = this.scale;
    if (r.width * s * r.height * s > MOST) throw new Trouble(`This is ${Math.round(r.height)} pixels high, too much for ${s}x. Choose a smaller size.`);
    const take = async (y, height) => Buffer.from((await this.send("Page.captureScreenshot", { format: "png", clip: { x: r.x, y, width: r.width, height, scale: 1 }, captureBeyondViewport: true })).data, "base64");
    const step = Math.floor(TILE / s);
    if (r.height <= step) return take(r.y, r.height);
    const parts = [];
    for (let y = 0; y < r.height; y += step) parts.push(nativeImage.createFromBuffer(await take(r.y + y, Math.min(step, r.height - y))).toBitmap());
    return nativeImage.createFromBitmap(Buffer.concat(parts), { width: r.width * s, height: r.height * s }).toPNG();
  }

  /** A bar that stays at the bottom of the window belongs to the end of the page. */
  lower = (height) => this.call((height) => {
    for (const e of document.querySelectorAll("body *")) {
      if (getComputedStyle(e).position !== "fixed") continue;
      const b = e.getBoundingClientRect();
      if (b.height && b.top > innerHeight / 2 && b.bottom > innerHeight - 40 && b.bottom <= innerHeight + 1) e.style.translate = `0 ${height - innerHeight}px`;
    }
  }, height);
}

/** Names for files, from the paths of pages. */
function names(pages) {
  const used = new Set();
  return pages.map((p) => {
    const plain = p.path.replace(/[[\].]/g, "").split("/").filter(Boolean).join("-").replace(/[^\p{L}\p{N}_-]+/gu, "-").slice(0, 80) || "home";
    let name = plain;
    for (let i = 2; used.has(name.toLowerCase()); i++) name = `${plain}-${i}`;
    used.add(name.toLowerCase());
    return name;
  });
}

const parts = (list) => Buffer.concat(list.flatMap((b) => {
  const n = Buffer.alloc(4);
  n.writeUInt32BE(b.length);
  return [n, b];
}));

/**
 * @param {{ kind: "png" | "pdf" | "video" | "zip" | "code", pages: { address: string, path: string }[], element?: { place: number[], tag: string },
 *           width: number, height: number, scale: number, whole: boolean, seconds: number, fps: number }} job
 * @param {{ origin: string, core: { origin: string, secret: string }, signal: AbortSignal, tell: (done: number, total: number) => void,
 *           fetch: typeof fetch, save: (name: string, data: Buffer) => Promise<void> }} on  save: called once for each file
 */
export async function make(job, on) {
  const { origin, core, signal, tell } = on;
  const join = async (what, body) => {
    const r = await fetch(`${core.origin}/live/export/${what}`, { method: "POST", body, headers: { "X-Weft-Secret": core.secret }, signal });
    if (!r.ok) throw new Error(await r.text());
    return Buffer.from(await r.arrayBuffer());
  };
  const film = job.kind === "video";
  const page = await new Page({ width: job.width, height: job.height, scale: job.kind === "png" || film ? job.scale : 1, origin, signal }).start(film);
  const files = names(job.pages);
  const total = job.pages.length;
  try {
    if (job.kind === "code") {
      await page.open(job.pages[0]);
      const texts = await sheetTexts(page, on);
      const r = await page.js(`(${element})((${tools})(${JSON.stringify(texts)}), ${JSON.stringify(job.element.place)}, ${JSON.stringify(job.element.tag)})`);
      if (!r) await page.find(job.element);
      if (r?.no) throw new Trouble(r.no);
      return r;
    }
    if (job.kind === "zip") return await on.save(null, await plainFiles(page, job, on, files));
    if (film) return await on.save(null, await record(page, job, on, join));
    const sheets = [];
    for (const [i, p] of job.pages.entries()) {
      tell(i, total);
      await page.open(p);
      if (job.element) await page.find(job.element); // before the page changes its size
      const height = job.element || job.kind === "pdf" || job.whole ? await page.whole() : job.height;
      if (job.kind === "pdf") {
        sheets.push(await print(page, job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height }, height));
        continue;
      }
      if (!job.element && height > page.shown) await page.lower(height);
      await on.save(files[i], await page.picture(job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height }));
    }
    tell(total, total);
    if (job.kind === "pdf") await on.save(null, await join("pdf", parts(sheets)));
  } finally {
    signal.removeEventListener("abort", page.close);
    page.close();
  }
}

/** Prints a part of a page on one sheet of its size, as it looks on the screen. */
async function print(page, r, whole) {
  await page.send("Emulation.setEmulatedMedia", { media: "screen" });
  // On paper, "the height of the window" means the sheet. It has to stay what it was.
  await page.js(`(${(kit) => {
    const px = (v) => v.replace(/(-?[\d.]+)([dsl]?)vh\b/g, (_, n) => `${(n * innerHeight) / 100}px`);
    const fix = (style) => {
      for (const p of [...style]) {
        const v = style.getPropertyValue(p);
        if (/\d[dsl]?vh\b/.test(v)) style.setProperty(p, px(v), style.getPropertyPriority(p));
      }
    };
    const walk = (rules) => {
      for (const x of rules) {
        if (x.style && !(x instanceof CSSFontFaceRule)) fix(x.style);
        if (x.cssRules) walk(x.cssRules);
        else if (x.styleSheet) try { walk(x.styleSheet.cssRules); } catch { /* of another site */ }
      }
    };
    for (const s of kit.sheets()) walk(s.rules);
    for (const e of document.querySelectorAll('[style*="vh"]')) fix(e.style);
  }})((${tools})({}))`);
  if (r.x || r.y || r.width < page.width) {
    // Only an element: the page is moved, and the sheet is cut to the part where it is.
    await page.call((x, y) => {
      document.documentElement.style.setProperty("overflow", "hidden", "important");
      document.body.style.setProperty("translate", `${-x}px ${-y}px`, "important");
    }, r.x, r.y);
  }
  // No reader opens a sheet of more than 200 inches.
  const small = Math.min(1, 19_000 / whole);
  const inch = (n) => ((n + 1) * small) / 96;
  const data = await page.contents.printToPDF({ printBackground: true, pageSize: { width: inch(page.width), height: inch(whole) }, margins: { top: 0, bottom: 0, left: 0, right: 0 }, scale: small, pageRanges: "1" });
  page.signal.throwIfAborted();
  await page.send("Emulation.setEmulatedMedia", { media: "" });
  const size = Buffer.alloc(8);
  size.writeUInt32BE(Math.round(r.width * small * 75), 0); // points, times a hundred
  size.writeUInt32BE(Math.round(r.height * small * 75), 4);
  return Buffer.concat([size, data]);
}

/** Takes a film picture by picture, so it is smooth on any computer. */
async function record(page, job, { signal, tell }, join) {
  const { fps } = job;
  const count = Math.round(job.seconds * fps);
  const encoder = new BrowserWindow({ show: false, webPreferences: { nodeIntegration: false, contextIsolation: true, sandbox: true, backgroundThrottling: false } });
  const stop = () => { if (!encoder.isDestroyed()) encoder.destroy(); };
  signal.addEventListener("abort", stop, { once: true });
  hidden.add(encoder.webContents);
  const js = async (code) => {
    signal.throwIfAborted();
    return encoder.webContents.executeJavaScript(code);
  };
  try {
    await encoder.loadFile(path.join(here, "encoder.html"));
    tell(0, count);
    await page.open(job.pages[0], true);
    const r = job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height: job.height };
    const [width, height] = [r.width, r.height].map((n) => Math.floor((n * job.scale) / 2) * 2);
    if (width < 2 || height < 2) throw new Trouble("The chosen element is too small for a film.");
    if (width * height > 3840 * 2400) throw new Trouble("This is too large for a film. Choose 1x.");
    const codec = await js(`start(${width}, ${height}, ${fps})`);
    if (!codec) throw new Trouble("This computer can't make films of this size. Choose 1x.");
    for (let i = 0; i < count; i++) {
      if (i) {
        await page.js(`weftStep(${1000 / fps})`);
        await page.quiet(0, 3000);
      }
      const { data } = await page.send("Page.captureScreenshot", { format: "jpeg", quality: 95, clip: { ...r, scale: 1 }, captureBeyondViewport: Boolean(job.element) });
      await js(`add("${data}", ${Math.round((i * 1e6) / fps)}, ${i % (fps * 2) === 0})`);
      tell(i + 1, count);
    }
    const chunks = (await js("finish()")).map((c) => {
      const head = Buffer.alloc(9);
      head[0] = c.key ? 1 : 0;
      head.writeBigUInt64BE(BigInt(c.at), 1);
      return Buffer.concat([head, Buffer.from(c.data, "base64")]);
    });
    return await join(`webm?${new URLSearchParams({ width, height, fps, codec })}`, parts(chunks));
  } finally {
    signal.removeEventListener("abort", stop);
    hidden.delete(encoder.webContents);
    stop();
  }
}

const styleText = async (get, url) => {
  try {
    const r = await get(url);
    return r.ok ? await r.text() : "";
  } catch {
    return "";
  }
};

/** Style sheets of other sites, which the page may use but not read. */
async function sheetTexts(page, on) {
  const closed = await page.call(() => [...document.styleSheets].filter((s) => {
    try {
      return !s.cssRules;
    } catch {
      return true;
    }
  }).map((s) => s.href).filter(Boolean));
  return Object.fromEntries(await Promise.all(closed.map(async (u) => [u, await styleText(on.fetch, u)])));
}

/** The pages as plain files in a ZIP, with their pictures, fonts and styles. */
async function plainFiles(page, job, on, titles) {
  const out = new Map(); // name in the ZIP -> its bytes
  const got = new Map(); // address -> name, or "" if it can't be had
  let size = 0;
  const put = (url, data, end) => {
    const base = decodeURIComponent(new URL(url).pathname.split("/").at(-1) || "file").replace(/[^\p{L}\p{N}._-]+/gu, "-").replace(/^\.+/, "").slice(-80);
    const [, stem, ext] = /^(.*?)(\.[a-z0-9]{1,8})?$/i.exec(base);
    let name = `assets/${stem || "file"}${end || ext || ""}`;
    for (let i = 2; out.has(name); i++) name = `assets/${stem || "file"}-${i}${end || ext || ""}`;
    out.set(name, data);
    size += data.length;
    if (size > 500e6) throw new Trouble("The pages have more than 500 MB of files. Export fewer pages.");
    return name;
  };
  const kinds = { "image/png": ".png", "image/jpeg": ".jpg", "image/svg+xml": ".svg", "image/webp": ".webp", "image/avif": ".avif", "image/gif": ".gif", "image/x-icon": ".ico", "font/woff2": ".woff2", "video/mp4": ".mp4", "video/webm": ".webm" };
  const file = async (url, kind) => {
    const clean = url.replace(/#.*$/, "");
    if (!/^https?:/.test(clean)) return "";
    if (got.has(clean)) return got.get(clean);
    got.set(clean, "");
    try {
      const r = await on.fetch(clean, { signal: on.signal });
      if (!r.ok) return "";
      const type = (r.headers.get("content-type") ?? "").split(";")[0];
      let data = Buffer.from(await r.arrayBuffer());
      if (kind === "style") {
        // What a sheet names is looked for from where the sheet was.
        const text = data.toString("utf8");
        let css = "";
        let at = 0;
        for (const m of text.matchAll(/(@import\s+)(?:url\(\s*)?(["']?)([^"')\s;]+)\2\s*\)?|url\(\s*(["']?)([^"')]+)\4\s*\)/g)) {
          const inner = m[3] ?? m[5];
          css += text.slice(at, m.index);
          at = m.index + m[0].length;
          if (/^(data:|#|blob:|about:)/i.test(inner)) css += m[0];
          else {
            const full = new URL(inner, clean).href;
            const name = await file(full, m[1] ? "style" : "file");
            const to = JSON.stringify(name ? `${name.slice("assets/".length)}${/#.*$/.exec(full)?.[0] ?? ""}` : full);
            css += m[1] ? `@import ${to}` : `url(${to})`;
          }
        }
        data = Buffer.from(css + text.slice(at));
      }
      const ext = kind === "style" ? ".css" : /\.[a-z0-9]{2,5}$/i.test(new URL(clean).pathname) ? "" : (kinds[type] ?? "");
      got.set(clean, put(clean, data, ext));
    } catch (e) {
      on.signal.throwIfAborted();
      if (e instanceof Trouble) throw e;
    }
    return got.get(clean);
  };
  const plain = (u) => u.replace(/[?#].*$/, "").replace(/(.)\/$/, "$1");
  const homes = new Map(job.pages.map((p, i) => [plain(p.address), `${titles[i] === "home" ? "index" : titles[i]}.html`]));
  const total = job.pages.length;
  for (const [i, p] of job.pages.entries()) {
    on.tell(i, total);
    await page.open(p);
    const texts = await sheetTexts(page, on);
    const { html, list } = await page.js(`(${wholePage})((${tools})(${JSON.stringify(texts)}))`);
    const to = [];
    for (const x of list) {
      if (x.kind === "page") to.push(homes.has(plain(x.url)) ? homes.get(plain(x.url)) + (/#.*$/.exec(x.url)?.[0] ?? "") : x.url);
      else to.push((await file(x.url, x.kind)) ? (await file(x.url, x.kind)) + (/#.*$/.exec(x.url)?.[0] ?? "") : x.url);
    }
    out.set(homes.get(plain(p.address)), Buffer.from(html.replace(/\u0001(\d+)\u0001/g, (_, n) => to[n].replace(/&/g, "&amp;").replace(/"/g, "&quot;"))));
  }
  on.tell(total, total);
  return zip([...out].map(([name, data]) => ({ name, data })));
}

