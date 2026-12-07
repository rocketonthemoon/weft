// Interactive path editing mode: double-click to edit anchors & cubic Bezier handles, Cmd-drag segment bending,
// click-to-insert points, 1-4 point modes, Delete point, arrow nudge, half-pixel snap, & bounds normalization.
import { ed, type VectorPointRef } from "../state.ts";
import { api, elOf, nodeOf, num, snapInput, stage } from "../core.ts";
import { renderInspector } from "../inspector.ts";
import { markStale, render, updateOverlay } from "../render.ts";
import { batchEdit, finishEdit } from "../selection.ts";
import { buildBooleanRecalcOps } from "./boolean-ops.ts";
import { clearVectorOverlay } from "./canvas-utils.ts";
import { cancelPenSession, isPenActive } from "./pen.ts";
import {
  applyPointModeConstraint,
  bendSegmentHandles,
  dist,
  setPointMode,
  snapAngle45,
  snapHalfPixel,
} from "./bezier.ts";
import {
  cloneSubpaths,
  deletePoint,
  ellipseToSubpaths,
  findClosestSegment,
  fitSubpathsToBox,
  insertPointOnSegment,
  lineToSubpaths,
  parsePathD,
  polygonToSubpaths,
  rectToSubpaths,
  serializePath,
} from "./path-codec.ts";
import { clientToSvgPoint, parseSvgViewBox, renderVectorEditOverlay, svgPointToStage } from "./overlay.ts";
import type { PointMode, Vec2, VectorSubpath } from "./types.ts";

const PRIMITIVE_ATTR_KEYS = ["cx", "cy", "rx", "ry", "r", "x1", "y1", "x2", "y2", "x", "y", "width", "height", "points"] as const;
const EDITABLE_SVG_TAGS = new Set(["path", "ellipse", "line", "rect", "circle", "polygon", "polyline"]);

let commitInFlight = 0;

const round2 = (v: number) => Math.round(v * 100) / 100;

export function isVectorEditActive(): boolean {
  return ed.vectorEdit !== null;
}

export function isEditableVectorTag(tag: string | undefined): boolean {
  return Boolean(tag && EDITABLE_SVG_TAGS.has(tag));
}

export function findEditableVectorTarget(id: string | null | undefined): { svgId: string; shapeId: string } | null {
  const S = ed.S;
  if (!S || !id) return null;
  const start = S.nodes[id];
  if (!start) return null;

  // Walk up to find enclosing <svg>
  let cur: typeof start | undefined = start;
  let svgId: string | null = null;
  while (cur && cur.id !== S.rootId) {
    if (cur.tag === "svg") {
      svgId = cur.id;
      break;
    }
    cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
  }
  if (!svgId) return null;

  if (isEditableVectorTag(start.tag)) {
    return { svgId, shapeId: start.id };
  }

  // If <svg> or <g> was double-clicked, collect descendant editable shapes
  if (start.tag === "svg" || start.tag === "g") {
    const shapes: string[] = [];
    const walk = (nid: string) => {
      const node = S.nodes[nid];
      if (!node) return;
      if (node.attrs?.["data-bool-role"] === "source") return;
      if (isEditableVectorTag(node.tag)) shapes.push(nid);
      for (const cid of node.children || []) walk(cid);
    };
    walk(id);
    if (shapes.length >= 1) return { svgId, shapeId: shapes[0] };
  }
  return null;
}

function parseNodeToSubpaths(n: ReturnType<typeof nodeOf>): VectorSubpath[] | null {
  if (!n) return null;
  const a = n.attrs || {};
  switch (n.tag) {
    case "path":
      return parsePathD(a.d || "");
    case "ellipse":
      return ellipseToSubpaths(num(a.cx, 50), num(a.cy, 50), Math.max(0.5, num(a.rx, 50)), Math.max(0.5, num(a.ry, 50)));
    case "circle": {
      const r = Math.max(0.5, num(a.r, 50));
      return ellipseToSubpaths(num(a.cx, r), num(a.cy, r), r, r);
    }
    case "line":
      return lineToSubpaths(num(a.x1, 0), num(a.y1, 0), num(a.x2, 100), num(a.y2, 0));
    case "rect":
      return rectToSubpaths(num(a.x, 0), num(a.y, 0), Math.max(1, num(a.width, 100)), Math.max(1, num(a.height, 100)), num(a.rx, 0), num(a.ry, 0));
    case "polygon":
    case "polyline":
      return polygonToSubpaths(a.points || "", n.tag === "polygon");
    default:
      return null;
  }
}

