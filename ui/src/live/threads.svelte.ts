// The threads of the interface: a light one from the chosen name on the left to what it opens, a pink one from the
// agent to the page that it changes. They run in the seams between the panes, and behind the names on the canvas.

/** Where a thread ends, from the top left of the window. */
interface Spots { left: number; row: [number, number] | null; right: number; end: number | null; asks: boolean; edits: number | null; view: { x: number; y: number; width: number; height: number } }

const R = 8; // the bend of a thread

export class Threads {
  at = $state.raw<Spots>({ left: 0, row: null, right: 0, end: null, asks: false, edits: null, view: { x: 0, y: 0, width: 0, height: 0 } });
  #root?: HTMLElement;
  #due = 0;

  /** Looks where things stand, once per picture at most. */
  look = () => { this.#due ||= requestAnimationFrame(() => { this.#due = 0; this.#measure(); }); };

  /** A Svelte action for the whole window. */
  weave = (root: HTMLElement) => {
    this.#root = root;
    const resize = new ResizeObserver(this.look);
    const rootWatch = new MutationObserver(() => { sync(); this.look(); });
    const asideWatch = new MutationObserver(this.look);
    const rightWatch = new MutationObserver(() => { sync(); this.look(); });
    const threadWatch = new MutationObserver(this.look);
    let watched = new Set<Element>();
    let [curAside, curRight, curThread] = [null as Element | null, null as Element | null, null as Element | null];
    const sync = () => {
      const next = new Set<Element>([root]);
      const aside = root.querySelector(":scope > aside");
      const view = root.querySelector(".view");
      const right = root.querySelector(".right");
      const thread = right?.querySelector(".part:not(.away) .thread") ?? null;
      const edits = right?.querySelector(".part:not(.away) .edits") ?? null;
      for (const el of [aside, view, right, thread, edits]) if (el) next.add(el);
      for (const el of watched) if (!next.has(el)) resize.unobserve(el);
      for (const el of next) if (!watched.has(el)) resize.observe(el);
      watched = next;
      if (aside !== curAside) {
        asideWatch.disconnect();
        curAside = aside;
        // Watch .shut on aside and .knot.on class flips without observing style/childList/text churn.
        if (aside) asideWatch.observe(aside, { attributes: true, attributeFilter: ["class"], subtree: true });
      }
      if (right !== curRight) {
        rightWatch.disconnect();
        curRight = right;
        if (right) {
          rightWatch.observe(right, { childList: true, subtree: false });
        }
      }
      if (right) {
        for (const part of right.querySelectorAll(":scope > .part")) rightWatch.observe(part, { attributes: true, attributeFilter: ["class"], subtree: false });
      }
      if (thread !== curThread) {
        threadWatch.disconnect();
        curThread = thread;
        if (thread) threadWatch.observe(thread, { childList: true, subtree: false });
      }
    };
    this.#sync = sync;
    rootWatch.observe(root, { childList: true, subtree: false });
    sync();
    addEventListener("resize", this.look);
    root.addEventListener("scroll", this.look, { capture: true, passive: true });
    this.look();
    return { destroy: () => {
      resize.disconnect();
      rootWatch.disconnect();
      asideWatch.disconnect();
      rightWatch.disconnect();
      threadWatch.disconnect();
      this.#sync = undefined;
      removeEventListener("resize", this.look);
      root.removeEventListener("scroll", this.look, true);
      cancelAnimationFrame(this.#due);
    } };
  };

  #sync?: () => void;

  #measure() {
    const root = this.#root;
    if (!root) return;
    this.#sync?.();
    const box = (s: string) => root.querySelector(s)?.getBoundingClientRect();
    const [aside, view, right] = [box(":scope > aside:not(.shut)"), box(".view"), box(".right")];
    if (!view) return;
    const row = aside && box(":scope > aside .knot.on");
    const threadEl = right ? root.querySelector(".part:not(.away) .thread") : null;
    const thread = threadEl?.getBoundingClientRect();
    let at: Element | null = null;
    if (threadEl) {
      const lastEl = threadEl.lastElementChild;
      if (lastEl && !lastEl.classList.contains("request")) {
        if (lastEl.classList.contains("sr")) {
          const prev = lastEl.previousElementSibling;
          if (prev && !prev.classList.contains("request")) at = prev;
        } else {
          at = lastEl;
        }
      }
    }
    const last = at?.getBoundingClientRect();
    const edits = right && box(".part:not(.away) .edits");
    const keep = (y: number, b: DOMRect) => Math.max(b.top, Math.min(b.bottom, y));
    const now: Spots = {
      left: aside ? aside.right - 6.5 : 0, row: row ? [keep(row.top, aside!), keep(row.bottom, aside!)] : null,
      right: right ? right.left + 6.5 : 0, end: thread ? keep((last ?? thread).bottom - 9.5, thread) : null, asks: !!at && at.matches(".asks"), edits: edits ? edits.bottom - 22 : null,
      view: { x: view.x, y: view.y, width: view.width, height: view.height },
    };
    const was = this.at;
    const sameRow = now.row === was.row || (!!now.row && !!was.row && now.row[0] === was.row[0] && now.row[1] === was.row[1]);
    if (
      now.left !== was.left || !sameRow || now.right !== was.right || now.end !== was.end ||
      now.asks !== was.asks || now.edits !== was.edits ||
      now.view.x !== was.view.x || now.view.y !== was.view.y ||
      now.view.width !== was.view.width || now.view.height !== was.view.height
    ) this.at = now;
  }

  /** From the chosen row to the height y, and out of the seam up to x. */
  toPage(y: number, x: number) {
    const { left, row } = this.at;
    if (!left || !row) return null;
    if (y > row[0] - 3 && y < row[1] + 3) return { d: `M${left + 6.5} ${y}V${y}Q${left + 6.5} ${y} ${left + 6.5} ${y}H${x}`, seam: "" };
    const up = y < row[0];
    const from = up ? row[0] - 2 : row[1] + 2;
    const r = Math.min(R, Math.abs(y - from));
    const bend = y + (up ? r : -r);
    return { d: `M${left} ${from}V${bend}Q${left} ${y} ${left + r} ${y}H${x}`, seam: `M${left} ${from}V${bend}`, out: left + 0.5, y };
  }

  /** From the agent, at the height from, to the height y, and out of the seam up to x. line: where its answer has its thread. */
  toAgent(from: number, y: number, x: number, line?: number) {
    const s = this.at.right;
    if (!s) return null;
    const up = y < from;
    const r = Math.min(R, Math.abs(y - from) / 2);
    const [a, b] = up ? [from - r, y + r] : [from + r, y - r];
    const start = line ? `M${s + line} ${from - R}Q${s + line} ${from} ${s + line - R} ${from}` : `M${s + 14.5} ${from}`;
    return { d: `${start}H${s + R}Q${s} ${from} ${s} ${a}V${b}Q${s} ${y} ${s - R} ${y}H${x}`, seam: `M${s} ${a}V${b}`, y };
  }
}
