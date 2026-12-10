// The Layout / Frame section's composite fields, as Figma shows them: how a layer is sized on each axis
// (Fixed, Hug contents, Fill the container), its padding as horizontal / vertical or per side, and its rotation and
// flips. These read the layer's CSS and say what to write back; values they can't show are left for raw fields.
import { lengthCss, lengthField, splitTopLevel } from "./cssfx.ts";

export type Axis = "width" | "height";
export type SizeMode = "auto" | "fixed" | "hug" | "fill" | "custom";
/** What the layer's parent lays it out with: the main axis of a flex parent is the one Fill grows along. */
export type ParentLayout = "flex-row" | "flex-column" | "other";
type Styles = Record<string, unknown>;

const LENGTH = /^-?(?:\d+\.?\d*|\.\d+)(?:px|r?em|%|vw|vh|vmin|vmax|svh|dvh|lvh|ch|ex|pt)?$/i;
const str = (v: unknown) => (v == null ? "" : String(v).trim());
const isMain = (axis: Axis, parent: ParentLayout) => parent === (axis === "width" ? "flex-row" : "flex-column");
const isCross = (axis: Axis, parent: ParentLayout) => parent !== "other" && !isMain(axis, parent);

/** Whether the layer grows along its flex parent's main axis (flex-grow ≥ 1, `flex: 1 …` or `flex: auto`). */
export function grows(st: Styles): boolean {
  if (Number(str(st.flexGrow)) >= 1) return true;
  const f = str(st.flex);
  if (f === "auto") return true;
  const first = f.split(/\s+/)[0];
  return /^\d*\.?\d+$/.test(first) && Number(first) >= 1;
}

/** How the layer is sized along an axis, from its own styles (with its classes' underneath). */
export function sizeMode(axis: Axis, st: Styles, parent: ParentLayout): SizeMode {
  const s = str(st[axis]);
  if (isMain(axis, parent) && grows(st)) return "fill";
  if (isCross(axis, parent) && str(st.alignSelf) === "stretch" && (s === "" || s === "auto")) return "fill";
  if (s === "100%" || s === "stretch" || s === "-webkit-fill-available") return "fill";
  if (/^(fit|max|min)-content$/.test(s)) return "hug";
  if (s === "" || s === "auto") return "auto";
  if (typeof st[axis] === "number" || LENGTH.test(s)) return "fixed";
  return "custom";
}

/**
 * The styles that size the layer that way. Fixed keeps its current size in px (`measured`); Hug is fit-content; Fill
 * grows along a flex parent's main axis (`flex: 1 1 0px`), stretches across its cross axis, and is 100% elsewhere.
 * Leaving Fill takes off only what Fill had set, so other flex settings an agent wrote stay.
 */
export function sizeStyles(axis: Axis, mode: SizeMode, st: Styles, parent: ParentLayout, measured: number | null, cls: Styles = {}): Styles {
  const main = isMain(axis, parent), cross = isCross(axis, parent);
  const out: Styles = { [axis]: str(cls[axis]) ? "auto" : null };
  const clsGrows = grows(cls) || (str(cls.flex) !== "" && str(cls.flex) !== "none" && str(cls.flex) !== "0 1 auto");
  if (main && (grows(st) || clsGrows)) {
    Object.assign(out, {
      flex: clsGrows ? "0 1 auto" : null,
      flexGrow: cls.flexGrow != null ? 0 : null,
      flexBasis: cls.flexBasis != null ? "auto" : null,
    });
  }
  if (cross && (str(st.alignSelf) === "stretch" || str(cls.alignSelf) === "stretch")) {
    out.alignSelf = str(cls.alignSelf) === "stretch" ? "auto" : null;
  }
  if (mode === "fixed") out[axis] = measured != null ? `${Math.max(0, Math.round(measured))}px` : (str(st[axis]) || null);
  else if (mode === "hug") out[axis] = "fit-content";
  else if (mode === "fill") {
    if (main) out.flex = "1 1 0px";
    else if (cross) out.alignSelf = "stretch";
    else out[axis] = "100%";
  }
  return out;
}

/**
 * Minimal style patch when individually resizing a node along `axis` inside a flex container so that
 * `flex: 1` / `flex-basis: 0px` / `flex-shrink: 1` / `align-self: stretch` (own or from a shared class)
 * doesn't override or squash the explicit pixel dimension.
 */
export function resizeFlexOverrides(axis: Axis, st: Styles, cls: Styles, parent: ParentLayout): Styles {
  const out: Styles = {};
  const main = isMain(axis, parent);
  const cross = isCross(axis, parent);
  if (main) {
    const clsFlex = str(cls.flex);
    const clsBasis = str(cls.flexBasis);
    const clsSetsFlex = grows(cls) || (clsFlex !== "" && clsFlex !== "none" && clsFlex !== "0 0 auto") || (clsBasis !== "" && clsBasis !== "auto");
    if (clsSetsFlex) {
      if (str(st.flex) !== "0 0 auto") out.flex = "0 0 auto";
      if (st.flexGrow != null) out.flexGrow = null;
      if (st.flexShrink != null) out.flexShrink = null;
      if (st.flexBasis != null) out.flexBasis = null;
    } else {
      const ownFlex = str(st.flex);
      if (ownFlex === "0 0 auto") {
        // Already fixed along the flex main axis.
      } else {
        if (grows(st) || (ownFlex !== "" && ownFlex !== "none")) out.flex = null;
        if (st.flexGrow != null) out.flexGrow = null;
        if (st.flexBasis != null) out.flexBasis = null;
        if (str(st.flexShrink) !== "0") out.flexShrink = 0;
      }
    }
  } else if (cross) {
    if (str(cls.alignSelf) === "stretch") {
      if (str(st.alignSelf) !== "flex-start") out.alignSelf = "flex-start";
    } else if (str(st.alignSelf) === "stretch") {
      out.alignSelf = null;
    }
  }
  return out;
}

