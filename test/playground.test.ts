import test from "node:test";
import assert from "node:assert/strict";

import { createSeededRng, hexToRgb, hsvToRgb, rgbToHex, rgbToHsv } from "../ui/src/playground/brushes.ts";
import { defaultArtStructForPreset, resolveSpecEndpoint } from "../ui/src/playground/artstruct.ts";
import { VECTOR_CANVAS_KITS, VECTOR_COLOR_SWATCHES, VECTOR_MONO_SWATCHES } from "../ui/src/playground/types.ts";

test("playground color math: HSV <-> RGB <-> Hex round-trips cleanly", () => {
  for (const hex of ["#4f46e5", "#e0533c", "#10b981", "#ffffff", "#000000"]) {
    const [r, g, b] = hexToRgb(hex);
    const [h, s, v] = rgbToHsv(r, g, b);
    const [r2, g2, b2] = hsvToRgb(h, s, v);
    const back = rgbToHex(r2, g2, b2);
    assert.equal(back, hex, `Round-trip failed for ${hex}`);
  }
});

test("playground vector canvas kits include editorial, spot, hero, and device screen sizes", () => {
  assert.ok(VECTOR_CANVAS_KITS.some((k) => k.id === "editorial-portrait" && k.width === 600 && k.height === 800));
  assert.ok(VECTOR_CANVAS_KITS.some((k) => k.id === "spot" && k.width === 512 && k.height === 512));
  assert.ok(VECTOR_CANVAS_KITS.some((k) => k.id === "web-hero" && k.width === 1440 && k.height === 800));
  assert.ok(VECTOR_CANVAS_KITS.some((k) => k.group === "Desktop"));
  assert.ok(VECTOR_MONO_SWATCHES.includes("#111111"));
  assert.ok(VECTOR_COLOR_SWATCHES.includes("#4f46e5"));
});

test("playground art-struct: mono & color vector presets and endpoints are deterministic", () => {
  const rngA = createSeededRng(1729);
  const rngB = createSeededRng(1729);
  assert.deepEqual(
    Array.from({ length: 6 }, () => rngA()),
    Array.from({ length: 6 }, () => rngB()),
  );

  const ink = defaultArtStructForPreset("editorial-ink", 600, 800, "Mono Study");
  assert.equal(ink.medium.style, "editorial-ink");
  assert.equal(ink.frame.bg, "#ffffff");

  const color = defaultArtStructForPreset("editorial-color", 600, 800, "Color Character");
  assert.equal(color.medium.style, "editorial-color");
  const nodeMap = new Map([...(color.layout.groups || []), ...(color.layout.actors || [])].map((n) => [n.id, n]));
  const pt = resolveSpecEndpoint("focal-subject#head", nodeMap);
  assert.ok(pt && pt.x === 0.5 && pt.y === 0.28);
});
