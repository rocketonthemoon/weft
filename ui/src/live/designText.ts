// The text of a design in parts, each exactly as it stands in the file. So what is not edited on the canvas is written back as it was.
// This is no parser of all HTML: where it is not sure, it says so, and then weft does not write.

export interface Part {
  kind: "text" | "comment" | "element";
  raw: string; // all of it
  name: string;
  open: string; inner: string; close: string; // of an element
  kids: Part[];
  has: Attribute[];
}
export interface Attribute { name: string; from: number; to: number } // where it stands in open, with the space before it
export interface Parts { before: string; kids: Part[]; after: string; no: string; line: number } // no: why it can't be edited, and in which line

export const VOID = /^(area|base|br|col|embed|hr|img|input|link|meta|source|track|wbr)$/;
const WORDS = /^(script|style|textarea|title|iframe|noframes|noembed|xmp)$/; // only text is in them
const LAX = /^(li|p|dt|dd|option|optgroup|tr|td|th|tbody|thead|tfoot|caption|colgroup|rp|rt)$/; // may stay without an end
/** What ends an element that stays without an end, as the browser does it. */
const ENDS: [RegExp, RegExp][] = [
  [/^p$/, /^(address|article|aside|blockquote|center|details|dialog|dir|div|dl|dd|dt|fieldset|figcaption|figure|footer|form|h[1-6]|header|hgroup|hr|li|listing|main|menu|nav|ol|p|plaintext|pre|search|section|summary|table|ul|xmp)$/],
  [/^li$/, /^li$/], [/^d[td]$/, /^d[td]$/], [/^option$/, /^(option|optgroup)$/], [/^optgroup$/, /^optgroup$/],
  [/^t[dh]$/, /^(td|th|tr|tbody|thead|tfoot)$/], [/^tr$/, /^(tr|tbody|thead|tfoot)$/], [/^(tbody|thead|tfoot|caption|colgroup)$/, /^(tbody|thead|tfoot)$/],
];
/** The end of these also ends what stands open in them. In others, such as noscript or span, the browser would not see their end at all. */
const ENDING = /^(address|article|aside|blockquote|button|center|details|dialog|dir|div|dl|dd|dt|fieldset|figcaption|figure|footer|form|h[1-6]|header|hgroup|li|listing|main|marquee|menu|nav|object|ol|p|pre|search|section|select|summary|ul|template|table|tbody|thead|tfoot|tr|td|th|caption|colgroup|optgroup|option)$/;
const HEAD = /^(html|head|meta|link|base|script|style|title)$/;

class No extends Error {
  at: number;
  constructor(why: string, at: number) { super(why); this.at = at; }
}
interface Open { part: Part; at: number; from: number; foreign: boolean }

