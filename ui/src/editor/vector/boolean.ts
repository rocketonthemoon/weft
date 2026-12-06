// Pure TypeScript cubic Bezier 2D boolean operations: Union, Subtract, Intersect, Difference.
// Zero DOM dependencies so node --test can unit-test every case directly.
import {
  closestPointOnCubic,
  closestPointOnLine,
  cubicBounds,
  dist,
  evalCubic,
  evalCubicDerivative,
  splitCubicAt,
} from "./bezier.ts";
import { cloneSubpaths, inferPointMode, makeStraightPoint } from "./path-codec.ts";
import type { AnchorPoint, CubicSeg, Vec2, VectorSubpath } from "./types.ts";

export type BoolOp = "union" | "subtract" | "intersect" | "difference";

const SPLIT_EPS = 1e-4;
const VERTEX_MERGE_TOL = 0.05;
const SEAM_TOL = 0.05;

type DirectedEdge = {
  p0: Vec2;
  p1: Vec2;
  p2: Vec2;
  p3: Vec2;
  isLine: boolean;
  from: "A" | "B";
};

function edgeLengthUpperBound(s: CubicSeg): number {
  return dist(s[0], s[1]) + dist(s[1], s[2]) + dist(s[2], s[3]);
}

function edgeToUnitSpeedCubic(e: DirectedEdge): CubicSeg {
  if (!e.isLine) return [e.p0, e.p1, e.p2, e.p3];
  const p1 = { x: e.p0.x + (e.p3.x - e.p0.x) / 3, y: e.p0.y + (e.p3.y - e.p0.y) / 3 };
  const p2 = { x: e.p0.x + ((e.p3.x - e.p0.x) * 2) / 3, y: e.p0.y + ((e.p3.y - e.p0.y) * 2) / 3 };
  return [e.p0, p1, p2, e.p3];
}

function makeEdge(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2, from: "A" | "B", forceLine?: boolean): DirectedEdge | null {
  if (dist(p0, p3) < 1e-4 && dist(p0, p1) < 1e-4 && dist(p2, p3) < 1e-4) return null;
  const isLine = forceLine ?? (dist(p0, p1) < 1e-4 && dist(p2, p3) < 1e-4);
  if (isLine && dist(p0, p3) < 1e-4) return null;
  return { p0: { ...p0 }, p1: isLine ? { ...p0 } : { ...p1 }, p2: isLine ? { ...p3 } : { ...p2 }, p3: { ...p3 }, isLine, from };
}

function reverseEdge(e: DirectedEdge): DirectedEdge {
  return {
    p0: { ...e.p3 },
    p1: e.isLine ? { ...e.p3 } : { ...e.p2 },
    p2: e.isLine ? { ...e.p0 } : { ...e.p1 },
    p3: { ...e.p0 },
    isLine: e.isLine,
    from: e.from,
  };
}

function segmentToCubic(a: AnchorPoint, b: AnchorPoint): CubicSeg {
  const p0 = { x: a.x, y: a.y };
  const p3 = { x: b.x, y: b.y };
  const isLine = Math.abs(a.outDx) < 1e-5 && Math.abs(a.outDy) < 1e-5 && Math.abs(b.inDx) < 1e-5 && Math.abs(b.inDy) < 1e-5;
  return isLine
    ? [p0, p0, p3, p3]
    : [p0, { x: a.x + a.outDx, y: a.y + a.outDy }, { x: b.x + b.inDx, y: b.y + b.inDy }, p3];
}

function subpathToEdges(sp: VectorSubpath, from: "A" | "B"): DirectedEdge[] {
  if (sp.points.length < 2) return [];
  const out: DirectedEdge[] = [];
  const count = sp.points.length;
  for (let i = 0; i < count; i++) {
    if (!sp.closed && i === count - 1) break;
    const a = sp.points[i];
    const b = sp.points[(i + 1) % count];
    const seg = segmentToCubic(a, b);
    const e = makeEdge(seg[0], seg[1], seg[2], seg[3], from);
    if (e) out.push(e);
  }
  if (!sp.closed && count >= 2) {
    const first = sp.points[0];
    const last = sp.points[count - 1];
    const e = makeEdge({ x: last.x, y: last.y }, { x: last.x, y: last.y }, { x: first.x, y: first.y }, { x: first.x, y: first.y }, from, true);
    if (e) out.push(e);
  }
  return out;
}

