// Canvas rendering: the root CSS and per-artboard stylesheets, the keyed DOM sync of the design tree (only
// changed nodes are rebuilt), the view transform and grid, and the measurements the overlay components draw
// (labels, agents, breadcrumbs; ../components/canvas) plus the layer rows for the Layers panel.
import { store } from "../lib/storage.ts";
import { WeftRootCss } from "../lib/root-css.ts";
import { ed, type AgentPending } from "./state.ts";
import { $, nodeOf, nodeOnPage, GRID, SVG_NS, SVG_TAGS, VOID_TAGS, app, clearAppLoadingForProject, commentsPanelEl, elOf, expanded, isArtboard, isDarkStageBg, isTextNode, markSelected, num, px, selectedIds, stage, viewKey, world } from "./core.ts";
import { renderInspector } from "./inspector.ts";
import { shareSelection, startEdit } from "./selection.ts";
import { renderPages } from "./pages.ts";
import { followAgentTick, measureCommentPins, renderCommentPins, renderCommentsPanel, updateCommentsBadge } from "./comments.ts";
import { applyGuidesOverlay, measureGuidesOverlay } from "./guides.ts";
import { createCanvasCssCache } from "./css-cache.ts";
import { isPenActive, renderPenOverlay } from "./vector/pen.ts";
import { clearVectorOverlay } from "./vector/canvas-utils.ts";
import { syncVectorEditFromDoc } from "./vector/edit.ts";
import { shaderCompositor } from "../lib/shaders/runtime.ts";
import { createClassUsageIndex, createRootCssIndex, indexOpenComments } from "./indexes.ts";
import type { Layer, Comment, RootCss } from "../lib/types.ts";
export type StageRect = { x: number, y: number, w: number, h: number };
export type OverlayLabel = { id: string, name: string, dim: string, vp: number | null, sel: boolean, occluded: boolean, x: number, y: number, maxW: number };
export type OverlayBox = { x: number, y: number, w: number, h: number, color: string };
export type OverlayCursor = { id: string, nodeId: string, look: boolean, color: string, name: string, sub: string, x: number, y: number, flipX: boolean, flipY: boolean };
export type OverlayShimmer = { id: string, x: number, y: number, w: number, h: number, color: string, name: string, phase: string, compact: boolean };
export type OverlayGhost = { color: string, name: string, phase: string } | null;
export type OverlayDotStrip = { id: string, x: number, y: number, scale: number, color: string };
export type Overlay = { labels: OverlayLabel[], agents: { boxes: OverlayBox[], cursors: OverlayCursor[], shimmers: OverlayShimmer[], ghost: OverlayGhost, dots: OverlayDotStrip[] },
  crumbs: { page: string, artboard: string, badge: string, snapped: boolean } };
export type LayerRow = { id: string, name: string, depth: number, twist: string, draggable: boolean, artboard: boolean, sel: boolean,
  agent: boolean, agentColor: string, icon: string, dim: string | null, comments: { count: number, replied: boolean } | null,
  /** "root": a component instance; "part": a layer inside one. */
  component: "root" | "part" | null };

// Root CSS: one project-wide stylesheet (variables, classes, states, @media, nesting), parsed and serialised by
// ui/src/lib/root-css.ts matching internal/rootcss/ on the Go server. The canvas renders it as a real stylesheet scoped to the world, with each
// layer's own styles as a rule between the base classes and the state / media / nested rules, the same cascade as
// the exported components.css. Layer classes are prefixed (wc-card) so they can't pick up the editor's own CSS.
const EMPTY_ROOT: RootCss = { vars: {}, rules: [] };
const rootCssIndex = createRootCssIndex();
const classUsageIndex = createClassUsageIndex();
export const rootOf = () => ed.S?.rootCss || EMPTY_ROOT;
export const definedClassList = () => rootCssIndex.definedClasses(rootOf());
export const definedKeyframeList = () => rootCssIndex.definedKeyframes(rootOf());
export const baseStylesOf = (name: string): Record<string, string> => rootCssIndex.baseStylesOf(rootOf(), name);
export const effectiveClassStyles = (n: Layer): Record<string, string> => rootCssIndex.effectiveClassStyles(rootOf(), n);
export const rulesUsing = (name: string) => rootCssIndex.rulesUsing(rootOf(), name);
// The inspector sits outside the canvas, so swatches resolve var(--x) themselves.
export const resolveVars = (v: unknown, depth: number = 0): string => (depth > 8 ? String(v ?? "") : String(v ?? "").replace(/var\(\s*(--[\w-]+)\s*(?:,\s*([^)]*))?\)/g,
  (m: string, name: string, fb: string | undefined) => (name in rootOf().vars ? resolveVars(rootOf().vars[name], depth + 1) : fb?.trim() || m)));
export const kebabCss = (k: string) => WeftRootCss.kebab(k);
export const classUsage = (name: string) => classUsageIndex.count(ed.S, name);

function scopedSheet(key: string) {
  let el = document.getElementById(key);
  if (el) return { el, created: false };
  el = document.createElement("style");
  el.id = key;
  document.head.append(el);
  return { el, created: true };
}
// Layers under the given roots, as [id, own styles] for the canvas stylesheet.
export function layerStyleList(nodes: Record<string, Layer>, rootIds: string[]): [string, Record<string, string>][] {
  const out: [string, Record<string, string>][] = [];
  const walk = (id: string) => { const n = nodes[id]; if (!n) return; out.push([id, n.styles]); (n.children || []).forEach(walk); };
  rootIds.forEach(walk);
  return out;
}

// Styles come from the canvas stylesheet (see renderCanvasCss); elements only carry their id and classes.
export function buildNodeEl(nodes: Record<string, Layer>, id: string): HTMLElement | SVGElement {
  const n = nodes[id];
  if (!n) return document.createElement("div");
  const svg = SVG_TAGS.has(n.tag);
  const el = svg ? document.createElementNS(SVG_NS, n.tag) : document.createElement(n.tag);
  el.dataset.nodeId = id;
  for (const c of n.classes || []) el.classList.add(`${WeftRootCss.CANVAS_PREFIX}${c}`);
  if (svg) { for (const [k, v] of Object.entries(n.attrs || {})) if (!k.startsWith("data-weft-hidden-")) el.setAttribute(k, v); (n.children || []).forEach((c) => el.append(buildNodeEl(nodes, c))); return el; }
  for (const [k, v] of Object.entries(n.attrs || {})) if (!k.startsWith("data-weft-hidden-")) el.setAttribute(k, v);
  if (n.tag === "button") (el as HTMLButtonElement).type = "button";
  if (n.tag === "a" || n.tag === "button" || n.attrs?.tabindex !== undefined) (el as HTMLElement).tabIndex = -1; // canvas layers never take focus; exports keep tabindex
  if (n.tag === "img") (el as HTMLImageElement).draggable = false;
  if (VOID_TAGS.has(n.tag)) return el;
  if (n.text) el.append(n.text);
  for (const c of n.children || []) el.append(buildNodeEl(nodes, c));
  return el;
}

