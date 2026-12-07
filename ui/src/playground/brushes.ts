// Brush geometry, pressure/velocity dynamics, color conversion, and Canvas2D dab rendering.
import type { BrushConfig, DabPoint, PaintSample } from "./types.ts";

export function clamp(v: number, lo: number, hi: number): number {
  return v < lo ? lo : v > hi ? hi : v;
}

/** Deterministic Mulberry32 PRNG for reproducible brush stroke execution. */
export function createSeededRng(seed: number): () => number {
  let state = (seed >>> 0) || 1;
  return () => {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export function hexToRgb(hex: string): [number, number, number] {
  const clean = hex.trim().replace(/^#/, "");
  if (clean.length === 3) {
    return [
      parseInt(clean[0] + clean[0], 16) || 0,
      parseInt(clean[1] + clean[1], 16) || 0,
      parseInt(clean[2] + clean[2], 16) || 0,
    ];
  }
  const n = parseInt(clean.slice(0, 6), 16);
  if (!Number.isFinite(n)) return [0, 0, 0];
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

export function rgbToHex(r: number, g: number, b: number): string {
  const c = (n: number) => clamp(Math.round(n), 0, 255).toString(16).padStart(2, "0");
  return `#${c(r)}${c(g)}${c(b)}`;
}

export function hsvToRgb(h: number, s: number, v: number): [number, number, number] {
  const hh = ((h % 360) + 360) % 360;
  const ss = clamp(s, 0, 1);
  const vv = clamp(v, 0, 1);
  const c = vv * ss;
  const x = c * (1 - Math.abs(((hh / 60) % 2) - 1));
  const m = vv - c;
  let r = 0, g = 0, b = 0;
  if (hh < 60) { r = c; g = x; }
  else if (hh < 120) { r = x; g = c; }
  else if (hh < 180) { g = c; b = x; }
  else if (hh < 240) { g = x; b = c; }
  else if (hh < 300) { r = x; b = c; }
  else { r = c; b = x; }
  return [Math.round((r + m) * 255), Math.round((g + m) * 255), Math.round((b + m) * 255)];
}

export function rgbToHsv(r: number, g: number, b: number): [number, number, number] {
  const rr = clamp(r, 0, 255) / 255;
  const gg = clamp(g, 0, 255) / 255;
  const bb = clamp(b, 0, 255) / 255;
  const max = Math.max(rr, gg, bb);
  const min = Math.min(rr, gg, bb);
  const d = max - min;
  let h = 0;
  if (d > 1e-6) {
    if (max === rr) h = 60 * (((gg - bb) / d) % 6);
    else if (max === gg) h = 60 * ((bb - rr) / d + 2);
    else h = 60 * ((rr - gg) / d + 4);
  }
  if (h < 0) h += 360;
  const s = max <= 1e-6 ? 0 : d / max;
  return [h, s, max];
}

/**
 * Computes evenly spaced brush dabs along a segment from `prev` to `cur`, smoothly interpolating
 * stylus pressure or mouse-speed taper. Returns dabs and leftover spacing distance.
 */
export function interpolateDabs(
  prev: PaintSample,
  cur: PaintSample,
  cfg: BrushConfig,
  carryDist = 0,
  prevRadius?: number,
): { dabs: DabPoint[]; nextCarry: number; lastRadius: number } {
  const dx = cur.x - prev.x;
  const dy = cur.y - prev.y;
  const segLen = Math.hypot(dx, dy);
  const baseRadius = Math.max(0.5, cfg.size * 0.5);
  const angle = segLen > 0.05 ? Math.atan2(dy, dx) : 0;

  const isPen = cur.pointerType === "pen" || (cur.pressure > 0 && cur.pressure < 1 && Math.abs(cur.pressure - 0.5) > 0.03);
  let dyn = 1;
  if (isPen) {
    dyn = clamp(cur.pressure || 0.5, 0.08, 1);
  } else if (cfg.taperMouse) {
    const dt = Math.max(4, cur.t - prev.t || 16);
    const speed = segLen / dt;
    dyn = clamp(1.02 - speed * 0.34, 0.28, 1.02);
  }

  const targetRadius = cfg.pressureSize ? Math.max(0.5, baseRadius * dyn) : baseRadius;
  const startRadius = prevRadius ?? targetRadius;
  const smoothRadius = startRadius * 0.6 + targetRadius * 0.4;
  const stepPx = Math.max(0.75, Math.min(24, smoothRadius * 2 * clamp(cfg.spacing, 0.04, 0.6)));
  const alpha = clamp(cfg.flow * (cfg.pressureFlow ? 0.25 + 0.75 * dyn : 1), 0.01, 1);

  if (segLen < 0.05) {
    if (carryDist === 0 && prevRadius === undefined) {
      return {
        dabs: [{ x: cur.x, y: cur.y, radius: smoothRadius, alpha, angle }],
        nextCarry: stepPx,
        lastRadius: smoothRadius,
      };
    }
    return { dabs: [], nextCarry: carryDist, lastRadius: smoothRadius };
  }

  const dabs: DabPoint[] = [];
  let d = carryDist;
  while (d <= segLen) {
    const u = d / segLen;
    const r = startRadius + (smoothRadius - startRadius) * u;
    dabs.push({
      x: prev.x + dx * u,
      y: prev.y + dy * u,
      radius: Math.max(0.5, r),
      alpha,
      angle,
    });
    d += stepPx;
  }
  return { dabs, nextCarry: d - segLen, lastRadius: smoothRadius };
}