export function parts(text: string): Parts {
  let i = 0;
  const part = (kind: Part["kind"], raw: string, name = ""): Part => ({ kind, raw, name, open: "", inner: "", close: "", kids: [], has: [] });

  /** The start of an element at i. Afterwards i stands behind it. */
  function start() {
    const at = i;
    const name = /^[^\s/>]+/.exec(text.slice(i + 1, i + 80))![0].toLowerCase();
    const bad = () => new No(`<${name}> is not finished`, at);
    i += 1 + name.length;
    const has: Attribute[] = [];
    let space = i; // before the attribute
    if (/["'<=]/.test(name)) throw bad();
    for (let self = false; ; self = false) {
      if (has.length && has.at(-1)!.to < 0) has.at(-1)!.to = i - at;
      space = i;
      if (text[i] === "/") { self = true; i++; }
      while (!self && /\s/.test(text[i] ?? "")) i++;
      if (i >= text.length) throw bad();
      if (text[i] === ">") { i++; return { name, at, self, has }; }
      if (self || text[i] === "/") continue;
      const from = i;
      while (i < text.length && !/[\s/>=]/.test(text[i])) i++;
      if (i === from || /["'<]/.test(text.slice(from, i))) throw bad();
      has.push({ name: text.slice(from, i).toLowerCase(), from: space - at, to: -1 });
      const after = i;
      while (/\s/.test(text[i] ?? "")) i++;
      if (text[i] !== "=") { i = after; continue; }
      i++;
      while (/\s/.test(text[i] ?? "")) i++;
      const quote = text[i];
      if (quote === '"' || quote === "'") {
        const end = text.indexOf(quote, i + 1);
        if (end < 0) throw bad();
        i = end + 1;
      } else {
        const value = i;
        while (i < text.length && !/[\s>]/.test(text[i])) i++;
        if (/["<]/.test(text.slice(value, i))) throw bad();
      }
    }
  }
  /** What stands in an element that holds only text. */
  function words(name: string, at: number) {
    const end = new RegExp(`</${name}[\\s/>]`, "gi");
    end.lastIndex = i;
    const m = end.exec(text);
    const inner = text.slice(i, m?.index);
    if (!m || /<section\s[^>]*data-board/i.test(inner) || (name === "style" && /<\/head|<body/i.test(inner))) throw new No(`<${name}> is not closed`, at);
    i = m.index;
    const close = text.indexOf(">", i);
    if (close < 0) throw new No(`<${name}> is not closed`, at);
    i = close + 1;
    return { inner, close: text.slice(m.index, i) };
  }
  /** A comment, or something else that is not shown, such as the doctype. */
  function comment() {
    const at = i;
    const re = text.startsWith("<!--", i) ? /<!--(?:-?>|[\s\S]*?--!?>)/y : /<[!?][^>]*>/y;
    re.lastIndex = i;
    const m = re.exec(text);
    if (!m || m[0].includes("<!--", 4)) throw new No("A comment is not closed", at); // or only by the next one, and all between them is lost
    i = re.lastIndex;
    return m[0];
  }
  const is = (re: RegExp) => re.test(text.slice(i, i + 3));

  let [body, end] = [0, text.length];
  const kids: Part[] = [];
  try {
    // All before the body: it is never edited on the canvas.
    for (;;) {
      while (/\s/.test(text[i] ?? "")) i++;
      if (is(/^<[!?]/)) { comment(); continue; }
      const m = /^<\/head\s*>/i.exec(text.slice(i, i + 40));
      if (m) { i += m[0].length; continue; }
      if (!is(/^<[a-z]/i)) break;
      const from = i;
      const { name, at } = start();
      if (name === "body") break;
      if (!HEAD.test(name)) { i = from; break; }
      if (WORDS.test(name)) words(name, at);
    }
    body = i;

    const stack: Open[] = [];
    const put = (p: Part) => (stack.at(-1)?.part.kids ?? kids).push(p);
    const shut = (o: Open, to: number, close: string) => {
      o.part.inner = text.slice(o.from, to);
      o.part.close = close;
      o.part.raw = text.slice(o.at, to) + close;
    };
    /** Ends what may stay open, down to the element with this place. */
    const down = (to: number, at: number) => {
      while (stack.length > to) {
        const o = stack.pop()!;
        if (!LAX.test(o.part.name)) throw new No(`<${o.part.name}> is not closed`, o.at);
        shut(o, at, "");
      }
    };
    while (i < text.length) {
      const at = i;
      if (is(/^<[!?]/)) { put(part("comment", comment())); continue; }
      if (is(/^<\/[a-z]/i)) {
        const name = /^[^\s/>]+/.exec(text.slice(i + 2, i + 80))![0].toLowerCase();
        const close = text.indexOf(">", i);
        if (close < 0) throw new No(`</${name}> is not finished`, at);
        if (name === "body" || name === "html") { down(0, at); break; }
        const n = stack.findLastIndex((o) => o.part.name === name);
        if (n < 0) throw new No(`</${name}> has no start`, at);
        const open = stack[n + 1];
        if (open && !stack[n].foreign && !ENDING.test(name)) throw new No(`<${open.part.name}> is not closed`, open.at);
        down(n + 1, at);
        i = close + 1;
        shut(stack.pop()!, at, text.slice(at, i));
        continue;
      }
      if (is(/^<[a-z]/i)) {
        const { name, self, has } = start();
        if (/^(html|head|body|plaintext|frameset)$/.test(name)) throw new No(`<${name}> does not belong here`, at);
        const p = part("element", "", name);
        p.open = p.raw = text.slice(at, i);
        p.has = has;
        const foreign = name === "svg" || name === "math" || (!!stack.at(-1)?.foreign && stack.at(-1)!.part.name !== "foreignobject");
        for (let t = stack.at(-1); t && !foreign && !t.foreign && ENDS.some(([a, b]) => a.test(t!.part.name) && b.test(name)); t = stack.at(-1)) down(stack.length - 1, at);
        put(p);
        if (foreign ? self : VOID.test(name)) continue;
        if (!foreign && WORDS.test(name)) {
          const w = words(name, at);
          Object.assign(p, w, { raw: text.slice(at, i), kids: w.inner ? [part("text", w.inner)] : [] });
        } else stack.push({ part: p, at, from: i, foreign });
        continue;
      }
      // Text, up to the next tag. A < that starts none belongs to it.
      if (is(/^<\//)) throw new No("</ has no name", at);
      do i++; while (i < text.length && !is(/^<[a-z!?/]/i));
      put(part("text", text.slice(at, i)));
    }
    down(0, text.length);
    end = i;
    if (text.slice(end).replace(/<!--[\s\S]*?-->|<\/(body|html)\s*>/gi, "").trim()) throw new No("There is more after the end of the page", end);
  } catch (e) {
    if (!(e instanceof No)) throw e;
    return { before: "", kids: [], after: "", no: e.message, line: text.slice(0, e.at).split("\n").length };
  }
  return { before: text.slice(0, body), kids, after: text.slice(end), no: "", line: 0 };
}

/** The white space after the end of the body. The browser puts it into the body. */
export const tail = (after: string) => after.replace(/<!--[\s\S]*?-->|<\/(body|html)\s*>/gi, "").replace(/\r\n?/g, "\n");

const NAMED_ENTITIES: Record<string, string> = { quot: '"', apos: "'", lt: "<", gt: ">", amp: "&" };
export const decodeEntities = (s: string) => s
  .replace(/&#x([0-9a-f]+);/gi, (all, h: string) => {
    const cp = parseInt(h, 16);
    return cp >= 0 && cp <= 0x10ffff ? String.fromCodePoint(cp) : all;
  })
  .replace(/&#(\d+);/g, (all, d: string) => {
    const cp = parseInt(d, 10);
    return cp >= 0 && cp <= 0x10ffff ? String.fromCodePoint(cp) : all;
  })
  .replace(/&(quot|apos|lt|gt|amp);/g, (all, k: string) => NAMED_ENTITIES[k] ?? all);
