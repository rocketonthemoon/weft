// Freehand Pencil stroke simplification & Philip Schneider cubic Bezier curve fitting.
import type { AnchorPoint, CubicSeg, Vec2, VectorSubpath } from "./types.ts";
import { dist, evalCubic, evalCubicDerivative } from "./bezier.ts";
import { inferPointMode } from "./path-codec.ts";

const EPS = 1e-6;

function normalize(v: Vec2): Vec2 {
  const len = Math.hypot(v.x, v.y);
  return len < EPS ? { x: 0, y: 0 } : { x: v.x / len, y: v.y / len };
}

function dot(a: Vec2, b: Vec2): number {
  return a.x * b.x + a.y * b.y;
}

function scale(v: Vec2, s: number): Vec2 {
  return { x: v.x * s, y: v.y * s };
}

function add(a: Vec2, b: Vec2): Vec2 {
  return { x: a.x + b.x, y: a.y + b.y };
}

function sub(a: Vec2, b: Vec2): Vec2 {
  return { x: a.x - b.x, y: a.y - b.y };
}

function perpDistToLine(pt: Vec2, a: Vec2, b: Vec2): number {
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const len = Math.hypot(dx, dy);
  if (len < EPS) return dist(pt, a);
  return Math.abs(dy * pt.x - dx * pt.y + b.x * a.y - b.y * a.x) / len;
}

/** Ramer-Douglas-Peucker polyline simplification. */
export function rdpSimplify(points: Vec2[], tolerance: number): Vec2[] {
  if (points.length <= 2) return points.map((p) => ({ ...p }));
  let maxDist = 0;
  let index = 0;
  const last = points.length - 1;
  for (let i = 1; i < last; i++) {
    const d = perpDistToLine(points[i], points[0], points[last]);
    if (d > maxDist) {
      maxDist = d;
      index = i;
    }
  }
  if (maxDist > tolerance) {
    const left = rdpSimplify(points.slice(0, index + 1), tolerance);
    const right = rdpSimplify(points.slice(index), tolerance);
    return [...left.slice(0, -1), ...right];
  }
  return [{ ...points[0] }, { ...points[last] }];
}

function dedupeSamples(samples: Vec2[], minStep = 1.5): Vec2[] {
  if (samples.length === 0) return [];
  const out: Vec2[] = [{ ...samples[0] }];
  for (let i = 1; i < samples.length; i++) {
    const prev = out[out.length - 1];
    const cur = samples[i];
    if (i === samples.length - 1 || dist(prev, cur) >= minStep) {
      if (dist(prev, cur) > 1e-4) out.push({ ...cur });
    }
  }
  return out;
}

function chordLengthParameterize(pts: Vec2[], first: number, last: number): number[] {
  const u = new Array<number>(last - first + 1);
  u[0] = 0;
  for (let i = first + 1; i <= last; i++) {
    u[i - first] = u[i - first - 1] + dist(pts[i], pts[i - 1]);
  }
  const total = u[u.length - 1] || 1;
  for (let i = 1; i < u.length; i++) {
    u[i] /= total;
  }
  return u;
}

function computeLeftTangent(pts: Vec2[], end: number): Vec2 {
  const next = Math.min(pts.length - 1, end + 1);
  return normalize(sub(pts[next], pts[end]));
}

function computeRightTangent(pts: Vec2[], end: number): Vec2 {
  const prev = Math.max(0, end - 1);
  return normalize(sub(pts[prev], pts[end]));
}

function computeCenterTangent(pts: Vec2[], center: number): Vec2 {
  const v1 = sub(pts[center - 1], pts[center]);
  const v2 = sub(pts[center], pts[center + 1]);
  return normalize({ x: (v1.x + v2.x) / 2, y: (v1.y + v2.y) / 2 });
}

