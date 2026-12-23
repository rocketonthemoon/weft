// The canvas model: which page stands where, and which live frame shows it.
//
// An artboard is a place on the canvas that belongs to one page. A frame is a live copy of the app. When the
// person follows a link, the frame they used moves to the artboard of the page it now shows, and everything they
// did stays with it: what they typed, a basket, a session in memory. A fresh frame takes the place it left.

export const WIDTH = 1200;
export const HEIGHT = 800;
const GAP_X = 100;
const GAP_Y = 160;
const COLUMNS = 3;

export interface Artboard { id: number; path: string; title: string; x: number; y: number }
export interface Frame { name: string; artboard: number; address: string; path: string; src: string }
export interface Canvas { origin: string; artboards: Artboard[]; frames: Frame[]; next: number }
export interface Camera { x: number; y: number; z: number }

export const emptyCanvas = (): Canvas => ({ origin: "", artboards: [], frames: [], next: 1 });

/** The page of an address: its path. What follows ? or # is a state of that page. */
export function pagePath(address: string): string {
  const { pathname } = new URL(address);
  return pathname.length > 1 ? pathname.replace(/\/+$/, "") || "/" : pathname;
}

/** Adds an artboard for the page at address, unless there is one, and returns it. */
export function addPage(c: Canvas, address: string): Artboard {
  const found = c.artboards.find((a) => a.path === pagePath(address));
  if (found) return found;
  const a = place(c, address);
  addFrame(c, a.id, address);
  return a;
}

function place(c: Canvas, address: string): Artboard {
  const n = c.artboards.length;
  const a = { id: c.next++, path: pagePath(address), title: "", x: (n % COLUMNS) * (WIDTH + GAP_X), y: Math.floor(n / COLUMNS) * (HEIGHT + GAP_Y) };
  c.artboards.push(a);
  return a;
}

function addFrame(c: Canvas, artboard: number, address: string) {
  c.frames.push({ name: `weft-${c.next++}`, artboard, address, path: pagePath(address), src: address });
}

/**
 * The frame called name now shows address. byPerson: they clicked or typed in it since it last arrived somewhere;
 * without that, the app itself went there (a redirect), and the frame stays where it is.
 * Returns the artboard to look at, if the person moved to another one.
 */
export function moved(c: Canvas, name: string, address: string, title: string, byPerson: boolean): Artboard | undefined {
  const frame = c.frames.find((f) => f.name === name);
  const from = c.artboards.find((a) => a.id === frame?.artboard);
  if (!frame || !from || new URL(address).origin !== c.origin) return undefined;
  const path = pagePath(address);
  const changed = path !== frame.path;
  frame.address = address;
  frame.path = path;
  if (!changed || !byPerson || path === from.path) {
    if (title && path === from.path) from.title = title;
    return undefined;
  }
  const to = c.artboards.find((a) => a.path === path) ?? place(c, address);
  if (title) to.title = title;
  c.frames = c.frames.filter((f) => f.artboard !== to.id);
  frame.artboard = to.id;
  addFrame(c, from.id, c.origin + from.path);
  return to;
}

export function removeArtboard(c: Canvas, id: number) {
  c.artboards = c.artboards.filter((a) => a.id !== id);
  c.frames = c.frames.filter((f) => f.artboard !== id);
}

export const MIN_ZOOM = 0.05;
export const MAX_ZOOM = 2;

/** Zooms by a factor and keeps the point (x, y) of the view where it is. */
export function zoomAt(cam: Camera, factor: number, x: number, y: number): Camera {
  const z = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, cam.z * factor));
  return { z, x: x - ((x - cam.x) * z) / cam.z, y: y - ((y - cam.y) * z) / cam.z };
}

/** The camera that shows these artboards in a view of this size. */
export function fit(list: Artboard[], width: number, height: number, margin = 48): Camera {
  if (!list.length || width <= 0 || height <= 0) return { x: margin, y: margin, z: 0.5 };
  const x0 = Math.min(...list.map((a) => a.x));
  const y0 = Math.min(...list.map((a) => a.y));
  const w = Math.max(...list.map((a) => a.x + WIDTH)) - x0;
  const h = Math.max(...list.map((a) => a.y + HEIGHT)) - y0;
  const z = Math.min(1, Math.max(MIN_ZOOM, Math.min((width - 2 * margin) / w, (height - 2 * margin) / h)));
  return { z, x: (width - w * z) / 2 - x0 * z, y: (height - h * z) / 2 - y0 * z };
}
