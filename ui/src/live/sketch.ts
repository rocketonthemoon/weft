// Pure geometry, SVG Bézier path generation, normalization, history stack, and PNG compositing
// for freehand red sketches drawn over selected area marks. Zero DOM type dependencies so Node tests
// and browser UI share the exact same implementation.

/** The one sketch ink: red, bordered by a translucent white halo so it reads on any page. */
export const SKETCH_INK = "#ef4444";
export const SKETCH_HALO = "rgba(255, 255, 255, 0.8)";

/** Bounded caps so freehand strokes stay compact in IPC, drafts, and rendered SVG/PNG. */
export const MAX_SKETCH_STROKES = 40;
export const MAX_SKETCH_POINTS = 400;
export const MAX_SKETCH_TOTAL_POINTS = 4000;

/** Minimum remaining points required before starting a new stroke so thinning preserves its shape. */
export const MIN_STROKE_ROOM = 100;

/** Default RDP simplification tolerance in normalized [0, 1] coordinates. */
export const DEFAULT_SIMPLIFY_EPSILON = 0.003;

/** A normalized point in [0, 1] relative to the mark box's width and height. */
export interface SketchPoint {
  x: number;
  y: number;
}

export interface SketchStroke {
  points: SketchPoint[];
}

/** A stroke still being drawn. It keeps one point in `every`, and always the latest. */
export interface LiveStroke extends SketchStroke {
  every: number;
  /** Points sampled since the last kept point. */
  passed: number;
}

/** Bounded Undo / Redo / Clear history stack for strokes on a mark. */
export interface SketchHistory {
  strokes: SketchStroke[];
  undone: SketchStroke[];
}

/** Minimal 2D canvas context surface needed to composite sketch strokes onto a raster image. */
export interface SketchCanvasContext {
  lineCap: string;
  lineJoin: string;
  strokeStyle: string;
  lineWidth: number;
  save(): void;
  restore(): void;
  beginPath(): void;
  moveTo(x: number, y: number): void;
  quadraticCurveTo(cpx: number, cpy: number, x: number, y: number): void;
  lineTo(x: number, y: number): void;
  stroke(): void;
}

/** Clamps a finite number to [0, 1] and rounds to 4 decimal places (0.01% of box size). */
export function clampUnit(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.round(Math.min(1, Math.max(0, value)) * 10_000) / 10_000;
}

/** Maps box-local pixel coordinates into normalized [0, 1] coordinates. */
export function normalizePoint(px: number, py: number, width: number, height: number): SketchPoint {
  return {
    x: width > 0 ? clampUnit(px / width) : 0,
    y: height > 0 ? clampUnit(py / height) : 0,
  };
}

/** Euclidean distance between two points. */
export function distance(a: SketchPoint, b: SketchPoint): number {
  return Math.hypot(a.x - b.x, a.y - b.y);
}

/** Perpendicular distance from point `p` to the line segment `start`–`end`. */
export function perpendicularDistance(p: SketchPoint, start: SketchPoint, end: SketchPoint): number {
  const dx = end.x - start.x;
  const dy = end.y - start.y;
  const lenSq = dx * dx + dy * dy;
  if (lenSq === 0) return distance(p, start);
  const t = Math.min(1, Math.max(0, ((p.x - start.x) * dx + (p.y - start.y) * dy) / lenSq));
  return Math.hypot(p.x - (start.x + t * dx), p.y - (start.y + t * dy));
}

/**
 * Iterative Ramer-Douglas-Peucker simplification for a polyline. Always preserves the first and last
 * points (and single-point dots). Safe for arbitrarily long strokes without risking recursion depth.
 */
