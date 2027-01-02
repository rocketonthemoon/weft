// The canvas model: which page stands where, and which live frame shows it.
//
// An artboard is a place on the canvas that belongs to one page. A frame is a live copy of the app. When the
// person follows a link, the frame they used moves to the artboard of the page it now shows, and everything they
// did stays with it: what they typed, a basket, a session in memory. A fresh frame takes the place it left.

export const WIDTH = 1280;
export const HEIGHT = 800;
const GAP_X = 105;
export const GAP_Y = 175; // the name of a page has room above it, also when all is shown small
/** The place of the nth page. The canvas grows to a square: 2 by 2, 3 by 3, and so on, so that all of it shows as large as it can. */
function spot(n: number) {
  const k = Math.floor(Math.sqrt(n));
  const [column, row] = n - k * k < k ? [k, n - k * k] : [n - k * k - k, k];
  return { x: column * (WIDTH + GAP_X), y: row * (HEIGHT + GAP_Y) };
}

/** How many pages come on the canvas by themselves. Each is a live copy of the app. */
export const LIMIT = 12;
/** How many query-variant artboards (?key=val) can sit on the canvas at once. */
export const MAX_QUERY_VARIANTS = 8;
/** How to match an address to a canvas artboard slot. */
export type PageMatch = "path" | "exact";

/** kept is the address of a page that the person or an agent put here: it is there again the next time. */
export interface Artboard { id: number; path: string; address: string; title: string; x: number; y: number; width?: number; height?: number; kept?: string; again?: boolean /* only known from the last time, until the project or a link names it */ }
export interface Frame { name: string; artboard: number; address: string; path: string; src: string }
/** path names a page: /trips/[id] is one page, whichever trip it shows. address is an example of it. */
export interface Page { path: string; address: string }
export interface Canvas { origin: string; routes: string[]; artboards: Artboard[]; frames: Frame[]; before: Frame[] /* what a page showed, until it has loaded afresh */; more: Page[]; files: string[]; next: number; removed: string[]; spots: Record<string, [number, number]> }
/** What is kept of a canvas. Addresses have no port, which can be another one the next time. */
export interface Kept { added: string[]; removed: string[]; found?: string[]; papers?: Record<string, string> /* the colour behind each page */; spots: Record<string, [number, number]>; active: string; cam: Camera | null }
export interface Camera { x: number; y: number; z: number }

export const emptyCanvas = (origin = "", routes: string[] = []): Canvas => ({ origin, routes, artboards: [], frames: [], before: [], more: [], files: [], next: 1, removed: [], spots: {} });

const hasPart = (route: string) => route.includes("[");
const partly = /^(\d+|[0-9a-f]{16,}|[0-9a-f]{8}-[0-9a-f-]{27})$/i;

function matches(route: string, path: string): boolean {
  const want = route.split("/").slice(1);
  const have = path.split("/").slice(1);
  for (let i = 0; i < want.length; i++) {
    if (want[i].startsWith("[[...")) return true;
    if (want[i].startsWith("[...")) return have.length > i;
    if (have[i] === undefined || (have[i] !== want[i] && !/^\[.+\]$/.test(want[i]))) return false;
  }
  return want.length === have.length;
}

/** The page of an address. What follows ? or # is a state of that page. */
export function pagePath(address: string, routes: string[] = []): string {
  const u = URL.parse(address);
  if (!u) return "/";
  let path = u.pathname;
  if (path.length > 1) path = path.replace(/\/+$/, "") || "/";
  if (routes.includes(path)) return path;
  // A server gives the index file of a folder at the address of the folder as well.
  path = path.replace(/\/index\.html?$/i, "") || "/";
  if (routes.includes(path)) return path;
  const route = routes.find((r) => hasPart(r) && matches(r, path));
  return route ?? path.split("/").map((s) => (partly.test(s) ? "[id]" : s)).join("/");
}