function previewSubpathsInDom() {
  const ve = ed.vectorEdit;
  if (!ve) return;
  const svgDom = elOf(ve.svgId) as SVGSVGElement | null;
  const shapeDom = elOf(ve.shapeId);
  if (svgDom) svgDom.style.overflow = "visible";
  if (shapeDom) {
    if (ve.originalTag === "path") {
      shapeDom.setAttribute("d", serializePath(ve.subpaths));
    } else {
      shapeDom.style.visibility = "hidden";
    }
    markStale(shapeDom);
  }
  renderVectorEditOverlay();
}

export function enterVectorEdit(targetId: string): boolean {
  const target = findEditableVectorTarget(targetId);
  if (!target) return false;
  const shapeNode = nodeOf(target.shapeId);
  const subpaths = parseNodeToSubpaths(shapeNode);
  if (!shapeNode || !subpaths || !subpaths.length) return false;

  if (ed.editingId) finishEdit(true);
  if (isPenActive()) cancelPenSession();

  ed.selEpoch += 1;
  ed.multi = [];
  ed.sel = target.svgId;
  ed.hoverId = null;
  ed.vectorEdit = {
    svgId: target.svgId,
    shapeId: target.shapeId,
    originalTag: shapeNode.tag,
    subpaths: cloneSubpaths(subpaths),
    selectedPoints: [],
    hoveredSegment: null,
    activeSubpath: 0,
    hoveringFirstAnchor: false,
    pendingHandleOut: null,
    dragKind: null,
  };
  const svgDom = elOf(target.svgId) as SVGSVGElement | null;
  if (svgDom) svgDom.style.overflow = "visible";
  updateOverlay();
  renderInspector(true);
  return true;
}

export function cancelVectorEdit() {
  const ve = ed.vectorEdit;
  if (!ve) return;
  const shapeDom = elOf(ve.shapeId);
  if (shapeDom) {
    shapeDom.style.visibility = "";
    markStale(shapeDom);
  }
  ed.vectorEdit = null;
  clearVectorOverlay();
  render();
  renderInspector(true);
}

export async function finishVectorEdit() {
  const ve = ed.vectorEdit;
  if (!ve) return;
  const shapeDom = elOf(ve.shapeId);
  if (shapeDom) {
    shapeDom.style.visibility = "";
    markStale(shapeDom);
  }
  ed.vectorEdit = null;
  clearVectorOverlay();
  updateOverlay();
  render();
  renderInspector(true);
}

