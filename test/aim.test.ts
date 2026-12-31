import test from "node:test";
import assert from "node:assert/strict";
import {
  AIM_GUARD_MS,
  AIM_SHIFT_PX,
  LATE_STOP_MARGIN_PX,
  LATE_STOP_MS,
  AimGuard,
  LateStop,
  maxRectDelta,
  pointInOrNearRect,
  rectsOverlapOrNear,
  toAimRect,
} from "../ui/src/live/aim.ts";

const rect = (left: number, top: number, width = 28, height = 28) =>
  toAimRect({ left, top, width, height });

test("rect geometry helpers", () => {
  const a = rect(100, 200, 28, 28);
  assert.deepEqual(a, { left: 100, top: 200, right: 128, bottom: 228, width: 28, height: 28 });

  assert.equal(pointInOrNearRect(114, 214, a), true);
  assert.equal(pointInOrNearRect(128 + LATE_STOP_MARGIN_PX, 214, a), true);
  assert.equal(pointInOrNearRect(128 + LATE_STOP_MARGIN_PX + 1, 214, a), false);

  assert.equal(rectsOverlapOrNear(a, rect(135, 200, 28, 28), 10), true);
  assert.equal(rectsOverlapOrNear(a, rect(160, 200, 28, 28), 10), false);

  assert.equal(maxRectDelta(a, rect(100, 200, 28, 28)), 0);
  assert.equal(maxRectDelta(a, rect(100, 205, 28, 28)), 5);
  assert.equal(maxRectDelta(a, rect(100, 200, 40, 28)), 12);
});

test("LateStop ignores pointer clicks near the vanished Stop button within 400ms", () => {
  const guard = new LateStop();
  const stopRect = rect(300, 600, 28, 28);

  // Before any Stop button disappears, clicks are allowed.
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 1000 }), false);

  guard.noteStopGone(stopRect, 1000);

  // Inside window and inside/near rect -> ignored.
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 1000 }), true);
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 1000 + LATE_STOP_MS - 1 }), true);
  assert.equal(guard.shouldIgnore({ x: 328 + 10, y: 614, now: 1100 }), true);
  assert.equal(guard.shouldIgnore({ rect: rect(298, 598, 30, 30), now: 1100 }), true);

  // Far away click -> allowed.
  assert.equal(guard.shouldIgnore({ x: 50, y: 50, now: 1100 }), false);

  // Non-pointer (keyboard) activation -> allowed.
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 1100, isPointer: false }), false);
  assert.equal(guard.shouldIgnoreEvent({ detail: 0, clientX: 314, clientY: 614 }, 1100), false);
  assert.equal(guard.shouldIgnoreEvent({ detail: 1, clientX: 314, clientY: 614 }, 1100), true);

  // At/after 400ms -> allowed and clears state.
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 1000 + LATE_STOP_MS }), false);
  assert.equal(guard.goneAt, null);
  assert.equal(guard.lastRect, null);
});

test("LateStop ignores invalid rects and respects clear()", () => {
  const guard = new LateStop();
  guard.noteStopGone(rect(300, 600, 28, 28), 1000);
  guard.noteStopGone(rect(0, 0, 0, 0), 1050);
  assert.equal(guard.shouldIgnore({ x: 0, y: 0, now: 1060 }), false);

  guard.noteStopGone(rect(300, 600, 28, 28), 2000);
  guard.clear();
  assert.equal(guard.shouldIgnore({ x: 314, y: 614, now: 2050 }), false);
});

test("AimGuard blocks pointer clicks for 500ms after mount and allows keyboard", () => {
  const guard = new AimGuard({ now: 1000 });
  const card = rect(100, 300, 320, 180);
  guard.mount(card, 1000);

  assert.equal(guard.isSettled(1000), false);
  assert.equal(guard.remainingMs(1000), AIM_GUARD_MS);
  assert.equal(guard.shouldBlockPointer(1200), true);
  assert.equal(guard.shouldBlockEvent({ detail: 1 }, 1200), true);
  assert.equal(guard.shouldBlockEvent({ detail: 0 }, 1200), false);

  assert.equal(guard.shouldBlockPointer(1000 + AIM_GUARD_MS - 1), true);
  assert.equal(guard.isSettled(1000 + AIM_GUARD_MS), true);
  assert.equal(guard.remainingMs(1000 + AIM_GUARD_MS), 0);
  assert.equal(guard.shouldBlockPointer(1000 + AIM_GUARD_MS), false);
  assert.equal(guard.shouldBlockEvent({ detail: 1 }, 1000 + AIM_GUARD_MS), false);
});

test("AimGuard resets settle window on significant layout shift and ignores micro-jitter", () => {
  const guard = new AimGuard({ now: 1000 });
  guard.mount(rect(100, 300, 320, 180), 1000);

  // Jitter within threshold does not reset timer.
  assert.equal(guard.noteRect(rect(100, 300 + AIM_SHIFT_PX, 320, 180), 1400), false);
  assert.equal(guard.isSettled(1500), true);

  // Cumulative drift exceeding baseline threshold DOES reset timer.
  assert.equal(guard.noteRect(rect(100, 300 + AIM_SHIFT_PX + 1, 320, 180), 1600), true);
  assert.equal(guard.isSettled(1600), false);
  assert.equal(guard.remainingMs(1700), AIM_GUARD_MS - 100);
  assert.equal(guard.shouldBlockPointer(2099), true);
  assert.equal(guard.shouldBlockPointer(2100), false);

  // Passing shifted rect directly into shouldBlockPointer also resets and blocks.
  assert.equal(guard.shouldBlockPointer(2200, rect(100, 360, 320, 180)), true);
  assert.equal(guard.shouldBlockPointer(2699, rect(100, 360, 320, 180)), true);
  assert.equal(guard.shouldBlockPointer(2700, rect(100, 360, 320, 180)), false);
});

test("AimGuard handles clock skew and zero-size rects safely", () => {
  const guard = new AimGuard({ now: 5000 });
  guard.mount(rect(100, 300, 320, 180), 5000);
  assert.equal(guard.noteRect(rect(0, 0, 0, 0), 5100), false);
  assert.equal(guard.remainingMs(4900), AIM_GUARD_MS);
  assert.equal(guard.isSettled(4900), false);
});
