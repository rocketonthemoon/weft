import assert from "node:assert/strict";
import { test } from "node:test";
import {
  buildSketchSvg,
  clampUnit,
  clearSketch,
  compositeSketchOnPng,
  createSketchHistory,
  drawSketchOnContext,
  extendStroke,
  finalizeMarkForSend,
  finishStroke,
  MAX_SKETCH_POINTS,
  MAX_SKETCH_STROKES,
  MAX_SKETCH_TOTAL_POINTS,
  MIN_STROKE_ROOM,
  normalizePoint,
  normalizeSketch,
  perpendicularDistance,
  pushStroke,
  redoStroke,
  sameSketch,
  simplifyStroke,
  SKETCH_HALO,
  SKETCH_INK,
  startStroke,
  strokePath,
  strokeRoom,
  strokeWidthFor,
  undoStroke,
  type SketchCanvasContext,
  type SketchPoint,
  type SketchStroke,
} from "../ui/src/live/sketch.ts";

test("clampUnit and normalizePoint map box coordinates into rounded [0, 1]", () => {
  assert.equal(clampUnit(-0.5), 0);
  assert.equal(clampUnit(1.5), 1);
  assert.equal(clampUnit(Number.NaN), 0);
  assert.equal(clampUnit(Number.POSITIVE_INFINITY), 0);
  assert.equal(clampUnit(0.123456), 0.1235);

  assert.deepEqual(normalizePoint(50, 25, 200, 100), { x: 0.25, y: 0.25 });
  assert.deepEqual(normalizePoint(-10, 150, 200, 100), { x: 0, y: 1 });
  assert.deepEqual(normalizePoint(10, 20, 0, 0), { x: 0, y: 0 });
});

test("strokePath emits smooth quadratic Bézier paths and dots for single points", () => {
  assert.equal(strokePath([], 200, 100), "");
  assert.equal(strokePath([{ x: 0.5, y: 0.5 }], 0, 100), "");
  assert.equal(strokePath([{ x: 0.5, y: 0.5 }], 200, 100), "M 100.00 50.00 L 100.00 50.00");

  const two = strokePath([{ x: 0, y: 0 }, { x: 1, y: 1 }], 200, 100);
  assert.equal(two, "M 0.00 0.00 L 200.00 100.00");

  const curve = strokePath(
    [{ x: 0, y: 0 }, { x: 0.5, y: 1 }, { x: 1, y: 0 }],
    200,
    100,
  );
  assert.equal(curve, "M 0.00 0.00 Q 100.00 100.00 150.00 50.00 L 200.00 0.00");
});

test("buildSketchSvg outputs crisp red Bézier SVG with halo at any scale", () => {
  assert.equal(buildSketchSvg([], 400, 200), "");
  const svg = buildSketchSvg(
    [{ points: [{ x: 0.1, y: 0.2 }, { x: 0.5, y: 0.8 }, { x: 0.9, y: 0.2 }] }],
    400,
    200,
  );
  assert.ok(svg.includes('viewBox="0 0 400 200"'));
  assert.ok(svg.includes(`stroke="${SKETCH_HALO}"`));
  assert.ok(svg.includes(`stroke="${SKETCH_INK}"`));
  assert.ok(svg.includes(" Q "));

  assert.ok(strokeWidthFor(50, 50) >= 2.5);
  assert.ok(strokeWidthFor(2000, 2000) <= 6);
});

test("perpendicularDistance and simplifyStroke (RDP) keep shape while dropping collinear points", () => {
  assert.equal(perpendicularDistance({ x: 0.5, y: 0.25 }, { x: 0, y: 0 }, { x: 1, y: 0 }), 0.25);
  assert.equal(perpendicularDistance({ x: 0.3, y: 0.4 }, { x: 0, y: 0 }, { x: 0, y: 0 }), 0.5);

  const straight: SketchPoint[] = Array.from({ length: 50 }, (_, i) => ({
    x: i / 49,
    y: i / 49 + (i % 2 === 0 ? 0.0005 : -0.0005),
  }));
  const simplified = simplifyStroke(straight, 0.003);
  assert.equal(simplified.length, 2);
  assert.deepEqual(simplified[0], straight[0]);
  assert.deepEqual(simplified[1], straight[49]);

  // Sharp corner must be preserved.
  const corner: SketchPoint[] = [
    { x: 0, y: 0 },
    { x: 0.25, y: 0 },
    { x: 0.5, y: 0 },
    { x: 0.5, y: 0.5 },
    { x: 0.5, y: 1 },
  ];
  const kept = simplifyStroke(corner, 0.01);
  assert.equal(kept.length, 3);
  assert.deepEqual(kept[1], { x: 0.5, y: 0 });
});