// The canvas keeps its elements between renders and rebuilds an element only when its node changed. Patches from
// the server replace just the changed node objects in S.nodes, so "changed" is an identity check: builtFrom maps
// each canvas element to the node object it was built from. Code that changes a canvas element directly (text
// editing, drag/resize previews) calls markStale so the next render rebuilds it from the node.
const builtFrom: WeakMap<Element, Layer> = new WeakMap();
export const markStale = (el: Element | null | undefined) => { if (el) builtFrom.delete(el); };

// Newly created MCP nodes materialize smoothly once on first mount (without shifting geometry).
const mcpFreshNodes = new Map<string, { delay: number, expires: number }>();
const WIRE_HOLD_MS = 320; // how long a new section shows as bare outlines before its content starts filling in
const reducedMotion = typeof matchMedia !== "undefined" && matchMedia("(prefers-reduced-motion: reduce)").matches;

function hasOwnCssAnimation(el: Element): boolean {
  if (typeof getComputedStyle !== "function") return false;
  const anim = getComputedStyle(el).animationName;
  return Boolean(anim) && anim.split(",").some((part) => {
    const name = part.trim();
    return name !== "" && name !== "none";
  });
}

// An agent's new layer builds in: it shows only as the outline of its box (wn-mcp-wire), then after `delay` its
// content fades in while the outline fades out (wn-mcp-reveal). Media/SVG elements with their own CSS animation
// skip weftWireFadeIn so the reveal never overrides or desynchronizes their timeline.
function wireThenReveal(el: Element, delay: number) {
  if (reducedMotion) return;
  el.classList.add("wn-mcp-wire");
  setTimeout(() => {
    if (!el.isConnected) return;
    const keepAnim = hasOwnCssAnimation(el);
    if (keepAnim) el.classList.add("wn-mcp-keep-anim");
    el.classList.replace("wn-mcp-wire", "wn-mcp-reveal");
    setTimeout(() => {
      el.classList.remove("wn-mcp-reveal", "wn-mcp-keep-anim");
      // If styles/keyframes arrived while the reveal held control, align the element once its own animation starts.
      if (!keepAnim && el.isConnected && hasOwnCssAnimation(el)) scheduleAnimSync();
    }, 750);
  }, delay);
}

// Looping animations within an artboard share one timeline epoch so staggered MCP builds, node replacements,
// and incremental style edits stay in phase with each other (matching reopen, preview, and video export).
let syncedAnims = new WeakSet<Animation>();
let pendingAnimSync = new WeakSet<Element>();
let animSyncFrame = 0;

function isLoopingDesignAnim(anim: Animation): anim is CSSAnimation {
  if (typeof CSSAnimation === "undefined" || !(anim instanceof CSSAnimation)) return false;
  if (!anim.animationName || anim.animationName === "weftWireFadeIn") return false;
  return anim.effect?.getTiming().iterations === Infinity;
}

function alignArtboardLoops(abEl: Element) {
  if (!abEl.isConnected || ed.animationsPaused || reducedMotion) return;
  if (typeof abEl.getAnimations !== "function") return;
  const loops = abEl.getAnimations({ subtree: true }).filter(isLoopingDesignAnim);
  if (!loops.length) return;
  const waiting = loops.filter((a) => a.playState === "running" && (a.pending || a.startTime == null));
  const ready = loops.filter((a) => a.playState === "running" && !a.pending && a.startTime != null);
  if (ready.length) {
    const anchor = ready.find((a) => syncedAnims.has(a));
    const epoch = Number(anchor ? anchor.startTime : ready[0].startTime);
    for (const a of ready) {
      if (Math.abs(Number(a.startTime) - epoch) > 0.5) a.startTime = epoch;
      syncedAnims.add(a);
    }
  }
  if (waiting.length && !pendingAnimSync.has(abEl)) {
    pendingAnimSync.add(abEl);
    void Promise.allSettled(waiting.map((a) => a.ready)).then(() => {
      pendingAnimSync.delete(abEl);
      alignArtboardLoops(abEl);
    });
  }
}

function syncAllArtboardLoops() {
  const S = ed.S;
  if (!S || !S.nodes[S.rootId] || ed.animationsPaused || reducedMotion) return;
  for (const ab of S.nodes[S.rootId].children) {
    const abEl = elOf(ab);
    if (abEl) alignArtboardLoops(abEl);
  }
}

function scheduleAnimSync() {
  if (animSyncFrame || ed.animationsPaused || reducedMotion) return;
  animSyncFrame = requestAnimationFrame(() => {
    animSyncFrame = 0;
    syncAllArtboardLoops();
  });
}

export function markMcpFreshNodes(ids: string[]) {
  if (!ids.length) return;
  const now = typeof performance !== "undefined" ? performance.now() : Date.now();
  const expires = now + 1500;
  // Outlines first, then content fills in down the document: spread the reveals over at most ~1.2s.
  const step = Math.max(10, Math.min(45, 1200 / ids.length));
  ids.forEach((id, idx) => {
    mcpFreshNodes.set(id, { delay: WIRE_HOLD_MS + Math.round(idx * step), expires });
  });
}

export function setViewportOverride(id: string | null | undefined, width: number | string | null) {
  if (!id) return;
  if (width && Number.isFinite(Number(width)) && Number(width) > 0) ed.viewportOverrides[id] = Math.round(Number(width));
  else delete ed.viewportOverrides[id];
  render();
}

// One element for node n: id, classes, attributes and text, without children.
function nodeShell(n: Layer): Element {
  const svg = SVG_TAGS.has(n.tag);
  const el = svg ? document.createElementNS(SVG_NS, n.tag) : document.createElement(n.tag);
  el.dataset.nodeId = n.id;
  el.classList.add(`${NODE_CLASS}${n.id}`);
  for (const c of n.classes || []) el.classList.add(`${WeftRootCss.CANVAS_PREFIX}${c}`);
  for (const [k, v] of Object.entries(n.attrs || {})) if (!k.startsWith("data-weft-hidden-")) el.setAttribute(k, v);
  if (svg) return el;
  if (ed.S && n.parentId === ed.S.rootId) {
    const w = (n.styles?.width || effectiveClassStyles(n).width || "").trim();
    if (!w || w === "auto" || w === "fit-content" || w === "max-content" || w === "min-content") {
      el.setAttribute("data-intrinsic-width", "1");
    }
  }
  if (n.tag === "button") (el as HTMLButtonElement).type = "button";
  if (n.tag === "a" || n.tag === "button" || n.attrs?.tabindex !== undefined) (el as HTMLElement).tabIndex = -1; // canvas layers never take focus; exports keep tabindex
  if (n.tag === "img") (el as HTMLImageElement).draggable = false;
  if (!VOID_TAGS.has(n.tag) && n.text) el.append(n.text);
  return el;
}

