// Reads the little Markdown that agents write. It gives parts, never HTML: what an agent says can't become markup.
export type Inline =
  | { kind: "text" | "code" | "italic" | "strike"; text: string }
  | { kind: "bold"; text: string; parts: Inline[] }
  | { kind: "link"; text: string; to: string }
  | { kind: "blockedImage"; text: string; to: string; host: string };
export type AlertKind = "note" | "tip" | "important" | "warning" | "caution";
export type Block =
  | { kind: "text"; parts: Inline[] }
  | { kind: "heading"; level?: number; parts: Inline[] }
  | { kind: "quote"; parts: Inline[] }
  | { kind: "alert"; alert: AlertKind; parts: Inline[] }
  | { kind: "carousel"; slides: Block[][] }
  | { kind: "hr" }
  | { kind: "list"; ordered: boolean; items: { depth: number; mark: string; checked?: boolean; parts: Inline[] }[] }
  | { kind: "code"; lang: string; text: string }
  | { kind: "table"; rows: Inline[][][] };

export type MermaidNodeShape = "rect" | "round" | "circle" | "diamond";
export interface MermaidNode { id: string; label: string; shape: MermaidNodeShape; x: number; y: number; w: number; h: number }
export interface MermaidEdge { from: string; to: string; label: string; style: "solid" | "dashed" | "thick" }
export interface MermaidFlow {
  kind: "flowchart";
  direction: "TD" | "LR" | "RL" | "BT";
  nodes: MermaidNode[];
  edges: MermaidEdge[];
  width: number;
  height: number;
}
export interface MermaidSeqMsg { from: string; to: string; label: string; dashed: boolean; y: number }
export interface MermaidSequence {
  kind: "sequence";
  participants: { id: string; label: string; x: number; w: number }[];
  messages: MermaidSeqMsg[];
  width: number;
  height: number;
}
export type MermaidDiagram = MermaidFlow | MermaidSequence;

export interface CodeToken {
  kind: "plain" | "kw" | "str" | "num" | "com" | "type";
  text: string;
}

/** Detects remote http(s) or protocol-relative image URLs so agent markdown never auto-fetches them. */
export function parseRemoteImageUrl(raw: string): { href: string; host: string } | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  const candidate = /^\/\//.test(trimmed)
    ? `https:${trimmed}`
    : /^https?:/i.test(trimmed)
      ? trimmed
      : null;
  if (!candidate) return null;
  try {
    const u = new URL(candidate);
    if (u.protocol !== "http:" && u.protocol !== "https:") return null;
    if (!u.host) return { href: "", host: "unknown host" };
    // Strip embedded credentials from the rendered metadata and click-to-open href.
    const safe = new URL(u.href);
    safe.username = "";
    safe.password = "";
    return { href: safe.href, host: u.host };
  } catch {
    // Malformed http(s)/protocol-relative URL: still block so the browser cannot coerce it.
    const fallback = candidate.replace(/^[a-z]+:\/\//i, "").split(/[/?#\\]/)[0] || "unknown host";
    return { href: "", host: fallback.slice(0, 120) };
  }
}