/**
 * The canvas slot key of an address.
 * "path" (default) groups addresses by route/pathname.
 * "exact" keeps a non-empty query string (without #hash) so / and /?v=1 occupy distinct artboards.
 */
export function pageKey(address: string, routes: string[] = [], match: PageMatch = "path"): string {
  const path = pagePath(address, routes);
  if (match !== "exact") return path;
  const u = URL.parse(address);
  return u?.search ? path + u.search : path;
}

const queryVariants = (c: Canvas) => c.artboards.filter((a) => a.path.includes("?"));

/** Adds an artboard for the page at address, unless there is one, and returns it. */
export function addPage(c: Canvas, address: string, keep = true, match: PageMatch = "path"): Artboard {
  const path = pageKey(address, c.routes, match);
  const found = c.artboards.find((a) => a.path === path);
  if (found) {
    c.more = c.more.filter((p) => p.path !== path);
    if (keep) c.removed = c.removed.filter((p) => p !== path);
    return found;
  }
  if (match === "exact" && path.includes("?") && queryVariants(c).length >= MAX_QUERY_VARIANTS) {
    const base = pagePath(address, c.routes);
    return c.artboards.find((a) => a.path === base)
      ?? c.artboards.find((a) => a.path.startsWith(`${base}?`))
      ?? queryVariants(c)[0];
  }
  c.more = c.more.filter((p) => p.path !== path);
  if (keep) c.removed = c.removed.filter((p) => p !== path);
  const a = place(c, path, address);
  if (keep) a.kept = short(address);
  addFrame(c, a);
  return a;
}

export const short = (address: string) => { const u = URL.parse(address); return u ? u.pathname + u.search : address; };

// What a link may do when nobody clicked it: show a page. Not end a session, remove something or load a file.
const acts = /(log|sign)[-_]?(out|off)|delete|remove|destroy|cancel|unsubscribe|download|export|impersonate/i;
const isFile = /\.(?!html?$|php$|aspx?$|jsp$)[a-z0-9]{1,5}$/i;

/** Puts the pages that the project's files name on the canvas. Returns whether there are new ones. */
export function addRoutes(c: Canvas): boolean {
  const list = c.routes.filter((r) => !hasPart(r) && !acts.test(r));
  if (!list.includes("/")) list.unshift("/");
  return offer(c, list.map((r) => c.origin + r));
}

/** Pages found through links: the first ones come on the canvas, the others are listed. */
export function addLinks(c: Canvas, addresses: string[]): boolean {
  return offer(c, addresses.filter((a) => {
    const u = URL.parse(a);
    return !!u && u.origin === c.origin && !u.search && !acts.test(u.pathname) && !isFile.test(u.pathname);
  }));
}

function offer(c: Canvas, addresses: string[]): boolean {
  let added = false;
  for (const address of addresses) {
    const path = pagePath(address, c.routes);
    const there = c.artboards.find((a) => a.path === path);
    if (there?.again) there.again = undefined;
    if (c.files.includes(path) || there || c.more.some((p) => p.path === path)) continue;
    if (c.artboards.length < LIMIT && !c.removed.includes(path)) {
      addPage(c, address, false);
      added = true;
    } else if (c.more.length < 200) c.more.push({ path, address });
  }
  return added;
}

function place(c: Canvas, path: string, address: string): Artboard {
  let n = 0; // the first free place
  const kept = c.spots[path];
  const taken = (x: number, y: number) => c.artboards.some((a) => a.x === x && a.y === y);
  const held = Object.entries(c.spots).filter(([p]) => p !== path && !c.artboards.some((a) => a.path === p)).map(([, spot]) => spot); // for pages that are still to come
  const at = () => spot(n);
  while (taken(at().x, at().y) || held.some(([x, y]) => x === at().x && y === at().y)) n++;
  const a: Artboard = { id: c.next++, path, address, title: "", ...(kept && !taken(...kept) ? { x: kept[0], y: kept[1] } : at()) };
  c.artboards.push(a);
  return a;
}