async function commitVectorEdit(normalizeBounds = true) {
  const ve = ed.vectorEdit;
  if (!ve) return;
  const S = ed.S;
  const svgNode = S?.nodes[ve.svgId];
  const shapeNode = S?.nodes[ve.shapeId];
  if (!S || !svgNode || !shapeNode) return;

  // Live Boolean source edit: recalculate sibling data-bool-role="result" in the same atomic batch
  const boolParent = shapeNode.attrs?.["data-bool-role"] === "source" && shapeNode.parentId
    ? S.nodes[shapeNode.parentId]
    : undefined;
  if (boolParent?.attrs?.["data-bool"]) {
    const plan = buildBooleanRecalcOps(ve.svgId, boolParent.id, ve.shapeId, ve.subpaths, normalizeBounds);
    if (plan) {
      ve.subpaths = plan.nextEditedSubpaths;
      const nextD = serializePath(ve.subpaths);
      const shapeDom = elOf(ve.shapeId);
      if (shapeDom && shapeNode.tag === "path") {
        shapeDom.setAttribute("d", nextD);
        markStale(shapeDom);
      }
      if (ve.originalTag !== "path") ve.originalTag = "path";
      renderVectorEditOverlay();
      commitInFlight++;
      try {
        await batchEdit(plan.ops);
      } finally {
        commitInFlight--;
        if (shapeDom) {
          shapeDom.style.visibility = "";
          markStale(shapeDom);
        }
      }
      return;
    }
  }

  const canNormalize = normalizeBounds
    && svgNode.styles?.position === "absolute"
    && (svgNode.children?.length === 1)
    && svgNode.children[0] === ve.shapeId;

  const ops: Record<string, unknown>[] = [];
  let nextSubpaths = cloneSubpaths(ve.subpaths);

  if (canNormalize) {
    const vb = parseSvgViewBox(ve.svgId);
    const fitted = fitSubpathsToBox(nextSubpaths, 0);
    nextSubpaths = fitted.subpaths;
    const curW = num(svgNode.styles.width, vb.w);
    const curH = num(svgNode.styles.height, vb.h);
    const scaleX = vb.w > 0 ? curW / vb.w : 1;
    const scaleY = vb.h > 0 ? curH / vb.h : 1;
    const nextLeft = round2(num(svgNode.styles.left, 0) + (fitted.offsetX - vb.x) * scaleX);
    const nextTop = round2(num(svgNode.styles.top, 0) + (fitted.offsetY - vb.y) * scaleY);
    const nextW = Math.max(1, round2(fitted.box.width * scaleX));
    const nextH = Math.max(1, round2(fitted.box.height * scaleY));
    const nextViewBox = fitted.viewBox;

    const svgDom = elOf(ve.svgId) as SVGSVGElement | null;
    if (svgDom) {
      svgDom.setAttribute("viewBox", nextViewBox);
      svgDom.style.left = `${nextLeft}px`;
      svgDom.style.top = `${nextTop}px`;
      svgDom.style.width = `${nextW}px`;
      svgDom.style.height = `${nextH}px`;
      markStale(svgDom);
    }

    ops.push({
      op: "update",
      id: ve.svgId,
      patch: {
        attrs: { viewBox: nextViewBox },
        styles: { left: nextLeft, top: nextTop, width: nextW, height: nextH },
      },
    });
  }

  ve.subpaths = nextSubpaths;
  const nextD = serializePath(nextSubpaths);
  const attrPatch: Record<string, string | null> = { d: nextD };
  if (shapeNode.tag !== "path") {
    for (const k of PRIMITIVE_ATTR_KEYS) {
      if (shapeNode.attrs && k in shapeNode.attrs) attrPatch[k] = null;
    }
  }
  const shapePatch: Record<string, unknown> = { attrs: attrPatch };
  if (shapeNode.tag !== "path") shapePatch.tag = "path";

  ops.push({ op: "update", id: ve.shapeId, patch: shapePatch });

  const shapeDom = elOf(ve.shapeId);
  if (shapeDom && shapeNode.tag === "path") {
    shapeDom.setAttribute("d", nextD);
    markStale(shapeDom);
  }
  if (ve.originalTag !== "path") ve.originalTag = "path";
  renderVectorEditOverlay();

  commitInFlight++;
  try {
    if (ops.length === 1) {
      await api("PATCH", `/api/nodes/${encodeURIComponent(ve.shapeId)}`, shapePatch);
    } else {
      await batchEdit(ops);
    }
  } finally {
    commitInFlight--;
    if (shapeDom) {
      shapeDom.style.visibility = "";
      markStale(shapeDom);
    }
  }
}

export function syncVectorEditFromDoc() {
  const ve = ed.vectorEdit;
  if (!ve) return;
  const S = ed.S;
  if (!S || !S.nodes[ve.svgId] || !S.nodes[ve.shapeId]) {
    ed.vectorEdit = null;
    clearVectorOverlay();
    return;
  }
  if (ve.dragKind || commitInFlight > 0) {
    renderVectorEditOverlay();
    return;
  }
  const parsed = parseNodeToSubpaths(S.nodes[ve.shapeId]);
  if (!parsed) {
    ed.vectorEdit = null;
    clearVectorOverlay();
    return;
  }
  if (serializePath(parsed) !== serializePath(ve.subpaths)) {
    ve.subpaths = parsed;
    ve.originalTag = S.nodes[ve.shapeId].tag;
    ve.selectedPoints = ve.selectedPoints.filter((r) => Boolean(ve.subpaths[r.subpathIdx]?.points[r.pointIdx]));
  }
  renderVectorEditOverlay();
}

type HitResult =
  | { kind: "handleIn"; subpathIdx: number; pointIdx: number }
  | { kind: "handleOut"; subpathIdx: number; pointIdx: number }
  | { kind: "anchor"; subpathIdx: number; pointIdx: number }
  | { kind: "segment"; subpathIdx: number; segmentIdx: number; t: number; x: number; y: number }
  | null;