export function simplifyStroke(points: readonly SketchPoint[], epsilon = DEFAULT_SIMPLIFY_EPSILON): SketchPoint[] {
  if (points.length <= 2 || epsilon <= 0) return points.map((p) => ({ x: p.x, y: p.y }));
  const keep = new Uint8Array(points.length);
  keep[0] = 1;
  keep[points.length - 1] = 1;
  const stack: [number, number][] = [[0, points.length - 1]];
  while (stack.length > 0) {
    const [lo, hi] = stack.pop()!;
    let maxDist = -1;
    let maxIdx = -1;
    for (let i = lo + 1; i < hi; i++) {
      const d = perpendicularDistance(points[i], points[lo], points[hi]);
      if (d > maxDist) {
        maxDist = d;
        maxIdx = i;
      }
    }
    if (maxDist > epsilon && maxIdx !== -1) {
      keep[maxIdx] = 1;
      if (maxIdx - lo > 1) stack.push([lo, maxIdx]);
      if (hi - maxIdx > 1) stack.push([maxIdx, hi]);
    }
  }
  const out: SketchPoint[] = [];
  for (let i = 0; i < points.length; i++) {
    if (keep[i]) out.push({ x: points[i].x, y: points[i].y });
  }
  return out;
}

/** Removes consecutive duplicate points after clamping to [0, 1]. */
function compactPoints(points: readonly SketchPoint[], limit: number): SketchPoint[] {
  const out: SketchPoint[] = [];
  for (const pt of points) {
    if (out.length >= limit) break;
    if (!Number.isFinite(pt.x) || !Number.isFinite(pt.y)) continue;
    const next = { x: clampUnit(pt.x), y: clampUnit(pt.y) };
    const prev = out.at(-1);
    if (prev && prev.x === next.x && prev.y === next.y) continue;
    out.push(next);
  }
  return out;
}

/**
 * Validates, clamps, deduplicates, and bounds freehand strokes drawn on a selected area.
 * Returns `undefined` when no valid strokes remain.
 */
export function normalizeSketch(raw: unknown): SketchStroke[] | undefined {
  if (!Array.isArray(raw) || raw.length === 0) return undefined;
  const strokes: SketchStroke[] = [];
  let totalPoints = 0;
  for (const entry of raw) {
    if (strokes.length >= MAX_SKETCH_STROKES || totalPoints >= MAX_SKETCH_TOTAL_POINTS) break;
    if (!entry || typeof entry !== "object") continue;
    const candidate = entry as { points?: unknown };
    if (!Array.isArray(candidate.points) || candidate.points.length === 0) continue;
    const room = Math.min(MAX_SKETCH_POINTS, MAX_SKETCH_TOTAL_POINTS - totalPoints);
    const points: SketchPoint[] = [];
    for (const pt of candidate.points) {
      if (points.length >= room) break;
      if (!pt || typeof pt !== "object") continue;
      const { x, y } = pt as { x?: unknown; y?: unknown };
      if (typeof x !== "number" || typeof y !== "number") continue;
      if (!Number.isFinite(x) || !Number.isFinite(y)) continue;
      const next = { x: clampUnit(x), y: clampUnit(y) };
      const prev = points.at(-1);
      if (prev && prev.x === next.x && prev.y === next.y) continue;
      points.push(next);
    }
    if (points.length === 0) continue;
    totalPoints += points.length;
    strokes.push({ points });
  }
  return strokes.length > 0 ? strokes : undefined;
}

/** Total number of points across all strokes. */
export function totalSketchPoints(strokes: readonly SketchStroke[]): number {
  let sum = 0;
  for (const s of strokes) sum += s.points.length;
  return sum;
}

/** Structural equality check for two normalized stroke lists. */
export function sameSketch(
  a: readonly SketchStroke[] | undefined,
  b: readonly SketchStroke[] | undefined,
): boolean {
  if (a === b) return true;
  if (!a || !b || a.length !== b.length) return false;
  return a.every(({ points }, i) => {
    const other = b[i].points;
    return points.length === other.length && points.every((pt, j) => pt.x === other[j].x && pt.y === other[j].y);
  });
}

