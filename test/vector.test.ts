import test from "node:test";
import assert from "node:assert/strict";

import {
  applyPointModeConstraint,
  bendSegmentHandles,
  closestPointOnCubic,
  closestPointOnLine,
  cubicBounds,
  evalCubic,
  setPointMode,
  snapAngle45,
  snapHalfPixel,
  splitCubicAt,
} from "../ui/src/editor/vector/bezier.ts";
import { booleanOp, booleanOpMany } from "../ui/src/editor/vector/boolean.ts";
import {
  deletePoint,
  ellipseToSubpaths,
  findClosestSegment,
  fitSubpathsToBox,
  getPathBounds,
  insertPointOnSegment,
  lineToSubpaths,
  parsePathD,
  polygonToSubpaths,
  rectToSubpaths,
  serializePath,
  splitSubpaths,
} from "../ui/src/editor/vector/path-codec.ts";
import { fitCurves, rdpSimplify, simplifyPencilStroke } from "../ui/src/editor/vector/simplify.ts";
import { buildVariableWidthSubpath, computeStrokePointsWithRadii } from "../ui/src/editor/vector/variable-stroke.ts";

function approxEqual(a: number, b: number, tol = 1e-2, msg?: string) {
  assert.ok(Math.abs(a - b) <= tol, msg ?? `Expected ${a} to be within ${tol} of ${b}`);
}

test("path-codec: parse and serialize M/L/H/V/C/S/Q/T/A/Z commands", () => {
  // 1. Triangle via H/V/Z with relative commands
  const tri = parsePathD("M 10 10 h 40 v 30 z");
  assert.equal(tri.length, 1);
  assert.equal(tri[0].closed, true);
  assert.equal(tri[0].points.length, 3);
  assert.deepEqual(
    tri[0].points.map((p) => [p.x, p.y, p.mode]),
    [
      [10, 10, "straight"],
      [50, 10, "straight"],
      [50, 40, "straight"],
    ],
  );
  assert.equal(serializePath(tri), "M 10 10 L 50 10 L 50 40 Z");

  // 2. Cubic C + S mirrored inference
  const wave = parsePathD("M 0 50 C 20 10 40 10 60 50 S 100 90 120 50");
  assert.equal(wave.length, 1);
  assert.equal(wave[0].closed, false);
  assert.equal(wave[0].points.length, 3);
  assert.equal(wave[0].points[1].mode, "mirrored");
  approxEqual(wave[0].points[1].outDx, 20);
  approxEqual(wave[0].points[1].outDy, 40);

  // 3. Quadratic Q + T elevation preserves midpoint
  const quad = parsePathD("M 0 0 Q 50 100 100 0 T 200 0");
  assert.equal(quad[0].points.length, 3);
  const seg0 = quad[0].points;
  const mid = evalCubic(
    { x: seg0[0].x, y: seg0[0].y },
    { x: seg0[0].x + seg0[0].outDx, y: seg0[0].y + seg0[0].outDy },
    { x: seg0[1].x + seg0[1].inDx, y: seg0[1].y + seg0[1].inDy },
    { x: seg0[1].x, y: seg0[1].y },
    0.5,
  );
  approxEqual(mid.x, 50, 1e-3);
  approxEqual(mid.y, 50, 1e-3); // Quadratic at t=0.5 has y = 0.5*100 = 50

  // 4. Arc command including compact flag syntax (0150 without spaces)
  const arc = parsePathD("M 10 50 A 40 40 0 0190 50");
  assert.equal(arc.length, 1);
  assert.ok(arc[0].points.length >= 3);
  const endPt = arc[0].points[arc[0].points.length - 1];
  approxEqual(endPt.x, 90, 1e-2);
  approxEqual(endPt.y, 50, 1e-2);
  const bb = getPathBounds(arc);
  approxEqual(bb.minX, 10, 0.5);
  approxEqual(bb.maxX, 90, 0.5);
  approxEqual(bb.minY, 10, 0.5);
});

test("path-codec: closed cubic merges last point onto first & supports split", () => {
  const ellipse = ellipseToSubpaths(50, 40, 30, 20);
  const d = serializePath(ellipse);
  const reparsed = parsePathD(d);
  assert.equal(reparsed.length, 1);
  assert.equal(reparsed[0].closed, true);
  assert.equal(reparsed[0].points.length, 4);
  assert.equal(reparsed[0].points[0].mode, "mirrored");

  const compound = parsePathD("M 0 0 L 10 0 L 10 10 Z M 20 20 L 30 20 L 30 30 Z");
  assert.equal(compound.length, 2);
  const split = splitSubpaths(compound);
  assert.equal(split.length, 2);
  assert.equal(serializePath(split[0]), "M 0 0 L 10 0 L 10 10 Z");
  assert.equal(serializePath(split[1]), "M 20 20 L 30 20 L 30 30 Z");
});

