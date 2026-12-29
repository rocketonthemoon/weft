// Looks for text in the project's files and on the pages of the canvas, and replaces it in the files.
import { call } from "./api.ts";

export interface Query { text: string; case: boolean; word: boolean; regex: boolean }
export interface Hit { line: number; n: number; before: string; text: string; after: string }
export interface Found { path: string; rev: string; count: number; hits: Hit[] }
export interface OnPage { frame: string; path: string; count: number; hits: { id: number; before: string; text: string; after: string }[] }
interface Answer { files: Found[]; count: number; more: boolean }
interface Finder { project: () => number; pages: (q: Query) => Promise<OnPage[]>; unsaved: () => string[]; wrote: () => void }

export class Search {
  query = $state<Query>({ text: "", case: false, word: false, regex: false });
  with = $state("");
  replacing = $state(false); // the second field is open
  files = $state.raw<Found[]>([]);
  pages = $state.raw<OnPage[]>([]);
  count = $state(0);
  more = $state(false);
  asked = $state(""); // what the results are for
  paged = $state(""); // the same for those on the pages, which can come later
  busy = $state(false); // looks
  writing = $state(false);
  problem = $state("");
  done = $state(""); // what was replaced, while it can be taken back
  selfLook = 0; // bumped when replace/undo refreshes results directly
  #turn = 0;
  #on: Finder;

  constructor(on: Finder) { this.#on = on; }
  get project() { return this.#on.project(); }
  #post = <T>(what: string, body: object) => call<T>("POST", `/live/${what}?project=${this.#on.project()}`, body);
  readonly now = $derived(JSON.stringify(this.query));

  async look() {
    const turn = ++this.#turn;
    const q = $state.snapshot(this.query);
    const now = JSON.stringify(q);
    if (q.text.length < 2) {
      this.files = [];
      this.pages = [];
      this.count = 0;
      this.more = this.busy = false;
      this.asked = this.paged = this.problem = "";
      return;
    }
    this.busy = true;
    try {
      // A page that loads or is busy takes seconds to answer, or never does. The files don't wait for it.
      const pages = q.regex ? Promise.resolve([]) : this.#on.pages(q).catch(() => []);
      const a = await this.#post<Answer>("search", q);
      if (turn !== this.#turn) return;
      this.files = a.files;
      this.count = a.count;
      this.more = a.more;
      this.asked = now;
      this.problem = "";
      if (this.paged !== now) this.pages = [];
      const found = await pages;
      if (turn !== this.#turn) return;
      this.pages = found;
      this.paged = now;
    } catch (e) {
      if (turn !== this.#turn) return;
      this.problem = (e as Error).message;
      this.files = [];
      this.pages = [];
      this.asked = this.paged = "";
    } finally {
      if (turn === this.#turn) this.busy = false;
    }
  }

  /** Replaces in the given files, or one hit in one file. */
  async replace(files: Found[], only?: number) {
    const unsaved = files.map((f) => f.path).filter((p) => this.#on.unsaved().includes(p));
    if (unsaved.length) throw Object.assign(new Error(`Save ${unsaved.join(", ")} first. ${unsaved.length === 1 ? "It has" : "They have"} text that is only in the editor.`), { unsaved });
    this.writing = true;
    try {
      const r = await this.#post<{ count: number; files: number }>("replace", { query: this.query, with: this.with, only, files: files.map(({ path, rev }) => ({ path, rev })) });
      this.done = `${this.with ? "Replaced" : "Deleted"} ${r.count} in ${r.files === 1 ? "1 file" : `${r.files} files`}.`;
    } finally {
      this.writing = false;
      this.selfLook++;
      this.#on.wrote();
      await this.look();
    }
  }

  /** Takes the last replacement back. Gives the files that changed since and were left alone. */
  async undo() {
    this.writing = true;
    let left: string[];
    try {
      left = await this.#post<string[]>("unwrite", {});
      this.done = "";
    } finally {
      this.writing = false;
    }
    this.selfLook++;
    this.#on.wrote();
    await this.look();
    return left;
  }
}