export type Padding = { top: string, right: string, bottom: string, left: string };
/**
 * The four values of a padding (top, right, bottom, left) or border-radius (top-left, top-right, bottom-right,
 * bottom-left) shorthand; null when it isn't 1–4 plain lengths (var(), calc(), elliptical "/" radii keep the raw field).
 */
export function parsePadding(value: unknown): Padding | null {
  const v = str(value);
  if (v === "") return { top: "0", right: "0", bottom: "0", left: "0" };
  const parts = splitTopLevel(v, " ").map((p) => (typeof value === "number" ? `${value}px` : p));
  if (parts.length < 1 || parts.length > 4 || parts.some((p) => !LENGTH.test(p))) return null;
  const [t, r = t, b = t, l = r] = parts.map((p) => lengthCss(p) ?? p);
  return { top: t, right: r, bottom: b, left: l };
}
/** The shortest shorthand for four values, or "" when they are all 0. */
export function formatPadding(p: Padding): string {
  const [t, r, b, l] = [p.top, p.right, p.bottom, p.left].map((x) => lengthCss(x) ?? x);
  if ([t, r, b, l].every((x) => Number.parseFloat(x) === 0)) return "";
  if (t === b && r === l) return t === r ? t : `${t} ${r}`;
  if (r === l) return `${t} ${r} ${b}`;
  return `${t} ${r} ${b} ${l}`;
}
export const paddingField = (v: string) => lengthField(v);

/** The rotation in degrees from a `rotate` value; null when it isn't a plain 2D angle. */
export function parseRotate(value: unknown): number | null {
  const v = str(value);
  if (v === "" || v === "none") return 0;
  const m = /^(-?(?:\d+\.?\d*|\.\d+))(deg|turn|rad)?$/i.exec(v);
  if (!m) return null;
  const n = Number(m[1]), unit = (m[2] || "deg").toLowerCase();
  if (n !== 0 && !m[2]) return null;
  return unit === "turn" ? n * 360 : unit === "rad" ? (n * 180) / Math.PI : n;
}
/** The `rotate` value for an angle, or null for none; whole turns are kept off, as in Figma (-180…180). */
export function rotateCss(deg: number): string | null {
  let d = ((((deg + 180) % 360) + 360) % 360) - 180;
  d = Math.round(d * 100) / 100;
  return d === 0 ? null : `${d}deg`;
}

/** The x and y factors of a `scale` value; null when it isn't one or two plain numbers. */
export function parseScale(value: unknown): { x: number, y: number } | null {
  const v = str(value);
  if (v === "" || v === "none") return { x: 1, y: 1 };
  const parts = v.split(/\s+/);
  if (parts.length > 2 || parts.some((p) => !/^-?(?:\d+\.?\d*|\.\d+)%?$/.test(p))) return null;
  const [x, y = x] = parts.map((p) => (p.endsWith("%") ? Number.parseFloat(p) / 100 : Number(p)));
  return { x, y };
}
/** The `scale` value with one axis flipped, or null when nothing is left to scale. */
export function flipScale(s: { x: number, y: number }, axis: "x" | "y"): string | null {
  const x = axis === "x" ? -s.x : s.x, y = axis === "y" ? -s.y : s.y;
  if (x === 1 && y === 1) return null;
  return x === y ? String(x) : `${x} ${y}`;
}

/**
 * A filter / backdrop-filter value as its blur radius and the other filter functions, which are kept as written.
 * The blur is "" when there is none; null when the value isn't a list of filter functions (url(), var()).
 */
export function parseBlur(value: unknown): { blur: string, rest: string[] } | null {
  const v = str(value);
  if (v === "" || v === "none") return { blur: "", rest: [] };
  const fns = splitTopLevel(v, " ");
  if (fns.some((f) => !/^[a-z-]+\(.*\)$/i.test(f) || /^url\(/i.test(f))) return null;
  const blurs = fns.filter((f) => /^blur\(/i.test(f));
  if (blurs.length > 1) return null;
  let blur = "";
  if (blurs.length) {
    const inner = blurs[0].slice(5, -1).trim();
    if (inner !== "" && !LENGTH.test(inner)) return null;
    blur = inner === "" ? "0" : lengthCss(inner) ?? inner;
  }
  return { blur, rest: fns.filter((f) => !/^blur\(/i.test(f)) };
}
/** The filter value with this blur ("" or 0 for none), the other functions kept in place; null when nothing is left. */
export function blurCss(parsed: { blur: string, rest: string[] }, blur: string): string | null {
  const on = blur !== "" && Number.parseFloat(blur) !== 0;
  const list = [...(on ? [`blur(${lengthCss(blur) ?? blur})`] : []), ...parsed.rest];
  return list.length ? list.join(" ") : null;
}
