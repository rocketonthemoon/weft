// The files that are open in weft. What is typed stays in the window until it is saved, and is never lost to a change made elsewhere.
import { call } from "./api.ts";
import type { Model, ViewState } from "./editor.ts";

export interface TextFile { path: string; text: string; rev: string; no?: string }
export interface Tab { path: string; dirty: boolean; state: "" | "changed" | "gone"; no: string; asks: boolean; rev: string }
interface Held { model: Model; rev: string; saved: number; view: ViewState }

export class Code {
  tabs = $state<Tab[]>([]);
  path = $state("");
  shown = $state(false); // the panel
  line = $state.raw<{ path: string; line: number } | null>(null); // a place to go to
  readonly tab = $derived(this.tabs.find((t) => t.path === this.path));
  readonly dirty = $derived(this.tabs.filter((t) => t.dirty));

  #project: () => number;
  #saved: () => void;
  #held = new Map<string, Held>();
  #checking = false;

  constructor(on: { project: () => number; saved: () => void }) {
    this.#project = on.project;
    this.#saved = on.saved;
    setInterval(() => { if (!document.hidden) this.check().catch(() => {}); }, 1500);
  }

  #post = <T>(what: string, body: object) => call<T>("POST", `/live/${what}?project=${this.#project()}`, body);
  tree = (path: string) => this.#post<{ name: string; dir?: boolean; ignored?: boolean }[]>("tree", { path });
  past = <T>(what: string, body: object) => this.#post<T>(what, body);
  held = (path: string) => this.#held.get(path);

  async open(path: string, line = 0) {
    if (!this.tabs.some((t) => t.path === path)) {
      const project = this.#project();
      const [f, editor] = await Promise.all([this.#post<TextFile>("file", { path }), import("./editor.ts")]);
      if (project !== this.#project()) return;
      if (!this.tabs.some((t) => t.path === f.path)) {
        const model = editor.makeModel(f.path, f.text);
        const h: Held = { model, rev: f.rev, saved: model.getAlternativeVersionId(), view: null };
        model.onDidChangeContent(() => this.#mark(f.path));
        this.#held.set(f.path, h);
        this.tabs.push({ path: f.path, dirty: false, state: "", no: f.no ?? "", asks: false, rev: f.rev });
      }
      path = f.path;
    }
    this.path = path;
    this.shown = true;
    if (line) this.line = { path, line };
  }

  #mark(path: string) {
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (t && h) t.dirty = h.model.getAlternativeVersionId() !== h.saved;
  }

  /** Writes a file. If it changed elsewhere meanwhile, nothing is written and the person decides. */
  async save(path = this.path, anyway = false) {
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (!t || !h || t.no) return false;
    if (!t.dirty && !anyway) return true;
    const version = h.model.getAlternativeVersionId();
    let r = await this.#post<{ rev: string; changed?: boolean }>("file/save", { path, text: h.model.getValue(undefined, true), rev: h.rev });
    if (r.changed && anyway) r = await this.#post("file/save", { path, text: h.model.getValue(undefined, true), rev: r.rev });
    if (r.changed) {
      t.state = r.rev ? "changed" : "gone";
      t.asks = false;
      return false;
    }
    h.rev = t.rev = r.rev;
    h.saved = version;
    t.state = "";
    this.#mark(path);
    this.#saved();
    return true;
  }

  /** Takes the file as it is on disk. What was typed can still be brought back with undo. */
  async load(path: string) {
    const f = await this.#post<TextFile>("file", { path });
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (!t || !h) return;
    if (f.no) {
      t.rev = f.rev;
      if (!f.rev) t.state = "gone";
      else t.no = f.no;
      return;
    }
    t.no = "";
    (await import("./editor.ts")).replace(h.model, f.text);
    h.rev = t.rev = f.rev;
    h.saved = h.model.getAlternativeVersionId();
    t.state = "";
    this.#mark(path);
  }

  /** Looks whether open files changed elsewhere: by an agent, git or another editor. */
  async check() {
    if (this.#checking || !this.tabs.length) return;
    this.#checking = true;
    try {
      const before = new Map([...this.#held].map(([p, h]) => [p, h.rev]));
      const now = await this.#post<Record<string, string>>("file/revs", { paths: [...before.keys()] });
      for (const [p, rev] of Object.entries(now)) {
        const t = this.tabs.find((x) => x.path === p);
        const h = this.#held.get(p);
        // A save of this window may have come in between.
        if (!t || !h || h.rev !== before.get(p)) continue;
        if (rev === h.rev) t.state = "";
        else if (!rev) t.state = "gone";
        else if (t.dirty) t.state = "changed";
        else await this.load(p);
      }
    } finally {
      this.#checking = false;
    }
  }

  close(path: string, anyway = false) {
    const i = this.tabs.findIndex((t) => t.path === path);
    if (i < 0) return;
    if (this.tabs[i].dirty && !anyway) {
      this.path = path;
      this.tabs[i].asks = true;
      return;
    }
    this.tabs.splice(i, 1);
    if (this.path === path) this.path = (this.tabs[i] ?? this.tabs[i - 1])?.path ?? "";
    if (!this.tabs.length) this.shown = false;
    this.#held.get(path)?.model.dispose();
    this.#held.delete(path);
  }

  /** Another project is open. */
  clear() {
    for (const t of [...this.tabs]) this.close(t.path, true);
  }

  async create(path: string) {
    const r = await this.#post<{ changed?: boolean }>("file/save", { path, text: "", rev: "" });
    await this.open(path);
    return !r.changed;
  }
}
