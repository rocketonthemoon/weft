// SVG path `d` parser, serializer, bounds calculator, hit-testing, and primitive converters.
import type { AnchorPoint, BoundsBox, PointMode, SegmentHit, Vec2, VectorSubpath } from "./types.ts";
import { closestPointOnCubic, closestPointOnLine, cubicBounds, isSegmentLine, segmentFromAnchors, splitCubicAt } from "./bezier.ts";

const EPS = 1e-4;
const KAPPA = 0.5522847498307936; // 4 * (sqrt(2) - 1) / 3

export function makeStraightPoint(x: number, y: number): AnchorPoint {
  return { x, y, inDx: 0, inDy: 0, outDx: 0, outDy: 0, mode: "straight" };
}

export function inferPointMode(pt: Pick<AnchorPoint, "inDx" | "inDy" | "outDx" | "outDy">): PointMode {
  const inLen = Math.hypot(pt.inDx, pt.inDy);
  const outLen = Math.hypot(pt.outDx, pt.outDy);
  if (inLen < EPS && outLen < EPS) return "straight";
  if (inLen < EPS || outLen < EPS) return "independent";
  // Check collinearity & opposite direction
  const dot = (pt.inDx * pt.outDx + pt.inDy * pt.outDy) / (inLen * outLen);
  if (dot <= -0.998) {
    return Math.abs(inLen - outLen) < 0.05 ? "mirrored" : "asymmetric";
  }
  return "independent";
}

function finalizePointModes(subpaths: VectorSubpath[]): VectorSubpath[] {
  for (const sp of subpaths) {
    for (const pt of sp.points) {
      pt.mode = inferPointMode(pt);
    }
  }
  return subpaths;
}

/**
 * Converts an SVG elliptical arc endpoint parameterization to 1..4 cubic Bezier segments.
 * Implements the SVG 1.1 / SVG 2 F.6.5-F.6.6 conversion algorithm.
 */
function arcToCubicSegments(
  x1: number,
  y1: number,
  rxIn: number,
  ryIn: number,
  phiDeg: number,
  largeArc: boolean,
  sweep: boolean,
  x2: number,
  y2: number,
): Array<[Vec2, Vec2, Vec2]> {
  if (Math.hypot(x2 - x1, y2 - y1) < 1e-7) return [];
  let rx = Math.abs(rxIn);
  let ry = Math.abs(ryIn);
  if (rx < 1e-7 || ry < 1e-7) {
    return [[{ x: x1, y: y1 }, { x: x2, y: y2 }, { x: x2, y: y2 }]];
  }

  const phi = (phiDeg * Math.PI) / 180;
  const cosPhi = Math.cos(phi);
  const sinPhi = Math.sin(phi);

  const dx2 = (x1 - x2) / 2;
  const dy2 = (y1 - y2) / 2;
  const x1p = cosPhi * dx2 + sinPhi * dy2;
  const y1p = -sinPhi * dx2 + cosPhi * dy2;

  let rxSq = rx * rx;
  let rySq = ry * ry;
  const x1pSq = x1p * x1p;
  const y1pSq = y1p * y1p;

  const lambda = x1pSq / rxSq + y1pSq / rySq;
  if (lambda > 1) {
    const scale = Math.sqrt(lambda);
    rx *= scale;
    ry *= scale;
    rxSq = rx * rx;
    rySq = ry * ry;
  }

  const sign = largeArc === sweep ? -1 : 1;
  const num = Math.max(0, rxSq * rySq - rxSq * y1pSq - rySq * x1pSq);
  const den = rxSq * y1pSq + rySq * x1pSq;
  const coef = den < 1e-12 ? 0 : sign * Math.sqrt(num / den);

  const cxp = coef * ((rx * y1p) / ry);
  const cyp = coef * (-(ry * x1p) / rx);

  const cx = cosPhi * cxp - sinPhi * cyp + (x1 + x2) / 2;
  const cy = sinPhi * cxp + cosPhi * cyp + (y1 + y2) / 2;

  const vecAngle = (ux: number, uy: number, vx: number, vy: number): number => {
    const dot = ux * vx + uy * vy;
    const len = Math.hypot(ux, uy) * Math.hypot(vx, vy);
    const ratio = len < 1e-12 ? 1 : Math.max(-1, Math.min(1, dot / len));
    let ang = Math.acos(ratio);
    if (ux * vy - uy * vx < 0) ang = -ang;
    return ang;
  };

  const theta1 = vecAngle(1, 0, (x1p - cxp) / rx, (y1p - cyp) / ry);
  let dTheta = vecAngle((x1p - cxp) / rx, (y1p - cyp) / ry, (-x1p - cxp) / rx, (-y1p - cyp) / ry);
  if (!sweep && dTheta > 0) dTheta -= Math.PI * 2;
  if (sweep && dTheta < 0) dTheta += Math.PI * 2;

  const segCount = Math.max(1, Math.ceil(Math.abs(dTheta) / (Math.PI / 2)));
  const delta = dTheta / segCount;
  const alpha = (4 / 3) * Math.tan(delta / 4);

  const out: Array<[Vec2, Vec2, Vec2]> = [];
  for (let i = 0; i < segCount; i++) {
    const t1 = theta1 + i * delta;
    const t2 = theta1 + (i + 1) * delta;
    const cosT1 = Math.cos(t1), sinT1 = Math.sin(t1);
    const cosT2 = Math.cos(t2), sinT2 = Math.sin(t2);

    const e1x = cosT1 - alpha * sinT1;
    const e1y = sinT1 + alpha * cosT1;
    const e2x = cosT2 + alpha * sinT2;
    const e2y = sinT2 - alpha * cosT2;

    const mapPt = (px: number, py: number): Vec2 => ({
      x: cx + cosPhi * (rx * px) - sinPhi * (ry * py),
      y: cy + sinPhi * (rx * px) + cosPhi * (ry * py),
    });

    out.push([mapPt(e1x, e1y), mapPt(e2x, e2y), mapPt(cosT2, sinT2)]);
  }
  return out;
}

