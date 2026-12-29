// Long lists: only the rows in sight are in the page, and a few above and below. The room of the others stays, so the list
// scrolls as if all were there. All rows are equally high.
const HIGH = 26;
const ALL = 300; // up to this many are simply all there
const MORE = 20;
const STEP = 10; // a list changes only every so many rows, not with every pixel

export class Rows {
  #from = $state(0);
  #to = $state(80);
  #look = () => {};

  /** For the element that holds the rows. count: it looks again when that changes. */
  watch = (node: HTMLElement, _count: number) => {
    let box: HTMLElement = node;
    while (box.parentElement && !/auto|scroll/.test(getComputedStyle(box).overflowY)) box = box.parentElement;
    this.#look = () => {
      const first = (box.getBoundingClientRect().top - node.getBoundingClientRect().top) / HIGH;
      this.#from = Math.floor((first - MORE) / STEP) * STEP;
      this.#to = Math.ceil((first + box.clientHeight / HIGH + MORE) / STEP) * STEP;
    };
    const size = new ResizeObserver(this.#look);
    size.observe(box);
    box.addEventListener("scroll", this.#look, { passive: true });
    this.#look();
    return { update: () => this.#look(), destroy: () => { size.disconnect(); box.removeEventListener("scroll", this.#look); } };
  };

  /** Which of n rows are there, each with the room to leave above it. keep: rows that must be there wherever the list is, such as the one with the focus. */
  shown(n: number, keep: number[]): { i: number; above: number }[] {
    if (n <= ALL) return Array.from({ length: n }, (_, i) => ({ i, above: 0 }));
    const [from, to] = [Math.max(0, Math.min(this.#from, n - STEP)), Math.min(n, this.#to)];
    const all = [...new Set([...keep.filter((i) => i >= 0 && i < n), ...Array.from({ length: Math.max(0, to - from) }, (_, k) => from + k)])].sort((a, b) => a - b);
    return all.map((i, k) => ({ i, above: (i - (k ? all[k - 1] + 1 : 0)) * HIGH }));
  }
  /** The room below the last row that is there. */
  below(n: number, shown: { i: number }[]) { return shown.length ? (n - 1 - shown.at(-1)!.i) * HIGH : n * HIGH; }
}
