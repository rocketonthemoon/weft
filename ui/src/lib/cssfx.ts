// Reading and writing the CSS behind the inspector's Shadows and Border editors. A layer keeps plain CSS
// (`box-shadow`, `border`), so agents and the code export see exactly what the editors show. These turn that CSS into
// a list of fields and back. A value they can't read (var() lengths, calc(), per-side borders) returns null, and the
// inspector then falls back to the raw CSS field, so nothing an agent wrote gets rewritten behind its back.

export type Shadow = { inset: boolean, x: string, y: string, blur: string, spread: string, color: string };
export type Border = { width: string, style: string, color: string };

export const NEW_SHADOW: Shadow = { inset: false, x: "0", y: "4px", blur: "12px", spread: "0", color: "rgba(15, 23, 42, 0.16)" };
export const NEW_INNER_SHADOW: Shadow = { inset: true, x: "0", y: "2px", blur: "4px", spread: "0", color: "rgba(15, 23, 42, 0.12)" };
export const NEW_BORDER: Border = { width: "1px", style: "solid", color: "#d4d8e0" };
export const BORDER_STYLES = ["solid", "dashed", "dotted", "double"];

const LENGTH = /^-?(\d+\.?\d*|\.\d+)(px|rem|em|%)?$/i;
const BORDER_WIDTH_WORDS = new Set(["thin", "medium", "thick"]);
const BORDER_STYLE_WORDS = new Set(["none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset"]);

/** Splits on `sep` outside brackets, so the commas inside rgba(…) or var(…, …) stay put. */
export function splitTopLevel(s: string, sep: "," | " "): string[] {
  const out: string[] = [];
  let depth = 0, cur = "";
  for (const ch of s) {
    if (ch === "(") depth++;
    else if (ch === ")") depth = Math.max(0, depth - 1);
    if (depth === 0 && (sep === " " ? /\s/.test(ch) : ch === sep)) {
      if (cur.trim()) out.push(cur.trim());
      cur = "";
      continue;
    }
    cur += ch;
  }
  if (cur.trim()) out.push(cur.trim());
  return out;
}

/** A length as the field shows it: "4px" → "4", "0" → "0", "1.5rem" stays. */
export function lengthField(v: string): string {
  const m = /^(-?(?:\d+\.?\d*|\.\d+))px$/i.exec(v.trim());
  return m ? String(Number(m[1])) : v.trim();
}

/** A length as CSS wants it: a bare number becomes px (0 stays 0). Returns null for anything that isn't a length. */
export function lengthCss(v: string): string | null {
  const t = String(v).trim();
  if (t === "") return "0";
  if (!LENGTH.test(t)) return null;
  return /^-?(\d+\.?\d*|\.\d+)$/.test(t) ? (Number(t) === 0 ? "0" : `${Number(t)}px`) : t;
}

/** The shadows in a box-shadow value; [] for none; null when a part can't be shown as fields. */
export function parseShadows(value: unknown): Shadow[] | null {
  const v = String(value ?? "").trim();
  if (v === "" || v === "none") return [];
  const list: Shadow[] = [];
  for (const part of splitTopLevel(v, ",")) {
    const tokens = splitTopLevel(part, " ");
    let inset = false, splitAfterColor = false;
    const lengths: string[] = [];
    const rest: string[] = [];
    for (const t of tokens) {
      if (t.toLowerCase() === "inset") inset = true;
      else if (LENGTH.test(t)) {
        // The colour may come first or last, but the lengths go together: split around it, it's left to the raw field.
        if (rest.length && lengths.length && !splitAfterColor) return null;
        if (rest.length) splitAfterColor = true;
        lengths.push(t);
      } else rest.push(t);
    }
    if (lengths.length < 2 || lengths.length > 4 || rest.length > 1) return null;
    const [x, y, blur = "0", spread = "0"] = lengths;
    list.push({ inset, x, y, blur, spread, color: rest[0] || "currentcolor" });
  }
  return list;
}

