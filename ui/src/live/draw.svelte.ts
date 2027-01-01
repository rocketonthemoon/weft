// A design: artboards that the person draws freely, without an app that runs. It is a file of the project that ends in .weft.
//
// The file is an HTML page: each <section data-board="…"> is an artboard. So agents read and change it like any other file,
// git shows what changed, and a browser can open it. The text in the editor's model is the truth. The canvas shows it in a
// frame where no script runs; what the person does there becomes text again. Undo, saving, drafts and the history come with it.
// What nobody touched is written as it stood. If weft can't be sure of that, the canvas is locked and says why.
import type { Code } from "./code.svelte.ts";
import { MIN_ZOOM, type Camera } from "./canvas.ts";
import type { Model } from "./editor.ts";
import type { Colour } from "./design.svelte.ts";
import { decodeEntities, parts, tail, VOID, type Part, type Parts } from "./designText.ts";
import { meaning, styleText } from "./styleText.ts";

export type Tool = "select" | "hand" | "frame" | "box" | "round" | "text";
export interface Rect { x: number; y: number; width: number; height: number }
export type Edge = "" | "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw";
export interface Guide { x?: number; y?: number; from: number; to: number }
type El = HTMLElement;
const MAX_ZOOM = 8; // small things are drawn close up
const HOME: Camera = { x: 48, y: 48, z: 0.5 };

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
const NEVER = "script, iframe, frame, frameset, object, embed, base, link, meta[http-equiv], portal, fencedframe";
const PREVIEW_CSP = "default-src 'none'; style-src 'unsafe-inline'; img-src blob: data:; media-src blob: data:; font-src blob: data:";
function stripHandlers(root: ParentNode, changed?: (e: Element) => void) {
  for (const e of root.querySelectorAll("*")) {
    let hit = false;
    for (const a of [...e.attributes]) if (/^on/i.test(a.name)) { e.removeAttribute(a.name); hit = true; }
    if (hit) changed?.(e);
    if (e.localName === "template") stripHandlers((e as HTMLTemplateElement).content, (n) => { changed?.(n); changed?.(e); });
  }
}
function cleanTemplates(root: ParentNode, selector: string, replace: (e: Element) => void, touched?: (host: Element) => void) {
  for (const t of root.querySelectorAll<HTMLTemplateElement>("template")) {
    let hit = false;
    for (const e of [...t.content.querySelectorAll(selector)]) { replace(e); hit = true; }
    cleanTemplates(t.content, selector, replace, () => (hit = true));
    if (hit) touched?.(t);
  }
}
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
/** What the file says for an element or a text of the canvas. was: how it was on the canvas then. */
interface Source { part: Part; was: string; has: Map<string, string>; whole?: string } // whole: the inside too, if its parts can't be told
const HELD = "data-weft-held"; // on what is carried; it is gone before anything is written
const END = '<section data-board="end">.</section>';
const PLACE = "weft-left-out"; // a comment on the canvas, where the file has something that weft does not show
const said = (name: string, value: string) => ` ${name}="${value.replace(/[&"\u00a0]/g, (c) => (c === "&" ? "&amp;" : c === '"' ? "&quot;" : "&nbsp;"))}"`;
const tagOf = (e: Element) => (e.namespaceURI === "http://www.w3.org/1999/xhtml" ? e.localName : e.tagName);
const nodes = (root: Node) => { const w = root.ownerDocument!.createTreeWalker(root); const out: Node[] = [root]; while (w.nextNode()) out.push(w.currentNode); return out; };
const round = (n: number) => Math.round(n * 10) / 10;
export const px = (n: number) => `${round(n)}px`;

export function hex(colour: string): string {
  const m = colour.match(/^rgba?\(([\d.]+), ([\d.]+), ([\d.]+)(?:, ([\d.]+))?\)$/);
  if (!m) return colour;
  if (m[4] === "0") return "transparent";
  return `#${[m[1], m[2], m[3], ...(m[4] ? [String(+m[4] * 255)] : [])].map((n) => Math.round(+n).toString(16).padStart(2, "0")).join("")}`;
}

/** An artboard whose place is written on it. */
const placed = (b: El) => ["left", "right", "top", "bottom"].some((p) => b.style.getPropertyValue(p));

export class Draw {
  path = $state(""); // the design on the canvas; "" while the app is there
  tool = $state<Tool>("select");
  cam = $state.raw<Camera>(HOME);
  chosen = $state.raw<El[]>([]);
  over = $state.raw<El | null>(null);
  typing = $state.raw<El | null>(null); // its words are being written
  at = $state(0); // grows with everything that moves or changes on the canvas
  made = $state(0); // grows when the layers change, and not when the canvas moves
  edits = $state(0); // grows with every change of the design, and not when the canvas moves
  boards = $state.raw<El[]>([]);
  #places: CSSStyleSheet | null = null;
  #laid: { e: El; x: number; y: number }[] = []; // the artboards that weft gave a place
  why = $state.raw<{ text: string; line: number } | null>(null); // why nothing can be changed on the canvas
  refused = $state(false); // the last change was not written, as it would have changed other parts too
  left = $state.raw<string[]>([]); // what the file has and weft does not show
  carried = $state.raw<{ x: number; y: number } | null>(null); // how far many layers were moved by the rule, in pixels of the design
  readonly one = $derived(this.chosen.length === 1 ? this.chosen[0] : null);

  #code: Code;
  #project: () => number;
  #frame: HTMLIFrameElement | null = null;
  #rule: CSSStyleDeclaration | null = null;
  #carry: CSSStyleDeclaration | null = null; // moves all that is carried at once
  #held: El[] = [];
  #parts: Parts = parts("");
  #from = new WeakMap<Node, Source>();
  #styles = new WeakMap<Element, string>(); // as they stand in the text, not as the browser would write them
  #writing = false;
  // What was written for each node, until it changes. The browser tells what changed, so a key does not cost a look at all of the design.
  #cache = new WeakMap<Node, string>();
  #watch = new MutationObserver((l) => this.#note(l));
  #tops: { n: Node; s: string }[] = []; // what is right in the body, as it stands in the text
  #version = -1; // of the text that #tops is about
  #proven = -1; // the last text that was read whole and says what the canvas shows
  #layers = true; // layers came, went or got another name
  #open = false; // a step goes on, such as a drag or words being typed
  onchanged: ((boards: number[]) => void) | null = null; // the file changed elsewhere, and with it these artboards
  stop: (() => void) | null = null; // ends a drag when the text changes elsewhere
  #off: (() => void) | null = null;
  #replace: typeof import("./editor.ts").replace | null = null;
  #splice: typeof import("./editor.ts").splice | null = null;
  #pictures = new Map<string, string>(); // as the design names it -> address in this window
  #files = new Map<string, string>(); // the other way round
  #asked = new Set<string>();
  #cams = new Map<string, Camera>();
  #fresh = false; // the design was just opened, so all of it is shown
  #whole = false; // all of it shows, and that stays so when the canvas gets another size, until the person moves or zooms
  #size = { w: 0, h: 0 };
  #openSeq = 0;

  constructor(on: { code: Code; project: () => number }) {
    this.#code = on.code;
    this.#project = on.project;
  }

