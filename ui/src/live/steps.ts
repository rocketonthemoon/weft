// How the steps of an agent are shown, and what the person allowed, in words.
import type { Entry, Tool } from "./agentTypes.ts";

/** Looking around, which changes nothing and asks nothing. */
export const isQuiet = (t: Tool) => ["read", "search", "fetch", "think"].includes(t.kind) && !t.choices;

const times = (n: number) => (n === 1 ? "once" : `${n} times`);
/** Several quiet steps in a row, in one line: "Read 6 files, thought 4 times". */
export function together(list: Entry[]): string {
  const n = { files: 0, search: 0, web: 0, thought: 0 };
  for (const e of list) {
    if (e.tool?.kind === "read") n.files += Math.max(1, e.tool.files?.length ?? 0);
    else if (e.tool?.kind === "search") n.search++;
    else if (e.tool?.kind === "fetch") n.web++;
    else n.thought++;
  }
  const s = [n.files && `read ${n.files} ${n.files === 1 ? "file" : "files"}`, n.search && `searched ${times(n.search)}`, n.web && `read ${n.web} ${n.web === 1 ? "web page" : "web pages"}`, n.thought && `thought ${times(n.thought)}`].filter(Boolean).join(", ");
  return s[0].toUpperCase() + s.slice(1);
}

export interface Fold { id: number; fold: Entry[] }
/** The entries of a thread as they are shown. Two or more quiet ones in a row are one line, once the turn is over. */
export function rows(list: Entry[], busy: boolean): (Entry | Fold)[] {
  const over = busy ? list.findLastIndex((e) => e.type === "user") : list.length;
  const out: (Entry | Fold)[] = [];
  let run: Entry[] = [];
  const end = () => {
    if (run.length > 1) out.push({ id: run[0].id, fold: run });
    else out.push(...run);
    run = [];
  };
  list.forEach((e, i) => {
    if (i < over && (e.type === "thought" || (e.tool && isQuiet(e.tool) && e.tool.status !== "failed"))) return void run.push(e);
    end();
    out.push(e);
  });
  end();
  return out;
}

export const lastOf = (r: Entry | Fold) => ("fold" in r ? r.fold.at(-1)!.id : r.id);
/** The rows that show: the last ones, or all from an entry on. The one that asks the person is always among them. */
export function part(all: (Entry | Fold)[], since: number | null, asks?: number, most = 200) {
  const from = since === null ? all.length - most : all.findIndex((r) => lastOf(r) >= since);
  const ask = asks === undefined ? from : all.findIndex((r) => lastOf(r) >= asks);
  return all.slice(Math.max(0, Math.min(from, ask < 0 ? from : ask)));
}

/** What a rule that the person allowed covers, in words. */
export function ruleWords(rule: string): string {
  const r = JSON.parse(rule) as { kind: string; command?: string; dir?: string; files?: string[] };
  if (r.files) return `Changes to ${r.files.join(", ")}`;
  if (r.kind.startsWith("weft:")) {
    const [tool, what] = [r.kind.slice(5), r.command ?? ""];
    if (tool === "git_change" && what.startsWith("push ")) return `Push to ${what.slice(5)}`;
    if (tool === "terminal") return `Run in a terminal: ${what}`;
    if (tool === "web") return `Read pages of ${what}`;
    return `${tool.replaceAll("_", " ")}${what ? `: ${what}` : ""}`;
  }
  let c = r.command ?? "";
  if (c.startsWith("[")) {
    try {
      c = (JSON.parse(c) as string[]).join(" ");
    } catch {
      // a command that starts with a bracket
    }
  }
  return r.dir ? `${c} (in ${r.dir})` : c;
}
