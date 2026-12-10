// Drag and resize of the selected layer, with interact.js (bundled from npm). The preview moves the
// element directly; the server gets one patch when the gesture ends. Dragging any layer of a multi-selection moves
// all of them (those placed absolutely), saved as one undo step. Non-absolute flow/flex layers reorder within
// their container (or move into a sibling container) with a live drop indicator.
import interact from "interactjs";
import { ed } from "./state.ts";
import { GRID, SVG_TAGS, VOID_TAGS, elOf, isArtboard, isTextNode, lastApiError, num, patch, patchStyles, snapInput, stage, toast, topmostSelected, world } from "./core.ts";
import { effectiveClassStyles, layoutSize, markStale, rectOnStage, render, scheduleOverlay, setDropIndicator, updateOverlay } from "./render.ts";
import { canNestIn } from "./layers.ts";
import { batchEdit, pathTo, select } from "./selection.ts";
import { resizeFlexOverrides, type ParentLayout } from "../lib/layoutfx.ts";
import { computeFlowDropTarget } from "../lib/selnav.ts";
import {
  computeDistanceGuides,
  computeSnapGuides,
  unionRect,
  type Rect,
  type ResizeEdges,
  type SnapLock,
} from "./align.ts";
import { clearGuides, measureSnapContext, measureWorldSnapContext, type MeasuredContext } from "./guides.ts";
import { tryCapturePointer } from "./vector/canvas-utils.ts";

export type ReNestTarget = {
  parentId: string,
  index?: number,
  isFlow: boolean,
  clearFlexWidth?: boolean,
  relX?: number,
  relY?: number,
};

export type DetachPreview = {
  originArtboardId: string | null,
  grabWorldX: number,
  grabWorldY: number,
  w: number,
  h: number,
  inheritedFont: string | null,
  inheritedColor: string | null,
  ghostEl: HTMLElement | null,
  worldMeasured: MeasuredContext | null,
  detachPos: { x: number, y: number } | null,
  targetAbId: string | null,
  targetAbRelPos: { x: number, y: number } | null,
};

export type DragItem = { id: string, el: HTMLElement, x0: number, y0: number, w: number, h: number, x?: number, y?: number };
export type MultiDragOp = {
  items: DragItem[],
  union0: Rect,
  dx: number,
  dy: number,
  measured: MeasuredContext | null,
  lock: SnapLock,
};
export type SingleDragOp = {
  id: string,
  el: HTMLElement,
  x0: number,
  y0: number,
  w: number,
  h: number,
  dx: number,
  dy: number,
  startClientX: number,
  startClientY: number,
  x?: number,
  y?: number,
  measured: MeasuredContext | null,
  lock: SnapLock,
  detach: DetachPreview | null,
  reNest: ReNestTarget | null,
};
export type FlowDragOp = {
  kind: "flow",
  id: string,
  el: HTMLElement,
  originParentId: string,
  originParentDepth: number,
  originIndex: number,
  screenDx: number,
  screenDy: number,
  startClientX: number,
  startClientY: number,
  moved: boolean,
  targetParentId: string,
  targetIndex: number,
  lock: SnapLock,
  detach: DetachPreview | null,
};
export type ResizeOp = {
  id: string,
  el: HTMLElement,
  abs: boolean,
  rawW: number,
  rawH: number,
  rawX: number,
  rawY: number,
  w: number,
  h: number,
  x: number,
  y: number,
  aspect: number,
  moved: boolean,
  touchW: boolean,
  touchH: boolean,
  flexOverridesW: Record<string, unknown>,
  flexOverridesH: Record<string, unknown>,
  appliedFlexW: boolean,
  appliedFlexH: boolean,
  measured: MeasuredContext | null,
  lock: SnapLock,
};
export type DeltaRect = { left: number, top: number, width: number, height: number };
export type InteractEvent = {
  target: HTMLElement,
  dx: number,
  dy: number,
  clientX?: number,
  clientY?: number,
  deltaRect: DeltaRect,
  edges: ResizeEdges,
  interaction: { stop: () => void },
  shiftKey?: boolean,
  ctrlKey?: boolean,
  metaKey?: boolean,
  altKey?: boolean,
};
export type { ResizeEdges };

let op: MultiDragOp | SingleDragOp | FlowDragOp | ResizeOp | null = null;
const EMPTY_CTX = { parentRect: null, parentPadding: null, siblings: [] };

function readModifiers(ev?: { shiftKey?: boolean, ctrlKey?: boolean, metaKey?: boolean, altKey?: boolean }) {
  return {
    shift: Boolean(ev?.shiftKey || ed.shiftDown),
    mod: Boolean(ev?.ctrlKey || ev?.metaKey || ed.modDown),
    alt: Boolean(ev?.altKey || ed.altDown),
  };
}

function parentLayoutOf(id: string): ParentLayout {
  const n = ed.S?.nodes[id];
  const parentEl = n?.parentId && !isArtboard(id) ? elOf(n.parentId) : null;
  const pcs = parentEl ? getComputedStyle(parentEl) : null;
  if (!pcs || !/flex/.test(pcs.display)) return "other";
  return pcs.flexDirection.startsWith("column") ? "flex-column" : "flex-row";
}

function applyFlexPreview(el: HTMLElement, ov: Record<string, unknown>) {
  if ("flex" in ov) el.style.flex = ov.flex === null ? "0 1 auto" : String(ov.flex);
  if ("flexGrow" in ov && ov.flexGrow === null) el.style.flexGrow = "0";
  if ("flexBasis" in ov && ov.flexBasis === null) el.style.flexBasis = "auto";
  if ("flexShrink" in ov) el.style.flexShrink = ov.flexShrink === null ? "" : String(ov.flexShrink);
  if ("alignSelf" in ov) el.style.alignSelf = ov.alignSelf === null ? "auto" : String(ov.alignSelf);
}

function artboardOfNode(id: string | null | undefined): string | null {
  const S = ed.S;
  if (!S || !id) return null;
  let cur = S.nodes[id];
  while (cur) {
    if (cur.parentId === S.rootId) return cur.id;
    if (!cur.parentId) return null;
    cur = S.nodes[cur.parentId];
  }
  return null;
}