class PathReader {
  private i = 0;
  private readonly s: string;
  private readonly len: number;

  constructor(s: string) {
    this.s = s;
    this.len = s.length;
  }

  private skipSep(): void {
    while (this.i < this.len) {
      const ch = this.s.charCodeAt(this.i);
      if (ch === 32 || ch === 9 || ch === 10 || ch === 13 || ch === 44) {
        this.i++;
      } else {
        break;
      }
    }
  }

  hasMore(): boolean {
    this.skipSep();
    return this.i < this.len;
  }

  peekIsCommand(): boolean {
    this.skipSep();
    if (this.i >= this.len) return false;
    const ch = this.s[this.i];
    return /[a-zA-Z]/.test(ch);
  }

  readCommand(): string | null {
    this.skipSep();
    if (this.i >= this.len) return null;
    const ch = this.s[this.i];
    if (/[a-zA-Z]/.test(ch)) {
      this.i++;
      return ch;
    }
    return null;
  }

  readFlag(): number | null {
    this.skipSep();
    if (this.i >= this.len) return null;
    const ch = this.s[this.i];
    if (ch === "0" || ch === "1") {
      this.i++;
      return ch === "1" ? 1 : 0;
    }
    return null;
  }

  readNumber(): number | null {
    this.skipSep();
    if (this.i >= this.len) return null;
    const sub = this.s.slice(this.i);
    const m = /^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/.exec(sub);
    if (!m) return null;
    this.i += m[0].length;
    const n = Number(m[0]);
    return Number.isFinite(n) ? n : null;
  }
}

