// Rich typography helpers for Paper-inspired Font, Styles/Variable, Formatting, and OpenType Features popovers.
import { isColorValue } from "./cssfx.ts";
import type { Font, FontAxis, FontFeature, GoogleCatalogEntry, SystemFontEntry } from "./types.ts";

export const WEIGHT_NAMES: Record<number, string> = {
  100: "Thin",
  200: "Extralight",
  300: "Light",
  400: "Regular",
  500: "Medium",
  600: "SemiBold",
  700: "Bold",
  800: "Extrabold",
  900: "Black",
  950: "Extrablack",
};

export function weightLabel(w: number | string | undefined, italic = false): string {
  const n = Math.round(Number(w) || 400);
  const base = WEIGHT_NAMES[n] || `${n}`;
  return italic ? `${base} Italic` : base;
}

export function primaryFamily(fontFamily: unknown): string {
  const s = String(fontFamily ?? "").trim();
  if (!s) return "";
  const first = s.split(",")[0]?.trim() || "";
  return first.replace(/^['"]|['"]$/g, "");
}

export function parseVariationSettings(raw: unknown): Record<string, number> {
  const out: Record<string, number> = {};
  const s = String(raw ?? "").trim();
  if (!s || s === "normal" || s === "initial") return out;
  const re = /['"]([A-Za-z0-9 ]{4})['"]\s+(-?\d+(?:\.\d+)?)/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s)) !== null) {
    const v = Number(m[2]);
    if (Number.isFinite(v)) out[m[1]] = v;
  }
  return out;
}

export function formatVariationSettings(map: Record<string, number>): string | null {
  const entries = Object.entries(map).filter(([, v]) => Number.isFinite(v));
  if (!entries.length) return null;
  return entries.map(([tag, val]) => `'${tag}' ${Math.round(val * 1000) / 1000}`).join(", ");
}

export function parseFeatureSettings(raw: unknown): Record<string, boolean> {
  const out: Record<string, boolean> = {};
  const s = String(raw ?? "").trim();
  if (!s || s === "normal" || s === "initial") return out;
  const re = /['"]([A-Za-z0-9 ]{4})['"](?:\s+(on|off|\d+))?/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(s)) !== null) {
    const val = m[2];
    const on = val === undefined ? true : val === "on" ? true : val === "off" ? false : Number(val) > 0;
    out[m[1]] = on;
  }
  return out;
}

export function formatFeatureSettings(map: Record<string, boolean>): string | null {
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));
  if (!entries.length) return null;
  return entries.map(([tag, on]) => `'${tag}' ${on ? 1 : 0}`).join(", ");
}

export const DEFAULT_ON_FEATURES = new Set(["liga", "clig", "calt", "kern", "rlig"]);

export const FEATURE_GROUPS: [string, string[]][] = [
  ["Numbers", ["tnum", "pnum", "lnum", "onum"]],
  ["Stylistic sets", ["salt", ...Array.from({ length: 20 }, (_, i) => `ss${String(i + 1).padStart(2, "0")}`)]],
  ["Character variants", [...Array.from({ length: 99 }, (_, i) => `cv${String(i + 1).padStart(2, "0")}`), "zero", "calt"]],
  ["Case and position", ["case", "smcp", "c2sc", "pcap", "c2pc", "unic", "subs", "sups", "ordn", "numr", "dnom", "sinf", "ital"]],
  ["Ligatures", ["liga", "clig", "dlig", "hlig", "rlig"]],
  ["Fractions", ["frac", "afrc"]],
  ["Spacing", ["kern", "apkn", "chws", "cpct", "cpsp", "fwid", "halt", "hwid", "lfbd", "opbd", "palt", "pwid", "qwid", "rtbd", "size", "twid"]],
  ["Decoration", ["cswh", "falt", "hist", "jalt", "ornm", "rand", "swsh", "titl"]],
  ["Language-specific forms", ["expt", "hkna", "hngl", "hojo", "jp04", "jp78", "jp83", "jp90", "mgrk", "nalt", "nlck", "pkna", "ruby", "smpl", "tnam", "trad"]],
  ["Vertical typography", ["vkrn", "vapk", "valt", "vchw", "vert", "vhal", "vkna", "vpal", "vrt2", "vrtr"]],
];