test("bezier: splitCubicAt preserves curve & insertPointOnSegment keeps exact shape", () => {
  const p0 = { x: 0, y: 0 };
  const p1 = { x: 20, y: 80 };
  const p2 = { x: 80, y: 80 };
  const p3 = { x: 100, y: 0 };
  const [left, right] = splitCubicAt(p0, p1, p2, p3, 0.35);

  const origAt0175 = evalCubic(p0, p1, p2, p3, 0.35 * 0.5);
  const leftAt05 = evalCubic(left[0], left[1], left[2], left[3], 0.5);
  approxEqual(origAt0175.x, leftAt05.x, 1e-4);
  approxEqual(origAt0175.y, leftAt05.y, 1e-4);

  const origAtSplit = evalCubic(p0, p1, p2, p3, 0.35);
  approxEqual(left[3].x, origAtSplit.x, 1e-4);
  approxEqual(right[0].y, origAtSplit.y, 1e-4);

  // Curve bounds strictly tighter than control hull (p1.y = p2.y = 80, peak at t=0.5 is y=60)
  const bb = cubicBounds(p0, p1, p2, p3);
  approxEqual(bb.minX, 0, 1e-3);
  approxEqual(bb.maxX, 100, 1e-3);
  approxEqual(bb.minY, 0, 1e-3);
  approxEqual(bb.maxY, 60, 1e-3);

  // Closest point & segment insertion
  const sub = parsePathD("M 0 0 C 20 80 80 80 100 0");
  const hit = findClosestSegment(sub, { x: 50, y: 62 }, 20);
  assert.ok(hit);
  approxEqual(hit.t, 0.5, 0.02);
  const inserted = insertPointOnSegment(sub, 0, 0, 0.5);
  assert.equal(inserted.subpaths[0].points.length, 3);
  approxEqual(inserted.subpaths[0].points[1].x, 50, 1e-2);
  approxEqual(inserted.subpaths[0].points[1].y, 60, 1e-2);

  const afterDel = deletePoint(inserted.subpaths, 0, 1);
  assert.equal(afterDel[0].points.length, 2);
});

test("bezier: Sketch 4 point modes, segment bending, angle/half-pixel snapping", () => {
  // Mirrored mode locks equal length & opposite angle
  let pt = applyPointModeConstraint(
    { x: 50, y: 50, inDx: -10, inDy: 0, outDx: 10, outDy: 0, mode: "mirrored" },
    "out",
    20,
    10,
  );
  approxEqual(pt.inDx, -20);
  approxEqual(pt.inDy, -10);

  // Asymmetric (Mirror Angle) preserves opposite handle length while aligning 180 deg
  pt = setPointMode({ x: 50, y: 50, inDx: -10, inDy: 0, outDx: 30, outDy: 0, mode: "independent" }, "asymmetric");
  pt = applyPointModeConstraint(pt, "out", 0, 40);
  approxEqual(pt.inDx, 0, 1e-3);
  approxEqual(pt.inDy, -10, 1e-3);

  // Break to independent with Cmd/Alt flag
  pt = applyPointModeConstraint(pt, "in", 15, 15, true);
  assert.equal(pt.mode, "independent");
  approxEqual(pt.outDx, 0);
  approxEqual(pt.outDy, 40);

  // Straight clears handles
  const straight = setPointMode(pt, "straight");
  assert.equal(straight.inDx, 0);
  assert.equal(straight.outDy, 0);

  // Segment bending shifts curve point by desired delta
  const sub = parsePathD("M 0 0 L 100 0");
  const bent = bendSegmentHandles(sub[0].points[0], sub[0].points[1], 0.5, 0, 30);
  const newMid = evalCubic(
    { x: 0, y: 0 },
    { x: bent.outDx, y: bent.outDy },
    { x: 100 + bent.inDx, y: bent.inDy },
    { x: 100, y: 0 },
    0.5,
  );
  approxEqual(newMid.x, 50, 0.1);
  approxEqual(newMid.y, 30, 0.1);

  // Closest point on line + snapping
  const lineHit = closestPointOnLine({ x: 0, y: 0 }, { x: 100, y: 0 }, { x: 25, y: 10 });
  approxEqual(lineHit.t, 0.25);
  approxEqual(lineHit.dist, 10);

  const cubicHit = closestPointOnCubic({ x: 0, y: 0 }, { x: 0, y: 50 }, { x: 100, y: 50 }, { x: 100, y: 0 }, { x: 50, y: 37.5 });
  approxEqual(cubicHit.t, 0.5, 0.02);

  const snapped = snapAngle45({ x: 0, y: 0 }, { x: 100, y: 92 });
  approxEqual(snapped.x, snapped.y, 1e-2);
  assert.equal(snapHalfPixel(10.3, true), 10.5);
  assert.equal(snapHalfPixel(10.3, false), 10.3);
});