function artboardAtPoint(px: number, py: number, excludeEl: HTMLElement): string | null {
  const els = document.elementsFromPoint(px, py);
  for (const cand of els) {
    if (cand.closest(".weft-detach-ghost")) continue;
    const nodeEl = cand.closest<HTMLElement>("#world [data-node-id]");
    if (!nodeEl || excludeEl.contains(nodeEl)) continue;
    const ab = artboardOfNode(nodeEl.dataset.nodeId);
    if (ab) return ab;
  }
  return null;
}

function pointerOutsideRect(px: number, py: number, el: HTMLElement | null, margin = 8): boolean {
  if (!el) return true;
  const r = el.getBoundingClientRect();
  return px < r.left - margin || px > r.right + margin || py < r.top - margin || py > r.bottom + margin;
}

function canHostChild(dragId: string, targetId: string): boolean {
  const S = ed.S;
  if (!S || dragId === targetId) return false;
  const target = S.nodes[targetId], drag = S.nodes[dragId];
  if (!target || !drag || targetId === S.rootId) return false;
  if (VOID_TAGS.has(target.tag) || isTextNode(targetId)) return false;
  const targetSvg = SVG_TAGS.has(target.tag), dragSvg = SVG_TAGS.has(drag.tag);
  if (targetSvg) return dragSvg && (target.tag === "svg" || target.tag === "g") && drag.tag !== "svg";
  return !dragSvg || drag.tag === "svg";
}

function computeFlowDropForContainer(
  dragId: string,
  parentId: string,
  parentEl: HTMLElement,
  px: number,
  py: number,
  sr: DOMRect,
  showBox: boolean,
): { index: number, direction: "row" | "column", parentInnerW: number } {
  const S = ed.S!;
  const parentNode = S.nodes[parentId];
  const parentRect = rectOnStage(parentEl, sr);
  const pcs = getComputedStyle(parentEl);
  let direction: "row" | "column" = "column";
  let wrap = false;
  if (/flex/.test(pcs.display)) {
    direction = pcs.flexDirection.startsWith("row") ? "row" : "column";
    wrap = pcs.flexWrap !== "nowrap";
  } else if (/grid/.test(pcs.display)) {
    direction = pcs.gridAutoFlow.includes("column") ? "column" : "row";
    wrap = true;
  }
  const flowSiblings: { id: string, rect: { x: number, y: number, w: number, h: number } }[] = [];
  for (const cid of parentNode.children) {
    if (cid === dragId) continue;
    const cn = S.nodes[cid];
    if (!cn || cn.styles.position === "absolute") continue;
    const cel = elOf(cid);
    if (!cel) continue;
    flowSiblings.push({ id: cid, rect: rectOnStage(cel, sr) });
  }
  const drop = computeFlowDropTarget({
    dragId,
    parentChildren: parentNode.children,
    flowSiblings,
    pointer: { x: px - sr.left, y: py - sr.top },
    direction,
    wrap,
    parentRect,
  });
  setDropIndicator(showBox ? parentRect : null, drop.line);
  const padX = (parseFloat(pcs.paddingLeft) || 0) + (parseFloat(pcs.paddingRight) || 0);
  const z = ed.view.z || 1;
  const parentInnerW = Math.max(0, parentRect.w / z - parentEl.clientLeft * 2 - padX);
  return { index: drop.index, direction, parentInnerW };
}

function findReNestContainer(o: SingleDragOp, px: number, py: number, sr: DOMRect): { parentId: string, el: HTMLElement } | null {
  const S = ed.S;
  if (!S || !isArtboard(o.id)) return null;
  const z = ed.view.z || 1;
  const opW = o.w * z;
  const opH = o.h * z;
  const els = document.elementsFromPoint(px, py);
  for (const cand of els) {
    if (cand.closest(".weft-detach-ghost")) continue;
    const nodeEl = cand.closest<HTMLElement>("#world [data-node-id]");
    const cid = nodeEl?.dataset.nodeId;
    if (!cid || cid === o.id || !nodeEl || o.el.contains(nodeEl)) continue;
    const cn = S.nodes[cid];
    if (!cn || !canHostChild(o.id, cid)) continue;
    const hostAbId = artboardOfNode(cid);
    if (!hostAbId || hostAbId === o.id) continue;
    const hostAbEl = elOf(hostAbId);
    const hostAbNode = S.nodes[hostAbId];
    if (!hostAbEl || !hostAbNode) continue;
    const hostR = rectOnStage(hostAbEl, sr);
    const hugAb = hostAbNode.styles.height === "fit-content" || hostAbNode.styles.height === "auto" || !hostAbNode.styles.height;
    if (hostR.w * hostR.h <= opW * opH * 1.15 && !(hugAb && hostR.w >= opW * 0.8)) continue;
    const cr = rectOnStage(nodeEl, sr);
    const cs = getComputedStyle(nodeEl);
    const disp = cs.display;
    const isLayoutContainer = /flex|grid/.test(disp);
    const empty = cn.children.length === 0;
    if (isArtboard(cid)) {
      const fitsRow = /flex/.test(disp) && cs.flexDirection.startsWith("row") && cr.h >= opH * 0.8 && (cr.w >= opW * 1.08 || empty);
      const fitsCol = cr.w >= opW * 0.8 && (cr.h >= opH * 1.08 || empty || hugAb);
      if (fitsRow || fitsCol) return { parentId: cid, el: nodeEl };
      continue;
    }
    if (isLayoutContainer) {
      if (/flex/.test(disp) && cs.flexDirection.startsWith("row")) {
        if (cr.h >= opH * 0.8 && (cr.w >= opW * 1.08 || empty)) return { parentId: cid, el: nodeEl };
      } else if (/grid/.test(disp)) {
        if (cr.w >= opW * 0.8 && cr.h >= opH * 0.8 && (cr.w * cr.h > opW * opH * 1.15 || empty)) return { parentId: cid, el: nodeEl };
      } else if (cr.w >= opW * 0.8 && (cr.h >= opH * 1.08 || empty)) {
        return { parentId: cid, el: nodeEl };
      }
    }
  }
  return null;
}