test("extendStroke thins evenly when reaching room and finishStroke simplifies and caps", () => {
  let live = startStroke({ x: 0, y: 0 });
  const room = 16;
  for (let i = 1; i <= 40; i++) {
    live = extendStroke(live, { x: i / 40, y: Math.sin(i / 5) * 0.4 + 0.5 }, room);
    assert.ok(live.points.length < room);
  }
  assert.deepEqual(live.points[0], { x: 0, y: 0 });
  assert.deepEqual(live.points.at(-1), { x: 1, y: clampUnit(Math.sin(40 / 5) * 0.4 + 0.5) });
  assert.ok(live.every > 1);

  const done = finishStroke(live);
  assert.ok(done.points.length >= 2);
  assert.ok(done.points.length <= MAX_SKETCH_POINTS);
});

test("normalizeSketch validates, deduplicates, clamps, and enforces stroke/point caps", () => {
  assert.equal(normalizeSketch(null), undefined);
  assert.equal(normalizeSketch([]), undefined);
  assert.equal(normalizeSketch([{ points: [] }, { points: [{ x: "bad", y: 0 }] }]), undefined);

  const cleaned = normalizeSketch([
    {
      points: [
        { x: -1, y: 2 },
        { x: 0, y: 1 }, // duplicate after clamping
        { x: Number.NaN, y: 0.5 },
        { x: 0.5, y: 0.5 },
      ],
    },
  ]);
  assert.deepEqual(cleaned, [{ points: [{ x: 0, y: 1 }, { x: 0.5, y: 0.5 }] }]);
  assert.equal(sameSketch(cleaned, [{ points: [{ x: 0, y: 1 }, { x: 0.5, y: 0.5 }] }]), true);

  // Stroke count cap.
  const tooManyStrokes = Array.from({ length: MAX_SKETCH_STROKES + 10 }, () => ({
    points: [{ x: 0.1, y: 0.1 }, { x: 0.9, y: 0.9 }],
  }));
  assert.equal(normalizeSketch(tooManyStrokes)?.length, MAX_SKETCH_STROKES);

  // Per-stroke point cap.
  const hugeStroke = Array.from({ length: MAX_SKETCH_POINTS + 150 }, (_, i) => ({
    x: i / (MAX_SKETCH_POINTS + 150),
    y: 0.5,
  }));
  assert.equal(normalizeSketch([{ points: hugeStroke }])?.[0].points.length, MAX_SKETCH_POINTS);

  // Total point cap across strokes.
  const fullStrokes: SketchStroke[] = Array.from({ length: 10 }, () => ({
    points: Array.from({ length: MAX_SKETCH_POINTS }, (_, i) => ({
      x: i / MAX_SKETCH_POINTS,
      y: 0.5,
    })),
  }));
  const overTotal = normalizeSketch([
    ...fullStrokes,
    { points: [{ x: 0, y: 0 }, { x: 1, y: 1 }] },
  ]);
  assert.equal(overTotal?.reduce((sum, s) => sum + s.points.length, 0), MAX_SKETCH_TOTAL_POINTS);
  assert.equal(strokeRoom(fullStrokes), 0);
  const almostFull: SketchStroke[] = [
    ...fullStrokes.slice(0, 9),
    { points: fullStrokes[9].points.slice(0, MAX_SKETCH_POINTS - (MIN_STROKE_ROOM - 1)) },
  ];
  assert.equal(strokeRoom(almostFull), 0);
});

