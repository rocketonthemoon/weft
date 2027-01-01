// Before and after of a turn: which pixels differ, and where. It works on raw RGBA bytes, so a canvas is all it needs.

/** A change of a channel below this is only the edge of letters drawn again. */
const SAME = 16;
/** What stayed is darker, not see-through: the page that runs lies under it and can be laid out a little differently. */
const DIM = 0.35;

export interface Differ { out: Uint8ClampedArray; changed: number; box: { x: number; y: number; width: number; height: number } | null }

/** The picture after, dimmed, with every pixel that is not the same as before painted in red. */
export function diffPixels(before: Uint8ClampedArray, after: Uint8ClampedArray, width: number, height: number): Differ {
  const out = new Uint8ClampedArray(width * height * 4);
  let changed = 0;
  let [x0, y0, x1, y1] = [width, height, -1, -1];
  for (let i = 0, n = width * height; i < n; i++) {
    const k = i * 4;
    const far = Math.max(Math.abs(before[k] - after[k]), Math.abs(before[k + 1] - after[k + 1]), Math.abs(before[k + 2] - after[k + 2]), Math.abs(before[k + 3] - after[k + 3])) > SAME;
    if (far) {
      [out[k], out[k + 1], out[k + 2], out[k + 3]] = [255, 40, 90, 255];
      changed++;
      const [x, y] = [i % width, (i / width) | 0];
      [x0, y0, x1, y1] = [Math.min(x0, x), Math.min(y0, y), Math.max(x1, x), Math.max(y1, y)];
    } else [out[k], out[k + 1], out[k + 2], out[k + 3]] = [after[k] * DIM, after[k + 1] * DIM, after[k + 2] * DIM, after[k + 3]];
  }
  return { out, changed, box: changed ? { x: x0, y: y0, width: x1 - x0 + 1, height: y1 - y0 + 1 } : null };
}
