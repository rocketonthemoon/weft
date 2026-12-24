// Which pages an agent works on, or just changed. Light runs over these.
import type { Canvas, Frame } from "./canvas.ts";
import { ROUND } from "./shine.ts";

interface Weft {
  canvas(): Canvas;
  /** How many milliseconds ago a page changed. Infinity if it does so all the time, by itself. */
  since(frame: string): Promise<number>;
  path(f: Frame): string;
  /** An agent changed this page, and no other one. */
  one(f: Frame): void;
}

export class Shine {
  pages = $state<Record<string, true>>({}); // by frame: just changed
  #weft: Weft;
  #from = 0; // when an agent last wrote
  #looks = false;
  #about = new Set<string>(); // the pages that the agent was asked about
  #off = new Map<string, number>();

  constructor(weft: Weft) { this.#weft = weft; }

  /** An agent wrote into a file. The person looks at the page that they asked about, and nothing takes them away from it. Which other pages show that, only the pages can tell: tools take a moment to build them again. */
  async wrote(about = "") {
    this.#from = Date.now();
    if (about) this.#about.add(about);
    if (this.#looks) return;
    this.#looks = true;
    let held = false;
    try {
      while (Date.now() - this.#from < 5000) {
        const from = this.#from;
        const seen: Frame[] = [];
        await Promise.all(this.#weft.canvas().frames.map(async (f) => {
          const asked = Date.now();
          const ago = await Promise.race([this.#weft.since(f.name).catch(() => Infinity), new Promise<number>((ok) => setTimeout(ok, 1000, Infinity))]);
          if (asked - ago > from) seen.push(f);
        }));
        // Once each: whoever goes somewhere else meanwhile is not brought back.
        const asked = this.#weft.canvas().frames.filter((f) => this.#about.has(this.#weft.path(f)));
        this.#about.clear();
        held ||= asked.length > 0;
        for (const f of asked) {
          if (!seen.includes(f)) seen.push(f);
          this.#weft.one(f);
        }
        if (!held && seen.length === 1 && !this.pages[seen[0].name]) this.#weft.one(seen[0]);
        for (const f of seen) this.#on(f.name);
        await new Promise((ok) => setTimeout(ok, 300));
      }
    } finally {
      this.#looks = false;
    }
  }

  /** For whole rounds of the light, so that it never stops in the middle. */
  #on(name: string) {
    const start = this.#off.get(name) ?? Date.now();
    if (!this.pages[name]) {
      this.pages[name] = true;
      this.#off.set(name, start);
    }
    const until = start + Math.ceil((Date.now() - start + 1) / ROUND) * ROUND;
    clearTimeout(this.#ends.get(name));
    this.#ends.set(name, window.setTimeout(() => { delete this.pages[name]; this.#off.delete(name); }, until - Date.now()));
  }
  #ends = new Map<string, number>();
}
