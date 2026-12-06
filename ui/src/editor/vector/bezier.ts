// Pure cubic Bezier & Sketch point-mode geometry math.
import type { AnchorPoint, CubicSeg, PointMode, Vec2 } from "./types.ts";

const EPS = 1e-6;

export function dist2(a: Vec2, b: Vec2): number {
  const dx = a.x - b.x;
  const dy = a.y - b.y;
  return dx * dx + dy * dy;
}

export function dist(a: Vec2, b: Vec2): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

export function clamp(v: number, lo: number, hi: number): number {
  return v < lo ? lo : v > hi ? hi : v;
}

export function evalCubic(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2, t: number): Vec2 {
  const u = 1 - t;
  const uu = u * u;
  const tt = t * t;
  const uuu = uu * u;
  const ttt = tt * t;
  return {
    x: uuu * p0.x + 3 * uu * t * p1.x + 3 * u * tt * p2.x + ttt * p3.x,
    y: uuu * p0.y + 3 * uu * t * p1.y + 3 * u * tt * p2.y + ttt * p3.y,
  };
}

export function evalCubicDerivative(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2, t: number): Vec2 {
  const u = 1 - t;
  return {
    x: 3 * u * u * (p1.x - p0.x) + 6 * u * t * (p2.x - p1.x) + 3 * t * t * (p3.x - p2.x),
    y: 3 * u * u * (p1.y - p0.y) + 6 * u * t * (p2.y - p1.y) + 3 * t * t * (p3.y - p2.y),
  };
}

/** De Casteljau subdivision of a cubic Bezier at parameter t in [0, 1]. */
export function splitCubicAt(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2, t: number): [CubicSeg, CubicSeg] {
  const tc = clamp(t, 0, 1);
  const lerp = (a: Vec2, b: Vec2): Vec2 => ({ x: a.x + (b.x - a.x) * tc, y: a.y + (b.y - a.y) * tc });
  const q0 = lerp(p0, p1);
  const q1 = lerp(p1, p2);
  const q2 = lerp(p2, p3);
  const r0 = lerp(q0, q1);
  const r1 = lerp(q1, q2);
  const s = lerp(r0, r1);
  return [
    [p0, q0, r0, s],
    [s, r1, q2, p3],
  ];
}

function solveQuadraticExtrema(c0: number, c1: number, c2: number, c3: number): number[] {
  // B'(t) = 3 * (a*t^2 + b*t + c)
  const a = -c0 + 3 * c1 - 3 * c2 + c3;
  const b = 2 * (c0 - 2 * c1 + c2);
  const c = c1 - c0;
  const ts: number[] = [0, 1];
  if (Math.abs(a) < EPS) {
    if (Math.abs(b) > EPS) {
      const t = -c / b;
      if (t > 0 && t < 1) ts.push(t);
    }
    return ts;
  }
  const disc = b * b - 4 * a * c;
  if (disc >= 0) {
    const sq = Math.sqrt(disc);
    const t1 = (-b - sq) / (2 * a);
    const t2 = (-b + sq) / (2 * a);
    if (t1 > 0 && t1 < 1) ts.push(t1);
    if (t2 > 0 && t2 < 1) ts.push(t2);
  }
  return ts;
}

/** Exact tight bounding box of a cubic Bezier segment. */
export function cubicBounds(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2): { minX: number; minY: number; maxX: number; maxY: number } {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  const tx = solveQuadraticExtrema(p0.x, p1.x, p2.x, p3.x);
  const ty = solveQuadraticExtrema(p0.y, p1.y, p2.y, p3.y);
  for (const t of tx) {
    const pt = evalCubic(p0, p1, p2, p3, t);
    if (pt.x < minX) minX = pt.x;
    if (pt.x > maxX) maxX = pt.x;
  }
  for (const t of ty) {
    const pt = evalCubic(p0, p1, p2, p3, t);
    if (pt.y < minY) minY = pt.y;
    if (pt.y > maxY) maxY = pt.y;
  }
  return { minX, minY, maxX, maxY };
}

export function closestPointOnLine(p0: Vec2, p1: Vec2, target: Vec2): { t: number; point: Vec2; dist: number } {
  const dx = p1.x - p0.x;
  const dy = p1.y - p0.y;
  const lenSq = dx * dx + dy * dy;
  const t = lenSq < EPS ? 0 : clamp(((target.x - p0.x) * dx + (target.y - p0.y) * dy) / lenSq, 0, 1);
  const point = { x: p0.x + dx * t, y: p0.y + dy * t };
  return { t, point, dist: dist(point, target) };
}

