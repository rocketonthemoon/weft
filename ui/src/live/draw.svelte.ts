// A design: artboards that the person draws freely, without an app that runs. It is a file of the project that ends in .weft.
//
// The file is an HTML page: each <section data-board="…"> is an artboard. So agents read and change it like any other file,
// git shows what changed, and a browser can open it. The text in the editor's model is the truth. The canvas shows it in a
// frame where no script runs; what the person does there becomes text again. Undo, saving, drafts and the history come with it.
import type { Code } from "./code.svelte.ts";
import { MAX_ZOOM, MIN_ZOOM, zoomAt, type Camera } from "./canvas.ts";
import type { Colour } from "./design.svelte.ts";

export type Tool = "select" | "hand" | "frame" | "box" | "round" | "text";
export interface Rect { x: number; y: number; width: number; height: number }
export type Edge = "" | "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw";
export interface Guide { x?: number; y?: number; from: number; to: number }
type El = HTMLElement;

export const isDesign = (path: string) => /\.weft$/i.test(path);
export const FONTS = ["system-ui", "Arial", "Helvetica Neue", "Georgia", "Times New Roman", "Verdana", "Courier New", "monospace", "serif", "sans-serif"];

const name = (path: string) => path.slice(path.lastIndexOf("/") + 1).replace(/\.weft$/i, "");
const attribute = (s: string) => s.replace(/[&"<>]/g, (c) => `&#${c.charCodeAt(0)};`);
/** The text of a new design. The comment tells an agent what it needs to know. */
export const newDesign = (path: string) => `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<!-- A design made with weft. Each <section data-board="Name"> in the body is an artboard; its left, top, width and height
     place it on the canvas. Inside is plain HTML with inline styles, or classes and variables from the style below.
     data-name names a layer. Scripts never run here. Pictures are files of the project, named from this file's folder. -->
<title>${attribute(name(path))}</title>
<style>
  * { box-sizing: border-box; }
  body { margin: 0; font-family: system-ui, sans-serif; }
  [data-board] { position: absolute; overflow: hidden; contain: layout; background: #ffffff; color: #111111; }
</style>
</head>
<body>
  <section data-board="Artboard 1" style="left: 0px; top: 0px; width: 1440px; height: 900px;"></section>
</body>
</html>
`;

// What could load another site or lead away. Scripts do not run in the frame at all.
const NEVER = "script, iframe, frame, frameset, object, embed, base, meta[http-equiv], portal, fencedframe";
const INLINE = new Set(["b", "strong", "i", "em", "u", "s", "span", "a", "br", "small", "sub", "sup", "code", "mark"]);
const own = (url: string) => !!url && !/^([a-z][a-z\d+.-]*:|\/\/|#)/i.test(url); // a file of the project
const inStyle = /url\(\s*(['"]?)([^'")]+)\1\s*\)/g;
/** The file of the project that a design at path means by url. */
function fileOf(url: string, path: string) {
  let p = url.replace(/[?#].*$/, "");
  try { p = decodeURIComponent(p); } catch { /* as it is */ }
  const parts = p.startsWith("/") ? [] : path.split("/").slice(0, -1);
  for (const s of p.split("/")) if (s === "..") parts.pop(); else if (s && s !== ".") parts.push(s);
  return parts.join("/");
}
const round = (n: number) => Math.round(n * 10) / 10;
export const px = (n: number) => `${round(n)}px`;

export function hex(colour: string): string {
  const m = colour.match(/^rgba?\(([\d.]+), ([\d.]+), ([\d.]+)(?:, ([\d.]+))?\)$/);
  if (!m) return colour;
  if (m[4] === "0") return "transparent";
  return `#${[m[1], m[2], m[3], ...(m[4] ? [String(+m[4] * 255)] : [])].map((n) => Math.round(+n).toString(16).padStart(2, "0")).join("")}`;
}

export class Draw {
  path = $state(""); // the design on the canvas; "" while the app is there
  tool = $state<Tool>("select");
  cam = $state.raw<Camera>({ x: 48, y: 48, z: 0.5 });
  chosen = $state.raw<El[]>([]);
  over = $state.raw<El | null>(null);
  typing = $state.raw<El | null>(null); // its words are being written
  at = $state(0); // grows with everything that moves or changes on the canvas
  boards = $state.raw<El[]>([]);
  left = $state.raw<string[]>([]); // what the file has and weft does not show
  readonly one = $derived(this.chosen.length === 1 ? this.chosen[0] : null);

  #code: Code;
  #project: () => number;
  #frame: HTMLIFrameElement | null = null;
  #rule: CSSStyleDeclaration | null = null;
  #front = "<!doctype html>\n"; // what stands before <html>
  #writing = false;
  #off: (() => void) | null = null;
  #replace: typeof import("./editor.ts").replace | null = null;
  #pictures = new Map<string, string>(); // file -> address in this window
  #files = new Map<string, string>(); // address in this window -> as the design names it
  #asked = new Set<string>();
  #cams = new Map<string, Camera>();
  #fresh = false; // the design was just opened, so all of it is shown

  constructor(on: { code: Code; project: () => number }) {
    this.#code = on.code;
    this.#project = on.project;
  }

  get doc(): Document | null { return this.#frame?.contentDocument ?? null; }
  get #model() { return this.#code.held(this.path)?.model; }
  get locked() { const t = this.#code.tabs.find((x) => x.path === this.path); return !t || !!t.no; }

  /** Shows a design on the canvas. */
  async open(path: string) {
    const [shown, before] = [this.#code.shown, this.#code.path];
    await this.#code.open(path);
    if (!this.#code.tabs.some((t) => t.path === path)) return;
    this.#code.shown = shown; // the canvas shows it, so its text stays where it was
    if (shown && before) this.#code.path = before;
    this.#replace = (await import("./editor.ts")).replace;
    if (this.path === path) return;
    this.close();
    this.path = path;
    this.#fresh = !this.#cams.has(path);
    if (!this.#fresh) this.look(this.#cams.get(path)!);
    this.read();
  }
  /** The app is on the canvas again. The design stays open as a file. */
  close() {
    if (this.path) {
      this.#cams.set(this.path, this.cam);
      const t = this.#code.tabs.find((x) => x.path === this.path);
      if (t?.dirty && !t.state && !t.no) this.#code.save(t.path).catch(() => {}); // else it stays open as not saved
    }
    this.#off?.();
    this.#off = null;
    this.path = "";
    this.tool = "select";
    this.typing = this.over = null;
    this.chosen = this.boards = [];
    for (const url of this.#pictures.values()) URL.revokeObjectURL(url);
    this.#pictures.clear();
    this.#files.clear();
    this.#asked.clear();
  }

  /** The frame that shows the design is there. */
  attach(frame: HTMLIFrameElement) {
    this.#frame = frame;
    const w = frame.contentWindow as (Window & typeof globalThis) | null;
    const d = frame.contentDocument;
    if (!w || !d) return;
    // Rules of the canvas that never come into the file.
    const sheet = new w.CSSStyleSheet();
    sheet.replaceSync("body { position: absolute !important; left: 0 !important; top: 0 !important; width: 0 !important; height: 0 !important; margin: 0 !important; overflow: visible !important; transform-origin: 0 0 !important; } html { overflow: hidden !important; } html, body { background: none !important; }");
    d.adoptedStyleSheets = [sheet];
    this.#rule = (sheet.cssRules[0] as CSSStyleRule).style;
    this.look(this.cam);
    this.read();
  }
  detach() { this.#frame = this.#rule = null; }

  look(cam: Camera) {
    this.cam = cam;
    this.#rule?.setProperty("transform", `translate(${cam.x}px, ${cam.y}px) scale(${cam.z})`, "important");
    this.at++;
  }
  zoom(factor: number, x: number, y: number) { this.look(zoomAt(this.cam, factor, x, y)); }
  /** Shows these elements, or all of the design. */
  fit(list: El[] = this.boards) {
    const f = this.#frame;
    const all = this.around(list);
    if (!f || !f.clientWidth || !all) return;
    const c = this.cam;
    const [x, y, w, h] = [(all.x - c.x) / c.z, (all.y - c.y) / c.z, all.width / c.z, all.height / c.z];
    const m = Math.min(f.clientWidth, f.clientHeight) < 500 ? 24 : 56;
    const z = Math.min(MAX_ZOOM, 1, Math.max(MIN_ZOOM, Math.min((f.clientWidth - 2 * m) / w, (f.clientHeight - 2 * m - 24) / h)));
    this.look({ z, x: (f.clientWidth - w * z) / 2 - x * z, y: (f.clientHeight - 24 - h * z) / 2 - y * z });
  }

  // Between the text and the canvas.

  /** Shows the text as it is now. What was chosen stays chosen. */
  read() {
    const d = this.doc;
    const model = this.#model;
    if (!d || !model || !this.#rule) return;
    if (!this.#off) {
      const s = model.onDidChangeContent(() => { if (!this.#writing) this.read(); });
      this.#off = () => s.dispose();
    }
    const ways = this.chosen.map((e) => this.#way(e));
    const text = model.getValue();
    const start = text.search(/<html[\s>]/i);
    this.#front = start > 0 ? text.slice(0, start) : "<!doctype html>\n";
    const page = new DOMParser().parseFromString(text, "text/html");
    const never = [...page.querySelectorAll(NEVER)];
    this.left = [...new Set(never.map((e) => e.localName))];
    for (const e of never) e.remove();
    this.#fill(page);
    this.typing = this.over = null;
    d.documentElement.replaceWith(d.importNode(page.documentElement, true));
    this.#survey();
    this.chosen = ways.map((w) => this.#there(w)).filter((e): e is El => !!e);
    if (this.#fresh && this.boards.length && this.#frame!.clientWidth) {
      this.#fresh = false;
      this.fit();
    }
  }
  #survey() {
    this.boards = [...(this.doc?.body?.children ?? [])].filter((e) => e.hasAttribute("data-board")) as El[];
    this.at++;
  }
  #way(e: Element) {
    const way: number[] = [];
    for (let x: Element | null = e; x && x !== this.doc?.body; x = x.parentElement) way.unshift([...(x.parentElement?.children ?? [])].indexOf(x));
    return { way, tag: e.localName };
  }
  #there({ way, tag }: { way: number[]; tag: string }) {
    let e: Element | null | undefined = this.doc?.body;
    for (const i of way) e = e?.children[i];
    return e?.localName === tag && way.length ? (e as El) : null;
  }

  /** The design as text, with pictures named as files again. */
  text(): string {
    const d = this.doc!;
    const open = (e: Element) => (e.cloneNode() as Element).outerHTML.replace(/<\/\w+>$/, "");
    const s = `${this.#front}${open(d.documentElement)}\n${d.head.outerHTML}\n${open(d.body)}${d.body.innerHTML.trimEnd()}\n</body>\n</html>\n`;
    return this.#names(s);
  }
  #names(s: string) {
    return s.replace(/blob:[^\s"'()<>&]+/g, (url) => this.#files.get(url) ?? url);
  }
  /** What the person did becomes text, as one step that can be undone. */
  commit() {
    const model = this.#model;
    if (!model || !this.doc || !this.#replace || this.locked) return;
    this.#writing = true;
    try { this.#replace(model, this.text()); } finally { this.#writing = false; }
    this.#survey();
  }
  undo() { this.#model?.undo(); }
  redo() { this.#model?.redo(); }

  // Pictures: the frame may not ask weft's core for files, so weft's page does and hands them over.

  #fill(page: Document) {
    const get = (url: string) => {
      const file = fileOf(url, this.path);
      const have = this.#pictures.get(file);
      if (!have) this.#fetch(file);
      else if (!this.#files.has(have)) this.#files.set(have, url);
      return have;
    };
    const styles = (s: string) => s.replace(inStyle, (all, _q, url) => { const u = own(url) ? get(url) : ""; return u ? `url(${u})` : all; });
    for (const e of page.querySelectorAll("img[src], source[src], image[href], input[src]")) {
      const at = e.hasAttribute("src") ? "src" : "href";
      const u = own(e.getAttribute(at)!) ? get(e.getAttribute(at)!) : "";
      if (u) e.setAttribute(at, u);
    }
    for (const e of page.querySelectorAll('[style*="url("]')) { const s = e.getAttribute("style")!; const n = styles(s); if (n !== s) e.setAttribute("style", n); }
    for (const e of page.querySelectorAll("style")) if (e.textContent?.includes("url(")) { const n = styles(e.textContent); if (n !== e.textContent) e.textContent = n; }
  }
  #fetch(file: string) {
    if (!file || this.#asked.has(file)) return;
    this.#asked.add(file);
    const path = this.path;
    fetch(`/live/image?project=${this.#project()}&path=${encodeURIComponent(file)}`).then(async (r) => {
      if (!r.ok || this.path !== path) return;
      this.#keep(file, await r.blob());
      if (this.doc) this.#fill(this.doc);
      this.at++;
    }).catch(() => {});
  }
  #keep(file: string, b: Blob) {
    const url = URL.createObjectURL(b);
    this.#pictures.set(file, url);
    return url;
  }
  /** Puts a picture into the project, beside the design, and onto the canvas. */
  async picture(f: File, x: number, y: number) {
    const dir = this.path.includes("/") ? this.path.slice(0, this.path.lastIndexOf("/") + 1) : "";
    const file = (f.name || "picture.png").replace(/[^\p{L}\p{N}._-]+/gu, "-").replace(/^[.-]+/, "") || "picture.png";
    const path = this.path;
    const r = await fetch(`/live/image?project=${this.#project()}&path=${encodeURIComponent(`${dir}images/${file}`)}`, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: f });
    const said = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(said.error ?? "The picture could not be added.");
    if (this.path !== path || !this.doc) return;
    const url = this.#keep(said.path, f);
    const as = (said.path as string).slice(dir.length).split("/").map(encodeURIComponent).join("/");
    this.#files.set(url, as);
    const size = await createImageBitmap(f).catch(() => ({ width: 300, height: 200 }));
    const img = this.doc.createElement("img");
    img.alt = "";
    img.src = url;
    const into = this.holder(x, y) ?? this.boards[0];
    if (!into) throw new Error("Draw an artboard first. The picture is in the project now.");
    const k = Math.min(1, into.offsetWidth / size.width, into.offsetHeight / size.height);
    this.#put(img, into, { x, y, width: size.width * k * this.cam.z, height: size.height * k * this.cam.z }, "");
    if (this.isFree(img)) { const s = this.spot(img); this.place(img, Math.round(s.x), Math.round(s.y)); }
    this.chosen = [img];
    this.commit();
  }

  // Where things are, in pixels of the view.

  box(e: Element): Rect { const b = e.getBoundingClientRect(); return { x: b.x, y: b.y, width: b.width, height: b.height }; }
  around(list: Element[]): Rect | null {
    if (!list.length) return null;
    const all = list.map((e) => this.box(e));
    const x = Math.min(...all.map((b) => b.x));
    const y = Math.min(...all.map((b) => b.y));
    return { x, y, width: Math.max(...all.map((b) => b.x + b.width)) - x, height: Math.max(...all.map((b) => b.y + b.height)) - y };
  }
  css(e: Element) { return this.#frame!.contentWindow!.getComputedStyle(e); }
  isBoard(e: Element) { return e.hasAttribute("data-board"); }
  isText(e: Element) { return e.namespaceURI === "http://www.w3.org/1999/xhtml" && !e.matches("input, textarea, select, img, video, canvas") && !!e.textContent?.trim() && [...e.children].every((c) => c.localName === "br"); }
  /** Free: it stands where it is put. Others stand in a row or a column. */
  isFree(e: Element) { return /absolute|fixed/.test(this.css(e).position); }
  isFrame(e: Element) { return this.isBoard(e) || (e.hasAttribute("data-frame") || !!e.children.length) && /^(div|section|main|header|footer|nav|article|aside|ul|ol|li|form|figure)$/.test(e.localName) && ![...e.childNodes].some((n) => n.nodeType === 3 && n.textContent!.trim()); }
  label(e: Element): string {
    const named = e.getAttribute("data-board") ?? e.getAttribute("data-name");
    if (named) return named;
    if (this.isText(e)) return e.textContent!.trim().replace(/\s+/g, " ").slice(0, 40);
    return ({ img: "Picture", svg: "Drawing", button: "Button", a: "Link", input: "Field", video: "Film" } as Record<string, string>)[e.localName] ?? (this.isFrame(e) ? "Frame" : e.localName !== "div" ? e.localName : (e as El).style.borderRadius === "50%" ? "Ellipse" : "Rectangle");
  }
  icon(e: Element) { return this.isBoard(e) ? "window" : this.isText(e) ? "symbol-key" : e.localName === "img" ? "file-media" : this.isFrame(e) ? "layout" : e.localName === "svg" ? "edit" : "primitive-square"; }
  /** What a layer can be opened to. The parts of a drawing are one thing. */
  inside(e: Element): El[] { return e.localName === "svg" || this.isText(e) ? [] : ([...e.children].filter((c) => !c.matches("style, title, template, br")) as El[]); }
  #outer(e: Element | null): El | null {
    const svg = e?.closest("svg");
    let x = (svg ?? e) as El | null;
    while (x && x.parentElement && INLINE.has(x.localName) && x.parentElement !== this.doc?.body && [...x.parentElement.childNodes].some((n) => n.nodeType === 3 && n.textContent!.trim())) x = x.parentElement;
    return x;
  }
  /** The element at a place: a layer of the artboard first, then what is in what was chosen. deep: the innermost one. */
  hit(x: number, y: number, deep = false): El | null {
    const e = this.#outer(this.doc?.elementFromPoint(x, y) ?? null);
    const board = e?.closest<El>("[data-board]");
    if (!e || !board) return null;
    if (deep || e === board) return e;
    const beside = this.chosen[0]?.parentElement;
    for (let c: El | null = e; c && c !== board; c = c.parentElement) if (c.parentElement === beside || c.parentElement === board) return c;
    return board;
  }
  /** One step into what is chosen. */
  deeper(x: number, y: number): El | null {
    let e = this.#outer(this.doc?.elementFromPoint(x, y) ?? null);
    const from = this.one;
    if (!e || !from || !from.contains(e) || e === from) return e;
    while (e.parentElement && e.parentElement !== from) e = e.parentElement;
    return e;
  }
  /** What a new element at this place belongs into. */
  holder(x: number, y: number, but: El[] = []): El | null {
    for (const e of this.doc?.elementsFromPoint(x, y) ?? []) if (!but.some((b) => b.contains(e)) && this.isFrame(e) && e.closest("[data-board]") && !e.closest("svg")) return e as El;
    return null;
  }

  choose(list: El[]) { this.chosen = list.filter((e) => !list.some((o) => o !== e && o.contains(e))); }

  // Changes. Each one ends with commit().

  set(e: El, p: string, v: string) {
    if (v) e.style.setProperty(p, v);
    else e.style.removeProperty(p);
    if (!e.getAttribute("style")) e.removeAttribute("style");
    this.at++;
  }
  style(p: string, v: string, save = true) {
    for (const e of this.chosen) {
      this.set(e, p, v);
      if (p === "border-width" && this.css(e).borderStyle === "none" && parseFloat(v)) this.set(e, "border-style", "solid");
    }
    if (save) this.commit();
  }
  /** Sets a size as it is measured, whatever counts as part of it. */
  size(e: El, side: "width" | "height", n: number) {
    const c = this.css(e);
    const more = c.boxSizing === "border-box" ? 0 : (side === "width" ? ["paddingLeft", "paddingRight", "borderLeftWidth", "borderRightWidth"] : ["paddingTop", "paddingBottom", "borderTopWidth", "borderBottomWidth"]).reduce((s, k) => s + parseFloat(c[k as "paddingLeft"]), 0);
    this.set(e, side, px(Math.max(1, n - more)));
    if (!this.isFree(e) && /flex/.test(this.css(e.parentElement!).display)) this.set(e, "flex-shrink", "0");
  }
  spot(e: El) { const c = this.css(e); return { x: parseFloat(c.left) || 0, y: parseFloat(c.top) || 0 }; }
  place(e: El, x: number, y: number) {
    if (e.style.right) this.set(e, "right", "");
    if (e.style.bottom) this.set(e, "bottom", "");
    this.set(e, "left", px(x));
    this.set(e, "top", px(y));
  }
  nudge(dx: number, dy: number) {
    const free = this.chosen.filter((e) => this.isFree(e));
    if (!free.length) {
      // In a row or a column, the arrows change the order.
      if (this.one) this.order(dx + dy > 0 ? 1 : -1);
      return;
    }
    for (const e of free) { const s = this.spot(e); this.place(e, s.x + dx, s.y + dy); }
    this.commit();
  }

  /** Puts an element on a line of its own, so that the file stays easy to read. */
  #insert(e: Element, into: Element, before: Node | null = null) {
    let deep = 1;
    for (let x: Element | null = into; x && x !== this.doc!.body; x = x.parentElement) deep++;
    const pad = (n: number) => this.doc!.createTextNode(`\n${"  ".repeat(n)}`);
    if (before) { into.insertBefore(e, before); into.insertBefore(pad(deep), before); return; }
    const last = into.lastChild;
    if (last?.nodeType === 3 && !last.textContent!.trim()) last.remove();
    into.append(pad(deep), e, pad(deep - 1));
  }
  #take(e: Element) {
    const b = e.previousSibling;
    if (b?.nodeType === 3 && !b.textContent!.trim() && (e.nextSibling?.nodeType === 3 || !e.nextSibling)) b.remove();
    e.remove();
  }
  /** Puts an element where r is in the view. */
  #put(e: El, into: El, r: Rect, style: string) {
    const [z, b, c] = [this.cam.z, this.box(into), this.css(into)];
    const flows = /flex|grid/.test(c.display) && !this.isBoard(e);
    const place = flows ? "" : `position: absolute; left: ${px((r.x - b.x) / z - parseFloat(c.borderLeftWidth))}; top: ${px((r.y - b.y) / z - parseFloat(c.borderTopWidth))}; `;
    e.setAttribute("style", `${place}${r.width ? `width: ${px(r.width / z)}; height: ${px(r.height / z)}; ` : ""}${flows && r.width ? "flex-shrink: 0; " : ""}${style}`.trim());
    this.#insert(e, into);
  }
  /** Draws something new. Without a size it gets a usual one. */
  make(tool: Tool, r: Rect): El | null {
    const d = this.doc;
    if (!d || this.locked) return null;
    const z = this.cam.z;
    const none = r.width < 4 && r.height < 4;
    const into = this.holder(r.x, r.y);
    let e: El;
    if (!into) {
      if (tool !== "frame") return null; // everything else stands on an artboard
      e = d.createElement("section");
      const used = new Set(this.boards.map((b) => b.dataset.board));
      let n = this.boards.length + 1;
      while (used.has(`Artboard ${n}`)) n++;
      e.dataset.board = `Artboard ${n}`;
      const [w, h] = none ? [1440, 900] : [r.width / z, r.height / z];
      e.setAttribute("style", `left: ${px(Math.round((r.x - this.cam.x) / z))}; top: ${px(Math.round((r.y - this.cam.y) / z))}; width: ${px(Math.round(w))}; height: ${px(Math.round(h))};`);
      this.#insert(e, d.body);
      // Files that others wrote may not say it for all artboards.
      if (!this.isFree(e)) e.style.position = "absolute";
      if (this.css(e).backgroundColor === "rgba(0, 0, 0, 0)") e.style.background = "#ffffff";
    } else {
      const snap = { x: r.x, y: r.y, width: none ? 120 * z : r.width, height: none ? 120 * z : r.height };
      e = d.createElement("div");
      if (tool === "text") {
        this.#put(e, into, { ...snap, width: 0, height: 0 }, "font-size: 24px; line-height: 1.3; white-space: pre-wrap;");
        if (!none) this.set(e, "width", px(r.width / z));
      } else {
        if (tool === "frame") e.dataset.frame = "";
        this.#put(e, into, snap, tool === "frame" ? "background: #f4f4f5;" : tool === "round" ? "background: #d4d4d8; border-radius: 50%;" : "background: #d4d4d8;");
      }
      if (/absolute/.test(e.style.position)) { const s = this.spot(e); this.place(e, Math.round(s.x), Math.round(s.y)); }
      if (e.style.width && tool !== "text") { this.set(e, "width", px(Math.round(parseFloat(e.style.width)))); this.set(e, "height", px(Math.round(parseFloat(e.style.height)))); }
    }
    this.tool = "select";
    this.chosen = [e];
    if (tool === "text") this.write(e, true);
    else this.commit();
    return e;
  }

  #was: string | null = null; // the words before
  #new = false;
  write(e: El, fresh = false) {
    if (this.locked) return;
    this.#was = e.innerHTML;
    this.#new = fresh;
    this.chosen = [e];
    this.typing = e;
  }
  words(text: string) {
    const e = this.typing;
    if (!e) return;
    if (text.includes("\n") && !/pre/.test(this.css(e).whiteSpace)) this.set(e, "white-space", "pre-wrap");
    e.textContent = text;
    this.at++;
  }
  /** The words are done. A text without words goes. */
  written() {
    const e = this.typing;
    if (!e) return;
    this.typing = null;
    if (!e.textContent?.trim()) {
      this.chosen = [];
      this.#take(e);
      if (this.#new) return void this.#survey();
    } else if (e.innerHTML === this.#was) return;
    this.commit();
  }

  remove() {
    if (this.locked || !this.chosen.length) return;
    for (const e of this.chosen) this.#take(e);
    this.chosen = [];
    this.over = null;
    this.commit();
  }
  copy(): string { return this.#names(this.#sorted().map((e) => e.outerHTML).join("\n")); }
  #sorted() { return [...this.chosen].sort((a, b) => (a.compareDocumentPosition(b) & 4 ? -1 : 1)); }
  #double(e: El) {
    const c = e.cloneNode(true) as El;
    for (const x of [c, ...c.querySelectorAll("[id]")]) x.removeAttribute("id"); // two may not have the same one
    this.#insert(c, e.parentElement!, e.nextElementSibling);
    if (this.isBoard(c)) this.#name(c);
    return c;
  }
  #name(board: El) {
    const plain = board.dataset.board!.replace(/ \d+$/, "");
    const used = new Set([...this.doc!.querySelectorAll<El>("[data-board]")].filter((b) => b !== board).map((b) => b.dataset.board));
    for (let n = 2; used.has(board.dataset.board); n++) board.dataset.board = `${plain} ${n}`;
  }
  /** Copies what is chosen. The copies are chosen then. */
  double(move = true) {
    if (this.locked || !this.chosen.length) return;
    this.chosen = this.#sorted().map((e) => {
      const c = this.#double(e);
      if (move && this.isFree(c)) { const s = this.spot(e); if (this.isBoard(c)) this.#beside(c); else this.place(c, s.x + 16, s.y + 16); }
      return c;
    });
    if (move) this.commit();
    else this.at++;
  }
  /** An artboard goes to the right of all others. */
  #beside(b: El) {
    const others = ([...this.doc!.querySelectorAll<El>("body > [data-board]")]).filter((x) => x !== b);
    this.place(b, Math.max(0, ...others.map((o) => this.spot(o).x + o.offsetWidth + 80)), others.length ? Math.min(...others.map((o) => this.spot(o).y)) : 0);
  }
  /** Puts copied elements in, also from another design or plain HTML. */
  paste(html: string): boolean {
    const d = this.doc;
    if (!d || this.locked || !/^\s*<[a-z]/i.test(html)) return false;
    const page = new DOMParser().parseFromString(html, "text/html");
    for (const e of page.querySelectorAll(`${NEVER}, style, link, title`)) e.remove();
    this.#fill(page);
    const chosen = this.one;
    const into = (chosen && (this.isFrame(chosen) ? chosen : chosen.parentElement)) ?? this.boards[0];
    const made: El[] = [];
    for (const x of [...page.body.children]) {
      const e = d.importNode(x, true) as El;
      if (this.isBoard(e)) { this.#insert(e, d.body); this.#name(e); this.#beside(e); }
      else if (into) {
        this.#insert(e, into);
        if (this.isFree(e)) {
          const s = this.spot(e);
          const same = [...into.children].some((o) => o !== e && !made.includes(o as El) && this.isFree(o) && this.spot(o as El).x === s.x && this.spot(o as El).y === s.y);
          this.place(e, Math.min(s.x + (same ? 16 : 0), Math.max(0, into.offsetWidth - 20)), Math.min(s.y + (same ? 16 : 0), Math.max(0, into.offsetHeight - 20)));
        }
      } else continue;
      made.push(e);
    }
    if (!made.length) return false;
    this.chosen = made;
    this.commit();
    return true;
  }
  /** Later elements lie in front, or further along in a row. */
  order(by: 1 | -1, all = false) {
    const e = this.one;
    const p = e?.parentElement;
    if (!e || !p || this.locked) return;
    const next = by > 0 ? (all ? p.lastElementChild : e.nextElementSibling) : all ? p.firstElementChild : e.previousElementSibling;
    if (!next || next === e) return;
    this.#take(e);
    this.#insert(e, p, by > 0 ? next.nextElementSibling : next);
    this.commit();
  }
  /** While it is dragged in a row or a column: before or after the one under the mouse. */
  shift(e: El, x: number, y: number) {
    const p = e.parentElement!;
    const c = this.css(p);
    const across = /flex/.test(c.display) ? /row/.test(c.flexDirection) : false;
    for (const o of p.children) {
      if (o === e || this.isFree(o)) continue;
      const b = this.box(o);
      if (x < b.x || x > b.x + b.width || y < b.y || y > b.y + b.height) continue;
      const after = across ? x > b.x + b.width / 2 : y > b.y + b.height / 2;
      if (after ? o.nextElementSibling === e : e.nextElementSibling === o) return;
      this.#take(e);
      this.#insert(e, p, after ? o.nextElementSibling : o);
      this.at++;
      return;
    }
  }
  /** After a drag: what left its frame belongs to the artboard where it is now. */
  settle(list: El[], x: number, y: number) {
    for (const e of list) {
      if (this.isBoard(e) || !this.isFree(e)) continue;
      const p = e.parentElement!;
      const b = this.box(p);
      if (x >= b.x && x <= b.x + b.width && y >= b.y && y <= b.y + b.height) continue;
      const to = this.boards.find((o) => { const r = this.box(o); return x >= r.x && x <= r.x + r.width && y >= r.y && y <= r.y + r.height; });
      if (!to || to === p) continue;
      const r = this.box(e);
      const [bt, c] = [this.box(to), this.css(to)];
      this.#take(e);
      this.#insert(e, to);
      this.place(e, Math.round((r.x - bt.x) / this.cam.z - parseFloat(c.borderLeftWidth)), Math.round((r.y - bt.y) / this.cam.z - parseFloat(c.borderTopWidth)));
    }
  }
  rename(e: El, to: string) {
    to = to.trim();
    if (this.isBoard(e)) { if (!to) return; e.dataset.board = to; } else if (to) e.dataset.name = to;
    else delete e.dataset.name;
    this.commit();
  }

  get layout() { const e = this.one; if (!e) return "free"; const c = this.css(e); return /flex/.test(c.display) ? (/column/.test(c.flexDirection) ? "column" : "row") : /grid/.test(c.display) ? "grid" : "free"; }
  /** Whether what is inside stands freely, or in a row or a column that keeps its own order and gaps. Nothing jumps more than it must. */
  arrange(to: "free" | "row" | "column") {
    const e = this.one;
    if (!e || to === this.layout) return;
    const kids = this.inside(e);
    const was = kids.map((k) => ({ k, b: this.box(k) }));
    const [z, b, c] = [this.cam.z, this.box(e), this.css(e)];
    if (to === "free") {
      const edge = [parseFloat(c.borderLeftWidth), parseFloat(c.borderTopWidth)];
      const size = [e.offsetWidth, e.offsetHeight];
      for (const { k, b: r } of was) {
        this.set(k, "position", "absolute");
        this.place(k, (r.x - b.x) / z - edge[0], (r.y - b.y) / z - edge[1]);
        this.size(k, "width", r.width / z);
      }
      for (const p of ["display", "flex-direction", "align-items", "justify-content", "gap", "padding"]) this.set(e, p, "");
      if (/flex|grid/.test(this.css(e).display)) this.set(e, "display", "block"); // a class says it
      this.size(e, "width", size[0]);
      this.size(e, "height", size[1]);
    } else {
      const side = to === "row" ? "x" : "y";
      if (this.layout === "free") {
        was.sort((p, q) => p.b[side] - q.b[side]);
        const long = to === "row" ? "width" : "height";
        const gaps = was.slice(1).map((n, i) => (n.b[side] - was[i].b[side] - was[i].b[long]) / z);
        const gap = gaps.length ? Math.max(0, Math.round(gaps.reduce((s, n) => s + n, 0) / gaps.length)) : 16;
        const pad = was.length ? Math.max(0, Math.round(Math.min(...was.map((n) => Math.min(n.b.x - b.x, n.b.y - b.y))) / z)) : 16;
        for (const { k } of was) {
          for (const p of ["position", "left", "top", "right", "bottom"]) this.set(k, p, "");
          this.set(k, "flex-shrink", "0");
          this.#take(k);
          this.#insert(k, e);
        }
        this.set(e, "align-items", to === "row" ? "center" : "flex-start");
        this.set(e, "gap", px(gap));
        this.set(e, "padding", px(pad));
      }
      this.set(e, "display", "flex");
      this.set(e, "flex-direction", to);
    }
    this.commit();
  }

  /** The design's own colours: the variables of its style. */
  colours(): Colour[] {
    const out: Colour[] = [];
    const root = this.doc?.documentElement;
    for (const s of this.doc?.styleSheets ?? []) for (const r of s.cssRules) {
      if (!("selectorText" in r) || !/:root|^html$|^body$/.test((r as CSSStyleRule).selectorText)) continue;
      for (const p of (r as CSSStyleRule).style) {
        const v = p.startsWith("--") && root ? this.css(root).getPropertyValue(p).trim() : "";
        if (!v || !CSS.supports("color", v) || out.some((c) => c.name === p)) continue;
        const pen = document.createElement("canvas").getContext("2d")!;
        pen.fillStyle = v;
        out.push({ name: p, value: hex(String(pen.fillStyle)) });
      }
    }
    return out;
  }

  /** Where a dragged rectangle meets the edges and middles of others, and how far it is off. */
  snap(r: Rect, but: El[], edge: Edge | "all"): { dx: number; dy: number; guides: Guide[] } {
    const first = but[0];
    const p = first?.parentElement;
    const others = [...(p?.children ?? [])].filter((e) => !but.includes(e as El) && e.localName !== "style" && this.box(e).width).slice(0, 200).map((e) => this.box(e));
    if (p && p !== this.doc?.body) others.push(this.box(p));
    const near = 6;
    const lines = (b: Rect, x: boolean) => (x ? [b.x, b.x + b.width / 2, b.x + b.width] : [b.y, b.y + b.height / 2, b.y + b.height]);
    const mine = (x: boolean) => {
      const l = lines(r, x);
      if (edge === "all") return l;
      return x ? [...(edge.includes("w") ? [l[0]] : []), ...(edge.includes("e") ? [l[2]] : [])] : [...(edge.includes("n") ? [l[0]] : []), ...(edge.includes("s") ? [l[2]] : [])];
    };
    const best = (x: boolean) => {
      let found: { d: number; at: number; b: Rect } | null = null;
      for (const b of others) for (const at of lines(b, x)) for (const m of mine(x)) if (Math.abs(at - m) < Math.min(near, found ? Math.abs(found.d) : near)) found = { d: at - m, at, b };
      return found;
    };
    const [h, v] = [best(true), best(false)];
    const guides: Guide[] = [];
    if (h) guides.push({ x: h.at, from: Math.min(r.y, h.b.y), to: Math.max(r.y + r.height, h.b.y + h.b.height) });
    if (v) guides.push({ y: v.at, from: Math.min(r.x, v.b.x), to: Math.max(r.x + r.width, v.b.x + v.b.width) });
    return { dx: h?.d ?? 0, dy: v?.d ?? 0, guides };
  }
}

/** The artboards of a design, each as a page of its own that has all it needs and loads nothing. */
export async function artboards(text: string, path: string, project: number): Promise<{ path: string; html: string }[]> {
  const page = new DOMParser().parseFromString(text, "text/html");
  for (const e of page.querySelectorAll(`${NEVER}, link`)) e.remove();
  const known = new Map<string, string>();
  const get = async (url: string) => {
    if (!own(url)) return url;
    const file = fileOf(url, path);
    if (!known.has(file)) {
      const r = await fetch(`/live/image?project=${project}&path=${encodeURIComponent(file)}`);
      known.set(file, r.ok ? await dataOf(await r.blob()) : url);
    }
    return known.get(file)!;
  };
  const styles = async (s: string) => { for (const [all, , url] of [...s.matchAll(inStyle)]) if (own(url)) s = s.replaceAll(all, `url("${await get(url)}")`); return s; };
  for (const e of page.querySelectorAll("*")) {
    for (const a of [...e.attributes]) if (/^on/i.test(a.name)) e.removeAttribute(a.name);
    for (const a of ["src", "href"]) if (e.hasAttribute(a) && e.matches("img, source, image, input")) e.setAttribute(a, await get(e.getAttribute(a)!));
    if (e.getAttribute("style")?.includes("url(")) e.setAttribute("style", await styles(e.getAttribute("style")!));
    if (e.localName === "style") e.textContent = await styles(e.textContent ?? "");
  }
  const rule = page.createElement("meta");
  rule.httpEquiv = "Content-Security-Policy";
  rule.content = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:";
  page.head.prepend(rule);
  const all = [...page.body.querySelectorAll<El>(":scope > [data-board]")];
  return all.map((b) => {
    b.style.left = b.style.top = "0px";
    page.body.replaceChildren(b);
    return { path: b.dataset.board!, html: `<!doctype html>\n${page.documentElement.outerHTML}` };
  });
}
const dataOf = (b: Blob) => new Promise<string>((ok, no) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.onerror = no; r.readAsDataURL(b); });