/** Sampled polyline approximation of a subpath for fast area & point-in-polygon checks. */
function flattenSubpath(sp: VectorSubpath, stepsPerCurve = 14): Vec2[] {
  if (sp.points.length < 2) return [];
  const pts: Vec2[] = [];
  const count = sp.points.length;
  for (let i = 0; i < count; i++) {
    if (!sp.closed && i === count - 1) break;
    const a = sp.points[i];
    const b = sp.points[(i + 1) % count];
    const seg = segmentToCubic(a, b);
    const isLine = dist(seg[0], seg[1]) < 1e-4 && dist(seg[2], seg[3]) < 1e-4;
    if (isLine) {
      pts.push(seg[0]);
    } else {
      for (let k = 0; k < stepsPerCurve; k++) {
        pts.push(evalCubic(seg[0], seg[1], seg[2], seg[3], k / stepsPerCurve));
      }
    }
  }
  return pts;
}

function signedAreaPoly(poly: Vec2[]): number {
  let area = 0;
  for (let i = 0; i < poly.length; i++) {
    const p = poly[i];
    const q = poly[(i + 1) % poly.length];
    area += p.x * q.y - q.x * p.y;
  }
  return area * 0.5;
}

function pointInPolyEvenOdd(pt: Vec2, poly: Vec2[]): boolean {
  let inside = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
    const xi = poly[i].x, yi = poly[i].y;
    const xj = poly[j].x, yj = poly[j].y;
    const intersect = ((yi > pt.y) !== (yj > pt.y))
      && (pt.x < ((xj - xi) * (pt.y - yi)) / ((yj - yi) || 1e-12) + xi);
    if (intersect) inside = !inside;
  }
  return inside;
}

function pointInPolysEvenOdd(pt: Vec2, polys: Vec2[][]): boolean {
  let inside = false;
  for (const poly of polys) {
    if (poly.length >= 3 && pointInPolyEvenOdd(pt, poly)) inside = !inside;
  }
  return inside;
}

function reverseSubpath(sp: VectorSubpath): VectorSubpath {
  const pts = [...sp.points].reverse().map((p) => ({
    x: p.x,
    y: p.y,
    inDx: p.outDx,
    inDy: p.outDy,
    outDx: p.inDx,
    outDy: p.inDy,
    mode: p.mode,
  }));
  return { closed: sp.closed, points: pts };
}

/** Ensures outer loops have positive signed area and interior holes have negative signed area. */
function normalizeSubpathWinding(subpaths: VectorSubpath[]): VectorSubpath[] {
  const closed = subpaths.filter((sp) => sp.points.length >= 2).map((sp) => ({
    closed: true,
    points: sp.points.map((p) => ({ ...p })),
  }));
  const polys = closed.map((sp) => flattenSubpath(sp, 12));
  return closed.map((sp, idx) => {
    const poly = polys[idx];
    if (poly.length < 3) return sp;
    const area = signedAreaPoly(poly);
    // Count how many other loops strictly contain this loop's first vertex
    const probe = poly[0];
    let depth = 0;
    for (let j = 0; j < polys.length; j++) {
      if (j === idx || polys[j].length < 3) continue;
      if (pointInPolyEvenOdd(probe, polys[j])) depth++;
    }
    const wantPositive = depth % 2 === 0;
    if ((wantPositive && area < 0) || (!wantPositive && area > 0)) {
      return reverseSubpath(sp);
    }
    return sp;
  });
}

