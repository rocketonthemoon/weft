// The files that are open in weft. What is typed stays in the window until it is saved, and is never lost to a change made elsewhere.
import { call } from "./api.ts";
import type { KeptTab } from "./drafts.svelte.ts";
import type { Model, ViewState } from "./editor.ts";
import type { Change } from "./history.ts";
import { pictureAddress } from "./pictures.ts";

export interface TextFile { path: string; text: string; rev: string; no?: string }
export interface Tab { path: string; dirty: boolean; state: "" | "changed" | "gone"; no: string; asks: boolean; rev: string; mixed: "" | "CRLF" | "LF"; past?: boolean /* its versions show, instead of its text */ }
interface Held { model: Model; rev: string; saved: number; view: ViewState }

/** The line ending that every line gets on saving, if the file has several kinds now. */
function mixed(text: string, eol: string) {
  const crlf = eol === "\r\n";
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c === 13) { // \r
      const next = text.charCodeAt(i + 1);
      if (next === 10) {
        if (!crlf) return "LF";
        i++;
      } else {
        return crlf ? "CRLF" : "LF";
      }
    } else if (c === 10) { // \n
      if (crlf) return "CRLF";
    }
  }
  return "";
}

export class Code {
  tabs = $state<Tab[]>([]);
  path = $state("");
  shown = $state(false); // the panel
  line = $state.raw<{ path: string; line: number } | null>(null); // a place to go to
  readonly tab = $derived(this.tabs.find((t) => t.path === this.path));
  typed = $state(0); // grows with every change of a text
  readonly dirty = $derived(this.tabs.filter((t) => t.dirty));

  #project: () => number;
  #saved: (path: string, syncError?: string) => void;
  #held = new Map<string, Held>();
  #saving = new Map<string, Promise<boolean>>();
  #dropping = new Map<string, Promise<void>>();
  #checking = false;
  #waiting: KeptTab[] = []; // typed the last time, into files that could not be opened
  #closed: string[] = []; // recently closed tabs (LIFO, deduped, capped at 20)

  #auto: () => { how: string; delay: number };
  #failed: (e: unknown) => void;
  #soon = new Map<string, number>();

  constructor(on: { project: () => number; saved: (path: string, syncError?: string) => void; auto: () => { how: string; delay: number }; failed: (e: unknown) => void }) {
    this.#auto = on.auto;
    this.#failed = on.failed;
    this.#project = on.project;
    this.#saved = on.saved;
    let timer = 0;
    const sync = () => {
      if (document.hidden) { clearInterval(timer); timer = 0; }
      else if (!timer) { timer = window.setInterval(() => { this.check().catch(() => {}); }, 1500); this.check().catch(() => {}); }
    };
    document.addEventListener("visibilitychange", sync);
    addEventListener("focus", () => { if (!document.hidden) this.check().catch(() => {}); });
    sync();
  }