function buildReNestStyles(id: string, o: SingleDragOp, target: ReNestTarget): Record<string, unknown> {
  if (!target.isFlow) {
    return { position: "absolute", left: target.relX ?? 0, top: target.relY ?? 0 };
  }
  const st: Record<string, unknown> = { position: null, left: null, top: null };
  if (target.clearFlexWidth) {
    const n = ed.S?.nodes[id];
    const wStr = String(n?.styles.width ?? "").trim();
    const wNum = parseFloat(wStr);
    if (wStr.endsWith("px") && Number.isFinite(wNum) && Math.abs(wNum - Math.round(o.w)) <= 4) {
      st.width = null;
    }
  }
  return st;
}

function createDetachState(id: string, el: HTMLElement, startClientX: number, startClientY: number): DetachPreview | null {
  const S = ed.S;
  if (!S || isArtboard(id) || !canNestIn(id, S.rootId)) return null;
  const z = ed.view.z || 1;
  const sr = stage.getBoundingClientRect();
  const r = el.getBoundingClientRect();
  const sz = layoutSize(el);
  const elWorldX = (r.left - sr.left - ed.view.x) / z;
  const elWorldY = (r.top - sr.top - ed.view.y) / z;
  const ptrWorldX = (startClientX - sr.left - ed.view.x) / z;
  const ptrWorldY = (startClientY - sr.top - ed.view.y) / z;
  const n = S.nodes[id];
  const cls = n ? effectiveClassStyles(n) : {};
  const cs = getComputedStyle(el);
  const worldCs = getComputedStyle(world);
  return {
    originArtboardId: artboardOfNode(id),
    grabWorldX: ptrWorldX - elWorldX,
    grabWorldY: ptrWorldY - elWorldY,
    w: sz.w,
    h: sz.h,
    inheritedFont: !n?.styles.fontFamily && !cls.fontFamily && cs.fontFamily && cs.fontFamily !== worldCs.fontFamily ? cs.fontFamily : null,
    inheritedColor: !n?.styles.color && !cls.color && cs.color && cs.color !== worldCs.color ? cs.color : null,
    ghostEl: null,
    worldMeasured: null,
    detachPos: null,
    targetAbId: null,
    targetAbRelPos: null,
  };
}

function ensureDetachGhost(id: string, srcEl: HTMLElement, d: DetachPreview): HTMLElement {
  if (d.ghostEl?.isConnected) return d.ghostEl;
  const clone = srcEl.cloneNode(true) as HTMLElement;
  clone.removeAttribute("data-node-id");
  for (const desc of clone.querySelectorAll("[data-node-id]")) desc.removeAttribute("data-node-id");
  clone.classList.remove("is-selected");
  clone.classList.add("weft-detach-ghost");
  const n = ed.S?.nodes[id];
  const cls = n ? effectiveClassStyles(n) : {};
  const rawW = String(n?.styles.width ?? cls.width ?? "").trim();
  const flexW = Boolean(n?.styles.flex || cls.flex || n?.styles.flexGrow || cls.flexGrow || n?.styles.flexBasis || cls.flexBasis);
  Object.assign(clone.style, {
    position: "absolute",
    margin: "0",
    translate: "",
    opacity: "0.9",
    pointerEvents: "none",
    zIndex: "9999",
    outline: "1.5px solid var(--accent)",
  });
  if (!rawW || rawW === "auto" || rawW === "fit-content" || rawW === "max-content" || rawW === "min-content" || rawW.endsWith("%") || flexW) {
    clone.style.width = `${Math.max(1, Math.round(d.w))}px`;
  }
  const rawH = String(n?.styles.height ?? cls.height ?? "").trim();
  if (rawH.endsWith("%")) clone.style.height = `${Math.max(1, Math.round(d.h))}px`;
  if (d.inheritedFont) clone.style.fontFamily = d.inheritedFont;
  if (d.inheritedColor) clone.style.color = d.inheritedColor;
  world.append(clone);
  d.ghostEl = clone;
  ed.dragPreviewEl = { id, el: clone };
  return clone;
}

function clearDetachGhost(id: string, d: DetachPreview | null) {
  if (!d) return;
  if (d.ghostEl) { d.ghostEl.remove(); d.ghostEl = null; }
  if (ed.dragPreviewEl?.id === id) ed.dragPreviewEl = null;
  d.detachPos = null;
  d.targetAbId = null;
  d.targetAbRelPos = null;
}

function positionDetachGhost(
  id: string,
  srcEl: HTMLElement,
  d: DetachPreview,
  px: number,
  py: number,
  mods: { shift: boolean, mod: boolean, alt: boolean },
  lock: SnapLock,
  snapToWorld: boolean,
): { x: number, y: number, nextLock: SnapLock } {
  const z = ed.view.z || 1;
  const sr = stage.getBoundingClientRect();
  const ptrWorldX = (px - sr.left - ed.view.x) / z;
  const ptrWorldY = (py - sr.top - ed.view.y) / z;
  const rawX = Math.round(ptrWorldX - d.grabWorldX);
  const rawY = Math.round(ptrWorldY - d.grabWorldY);
  const ghost = ensureDetachGhost(id, srcEl, d);

  if (snapToWorld) {
    if (!d.worldMeasured) d.worldMeasured = measureWorldSnapContext(sr);
    const ctx = d.worldMeasured?.context ?? EMPTY_CTX;
    const res = computeSnapGuides({ x: rawX, y: rawY, w: d.w, h: d.h }, ctx, {
      zoom: z,
      smartGuides: ed.smartGuides,
      snapGrid: snapInput.checked,
      gridSize: GRID,
      bypass: mods.mod,
      prevLock: lock,
    });
    ghost.style.left = `${res.rect.x}px`;
    ghost.style.top = `${res.rect.y}px`;
    const distances = mods.alt && d.worldMeasured ? computeDistanceGuides(res.rect, ctx) : [];
    const hasGuides = res.lines.length > 0 || res.gaps.length > 0;
    ed.guides = d.worldMeasured && (hasGuides || distances.length) ? {
      originEl: null,
      isWorld: true,
      lines: res.lines,
      gaps: res.gaps,
      distances,
      hud: hasGuides ? {
        x: res.rect.x + res.rect.w / 2,
        y: res.rect.y + res.rect.h + 28,
        text: `X ${res.rect.x} · Y ${res.rect.y}`,
        centered: res.centeredX || res.centeredY,
      } : null,
    } : null;
    return { x: res.rect.x, y: res.rect.y, nextLock: res.lock };
  }

  ghost.style.left = `${rawX}px`;
  ghost.style.top = `${rawY}px`;
  ed.guides = null;
  return { x: rawX, y: rawY, nextLock: lock };
}