// Bring `el` (or a new element) up to date with node `id`, reusing child elements whose nodes didn't change.
function syncNodeEl(nodes: Record<string, Layer>, id: string, el: Element | undefined): Element {
  const n = nodes[id];
  if (!n) return document.createElement("div");
  if (el && builtFrom.get(el) === n) {
    syncChildEls(nodes, n.children || [], el, el);
    return el;
  }
  const fresh = nodeShell(n);
  if (!el && mcpFreshNodes.has(id)) {
    const entry = mcpFreshNodes.get(id)!;
    mcpFreshNodes.delete(id);
    const now = typeof performance !== "undefined" ? performance.now() : Date.now();
    if (now < entry.expires) wireThenReveal(fresh, entry.delay);
  }
  builtFrom.set(fresh, n);
  if (!VOID_TAGS.has(n.tag)) syncChildEls(nodes, n.children || [], fresh, el);
  return fresh;
}

// The section each agent announced with start_section, by the layer it goes in (set at each render).
let pendingByParent: Map<string, AgentPending[]> = new Map();
const pendingEls = new Map<string, HTMLElement>();

// The box for an announced section: a plain outline, as tall as the agent guessed, in the layout where its next
// write_html will land. It isn't a layer, so it is never exported, saved or undone. Reused while unchanged.
function pendingEl(p: AgentPending): HTMLElement {
  const key = `${p.id}\0${p.parentId}\0${p.label}\0${p.height}`;
  const have = pendingEls.get(key);
  if (have) return have;
  const el = document.createElement("div");
  el.className = "weft-pending";
  el.dataset.pendingFor = p.label;
  el.dataset.pendingAgent = p.id;
  el.title = `${p.agent} is writing ${p.label}`;
  el.setAttribute("aria-hidden", "true");
  el.style.height = `${p.height}px`;
  pendingEls.set(key, el);
  return el;
}

function updatePendingByParent() {
  pendingByParent = new Map();
  const keep = new Set<string>();
  for (const p of ed.agentPending) {
    if (!ed.S?.nodes[p.parentId]) continue;
    pendingByParent.set(p.parentId, [...(pendingByParent.get(p.parentId) || []), p]);
    keep.add(`${p.id}\0${p.parentId}\0${p.label}\0${p.height}`);
  }
  for (const k of pendingEls.keys()) if (!keep.has(k)) pendingEls.delete(k);
}

// Make `parent`'s element children exactly `childIds`, taking elements to reuse from `from` (the old element).
function syncChildEls(nodes: Record<string, Layer>, childIds: string[], parent: Element, from: Element | undefined) {
  const cur = parent.children;
  const pending = pendingByParent.size ? pendingByParent.get((parent as HTMLElement).dataset?.nodeId || "") : undefined;
  // Usual case: same children in the same order. Sync each in place without building a lookup.
  if (!pending && from === parent && cur.length === childIds.length) {
    let same = true;
    for (let i = 0; i < cur.length && same; i++) same = builtFrom.get(cur[i])?.id === childIds[i];
    if (same) {
      for (let i = 0; i < childIds.length; i++) {
        const el = syncNodeEl(nodes, childIds[i], cur[i]);
        if (el !== cur[i]) cur[i].replaceWith(el);
      }
      return;
    }
  }
  const prev: Map<string, Element> = new Map();
  if (from) for (const c of (from.children as HTMLCollectionOf<HTMLElement>)) if (c.dataset?.nodeId) prev.set(c.dataset.nodeId, c);
  const kids = childIds.map((cid) => syncNodeEl(nodes, cid, prev.get(cid)));
  for (const p of pending || []) kids.splice(p.index != null ? Math.min(p.index, kids.length) : kids.length, 0, pendingEl(p));
  if (kids.length === cur.length && kids.every((k, i) => k === cur[i])) return;
  const texts = [...parent.childNodes].filter((x) => x.nodeType === Node.TEXT_NODE);
  parent.replaceChildren(...texts, ...kids);
}

// The canvas stylesheet is split so an edit only rewrites a small sheet: `canvas-css` (variables, base classes),
// one sheet per artboard with its layers' own styles, then `canvas-css-tail` (states, @media, nesting), in that
// order so the cascade matches the export. Layers are targeted by a per-node class (.wn-<id>) rather than the
// data-node-id attribute: when a sheet changes, the browser then re-styles only elements with the classes it
// mentions, instead of every element on the canvas.
const NODE_CLASS = "wn-";
const nodeCssSelector = (id: string) => `.${NODE_CLASS}${id}`;
const canvasCssCache = createCanvasCssCache();
// The per-artboard <style> elements by artboard id, so a render doesn't query the document for them.
const artboardSheets = new Map<string, HTMLStyleElement>();
function renderCanvasCss() {
  const S = ed.S;
  if (!S) return;
  const root = rootOf();
  const keyframeNames = rootCssIndex.definedKeyframes(root);
  const { head, tail, changed: rootChanged } = canvasCssCache.rootParts(root, "#world");
  const { el: headEl, created: headCreated } = scopedSheet("canvas-css");
  if ((headCreated || rootChanged) && headEl.textContent !== head) headEl.textContent = head;
  const { el: tailEl, created: tailCreated } = scopedSheet("canvas-css-tail");
  if (headEl.nextElementSibling !== tailEl && !((headEl.nextElementSibling as HTMLElement | null))?.dataset.artboardCss) headEl.after(tailEl);
  const activeIds = S.nodes[S.rootId].children;
  const activeAbIds = new Set<string>(activeIds);
  for (const ab of activeIds) {
    const abNode = S.nodes[ab];
    const abEl = elOf(ab);
    if (abNode && abEl && !SVG_TAGS.has(abNode.tag)) {
      const w = (abNode.styles?.width || effectiveClassStyles(abNode).width || "").trim();
      const intrinsic = !w || w === "auto" || w === "fit-content" || w === "max-content" || w === "min-content";
      abEl.toggleAttribute("data-intrinsic-width", intrinsic);
    }
    let el = artboardSheets.get(ab);
    const created = !el?.isConnected;
    if (!el || created) {
      el = document.createElement("style"); el.id = `canvas-css-ab-${ab}`; el.dataset.artboardCss = "1"; tailEl.before(el);
      artboardSheets.set(ab, el);
    }
    const { css, changed } = canvasCssCache.artboardCss(S.nodes, ab, "#world", nodeCssSelector, keyframeNames);
    if ((created || changed) && el.textContent !== css) el.textContent = css;
  }
  canvasCssCache.prune(activeAbIds);
  for (const [ab, el] of artboardSheets) if (!activeAbIds.has(ab)) { el.remove(); artboardSheets.delete(ab); }
  if ((tailCreated || rootChanged) && tailEl.textContent !== tail) tailEl.textContent = tail;
}

export function setAnimationsPaused(paused: boolean) {
  ed.animationsPaused = paused;
  store.set("weft:animations-paused", paused ? "1" : "0");
  world.classList.toggle("animations-paused", paused);
  const btn = document.getElementById("pause-anims-btn");
  if (btn) {
    btn.classList.toggle("snap-on", paused);
    btn.setAttribute("aria-pressed", String(paused));
  }
  if (!paused) scheduleAnimSync();
}

