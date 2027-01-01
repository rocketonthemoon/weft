import assert from "node:assert/strict";
import { test } from "node:test";
import { lineMidpoint, measureSpacing, referenceRect, sameBox, toCssPx, type Rect } from "../ui/src/live/measure.ts";

const rect = (x: number, y: number, width: number, height: number): Rect => ({ x, y, width, height });

const scaleRect = (r: Rect, s: number): Rect => ({ x: r.x * s, y: r.y * s, width: r.width * s, height: r.height * s });

test("sameBox matches identical rects within tolerance and rejects shifted ones", () => {
  assert.equal(sameBox(rect(10, 20, 100, 40), rect(10.8, 19.4, 100.5, 39.2)), true);
  assert.equal(sameBox(rect(10, 20, 100, 40), rect(12, 20, 100, 40)), false);
  assert.equal(measureSpacing(rect(10, 20, 100, 40), rect(10.5, 20.5, 100, 40)), null);
});

test("referenceRect prefers selected element and falls back to parent container", () => {
  const hovered = rect(20, 20, 60, 30);
  const selected = rect(120, 20, 60, 30);
  const parent = rect(0, 0, 200, 100);
  assert.deepEqual(referenceRect(hovered, selected, parent), selected);
  assert.deepEqual(referenceRect(hovered, null, parent), parent);
  assert.deepEqual(referenceRect(hovered, hovered, parent), parent);
  assert.equal(referenceRect(hovered, hovered, hovered), null);
});

test("disjoint rects aligned on Y emit horizontal gap with no guide extensions", () => {
  const from = rect(10, 20, 50, 40);
  const to = rect(90, 30, 50, 40);
  const m = measureSpacing(from, to, 1);
  assert.ok(m);
  assert.equal(m.kind, "disjoint");
  assert.equal(m.guides.length, 0);
  assert.deepEqual(m.lines, [{ orientation: "h", x1: 60, y1: 45, x2: 90, y2: 45, px: 30 }]);
  assert.deepEqual(lineMidpoint(m.lines[0]), { x: 75, y: 45 });
});

test("disjoint diagonal rects emit both gap lines and alignment guide extensions", () => {
  const from = rect(0, 0, 40, 20);
  const to = rect(100, 80, 60, 40);
  const m = measureSpacing(from, to, 1);
  assert.ok(m);
  assert.equal(m.kind, "disjoint");
  assert.deepEqual(m.lines, [
    { orientation: "h", x1: 40, y1: 10, x2: 100, y2: 10, px: 60 },
    { orientation: "v", x1: 20, y1: 20, x2: 20, y2: 80, px: 60 },
  ]);
  assert.deepEqual(m.guides, [
    { orientation: "v", x1: 100, y1: 10, x2: 100, y2: 80 },
    { orientation: "h", x1: 20, y1: 80, x2: 100, y2: 80 },
  ]);
});

test("nested rects emit top, bottom, left, right insets and skip zero gaps", () => {
  const outer = rect(0, 0, 200, 100);
  const inner = rect(24, 16, 120, 64);
  const m = measureSpacing(inner, outer, 1);
  assert.ok(m);
  assert.equal(m.kind, "nested");
  assert.deepEqual(m.guides, []);
  assert.deepEqual(m.lines, [
    { orientation: "v", x1: 84, y1: 0, x2: 84, y2: 16, px: 16 },
    { orientation: "v", x1: 84, y1: 80, x2: 84, y2: 100, px: 20 },
    { orientation: "h", x1: 0, y1: 48, x2: 24, y2: 48, px: 24 },
    { orientation: "h", x1: 144, y1: 48, x2: 200, y2: 48, px: 56 },
  ]);

  // Works identically when hovered rect is the outer container.
  const reversed = measureSpacing(outer, inner, 1);
  assert.deepEqual(reversed?.lines, m.lines);

  // Flush top and left edges skip noisy 0px labels.
  const flush = measureSpacing(rect(0, 0, 100, 50), outer, 1);
  assert.ok(flush);
  assert.deepEqual(flush.lines.map((l) => l.px), [50, 100]);
});

test("overlapping rects emit edge-to-edge distances", () => {
  const from = rect(10, 20, 100, 80);
  const to = rect(40, 5, 100, 80);
  const m = measureSpacing(from, to, 1);
  assert.ok(m);
  assert.equal(m.kind, "overlap");
  assert.deepEqual(m.lines, [
    { orientation: "h", x1: 10, y1: 60, x2: 40, y2: 60, px: 30 },
    { orientation: "v", x1: 60, y1: 5, x2: 60, y2: 20, px: 15 },
  ]);

  // When left edges align, fall back to right edge offset.
  const leftAligned = measureSpacing(rect(10, 0, 80, 60), rect(10, 30, 120, 60), 1);
  assert.ok(leftAligned);
  assert.deepEqual(leftAligned.lines, [
    { orientation: "h", x1: 90, y1: 30, x2: 130, y2: 30, px: 40 },
    { orientation: "v", x1: 50, y1: 0, x2: 50, y2: 30, px: 30 },
  ]);
});

test("zero and tiny sub-pixel gaps are omitted", () => {
  const touching = measureSpacing(rect(0, 0, 50, 50), rect(50.2, 0, 50, 50), 1);
  assert.equal(touching, null);

  // At 2x zoom, a 0.8 view-px gap is 0.4 CSS px which rounds to 0 and is skipped.
  const tinyAt2x = measureSpacing(rect(0, 0, 50, 50), rect(50.8, 0, 50, 50), 2);
  assert.equal(tinyAt2x, null);
});

test("zoom factor converts view px back to rounded CSS px at 0.5x, 1x, and 2x", () => {
  const baseFrom = rect(0, 0, 40, 40);
  const baseTo = rect(64, 0, 40, 40); // true gap = 24 CSS px

  for (const scale of [0.5, 1, 2]) {
    const m = measureSpacing(scaleRect(baseFrom, scale), scaleRect(baseTo, scale), scale);
    assert.ok(m, `expected measurement at ${scale}x`);
    assert.equal(m.lines.length, 1);
    assert.equal(m.lines[0].px, 24);
  }

  // Invalid scale safely falls back to 1.
  assert.equal(toCssPx(24, 0), 24);
  assert.equal(toCssPx(24, -2), 24);
  assert.equal(toCssPx(24, Number.NaN), 24);
});
