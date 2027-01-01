/// <reference lib="dom" />
import assert from "node:assert/strict";
import { test } from "node:test";
import { watchMove } from "../ui/src/live/move.ts";

/** A page with one element, and a browser that reports what it saw when the test says so. */
function page() {
  const at = { left: 100, top: 400, width: 300, height: 200 };
  const reports: ((l: { intersectionRatio: number }[]) => void)[] = [];
  const scrolls = new Set<() => void>();
  const w = globalThis as unknown as Record<string, unknown>;
  w.IntersectionObserver = class { constructor(fn: (l: { intersectionRatio: number }[]) => void) { reports.push(fn); } observe() {} disconnect() {} };
  w.ResizeObserver = class { fn: () => void; constructor(fn: () => void) { this.fn = fn; } observe() { this.fn(); } disconnect() {} };
  w.document = {
    documentElement: { clientWidth: 1000, clientHeight: 900 },
    addEventListener: (_: string, fn: () => void) => scrolls.add(fn),
    removeEventListener: (_: string, fn: () => void) => scrolls.delete(fn),
  };
  const el = { getBoundingClientRect: () => ({ ...at, right: at.left + at.width, bottom: at.top + at.height }) } as unknown as Element;
  return { at, el, scrolls, report: (ratio: number) => reports.at(-1)!([{ intersectionRatio: ratio }]) };
}

test("a move between the look and the browser's first report is not missed", () => {
  const p = page();
  const seen: number[] = [];
  const stop = watchMove(p.el, () => seen.push(p.at.top));
  assert.deepEqual(seen, [400]);
  p.at.top = 426; // one frame later
  p.report(1); // what it was in the frame before
  assert.deepEqual(seen, [400, 426]);
  p.report(1); // where it is now
  assert.deepEqual(seen, [400, 426]);
  stop();
});

test("what scrolls moves it too, and nothing listens any more after the end", () => {
  const p = page();
  const seen: number[] = [];
  const stop = watchMove(p.el, () => seen.push(p.at.top));
  p.report(1);
  p.scrolls.forEach((f) => f()); // something else scrolled
  assert.deepEqual(seen, [400]);
  p.at.top = 380;
  p.scrolls.forEach((f) => f());
  assert.deepEqual(seen, [400, 380]);
  stop();
  assert.equal(p.scrolls.size, 0);
});