function isPointSelected(refs: VectorPointRef[], si: number, pi: number): boolean {
  return refs.some((r) => r.subpathIdx === si && r.pointIdx === pi);
}

function hitTestVector(clientX: number, clientY: number): HitResult {
  const ve = ed.vectorEdit;
  if (!ve) return null;
  const sr = stage.getBoundingClientRect();
  const stagePt: Vec2 = { x: clientX - sr.left, y: clientY - sr.top };
  const svgPt = clientToSvgPoint(clientX, clientY, ve.svgId, ve.shapeId);

  const HANDLE_R = 9;
  const ANCHOR_R = 10;
  const selSet = new Set(ve.selectedPoints.map((p) => `${p.subpathIdx}:${p.pointIdx}`));
  const showAllHandles = selSet.size === 0;

  // 1. Check handle knobs first
  let bestHandle: { kind: "handleIn" | "handleOut"; si: number; pi: number; d: number } | null = null;
  ve.subpaths.forEach((sp, si) => {
    sp.points.forEach((pt, pi) => {
      const visible = showAllHandles || selSet.has(`${si}:${pi}`);
      if (!visible) return;
      if (Math.hypot(pt.inDx, pt.inDy) > 0.25) {
        const hs = svgPointToStage({ x: pt.x + pt.inDx, y: pt.y + pt.inDy }, ve.svgId, ve.shapeId, undefined, sr);
        const d = dist(hs, stagePt);
        if (d <= HANDLE_R && (!bestHandle || d < bestHandle.d)) {
          bestHandle = { kind: "handleIn", si, pi, d };
        }
      }
      if (Math.hypot(pt.outDx, pt.outDy) > 0.25) {
        const hs = svgPointToStage({ x: pt.x + pt.outDx, y: pt.y + pt.outDy }, ve.svgId, ve.shapeId, undefined, sr);
        const d = dist(hs, stagePt);
        if (d <= HANDLE_R && (!bestHandle || d < bestHandle.d)) {
          bestHandle = { kind: "handleOut", si, pi, d };
        }
      }
    });
  });
  if (bestHandle !== null) {
    const h = bestHandle as { kind: "handleIn" | "handleOut"; si: number; pi: number };
    return { kind: h.kind, subpathIdx: h.si, pointIdx: h.pi };
  }

  // 2. Check anchors
  let bestAnchor: { si: number; pi: number; d: number } | null = null;
  ve.subpaths.forEach((sp, si) => {
    sp.points.forEach((pt, pi) => {
      const as = svgPointToStage({ x: pt.x, y: pt.y }, ve.svgId, ve.shapeId, undefined, sr);
      const d = dist(as, stagePt);
      if (d <= ANCHOR_R && (!bestAnchor || d < bestAnchor.d)) {
        bestAnchor = { si, pi, d };
      }
    });
  });
  if (bestAnchor !== null) {
    const a = bestAnchor as { si: number; pi: number };
    return { kind: "anchor", subpathIdx: a.si, pointIdx: a.pi };
  }

  // 3. Check curve segments using stage-scaled distance threshold
  const p0s = svgPointToStage({ x: 0, y: 0 }, ve.svgId, ve.shapeId, undefined, sr);
  const p1s = svgPointToStage({ x: 1, y: 0 }, ve.svgId, ve.shapeId, undefined, sr);
  const svgToStageScale = Math.max(0.05, dist(p0s, p1s));
  const segHit = findClosestSegment(ve.subpaths, svgPt, 8 / svgToStageScale);
  if (segHit) {
    return {
      kind: "segment",
      subpathIdx: segHit.subpathIdx,
      segmentIdx: segHit.segmentIdx,
      t: segHit.t,
      x: segHit.x,
      y: segHit.y,
    };
  }
  return null;
}