export function replayCanvasAnimations() {
  if (ed.animationsPaused) setAnimationsPaused(false);
  syncedAnims = new WeakSet();
  pendingAnimSync = new WeakSet();
  world.classList.add("animations-restarting");
  void (world as HTMLElement).offsetWidth;
  world.classList.remove("animations-restarting");
  scheduleAnimSync();
}

// Server patches can arrive tens of times a second while an agent works. They're applied to ed.S at once, but
// the canvas re-renders at most once per frame (scheduleRender); anything that reads the DOM right after an
// event calls flushRender first. A direct render() also satisfies a pending frame.
let renderFrame = 0;
export function scheduleRender() {
  if (!renderFrame) renderFrame = requestAnimationFrame(() => { renderFrame = 0; render(); });
}
export function flushRender() {
  if (renderFrame) render();
}

export function render() {
  if (renderFrame) { cancelAnimationFrame(renderFrame); renderFrame = 0; }
  const S = ed.S;
  if (!S) return;
  // Every page lookup below assumes rootId names a page in this document; a document that arrives without
  // it (a bad patch, a hand-edited file) would otherwise throw on every render and leave a blank canvas.
  if (!S.nodes[S.rootId]) {
    const fallback = S.pages.find((id) => S.nodes[id]);
    if (!fallback) return;
    S.rootId = fallback;
  }
  if (ed.editingId || ed.busy || ed.pointerHeld) { ed.pendingRender = true; return; }
  ed.pendingRender = false;
  if (ed.pendingSel && nodeOnPage(S, ed.pendingSel)) { ed.sel = ed.pendingSel; ed.pendingSel = null; ed.multi = []; shareSelection(); }
  else if (ed.pendingSel && S.nodes[ed.pendingSel]) { ed.pendingSel = null; }
  if (ed.pendingMulti && ed.pendingMulti.every((id) => nodeOnPage(S, id))) {
    ed.multi = ed.pendingMulti.length > 1 ? ed.pendingMulti : [];
    ed.sel = ed.pendingMulti[ed.pendingMulti.length - 1] ?? null;
    ed.pendingMulti = null;
    shareSelection();
  } else if (ed.pendingMulti && ed.pendingMulti.some((id) => S.nodes[id] && !nodeOnPage(S, id))) {
    ed.pendingMulti = null;
  }
  // Layers deleted (here or by an agent) or on another page leave the selection.
  if (ed.multi.length) {
    ed.multi = ed.multi.filter((id) => nodeOnPage(S, id));
    if (ed.multi.length < 2) { ed.sel = ed.multi[0] ?? null; ed.multi = []; }
    else if (!(ed.sel && ed.multi.includes(ed.sel))) ed.sel = ed.multi[ed.multi.length - 1];
  }
  if (ed.sel && !nodeOnPage(S, ed.sel)) ed.sel = null;
  if (ed.hoverId && !nodeOnPage(S, ed.hoverId)) ed.hoverId = null;
  const bg = S.nodes[S.rootId].styles.backgroundColor;
  stage.style.background = !bg || bg.toLowerCase() === "#eef2f6" ? "" : bg;
  updateGrid();
  const pageName = S.nodes[S.rootId].name || "Page 1";
  $("#stage-page-name").textContent = pageName;
  const collapsedPg = $("#collapsed-page-name"); collapsedPg.textContent = pageName; collapsedPg.title = pageName;
  renderPages();
  renderCanvasCss();
  window.weft.events.dispatchEvent(new Event("root-vars")); // RootVars.svelte
  updatePendingByParent();
  syncChildEls(S.nodes, S.nodes[S.rootId].children, world, world);
  for (const abId of S.nodes[S.rootId].children) {
    const el = elOf(abId);
    if (!el) continue;
    const vw = ed.viewportOverrides[abId];
    if (vw) el.style.width = `${vw}px`;
    else el.style.removeProperty("width");
  }
  const isEmpty = S.nodes[S.rootId].children.length === 0;
  const prevBtn = document.getElementById("top-preview-btn") as HTMLButtonElement | null;
  if (prevBtn) prevBtn.disabled = isEmpty;
  markSelected();
  updateCommentsBadge();
  renderLayers();
  renderInspector();
  if (!commentsPanelEl.hidden) renderCommentsPanel();
  updateOverlay();
  if (ed.followAgent) followAgentTick();
  if (ed.pendingEdit && nodeOnPage(S, ed.pendingEdit) && elOf(ed.pendingEdit)) { const id = ed.pendingEdit; ed.pendingEdit = null; startEdit(id); }
  else if (ed.pendingEdit && S.nodes[ed.pendingEdit] && !nodeOnPage(S, ed.pendingEdit)) { ed.pendingEdit = null; }
  clearAppLoadingForProject(S.id);
  scheduleAnimSync();
}

const VIEW_SAVE_MS = 150;
let viewSaveTimer: ReturnType<typeof setTimeout> | null = null;
let pendingViewSave: { key: string, json: string } | null = null;

export function flushViewSave() {
  if (viewSaveTimer !== null) { clearTimeout(viewSaveTimer); viewSaveTimer = null; }
  if (pendingViewSave) {
    store.set(pendingViewSave.key, pendingViewSave.json);
    pendingViewSave = null;
  }
}

function viewForStorage() {
  return ed.uiHiddenShift.x || ed.uiHiddenShift.y
    ? { x: ed.view.x - ed.uiHiddenShift.x, y: ed.view.y - ed.uiHiddenShift.y, z: ed.view.z }
    : ed.view;
}

function scheduleViewSave(key: string) {
  const json = JSON.stringify(viewForStorage());
  if (pendingViewSave && pendingViewSave.key !== key) {
    store.set(pendingViewSave.key, pendingViewSave.json);
  }
  pendingViewSave = { key, json };
  if (viewSaveTimer !== null) clearTimeout(viewSaveTimer);
  viewSaveTimer = setTimeout(() => {
    viewSaveTimer = null;
    if (pendingViewSave) {
      store.set(pendingViewSave.key, pendingViewSave.json);
      pendingViewSave = null;
    }
  }, VIEW_SAVE_MS);
}

let overlayRaf = 0;
let overlayDirty = false;
let hoverRaf = 0;
let hoverDirty = false;

export function scheduleOverlay() {
  if (overlayRaf) { overlayDirty = true; return; }
  updateOverlay();
  overlayRaf = requestAnimationFrame(() => {
    overlayRaf = 0;
    if (overlayDirty) {
      overlayDirty = false;
      updateOverlay();
    }
  });
}

// requestOverlay updates the overlay in the next frame, once however many times it is asked: presence arrives
// two or three times per agent edit, and measuring the overlay forces a layout of the whole canvas each time
// (in WebKit, up to tens of ms). A pending render updates the overlay itself; any direct update satisfies it.
let overlayRequest = 0;
export function requestOverlay() {
  if (overlayRequest || renderFrame) return;
  overlayRequest = requestAnimationFrame(() => { overlayRequest = 0; updateOverlay(); });
}

