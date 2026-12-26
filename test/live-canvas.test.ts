import assert from "node:assert/strict";
import { test } from "node:test";
import { addPage, emptyCanvas, fit } from "../ui/src/live/canvas.ts";

test("pages stand in a square, so that all of them show as large as they can", () => {
  const c = emptyCanvas("http://localhost:3000");
  for (let i = 0; i < 12; i++) addPage(c, `http://localhost:3000/page-${i}`);
  const spots = new Set(c.artboards.map((a) => `${a.x} ${a.y}`));
  assert.equal(spots.size, 12, "none lies on another");
  assert.equal(new Set(c.artboards.map((a) => a.x)).size, 4);
  assert.equal(new Set(c.artboards.map((a) => a.y)).size, 3);
  assert.ok(fit(c.artboards, 900, 700).z > 0.14, "twice as large as in two columns");
});