function generateBezier(pts: Vec2[], first: number, last: number, uPrime: number[], tHat1: Vec2, tHat2: Vec2): CubicSeg {
  const nPts = last - first + 1;
  const A: Array<[Vec2, Vec2]> = new Array(nPts);
  for (let i = 0; i < nPts; i++) {
    const u = uPrime[i];
    const omt = 1 - u;
    const b1 = 3 * omt * omt * u;
    const b2 = 3 * omt * u * u;
    A[i] = [scale(tHat1, b1), scale(tHat2, b2)];
  }

  let c00 = 0, c01 = 0, c11 = 0, x0 = 0, x1 = 0;
  for (let i = 0; i < nPts; i++) {
    const u = uPrime[i];
    const omt = 1 - u;
    const b0 = omt * omt * omt;
    const b1 = 3 * omt * omt * u;
    const b2 = 3 * omt * u * u;
    const b3 = u * u * u;

    c00 += dot(A[i][0], A[i][0]);
    c01 += dot(A[i][0], A[i][1]);
    c11 += dot(A[i][1], A[i][1]);

    const tmp = sub(
      pts[first + i],
      add(
        add(scale(pts[first], b0), scale(pts[first], b1)),
        add(scale(pts[last], b2), scale(pts[last], b3)),
      ),
    );
    x0 += dot(A[i][0], tmp);
    x1 += dot(A[i][1], tmp);
  }

  const detC0C1 = c00 * c11 - c01 * c01;
  let alphaL = 0;
  let alphaR = 0;
  if (Math.abs(detC0C1) > 1e-10) {
    alphaL = (x0 * c11 - x1 * c01) / detC0C1;
    alphaR = (c00 * x1 - c01 * x0) / detC0C1;
  }

  const segLength = dist(pts[last], pts[first]);
  const minAlpha = 1e-6 * segLength;
  if (alphaL < minAlpha || alphaR < minAlpha) {
    const chord = segLength / 3;
    return [
      { ...pts[first] },
      add(pts[first], scale(tHat1, chord)),
      add(pts[last], scale(tHat2, chord)),
      { ...pts[last] },
    ];
  }

  return [
    { ...pts[first] },
    add(pts[first], scale(tHat1, alphaL)),
    add(pts[last], scale(tHat2, alphaR)),
    { ...pts[last] },
  ];
}

function newtonRaphsonRootFind(bez: CubicSeg, pt: Vec2, u: number): number {
  const qU = evalCubic(bez[0], bez[1], bez[2], bez[3], u);
  const q1 = evalCubicDerivative(bez[0], bez[1], bez[2], bez[3], u);
  const u2 = 1 - u;
  const q2 = {
    x: 6 * u2 * (bez[2].x - 2 * bez[1].x + bez[0].x) + 6 * u * (bez[3].x - 2 * bez[2].x + bez[1].x),
    y: 6 * u2 * (bez[2].y - 2 * bez[1].y + bez[0].y) + 6 * u * (bez[3].y - 2 * bez[2].y + bez[1].y),
  };
  const diff = sub(qU, pt);
  const num = diff.x * q1.x + diff.y * q1.y;
  const den = q1.x * q1.x + q1.y * q1.y + diff.x * q2.x + diff.y * q2.y;
  if (Math.abs(den) < 1e-10) return u;
  return u - num / den;
}

function reparameterize(pts: Vec2[], first: number, last: number, u: number[], bez: CubicSeg): number[] {
  const out = new Array<number>(last - first + 1);
  for (let i = first; i <= last; i++) {
    out[i - first] = newtonRaphsonRootFind(bez, pts[i], u[i - first]);
  }
  return out;
}

function computeMaxError(pts: Vec2[], first: number, last: number, bez: CubicSeg, u: number[]): { maxErr: number; splitPoint: number } {
  let maxDistSq = 0;
  let splitPoint = Math.floor((last - first + 1) / 2) + first;
  for (let i = first + 1; i < last; i++) {
    const p = evalCubic(bez[0], bez[1], bez[2], bez[3], u[i - first]);
    const dx = p.x - pts[i].x;
    const dy = p.y - pts[i].y;
    const d2 = dx * dx + dy * dy;
    if (d2 >= maxDistSq) {
      maxDistSq = d2;
      splitPoint = i;
    }
  }
  return { maxErr: maxDistSq, splitPoint };
}