function buildDetachStyles(id: string, d: DetachPreview, pos: { x: number, y: number }): Record<string, unknown> {
  const n = ed.S?.nodes[id];
  const cls = n ? effectiveClassStyles(n) : {};
  const styles: Record<string, unknown> = {
    position: "absolute",
    left: Math.round(pos.x),
    top: Math.round(pos.y),
  };
  const rawW = String(n?.styles.width ?? cls.width ?? "").trim();
  const flexW = Boolean(n?.styles.flex || cls.flex || n?.styles.flexGrow || cls.flexGrow || n?.styles.flexBasis || cls.flexBasis);
  if (!rawW || rawW === "auto" || rawW === "fit-content" || rawW === "max-content" || rawW === "min-content" || rawW.endsWith("%") || flexW) {
    styles.width = Math.max(1, Math.round(d.w));
  }
  const rawH = String(n?.styles.height ?? cls.height ?? "").trim();
  if (rawH.endsWith("%")) styles.height = Math.max(1, Math.round(d.h));
  for (const k of ["flex", "flexGrow", "flexShrink", "flexBasis", "alignSelf"] as const) {
    if (n?.styles[k] !== undefined) styles[k] = null;
  }
  if (d.inheritedFont) styles.fontFamily = d.inheritedFont;
  if (d.inheritedColor) styles.color = d.inheritedColor;
  return styles;
}

function clearFlowPreview(o: FlowDragOp) {
  clearDetachGhost(o.id, o.detach);
  o.el.style.translate = "";
  o.el.style.opacity = "";
  o.el.style.zIndex = "";
  markStale(o.el);
  setDropIndicator(null, null);
}

function findDropContainer(o: FlowDragOp, px: number, py: number): string {
  const S = ed.S;
  if (!S) return o.originParentId;
  const origEl = elOf(o.originParentId);
  if (origEl) {
    const r = origEl.getBoundingClientRect();
    const margin = 10;
    if (px >= r.left - margin && px <= r.right + margin && py >= r.top - margin && py <= r.bottom + margin) {
      return o.originParentId;
    }
  }
  const els = document.elementsFromPoint(px, py);
  for (const cand of els) {
    if (cand.closest(".weft-detach-ghost")) continue;
    const nodeEl = cand.closest<HTMLElement>("#world [data-node-id]");
    const cid = nodeEl?.dataset.nodeId;
    if (!cid || cid === o.id || !nodeEl || o.el.contains(nodeEl)) continue;
    const cn = S.nodes[cid];
    if (!cn || cid === S.rootId) continue;
    if (!canNestIn(o.id, cid)) continue;
    if (cid === o.originParentId) return cid;
    const sameAb = artboardOfNode(cid) === o.detach?.originArtboardId;
    const depth = pathTo(cid).length;
    const disp = getComputedStyle(nodeEl).display;
    const isLayoutContainer = /flex|grid/.test(disp);
    if (!sameAb ? (isLayoutContainer || isArtboard(cid)) : (depth <= o.originParentDepth || (cn.children.length === 0 && isLayoutContainer))) {
      return cid;
    }
  }
  return o.originParentId;
}

function dragStart(e: InteractEvent, id: string | undefined, fromLabel: boolean = false) {
  const S = ed.S;
  if (!S) { e.interaction.stop(); return; }
  const n = id ? S.nodes[id] : undefined;
  if (id && n && ed.multi.includes(id) && ed.tool === "select" && !ed.spaceDown && !ed.editingId && !ed.vectorEdit) {
    const items = topmostSelected().filter((sid) => S.nodes[sid]?.styles.position === "absolute" && elOf(sid)).map((sid) => {
      const el = (elOf(sid) as HTMLElement), st = S.nodes[sid].styles; // the filter kept only rendered layers
      markStale(el);
      const sz = layoutSize(el);
      return { id: sid, el, x0: num(st.left, el.offsetLeft), y0: num(st.top, el.offsetTop), w: sz.w, h: sz.h };
    });
    if (!items.length) { e.interaction.stop(); return; }
    const union0 = unionRect(items.map((it) => ({ x: it.x0, y: it.y0, w: it.w, h: it.h })))!;
    const measured = measureSnapContext(items.map((it) => it.id));
    op = { items, union0, dx: 0, dy: 0, measured, lock: {} };
    ed.busy = true;
    ed.moveEpoch++;
    return;
  }
  if (!id || !n || ed.tool !== "select" || ed.spaceDown || ed.editingId || ed.vectorEdit || (!fromLabel && id !== ed.sel)) {
    e.interaction.stop();
    return;
  }
  const el = elOf(id);
  if (!el) { e.interaction.stop(); return; }
  if (n.styles.position !== "absolute" && !isArtboard(id)) {
    const parentId = n.parentId;
    const parent = parentId ? S.nodes[parentId] : undefined;
    const originIndex = parent ? parent.children.indexOf(id) : -1;
    if (!parentId || !parent || originIndex < 0) { e.interaction.stop(); return; }
    const r0 = el.getBoundingClientRect();
    const startClientX = Number.isFinite(e.clientX) ? e.clientX! : r0.left + r0.width / 2;
    const startClientY = Number.isFinite(e.clientY) ? e.clientY! : r0.top + r0.height / 2;
    op = {
      kind: "flow",
      id,
      el,
      originParentId: parentId,
      originParentDepth: pathTo(parentId).length,
      originIndex,
      screenDx: 0,
      screenDy: 0,
      startClientX,
      startClientY,
      moved: false,
      targetParentId: parentId,
      targetIndex: originIndex,
      lock: {},
      detach: createDetachState(id, el, startClientX, startClientY),
    };
    markStale(el);
    ed.busy = true;
    ed.moveEpoch++;
    if (ed.sel !== id) select(id);
    return;
  }
  const sz = layoutSize(el);
  const measured = measureSnapContext([id]);
  const r0 = el.getBoundingClientRect();
  const startClientX = Number.isFinite(e.clientX) ? e.clientX! : r0.left + r0.width / 2;
  const startClientY = Number.isFinite(e.clientY) ? e.clientY! : r0.top + r0.height / 2;
  op = {
    id, el,
    x0: num(n.styles.left, el.offsetLeft), y0: num(n.styles.top, el.offsetTop),
    w: sz.w, h: sz.h, dx: 0, dy: 0,
    startClientX, startClientY,
    measured, lock: {},
    detach: createDetachState(id, el, startClientX, startClientY),
    reNest: null,
  };
  markStale(el); // the drag preview sets inline left/top
  ed.busy = true;
  ed.moveEpoch++;
  if (ed.sel !== id) select(id);
}

