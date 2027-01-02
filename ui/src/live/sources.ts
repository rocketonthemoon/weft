// The pages of the web that an answer stands on: what the agent's searches found, and what it read.
import type { Entry, Tool } from "./agentTypes.ts";

export interface Source { title: string; site: string; url: string }

/** What the agent searched the web for. "" if it did something else. */
export function sought(t: Tool): string {
  const q = t.weft === "web" ? t.input?.search : !t.weft && t.kind === "fetch" && !t.input?.url ? t.input?.query : "";
  return typeof q === "string" ? q.trim() : "";
}
/** The pages that it read by their address. */
export function pagesRead(t: Tool): string[] {
  const p = t.weft === "web" ? t.input?.pages : !t.weft && t.kind === "fetch" ? t.input?.url : undefined;
  return (Array.isArray(p) ? p : [p]).filter((x): x is string => typeof x === "string" && !!x);
}

// Each agent lists what it found in its own way.
const lists = [/^Title: (?<title>.+)\nURL: (?<url>https?:\/\/\S+)$/gm, /^(?:[-*] )?(?<title>\S.*?) \((?<url>https?:\/\/[^\s()]+(?:\([^\s()]*\)[^\s()]*)*)\)$/gm, /^(?:[-*] |\d+\. )?\[(?<title>[^\]\n]+)\]\((?<url>https?:\/\/[^\s)]+)\)/gm, /"title":\s*"(?<title>(?:\\.|[^"\\\n])*)",\s*"url":\s*"(?<url>https?:\/\/[^"\s]+)"/g];
const known = new WeakMap<Tool, Source[]>();

function of(t: Tool): Source[] {
  const had = known.get(t);
  if (had) return had;
  const all: [title: string, url: string][] = pagesRead(t).map((url) => ["", url]);
  if (sought(t)) for (const list of lists) for (const m of (t.output ?? "").matchAll(list)) all.push([m.groups!.title.replace(/\\(["\\/])/g, "$1").trim(), m.groups!.url]);
  const out = all.flatMap(([title, address]) => {
    const u = URL.parse(address);
    if (!u || !/^https?:$/.test(u.protocol) || u.username || u.password) return [];
    if (title.includes("://") || sought(t) && /\.(md|txt)$/.test(u.pathname)) return []; // a copy for machines, or an index of them
    const site = u.hostname.replace(/^www\./, "");
    return [{ title: title || (site + u.pathname).replace(/\/$/, ""), site, url: u.href }];
  });
  known.set(t, out);
  return out;
}

/** The sources of these steps, each page once. What was read comes with the name that the search gave it. */
export function sources(list: Pick<Entry, "tool">[]): Source[] {
  const all = new Map<string, Source>();
  for (const { tool: t } of list) {
    if (t?.status !== "completed") continue;
    for (const s of of(t)) {
      const u = new URL(s.url);
      // The same page in another language or for another visitor is no other source. One that has its name in the query is.
      const key = `${s.site}${u.pathname.replace(/\/$/, "")}${/^\/(watch|item|search|index\.\w+)?$/.test(u.pathname) ? u.search : ""}`;
      // Two lines that read the same are of no use to the person either.
      if (!all.has(key) && ![...all.values()].some((x) => x.title === s.title && x.site === s.site)) all.set(key, s);
    }
  }
  return [...all.values()];
}