test("path-codec: fitSubpathsToBox and primitive converters", () => {
  const shifted = parsePathD("M 120 240 L 220 240 L 220 300 Z");
  const fitted = fitSubpathsToBox(shifted);
  assert.equal(fitted.viewBox, "0 0 100 60");
  approxEqual(fitted.offsetX, 120);
  approxEqual(fitted.offsetY, 240);
  assert.equal(serializePath(fitted.subpaths), "M 0 0 L 100 0 L 100 60 Z");

  const rr = rectToSubpaths(0, 0, 100, 50, 10, 10);
  assert.equal(rr[0].closed, true);
  assert.equal(rr[0].points.length, 8);

  const ln = lineToSubpaths(5, 5, 45, 25);
  assert.equal(serializePath(ln), "M 5 5 L 45 25");

  const poly = polygonToSubpaths("0,0 50,0 25,40", true);
  assert.equal(serializePath(poly), "M 0 0 L 50 0 L 25 40 Z");
});

test("simplify: RDP and Philip Schneider Bezier curve fitting", () => {
  // Collinear points simplify to just endpoints
  const line = [
    { x: 0, y: 0 },
    { x: 10, y: 0.1 },
    { x: 20, y: -0.1 },
    { x: 30, y: 0 },
  ];
  assert.equal(rdpSimplify(line, 0.5).length, 2);

  // Sample half circle and verify fitCurves matches within tolerance with minimal anchors
  const samples = Array.from({ length: 41 }, (_, i) => {
    const theta = (i / 40) * Math.PI;
    return { x: 50 + Math.cos(theta) * 50, y: 50 + Math.sin(theta) * 50 };
  });
  const fitted = fitCurves(samples, 1.5);
  assert.ok(fitted.length >= 1 && fitted.length <= 4, `Expected compact fit, got ${fitted.length} segments`);

  const stroke = simplifyPencilStroke(samples, { tolerance: 1.5 });
  assert.ok(stroke.points.length >= 2 && stroke.points.length <= 6);
  approxEqual(stroke.points[0].x, 100, 1);
  approxEqual(stroke.points[stroke.points.length - 1].x, 0, 1);
});

test("boolean: union, subtract, intersect, difference on rects, Bezier circles, donuts, seams", () => {
  // 1. Overlapping axis-aligned rectangles: [0..60, 0..60] & [30..90, 20..80]
  const rA = rectToSubpaths(0, 0, 60, 60);
  const rB = rectToSubpaths(30, 20, 60, 60);

  const uRect = booleanOp(rA, rB, "union");
  assert.equal(uRect.length, 1);
  assert.equal(uRect[0].closed, true);
  const uBounds = getPathBounds(uRect);
  approxEqual(uBounds.minX, 0);
  approxEqual(uBounds.minY, 0);
  approxEqual(uBounds.maxX, 90);
  approxEqual(uBounds.maxY, 80);

  const sRect = booleanOp(rA, rB, "subtract");
  assert.equal(sRect.length, 1);
  assert.equal(sRect[0].closed, true);
  const sBounds = getPathBounds(sRect);
  approxEqual(sBounds.minX, 0);
  approxEqual(sBounds.minY, 0);
  approxEqual(sBounds.maxX, 60);
  approxEqual(sBounds.maxY, 60);

  const iRect = booleanOp(rA, rB, "intersect");
  assert.equal(iRect.length, 1);
  const iBounds = getPathBounds(iRect);
  approxEqual(iBounds.minX, 30);
  approxEqual(iBounds.minY, 20);
  approxEqual(iBounds.maxX, 60);
  approxEqual(iBounds.maxY, 60);

  const dRect = booleanOp(rA, rB, "difference");
  assert.equal(dRect.length, 2, "XOR of overlapping offset rects yields 2 non-overlapping loops");
  const dBounds = getPathBounds(dRect);
  approxEqual(dBounds.minX, 0);
  approxEqual(dBounds.minY, 0);
  approxEqual(dBounds.maxX, 90);
  approxEqual(dBounds.maxY, 80);

  // 2. Overlapping cubic Bezier circles: C1(40,50,r=30) & C2(70,50,r=30)
  const c1 = ellipseToSubpaths(40, 50, 30, 30);
  const c2 = ellipseToSubpaths(70, 50, 30, 30);

  const uCirc = booleanOp(c1, c2, "union");
  assert.equal(uCirc.length, 1, "Union of overlapping circles forms 1 outer contour");
  const ucB = getPathBounds(uCirc);
  approxEqual(ucB.minX, 10, 0.5);
  approxEqual(ucB.maxX, 100, 0.5);
  approxEqual(ucB.minY, 20, 0.5);
  approxEqual(ucB.maxY, 80, 0.5);

  const iCirc = booleanOp(c1, c2, "intersect");
  assert.equal(iCirc.length, 1, "Intersection lens has 1 closed contour");
  const icB = getPathBounds(iCirc);
  approxEqual(icB.minX, 40, 0.5);
  approxEqual(icB.maxX, 70, 0.5);
  assert.ok(icB.maxY - icB.minY > 45 && icB.maxY - icB.minY < 60, "Intersection lens height < circle diameter");

  const sCirc = booleanOp(c1, c2, "subtract");
  assert.equal(sCirc.length, 1, "Subtracting overlapping circle gives crescent (tips at x=55)");
  const scB = getPathBounds(sCirc);
  approxEqual(scB.minX, 10, 0.5);
  approxEqual(scB.maxX, 55, 0.5);

  // 3. Nested containment (donut): outer [0..100, 0..100] minus inner [25..75, 25..75]
  const outer = rectToSubpaths(0, 0, 100, 100);
  const inner = rectToSubpaths(25, 25, 50, 50);
  const donut = booleanOp(outer, inner, "subtract");
  assert.equal(donut.length, 2, "Nested subtract produces outer loop + reversed inner hole");
  assert.equal(booleanOp(outer, inner, "union").length, 1, "Nested union collapses to outer shape");
  const nestedIntersect = booleanOp(outer, inner, "intersect");
  assert.equal(nestedIntersect.length, 1, "Nested intersect returns inner shape");
  approxEqual(getPathBounds(nestedIntersect).minX, 25);

  // 4. Shared seam touching rects: [0..50, 0..50] & [50..100, 0..50]
  const leftR = rectToSubpaths(0, 0, 50, 50);
  const rightR = rectToSubpaths(50, 0, 50, 50);
  const seamUnion = booleanOp(leftR, rightR, "union");
  assert.equal(seamUnion.length, 1, "Touching rects merge along shared seam");
  const suB = getPathBounds(seamUnion);
  approxEqual(suB.minX, 0);
  approxEqual(suB.maxX, 100);
  approxEqual(suB.minY, 0);
  approxEqual(suB.maxY, 50);

  // 5. Disjoint rects + booleanOpMany
  const r3 = rectToSubpaths(200, 0, 30, 30);
  assert.equal(booleanOp(leftR, r3, "intersect").length, 0, "Disjoint intersect is empty");
  assert.equal(booleanOp(leftR, r3, "union").length, 2, "Disjoint union preserves both loops");
  const multi = booleanOpMany([rA, rB, r3], "union");
  assert.equal(multi.length, 2, "Union of 2 overlapping + 1 disjoint yields 2 closed loops");
});

