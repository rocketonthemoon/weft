// What the person typed and did not save goes to the shell a moment after they stop typing, and once more when the window closes.
import { shell } from "./api.ts";
import type { Request } from "./agents.svelte.ts";

export interface KeptTab { path: string; text?: string; rev?: string } // text and rev only if it is not saved
export interface Kept { tabs: KeptTab[]; path: string; shown: boolean; draft: Request | null; thread?: string; others?: Record<string, Request> }

const soon = 400;
const most = 2000;

export class Drafts {
  problem = $state(""); // why it can't be kept
  #folder = "";
  #get: () => Kept;
  #timer = 0;
  #since = 0;
  #last = "";

  constructor(get: () => Kept) { this.#get = get; }

  /** Reads what was kept of a folder. From now on nothing is kept until begin. */
  read = async (folder: string) => ((await shell?.readDraft(folder)) ?? null) as Kept | null;
  begin(folder: string) {
    this.#folder = folder;
    this.#last = "";
    this.touch();
  }

  /** Something changed. */
  touch() {
    if (!this.#folder || !shell) return;
    clearTimeout(this.#timer);
    this.#since ||= Date.now();
    this.#timer = window.setTimeout(() => { this.#write().catch(() => {}); }, Math.max(0, Math.min(soon, this.#since + most - Date.now())));
  }

  #text() {
    const k = this.#get();
    const empty = !k.draft || (!k.draft.text.trim() && !k.draft.more?.trim() && !k.draft.images.length && !k.draft.about && !k.draft.marks.length && !k.draft.files.length);
    return k.tabs.length || !empty || Object.keys(k.others ?? {}).length ? JSON.stringify({ ...k, draft: empty ? null : k.draft }) : "";
  }

  async #write() {
    this.#since = 0;
    const folder = this.#folder;
    const text = this.#text();
    if (!folder || text === this.#last || !shell) return;
    try {
      await shell.keepDraft(folder, text);
      if (folder !== this.#folder) return;
      this.#last = text;
      this.problem = "";
    } catch (e) {
      if (folder !== this.#folder) return;
      this.problem = "weft can't keep what you did not save, so save it yourself: " + (/ENOSPC/.test(String(e)) ? "the disk is full." : "its own folder can't be written.");
      throw e;
    }
  }

  /** The window or the project closes. False if something would be lost. */
  now(): boolean {
    clearTimeout(this.#timer);
    this.#since = 0;
    if (!this.#folder || !shell) return !this.#get().tabs.some((t) => t.text !== undefined);
    const text = this.#text();
    const ok = shell.keepDraftNow(this.#folder, text === this.#last ? null : text); // null: it is kept already
    if (ok) this.#last = text;
    return ok;
  }

  /** The folder is not open any more: what comes now is not its. */
  end() {
    if (this.#folder) this.now();
    clearTimeout(this.#timer);
    this.#folder = "";
  }
}