  get doc(): Document | null { return this.#frame?.contentDocument ?? null; }
  get #model() { return this.#code.held(this.path)?.model; }
  get locked() { const t = this.#code.tabs.find((x) => x.path === this.path); return !t || !!t.no || !!this.why; }

  /** Shows a design on the canvas. */
  async open(path: string) {
    const seq = ++this.#openSeq;
    const project = this.#project();
    const [shown, before] = [this.#code.shown, this.#code.path];
    await this.#code.open(path);
    if (seq !== this.#openSeq || project !== this.#project() || !this.#code.tabs.some((t) => t.path === path)) return;
    this.#code.shown = shown; // the canvas shows it, so its text stays where it was
    if (shown && before) this.#code.path = before;
    ({ replace: this.#replace, splice: this.#splice } = await import("./editor.ts"));
    if (seq !== this.#openSeq || project !== this.#project() || this.path === path) return;
    this.close();
    this.path = path;
    this.#fresh = !this.#cams.has(path);
    this.look(this.#cams.get(path) ?? HOME);
    this.read();
  }
  /** The app is on the canvas again. The design stays open as a file. */
  close() {
    this.#openSeq++;
    this.stop?.();
    this.written();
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
    this.why = null;
    this.refused = false;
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
    sheet.replaceSync("body { position: absolute !important; left: 0 !important; top: 0 !important; width: 0 !important; height: 0 !important; margin: 0 !important; overflow: visible !important; transform-origin: 0 0 !important; } html { overflow: hidden !important; } html, body { background: none !important; } :where([data-board]) { position: absolute; }");
    sheet.insertRule(`[${HELD}] {}`, 1);
    this.#places = new w.CSSStyleSheet();
    d.adoptedStyleSheets = [sheet, this.#places];
    this.#rule = (sheet.cssRules[0] as CSSStyleRule).style;
    this.#carry = (sheet.cssRules[1] as CSSStyleRule).style;
    this.#watch.disconnect();
    this.#watch.observe(d, { subtree: true, childList: true, characterData: true, attributes: true });
    this.look(this.cam);
    this.read();
  }
  /**
   * Artboards that nobody gave a place would lie on top of each other, as an agent often leaves them. They stand side by
   * side on the canvas, by rules that never come into the file. Once the person moves one, all of them keep their place.
   */
  #lay() {
    const sheet = this.#places;
    if (!sheet) return;
    sheet.replaceSync("");
    this.#laid = [];
    const all = this.boards.map((e) => ({ e, x: e.offsetLeft, y: e.offsetTop, w: e.offsetWidth, h: e.offsetHeight }));
    type Box = (typeof all)[number];
    const close = (a: Box, b: Box) => a.x < b.x + b.w + 20 && b.x < a.x + a.w + 20 && a.y < b.y + b.h + 20 && b.y < a.y + a.h + 20;
    const loose = all.filter((b, i) => !placed(b.e) && all.slice(0, i).some((o) => close(o, b)));
    if (!loose.length) return;
    const fixed = all.filter((b) => !loose.includes(b));
    const columns = fixed.length > 1 || all.length < 4 ? Infinity : Math.ceil(Math.sqrt(all.length));
    const left = Math.min(...fixed.map((b) => b.x));
    let [x, y, high] = [Math.max(...fixed.map((b) => b.x + b.w)) + 80, Math.min(...fixed.map((b) => b.y)), Math.max(...fixed.map((b) => b.h))];
    loose.forEach((b, i) => {
      if ((i + 1) % columns === 0) [x, y, high] = [left, y + high + 120, 0];
      const n = [...b.e.parentElement!.children].indexOf(b.e) + 1;
      sheet.insertRule(`body > :nth-child(${n}) { position: absolute; left: ${px(x)}; top: ${px(y)}; }`);
      this.#laid.push({ e: b.e, x, y });
      [x, high] = [x + b.w + 80, Math.max(high, b.h)];
    });
  }
  /** What weft gave a place keeps it, now that the person moves one. */
  #fasten() {
    const laid = this.#laid;
    this.#laid = [];
    this.#places?.replaceSync("");
    for (const { e, x, y } of laid) {
      if (!e.isConnected) continue;
      if (!this.isFree(e)) this.set(e, "position", "absolute");
      this.set(e, "left", px(x));
      this.set(e, "top", px(y));
    }
  }
  detach() { this.land(); this.#watch.disconnect(); this.#version = -1; this.#frame = this.#rule = this.#carry = this.#places = null; this.#size = { w: 0, h: 0 }; }
  /** The canvas has another size, such as beside the code. All of the design still shows, or what was in the middle stays there. */
  resized(w: number, h: number) {
    const was = this.#size;
    if (!w || !h) return;
    this.#size = { w, h };
    if (this.#whole || (this.#fresh && this.boards.length)) { this.#fresh = false; this.fit(); }
    else if (was.w) this.look({ ...this.cam, x: this.cam.x + (w - was.w) / 2, y: this.cam.y + (h - was.h) / 2 });
    else this.at++;
  }

  look(cam: Camera) {
    this.cam = cam;
    this.#whole = false;
    this.#rule?.setProperty("transform", `translate(${cam.x}px, ${cam.y}px) scale(${cam.z})`, "important");
    this.at++;
  }
  /** Zooms and keeps the point (x, y) of the view where it is. */
  zoom(factor: number, x: number, y: number) {
    const c = this.cam;
    const z = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, c.z * factor));
    this.look({ z, x: x - ((x - c.x) * z) / c.z, y: y - ((y - c.y) * z) / c.z });
  }
  /** Shows these elements, or all of the design. */
  fit(list: El[] = this.boards) {
    const f = this.#frame;
    const all = this.around(list);
    if (!f || !f.clientWidth || !all) return;
    const c = this.cam;
    const [x, y, w, h] = [(all.x - c.x) / c.z, (all.y - c.y) / c.z, all.width / c.z, all.height / c.z];
    const [W, H] = [f.clientWidth, f.clientHeight];
    const m = Math.min(W, H) < 500 ? 24 : 56;
    const [top, low] = [Math.max(m, 34), H < 170 ? 12 : m < 56 ? 58 : 80]; // room for the names above, and for the tools below
    const z = Math.min(1, Math.max(MIN_ZOOM, Math.min((W - 2 * m) / w, (H - top - low) / h)));
    this.look({ z, x: (W - w * z) / 2 - x * z, y: (H + top - low - h * z) / 2 - y * z });
    this.#whole = list === this.boards;
  }

  // Between the text and the canvas.

  #note(list = this.#watch.takeRecords()) {
    for (const m of list) {
      if (m.attributeName === HELD) continue;
      if (m.type !== "attributes" || /^data-(name|board|frame)$/.test(m.attributeName!)) this.#layers = true;
      for (let n: Node | null = m.target; n; n = n.parentNode) this.#cache.delete(n);
    }
  }
  /** Shows the text as it is now. What was chosen stays chosen. */
  read(other = false) {
    const d = this.doc;
    const model = this.#model;
    if (!d || !model || !this.#rule) return;
    if (!this.#off) {
      const s = model.onDidChangeContent((e) => { if (!this.#writing && !this.#patch(e.changes, !e.isUndoing && !e.isRedoing)) this.read(!e.isUndoing && !e.isRedoing); });
      this.#off = () => s.dispose();
    }
    this.stop?.();
    this.land();
    this.#open = false;
    this.refused = false;
    const ways = this.#ways(this.chosen);
    const typing = this.typing;
    const typed = typing && { way: this.#way(typing), into: this.#way(typing.parentElement ?? typing), text: typing.innerHTML, all: typing.outerHTML };
    const text = model.getValue();
    const { page, from, parts: p, never } = this.#parse(text);
    this.#parts = p;
    const mark = text.split("\n").findIndex((l) => /^(<{7}|>{7}) /.test(l)) + 1; // of a conflict in git, also of one that is solved halfway
    this.why = mark ? { text: "Solve the conflict in the code first. Until then nothing can be changed here.", line: mark }
      : p.no === "?" ? { text: "weft can't tell for sure how the parts of this file belong together, so nothing can be changed here.", line: 1 }
      : p.no ? { text: `The code is not finished, so nothing can be changed here. ${p.no}, line ${p.line}.`, line: p.line } : null;
    this.left = [...new Set(never)];
    this.#fill(page);
    const looks = (h: Element, l: Element[]) => l.map((b) => h.outerHTML + this.#plain(b).outerHTML.replace(/>\s+</g, "><"));
    const before = other && this.onchanged ? new Set(looks(d.head, this.boards)) : null;
    this.typing = this.over = null;
    const now = d.importNode(page.documentElement, true);
    this.#from = new WeakMap();
    this.#cache = new WeakMap();
    this.#adopt(page.documentElement, now, from);
    const csp = d.createElement("meta");
    csp.httpEquiv = "Content-Security-Policy";
    csp.content = PREVIEW_CSP;
    (now.querySelector("head") ?? now).prepend(csp);
    d.documentElement.replaceWith(now);
    this.#watch.takeRecords();
    this.#tops = this.why ? [] : [...d.body.childNodes].map((n) => ({ n, s: this.#write(n) }));
    this.#version = this.why || p.before + this.#tops.map((t) => t.s).join("") + p.after !== text ? -1 : model.getVersionId();
    this.#proven = model.getAlternativeVersionId();
    this.#layers = true;
    this.#survey();
    this.#play();
    if (before?.size) { const touched = looks(d.head, this.boards).flatMap((h, i) => (before.has(h) ? [] : [i])); if (touched.length) this.onchanged?.(touched); }
    this.chosen = ways.map((w) => this.#there(w)).filter((e): e is El => !!e);
    // The words that are being written: the field stays open, if what it is about is still there.
    const same = typed && this.#there(typed.way);
    if (typed && !this.locked) {
      const into = this.#there(typed.into);
      if (typed.text && same?.innerHTML === typed.text) { this.typing = same; this.chosen = [same]; }
      else if (!typed.text && this.#new && into) {
        const pen = d.createElement("div");
        pen.innerHTML = typed.all;
        const e = pen.firstElementChild as El;
        this.#insert(e, into);
        this.typing = e;
        this.chosen = [e];
      }
      if (this.typing) this.begin();
    }
    if (this.#fresh && this.boards.length && this.#frame!.clientWidth) {
      this.#fresh = false;
      this.fit();
    }
  }
  /** now is a copy of page: it knows where all of it stands in the text. */
  #adopt(page: Node, now: Node, from: Map<Node, Source>) {
    const [a, b] = [nodes(page), nodes(now)];
    a.forEach((n, i) => { const s = from.get(n); if (s) { this.#from.set(b[i], s); this.#cache.set(b[i], s.part.raw); } });
  }
  #survey() {
    this.#note();
    const boards = [...(this.doc?.body?.children ?? [])].filter((e) => e.hasAttribute("data-board")) as El[];
    const other = boards.length !== this.boards.length || boards.some((b, i) => b !== this.boards[i]);
    if (other) this.boards = boards;
    // Also when undo took their places away again.
    if (other || boards.length > 1 && boards.some((b) => !placed(b) && !this.#laid.some((l) => l.e === b))) this.#lay();
    this.at++;
    this.edits++;
    if (this.#layers) this.made++;
    this.#layers = false;
  }
  #way(e: Element) { return this.#ways([e])[0]; }
  #ways(list: Element[]) {
    const known = new Map<Element, Map<Element, number>>(); // of each parent once, as many of its children may be chosen
    const place = (x: Element) => {
      const p = x.parentElement;
      if (!p) return -1;
      if (!known.has(p)) known.set(p, new Map([...p.children].map((c, i) => [c, i])));
      return known.get(p)!.get(x)!;
    };
    return list.map((e) => {
      const way: number[] = [];
      for (let x: Element | null = e; x && x !== this.doc?.body; x = x.parentElement) way.unshift(place(x));
      return { way, tag: e.localName };
    });
  }
  #there({ way, tag }: { way: number[]; tag: string }) {
    let e: Element | null | undefined = this.doc?.body;
    for (const i of way) e = e?.children[i];
    return e?.localName === tag && way.length ? (e as El) : null;
  }

  /** Reads a text, and finds for all that is in it where it stands there. */
  #parse(text: string) {
    const p = parts(text);
    const page = new DOMParser().parseFromString(text, "text/html");
    const from = new Map<Node, Source>();
    const never = [...page.querySelectorAll(NEVER)];
    const names = never.map((e) => e.localName);
    // The white space behind the body came into it.
    const last = page.body.lastChild;
    const more = tail(p.after);
    if (!p.no && more && last?.nodeType === 3 && last.nodeValue!.endsWith(more)) { last.nodeValue = last.nodeValue!.slice(0, -more.length); if (!last.nodeValue) last.remove(); }
    const pair = (kids: Part[], into: Node): boolean => {
      const all = [...into.childNodes];
      if (all.length !== kids.length || !kids.every((k, i) => (k.kind === "element" ? all[i].nodeType === 1 && tagOf(all[i] as Element).toLowerCase() === k.name : all[i].nodeType === (k.kind === "text" ? 3 : 8)))) return false;
      kids.forEach((part, i) => {
        const n = all[i];
        if (n.nodeType !== 1) return void from.set(n, { part, was: n.nodeValue!, has: new Map() });
        const s: Source = { part, was: "", has: new Map([...(n as Element).attributes].map((a) => [a.name, a.value])) };
        if (!pair(part.kids, n)) s.whole = (n as Element).innerHTML;
        from.set(n, s);
      });
      return true;
    };
    if (!p.no && !pair(p.kids, page.body)) Object.assign(p, { no: "?", line: 1 });
    for (const e of never) {
      if (!e.closest("body")) { e.remove(); continue; }
      const c = page.createComment(PLACE);
      from.set(c, from.get(e) ?? { part: { kind: "comment", raw: e.outerHTML, name: "", open: "", inner: "", close: "", kids: [], has: [] }, was: PLACE, has: new Map() });
      e.replaceWith(c);
    }
    cleanTemplates(page, NEVER, (e) => { names.push(e.localName); e.replaceWith(page.createComment(PLACE)); }, (t) => from.delete(t));
    stripHandlers(page, (e) => from.delete(e));
    for (const s of from.values()) if (s.whole !== undefined) s.whole = s.whole && this.#bare(s.whole);
    return { page, from, parts: p, never: names };
  }
  /** HTML without what weft does not show. */
  #bare(html: string) {
    const t = new DOMParser().parseFromString(`<template>${html}</template>`, "text/html").querySelector("template")!;
    for (const e of t.content.querySelectorAll(NEVER)) e.replaceWith(t.ownerDocument.createComment(PLACE));
    cleanTemplates(t.content, NEVER, (e) => e.replaceWith(t.ownerDocument.createComment(PLACE)));
    stripHandlers(t.content);
    return t.innerHTML;
  }

  /** The design as text. What is as it was read is written as it stood there. */
  text(): string {
    const model = this.#model;
    if (this.why || !this.doc) return model?.getValue() ?? "";
    this.#note();
    return this.#parts.before + this.#kids(this.doc.body) + this.#parts.after;
  }
  #kids(e: Node): string { return [...e.childNodes].map((n) => this.#write(n)).join(""); }
  #write(n: Node): string {
    let t = this.#cache.get(n);
    if (t === undefined) this.#cache.set(n, (t = this.#say(n)));
    return t;
  }
  #say(n: Node): string {
    const s = this.#from.get(n);
    if (n.nodeType === 8) return s ? s.part.raw : n.nodeValue === PLACE ? "" : `<!--${n.nodeValue}-->`;
    if (n.nodeType === 3) {
      const words = this.#names(n.nodeValue!);
      if (s && s.was === words) return s.part.raw;
      return /^(style|script)$/.test((n.parentNode as Element).localName) ? words : words.replace(/[&<>\u00a0]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c] ?? "&nbsp;");
    }
    const e = n as Element;
    const [name, open] = [tagOf(e), this.#tag(e, s)];
    const same = s?.part.open === open;
    if (same && s.part.raw === s.part.open) return s.part.raw; // it has no inside and no end
    const alone = !!s && s.part.raw === s.part.open; // such as <path />
    if (VOID.test(name) || alone && !e.childNodes.length) return open;
    const inner = e.localName === "template" ? this.#names(e.innerHTML, true) : null;
    const inside = s?.whole !== undefined && s.whole === this.#names(e.innerHTML, true) ? s.part.inner : inner ?? this.#kids(e);
    return open + inside + (s && !alone ? s.part.close : `</${name}>`);
  }
  /** The start of an element. Only the attributes that changed are new. */
  #tag(e: Element, s?: Source) {
    const now = new Map([...e.attributes].map((a) => [a.name, this.#names(a.value)]));
    const style = now.get("style");
    if (style !== undefined) {
      const text = styleText(this.#styles.get(e) ?? s?.has.get("style") ?? "", style, hex);
      this.#styles.set(e, text);
      now.set("style", text);
    }
    if (!s) return `<${tagOf(e)}${[...now].map(([n, v]) => said(n, v)).join("")}>`;
    let [out, from] = ["", 0];
    const { open, has } = s.part;
    for (const a of has) {
      const name = [...s.has.keys()].find((n) => n.toLowerCase() === a.name) ?? a.name;
      out += open.slice(from, a.from);
      const v = now.get(name);
      if (v !== undefined) out += v === s.has.get(name) ? open.slice(a.from, a.to) : said(name, v);
      now.delete(name);
      from = a.to;
    }
    return out + [...now].map(([n, v]) => said(n, v)).join("") + open.slice(from);
  }
  /** Pictures are named as files again. html: it is written with entities already. */
  #names(s: string, html = false) {
    if (!s.includes("blob:")) return s;
    return s.replace(/(["']|&quot;)?(blob:[^\s"'()<>&]+)/g, (all, q = "", url) => {
      const name = this.#files.get(url);
      if (name === undefined) return all;
      return q + (html ? name.replace(/&/g, "&amp;").replace(/"/g, "&quot;") : name);
    });
  }
  /** Whether a text says exactly what the canvas shows. */
  #says(text: string) {
    const { page, parts: p } = this.#parse(text);
    return !p.no && this.#same(page.body, this.doc!.body);
  }
  /** Whether two elements hold the same, however it is written. It compares in place: a copy of a large design takes too long for each key. */
  #same(a: Node, b: Node): boolean { return this.#alike(this.#inside(a), this.#inside(b)); }
  #alike(one: (Node | string)[], two: (Node | string)[]): boolean {
    return one.length === two.length && one.every((x, i) => {
      const y = two[i];
      if (typeof x === "string" || typeof y === "string") return x === y;
      if (x.nodeType !== y.nodeType) return false;
      if (x.nodeType !== 1) return x.nodeValue === y.nodeValue;
      const [e, f] = [x as Element, y as Element];
      return tagOf(e) === tagOf(f) && e.namespaceURI === f.namespaceURI && e.attributes.length === f.attributes.length
        && [...e.attributes].every((v) => { const w = f.getAttribute(v.name); return w !== null && (v.value === w || this.#means(v.name, v.value) === this.#means(v.name, w)); }) && this.#same(e, f);
    });
  }
  #means(name: string, value: string) { const v = this.#names(value); return name === "style" ? meaning(v) : v; }
  /** What is in an element. Text in several pieces is one, and the places of what weft does not show do not count. */
  #inside(e: Node): (Node | string)[] { return this.#pieces((e as HTMLTemplateElement).content?.childNodes ?? e.childNodes); }
  #pieces(list: Iterable<Node>): (Node | string)[] {
    const out: (Node | string)[] = [];
    for (const n of list) {
      if (n.nodeType === 8 && n.nodeValue === PLACE) continue;
      if (n.nodeType !== 3) { out.push(n); continue; }
      const t = this.#names(n.nodeValue!);
      if (typeof out.at(-1) === "string") out.push(out.pop() + t);
      else if (t) out.push(t);
    }
    return out;
  }
  /** A copy in which all that means the same is written the same. */
  #plain(e: Element) {
    const copy = document.implementation.createHTMLDocument("").importNode(e, true); // nothing loads there
    for (const n of nodes(copy)) {
      if (n.nodeType === 3 && n.nodeValue!.includes("blob:")) n.nodeValue = this.#names(n.nodeValue!);
      if (n.nodeType === 1) for (const a of (n as Element).attributes) {
        const m = this.#means(a.name, a.value);
        if (m !== a.value) a.value = m;
      }
    }
    return copy;
  }
  /** The artboards that changed, read alone: all others stand in the text letter for letter as before. An artboard behind them shows whether something of them would reach further. */
  #alone(texts: string) {
    const { page, from, parts: p } = this.#parse(this.#parts.before + texts + END + this.#parts.after);
    const kids = [...page.body.childNodes];
    const end = kids.pop();
    return p.no || (end as Element)?.outerHTML !== END ? null : { kids, from };
  }
  /** Writes only the artboards that changed. "" if all of it has to be looked at. */
  #quick(model: Model): "" | "done" | "refused" {
    if (this.#version !== model.getVersionId() || model.getEOL() !== "\n") return "";
    this.#note();
    const [was, now] = [this.#tops, [...this.doc!.body.childNodes].map((n) => ({ n, s: this.#write(n) }))];
    let [a, b] = [0, 0];
    while (a < was.length && a < now.length && was[a].s === now[a].s) a++;
    while (b < was.length - a && b < now.length - a && was[was.length - 1 - b].s === now[now.length - 1 - b].s) b++;
    const [old, fresh] = [was.slice(a, was.length - b), now.slice(a, now.length - b)];
    const [from, to] = [old.map((x) => x.s).join(""), fresh.map((x) => x.s).join("")];
    if (from !== to) {
      if (to.includes("\r")) return "";
      const read = this.#alone(to);
      if (!read || !this.#alike(this.#pieces(read.kids), this.#pieces(fresh.map((x) => x.n)))) return "refused";
      let i = this.#parts.before.length;
      for (let k = 0; k < a; k++) i += was[k].s.length;
      this.#writing = true;
      try { this.#splice!(model, i, from, to, this.#open); } finally { this.#writing = false; }
      this.#version = model.getVersionId();
    }
    this.#tops = now;
    return "done";
  }
  /** The text changed elsewhere, such as by undo, in one artboard: only that one is read again. */
  #patch(changes: readonly { rangeOffset: number; rangeLength: number; text: string }[], other: boolean): boolean {
    const [d, model] = [this.doc, this.#model];
    if (!d || !model || !changes.length || this.#version + 1 !== model.getVersionId() || model.getEOL() !== "\n" || this.typing || this.why || this.stop || this.#held.length) return false;
    let i = this.#parts.before.length;
    const k = this.#tops.findIndex((t) => { if (changes.every((c) => c.rangeOffset > i && c.rangeOffset + c.rangeLength < i + t.s.length)) return true; i += t.s.length; return false; });
    const top = this.#tops[k];
    if (!top || top.n.nodeType !== 1 || top.n.parentNode !== d.body) return false;
    let s = top.s;
    for (const c of [...changes].sort((a, b) => b.rangeOffset - a.rangeOffset)) s = s.slice(0, c.rangeOffset - i) + c.text + s.slice(c.rangeOffset - i + c.rangeLength);
    if (/^(<{7}|>{7}) /m.test(s) || s.includes("\r")) return false;
    const read = this.#alone(s);
    if (!read || read.kids.length !== 1 || read.from.get(read.kids[0])?.part.raw !== s) return false;
    const ways = this.#ways(this.chosen);
    this.#open = false;
    this.refused = false;
    this.over = null;
    this.#fill(read.kids[0].ownerDocument!);
    const e = d.importNode(read.kids[0], true);
    this.#adopt(read.kids[0], e, read.from);
    const touched = other && !this.#same(top.n, e);
    d.body.replaceChild(e, top.n);
    this.#watch.takeRecords();
    this.#tops = this.#tops.with(k, { n: e, s });
    this.#version = model.getVersionId();
    this.#layers = true;
    this.#survey();
    this.#play();
    if (touched) this.onchanged?.([this.boards.indexOf(e as El)]);
    this.chosen = ways.map((w) => this.#there(w)).filter((x): x is El => !!x);
    return true;
  }
  /** What the person did becomes text, as one step that can be undone. */
  commit() {
    const model = this.#model;
    if (!model || !this.doc || !this.#replace || this.locked) return;
    this.refused = false;
    this.land();
    const quick = this.#quick(model);
    if (quick === "done") return this.#survey();
    if (quick === "refused") { this.read(); this.refused = true; return; }
    const text = this.text();
    const was = model.getValue();
    if (text.replace(/\r\n/g, "\n") !== was.replace(/\r\n/g, "\n")) {
      if (!this.#says(text)) {
        this.read();
        this.refused = true;
        return;
      }
      this.#writing = true;
      try { this.#replace(model, text, this.#open); } finally { this.#writing = false; }
    }
    this.#tops = [...this.doc.body.childNodes].map((n) => ({ n, s: this.#write(n) }));
    this.#version = model.getVersionId();
    this.#proven = model.getAlternativeVersionId();
    this.#survey();
  }
  /** Before the file is written: reads all of the text once more, as only the artboards that changed were read with each step. If it does not say what the canvas shows, those steps are taken back. */
  prove() {
    const model = this.#model;
    if (!model || !this.doc || this.locked || this.typing || this.#open || model.getAlternativeVersionId() === this.#proven) return;
    if (this.#says(model.getValue())) { this.#proven = model.getAlternativeVersionId(); return; }
    this.#writing = true;
    try { for (let n = 0; n < 1000 && model.canUndo() && model.getAlternativeVersionId() !== this.#proven; n++) model.undo(); } finally { this.#writing = false; }
    this.read();
    this.refused = true;
  }
  /** From here on all changes are one step, until end(). So they are in the text at once, and nothing that changes the file elsewhere can take them. */
  begin() {
    this.#model?.pushStackElement();
    this.#open = true;
  }
  end() {
    this.commit();
    this.#model?.pushStackElement();
    this.#open = false;
  }
  /** Keeps how it is now. What it gives back puts everything there again, if the person breaks off. */
  hold() {
    const [ways, at] = [this.#ways(this.chosen), this.#model?.getAlternativeVersionId()];
    return () => {
      this.#model?.pushStackElement();
      this.#open = false;
      if (this.#model?.getAlternativeVersionId() !== at) this.#model?.undo(); // reads it again
      else this.read();
      this.chosen = ways.map((w) => this.#there(w)).filter((e): e is El => !!e);
    };
  }
  undo() { this.#model?.undo(); }
  redo() { this.#model?.redo(); }

  // Pictures, films and fonts: the frame may not ask weft's core for files, so weft's page does and hands them over.

  #fill(page: Document) {
    const get = (url: string) => { const have = this.#pictures.get(url); if (!have) this.#fetch(url); return have; };
    const styles = (s: string) => s.replace(inStyle, (all, _q, url) => { const u = own(url) ? get(url) : ""; return u ? all.replace(url, () => u) : all; });
    for (const e of page.querySelectorAll("img[src], source[src], image[href], input[src], video")) for (const at of ["src", "href", "poster"]) {
      const v = e.getAttribute(at);
      const u = v && own(v) ? get(v) : "";
      if (!u) continue;
      e.setAttribute(at, u);
      if (e.localName === "source") e.closest("video")?.load(); // it looked for the file before it was there
    }
    for (const e of page.querySelectorAll('[style*="url("]')) { const s = e.getAttribute("style")!; const n = styles(s); if (n !== s) e.setAttribute("style", n); }
    for (const e of page.querySelectorAll("style")) if (e.textContent?.includes("url(")) { const n = styles(e.textContent); if (n !== e.textContent) e.textContent = n; }
  }
  /** A frame without scripts starts no film by itself. Those that shall start alone do, without sound. */
  #play() {
    for (const v of this.doc?.querySelectorAll<HTMLVideoElement>("video[autoplay]") ?? []) if (v.paused) { v.muted = true; v.play().catch(() => {}); }
  }
  #fetch(url: string) {
    const file = fileOf(url, this.path);
    if (!file || this.#asked.has(url)) return;
    this.#asked.add(url);
    const path = this.path;
    const project = this.#project();
    fetch(`/live/image?project=${project}&path=${encodeURIComponent(file)}`).then(async (r) => {
      if (!r.ok || this.path !== path || this.#project() !== project) return;
      const blob = await r.blob();
      if (this.path !== path || this.#project() !== project) return;
      const kept = this.#keep(url, blob);
      if (this.path !== path || this.#project() !== project) {
        URL.revokeObjectURL(kept);
        return;
      }
      if (this.doc) this.#fill(this.doc);
      this.#play();
      this.at++;
      this.edits++;
    }).catch(() => {});
  }
  #keep(name: string, b: Blob) {
    const url = URL.createObjectURL(b);
    this.#pictures.set(name, url);
    this.#files.set(url, name);
    return url;
  }
  /** Puts a picture into the project, beside the design, and onto the canvas. */
  async picture(f: File, x: number, y: number) {
    if (this.locked) throw new Error("This design can't be changed now, so the picture was not added.");
    if (!this.boards.length) throw new Error("Draw an artboard first.");
    const dir = this.path.includes("/") ? this.path.slice(0, this.path.lastIndexOf("/") + 1) : "";
    const file = (f.name || "picture.png").replace(/[^\p{L}\p{N}._-]+/gu, "-").replace(/^[.-]+/, "") || "picture.png";
    const path = this.path;
    const project = this.#project();
    const r = await fetch(`/live/image?project=${project}&path=${encodeURIComponent(`${dir}images/${file}`)}`, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: f });
    const said = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(said.error ?? "The picture could not be added.");
    if (this.path !== path || this.#project() !== project || !this.doc) return;
    const size = await createImageBitmap(f).catch(() => ({ width: 300, height: 200 }));
    if (this.path !== path || this.#project() !== project || !this.doc) return;
    const url = this.#keep((said.path as string).slice(dir.length).split("/").map(encodeURIComponent).join("/"), f);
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
  around(list: Element[]): Rect | null { return this.join(list.map((e) => this.box(e))); }
  join(all: Rect[]): Rect | null {
    if (!all.length) return null;
    let x = all[0].x;
    let y = all[0].y;
    let right = x + all[0].width;
    let bottom = y + all[0].height;
    for (let i = 1; i < all.length; i++) {
      const b = all[i];
      if (b.x < x) x = b.x;
      if (b.y < y) y = b.y;
      if (b.x + b.width > right) right = b.x + b.width;
      if (b.y + b.height > bottom) bottom = b.y + b.height;
    }
    return { x, y, width: right - x, height: bottom - y };
  }
  css(e: Element) { return this.#frame!.contentWindow!.getComputedStyle(e); }
  isBoard(e: Element) { return e.hasAttribute("data-board"); }
  /**
   * The design of an artboard as a packet of values that can be built from in an app: its colours, fonts, sizes, spacing and the
   * size and place of its parts. Short on purpose: the values are counted, and the rarest are left out.
   */
  spec(board: El | undefined = this.chosen[0]?.closest<El>("[data-board]") ?? this.boards[0]): string {
    if (!board) return "";
    const count = (m: Map<string, number>, v: string) => { if (v) m.set(v, (m.get(v) ?? 0) + 1); };
    const top = (m: Map<string, number>, n: number) => [...m].sort((a, b) => b[1] - a[1]).slice(0, n);
    const [fills, inks, lines, fonts, sizes, spacing, radii, rows] = [new Map<string, number>(), new Map<string, number>(), new Map<string, number>(), new Map<string, number>(), new Map<string, number>(), new Map<string, number>(), new Map<string, number>(), [] as string[]];
    const all = [board, ...board.querySelectorAll<El>("*")].filter((e) => !e.closest("svg, style, script, template") || e.localName === "svg").slice(0, 600);
    const place = (e: El) => { let [x, y] = [0, 0]; for (let o: Element | null = e; o && o !== board; o = (o as El).offsetParent) { x += (o as El).offsetLeft; y += (o as El).offsetTop; } return [Math.round(x), Math.round(y)]; };
    for (const e of all) {
      const c = this.css(e);
      if (c.display === "none") continue;
      const fill = hex(c.backgroundColor);
      if (fill !== "transparent") count(fills, fill);
      if (this.isText(e)) {
        count(inks, hex(c.color));
        count(fonts, `${c.fontFamily.split(",")[0].replace(/["']/g, "").trim()} ${c.fontWeight}`);
        count(sizes, `${round(parseFloat(c.fontSize))}px/${c.lineHeight === "normal" ? "normal" : `${round(parseFloat(c.lineHeight))}px`}`);
      }
      if (parseFloat(c.borderTopWidth) > 0 && c.borderTopStyle !== "none") count(lines, `${hex(c.borderTopColor)} ${round(parseFloat(c.borderTopWidth))}px`);
      for (const p of ["paddingTop", "paddingRight", "paddingBottom", "paddingLeft", "rowGap", "columnGap"] as const) if (parseFloat(c[p]) > 0) count(spacing, px(parseFloat(c[p])));
      if (parseFloat(c.borderTopLeftRadius) > 0) count(radii, c.borderTopLeftRadius);
      if (e !== board && rows.length < 24 && (e.parentElement === board || (e.parentElement?.parentElement === board && this.isFrame(e)))) {
        const [x, y] = place(e);
        rows.push(`- ${this.label(e).slice(0, 40)} <${e.localName}>: ${e.offsetWidth}x${e.offsetHeight} at ${x},${y}${/flex|grid/.test(c.display) ? `, ${c.display}${c.flexDirection === "column" ? " column" : ""}${parseFloat(c.rowGap) ? ` gap ${c.rowGap}` : ""}` : ""}`);
      }
    }
    const list = (m: Map<string, number>, n: number) => top(m, n).map(([v, k]) => `${v}${k > 1 ? ` ×${k}` : ""}`).join(", ") || "none";
    return [
      `Design of the artboard “${board.dataset.board ?? ""}” of ${this.path}: ${board.offsetWidth}x${board.offsetHeight}px.`,
      `Fills: ${list(fills, 10)}`, `Text colours: ${list(inks, 8)}`, `Lines: ${list(lines, 6)}`,
      `Fonts: ${list(fonts, 6)}`, `Text sizes and line heights: ${list(sizes, 10)}`, `Spacing (padding, gaps): ${list(spacing, 12)}`, `Corner radii: ${list(radii, 6)}`,
      `Layout (size and place on the artboard):`, ...rows,
    ].join("\n");
  }
  isText(e: Element) { return e.namespaceURI === "http://www.w3.org/1999/xhtml" && !e.matches("input, textarea, select, img, video, canvas") && !!e.textContent?.trim() && [...e.children].every((c) => c.localName === "br"); }
  /** Free: it stands where it is put. Others stand in a row or a column. */
  isFree(e: Element) { return /absolute|fixed/.test(this.css(e).position); }
  isFrame(e: Element) { return this.isBoard(e) || (e.hasAttribute("data-frame") || !!e.children.length) && /^(div|section|main|header|footer|nav|article|aside|ul|ol|li|form|figure)$/.test(e.localName) && ![...e.childNodes].some((n) => n.nodeType === 3 && n.textContent!.trim()); }
  label(e: Element): string {
    const named = e.getAttribute("data-board") ?? e.getAttribute("data-name");
    if (named) return named;
    if (this.isText(e)) return [...e.childNodes].map((n) => (n.nodeName === "BR" ? " " : n.textContent)).join("").trim().replace(/\s+/g, " ").slice(0, 80);
    return ({ img: "Picture", svg: "Drawing", button: "Button", a: "Link", input: "Field", video: "Film" } as Record<string, string>)[e.localName] ?? (this.isFrame(e) ? "Frame" : /^(video|audio|canvas|iframe|hr|table|select|textarea)$/.test(e.localName) ? e.localName : this.#isRound(e) ? "Ellipse" : e.children.length ? "Group" : "Rectangle");
  }
  #isRound(e: Element) { return (e as El).style.borderRadius === "50%"; }
  icon(e: Element) { return this.isBoard(e) ? "window" : this.isText(e) ? "case-sensitive" : e.localName === "img" ? "file-media" : this.isFrame(e) ? "layout" : e.localName === "svg" ? "edit" : this.#isRound(e) ? "circle-large" : "chrome-maximize"; }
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

  /** The innermost frame that has room for all of r. A few pixels over its edge, or in its round corner, still count. */
  #around(r: Rect) {
    for (let e = this.holder(r.x + r.width / 2, r.y + r.height / 2); e; e = e.parentElement?.closest<El>("[data-board], [data-frame]") ?? null) {
      const b = this.box(e);
      if (r.x > b.x - 4 && r.y > b.y - 4 && r.x + r.width < b.x + b.width + 4 && r.y + r.height < b.y + b.height + 4) return e;
    }
    return null;
  }

  choose(list: El[]) {
    const all = new Set(list);
    const inOther = (e: El) => { for (let x = e.parentElement; x; x = x.parentElement) if (all.has(x)) return true; return false; };
    this.chosen = list.filter((e) => !inOther(e));
  }

  // Changes. Each one ends with commit(). What they need to know is read first, for all that is chosen: a question
  // after each single change makes the browser lay out the whole design again.

  set(e: El, p: string, v: string) {
    if (v) e.style.setProperty(p, v);
    else e.style.removeProperty(p);
    if (!e.getAttribute("style")) e.removeAttribute("style");
    this.at++;
    this.edits++;
    if (/^(position|display|border-radius)$/.test(p)) this.made++;
  }
  style(p: string, v: string, save = true) {
    const bare = p === "border-width" && parseFloat(v) ? this.chosen.filter((e) => this.css(e).borderStyle === "none") : [];
    for (const e of this.chosen) this.set(e, p, v);
    for (const e of bare) this.set(e, "border-style", "solid");
    if (save) this.commit();
  }
  /** Sets a size as it is measured, whatever counts as part of it. */
  size(e: El, side: "width" | "height", n: number) { this.sizes([{ e, n }], side); }
  sizes(list: { e: El; n: number }[], side: "width" | "height") {
    const known = list.map(({ e, n }) => {
      const c = this.css(e);
      const more = c.boxSizing === "border-box" ? 0 : (side === "width" ? ["paddingLeft", "paddingRight", "borderLeftWidth", "borderRightWidth"] : ["paddingTop", "paddingBottom", "borderTopWidth", "borderBottomWidth"]).reduce((s, k) => s + parseFloat(c[k as "paddingLeft"]), 0);
      return { e, n: n - more, inRow: !this.isFree(e) && /flex/.test(this.css(e.parentElement!).display) };
    });
    for (const { e, n, inRow } of known) {
      this.set(e, side, px(Math.max(1, n)));
      if (inRow) this.set(e, "flex-shrink", "0");
    }
  }
  spot(e: El) { const c = this.css(e); return { x: parseFloat(c.left) || 0, y: parseFloat(c.top) || 0 }; }
  /** Where those stand that stand freely. */
  spots(list: El[]) { return list.filter((e) => this.isFree(e)).map((e) => ({ e, ...this.spot(e) })); }
  place(e: El, x: number, y: number) {
    if (this.#laid.length && this.isBoard(e)) this.#fasten();
    if (e.style.right) this.set(e, "right", "");
    if (e.style.bottom) this.set(e, "bottom", "");
    this.set(e, "left", px(x));
    this.set(e, "top", px(y));
  }
  /** Whether these can be moved by one rule. For a few it is not worth it, and what has a move of its own keeps it. */
  light(list: El[]) { return list.length > 100 && list.length === this.chosen.length && list.every((e) => !this.isBoard(e) && this.css(e).translate === "none"); }
  /** Moves many layers for the eye only, by one rule: to write where each one is, for every picture on the screen, takes too long. */
  carry(list: El[], x: number, y: number) {
    if (!this.#carry) return;
    if (!this.#held.length) {
      for (const e of list) e.setAttribute(HELD, "");
      this.#held = list;
      this.#carry.setProperty("transition", "none", "important");
    }
    this.#carry.setProperty("translate", `${x}px ${y}px`, "important");
    this.carried = { x, y };
  }
  /** They stand again where they are written. */
  land() {
    for (const e of this.#held) e.removeAttribute(HELD);
    this.#held = [];
    this.#carry?.removeProperty("translate");
    this.carried = null;
  }
  nudge(dx: number, dy: number) {
    if (this.locked) return;
    const free = this.spots(this.chosen);
    if (!free.length) {
      // In a row or a column, the arrows change the order.
      if (this.one) this.order(dx + dy > 0 ? 1 : -1);
      return;
    }
    for (const s of free) this.place(s.e, s.x + dx, s.y + dy);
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
    const into = this.#around(r) ?? this.holder(r.x, r.y);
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

  #new = false;
  #typed = false;
  write(e: El, fresh = false) {
    if (this.locked) return;
    this.#new = fresh;
    this.#typed = false;
    this.chosen = [e];
    this.typing = e;
    this.begin();
  }
  words(text: string) {
    const e = this.typing;
    if (!e) return;
    if (text.includes("\n") && !/pre/.test(this.css(e).whiteSpace)) this.set(e, "white-space", "pre-wrap");
    e.textContent = text;
    this.#typed = true;
    this.commit(); // so the words are safe, whatever comes
  }
  /** The words are done. A text without words goes. */
  written() {
    const e = this.typing;
    if (!e) return;
    this.typing = null;
    if (!e.textContent?.trim()) {
      this.chosen = [];
      this.#take(e);
      if (this.#new && !this.#typed) { // it was never in the text
        this.#open = false;
        return void this.#survey();
      }
    }
    this.end();
  }

  remove() {
    if (this.locked || !this.chosen.length) return;
    for (const e of this.chosen) this.#take(e);
    this.chosen = [];
    this.over = null;
    this.commit();
  }
  copy(): string { return this.#sorted().map((e) => this.#write(e)).join("\n"); }
  #sorted() { return [...this.chosen].sort((a, b) => (a.compareDocumentPosition(b) & 4 ? -1 : 1)); }
  #double(e: El) {
    const c = e.cloneNode(true) as El;
    const [from, to] = [nodes(e), nodes(c)];
    from.forEach((n, i) => { const s = n.nodeType === 1 && (this.#styles.get(n as Element) ?? this.#from.get(n)?.has.get("style")); if (s) this.#styles.set(to[i] as Element, s); });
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
    this.chosen = this.#sorted().map((e) => this.#double(e)); // each stands where its original does
    if (move) for (const s of this.spots(this.chosen)) { if (this.isBoard(s.e)) this.#beside(s.e); else this.place(s.e, s.x + 16, s.y + 16); }
    if (move) this.commit();
    else this.#survey();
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
    const drop = `${NEVER}, style, title`;
    for (const e of page.querySelectorAll(drop)) e.remove();
    cleanTemplates(page, drop, (e) => e.remove());
    stripHandlers(page);
    this.#fill(page);
    const chosen = this.one;
    const into = (chosen && (this.isFrame(chosen) ? chosen : chosen.parentElement)) ?? this.boards[0];
    const made: El[] = [];
    const inside: El[] = [];
    const there = new Set(into ? this.spots([...into.children] as El[]).map((s) => `${s.x} ${s.y}`) : []);
    for (const x of [...page.body.children]) {
      const e = d.importNode(x, true) as El;
      if (this.isBoard(e)) { this.#insert(e, d.body); this.#name(e); this.#beside(e); }
      else if (into) { this.#insert(e, into); inside.push(e); }
      else continue;
      made.push(e);
    }
    if (!made.length) return false;
    if (into) {
      const [w, h] = [Math.max(0, into.offsetWidth - 20), Math.max(0, into.offsetHeight - 20)];
      for (const s of this.spots(inside)) { const off = there.has(`${s.x} ${s.y}`) ? 16 : 0; this.place(s.e, Math.min(s.x + off, w), Math.min(s.y + off, h)); }
    }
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
      this.edits++;
      this.made++;
      return;
    }
  }
  /** After a drag: what left its frame belongs to the artboard where it is now. */
  settle(list: El[], x: number, y: number) {
    const holds = (b: Rect) => x >= b.x && x <= b.x + b.width && y >= b.y && y <= b.y + b.height;
    const to = this.boards.find((o) => holds(this.box(o)));
    if (!to) return;
    const away = list.filter((e) => !this.isBoard(e) && this.isFree(e) && e.parentElement !== to && !holds(this.box(e.parentElement!))).map((e) => ({ e, r: this.box(e) }));
    const [bt, c] = [this.box(to), this.css(to)];
    const edge = [parseFloat(c.borderLeftWidth), parseFloat(c.borderTopWidth)];
    for (const { e, r } of away) {
      this.#take(e);
      this.#insert(e, to);
      this.place(e, Math.round((r.x - bt.x) / this.cam.z - edge[0]), Math.round((r.y - bt.y) / this.cam.z - edge[1]));
    }
  }
  rename(e: El, to: string) {
    if (this.locked) return;
    to = to.trim();
    if (this.isBoard(e)) { if (!to) return; e.dataset.board = to; } else if (to) e.dataset.name = to;
    else delete e.dataset.name;
    this.commit();
  }

  get layout() { const e = this.one; if (!e) return "free"; const c = this.css(e); return /flex/.test(c.display) ? (/column/.test(c.flexDirection) ? "column" : "row") : /grid/.test(c.display) ? "grid" : "free"; }
  /** Whether what is inside stands freely, or in a row or a column that keeps its own order and gaps. Nothing jumps more than it must. */
  arrange(to: "free" | "row" | "column") {
    const e = this.one;
    if (!e || to === this.layout || this.locked) return;
    const kids = this.inside(e);
    const was = kids.map((k) => ({ k, b: this.box(k) }));
    const [z, b, c] = [this.cam.z, this.box(e), this.css(e)];
    if (to === "free") {
      const edge = [parseFloat(c.borderLeftWidth), parseFloat(c.borderTopWidth)];
      const size = [e.offsetWidth, e.offsetHeight];
      for (const { k, b: r } of was) {
        this.set(k, "position", "absolute");
        this.place(k, (r.x - b.x) / z - edge[0], (r.y - b.y) / z - edge[1]);
      }
      this.sizes(was.map(({ k, b: r }) => ({ e: k, n: r.width / z })), "width");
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
    const seen = new Set<string>();
    const root = this.doc?.documentElement;
    const style = root ? this.css(root) : null;
    const pen = document.createElement("canvas").getContext("2d")!;
    for (const s of this.doc?.styleSheets ?? []) for (const r of s.cssRules) {
      if (!("selectorText" in r) || !/:root|^html$|^body$/.test((r as CSSStyleRule).selectorText)) continue;
      for (const p of (r as CSSStyleRule).style) {
        if (!p.startsWith("--") || !style || seen.has(p)) continue;
        const v = style.getPropertyValue(p).trim();
        if (!v || !CSS.supports("color", v)) continue;
        seen.add(p);
        pen.fillStyle = v;
        out.push({ name: p, value: hex(String(pen.fillStyle)) });
      }
    }
    return out;
  }

  /** What stands beside these, and what they are in: they are lined up with it. */
  beside(but: El[], p: Element | null | undefined = but[0]?.parentElement) {
    const mineToo = new Set<Element>(but);
    const others: Rect[] = [];
    for (const e of p?.children ?? []) {
      if (mineToo.has(e) || e.localName === "style") continue;
      const b = this.box(e);
      if (b.width && others.push(b) === 200) break;
    }
    if (p && p !== this.doc?.body) others.push(this.box(p));
    return others;
  }
  /** Where a dragged rectangle meets the edges and middles of others, and how far it is off. */
  snap(r: Rect, but: El[], edge: Edge | "all", others = this.beside(but)): { dx: number; dy: number; guides: Guide[] } {
    const near = 6;
    const lines = (b: Rect, x: boolean) => (x ? [b.x, b.x + b.width / 2, b.x + b.width] : [b.y, b.y + b.height / 2, b.y + b.height]);
    const mine = (x: boolean) => {
      const l = lines(r, x);
      if (edge === "all") return l;
      return x ? [...(edge.includes("w") ? [l[0]] : []), ...(edge.includes("e") ? [l[2]] : [])] : [...(edge.includes("n") ? [l[0]] : []), ...(edge.includes("s") ? [l[2]] : [])];
    };
    const best = (x: boolean) => {
      let found: { d: number; at: number; b: Rect } | null = null;
      const myLines = mine(x);
      let limit = near;
      for (const b of others) for (const at of lines(b, x)) for (const m of myLines) {
        const diff = Math.abs(at - m);
        if (diff < limit) { limit = diff; found = { d: at - m, at, b }; }
      }
      return found;
    };
    const [h, v] = [best(true), best(false)];
    const guides: Guide[] = [];
    if (h) guides.push({ x: h.at, from: Math.min(r.y, h.b.y), to: Math.max(r.y + r.height, h.b.y + h.b.height) });
    if (v) guides.push({ y: v.at, from: Math.min(r.x, v.b.x), to: Math.max(r.x + r.width, v.b.x + v.b.width) });
    return { dx: h?.d ?? 0, dy: v?.d ?? 0, guides };
  }
}

export interface ArtboardMeta { index: number; name: string; id?: string; width?: number; height?: number }

const attrFromOpen = (open: string, attrs: { name: string; from: number; to: number }[], key: string): string | undefined => {
  const a = attrs.find((x) => x.name === key);
  if (!a) return undefined;
  const slice = open.slice(a.from, a.to);
  const m = /=\s*(?:"([^"]*)"|'([^']*)'|([^\s/>]+))/.exec(slice);
  if (!m) return "";
  return decodeEntities(m[1] ?? m[2] ?? m[3] ?? "");
};

const sizeFromAttrs = (get: (k: string) => string | undefined): { width?: number; height?: number } => {
  const style = get("style") ?? "";
  const parseDim = (prop: "width" | "height"): number | undefined => {
    const sm = new RegExp(`(?:^|;)\\s*${prop}\\s*:\\s*([\\d.]+)\\s*px`, "i").exec(style);
    if (sm) {
      const n = Math.round(Number(sm[1]));
      if (Number.isFinite(n) && n > 0) return n;
    }
    const am = /^([\d.]+)(?:px)?$/i.exec((get(prop) ?? "").trim());
    if (am) {
      const n = Math.round(Number(am[1]));
      if (Number.isFinite(n) && n > 0) return n;
    }
    return undefined;
  };
  const width = parseDim("width");
  const height = parseDim("height");
  return { ...(width ? { width } : {}), ...(height ? { height } : {}) };
};

/** Lists artboard metadata from a .weft file using the pure HTML tokenizer (no Chromium/DOM). */
export function listArtboards(text: string): ArtboardMeta[] {
  const parsed = parts(text);
  const out: ArtboardMeta[] = [];
  if (!parsed.no) {
    for (const p of parsed.kids) {
      if (p.kind !== "element") continue;
      const get = (k: string) => attrFromOpen(p.open, p.has, k);
      const board = get("data-board");
      if (board === undefined) continue;
      const id = get("id");
      out.push({ index: out.length, name: board, ...(id ? { id } : {}), ...sizeFromAttrs(get) });
    }
    return out;
  }
  // Fallback tokenizer scan for imperfect .weft files (skips comments, script, style).
  const cleaned = text
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<(script|style)\b[\s\S]*?<\/\1\s*>/gi, "");
  const tagRe = /<[a-z][^>]*\bdata-board\b[^>]*>/gi;
  for (const m of cleaned.matchAll(tagRe)) {
    const tag = m[0];
    const get = (k: string): string | undefined => {
      const re = new RegExp(`(?:^|\\s)${k}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s/>]+))`, "i");
      const am = re.exec(tag);
      return am ? decodeEntities(am[1] ?? am[2] ?? am[3] ?? "") : undefined;
    };
    const board = get("data-board");
    if (board === undefined) continue;
    const id = get("id");
    out.push({ index: out.length, name: board, ...(id ? { id } : {}), ...sizeFromAttrs(get) });
  }
  return out;
}

/** The artboards of a design, each as a page of its own that has all it needs and loads nothing. */
export async function artboards(text: string, path: string, project: number): Promise<{ path: string; html: string }[]> {
  const page = new DOMParser().parseFromString(text, "text/html");
  for (const e of page.querySelectorAll(NEVER)) e.remove();
  cleanTemplates(page, NEVER, (e) => e.remove());
  stripHandlers(page);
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
  const styles = async (s: string) => { for (const [all, , url] of [...s.matchAll(inStyle)]) if (own(url)) s = s.replaceAll(all, `url("${(await get(url)).replace(/["\\]/g, "\\$&")}")`); return s; };
  for (const e of page.querySelectorAll("*")) {
    for (const a of ["src", "href", "poster"]) if (e.hasAttribute(a) && e.matches("img, source, image, input, video") && (a === "poster" || !e.closest("video"))) e.setAttribute(a, await get(e.getAttribute(a)!)); // of a film its picture
    if (e.getAttribute("style")?.includes("url(")) e.setAttribute("style", await styles(e.getAttribute("style")!));
    if (e.localName === "style") e.textContent = await styles(e.textContent ?? "");
  }
  const rule = page.createElement("meta");
  rule.httpEquiv = "Content-Security-Policy";
  rule.content = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:";
  // As on the canvas: the page has no edge of its own, which would stand in the picture, and an artboard stands freely.
  const bare = page.createElement("style");
  bare.textContent = ":where([data-board]) { position: absolute; }";
  page.head.prepend(rule, bare);
  for (const side of ["margin", "padding"]) page.body.style.setProperty(side, "0", "important");
  const all = [...page.body.querySelectorAll<El>(":scope > [data-board]")];
  return all.map((b) => {
    b.style.left = b.style.top = "0px";
    page.body.replaceChildren(b);
    return { path: b.dataset.board!, html: `<!doctype html>\n${page.documentElement.outerHTML}` };
  });
}
const dataOf = (b: Blob) => new Promise<string>((ok, no) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.onerror = no; r.readAsDataURL(b); });
