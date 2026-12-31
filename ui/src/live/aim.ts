/** Anti-misclick timing and geometry guards for Stop→Send transitions and permission/run cards. */

export const LATE_STOP_MS = 400;
export const LATE_STOP_MARGIN_PX = 12;
export const AIM_GUARD_MS = 500;
export const AIM_SHIFT_PX = 6;

export interface AimRect {
  left: number;
  top: number;
  right: number;
  bottom: number;
  width: number;
  height: number;
}

export type RectLike = Pick<AimRect, "left" | "top" | "width" | "height"> &
  Partial<Pick<AimRect, "right" | "bottom">>;

export function toAimRect(r: RectLike): AimRect {
  const right = r.right ?? r.left + r.width;
  const bottom = r.bottom ?? r.top + r.height;
  return { left: r.left, top: r.top, right, bottom, width: r.width, height: r.height };
}

export function pointInOrNearRect(x: number, y: number, r: AimRect, margin = LATE_STOP_MARGIN_PX): boolean {
  return x >= r.left - margin && x <= r.right + margin && y >= r.top - margin && y <= r.bottom + margin;
}

export function rectsOverlapOrNear(a: AimRect, b: AimRect, margin = LATE_STOP_MARGIN_PX): boolean {
  return (
    a.left - margin <= b.right &&
    a.right + margin >= b.left &&
    a.top - margin <= b.bottom &&
    a.bottom + margin >= b.top
  );
}

export function maxRectDelta(a: AimRect, b: AimRect): number {
  return Math.max(
    Math.abs(a.left - b.left),
    Math.abs(a.top - b.top),
    Math.abs(a.right - b.right),
    Math.abs(a.bottom - b.bottom),
  );
}

export interface LateStopOptions {
  windowMs?: number;
  marginPx?: number;
}

/**
 * Guards against late clicks meant for a Stop button that just turned into a Send button.
 * Ignores pointer clicks arriving within `windowMs` (default 400ms) at roughly the same location.
 */
export class LateStop {
  windowMs: number;
  marginPx: number;
  lastRect: AimRect | null = null;
  goneAt: number | null = null;

  constructor(options: LateStopOptions = {}) {
    this.windowMs = options.windowMs ?? LATE_STOP_MS;
    this.marginPx = options.marginPx ?? LATE_STOP_MARGIN_PX;
  }

  noteStopGone(rect: RectLike | null, now = Date.now()): void {
    if (!rect || rect.width <= 0 || rect.height <= 0) {
      this.clear();
      return;
    }
    this.lastRect = toAimRect(rect);
    this.goneAt = now;
  }

  clear(): void {
    this.lastRect = null;
    this.goneAt = null;
  }

  shouldIgnore(click: {
    x?: number;
    y?: number;
    rect?: RectLike | null;
    now?: number;
    isPointer?: boolean;
  }): boolean {
    if (click.isPointer === false) return false;
    if (this.goneAt === null || this.lastRect === null) return false;
    const now = click.now ?? Date.now();
    const elapsed = now - this.goneAt;
    if (elapsed >= this.windowMs) {
      this.clear();
      return false;
    }
    if (elapsed < 0) return false;
    if (typeof click.x === "number" && typeof click.y === "number") {
      return pointInOrNearRect(click.x, click.y, this.lastRect, this.marginPx);
    }
    if (click.rect && click.rect.width > 0 && click.rect.height > 0) {
      return rectsOverlapOrNear(this.lastRect, toAimRect(click.rect), this.marginPx);
    }
    return false;
  }

  shouldIgnoreEvent(
    e: { detail: number; clientX: number; clientY: number },
    now = Date.now(),
  ): boolean {
    if (e.detail === 0) return false;
    return this.shouldIgnore({ x: e.clientX, y: e.clientY, now, isPointer: true });
  }
}

export interface AimGuardOptions {
  windowMs?: number;
  shiftPx?: number;
  now?: number;
}

/**
 * Guards permission/risky action buttons against accidental pointer clicks immediately
 * after mount or a significant layout shift (default 500ms settle window).
 */
export class AimGuard {
  windowMs: number;
  shiftPx: number;
  startedAt: number;
  lastRect: AimRect | null = null;

  constructor(options: AimGuardOptions = {}) {
    this.windowMs = options.windowMs ?? AIM_GUARD_MS;
    this.shiftPx = options.shiftPx ?? AIM_SHIFT_PX;
    this.startedAt = options.now ?? Date.now();
  }

  mount(rect: RectLike | null = null, now = Date.now()): void {
    this.startedAt = now;
    this.lastRect = rect && rect.width > 0 && rect.height > 0 ? toAimRect(rect) : null;
  }

  /**
   * Records the card's current bounding rect. Returns true if it shifted beyond `shiftPx`
   * (resetting the settle timer); false otherwise. Keeps the baseline rect on small jitter
   * so cumulative drift is still caught.
   */
  noteRect(rect: RectLike | null, now = Date.now()): boolean {
    if (!rect || rect.width <= 0 || rect.height <= 0) return false;
    const next = toAimRect(rect);
    if (!this.lastRect) {
      this.lastRect = next;
      return false;
    }
    if (maxRectDelta(this.lastRect, next) > this.shiftPx) {
      this.lastRect = next;
      this.startedAt = now;
      return true;
    }
    return false;
  }

  remainingMs(now = Date.now()): number {
    const elapsed = now - this.startedAt;
    if (elapsed < 0) return this.windowMs;
    return Math.max(0, this.windowMs - elapsed);
  }

  isSettled(now = Date.now()): boolean {
    return this.remainingMs(now) === 0;
  }

  shouldBlockPointer(now = Date.now(), rect?: RectLike | null): boolean {
    if (rect) this.noteRect(rect, now);
    return !this.isSettled(now);
  }

  shouldBlockEvent(e: { detail: number }, now = Date.now(), rect?: RectLike | null): boolean {
    if (e.detail === 0) return false;
    return this.shouldBlockPointer(now, rect);
  }
}