export function updateHoverBox() {
  hoverDirty = false;
  const cmtTargetEl = !ed.vectorEdit && ed.draftCommentNodeId ? elOf(ed.draftCommentNodeId) : null;
  const hovEl = cmtTargetEl || (!ed.vectorEdit && ed.hoverId && (ed.tool === "comment" || ed.hoverId !== ed.sel) && elOf(ed.hoverId));
  const box = $("#hover-box");
  box.classList.toggle("cmt-target", Boolean(cmtTargetEl) || (ed.tool === "comment" && Boolean(hovEl)));
  placeBox(box, hovEl ? rectOnStage(hovEl) : null);
}

export function scheduleHoverBox() {
  if (hoverRaf) { hoverDirty = true; return; }
  updateHoverBox();
  hoverRaf = requestAnimationFrame(() => {
    hoverRaf = 0;
    if (hoverDirty) {
      hoverDirty = false;
      updateHoverBox();
    }
  });
}

export function applyView(coalesce: boolean = false) {
  world.style.transform = `translate(${ed.view.x}px, ${ed.view.y}px) scale(${ed.view.z})`;
  updateGrid();
  const zoomBtn = $("#zoom-btn");
  const zoomTarget = zoomBtn.querySelector("#zoom-pct") || zoomBtn;
  const pct = `${Math.round(ed.view.z * 100)}%`;
  if (zoomTarget.textContent !== pct) zoomTarget.textContent = pct;
  const key = viewKey();
  if (key) {
    if (coalesce) scheduleViewSave(key);
    else {
      pendingViewSave = null;
      if (viewSaveTimer !== null) { clearTimeout(viewSaveTimer); viewSaveTimer = null; }
      store.set(key, JSON.stringify(viewForStorage()));
    }
  }
  if (coalesce) scheduleOverlay();
  else updateOverlay();
}

// Keep the snap grid aligned with world coordinates as you pan and zoom.
// The grid is one SVG tile (64 canvas px: a major line and 8px minor lines) rather than stacked CSS gradients:
// moving a layer repaints the grid under it every frame, and a cached image tile is far cheaper to repaint than
// four gradients, above all in the desktop app's WebKit, which paints in software.
let gridKey = "";
function gridTile(lw: number, major: string, minor: string | null): string {
  const r = (x: number, y: number, w: number, h: number, fill: string) => `<rect x='${x}' y='${y}' width='${w}' height='${h}' fill='${fill}'/>`;
  let body = "";
  if (minor) for (let k = 8; k < 64; k += 8) body += r(k, 0, lw, 64, minor) + r(0, k, 64, lw, minor);
  body += r(0, 0, lw, 64, major) + r(0, 0, 64, lw, major);
  return `url("data:image/svg+xml,${encodeURIComponent(`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64' width='64' height='64' preserveAspectRatio='none'>${body}</svg>`)}")`;
}
function updateGrid() {
  const st = app.style, z = ed.view.z;
  st.setProperty("--grid-major-size", `${GRID * 8 * z}px`);
  st.setProperty("--grid-x", `${ed.view.x}px`);
  st.setProperty("--grid-y", `${ed.view.y}px`);
  const dark = !ed.S || isDarkStageBg(ed.S.nodes[ed.S.rootId]?.styles.backgroundColor);
  stage.classList.toggle("stage-dark", dark);
  const showMinor = GRID * z >= 6; // 8px cells closer than 6 screen px turn into noise
  // Lines stay one screen pixel wide. Zoom is rounded to 2% steps so a pinch doesn't rebuild the tiles every frame.
  const lw = +(1 / Math.exp(Math.round(Math.log(z) / 0.02) * 0.02)).toFixed(4);
  const key = `${lw}|${dark}|${showMinor}`;
  if (key === gridKey) return;
  gridKey = key;
  st.setProperty("--grid-img", gridTile(lw, dark ? "rgba(255,255,255,0.14)" : "rgba(10,11,13,0.12)", showMinor ? (dark ? "rgba(255,255,255,0.06)" : "rgba(10,11,13,0.05)") : null));
  st.setProperty("--grid-ab-img", gridTile(lw, "rgba(59,102,245,0.18)", showMinor ? "rgba(59,102,245,0.08)" : null));
}

export function rectOnStage(el: Element, stageRect: DOMRect = stage.getBoundingClientRect()): StageRect {
  const r = el.getBoundingClientRect();
  return { x: r.left - stageRect.left, y: r.top - stageRect.top, w: r.width, h: r.height };
}

// Layout size in canvas px. SVG shapes (svg, circle, path, …) have no offsetWidth/offsetHeight, so fall back to
// their rendered box divided by the zoom.
export function layoutSize(el: Element) {
  const hel = (el as HTMLElement);
  if (hel.offsetWidth !== undefined) return { w: hel.offsetWidth, h: hel.offsetHeight };
  const r = el.getBoundingClientRect(), z = ed.view.z || 1;
  return { w: r.width / z, h: r.height / z };
}

const fmtDim = (v: number) => String(Math.round(v * 100) / 100);
function createOutlineBox(): HTMLElement {
  const el = document.createElement("span");
  el.className = "multi-box";
  for (const dir of ["nw", "ne", "sw", "se"]) {
    const i = document.createElement("i");
    i.className = dir;
    el.append(i);
  }
  const size = document.createElement("span");
  size.className = "mb-size";
  el.append(size);
  return el;
}
function syncOutlineBoxes(
  container: HTMLElement,
  items: { rect: StageRect, w: number, h: number }[],
  stageW: number,
  stageH: number,
) {
  while (container.children.length > items.length) container.lastChild?.remove();
  while (container.children.length < items.length) container.append(createOutlineBox());
  const placedPills: { x: number, y: number, w: number, h: number }[] = [];
  items.forEach(({ rect, w, h }, idx) => {
    const el = container.children[idx] as HTMLElement;
    placeBox(el, rect);
    el.classList.toggle("tiny", rect.w < 18 || rect.h < 18);
    const sizeEl = el.lastElementChild as HTMLElement;
    const text = `${fmtDim(w)} × ${fmtDim(h)}`;
    if (sizeEl.textContent !== text) sizeEl.textContent = text;
    const pw = text.length * 6.4 + 12;
    const ph = 17;
    const px = rect.x + rect.w / 2 - pw / 2;
    const py = rect.y + rect.h + 6;
    const onScreen = rect.w > 0 && rect.h > 0 && rect.x + rect.w > 0 && rect.x < stageW && rect.y + rect.h > 0 && rect.y < stageH
      && px + pw > 4 && px < stageW - 4 && py + ph < stageH - 6 && py > 4;
    const collides = onScreen && placedPills.some((p) => px < p.x + p.w + 4 && px + pw + 4 > p.x && py < p.y + p.h + 4 && py + ph + 4 > p.y);
    const showPill = onScreen && !collides;
    el.classList.toggle("hide-size", !showPill);
    if (showPill) placedPills.push({ x: px, y: py, w: pw, h: ph });
  });
}
export function placeBox(box: HTMLElement, r: StageRect | null) {
  if (!r) { box.style.display = "none"; return; }
  Object.assign(box.style, { display: "block", left: `${r.x}px`, top: `${r.y}px`, width: `${r.w}px`, height: `${r.h}px` });
}

