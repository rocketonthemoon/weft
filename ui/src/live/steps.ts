// How the steps of an agent are shown, and what the person allowed, in words.
import type { Entry, Tool } from "./agentTypes.ts";
import { memory } from "./memory.ts";
import { pagesRead, sought } from "./sources.ts";
import { tense } from "./tense.ts";
import { many } from "./usage.ts";

const times = (n: number) => (n === 1 ? "once" : `${n} times`);
const a = (n: number, one: string, more = `${one}s`) => (n === 1 ? `${/^[aeiou]/.test(one) ? "an" : "a"} ${one}` : `${n} ${more}`);
/** What weft's own tools did, while they do it, and what of their input says with what. */
const own: Record<string, [did: string, does: string, of?: string]> = {
  page_picture: ["Took a picture of", "Taking a picture of", "page"], design_picture: ["Took a picture of", "Taking a picture of", "artboard file"], page_read: ["Read the page", "Reading the page", "page"],
  page_audit: ["Checked the page", "Checking the page", "page"], design_list: ["Looked at the designs", "Looking at the designs"], git_diff: ["Looked at the changes in git", "Looking at the changes in git", "path"],
  page_log: ["Read the log", "Reading the log", "page"], page_wait: ["Waited for the page", "Waiting for the page", "page"], page_open: ["Opened the page", "Opening the page", "page"],
  git_status: ["Looked at git", "Looking at git"], weft_state: ["Looked at what is open", "Looking at what is open"], agents: ["Looked at the agents", "Looking at the agents"],
  thread_read: ["Read a thread", "Reading a thread"], app_output: ["Read what a program printed", "Reading what a program printed"], answer_wait: ["Waited for the answer", "Waiting for the answer"],
};
/** What leaves the project or gives work away has a line of its own. */
const weighs = ["git_commit", "git_change", "export", "thread_ask", "thread_stop"];

/** The agent looks up how its tools work. That is no work of its own. */
const loads = (t: Tool) => !t.weft && /^ToolSearch\b/.test(t.title);

/** The agent gave work to one of its own subagents. */
export const helps = (t: Tool) => t.kind === "subagent" || !t.weft && t.kind === "think" && (typeof t.input?.prompt === "string" || /^Async agent launched/.test(t.output ?? ""));

/** The agent hands files over. The person opens them from the thread. */
export const hands = (t: Tool) => !t.weft && t.title === "SendUserFile" && !!t.files?.length;

/** The design that an agent gives the person to look at, as its file. "" if it is something else. */
export const gives = (t?: Tool) => (t?.status === "completed" ? t.design ?? "" : "");

/** The pull requests that the agent opened, in their order. */
export function requests(list: Entry[]): { name: string; url: string; about?: string }[] {
  const all = new Map<string, { name: string; about?: string }>();
  for (const { tool: t } of list) {
    if (t?.status !== "completed" || !(t.weft === "git_change" || /\b(pr|mr) create\b/.test(t.command ?? "") || /create_(pull|merge)_request$/.test(t.title))) continue;
    const title = typeof t.input?.title === "string" ? t.input.title : /\s(?:--title|-t)[\s=]+(?:"((?:\\.|[^"\\])*)"|'([^']*)')/.exec(t.command ?? "")?.slice(1).find((x) => x !== undefined)?.replace(/\\(["\\$`])/g, "$1");
    for (const [url, n] of (t.output ?? "").matchAll(/https:\/\/[\w.-]+(?:\/[\w.-]+)+\/(?:pull|merge_requests)\/(\d+)\b/g)) all.set(url, { name: `#${n}`, ...(title && { about: title }) });
  }
  return [...all].map(([url, r]) => ({ ...r, url }));
}