function dragMove(e: InteractEvent) {
  if (!op) return;
  if ("kind" in op && op.kind === "flow") {
    op.screenDx += e.dx;
    op.screenDy += e.dy;
    if (!op.moved) {
      if (Math.hypot(op.screenDx, op.screenDy) < 4) return;
      op.moved = true;
      op.el.style.opacity = "0.72";
      op.el.style.zIndex = "9999";
    }
    const z = ed.view.z || 1;
    const mods = readModifiers(e);
    const px = Number.isFinite(e.clientX) ? e.clientX! : op.startClientX + op.screenDx;
    const py = Number.isFinite(e.clientY) ? e.clientY! : op.startClientY + op.screenDy;
    const S = ed.S;
    const originAbEl = op.detach?.originArtboardId ? elOf(op.detach.originArtboardId) : null;
    const hitAb = artboardAtPoint(px, py, op.el);
    const shouldDetach = Boolean(op.detach && !hitAb && pointerOutsideRect(px, py, originAbEl, 8));
    if (shouldDetach && op.detach) {
      op.el.style.translate = "";
      op.el.style.opacity = "0.22";
      setDropIndicator(null, null);
      const pos = positionDetachGhost(op.id, op.el, op.detach, px, py, mods, op.lock, true);
      op.lock = pos.nextLock;
      op.detach.detachPos = { x: pos.x, y: pos.y };
      scheduleOverlay();
      return;
    }

    const targetParentId = findDropContainer(op, px, py);
    const crossingContainers = Boolean(op.detach && targetParentId !== op.originParentId);
    if (crossingContainers && op.detach) {
      op.el.style.translate = "";
      op.el.style.opacity = "0.22";
      const pos = positionDetachGhost(op.id, op.el, op.detach, px, py, mods, op.lock, false);
      op.lock = pos.nextLock;
      op.detach.detachPos = null;
    } else {
      clearDetachGhost(op.id, op.detach);
      ed.guides = null;
      op.el.style.opacity = "0.72";
      op.el.style.translate = `${op.screenDx / z}px ${op.screenDy / z}px`;
    }
    const parentEl = elOf(targetParentId);
    const parentNode = S?.nodes[targetParentId];
    if (S && parentEl && parentNode) {
      const sr = document.getElementById("stage")!.getBoundingClientRect();
      const { index } = computeFlowDropForContainer(op.id, targetParentId, parentEl, px, py, sr, targetParentId !== op.originParentId);
      op.targetParentId = targetParentId;
      op.targetIndex = index;
    }
    scheduleOverlay();
    return;
  }
  const mods = readModifiers(e);
  if ("items" in op) {
    op.dx += e.dx / ed.view.z; op.dy += e.dy / ed.view.z;
    let dx = op.dx, dy = op.dy;
    if (mods.shift) {
      if (Math.abs(dx) >= Math.abs(dy)) dy = 0;
      else dx = 0;
    }
    const rawUnion: Rect = { x: op.union0.x + dx, y: op.union0.y + dy, w: op.union0.w, h: op.union0.h };
    const ctx = op.measured?.context ?? EMPTY_CTX;
    const res = computeSnapGuides(rawUnion, ctx, {
      zoom: ed.view.z,
      smartGuides: ed.smartGuides,
      snapGrid: snapInput.checked,
      gridSize: GRID,
      bypass: mods.mod,
      prevLock: op.lock,
    });
    op.lock = res.lock;
    const sdx = res.rect.x - op.union0.x;
    const sdy = res.rect.y - op.union0.y;
    for (const it of op.items) {
      it.x = Math.round(it.x0 + sdx);
      it.y = Math.round(it.y0 + sdy);
      it.el.style.left = `${it.x}px`;
      it.el.style.top = `${it.y}px`;
    }
    const distances = mods.alt && op.measured ? computeDistanceGuides(res.rect, ctx) : [];
    const hasGuides = res.lines.length > 0 || res.gaps.length > 0;
    ed.guides = op.measured && (hasGuides || distances.length) ? {
      originEl: op.measured.originEl,
      isWorld: op.measured.isWorld,
      lines: res.lines,
      gaps: res.gaps,
      distances,
      hud: hasGuides ? {
        x: res.rect.x + res.rect.w / 2,
        y: op.measured.isWorld ? res.rect.y + res.rect.h + 28 : res.rect.y - 10,
        text: `X ${res.rect.x} · Y ${res.rect.y}`,
        centered: res.centeredX || res.centeredY,
      } : null,
    } : null;
    scheduleOverlay();
    return;
  }
  if (!("dx" in op)) return;
  const z = ed.view.z || 1;
  op.dx += e.dx / z; op.dy += e.dy / z;
  let dx = op.dx, dy = op.dy;
  if (mods.shift) {
    if (Math.abs(dx) >= Math.abs(dy)) dy = 0;
    else dx = 0;
  }
  if (op.detach) {
    const px = Number.isFinite(e.clientX) ? e.clientX! : op.startClientX + op.dx * z;
    const py = Number.isFinite(e.clientY) ? e.clientY! : op.startClientY + op.dy * z;
    const originAbEl = op.detach.originArtboardId ? elOf(op.detach.originArtboardId) : null;
    const hitAb = artboardAtPoint(px, py, op.el);
    if (!hitAb && pointerOutsideRect(px, py, originAbEl, 8)) {
      op.el.style.left = `${op.x0}px`;
      op.el.style.top = `${op.y0}px`;
      op.el.style.opacity = "0.22";
      setDropIndicator(null, null);
      const pos = positionDetachGhost(op.id, op.el, op.detach, px, py, mods, op.lock, true);
      op.lock = pos.nextLock;
      op.detach.detachPos = { x: pos.x, y: pos.y };
      op.detach.targetAbId = null;
      op.detach.targetAbRelPos = null;
      scheduleOverlay();
      return;
    }
    if (hitAb && hitAb !== op.detach.originArtboardId && canNestIn(op.id, hitAb)) {
      const targetAbEl = elOf(hitAb);
      if (targetAbEl) {
        op.el.style.left = `${op.x0}px`;
        op.el.style.top = `${op.y0}px`;
        op.el.style.opacity = "0.22";
        const sr = stage.getBoundingClientRect();
        setDropIndicator(rectOnStage(targetAbEl, sr), null);
        const pos = positionDetachGhost(op.id, op.el, op.detach, px, py, mods, op.lock, false);
        op.lock = pos.nextLock;
        op.detach.detachPos = null;
        op.detach.targetAbId = hitAb;
        const tr = targetAbEl.getBoundingClientRect();
        const ghostXStage = sr.left + ed.view.x + pos.x * z;
        const ghostYStage = sr.top + ed.view.y + pos.y * z;
        op.detach.targetAbRelPos = {
          x: Math.round((ghostXStage - tr.left) / z - targetAbEl.clientLeft),
          y: Math.round((ghostYStage - tr.top) / z - targetAbEl.clientTop),
        };
        scheduleOverlay();
        return;
      }
    }
    clearDetachGhost(op.id, op.detach);
    op.el.style.opacity = "";
    setDropIndicator(null, null);
  }
  const rawRect: Rect = { x: op.x0 + dx, y: op.y0 + dy, w: op.w, h: op.h };
  const ctx = op.measured?.context ?? EMPTY_CTX;
  const res = computeSnapGuides(rawRect, ctx, {
    zoom: ed.view.z,
    smartGuides: ed.smartGuides,
    snapGrid: snapInput.checked,
    gridSize: GRID,
    bypass: mods.mod,
    prevLock: op.lock,
  });
  op.x = res.rect.x;
  op.y = res.rect.y;
  op.lock = res.lock;
  op.el.style.left = `${op.x}px`;
  op.el.style.top = `${op.y}px`;

  if (isArtboard(op.id) && Math.hypot(dx * z, dy * z) >= 4) {
    const px = Number.isFinite(e.clientX) ? e.clientX! : op.startClientX + dx * z;
    const py = Number.isFinite(e.clientY) ? e.clientY! : op.startClientY + dy * z;
    const sr = stage.getBoundingClientRect();
    const nestHit = findReNestContainer(op, px, py, sr);
    if (nestHit) {
      op.el.style.opacity = "0.72";
      ed.guides = null;
      const pcs = getComputedStyle(nestHit.el);
      const isLayout = /flex|grid/.test(pcs.display);
      if (isLayout) {
        const { index, direction, parentInnerW } = computeFlowDropForContainer(op.id, nestHit.parentId, nestHit.el, px, py, sr, true);
        op.reNest = {
          parentId: nestHit.parentId,
          index,
          isFlow: true,
          clearFlexWidth: direction === "column" && op.w >= parentInnerW - 24,
        };
      } else {
        const pr = nestHit.el.getBoundingClientRect();
        const elRect = op.el.getBoundingClientRect();
        setDropIndicator(rectOnStage(nestHit.el, sr), null);
        op.reNest = {
          parentId: nestHit.parentId,
          isFlow: false,
          relX: Math.round((elRect.left - pr.left) / z - nestHit.el.clientLeft),
          relY: Math.round((elRect.top - pr.top) / z - nestHit.el.clientTop),
        };
      }
      scheduleOverlay();
      return;
    }
    op.reNest = null;
    op.el.style.opacity = "";
    setDropIndicator(null, null);
  }

  const distances = mods.alt && op.measured ? computeDistanceGuides(res.rect, ctx) : [];
  const hasGuides = res.lines.length > 0 || res.gaps.length > 0;
  ed.guides = op.measured && (hasGuides || distances.length) ? {
    originEl: op.measured.originEl,
    isWorld: op.measured.isWorld,
    lines: res.lines,
    gaps: res.gaps,
    distances,
    hud: hasGuides ? {
      x: res.rect.x + res.rect.w / 2,
      y: op.measured.isWorld ? res.rect.y + res.rect.h + 28 : res.rect.y - 10,
      text: `X ${res.rect.x} · Y ${res.rect.y}`,
      centered: res.centeredX || res.centeredY,
    } : null,
  } : null;
  scheduleOverlay();
}