/** Number of points a new stroke may take on `strokes`; 0 when the drawing is at capacity. */
export function strokeRoom(strokes: readonly SketchStroke[]): number {
  if (strokes.length >= MAX_SKETCH_STROKES) return 0;
  const left = MAX_SKETCH_TOTAL_POINTS - totalSketchPoints(strokes);
  return left < MIN_STROKE_ROOM ? 0 : Math.min(MAX_SKETCH_POINTS, left);
}

/** Begins a live freehand stroke at a normalized point. */
export const startStroke = (point: SketchPoint): LiveStroke => ({
  points: [{ x: clampUnit(point.x), y: clampUnit(point.y) }],
  every: 1,
  passed: 0,
});

/**
 * Extends a live stroke to `point` within `room` points. Once it hits `room`, it thins every other
 * point evenly along its full length so drawing never stops under the pointer.
 */
export function extendStroke(stroke: LiveStroke, point: SketchPoint, room: number): LiveStroke {
  const clamped = { x: clampUnit(point.x), y: clampUnit(point.y) };
  if (room <= 1) return { points: [stroke.points[0] ?? clamped], every: stroke.every, passed: 0 };
  let { every } = stroke;
  const kept = stroke.passed === 0 ? stroke.points : stroke.points.slice(0, -1);
  let points = [...kept, clamped];
  let passed = (stroke.passed + 1) % every;
  if (points.length >= room) {
    const last = points.length - 1;
    points = points.filter((_, i) => i % 2 === 0 || i === last);
    const keptIndex = passed === 0 ? last : last - 1;
    if (keptIndex % 2 === 1) passed += every;
    every *= 2;
  }
  return { points, every, passed };
}

/** Finalizes a live stroke: clamps, deduplicates, simplifies with RDP, and caps point count. */
export function finishStroke(
  stroke: Pick<SketchStroke, "points">,
  epsilon = DEFAULT_SIMPLIFY_EPSILON,
  maxPoints = MAX_SKETCH_POINTS,
): SketchStroke {
  const compacted = compactPoints(stroke.points, Math.max(1, maxPoints * 4));
  if (compacted.length <= 2) return { points: compacted.slice(0, maxPoints) };
  const simplified = simplifyStroke(compacted, epsilon);
  return { points: compactPoints(simplified, maxPoints) };
}

/** Creates a bounded Undo/Redo/Clear history initialized from optional strokes. */
export function createSketchHistory(initial: readonly SketchStroke[] = []): SketchHistory {
  return {
    strokes: normalizeSketch(initial) ?? [],
    undone: [],
  };
}

/** Pushes a stroke onto the history stack (clearing redo) while enforcing stroke and point caps. */
export function pushStroke(history: SketchHistory, stroke: SketchStroke): SketchHistory {
  const room = MAX_SKETCH_TOTAL_POINTS - totalSketchPoints(history.strokes);
  if (history.strokes.length >= MAX_SKETCH_STROKES || room <= 0) return history;
  const points = compactPoints(stroke.points, Math.min(MAX_SKETCH_POINTS, room));
  if (points.length === 0) return history;
  return {
    strokes: [...history.strokes, { points }],
    undone: [],
  };
}

/** Undoes the most recent stroke, saving it onto the redo stack. */
export function undoStroke(history: SketchHistory): SketchHistory {
  if (history.strokes.length === 0) return history;
  const last = history.strokes.at(-1)!;
  return {
    strokes: history.strokes.slice(0, -1),
    undone: [...history.undone, last],
  };
}

/** Redoes the most recently undone stroke while respecting bounds caps. */
export function redoStroke(history: SketchHistory): SketchHistory {
  if (history.undone.length === 0) return history;
  const restored = history.undone.at(-1)!;
  const room = MAX_SKETCH_TOTAL_POINTS - totalSketchPoints(history.strokes);
  if (history.strokes.length >= MAX_SKETCH_STROKES || room <= 0) return history;
  const points = compactPoints(restored.points, Math.min(MAX_SKETCH_POINTS, room));
  if (points.length === 0) return { strokes: history.strokes, undone: history.undone.slice(0, -1) };
  return {
    strokes: [...history.strokes, { points }],
    undone: history.undone.slice(0, -1),
  };
}