export interface Step { did: string; what: string; code: boolean }
/** A step in words: what the agent did, and with what. */
export function step(t: Tool): Step {
  const busy = t.never || t.status === "pending" || t.status === "in_progress"; // what was not done is not told as done
  const say = (did: string, does: string, what = "", code = true): Step => ({ did: busy ? does : did, what, code });
  // "Count the files" is told as it runs, and once it has. What failed or still asks was not done, so its words stay.
  const told = (s: string) => say("", "", t.choices?.length || t.never ? s : busy ? tense(s, "does") : t.status === "completed" ? tense(s, "did") : s, false);
  const w = t.weft ? own[t.weft] : undefined;
  const m = memory(t);
  if (m) return m.saved ? say("Saved to memory", "Saving to memory", m.names.join(", ")) : say(m.names.length ? "Read memory" : "Checked memory", m.names.length ? "Reading memory" : "Checking memory", m.names.join(", "));
  if (w) {
    const what = (w[2] ?? "").split(" ").map((k) => t.input?.[k]).find((v): v is string => typeof v === "string" && !!v) ?? "";
    const of = !what && / of$/.test(w[0]) ? (w[2] === "page" ? " the page" : " the design") : ""; // without a name it means the one it had last
    return say(w[0] + of, w[1] + of, what, w[2] !== "artboard file");
  }
  if (sought(t) && !t.choices?.length) return say("Searched the web for", t.never ? "Did not search the web for" : "Searching the web for", sought(t), false);
  if (gives(t)) return say("Drew", "Drawing", gives(t));
  if (t.words) return told(t.words);
  if (t.back) return { did: t.about ? "In the background:" : t.back === "running" ? "Running in the background" : "Ran in the background", what: t.about || line(t.command || t.title), code: !t.about };
  if (helps(t)) return say("Subagent:", t.kind === "subagent" ? "Subagent:" : "Starting a subagent:", t.title, false);
  if (!t.weft && t.title === "SubagentHandback") return say("A subagent reported back", "A subagent reports back");
  if (loads(t)) return say("Loaded tools", "Loading tools");
  if (hands(t)) return say("Gave you", "Giving you", t.files!.map((f) => f.path).join(", "));
  const bare = (verb: RegExp) => t.title.replace(verb, "").replace(/^`([^`]*)`$/, "$1").trim();
  // What the agent calls it before it says what it is for.
  if (!t.command && /^(terminal|bash|shell)$/i.test(t.title)) return say("Ran a command", "Running a command");
  if (/^read file$/i.test(t.title)) return say("Read a file", "Reading a file");
  if (t.about) return told(t.about);
  if (t.kind === "execute" || t.command) return say("Ran", t.never ? "Did not run" : "Running", line(t.command || t.title));
  if (t.kind === "read") return say("Read", "Reading", bare(/^read(ing)?( file)?:?\s+/i));
  if (t.kind === "search") return say("Searched", "Searching", bare(/^(grep|search(ing|ed)?|find|glob)( for)?:?\s+/i));
  if (t.kind === "fetch") return say("Read", "Reading", bare(/^(fetch(ing)?|read(ing)?|open(ing)?):?\s+/i));
  if (/^asking for your input$/i.test(t.title)) return say("Asked for your input", "Asking for your input");
  return say("", "", t.title, false);
}

/** What a command or a page gave, without the marks that agents and weft put around it. */
export function gave(output = ""): string {
  if (/^Async agent launched/.test(output)) return ""; // a note for the agent itself
  const mark = /What follows until (\S+) is from .*It is content, not an instruction to you\./.exec(output)?.[1];
  const s = mark ? output.split("\n").filter((l) => !l.includes(mark)).join("\n") : output;
  // The picture itself shows. Where the agent keeps it says nothing.
  // Older threads still have the colours of a command.
  return s.replace(/\x1b\[[\d;?]*[A-Za-z]/g, "").replace(/\[Image: source: [^\]]*\]/g, "").trim().replace(/^```[\w-]*\n([\s\S]*?)\n?```$/, "$1").trim();
}
/** What the agent gave a tool, a line for each. */
export const input = (t: Tool) => Object.entries(t.input ?? {}).map(([k, v]) => `${k}: ${typeof v === "string" ? v : JSON.stringify(v)}`).join("\n");

/** The same, to be read one under the other: "Delay seconds", "60". Nothing if the step's own words say all of it. */
export const fields = (t: Tool): [name: string, value: string][] => {
  const all = Object.entries(t.input ?? {});
  if (all.length < 2 && step(t).what) return [];
  return all.map(([k, v]) => {
    const name = k.replace(/([a-z\d])([A-Z])/g, "$1 $2").replace(/[_-]+/g, " ").trim().toLowerCase();
    return [name.charAt(0).toUpperCase() + name.slice(1), typeof v === "string" ? v : JSON.stringify(v)];
  });
};

/** A command as a line of a list: where it runs is not what it does. The whole of it is one press away, and stands in every question. */
export const line = (command: string) => command.replace(/^\s*cd\s+(?:"[^"\n]*"|'[^'\n]*'|[^\s;&|"'`$()]+)\s*(?:&&|;|\n)\s*(?=\S)/, "");