function addFrame(c: Canvas, a: Artboard) {
  c.frames.push({ name: `weft-${c.next++}`, artboard: a.id, address: a.address, path: a.path, src: a.address });
}

/**
 * The frame called name now shows address. byPerson: they clicked or typed in it since it last arrived somewhere;
 * without that, the app itself went there (a redirect), and the frame stays where it is.
 * Returns the artboard to look at, if the person moved to another one.
 */
export function moved(c: Canvas, name: string, address: string, title: string, byPerson: boolean): Artboard | undefined {
  const frame = c.frames.find((f) => f.name === name);
  const from = c.artboards.find((a) => a.id === frame?.artboard);
  const u = URL.parse(address);
  if (!frame || !from || !u || u.origin !== c.origin) return undefined;
  const basePath = pagePath(address, c.routes);
  const exactKey = pageKey(address, c.routes, "exact");
  const fromIsExact = from.path.includes("?");
  const exactBoard = c.artboards.find((a) => a.path === exactKey);
  const targetKey = exactBoard ? exactKey : exactKey !== basePath && fromIsExact ? exactKey : basePath;
  const changed = targetKey !== frame.path;
  frame.address = address;

  if (exactKey === from.path || (!fromIsExact && basePath === from.path && (!exactBoard || exactBoard.id === from.id))) {
    frame.path = targetKey;
    from.address = address;
    if (title) from.title = title;
    return undefined;
  }
  if (!changed || !byPerson) return undefined;
  if (fromIsExact && !exactBoard && exactKey !== basePath) return undefined;

  let to = exactBoard ?? c.artboards.find((a) => a.path === basePath);
  const destKey = to ? to.path : basePath;
  if (destKey === from.path) return undefined;
  frame.path = targetKey;
  c.more = c.more.filter((p) => p.path !== destKey);
  if (!to) {
    to = place(c, basePath, address);
    // Without what follows ?, which can be a secret of a sign-in.
    if (!acts.test(u.pathname)) to.kept = u.pathname;
  }
  c.removed = c.removed.filter((p) => p !== destKey);
  to.address = address;
  if (title) to.title = title;
  c.frames = c.frames.filter((f) => f.artboard !== to.id);
  frame.artboard = to.id;
  addFrame(c, from);
  return to;
}

/** Loads the page of an artboard afresh. What it showed stays until the new one is there. */
export function reload(c: Canvas, a: Artboard) {
  c.before = [...c.before.filter((f) => f.artboard !== a.id), ...c.frames.filter((f) => f.artboard === a.id)];
  c.frames = c.frames.filter((f) => f.artboard !== a.id);
  addFrame(c, a);
}

/** All frames in the order in which they came: one that moved in the document would load again. */
export const standing = (c: Canvas) => (c.before.length ? [...c.before, ...c.frames].sort((a, b) => Number(a.name.slice(5)) - Number(b.name.slice(5))) : c.frames);

/** The address turned out to be a file to save, not a page. It goes, and links to it do not bring it back. */
export function forget(c: Canvas, name: string) {
  const id = c.frames.find((f) => f.name === name)?.artboard;
  const path = c.artboards.find((a) => a.id === id)?.path;
  if (path && !c.files.includes(path)) c.files.push(path);
  c.artboards = c.artboards.filter((a) => a.id !== id);
  c.frames = c.frames.filter((f) => f.artboard !== id);
  c.before = c.before.filter((f) => f.artboard !== id);
}

/** Takes a page off the canvas. It stays in the list. */
export function removeArtboard(c: Canvas, id: number) {
  const a = c.artboards.find((x) => x.id === id);
  if (!a) return;
  c.artboards = c.artboards.filter((x) => x.id !== id);
  c.frames = c.frames.filter((f) => f.artboard !== id);
  c.before = c.before.filter((f) => f.artboard !== id);
  c.more = c.more.filter((p) => p.path !== a.path);
  c.more.unshift({ path: a.path, address: a.address });
  if (!c.removed.includes(a.path)) c.removed.push(a.path);
}

