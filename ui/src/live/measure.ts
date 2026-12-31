// Pure, zoom-aware spacing redline geometry for Alt/Option-hover inspection in Design and Comment modes.

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface MeasureLine {
  orientation: "h" | "v";
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  px: number;
}

export interface MeasureGuide {
  orientation: "h" | "v";
  x1: number;
  y1: number;
  x2: number;
  y2: number;
}

export type MeasureKind = "nested" | "disjoint" | "overlap";

export interface SpacingMeasurement {
  from: Rect;
  target: Rect;
  kind: MeasureKind;
  lines: MeasureLine[];
  guides: MeasureGuide[];
}

const EPS = 0.5;
const SAME_TOLERANCE = 1;

const right = (r: Rect) => r.x + r.width;
const bottom = (r: Rect) => r.y + r.height;
const midX = (r: Rect) => r.x + r.width / 2;
const midY = (r: Rect) => r.y + r.height / 2;

const safe = (scale: number) => (Number.isFinite(scale) && scale > 0 ? scale : 1);

/** Converts a distance in scaled view pixels to rounded CSS pixels. */
export function toCssPx(distance: number, scale = 1): number {
  return Math.round(Math.abs(distance) / safe(scale));
}

/** Scales a rect by `scale` (for converting between CSS px and view px). */
export function scaleRect(rect: Rect, scale: number): Rect {
  const s = safe(scale);
  return { x: rect.x * s, y: rect.y * s, width: rect.width * s, height: rect.height * s };
}

/** Whether two boxes represent the same element within `tolerance` on every edge. */
export function sameBox(a: Rect, b: Rect, tolerance = SAME_TOLERANCE): boolean {
  return (
    Math.abs(a.x - b.x) <= tolerance &&
    Math.abs(a.y - b.y) <= tolerance &&
    Math.abs(a.width - b.width) <= tolerance &&
    Math.abs(a.height - b.height) <= tolerance
  );
}

/** Picks the element to measure against: the selected element, or else the hovered element's parent container. */
export function referenceRect(hovered: Rect, selected?: Rect | null, parent?: Rect | null): Rect | null {
  if (selected && !sameBox(hovered, selected)) return selected;
  if (parent && !sameBox(hovered, parent)) return parent;
  return null;
}

function contains(outer: Rect, inner: Rect): boolean {
  return (
    inner.x >= outer.x - EPS &&
    inner.y >= outer.y - EPS &&
    right(inner) <= right(outer) + EPS &&
    bottom(inner) <= bottom(outer) + EPS
  );
}

/**
 * Computes horizontal/vertical spacing redlines and alignment guides between `from` (hovered rect)
 * and `to` (reference rect). Coordinates are kept in the input coordinate space; `px` labels are
 * divided by `scale` and rounded to real CSS pixels so scaled views report true CSS spacing.
 */
export function measureSpacing(from: Rect, to: Rect, scale = 1): SpacingMeasurement | null {
  if (sameBox(from, to)) return null;
  const s = safe(scale);
  const lines: MeasureLine[] = [];
  const guides: MeasureGuide[] = [];

  const addLine = (orientation: "h" | "v", x1: number, y1: number, x2: number, y2: number) => {
    const dist = orientation === "h" ? x2 - x1 : y2 - y1;
    const px = toCssPx(dist, s);
    if (px <= 0) return;
    lines.push({
      orientation,
      x1: Math.min(x1, x2),
      y1: Math.min(y1, y2),
      x2: Math.max(x1, x2),
      y2: Math.max(y1, y2),
      px,
    });
  };

  // Case 1: nested/contained — measure inner edges to outer container edges.
  if (contains(to, from) || contains(from, to)) {
    const inner = contains(to, from) ? from : to;
    const outer = contains(to, from) ? to : from;
    const cx = midX(inner);
    const cy = midY(inner);
    addLine("v", cx, outer.y, cx, inner.y);
    addLine("v", cx, bottom(inner), cx, bottom(outer));
    addLine("h", outer.x, cy, inner.x, cy);
    addLine("h", right(inner), cy, right(outer), cy);
    return lines.length > 0 ? { from, target: to, kind: "nested", lines, guides } : null;
  }

  // Case 2: disjoint on one or both axes — gap lines plus alignment guide extensions when off-axis.
  const hGapLeft = right(from) < to.x - EPS;
  const hGapRight = right(to) < from.x - EPS;
  const vGapAbove = bottom(from) < to.y - EPS;
  const vGapBelow = bottom(to) < from.y - EPS;

  if (hGapLeft || hGapRight) {
    const x1 = hGapLeft ? right(from) : right(to);
    const x2 = hGapLeft ? to.x : from.x;
    const oy1 = Math.max(from.y, to.y);
    const oy2 = Math.min(bottom(from), bottom(to));
    let y: number;
    if (oy2 > oy1) {
      y = (oy1 + oy2) / 2;
    } else {
      y = midY(from);
      const edgeX = hGapLeft ? to.x : right(to);
      const nearY = y < to.y ? to.y : bottom(to);
      guides.push({
        orientation: "v",
        x1: edgeX,
        y1: Math.min(y, nearY),
        x2: edgeX,
        y2: Math.max(y, nearY),
      });
    }
    addLine("h", x1, y, x2, y);
  }

  if (vGapAbove || vGapBelow) {
    const y1 = vGapAbove ? bottom(from) : bottom(to);
    const y2 = vGapAbove ? to.y : from.y;
    const ox1 = Math.max(from.x, to.x);
    const ox2 = Math.min(right(from), right(to));
    let x: number;
    if (ox2 > ox1) {
      x = (ox1 + ox2) / 2;
    } else {
      x = midX(from);
      const edgeY = vGapAbove ? to.y : bottom(to);
      const nearX = x < to.x ? to.x : right(to);
      guides.push({
        orientation: "h",
        x1: Math.min(x, nearX),
        y1: edgeY,
        x2: Math.max(x, nearX),
        y2: edgeY,
      });
    }
    addLine("v", x, y1, x, y2);
  }

  const hTouch = right(from) <= to.x + EPS || right(to) <= from.x + EPS;
  const vTouch = bottom(from) <= to.y + EPS || bottom(to) <= from.y + EPS;
  if (hGapLeft || hGapRight || vGapAbove || vGapBelow || hTouch || vTouch) {
    return lines.length > 0 ? { from, target: to, kind: "disjoint", lines, guides } : null;
  }

  // Case 3: partial overlap — measure edge-to-edge offsets (left/top, falling back to right/bottom when aligned).
  const cy = midY(from);
  const cx = midX(from);
  if (Math.abs(from.x - to.x) > EPS) addLine("h", from.x, cy, to.x, cy);
  else if (Math.abs(right(from) - right(to)) > EPS) addLine("h", right(from), cy, right(to), cy);

  if (Math.abs(from.y - to.y) > EPS) addLine("v", cx, from.y, cx, to.y);
  else if (Math.abs(bottom(from) - bottom(to)) > EPS) addLine("v", cx, bottom(from), cx, bottom(to));

  return lines.length > 0 ? { from, target: to, kind: "overlap", lines, guides } : null;
}

/** Label midpoint position for a measurement line in the line's coordinate space. */
export function lineMidpoint(line: MeasureLine): { x: number; y: number } {
  return { x: (line.x1 + line.x2) / 2, y: (line.y1 + line.y2) / 2 };
}