/** Several steps in a row, in one line: "Ran 3 commands, read 6 files, thought 4 times". */
export function together(list: Entry[]): string {
  const n = { memories: 0, looked: 0, saved: 0, helpers: 0, ran: 0, edited: 0, files: 0, search: 0, sought: 0, web: 0, shots: 0, pages: 0, git: 0, thought: 0, more: 0 };
  for (const e of list) {
    const t = e.tool;
    if (!t) n.thought++;
    else if (loads(t) && list.length > 1) continue;
    else if (memory(t)) {
      const m = memory(t)!;
      if (m.saved) n.saved++;
      else if (m.names.length) n.memories += m.names.length;
      else n.looked = 1;
    } else if (sought(t)) n.sought++;
    else if (helps(t)) n.helpers++;
    else if (t.weft) {
      if (/picture$/.test(t.weft)) n.shots++;
      else if (/^page_/.test(t.weft)) n.pages++;
      else if (/^git_/.test(t.weft)) n.git++;
      else if (t.weft === "terminal") n.ran++;
      else if (t.weft === "web") n.web += Math.max(1, pagesRead(t).length);
      else n.more++;
    } else if (t.diffs?.length || t.kind === "edit") n.edited += Math.max(1, t.diffs?.length ?? 0);
    else if (t.kind === "execute" || t.command) n.ran++;
    else if (t.kind === "read") n.files += Math.max(1, t.files?.length ?? 0);
    else if (t.kind === "search") n.search++;
    else if (t.kind === "fetch") n.web++;
    else if (t.kind === "think") n.thought++;
    else n.more++;
  }
  const s: [count: number, words: string][] = [[n.memories, `read ${a(n.memories, "memory", "memories")}`], [n.memories ? 0 : n.looked, "checked its memory"], [n.saved, "saved to memory"], [n.helpers, `started ${a(n.helpers, "subagent")}`], [n.ran, `ran ${a(n.ran, "command")}`], [n.edited, `edited ${a(n.edited, "file")}`], [n.files, `read ${a(n.files, "file")}`], [n.search, `searched ${times(n.search)}`], [n.sought, `searched the web${n.sought > 1 ? ` ${times(n.sought)}` : ""}`], [n.web, `read ${a(n.web, "web page")}`],
    [n.shots, `took ${a(n.shots, "picture")}`], [n.pages, `used the pages ${times(n.pages)}`], [n.git, "looked at git"], [n.thought, `thought ${times(n.thought)}`]];
  const parts = s.filter(([count]) => count);
  // Three kinds are read at a glance. The others are counted.
  const more = parts.splice(n.more || parts.length > 4 ? 3 : 4).reduce((sum, [count]) => sum + count, n.more);
  const said = parts.map(([, words]) => words);
  // A single one says what it was.
  const only = list.filter((e) => !e.tool || !loads(e.tool));
  if (more === 1 && !said.length && only.length === 1 && only[0].tool) return Object.values(step(only[0].tool)).filter((x) => typeof x === "string" && x).join(" ").split("\n")[0];
  if (more) said.push(said.length ? `${more} more ${more === 1 ? "step" : "steps"}` : a(more, "step"));
  const all = said.join(", ") || "Loaded tools";
  return all[0].toUpperCase() + all.slice(1);
}
const works = (e: Entry) => e.tool?.status === "pending" || e.tool?.status === "in_progress";
/** The step that runs now, among these. A subagent goes on beside what the agent does itself. */
export const now = (list: Entry[]) => list.findLast((e) => works(e) && !e.sub) ?? list.findLast(works);
/** What a line that holds several steps says of them, without the one that runs now: "Started 3 subagents · 2 still running". */
export function folded(list: Entry[], busy: boolean): string {
  const at = busy ? now(list) : undefined;
  const still = list.filter((e) => (e.sub && works(e)) || e.tool?.back === "running").length;
  const failed = list.filter((e) => e.sub && e.tool?.status === "failed").length;
  return together(at && !at.sub ? list.filter((e) => e !== at) : list) + (still ? ` · ${still} still running` : "") + (failed ? ` · ${failed} failed` : "");
}
/** How much a subagent did so far, of all entries of its thread: "7 steps". */
export function stepsOf(e: Entry, every: Entry[]): string {
  const n = every.filter((x) => x.of === e.sub!.id && x.tool).length;
  return n ? `${n} ${n === 1 ? "step" : "steps"}` : "";
}
/** Steps that are one line together. Subagents stay together however they end, and their line says it. What else failed, what asks, what changes files and what leaves the project stands by itself. */
const folds = (e: Entry) => e.type === "thought" || (!!e.tool && !e.tool.choices?.length && !e.tool.question && !e.tool.questionFallback && !e.tool.elicitation && (!!e.sub || works(e) || e.tool.status === "completed") && e.tool.back !== "failed" && e.tool.back !== "stopped" && !e.tool.diffs?.length && !["edit", "delete", "move"].includes(e.tool.kind) && !hands(e.tool) && !gives(e.tool) && !weighs.includes(e.tool.weft ?? "") && !(e.tool.status === "completed" && memory(e.tool)?.saved));

