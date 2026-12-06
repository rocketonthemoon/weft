// Canvas integration for non-destructive Boolean groups (Union, Subtract, Intersect, Difference),
// live Boolean recalculation during source editing, Flatten Path, and Split Subpaths.
import { ed } from "../state.ts";
import { elOf, nodeOf, num, selectedIds, SVG_TAGS, TEXT_TAGS, toast, topmostSelected, VOID_TAGS, world } from "../core.ts";
import { batchEdit, select, selectMany } from "../selection.ts";
import { booleanOpMany, type BoolOp } from "./boolean.ts";
import { defaultShapeFill, defaultStrokeColor } from "./canvas-utils.ts";
import { parseSvgViewBox } from "./overlay.ts";
import {
  cloneSubpaths,
  ellipseToSubpaths,
  fitSubpathsToBox,
  getPathBounds,
  lineToSubpaths,
  parsePathD,
  polygonToSubpaths,
  rectToSubpaths,
  serializePath,
  splitSubpaths,
} from "./path-codec.ts";
import type { AnchorPoint, VectorSubpath } from "./types.ts";

type Layer = NonNullable<ReturnType<typeof nodeOf>>;

const PRIMITIVE_ATTR_KEYS = ["cx", "cy", "rx", "ry", "r", "x1", "y1", "x2", "y2", "x", "y", "width", "height", "points"] as const;
const PAINT_ATTR_KEYS = [
  "fill",
  "fill-opacity",
  "stroke",
  "stroke-width",
  "stroke-linecap",
  "stroke-linejoin",
  "stroke-dasharray",
  "stroke-dashoffset",
  "vector-effect",
] as const;

const OP_LABELS: Record<BoolOp, string> = {
  union: "Union",
  subtract: "Subtract",
  intersect: "Intersect",
  difference: "Difference",
};

const round2 = (v: number) => Math.round(v * 100) / 100;

