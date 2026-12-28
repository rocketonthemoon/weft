// Reads the little Markdown that agents write. It gives parts, never HTML: what an agent says can't become markup.
export type Inline = { kind: "text" | "code" | "italic"; text: string } | { kind: "bold"; text: string; parts: Inline[] } | { kind: "link"; text: string; to: string };
export type Block =
  | { kind: "text"; parts: Inline[] }
  | { kind: "heading"; parts: Inline[] }
  | { kind: "list"; ordered: boolean; items: { depth: number; mark: string; parts: Inline[] }[] }
  | { kind: "code"; lang: string; text: string }
  | { kind: "table"; rows: Inline[][][] };

export function inline(s: string): Inline[] {
  const out: Inline[] = [];
  const re = /`([^`]+)`|\*\*(.+?)\*\*|(?<![\w*])\*([^*\s][^*]*?)\*(?![\w*])|\[([^\]]+)\]\(([^)\s]+)\)/g;
  let at = 0;
  for (const m of s.matchAll(re)) {
    if (m.index > at) out.push({ kind: "text", text: s.slice(at, m.index) });
    if (m[1] !== undefined) out.push({ kind: "code", text: m[1] });
    else if (m[2] !== undefined) out.push({ kind: "bold", text: m[2], parts: inline(m[2]) });
    else if (m[3] !== undefined) out.push({ kind: "italic", text: m[3] });
    else out.push({ kind: "link", text: m[4], to: m[5] });
    at = m.index + m[0].length;
  }
  if (at < s.length) out.push({ kind: "text", text: s.slice(at) });
  return out;
}

const item = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;
const cellSep = /^\s*:?-+:?\s*$/;

/** Linear-time check for a Markdown table separator row like "| --- | :---: |". */
function isTableSep(line: string): boolean {
  if (!line.includes("|") || !line.includes("-")) return false;
  const parts = line.trim().replace(/^\||\|$/g, "").split("|");
  return parts.length > 0 && parts.every((c) => cellSep.test(c));
}

/** Reads a text that grows: what was read and can't change any more is kept, with the same objects, so nothing is drawn again. */
export function growing() {
  let done = ""; // up to an empty line outside of code, with something after it that begins a new part
  let kept: Block[] = [];
  return (s: string): Block[] => {
    if (!s.startsWith(done)) [done, kept] = ["", []];
    const rest = s.slice(done.length);
    let [at, cut, fence] = [0, 0, ""];
    for (;;) {
      const end = rest.indexOf("\n", at);
      if (end < 0) break;
      const line = rest.slice(at, end);
      const f = line.match(/^\s*(`{3,}|~{3,})/)?.[1];
      if (fence) { if (line.trimStart().startsWith(fence)) { fence = ""; cut = end + 1; } }
      else if (f) fence = f;
      else if (!line.trim() && /^[^\s\-*+\d]/.test(rest.slice(end + 1, end + 2))) cut = end + 1; // a list goes on over empty lines
      at = end + 1;
    }
    if (cut) {
      kept = [...kept, ...markdown(rest.slice(0, cut))];
      done = s.slice(0, done.length + cut);
    }
    return [...kept, ...markdown(s.slice(done.length))];
  };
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
    const fence = line.match(/^\s*(`{3,}|~{3,})\s*([\w-]*)/);
    const li = line.match(item);
    const cells = (l: string) => l.trim().replace(/^\||\|$/g, "").split("|").map((c) => inline(c.trim()));
    if (fence) {
      flush();
      const code: string[] = [];
      while (++i < lines.length && !lines[i].trimStart().startsWith(fence[1])) code.push(lines[i]);
      out.push({ kind: "code", lang: fence[2], text: code.join("\n") });
    } else if (/^#{1,6}\s/.test(line)) {
      flush();
      out.push({ kind: "heading", parts: inline(line.replace(/^#+\s+/, "")) });
    } else if (line.includes("|") && isTableSep(lines[i + 1] ?? "")) {
      flush();
      const rows = [cells(line)];
      for (i++; i + 1 < lines.length && lines[i + 1].includes("|"); i++) rows.push(cells(lines[i + 1]));
      out.push({ kind: "table", rows });
    } else if (li) {
      flush();
      const last = out.at(-1);
      const it = { depth: Math.min(4, Math.floor(li[1].length / 2)), mark: /\d/.test(li[2]) ? li[2] : "•", parts: inline(li[3]) };
      if (last?.kind === "list") last.items.push(it);
      else out.push({ kind: "list", ordered: /\d/.test(li[2]), items: [it] });
    } else if (!line.trim()) flush();
    else text.push(line);
  }
  flush();
  return out;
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