/** Clears all strokes and the redo stack. */
export function clearSketch(history: SketchHistory): SketchHistory {
  if (history.strokes.length === 0 && history.undone.length === 0) return history;
  return { strokes: [], undone: [] };
}

/** Responsive stroke width for any rendered or HiDPI bitmap size. */
export function strokeWidthFor(width: number, height: number): number {
  const base = Math.min(width, height);
  if (base <= 0) return 2.5;
  return Math.max(2.5, Math.min(6, base * 0.016));
}

/**
 * Generates a smooth midpoint quadratic Bézier SVG path string for normalized stroke points scaled
 * to `width × height`. A single point becomes a zero-length line so round caps render a crisp dot.
 */
export function strokePath(points: readonly SketchPoint[], width: number, height: number): string {
  if (points.length === 0 || width <= 0 || height <= 0) return "";
  const at = (p: SketchPoint) => `${(p.x * width).toFixed(2)} ${(p.y * height).toFixed(2)}`;
  const first = points[0];
  if (points.length === 1) return `M ${at(first)} L ${at(first)}`;
  let d = `M ${at(first)}`;
  for (let i = 1; i < points.length - 1; i++) {
    const cur = points[i];
    const next = points[i + 1];
    const mid = { x: (cur.x + next.x) / 2, y: (cur.y + next.y) / 2 };
    d += ` Q ${at(cur)} ${at(mid)}`;
  }
  const last = points[points.length - 1];
  return `${d} L ${at(last)}`;
}

/** Renders normalized strokes as a standalone SVG string sized to `width × height`. */
export function buildSketchSvg(strokes: readonly SketchStroke[], width: number, height: number): string {
  if (strokes.length === 0 || width <= 0 || height <= 0) return "";
  const inkWidth = strokeWidthFor(width, height);
  const haloWidth = inkWidth + 3;
  const groups = strokes
    .map((s) => {
      const d = strokePath(s.points, width, height);
      if (!d) return "";
      return `<g><path d="${d}" stroke="${SKETCH_HALO}" stroke-width="${haloWidth.toFixed(2)}" /><path d="${d}" stroke="${SKETCH_INK}" stroke-width="${inkWidth.toFixed(2)}" /></g>`;
    })
    .filter(Boolean)
    .join("");
  if (!groups) return "";
  return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${width} ${height}" width="${width}" height="${height}" fill="none" stroke-linecap="round" stroke-linejoin="round">${groups}</svg>`;
}

/** Traces a single stroke onto a 2D canvas context using the same midpoint quadratic Bézier curve. */
function traceStroke(ctx: SketchCanvasContext, points: readonly SketchPoint[], width: number, height: number): void {
  if (points.length === 0) return;
  ctx.beginPath();
  ctx.moveTo(points[0].x * width, points[0].y * height);
  if (points.length === 1) {
    ctx.lineTo(points[0].x * width, points[0].y * height);
    return;
  }
  for (let i = 1; i < points.length - 1; i++) {
    const cur = points[i];
    const next = points[i + 1];
    ctx.quadraticCurveTo(
      cur.x * width,
      cur.y * height,
      ((cur.x + next.x) / 2) * width,
      ((cur.y + next.y) / 2) * height,
    );
  }
  const last = points[points.length - 1];
  ctx.lineTo(last.x * width, last.y * height);
}

