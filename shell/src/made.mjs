import { SourceMap } from "node:module";
import { isOwnSourceFile } from "./framework-hints.mjs";

/**
 * Runs in the app's page, like trace: reads the maps from the scripts that the page got to its code. The server may
 * give another script under the same address by now, so one of another size does not count. It has to work alone.
 */
export async function maps(scripts) {
  const read = async ({ url, size }) => {
    try {
      const r = await fetch(url);
      const b = await r.arrayBuffer();
      if (!r.ok || size !== null && b.byteLength !== size) return null;
      const says = new TextDecoder().decode(b).slice(size > 3e7 ? -1000 : 0).match(/\/\/[#@] ?sourceMappingURL=(\S+)\s*$/)?.[1];
      if (!says) return null;
      const m = await fetch(says.startsWith("data:") ? says : new URL(says, url.startsWith("blob:") ? location.href : url));
      const text = m.ok ? await m.text() : "";
      return text.length < 3e7 ? text : null;
    } catch {
      return null;
    }
  };
  return Promise.all(scripts.map(read));
}

const kept = new Map(); // the maps of the last scripts: after a change a server often has no more than the newest
let keptBytes = 0;
const most = 60;
const mostBytes = 64 << 20;
const mostText = 60 << 20; // of one look; reading a map holds up weft

/** Turns the places in scripts that a page told into places in the project's files. Nothing in nodes is trusted. */
export async function unravel(nodes, scripts, ask) {
  const known = new Map();
  for (const s of scripts.slice(0, 40)) if (typeof s?.url === "string" && (s.size === null || Number.isInteger(s.size))) known.set(s.url, s);
  const key = (s) => `${s.size} ${s.url}`;
  const missing = [...known.values()].filter((s) => !kept.has(key(s)));
  if (missing.length) {
    const texts = await ask(missing);
    let left = mostText;
    missing.forEach((s, i) => {
      if (typeof texts?.[i] !== "string" || (left -= texts[i].length) < 0) return;
      try {
        const text = JSON.parse(texts[i]);
        // Some tools split a map into one for each file.
        const parts = Array.isArray(text.sections) ? text.sections.map((x) => x.map) : [text];
        const code = new Map(parts.flatMap((p) => (p?.sources ?? []).map((f, n) => [(p.sourceRoot ?? "") + f, p.sourcesContent?.[n]])));
        const k = key(s);
        const bytes = texts[i].length;
        const old = kept.get(k);
        if (old) { keptBytes -= old.bytes; kept.delete(k); }
        kept.set(k, { map: new SourceMap(text), code, bytes });
        keptBytes += bytes;
      } catch {
        // no map: weft looks for the code by itself
      }
    });
  }
  const codes = [];
  for (const node of nodes) {
    const made = [];
    for (const m of Array.isArray(node.made) ? node.made.slice(0, 8) : []) {
      if (typeof m?.file === "string") {
        if (!isOwnSourceFile(m.file) || !Number.isInteger(m.line) || m.line < 1) continue;
        const col = Number.isInteger(m.col) && m.col >= 0 ? m.col : 0;
        made.push({ file: m.file, line: m.line, col, sure: !!m.sure, code: -1 });
        continue;
      }
      const from = known.get(m?.url) && kept.get(key(known.get(m.url)));
      const at = from?.map.findEntry((m.line | 0) - 1, (m.col | 0) - 1);
      const code = at?.originalSource ? from.code.get(at.originalSource) : undefined;
      if (typeof code !== "string" || code.length > 1 << 20 || !isOwnSourceFile(at.originalSource)) continue;
      let n = codes.indexOf(code);
      if (n < 0) n = codes.push(code) - 1;
      made.push({ file: decode(at.originalSource.replace(/[?#].*$/, "")), line: at.originalLine + 1, col: at.originalColumn + 1, sure: !!m.sure, code: n });
    }
    node.made = made;
  }
  // The newest are at the end.
  for (const s of known.values()) {
    const k = key(s);
    const had = kept.get(k);
    if (had) { kept.delete(k); kept.set(k, had); }
  }
  while (kept.size > most || keptBytes > mostBytes) {
    const oldest = kept.keys().next().value;
    if (oldest === undefined) break;
    keptBytes -= kept.get(oldest).bytes;
    kept.delete(oldest);
  }
  return codes;
}

function decode(s) {
  try { return decodeURI(s); } catch { return s; }
}
