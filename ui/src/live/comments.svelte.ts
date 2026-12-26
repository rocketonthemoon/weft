// Comments that the person leaves on places of the pages. They are weft's, not the project's.
import { call } from "./api.ts";

export interface Spot { place: number[]; tag: string; label: string; text: string; fx: number; fy: number; x: number; y: number }
export interface Comment { id: number; page: string; spot: Spot; text: string; made: number; solved: boolean; by?: string; asked?: { agent: string; thread: string; when: number } }

export class Comments {
  list = $state.raw<Comment[]>([]);
  placing = $state(false); // the next click on a page is the place of a new one
  open = $state(0); // the comment that is shown at its pin
  fresh = $state<{ frame: string; page: string; spot: Spot; x: number; y: number; text: string } | null>(null); // being written
  unsent = ""; // typed for a new one, and not used
  at = $state<Record<string, { id: number; x: number; y: number }[]>>({}); // where the pins are, by frame
  readonly todo = $derived(this.list.filter((c) => !c.solved));
  readonly solved = $derived(this.list.filter((c) => c.solved).reverse());
  #project: () => number;

  constructor(project: () => number) { this.#project = project; }
  #turn: Promise<unknown> = Promise.resolve();
  /** One after the other: each answer is the whole list, so an older one must not come last. */
  #post(what: string, body: object) {
    const mine = this.#turn.catch(() => {}).then(() => this.#send(what, body));
    this.#turn = mine;
    return mine;
  }
  async #send(what: string, body: object) {
    const project = this.#project();
    const list = await call<Comment[]>("POST", `/live/comments${what}?project=${project}`, body);
    if (project === this.#project()) this.list = list;
  }
  read() {
    this.list = [];
    this.at = {};
    this.open = 0;
    this.placing = false;
    this.fresh = null;
    this.unsent = "";
    return this.#project() ? this.#post("", {}) : Promise.resolve();
  }
  /** The number of a comment, as its pin shows it. */
  number = (id: number) => this.list.findIndex((c) => c.id === id) + 1;
  async add() {
    const f = this.fresh;
    if (!f?.text.trim()) return;
    await this.#post("/save", { page: f.page, spot: f.spot, text: f.text });
    this.fresh = null;
    return this.list.reduce((n, c) => Math.max(n, c.id), 0);
  }
  /** The new one is not made now. What was typed is there for the next one. */
  leave() {
    if (this.fresh) this.unsent = this.fresh.text;
    this.fresh = null;
  }
  /** A comment of an agent, or one that it dealt with. What the person has open stays. */
  put = (c: Partial<Comment>) => this.#post("/save", c);
  save = (c: Comment, change: Partial<Pick<Comment, "text" | "solved" | "asked">>) => this.#post("/save", { ...c, ...change });
  remove = (c: Comment) => this.#post("/remove", { id: c.id });
}