function dragEnd() {
  if (!op) return;
  clearGuides();
  if ("kind" in op && op.kind === "flow") {
    const o = op;
    const detachPos = o.moved ? o.detach?.detachPos : null;
    const detachStyles = detachPos && o.detach ? buildDetachStyles(o.id, o.detach, detachPos) : null;
    clearFlowPreview(o);
    op = null; ed.busy = false;
    if (detachStyles && ed.S) {
      void patch(o.id, { parentId: ed.S.rootId, styles: detachStyles }).then((r) => notSaved(r, "Detach"));
      return;
    }
    const changed = o.moved && (o.targetParentId !== o.originParentId || o.targetIndex !== o.originIndex);
    if (changed) {
      void patch(o.id, { parentId: o.targetParentId, index: o.targetIndex }).then((r) => notSaved(r, "Move"));
    } else if (ed.pendingRender) render();
    else updateOverlay();
    return;
  }
  if ("items" in op) {
    const moved = op.items.filter((it) => it.x !== undefined && (it.x !== it.x0 || it.y !== it.y0));
    op = null; ed.busy = false;
    if (moved.length) void batchEdit(moved.map((it) => ({ op: "update", id: it.id, patch: { styles: { left: it.x, top: it.y } } }))).then((r) => notSaved(r, "Move"));
    else if (ed.pendingRender) render();
    else updateOverlay();
    return;
  }
  if (!("dx" in op)) return;
  const o = op;
  const { id, x, y, x0, y0, detach, reNest } = o;
  const detachPos = detach?.detachPos ?? null;
  const targetAbId = detach?.targetAbId ?? null;
  const targetAbRelPos = detach?.targetAbRelPos ?? null;
  const detachStyles = detachPos && detach ? buildDetachStyles(id, detach, detachPos) : null;
  clearDetachGhost(id, detach);
  o.el.style.opacity = "";
  setDropIndicator(null, null);
  op = null; ed.busy = false;
  if (reNest && ed.S) {
    const styles = buildReNestStyles(id, o, reNest);
    const body: Record<string, unknown> = { parentId: reNest.parentId, allowArtboardNest: true, styles };
    if (reNest.index !== undefined) body.index = reNest.index;
    void patch(id, body).then((r) => notSaved(r, "Move"));
  } else if (detachStyles && ed.S) {
    void patch(id, { parentId: ed.S.rootId, styles: detachStyles }).then((r) => notSaved(r, "Detach"));
  } else if (targetAbId && targetAbRelPos) {
    void patch(id, { parentId: targetAbId, styles: { position: "absolute", left: targetAbRelPos.x, top: targetAbRelPos.y } }).then((r) => notSaved(r, "Move"));
  } else if (x !== undefined && (x !== x0 || y !== y0)) void patchStyles(id, { left: x, top: y }).then((r) => notSaved(r, "Move"));
  else if (ed.pendingRender) render();
  else updateOverlay();
}

