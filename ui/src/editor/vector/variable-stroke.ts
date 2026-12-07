// Pressure & mouse-velocity variable-width calligraphic stroke envelope generator (DOM-free).
import { clamp, dist } from "./bezier.ts";
import { inferPointMode } from "./path-codec.ts";
import { fitCurves } from "./simplify.ts";
import type { AnchorPoint, CubicSeg, Vec2, VectorSubpath } from "./types.ts";

export type StrokeSample = {
  x: number;
  y: number;
  /** Stylus pressure in [0, 1] when available, else ~0.5. */
  pressure: number;
  /** Timestamp in ms (performance.now() or event.timeStamp). */
  t: number;
  pointerType?: string;
};

export type VariableStrokeOpts = {
  baseWidth?: number;
  minRatio?: number;
  maxRatio?: number;
  taperEnds?: boolean;
  fitError?: number;
};

const KAPPA = 0.5522847498;
const EPS = 1e-6;

/**
 * Resamples raw pointer samples along arc length and computes smoothed radii for both stylus
 * pressure and mouse/trackpad velocity + end-taper simulation.
 */
export function computeStrokePointsWithRadii(
  rawSamples: StrokeSample[],
  opts: VariableStrokeOpts = {},
): Array<{ x: number; y: number; r: number }> {
  if (rawSamples.length === 0) return [];
  const baseWidth = Math.max(1, opts.baseWidth ?? 8);
  const minRatio = clamp(opts.minRatio ?? 0.22, 0.05, 1);
  const maxRatio = clamp(opts.maxRatio ?? 1.25, 1, 2.5);
  const taperEnds = opts.taperEnds ?? true;

  // Dedupe tiny jitters while keeping endpoints and velocity signal intact.
  const clean: StrokeSample[] = [rawSamples[0]];
  for (let i = 1; i < rawSamples.length; i++) {
    const prev = clean[clean.length - 1];
    const cur = rawSamples[i];
    if (i === rawSamples.length - 1 || dist(prev, cur) >= 1.5) {
      if (dist(prev, cur) > 1e-3 || i === rawSamples.length - 1) clean.push(cur);
    }
  }
  if (clean.length < 2) {
    return [{ x: clean[0].x, y: clean[0].y, r: baseWidth * 0.5 }];
  }

  const hasVaryingPressure = clean.some(
    (s) => s.pointerType === "pen" || (s.pressure > 0 && s.pressure < 1 && Math.abs(s.pressure - 0.5) > 0.04),
  );

  // Arc-length table for end-taper modulation.
  const cumLen = new Array<number>(clean.length);
  cumLen[0] = 0;
  for (let i = 1; i < clean.length; i++) {
    cumLen[i] = cumLen[i - 1] + dist(clean[i - 1], clean[i]);
  }
  const totalLen = Math.max(EPS, cumLen[clean.length - 1]);

  const rawRadii = new Array<number>(clean.length);
  for (let i = 0; i < clean.length; i++) {
    const s = clean[i];
    let ratio: number;
    if (hasVaryingPressure) {
      const p = clamp(s.pressure || 0.5, 0.05, 1);
      ratio = minRatio + (maxRatio - minRatio) * Math.pow(p, 0.85);
    } else {
      const prev = clean[Math.max(0, i - 1)];
      const next = clean[Math.min(clean.length - 1, i + 1)];
      const ds = dist(prev, next);
      const dt = Math.max(4, next.t - prev.t || 16);
      const speed = ds / dt; // px per ms; ~0.1 slow, ~1.5+ fast flick
      ratio = clamp(1.08 - speed * 0.42, minRatio, 1.08);
    }
    if (taperEnds && totalLen > 12) {
      const u = cumLen[i] / totalLen;
      const taperDist = Math.min(0.16, 18 / totalLen);
      if (u < taperDist) {
        const k = clamp(u / Math.max(EPS, taperDist), 0, 1);
        ratio *= 0.35 + 0.65 * Math.sin((k * Math.PI) / 2);
      } else if (1 - u < taperDist) {
        const k = clamp((1 - u) / Math.max(EPS, taperDist), 0, 1);
        ratio *= 0.35 + 0.65 * Math.sin((k * Math.PI) / 2);
      }
    }
    rawRadii[i] = Math.max(0.45, (baseWidth * 0.5) * ratio);
  }

  // Forward-backward exponential smoothing so radius transitions are organic.
  const fwd = [...rawRadii];
  for (let i = 1; i < fwd.length; i++) fwd[i] = fwd[i - 1] * 0.62 + rawRadii[i] * 0.38;
  const smooth = [...fwd];
  for (let i = smooth.length - 2; i >= 0; i--) smooth[i] = smooth[i + 1] * 0.55 + fwd[i] * 0.45;

  return clean.map((s, i) => ({ x: s.x, y: s.y, r: smooth[i] }));
}

