// The element that the person chose on a page: what it is, where it comes from, and changes to its style.
import { call, shell, type Box, type Rect } from "./api.ts";

export interface Place { sure: "exact" | "likely" | "unknown"; file?: string; line?: number; col?: number; name?: string; also?: number }
export interface Layer { id: number; up: number; label: string; text: string; place: number[]; from: Place }
interface Rule { inline: boolean; selector: string; media: string[]; declared: string; others: number }
export interface Look { values: Record<string, string>; rules: Record<string, Rule | null>; rem: number; layout: { display: string; text: boolean } }
export interface Colour { name: string; value: string }
interface Want { property: string; value: string; variable: string }

/** What happened to the last change. */
export type Saving = { state: "saving" } | { state: "saved"; file: string; line: number; note?: string } | { state: "asks"; want: Want; was: string; why: string; others: number };

export const properties = ["width", "height", "border-radius", "gap", "padding", "font-size", "font-weight", "color", "text-align", "background-color", "border-width", "border-color", "border-style"];

const key = (p: Place) => (p.sure !== "unknown" && p.file ? `${p.file}:${p.line}:${p.col}` : "");

export class Design {
  frame = $state(""); // whose layers these are
  layers = $state.raw<Layer[]>([]);
  id = $state(0);
  scope = $state<"all" | "one">("all");
  look = $state.raw<Look | null>(null);
  boxes = $state.raw<Box[]>([]);
  over = $state.raw<{ frame: string; id: number; label: string; box: Rect } | null>(null);
  colours = $state.raw<Colour[]>([]);
  saving = $state.raw<Saving | null>(null);
  edits = $state.raw<{ id: number; property: string }[]>([]);

  readonly layer = $derived(this.layers.find((l) => l.id === this.id));
  /** Every element on the page that the same line of code made, this one included. */
  readonly same = $derived.by(() => {
    const k = this.layer && key(this.layer.from);
    return k ? this.layers.filter((l) => key(l.from) === k).map((l) => l.id) : this.id ? [this.id] : [];
  });

  #project: () => number;
  #page: (frame: string) => string;
  #others: () => string[];
  #refresh: (anyway?: boolean) => void;
  #expect: { property: string; was: string } | null = null; // a page that loads again must not look like this any more
  #turn = 0;
  #way: number[] = [];
  #on = ""; // the page of the chosen element
  #label = "";
  #lost = 0; // since when the chosen element is missing
  #seen = "";
  #resets = 0;
  #queue: Promise<unknown> = Promise.resolve();

  /** The window tells which project is open, which page a frame shows, which frames there are, and how pages load again. */
  constructor(on: { project: () => number; page: (frame: string) => string; frames: () => string[]; refresh: (anyway?: boolean) => void }) {
    this.#project = on.project;
    this.#page = on.page;
    this.#others = on.frames;
    this.#refresh = on.refresh;
  }

  #ask = <T>(what: string, ...args: unknown[]) => shell?.ask(this.frame, what, ...args) as Promise<T | null>;
  #post = <T>(path: string, body: object) => call<T>("POST", `${path}?project=${this.#project()}`, body);