export function updateVectorEditHover(e: PointerEvent) {
  const ve = ed.vectorEdit;
  if (!ve || ve.dragKind) return;
  const hit = hitTestVector(e.clientX, e.clientY);
  const nextSeg = hit && hit.kind === "segment"
    ? { subpathIdx: hit.subpathIdx, segmentIdx: hit.segmentIdx, t: hit.t, x: hit.x, y: hit.y, dist: 0 }
    : null;
  const changed = Boolean(ve.hoveredSegment) !== Boolean(nextSeg)
    || (ve.hoveredSegment && nextSeg && (
      ve.hoveredSegment.subpathIdx !== nextSeg.subpathIdx
      || ve.hoveredSegment.segmentIdx !== nextSeg.segmentIdx
      || Math.hypot(ve.hoveredSegment.x - nextSeg.x, ve.hoveredSegment.y - nextSeg.y) > 0.5
    ));
  if (changed) {
    ve.hoveredSegment = nextSeg;
    renderVectorEditOverlay();
  }
}

export function handleVectorEditDblClick(e: MouseEvent): boolean {
  const ve = ed.vectorEdit;
  if (!ve) return false;
  const hit = hitTestVector(e.clientX, e.clientY);
  if (!hit || hit.kind !== "anchor") return false;
  const sp = ve.subpaths[hit.subpathIdx];
  const pt = sp?.points[hit.pointIdx];
  if (!sp || !pt) return false;

  const prev = hit.pointIdx > 0 ? sp.points[hit.pointIdx - 1] : (sp.closed ? sp.points[sp.points.length - 1] : null);
  const next = hit.pointIdx < sp.points.length - 1 ? sp.points[hit.pointIdx + 1] : (sp.closed ? sp.points[0] : null);
  const targetMode: PointMode = pt.mode === "straight" ? "mirrored" : "straight";
  sp.points[hit.pointIdx] = setPointMode(pt, targetMode, prev, next);
  ve.selectedPoints = [{ subpathIdx: hit.subpathIdx, pointIdx: hit.pointIdx }];
  previewSubpathsInDom();
  renderInspector(true);
  void commitVectorEdit(true);
  return true;
}

