// Shared basics: tag sets, DOM handles and helpers ($, px, num, elOf…), formatting (clock, ago, plural), the
// server API wrapper (api, patch) with its error toasts, and the snap-to-grid / smart-guides toggles.
import { store } from "../lib/storage.ts";
import { ed } from "./state.ts";

const CLIENT = Math.random().toString(36).slice(2);
export const GRID = 8;

// One-time migration of localStorage keys renamed when the project was renamed
// from paper-lite to weft. Reads from `oldKey`, writes the value to `newKey`,
// removes `oldKey`, and returns the new value. After the first run per key
// `oldKey` is gone, so subsequent calls are plain reads.
export function migrateLSKey(newKey: string, oldKey: string): string | null {
  const cur = store.get(newKey);
  if (cur !== null) return cur;
  const old = store.get(oldKey);
  if (old === null) return null;
  store.set(newKey, old);
  store.remove(oldKey);
  return old;
}
export const TEXT_TAGS = new Set(["h1", "h2", "h3", "h4", "h5", "h6", "p", "span", "strong", "em", "small", "label", "a", "button", "li", "figcaption"]);
export const VOID_TAGS = new Set(["img", "hr", "br"]);
export const SVG_TAGS = new Set(["svg", "g", "path", "circle", "rect", "ellipse", "line", "polyline", "polygon",
  "defs", "linearGradient", "radialGradient", "stop", "filter", "feGaussianBlur", "clipPath", "mask"]);
export const SVG_NS = "http://www.w3.org/2000/svg";
export const TAGS = ["div", "section", "header", "footer", "nav", "main", "article", "aside", "h1", "h2", "h3", "h4", "h5", "h6", "p", "span",
  "strong", "em", "small", "label", "a", "button", "img", "ul", "ol", "li", "figure", "figcaption", "hr", "br",
  "svg", "g", "path", "circle", "rect", "ellipse", "line", "polyline", "polygon"];
export const GENERIC_FONTS = ["system-ui", "sans-serif", "serif", "monospace", "inherit"];
export const viewKey = () => (ed.S ? `weft:view:${ed.S.id}:${ed.S.rootId}` : null);
// Parses a JSON value saved in localStorage, or returns null when it's missing, unreadable or fails `valid`.
// Saved UI state is a convenience: a corrupt or hand-edited value must never stop the editor from starting.
export function parseStored<T>(raw: string | null, valid: (v: unknown) => v is T): T | null {
  if (!raw) return null;
  try {
    const v: unknown = JSON.parse(raw);
    return valid(v) ? v : null;
  } catch {
    return null;
  }
}
const isStringArray = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");
export const expanded: Set<string> = new Set(parseStored(migrateLSKey("weft:expanded", "paper-lite:expanded"), isStringArray) ?? []);
export const saveExpanded = () => store.set("weft:expanded", JSON.stringify([...expanded].slice(-400)));
export { clock, stamp, fullStamp } from "./time.ts";

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;
export function ago(iso: string) {
  const s = (Date.now() - new Date(iso).getTime()) / 1000;
  if (!Number.isFinite(s)) return "";
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return new Date(iso).toLocaleDateString();
}

// Elements the editor looks up by id are in ui/index.html (test/lint.ts checks every id exists), so this never returns null for them.
export const $ = (s: string, r: ParentNode = document): HTMLElement => (r.querySelector(s) as HTMLElement);
/** An <input> (or <textarea>) looked up like $(). */
export const $input = (s: string): HTMLInputElement => ($(s) as HTMLInputElement);
// The element an event came from: the editor only listens on elements, so the target is always one.
export const tgt = (e: Event) => (e.target as HTMLElement);
/** The nearest element matching `sel` from where the event came from. */
export const closestTo = (e: Event, sel: string) => (tgt(e).closest(sel) as HTMLElement | null);
/**
 * A layer by id; undefined before state loads, for no id (null parentId, nothing selected), or for a layer that no longer exists.
 */
