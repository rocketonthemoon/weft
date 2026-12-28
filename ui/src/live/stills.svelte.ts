import { SvelteMap } from "svelte/reactivity";

// Many small pages at once cost much: the browser draws each of them for every picture of the canvas. So when there are many,
// those shown small rest: a picture is in their place, and the page itself lies far outside of the window. The browser does not
// draw it there, but the page stays loaded and goes on. It is back as soon as someone needs it.

const FEW = 12; // so many pages move well without any of this
export const SMALL = 400; // pixels in the window: a page shown wider is always the page itself
const OLD = 60_000; // no picture is older for long

export interface Page { name: string; needed: boolean /* it has to be the page itself now */; x: number; y: number; width: number; height: number /* in the window */ }
interface Still { url: string; width: number; at: number }

export class Stills {
  /** The pictures by frame. A page that is back keeps its picture for a moment, until it is drawn again. */
  readonly pics = new SvelteMap<string, Still>();
  /** The frames that rest. */
  resting = $state.raw<ReadonlySet<string>>(new Set());

  #look: () => { pages: Page[]; view: DOMRect | undefined; calm: boolean };
  #capture: (r: { x: number; y: number; width: number; height: number }) => Promise<string | null>;
  #since = new Map<string, number>(); // when a page came, came back or changed: it may still be busy
  #tries = new Map<string, number>(); // how long a page that changes on and on may rest, in ms
  #timer = 0;
  #busy = false;
  #started = false;

  constructor(on: { look: () => { pages: Page[]; view: DOMRect | undefined; calm: boolean }; capture: (r: { x: number; y: number; width: number; height: number }) => Promise<string | null> }) {
    this.#look = on.look;
    this.#capture = on.capture;
  }

  #ensure() {
    if (!this.#started || this.#timer || document.hidden) return;
    this.#timer = window.setInterval(() => { if (!document.hidden) void this.#next(); }, 100);
  }
  #stop() {
    if (this.#timer) { clearInterval(this.#timer); this.#timer = 0; }
  }

  start() {
    this.#started = true;
    const vis = () => { if (document.hidden) this.#stop(); else this.#ensure(); };
    document.addEventListener("visibilitychange", vis);
    this.#ensure();
    return () => { this.#started = false; this.#stop(); document.removeEventListener("visibilitychange", vis); };
  }

  /** Brings pages back that are needed now. It runs whenever something moves, so it is quick. */
  settle(pages: Page[]) {
    const may = pages.length > FEW;
    const names = new Set(pages.map((p) => p.name));
    for (const name of [...this.pics.keys(), ...this.#since.keys()]) if (!names.has(name)) { this.pics.delete(name); this.#since.delete(name); this.#tries.delete(name); }
    const back = pages.filter((p) => this.resting.has(p.name) && (!may || p.needed || p.width >= SMALL));
    if (back.length || [...this.resting].some((n) => !names.has(n))) this.wake(...back.map((p) => p.name));
    if (may || this.resting.size) this.#ensure();
    else this.#stop();
  }

  /** The page itself is shown again. */
  wake(...names: string[]) {
    const list = names.filter((n) => this.resting.has(n));
    const now = Date.now();
    for (const n of list) this.#since.set(n, now);
    this.resting = new Set([...this.resting].filter((n) => !names.includes(n) && this.pics.has(n)));
    // Its picture lies over it until it is drawn.
    if (list.length) setTimeout(() => { for (const n of list) if (!this.resting.has(n)) this.pics.delete(n); }, 150);
    if (list.length) this.#ensure();
  }

  /** A page says that it changed. One that does so all the time gets a new picture less and less often. */
  changed(name: string, loaded = false) {
    if (loaded) this.#tries.delete(name);
    if (!this.resting.has(name)) { this.#since.set(name, Math.max(this.#since.get(name) ?? 0, loaded ? Date.now() : 0)); this.#ensure(); return; }
    const wait = this.#tries.get(name) ?? 0;
    if (Date.now() - this.pics.get(name)!.at < wait) return;
    this.#tries.set(name, Math.min(OLD, Math.max(4000, wait * 2)));
    this.wake(name);
  }

  /** Files of the project changed, so any page may look different. */
  all() {
    this.#tries.clear();
    this.wake(...this.resting);
  }

  /** Lets one more page rest, if nothing moves. */
  async #next() {
    if (this.#busy) return;
    const { pages, view, calm } = this.#look();
    if (pages.length <= FEW && !this.resting.size) { this.#stop(); return; }
    if (!calm || !view || pages.length <= FEW) return;
    const now = Date.now();
    // A picture that was taken much smaller would be blurred, and an old one may be wrong. One after the other.
    const worn = pages.filter((p) => this.resting.has(p.name)).map((p) => ({ p, s: this.pics.get(p.name)! })).filter(({ p, s }) => p.width > s.width * 1.25 || now - s.at > OLD).sort((a, b) => a.s.at - b.s.at)[0];
    if (worn && whole(worn.p, view)) this.wake(worn.p.name);
    const p = pages.find((p) => !this.resting.has(p.name) && !p.needed && p.width < SMALL && now - (this.#since.get(p.name) ?? 0) > 1200 && whole(p, view) && this.#bare(p));
    if (!p) return;
    this.#busy = true;
    try {
      const data = await this.#capture({ x: p.x, y: p.y, width: p.width, height: p.height });
      const image = new Image();
      if (data) { image.src = `data:image/png;base64,${data}`; await image.decode(); }
      // Something may have come over it meanwhile, or it moved.
      const then = this.#look();
      const q = then.pages.find((x) => x.name === p.name);
      if (!data || !then.calm || !q || q.needed || q.x !== p.x || q.y !== p.y || q.width !== p.width || !this.#bare(q)) return;
      this.pics.set(p.name, { url: image.src, width: p.width, at: Date.now() });
      this.resting = new Set([...this.resting, p.name]);
    } catch { /* the next time */ } finally { this.#busy = false; }
  }

  /** Whether nothing of weft lies over the page: it would be in the picture. */
  #bare(p: Page) {
    for (const x of [0.02, 0.25, 0.5, 0.75, 0.98]) for (const y of [0.03, 0.25, 0.5, 0.75, 0.97]) {
      const at = document.elementFromPoint(p.x + p.width * x, p.y + p.height * y);
      if (!(at instanceof HTMLIFrameElement) || at.name !== p.name) return false;
    }
    return true;
  }
}

const whole = (p: Page, view: DOMRect) => p.x >= view.left && p.y >= view.top && p.x + p.width <= view.right && p.y + p.height <= view.bottom;