type Linked = { kind: "text"; text: string } | { kind: "link"; text: string; to: string };
// An address in an agent's text, where one in quotes belongs to code, and one in any other text, such as what a command printed.
const inText = /(?<![\w/="'.@-])(?:https?:\/\/|www\.(?=[\w-]+\.[a-z]))[^\s<>"'`⟨。、，！？；：（）「」『』《》【】\x00-\x1f\x7f]+/gi;
const inAny = /(?<=^|[^\w/.@-]|\x1b\[[\d;]*m)(?:https?:\/\/|www\.(?=[\w-]+\.[a-z]))[^\s<>"'`\\⟨。、，！？；：（）「」『』《》【】\x00-\x1f\x7f]+/gi;

/** Text, in which a web address can be opened. What ends the sentence, or closes the bracket around it, is not part of it. */
function words(s: string, re = inText): Linked[] {
  const out: Linked[] = [];
  let at = 0;
  for (const m of s.matchAll(re)) {
    if (m[0].length > 4000) continue; // data, not an address
    let to = m[0].replace(/[.,;:!?*]+$/, "");
    while (/[)\]]$/.test(to) && to.split(to.endsWith(")") ? "(" : "[").length < to.split(to.at(-1)!).length) to = to.slice(0, -1).replace(/[.,;:!?*]+$/, "");
    const address = /^www\./i.test(to) ? `https://${to}` : to;
    if (!URL.canParse(address)) continue;
    if (m.index > at) out.push({ kind: "text", text: s.slice(at, m.index) });
    out.push({ kind: "link", text: to, to: address });
    at = m.index + to.length;
  }
  if (at < s.length) out.push({ kind: "text", text: s.slice(at) });
  return out;
}

/** Text that is no Markdown, in parts: what can be opened, and the rest as it is. */
export const linked = (s: string) => words(s, inAny);

export function inline(s: string): Inline[] {
  if (s.length > 10_000) return words(s); // nobody writes that, and to look for signs in it takes very long
  const out: Inline[] = [];
  const re = /`([^`]+)`|\*\*(.+?)\*\*|~~([^~\s][^~]*?)~~|(?<![\w*])\*([^*\s][^*]*?)\*(?![\w*])|!\[([^\]]*)\]\(\s*(?:<([^>\s]+)>|([^)\s]+))(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)|\[([^\]]+)\]\(\s*(?:<([^>\s]+)>|((?:[^()\s]|\([^()\s]*\))+))(?:\s+(?:"[^"]*"|'[^']*'))?\s*\)/g;
  let at = 0;
  for (const m of s.matchAll(re)) {
    if (m.index > at) out.push(...words(s.slice(at, m.index)));
    if (m[1] !== undefined) out.push({ kind: "code", text: m[1] });
    else if (m[2] !== undefined) out.push({ kind: "bold", text: m[2], parts: inline(m[2]) });
    else if (m[3] !== undefined) out.push({ kind: "strike", text: m[3] });
    else if (m[4] !== undefined) out.push({ kind: "italic", text: m[4] });
    else if (m[5] !== undefined) {
      const target = m[6] ?? m[7];
      const remote = parseRemoteImageUrl(target);
      if (remote) {
        out.push({ kind: "blockedImage", text: m[5], to: remote.href, host: remote.host });
      } else if (m[5]) {
        // Preserve existing behavior for local/relative/non-remote image references.
        out.push({ kind: "text", text: "!" });
        out.push({ kind: "link", text: m[5], to: target });
      } else {
        out.push({ kind: "text", text: m[0] });
      }
    } else out.push({ kind: "link", text: m[8], to: m[9] ?? m[10] });
    at = m.index + m[0].length;
  }
  if (at < s.length) out.push(...words(s.slice(at)));
  return out;
}

/** Parses a file:// link into a clickable project file path, line number, and readable chip label. */
export function fileLink(to: string, fallbackText = ""): { path: string; line: number; label: string } | null {
  if (!/^file:\/\//i.test(to)) return null;
  let raw = to.slice(7);
  let hash = "";
  const hi = raw.indexOf("#");
  if (hi >= 0) {
    hash = raw.slice(hi + 1);
    raw = raw.slice(0, hi);
  }
  try { raw = decodeURIComponent(raw); } catch { /* keep as-is */ }
  // Windows file:///C:/... -> C:/...
  if (/^\/[A-Za-z]:\//.test(raw)) raw = raw.slice(1);
  if (!raw) return null;
  let line = 0;
  let range = "";
  const lm = hash.match(/^L?(\d+)(?:-L?(\d+))?$/i);
  if (lm) {
    line = Number(lm[1]) || 0;
    range = lm[2] ? `:${lm[1]}-${lm[2]}` : `:${lm[1]}`;
  } else {
    const colon = raw.match(/:(\d+)(?:-(\d+))?$/);
    if (colon) {
      line = Number(colon[1]) || 0;
      range = colon[2] ? `:${colon[1]}-${colon[2]}` : `:${colon[1]}`;
      raw = raw.slice(0, colon.index);
    }
  }
  const base = raw.split(/[\\/]/).at(-1) || fallbackText || raw;
  return { path: raw, line, label: `${base}${range}` };
}

const codeTokenRe = /(\/\/[^\n]*|\/\*[\s\S]*?\*\/|#[^\n]*)|("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`)|\b(0x[\da-fA-F]+|\d+(?:\.\d+)?(?:px|rem|em|vh|vw|ms|s|%)?)\b|\b(async|await|break|case|catch|class|const|continue|default|defer|def|else|enum|export|extends|false|finally|fn|for|from|func|function|go|if|impl|import|in|interface|let|match|mut|new|nil|null|package|private|protected|pub|public|range|return|select|static|struct|super|switch|this|throw|true|try|type|typeof|undefined|var|void|while|yield)\b|\b([A-Z][A-Za-z0-9_]*)\b/g;
// In these "#" is no comment, but a colour, a private field or an id.
const noHash = /^(?:[cm]?[jt]sx?|javascript|typescript|css|scss|less|pcss|html?|xml|vue|svelte|astro|go|rust|rs|java|kotlin|kt|swift|c|h|cpp|cc|hpp|cs|json|jsonc|weft)$/i;
const noHashRe = new RegExp(codeTokenRe.source.replace("|#[^\\n]*", ""), "g");