/** Closest point on a cubic Bezier using coarse LUT + local refinement. */
export function closestPointOnCubic(p0: Vec2, p1: Vec2, p2: Vec2, p3: Vec2, target: Vec2): { t: number; point: Vec2; dist: number } {
  const STEPS = 24;
  let bestT = 0;
  let bestD2 = Infinity;
  for (let i = 0; i <= STEPS; i++) {
    const t = i / STEPS;
    const d2 = dist2(evalCubic(p0, p1, p2, p3, t), target);
    if (d2 < bestD2) {
      bestD2 = d2;
      bestT = t;
    }
  }
  // Golden-section style narrowing around bestT
  let lo = clamp(bestT - 1 / STEPS, 0, 1);
  let hi = clamp(bestT + 1 / STEPS, 0, 1);
  for (let iter = 0; iter < 18; iter++) {
    const m1 = lo + (hi - lo) * 0.381966;
    const m2 = lo + (hi - lo) * 0.618034;
    const d1 = dist2(evalCubic(p0, p1, p2, p3, m1), target);
    const d2 = dist2(evalCubic(p0, p1, p2, p3, m2), target);
    if (d1 < d2) {
      hi = m2;
      if (d1 < bestD2) { bestD2 = d1; bestT = m1; }
    } else {
      lo = m1;
      if (d2 < bestD2) { bestD2 = d2; bestT = m2; }
    }
  }
  const point = evalCubic(p0, p1, p2, p3, bestT);
  return { t: bestT, point, dist: Math.sqrt(bestD2) };
}

export function isSegmentLine(a: AnchorPoint, b: AnchorPoint): boolean {
  return Math.abs(a.outDx) < EPS && Math.abs(a.outDy) < EPS && Math.abs(b.inDx) < EPS && Math.abs(b.inDy) < EPS;
}

export function segmentFromAnchors(a: AnchorPoint, b: AnchorPoint): { isLine: boolean; p0: Vec2; p1: Vec2; p2: Vec2; p3: Vec2 } {
  const p0 = { x: a.x, y: a.y };
  const p3 = { x: b.x, y: b.y };
  const isLine = isSegmentLine(a, b);
  return {
    isLine,
    p0,
    p1: isLine ? p0 : { x: a.x + a.outDx, y: a.y + a.outDy },
    p2: isLine ? p3 : { x: b.x + b.inDx, y: b.y + b.inDy },
    p3,
  };
}

/**
 * Computes updated outgoing handle (on a) and incoming handle (on b) when bending a segment
 * so the point at parameter t shifts by (deltaX, deltaY). Used for Sketch-style Cmd-drag bending.
 */
export function bendSegmentHandles(
  a: AnchorPoint,
  b: AnchorPoint,
  t: number,
  deltaX: number,
  deltaY: number,
): { outDx: number; outDy: number; inDx: number; inDy: number } {
  const tc = clamp(t, 0.08, 0.92);
  const u = 1 - tc;
  // Base handles (if straight, seed handles 1/3 along chord first? No, delta directly creates/offsets handles weighted by basis)
  const b1 = 3 * u * u * tc;
  const b2 = 3 * u * tc * tc;
  const denom = b1 * b1 + b2 * b2;
  const w1 = denom > EPS ? b1 / denom : 0.5;
  const w2 = denom > EPS ? b2 / denom : 0.5;
  return {
    outDx: a.outDx + deltaX * w1,
    outDy: a.outDy + deltaY * w1,
    inDx: b.inDx + deltaX * w2,
    inDy: b.inDy + deltaY * w2,
  };
}

/**
 * Updates a handle offset on `pt` while enforcing Sketch point-mode rules.
 * - `straight` + dragging a handle upgrades to `independent` (if a corner) or keeps it independent.
 * - `mirrored`: opposite handle has equal length and opposite direction.
 * - `asymmetric` (Mirror Angle): opposite handle keeps its length and flips direction to 180 deg.
 * - `independent`: moves only the dragged handle.
 */
