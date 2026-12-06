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