export function setDropIndicator(targetRect: StageRect | null, lineRect: StageRect | null) {
  placeBox($("#drop-target"), targetRect);
  placeBox($("#drop-line"), lineRect);
}

function nodePageId(nid: string) {
  const S = ed.S;
  if (!S) return null;
  let n = S.nodes?.[nid];
  while (n?.parentId && S.nodes[n.parentId]) n = S.nodes[n.parentId];
  return n && S.pages?.includes(n.id) ? n.id : null;
}
export function commentPageId(c: Comment) {
  return nodePageId(c.nodeId) || c.pageId || ed.S?.rootId || null;
}
export function pageCommentsList() {
  const S = ed.S;
  if (!S) return [];
  return ed.comments.filter((c) => commentPageId(c) === S.rootId);
}
export function commentPinMap() {
  const S = ed.S;
  if (!S) return new Map();
  const map: Map<string, number> = new Map();
  let numIdx = 0;
  for (const c of pageCommentsList()) {
    if (c.status !== "resolved" && S.nodes[c.nodeId]) {
      numIdx += 1;
      map.set(c.id, numIdx);
    }
  }
  return map;
}

// Figma-style cursors, one per working agent, at what it is working on: the section it announced (start_section),
// else the layer it touched last. Clamped to the canvas so an agent working off-screen still shows which way it is.
function agentCursorsOnStage(stageRect: DOMRect, stageW: number, stageH: number): OverlayCursor[] {
  type Who = { id: string, name: string, color: string, look: boolean, sub: string, target: HTMLElement | null, nodeId: string };
  const byId = new Map<string, Who>();
  const phaseOf = (id: string) => ed.agentActive.find((a) => a.id === id);
  for (const c of ed.agentCursors) {
    const nodeId = (c.nodeIds || []).find((nid) => elOf(nid)) || "";
    const act = phaseOf(c.id);
    byId.set(c.id, { id: c.id, name: c.name || "Agent", color: c.color || "", look: c.mode === "look", sub: act?.phase || c.tool || "", target: nodeId ? elOf(nodeId) : null, nodeId });
  }
  for (const p of ed.agentPending) {
    const el = world.querySelector<HTMLElement>(`.weft-pending[data-pending-agent="${CSS.escape(p.id)}"]`);
    if (!el) continue;
    const prev = byId.get(p.id);
    const act = phaseOf(p.id);
    byId.set(p.id, { id: p.id, name: prev?.name || p.agent || "Agent", color: prev?.color || p.color || "", look: false, sub: act?.phase || `Writing ${p.label}`, target: el, nodeId: p.parentId });
  }
  const out: OverlayCursor[] = [];
  for (const w of byId.values()) {
    if (!w.target || !w.target.isConnected) continue;
    const r = rectOnStage(w.target, stageRect);
    // The arrow's tip sits just inside the top-left corner, like a pointer about to click it.
    const x = Math.round(Math.max(4, Math.min(stageW - 24, r.x + Math.min(14, r.w / 3))));
    const y = Math.round(Math.max(4, Math.min(stageH - 28, r.y + Math.min(12, r.h / 3))));
    out.push({ id: w.id, nodeId: w.nodeId, look: w.look, color: w.color, name: w.name, sub: w.sub, x, y, flipX: x > stageW - 240, flipY: y > stageH - 60 });
  }
  return out;
}

