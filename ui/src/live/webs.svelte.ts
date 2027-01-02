// The pages of the web that agents open, one tab for each thread. The shell has the pages; this says who has them now, and does
// the errands of the core there. A tab opens in the background: it never takes the person from what they do.
import type { PageMessage, WeftShell } from "./api.ts";
import { No, type Errand } from "./hands.svelte.ts";

export interface WebTab {
  id: string; // the thread
  by: string;
  address: string;
  title: string;
  back: boolean;
  forward: boolean;
  loading: boolean;
  busy: "" | "read" | "search"; // what the agent does there now
  words: string; // what it searches, or the address it reads
  taken: boolean; // the person has it, and the agent waits
  check: boolean; // the site wants to know that a person is there
  no: string; // why there is no page to see
  own: boolean; // the person typed the address
}
interface Read { address: string; title: string; text: string; check: boolean; found: { address: string; title: string; says: string }[]; no?: string; file?: boolean }

export const nameOf = (t: WebTab | undefined) => t?.title || URL.parse(t?.address ?? "")?.hostname || "Web";
const sleep = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
const engine = "https://duckduckgo.com/?q=";

export class Webs {
  tabs = $state<WebTab[]>([]);
  #shell: WeftShell | undefined;
  #browser: () => boolean; // the person wants searches in the browser
  #turns = new Map<string, Promise<unknown>>(); // one errand of a thread after the other
  #said = new Map<string, "stop" | "exa">(); // what the person answered instead of the site

  constructor(shell: WeftShell | undefined, browser: () => boolean) {
    this.#shell = shell;
    this.#browser = browser;
  }
  of = (id: string) => this.tabs.find((t) => t.id === id);

  /** Does an errand: a search, or some pages to read. */
  async run(m: Errand, left: () => boolean): Promise<object> {
    if (!this.#shell) throw new No("There is no browser here.");
    if (m.in.search !== undefined && !this.#browser()) return { exa: true };
    const before = this.#turns.get(m.thread) ?? Promise.resolve();
    const mine = before.catch(() => {}).then(() => this.#do(m, left));
    this.#turns.set(m.thread, mine);
    try {
      return await mine;
    } finally {
      if (this.#turns.get(m.thread) === mine) this.#turns.delete(m.thread);
    }
  }

  async #do(m: Errand, left: () => boolean): Promise<object> {
    if (m.in.search !== undefined) {
      const r = await this.#visit(m, engine + encodeURIComponent(m.in.search), m.in.search, left);
      if (r === "exa") return { exa: true };
      if (r.no) throw new No(r.no);
      return { found: r.found, text: r.text };
    }
    // The first is read in the tab that the person sees, the others beside it at the same time. Where a site asks for a person, or
    // the page does not come, it is read in the tab after that, as only there somebody can answer.
    const [first, ...others] = m.in.pages ?? [];
    const beside = others.map((address, i) => this.#beside(`${m.thread}-r${i + 1}`, address, left).catch(() => null));
    const pages: object[] = [];
    for (const [i, address] of [first, ...others].entries()) {
      const r = (i ? await beside[i - 1] : null) ?? (await this.#visit(m, address, "", left));
      if (r === "exa") pages.push({ address, exa: true });
      else pages.push(r.no ? { address, no: r.no } : { address: r.address, title: r.title, text: r.text });
    }
    return { pages };
  }

  /** Reads a page that nobody sees. null: it has to be read in the tab. */
  async #beside(id: string, address: string, left: () => boolean): Promise<Read | null> {
    try {
      const went = (await this.#shell!.web("open", id, address)) as { no?: string; file?: boolean } | null;
      if (!went || went.no || went.file || left()) return null;
      const r = (await this.#shell!.web("read", id, false)) as Read | null;
      return !r || r.no || r.check || r.file ? null : r;
    } finally {
      this.#shell!.web("close", id).catch(() => {});
    }
  }

  async #visit(m: Errand, address: string, search: string, left: () => boolean): Promise<Read | "exa"> {
    const id = m.thread;
    const nothing = { address, title: "", text: "", check: false, found: [] };
    if (!this.of(id)) this.tabs.push({ id, by: m.by, address, title: "", back: false, forward: false, loading: true, busy: "", words: "", taken: false, check: false, no: "", own: false });
    const tab = () => {
      if (left()) throw new No("The person stopped this.");
      const t = this.of(id);
      if (!t) throw new No("The person closed the tab with that page.");
      return t;
    };
    /** Waits while the person has the page. Says whether they had it. */
    const free = async () => {
      let had = false;
      while (tab().taken) { had = true; await sleep(150); }
      return had;
    };
    Object.assign(tab(), { own: false, by: m.by, busy: search ? "search" : "read", words: search || address });
    this.#said.delete(id);
    try {
      for (;;) {
        await free();
        const went = (await this.#shell!.web("open", id, address)) as { no?: string; file?: boolean } | null;
        if (await free()) continue; // the person went somewhere else in it
        const file = () => (this.#browser() ? { ...nothing, no: "That is a file and not a page, so weft can't read it." } : "exa" as const);
        if (went?.file) return file();
        if (went?.no) return { ...nothing, no: went.no };
        let asked = 0; // since when the site asks for a person
        let r: Read | null;
        for (;;) {
          r = (await this.#shell!.web("read", id, !!search)) as Read | null;
          const t = tab();
          if (r?.file) return file();
          if (r?.no || !r?.check || t.taken) break;
          // Some sites only look at the browser for a moment, and then go on by themselves.
          asked ||= Date.now();
          if (Date.now() - asked > 2000 && !t.check) { t.check = true; m.asks?.(true); }
          await sleep(400);
          const said = this.#said.get(id);
          if (said === "exa") return "exa";
          if (said) return { ...nothing, no: `The site wants to know that a person is there, and the person did not go on with it.${search ? " They stopped the search." : ""}` };
        }
        if (tab().check) { tab().check = false; m.asks?.(false); }
        if (await free()) continue;
        return r ?? { ...nothing, no: "The page does not answer." };
      }
    } finally {
      const t = this.of(id);
      if (t) Object.assign(t, { busy: "", check: false, words: "" });
      if (t?.taken) this.goOn(id);
      if (t) this.#shell!.web("rest", id).catch(() => {}); // nobody needs it now, unless the person looks at it
    }
  }

  /** The person's answer when a site asks for a person. */
  answer(id: string, what: "stop" | "exa") { this.#said.set(id, what); }
  take(id: string) {
    const t = this.of(id);
    if (!t?.busy) return;
    t.taken = true;
    this.#shell?.web("sound", id, true).catch(() => {});
  }
  goOn(id: string) {
    const t = this.of(id);
    if (t) t.taken = false;
    this.#shell?.web("sound", id, false).catch(() => {});
  }
  close(id: string) {
    this.tabs = this.tabs.filter((t) => t.id !== id);
    this.#shell?.web("close", id).catch(() => {});
  }
  end() {
    this.tabs = [];
    this.#shell?.web("end").catch(() => {});
  }
  /** What the shell tells. */
  heard(m: PageMessage) {
    if (!("name" in m) || !m.name) return;
    const t = this.of(m.name);
    if (!t) return;
    if (m.kind === "web") Object.assign(t, { no: m.no, address: m.address || t.address, title: m.title === m.address ? "" : m.title, back: m.back, forward: m.forward, loading: m.loading });
    // Who answers the site has to click in the page, and the agent goes on right after that.
    else if (m.kind === "web-press" && !t.check) this.take(t.id);
    else if (m.kind === "web-gone") this.tabs = this.tabs.filter((x) => x !== t);
  }
}
