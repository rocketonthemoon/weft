// A page as it was when an agent's turn began and as it was when the turn ended, so the person sees what the turn did to
// how the page looks. Only the latest pair is kept, and a picture that is too large is not kept at all.
import { diffPixels } from "./compare.ts";

export type Mode = "before" | "after" | "split" | "diff";
export const modes: [Mode, string][] = [["before", "Before"], ["after", "After"], ["split", "Split"], ["diff", "Diff"]];

const MOST = 6_000_000; // characters of base64 of one picture
export interface Pair { thread: string; frame: string; path: string; before: string; after: string }

const load = async (data: string) => {
  const image = new Image();
  image.src = `data:image/png;base64,${data}`;
  await image.decode();
  return image;
};

/** Draws a pair into a canvas as one of the modes. Returns how many pixels changed. */
export async function paint(canvas: HTMLCanvasElement, pair: Pair, mode: Mode, split = 50) {
  const [a, b] = await Promise.all([load(pair.before), load(pair.after)]);
  const [width, height] = [Math.max(a.naturalWidth, b.naturalWidth), Math.max(a.naturalHeight, b.naturalHeight)];
  [canvas.width, canvas.height] = [width, height];
  const pen = canvas.getContext("2d", { willReadFrequently: true })!;
  pen.clearRect(0, 0, width, height);
  if (mode === "before" || mode === "after") pen.drawImage(mode === "before" ? a : b, 0, 0);
  else if (mode === "split") {
    const at = Math.round((width * split) / 100);
    pen.drawImage(a, 0, 0);
    pen.save();
    pen.beginPath();
    pen.rect(at, 0, width - at, height);
    pen.clip();
    pen.drawImage(b, 0, 0);
    pen.restore();
    pen.fillStyle = "#ff2a5a";
    pen.fillRect(at - 1, 0, 2, height);
  } else {
    pen.drawImage(a, 0, 0);
    const before = pen.getImageData(0, 0, width, height).data;
    pen.clearRect(0, 0, width, height);
    pen.drawImage(b, 0, 0);
    const after = pen.getImageData(0, 0, width, height).data;
    const d = diffPixels(before, after, width, height);
    const image = pen.createImageData(width, height);
    image.data.set(d.out);
    pen.clearRect(0, 0, width, height);
    pen.putImageData(image, 0, 0);
    return d;
  }
  return null;
}

export class TurnShots {
  /** The pair that can be looked at. */
  pair = $state.raw<Pair | null>(null);
  mode = $state<Mode>("split");
  split = $state(50);
  /** Whether the overlay is on the page. */
  on = $state(false);
  /** How many pixels the last diff found, once it was drawn. */
  changed = $state<number | null>(null);
  #begun: { thread: string; frame: string; path: string; before: string } | null = null;

  begin(thread: string, frame: string, path: string, before: string | null) {
    this.#begun = before && before.length <= MOST ? { thread, frame, path, before } : null;
  }

  finish(thread: string, after: string | null) {
    const b = this.#begun;
    if (!b || b.thread !== thread) return;
    this.#begun = null;
    if (!after || after.length > MOST) return;
    this.pair = { ...b, after };
    this.changed = null;
    this.mode = "split";
  }

  clear() {
    [this.#begun, this.pair, this.on, this.changed] = [null, null, false, null];
  }

  /** The changed pixels in red over the page, as a picture to send, and how many there are. */
  async diffPicture(): Promise<{ data: string; changed: number; width: number; height: number; box: { x: number; y: number; width: number; height: number } | null } | null> {
    if (!this.pair) return null;
    const canvas = document.createElement("canvas");
    const d = await paint(canvas, this.pair, "diff");
    return d ? { data: canvas.toDataURL("image/png").split(",")[1], changed: d.changed, width: canvas.width, height: canvas.height, box: d.box } : null;
  }
}