// Start resizing layer `id` (it must be the selected one); false when it can't be resized right now.
function beginResize(id: string | undefined, el: HTMLElement | null) {
  const n = id ? ed.S?.nodes[id] : undefined;
  if (!id || !n || !el || id !== ed.sel || ed.tool !== "select" || ed.spaceDown || ed.editingId || ed.vectorEdit || ed.multi.length) return false;
  markStale(el); // the resize preview sets inline width/height
  const sz = layoutSize(el);
  const rx = num(n.styles.left, el.offsetLeft);
  const ry = num(n.styles.top, el.offsetTop);
  const measured = measureSnapContext([id]);
  const pLayout = parentLayoutOf(id);
  const cls = effectiveClassStyles(n);
  op = {
    id,
    el,
    abs: n.styles.position === "absolute",
    rawW: sz.w,
    rawH: sz.h,
    rawX: rx,
    rawY: ry,
    w: sz.w,
    h: sz.h,
    x: rx,
    y: ry,
    aspect: sz.w > 0 && sz.h > 0 ? sz.w / sz.h : 1,
    moved: false,
    touchW: false,
    touchH: false,
    flexOverridesW: resizeFlexOverrides("width", n.styles, cls, pLayout),
    flexOverridesH: resizeFlexOverrides("height", n.styles, cls, pLayout),
    appliedFlexW: false,
    appliedFlexH: false,
    measured,
    lock: {},
  };
  ed.busy = true;
  ed.moveEpoch++;
  return true;
}
function resizeStart(e: InteractEvent) {
  if (!beginResize(e.target.dataset.nodeId, e.target)) e.interaction.stop();
}
// `d`: how the box changed on screen since the last move ({ left, top, width, height }); `edges`: which edges move.
function applyResize(d: DeltaRect, edges: ResizeEdges, mods = readModifiers()) {
  if (!op || !("abs" in op)) return;
  const z = ed.view.z;
  const hasH = Boolean(edges.left || edges.right);
  const hasV = Boolean(edges.top || edges.bottom);
  if (hasH) {
    const anchorRight = op.rawX + op.rawW;
    op.rawW = Math.max(1, op.rawW + d.width / z);
    if (op.abs && edges.left) op.rawX = anchorRight - op.rawW;
    op.touchW = true;
  }
  if (hasV) {
    const anchorBottom = op.rawY + op.rawH;
    op.rawH = Math.max(1, op.rawH + d.height / z);
    if (op.abs && edges.top) op.rawY = anchorBottom - op.rawH;
    op.touchH = true;
  }
  op.moved = true;

  let rx = op.rawX, ry = op.rawY, rw = op.rawW, rh = op.rawH;
  if (mods.shift && op.aspect > 0) {
    const anchorRight = op.rawX + op.rawW;
    const anchorBottom = op.rawY + op.rawH;
    if (hasH && hasV) {
      if (rw >= rh * op.aspect) rh = Math.max(1, rw / op.aspect);
      else rw = Math.max(1, rh * op.aspect);
    } else if (hasH) {
      rh = Math.max(1, rw / op.aspect);
    } else if (hasV) {
      rw = Math.max(1, rh * op.aspect);
    }
    op.touchW = true;
    op.touchH = true;
    if (op.abs) {
      if (edges.left) rx = anchorRight - rw;
      if (edges.top) ry = anchorBottom - rh;
    }
  }

  const activeEdges: ResizeEdges = op.abs ? edges : { right: hasH, bottom: hasV };
  const ctx = op.measured?.context ?? EMPTY_CTX;
  const res = computeSnapGuides(
    { x: rx, y: ry, w: rw, h: rh },
    ctx,
    {
      zoom: z,
      smartGuides: ed.smartGuides,
      snapGrid: snapInput.checked,
      gridSize: GRID,
      bypass: mods.mod,
      edges: activeEdges,
      prevLock: op.lock,
    },
  );
  op.lock = res.lock;
  op.w = res.rect.w;
  op.h = res.rect.h;
  if (op.abs) {
    op.x = res.rect.x;
    op.y = res.rect.y;
  }
  let finalRect = res.rect;
  let finalLines = res.lines;
  if (mods.shift && op.aspect > 0 && res.rect.w > 0 && res.rect.h > 0) {
    const bottomEdge = res.rect.y + res.rect.h;
    const lockedH = Math.max(1, Math.round(op.w / op.aspect));
    if (lockedH !== op.h) {
      op.h = lockedH;
      if (op.abs && edges.top) op.y = bottomEdge - op.h;
      finalRect = { x: op.abs ? op.x : res.rect.x, y: op.abs ? op.y : res.rect.y, w: op.w, h: op.h };
      finalLines = finalLines.filter((l) => l.axis === "x");
    }
  }

  if (op.touchW) {
    if (!op.appliedFlexW) { applyFlexPreview(op.el, op.flexOverridesW); op.appliedFlexW = true; }
    op.el.style.width = `${op.w}px`;
  }
  if (op.touchH) {
    if (!op.appliedFlexH) { applyFlexPreview(op.el, op.flexOverridesH); op.appliedFlexH = true; }
    op.el.style.height = `${op.h}px`;
  }
  if (op.abs) Object.assign(op.el.style, { left: `${op.x}px`, top: `${op.y}px` });

  const distances = mods.alt && op.measured ? computeDistanceGuides(finalRect, ctx) : [];
  const hasGuides = finalLines.length > 0;
  ed.guides = op.measured && (hasGuides || distances.length) ? {
    originEl: op.measured.originEl,
    isWorld: op.measured.isWorld,
    lines: finalLines,
    gaps: [],
    distances,
    hud: hasGuides ? {
      x: (op.abs ? op.x : finalRect.x) + op.w / 2,
      y: op.measured.isWorld ? (op.abs ? op.y : finalRect.y) + op.h + 28 : (op.abs ? op.y : finalRect.y) - 10,
      text: `${op.w} × ${op.h}`,
    } : null,
  } : null;

  scheduleOverlay();
}
function resizeMove(e: InteractEvent) {
  applyResize(e.deltaRect, e.edges, readModifiers(e));
}