export function featureSampleText(tag: string): string {
  if (["tnum", "pnum", "lnum", "onum", "zero"].includes(tag)) return "0123456789";
  if (["frac", "afrc"].includes(tag)) return "1/2 3/4 5/8";
  if (["liga", "clig", "dlig", "hlig", "rlig"].includes(tag)) return "fi fl ffi ffl";
  if (["smcp", "c2sc", "pcap", "c2pc", "unic", "case"].includes(tag)) return "Perfect Type [12]";
  if (tag === "sups") return "E = mc2 · 1st";
  if (tag === "subs" || tag === "sinf") return "H2O · CO2";
  if (tag === "ordn") return "1st 2nd 3rd";
  if (tag === "numr" || tag === "dnom") return "123 / 456";
  if (["salt", "calt"].includes(tag) || tag.startsWith("ss") || tag.startsWith("cv")) return "0123456789 a g f R & ?";
  if (["swsh", "cswh", "titl"].includes(tag)) return "Alphabet & Rhythm";
  return "Aa Bb 0123456789";
}

export const AXIS_LABELS: Record<string, string> = {
  wght: "Weight",
  wdth: "Width",
  opsz: "Optical size",
  slnt: "Slant",
  ital: "Italic",
  CASL: "Casual",
  CRSV: "Cursive",
  FILL: "Fill",
  FLAR: "Flare",
  GRAD: "Grade",
  MONO: "Monospace",
  SOFT: "Softness",
  WONK: "Wonky",
  XOPQ: "Thick stroke",
  XTRA: "Counter width",
  YOPQ: "Thin stroke",
  YTAS: "Ascender height",
  YTDE: "Descender depth",
  YTFI: "Figure height",
  YTLC: "Lowercase height",
  YTUC: "Uppercase height",
  BNCE: "Bounce",
  EHLT: "Highlight",
  HEXP: "Expand",
  INFM: "Informality",
  ROND: "Roundness",
  SHRP: "Sharpness",
  SPAC: "Spacing",
};

export function axisLabel(axis: FontAxis): string {
  return axis.name || AXIS_LABELS[axis.tag] || axis.tag;
}

export function axisPreviewSpec(family: string, tag: string): { text: string; samples: number; fontSize: number } {
  if (family.includes("Bitcount") && tag === "CRSV") return { text: "fa", samples: 2, fontSize: 64 };
  if (family.includes("Material Symbols")) return { text: "home", samples: 2, fontSize: 48 };
  if (["ital", "slnt", "EHLT", "ROND"].includes(tag)) return { text: "R", samples: 2, fontSize: 64 };
  if (["opsz", "CASL", "FLAR", "HEXP", "SPAC"].includes(tag)) return { text: "Ra", samples: 2, fontSize: 64 };
  if (tag === "BNCE") return { text: "Ra", samples: 3, fontSize: 42 };
  if (tag === "CRSV") return { text: "ag", samples: 2, fontSize: 64 };
  if (tag === "INFM") return { text: "Hj", samples: 2, fontSize: 64 };
  if (tag === "MONO") return { text: "Mi", samples: 2, fontSize: 64 };
  if (tag === "SHRP") return { text: "ub", samples: 2, fontSize: 64 };
  if (tag === "WONK") return { text: "ms", samples: 2, fontSize: 64 };
  if (tag === "YTAS") return { text: "bf", samples: 2, fontSize: 64 };
  if (tag === "YTDE") return { text: "gj", samples: 2, fontSize: 64 };
  if (tag === "YTFI") return { text: "01", samples: 2, fontSize: 64 };
  if (tag === "YTLC") return { text: "ra", samples: 2, fontSize: 64 };
  return { text: "R", samples: 3, fontSize: 64 };
}

export type ResolvedFontInfo = {
  family: string;
  source: "library" | "system" | "google" | "unknown";
  styles: string[];
  axes: FontAxis[];
  features: FontFeature[];
  hasGoogleFeaturesNote: boolean;
};