function lineChordIntersection(
  a0: Vec2,
  a1: Vec2,
  b0: Vec2,
  b1: Vec2,
): { t: number; u: number } | null {
  const dax = a1.x - a0.x, day = a1.y - a0.y;
  const dbx = b1.x - b0.x, dby = b1.y - b0.y;
  const denom = dax * dby - day * dbx;
  if (Math.abs(denom) < 1e-9) return null;
  const dx = b0.x - a0.x, dy = b0.y - a0.y;
  const t = (dx * dby - dy * dbx) / denom;
  const u = (dx * day - dy * dax) / denom;
  if (t >= -1e-3 && t <= 1 + 1e-3 && u >= -1e-3 && u <= 1 + 1e-3) {
    return { t: Math.max(0, Math.min(1, t)), u: Math.max(0, Math.min(1, u)) };
  }
  return null;
}

function boundsOverlap(
  a: { minX: number; minY: number; maxX: number; maxY: number },
  b: { minX: number; minY: number; maxX: number; maxY: number },
  pad = 1e-3,
): boolean {
  return !(a.maxX + pad < b.minX || b.maxX + pad < a.minX || a.maxY + pad < b.minY || b.maxY + pad < a.minY);
}

/** Finds all (t, u) crossing parameters between two cubic Bezier edges via recursive subdivision. */
function intersectEdges(eA: DirectedEdge, eB: DirectedEdge): Array<{ t: number; u: number }> {
  const hits: Array<{ t: number; u: number }> = [];

  if (eA.isLine && eB.isLine) {
    const h = lineChordIntersection(eA.p0, eA.p3, eB.p0, eB.p3);
    if (h) hits.push(h);
    return hits;
  }

  // Represent straight edges with 1/3 & 2/3 control points so cubic t matches linear t identically
  const segA = edgeToUnitSpeedCubic(eA);
  const segB = edgeToUnitSpeedCubic(eB);

  const recurse = (a: CubicSeg, t0: number, t1: number, b: CubicSeg, u0: number, u1: number, depth: number) => {
    const ba = cubicBounds(a[0], a[1], a[2], a[3]);
    const bb = cubicBounds(b[0], b[1], b[2], b[3]);
    if (!boundsOverlap(ba, bb, 1e-3)) return;

    const la = edgeLengthUpperBound(a);
    const lb = edgeLengthUpperBound(b);
    if ((la < 0.15 && lb < 0.15) || depth >= 16) {
      const h = lineChordIntersection(a[0], a[3], b[0], b[3]);
      if (h) {
        const t = t0 + (t1 - t0) * h.t;
        const u = u0 + (u1 - u0) * h.u;
        const pa = evalCubic(segA[0], segA[1], segA[2], segA[3], t);
        const pb = evalCubic(segB[0], segB[1], segB[2], segB[3], u);
        if (dist(pa, pb) < 0.25) hits.push({ t, u });
      } else if (la < 0.05 && lb < 0.05) {
        const t = (t0 + t1) * 0.5;
        const u = (u0 + u1) * 0.5;
        const pa = evalCubic(segA[0], segA[1], segA[2], segA[3], t);
        const pb = evalCubic(segB[0], segB[1], segB[2], segB[3], u);
        if (dist(pa, pb) < 0.1) hits.push({ t, u });
      }
      return;
    }

    const splitA = la >= lb || la > 0.15;
    const splitB = lb > la || lb > 0.15;
    if (splitA && splitB) {
      const [aL, aR] = splitCubicAt(a[0], a[1], a[2], a[3], 0.5);
      const [bL, bR] = splitCubicAt(b[0], b[1], b[2], b[3], 0.5);
      const tm = (t0 + t1) * 0.5;
      const um = (u0 + u1) * 0.5;
      recurse(aL, t0, tm, bL, u0, um, depth + 1);
      recurse(aL, t0, tm, bR, um, u1, depth + 1);
      recurse(aR, tm, t1, bL, u0, um, depth + 1);
      recurse(aR, tm, t1, bR, um, u1, depth + 1);
    } else if (splitA) {
      const [aL, aR] = splitCubicAt(a[0], a[1], a[2], a[3], 0.5);
      const tm = (t0 + t1) * 0.5;
      recurse(aL, t0, tm, b, u0, u1, depth + 1);
      recurse(aR, tm, t1, b, u0, u1, depth + 1);
    } else {
      const [bL, bR] = splitCubicAt(b[0], b[1], b[2], b[3], 0.5);
      const um = (u0 + u1) * 0.5;
      recurse(a, t0, t1, bL, u0, um, depth + 1);
      recurse(a, t0, t1, bR, um, u1, depth + 1);
    }
  };

  recurse(segA, 0, 1, segB, 0, 1, 0);

  // Deduplicate clustered (t, u) solutions
  const deduped: Array<{ t: number; u: number }> = [];
  for (const h of hits) {
    if (!deduped.some((d) => Math.abs(d.t - h.t) < 2e-3 && Math.abs(d.u - h.u) < 2e-3)) {
      deduped.push(h);
    }
  }
  return deduped;
}

