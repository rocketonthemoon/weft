// Helpers for reading & editing SVG <defs> gradients and <feGaussianBlur> filters atomically.
import { api } from "../core.ts";
import { ed } from "../state.ts";
import type { Doc, Layer } from "../../lib/types.ts";

export type VectorGradStop = {
  color: string;
  offset: number;
  opacity: number;
};

export type VectorPaintInfo = {
  svgId: string;
  fillKind: "solid" | "linear" | "radial";
  angle: number;
  stops: VectorGradStop[];
  feather: number;
};

const DEFAULT_STOPS: VectorGradStop[] = [
  { color: "#e8be9e", offset: 0, opacity: 1 },
  { color: "#7a4d34", offset: 100, opacity: 1 },
];

function findEnclosingSvgId(S: Doc, shape: Layer): string {
  let cur: Layer | undefined = shape;
  while (cur) {
    if (cur.tag === "svg") return cur.id;
    cur = cur.parentId ? S.nodes[cur.parentId] : undefined;
  }
  return shape.parentId || "";
}
function extractLocalUrlId(val: unknown): string | null {
  const m = /^\s*url\(\s*#([A-Za-z0-9_-]{1,64})\s*\)\s*$/i.exec(String(val || ""));
  return m ? m[1] : null;
}

function findDefsId(S: Doc, svgId: string): string | null {
  const svg = S.nodes[svgId];
  if (!svg) return null;
  for (const cid of svg.children || []) {
    if (S.nodes[cid]?.tag === "defs") return cid;
  }
  return null;
}

function findSvgDefNode(S: Doc, svgId: string, refId: string): Layer | null {
  const walk = (id: string): Layer | null => {
    const n = S.nodes[id];
    if (!n) return null;
    if (n.attrs?.id === refId) return n;
    for (const cid of n.children || []) {
      const hit = walk(cid);
      if (hit) return hit;
    }
    return null;
  };
  const svg = S.nodes[svgId];
  if (!svg) return null;
  for (const cid of svg.children || []) {
    const hit = walk(cid);
    if (hit) return hit;
  }
  return null;
}

function linearCoordsFromAngle(deg: number): { x1: string; y1: string; x2: string; y2: string } {
  const rad = ((deg - 90) * Math.PI) / 180;
  const dx = Math.cos(rad) * 50;
  const dy = Math.sin(rad) * 50;
  const fmt = (n: number) => `${Math.round((50 + n) * 10) / 10}%`;
  return { x1: fmt(-dx), y1: fmt(-dy), x2: fmt(dx), y2: fmt(dy) };
}

function angleFromLinearAttrs(attrs: Record<string, string> | undefined): number {
  if (!attrs) return 135;
  const numPct = (v: string | undefined, fallback: number) => {
    if (!v) return fallback;
    const n = parseFloat(v);
    return Number.isFinite(n) ? n : fallback;
  };
  const x1 = numPct(attrs.x1, 0), y1 = numPct(attrs.y1, 0);
  const x2 = numPct(attrs.x2, 100), y2 = numPct(attrs.y2, 100);
  const deg = Math.round((Math.atan2(y2 - y1, x2 - x1) * 180) / Math.PI + 90);
  return ((deg % 360) + 360) % 360;
}

export function inspectVectorPaint(S: Doc, svgId: string, shapeId: string): VectorPaintInfo {
  const shape = S.nodes[shapeId];
  const fillRef = extractLocalUrlId(shape?.attrs?.fill);
  let fillKind: "solid" | "linear" | "radial" = "solid";
  let angle = 135;
  let stops: VectorGradStop[] = DEFAULT_STOPS.map((s) => ({ ...s }));

  if (fillRef) {
    const grad = findSvgDefNode(S, svgId, fillRef);
    if (grad && (grad.tag === "linearGradient" || grad.tag === "radialGradient")) {
      fillKind = grad.tag === "radialGradient" ? "radial" : "linear";
      if (fillKind === "linear") angle = angleFromLinearAttrs(grad.attrs);
      const parsed: VectorGradStop[] = [];
      for (const sid of grad.children || []) {
        const sn = S.nodes[sid];
        if (!sn || sn.tag !== "stop") continue;
        const offRaw = parseFloat(String(sn.attrs?.offset ?? "0").replace("%", ""));
        const opRaw = parseFloat(String(sn.attrs?.["stop-opacity"] ?? "1"));
        parsed.push({
          color: sn.attrs?.["stop-color"] || "#000000",
          offset: Number.isFinite(offRaw) ? (offRaw <= 1 && !String(sn.attrs?.offset || "").includes("%") ? Math.round(offRaw * 100) : Math.round(offRaw)) : 0,
          opacity: Number.isFinite(opRaw) ? opRaw : 1,
        });
      }
      if (parsed.length >= 2) stops = parsed;
    }
  }

  let feather = 0;
  const filterRef = extractLocalUrlId(shape?.attrs?.filter);
  if (filterRef) {
    const fn = findSvgDefNode(S, svgId, filterRef);
    if (fn && fn.tag === "filter") {
      for (const cid of fn.children || []) {
        const blur = S.nodes[cid];
        if (blur?.tag === "feGaussianBlur") {
          const sd = parseFloat(String(blur.attrs?.stdDeviation ?? "0"));
          if (Number.isFinite(sd) && sd > 0) feather = sd;
        }
      }
    }
  }

  return { svgId, fillKind, angle, stops, feather };
}

export async function applyVectorGradientFill(
  shapeId: string,
  kind: "solid" | "linear" | "radial",
  opts: { color?: string; angle?: number; stops?: VectorGradStop[] } = {},
) {
  const S = ed.S;
  if (!S) return;
  const shape = S.nodes[shapeId];
  if (!shape) return;
  const svgId = findEnclosingSvgId(S, shape);
  if (!svgId || !S.nodes[svgId]) return;

  const prevRef = extractLocalUrlId(shape.attrs?.fill);
  const prevNode = prevRef ? findSvgDefNode(S, svgId, prevRef) : null;

  if (kind === "solid") {
    const info = inspectVectorPaint(S, svgId, shapeId);
    const fallback = opts.color || info.stops[0]?.color || "#dde3e9";
    const ops: Record<string, unknown>[] = [
      { op: "update", id: shapeId, patch: { attrs: { fill: fallback } } },
    ];
    if (prevNode) ops.push({ op: "delete", id: prevNode.id });
    await api("POST", "/api/nodes/batch", { ops });
    return;
  }

  const info = inspectVectorPaint(S, svgId, shapeId);
  const stops = (opts.stops && opts.stops.length >= 2 ? opts.stops : info.stops).map((s) => ({ ...s }));
  const angle = opts.angle ?? info.angle ?? 135;
  const gradTag = kind === "radial" ? "radialGradient" : "linearGradient";
  const gradAttrs: Record<string, string> = kind === "radial"
    ? { id: `vg-${shapeId}`, cx: "50%", cy: "50%", r: "50%" }
    : { id: `vg-${shapeId}`, ...linearCoordsFromAngle(angle) };

  const ops: Record<string, unknown>[] = [];
  let defsRef = findDefsId(S, svgId);
  if (!defsRef) {
    ops.push({ op: "create", ref: "defs", parentId: svgId, tag: "defs", name: "Defs", index: 0 });
    defsRef = "$defs";
  }
  if (prevNode) ops.push({ op: "delete", id: prevNode.id });
  ops.push({ op: "create", ref: "grad", parentId: defsRef, tag: gradTag, name: "Gradient", attrs: gradAttrs });
  for (let i = 0; i < stops.length; i++) {
    const st = stops[i];
    ops.push({
      op: "create",
      parentId: "$grad",
      tag: "stop",
      name: `Stop ${i + 1}`,
      attrs: {
        offset: `${Math.max(0, Math.min(100, Math.round(st.offset)))}%`,
        "stop-color": st.color || "#000000",
        "stop-opacity": String(Math.max(0, Math.min(1, st.opacity ?? 1))),
      },
    });
  }
  ops.push({ op: "update", id: shapeId, patch: { attrs: { fill: `url(#vg-${shapeId})` } } });
  await api("POST", "/api/nodes/batch", { ops });
}

export async function applyVectorFeather(shapeId: string, stdDeviation: number) {
  const S = ed.S;
  if (!S) return;
  const shape = S.nodes[shapeId];
  if (!shape) return;
  const svgId = findEnclosingSvgId(S, shape);
  if (!svgId || !S.nodes[svgId]) return;

  const prevRef = extractLocalUrlId(shape.attrs?.filter);
  const prevNode = prevRef ? findSvgDefNode(S, svgId, prevRef) : null;
  const sd = Math.max(0, Math.round(stdDeviation * 10) / 10);

  if (sd <= 0) {
    const ops: Record<string, unknown>[] = [{ op: "update", id: shapeId, patch: { attrs: { filter: null } } }];
    if (prevNode) ops.push({ op: "delete", id: prevNode.id });
    await api("POST", "/api/nodes/batch", { ops });
    return;
  }

  const ops: Record<string, unknown>[] = [];
  let defsRef = findDefsId(S, svgId);
  if (!defsRef) {
    ops.push({ op: "create", ref: "defs", parentId: svgId, tag: "defs", name: "Defs", index: 0 });
    defsRef = "$defs";
  }
  if (prevNode) ops.push({ op: "delete", id: prevNode.id });
  const filterId = `vf-${shapeId}`;
  ops.push({
    op: "create",
    ref: "flt",
    parentId: defsRef,
    tag: "filter",
    name: "Feather",
    attrs: { id: filterId, x: "-40%", y: "-40%", width: "180%", height: "180%" },
  });
  ops.push({
    op: "create",
    parentId: "$flt",
    tag: "feGaussianBlur",
    name: "Blur",
    attrs: { in: "SourceGraphic", stdDeviation: String(sd) },
  });
  ops.push({ op: "update", id: shapeId, patch: { attrs: { filter: `url(#${filterId})` } } });
  await api("POST", "/api/nodes/batch", { ops });
}