export function applyPointModeConstraint(
  pt: AnchorPoint,
  side: "in" | "out",
  dx: number,
  dy: number,
  breakToIndependent = false,
): AnchorPoint {
  const next: AnchorPoint = { ...pt };
  if (side === "in") {
    next.inDx = dx;
    next.inDy = dy;
  } else {
    next.outDx = dx;
    next.outDy = dy;
  }
  if (breakToIndependent) {
    next.mode = "independent";
    return next;
  }
  if (next.mode === "straight") {
    next.mode = "independent";
    return next;
  }
  if (next.mode === "mirrored") {
    if (side === "in") {
      next.outDx = -dx;
      next.outDy = -dy;
    } else {
      next.inDx = -dx;
      next.inDy = -dy;
    }
    return next;
  }
  if (next.mode === "asymmetric") {
    const dragLen = Math.hypot(dx, dy);
    if (dragLen > EPS) {
      const ux = -dx / dragLen;
      const uy = -dy / dragLen;
      if (side === "in") {
        const oppLen = Math.hypot(next.outDx, next.outDy);
        next.outDx = ux * oppLen;
        next.outDy = uy * oppLen;
      } else {
        const oppLen = Math.hypot(next.inDx, next.inDy);
        next.inDx = ux * oppLen;
        next.inDy = uy * oppLen;
      }
    }
    return next;
  }
  return next;
}

/** Switches an anchor to one of the 4 Sketch point modes, synthesizing handles smoothly if needed. */
export function setPointMode(
  pt: AnchorPoint,
  mode: PointMode,
  prevPt?: AnchorPoint | null,
  nextPt?: AnchorPoint | null,
): AnchorPoint {
  const out: AnchorPoint = { ...pt, mode };
  if (mode === "straight") {
    out.inDx = 0;
    out.inDy = 0;
    out.outDx = 0;
    out.outDy = 0;
    return out;
  }
  if (mode === "independent") {
    return out;
  }
  const inLen = Math.hypot(out.inDx, out.inDy);
  const outLen = Math.hypot(out.outDx, out.outDy);
  // If both handles are currently zero, synthesize clean tangent handles from neighbors
  if (inLen < EPS && outLen < EPS) {
    let tx = 1, ty = 0;
    if (prevPt && nextPt) {
      tx = nextPt.x - prevPt.x;
      ty = nextPt.y - prevPt.y;
    } else if (nextPt) {
      tx = nextPt.x - pt.x;
      ty = nextPt.y - pt.y;
    } else if (prevPt) {
      tx = pt.x - prevPt.x;
      ty = pt.y - prevPt.y;
    }
    const tLen = Math.hypot(tx, ty);
    const defaultLen = prevPt && nextPt
      ? clamp(Math.min(dist(pt, prevPt), dist(pt, nextPt)) * 0.35, 8, 48)
      : 24;
    if (tLen > EPS) {
      const ux = tx / tLen;
      const uy = ty / tLen;
      out.outDx = ux * defaultLen;
      out.outDy = uy * defaultLen;
      out.inDx = -ux * defaultLen;
      out.inDy = -uy * defaultLen;
    } else {
      out.outDx = defaultLen;
      out.outDy = 0;
      out.inDx = -defaultLen;
      out.inDy = 0;
    }
    return out;
  }
  if (mode === "mirrored") {
    if (outLen >= inLen) {
      const len = (outLen + (inLen > EPS ? inLen : outLen)) / 2;
      const ux = out.outDx / outLen;
      const uy = out.outDy / outLen;
      out.outDx = ux * len;
      out.outDy = uy * len;
      out.inDx = -ux * len;
      out.inDy = -uy * len;
    } else {
      const len = (inLen + (outLen > EPS ? outLen : inLen)) / 2;
      const ux = out.inDx / inLen;
      const uy = out.inDy / inLen;
      out.inDx = ux * len;
      out.inDy = uy * len;
      out.outDx = -ux * len;
      out.outDy = -uy * len;
    }
    return out;
  }
  // mode === "asymmetric" (mirror angle, keep existing lengths or match primary if zero)
  if (outLen >= inLen) {
    const ux = out.outDx / outLen;
    const uy = out.outDy / outLen;
    const il = inLen > EPS ? inLen : outLen * 0.5;
    out.inDx = -ux * il;
    out.inDy = -uy * il;
  } else {
    const ux = out.inDx / inLen;
    const uy = out.inDy / inLen;
    const ol = outLen > EPS ? outLen : inLen * 0.5;
    out.outDx = -ux * ol;
    out.outDy = -uy * ol;
  }
  return out;
}

/** Constrains a point to 45-degree increments around `origin` (for Shift key). */
export function snapAngle45(origin: Vec2, target: Vec2): Vec2 {
  const dx = target.x - origin.x;
  const dy = target.y - origin.y;
  const r = Math.hypot(dx, dy);
  if (r < EPS) return { ...target };
  const angle = Math.round(Math.atan2(dy, dx) / (Math.PI / 4)) * (Math.PI / 4);
  return {
    x: origin.x + Math.cos(angle) * r,
    y: origin.y + Math.sin(angle) * r,
  };
}

export function snapHalfPixel(v: number, enabled: boolean): number {
  return enabled ? Math.round(v * 2) / 2 : v;
}