function splitEdgeAtParams(edge: DirectedEdge, rawTs: number[]): DirectedEdge[] {
  const ts = [...rawTs]
    .filter((t) => t > SPLIT_EPS && t < 1 - SPLIT_EPS)
    .sort((a, b) => a - b);
  const cleanTs: number[] = [];
  for (const t of ts) {
    if (!cleanTs.length || t - cleanTs[cleanTs.length - 1] > SPLIT_EPS) {
      cleanTs.push(t);
    }
  }
  if (!cleanTs.length) return [edge];

  if (edge.isLine) {
    const pieces: DirectedEdge[] = [];
    const params = [0, ...cleanTs, 1];
    for (let i = 0; i < params.length - 1; i++) {
      const ta = params[i], tb = params[i + 1];
      const pa = { x: edge.p0.x + (edge.p3.x - edge.p0.x) * ta, y: edge.p0.y + (edge.p3.y - edge.p0.y) * ta };
      const pb = { x: edge.p0.x + (edge.p3.x - edge.p0.x) * tb, y: edge.p0.y + (edge.p3.y - edge.p0.y) * tb };
      const e = makeEdge(pa, pa, pb, pb, edge.from, true);
      if (e) pieces.push(e);
    }
    return pieces;
  }

  const pieces: DirectedEdge[] = [];
  let cur: CubicSeg = [edge.p0, edge.p1, edge.p2, edge.p3];
  let prevT = 0;
  for (const t of cleanTs) {
    const localT = (t - prevT) / Math.max(1e-9, 1 - prevT);
    const [left, right] = splitCubicAt(cur[0], cur[1], cur[2], cur[3], localT);
    const e = makeEdge(left[0], left[1], left[2], left[3], edge.from, false);
    if (e) pieces.push(e);
    cur = right;
    prevT = t;
  }
  const tail = makeEdge(cur[0], cur[1], cur[2], cur[3], edge.from, false);
  if (tail) pieces.push(tail);
  return pieces;
}

function edgeMidpoint(e: DirectedEdge): Vec2 {
  return e.isLine
    ? { x: (e.p0.x + e.p3.x) * 0.5, y: (e.p0.y + e.p3.y) * 0.5 }
    : evalCubic(e.p0, e.p1, e.p2, e.p3, 0.5);
}

function edgeMidTangent(e: DirectedEdge): Vec2 {
  const d = e.isLine
    ? { x: e.p3.x - e.p0.x, y: e.p3.y - e.p0.y }
    : evalCubicDerivative(e.p0, e.p1, e.p2, e.p3, 0.5);
  const len = Math.hypot(d.x, d.y) || 1;
  return { x: d.x / len, y: d.y / len };
}

/** Checks if `mid` of edge `e` lies directly on any boundary edge of `otherEdges`, returning tangent dot (+ same, - opposite). */
function boundaryOverlapRelation(e: DirectedEdge, otherEdges: DirectedEdge[]): "none" | "same" | "opposite" {
  const mid = edgeMidpoint(e);
  for (const oe of otherEdges) {
    const hit = oe.isLine
      ? closestPointOnLine(oe.p0, oe.p3, mid)
      : closestPointOnCubic(oe.p0, oe.p1, oe.p2, oe.p3, mid);
    if (hit.dist <= SEAM_TOL) {
      const tA = edgeMidTangent(e);
      const tB = oe.isLine
        ? (() => {
            const dx = oe.p3.x - oe.p0.x, dy = oe.p3.y - oe.p0.y;
            const l = Math.hypot(dx, dy) || 1;
            return { x: dx / l, y: dy / l };
          })()
        : (() => {
            const d = evalCubicDerivative(oe.p0, oe.p1, oe.p2, oe.p3, hit.t);
            const l = Math.hypot(d.x, d.y) || 1;
            return { x: d.x / l, y: d.y / l };
          })();
      const dot = tA.x * tB.x + tA.y * tB.y;
      return dot >= 0 ? "same" : "opposite";
    }
  }
  return "none";
}