test("variable-stroke: stylus pressure and mouse velocity build closed cubic ribbon", () => {
  // 1. Stylus pressure sample produces thicker middle than light start
  const stylus = Array.from({ length: 16 }, (_, i) => ({
    x: i * 8,
    y: Math.sin(i * 0.4) * 12,
    pressure: i < 4 ? 0.15 : i < 12 ? 0.95 : 0.2,
    t: i * 12,
    pointerType: "pen",
  }));
  const stylusRadii = computeStrokePointsWithRadii(stylus, { baseWidth: 16, taperEnds: false });
  assert.equal(stylusRadii.length, 16);
  assert.ok(stylusRadii[8].r > stylusRadii[0].r * 1.8, "middle high-pressure radius should exceed low-pressure start");

  // 2. Mouse velocity + taper modulates width automatically without pressure
  const mouse = Array.from({ length: 20 }, (_, i) => ({
    x: i * 10,
    y: i * 2,
    pressure: 0.5,
    t: i < 10 ? i * 40 : 400 + (i - 10) * 6,
    pointerType: "mouse",
  }));
  const ribbon = buildVariableWidthSubpath(mouse, { baseWidth: 14 });
  assert.ok(ribbon, "expected variable-width ribbon subpath");
  assert.equal(ribbon.closed, true);
  assert.ok(ribbon.points.length >= 6);
  const d = serializePath([ribbon]);
  assert.match(d, /C\s/, "ribbon should serialize with cubic Bezier segments");
  const bb = getPathBounds([ribbon]);
  assert.ok(bb.width > 180 && bb.height > 8);
});

test("gradient-math: angleFromLinearAttrs handles SVG defaults and unitless 0..1 coords", async () => {
  const { angleFromLinearAttrs } = await import("../ui/src/editor/vector/gradient-math.ts");
  assert.equal(angleFromLinearAttrs({}), 90, "default SVG linearGradient y2=0 is 90deg horizontal");
  assert.equal(angleFromLinearAttrs({ x1: "0", y1: "0", x2: "0", y2: "1" }), 180, "unitless top-to-bottom is 180deg");
  assert.equal(angleFromLinearAttrs({ x1: "0%", y1: "100%", x2: "100%", y2: "0%" }), 45);
});