/** Parses any standard SVG `d` path string into editable `VectorSubpath[]`. */
export function parsePathD(d: string): VectorSubpath[] {
  const reader = new PathReader(d || "");
  const subpaths: VectorSubpath[] = [];
  let cx = 0;
  let cy = 0;
  let startX = 0;
  let startY = 0;
  let lastCmd = "";
  let prevCtrlX = 0;
  let prevCtrlY = 0;
  let activeCmd = "";

  const currentSp = (): VectorSubpath | undefined => subpaths[subpaths.length - 1];

  const pushSubpath = (x: number, y: number): VectorSubpath => {
    const sp: VectorSubpath = { points: [makeStraightPoint(x, y)], closed: false };
    subpaths.push(sp);
    cx = x;
    cy = y;
    startX = x;
    startY = y;
    return sp;
  };

  const appendCubic = (c1x: number, c1y: number, c2x: number, c2y: number, x: number, y: number) => {
    const sp = currentSp() ?? pushSubpath(cx, cy);
    const prev = sp.points[sp.points.length - 1];
    prev.outDx = c1x - prev.x;
    prev.outDy = c1y - prev.y;
    const pt = makeStraightPoint(x, y);
    pt.inDx = c2x - x;
    pt.inDy = c2y - y;
    sp.points.push(pt);
    cx = x;
    cy = y;
  };

  const appendLine = (x: number, y: number) => {
    const sp = currentSp() ?? pushSubpath(cx, cy);
    // Avoid zero-length trailing point if duplicate
    const prev = sp.points[sp.points.length - 1];
    if (Math.hypot(x - prev.x, y - prev.y) < 1e-6) {
      cx = x;
      cy = y;
      return;
    }
    sp.points.push(makeStraightPoint(x, y));
    cx = x;
    cy = y;
  };

  while (reader.hasMore()) {
    if (reader.peekIsCommand()) {
      activeCmd = reader.readCommand()!;
    } else if (!activeCmd) {
      break;
    }

    const rel = activeCmd === activeCmd.toLowerCase();
    const cmd = activeCmd.toUpperCase();

    if (cmd === "Z") {
      const sp = currentSp();
      if (sp && sp.points.length > 0) {
        sp.closed = true;
        // If last point duplicates first point, merge its in-handle into points[0] and remove duplicate
        if (sp.points.length > 1) {
          const first = sp.points[0];
          const last = sp.points[sp.points.length - 1];
          if (Math.hypot(last.x - first.x, last.y - first.y) < 1e-3) {
            first.inDx = last.inDx;
            first.inDy = last.inDy;
            sp.points.pop();
          }
        }
        cx = startX;
        cy = startY;
      }
      lastCmd = "Z";
      activeCmd = "";
      continue;
    }

    if (cmd === "M") {
      const nx = reader.readNumber();
      const ny = reader.readNumber();
      if (nx === null || ny === null) break;
      const x = rel ? cx + nx : nx;
      const y = rel ? cy + ny : ny;
      pushSubpath(x, y);
      lastCmd = "M";
      // Subsequent coordinate pairs after M are implicit L, after m are implicit l
      activeCmd = rel ? "l" : "L";
      continue;
    }

    if (cmd === "L") {
      const nx = reader.readNumber();
      const ny = reader.readNumber();
      if (nx === null || ny === null) break;
      appendLine(rel ? cx + nx : nx, rel ? cy + ny : ny);
      lastCmd = "L";
      continue;
    }

    if (cmd === "H") {
      const nx = reader.readNumber();
      if (nx === null) break;
      appendLine(rel ? cx + nx : nx, cy);
      lastCmd = "H";
      continue;
    }

    if (cmd === "V") {
      const ny = reader.readNumber();
      if (ny === null) break;
      appendLine(cx, rel ? cy + ny : ny);
      lastCmd = "V";
      continue;
    }

    if (cmd === "C") {
      const n1 = reader.readNumber(), n2 = reader.readNumber();
      const n3 = reader.readNumber(), n4 = reader.readNumber();
      const n5 = reader.readNumber(), n6 = reader.readNumber();
      if (n1 === null || n2 === null || n3 === null || n4 === null || n5 === null || n6 === null) break;
      const c1x = rel ? cx + n1 : n1, c1y = rel ? cy + n2 : n2;
      const c2x = rel ? cx + n3 : n3, c2y = rel ? cy + n4 : n4;
      const x = rel ? cx + n5 : n5, y = rel ? cy + n6 : n6;
      appendCubic(c1x, c1y, c2x, c2y, x, y);
      prevCtrlX = c2x;
      prevCtrlY = c2y;
      lastCmd = "C";
      continue;
    }

    if (cmd === "S") {
      const n3 = reader.readNumber(), n4 = reader.readNumber();
      const n5 = reader.readNumber(), n6 = reader.readNumber();
      if (n3 === null || n4 === null || n5 === null || n6 === null) break;
      const c1x = lastCmd === "C" || lastCmd === "S" ? 2 * cx - prevCtrlX : cx;
      const c1y = lastCmd === "C" || lastCmd === "S" ? 2 * cy - prevCtrlY : cy;
      const c2x = rel ? cx + n3 : n3, c2y = rel ? cy + n4 : n4;
      const x = rel ? cx + n5 : n5, y = rel ? cy + n6 : n6;
      appendCubic(c1x, c1y, c2x, c2y, x, y);
      prevCtrlX = c2x;
      prevCtrlY = c2y;
      lastCmd = "S";
      continue;
    }

    if (cmd === "Q") {
      const n1 = reader.readNumber(), n2 = reader.readNumber();
      const n3 = reader.readNumber(), n4 = reader.readNumber();
      if (n1 === null || n2 === null || n3 === null || n4 === null) break;
      const qx = rel ? cx + n1 : n1, qy = rel ? cy + n2 : n2;
      const x = rel ? cx + n3 : n3, y = rel ? cy + n4 : n4;
      // Degree elevation: quadratic (cx, q, x) -> cubic
      const c1x = cx + (2 / 3) * (qx - cx);
      const c1y = cy + (2 / 3) * (qy - cy);
      const c2x = x + (2 / 3) * (qx - x);
      const c2y = y + (2 / 3) * (qy - y);
      appendCubic(c1x, c1y, c2x, c2y, x, y);
      prevCtrlX = qx;
      prevCtrlY = qy;
      lastCmd = "Q";
      continue;
    }

    if (cmd === "T") {
      const n3 = reader.readNumber(), n4 = reader.readNumber();
      if (n3 === null || n4 === null) break;
      const qx = lastCmd === "Q" || lastCmd === "T" ? 2 * cx - prevCtrlX : cx;
      const qy = lastCmd === "Q" || lastCmd === "T" ? 2 * cy - prevCtrlY : cy;
      const x = rel ? cx + n3 : n3, y = rel ? cy + n4 : n4;
      const c1x = cx + (2 / 3) * (qx - cx);
      const c1y = cy + (2 / 3) * (qy - cy);
      const c2x = x + (2 / 3) * (qx - x);
      const c2y = y + (2 / 3) * (qy - y);
      appendCubic(c1x, c1y, c2x, c2y, x, y);
      prevCtrlX = qx;
      prevCtrlY = qy;
      lastCmd = "T";
      continue;
    }

    if (cmd === "A") {
      const rx = reader.readNumber();
      const ry = reader.readNumber();
      const rot = reader.readNumber();
      const large = reader.readFlag();
      const sweep = reader.readFlag();
      const nx = reader.readNumber();
      const ny = reader.readNumber();
      if (rx === null || ry === null || rot === null || large === null || sweep === null || nx === null || ny === null) break;
      const x = rel ? cx + nx : nx;
      const y = rel ? cy + ny : ny;
      const cubics = arcToCubicSegments(cx, cy, rx, ry, rot, large === 1, sweep === 1, x, y);
      for (const [c1, c2, end] of cubics) {
        appendCubic(c1.x, c1.y, c2.x, c2.y, end.x, end.y);
      }
      lastCmd = "A";
      continue;
    }

    // Unknown command token
    break;
  }

  return finalizePointModes(subpaths);
}