function edgesToSubpaths(edges: DirectedEdge[]): VectorSubpath[] {
  if (!edges.length) return [];

  // Cluster vertices within VERTEX_MERGE_TOL so graph stitching never misses by floating point epsilon
  const vertices: Vec2[] = [];
  const internVertex = (pt: Vec2): number => {
    for (let i = 0; i < vertices.length; i++) {
      if (dist(vertices[i], pt) <= VERTEX_MERGE_TOL) return i;
    }
    vertices.push({ x: pt.x, y: pt.y });
    return vertices.length - 1;
  };

  type GraphEdge = { edge: DirectedEdge; vStart: number; vEnd: number; used: boolean };
  const graph: GraphEdge[] = edges.map((edge) => {
    const vStart = internVertex(edge.p0);
    const vEnd = internVertex(edge.p3);
    return {
      edge: {
        ...edge,
        p0: { ...vertices[vStart] },
        p3: { ...vertices[vEnd] },
        p1: edge.isLine ? { ...vertices[vStart] } : edge.p1,
        p2: edge.isLine ? { ...vertices[vEnd] } : edge.p2,
      },
      vStart,
      vEnd,
      used: false,
    };
  });

  const outMap = new Map<number, GraphEdge[]>();
  for (const ge of graph) {
    const list = outMap.get(ge.vStart) || [];
    list.push(ge);
    outMap.set(ge.vStart, list);
  }

  const endTangent = (e: DirectedEdge): Vec2 => {
    const d = e.isLine ? { x: e.p3.x - e.p0.x, y: e.p3.y - e.p0.y } : evalCubicDerivative(e.p0, e.p1, e.p2, e.p3, 1);
    const l = Math.hypot(d.x, d.y) || 1;
    return { x: d.x / l, y: d.y / l };
  };
  const startTangent = (e: DirectedEdge): Vec2 => {
    const d = e.isLine ? { x: e.p3.x - e.p0.x, y: e.p3.y - e.p0.y } : evalCubicDerivative(e.p0, e.p1, e.p2, e.p3, 0);
    const l = Math.hypot(d.x, d.y) || 1;
    return { x: d.x / l, y: d.y / l };
  };

  const cycles: DirectedEdge[][] = [];
  for (const seed of graph) {
    if (seed.used) continue;
    const cycle: DirectedEdge[] = [];
    let cur: GraphEdge | undefined = seed;
    let guard = 0;
    let closedCycle = false;
    while (cur && !cur.used && guard++ <= graph.length + 2) {
      cur.used = true;
      cycle.push(cur.edge);
      if (cur.vEnd === seed.vStart) {
        closedCycle = true;
        break;
      }
      const candidates: GraphEdge[] = (outMap.get(cur.vEnd) || []).filter((c) => !c.used);
      if (!candidates.length) break;
      if (candidates.length === 1) {
        cur = candidates[0];
      } else {
        // Choose most aligned / minimal turn edge (prefers continuity and avoids figure-8 crossings)
        const prevT = endTangent(cur.edge);
        candidates.sort((c1: GraphEdge, c2: GraphEdge) => {
          const t1 = startTangent(c1.edge);
          const t2 = startTangent(c2.edge);
          const dot1 = prevT.x * t1.x + prevT.y * t1.y;
          const dot2 = prevT.x * t2.x + prevT.y * t2.y;
          return dot2 - dot1;
        });
        cur = candidates[0];
      }
    }
    if (closedCycle && cycle.length >= 2) cycles.push(cycle);
  }

  return cycles.map((cycle) => {
    const points: AnchorPoint[] = [];
    const n = cycle.length;
    for (let i = 0; i < n; i++) {
      const prev = cycle[(i - 1 + n) % n];
      const next = cycle[i];
      const pt = makeStraightPoint(next.p0.x, next.p0.y);
      if (!prev.isLine) {
        pt.inDx = prev.p2.x - prev.p3.x;
        pt.inDy = prev.p2.y - prev.p3.y;
      }
      if (!next.isLine) {
        pt.outDx = next.p1.x - next.p0.x;
        pt.outDy = next.p1.y - next.p0.y;
      }
      pt.mode = inferPointMode(pt);
      points.push(pt);
    }
    return { closed: true, points };
  });
}

