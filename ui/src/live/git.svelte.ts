// The history of the open project, as git tells it. weft looks by itself, and changes something only after a click.
import { call } from "./api.ts";
import type { Hunk } from "./agents.svelte.ts";

export interface File { path: string; from?: string; kind: "changed" | "added" | "deleted" | "renamed" | "new" | "conflict" }
export interface Change extends File { plus: number; minus: number; binary?: boolean; cut?: boolean; hunks: Hunk[] }
export interface Branch { name: string; remote?: string; when: number; title: string; here?: boolean }
export interface Commit { id: string; title: string; text?: string; who: string; when: number; there: boolean; parents?: string[] }
export interface Status {
  has: "yes" | "no" | "nogit" | "untrusted"; branch: string; commit: string; upstream: string; gone?: boolean; ahead: number; behind: number; doing?: string;
  staged: File[]; changes: File[]; conflicts: File[]; more?: number; aside: { id: string; branch: string; when: number }[];
  prefix: string; doubtful: string[]; canAsk: boolean; remote: string; locked: boolean; thrown: number; marks: Record<string, number> | null; stamps: Record<string, string>;
}
export interface Ready {
  site: { kind: "github" | "gitlab"; host: string; repo: string } | null; remote: string; tool: "ready" | "out" | "missing"; base: string; bases: string[]; commits: Commit[];
  open: { number: number; title: string; url: string } | null;
}
/** What the changes view shows: a file that differs now, or one of a commit. */
export interface Shown { path: string; staged: boolean; commit?: Commit }

export const letter = { changed: "M", added: "A", deleted: "D", renamed: "R", new: "U", conflict: "!" };
export const meaning = { changed: "Changed", added: "Added", deleted: "Deleted", renamed: "Renamed", new: "New", conflict: "Conflict" };

const words = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
export function ago(seconds: number) {
  const s = seconds - Date.now() / 1000;
  for (const [unit, n] of [["year", 31536000], ["month", 2592000], ["week", 604800], ["day", 86400], ["hour", 3600], ["minute", 60]] as const) if (-s >= n) return words.format(Math.round(s / n), unit);
  return "just now";
}

export interface Wish { base: string; title: string; text: string; draft: boolean }
interface On { project: () => number; watch: () => boolean; moved: () => void; changed: (when: number, files?: string[]) => void }

const sameFiles = (a: File[], b: File[]) => a.length === b.length && a.every((x, i) => x.path === b[i].path && x.kind === b[i].kind && x.from === b[i].from);
const sameStrings = (a: string[], b: string[]) => a.length === b.length && a.every((x, i) => x === b[i]);
const sameMap = <T>(a: Record<string, T> | null, b: Record<string, T> | null) => {
  if (a === b) return true;
  if (!a || !b) return false;
  const ka = Object.keys(a);
  if (ka.length !== Object.keys(b).length) return false;
  for (const k of ka) if (a[k] !== b[k]) return false;
  return true;
};
function sameStatus(a: Status | null, b: Status | null): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.has === b.has && a.branch === b.branch && a.commit === b.commit && a.upstream === b.upstream &&
    a.gone === b.gone && a.ahead === b.ahead && a.behind === b.behind && a.doing === b.doing &&
    a.more === b.more && a.prefix === b.prefix && a.canAsk === b.canAsk && a.remote === b.remote &&
    a.locked === b.locked && a.thrown === b.thrown &&
    sameFiles(a.staged, b.staged) && sameFiles(a.changes, b.changes) && sameFiles(a.conflicts, b.conflicts) &&
    sameStrings(a.doubtful, b.doubtful) && sameMap(a.marks, b.marks) && sameMap(a.stamps, b.stamps) &&
    a.aside.length === b.aside.length && a.aside.every((x, i) => x.id === b.aside[i].id && x.branch === b.aside[i].branch && x.when === b.aside[i].when);
}

export class Git {
  now = $state.raw<Status | null>(null);
  log = $state.raw<Commit[]>([]);
  tick = $state(0); // grows with every look
  message = $state("");
  doing = $state(""); // what a click started
  requests: Record<string, Wish> = {}; // what the person wrote for a pull request, by its branch, until it is made
  behind = $state(false); // a push found commits that are not here

  #epoch = 0;
  #on: On;
  #looking: Promise<void> | null = null;
  #next = 0;

