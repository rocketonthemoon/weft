import assert from "node:assert/strict";
import { test } from "node:test";
import { diffPixels } from "../ui/src/live/compare.ts";

const px = (...p: number[][]) => new Uint8ClampedArray(p.flat());

test("a turn's before and after tell which pixels changed and where", () => {
  const white = [255, 255, 255, 255];
  const before = px(white, white, white, white);
  const same = diffPixels(before, px(white, white, white, [250, 250, 250, 255]), 2, 2);
  assert.equal(same.changed, 0, "the edge of a letter drawn again is not a change");
  assert.equal(same.box, null);
  const d = diffPixels(before, px(white, white, white, [0, 0, 0, 255]), 2, 2);
  assert.equal(d.changed, 1);
  assert.deepEqual(d.box, { x: 1, y: 1, width: 1, height: 1 });
  assert.deepEqual([...d.out.slice(12, 16)], [255, 40, 90, 255], "painted red");
  assert.ok(d.out[0] > 0 && d.out[0] < 128, "what is the same stays, but dim");
  assert.equal(d.out[3], 255, "and the page under it does not show through");
});