function fmtNum(v: number, precision = 2): string {
  const factor = Math.pow(10, precision);
  const rounded = Math.round(v * factor) / factor;
  const clean = Object.is(rounded, -0) ? 0 : rounded;
  return String(clean);
}

/** Serializes `VectorSubpath[]` back to minimal absolute SVG `d` syntax. */
export function serializePath(subpaths: VectorSubpath[], precision = 2): string {
  const parts: string[] = [];
  for (const sp of subpaths) {
    if (sp.points.length === 0) continue;
    const p0 = sp.points[0];
    parts.push(`M ${fmtNum(p0.x, precision)} ${fmtNum(p0.y, precision)}`);
    const segCount = sp.closed ? sp.points.length : sp.points.length - 1;
    for (let i = 0; i < segCount; i++) {
      const a = sp.points[i];
      const b = sp.points[(i + 1) % sp.points.length];
      const isClosing = sp.closed && i === sp.points.length - 1;
      if (isClosing && isSegmentLine(a, b)) {
        continue; // Z draws the closing line automatically
      }
      if (isSegmentLine(a, b)) {
        parts.push(`L ${fmtNum(b.x, precision)} ${fmtNum(b.y, precision)}`);
      } else {
        const c1x = a.x + a.outDx;
        const c1y = a.y + a.outDy;
        const c2x = b.x + b.inDx;
        const c2y = b.y + b.inDy;
        parts.push(
          `C ${fmtNum(c1x, precision)} ${fmtNum(c1y, precision)} ${fmtNum(c2x, precision)} ${fmtNum(c2y, precision)} ${fmtNum(b.x, precision)} ${fmtNum(b.y, precision)}`,
        );
      }
    }
    if (sp.closed) parts.push("Z");
  }
  return parts.join(" ");
}

