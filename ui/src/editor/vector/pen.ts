// Sketch/Paper-style Pen tool (P): click for straight points, drag for symmetric Bezier handles,
// Shift for 45-deg constrain, Alt to break handle symmetry, click first point to close, Enter/Esc to commit.
import { ed } from "../state.ts";
import { stage } from "../core.ts";
import { dist, snapAngle45 } from "./bezier.ts";
import { fitSubpathsToBox, makeStraightPoint, serializePath } from "./path-codec.ts";
import {
  clearVectorOverlay,
  clientToParent,
  createVectorLayer,
  defaultShapeFill,
  defaultStrokeColor,
  findDrawParent,
  parentToStage,
  snapCanvasCoord,
  svgEl,
  tryCapturePointer,
  vectorOverlaySvg,
} from "./canvas-utils.ts";
import type { AnchorPoint, Vec2 } from "./types.ts";

type PenSession = {
  parentId: string;
  points: AnchorPoint[];
  cursor: Vec2 | null;
  dragging: boolean;
  hoverFirst: boolean;
  closingDrag: boolean;
  dragStartStage: Vec2;
};

let session: PenSession | null = null;

export function isPenActive(): boolean {
  return session !== null && session.points.length > 0;
}

function snapScreenAnchor(raw: Vec2, prev: AnchorPoint | undefined, shiftKey: boolean, modKey: boolean): Vec2 {
  const base = shiftKey && prev ? snapAngle45(prev, raw) : raw;
  return {
    x: snapCanvasCoord(base.x, modKey || shiftKey),
    y: snapCanvasCoord(base.y, modKey || shiftKey),
  };
}

function stageCubicD(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2): string {
  return `M ${p0.x} ${p0.y} C ${p1.x} ${p1.y} ${p2.x} ${p2.y} ${p3.x} ${p3.y}`;
}

/** Draws the active uncommitted Pen path, handles, anchors, and rubber-band preview on #vector-overlay. */
export function renderPenOverlay() {
  if (ed.tool !== "pen" || !session || !session.points.length) {
    if (!ed.vectorEdit) clearVectorOverlay();
    return;
  }
  const svg = vectorOverlaySvg();
  if (!svg) return;
  const s = session;
  const pts = s.points;
  const children: SVGElement[] = [];

  // Committed segments
  for (let i = 0; i < pts.length - 1; i++) {
    const a = pts[i];
    const b = pts[i + 1];
    const p0 = parentToStage(a, s.parentId);
    const p1 = parentToStage({ x: a.x + a.outDx, y: a.y + a.outDy }, s.parentId);
    const p2 = parentToStage({ x: b.x + b.inDx, y: b.y + b.inDy }, s.parentId);
    const p3 = parentToStage(b, s.parentId);
    children.push(svgEl("path", {
      d: stageCubicD(p0, p1, p2, p3),
      fill: "none",
      stroke: "#3b66f5",
      "stroke-width": 1.75,
      "stroke-linecap": "round",
      "stroke-linejoin": "round",
    }));
  }

  // Rubber-band preview from last placed anchor to current cursor (or back to first point when closing)
  const last = pts[pts.length - 1];
  const previewTarget = s.hoverFirst && pts.length >= 2 ? pts[0] : s.cursor;
  if (previewTarget && (!s.dragging || s.closingDrag)) {
    const startPt = s.closingDrag ? last : last;
    const endPt = s.closingDrag ? pts[0] : previewTarget;
    const p0 = parentToStage(startPt, s.parentId);
    const p1 = parentToStage({ x: startPt.x + startPt.outDx, y: startPt.y + startPt.outDy }, s.parentId);
    const p2 = s.closingDrag
      ? parentToStage({ x: pts[0].x + pts[0].inDx, y: pts[0].y + pts[0].inDy }, s.parentId)
      : parentToStage(endPt, s.parentId);
    const p3 = parentToStage(endPt, s.parentId);
    const d = Math.hypot(startPt.outDx, startPt.outDy) > 0.01 || s.closingDrag
      ? stageCubicD(p0, p1, p2, p3)
      : `M ${p0.x} ${p0.y} L ${p3.x} ${p3.y}`;
    children.push(svgEl("path", {
      d,
      fill: "none",
      stroke: s.hoverFirst ? "#254eda" : "#60a5fa",
      "stroke-width": 1.5,
      "stroke-dasharray": s.closingDrag ? "none" : "4 3",
    }));
  }

  // Control handles (show handles for last 2 points + first point when closing)
  const showHandleIdx = new Set<number>([pts.length - 1]);
  if (pts.length >= 2) showHandleIdx.add(pts.length - 2);
  if (s.closingDrag) showHandleIdx.add(0);

  for (const idx of showHandleIdx) {
    const pt = pts[idx];
    const sp = parentToStage(pt, s.parentId);
    const drawHandle = (dx: number, dy: number) => {
      if (Math.hypot(dx, dy) < 0.5) return;
      const hp = parentToStage({ x: pt.x + dx, y: pt.y + dy }, s.parentId);
      children.push(svgEl("line", {
        x1: sp.x, y1: sp.y, x2: hp.x, y2: hp.y,
        stroke: "#848a96", "stroke-width": 1,
      }));
      children.push(svgEl("circle", {
        cx: hp.x, cy: hp.y, r: 3.5,
        fill: "#ffffff", stroke: "#3b66f5", "stroke-width": 1.5,
      }));
    };
    drawHandle(pt.inDx, pt.inDy);
    drawHandle(pt.outDx, pt.outDy);
  }

  // Anchor points
  for (let i = 0; i < pts.length; i++) {
    const sp = parentToStage(pts[i], s.parentId);
    const isFirst = i === 0;
    const isLast = i === pts.length - 1;
    if (isFirst && s.hoverFirst && pts.length >= 2) {
      children.push(svgEl("circle", {
        cx: sp.x, cy: sp.y, r: 7,
        fill: "rgba(59, 102, 245, 0.16)", stroke: "#254eda", "stroke-width": 1.5,
      }));
    }
    const size = 6;
    children.push(svgEl("rect", {
      x: sp.x - size / 2,
      y: sp.y - size / 2,
      width: size,
      height: size,
      rx: pts[i].mode === "straight" ? 0.5 : 3,
      fill: isLast ? "#3b66f5" : "#ffffff",
      stroke: isLast ? "#ffffff" : "#3b66f5",
      "stroke-width": 1.5,
    }));
  }

  svg.replaceChildren(...children);
}