export const nodeOf = (id: string | null | undefined) => (!ed.S || id == null ? undefined : ed.S.nodes[id]);
export function nodeOnPage(S: import("./state.ts").Doc | null | undefined, id: string | null | undefined): boolean {
  if (!S || !id || id === S.rootId || !S.nodes[id]) return false;
  let cur: import("./state.ts").Doc["nodes"][string] | undefined = S.nodes[id];
  let steps = 0;
  while (cur && steps++ < 512) {
    if (cur.parentId === S.rootId) return true;
    if (!cur.parentId) return false;
    cur = S.nodes[cur.parentId];
  }
  return false;
}
export const errMsg = (err: unknown) => (err instanceof Error ? err.message : String(err));
export const app = $("#app"), stage = $("#stage"), world = $("#world"),
  inspector = $("#inspector"), rightHead = $("#right-head"), inspectorFoot = $("#inspector-foot"),
  commentsPanelEl = $("#comments-panel"), commentThreadEl = $("#comment-thread");
export const px = (v: unknown) => (v == null ? "" : String(v).replace(/^(-?[\d.]+)px$/, "$1"));
export const num = (v: unknown, fallback: number = 0) => { const n = parseFloat(String(v)); return Number.isFinite(n) ? n : fallback; };
export const elOf = (id: string): HTMLElement | null => world.querySelector(`[data-node-id="${CSS.escape(id)}"]`);
// Everything selected: the multi-selection, else the single selected layer.
export const selectedIds = () => (ed.multi.length ? ed.multi : ed.sel ? [ed.sel] : []);
// Without layers inside other selected layers (moving or deleting a parent already takes its children along).
export const topmostSelected = () => {
  const S = ed.S;
  if (!S) return [];
  const ids = selectedIds(), set = new Set(ids);
  return ids.filter((id) => { for (let p = S.nodes[id]?.parentId; p; p = S.nodes[p]?.parentId) if (set.has(p)) return false; return true; });
};
// The .is-selected class (outline, and what interact.js drags) on exactly the selected layers' elements.
export function markSelected(syncPanel = true) {
  const ids = new Set(selectedIds());
  for (const el of (world.querySelectorAll(".is-selected") as NodeListOf<HTMLElement>)) if (!ids.has(el.dataset.nodeId ?? "")) el.classList.remove("is-selected");
  for (const id of ids) elOf(id)?.classList.add("is-selected");
  if (syncPanel) app.classList.toggle("has-sel", ids.size > 0);
}
export const isArtboard = (id: string | null | undefined) => Boolean(id && ed.S && ed.S.nodes[id] && ed.S.nodes[id].parentId === ed.S.rootId);
export const isTextNode = (id: string) => { const n = ed.S?.nodes[id]; return Boolean(n && !n.children.length && !VOID_TAGS.has(n.tag) && !SVG_TAGS.has(n.tag) && (n.text !== "" || TEXT_TAGS.has(n.tag))); };
export const isDarkColor = (c: string | null | undefined) => {
  const raw = (c || "").trim();
  const m6 = /^#?([0-9a-f]{6})(?:[0-9a-f]{2})?$/i.exec(raw);
  let r: number, g: number, b: number;
  if (m6) {
    const n = parseInt(m6[1], 16);
    r = (n >> 16) & 255; g = (n >> 8) & 255; b = n & 255;
  } else {
    const m3 = /^#?([0-9a-f]{3})$/i.exec(raw);
    if (m3) {
      r = parseInt(m3[1][0] + m3[1][0], 16); g = parseInt(m3[1][1] + m3[1][1], 16); b = parseInt(m3[1][2] + m3[1][2], 16);
    } else {
      const mRgb = /^rgba?\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)/i.exec(raw);
      if (!mRgb) return false;
      r = Number(mRgb[1]); g = Number(mRgb[2]); b = Number(mRgb[3]);
    }
  }
  const lum = (0.2126 * r + 0.7152 * g + 0.0722 * b) / 255;
  return lum < 0.45;
};
export const isDarkStageBg = (c: string | null | undefined) => !c || c.trim().toLowerCase() === "#eef2f6" || isDarkColor(c);
let toastTimer: ReturnType<typeof setTimeout> | undefined;
export function hideToast() {
  clearTimeout(toastTimer);
  const t = $("#toast");
  t.classList.remove("show");
  t.setAttribute("inert", "");
}
export function toast(msg: unknown, { agent = false, action = null, onAction = null, ms = 1600 }: { agent?: boolean, action?: string | null, onAction?: (() => unknown) | null, ms?: number } = {}) {
  const t = $("#toast");
  ed.toastNow = { msg: String(msg), agent, action, onAction };
  window.weft?.events.dispatchEvent(new Event("toast")); // before window.weft exists, main.ts replays it
  t.removeAttribute("inert");
  t.classList.add("show");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(hideToast, action ? Math.max(ms, 5000) : ms);
}