  #post = <T>(what: string, body: object) => call<T>("POST", `/live/${what}?project=${this.#project()}`, body);
  tree = (path: string) => this.#post<{ name: string; dir?: boolean; ignored?: boolean }[]>("tree", { path });
  past = <T>(what: string, body: object) => this.#post<T>(what, body);
  held = (path: string) => this.#held.get(path);
  address = (path: string, rev: string) => pictureAddress(this.#project(), { path, rev, size: 0 });

  async open(path: string, line = 0) {
    await this.#dropping.get(path)?.catch(() => {}); // it is about to close: then it is opened anew
    const name = await this.#tab(path);
    if (!name) return;
    this.#closed = this.#closed.filter((p) => p !== name);
    this.path = name;
    this.shown = true;
    if (line) {
      this.line = { path: name, line };
      this.tab!.past = false;
    }
  }

  /** Makes a tab for a file, if there is none. It returns "" if another project was opened meanwhile. */
  async #tab(path: string) {
    if (this.tabs.some((t) => t.path === path)) return path;
    const project = this.#project();
    const [f, editor] = await Promise.all([this.#post<TextFile>("file", { path }), import("./editor.ts")]);
    if (project !== this.#project()) return "";
    if (!this.tabs.some((t) => t.path === f.path)) {
      const model = editor.makeModel(f.path, f.text);
      const h: Held = { model, rev: f.rev, saved: model.getAlternativeVersionId(), view: null };
      model.onDidChangeContent(() => { this.typed++; this.#mark(f.path); this.#later(f.path); });
      this.#held.set(f.path, h);
      this.tabs.push({ path: f.path, dirty: false, state: "", no: f.no ?? "", asks: false, rev: f.rev, mixed: mixed(f.text, model.getEOL()) });
    }
    return f.path;
  }

  /** What is open, with the text of what is not saved. */
  get kept(): KeptTab[] {
    const open = this.tabs.map((t) => {
      const h = this.#held.get(t.path);
      return t.dirty && h ? { path: t.path, rev: h.rev, text: h.model.getValue(undefined, true) } : { path: t.path };
    });
    return [...open, ...this.#waiting.filter((w) => !open.some((t) => t.path === w.path))];
  }

  /** Opens what was open the last time. Text that was not saved is there again, and still not saved. */
  async restore(tabs: KeptTab[], path: string, shown: boolean) {
    for (const k of tabs) {
      try {
        if (!(await this.#tab(k.path))) return;
      } catch {
        if (k.text !== undefined) this.#waiting.push(k); // for the next time
        continue;
      }
      const t = this.tabs.find((x) => x.path === k.path);
      const h = this.#held.get(k.path);
      if (!t || !h) continue;
      if (k.text === undefined) {
        if (t.no && !t.rev) this.close(k.path, true, false);
        continue;
      }
      t.no = "";
      (await import("./editor.ts")).replace(h.model, k.text);
      if (h.rev !== k.rev) {
        t.state = h.rev ? "changed" : "gone";
        h.rev = k.rev ?? ""; // of the file that it was typed into
        h.saved = -1;
      }
      this.#mark(k.path);
    }
    if (!this.path) { // unless the person has opened something already
      this.path = this.tabs.some((t) => t.path === path) ? path : (this.tabs[0]?.path ?? "");
      this.shown = shown && !!this.tabs.length;
    }
    if (this.#waiting.length) throw new Error(`${this.#waiting.map((w) => w.path).join(", ")} can't be opened now. What you typed there is still kept, and comes back when you open this folder again.`);
  }

  /** Saves by itself, if the person wants that. Never over a change from elsewhere: then they decide. */
  async #own(path: string) {
    const t = this.tabs.find((x) => x.path === path);
    if (!t?.dirty || t.state || t.no || t.asks) return !t?.dirty;
    try { return await this.save(path); } catch (e) { this.#failed(e); return false; }
  }
  #later(path: string) {
    const { how, delay } = this.#auto();
    clearTimeout(this.#soon.get(path));
    if (how === "afterDelay") this.#soon.set(path, window.setTimeout(() => { this.#soon.delete(path); this.#own(path); }, delay));
  }
  /** The person leaves a file, or weft. */
  left(what: "file" | "window", path = "") {
    const { how } = this.#auto();
    if (how === "onFocusChange" || how === "onWindowChange" && what === "window") for (const t of this.dirty) if (!path || t.path === path) this.#own(t.path);
  }
  /** The person chose when files are saved. */
  chose() { for (const t of this.dirty) this.#later(t.path); }

  #mark(path: string) {
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (t && h) t.dirty = h.model.getAlternativeVersionId() !== h.saved;
  }

  /** Writes a file. If it changed elsewhere meanwhile, nothing is written and the person decides. */
  save(path = this.path, anyway = false): Promise<boolean> {
    // One after the other: a second one, sent before the first is answered, would take that for a change by someone else.
    const now = (this.#saving.get(path) ?? Promise.resolve(true)).catch(() => {}).then(() => this.#save(path, anyway));
    this.#saving.set(path, now);
    const done = () => { if (this.#saving.get(path) === now) this.#saving.delete(path); };
    now.then(done, done);
    return now;
  }
  async #save(path: string, anyway: boolean) {
    const project = this.#project();
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (!t || !h || t.no) return false;
    if (!t.dirty && !anyway) return true;
    const version = h.model.getAlternativeVersionId();
    let r = await this.#post<{ rev: string; changed?: boolean; syncError?: string }>("file/save", { path, text: h.model.getValue(undefined, true), rev: h.rev });
    if (project !== this.#project() || this.#held.get(path) !== h) return false;
    if (r.changed && anyway) {
      r = await this.#post<{ rev: string; changed?: boolean; syncError?: string }>("file/save", { path, text: h.model.getValue(undefined, true), rev: r.rev });
      if (project !== this.#project() || this.#held.get(path) !== h) return false;
    }
    if (r.changed) {
      t.state = r.rev ? "changed" : "gone";
      t.asks = false;
      return false;
    }
    h.rev = t.rev = r.rev;
    t.mixed = "";
    h.saved = version;
    t.state = "";
    this.#mark(path);
    this.#saved(path, r.syncError);
    return true;
  }

  /** Takes the file as it is on disk. What was typed can still be brought back with undo. */
  async load(path: string) {
    const project = this.#project();
    const orig = this.#held.get(path);
    const typed = orig?.model.getAlternativeVersionId();
    const f = await this.#post<TextFile>("file", { path });
    if (project !== this.#project()) return;
    const t = this.tabs.find((x) => x.path === path);
    const h = this.#held.get(path);
    if (!t || !h || (orig && h !== orig)) return;
    if (h.model.getAlternativeVersionId() !== typed) return void (t.state = f.rev ? "changed" : "gone"); // typed meanwhile: the person decides
    if (f.no) {
      t.rev = f.rev;
      if (!f.rev) t.state = "gone";
      else t.no = f.no;
      return;
    }
    t.no = "";
    const { replace, endings } = await import("./editor.ts");
    if (project !== this.#project() || this.#held.get(path) !== h) return;
    endings(h.model, f.text);
    replace(h.model, f.text);
    h.rev = t.rev = f.rev;
    t.mixed = mixed(f.text, h.model.getEOL());
    h.saved = h.model.getAlternativeVersionId();
    t.state = "";
    this.#mark(path);
  }

  /** The person gives up what they typed. It goes into the history first. */
  async take(path: string) {
    const project = this.#project();
    const h = this.#held.get(path);
    if (h) await this.#post("history/draft", { path, text: h.model.getValue(undefined, true) });
    if (project !== this.#project()) return;
    await this.load(path);
  }

  /** What is different between the file and what the person typed. */
  compare = (path: string) => this.#post<Change>("file/compare", { path, text: this.#held.get(path)?.model.getValue(undefined, true) ?? "" });

  /** Renames a file or folder. Open files go along, with what is not saved in them. */
  async move(from: string, to: string) {
    const r = await this.#post<{ op: number; files: number }>("file/move", { from, to });
    await this.moved(from, to);
    return r;
  }
  async moved(from: string, to: string) {
    await this.movedMany([{ from, to }]);
  }
  async movedMany(pairs: { from: string; to: string }[]) {
    if (!pairs.length) return;
    const [was, shown] = [this.path, this.shown];
    const mapPath = (p: string) => {
      for (const { from, to } of pairs) {
        if (p === from) return to;
        if (p.startsWith(`${from}/`)) return to + p.slice(from.length);
      }
      return p;
    };
    const order = this.tabs.map((t) => mapPath(t.path));
    const list = this.kept.filter((t) => mapPath(t.path) !== t.path && this.#held.has(t.path));
    if (list.length) {
      for (const t of list) this.close(t.path, true, false);
      await this.restore(list.map((t) => ({ ...t, path: mapPath(t.path) })), "", shown);
      const rank = new Map(order.map((p, i) => [p, i]));
      this.tabs.sort((a, b) => (rank.get(a.path) ?? Number.MAX_SAFE_INTEGER) - (rank.get(b.path) ?? Number.MAX_SAFE_INTEGER));
    }
    this.#closed = this.#closed.map(mapPath);
    const nextPath = mapPath(was);
    if (this.tabs.some((t) => t.path === nextPath)) this.path = nextPath;
    this.shown = shown && !!this.tabs.length;
  }
  /** Moves several files or folders into a destination folder. Open files and unsaved drafts follow. */
  async moveMany(paths: string[], toDir: string): Promise<{ moved: { from: string; to: string }[]; id?: number }> {
    const project = this.#project();
    const r = await this.#post<{ moved?: { from: string; to: string }[]; id?: number }>("file/move-batch", { project, paths, to: toDir });
    if (project !== this.#project()) return { moved: [] };
    const moved = r.moved ?? [];
    if (moved.length) await this.movedMany(moved);
    return { moved, id: r.id };
  }
  /** Deletes a file or folder. A file with text that is not saved stays open. */
  async remove(path: string) {
    const r = await this.#post<{ op: number; files: number }>("file/remove", { path });
    for (const t of [...this.tabs]) if (t.path === path || t.path.startsWith(`${path}/`)) { if (t.dirty) t.state = "gone"; else this.close(t.path, true, false); }
    this.#closed = this.#closed.filter((p) => p !== path && !p.startsWith(`${path}/`));
    return r;
  }
  /** Deletes several files or folders in one atomic undoable operation. */
  async removeMany(paths: string[]): Promise<{ removed: string[]; id?: number }> {
    const project = this.#project();
    const r = await this.#post<{ removed?: string[]; id?: number }>("file/remove-batch", { project, paths });
    if (project !== this.#project()) return { removed: [] };
    const removed = r.removed ?? [];
    for (const path of removed) {
      for (const t of [...this.tabs]) if (t.path === path || t.path.startsWith(`${path}/`)) { if (t.dirty) t.state = "gone"; else this.close(t.path, true, false); }
      this.#closed = this.#closed.filter((p) => p !== path && !p.startsWith(`${path}/`));
    }
    return { removed, id: r.id };
  }
  /** Creates a folder (and missing parents). */
  async mkdir(path: string): Promise<boolean> {
    const project = this.#project();
    const r = await this.#post<{ path?: string }>("file/mkdir", { project, path });
    if (project !== this.#project()) return false;
    return !!r.path;
  }
  /** Duplicates a file or folder. Opens the duplicated file when it is not a folder. */
  async duplicate(path: string, isDir = false): Promise<string | null> {
    const project = this.#project();
    const r = await this.#post<{ path?: string; id?: number }>("file/copy", { project, path });
    if (project !== this.#project() || !r.path) return null;
    if (!isDir) await this.open(r.path);
    return r.path;
  }

  /** Looks whether open files changed elsewhere: by an agent, git or another editor. */
  async check() {
    if (this.#checking || !this.tabs.length) return;
    const project = this.#project();
    this.#checking = true;
    try {
      const before = new Map([...this.#held].map(([p, h]) => [p, h.rev]));
      const now = await this.#post<Record<string, string>>("file/revs", { paths: [...before.keys()] });
      if (project !== this.#project()) return;
      for (const [p, rev] of Object.entries(now)) {
        if (project !== this.#project()) return;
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

  #rememberClosed(path: string) {
    this.#closed = [path, ...this.#closed.filter((p) => p !== path)].slice(0, 20);
  }

  async reopenClosed(): Promise<string | null> {
    const project = this.#project();
    while (this.#closed.length) {
      const path = this.#closed.shift()!;
      if (this.tabs.some((t) => t.path === path)) continue;
      try {
        await this.open(path);
        if (project !== this.#project()) return null;
        if (this.tabs.some((t) => t.path === path)) return path;
      } catch {
        // file may no longer exist; try the next closed tab
      }
    }
    return null;
  }

  reorderTab(fromPath: string, toPath: string, after = false) {
    if (fromPath === toPath) return;
    const from = this.tabs.findIndex((t) => t.path === fromPath);
    const to = this.tabs.findIndex((t) => t.path === toPath);
    if (from < 0 || to < 0) return;
    const [tab] = this.tabs.splice(from, 1);
    const target = this.tabs.findIndex((t) => t.path === toPath);
    this.tabs.splice(after ? target + 1 : target, 0, tab);
  }

  closeOthers(path: string) {
    for (const t of [...this.tabs]) if (t.path !== path) this.close(t.path);
  }

  closeRight(path: string) {
    const i = this.tabs.findIndex((t) => t.path === path);
    if (i < 0) return;
    for (const t of this.tabs.slice(i + 1)) this.close(t.path);
  }

  closeAll() {
    for (const t of [...this.tabs]) this.close(t.path);
  }

  close(path: string, anyway = false, record = true) {
    const i = this.tabs.findIndex((t) => t.path === path);
    if (i < 0) return;
    if (this.tabs[i].dirty && !anyway) {
      if (["afterDelay", "onFocusChange"].includes(this.#auto().how) && !this.tabs[i].state && !this.tabs[i].no && !this.tabs[i].asks) {
        const project = this.#project();
        const held = this.#held.get(path);
        this.#own(path).then((ok) => {
          if (project !== this.#project() || this.#held.get(path) !== held) return;
          const t = this.tabs.find((x) => x.path === path);
          if (t && ok && !t.dirty) this.close(path);
          else if (t) t.asks = true;
        });
        return;
      }
      this.path = path;
      this.tabs[i].asks = true;
      return;
    }
    this.tabs.splice(i, 1);
    if (record) this.#rememberClosed(path);
    if (this.path === path) this.path = (this.tabs[i] ?? this.tabs[i - 1])?.path ?? "";
    if (!this.tabs.length) this.shown = false;
    clearTimeout(this.#soon.get(path));
    this.#soon.delete(path);
    this.#held.get(path)?.model.dispose();
    this.#held.delete(path);
  }

  /** Closes a file without saving. What was typed goes into its history, in case that was a mistake. */
  drop(path: string): Promise<void> {
    const project = this.#project();
    const h = this.#held.get(path);
    const now = this.#dropping.get(path) ?? (async () => {
      if (h) await this.#post("history/draft", { path, text: h.model.getValue(undefined, true) });
      if (project !== this.#project() || (h && this.#held.get(path) !== h)) return;
      this.close(path, true);
    })().finally(() => { if (this.#dropping.get(path) === now) this.#dropping.delete(path); });
    this.#dropping.set(path, now);
    return now;
  }

  /** Another project is open. */
  clear() {
    for (const t of [...this.tabs]) this.close(t.path, true, false);
    this.line = null;
    this.#waiting = [];
    this.#closed = [];
  }

  async create(path: string) {
    const project = this.#project();
    const r = await this.#post<{ changed?: boolean; syncError?: string }>("file/save", { path, text: "", rev: "" });
    if (project !== this.#project()) return false;
    if (r.syncError) this.#saved(path, r.syncError);
    await this.open(path);
    return !r.changed;
  }
}
