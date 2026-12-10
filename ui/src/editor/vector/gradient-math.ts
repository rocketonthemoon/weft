/** Pure math helpers for SVG <linearGradient> angle & endpoint coordinates. */

export function linearCoordsFromAngle(deg: number): { x1: string; y1: string; x2: string; y2: string } {
  const rad = ((deg - 90) * Math.PI) / 180;
  const dx = Math.cos(rad) * 50;
  const dy = Math.sin(rad) * 50;
  const fmt = (n: number) => `${Math.round((50 + n) * 10) / 10}%`;
  return { x1: fmt(-dx), y1: fmt(-dy), x2: fmt(dx), y2: fmt(dy) };
}

export function angleFromLinearAttrs(attrs: Record<string, string> | undefined): number {
  if (!attrs) return 135;
  const rawVals = [attrs.x1, attrs.y1, attrs.x2, attrs.y2].filter((v): v is string => v != null && v.trim() !== "");
  const anyPct = rawVals.some((v) => v.trim().endsWith("%"));
  const parsedVals = rawVals.map((v) => parseFloat(v)).filter(Number.isFinite);
  const unitless = !anyPct && parsedVals.length > 0 && parsedVals.every((n) => Math.abs(n) <= 1);
  const numPct = (v: string | undefined, fallbackPct: number) => {
    if (!v || v.trim() === "") return fallbackPct;
    const n = parseFloat(v);
    if (!Number.isFinite(n)) return fallbackPct;
    return unitless && !v.trim().endsWith("%") ? n * 100 : n;
  };
  // SVG spec defaults for <linearGradient>: x1=0%, y1=0%, x2=100%, y2=0%
  const x1 = numPct(attrs.x1, 0), y1 = numPct(attrs.y1, 0);
  const x2 = numPct(attrs.x2, 100), y2 = numPct(attrs.y2, 0);
  const deg = Math.round((Math.atan2(y2 - y1, x2 - x1) * 180) / Math.PI + 90);
  return ((deg % 360) + 360) % 360;
}
