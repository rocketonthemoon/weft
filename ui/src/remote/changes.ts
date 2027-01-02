// The changes of a thread as the phone shows them: which lines, with their numbers, and how many lie between them.
import type { RemoteDiffFile } from "./api.ts";

export interface Line { op: "+" | "-" | " "; n: string; text: string }
export interface Part { /** Lines before it that did not change. */ gap: number; lines: Line[] }

/** Reads what weft sends: `@@ -old +new @@` before each part, then lines that begin with what became of them. */
export function parts(patch: string): Part[] {
  const out: Part[] = [];
  let [a, b, end, counts] = [0, 0, 1, true];
  for (const raw of patch.replace(/\n$/, "").split("\n")) {
    const head = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(raw);
    if (head) {
      [a, b] = [Number(head[1]), Number(head[2])];
      // Two that touch are one, and the lines that both have are there once.
      if (!out.length || !counts || b > end) {
        out.push({ gap: counts ? Math.max(0, b - end) : 0, lines: [] });
        counts = true;
        end = b;
      }
      continue;
    }
    if (!out.length || raw === "… (truncated)") continue;
    const op = raw[0] === "+" || raw[0] === "-" ? raw[0] : " ";
    if (op === " " && counts && b < end) { a++; b++; continue; }
    // What weft hid may have been many lines: from there on it is not known which number a line has.
    if (raw.includes("[REDACTED PRIVATE KEY]")) counts = false;
    out.at(-1)!.lines.push({ op, n: counts ? String(op === "-" ? a : b) : "", text: raw.slice(1) });
    if (op !== "+") a++;
    if (op !== "-") end = Math.max(end, ++b);
  }
  return out;
}

const langs: Record<string, string> = { md: "", markdown: "", txt: "", log: "", csv: "", svg: "html", lock: "" };
/** In which language a file is, for its colours. Nothing for plain text. */
export function langOf(path: string): string {
  const name = path.split(/[\\/]/).at(-1)!;
  const ext = /\.([a-z\d]+)$/i.exec(name)?.[1].toLowerCase() ?? "";
  return langs[ext] ?? ext;
}

export function nameOf(path: string): { name: string; folder: string } {
  const p = path.replace(/\\/g, "/");
  const i = p.lastIndexOf("/");
  return { name: p.slice(i + 1), folder: i > 0 ? p.slice(0, i) : "" };
}

/** The file that is meant, also where only the end of its path is known. */
export function find(list: RemoteDiffFile[], path: string): RemoteDiffFile | undefined {
  if (!path) return undefined;
  const want = path.replace(/\\/g, "/");
  const of = (f: RemoteDiffFile) => f.path.replace(/\\/g, "/");
  return list.find((f) => of(f) === want) ?? list.find((f) => of(f).endsWith("/" + want) || want.endsWith("/" + of(f)));
}