export function resolveFontInfo(
  family: string,
  lib: Font[],
  google: GoogleCatalogEntry[],
  system: SystemFontEntry[],
): ResolvedFontInfo {
  const fam = family || "Geist";
  const lower = fam.toLowerCase();
  const libMatches = lib.filter((f) => f.family.toLowerCase() === lower);
  const gMatch = google.find((g) => g.family.toLowerCase() === lower);
  const sMatch = system.find((s) => s.family.toLowerCase() === lower);

  const styleSet = new Set<string>();
  const axisMap = new Map<string, FontAxis>();
  const featMap = new Map<string, FontFeature>();

  for (const f of libMatches) {
    if (f.source === "upload") {
      const suf = f.style === "italic" ? "i" : "";
      if (f.weightRange && f.weightRange.length === 2 && f.weightRange[1] > f.weightRange[0]) {
        const minW = Math.max(100, Math.ceil(f.weightRange[0] / 100) * 100);
        const maxW = Math.min(900, Math.floor(f.weightRange[1] / 100) * 100);
        for (let w = minW; w <= maxW; w += 100) styleSet.add(`${w}${suf}`);
      } else if (f.weight) {
        styleSet.add(`${f.weight}${suf}`);
      }
    }
    for (const ax of f.varAxes || []) {
      if (!axisMap.has(ax.tag)) axisMap.set(ax.tag, ax);
    }
    for (const ft of f.features || []) {
      if (!featMap.has(ft.tag)) featMap.set(ft.tag, ft);
    }
  }

  if (sMatch) {
    for (const st of sMatch.styles || []) styleSet.add(st);
    for (const ax of sMatch.axes || []) {
      if (!axisMap.has(ax.tag)) axisMap.set(ax.tag, ax);
    }
    for (const ft of sMatch.features || []) {
      if (!featMap.has(ft.tag)) featMap.set(ft.tag, ft);
    }
  }

  if (gMatch) {
    for (const st of gMatch.styles || []) styleSet.add(st);
    if (gMatch.axes) {
      for (const [tag, r] of Object.entries(gMatch.axes)) {
        if (!axisMap.has(tag)) {
          axisMap.set(tag, { tag, name: AXIS_LABELS[tag] || tag, min: r.min, max: r.max, default: r.defaultValue });
        }
      }
    }
  }

  if (styleSet.size === 0) styleSet.add("400");

  const styles = [...styleSet].sort((a, b) => {
    const ai = a.endsWith("i");
    const bi = b.endsWith("i");
    if (ai !== bi) return ai ? 1 : -1;
    return parseInt(a, 10) - parseInt(b, 10);
  });

  const axes = [...axisMap.values()].sort((a, b) => {
    const order = ["wght", "opsz", "wdth", "slnt"];
    const ia = order.indexOf(a.tag);
    const ib = order.indexOf(b.tag);
    if (ia !== -1 || ib !== -1) return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib);
    return a.tag.localeCompare(b.tag);
  });

  const features = [...featMap.values()].sort((a, b) => a.tag.localeCompare(b.tag));
  const source = libMatches.length ? "library" : sMatch ? "system" : gMatch ? "google" : "unknown";
  const hasGoogleFeaturesNote = features.length === 0 && Boolean(gMatch?.hasFeatures) && !sMatch && !libMatches.some((f) => f.source === "upload");

  return { family: fam, source, styles, axes, features, hasGoogleFeaturesNote };
}

export type WrapMode = "normal" | "nowrap" | "pretty" | "balance";

export function wrapModeOf(eff: Record<string, unknown>): WrapMode {
  if (eff.whiteSpace === "nowrap") return "nowrap";
  if (eff.textWrap === "pretty") return "pretty";
  if (eff.textWrap === "balance") return "balance";
  if (eff.textWrap === "nowrap") return "nowrap";
  return "normal";
}

export function wrapStyles(mode: WrapMode, inherited: Record<string, unknown>): Record<string, string | null> {
  if (mode === "nowrap") {
    return {
      whiteSpace: "nowrap",
      textWrap: inherited.textWrap ? "wrap" : null,
    };
  }
  if (mode === "pretty" || mode === "balance") {
    return {
      whiteSpace: inherited.whiteSpace && inherited.whiteSpace !== "normal" ? "normal" : null,
      textWrap: mode,
    };
  }
  return {
    whiteSpace: inherited.whiteSpace && inherited.whiteSpace !== "normal" ? "normal" : null,
    textWrap: inherited.textWrap && inherited.textWrap !== "wrap" ? "wrap" : null,
  };
}

export function clampLinesOf(eff: Record<string, unknown>): number | null {
  const raw = eff.WebkitLineClamp;
  if (raw == null || raw === "" || raw === "none" || raw === "0") return null;
  const n = Math.round(Number(raw));
  return Number.isFinite(n) && n >= 1 ? n : null;
}