export function parseLayerToSubpaths(n: Layer | undefined): VectorSubpath[] | null {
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

function shiftSubpaths(subpaths: VectorSubpath[], dx: number, dy: number): VectorSubpath[] {
  return subpaths.map((sp) => ({
    closed: sp.closed,
    points: sp.points.map((pt) => ({
      ...pt,
      x: round2(pt.x + dx),
      y: round2(pt.y + dy),
    })),
  }));
}

function mapSubpathsRect(
  subpaths: VectorSubpath[],
  srcBox: { x: number; y: number; w: number; h: number },
  dstBox: { x: number; y: number; w: number; h: number },
): VectorSubpath[] {
  const sx = srcBox.w > 0 ? dstBox.w / srcBox.w : 1;
  const sy = srcBox.h > 0 ? dstBox.h / srcBox.h : 1;
  return subpaths.map((sp) => ({
    closed: sp.closed,
    points: sp.points.map((pt): AnchorPoint => ({
      ...pt,
      x: round2(dstBox.x + (pt.x - srcBox.x) * sx),
      y: round2(dstBox.y + (pt.y - srcBox.y) * sy),
      inDx: round2(pt.inDx * sx),
      inDy: round2(pt.inDy * sy),
      outDx: round2(pt.outDx * sx),
      outDy: round2(pt.outDy * sy),
    })),
  }));
}

function boxInParent(id: string, targetParentId: string): { x: number; y: number; w: number; h: number } | null {
  const S = ed.S;
  const n = nodeOf(id);
  if (!S || !n) return null;
  const el = elOf(id);
  const parentEl = targetParentId === S.rootId ? world : elOf(targetParentId);
  if (el && parentEl) {
    const z = ed.view.z || 1;
    const er = el.getBoundingClientRect();
    const pr = parentEl.getBoundingClientRect();
    if (er.width > 0 && er.height > 0) {
      return {
        x: (er.left - pr.left) / z,
        y: (er.top - pr.top) / z,
        w: er.width / z,
        h: er.height / z,
      };
    }
  }
  if (n.parentId === targetParentId) {
    return {
      x: num(n.styles?.left, 0),
      y: num(n.styles?.top, 0),
      w: Math.max(1, num(n.styles?.width, 100)),
      h: Math.max(1, num(n.styles?.height, 100)),
    };
  }
  return null;
}

function enclosingSvgId(id: string): string | null {
  const S = ed.S;
  if (!S) return null;
  let cur: Layer | undefined = S.nodes[id];
  while (cur && cur.id !== S.rootId) {
    if (cur.tag === "svg") return cur.id;
    cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
  }
  return null;
}

function pickPaintAttrs(shape: Layer | undefined, htmlNode?: Layer): Record<string, string> {
  const out: Record<string, string> = {};
  if (shape?.attrs) {
    for (const k of PAINT_ATTR_KEYS) {
      if (shape.attrs[k] !== undefined && shape.attrs[k] !== "") out[k] = shape.attrs[k];
    }
  }
  if (htmlNode && !Object.keys(out).length) {
    const bg = htmlNode.styles?.backgroundColor;
    const border = htmlNode.styles?.borderColor;
    const bw = num(htmlNode.styles?.borderWidth, 0);
    if (bg) out.fill = String(bg);
    if (border && bw > 0) {
      out.stroke = String(border);
      out["stroke-width"] = String(bw);
    }
  }
  return out;
}

type ExtractedSource = {
  id: string;
  name: string;
  subpaths: VectorSubpath[];
  paint: Record<string, string>;
};

function collectVisibleVectorShapes(nodeId: string, out: Layer[]) {
  const n = nodeOf(nodeId);
  if (!n) return;
  if (n.attrs?.["data-bool-role"] === "source") return;
  if (n.attrs?.["data-bool"]) {
    for (const cid of n.children || []) {
      const c = nodeOf(cid);
      if (c && c.attrs?.["data-bool-role"] === "result") out.push(c);
    }
    return;
  }
  if (parseLayerToSubpaths(n)) {
    out.push(n);
    return;
  }
  for (const cid of n.children || []) collectVisibleVectorShapes(cid, out);
}

function extractNodeInParentCoords(id: string, targetParentId: string): ExtractedSource | null {
  const n = nodeOf(id);
  if (!n) return null;

  if (n.tag === "svg") {
    const box = boxInParent(id, targetParentId);
    if (!box) return null;
    const vb = parseSvgViewBox(id);
    const shapes: Layer[] = [];
    collectVisibleVectorShapes(id, shapes);
    if (!shapes.length) return null;
    const allSubs: VectorSubpath[] = [];
    for (const sh of shapes) {
      const local = parseLayerToSubpaths(sh);
      if (local?.length) allSubs.push(...mapSubpathsRect(local, vb, box));
    }
    if (!allSubs.length) return null;
    return {
      id,
      name: n.name,
      subpaths: allSubs,
      paint: pickPaintAttrs(shapes[0]),
    };
  }

  const svgId = enclosingSvgId(id);
  if (svgId) {
    const box = boxInParent(svgId, targetParentId);
    if (!box) return null;
    const vb = parseSvgViewBox(svgId);
    const shapes: Layer[] = [];
    collectVisibleVectorShapes(id, shapes);
    if (!shapes.length) return null;
    const allSubs: VectorSubpath[] = [];
    for (const sh of shapes) {
      const local = parseLayerToSubpaths(sh);
      if (local?.length) allSubs.push(...mapSubpathsRect(local, vb, box));
    }
    if (!allSubs.length) return null;
    return {
      id,
      name: n.name,
      subpaths: allSubs,
      paint: pickPaintAttrs(shapes[0]),
    };
  }

  // Leaf HTML shape (e.g. Rectangle drawn with R tool)
  if (!n.children?.length && !n.text && !VOID_TAGS.has(n.tag) && !TEXT_TAGS.has(n.tag) && !SVG_TAGS.has(n.tag)) {
    const box = boxInParent(id, targetParentId);
    if (!box || box.w < 0.5 || box.h < 0.5) return null;
    const rx = num(n.styles?.borderRadius, 0);
    return {
      id,
      name: n.name,
      subpaths: rectToSubpaths(box.x, box.y, box.w, box.h, rx, rx),
      paint: pickPaintAttrs(undefined, n),
    };
  }

  return null;
}

function commonTargetParent(ids: string[]): string | null {
  const S = ed.S;
  if (!S || !ids.length) return null;
  const firstSvg = enclosingSvgId(ids[0]);
  if (firstSvg) {
    const svgNode = S.nodes[firstSvg];
    return svgNode?.parentId ?? S.rootId;
  }
  const first = S.nodes[ids[0]];
  return first?.parentId ?? S.rootId;
}

/** True when 2+ selected layers can be combined cleanly via boolean operations. */
export function canBooleanSelection(): boolean {
  const S = ed.S;
  if (!S || ed.vectorEdit || ed.editingId) return false;
  const topIds = topmostSelected();
  if (topIds.length < 2) return false;
  // Disallow whole artboards
  if (topIds.some((id) => S.nodes[id]?.parentId === S.rootId && S.nodes[id]?.tag !== "svg")) return false;
  const targetParentId = commonTargetParent(topIds);
  if (!targetParentId || !S.nodes[targetParentId]) return false;
  return topIds.every((id) => extractNodeInParentCoords(id, targetParentId) !== null);
}

/** Creates a non-destructive <g data-bool="..."> Boolean group from the active selection in one undo step. */
export async function runBooleanOp(op: BoolOp): Promise<string | null> {
  const S = ed.S;
  if (!S || !canBooleanSelection()) return null;

  const topSet = new Set(topmostSelected());
  // Preserve selection order so Subtract = First - Second - ...
  const orderedIds = selectedIds().filter((id) => topSet.has(id));
  if (orderedIds.length < 2) return null;

  const targetParentId = commonTargetParent(orderedIds);
  if (!targetParentId) return null;

  const sources: ExtractedSource[] = [];
  for (const id of orderedIds) {
    const src = extractNodeInParentCoords(id, targetParentId);
    if (!src) return null;
    sources.push(src);
  }

  const rawResult = booleanOpMany(sources.map((s) => s.subpaths), op);
  const allSrcBounds = getPathBounds(sources.flatMap((s) => s.subpaths));
  const fitted = rawResult.length > 0
    ? fitSubpathsToBox(rawResult, 0)
    : {
        subpaths: [] as VectorSubpath[],
        offsetX: allSrcBounds.minX,
        offsetY: allSrcBounds.minY,
        box: {
          minX: 0,
          minY: 0,
          maxX: allSrcBounds.width,
          maxY: allSrcBounds.height,
          width: allSrcBounds.width,
          height: allSrcBounds.height,
        },
        viewBox: `0 0 ${Math.max(1, round2(allSrcBounds.width))} ${Math.max(1, round2(allSrcBounds.height))}`,
      };

  const label = OP_LABELS[op];
  const basePaint = sources[0].paint;
  const resultAttrs: Record<string, string> = { ...basePaint };
  if (!resultAttrs.fill && !resultAttrs.stroke) {
    resultAttrs.fill = defaultShapeFill(targetParentId);
    resultAttrs.stroke = defaultStrokeColor(targetParentId);
    resultAttrs["stroke-width"] = "1.5";
  }
  resultAttrs.d = fitted.subpaths.length ? serializePath(fitted.subpaths) : "";
  if (op === "difference" || fitted.subpaths.length > 1) resultAttrs["fill-rule"] = "evenodd";
  else resultAttrs["fill-rule"] = "nonzero";
  resultAttrs["data-bool-role"] = "result";

  const ops: Record<string, unknown>[] = [
    {
      op: "create",
      ref: "svg",
      parentId: targetParentId,
      tag: "svg",
      name: label,
      attrs: {
        viewBox: fitted.viewBox,
        fill: "none",
      },
      styles: {
        position: "absolute",
        left: round2(fitted.offsetX),
        top: round2(fitted.offsetY),
        width: Math.max(1, round2(fitted.box.width)),
        height: Math.max(1, round2(fitted.box.height)),
        overflow: "visible",
      },
    },
    {
      op: "create",
      ref: "grp",
      parentId: "$svg",
      tag: "g",
      name: label,
      attrs: {
        "data-bool": op,
      },
    },
  ];

  for (const src of sources) {
    const shifted = shiftSubpaths(src.subpaths, -fitted.offsetX, -fitted.offsetY);
    ops.push({
      op: "create",
      parentId: "$grp",
      tag: "path",
      name: src.name,
      attrs: {
        ...src.paint,
        d: serializePath(shifted),
        "data-bool-role": "source",
      },
      styles: {
        display: "none",
      },
    });
  }

  ops.push({
    op: "create",
    parentId: "$grp",
    tag: "path",
    name: `${label} Result`,
    attrs: resultAttrs,
  });

  // Delete consumed layers (and any <svg> wrapper left completely empty)
  const parentSvgCounts = new Map<string, number>();
  for (const id of orderedIds) {
    const sid = enclosingSvgId(id);
    if (sid) parentSvgCounts.set(sid, (parentSvgCounts.get(sid) || 0) + 1);
  }
  const deleted = new Set<string>();
  for (const id of orderedIds) {
    const sid = enclosingSvgId(id);
    if (sid && S.nodes[sid]?.children.length === parentSvgCounts.get(sid)) {
      if (!deleted.has(sid)) {
        deleted.add(sid);
        ops.push({ op: "delete", id: sid });
      }
    } else if (!deleted.has(id)) {
      deleted.add(id);
      ops.push({ op: "delete", id });
    }
  }

  const res = await batchEdit(ops) as { results?: Array<{ id?: string }> } | null;
  const newSvgId = res?.results?.[0]?.id ?? null;
  if (newSvgId) {
    select(newSvgId);
    toast(`${label} applied`);
  }
  return newSvgId;
}

/**
 * Builds batch update operations to recalculate a `<g data-bool>` result `<path>` when one of its
 * `data-bool-role="source"` shapes is modified in vector edit mode.
 */
export function buildBooleanRecalcOps(
  svgId: string,
  groupId: string,
  editedSourceId: string,
  editedSubpaths: VectorSubpath[],
  normalizeBounds = true,
): {
  ops: Record<string, unknown>[];
  nextEditedSubpaths: VectorSubpath[];
  resultId: string | null;
  nextResultD: string;
} | null {
  const S = ed.S;
  if (!S) return null;
  const svgNode = S.nodes[svgId];
  const grpNode = S.nodes[groupId];
  if (!svgNode || !grpNode) return null;

  const op = (grpNode.attrs?.["data-bool"] || "union") as BoolOp;
  const sourceEntries: Array<{ id: string; tag: string; attrs: Record<string, string>; subpaths: VectorSubpath[] }> = [];
  let resultNode: Layer | null = null;

  for (const cid of grpNode.children || []) {
    const child = S.nodes[cid];
    if (!child) continue;
    if (child.attrs?.["data-bool-role"] === "source") {
      const subs = cid === editedSourceId
        ? cloneSubpaths(editedSubpaths)
        : parseLayerToSubpaths(child);
      if (subs && subs.length) {
        sourceEntries.push({ id: cid, tag: child.tag, attrs: child.attrs || {}, subpaths: subs });
      }
    } else if (child.attrs?.["data-bool-role"] === "result") {
      resultNode = child;
    }
  }

  if (!resultNode || !sourceEntries.length) return null;

  const rawResult = sourceEntries.length >= 2
    ? booleanOpMany(sourceEntries.map((s) => s.subpaths), op)
    : cloneSubpaths(sourceEntries[0].subpaths);

  const ops: Record<string, unknown>[] = [];
  let shiftX = 0;
  let shiftY = 0;
  let nextResultSubpaths = rawResult;

  const canNormalize = normalizeBounds
    && rawResult.length > 0
    && svgNode.styles?.position === "absolute"
    && svgNode.children?.length === 1
    && svgNode.children[0] === groupId;

  if (canNormalize) {
    const vb = parseSvgViewBox(svgId);
    const fitted = fitSubpathsToBox(rawResult, 0);
    shiftX = -fitted.offsetX;
    shiftY = -fitted.offsetY;
    nextResultSubpaths = fitted.subpaths;

    const curW = num(svgNode.styles.width, vb.w);
    const curH = num(svgNode.styles.height, vb.h);
    const scaleX = vb.w > 0 ? curW / vb.w : 1;
    const scaleY = vb.h > 0 ? curH / vb.h : 1;
    const nextLeft = round2(num(svgNode.styles.left, 0) + (fitted.offsetX - vb.x) * scaleX);
    const nextTop = round2(num(svgNode.styles.top, 0) + (fitted.offsetY - vb.y) * scaleY);
    const nextW = Math.max(1, round2(fitted.box.width * scaleX));
    const nextH = Math.max(1, round2(fitted.box.height * scaleY));

    const svgDom = elOf(svgId) as SVGSVGElement | null;
    if (svgDom) {
      svgDom.setAttribute("viewBox", fitted.viewBox);
      svgDom.style.left = `${nextLeft}px`;
      svgDom.style.top = `${nextTop}px`;
      svgDom.style.width = `${nextW}px`;
      svgDom.style.height = `${nextH}px`;
    }

    ops.push({
      op: "update",
      id: svgId,
      patch: {
        attrs: { viewBox: fitted.viewBox },
        styles: { left: nextLeft, top: nextTop, width: nextW, height: nextH },
      },
    });
  }

  let nextEditedSubpaths = cloneSubpaths(editedSubpaths);
  for (const src of sourceEntries) {
    const shifted = (shiftX !== 0 || shiftY !== 0) ? shiftSubpaths(src.subpaths, shiftX, shiftY) : src.subpaths;
    if (src.id === editedSourceId) nextEditedSubpaths = shifted;
    if (src.id === editedSourceId || shiftX !== 0 || shiftY !== 0) {
      const attrPatch: Record<string, string | null> = { d: serializePath(shifted) };
      if (src.tag !== "path") {
        for (const k of PRIMITIVE_ATTR_KEYS) {
          if (k in src.attrs) attrPatch[k] = null;
        }
      }
      const patch: Record<string, unknown> = { attrs: attrPatch };
      if (src.tag !== "path") patch.tag = "path";
      ops.push({ op: "update", id: src.id, patch });
    }
  }

  const nextResultD = nextResultSubpaths.length ? serializePath(nextResultSubpaths) : "";
  const resultDom = elOf(resultNode.id);
  if (resultDom) resultDom.setAttribute("d", nextResultD);

  ops.push({
    op: "update",
    id: resultNode.id,
    patch: { attrs: { d: nextResultD } },
  });

  return {
    ops,
    nextEditedSubpaths,
    resultId: resultNode.id,
    nextResultD,
  };
}

/** True if the selected layer is a Boolean group, vector primitive, or compound SVG that can be flattened. */
export function canFlattenSelection(): boolean {
  const S = ed.S;
  if (!S || ed.vectorEdit || ed.editingId || ed.multi.length > 0 || !ed.sel) return false;
  const n = S.nodes[ed.sel];
  if (!n) return false;
  if (n.attrs?.["data-bool"]) return true;
  if (n.tag === "svg") {
    return Boolean(findBoolGroupInside(n.id)) || (n.children || []).some((cid) => {
      const ch = S.nodes[cid];
      return Boolean(ch && ch.tag !== "path" && parseLayerToSubpaths(ch));
    });
  }
  return n.tag !== "path" && Boolean(parseLayerToSubpaths(n));
}

function findBoolGroupInside(id: string): Layer | null {
  const S = ed.S;
  if (!S) return null;
  const n = S.nodes[id];
  if (!n) return null;
  if (n.attrs?.["data-bool"]) return n;
  for (const cid of n.children || []) {
    const found = findBoolGroupInside(cid);
    if (found) return found;
  }
  return null;
}

/** Flattens a non-destructive Boolean group or primitive SVG into a clean single-path vector layer. */
export async function flattenSelectedVector(): Promise<boolean> {
  const S = ed.S;
  if (!S || !ed.sel || !canFlattenSelection()) return false;
  const target = S.nodes[ed.sel];
  if (!target) return false;

  const boolGrp = findBoolGroupInside(target.id);
  if (boolGrp) {
    const svgId = enclosingSvgId(boolGrp.id);
    const svgNode = svgId ? S.nodes[svgId] : null;
    if (!svgId || !svgNode) return false;

    const op = (boolGrp.attrs?.["data-bool"] || "union") as BoolOp;
    let resultNode: Layer | null = null;
    const srcSubs: VectorSubpath[][] = [];
    for (const cid of boolGrp.children || []) {
      const ch = S.nodes[cid];
      if (!ch) continue;
      if (ch.attrs?.["data-bool-role"] === "source") {
        const subs = parseLayerToSubpaths(ch);
        if (subs?.length) srcSubs.push(subs);
      } else if (ch.attrs?.["data-bool-role"] === "result") {
        resultNode = ch;
      }
    }

    const computed = srcSubs.length >= 2
      ? booleanOpMany(srcSubs, op)
      : resultNode
        ? (parseLayerToSubpaths(resultNode) || [])
        : [];
    const resultSubs = computed.length ? computed : (resultNode ? (parseLayerToSubpaths(resultNode) || []) : []);

    const ops: Record<string, unknown>[] = [];
    const attrs: Record<string, string> = {};
    if (resultNode?.attrs) {
      for (const [k, v] of Object.entries(resultNode.attrs) as Array<[string, string]>) {
        if (k !== "data-bool-role" && k !== "d") attrs[k] = v;
      }
    }

    let finalSubs = resultSubs;
    if (finalSubs.length && svgNode.styles?.position === "absolute" && svgNode.children.length === 1) {
      const vb = parseSvgViewBox(svgId);
      const fitted = fitSubpathsToBox(finalSubs, 0);
      finalSubs = fitted.subpaths;
      const curW = num(svgNode.styles.width, vb.w);
      const curH = num(svgNode.styles.height, vb.h);
      const scaleX = vb.w > 0 ? curW / vb.w : 1;
      const scaleY = vb.h > 0 ? curH / vb.h : 1;
      ops.push({
        op: "update",
        id: svgId,
        patch: {
          attrs: { viewBox: fitted.viewBox },
          styles: {
            left: round2(num(svgNode.styles.left, 0) + (fitted.offsetX - vb.x) * scaleX),
            top: round2(num(svgNode.styles.top, 0) + (fitted.offsetY - vb.y) * scaleY),
            width: Math.max(1, round2(fitted.box.width * scaleX)),
            height: Math.max(1, round2(fitted.box.height * scaleY)),
          },
        },
      });
    }

    attrs.d = serializePath(finalSubs);
    ops.push({
      op: "create",
      parentId: svgId,
      tag: "path",
      name: resultNode?.name || `${boolGrp.name} Path`,
      attrs,
    });
    ops.push({ op: "delete", id: boolGrp.id });
    await batchEdit(ops);
    select(svgId);
    toast("Flattened boolean path");
    return true;
  }

  // Convert primitive child shapes to <path>
  const targets = target.tag === "svg"
    ? (target.children || []).map((cid) => S.nodes[cid]).filter((x): x is Layer => Boolean(x))
    : [target];
  const ops: Record<string, unknown>[] = [];
  for (const sh of targets) {
    if (sh.tag === "path") continue;
    const subs = parseLayerToSubpaths(sh);
    if (!subs?.length) continue;
    const attrPatch: Record<string, string | null> = { d: serializePath(subs) };
    for (const k of PRIMITIVE_ATTR_KEYS) {
      if (sh.attrs && k in sh.attrs) attrPatch[k] = null;
    }
    ops.push({ op: "update", id: sh.id, patch: { tag: "path", attrs: attrPatch } });
  }
  if (!ops.length) return false;
  await batchEdit(ops);
  toast("Converted to vector path");
  return true;
}

function findSplittableShape(id: string): { svgId: string; shape: Layer; subpaths: VectorSubpath[] } | null {
  const S = ed.S;
  if (!S) return null;
  const n = S.nodes[id];
  if (!n) return null;
  const svgId = n.tag === "svg" ? n.id : enclosingSvgId(n.id);
  if (!svgId) return null;

  const shapes: Layer[] = [];
  collectVisibleVectorShapes(id, shapes);
  for (const sh of shapes) {
    const subs = parseLayerToSubpaths(sh);
    if (subs && subs.length > 1) return { svgId, shape: sh, subpaths: subs };
  }
  return null;
}

/** True when the selected compound path contains 2+ disconnected subpaths ready to split into layers. */
export function canSplitSelection(): boolean {
  if (!ed.S || ed.vectorEdit || ed.editingId || ed.multi.length > 0 || !ed.sel) return false;
  return findSplittableShape(ed.sel) !== null;
}

/** Splits a multi-subpath compound shape into separate positioned `<svg><path/></svg>` layers in one undo step. */
export async function splitSelectedVector(): Promise<string[] | null> {
  const S = ed.S;
  if (!S || !ed.sel || !canSplitSelection()) return null;
  const info = findSplittableShape(ed.sel);
  if (!info) return null;

  const svgNode = S.nodes[info.svgId];
  const targetParentId = svgNode?.parentId ?? S.rootId;
  const svgBox = boxInParent(info.svgId, targetParentId);
  if (!svgNode || !svgBox) return null;

  const vb = parseSvgViewBox(info.svgId);
  const canvasSubpaths = mapSubpathsRect(info.subpaths, vb, svgBox);
  const parts = splitSubpaths(canvasSubpaths);
  if (parts.length <= 1) return null;

  const basePaint = pickPaintAttrs(info.shape);
  const ops: Record<string, unknown>[] = [];
  const createIndices: number[] = [];

  parts.forEach((part, idx) => {
    const fitted = fitSubpathsToBox(part, 0);
    const ref = `svg_${idx}`;
    createIndices.push(ops.length);
    ops.push({
      op: "create",
      ref,
      parentId: targetParentId,
      tag: "svg",
      name: `${info.shape.name || "Path"} ${idx + 1}`,
      attrs: {
        viewBox: fitted.viewBox,
        fill: "none",
      },
      styles: {
        position: "absolute",
        left: round2(fitted.offsetX),
        top: round2(fitted.offsetY),
        width: Math.max(1, round2(fitted.box.width)),
        height: Math.max(1, round2(fitted.box.height)),
        overflow: "visible",
      },
    });
    ops.push({
      op: "create",
      parentId: `$${ref}`,
      tag: "path",
      name: "Path",
      attrs: {
        ...basePaint,
        "fill-rule": "nonzero",
        d: serializePath(fitted.subpaths),
      },
    });
  });

  // Remove old compound container (if splitting the whole SVG or its single boolean group/path)
  if (svgNode.children.length === 1 || ed.sel === info.svgId) {
    ops.push({ op: "delete", id: info.svgId });
  } else {
    ops.push({ op: "delete", id: info.shape.id });
  }

  const res = await batchEdit(ops) as { results?: Array<{ id?: string }> } | null;
  const newIds = createIndices.map((idx) => res?.results?.[idx]?.id).filter((x): x is string => Boolean(x));
  if (newIds.length) {
    selectMany(newIds, newIds[0]);
    toast(`Split into ${newIds.length} paths`);
  }
  return newIds;
}