/** box-shadow for a list of shadows; "" for none, which clears the property. */
export function formatShadows(list: Shadow[]): string {
  return list.map((s) => {
    const parts = [lengthCss(s.x) ?? "0", lengthCss(s.y) ?? "0", lengthCss(s.blur) ?? "0", lengthCss(s.spread) ?? "0", s.color.trim() || "currentcolor"];
    return (s.inset ? ["inset", ...parts] : parts).join(" ");
  }).join(", ");
}

/** The border shorthand as fields; "none" when there's no border; null when it can't be shown as fields. */
export function parseBorder(value: unknown): Border | "none" | null {
  const v = String(value ?? "").trim();
  if (v === "" || v === "none" || v === "0") return "none";
  let width = "", style = "", color = "";
  for (const t of splitTopLevel(v, " ")) {
    const low = t.toLowerCase();
    if (!width && (LENGTH.test(t) || BORDER_WIDTH_WORDS.has(low))) width = t;
    else if (!style && BORDER_STYLE_WORDS.has(low)) style = low;
    else if (!color) color = t;
    else return null;
  }
  if (style === "none" || style === "hidden") return "none";
  return { width: width || "medium", style: style || "none", color: color || "currentcolor" };
}

export function formatBorder(b: Border): string {
  const width = lengthCss(b.width) ?? (BORDER_WIDTH_WORDS.has(b.width.trim()) ? b.width.trim() : "1px");
  return [width, b.style || "solid", b.color.trim() || "currentcolor"].join(" ");
}

/** A color as hex plus opacity for a swatch and a % field; null for var(), named colors and other forms. */
export function colorParts(c: string): { hex: string, alpha: number } | null {
  const t = c.trim().toLowerCase();
  let m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/.exec(t);
  if (m) {
    let h = m[1];
    if (h.length <= 4) h = [...h].map((x) => x + x).join("");
    const alpha = h.length === 8 ? Math.round((parseInt(h.slice(6), 16) / 255) * 100) / 100 : 1;
    return { hex: `#${h.slice(0, 6)}`, alpha };
  }
  m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)(?:\s*[,/]\s*([\d.]+%?))?\s*\)$/.exec(t);
  if (m) {
    const ch = [m[1], m[2], m[3]].map((x) => Math.max(0, Math.min(255, Math.round(Number(x)))));
    let alpha = m[4] == null ? 1 : m[4].endsWith("%") ? Number(m[4].slice(0, -1)) / 100 : Number(m[4]);
    alpha = Math.max(0, Math.min(1, alpha));
    return { hex: `#${ch.map((x) => x.toString(16).padStart(2, "0")).join("")}`, alpha: Math.round(alpha * 100) / 100 };
  }
  return null;
}

/** A hex color with an opacity (0–1) as CSS: the plain hex when opaque, rgba() otherwise. */
export function withAlpha(hex: string, alpha: number): string {
  const h = hex.replace("#", "");
  if (!/^[0-9a-f]{6}$/i.test(h)) return hex;
  const a = Math.round(Math.max(0, Math.min(1, alpha)) * 100) / 100;
  if (a >= 1) return `#${h.toLowerCase()}`;
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16));
  return `rgba(${r}, ${g}, ${b}, ${a})`;
}

// ---------------------------------------------------------------- fills
// A layer's fills are its background layers, top first, as Sketch and Figma list them: CSS background-image layers
// (gradients; a solid fill above another one is a one-colour linear-gradient) and, at the bottom, background-color.
// An image (url()) layer is kept as it is and listed as an image fill.

export type Stop = { color: string, pos: number };
export type Fill =
  | { kind: "solid", color: string }
  | { kind: "linear", angle: number, stops: Stop[] }
  | { kind: "radial", shape: "circle" | "ellipse", stops: Stop[] }
  | { kind: "image", css: string };