function fitCubicRange(
  pts: Vec2[],
  first: number,
  last: number,
  tHat1: Vec2,
  tHat2: Vec2,
  errorSq: number,
  outSegs: CubicSeg[],
): void {
  const nPts = last - first + 1;
  if (nPts === 2) {
    const d = dist(pts[last], pts[first]) / 3;
    outSegs.push([
      { ...pts[first] },
      add(pts[first], scale(tHat1, d)),
      add(pts[last], scale(tHat2, d)),
      { ...pts[last] },
    ]);
    return;
  }

  let u = chordLengthParameterize(pts, first, last);
  let bez = generateBezier(pts, first, last, u, tHat1, tHat2);
  let { maxErr, splitPoint } = computeMaxError(pts, first, last, bez, u);

  if (maxErr < errorSq) {
    outSegs.push(bez);
    return;
  }

  const iterErrSq = errorSq * 4;
  if (maxErr < iterErrSq) {
    for (let iter = 0; iter < 4; iter++) {
      const uPrime = reparameterize(pts, first, last, u, bez);
      bez = generateBezier(pts, first, last, uPrime, tHat1, tHat2);
      const res = computeMaxError(pts, first, last, bez, uPrime);
      if (res.maxErr < errorSq) {
        outSegs.push(bez);
        return;
      }
      u = uPrime;
      splitPoint = res.splitPoint;
    }
  }

  const tHatCenter = computeCenterTangent(pts, splitPoint);
  fitCubicRange(pts, first, splitPoint, tHat1, tHatCenter, errorSq, outSegs);
  fitCubicRange(pts, splitPoint, last, scale(tHatCenter, -1), tHat2, errorSq, outSegs);
}

/**
 * Fits minimal cubic Bezier segments to a polyline using Philip Schneider's curve-fitting algorithm.
 */
export function fitCurves(points: Vec2[], maxError = 2.5): CubicSeg[] {
  if (points.length < 2) return [];
  const tHat1 = computeLeftTangent(points, 0);
  const tHat2 = computeRightTangent(points, points.length - 1);
  const segs: CubicSeg[] = [];
  fitCubicRange(points, 0, points.length - 1, tHat1, tHat2, maxError * maxError, segs);
  return segs;
}

/**
 * Cleans up raw Pencil pointer samples into a smooth editable `VectorSubpath`.
 */
export function simplifyPencilStroke(
  samples: Vec2[],
  opts: { tolerance?: number; closeThreshold?: number } = {},
): VectorSubpath {
  const tolerance = opts.tolerance ?? 2.5;
  const deduped = dedupeSamples(samples, 1.5);
  if (deduped.length === 0) return { points: [], closed: false };
  if (deduped.length === 1) {
    return {
      closed: false,
      points: [{ x: deduped[0].x, y: deduped[0].y, inDx: 0, inDy: 0, outDx: 0, outDy: 0, mode: "straight" }],
    };
  }

  // Light pre-decimation removes hand-tremor jitter without losing curve inflection points
  const pre = deduped.length > 4 ? rdpSimplify(deduped, Math.max(0.4, tolerance * 0.25)) : deduped;
  const segs = fitCurves(pre, tolerance);
  if (segs.length === 0) {
    return {
      closed: false,
      points: pre.map((p) => ({ x: p.x, y: p.y, inDx: 0, inDy: 0, outDx: 0, outDy: 0, mode: "straight" })),
    };
  }

  const points: AnchorPoint[] = [];
  for (let i = 0; i < segs.length; i++) {
    const seg = segs[i];
    if (i === 0) {
      points.push({
        x: seg[0].x,
        y: seg[0].y,
        inDx: 0,
        inDy: 0,
        outDx: seg[1].x - seg[0].x,
        outDy: seg[1].y - seg[0].y,
        mode: "independent",
      });
    } else {
      const prev = points[points.length - 1];
      prev.outDx = seg[1].x - prev.x;
      prev.outDy = seg[1].y - prev.y;
    }
    const lastPt: AnchorPoint = {
      x: seg[3].x,
      y: seg[3].y,
      inDx: seg[2].x - seg[3].x,
      inDy: seg[2].y - seg[3].y,
      outDx: 0,
      outDy: 0,
      mode: "independent",
    };
    points.push(lastPt);
  }

  let closed = false;
  const closeThreshold = opts.closeThreshold ?? 0;
  if (closeThreshold > 0 && points.length >= 3 && dist(points[0], points[points.length - 1]) <= closeThreshold) {
    const last = points.pop()!;
    points[0].inDx = last.inDx;
    points[0].inDy = last.inDy;
    closed = true;
  }

  for (const pt of points) {
    pt.mode = inferPointMode(pt);
  }
  return { points, closed };
}
