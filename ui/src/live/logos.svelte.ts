// The logos of sites. weft asks for two at a time: on the web all requests share a few lines to the computer, and a slow
// site must not hold up a message.
import { SvelteMap } from "svelte/reactivity";

/** How a logo is shown: on white, as most are made for it, or on dark if it is white itself. */
export type Logo = "light" | "dark";

const all = new SvelteMap<string, Logo>();
const asked = new Map<string, number>();
const again = new Set<string>();
const waits: string[] = [];
let going = 0;

/** Whether hardly anything of a picture would be seen on white. */
export function isWhite(px: Uint8ClampedArray): boolean {
  let seen = 0, pale = 0;
  for (let i = 0; i < px.length; i += 4) {
    const a = px[i + 3] / 255;
    seen += a;
    if (Math.min(px[i], px[i + 1], px[i + 2]) > 225) pale += a;
  }
  return seen > 0 && seen < (px.length / 4) * 0.95 && pale / seen > 0.9;
}

function look(im: HTMLImageElement): Logo {
  try {
    const c = Object.assign(document.createElement("canvas"), { width: 16, height: 16 }).getContext("2d", { willReadFrequently: true })!;
    c.drawImage(im, 0, 0, 16, 16);
    return isWhite(c.getImageData(0, 0, 16, 16).data) ? "dark" : "light";
  } catch { return "light"; }
}

function next() {
  while (going < 2 && waits.length) {
    const src = waits.shift()!;
    going++;
    const im = new Image();
    const done = () => { going--; next(); };
    im.onload = () => { all.set(src, look(im)); done(); };
    im.onerror = () => {
      done();
      if (again.has(src)) return;
      again.add(src);
      setTimeout(() => { asked.delete(src); askLogo(src); }, 12_000); // weft goes on with a slow site, and may have it by then
    };
    im.src = src;
  }
}

/** The logo is undefined until it is there. It can come later than at the first time that it is asked for. */
export const logoOf = (src: string) => all.get(src);
export function askLogo(src: string) {
  if (!src || all.has(src) || performance.now() - (asked.get(src) ?? -Infinity) < 20_000) return;
  asked.set(src, performance.now());
  waits.push(src);
  next();
}
