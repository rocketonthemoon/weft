import test from "node:test";
import assert from "node:assert/strict";

import { hexToRgb, hsvToRgb, interpolateDabs, rgbToHex, rgbToHsv } from "../ui/src/playground/brushes.ts";
import { BRUSH_PRESETS, CANVAS_PRESETS, type BrushConfig } from "../ui/src/playground/types.ts";

const defaultBrush: BrushConfig = {
  preset: "sfumato",
  size: 40,
  flow: 0.25,
  opacity: 0.9,
  hardness: 0.1,
  spacing: 0.1,
  smudgeStrength: 0.65,
  grain: 0.05,
  pressureSize: true,
  pressureFlow: true,
  taperMouse: true,
};

test("playground color math: HSV <-> RGB <-> Hex round-trips cleanly", () => {
  for (const hex of ["#b2875e", "#782b20", "#31423a", "#ffffff", "#000000"]) {
    const [r, g, b] = hexToRgb(hex);
    const [h, s, v] = rgbToHsv(r, g, b);
    const [r2, g2, b2] = hsvToRgb(h, s, v);
    const back = rgbToHex(r2, g2, b2);
    assert.equal(back, hex, `Round-trip failed for ${hex}`);
  }
});

test("playground brushes: interpolateDabs adapts radius to stylus pressure and mouse velocity", () => {
  // 1. Stylus heavy vs light pressure
  const light = interpolateDabs(
    { x: 0, y: 0, pressure: 0.15, t: 0, pointerType: "pen" },
    { x: 30, y: 0, pressure: 0.15, t: 20, pointerType: "pen" },
    defaultBrush,
    0,
  );
  const heavy = interpolateDabs(
    { x: 0, y: 0, pressure: 0.95, t: 0, pointerType: "pen" },
    { x: 30, y: 0, pressure: 0.95, t: 20, pointerType: "pen" },
    defaultBrush,
    0,
  );
  assert.ok(light.dabs.length >= 2 && heavy.dabs.length >= 2);
  assert.ok(heavy.lastRadius > light.lastRadius * 2, "heavy stylus pressure should produce larger radius");
  assert.ok(heavy.dabs[0].alpha > light.dabs[0].alpha, "heavy stylus pressure should produce higher flow alpha");

  // 2. Mouse slow vs fast flick taper
  const slowMouse = interpolateDabs(
    { x: 0, y: 0, pressure: 0.5, t: 0, pointerType: "mouse" },
    { x: 20, y: 0, pressure: 0.5, t: 200, pointerType: "mouse" },
    defaultBrush,
    0,
  );
  const fastMouse = interpolateDabs(
    { x: 0, y: 0, pressure: 0.5, t: 0, pointerType: "mouse" },
    { x: 100, y: 0, pressure: 0.5, t: 20, pointerType: "mouse" },
    defaultBrush,
    0,
  );
  assert.ok(slowMouse.lastRadius > fastMouse.lastRadius * 1.5, "fast mouse flick should taper thinner than slow stroke");
});

test("playground presets include Mona Lisa portrait canvas and oil/sfumato/smudge brushes", () => {
  assert.ok(CANVAS_PRESETS.some((p) => p.id === "mona-lisa" && p.width === 1200 && p.height === 1600));
  for (const id of ["sfumato", "oil", "charcoal", "liner", "smudge", "eraser"]) {
    assert.ok(BRUSH_PRESETS.some((b) => b.id === id), `Missing preset ${id}`);
  }
});
