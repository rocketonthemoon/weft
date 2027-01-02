import type { SketchStroke } from "./sketch.ts";
// What the core tells about agents and their threads.
export interface Agent { id: string; name: string; command: string; args: string[]; env: Record<string, string>; secrets: string[]; source?: string; version?: string }
export interface Offer { id: string; name: string; version: string; about: string; website?: string; license?: string; runs: string; download?: string; checked: boolean; missing?: string }
export interface Picture { data: string; mime: string; name?: string; page?: string }
export interface About { page: string; address?: string; element?: string; source?: string }
/** A place on a page that the person marked. label: for the person. note: what the person wrote beside its number, which goes to the agent with it. key, at, sketch, and baseImage: only for as long as it is in the message. */
export interface Mark extends About { label: string; image?: Picture; note?: string; key?: number; at?: { path: string; width: number; height: number; spot: Spot }; sketch?: SketchStroke[]; baseImage?: Picture }
/** An element, said so that it can be found again after its page changed. fx, fy: a point, in parts of its size. */
export interface Spot { place: number[]; tag: string; label: string; text: string; fx: number; fy: number; x: number; y: number }
export interface Request { text: string; images: Picture[]; about: About | null; marks: Mark[]; files: string[]; more?: string /* goes below the text and is only for the agent */ }
export interface Line { op: " " | "+" | "-"; text: string }
export interface Hunk { oldLine: number; newLine: number; lines: Line[]; yours?: boolean }
export interface Diff { path: string; plus: number; minus: number; hunks: Hunk[] }
export interface Choice { id: string; name: string; kind: string }
export interface Question { text: string; options?: string[]; multi?: boolean; answer?: string }
export interface ElicitationOption { value: string; title: string; description?: string }
export interface ElicitationField {
  name: string; type: "string" | "number" | "integer" | "boolean" | "enum" | "multiselect";
  title?: string; description?: string; required?: boolean; default?: unknown;
  options?: ElicitationOption[];
  minLength?: number; maxLength?: number; pattern?: string; format?: string;
  minimum?: number; maximum?: number; minItems?: number; maxItems?: number;
}
export interface Elicitation {
  id?: string; message: string; title?: string; description?: string;
  fields: ElicitationField[]; action?: "accept" | "decline" | "cancel"; values?: Record<string, unknown>;
}
export interface Tool {
  id: string; kind: string; title: string; status: "pending" | "in_progress" | "completed" | "failed" | "rejected" | "stopped";
  /** It was not done: the person said no, or stopped the agent before they answered. */
  never?: boolean;
  files?: { path: string; line?: number }[]; diffs?: Diff[]; output?: string; choices?: Choice[]; question?: Question; questionFallback?: boolean; elicitation?: Elicitation; always?: string; words?: string; weft?: string; design?: string;
  /** What it gave to look at, and what the agent gave it. */
  images?: Picture[]; input?: Record<string, unknown>;
  /** Why the agent wants it, in its words, and whether it leaves its sandbox for that. */
  why?: string; outside?: boolean; command?: string;
  /** What a command is for, in the agent's words. A question shows the command itself. */
  about?: string; dir?: string; more?: string;
  /** How a command in the background is, and with which code it ended. */
  back?: "running" | "done" | "failed" | "stopped"; code?: number;
}
/** A subagent of the agent. canStop: it can be stopped by itself. */
export interface Sub { id: string; about?: string; task?: string; report?: string; canStop?: boolean }
/** How one of the project's checks went. before: it failed, as it did before the agent began. */
export interface Check { name: string; command?: string; dir?: string; status: "running" | "passed" | "failed" | "before" | "stopped" | "offered"; output?: string; ms?: number; fresh?: boolean }
/** What a turn used, as far as the agent tells it. */
export interface Used { total?: number; input: number; output: number; read?: number; written?: number }
/** What the provider tells of the account, through the agent. What is missing was not told. */
export interface Quota { pools: Pool[] | null }
export interface Pool { poolId: string; label?: string; description?: string; url?: string; state?: string; meters: Meter[] | null }
export interface Meter { meterId: string; label?: string; usedPercent?: number; used?: number; limit?: number; remaining?: number; unit?: string; window?: string; resetsAt?: string; status?: string }
export interface Entry {
  id: number; v: number; type: "user" | "text" | "thought" | "tool" | "plan" | "note" | "checks" | "goal" | "compact"; compact?: { from?: number; is: "running" | "done" | "failed" | "stopped"; error?: string }; text?: string; from?: string; auto?: string; ends?: number /* the entry of what ended behind the talk */; images?: Picture[]; about?: About; marks?: Mark[]; files?: string[]; undo?: boolean; midway?: boolean /* read while it worked on the one before */;
  tool?: Tool; sub?: Sub /* it is a subagent; tool says how it goes */; of?: string /* the subagent that did this */; plan?: { text: string; status: string }[]; checks?: Check[]; repair?: boolean; unsure?: boolean;
  began?: number; ended?: number; waited?: number /* for the person, in ms */; used?: Used; // of a request: its whole turn
}
/** What the agent works towards by itself. checks: it waits until the person lets them run. */
export interface Goal { text: string; turns: number; spent: number; since?: number; paused?: boolean; checks?: boolean; why?: string; own?: boolean }
export interface Option { id: string; name: string; category?: string; asks?: string; value: string; values: { value: string; name: string; about?: string }[] }
export interface ChangedFile { path: string; kind: "added" | "changed" | "deleted"; plus: number; minus: number; binary?: boolean }
export interface Review extends ChangedFile { rev: string; hunks: Hunk[] }
/** A message that waits. given: the agent has it, and reads it after its current step. kept: only the person sends it. */
export interface Waiting { id: number; text: string; given?: boolean; kept?: boolean; from?: string }
/** Lightweight MCP reachability summary for the thread's agent session. */
export interface ToolReach { offered?: boolean; connected?: boolean; calls?: number; hint?: boolean }
export interface Thread {
  id: string; v: number; agent: string; title: string; updated: number; status: "starting" | "idle" | "checking" | "working" | "asking" | "signin" | "broken"; problem?: string;
  options: Option[]; commands: { name: string; about: string; hint?: string }[]; ways?: { id: string; name: string; about?: string }[]; canLogout?: boolean; signing?: "browser" | "terminal"; signInUrl?: string; stopping?: boolean;
  halted?: boolean; goal?: Goal; quota?: Quota; failing?: string[]; // checks that failed at the end
  turns: number; // how many ended. A quick turn can be over before anyone sees the thread working.
  images: boolean; met?: boolean; files: ChangedFile[]; look: number; queue: Waiting[]; midway?: boolean /* it reads messages while it works */; access: "ask" | "risky" | "full"; parent?: string; uses?: number; used?: number; size?: number;
  /** Optional live phase summary and helper metadata (compatible before & after PR-B5). */
  focus?: string; scope?: string; lastMessage?: string;
  toolReach?: ToolReach;
}
/** A real-code UI variation option shown above the composer. */
export interface Variant { id: string; name: string }
/** Persisted variation set tied to a project and thread. */
export interface VariationSet { id: string; thread: string; title: string; variants: Variant[]; active: string; updated: number }
export interface VariationEvent { thread?: string; set?: string; variant?: string | null; sets: VariationSet[] }
/** What an agent does by itself at set times. Times are of the clock on the wall. */
export interface Schedule { id: number; text: string; agent: string; every: "once" | "hour" | "day" | "weekdays" | "week" | "cron"; at: string; day: number; date?: string; cron?: string; maxRuns?: number; runsDone?: number; target?: string; access?: string; on: boolean; why?: string; last: number; next?: number; waits?: string; by?: string; runs: Run[] }
export interface Run { due: number; late?: boolean; thread?: string; skipped?: string; times?: number }