/** What is kept of the canvas, so that it looks the same the next time. */
export function keep(c: Canvas, active: number, cam: Camera | null): Kept {
  return {
    added: c.artboards.flatMap((a) => (a.kept ? [a.kept] : [])), found: c.artboards.flatMap((a) => (a.kept || a.again ? [] : [short(a.address)])), removed: [...c.removed],
    spots: Object.fromEntries(c.artboards.map((a) => [a.path, [a.x, a.y]])), active: c.artboards.find((a) => a.id === active)?.path ?? "", cam,
  };
}

/** The canvas of an app, with the pages of the project's files and as the person left it. */
export function canvasOf(origin: string, routes: string[], kept: Partial<Kept> | null): Canvas {
  const c = emptyCanvas(origin, routes);
  c.removed = (kept?.removed ?? []).filter((p) => typeof p === "string");
  c.spots = Object.fromEntries(Object.entries(kept?.spots ?? {}).filter(([, s]) => Array.isArray(s) && s.length === 2 && s.every(Number.isFinite)));
  // Pages were smaller once, and stood three in a row. What was in that order comes into the new one.
  if (Object.values(c.spots).some(([x]) => x === 1300 || x === 2600)) for (const [p, [x, y]] of Object.entries(c.spots)) if (!(x % 1300) && !(y % 1020)) delete c.spots[p];
  addRoutes(c);
  for (const p of kept?.added ?? []) {
    if (typeof p === "string" && p.startsWith("/") && !p.startsWith("//")) {
      addPage(c, origin + p, true, URL.parse(origin + p)?.search ? "exact" : "path");
    }
  }
  // The pages that were found the last time are there at once. One that is not found again is gone the next time.
  const had = new Set(c.artboards);
  offer(c, (kept?.found ?? []).filter((p) => typeof p === "string" && p.startsWith("/") && !p.startsWith("//")).map((p) => origin + p));
  for (const a of c.artboards) if (!had.has(a)) a.again = true;
  return c;
}

/** What was typed, as a path of the running app. "" if it is the address of an app. */
export function asPath(text: string): string {
  text = text.trim();
  if (text.startsWith("/")) return text.replace(/^\/+/, "/");
  if (!text || text.includes("://") || /^[^/?#]*:\d+([/?#]|$)/.test(text) || /^(localhost|([\w-]+\.)+localhost|\d+(\.\d+){3}|\[[^\]]*\])([/?#]|$)/i.test(text)) return "";
  return `/${text}`;
}

export const MIN_ZOOM = 0.05;
export const MAX_ZOOM = 2;

/** How much a turn of the wheel zooms. A pinch comes as many small steps; one notch of a mouse is a large one, and must not jump. */
export const wheelZoom = (dy: number) => Math.exp(-Math.max(-25, Math.min(25, dy)) * 0.01);

/** Zooms by a factor and keeps the point (x, y) of the view where it is. */
export function zoomAt(cam: Camera, factor: number, x: number, y: number): Camera {
  const z = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, cam.z * factor));
  return { z, x: x - ((x - cam.x) * z) / cam.z, y: y - ((y - cam.y) * z) / cam.z };
}

/** The camera for a canvas that was just opened: the pages fill the width, and go on below. */
export function start(list: Artboard[], width: number, height: number): Camera {
  if (!list.length || width <= 0 || height <= 0) return { x: 24, y: 56, z: 0.5 };
  const x0 = Math.min(...list.map((a) => a.x));
  const y0 = Math.min(...list.map((a) => a.y));
  const w = Math.max(...list.map((a) => a.x + WIDTH)) - x0;
  const wide = Math.min(1, Math.max(MIN_ZOOM, Math.min((width - 47) / w, (height - 80) / HEIGHT)));
  // A last row that only just does not fit would lie under the tools: a little smaller, and all is there.
  const all = (height - 72) / (Math.max(...list.map((a) => a.y + HEIGHT)) - y0);
  const z = all >= wide * 0.75 ? Math.min(wide, all) : wide;
  return { z, x: 24 - x0 * z, y: 56 - y0 * z };
}