/** Computes tight analytical bounds across all curves and anchors in `subpaths`. */
export function getPathBounds(subpaths: VectorSubpath[]): BoundsBox {
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  for (const sp of subpaths) {
    if (sp.points.length === 0) continue;
    if (sp.points.length === 1) {
      const p = sp.points[0];
      minX = Math.min(minX, p.x);
      minY = Math.min(minY, p.y);
      maxX = Math.max(maxX, p.x);
      maxY = Math.max(maxY, p.y);
      continue;
    }
    const segCount = sp.closed ? sp.points.length : sp.points.length - 1;
    for (let i = 0; i < segCount; i++) {
      const a = sp.points[i];
      const b = sp.points[(i + 1) % sp.points.length];
      const seg = segmentFromAnchors(a, b);
      if (seg.isLine) {
        minX = Math.min(minX, seg.p0.x, seg.p3.x);
        minY = Math.min(minY, seg.p0.y, seg.p3.y);
        maxX = Math.max(maxX, seg.p0.x, seg.p3.x);
        maxY = Math.max(maxY, seg.p0.y, seg.p3.y);
      } else {
        const bb = cubicBounds(seg.p0, seg.p1, seg.p2, seg.p3);
        minX = Math.min(minX, bb.minX);
        minY = Math.min(minY, bb.minY);
        maxX = Math.max(maxX, bb.maxX);
        maxY = Math.max(maxY, bb.maxY);
      }
    }
  }
  if (!Number.isFinite(minX)) {
    return { x: 0, y: 0, width: 0, height: 0, minX: 0, minY: 0, maxX: 0, maxY: 0 };
  }
  return {
    x: minX,
    y: minY,
    width: maxX - minX,
    height: maxY - minY,
    minX,
    minY,
    maxX,
    maxY,
  };
}

export function cloneSubpaths(subpaths: VectorSubpath[]): VectorSubpath[] {
  return subpaths.map((sp) => ({
    closed: sp.closed,
    points: sp.points.map((pt) => ({ ...pt })),
  }));
}

export function translateSubpaths(subpaths: VectorSubpath[], dx: number, dy: number): VectorSubpath[] {
  return subpaths.map((sp) => ({
    closed: sp.closed,
    points: sp.points.map((pt) => ({ ...pt, x: pt.x + dx, y: pt.y + dy })),
  }));
}

/**
 * Normalizes `subpaths` to start at `(pad, pad)` and returns tight `<svg>` viewBox & frame delta.
 * Ensures minimum 1x1 box for degenerate horizontal/vertical lines or single points.
 */
