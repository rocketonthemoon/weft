// Canvas2D brush tip generator, dab stamping, and wet-smudge pixel blending for Playground.
import { clamp, hexToRgb } from "./brushes.ts";
import type { BrushConfig, DabPoint } from "./types.ts";

function hash2(a: number, b: number): number {
  const x = Math.sin(a * 12.9898 + b * 78.233) * 43758.5453;
  return x - Math.floor(x);
}

const tipCache = new Map<string, HTMLCanvasElement>();

/** Builds a cached offscreen stamp canvas for crisp/soft/textured Canvas2D brush painting. */
export function getBrushTipCanvas(cfg: BrushConfig, color: string): HTMLCanvasElement {
  const sizePx = Math.max(4, Math.min(256, Math.round(cfg.size)));
  const hard = Math.round(clamp(cfg.hardness, 0, 1) * 20);
  const gr = Math.round(clamp(cfg.grain, 0, 1) * 10);
  const key = `${cfg.preset}|${sizePx}|${hard}|${gr}|${cfg.preset === "eraser" ? "erase" : color}`;
  const hit = tipCache.get(key);
  if (hit) return hit;

  if (tipCache.size > 96) {
    const oldest = tipCache.keys().next().value;
    if (oldest) tipCache.delete(oldest);
  }

  const canvas = document.createElement("canvas");
  canvas.width = sizePx;
  canvas.height = sizePx;
  const ctx = canvas.getContext("2d");
  if (!ctx) return canvas;

  const half = sizePx * 0.5;
  const [r, g, b] = hexToRgb(cfg.preset === "eraser" ? "#000000" : color);

  if (cfg.preset === "oil") {
    const tufts = Math.max(12, Math.min(44, Math.round(sizePx * 1.1)));
    for (let i = 0; i < tufts; i++) {
      const ang = hash2(i, 1) * Math.PI * 2;
      const radDist = Math.sqrt(hash2(i, 2)) * half * 0.72;
      const tx = half + Math.cos(ang) * radDist;
      const ty = half + Math.sin(ang) * radDist * 0.72;
      const tr = Math.max(1, half * (0.14 + hash2(i, 3) * 0.24));
      const grad = ctx.createRadialGradient(tx, ty, 0, tx, ty, tr);
      const peak = 0.55 + hash2(i, 4) * 0.45;
      grad.addColorStop(0, `rgba(${r},${g},${b},${peak.toFixed(2)})`);
      grad.addColorStop(clamp(cfg.hardness, 0.2, 0.9), `rgba(${r},${g},${b},${(peak * 0.55).toFixed(2)})`);
      grad.addColorStop(1, `rgba(${r},${g},${b},0)`);
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(tx, ty, tr, 0, Math.PI * 2);
      ctx.fill();
    }
  } else {
    const grad = ctx.createRadialGradient(half, half, 0, half, half, half);
    const inner = clamp(cfg.hardness, 0.02, 0.96);
    if (cfg.preset === "watercolor") {
      grad.addColorStop(0, `rgba(${r},${g},${b},0.65)`);
      grad.addColorStop(0.65, `rgba(${r},${g},${b},0.8)`);
      grad.addColorStop(0.9, `rgba(${r},${g},${b},1)`);
      grad.addColorStop(1, `rgba(${r},${g},${b},0)`);
    } else {
      grad.addColorStop(0, `rgba(${r},${g},${b},1)`);
      grad.addColorStop(inner * 0.75, `rgba(${r},${g},${b},0.85)`);
      grad.addColorStop(clamp(inner + 0.15, inner, 0.98), `rgba(${r},${g},${b},0.28)`);
      grad.addColorStop(1, `rgba(${r},${g},${b},0)`);
    }
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, sizePx, sizePx);
  }

  if (cfg.grain > 0.05) {
    const img = ctx.getImageData(0, 0, sizePx, sizePx);
    const d = img.data;
    const strength = clamp(cfg.grain, 0, 1);
    for (let y = 0; y < sizePx; y++) {
      for (let x = 0; x < sizePx; x++) {
        const idx = (y * sizePx + x) * 4;
        if (d[idx + 3] === 0) continue;
        const n = hash2(x * 0.75, y * 0.75);
        const mask = 1 - strength * 0.72 * n;
        d[idx + 3] = Math.round(d[idx + 3] * mask);
      }
    }
    ctx.putImageData(img, 0, 0);
  }

  tipCache.set(key, canvas);
  return canvas;
}

/** Stamps a single brush dab onto a target stroke buffer canvas. */
export function stampDab(
  ctx: CanvasRenderingContext2D,
  dab: DabPoint,
  cfg: BrushConfig,
  color: string,
) {
  const tip = getBrushTipCanvas(cfg, color);
  const d = Math.max(1, dab.radius * 2);
  ctx.save();
  ctx.globalAlpha = dab.alpha;
  ctx.translate(dab.x, dab.y);
  if (cfg.preset === "oil") ctx.rotate(dab.angle);
  ctx.drawImage(tip, -d * 0.5, -d * 0.5, d, d);
  ctx.restore();
}

/** Applies a soft wet-smudge dab dragging pixels along `dab.angle` on `layerCtx`. */
export function applySmudgeDab(
  layerCtx: CanvasRenderingContext2D,
  prevPt: { x: number; y: number },
  dab: DabPoint,
  strength: number,
  scratchCanvas: HTMLCanvasElement,
) {
  const dia = Math.max(4, Math.round(dab.radius * 2));
  const sx = Math.round(prevPt.x - dab.radius);
  const sy = Math.round(prevPt.y - dab.radius);
  const sctx = scratchCanvas.getContext("2d");
  if (!sctx) return;
  if (scratchCanvas.width !== dia || scratchCanvas.height !== dia) {
    scratchCanvas.width = dia;
    scratchCanvas.height = dia;
  }
  sctx.clearRect(0, 0, dia, dia);
  sctx.save();
  sctx.beginPath();
  sctx.arc(dia * 0.5, dia * 0.5, dia * 0.5, 0, Math.PI * 2);
  sctx.clip();
  sctx.drawImage(layerCtx.canvas, sx, sy, dia, dia, 0, 0, dia, dia);
  sctx.restore();

  sctx.save();
  sctx.globalCompositeOperation = "destination-in";
  const grad = sctx.createRadialGradient(dia * 0.5, dia * 0.5, 0, dia * 0.5, dia * 0.5, dia * 0.5);
  grad.addColorStop(0, "rgba(0,0,0,1)");
  grad.addColorStop(0.6, "rgba(0,0,0,0.65)");
  grad.addColorStop(1, "rgba(0,0,0,0)");
  sctx.fillStyle = grad;
  sctx.fillRect(0, 0, dia, dia);
  sctx.restore();

  layerCtx.save();
  layerCtx.globalAlpha = clamp(strength, 0.08, 0.92);
  layerCtx.drawImage(scratchCanvas, dab.x - dab.radius, dab.y - dab.radius, dia, dia);
  layerCtx.restore();
}
