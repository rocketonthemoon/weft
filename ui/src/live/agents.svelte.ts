// What weft knows about agents and their threads, kept up to date by the core.
import { call } from "./api.ts";
import { newest } from "./newest.ts";
import { finalizeMarkForSend } from "./sketch.ts";

import type { Agent, Offer, Request, Entry, Review, Thread, VariationEvent, VariationSet } from "./agentTypes.ts";
export type * from "./agentTypes.ts";

interface AgentList { agents: Agent[]; default: string }

export interface HandGroup { id: string; name: string; about: string; on: boolean }

export const offers = () => call<Offer[]>("GET", "/live/agents/registry");
export const tryAgent = (id: string) => call<{ name: string }>("POST", "/live/agents/try", { id });

/** A request that weft wrote for the person: its first lines, and what is only for the agent. */
export const parts = (text: string) => { const at = text.indexOf("\n\n---\n"); return at < 0 ? [text, ""] : [text.slice(0, at), text.slice(at + 6)]; };

export class Agents {
  list = $state.raw<Agent[]>([]);
  first = $state("");
  threads = $state.raw<Thread[]>([]);
  open = $state("");
  /** All entries of the open thread, with those of its subagents. */
  every = $state.raw<Entry[]>([]);
  /** The talk itself. What a subagent asks the person stands there too. */
  readonly entries = $derived(this.every.some((e) => e.of) ? this.every.filter((e) => !e.of || e.tool?.choices?.length || e.tool?.question) : this.every);
  /** What the agent just did in the open thread. Entries that are only read again are not news. */
  news = $state.raw<{ thread: string; entry: Entry } | null>(null);
  #project = 0;
  get project() { return this.#project; }
  #startSeq = 0;
  /** Every step of the thread shows, with its time. */
  /** New threads whose model the person chose. It stays when the pane is closed and opened. */
  chosenModel = $state.raw<Record<string, boolean>>({});
  details = $state(false);
  #coming = $state(""); // the agent of a thread that is being made
  /** A thread is being made. */
  get coming() { return !!this.#coming; }
  #started: Promise<Thread> | null = null;
  /** The thread that is being made, also if the person looks at another one meanwhile. */
  making = $state.raw<{ agent: string; seq: number; done: Promise<Thread> } | null>(null);
  /** The thread whose entries are all here. Before that, no entries does not mean that it is empty. */
  #read = $state("");
  /** The thread is there, but what was said in it is still to come. */
  get reading() { return !!this.open && this.#read !== this.open && !this.every.length; }
  // The threads that the person looked at last, so that each shows at once when they come back to it.
  #seen = new Map<string, Entry[]>();
  #leave() {
    if (!this.open || !this.every.length) return;
    this.#seen.delete(this.open);
    this.#seen.set(this.open, this.every);
    if (this.#seen.size > 8) this.#seen.delete(this.#seen.keys().next().value!);
  }
  get empty() { return !!this.open && this.#read === this.open && !this.entries.length; }

  readonly thread = $derived(this.threads.find((t) => t.id === this.open));
  readonly agent = $derived(this.list.find((a) => a.id === (this.thread?.agent ?? (this.#coming || this.first))));
  /** Another one when other changes wait, and not with everything else that the thread says of itself. */
  readonly look = $derived(this.thread ? `${this.thread.id} ${this.thread.look}` : "");
  /** What the open thread asks now. */
  question = $state.raw<Entry | undefined>(undefined);
  /** The threads that stand still until the person answers. */
  readonly calls = $derived(this.threads.filter((t) => t.status === "asking" || (t.status === "signin" && !t.signing)));
  /** weft looks at what the agent did. A message does not have to wait for that. */
  readonly checking = $derived(this.thread?.status === "checking");
  readonly busy = $derived(this.thread ? ["working", "asking"].includes(this.thread.status) : false);

  #take = (l: AgentList) => {
    this.list = l.agents;
    this.first = l.default;
  };
  load = async () => this.#take(await call<AgentList>("GET", "/live/agents"));
  save = async (agent: Agent, values: Record<string, string>) => this.#take(await call("POST", "/live/agents/save", { agent, values }));
  install = async (source: string, id = "") => this.#take(await call("POST", "/live/agents/install", { source, id }));
  remove = async (id: string) => this.#take(await call("POST", "/live/agents/remove", { id }));
  setFirst = async (id: string) => this.#take(await call("POST", "/live/agents/default", { id }));

  ask<T>(method: string, path: string, body?: object): Promise<T> {
    return call<T>(method, `${path}${path.includes("?") ? "&" : "?"}project=${this.#project}`, body);
  }

  nameOf = (thread: Thread) => this.list.find((a) => a.id === thread.agent)?.name ?? "An agent";

  /** Another thread is shown. carry: what the person typed goes along. */
  opens: (from: string, to: string, carry: boolean) => void = () => {};
  /** A new thread is there, but the person went on to another one. What they left for it belongs to it. */
  arrived: (id: string) => void = () => {};

  /** Another project is open, or the core answers again after a break. */
  async show(project: number) {
    if (project !== this.#project) {
      this.#project = project;
      this.#startSeq++;
      this.#coming = "";
      this.#started = null;
      this.making = null;
      this.news = null;
      this.threads = [];
      this.every = [];
      this.variations = [];
      this.question = undefined;
      this.open = "";
    }
    if (!project) return;
    const [list, vars] = await Promise.all([
      this.ask<Thread[]>("GET", "/live/threads"),
      this.ask<VariationSet[]>("GET", "/live/variations").catch(() => [] as VariationSet[]),
    ]);
    if (project !== this.#project) return;
    // Keep threads added locally while the list request was in flight.
    const merged = newest(this.threads, list);
    const seen = new Set(merged.map((x) => x.id));
    this.threads = [...this.threads.filter((x) => !seen.has(x.id)), ...merged];
    this.variations = vars;
    if (this.open) await this.read(this.open);
  }

  async read(id: string, carry = false) {
    const project = this.#project;
    if (id) {
      this.#coming = "";
      this.#started = null;
      this.#startSeq++;
    }
    if (id !== this.open) {
      this.#leave();
      this.every = this.#seen.get(id) ?? [];
      this.question = undefined;
      this.opens(this.open, id, carry);
    }
    this.open = id;
    if (!id) return;
    const r = await this.ask<{ thread: Thread; entries: Entry[] }>("GET", `/live/thread?id=${id}`);
    if (project !== this.#project || this.open !== id) return;
    this.#head(r.thread);
    // What was known from before can be gone by now.
    const there = new Set(r.entries.map((e) => e.id));
    const last = r.entries.at(-1)?.id ?? 0;
    if (this.every.some((e) => e.id <= last && !there.has(e.id))) this.every = this.every.filter((e) => e.id > last || there.has(e.id));
    this.#merge(r.entries);
    this.#read = id;
  }

  /** The thread that is being made, or else a new one: never two agents for one wish. */
  soon = (agent: string) => (this.making ? this.making.done.then((t) => t.id) : this.start(agent));

  /** Back to the thread that is being made. */
  toNew() {
    if (!this.making || !this.open) return;
    this.opens(this.open, "", false);
    this.#leave();
    this.open = "";
    this.every = [];
    this.question = undefined;
    [this.#coming, this.#started, this.#startSeq] = [this.making.agent, this.making.done, this.making.seq];
  }

  /** Takes what the core tells. */
  told(type: "threads" | "thread" | "entries" | "variations", value: unknown) {
    if (type === "threads") {
      this.threads = newest(this.threads, value as Thread[]);
      if (this.open && !this.thread) this.read("", true);
    } else if (type === "thread") this.#head(value as Thread);
    else if (type === "variations") {
      const ev = value as VariationEvent;
      this.variations = ev.sets ?? [];
      if (ev.set && ev.variant !== undefined) this.onvariation?.(ev.set, ev.variant === "" ? null : ev.variant);
    } else {
      const v = value as { thread: string; entries: Entry[] };
      if (v.thread !== this.open) return;
      this.#merge(v.entries);
      const entry = v.entries.findLast((e) => e.tool && (e.tool.diffs?.length || e.tool.files?.length));
      if (entry) this.news = { thread: v.thread, entry };
    }
  }

  #head(head: Thread) {
    const [t] = newest(this.threads, [head]);
    const known = this.threads.some((x) => x.id === t.id);
    this.threads = known ? this.threads.map((x) => (x.id === t.id ? t : x)) : [t, ...this.threads];
  }

  #merge(list: (Entry & { at?: number; more?: string })[]) {
    if (!list.length) return;
    let all: Entry[] | null = null;
    let checkQuestion = false;
    for (const e of list) {
      const src = all ?? this.every;
      let i = src.length; // what changes is nearly always at the end
      while (i > 0 && src[i - 1].id > e.id) i--;
      const had = src[i - 1]?.id === e.id ? src[i - 1] : undefined;
      if (had && e.v < had.v) continue;
      if (e.more !== undefined) {
        const text = had?.text ?? "";
        if (!had || text.length < e.at!) return void this.read(this.open).catch(() => {}); // a piece is missing
        all ??= this.every.slice();
        all[i - 1] = { ...had, v: e.v, ended: e.ended, text: text.slice(0, e.at) + e.more };
      } else {
        all ??= this.every.slice();
        if (had) all[i - 1] = e;
        else all.splice(i, 0, e);
        if (e.tool?.choices?.length || had?.tool?.choices?.length) checkQuestion = true;
      }
    }
    if (!all) return;
    this.every = all;
    if (checkQuestion) this.question = all.find((x) => x.tool?.choices?.length);
  }

  /** alone: what the person typed stays with the thread that is open now. */
  async start(agent: string, alone = false) {
    // The old thread is left at once, so that nothing typed from now on goes there.
    const before = this.open;
    const project = this.#project;
    const seq = ++this.#startSeq;
    const carry = !alone || !before;
    if (before) this.opens(before, "", carry);
    this.#leave();
    this.open = "";
    this.every = [];
    this.question = undefined;
    this.#coming = agent;
    const coming = this.ask<Thread>("POST", "/live/threads/new", { agent });
    this.#started = coming;
    const mine = (this.making = { agent, seq, done: coming });
    try {
      const t = await coming;
      if (project !== this.#project) return t.id;
      this.#head(t);
      if (seq === this.#startSeq && !this.open) {
        this.opens("", t.id, true);
        this.open = this.#read = t.id;
      } else if (this.making === mine && this.open) this.arrived(t.id);
      return t.id;
    } catch (e) {
      if (project === this.#project && seq === this.#startSeq && !this.open) this.read(before, true).catch(() => {});
      throw e;
    } finally {
      if (this.making === mine) this.making = null;
      if (seq === this.#startSeq) {
        this.#coming = "";
        this.#started = null;
      }
    }
  }

  /** Sends to the open thread, or starts one with the agent that the person chose for new threads. */
  /** A picture that is still being taken for the next message. */
  marking: Promise<void> | null = null;
  /** now: the agent stops for it. */
  async send(r: Request, fresh = false, now = false, onthread?: (id: string) => void) {
    const project = this.#project;
    const coming = !fresh && !this.open ? this.#started : null;
    const id = coming ? (await coming).id : this.open && !fresh ? this.open : await this.start(this.agent?.id ?? "", fresh);
    if (project !== this.#project) return;
    onthread?.(id);
    const marks = await Promise.all(r.marks.map((m) => finalizeMarkForSend(m)));
    if (project !== this.#project) return;
    await this.ask("POST", "/live/threads/ask", { thread: id, now, ...r, images: r.images.map(({ data, mime, name, page }) => ({ data, mime, ...(name ? { name } : {}), ...(page ? { page } : {}) })), marks });
    if (project !== this.#project) return;
    this.sent(id, r);
  }
  sent: (thread: string, r: Request) => void = () => {};
  /** Takes a message out that waits, to change it. It is in the message box of its thread again. */
  async edit(waiting: number) {
    const project = this.#project;
    const thread = this.open;
    const r = await this.ask<Request>("POST", "/live/threads/queue", { thread, waiting });
    if (project !== this.#project) return;
    this.threads = this.threads.map((t) => (t.id === thread ? { ...t, queue: t.queue.filter((q) => q.id !== waiting) } : t)); // never in both places
    const [text, more] = parts(r.text);
    this.back(thread, { text, images: r.images ?? [], about: r.about ?? null, marks: r.marks ?? [], files: r.files ?? [], more: more || undefined });
  }
  back: (thread: string, r: Request) => void = () => {};
  /** Called when the person took changes of an agent back. */
  restored = () => {};
  async act(what: string, body: object = {}) {
    const r = await this.ask<{ left?: string[] }>("POST", `/live/threads/${what}`, { thread: this.open, ...body });
    if (what === "reject" || what === "undo") this.restored();
    return r;
  }
  /** Stops a thread that is not the open one, too. */
  stop = (thread: string) => this.ask("POST", "/live/threads/stop", { thread });
  /** Takes back all changes that wait for review. again() brings them back, as long as nothing else happened. */
  async rejectAll() {
    const project = this.#project;
    const thread = this.open;
    const all = this.thread?.files.length ?? 0;
    const left = (await this.act("reject", { path: "" })).left ?? [];
    return { n: all - left.length, left, again: async () => { if (project !== this.#project) return; await this.ask("POST", "/live/threads/unreject", { thread }); if (project === this.#project) this.restored(); } };
  }
  review = () => this.ask<Review[]>("GET", `/live/review?id=${this.open}`);
  async hunk(path: string, rev: string, at: number, keep: boolean) {
    const r = await this.ask<Review[]>("POST", "/live/threads/hunk", { thread: this.open, path, rev, at, keep });
    if (!keep) this.restored();
    return r;
  }
  files = (q: string) => this.ask<string[]>("GET", `/live/files?q=${encodeURIComponent(q)}`);
  output = (id: string) => this.ask<{ text: string }>("GET", `/live/output?id=${id}`);
  /** What agents can do in weft, in this project. */
  hands = () => this.ask<HandGroup[]>("GET", "/live/hands");
  setHands = (id: string, on: boolean) => this.ask<HandGroup[]>("POST", "/live/hands", { id, on });
  allowed = () => this.ask<string[]>("GET", "/live/allowed");
  disallow = (rule: string) => this.ask("POST", "/live/disallow", { rule });
  variations = $state.raw<VariationSet[]>([]);
  onvariation?: (set: string, variant: string | null) => void;
  selectVariation = async (thread: string, set: string, variant: string) => {
    const updated = await this.ask<VariationSet>("POST", "/live/variations/select", { thread, set, variant });
    this.variations = this.variations.map((v) => (v.id === updated.id ? updated : v));
    this.onvariation?.(set, variant);
    return updated;
  };
  clearVariation = async (thread: string, set: string, keepPreview = false) => {
    const rest = await this.ask<VariationSet[]>("POST", "/live/variations/clear", { thread, set, keep: keepPreview });
    this.variations = [...this.variations.filter((v) => v.thread !== thread), ...rest];
    if (!keepPreview) this.onvariation?.(set, null);
    return rest;
  };
}

/** The person's own key for the web search. weft only says whether there is one. */
export const webKey = () => call<{ key: boolean }>("GET", "/live/web");
export const setWebKey = (key: string) => call<{ key: boolean }>("POST", "/live/web", { key });