export function fitSubpathsToBox(
  subpaths: VectorSubpath[],
  pad = 0,
): { subpaths: VectorSubpath[]; box: BoundsBox; viewBox: string; offsetX: number; offsetY: number } {
  const b = getPathBounds(subpaths);
  const w = Math.max(1, b.width + pad * 2);
  const h = Math.max(1, b.height + pad * 2);
  const offsetX = b.minX - pad;
  const offsetY = b.minY - pad;
  const shifted = translateSubpaths(subpaths, -offsetX, -offsetY);
  const vw = Number(fmtNum(w, 2));
  const vh = Number(fmtNum(h, 2));
  return {
    subpaths: shifted,
    box: { x: offsetX, y: offsetY, width: vw, height: vh, minX: 0, minY: 0, maxX: vw, maxY: vh },
    viewBox: `0 0 ${vw} ${vh}`,
    offsetX,
    offsetY,
  };
}

export function splitSubpaths(subpaths: VectorSubpath[]): VectorSubpath[][] {
  return subpaths.filter((sp) => sp.points.length > 0).map((sp) => [{ closed: sp.closed, points: sp.points.map((pt) => ({ ...pt })) }]);
}

export function findClosestSegment(subpaths: VectorSubpath[], target: Vec2, maxDist = Infinity): SegmentHit | null {
  let best: SegmentHit | null = null;
  for (let si = 0; si < subpaths.length; si++) {
    const sp = subpaths[si];
    if (sp.points.length < 2) continue;
    const segCount = sp.closed ? sp.points.length : sp.points.length - 1;
    for (let i = 0; i < segCount; i++) {
      const a = sp.points[i];
      const b = sp.points[(i + 1) % sp.points.length];
      const seg = segmentFromAnchors(a, b);
      const hit = seg.isLine
        ? closestPointOnLine(seg.p0, seg.p3, target)
        : closestPointOnCubic(seg.p0, seg.p1, seg.p2, seg.p3, target);
      if (hit.dist <= maxDist && (!best || hit.dist < best.dist)) {
        best = {
          subpathIdx: si,
          segmentIdx: i,
          t: hit.t,
          x: hit.point.x,
          y: hit.point.y,
          dist: hit.dist,
        };
      }
    }
  }
  return best;
}

/** Inserts an anchor on segment `segmentIdx` of `subpathIdx` at `t` without altering the visual curve. */
export function insertPointOnSegment(
  subpaths: VectorSubpath[],
  subpathIdx: number,
  segmentIdx: number,
  t: number,
): { subpaths: VectorSubpath[]; pointIdx: number } {
  const next = cloneSubpaths(subpaths);
  const sp = next[subpathIdx];
  if (!sp || sp.points.length < 2) return { subpaths: next, pointIdx: 0 };
  const n = sp.points.length;
  const iA = segmentIdx % n;
  const iB = (segmentIdx + 1) % n;
  const a = sp.points[iA];
  const b = sp.points[iB];
  const seg = segmentFromAnchors(a, b);

  let inserted: AnchorPoint;
  if (seg.isLine) {
    const x = seg.p0.x + (seg.p3.x - seg.p0.x) * t;
    const y = seg.p0.y + (seg.p3.y - seg.p0.y) * t;
    inserted = makeStraightPoint(x, y);
  } else {
    const [left, right] = splitCubicAt(seg.p0, seg.p1, seg.p2, seg.p3, t);
    // Update outgoing handle on A and incoming handle on B
    a.outDx = left[1].x - a.x;
    a.outDy = left[1].y - a.y;
    a.mode = inferPointMode(a);

    b.inDx = right[2].x - b.x;
    b.inDy = right[2].y - b.y;
    b.mode = inferPointMode(b);

    const mid = left[3];
    inserted = {
      x: mid.x,
      y: mid.y,
      inDx: left[2].x - mid.x,
      inDy: left[2].y - mid.y,
      outDx: right[1].x - mid.x,
      outDy: right[1].y - mid.y,
      mode: "mirrored",
    };
    inserted.mode = inferPointMode(inserted);
  }

  const insertAt = iA + 1;
  sp.points.splice(insertAt, 0, inserted);
  return { subpaths: next, pointIdx: insertAt };
}