// The overlay's labels, agent boxes and cursors, and the breadcrumb are
// ui/src/components/canvas/*.svelte. This measures where everything sits (it owns the canvas DOM and view), hands that
// over as window.weft.overlay, and still places the selection and hover boxes.
export function updateOverlay() {
  const S = ed.S;
  if (overlayRequest) { cancelAnimationFrame(overlayRequest); overlayRequest = 0; }
  if (!S || !window.weft) return;
  overlayDirty = false;
  hoverDirty = false;

  // Phase 1: Batch all DOM geometry reads before any DOM style/Svelte mutations.
  const stageRect = stage.getBoundingClientRect();
  const stageW = stage.clientWidth;
  const stageH = stage.clientHeight;
  const selected = new Set(selectedIds());
  const hug = (v: string | undefined) => (!v || v === "auto" || v === "fit-content" ? "Hug" : px(v));
  const abItems = S.nodes[S.rootId].children.flatMap((id) => {
    const el = elOf(id);
    return el ? [{ id, el, r: rectOnStage(el, stageRect) }] : [];
  });
  const abById = new Map(abItems.map((item) => [item.id, item]));
  const labels = abItems.map(({ id, r }) => {
    const st = S.nodes[id].styles;
    const vp = ed.viewportOverrides[id] || null;
    const wLabel = vp ? `${vp}px` : hug(st.width);
    const dim = r.w > 180 || vp ? `${wLabel} × ${hug(st.height)} · ${Math.round(ed.view.z * 100)}%` : "";
    const isSel = selected.has(id);
    const maxW = Math.max(40, r.w);
    const labelW = isSel || vp ? Math.max(maxW, 220) : maxW;
    const occluded = abItems.some((o) => o.id !== id && o.r.x < r.x + labelW && o.r.x + o.r.w > r.x && o.r.y < r.y && o.r.y + o.r.h > r.y - 26);
    return { id, name: S.nodes[id].name, dim, vp, sel: isSel, occluded, x: r.x, y: r.y - 24, maxW };
  });
  const selEl = ed.sel ? (ed.dragPreviewEl?.id === ed.sel ? ed.dragPreviewEl.el : elOf(ed.sel)) : null;
  const measureOutline = (id: string) => {
    const el = elOf(id);
    if (!el) return null;
    const rect = rectOnStage(el, stageRect);
    const { w, h } = layoutSize(el);
    return { rect, w, h };
  };
  // Several layers: each selected layer gets its own outline & size pill (no big outer union rectangle covering everything).
  const multiItems = ed.multi.length ? ed.multi.flatMap((id) => { const m = measureOutline(id); return m ? [m] : []; }) : [];
  const multiRects = multiItems.map((m) => m.rect);
  const highlightItems = !ed.vectorEdit && ed.highlightIds.length
    ? ed.highlightIds.flatMap((id) => { const m = measureOutline(id); return m ? [m] : []; })
    : [];
  const unionOf = (rs: StageRect[]) => {
    const x0 = Math.min(...rs.map((r) => r.x)), y0 = Math.min(...rs.map((r) => r.y));
    return { x: x0, y: y0, w: Math.max(...rs.map((r) => r.x + r.w)) - x0, h: Math.max(...rs.map((r) => r.y + r.h)) - y0 };
  };
  const selRect = ed.vectorEdit ? null : (multiRects.length ? unionOf(multiRects) : selEl ? rectOnStage(selEl, stageRect) : null);
  let selSizeText: string | null = null;
  if (multiRects.length) selSizeText = `${ed.multi.length} layers`;
  else if (selEl) { const { w, h } = layoutSize(selEl); selSizeText = `${fmtDim(w)} × ${fmtDim(h)}`; }

  const selNode = nodeOf(ed.sel);
  const abOfNode = (nid: string): string | null => {
    let cur = S.nodes[nid];
    while (cur) {
      if (abById.has(cur.id)) return cur.id;
      if (!cur.parentId || cur.parentId === S.rootId) return null;
      cur = S.nodes[cur.parentId];
    }
    return null;
  };
  const activeAbColors = new Map<string, string>();
  for (const { id, color } of ed.agentNodes) {
    const abId = abOfNode(id);
    if (abId && !activeAbColors.has(abId)) activeAbColors.set(abId, color || "#2563eb");
  }
  for (const c of ed.agentCursors) {
    if (c.mode === "look") continue;
    for (const nid of c.nodeIds || []) {
      const abId = abOfNode(nid);
      if (abId && !activeAbColors.has(abId)) activeAbColors.set(abId, c.color || "#2563eb");
    }
  }
  const labelByAb = new Map(labels.map((l) => [l.id, l]));
  // A dot strip above the top-right corner of each artboard an agent is working in. No box over the artboard
  // itself: the agent's cursor shows where it is, and new layers draw their own outline before they fade in.
  const dots: OverlayDotStrip[] = [];
  for (const ab of abItems) {
    const color = activeAbColors.get(ab.id);
    if (!color || ab.r.w < 38) continue;
    const lbl = labelByAb.get(ab.id);
    const scale = Number(Math.max(0.32, Math.min(1, ed.view.z, (ab.r.w - 4) / 101)).toFixed(3));
    const dotW = 101 * scale;
    const collidesWithLabel = !lbl?.occluded && ab.r.w - dotW < 220;
    const yOffset = collidesWithLabel ? 27 + 10 * scale : 8 + 10 * scale;
    const rawY = Math.round(ab.r.y - yOffset);
    dots.push({
      id: ab.id,
      x: Math.round(ab.r.x + ab.r.w - dotW),
      y: rawY < 4 && ab.r.y + ab.r.h > 20 ? 4 : rawY,
      scale,
      color,
    });
  }
  const boxes: OverlayBox[] = [];
  const shimmers: OverlayShimmer[] = [];
  const ghost: OverlayGhost = null;
  const cursors = agentCursorsOnStage(stageRect, stageW, stageH);
  const root = S.nodes[S.rootId];
  let ab = nodeOf(ed.sel);
  while (ab && ab.parentId !== S.rootId) ab = nodeOf(ab.parentId);
  const abNode = ab || S.nodes[root.children[0]];
  const snapped = Boolean(ed.guides && (ed.guides.lines.length || ed.guides.gaps.length));
  let badge = "";
  if (!root.children.length) badge = "0 layers";
  else if (snapped) badge = "Snapped";
  else if (abNode) {
    const vw = ed.viewportOverrides[abNode.id];
    const abEl = elOf(abNode.id);
    const w = vw ?? (abEl ? Math.round(layoutSize(abEl).w) : Math.round(num(abNode.styles.width, 0)));
    if (w > 0) badge = `${w}px`;
  }
  const crumbs = { page: root.name || "Page 1", artboard: abNode ? abNode.name : (root.children.length ? "" : "Empty canvas"), badge, snapped };

  const cmtTargetEl = !ed.vectorEdit && ed.draftCommentNodeId ? elOf(ed.draftCommentNodeId) : null;
  const hovEl = cmtTargetEl || (!ed.vectorEdit && ed.hoverId && (ed.tool === "comment" || ed.hoverId !== ed.sel) && elOf(ed.hoverId));
  const hovRect = hovEl ? rectOnStage(hovEl, stageRect) : null;
  const parentEl = !ed.vectorEdit && !ed.multi.length && selNode && selNode.parentId && selNode.parentId !== S.rootId && !isArtboard(selNode.parentId) ? elOf(selNode.parentId) : null;
  const parentRect = parentEl ? rectOnStage(parentEl, stageRect) : null;
  const commentPlan = measureCommentPins(stageRect, stageW, stageH);
  const guidesPlan = measureGuidesOverlay(stageRect);

  const selBoxEl = $("#sel-box");
  const selSizeEl = $("#sel-size");
  const selSizeStable = Boolean(selRect && selBoxEl.style.display === "block" && (selSizeText === null || selSizeEl.textContent === selSizeText));
  let sw = 72, sh = 19;
  if (selSizeStable) {
    sw = selSizeEl.offsetWidth || 72;
    sh = selSizeEl.offsetHeight || 19;
  }

  // Phase 2: Commit DOM / Svelte mutations; only re-measure pills if their content or visibility changed.
  window.weft.overlay = { labels, agents: { boxes, cursors, shimmers, ghost, dots }, crumbs };
  window.weft.events.dispatchEvent(new Event("overlay"));

  placeBox(selBoxEl, selRect);
  selBoxEl.classList.toggle("multi", multiRects.length > 0);
  selBoxEl.classList.toggle("dimmed", highlightItems.length > 0);
  selBoxEl.classList.toggle("compact-h", Boolean(selRect && (selRect.w < 38 || selRect.h < 28)));
  selBoxEl.classList.toggle("compact-v", Boolean(selRect && (selRect.h < 38 || selRect.w < 28)));
  if (selSizeText !== null && selSizeEl.textContent !== selSizeText) selSizeEl.textContent = selSizeText;

  if (selRect && !selSizeStable) {
    sw = selSizeEl.offsetWidth || 72;
    sh = selSizeEl.offsetHeight || 19;
  }

  if (selRect) {
    const cx = selRect.x + selRect.w / 2;
    const minCx = 8 + sw / 2, maxCx = stageW - 8 - sw / 2;
    const clampedCx = maxCx >= minCx ? Math.max(minCx, Math.min(maxCx, cx)) : stageW / 2;
    const dx = Math.round(clampedCx - cx);
    const bx0 = clampedCx - sw / 2, bx1 = clampedCx + sw / 2;
    const belowY0 = selRect.y + selRect.h + 6, belowY1 = belowY0 + sh;
    const hitsHud = belowY1 > stageH - 56;
    const hitsLabel = labels.some((l) => {
      const lw = l.sel || l.vp ? Math.max(l.maxW, 200) : l.maxW;
      return bx0 < l.x + lw && bx1 > l.x && belowY0 < l.y + 22 && belowY1 > l.y;
    });
    const hitsSiblingAb = isArtboard(ed.sel) && abItems.some((o) => o.id !== ed.sel && bx0 < o.r.x + o.r.w && bx1 > o.r.x && belowY0 < o.r.y + o.r.h && belowY1 > o.r.y);
    if ((hitsHud || hitsLabel || hitsSiblingAb) && selRect.h >= 36) {
      let bottomOff = 6;
      for (const l of labels) {
        if (l.id === ed.sel) continue;
        const lw = l.sel || l.vp ? Math.max(l.maxW, 200) : l.maxW;
        if (bx0 < l.x + lw && bx1 > l.x && l.y < selRect.y + selRect.h && l.y + 22 > selRect.y + selRect.h - bottomOff - sh) {
          const needed = Math.ceil(selRect.y + selRect.h - l.y + 4);
          if (needed + sh <= selRect.h - 4) bottomOff = Math.max(bottomOff, needed);
        }
      }
      selSizeEl.style.top = "auto";
      selSizeEl.style.bottom = `${bottomOff}px`;
      selSizeEl.style.transform = `translate(calc(-50% + ${dx}px), 0)`;
    } else {
      selSizeEl.style.top = "100%";
      selSizeEl.style.bottom = "auto";
      selSizeEl.style.transform = `translate(calc(-50% + ${dx}px), 6px)`;
    }
  }
  syncOutlineBoxes($("#multi-boxes"), highlightItems.length > 0 ? [] : multiItems, stageW, stageH);
  syncOutlineBoxes($("#highlight-boxes"), highlightItems, stageW, stageH);
  renderCommentPins(commentPlan);
  placeBox($("#parent-box"), parentRect);
  const hoverBoxEl = $("#hover-box");
  hoverBoxEl.classList.toggle("cmt-target", Boolean(cmtTargetEl) || (ed.tool === "comment" && Boolean(hovEl)));
  placeBox(hoverBoxEl, hovRect);
  if (!ed.busy) setDropIndicator(null, null);
  applyGuidesOverlay(guidesPlan);
  if (ed.vectorEdit) syncVectorEditFromDoc();
  else if (ed.tool === "pen" && isPenActive()) renderPenOverlay();
  else if (!ed.busy) clearVectorOverlay();
  shaderCompositor.setHost(document.getElementById("shader-stage"));
  shaderCompositor.sync(S.nodes, (id) => {
    const el = elOf(id);
    if (!el) return null;
    const r = rectOnStage(el, stageRect);
    return { ...r, el };
  });
}