test("Undo / Redo / Clear history stack manages strokes and bounds cleanly", () => {
  const s1: SketchStroke = { points: [{ x: 0.1, y: 0.1 }, { x: 0.2, y: 0.2 }] };
  const s2: SketchStroke = { points: [{ x: 0.3, y: 0.3 }, { x: 0.4, y: 0.4 }] };
  const s3: SketchStroke = { points: [{ x: 0.5, y: 0.5 }, { x: 0.6, y: 0.6 }] };

  let h = createSketchHistory();
  assert.deepEqual(h, { strokes: [], undone: [] });

  h = pushStroke(h, s1);
  h = pushStroke(h, s2);
  assert.equal(h.strokes.length, 2);
  assert.equal(h.undone.length, 0);

  h = undoStroke(h);
  assert.equal(h.strokes.length, 1);
  assert.equal(h.undone.length, 1);

  h = redoStroke(h);
  assert.equal(h.strokes.length, 2);
  assert.equal(h.undone.length, 0);

  // New push clears redo stack.
  h = undoStroke(h);
  h = pushStroke(h, s3);
  assert.equal(h.strokes.length, 2);
  assert.deepEqual(h.strokes[1], s3);
  assert.equal(h.undone.length, 0);

  // Clear empties both stacks.
  h = clearSketch(h);
  assert.deepEqual(h, { strokes: [], undone: [] });

  // Bounds cap prevents pushing past MAX_SKETCH_STROKES.
  let capped = createSketchHistory();
  for (let i = 0; i < MAX_SKETCH_STROKES + 5; i++) {
    capped = pushStroke(capped, { points: [{ x: 0.1, y: 0.1 }, { x: 0.5, y: 0.5 }] });
  }
  assert.equal(capped.strokes.length, MAX_SKETCH_STROKES);
});

test("drawSketchOnContext composites halo and red ink curves at full bitmap size", () => {
  const ops: string[] = [];
  const ctx: SketchCanvasContext = {
    lineCap: "",
    lineJoin: "",
    strokeStyle: "",
    lineWidth: 0,
    save() { ops.push("save"); },
    restore() { ops.push("restore"); },
    beginPath() { ops.push("beginPath"); },
    moveTo(x, y) { ops.push(`M:${x},${y}`); },
    quadraticCurveTo(cpx, cpy, x, y) { ops.push(`Q:${cpx},${cpy},${x},${y}`); },
    lineTo(x, y) { ops.push(`L:${x},${y}`); },
    stroke() { ops.push(`stroke:${this.strokeStyle}:${this.lineWidth}`); },
  };

  drawSketchOnContext(
    ctx,
    [{ points: [{ x: 0, y: 0 }, { x: 0.5, y: 1 }, { x: 1, y: 0 }] }],
    400,
    200,
  );
  assert.equal(ctx.lineCap, "round");
  assert.equal(ctx.lineJoin, "round");
  assert.ok(ops.includes("M:0,0"));
  assert.ok(ops.includes("Q:200,200,300,100"));
  assert.ok(ops.includes("L:400,0"));
  assert.ok(ops.some((op) => op.startsWith(`stroke:${SKETCH_HALO}:`)));
  assert.ok(ops.some((op) => op.startsWith(`stroke:${SKETCH_INK}:`)));
});

test("compositeSketchOnPng and finalizeMarkForSend stay safe without DOM and strip client fields", async () => {
  assert.equal(await compositeSketchOnPng("AAAA", []), "AAAA");
  assert.equal(
    await compositeSketchOnPng("AAAA", [{ points: [{ x: 0, y: 0 }, { x: 1, y: 1 }] }]),
    "AAAA",
  );

  const sent = await finalizeMarkForSend({
    page: "/",
    label: "Area",
    key: 123,
    at: { path: "/", width: 100, height: 50, spot: {} },
    sketch: [{ points: [{ x: 0.1, y: 0.1 }, { x: 0.9, y: 0.9 }] }],
    baseImage: { data: "BASE", mime: "image/png" },
    image: { data: "COMP", mime: "image/png" },
  });
  assert.equal("at" in sent, false);
  assert.equal("key" in sent, false);
  assert.equal("sketch" in sent, false);
  assert.equal("baseImage" in sent, false);
  assert.deepEqual(sent.image, { data: "COMP", mime: "image/png" });
});