function unitTangentAt(pts: Array<{ x: number; y: number }>, idx: number): Vec2 {
  const prev = pts[Math.max(0, idx - 1)];
  const next = pts[Math.min(pts.length - 1, idx + 1)];
  let dx = next.x - prev.x;
  let dy = next.y - prev.y;
  let len = Math.hypot(dx, dy);
  if (len < EPS && idx > 0) {
    dx = pts[idx].x - pts[0].x;
    dy = pts[idx].y - pts[0].y;
    len = Math.hypot(dx, dy);
  }
  if (len < EPS) return { x: 1, y: 0 };
  return { x: dx / len, y: dy / len };
}

function appendCurves(points: AnchorPoint[], segs: CubicSeg[]) {
  for (let i = 0; i < segs.length; i++) {
    const seg = segs[i];
    const last = points[points.length - 1];
    if (!last || dist(last, seg[0]) > 0.05) {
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
      last.outDx = seg[1].x - last.x;
      last.outDy = seg[1].y - last.y;
    }
    points.push({
      x: seg[3].x,
      y: seg[3].y,
      inDx: seg[2].x - seg[3].x,
      inDy: seg[2].y - seg[3].y,
      outDx: 0,
      outDy: 0,
      mode: "independent",
    });
  }
}

/**
 * Converts raw pointer samples into an editable closed cubic Bezier ribbon (`VectorSubpath`)
 * whose width follows stylus pressure or mouse speed/taper.
 */
export function buildVariableWidthSubpath(
  rawSamples: StrokeSample[],
  opts: VariableStrokeOpts = {},
): VectorSubpath | null {
  const spine = computeStrokePointsWithRadii(rawSamples, opts);
  if (spine.length < 2) return null;

  let spineLen = 0;
  for (let i = 1; i < spine.length; i++) spineLen += dist(spine[i - 1], spine[i]);
  if (spineLen < 1) return null;

  const leftPts: Vec2[] = [];
  const rightPts: Vec2[] = [];
  for (let i = 0; i < spine.length; i++) {
    const t = unitTangentAt(spine, i);
    const nx = -t.y;
    const ny = t.x;
    const { x, y, r } = spine[i];
    leftPts.push({ x: x + nx * r, y: y + ny * r });
    rightPts.push({ x: x - nx * r, y: y - ny * r });
  }

  const fitErr = Math.max(0.6, opts.fitError ?? 1.4);
  const leftSegs = fitCurves(leftPts, fitErr);
  const rightRev = [...rightPts].reverse();
  const rightSegs = fitCurves(rightRev, fitErr);
  if (leftSegs.length === 0 || rightSegs.length === 0) return null;

  const points: AnchorPoint[] = [];
  appendCurves(points, leftSegs);

  // Semicircular endcap from leftEnd -> endTip -> rightEnd.
  const tEnd = unitTangentAt(spine, spine.length - 1);
  const endCenter = spine[spine.length - 1];
  const rEnd = endCenter.r;
  const endTip = { x: endCenter.x + tEnd.x * rEnd, y: endCenter.y + tEnd.y * rEnd };
  const leftEnd = points[points.length - 1];
  leftEnd.outDx = tEnd.x * rEnd * KAPPA;
  leftEnd.outDy = tEnd.y * rEnd * KAPPA;
  points.push({
    x: endTip.x,
    y: endTip.y,
    inDx: -tEnd.y * rEnd * KAPPA,
    inDy: tEnd.x * rEnd * KAPPA,
    outDx: tEnd.y * rEnd * KAPPA,
    outDy: -tEnd.x * rEnd * KAPPA,
    mode: "mirrored",
  });
  const rightStart = rightSegs[0][0];
  points.push({
    x: rightStart.x,
    y: rightStart.y,
    inDx: tEnd.x * rEnd * KAPPA,
    inDy: tEnd.y * rEnd * KAPPA,
    outDx: rightSegs[0][1].x - rightStart.x,
    outDy: rightSegs[0][1].y - rightStart.y,
    mode: "independent",
  });

  appendCurves(points, rightSegs);

  // Semicircular start cap from rightStart (at spine[0]) -> startTip -> points[0].
  const tStart = unitTangentAt(spine, 0);
  const startCenter = spine[0];
  const rStart = startCenter.r;
  const startTip = { x: startCenter.x - tStart.x * rStart, y: startCenter.y - tStart.y * rStart };
  const rightEnd = points[points.length - 1];
  rightEnd.outDx = -tStart.x * rStart * KAPPA;
  rightEnd.outDy = -tStart.y * rStart * KAPPA;
  points.push({
    x: startTip.x,
    y: startTip.y,
    inDx: tStart.y * rStart * KAPPA,
    inDy: -tStart.x * rStart * KAPPA,
    outDx: -tStart.y * rStart * KAPPA,
    outDy: tStart.x * rStart * KAPPA,
    mode: "mirrored",
  });
  points[0].inDx = -tStart.x * rStart * KAPPA;
  points[0].inDy = -tStart.y * rStart * KAPPA;

  for (const pt of points) {
    pt.mode = inferPointMode(pt);
  }
  return { points, closed: true };
}