export const ICONS = {
  frame: `<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M2.5 5.5V2.5h3M10.5 2.5h3v3M13.5 10.5v3h-3M5.5 13.5h-3v-3"/></svg>`,
  text: `<svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"><path d="M1.8 12.5L4.8 4h.4l3 8.5M2.7 10h4.6M10 8.2c.5-.6 1.2-.9 2-.9 1.2 0 1.9.7 1.9 1.9v3.3M13.9 9.9h-2.1c-1.1 0-1.9.5-1.9 1.3s.7 1.3 1.7 1.3c1 0 1.8-.5 2.3-1.2"/></svg>`,
  row: `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"><path d="M3 3v8M7 3v8M11 3v8"/></svg>`,
  col: `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round"><path d="M3 3h8M3 7h8M3 11h8"/></svg>`,
  box: `<svg width="14" height="14" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.3"><rect x="2" y="3" width="10" height="8" rx="1.5"/></svg>`,
  vec: `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M8 1.5 14 4v4.5c0 3.3-2.6 5.4-6 6.5-3.4-1.1-6-3.2-6-6.5V4z"/></svg>`,
  img: `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"><path d="M9 3H3.5A1.5 1.5 0 002 4.5v7A1.5 1.5 0 003.5 13h8A1.5 1.5 0 0013 11.5V7"/><path d="M2.5 11.5l3.2-3 2.3 2.2 2-1.8 2.5 2.4"/><path d="M12.5 1l.5 1.4 1.4.5-1.4.5-.5 1.4-.5-1.4-1.4-.5 1.4-.5z" fill="currentColor" stroke="none"/></svg>`,
  component: `<svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><rect x="2.5" y="2.5" width="11" height="11" rx="1"/><path d="M8 5l3 3-3 3-3-3z"/></svg>`,
};
export function iconFor(n: Layer) {
  if (n.parentId === ed.S?.rootId) return ICONS.frame;
  if (n.componentId && !n.componentRootId) return ICONS.component;
  if (n.tag === "img") return ICONS.img;
  if (SVG_TAGS.has(n.tag)) return ICONS.vec;
  if (isTextNode(n.id)) return ICONS.text;
  const effCls = effectiveClassStyles(n);
  const effDisplay = n.styles.display ?? effCls.display;
  const effDir = n.styles.flexDirection ?? effCls.flexDirection;
  if (effDisplay === "flex" || effDisplay === "inline-flex") return effDir === "column" ? ICONS.col : ICONS.row;
  return ICONS.box;
}
// The tree is ui/src/components/LayersPanel.svelte. This builds its rows (it needs the editor's state: selection,
// expanded artboards, agents, comments) and hands them over through window.weft.
export function layerRows() {
  const S = ed.S;
  const selected = new Set(selectedIds());
  if (!S) return { rows: (([] as LayerRow[])), filtered: false };
  for (let p = ed.sel && S.nodes[ed.sel]?.parentId; p && p !== S.rootId; p = S.nodes[p]?.parentId) expanded.add(p);
  const agentColors = new Map(ed.agentNodes.map((a) => [a.id, a.color]));
  const q = ed.layerFilter.trim().toLowerCase();
  const commentsByNode = indexOpenComments(ed.comments);
  const rows: LayerRow[] = [];
  const row = (id: string, n: Layer, depth: number, twist: string) => {
    rows.push({
      id,
      name: n.name,
      depth,
      twist, // "open" | "closed" | "none"
      draggable: !q,
      artboard: n.parentId === S.rootId,
      sel: selected.has(id),
      agent: agentColors.has(id),
      agentColor: agentColors.get(id) || "",
      icon: iconFor(n),
      dim: n.parentId === S.rootId ? `${px(n.styles.width || "auto")}×${px(n.styles.height || "auto")}` : null,
      comments: commentsByNode.get(id) ?? null,
      component: n.componentId ? (n.componentRootId ? "part" : "root") : null,
    });
  };
  if (q) {
    const match = (n: Layer) => n.name.toLowerCase().includes(q) || n.tag.toLowerCase().includes(q) || (n.text && n.text.toLowerCase().includes(q));
    const visit = (id: string) => {
      const n = S.nodes[id];
      if (!n) return;
      if (match(n)) row(id, n, 0, "none");
      n.children.forEach(visit);
    };
    S.nodes[S.rootId].children.forEach(visit);
  } else {
    const walk = (id: string, depth: number) => {
      const n = S.nodes[id];
      const has = n.children.length > 0;
      const open = expanded.has(id);
      row(id, n, depth, has ? (open ? "open" : "closed") : "none");
      if (has && open) n.children.forEach((c) => walk(c, depth + 1));
    };
    S.nodes[S.rootId].children.forEach((c) => walk(c, 0));
  }
  return { rows, filtered: Boolean(q) };
}
export function renderLayers() {
  if (!ed.S) return;
  window.weft.events.dispatchEvent(new Event("layers"));
}