  get epoch() { return this.#epoch; }
  get project() { return this.#on.project(); }

  constructor(on: On) {
    this.#on = on;
    const may = () => !document.hidden && on.project() && on.watch();
    setInterval(() => { if (may() && Date.now() > this.#next) this.look().catch(() => {}); }, 1000);
    // Back from an editor or a terminal: what was done there shows at once.
    addEventListener("focus", async () => {
      await this.#looking?.catch(() => {}); // it may have begun before
      if (may()) this.look().catch(() => {});
    });
  }

  /** Files whose changes were discarded, by the person or an agent, and can come back. */
  readonly thrown = $derived(this.now?.thrown ?? 0);
  readonly count = $derived(this.now ? new Set([...this.now.staged, ...this.now.changes, ...this.now.conflicts].map((f) => f.path)).size + (this.now.more ?? 0) : 0);
  readonly kinds = $derived(new Map([...(this.now?.staged ?? []), ...(this.now?.changes ?? []), ...(this.now?.conflicts ?? [])].map((f) => [this.inside(f.path), f.kind])));

  /** The name of a file in the project, or "" if it is in another part of the repository. */
  inside(path: string) {
    const p = this.now?.prefix ?? "";
    return path.startsWith(p) ? path.slice(p.length) : "";
  }

  ask = <T>(what: string, body: object = {}) => call<T>("POST", `/live/git${what}?project=${this.#on.project()}`, body);

  clear() {
    this.#epoch++;
    this.#looking = null;
    this.lost = false;
    this.now = null;
    this.log = [];
    this.message = "";
    this.doing = "";
    this.requests = {};
    this.behind = false;
    this.#next = 0;
  }

  look = () => {
    if (this.#looking) return this.#looking;
    const epoch = this.#epoch;
    const p = this.#look()
      .then(
        () => { if (epoch === this.#epoch) this.lost = false; },
        (e) => { if (epoch === this.#epoch) this.lost = true; throw e; },
      )
      .finally(() => { if (this.#looking === p) this.#looking = null; });
    this.#looking = p;
    return p;
  };
  /** The last look failed. */
  lost = $state(false);
  async #look() {
    const epoch = this.#epoch;
    const project = this.#on.project();
    const from = Date.now();
    this.#next = from + 60_000; // if it fails, not again at once
    const s = await this.ask<Status>("");
    if (epoch !== this.#epoch || project !== this.#on.project()) return;
    this.#next = Date.now() + Math.max(2000, 10 * (Date.now() - from));
    const at = (x: Status | null) => x && (x.branch || x.commit);
    const was = this.now;
    if (!sameStatus(s, was)) this.now = s;
    this.tick++;
    if (s.has === "yes" && (!was || was.commit !== s.commit || was.ahead !== s.ahead || was.upstream !== s.upstream)) {
      const log = await this.ask<Commit[]>("/log");
      if (epoch !== this.#epoch || project !== this.#on.project()) return;
      this.log = log;
    }
    if (!was || was.has !== "yes") return;
    if (was.commit && at(was) !== at(s)) this.#on.moved();
    // Files were written, or went back to how they were. A commit alone changes no file.
    else {
      let latest = -Infinity;
      const changedFiles: string[] = [];
      for (const [p, t] of Object.entries(s.stamps)) {
        if (was.stamps[p] !== t) {
          changedFiles.push(p);
          const v = t === "-" ? Infinity : parseInt(t);
          if (v > latest) latest = v;
        }
      }
      if (was.commit === s.commit) {
        for (const p of Object.keys(was.stamps)) {
          if (!s.stamps[p]) { changedFiles.push(p); latest = Infinity; }
        }
      }
      if (changedFiles.length) this.#on.changed(latest, changedFiles);
    }
  }

  /** Does what the person clicked, then looks again. */
  async act<T>(name: string, what: string, body: object = {}): Promise<T> {
    const epoch = this.#epoch;
    this.doing = name;
    try {
      return await this.ask<T>(what, body);
    } finally {
      if (epoch === this.#epoch) {
        this.doing = "";
        await this.#looking?.catch(() => {});
        if (epoch === this.#epoch) await this.look().catch(() => {});
      }
    }
  }

  stage = (files: File[], anyway = false) => this.act("stage", "/stage", { files: files.flatMap((f) => (f.from ? [f.path, f.from] : [f.path])), anyway });
  unstage = (files: File[]) => this.act("unstage", "/unstage", { files: files.flatMap((f) => (f.from ? [f.path, f.from] : [f.path])) });

  discard = (files: File[]) => this.act("discard", "/discard", { files: files.map((f) => f.path) });
  async undoDiscard() {
    return (await this.act<{ left: string[] }>("undoDiscard", "/discard/undo")).left;
  }

  async commit(skip: string[] = [], anyway = false) {
    const epoch = this.#epoch;
    await this.act("commit", "/commit", { message: this.message, skip, anyway });
    if (epoch === this.#epoch) this.message = "";
  }
  async push() {
    const epoch = this.#epoch;
    const { behind } = await this.act<{ behind: boolean }>("push", "/push");
    if (epoch !== this.#epoch) return true;
    this.behind = behind;
    return !behind;
  }
  async pull() {
    const epoch = this.#epoch;
    const r = await this.act<{ conflicts: boolean }>("pull", "/pull");
    if (epoch !== this.#epoch) return true;
    this.behind = false;
    this.#on.moved();
    return !r.conflicts;
  }
  /** Continues a rebase. Returns whether there are new conflicts. */
  async goOn(anyway = false) {
    const epoch = this.#epoch;
    const r = await this.act<{ conflicts: boolean }>("goon", "/goon", { anyway });
    if (epoch !== this.#epoch) return false;
    this.#on.moved();
    return r.conflicts;
  }
  async cancel() {
    const epoch = this.#epoch;
    await this.act("cancel", "/cancel");
    if (epoch === this.#epoch) this.#on.moved();
  }
  suggest = (agent: string, base = "") => this.ask<{ title: string; text: string }>("/suggest", { agent, base });
}