export function handleVectorEditPointerDown(e: PointerEvent): boolean {
  const ve = ed.vectorEdit;
  if (!ve) return false;
  const hit = hitTestVector(e.clientX, e.clientY);
  if (!hit) {
    void finishVectorEdit();
    return true;
  }

  ve.hoveredSegment = null;
  const startSvg = clientToSvgPoint(e.clientX, e.clientY, ve.svgId, ve.shapeId);
  const halfSnap = snapInput.checked;

  // Handle drag
  if (hit.kind === "handleIn" || hit.kind === "handleOut") {
    const side = hit.kind === "handleIn" ? "in" : "out";
    ve.selectedPoints = [{ subpathIdx: hit.subpathIdx, pointIdx: hit.pointIdx }];
    ve.dragKind = hit.kind;
    renderVectorEditOverlay();
    renderInspector(true);

    let moved = false;
    stage.setPointerCapture(e.pointerId);
    const move = (m: PointerEvent) => {
      moved = true;
      const curSvg = clientToSvgPoint(m.clientX, m.clientY, ve.svgId, ve.shapeId);
      const pt = ve.subpaths[hit.subpathIdx]?.points[hit.pointIdx];
      if (!pt) return;
      let target = curSvg;
      if (m.shiftKey) target = snapAngle45({ x: pt.x, y: pt.y }, target);
      const dx = snapHalfPixel(target.x - pt.x, halfSnap && !(m.ctrlKey || m.metaKey));
      const dy = snapHalfPixel(target.y - pt.y, halfSnap && !(m.ctrlKey || m.metaKey));
      ve.subpaths[hit.subpathIdx].points[hit.pointIdx] = applyPointModeConstraint(
        pt,
        side,
        dx,
        dy,
        m.altKey || m.metaKey,
      );
      previewSubpathsInDom();
    };
    const up = () => {
      stage.removeEventListener("pointermove", move);
      stage.removeEventListener("pointerup", up);
      stage.removeEventListener("pointercancel", up);
      ve.dragKind = null;
      if (moved) void commitVectorEdit(true);
      else renderVectorEditOverlay();
    };
    stage.addEventListener("pointermove", move);
    stage.addEventListener("pointerup", up);
    stage.addEventListener("pointercancel", up);
    return true;
  }

  // Anchor click/drag
  if (hit.kind === "anchor") {
    const already = isPointSelected(ve.selectedPoints, hit.subpathIdx, hit.pointIdx);
    if (e.shiftKey) {
      if (already) {
        ve.selectedPoints = ve.selectedPoints.filter((r) => !(r.subpathIdx === hit.subpathIdx && r.pointIdx === hit.pointIdx));
      } else {
        ve.selectedPoints = [...ve.selectedPoints, { subpathIdx: hit.subpathIdx, pointIdx: hit.pointIdx }];
      }
    } else if (!already) {
      ve.selectedPoints = [{ subpathIdx: hit.subpathIdx, pointIdx: hit.pointIdx }];
    }
    ve.activeSubpath = hit.subpathIdx;
    renderVectorEditOverlay();
    renderInspector(true);

    const activeRefs = ve.selectedPoints.length
      ? ve.selectedPoints
      : [{ subpathIdx: hit.subpathIdx, pointIdx: hit.pointIdx }];
    const baseCoords = activeRefs.map((r) => {
      const p = ve.subpaths[r.subpathIdx].points[r.pointIdx];
      return { r, x: p.x, y: p.y };
    });

    let moved = false;
    ve.dragKind = "anchor";
    stage.setPointerCapture(e.pointerId);
    const move = (m: PointerEvent) => {
      const curSvg = clientToSvgPoint(m.clientX, m.clientY, ve.svgId, ve.shapeId);
      let dx = curSvg.x - startSvg.x;
      let dy = curSvg.y - startSvg.y;
      if (!moved && Math.hypot(m.clientX - e.clientX, m.clientY - e.clientY) < 2) return;
      moved = true;
      if (m.shiftKey) {
        if (Math.abs(dx) >= Math.abs(dy)) dy = 0;
        else dx = 0;
      }
      const bypass = m.ctrlKey || m.metaKey;
      for (const item of baseCoords) {
        const pt = ve.subpaths[item.r.subpathIdx]?.points[item.r.pointIdx];
        if (!pt) continue;
        pt.x = snapHalfPixel(item.x + dx, halfSnap && !bypass);
        pt.y = snapHalfPixel(item.y + dy, halfSnap && !bypass);
      }
      previewSubpathsInDom();
    };
    const up = () => {
      stage.removeEventListener("pointermove", move);
      stage.removeEventListener("pointerup", up);
      stage.removeEventListener("pointercancel", up);
      ve.dragKind = null;
      if (moved) void commitVectorEdit(true);
      else renderVectorEditOverlay();
    };
    stage.addEventListener("pointermove", move);
    stage.addEventListener("pointerup", up);
    stage.addEventListener("pointercancel", up);
    return true;
  }

  // Segment hit: Cmd/Ctrl + drag bends segment directly; plain click inserts anchor on curve
  if (hit.kind === "segment") {
    const sp = ve.subpaths[hit.subpathIdx];
    const iA = hit.segmentIdx % sp.points.length;
    const iB = (hit.segmentIdx + 1) % sp.points.length;
    const baseA = { ...sp.points[iA] };
    const baseB = { ...sp.points[iB] };
    const isBend = e.metaKey || e.ctrlKey;

    if (isBend) {
      ve.dragKind = "bend";
      ve.selectedPoints = [
        { subpathIdx: hit.subpathIdx, pointIdx: iA },
        { subpathIdx: hit.subpathIdx, pointIdx: iB },
      ];
      renderVectorEditOverlay();
      renderInspector(true);
      let moved = false;
      stage.setPointerCapture(e.pointerId);
      const move = (m: PointerEvent) => {
        const curSvg = clientToSvgPoint(m.clientX, m.clientY, ve.svgId, ve.shapeId);
        const dx = curSvg.x - startSvg.x;
        const dy = curSvg.y - startSvg.y;
        if (!moved && Math.hypot(m.clientX - e.clientX, m.clientY - e.clientY) < 2) return;
        moved = true;
        const bent = bendSegmentHandles(baseA, baseB, hit.t, dx, dy);
        sp.points[iA] = {
          ...baseA,
          outDx: bent.outDx,
          outDy: bent.outDy,
          mode: baseA.mode === "straight" ? "independent" : baseA.mode,
        };
        sp.points[iB] = {
          ...baseB,
          inDx: bent.inDx,
          inDy: bent.inDy,
          mode: baseB.mode === "straight" ? "independent" : baseB.mode,
        };
        previewSubpathsInDom();
      };
      const up = () => {
        stage.removeEventListener("pointermove", move);
        stage.removeEventListener("pointerup", up);
        stage.removeEventListener("pointercancel", up);
        ve.dragKind = null;
        if (moved) void commitVectorEdit(true);
        else renderVectorEditOverlay();
      };
      stage.addEventListener("pointermove", move);
      stage.addEventListener("pointerup", up);
      stage.addEventListener("pointercancel", up);
      return true;
    }

    // Plain click on segment -> insert point (Shift snaps t = 0.5)
    const tInsert = e.shiftKey ? 0.5 : hit.t;
    const res = insertPointOnSegment(ve.subpaths, hit.subpathIdx, hit.segmentIdx, tInsert);
    ve.subpaths = res.subpaths;
    ve.selectedPoints = [{ subpathIdx: hit.subpathIdx, pointIdx: res.pointIdx }];
    previewSubpathsInDom();
    renderInspector(true);
    void commitVectorEdit(true);
    return true;
  }

  return false;
}