// Runs fn at most once at a time: calls made while the previous one is still pending are ignored, so a
// double-click on Duplicate / Export / Restore doesn't do it twice.
export function once<A extends unknown[], R>(fn: (...args: A) => Promise<R>): (...args: A) => Promise<R | undefined> {
  let pending = false;
  return async (...args: A) => {
    if (pending) return undefined;
    pending = true;
    try { return await fn(...args); } finally { pending = false; }
  };
}

// Changes still on their way to the server (beforeunload warns about them), and whether the page is being left:
// requests sent then use keepalive so they aren't cancelled with the page.
export let pendingWrites = 0;
let leaving = false;
export function setLeaving(on: boolean) { leaving = on; }

let appLoadingHideTimer: ReturnType<typeof setTimeout> | undefined;
let projectLoadSafetyTimer: ReturnType<typeof setTimeout> | undefined;
let pendingProjectLoadId = "";
let activeProjectSwitch = false;

export function setAppLoading(on: boolean) {
  const el = document.getElementById("loading-screen");
  if (!el) return;
  clearTimeout(appLoadingHideTimer);
  if (on) {
    el.hidden = false;
    el.classList.add("on");
    el.dataset.loading = "1";
    el.setAttribute("aria-busy", "true");
    return;
  }
  el.classList.remove("on");
  el.dataset.loading = "0";
  el.setAttribute("aria-busy", "false");
  appLoadingHideTimer = setTimeout(() => {
    if (!el.classList.contains("on")) el.hidden = true;
  }, 180);
}

export function beginProjectLoading(id: string) {
  pendingProjectLoadId = id;
  activeProjectSwitch = true;
  clearTimeout(projectLoadSafetyTimer);
  setAppLoading(true);
  projectLoadSafetyTimer = setTimeout(() => {
    pendingProjectLoadId = "";
    activeProjectSwitch = false;
    setAppLoading(false);
  }, 8000);
}

export function finishTabSwitch(renderedId?: string | null) {
  activeProjectSwitch = false;
  if (!pendingProjectLoadId || renderedId === pendingProjectLoadId) {
    pendingProjectLoadId = "";
    clearTimeout(projectLoadSafetyTimer);
    setAppLoading(false);
  }
}

export function clearAppLoadingForProject(projectId?: string | null) {
  if (activeProjectSwitch) return;
  if (pendingProjectLoadId && projectId !== pendingProjectLoadId) return;
  pendingProjectLoadId = "";
  clearTimeout(projectLoadSafetyTimer);
  setAppLoading(false);
}

export function cancelAppLoading() {
  pendingProjectLoadId = "";
  activeProjectSwitch = false;
  clearTimeout(projectLoadSafetyTimer);
  setAppLoading(false);
}

// `onError(status, data)`: handle an error response yourself (return true) instead of the default toast.
// Requests that do real work on the server (exports, git, checkpoints, imports, fetching fonts or images) get
// longer than ordinary edits before they're given up on.
const SLOW_ROUTE = /^\/api\/(export|git|checkpoints|fonts\/google|projects|assets|audit)\b/;
export const API_TIMEOUT_MS = 30_000, SLOW_API_TIMEOUT_MS = 300_000;
// The last error api() reported, for callers that add context to it ("Move not saved: …").
export let lastApiError = "";

// Connection state: while the server can't be reached, failed requests say so once instead of toasting per edit.
let offline = false;
export function setOnline(up: boolean) {
  if (up === !offline) return;
  offline = !up;
  if (offline) toast("Can't reach weft. Changes aren't being saved until the connection is back.", { ms: 8000 });
  else toast("Connection is back");
}
// Whether the live connection to the server is down. The browser can be online while weft itself is stopped
// or restarting; then a failed request means "can't reach weft" too, and gets the same single notice.
let streamDown = false;
export function setStreamDown(down: boolean) {
  streamDown = down;
  if (!down) setOnline(true);
}