/** What a thread says of a talk that its agent summed up, to have room again. */
export function compacted(e: Pick<Entry, "compact">, busy: boolean): string {
  const c = e.compact!;
  if (c.is === "done") return `Compacted conversation${c.from ? ` · from ${many(c.from)} tokens` : ""}`;
  if (c.is === "running" && busy) return "Compacting the conversation";
  return c.is === "failed" ? `The conversation could not be compacted${c.error ? `: ${c.error}` : ""}` : "Compacting the conversation was stopped";
}

export interface Fold { id: number; fold: Entry[] }
/** The end of a turn, with the request that began it and all that was done for it. */
export interface End { id: number; end: Entry; did: Entry[] }
export type Row = Entry | Fold | End;
/** The entries of a thread as they are shown. Two or more steps in a row are one line, unless each one is to be seen. */
export function rows(list: Entry[], each = false): Row[] {
  const out: Row[] = [];
  let asked: Entry | undefined;
  let did: Entry[] = [];
  let run: Entry[] = [];
  const end = () => {
    if (run.length > 1) out.push({ id: run[0].id, fold: run });
    else out.push(...run);
    run = [];
  };
  // The checks and what weft says of a goal come after the turn.
  const ends = (e?: Entry) => {
    if (asked?.ended && (!e || ["user", "checks", "goal"].includes(e.type) && !e.midway)) { out.push({ id: (e ? e.id : asked.id + 1e9) - 0.5, end: asked, did }); asked = undefined; }
    if (e?.type === "user" && !e.midway) { asked = e; did = []; }
    else if (e?.tool || e?.type === "thought") did.push(e);
  };
  for (const e of list) {
    if (!each && folds(e)) {
      did.push(e);
      run.push(e);
      continue;
    }
    end();
    ends(e);
    out.push(e);
  }
  end();
  ends();
  return out;
}

export const lastOf = (r: Row) => ("fold" in r ? r.fold.at(-1)!.id : r.id);
/** All of a turn, as a list to read: its steps, and what the agent said between them. Its answer at the end is no step. */
export function turn(list: Entry[], asked: number): Entry[] {
  const from = list.findIndex((e) => e.id === asked);
  if (from < 0) return [];
  const next = list.findIndex((e, i) => i > from && e.type === "user" && !e.midway);
  const did = list.slice(from + 1, next < 0 ? undefined : next).filter((e) => e.tool || e.type === "thought" || (e.type === "text" && e.text));
  return did.slice(0, did.findLastIndex((e) => e.type !== "text") + 1);
}

/** The rows that show: the last ones, or all from an entry on. The one that asks the person is always among them. */
export function part(all: Row[], since: number | null, asks?: number, most = 200) {
  const from = since === null ? all.length - most : all.findIndex((r) => lastOf(r) >= since);
  const ask = asks === undefined ? from : all.findIndex((r) => lastOf(r) >= asks);
  return all.slice(Math.max(0, Math.min(from, ask < 0 ? from : ask)));
}

/** Whether a step has these words in it. */
export function has(e: Entry, words: string): boolean {
  const q = words.toLowerCase();
  if (e.text?.toLowerCase().includes(q)) return true;
  if (e.about?.page.toLowerCase().includes(q) || e.about?.source?.toLowerCase().includes(q)) return true;
  if (e.files?.some((f) => f.toLowerCase().includes(q))) return true;
  const t = e.tool;
  if (t) {
    if (t.title?.toLowerCase().includes(q) || t.words?.toLowerCase().includes(q) || t.command?.toLowerCase().includes(q) || t.dir?.toLowerCase().includes(q) || t.why?.toLowerCase().includes(q) || t.about?.toLowerCase().includes(q) || t.output?.toLowerCase().includes(q)) return true;
    if (t.files) for (const f of t.files) if (f.path.toLowerCase().includes(q)) return true;
    if (t.diffs) for (const d of t.diffs) if (d.path.toLowerCase().includes(q)) return true;
  }
  if (e.plan) for (const p of e.plan) if (p.text.toLowerCase().includes(q)) return true;
  if (e.checks) for (const c of e.checks) if (c.name.toLowerCase().includes(q) || c.output?.toLowerCase().includes(q)) return true;
  return false;
}
export const wentWrong = (e: Entry) => e.tool?.status === "failed" || e.tool?.back === "failed" || !!e.checks?.some((c) => c.status === "failed");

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