export function truncationStyles(lines: number | null, inherited: Record<string, unknown>): Record<string, string | null> {
  if (lines == null || lines < 1) {
    return {
      display: inherited.display === "-webkit-box" ? "block" : null,
      WebkitBoxOrient: inherited.WebkitBoxOrient ? "unset" : null,
      WebkitLineClamp: inherited.WebkitLineClamp ? "none" : null,
      overflow: inherited.overflow === "hidden" ? "visible" : null,
      textOverflow: inherited.textOverflow ? "clip" : null,
    };
  }
  return {
    display: "-webkit-box",
    WebkitBoxOrient: "vertical",
    WebkitLineClamp: String(Math.max(1, Math.round(lines))),
    overflow: "hidden",
    textOverflow: "ellipsis",
  };
}

export function parseWeightNumber(raw: unknown, fallback = 400): number {
  const s = String(raw ?? "").trim().toLowerCase();
  if (s === "normal") return 400;
  if (s === "bold") return 700;
  const n = Number(s);
  return Number.isFinite(n) && n > 0 ? Math.round(n) : fallback;
}

const NON_FONT_TOKEN_NAME = /^--(?:(?:font-)?weight|font-size|font-style|line-height|letter-spacing|space|spacing|radius|radii|gap|padding|margin|size|width|height|border|shadow|z|opacity|duration|ease|transition)(?:[-_]|$)/i;
const CSS_LENGTH_OR_NUM = /^-?(?:\d+\.?\d*|\.\d+)(?:px|rem|em|%|vw|vh|vmin|vmax|ch|ex|pt|pc|deg|rad|turn|s|ms)?$/i;
const CSS_KEYWORDS = new Set([
  "none", "auto", "initial", "inherit", "unset", "normal", "bold", "bolder", "lighter", "italic", "oblique",
  "solid", "dashed", "dotted", "double", "hidden", "visible", "scroll", "clip", "ellipsis", "nowrap", "wrap",
  "balance", "pretty", "flex", "inline-flex", "grid", "block", "inline", "inline-block", "absolute", "relative",
  "static", "fixed", "sticky", "center", "left", "right", "justify", "start", "end", "pointer", "default",
  "cover", "contain", "repeat", "no-repeat", "ease", "ease-in", "ease-out", "ease-in-out", "linear",
]);

/** Whether a `:root` CSS variable looks like a font-family token for the Typography Fonts -> Tokens tab. */
export function isFontFamilyToken(name: string, raw: string, resolve: (v: string) => string): boolean {
  const resolved = resolve(raw).trim();
  if (!resolved || /^var\(/i.test(resolved)) return false;
  if (NON_FONT_TOKEN_NAME.test(name)) return false;
  if (isColorValue(raw, resolve)) return false;
  if (CSS_LENGTH_OR_NUM.test(resolved)) return false;
  if (/^(?:calc|clamp|min|max|url|image-set|linear-gradient|radial-gradient|conic-gradient|cubic-bezier|steps)\(/i.test(resolved)) return false;
  if (/^--.*font/i.test(name)) return true;
  if (resolved.includes(",") || /['"]/.test(resolved)) return true;
  if (/^(?:sans-serif|serif|monospace|system-ui|ui-sans-serif|ui-serif|ui-monospace|cursive|fantasy)$/i.test(resolved)) return true;
  if (CSS_KEYWORDS.has(resolved.toLowerCase())) return false;
  return /^[A-Za-z][A-Za-z0-9\s,'"-]*$/.test(resolved);
}

/** Whether a `:root` CSS variable looks like a font-weight / numeric typography token for Styles -> Tokens. */
export function isFontWeightToken(name: string, raw: string, resolve: (v: string) => string): boolean {
  const resolved = resolve(raw).trim();
  if (!resolved || /^var\(/i.test(resolved)) return false;
  if (/^--(?:font-)?weight(?:[-_]|$)/i.test(name)) {
    const n = Number(resolved);
    return (Number.isFinite(n) && n >= 1 && n <= 1000) || /^(?:normal|bold|lighter|bolder)$/i.test(resolved);
  }
  if (/^\d+(?:\.\d+)?$/.test(resolved)) {
    if (/^--(?:z|delay|duration|ms|width|height|max|min|radius|space|opacity|size)(?:[-_]|$)/i.test(name)) return false;
    const n = Number(resolved);
    return n >= 100 && n <= 950;
  }
  return false;
}