/** The project this window shows: its tab in the browser, the active project in the desktop app. */
export const projectOfWindow = () => ed.shownProject || ed.S?.id || "";

export async function api(method: string, url: string, body?: unknown, { onError, timeoutMs, signal }: { onError?: (status: number, data: { error?: string, needsRestore?: boolean, othersEdits?: number, othersWho?: string[] }) => boolean | undefined | void, timeoutMs?: number, signal?: AbortSignal } = {}) {
  lastApiError = "";
  try {
    // Every request says which project it is for: the one this window shows (several are open at once). The
    // server refuses it (409, projectChanged) if that project no longer exists.
    const headers: Record<string, string> = { "content-type": "application/json", "x-client-id": CLIENT };
    const project = projectOfWindow();
    if (project) headers["x-project-id"] = project;
    const write = method !== "GET";
    if (write) pendingWrites++;
    let res: Response;
    // A request the server never answers (paused in a debugger, a sleeping laptop, a stuck proxy) would leave
    // its button and every in-flight guard waiting forever.
    const ctl = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; ctl.abort(); }, timeoutMs ?? (SLOW_ROUTE.test(url) ? SLOW_API_TIMEOUT_MS : API_TIMEOUT_MS));
    const onExternalAbort = () => ctl.abort();
    if (signal) {
      if (signal.aborted) ctl.abort();
      else signal.addEventListener("abort", onExternalAbort, { once: true });
    }
    try {
      res = await fetch(url, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), keepalive: leaving && write, signal: ctl.signal });
    } catch (err) {
      if (signal?.aborted) { lastApiError = "canceled"; return null; }
      if (timedOut || ctl.signal.aborted) throw new Error("weft didn't answer in time. Try again.", { cause: err });
      // fetch rejects (TypeError) only when the request never got an answer: the server is down or unreachable.
      if (!navigator.onLine || offline || streamDown) { setOnline(false); lastApiError = "offline"; return null; }
      throw new Error("Can't reach weft. Is it still running?", { cause: err });
    } finally {
      clearTimeout(timer);
      if (signal) signal.removeEventListener("abort", onExternalAbort);
      if (write) pendingWrites--;
    }
    const ct = res.headers.get("content-type") || "";
    const data = ct.includes("json") ? await res.json() : await res.text();
    if (!res.ok && onError?.(res.status, data)) return null;
    // Background requests (selection sharing, measurements) caught by a switch aren't worth a toast.
    if (res.status === 409 && data?.projectChanged && /^\/api\/(selection|measure)\b/.test(url)) return null;
    if (!res.ok) throw new Error(data.error || res.statusText);
    return data;
  } catch (err) {
    lastApiError = errMsg(err);
    toast(lastApiError);
    return null;
  }
}
// Uploads a file to the asset library as the raw request body (not base64 in JSON, which made images over
// ~18.75 MB fail the server's 25 MB JSON limit and cost a third more memory and bandwidth).
export async function uploadAsset(blob: Blob, fileName: string): Promise<{ id: string, url: string } | null> {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), SLOW_API_TIMEOUT_MS);
  try {
    const headers: Record<string, string> = { "content-type": blob.type || "application/octet-stream", "x-client-id": CLIENT };
    const project = projectOfWindow();
    if (project) headers["x-project-id"] = project;
    const res = await fetch(`/api/assets?${new URLSearchParams({ fileName })}`, {
      method: "POST",
      headers,
      body: blob,
      signal: ctl.signal,
    });
    const data = (res.headers.get("content-type") || "").includes("json") ? await res.json() : null;
    if (!res.ok) throw new Error(data?.error || res.statusText);
    return data;
  } catch (err) {
    toast(ctl.signal.aborted ? "Upload timed out. Try again." : errMsg(err));
    return null;
  } finally {
    clearTimeout(timer);
  }
}
export const patch = (id: string, body: Record<string, unknown>) => api("PATCH", `/api/nodes/${encodeURIComponent(id)}`, body);
export const patchStyles = (id: string, styles: Record<string, unknown>) => patch(id, { styles });