  /** Reads what is on a page, and where in the code each part comes from. */
  async survey(frame: string, again = true) {
    const turn = ++this.#turn;
    const list = (await shell?.ask(frame, "layers")) as Omit<Layer, "from">[] | null;
    if (turn !== this.#turn) return;
    // The page tells of every small change. Only other elements are worth looking for in the code.
    const seen = frame + JSON.stringify(list?.map((l) => [l.id, l.text]));
    if (!again && seen === this.#seen && !this.#lost) return;
    let places: Place[] = [];
    if (list?.length && this.#project()) {
      const t = await shell?.trace(frame, list.map((l) => l.place));
      if (t) places = await this.#post<Place[]>("/live/source", { page: this.#page(frame), nodes: t.nodes, ask: t.ask }).catch(() => []);
    }
    if (turn !== this.#turn) return;
    // A page that loads again is a new frame. What was chosen on it is looked for there.
    const reloaded = this.id && frame !== this.frame && !this.#others().includes(this.frame) && this.#page(frame) === this.#on;
    if (frame !== this.frame && !reloaded) this.none();
    if (this.id && !list?.length) {
      this.frame = frame;
      return this.#again();
    }
    this.#seen = seen;
    this.frame = frame;
    this.layers = (list ?? []).map((l, i) => ({ ...l, from: places[i] ?? { sure: "unknown" } }));
    if (this.id && !this.layer) await this.#again();
    else if (this.id) this.#mark();
  }

  async choose(frame: string, id: number) {
    const known = () => frame === this.frame && this.layers.some((l) => l.id === id);
    // Another survey that starts meanwhile takes the place of this one.
    for (let i = 0; i < 5 && !known(); i++) {
      if (i) await new Promise((ok) => setTimeout(ok, 150));
      if (!known()) await this.survey(frame);
    }
    if (!known()) return;
    if (id !== this.id) {
      this.scope = "all";
      this.saving = null;
      this.edits = [];
      this.look = null;
    }
    this.id = id;
    this.#way = this.layer!.place;
    this.#label = this.layer!.label;
    this.#on = this.#page(frame);
    this.#lost = 0;
    this.over = null;
    this.#mark();
    this.#ask("show", id);
    await this.#read();
    this.colours = (await this.#ask<Colour[]>("colours")) ?? [];
  }

  none() {
    if (this.id) this.#ask("choose", []);
    this.id = 0;
    this.#lost = 0;
    this.boxes = [];
    this.look = null;
    this.saving = null;
    this.edits = [];
  }

  /** The page of the chosen element loaded again, or a framework drew it anew. */
  async #again() {
    if (this.#page(this.frame) !== this.#on) return this.none();
    const id = await this.#ask<number>("at", this.#way);
    if (id && this.layers.some((l) => l.id === id && l.label === this.#label)) {
      this.id = id;
      this.#lost = 0;
      this.#mark();
      await this.#read();
      this.#check();
    } else {
      // Some apps need a moment until everything is there again.
      this.boxes = [];
      this.#lost ||= Date.now();
      if (Date.now() - this.#lost > 5000) this.none();
      else setTimeout(() => { if (this.#lost) this.survey(this.frame); }, 600);
    }
  }

  #mark = () => this.#ask("choose", [this.id, ...this.same.filter((n) => n !== this.id)]);

  async #read() {
    const id = this.id;
    const look = await this.#ask<Look>("style", id, properties, this.same);
    if (id === this.id) this.look = look;
  }

  get #meant() {
    return this.scope === "all" ? [this.id, ...this.same.filter((n) => n !== this.id)] : [this.id];
  }

  /** Shows a value on the page only. */
  try(property: string, value: string, variable = "") {
    this.#ask("try", this.#meant, property, variable ? `var(${variable})` : value);
  }

  /** Shows a value and writes it into the code. */
  save(property: string, value: string, variable = "", wide = false) {
    const id = this.id;
    this.#queue = this.#queue.then(() => (id === this.id ? this.#save({ property, value, variable }, wide) : undefined)).catch((e) => {
      this.saving = { state: "asks", want: { property, value, variable }, was: "", why: e instanceof Error ? e.message : String(e), others: 0 };
    });
    return this.#queue;
  }

  async #save(want: Want, wide: boolean) {
    const { property } = want;
    const at = this.layer!;
    const meant = this.#meant;
    const was = this.saving?.state === "asks" && this.saving.want.property === property ? this.saving.was : (this.look?.values[property] ?? "");
    if (this.saving?.state === "asks" && this.saving.want.property !== property) this.#ask("try", this.same, this.saving.want.property, null);
    const rule = this.look?.rules[property] ?? null;
    this.try(property, want.value, want.variable);
    if (this.look) this.look = { ...this.look, values: { ...this.look.values, [property]: want.value } };
    const asks = (why: string, others = 0) => { this.saving = { state: "asks", want, was, why, others }; };
    if (this.scope === "one" && this.same.length > 1) return asks("One line of code makes all of them. An exception for this one needs the agent.");
    if (at.from.sure !== "exact") return asks(at.from.sure === "likely" ? "weft is not sure enough where this is in the code." : "weft can't tell where this is in the code.");
    this.saving = { state: "saving" };
    let others = rule?.others ?? 0;
    if (rule && !rule.inline && !wide) {
      const kind = await this.#ask<{ tag: string; className: string }>("kind", this.id);
      for (const f of this.#others()) if (f !== this.frame) others += ((await shell?.ask(f, "count", rule.selector, kind?.tag, kind?.className)) as number | null) ?? 0;
    }
    const t = await shell?.trace(this.frame, [at.place]);
    if (!t) return asks("The page does not answer.");
    const r = await this.#post<{ id: number; file: string; line: number; no?: string; others?: number }>("/live/edit", {
      page: this.#page(this.frame), nodes: t.nodes.slice(0, t.ask[0] + 1),
      want: { ...want, inline: rule?.inline ?? false, selector: rule?.selector ?? "", media: rule?.media ?? [], declared: rule?.declared ?? "", others, wide, rem: this.look?.rem ?? 0 },
    });
    if (r.no) return asks(r.no, r.others);
    this.edits = [...this.edits, { id: r.id, property }];
    this.saving = { state: "saved", file: r.file, line: r.line };
    this.#settle(property, meant, was).catch(() => {}); // the page went away meanwhile
  }

  /** Takes the tried style away as soon as the page shows the saved one. */
  async #settle(property: string, list: number[], was: string) {
    const id = this.id;
    const resets = this.#resets;
    this.#expect = { property, was };
    this.#refresh();
    for (const wait of [150, 300, 500, 1000, 0, 2000, 3000]) {
      if (!wait) this.#refresh(true); // the app's tools did not bring the change by themselves
      await new Promise((ok) => setTimeout(ok, wait));
      if (id !== this.id || resets !== this.#resets) return;
      const same = await this.#ask<boolean | "gone">("settle", list, property);
      if (!same) continue; // null: the page is busy
      if (same === true) {
        this.#expect = null;
        await this.#read();
      }
      return;
    }
    this.#ask("try", list, property, null);
    await this.#read();
    this.#check();
  }

  #check() {
    const e = this.#expect;
    this.#expect = null;
    if (e && this.saving?.state === "saved" && this.look?.values[e.property] === e.was) this.saving = { ...this.saving, note: "The page still shows it as before. Something else may set it too, or the app has to start again." };
  }

  /** Forgets a change that was only shown. */
  drop() {
    if (this.saving?.state !== "asks") return;
    this.#ask("try", this.same, this.saving.want.property, null);
    this.saving = null;
    this.#read();
  }

  /** Takes back everything that was changed since the element was chosen. */
  async reset() {
    this.drop();
    await this.#queue;
    this.#resets++;
    this.#expect = null;
    const id = this.id;
    const properties = [...new Set(this.edits.map((e) => e.property))];
    const before = properties.map((p) => this.look?.values[p]);
    for (const e of [...this.edits].reverse()) {
      await this.#post("/live/edit/undo", { id: e.id });
      this.edits = this.edits.filter((x) => x !== e);
      this.#ask("try", this.same, e.property, null);
    }
    this.saving = null;
    this.#refresh();
    for (const wait of [300, 700, 1000]) {
      await new Promise((ok) => setTimeout(ok, wait));
      if (id !== this.id) return;
      await this.#read();
      if (properties.every((p, i) => this.look?.values[p] !== before[i])) return;
    }
    this.#refresh(true);
  }
}