/** Commits the current pen session as an atomic <svg><path/></svg> layer. */
export async function commitPenSession(closed: boolean, renderCanvas: () => void): Promise<boolean> {
  const s = session;
  session = null;
  clearVectorOverlay();
  if (!s || s.points.length < 2) return false;

  const fitted = fitSubpathsToBox([{ closed, points: s.points }], 0);
  const d = serializePath(fitted.subpaths);
  if (!d) return false;

  const parentId = s.parentId;
  const stroke = defaultStrokeColor(parentId);
  const childAttrs: Record<string, string> = {
    d,
    fill: closed ? defaultShapeFill(parentId) : "none",
    stroke,
    "stroke-width": "2",
    "stroke-linecap": "round",
    "stroke-linejoin": "round",
  };

  const created = await createVectorLayer({
    parentId,
    svgName: "Vector",
    left: fitted.offsetX,
    top: fitted.offsetY,
    width: fitted.box.width,
    height: fitted.box.height,
    viewBox: fitted.viewBox,
    childTag: "path",
    childName: "Path",
    childAttrs,
  });
  if (!created) return false;
  if (ed.selEpoch === created.epoch) {
    ed.pendingSel = created.svgId;
    renderCanvas();
  }
  return true;
}

export function cancelPenSession() {
  session = null;
  clearVectorOverlay();
}

export async function finishPenSession(renderCanvas: () => void, switchToSelect = false) {
  if (session && session.points.length >= 2) {
    await commitPenSession(false, renderCanvas);
  } else {
    cancelPenSession();
  }
  return switchToSelect;
}

export function undoPenLastPoint(): boolean {
  if (!session || !session.points.length) return false;
  session.points.pop();
  if (!session.points.length) {
    cancelPenSession();
    return true;
  }
  renderPenOverlay();
  return true;
}

/** Handles double-click while Pen tool is active: trims accidental duplicate last click and commits open path. */
export async function handlePenDblClick(renderCanvas: () => void) {
  if (!session || session.points.length < 2) return;
  const n = session.points.length;
  if (n >= 3) {
    const a = session.points[n - 2];
    const b = session.points[n - 1];
    const hasHandles = Math.hypot(b.inDx, b.inDy) > 0.1 || Math.hypot(b.outDx, b.outDy) > 0.1;
    if (!hasHandles && dist(a, b) <= 3 / (ed.view.z || 1)) {
      session.points.pop();
    }
  }
  await commitPenSession(false, renderCanvas);
}