/** The camera that shows these artboards in a view of this size. */
export function fit(list: Artboard[], width: number, height: number, margin = Math.min(width, height) < 500 ? 24 : 48): Camera {
  if (!list.length || width <= 0 || height <= 0) return { x: margin, y: margin, z: 0.5 };
  const top = Math.max(margin, 34); // the name of a page stands above it
  const x0 = Math.min(...list.map((a) => a.x));
  const y0 = Math.min(...list.map((a) => a.y));
  const w = Math.max(...list.map((a) => a.x + WIDTH)) - x0;
  const h = Math.max(...list.map((a) => a.y + HEIGHT)) - y0;
  const z = Math.min(1, Math.max(MIN_ZOOM, Math.min((width - 2 * margin) / w, (height - margin - top) / h)));
  return { z, x: (width - w * z) / 2 - x0 * z, y: (height + top - margin - h * z) / 2 - y0 * z };
}

export interface Badge { under: boolean; right: boolean; inside: boolean }

/** Where each mark's number stands on a page so none covers its own element or another number. */
export function markBadges(marks: readonly { x: number; y: number; width: number; height: number }[], z: number): Badge[] {
  const s = 20 / Math.max(z, MIN_ZOOM);
  const pad = 2 / Math.max(z, MIN_ZOOM);
  const hits = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) =>
    a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
  const placed: { x: number; y: number; w: number; h: number }[] = [];
  return marks.map((m, idx) => {
    const opts: (Badge & { box: { x: number; y: number; w: number; h: number }; fits: boolean })[] = [
      { under: false, right: false, inside: false, box: { x: m.x, y: m.y - s - pad, w: s, h: s }, fits: m.y - s - pad >= 0 && m.x + s <= WIDTH },
      { under: true, right: false, inside: false, box: { x: m.x, y: m.y + m.height + pad, w: s, h: s }, fits: m.y + m.height + s + pad <= HEIGHT && m.x + s <= WIDTH },
      { under: false, right: true, inside: false, box: { x: m.x + m.width - s, y: m.y - s - pad, w: s, h: s }, fits: m.y - s - pad >= 0 && m.x + m.width - s >= 0 },
      { under: true, right: true, inside: false, box: { x: m.x + m.width - s, y: m.y + m.height + pad, w: s, h: s }, fits: m.y + m.height + s + pad <= HEIGHT && m.x + m.width - s >= 0 },
    ];
    const overlap = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) =>
      Math.max(0, Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x)) * Math.max(0, Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y));
    const collide = (box: { x: number; y: number; w: number; h: number }) => placed.reduce((sum, p) => sum + overlap(box, p), 0);
    const free = (o: typeof opts[number]) => o.fits && !placed.some((p) => hits(o.box, p));
    const clear = (o: typeof opts[number]) => free(o) && !marks.some((k, j) => j !== idx && hits(o.box, { x: k.x, y: k.y, w: k.width, h: k.height }));
    const insideRight = m.x + s > WIDTH;
    const inside: typeof opts[number] = {
      under: false, right: insideRight, inside: true,
      box: { x: insideRight ? m.x + m.width - s : m.x, y: m.y, w: s, h: s },
      fits: true,
    };
    const pool = opts.some((o) => o.fits) ? opts.filter((o) => o.fits) : [inside];
    const least = [...pool].sort((a, b) => collide(a.box) - collide(b.box))[0] ?? inside;
    const pick = opts.find(clear) ?? opts.find(free) ?? least;
    placed.push(pick.box);
    return { under: pick.under, right: pick.right, inside: pick.inside };
  });
}
