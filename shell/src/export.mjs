// Turns pages of the running app into files: pictures, a PDF or a film.
//
// Each page is opened again in a window that nobody sees. It shares the sign-in with the canvas, so it shows the same,
// and the canvas does not move meanwhile.
import { BrowserWindow, nativeImage, session } from "electron";
import { readFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { clock } from "./clock.mjs";
import { originOf } from "./guard.mjs";
import { stack } from "./stack.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
const hidden = new Set();
/** Whether this is a page that nobody sees. */
export const isHidden = (contents) => hidden.has(contents);

const TILE = 8000; // the most pixels of one picture; larger ones are put together
const MOST = 120e6; // pixels of a whole picture
// What development servers put on top of a page.
const OVERLAYS = "nextjs-portal, vite-error-overlay, astro-dev-toolbar, nuxt-devtools-frame, [data-nextjs-toast], #webpack-dev-server-client-overlay";

/** Says something that the person can do something about. */
export class Trouble extends Error {}

const clamp = (v, min, max, fallback) => (Number.isFinite(Number(v)) ? Math.min(max, Math.max(min, Number(v))) : fallback);
const normalizeScale = (v) => (Number.isFinite(Number(v)) && Number(v) >= 2 ? 2 : 1);
function timeoutSignal(ms, parent) {
  const ac = new AbortController();
  const onParent = () => ac.abort(parent.reason ?? new Trouble("The capture was stopped."));
  if (parent) {
    if (parent.aborted) onParent();
    else parent.addEventListener("abort", onParent, { once: true });
  }
  const timer = setTimeout(() => ac.abort(new Trouble("The page capture timed out.")), ms);
  timer.unref?.();
  return {
    signal: ac.signal,
    done() {
      clearTimeout(timer);
      parent?.removeEventListener("abort", onParent);
    },
  };
}

class Page {
  #busy = new Map(); // requests that are on their way
  #slow = new Set(); // those that nobody waits for any more
  #blocked = false;

  constructor({ width, height, scale, origin, signal }) {
    signal.throwIfAborted();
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
    const keepOrigin = (e) => {
      if (!e.isMainFrame || e.url === "about:blank") return;
      if (!this.origin || originOf(e.url) !== this.origin) {
        this.#blocked = true;
        e.preventDefault();
      }
    };
    wc.on("will-navigate", keepOrigin);
    wc.on("will-redirect", keepOrigin);
    this.close = () => {
      if (this.win.isDestroyed()) return;
      try {
        if (this.contents.debugger.isAttached()) this.contents.debugger.detach();
      } catch { /* already detached */ }
      if (!this.win.isDestroyed()) this.win.destroy();
    };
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

  /** drawn: artboards of a design. They come as text and load nothing, so their own rules must hold. */
  async start(film, drawn = false) {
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
    if (!drawn) await this.send("Page.setBypassCSP", { enabled: true });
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

  async open({ address, path: name }, film, scroll = !film) {
    if (this.shown !== this.height) await this.resize(this.height);
    this.#busy.clear();
    this.#blocked = false;
    let late;
    const loaded = this.contents.loadURL(address).catch((e) => {
      if (this.signal.aborted) return;
      if (e.code !== "ERR_ABORTED") throw new Trouble(`${name} does not load. Does the app still run?`); // aborted: it went on to another page by itself
    });
    await Promise.race([loaded, new Promise((ok) => { late = setTimeout(ok, 30_000); })]);
    clearTimeout(late);
    this.signal.throwIfAborted();
    await this.quiet();
    if (this.#blocked || originOf(this.contents.getURL()) !== this.origin) throw new Trouble(`${name} leads away from the app, so there is nothing to export.`);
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
    }, OVERLAYS, scroll);
    await this.quiet(film ? 50 : 200, 5000);
    await this.js(`Promise.race([Promise.all([document.fonts.ready, ...[...document.images].map((i) => i.decode().catch(() => {}))]).then(() => 1)${film ? "" : ", new Promise((ok) => setTimeout(ok, 5000))"}])`);
    if (!film) await this.js("for (const a of document.getAnimations()) if (a.timeline === document.timeline && a.playState === 'running' && isFinite(a.effect?.getComputedTiming().endTime)) try { a.finish() } catch {}");
  }

  /** Shows an artboard of a design, and makes the page as large as it is. */
  async draw({ html, path: name }) {
    await this.contents.loadURL("about:blank");
    const { frameTree } = await this.send("Page.getFrameTree");
    await this.send("Page.setDocumentContent", { frameId: frameTree.frame.id, html });
    await this.quiet(50, 5000);
    await this.js("Promise.race([Promise.all([document.fonts.ready, ...[...document.images].map((i) => i.decode().catch(() => {}))]).then(() => 1), new Promise((ok) => setTimeout(ok, 5000))])");
    const r = await this.call(() => { const b = document.querySelector("[data-board]")?.getBoundingClientRect(); return b && [Math.ceil(b.width), Math.ceil(b.height)]; });
    if (!r?.[0] || !r[1]) throw new Trouble(`${name} has no size.`);
    this.width = Math.min(r[0], 20_000);
    await this.resize(Math.min(r[1], 30_000));
    return { x: 0, y: 0, width: this.width, height: this.shown };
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
    return this.call(() => Math.ceil(Math.max(innerHeight, document.documentElement.scrollHeight, document.body?.scrollHeight ?? 0)));
  }

  /** Finds an element by CSS selector (piercing open shadow roots) and returns its document rect. */
  async findSelector(selector) {
    const r = await this.call(async (sel) => {
      const find = (root) => {
        try {
          const direct = root.querySelector(sel);
          if (direct) return direct;
        } catch {
          return { __invalid: true };
        }
        const stack = [{ node: root, depth: 0 }];
        let visited = 0;
        while (stack.length && visited < 10_000) {
          const { node, depth } = stack.pop();
          const kids = node.children || [];
          for (let i = kids.length - 1; i >= 0; i--) {
            const el = kids[i];
            visited++;
            if (visited >= 10_000) break;
            if (el.shadowRoot && depth < 6) {
              const hit = el.shadowRoot.querySelector(sel);
              if (hit) return hit;
              stack.push({ node: el.shadowRoot, depth: depth + 1 });
            }
            if (el.children?.length) stack.push({ node: el, depth });
          }
        }
        return null;
      };
      const el = find(document);
      if (el?.__invalid) return { invalid: true };
      if (!el) return null;
      el.scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
      await new Promise((ok) => setTimeout(ok, 50));
      const b = el.getBoundingClientRect();
      const x = Math.max(0, Math.round(b.left + scrollX));
      const y = Math.max(0, Math.round(b.top + scrollY));
      return { x, y, width: Math.round(b.right + scrollX) - x, height: Math.round(b.bottom + scrollY) - y };
    }, String(selector));
    if (r?.invalid) throw new Trouble(`Invalid selector: ${selector}`);
    if (!r) throw new Trouble(`Element not found: ${selector}`);
    if (r.width < 1 || r.height < 1) throw new Trouble(`Element has no visible size: ${selector}`);
    return r;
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
    // A window that nobody sees falls asleep, and needs a second to wake up for a picture. As long as somebody might watch, it does not.
    await this.send("Page.startScreencast", { format: "jpeg", quality: 1, maxWidth: 8, maxHeight: 8, everyNthFrame: 1_000_000 });
    try {
      return await this.#take(r);
    } finally {
      if (!this.signal.aborted && !this.win.isDestroyed()) {
        await this.send("Page.stopScreencast").catch(() => {});
      }
    }
  }
  async #take(r) {
    const s = this.scale;
    if (r.width * s * r.height * s > MOST) throw new Trouble(`This is ${Math.round(r.height)} pixels high, too much for ${s}x. Choose a smaller size.`);
    const take = async (y, height, fast) => Buffer.from((await this.send("Page.captureScreenshot", { format: "png", optimizeForSpeed: fast, clip: { x: r.x, y, width: r.width, height, scale: 1 }, captureBeyondViewport: true })).data, "base64");
    const step = Math.floor(TILE / s);
    if (r.height <= step) return take(r.y, r.height, false);
    // The parts are packed again anyway, so they need not be small.
    const count = Math.ceil(r.height / step);
    const part = (i, fast) => take(r.y + i * step, Math.min(step, r.height - i * step), fast);
    const whole = await stack(count, (i) => part(i, true));
    if (whole) return whole;
    const list = [];
    for (let i = 0; i < count; i++) list.push(nativeImage.createFromBuffer(await part(i, false)).toBitmap());
    return nativeImage.createFromBitmap(Buffer.concat(list), { width: r.width * s, height: r.height * s }).toPNG();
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
 * @param {{ kind: "png" | "pdf" | "video", pages: { address: string, path: string }[], element?: { place: number[], tag: string },
 *           width: number, height: number, scale: number, whole: boolean, seconds: number, fps: number }} job
 * @param {{ origin: string, core: { origin: string, secret: string }, signal: AbortSignal, tell: (done: number, total: number) => void,
 *           save: (name: string, data: Buffer) => Promise<void> }} on  save: called once for each file
 */
export async function make(job, on) {
  const { origin, core, signal, tell } = on;
  const join = async (what, body) => {
    const r = await fetch(`${core.origin}/live/export/${what}`, { method: "POST", body, headers: { "X-Weft-Secret": core.secret }, signal });
    if (!r.ok) throw new Error(await r.text());
    return Buffer.from(await r.arrayBuffer());
  };
  const film = job.kind === "video";
  const make = () => new Page({ width: job.width, height: job.height, scale: job.kind === "png" || film ? job.scale : 1, origin, signal }).start(film, job.pages.every((p) => p.html));
  const files = names(job.pages);
  const total = job.pages.length;
  // Most of the time goes by waiting for a page to come to rest. So several are open side by side.
  // Very sharp pictures of long pages take a lot of memory each.
  const lanes = Math.min(total, job.kind === "png" && job.scale > 2 ? 1 : 3);
  const open = [];
  const sheets = [];
  let next = 0;
  let done = 0;
  let over = false;
  const lane = async () => {
    const page = await make();
    open.push(page);
    while (next < total && !over) {
      const i = next++;
      const p = job.pages[i];
      if (p.html) {
        const r = await page.draw(p);
        if (job.kind === "pdf") sheets[i] = await print(page, r, r.height);
        else await on.save(files[i], await page.picture(r));
      } else {
        await page.open(p);
        if (job.element) await page.find(job.element); // before the page changes its size
        const height = job.element || job.kind === "pdf" || job.whole ? await page.whole() : job.height;
        if (job.kind === "pdf") sheets[i] = await print(page, job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height }, height);
        else {
          if (!job.element && height > page.shown) await page.lower(height);
          await on.save(files[i], await page.picture(job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height }));
        }
      }
      tell(++done, total);
    }
  };
  try {
    if (film) { open.push(await make()); return await on.save(null, await record(open[0], job, on, join)); }
    tell(0, total);
    // One that fails ends the others. Only when all have ended are their windows closed, so that none is left behind.
    const ends = await Promise.allSettled(Array.from({ length: lanes }, () => lane().catch((e) => { over = true; throw e; })));
    const failed = ends.find((e) => e.status === "rejected");
    if (failed) throw failed.reason;
    if (job.kind === "pdf") await on.save(null, await join("pdf", parts(sheets)));
  } finally {
    for (const page of open) { signal.removeEventListener("abort", page.close); page.close(); }
  }
}

/** A picture of one artboard, for an agent. */
export async function pictureOf(html, name, scale = 1) {
  const s = normalizeScale(scale);
  const { signal, done } = timeoutSignal(s > 1 ? 30_000 : 20_000);
  const page = new Page({ width: 1200, height: 800, scale: s, origin: "", signal });
  try {
    await page.start(false, true);
    const r = await page.draw({ html, path: name });
    const width = Math.max(1, Math.min(r.width, 4000));
    const height = Math.max(1, Math.min(r.height, 8000, Math.floor(MOST / (width * s * s))));
    return await page.picture({ ...r, width, height });
  } finally {
    done();
    signal.removeEventListener("abort", page.close);
    page.close();
  }
}

/**
 * Takes a headless PNG picture of a page without touching the visible canvas.
 * @param {{
 *   url: string,
 *   viewport?: { width?: number, height?: number },
 *   fullPage?: boolean,
 *   selector?: string,
 *   rect?: { x: number, y: number, width: number, height: number },
 *   scale?: number,
 *   origin?: string,
 *   signal?: AbortSignal,
 *   timeoutMs?: number,
 * }} opts
 * @returns {Promise<Buffer>}
 */
export async function capturePage({
  url,
  viewport,
  fullPage = false,
  selector,
  rect,
  scale = 1,
  origin,
  signal: parentSignal,
  timeoutMs = 30_000,
}) {
  const parsed = URL.parse(String(url ?? ""));
  if (!parsed || !/^https?:$/.test(parsed.protocol)) throw new Trouble("That is not a valid page address.");
  const targetOrigin = origin || parsed.origin;
  if (!targetOrigin || parsed.origin !== targetOrigin) throw new Trouble("That is not a page of the app that runs in weft.");
  const width = Math.round(clamp(viewport?.width, 200, 4000, 1280));
  const height = Math.round(clamp(viewport?.height, 200, 4000, 800));
  const s = normalizeScale(scale);
  const { signal, done } = timeoutSignal(clamp(timeoutMs, 1000, 120_000, 30_000), parentSignal);
  const page = new Page({ width, height, scale: s, origin: targetOrigin, signal });
  try {
    await page.start(false, false);
    await page.open({ address: parsed.href, path: parsed.pathname + parsed.search }, false, Boolean(fullPage));
    let captureRect;
    if (rect && typeof rect === "object") {
      const nums = [rect.x, rect.y, rect.width, rect.height].map(Number);
      if (!nums.every(Number.isFinite)) throw new Trouble("The chosen area is not valid.");
      const x = Math.max(0, Math.round(nums[0]));
      const y = Math.max(0, Math.round(nums[1]));
      const w = Math.round(nums[2]);
      const h = Math.round(nums[3]);
      if (w < 1 || h < 1) throw new Trouble("The chosen area has no size.");
      captureRect = { x, y, width: w, height: h };
    } else if (typeof selector === "string" && selector.trim()) {
      captureRect = await page.findSelector(selector.trim());
    } else if (fullPage) {
      const fullHeight = Math.min(await page.whole(), 30_000);
      if (fullHeight > page.shown) await page.lower(fullHeight);
      captureRect = { x: 0, y: 0, width, height: fullHeight };
    } else {
      captureRect = { x: 0, y: 0, width, height };
    }
    return await page.picture(captureRect);
  } finally {
    done();
    signal.removeEventListener("abort", page.close);
    page.close();
  }
}

/** Prints a part of a page on one sheet of its size, as it looks on the screen. */
async function print(page, r, whole) {
  await page.send("Emulation.setEmulatedMedia", { media: "screen" });
  // On paper, "the height of the window" means the sheet. It has to stay what it was.
  await page.call(() => {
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
    for (const s of [...document.styleSheets, ...document.adoptedStyleSheets]) if (!s.disabled) try { walk(s.cssRules); } catch { /* of another site */ }
    for (const e of document.querySelectorAll('[style*="vh"]')) fix(e.style);
  });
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

/** The address of the page that makes films. Not a file, as files get more rights in Electron than other pages. */
export const film = { scheme: "weft-film", privileges: { standard: true, secure: true } };

/** Takes a film picture by picture, so it is smooth on any computer. */
async function record(page, job, { signal, tell }, join) {
  const { fps } = job;
  const count = Math.round(job.seconds * fps);
  const own = session.fromPartition("film");
  if (!own.protocol.isProtocolHandled(film.scheme)) own.protocol.handle(film.scheme, async () => new Response(await readFile(path.join(here, "encoder.html")), { headers: { "Content-Type": "text/html" } }));
  const encoder = new BrowserWindow({ show: false, webPreferences: { session: own, nodeIntegration: false, contextIsolation: true, sandbox: true, backgroundThrottling: false } });
  const stop = () => { if (!encoder.isDestroyed()) encoder.destroy(); };
  signal.addEventListener("abort", stop, { once: true });
  hidden.add(encoder.webContents);
  const js = async (code) => {
    signal.throwIfAborted();
    return encoder.webContents.executeJavaScript(code);
  };
  try {
    await encoder.loadURL(`${film.scheme}://film/`);
    tell(0, count);
    await page.open(job.pages[0], true);
    const r = job.element ? await page.find(job.element) : { x: 0, y: 0, width: job.width, height: job.height };
    const [width, height] = [r.width, r.height].map((n) => Math.floor((n * job.scale) / 2) * 2);
    if (width < 2 || height < 2) throw new Trouble("The chosen element is too small for a film.");
    if (width * height > 3840 * 2400) throw new Trouble("This is too large for a film. Choose 1x.");
    const codec = await js(`start(${width}, ${height}, ${fps})`);
    if (!codec) throw new Trouble("This computer can't make films of this size. Choose 1x.");
    await page.js("weftPictures()");
    const going = [];
    for (let i = 0; i < count; i++) {
      if (i) {
        await page.js(`weftStep(${1000 / fps})`);
        await page.quiet(0, 3000);
      }
      const { data } = await page.send("Page.captureScreenshot", { format: "jpeg", quality: 95, clip: { ...r, scale: 1 }, captureBeyondViewport: Boolean(job.element) });
      // Up to so many pictures are on their way into the film while the page goes on.
      const added = js(`add("${data}", ${Math.round((i * 1e6) / fps)}, ${i % (fps * 2) === 0})`);
      added.catch(() => {});
      going.push(added);
      if (going.length >= 4) await going.shift();
      tell(i + 1, count);
    }
    await Promise.all(going);
    const chunks = (await js("finish()")).map((c) => {
      const head = Buffer.alloc(9);
      head[0] = c.key ? 1 : 0;
      head.writeBigUInt64BE(BigInt(c.at), 1);
      const body = typeof c.data === "string"
        ? Buffer.from(c.data, "base64")
        : ArrayBuffer.isView(c.data)
          ? Buffer.from(c.data.buffer, c.data.byteOffset, c.data.byteLength)
          : Buffer.from(c.data);
      return Buffer.concat([head, body]);
    });
    return await join(`webm?${new URLSearchParams({ width, height, fps, codec })}`, parts(chunks));
  } finally {
    signal.removeEventListener("abort", stop);
    hidden.delete(encoder.webContents);
    stop();
  }
}