const shellPart = /"(?:\\[\s\S]|[^"\\])*"|'[^']*'|\$(?:\{[^}\n]*\}|\w+|[@#?*!$-])|\\[\s\S]|\s|[^\s"'$;&|()<>\\#]+|[\s\S]/g;
const shellWords = new Set("if then elif else fi for in do done while until case esac function return export local set cd exit break continue source".split(" "));
/** A command for a shell. Its words count as such only where a command begins, and # only where a word does. */
function shell(text: string): CodeToken[] {
  const out: CodeToken[] = [];
  const add = (kind: CodeToken["kind"], s: string) => { const last = out.at(-1); if (kind === "plain" && last?.kind === "plain") last.text += s; else out.push({ kind, text: s }); };
  let begins = true; // a command can begin here
  let word = false; // within a word
  let past = 0; // a comment goes to here
  for (const m of text.matchAll(shellPart)) {
    const s = m[0];
    if (m.index < past) continue;
    if (/^[\s;&|()]$/.test(s)) {
      add("plain", s);
      if (s.trim() || s === "\n") begins = true;
      word = false;
      continue;
    }
    if (s === "#" && !word) {
      const end = text.indexOf("\n", m.index);
      past = end < 0 ? text.length : end;
      add("com", text.slice(m.index, past));
      continue;
    }
    const key: boolean = !word && shellWords.has(s) && (begins || s === "in");
    add(key ? "kw" : s.length > 1 && /^["']/.test(s) ? "str" : s.length > 1 && s[0] === "$" ? "type" : "plain", s);
    begins = (key && /^(?:if|then|elif|else|do|while|until)$/.test(s)) || (begins && /^\w+=/.test(s));
    word = true;
  }
  return out;
}

/** Lightweight, zero-dependency syntax tokenizer for fenced code blocks. Produces safe token spans, never HTML. */
export function highlightCode(text: string, lang: string): CodeToken[] {
  const trimmed = lang.trim();
  if (!text || text.length > 40_000 || !trimmed || /^(text|txt|plain|log|output|diff)$/i.test(trimmed)) {
    return [{ kind: "plain", text }];
  }
  if (/^(?:sh|bash|zsh|shell)$/i.test(trimmed)) return shell(text);
  const tokens: CodeToken[] = [];
  let at = 0;
  for (const m of text.matchAll(noHash.test(trimmed) ? noHashRe : codeTokenRe)) {
    if (m.index > at) tokens.push({ kind: "plain", text: text.slice(at, m.index) });
    if (m[1] !== undefined) tokens.push({ kind: "com", text: m[1] });
    else if (m[2] !== undefined) tokens.push({ kind: "str", text: m[2] });
    else if (m[3] !== undefined) tokens.push({ kind: "num", text: m[3] });
    else if (m[4] !== undefined) tokens.push({ kind: /^(?:css|scss|less|pcss)$/i.test(trimmed) ? "plain" : "kw", text: m[4] });
    else tokens.push({ kind: "type", text: m[5] });
    at = m.index + m[0].length;
  }
  if (at < text.length) tokens.push({ kind: "plain", text: text.slice(at) });
  return tokens;
}

const item = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;
const cellSep = /^\s*:?-+:?\s*$/;
const hrLine = /^\s*(?:---+|\*\*\*+|___+)\s*$/;

/** Linear-time check for a Markdown table separator row like "| --- | :---: |". */
function isTableSep(line: string): boolean {
  if (!line.includes("|") || !line.includes("-")) return false;
  const parts = line.trim().replace(/^\||\|$/g, "").split("|");
  return parts.length > 0 && parts.every((c) => cellSep.test(c));
}

function matchFenceOpen(line: string): { fence: string; lang: string } | null {
  const m = line.match(/^\s*(`{3,}|~{3,})\s*([\w-]*)/);
  return m ? { fence: m[1], lang: m[2] } : null;
}

function isFenceClose(line: string, fence: string): boolean {
  const t = line.trimStart();
  if (!t.startsWith(fence)) return false;
  const ch = fence[0];
  let n = 0;
  while (n < t.length && t[n] === ch) n++;
  return n >= fence.length && !t.slice(n).trim();
}

/** Reads a text that grows: what was read and can't change any more is kept, with the same objects, so nothing is drawn again. */
export function growing() {
  let done = ""; // up to an empty line outside of code, with something after it that begins a new part
  let kept: Block[] = [];
  return (s: string): Block[] => {
    if (!s.startsWith(done)) [done, kept] = ["", []];
    const rest = s.slice(done.length);
    let [at, cut, fence, inCarousel, innerFence] = [0, 0, "", false, ""];
    for (;;) {
      const end = rest.indexOf("\n", at);
      if (end < 0) break;
      const line = rest.slice(at, end);
      if (fence) {
        if (inCarousel && innerFence) {
          if (isFenceClose(line, innerFence)) innerFence = "";
        } else if (isFenceClose(line, fence)) {
          fence = "";
          inCarousel = false;
          cut = end + 1;
        } else if (inCarousel) {
          const inner = matchFenceOpen(line);
          if (inner) innerFence = inner.fence;
        }
      } else {
        const open = matchFenceOpen(line);
        if (open) {
          fence = open.fence;
          inCarousel = open.lang.toLowerCase() === "carousel";
          innerFence = "";
        } else if (!line.trim() && /^[^\s\-*+\d>]/.test(rest.slice(end + 1, end + 2))) {
          cut = end + 1; // a list or quote goes on over empty lines
        }
      }
      at = end + 1;
    }
    if (cut) {
      kept = [...kept, ...markdown(rest.slice(0, cut))];
      done = s.slice(0, done.length + cut);
    }
    return [...kept, ...markdown(s.slice(done.length))];
  };
}

/** Splits a carousel block into safe parsed Markdown slide arrays, ignoring slide markers inside inner code fences. */
export function parseCarousel(text: string): Block[][] {
  const slides: string[] = [];
  let cur: string[] = [];
  let inner = "";
  for (const line of text.split("\n")) {
    if (inner) {
      if (isFenceClose(line, inner)) inner = "";
      cur.push(line);
    } else {
      const open = matchFenceOpen(line);
      if (open) {
        inner = open.fence;
        cur.push(line);
      } else if (/^\s*<!--\s*slide\s*-->\s*$/i.test(line)) {
        slides.push(cur.join("\n").trim());
        cur = [];
      } else {
        cur.push(line);
      }
    }
  }
  slides.push(cur.join("\n").trim());
  return slides.filter((s) => s.length > 0).map((s) => markdown(s));
}

function unquoteNodeLabel(raw: string): string {
  const s = raw.trim();
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) return s.slice(1, -1);
  return s;
}

function parseNodeToken(tok: string): { id: string; label: string; shape: MermaidNodeShape } | null {
  const t = tok.trim();
  if (!t) return null;
  if (t === "[*]") return { id: "__start_end__", label: "●", shape: "circle" };
  let m = t.match(/^([A-Za-z0-9_.-]+)\s*\(\(([\s\S]+?)\)\)$/);
  if (m) return { id: m[1], label: unquoteNodeLabel(m[2]), shape: "circle" };
  m = t.match(/^([A-Za-z0-9_.-]+)\s*\(\[([\s\S]+?)\]\)$/);
  if (m) return { id: m[1], label: unquoteNodeLabel(m[2]), shape: "round" };
  m = t.match(/^([A-Za-z0-9_.-]+)\s*\[([\s\S]+?)\]$/);
  if (m) return { id: m[1], label: unquoteNodeLabel(m[2]), shape: "rect" };
  m = t.match(/^([A-Za-z0-9_.-]+)\s*\(([\s\S]+?)\)$/);
  if (m) return { id: m[1], label: unquoteNodeLabel(m[2]), shape: "round" };
  m = t.match(/^([A-Za-z0-9_.-]+)\s*\{([\s\S]+?)\}$/);
  if (m) return { id: m[1], label: unquoteNodeLabel(m[2]), shape: "diamond" };
  m = t.match(/^([A-Za-z0-9_.-]+)$/);
  if (m) return { id: m[1], label: m[1], shape: "rect" };
  return null;
}

function clipLabel(label: string, max: number): string {
  return label.length > max ? `${label.slice(0, max - 1)}…` : label;
}

function measureLabel(label: string, shape: MermaidNodeShape): { w: number; h: number } {
  if (shape === "circle") {
    const len = Math.min(16, Math.max(4, label.length));
    const d = Math.max(40, Math.min(148, Math.round(len * 7.2 + 28)));
    return { w: d, h: d };
  }
  if (shape === "diamond") {
    const len = Math.min(22, Math.max(4, label.length));
    return { w: Math.max(96, Math.min(280, Math.round(len * 10 + 40))), h: 52 };
  }
  const len = Math.min(34, Math.max(4, label.length));
  return { w: Math.max(76, Math.min(260, Math.round(len * 7.5 + 28))), h: 38 };
}

/** Pure, zero-dependency parser for safe inline SVG rendering of common Mermaid diagrams. Never returns HTML. */
export function parseMermaid(source: string): MermaidDiagram | null {
  const lines = source.split("\n").map((l) => l.trim()).filter((l) => l && !l.startsWith("%%"));
  if (!lines.length || lines.some((l) => l.length > 1000)) return null;
  const head = lines[0];

  if (/^sequenceDiagram\b/i.test(head)) {
    const pMap = new Map<string, string>();
    const rawMsgs: { from: string; to: string; label: string; dashed: boolean }[] = [];
    const ensureP = (id: string, label?: string) => {
      if (!pMap.has(id)) pMap.set(id, label?.trim() || id);
      else if (label?.trim()) pMap.set(id, label.trim());
    };
    for (const line of lines.slice(1)) {
      const pm = line.match(/^(?:participant|actor)\s+([A-Za-z0-9_.-]+)(?:\s+as\s+(.+))?$/i);
      if (pm) { ensureP(pm[1], pm[2]); continue; }
      const mm = line.match(/^([A-Za-z0-9_.]+(?:-[A-Za-z0-9_.]+)*)\s*(-->>|->>|-->|->|--\)|-\))\s*([A-Za-z0-9_.]+(?:-[A-Za-z0-9_.]+)*)\s*:\s*(.*)$/);
      if (mm) {
        ensureP(mm[1]);
        ensureP(mm[3]);
        rawMsgs.push({ from: mm[1], to: mm[3], label: mm[4].trim(), dashed: mm[2].startsWith("--") });
      }
    }
    if (!pMap.size || pMap.size > 60 || rawMsgs.length > 100) return null;
    const padX = 24;
    const minGap = 44;
    const rawParticipants = [...pMap.entries()].map(([id, label]) => {
      const clipped = clipLabel(label, 28);
      const w = Math.max(104, Math.round(clipped.length * 7.2 + 28));
      return { id, label: clipped, w };
    });
    let cursorX = padX;
    const participants = rawParticipants.map((p) => {
      const x = cursorX + p.w / 2;
      cursorX += p.w + minGap;
      return { ...p, x };
    });
    const pIndex = new Map(participants.map((p) => [p.id, p]));
    const msgGap = 44;
    const topY = 58;
    const messages = rawMsgs.map((m, idx) => ({ ...m, label: clipLabel(m.label, 48), y: topY + 26 + idx * msgGap }));
    let maxRight = participants.reduce((m, p) => Math.max(m, p.x + p.w / 2), 0);
    for (const m of messages) {
      if (m.from === m.to) {
        const a = pIndex.get(m.from);
        if (!a) continue;
        const lw = m.label ? Math.max(24, m.label.length * 6.8 + 12) : 0;
        maxRight = Math.max(maxRight, a.x + 36, m.label ? a.x + 34 + lw : 0);
      } else {
        const a = pIndex.get(m.from);
        const b = pIndex.get(m.to);
        if (a && b && m.label) {
          const lw = Math.max(24, m.label.length * 6.8 + 12);
          maxRight = Math.max(maxRight, (a.x + b.x) / 2 + lw / 2);
        }
      }
    }
    const width = Math.max(240, Math.ceil(maxRight + padX));
    const height = Math.max(120, topY + 34 + messages.length * msgGap);
    return { kind: "sequence", participants, messages, width, height };
  }

  let dir: "TD" | "LR" | "RL" | "BT" | null = null;
  const fm = head.match(/^(?:flowchart|graph)\s+(TD|TB|LR|RL|BT)\b/i);
  if (fm) {
    const raw = fm[1].toUpperCase();
    dir = raw === "TB" ? "TD" : (raw as "TD" | "LR" | "RL" | "BT");
  } else if (/^stateDiagram(?:-v2)?\b/i.test(head)) {
    dir = "TD";
  }
  if (!dir) return null;

  const nodeMap = new Map<string, { id: string; label: string; shape: MermaidNodeShape }>();
  const edges: MermaidEdge[] = [];
  const edgeRe = /\s*(-->|-\.->|==>|---)\s*(?:\|([^|]*)\|\s*)?/;
  const upsert = (n: { id: string; label: string; shape: MermaidNodeShape }) => {
    const prev = nodeMap.get(n.id);
    if (!prev) nodeMap.set(n.id, n);
    else if (prev.label === prev.id && n.label !== n.id) nodeMap.set(n.id, n);
    else if (prev.shape === "rect" && n.shape !== "rect") nodeMap.set(n.id, { ...prev, shape: n.shape });
  };

  let stateStarCount = 0;
  for (const line of lines.slice(1)) {
    if (/^(?:subgraph|end|style|classDef|class|linkStyle|click|direction)\b/i.test(line)) continue;
    // Handle state label syntax: A --> B : reason
    const colonSplit = line.match(/^(.+?)\s*:\s*([^:]+)$/);
    const hasArrow = /-->|-\.->|==>|---/.test(line);
    if (hasArrow) {
      let body = line;
      let trailingLabel = "";
      if (colonSplit && !/\[[^\]]*:[^\]]*\]/.test(line) && !/\|[^|]*\|/.test(line)) {
        body = colonSplit[1];
        trailingLabel = colonSplit[2].trim();
      }
      const segments: { raw: string; op?: string; label?: string }[] = [];
      let rest = body;
      for (;;) {
        const m = rest.match(edgeRe);
        if (!m || m.index === undefined) { segments.push({ raw: rest }); break; }
        segments.push({ raw: rest.slice(0, m.index), op: m[1], label: (m[2] ?? "").trim() });
        rest = rest.slice(m.index + m[0].length);
      }
      const parsed: { id: string; label: string; shape: MermaidNodeShape }[] = [];
      for (let idx = 0; idx < segments.length; idx++) {
        let p = parseNodeToken(segments[idx].raw);
        if (!p) { parsed.push({ id: "", label: "", shape: "rect" }); continue; }
        if (p.id === "__start_end__") p = { ...p, id: idx === 0 ? "__start__" : `__end_${stateStarCount++}__`, label: "" };
        upsert(p);
        parsed.push(p);
      }
      for (let idx = 0; idx < segments.length - 1; idx++) {
        const a = parsed[idx];
        const b = parsed[idx + 1];
        if (!a?.id || !b?.id) continue;
        const op = segments[idx].op ?? "-->";
        edges.push({
          from: a.id,
          to: b.id,
          label: clipLabel(segments[idx].label || (idx === segments.length - 2 ? trailingLabel : ""), 32),
          style: op === "-.->" ? "dashed" : op === "==>" ? "thick" : "solid",
        });
      }
    } else {
      const p = parseNodeToken(line);
      if (p) upsert(p);
    }
  }
  if (!nodeMap.size || nodeMap.size > 60) return null;

  // Assign topological levels with cycle guard.
  const ids = [...nodeMap.keys()];
  const outMap = new Map<string, string[]>();
  const inDeg = new Map<string, number>();
  for (const id of ids) { outMap.set(id, []); inDeg.set(id, 0); }
  for (const e of edges) {
    outMap.get(e.from)?.push(e.to);
    inDeg.set(e.to, (inDeg.get(e.to) ?? 0) + 1);
  }
  const level = new Map<string, number>();
  const queue = ids.filter((id) => (inDeg.get(id) ?? 0) === 0);
  if (!queue.length) queue.push(ids[0]);
  const queued = new Set(queue);
  for (const id of queue) level.set(id, 0);
  const visited = new Set<string>();
  while (queue.length) {
    const cur = queue.shift()!;
    visited.add(cur);
    const l = level.get(cur) ?? 0;
    for (const next of outMap.get(cur) ?? []) {
      if (!visited.has(next) && (level.get(next) ?? -1) < l + 1) level.set(next, l + 1);
      if (!visited.has(next) && !queued.has(next)) {
        queued.add(next);
        queue.push(next);
      }
    }
  }
  for (const id of ids) if (!level.has(id)) level.set(id, 0);

  const maxLevel = Math.max(0, ...level.values());
  const layers: string[][] = Array.from({ length: maxLevel + 1 }, () => []);
  for (const id of ids) layers[level.get(id) ?? 0].push(id);
  if (dir === "BT" || dir === "RL") layers.reverse();

  const horizontal = dir === "LR" || dir === "RL";
  const pad = 22;
  const gapMain = horizontal ? 56 : 44;
  const gapCross = horizontal ? 24 : 26;

  const sized = new Map<string, { id: string; label: string; shape: MermaidNodeShape; w: number; h: number }>();
  for (const [id, n] of nodeMap) {
    const maxLen = n.shape === "circle" ? 16 : n.shape === "diamond" ? 22 : 34;
    const label = clipLabel(n.label, maxLen);
    const dim = n.shape === "circle" && !label ? { w: 22, h: 22 } : measureLabel(label, n.shape);
    sized.set(id, { ...n, label, ...dim });
  }

  const layerMetrics = layers.map((layer) => {
    const items = layer.map((id) => sized.get(id)!);
    const main = Math.max(...items.map((x) => (horizontal ? x.w : x.h)));
    const cross = items.reduce((s, x) => s + (horizontal ? x.h : x.w), 0) + Math.max(0, items.length - 1) * gapCross;
    return { items, main, cross };
  });

  const totalMain = layerMetrics.reduce((s, l) => s + l.main, 0) + Math.max(0, layerMetrics.length - 1) * gapMain;
  const totalCross = Math.max(...layerMetrics.map((l) => l.cross));
  const hasSelf = edges.some((e) => e.from === e.to);
  const maxSelfLabelW = edges
    .filter((e) => e.from === e.to && e.label)
    .reduce((m, e) => Math.max(m, Math.max(24, e.label.length * 7.2 + 12)), 0);
  const selfExtra = hasSelf ? Math.max(56, Math.ceil(36 + maxSelfLabelW / 2)) : 0;
  const width = (horizontal ? totalMain : totalCross) + pad * 2 + selfExtra;
  const height = (horizontal ? totalCross : totalMain) + pad * 2;

  const nodes: MermaidNode[] = [];
  let cursorMain = pad;
  for (const lm of layerMetrics) {
    let cursorCross = pad + (totalCross - lm.cross) / 2;
    for (const item of lm.items) {
      if (horizontal) {
        nodes.push({ ...item, x: cursorMain + (lm.main - item.w) / 2, y: cursorCross });
        cursorCross += item.h + gapCross;
      } else {
        nodes.push({ ...item, x: cursorCross, y: cursorMain + (lm.main - item.h) / 2 });
        cursorCross += item.w + gapCross;
      }
    }
    cursorMain += lm.main + gapMain;
  }

  return { kind: "flowchart", direction: dir, nodes, edges, width: Math.max(180, width), height: Math.max(80, height) };
}

export function markdown(s: string): Block[] {
  const out: Block[] = [];
  const lines = s.split("\n");
  let text: string[] = [];
  const flush = () => {
    if (text.length) out.push({ kind: "text", parts: inline(text.join("\n")) });
    text = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const open = matchFenceOpen(line);
    const li = line.match(item);
    const hm = line.match(/^(#{1,6})\s+(.*)$/);
    const cells = (l: string) => l.trim().replace(/^\||\|$/g, "").split("|").map((c) => inline(c.trim()));
    if (open) {
      flush();
      const code: string[] = [];
      const inCarousel = open.lang.toLowerCase() === "carousel";
      let innerFence = "";
      while (++i < lines.length) {
        const cur = lines[i];
        if (inCarousel && innerFence) {
          if (isFenceClose(cur, innerFence)) innerFence = "";
          code.push(cur);
        } else if (isFenceClose(cur, open.fence)) {
          break;
        } else {
          if (inCarousel) {
            const inner = matchFenceOpen(cur);
            if (inner) innerFence = inner.fence;
          }
          code.push(cur);
        }
      }
      const lang = open.lang;
      const body = code.join("\n");
      if (inCarousel) {
        out.push({ kind: "carousel", slides: parseCarousel(body) });
      } else {
        out.push({ kind: "code", lang, text: body });
      }
    } else if (hm) {
      flush();
      out.push({ kind: "heading", level: hm[1].length, parts: inline(hm[2]) });
    } else if (hrLine.test(line)) {
      flush();
      out.push({ kind: "hr" });
    } else if (/^\s*>\s?/.test(line)) {
      flush();
      const q: string[] = [line.replace(/^\s*>\s?/, "")];
      while (i + 1 < lines.length && /^\s*>\s?/.test(lines[i + 1])) q.push(lines[++i].replace(/^\s*>\s?/, ""));
      const am = q[0].match(/^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*(.*)$/i);
      if (am) {
        const bodyLines = am[2] ? [am[2], ...q.slice(1)] : q.slice(1);
        while (bodyLines.length && !bodyLines[0].trim()) bodyLines.shift();
        out.push({ kind: "alert", alert: am[1].toLowerCase() as AlertKind, parts: inline(bodyLines.join("\n")) });
      } else {
        out.push({ kind: "quote", parts: inline(q.join("\n")) });
      }
    } else if (line.includes("|") && isTableSep(lines[i + 1] ?? "")) {
      flush();
      const rows = [cells(line)];
      for (i++; i + 1 < lines.length && lines[i + 1].includes("|"); i++) rows.push(cells(lines[i + 1]));
      out.push({ kind: "table", rows });
    } else if (li) {
      flush();
      const last = out.at(-1);
      const ordered = /\d/.test(li[2]);
      const tm = !ordered ? li[3].match(/^\[([ xX])\]\s+(.*)$/) : null;
      const it = tm
        ? { depth: Math.min(4, Math.floor(li[1].length / 2)), mark: "•", checked: tm[1].toLowerCase() === "x", parts: inline(tm[2]) }
        : { depth: Math.min(4, Math.floor(li[1].length / 2)), mark: ordered ? li[2] : "•", parts: inline(li[3]) };
      if (last?.kind === "list") last.items.push(it);
      else out.push({ kind: "list", ordered, items: [it] });
    } else if (!line.trim()) flush();
    else text.push(line);
  }
  flush();
  return out;
}

/** Detects a multiple-choice question in an agent's final message (e.g. "Which one...?" followed by 2-6 list options) so Weft can show clickable reply cards. */
export function extractQuickChoices(text: string): { question: string; options: string[] } | null {
  const blocks = markdown(text.trim());
  if (blocks.length < 2) return null;
  const last = blocks.at(-1);
  const prev = blocks.at(-2);
  if (last?.kind !== "list" || last.items.length < 2 || last.items.length > 6) return null;
  if (last.items.some((it) => it.depth > 0)) return null;
  const plain = (parts: Inline[]): string => parts.map((p) => (p.kind === "bold" ? plain(p.parts) : p.kind === "blockedImage" ? (p.text || p.host) : p.text)).join("").trim();
  const prompt = prev?.kind === "text" || prev?.kind === "heading" ? plain(prev.parts) : "";
  const numbered = last.ordered || last.items.every((it) => /^\[?\d+\]?[.):]?\s+/.test(plain(it.parts)));
  const asks = prompt.includes("?") || /\b(which|choose|pick|select|prefer)\b/i.test(prompt);
  if (!asks && !numbered) return null;
  if (!prompt.includes("?") && numbered && !/\b(which|choose|pick|select|prefer|would you like)\b/i.test(prompt)) return null;
  const options = last.items.map((it) => plain(it.parts).replace(/^\[(\d+)\]\s*/, "").trim()).filter(Boolean);
  if (options.length < 2 || options.some((o) => o.length > 180)) return null;
  return { question: prompt.split("\n").at(-1)?.trim() || "Choose an option", options };
}

/** A short name for a command that has none: "python3 -c '…'" is not cut inside its words. */
export function checkName(command: string): string {
  const words = command.trim().split(/\s+/);
  while (words.length > 1 && /^\w+=/.test(words[0])) words.shift(); // CI=1
  const odd = words.findIndex((w, i) => i > 0 && /["'`$|&;<>(){}]|^-|^\.+[\\/]/.test(w));
  return words.slice(0, Math.min(3, odd < 0 ? 3 : odd)).map((w) => w.split(/[\\/]/).at(-1)).join(" ").slice(0, 60);
}

/** The checks that an agent proposes, in a block that weft asked for. What takes long is not switched on. */
export function checkBlock(text: string): { name: string; command: string; dir: string; on: boolean }[] | null {
  try {
    const one = JSON.parse(text) as unknown;
    const v = Array.isArray(one) ? one : [one];
    if (!v.length || v.length > 20) return null;
    return v.map((c) => {
      if (typeof c?.command !== "string" || !c.command.trim()) throw new Error("no command");
      return { name: String(c.name || checkName(c.command)).slice(0, 60), command: c.command.trim(), dir: String(c.dir ?? ""), on: c.slow !== true };
    });
  } catch {
    return null;
  }
}

/** The commands that an agent proposes for running the project, in a block that weft asked for. */
export function runBlock(text: string): { name: string; command: string; dir: string; pages: boolean }[] | null {
  try {
    const v = JSON.parse(text) as unknown;
    if (!Array.isArray(v) || !v.length || v.length > 20) return null;
    return v.map((p) => {
      if (typeof p?.command !== "string" || !p.command.trim()) throw new Error("no command");
      return { name: String(p.name ?? "App").slice(0, 60), command: p.command.trim(), dir: String(p.dir ?? ""), pages: p.pages !== false };
    });
  } catch {
    return null;
  }
}