function selectHalfOpEdges(
  subA: VectorSubpath[],
  subB: VectorSubpath[],
  op: "union" | "intersect" | "subtract",
): DirectedEdge[] {
  const edgesA = subA.flatMap((sp) => subpathToEdges(sp, "A"));
  const edgesB = subB.flatMap((sp) => subpathToEdges(sp, "B"));
  const tsA = edgesA.map(() => [] as number[]);
  const tsB = edgesB.map(() => [] as number[]);

  for (let i = 0; i < edgesA.length; i++) {
    for (let j = 0; j < edgesB.length; j++) {
      const pts = intersectEdges(edgesA[i], edgesB[j]);
      for (const h of pts) {
        tsA[i].push(h.t);
        tsB[j].push(h.u);
      }
    }
  }

  const piecesA = edgesA.flatMap((e, i) => splitEdgeAtParams(e, tsA[i]));
  const piecesB = edgesB.flatMap((e, j) => splitEdgeAtParams(e, tsB[j]));

  const polysA = subA.map((sp) => flattenSubpath(sp));
  const polysB = subB.map((sp) => flattenSubpath(sp));
  const kept: DirectedEdge[] = [];

  for (const pa of piecesA) {
    const rel = boundaryOverlapRelation(pa, piecesB);
    if (rel === "opposite") {
      if (op === "subtract") kept.push(pa);
      continue;
    }
    if (rel === "same") {
      if (op === "union" || op === "intersect") kept.push(pa);
      continue;
    }
    const insideB = pointInPolysEvenOdd(edgeMidpoint(pa), polysB);
    if ((op === "union" || op === "subtract") && !insideB) kept.push(pa);
    else if (op === "intersect" && insideB) kept.push(pa);
  }

  for (const pb of piecesB) {
    const rel = boundaryOverlapRelation(pb, piecesA);
    if (rel === "same" || rel === "opposite") continue; // already resolved in A loop
    const insideA = pointInPolysEvenOdd(edgeMidpoint(pb), polysA);
    if (op === "union" && !insideA) kept.push(pb);
    else if (op === "intersect" && insideA) kept.push(pb);
    else if (op === "subtract" && insideA) kept.push(reverseEdge(pb));
  }

  return kept;
}

/** Computes a 2D boolean operation on two closed vector shapes. */
export function booleanOp(a: VectorSubpath[], b: VectorSubpath[], op: BoolOp): VectorSubpath[] {
  const normA = normalizeSubpathWinding(a);
  const normB = normalizeSubpathWinding(b);

  if (!normA.length) {
    return op === "union" || op === "difference" ? cloneSubpaths(normB) : [];
  }
  if (!normB.length) {
    return op === "intersect" ? [] : cloneSubpaths(normA);
  }

  if (op === "difference") {
    const aMinusB = edgesToSubpaths(selectHalfOpEdges(normA, normB, "subtract"));
    const bMinusA = edgesToSubpaths(selectHalfOpEdges(normB, normA, "subtract"));
    return [...aMinusB, ...bMinusA];
  }

  return edgesToSubpaths(selectHalfOpEdges(normA, normB, op));
}

/** Applies a boolean operation across 2+ shapes in selection order. */
export function booleanOpMany(shapes: VectorSubpath[][], op: BoolOp): VectorSubpath[] {
  if (!shapes.length) return [];
  let acc = cloneSubpaths(shapes[0]);
  for (let i = 1; i < shapes.length; i++) {
    acc = booleanOp(acc, shapes[i], op);
  }
  return acc;
}