/** Deletes point `pointIdx` in `subpathIdx`. Drops subpaths that fall below 2 points (if closed) or 1 point. */
export function deletePoint(subpaths: VectorSubpath[], subpathIdx: number, pointIdx: number): VectorSubpath[] {
  const next = cloneSubpaths(subpaths);
  const sp = next[subpathIdx];
  if (!sp || pointIdx < 0 || pointIdx >= sp.points.length) return next;
  sp.points.splice(pointIdx, 1);
  if (sp.closed && sp.points.length < 3) sp.closed = false;
  if (sp.points.length === 0) next.splice(subpathIdx, 1);
  return next;
}

// --- Primitive to editable cubic VectorSubpath[] converters ---

export function lineToSubpaths(x1: number, y1: number, x2: number, y2: number): VectorSubpath[] {
  return [{ closed: false, points: [makeStraightPoint(x1, y1), makeStraightPoint(x2, y2)] }];
}

export function ellipseToSubpaths(cx: number, cy: number, rx: number, ry: number): VectorSubpath[] {
  const kx = rx * KAPPA;
  const ky = ry * KAPPA;
  return [{
    closed: true,
    points: [
      { x: cx, y: cy - ry, inDx: -kx, inDy: 0, outDx: kx, outDy: 0, mode: "mirrored" },
      { x: cx + rx, y: cy, inDx: 0, inDy: -ky, outDx: 0, outDy: ky, mode: "mirrored" },
      { x: cx, y: cy + ry, inDx: kx, inDy: 0, outDx: -kx, outDy: 0, mode: "mirrored" },
      { x: cx - rx, y: cy, inDx: 0, inDy: ky, outDx: 0, outDy: -ky, mode: "mirrored" },
    ],
  }];
}

export function rectToSubpaths(x: number, y: number, w: number, h: number, rxIn = 0, ryIn = 0): VectorSubpath[] {
  const rx = Math.max(0, Math.min(w / 2, rxIn));
  const ry = Math.max(0, Math.min(h / 2, ryIn || rxIn));
  if (rx < EPS || ry < EPS) {
    return [{
      closed: true,
      points: [
        makeStraightPoint(x, y),
        makeStraightPoint(x + w, y),
        makeStraightPoint(x + w, y + h),
        makeStraightPoint(x, y + h),
      ],
    }];
  }
  const kx = rx * KAPPA;
  const ky = ry * KAPPA;
  return [{
    closed: true,
    points: [
      { x: x + rx, y, inDx: -kx, inDy: 0, outDx: 0, outDy: 0, mode: "independent" },
      { x: x + w - rx, y, inDx: 0, inDy: 0, outDx: kx, outDy: 0, mode: "independent" },
      { x: x + w, y: y + ry, inDx: 0, inDy: -ky, outDx: 0, outDy: 0, mode: "independent" },
      { x: x + w, y: y + h - ry, inDx: 0, inDy: 0, outDx: 0, outDy: ky, mode: "independent" },
      { x: x + w - rx, y: y + h, inDx: kx, inDy: 0, outDx: 0, outDy: 0, mode: "independent" },
      { x: x + rx, y: y + h, inDx: 0, inDy: 0, outDx: -kx, outDy: 0, mode: "independent" },
      { x: x, y: y + h - ry, inDx: 0, inDy: ky, outDx: 0, outDy: 0, mode: "independent" },
      { x: x, y: y + ry, inDx: 0, inDy: 0, outDx: 0, outDy: -ky, mode: "independent" },
    ],
  }];
}

export function polygonToSubpaths(pointsAttr: string, closed: boolean): VectorSubpath[] {
  const nums = (pointsAttr || "").match(/[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/g);
  if (!nums || nums.length < 2) return [];
  const points: AnchorPoint[] = [];
  for (let i = 0; i + 1 < nums.length; i += 2) {
    points.push(makeStraightPoint(Number(nums[i]), Number(nums[i + 1])));
  }
  return points.length ? [{ closed, points }] : [];
}