export const NEW_FILL: Fill = { kind: "solid", color: "#d9d9d9" };

const SIDE_ANGLES: Record<string, number> = { "to top": 0, "to right": 90, "to bottom": 180, "to left": 270 };
const IMAGE_FN = /^(repeating-)?(linear|radial|conic)-gradient\(|^url\(|^image-set\(/i;

function inner(fn: string): string | null {
  const open = fn.indexOf("(");
  return open > 0 && fn.endsWith(")") ? fn.slice(open + 1, -1) : null;
}

function parseStops(args: string[]): Stop[] | null {
  const stops: { color: string, pos: number | null }[] = [];
  for (const a of args) {
    const t = splitTopLevel(a, " ");
    if (t.length === 1) stops.push({ color: t[0], pos: null });
    else if (t.length === 2 && /^-?[\d.]+%$/.test(t[1])) stops.push({ color: t[0], pos: Number(t[1].slice(0, -1)) });
    else return null; // px positions, two positions per stop, colour hints: left to the raw field
  }
  if (stops.length < 2) return null;
  // Missing positions are spread evenly between their neighbours, as CSS does.
  if (stops[0].pos == null) stops[0].pos = 0;
  if (stops[stops.length - 1].pos == null) stops[stops.length - 1].pos = 100;
  for (let i = 1; i < stops.length; i++) {
    if (stops[i].pos != null) continue;
    let j = i;
    while (stops[j].pos == null) j++;
    const from = stops[i - 1].pos as number, to = stops[j].pos as number;
    for (let k = i; k < j; k++) stops[k].pos = Math.round((from + ((to - from) * (k - i + 1)) / (j - i + 1)) * 100) / 100;
  }
  return stops.map((s) => ({ color: s.color, pos: s.pos as number }));
}

/** One background layer (no trailing colour) as a fill; null when it isn't one the fields can show. */
export function parseFillLayer(layer: string): Fill | null {
  const t = layer.trim();
  const low = t.toLowerCase();
  if (/^url\(|^image-set\(/.test(low)) return { kind: "image", css: t };
  const body = inner(t);
  if (body == null) return null;
  const args = splitTopLevel(body, ",");
  if (low.startsWith("linear-gradient(")) {
    let angle = 180;
    const first = args[0]?.trim().toLowerCase() || "";
    const deg = /^(-?[\d.]+)(deg|turn)$/.exec(first);
    if (deg) { angle = deg[2] === "turn" ? Number(deg[1]) * 360 : Number(deg[1]); args.shift(); }
    else if (first.startsWith("to ")) {
      if (!(first in SIDE_ANGLES)) return null; // corners depend on the box's shape: raw field
      angle = SIDE_ANGLES[first];
      args.shift();
    }
    const stops = parseStops(args);
    if (!stops) return null;
    // Two stops of one colour is how a solid fill sits above another fill.
    if (stops.length === 2 && stops[0].color === stops[1].color && stops[0].pos === 0 && stops[1].pos === 100) return { kind: "solid", color: stops[0].color };
    return { kind: "linear", angle: ((angle % 360) + 360) % 360, stops };
  }
  if (low.startsWith("radial-gradient(")) {
    let shape: "circle" | "ellipse" = "ellipse";
    const first = args[0]?.trim().toLowerCase() || "";
    if (first === "circle" || first === "ellipse") { shape = first; args.shift(); }
    else if (/^(circle|ellipse|closest|farthest|at )/.test(first)) return null;
    const stops = parseStops(args);
    return stops ? { kind: "radial", shape, stops } : null;
  }
  return null;
}

/** The fills behind `background`, `background-image` and `background-color`; null when the fields can't show them. */
export function parseFills(styles: { background?: unknown, backgroundImage?: unknown, backgroundColor?: unknown }): Fill[] | null {
  const fills: Fill[] = [];
  let color = "";
  const shorthand = String(styles.background ?? "").trim();
  if (shorthand && shorthand !== "none") {
    const layers = splitTopLevel(shorthand, ",");
    for (let i = 0; i < layers.length; i++) {
      const tokens = splitTopLevel(layers[i], " ");
      const last = i === layers.length - 1;
      const image = tokens.filter((x) => IMAGE_FN.test(x));
      const other = tokens.filter((x) => !IMAGE_FN.test(x));
      // Only the last layer may carry a colour; sizes, positions and repeats are left to the raw field.
      if (image.length > 1 || other.length > (last ? 1 : 0)) return null;
      if (image.length) {
        const f = parseFillLayer(image[0]);
        if (!f) return null;
        fills.push(f);
      }
      if (other.length) color = other[0];
    }
  }
  const img = String(styles.backgroundImage ?? "").trim();
  if (img && img !== "none") {
    for (const layer of splitTopLevel(img, ",")) {
      const f = parseFillLayer(layer);
      if (!f) return null;
      fills.push(f);
    }
  }
  const bg = String(styles.backgroundColor ?? "").trim();
  if (bg) color = bg;
  if (color && color !== "transparent") fills.push({ kind: "solid", color });
  return fills;
}

function stopsCss(stops: Stop[]): string {
  return stops.map((s) => `${s.color.trim() || "transparent"} ${Math.round(s.pos * 100) / 100}%`).join(", ");
}

/** One fill as a background-image layer (a solid one as a one-colour gradient). */
export function fillLayerCss(f: Fill): string {
  if (f.kind === "solid") return `linear-gradient(${f.color}, ${f.color})`;
  if (f.kind === "linear") return `linear-gradient(${Math.round(f.angle * 100) / 100}deg, ${stopsCss(f.stops)})`;
  if (f.kind === "radial") return `radial-gradient(${f.shape}, ${stopsCss(f.stops)})`;
  return f.css;
}

/**
 * The styles that give a layer these fills: a solid fill at the bottom stays background-color (what a single fill has
 * always been), everything above it goes to background-image, and the `background` shorthand is cleared so it can't
 * fight them. `inherited` says a class sets fills, so an empty list must hide them explicitly.
 */
export function fillStyles(fills: Fill[], inherited = false): Record<string, string | null> {
  const list = [...fills];
  const bottom = list.length && list[list.length - 1].kind === "solid" ? (list.pop() as { color: string }).color : null;
  const images = list.map(fillLayerCss).join(", ");
  return {
    background: null,
    backgroundImage: images || (inherited ? "none" : null),
    backgroundColor: bottom || (inherited ? "transparent" : null),
  };
}

/** A fill turned into another kind, keeping its colours. */
export function convertFill(f: Fill, kind: Fill["kind"]): Fill {
  if (f.kind === kind) return f;
  const colors = f.kind === "solid" ? [f.color] : f.kind === "image" ? ["#d9d9d9"] : f.stops.map((s) => s.color);
  const first = colors[0];
  const parts = colorParts(first);
  const fade = parts ? withAlpha(parts.hex, 0) : "transparent";
  const stops: Stop[] = f.kind === "linear" || f.kind === "radial" ? f.stops : [{ color: first, pos: 0 }, { color: colors[1] ?? fade, pos: 100 }];
  if (kind === "solid") return { kind: "solid", color: first };
  if (kind === "linear") return { kind: "linear", angle: f.kind === "linear" ? f.angle : 180, stops };
  if (kind === "radial") return { kind: "radial", shape: f.kind === "radial" ? f.shape : "ellipse", stops };
  return f;
}

/** Reverses a gradient's stops and mirrors their positions (0–100%). */
export function reverseStops(stops: Stop[]): Stop[] {
  return [...stops].reverse().map((s) => ({ ...s, pos: Math.round((100 - s.pos) * 100) / 100 }));
}

/** Evenly spreads stops from 0% to 100% while keeping their sorted order. */
export function distributeStops(stops: Stop[]): Stop[] {
  if (stops.length <= 1) return stops;
  const sorted = [...stops].sort((a, b) => a.pos - b.pos);
  return sorted.map((s, idx) => ({
    ...s,
    pos: Math.round((idx / (sorted.length - 1)) * 10000) / 100,
  }));
}

/** Extracts a CSS custom property reference from a color string (`var(--name, fallback)`). */
export function cssVarRef(color: string): { name: string, fallback: string } | null {
  const m = /^\s*var\(\s*(--[\w-]+)\s*(?:,\s*([^)]*))?\)\s*$/i.exec(color);
  return m ? { name: m[1], fallback: (m[2] ?? "").trim() } : null;
}

/** Interpolates a stop colour at `pos` (0–100%) from surrounding stops when their colours resolve cleanly. */
export function interpolateStopColor(stops: Stop[], pos: number, resolve: (v: string) => string): string {
  const sorted = [...stops].sort((a, b) => a.pos - b.pos);
  if (!sorted.length) return "#d9d9d9";
  if (pos <= sorted[0].pos) return sorted[0].color;
  if (pos >= sorted[sorted.length - 1].pos) return sorted[sorted.length - 1].color;
  let left = sorted[0], right = sorted[sorted.length - 1];
  for (let i = 0; i < sorted.length - 1; i++) {
    if (pos >= sorted[i].pos && pos <= sorted[i + 1].pos) {
      left = sorted[i];
      right = sorted[i + 1];
      break;
    }
  }
  const span = right.pos - left.pos;
  const t = span <= 0 ? 0 : Math.max(0, Math.min(1, (pos - left.pos) / span));
  const a = colorParts(resolve(left.color));
  const b = colorParts(resolve(right.color));
  if (!a || !b) return left.color;
  const ch = [1, 3, 5].map((off) => {
    const c1 = parseInt(a.hex.slice(off, off + 2), 16);
    const c2 = parseInt(b.hex.slice(off, off + 2), 16);
    return Math.round(c1 + (c2 - c1) * t).toString(16).padStart(2, "0");
  });
  return withAlpha(`#${ch.join("")}`, a.alpha + (b.alpha - a.alpha) * t);
}

/** Extracts the URL inside `url(...)` for display/editing. */
export function extractImageUrl(css: string): string {
  const m = /^\s*url\(\s*(?:"([^"]*)"|'([^']*)'|([^)]*))\s*\)\s*$/i.exec(css);
  return m ? (m[1] ?? m[2] ?? m[3] ?? "").trim() : css.trim();
}

/** Formats an image URL (or existing `url(...)` / `image-set(...)`) into valid CSS `background-image`. */
export function formatImageCss(raw: string): string {
  const t = raw.trim();
  if (!t) return "";
  if (/^(url|image-set)\(/i.test(t)) return t;
  const safe = t.replace(/"/g, '\\"');
  return `url("${safe}")`;
}

/** Whether a raw or resolved CSS value represents a colour (used to filter `:root` variables for the token picker). */
export function isColorValue(raw: string, resolve: (v: string) => string): boolean {
  const resolved = resolve(raw).trim();
  if (!resolved || /^var\(/i.test(resolved)) return false;
  const cssApi = (globalThis as { CSS?: { supports?: (p: string, v: string) => boolean } }).CSS;
  if (cssApi?.supports) return cssApi.supports("color", resolved);
  return /^(#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})|(rgba?|hsla?|oklch|oklab|lch|lab|color)\(|transparent$|currentcolor$)/i.test(resolved);
}

// ---------------------------------------------------------------- non-destructive hidden layer helpers

export type HiddenEntry<T> = { index: number, item: T };
export type MergedItem<T> = { item: T, hidden: boolean, visIdx: number, hidIdx: number };

export function parseHiddenAttr<T>(raw: unknown): HiddenEntry<T>[] {
  if (typeof raw !== "string" || !raw.trim()) return [];
  try {
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr.filter((x): x is HiddenEntry<T> => Boolean(x && typeof x === "object" && typeof x.index === "number" && "item" in x));
  } catch {
    return [];
  }
}

export function formatHiddenAttr<T>(list: HiddenEntry<T>[]): string | null {
  return list.length ? JSON.stringify(list) : null;
}

/** Interleaves active (visible) items and hidden items back into their preserved visual indices. */
export function mergeVisibleAndHidden<T>(visible: T[], hidden: HiddenEntry<T>[]): MergedItem<T>[] {
  const bySlot = new Map<number, { item: T, hidIdx: number }[]>();
  hidden.forEach((h, hidIdx) => {
    const slot = Math.max(0, Math.round(h.index));
    const bucket = bySlot.get(slot);
    if (bucket) bucket.push({ item: h.item, hidIdx });
    else bySlot.set(slot, [{ item: h.item, hidIdx }]);
  });
  const total = visible.length + hidden.length;
  const out: MergedItem<T>[] = [];
  let vi = 0;
  for (let slot = 0; slot < total; slot++) {
    const hList = bySlot.get(slot);
    if (hList) {
      for (const h of hList) out.push({ item: h.item, hidden: true, visIdx: -1, hidIdx: h.hidIdx });
      bySlot.delete(slot);
    } else if (vi < visible.length) {
      out.push({ item: visible[vi], hidden: false, visIdx: vi, hidIdx: -1 });
      vi++;
    }
  }
  while (vi < visible.length) {
    out.push({ item: visible[vi], hidden: false, visIdx: vi, hidIdx: -1 });
    vi++;
  }
  for (const hList of [...bySlot.entries()].sort((a, b) => a[0] - b[0]).map((e) => e[1])) {
    for (const h of hList) out.push({ item: h.item, hidden: true, visIdx: -1, hidIdx: h.hidIdx });
  }
  return out;
}

/** Splits a merged list back into active visible items and indexed hidden entries. */
export function splitVisibleAndHidden<T>(merged: { item: T, hidden: boolean }[]): { visible: T[], hidden: HiddenEntry<T>[] } {
  const visible: T[] = [];
  const hidden: HiddenEntry<T>[] = [];
  merged.forEach((entry, index) => {
    if (entry.hidden) hidden.push({ index, item: entry.item });
    else visible.push(entry.item);
  });
  return { visible, hidden };
}

// ---------------------------------------------------------------- per-side borders

export type BorderSide = "all" | "top" | "right" | "bottom" | "left";
export const BORDER_SIDE_KEYS: Record<BorderSide, string> = {
  all: "border",
  top: "borderTop",
  right: "borderRight",
  bottom: "borderBottom",
  left: "borderLeft",
};
export const BORDER_SIDES: readonly BorderSide[] = ["all", "top", "right", "bottom", "left"];

// ---------------------------------------------------------------- filters (filter + backdrop-filter)

export type FilterKind = "blur" | "backdrop-blur" | "brightness" | "contrast" | "saturate" | "hue-rotate" | "grayscale";
export type FilterEntry = { kind: FilterKind, value: number };
export type FilterSpec = {
  label: string;
  fn: string;
  target: "filter" | "backdropFilter";
  unit: string;
  min: number;
  max: number;
  step: number;
  def: number;
};

export const FILTER_SPECS: Record<FilterKind, FilterSpec> = {
  blur: { label: "Blur", fn: "blur", target: "filter", unit: "px", min: 0, max: 64, step: 1, def: 4 },
  "backdrop-blur": { label: "Backdrop blur", fn: "blur", target: "backdropFilter", unit: "px", min: 0, max: 64, step: 1, def: 8 },
  brightness: { label: "Brightness", fn: "brightness", target: "filter", unit: "%", min: 0, max: 200, step: 5, def: 120 },
  contrast: { label: "Contrast", fn: "contrast", target: "filter", unit: "%", min: 0, max: 200, step: 5, def: 120 },
  saturate: { label: "Saturate", fn: "saturate", target: "filter", unit: "%", min: 0, max: 200, step: 5, def: 150 },
  "hue-rotate": { label: "Hue rotate", fn: "hue-rotate", target: "filter", unit: "deg", min: -180, max: 180, step: 5, def: 45 },
  grayscale: { label: "Grayscale", fn: "grayscale", target: "filter", unit: "%", min: 0, max: 100, step: 5, def: 100 },
};

export const FILTER_KINDS: readonly FilterKind[] = [
  "blur",
  "backdrop-blur",
  "brightness",
  "contrast",
  "saturate",
  "hue-rotate",
  "grayscale",
];

/** Parses one CSS filter/backdrop-filter string into structured FilterEntry[] + preserved extra filter functions, or null if unparseable. */
export function parseFilterProp(
  value: unknown,
  target: "filter" | "backdropFilter",
): { entries: FilterEntry[], extras: string[] } | null {
  const v = String(value ?? "").trim();
  if (v === "" || v === "none") return { entries: [], extras: [] };
  const fns = splitTopLevel(v, " ");
  if (fns.some((f) => !/^[a-z-]+\(.*\)$/i.test(f) || /^url\(/i.test(f))) return null;
  const entries: FilterEntry[] = [];
  const extras: string[] = [];
  for (const fnStr of fns) {
    const m = /^([a-z-]+)\((.*)\)$/i.exec(fnStr);
    if (!m) return null;
    const fnName = m[1].toLowerCase();
    const arg = m[2].trim();
    if (/var\(/i.test(arg)) return null;
    if (fnName === "blur") {
      if (arg !== "" && !LENGTH.test(arg)) return null;
      const num = arg === "" ? 0 : Number.parseFloat(lengthCss(arg) ?? arg);
      if (!Number.isFinite(num)) return null;
      entries.push({ kind: target === "backdropFilter" ? "backdrop-blur" : "blur", value: Math.round(num * 100) / 100 });
    } else if (target === "filter" && (fnName === "brightness" || fnName === "contrast" || fnName === "saturate" || fnName === "grayscale")) {
      const pct = /^(-?[\d.]+)%$/.exec(arg);
      const dec = /^(-?[\d.]+)$/.exec(arg);
      if (!pct && !dec) { extras.push(fnStr); continue; }
      const val = pct ? Number(pct[1]) : Number(dec![1]) * 100;
      if (!Number.isFinite(val)) return null;
      entries.push({ kind: fnName, value: Math.round(val * 100) / 100 });
    } else if (target === "filter" && fnName === "hue-rotate") {
      const dm = /^(-?[\d.]+)(deg|turn|rad)?$/i.exec(arg);
      if (!dm) { extras.push(fnStr); continue; }
      const raw = Number(dm[1]);
      if (!Number.isFinite(raw)) return null;
      const unit = (dm[2] || "deg").toLowerCase();
      const deg = unit === "turn" ? raw * 360 : unit === "rad" ? (raw * 180) / Math.PI : raw;
      entries.push({ kind: "hue-rotate", value: Math.round(deg * 100) / 100 });
    } else {
      extras.push(fnStr);
    }
  }
  return { entries, extras };
}

export function formatFilterEntry(e: FilterEntry): string {
  const spec = FILTER_SPECS[e.kind];
  const n = Math.round(e.value * 100) / 100;
  return `${spec.fn}(${n}${spec.unit})`;
}

export function formatFilterProp(entries: FilterEntry[], extras: string[], target: "filter" | "backdropFilter"): string | null {
  const parts = [
    ...entries.filter((e) => FILTER_SPECS[e.kind].target === target).map(formatFilterEntry),
    ...extras,
  ];
  return parts.length ? parts.join(" ") : null;
}

// ---------------------------------------------------------------- text shadows & text fills

export type TextShadow = { x: string, y: string, blur: string, color: string };
export const NEW_TEXT_SHADOW: TextShadow = { x: "0", y: "2px", blur: "4px", color: "rgba(0, 0, 0, 0.25)" };

export function parseTextShadows(value: unknown): TextShadow[] | null {
  const v = String(value ?? "").trim();
  if (v === "" || v === "none") return [];
  const list: TextShadow[] = [];
  for (const part of splitTopLevel(v, ",")) {
    const tokens = splitTopLevel(part, " ");
    let splitAfterColor = false;
    const lengths: string[] = [];
    const rest: string[] = [];
    for (const t of tokens) {
      if (LENGTH.test(t)) {
        if (rest.length && lengths.length && !splitAfterColor) return null;
        if (rest.length) splitAfterColor = true;
        lengths.push(t);
      } else {
        rest.push(t);
      }
    }
    if (lengths.length < 2 || lengths.length > 3 || rest.length > 1) return null;
    const [x, y, blur = "0"] = lengths;
    list.push({ x, y, blur, color: rest[0] || "currentcolor" });
  }
  return list;
}

export function formatTextShadows(list: TextShadow[]): string {
  return list.map((s) => [
    lengthCss(s.x) ?? "0",
    lengthCss(s.y) ?? "0",
    lengthCss(s.blur) ?? "0",
    s.color.trim() || "currentcolor",
  ].join(" ")).join(", ");
}

export function isTextClipped(styles: { backgroundClip?: unknown, WebkitBackgroundClip?: unknown }): boolean {
  return styles.backgroundClip === "text" || styles.WebkitBackgroundClip === "text";
}

/** Reads text paint as FillsSection fills: gradient/image when background-clip:text is active, else solid `color`. */
export function parseTextFills(styles: {
  color?: unknown;
  backgroundImage?: unknown;
  backgroundClip?: unknown;
  WebkitBackgroundClip?: unknown;
}): Fill[] | null {
  if (isTextClipped(styles) && styles.backgroundImage != null && String(styles.backgroundImage).trim() !== "" && String(styles.backgroundImage).trim() !== "none") {
    return parseFills({ backgroundImage: styles.backgroundImage });
  }
  const c = String(styles.color ?? "").trim();
  if (!c || c === "inherit" || c === "transparent") return [];
  return [{ kind: "solid", color: c }];
}

/** Compiles text fills into CSS `color` (solid) or `backgroundImage` + `backgroundClip: text` (gradient/image). */
export function textFillStyles(
  fills: Fill[],
  inherited: { color?: unknown; backgroundImage?: unknown; backgroundClip?: unknown; WebkitBackgroundClip?: unknown },
  hadClippedBg = false,
): Record<string, string | null> {
  const clearClip = hadClippedBg || isTextClipped(inherited);
  if (fills.length === 0) {
    return {
      color: inherited.color ? "inherit" : null,
      ...(clearClip ? {
        backgroundImage: inherited.backgroundImage ? "none" : null,
        backgroundClip: inherited.backgroundClip === "text" ? "border-box" : null,
        WebkitBackgroundClip: inherited.WebkitBackgroundClip === "text" ? "border-box" : null,
      } : {}),
    };
  }
  if (fills.length === 1 && fills[0].kind === "solid") {
    return {
      color: fills[0].color,
      ...(clearClip ? {
        backgroundImage: inherited.backgroundImage ? "none" : null,
        backgroundClip: inherited.backgroundClip === "text" ? "border-box" : null,
        WebkitBackgroundClip: inherited.WebkitBackgroundClip === "text" ? "border-box" : null,
      } : {}),
    };
  }
  return {
    backgroundImage: fills.map(fillLayerCss).join(", "),
    backgroundClip: "text",
    WebkitBackgroundClip: "text",
    color: "transparent",
  };
}
