// Selection colors, as in Figma: every colour used by a layer and its children (fills, text, borders, shadows,
// gradient stops, SVG fill / stroke), grouped when they are the same colour however they are written, so one edit
// changes it everywhere in the selection. Colours are found as tokens inside the CSS values, so a colour inside a
// shadow or a gradient is replaced in place and the rest of the value is kept as written.
import { colorParts } from "./cssfx.ts";

type Bag = Record<string, unknown>;
export type ColorLayer = { id: string, styles?: Bag, attrs?: Bag };
export type ColorUse = { id: string, where: "styles" | "attrs", key: string };
export type SelColor = { key: string, token: string, uses: ColorUse[], count: number };

// Style keys and SVG attributes that can hold a colour.
const STYLE_KEY = /color|background|border|outline|shadow|^fill$|^stroke$|filter|caret|accent|columnRule|textDecoration/i;
const ATTR_KEY = /^(fill|stroke|stop-color|color|flood-color|lighting-color)$/;
const NOT_COLORS = new Set(["transparent", "currentcolor", "inherit", "initial", "unset", "revert", "none", "auto"]);
// One token at a time: var(), url() (skipped), colour functions, hex, then words (named colours are words).
const TOKEN = /var\(\s*--[\w-]+[^()]*(?:\([^()]*\)[^()]*)*\)|url\([^)]*\)|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)|#[0-9a-fA-F]{3,8}\b|(?<![\w#.-])[a-zA-Z]+(?:-[a-zA-Z]+)*/g;

/** Without a browser: hex and colour functions are colours, and a few common names. */
const NAMED = new Set(["black", "white", "red", "green", "blue", "gray", "grey", "orange", "yellow", "purple", "pink", "silver", "navy", "teal"]);
export function looksLikeColor(tok: string): boolean {
  if (/^#[0-9a-f]{3,8}$/i.test(tok)) return [3, 4, 6, 8].includes(tok.length - 1);
  if (/^(rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/i.test(tok)) return true;
  if (/^var\(/i.test(tok)) return false; // a variable only counts when it resolves to a colour (the caller knows)
  return NAMED.has(tok.toLowerCase());
}
/** The same colour written two ways gets the same key: hex and rgb() by value, the rest by their text. */
export function defaultColorKey(tok: string): string {
  const p = colorParts(tok);
  if (p) return p.alpha < 1 ? `${p.hex}/${Math.round(p.alpha * 1000) / 1000}` : p.hex;
  return tok.toLowerCase().replace(/\s+/g, "");
}

function tokens(value: string, isColor: (t: string) => boolean): { tok: string, at: number }[] {
  const out: { tok: string, at: number }[] = [];
  for (const m of value.matchAll(TOKEN)) {
    const tok = m[0];
    if (/^url\(/i.test(tok) || NOT_COLORS.has(tok.toLowerCase())) continue;
    if (isColor(tok)) out.push({ tok, at: m.index! });
  }
  return out;
}

/** The colours used across the layers, most used first. */
export function collectColors(layers: ColorLayer[], isColor: (t: string) => boolean = looksLikeColor, keyOf: (t: string) => string = defaultColorKey): SelColor[] {
  const by = new Map<string, SelColor>();
  const scan = (id: string, where: "styles" | "attrs", bag: Bag | undefined, keyOk: RegExp) => {
    for (const [key, v] of Object.entries(bag || {})) {
      if (v == null || typeof v === "number" || !keyOk.test(key)) continue;
      for (const { tok } of tokens(String(v), isColor)) {
        const k = keyOf(tok);
        let c = by.get(k);
        if (!c) by.set(k, (c = { key: k, token: tok, uses: [], count: 0 }));
        c.count++;
        if (!c.uses.some((u) => u.id === id && u.where === where && u.key === key)) c.uses.push({ id, where, key });
      }
    }
  };
  for (const l of layers) {
    scan(l.id, "styles", l.styles, STYLE_KEY);
    scan(l.id, "attrs", l.attrs, ATTR_KEY);
  }
  return [...by.values()].sort((a, b) => b.count - a.count);
}

/** The value with every token of that colour replaced, the rest kept as written. */
export function replaceColor(value: string, key: string, next: string, isColor: (t: string) => boolean = looksLikeColor, keyOf: (t: string) => string = defaultColorKey): string {
  let out = "", last = 0;
  for (const { tok, at } of tokens(value, isColor)) {
    if (keyOf(tok) !== key) continue;
    out += value.slice(last, at) + next;
    last = at + tok.length;
  }
  return out + value.slice(last);
}

/** The batch operations that change a colour across its uses: one update per layer. */
export function recolorOps(c: SelColor, next: string, layers: Map<string, ColorLayer>, isColor: (t: string) => boolean = looksLikeColor, keyOf: (t: string) => string = defaultColorKey): Record<string, unknown>[] {
  const per = new Map<string, { styles?: Bag, attrs?: Bag }>();
  for (const u of c.uses) {
    const l = layers.get(u.id);
    const v = l?.[u.where]?.[u.key];
    if (v == null) continue;
    const nv = replaceColor(String(v), c.key, next, isColor, keyOf);
    if (nv === String(v)) continue;
    const p = per.get(u.id) || {};
    (p[u.where] ||= {})[u.key] = nv;
    per.set(u.id, p);
  }
  return [...per.entries()].map(([id, patch]) => ({ op: "update", id, patch }));
}