// Snap & Smart Guides state synced with Floating HUD buttons
export const snapInput = $input("#snap"), snapBtn = $("#snap-btn");
export function setSnap(on: boolean) {
  snapInput.checked = Boolean(on);
  snapBtn.classList.toggle("snap-on", snapInput.checked);
  snapBtn.setAttribute("aria-pressed", String(snapInput.checked));
  app.classList.toggle("grid-on", snapInput.checked);
  store.set("weft:snap", snapInput.checked ? "1" : "0");
}

export const smartGuidesInput = $input("#smart-guides"), guidesBtn = $("#guides-btn");
export function setSmartGuides(on: boolean) {
  smartGuidesInput.checked = Boolean(on);
  ed.smartGuides = smartGuidesInput.checked;
  guidesBtn.classList.toggle("snap-on", ed.smartGuides);
  guidesBtn.setAttribute("aria-pressed", String(ed.smartGuides));
  store.set("weft:smart-guides", ed.smartGuides ? "1" : "0");
  if (ed.S) window.weft?.events.dispatchEvent(new CustomEvent("inspector", { detail: { force: false } }));
}

export const pixelGridBtn = $("#pixel-grid-btn"), zoomCenterBtn = $("#zoom-center-btn"), wheelZoomsBtn = $("#wheel-zooms-btn");
export function setPixelGrid(on: boolean) {
  ed.pixelGrid = Boolean(on);
  app.classList.toggle("pixel-grid-on", ed.pixelGrid);
  pixelGridBtn.classList.toggle("snap-on", ed.pixelGrid);
  pixelGridBtn.setAttribute("aria-pressed", String(ed.pixelGrid));
  store.set("weft:pixel-grid", ed.pixelGrid ? "1" : "0");
}
export function setZoomCentersSelection(on: boolean) {
  ed.zoomCentersSelection = Boolean(on);
  zoomCenterBtn.classList.toggle("snap-on", ed.zoomCentersSelection);
  zoomCenterBtn.setAttribute("aria-pressed", String(ed.zoomCentersSelection));
  store.set("weft:zoom-center-sel", ed.zoomCentersSelection ? "1" : "0");
}
export function setWheelZooms(on: boolean) {
  ed.wheelZooms = Boolean(on);
  wheelZoomsBtn.classList.toggle("snap-on", ed.wheelZooms);
  wheelZoomsBtn.setAttribute("aria-pressed", String(ed.wheelZooms));
  store.set("weft:wheel-zooms", ed.wheelZooms ? "1" : "0");
}

// Listeners and initial state; ./index.ts runs each module's setup() once, in startup order.
export function setup() {
  window.addEventListener("offline", () => setOnline(false));
  window.addEventListener("online", () => setOnline(true));
  setSnap(migrateLSKey("weft:snap", "paper-lite:snap") === "1");
  snapBtn.addEventListener("click", () => { setSnap(!snapInput.checked); toast(snapInput.checked ? "Snap 8px on" : "Snap 8px off"); });
  setSmartGuides(store.get("weft:smart-guides") !== "0");
  guidesBtn.addEventListener("click", () => { setSmartGuides(!ed.smartGuides); toast(ed.smartGuides ? "Smart guides on" : "Smart guides off"); });
  setPixelGrid(ed.pixelGrid);
  pixelGridBtn.addEventListener("click", () => { setPixelGrid(!ed.pixelGrid); toast(ed.pixelGrid ? "Pixel grid on" : "Pixel grid off"); });
  setZoomCentersSelection(ed.zoomCentersSelection);
  zoomCenterBtn.addEventListener("click", () => { setZoomCentersSelection(!ed.zoomCentersSelection); toast(ed.zoomCentersSelection ? "Zoom centers selection" : "Zoom centers canvas"); });
  setWheelZooms(ed.wheelZooms);
  wheelZoomsBtn.addEventListener("click", () => { setWheelZooms(!ed.wheelZooms); toast(ed.wheelZooms ? "Scroll wheel zooms" : "Scroll wheel pans"); });
}