export function updatePenHover(e: PointerEvent) {
  if (ed.tool !== "pen" || !session || session.dragging) return;
  const raw = clientToParent(e.clientX, e.clientY, session.parentId);
  const closeThreshold = 10 / (ed.view.z || 1);
  const canClose = session.points.length >= 2 && dist(raw, session.points[0]) <= closeThreshold;
  session.hoverFirst = canClose;
  session.cursor = canClose
    ? { x: session.points[0].x, y: session.points[0].y }
    : snapScreenAnchor(raw, session.points[session.points.length - 1], e.shiftKey, e.ctrlKey || e.metaKey);
  renderPenOverlay();
}

export function handlePenPointerDown(e: PointerEvent, renderCanvas: () => void) {
  if (!ed.S) return;
  if (!session) {
    const parentId = findDrawParent(e.clientX, e.clientY);
    if (!parentId) return;
    session = {
      parentId,
      points: [],
      cursor: null,
      dragging: false,
      hoverFirst: false,
      closingDrag: false,
      dragStartStage: { x: e.clientX, y: e.clientY },
    };
  }
  const s = session;
  const raw = clientToParent(e.clientX, e.clientY, s.parentId);
  const closeThreshold = 10 / (ed.view.z || 1);
  const closing = s.points.length >= 2 && dist(raw, s.points[0]) <= closeThreshold;

  s.dragging = true;
  s.dragStartStage = { x: e.clientX, y: e.clientY };

  if (closing) {
    s.closingDrag = true;
    s.hoverFirst = true;
    s.cursor = { x: s.points[0].x, y: s.points[0].y };
  } else {
    s.closingDrag = false;
    const prev = s.points[s.points.length - 1];
    const snapped = snapScreenAnchor(raw, prev, e.shiftKey, e.ctrlKey || e.metaKey);
    s.points.push(makeStraightPoint(snapped.x, snapped.y));
    s.cursor = snapped;
  }
  renderPenOverlay();

  const ac = new AbortController();
  tryCapturePointer(stage, e.pointerId);
  const origP0In = { dx: s.points[0].inDx, dy: s.points[0].inDy };
  const origP0Out = { dx: s.points[0].outDx, dy: s.points[0].outDy };

  const move = (m: PointerEvent) => {
    if (!session || session !== s) return;
    if (m.buttons === 0) return cancel();
    const draggedEnough = Math.hypot(m.clientX - s.dragStartStage.x, m.clientY - s.dragStartStage.y) >= 3.5;
    if (!draggedEnough) return;
    const cur = clientToParent(m.clientX, m.clientY, s.parentId);
    const activePt = s.closingDrag ? s.points[0] : s.points[s.points.length - 1];
    const target = m.shiftKey ? snapAngle45(activePt, cur) : cur;
    const dx = target.x - activePt.x;
    const dy = target.y - activePt.y;
    const breakSym = m.altKey;

    if (s.closingDrag) {
      // Closing drag pulls outgoing handle forward along drag and incoming handle backward
      activePt.inDx = -dx;
      activePt.inDy = -dy;
      if (!breakSym) {
        activePt.outDx = dx;
        activePt.outDy = dy;
        activePt.mode = "mirrored";
      } else {
        activePt.outDx = origP0Out.dx;
        activePt.outDy = origP0Out.dy;
        activePt.mode = "independent";
      }
    } else {
      activePt.outDx = dx;
      activePt.outDy = dy;
      if (!breakSym) {
        activePt.inDx = -dx;
        activePt.inDy = -dy;
        activePt.mode = "mirrored";
      } else {
        activePt.mode = "independent";
      }
    }
    s.cursor = cur;
    renderPenOverlay();
  };

  const cleanup = () => {
    ac.abort();
    try {
      if (stage.hasPointerCapture(e.pointerId)) stage.releasePointerCapture(e.pointerId);
    } catch {}
  };

  const cancel = () => {
    cleanup();
    if (session === s) {
      s.dragging = false;
      if (s.closingDrag) {
        s.points[0].inDx = origP0In.dx;
        s.points[0].inDy = origP0In.dy;
        s.points[0].outDx = origP0Out.dx;
        s.points[0].outDy = origP0Out.dy;
        s.closingDrag = false;
      }
      renderPenOverlay();
    }
  };

  const up = () => {
    cleanup();
    if (session !== s) return;
    s.dragging = false;
    if (s.closingDrag) {
      s.closingDrag = false;
      void commitPenSession(true, renderCanvas);
      return;
    }
    renderPenOverlay();
  };

  stage.addEventListener("pointermove", move, { signal: ac.signal });
  stage.addEventListener("pointerup", up, { signal: ac.signal });
  stage.addEventListener("pointercancel", cancel, { signal: ac.signal });
  window.addEventListener("blur", cancel, { signal: ac.signal });
}

