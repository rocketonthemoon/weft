// What goes on behind the talk: subagents, commands in the background, and other agents that this one gave work to.
import type { Entry, Thread } from "./agentTypes.ts";

export type How = "working" | "asks" | "done" | "failed" | "stopped";
export interface Work { key: string; group: "subagent" | "command"; name: string; about: string; is: How; began?: number; ended?: number; entry?: Entry; thread?: Thread; stops: boolean }

/** Whether an entry is one of these, and not a step of the talk. */
export const isBehind = (e: Entry) => !!e.sub || !!e.tool?.back;

export function how(e: Entry): How {
  const t = e.tool!;
  if (t.back) return t.back === "running" ? "working" : t.back;
  return t.status === "pending" || t.status === "in_progress" ? "working" : t.status === "completed" ? "done" : t.status === "failed" ? "failed" : "stopped";
}

const helps = (s: Thread["status"]): How => (s === "asking" || s === "signin" ? "asks" : ["working", "starting", "checking"].includes(s) ? "working" : s === "broken" ? "failed" : "done");

/** every: all entries of a thread, with those of its subagents. What ended stays until the person's next message. */
export function behind(every: Entry[], helpers: Thread[], nameOf: (x: Thread) => string): Work[] {
  const out: Work[] = helpers.map((x) => ({ key: x.id, group: "subagent", name: x.title || nameOf(x), about: [nameOf(x), x.scope, x.lastMessage ?? x.focus].map((s) => s?.trim()).filter(Boolean).join("\n"), is: helps(x.status), thread: x, stops: helps(x.status) === "working" || x.status === "asking" }));
  const since = every.findLast((e) => e.type === "user" && !e.auto)?.id ?? 0;
  const asks = new Set(every.filter((e) => e.of && e.tool?.choices?.length).map((e) => e.of));
  for (const e of every) {
    if (!isBehind(e)) continue;
    const is = e.sub && asks.has(e.sub.id) ? "asks" : how(e);
    if (e.id < since && is !== "working" && is !== "asks") continue;
    out.push({ key: `entry ${e.id}`, group: e.sub ? "subagent" : "command", name: e.sub ? e.tool!.title : (e.tool!.command || e.tool!.title).split("\n")[0], about: e.sub ? "" : e.tool!.command || e.tool!.title, is, began: e.began, ended: e.ended, entry: e, stops: !!e.sub?.canStop && is !== "done" && !e.ended });
  }
  return out;
}

export const runs = (w: Work) => w.is === "working" || w.is === "asks";
/** "2 running, 1 asks you" */
export function summary(list: Work[]): string {
  const n = list.filter(runs).length;
  return n ? `${n} running` : `${list.length} done`;
}
