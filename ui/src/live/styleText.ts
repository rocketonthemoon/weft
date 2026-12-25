// Writes a style back so that only what changed is new. The rest stays as the person or the agent wrote it: names of colours, #hex, shorthands and spaces.

let sheet: Document | undefined; // nothing loads there
const paper = () => (sheet ??= document.implementation.createHTMLDocument("")).createElement("i");
const SHORT = ["border-radius", "border-width", "border-style", "border-color", "padding", "margin", "gap", "background-position", "background-repeat", "overflow"];
const read = (text: string) => { const e = paper(); e.setAttribute("style", text); return e.style; };
const said = (s: CSSStyleDeclaration, p: string) => s.getPropertyValue(p) + (s.getPropertyPriority(p) && " !important");
const names = (s: CSSStyleDeclaration) => Array.from(s);
const alike = (a: CSSStyleDeclaration, b: CSSStyleDeclaration) => a.length === b.length && names(b).every((p) => said(a, p) === said(b, p));

// Each change writes the whole design again, and nearly all of it is as before. So what was worked out once is kept.
const MOST = 20_000;
const known = new Map<string, string>();
const written = new Map<string, string>();
/** What a style means, however it is written. */
export function meaning(style: string) {
  let m = known.get(style);
  if (m === undefined) {
    if (known.size > MOST) known.clear();
    const s = read(style);
    known.set(style, (m = names(s).map((p) => `${p}: ${said(s, p)}`).sort().join("; ")));
  }
  return m;
}

/** Its declarations, cut at each ; that is not in a string, in brackets or in a comment. */
function cut(text: string) {
  const out = [""];
  for (const [t] of text.matchAll(/\/\*[\s\S]*?(?:\*\/|$)|"(?:[^"\\]|\\[\s\S])*"?|'(?:[^'\\]|\\[\s\S])*'?|\((?:[^()"']|"[^"]*"|'[^']*'|\([^()]*\))*\)|[\s\S]/g)) if (t === ";") out.push(""); else out[out.length - 1] += t;
  return out;
}

/** was: as it stood in the file. now: as the browser writes it after a change. hex: how a colour is written, always the same way. */
export function styleText(was: string, now: string, hex: (rgb: string) => string): string {
  if (was === now) return was;
  const key = `${was}\0${now}`;
  let text = written.get(key);
  if (text === undefined) {
    if (written.size > MOST) written.clear();
    written.set(key, (text = write(was, now, hex)));
  }
  return text;
}
function write(was: string, now: string, hex: (rgb: string) => string): string {
  const [a, b] = [read(was), read(now)];
  if (alike(a, b)) return was;
  const short = (s: string) => s.replace(/rgba?\([^()]*\)/g, hex);
  if (!was.trim()) return alike(read(short(now)), b) ? short(now) : now;
  const value = (p: string) => { const [v, h] = [said(b, p), short(said(b, p))]; return said(read(`${p}: ${h}`), p) === v ? h : v; };
  const list = cut(was);
  const end = list.length > 1 && !list.at(-1)!.trim() ? list.pop()! : null; // it ended with a ;
  const kept = list.flatMap((d) => {
    const m = /^((?:\s|\/\*[\s\S]*?\*\/)*)([\w-]+)(\s*:\s*)/.exec(d);
    if (!m) return [d];
    const own = read(d);
    const p = m[2].startsWith("--") ? m[2] : m[2].toLowerCase();
    if (said(a, p) === said(b, p) && names(own).every((l) => said(a, l) === said(b, l))) return [d];
    return said(b, p) ? [m[1] + m[2] + m[3] + value(p)] : [];
  });
  // What is new, or not said by what stayed.
  for (let i = 0; i < 40; i++) {
    const c = read(kept.join(";"));
    const p = names(b).find((l) => said(c, l) !== said(b, l));
    if (!p) break;
    const all = SHORT.find((s) => said(b, s) && names(read(`${s}: ${said(b, s)}`)).includes(p));
    kept.push(`${kept.length ? " " : ""}${all ?? p}: ${value(all ?? p)}`);
  }
  if (kept[0] !== list[0] && !/^\s/.test(was)) kept[0] = kept[0]?.trimStart() ?? "";
  const text = kept.join(";") + (kept.length && (end !== null || kept.length > list.length) ? `;${end ?? ""}` : "");
  return alike(read(text), b) ? text : now;
}
