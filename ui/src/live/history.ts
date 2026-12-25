// What weft and agents did to files, as the core tells it.
import type { Hunk } from "./agents.svelte.ts";

export interface Version { op: number; sum: string; what: string; who: string; made: number; files: number }
export interface Change { plus: number; minus: number; binary?: boolean; hunks: Hunk[] }
/** Something that a crash cut off with only a part of its files written. */
export interface Cut { id: number; what: string; who: string; made: number; done: string[]; open: string[]; other: string[] }

/** The question about such a change. */
export function cutOff(c: Cut) {
  const all = c.done.length + c.open.length + c.other.length;
  const is = (n: number) => `${n} ${n === 1 ? "is" : "are"}`;
  return {
    strong: `weft was stopped in the middle of a change: ${words({ ...c, files: all }).toLowerCase()}.`,
    text: `${is(c.done.length)} changed, ${is(c.open.length)} not.${c.other.length ? ` Something else is in ${c.other.join(", ")}.` : ""} Nothing is lost: every version is in the history.`,
  };
}

const did: Record<string, string> = {
  save: "Saved", design: "Changed in Design", replace: "Replaced in Search", discard: "Changes discarded", picture: "New picture", rename: "Renamed", delete: "Deleted",
  undo: "Taken back", back: "Earlier version", found: "Before that", draft: "Closed, not saved",
};

export function words(v: { what: string; who: string; files: number }) {
  if (v.what === "before") return `Before ${v.who}`;
  const s = v.what === "agent" ? `${v.who} changed it` : (did[v.what] ?? "Changed");
  return v.files > 1 ? `${s}, ${v.files} files` : s;
}

export function size(bytes: number) {
  if (bytes < 1e5) return "less than 0.1 MB";
  return bytes < 1e9 ? `${(bytes / 1e6).toFixed(1)} MB` : `${(bytes / 1e9).toFixed(1)} GB`;
}