/** Draws normalized sketch strokes (halo + red ink) onto any 2D canvas context at full bitmap resolution. */
export function drawSketchOnContext(
  ctx: SketchCanvasContext,
  strokes: readonly SketchStroke[],
  width: number,
  height: number,
): void {
  if (strokes.length === 0 || width <= 0 || height <= 0) return;
  const inkWidth = strokeWidthFor(width, height);
  ctx.save();
  ctx.lineCap = "round";
  ctx.lineJoin = "round";
  for (const stroke of strokes) {
    if (stroke.points.length === 0) continue;
    traceStroke(ctx, stroke.points, width, height);
    ctx.strokeStyle = SKETCH_HALO;
    ctx.lineWidth = inkWidth + 3;
    ctx.stroke();

    traceStroke(ctx, stroke.points, width, height);
    ctx.strokeStyle = SKETCH_INK;
    ctx.lineWidth = inkWidth;
    ctx.stroke();
  }
  ctx.restore();
}

interface MinimalCanvas {
  width: number;
  height: number;
  getContext(kind: "2d"): (SketchCanvasContext & { drawImage(img: unknown, x: number, y: number, w: number, h: number): void }) | null;
  toDataURL(mime: string): string;
}

interface MinimalImage {
  onload: (() => void) | null;
  onerror: ((err?: unknown) => void) | null;
  src: string;
  naturalWidth: number;
  naturalHeight: number;
}

/**
 * Composites normalized red Bézier sketch strokes onto a base PNG/image (raw base64, without data URL
 * prefix) using an offscreen `<canvas>` at the image's natural pixel dimensions (preserving HiDPI).
 * Returns the composited PNG base64 string. Returns `baseData` unchanged when there are no strokes.
 */
export async function compositeSketchOnPng(
  baseData: string,
  strokes: readonly SketchStroke[] | undefined,
  mime = "image/png",
): Promise<string> {
  const normalized = normalizeSketch(strokes);
  if (!baseData || !normalized?.length) return baseData;
  const g = globalThis as unknown as {
    document?: { createElement(tag: string): MinimalCanvas };
    Image?: new () => MinimalImage;
  };
  if (!g.document || !g.Image) return baseData;
  const img = new g.Image();
  const dataUrl = `data:${mime};base64,${baseData}`;
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error("Could not decode mark image for sketch compositing."));
    img.src = dataUrl;
  });
  const width = img.naturalWidth;
  const height = img.naturalHeight;
  if (width <= 0 || height <= 0) return baseData;
  const canvas = g.document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return baseData;
  ctx.drawImage(img, 0, 0, width, height);
  drawSketchOnContext(ctx, normalized, width, height);
  const out = canvas.toDataURL("image/png");
  const comma = out.indexOf(",");
  return comma >= 0 ? out.slice(comma + 1) : baseData;
}

/** Minimal structural shape for a mark sent to the agent (avoids circular imports with agentTypes). */
interface SendableMark {
  at?: unknown;
  key?: unknown;
  sketch?: readonly SketchStroke[];
  baseImage?: { data: string; mime: string; name?: string; page?: string };
  image?: { data: string; mime: string; name?: string; page?: string };
}

/**
 * Strips client-only fields (`at`, `key`, `sketch`, `baseImage`) from a mark and guarantees its
 * PNG `image` includes any normalized sketch strokes before sending to the Go core.
 */
export async function finalizeMarkForSend<T extends SendableMark>(
  mark: T,
): Promise<Omit<T, "at" | "key" | "sketch" | "baseImage">> {
  const { sketch, baseImage } = mark;
  const copy = { ...mark };
  delete copy.at;
  delete copy.key;
  delete copy.sketch;
  delete copy.baseImage;
  const rest = copy as Omit<T, "at" | "key" | "sketch" | "baseImage">;
  if (sketch?.length && baseImage?.data) {
    const g = globalThis as { document?: unknown; Image?: unknown };
    if (typeof g.document !== "undefined" && typeof g.Image !== "undefined") {
      const data = await compositeSketchOnPng(baseImage.data, sketch, baseImage.mime).catch(
        () => rest.image?.data ?? baseImage.data,
      );
      return {
        ...rest,
        image: { ...baseImage, mime: "image/png", data },
      };
    }
    return {
      ...rest,
      image: rest.image ?? { ...baseImage },
    };
  }
  return rest;
}
