import { call } from "./api.ts";
import { change, lineOf, read, usual, type Value, type Values } from "./settings.ts";

interface File { text: string; path: string; rev: string }

/** settings.json, and what it says. It is read again when weft comes to the front, as another editor can change it too. */
export class Settings {
  now = $state.raw<Values>({ ...usual });
  text = $state("");
  path = $state("");
  own = $state.raw(new Set<string>());
  troubles = $state.raw<{ line: number; from: number; to: number; says: string }[]>([]);
  /** The file has a mistake that keeps weft from reading any of it. What counted before still counts. */
  broken = $state(false);
  #rev = "";
  #saved = "";
  #row: Promise<unknown> = Promise.resolve();

  /** One after the other: each saving starts from what the one before left. */
  #next<T>(fn: () => Promise<T>): Promise<T> {
    const p = this.#row.then(fn, fn);
    this.#row = p.catch(() => {});
    return p;
  }
  #take(f: File) {
    this.path = f.path;
    this.#rev = f.rev;
    this.#saved = f.text;
    this.#show(f.text);
  }
  #show(text: string) {
    this.text = text;
    const r = read(text);
    this.broken = !r.values;
    this.troubles = r.troubles.map((t) => ({ ...t, line: lineOf(text, t.from) }));
    if (!r.values) return;
    this.own = r.own;
    if (JSON.stringify(r.values) !== JSON.stringify(this.now)) this.now = r.values;
  }
  load() {
    return this.#next(async () => {
      if (this.text !== this.#saved) return; // what the person types right now is newer
      const f = await call<File>("GET", "/live/settings");
      if (f.rev !== this.#rev || !this.path) this.#take(f);
    });
  }
  /** Saves the text as it is typed, also while it is not right yet: nothing typed is lost. */
  write(text: string) {
    this.#show(text);
    return this.#next(async () => {
      if (text !== this.text || text === this.#saved) return; // a newer one waits
      await this.#save(text);
    });
  }
  set(id: string, value: Value | undefined) {
    return this.#next(async () => {
      if (this.broken) throw new Error("settings.json has a mistake. Mend that first, so that nothing in it is lost.");
      const text = change(this.text, id, value);
      if (text === this.text) return;
      this.#show(text);
      await this.#save(text);
    });
  }
  async #save(text: string) {
    try {
      const f = await call<File>("POST", "/live/settings", { text, was: this.#rev });
      this.#rev = f.rev;
      this.#saved = text;
    } catch (e) {
      // What another program wrote counts, and is shown.
      const f = await call<File>("GET", "/live/settings").catch(() => null);
      if (f && f.rev !== this.#rev) this.#take(f);
      throw e;
    }
  }
}
export const settings = new Settings();
