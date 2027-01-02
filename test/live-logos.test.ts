import test from "node:test";
import assert from "node:assert/strict";
import { isWhite } from "../ui/src/live/logos.svelte.ts";

test("a white logo is known, so that it is not shown on white", () => {
  const px = (one: number[], other: number[]) => new Uint8ClampedArray(Array.from({ length: 256 }, (_, i) => (i % 2 ? one : other)).flat());
  assert.equal(isWhite(px([255, 255, 255, 255], [0, 0, 0, 0])), true);
  assert.equal(isWhite(px([20, 90, 200, 255], [0, 0, 0, 0])), false);
  assert.equal(isWhite(px([255, 255, 255, 255], [20, 90, 200, 255])), false, "white on a colour of its own");
  assert.equal(isWhite(px([255, 255, 255, 255], [255, 255, 255, 255])), false, "it brings its own white");
  assert.equal(isWhite(px([0, 0, 0, 0], [0, 0, 0, 0])), false);
});