export function setSelectedVectorPointMode(mode: PointMode): boolean {
  const ve = ed.vectorEdit;
  if (!ve || !ve.selectedPoints.length) return false;
  for (const ref of ve.selectedPoints) {
    const sp = ve.subpaths[ref.subpathIdx];
    const pt = sp?.points[ref.pointIdx];
    if (!sp || !pt) continue;
    const prev = ref.pointIdx > 0 ? sp.points[ref.pointIdx - 1] : (sp.closed ? sp.points[sp.points.length - 1] : null);
    const next = ref.pointIdx < sp.points.length - 1 ? sp.points[ref.pointIdx + 1] : (sp.closed ? sp.points[0] : null);
    sp.points[ref.pointIdx] = setPointMode(pt, mode, prev, next);
  }
  previewSubpathsInDom();
  renderInspector(true);
  void commitVectorEdit(true);
  return true;
}

export function deleteSelectedVectorPoints(): boolean {
  const ve = ed.vectorEdit;
  if (!ve || !ve.selectedPoints.length) return false;
  // Delete in reverse point order so indices don't shift under subsequent deletions
  const sorted = [...ve.selectedPoints].sort((a, b) => (b.subpathIdx - a.subpathIdx) || (b.pointIdx - a.pointIdx));
  let cur = ve.subpaths;
  for (const ref of sorted) {
    const sp = cur[ref.subpathIdx];
    if (!sp) continue;
    // Preserve at least 2 points when only 1 subpath remains
    if (cur.length === 1 && sp.points.length <= 2) continue;
    cur = deletePoint(cur, ref.subpathIdx, ref.pointIdx);
  }
  ve.subpaths = cur;
  ve.selectedPoints = [];
  previewSubpathsInDom();
  renderInspector(true);
  void commitVectorEdit(true);
  return true;
}

export function handleVectorEditKeyDown(e: KeyboardEvent): boolean {
  const ve = ed.vectorEdit;
  if (!ve) return false;
  const k = e.key.toLowerCase();
  const mod = e.ctrlKey || e.metaKey;
  if (mod) return false;

  if (k === "enter" || k === "escape") {
    e.preventDefault();
    void finishVectorEdit();
    return true;
  }

  const modes: Record<string, PointMode> = { "1": "straight", "2": "mirrored", "3": "independent", "4": "asymmetric" };
  if (modes[k] && ve.selectedPoints.length) {
    e.preventDefault();
    setSelectedVectorPointMode(modes[k]);
    return true;
  }

  if ((k === "delete" || k === "backspace") && ve.selectedPoints.length) {
    e.preventDefault();
    deleteSelectedVectorPoints();
    return true;
  }

  const arrows: Record<string, [number, number]> = {
    arrowleft: [-1, 0],
    arrowright: [1, 0],
    arrowup: [0, -1],
    arrowdown: [0, 1],
  };
  if (arrows[k] && ve.selectedPoints.length) {
    e.preventDefault();
    const step = e.shiftKey ? 10 : 1;
    const dx = arrows[k][0] * step;
    const dy = arrows[k][1] * step;
    for (const ref of ve.selectedPoints) {
      const pt = ve.subpaths[ref.subpathIdx]?.points[ref.pointIdx];
      if (!pt) continue;
      pt.x = round2(pt.x + dx);
      pt.y = round2(pt.y + dy);
    }
    previewSubpathsInDom();
    void commitVectorEdit(true);
    return true;
  }

  return false;
}