// The corner squares and edge pills on the selection box are resize grips (they sit half outside the layer, so its
// own edges can't catch them). Dragging one resizes along those edges, with the same preview and single save.
let gripAc: AbortController | null = null;
function handleDown(e: PointerEvent) {
  const grip = (e.currentTarget as HTMLElement);
  if (e.button !== 0 || !ed.sel || !beginResize(ed.sel, elOf(ed.sel))) return;
  e.preventDefault();
  e.stopPropagation(); // not a click on whatever is behind the handle
  gripAc?.abort();
  const ac = (gripAc = new AbortController());
  const cl = grip.classList;
  const edges: ResizeEdges = {
    left: cl.contains("w") || cl.contains("nw") || cl.contains("sw"),
    right: cl.contains("e") || cl.contains("ne") || cl.contains("se"),
    top: cl.contains("n") || cl.contains("nw") || cl.contains("ne"),
    bottom: cl.contains("s") || cl.contains("sw") || cl.contains("se"),
  };
  tryCapturePointer(grip, e.pointerId);
  let lx = e.clientX, ly = e.clientY;
  const finish = () => {
    if (gripAc === ac) gripAc = null;
    ac.abort();
    resizeEnd();
  };
  const move = (ev: PointerEvent) => {
    if (ev.buttons === 0) return finish();
    const dx = ev.clientX - lx, dy = ev.clientY - ly;
    lx = ev.clientX; ly = ev.clientY;
    applyResize({
      left: edges.left ? dx : 0, top: edges.top ? dy : 0,
      width: edges.right ? dx : edges.left ? -dx : 0, height: edges.bottom ? dy : edges.top ? -dy : 0,
    }, edges, readModifiers(ev));
  };
  grip.addEventListener("pointermove", move, { signal: ac.signal });
  grip.addEventListener("pointerup", finish, { signal: ac.signal });
  grip.addEventListener("pointercancel", finish, { signal: ac.signal });
}
function resizeEnd() {
  if (!op || !("abs" in op)) return;
  clearGuides();
  const o = op;
  op = null; ed.busy = false;
  if (!o.moved) { if (ed.pendingRender) render(); else updateOverlay(); return; }
  const styles: Record<string, unknown> = {};
  if (o.touchW) {
    styles.width = o.w;
    Object.assign(styles, o.flexOverridesW);
  }
  if (o.touchH) {
    styles.height = o.h;
    Object.assign(styles, o.flexOverridesH);
  }
  if (o.abs) Object.assign(styles, { left: o.x, top: o.y });
  if (!Object.keys(styles).length) { if (ed.pendingRender) render(); else updateOverlay(); return; }
  void patchStyles(o.id, styles).then((r) => notSaved(r, "Resize"));
}

// The drag or resize preview left the layer where the pointer put it. If the server didn't take the change,
// draw it again from the saved state so it doesn't look saved when it isn't.
function notSaved(result: unknown, what: string) {
  if (result) return;
  render();
  toast(lastApiError && lastApiError !== "offline" ? `${what} not saved: ${lastApiError}` : `${what} not saved, so the layer went back`, { ms: 4000 });
}

// A gesture cut short by alt-tab or a system dialog may never get its end event, which would leave the editor
// busy (renders deferred, keys blocked) until the next click. Cancel it: the layer goes back.
function cancelGesture() {
  gripAc?.abort();
  gripAc = null;
  if (!op) return;
  if ("kind" in op && op.kind === "flow") clearFlowPreview(op);
  else if ("id" in op) { clearDetachGhost(op.id, "detach" in op ? op.detach : null); op.el.style.opacity = ""; }
  op = null; ed.busy = false;
  clearGuides();
  setDropIndicator(null, null);
  render();
}

export function setupInteract() {
  const syncPointerMods = (e: PointerEvent) => {
    ed.shiftDown = e.shiftKey;
    ed.modDown = e.ctrlKey || e.metaKey;
    ed.altDown = e.altKey;
  };
  window.addEventListener("pointerdown", syncPointerMods, { capture: true });
  window.addEventListener("blur", cancelGesture);
  window.addEventListener("pointermove", syncPointerMods, { capture: true });
  for (const grip of (document.querySelectorAll("#sel-box i") as NodeListOf<HTMLElement>)) grip.addEventListener("pointerdown", handleDown);
  interact("#world .is-selected")
    .draggable({ listeners: { start: (e: InteractEvent) => dragStart(e, e.target.dataset.nodeId), move: dragMove, end: dragEnd } })
    .resizable({ edges: { left: true, right: true, top: true, bottom: true }, margin: 5,
      listeners: { start: resizeStart, move: resizeMove, end: resizeEnd } })
    // Several layers selected, or a tiny layer: no edge resize (the #sel-box handles resize), so dragging stays easy.
    .actionChecker((_pointer: unknown, _event: unknown, action: { name: string } | null) => {
      if (action?.name === "resize") {
        if (ed.multi.length) return { name: "drag" };
        const selEl = ed.sel ? elOf(ed.sel) : null;
        if (selEl) {
          const sz = layoutSize(selEl);
          if (sz.w < 20 || sz.h < 20) return { name: "drag" };
        }
      }
      return action;
    });
  interact("#labels .ab-label").draggable({ listeners: { start: (e: InteractEvent) => dragStart(e, e.target.dataset.id, true), move: dragMove, end: dragEnd } });
}
