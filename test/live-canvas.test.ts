import assert from "node:assert/strict";
import { test } from "node:test";
import { addPage, emptyCanvas, fit, markBadges } from "../ui/src/live/canvas.ts";

test("pages stand in a square, so that all of them show as large as they can", () => {
  const c = emptyCanvas("http://localhost:3000");
  for (let i = 0; i < 12; i++) addPage(c, `http://localhost:3000/page-${i}`);
  const spots = new Set(c.artboards.map((a) => `${a.x} ${a.y}`));
  assert.equal(spots.size, 12, "none lies on another");
  assert.equal(new Set(c.artboards.map((a) => a.x)).size, 4);
  assert.equal(new Set(c.artboards.map((a) => a.y)).size, 3);
  assert.ok(fit(c.artboards, 900, 700).z > 0.14, "twice as large as in two columns");
});

test("markBadges keeps numbers off their own elements and off each other", () => {
  assert.deepEqual(markBadges([{ x: 100, y: 200, width: 200, height: 60 }], 0.5), [{ under: false, right: false, inside: false }]);
  assert.deepEqual(markBadges([{ x: 100, y: 0, width: 200, height: 60 }], 0.5), [{ under: true, right: false, inside: false }]);
  assert.deepEqual(markBadges([{ x: 0, y: 0, width: 1280, height: 800 }], 0.5), [{ under: false, right: false, inside: true }]);

  const z = 0.3;
  const s = 20 / z;
  const pad = 2 / z;
  const marks = [{ x: 400, y: 300, width: 240, height: 14 }, { x: 400, y: 320, width: 240, height: 60 }];
  const badges = markBadges(marks, z);
  const boxes = marks.map((m, i) => {
    const b = badges[i];
    return {
      x: b.right ? m.x + m.width - s : m.x,
      y: b.under ? m.y + m.height + pad : m.y - s - pad,
      w: s,
      h: s,
    };
  });
  assert.ok(badges.every((b) => !b.inside));
  assert.notDeepEqual(badges[0], badges[1]);
  const overlaps = boxes[0].x < boxes[1].x + boxes[1].w && boxes[0].x + boxes[0].w > boxes[1].x && boxes[0].y < boxes[1].y + boxes[1].h && boxes[0].y + boxes[0].h > boxes[1].y;
  assert.equal(overlaps, false);
});
