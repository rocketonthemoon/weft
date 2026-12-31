// The element that the person chose on a page: what it is, where it comes from, and changes to its style and words.
import { call, shell, type Box, type Rect } from "./api.ts";

export interface Place { sure: "exact" | "likely" | "unknown"; file?: string; line?: number; col?: number; name?: string; also?: number; words?: "fixed" | "code" | "parts" }
export interface Layer { id: number; up: number; label: string; text: string; place: number[]; from: Place }
interface Rule { inline: boolean; selector: string; media: string[]; declared: string; others: number }
export interface Look {
  values: Record<string, string>; rules: Record<string, Rule | null>; rem: number; layout: { display: string; text: boolean };
  tried: string[]; picture: string; words: { parts: number; now: string; was: string };
}
export interface Colour { name: string; value: string }
export interface Want { property: string; value: string; variable: string }

/** A change that is only on the page, and why. */
export interface Shown { want: Want; was: string; why: string; others: number; selector: string }
/** A change that is in the code. */
export interface Step { id: number; property: string; on: string; element: string; file: string; line: number }

/** What happened to the last change. */
export type Saving = { state: "saving" } | { state: "saved"; file: string; line: number; pages?: number; was?: string; note?: string };

export const properties = ["width", "height", "border-radius", "gap", "padding-inline", "padding-block", "font-size", "font-weight", "color", "text-align", "background-color", "border-width", "border-color", "border-style"];
export const names: Record<string, string> = { words: "words", "border-radius": "corners", width: "width", height: "height", gap: "gap", "padding-inline": "padding left and right", "padding-block": "padding top and bottom", "font-size": "text size", "font-weight": "weight", color: "text colour", "text-align": "alignment", "background-color": "fill", "border-width": "outline", "border-color": "outline colour" };

const key = (p: Place) => (p.sure !== "unknown" && p.file ? `${p.file}:${p.line}:${p.col}` : "");
const sleep = (ms: number) => new Promise((ok) => setTimeout(ok, ms));

export class Design {
  frame = $state(""); // whose layers these are
  layers = $state.raw<Layer[]>([]);
  id = $state(0);
  scope = $state<"all" | "one">("all");
  look = $state.raw<Look | null>(null);
  boxes = $state.raw<Box[]>([]);
  over = $state.raw<{ frame: string; id: number; label: string; box: Rect; parentBox?: Rect; place?: number[] } | null>(null);
  colours = $state.raw<Colour[]>([]);
  saving = $state.raw<Saving | null>(null);
  waiting = $state.raw<Shown[]>([]); // changes of the chosen element that are only on the page
  done = $state.raw<Step[]>([]); // changes in the code, of every element since the project was opened
  undone = $state.raw<Step[]>([]);
  touched = $state.raw<number[]>([]); // what else would change

  #last = $state.raw<Layer | undefined>(undefined); // while the page loads again
  readonly layer = $derived(this.layers.find((l) => l.id === this.id) ?? (this.id ? this.#last : undefined));
  /** Every element on the page that the same line of code made, this one included. */
  readonly same = $derived.by(() => {
    const k = this.layer && key(this.layer.from);
    const list = k ? this.layers.filter((l) => key(l.from) === k).map((l) => l.id) : [];
    return list.includes(this.id) ? list : this.id ? [this.id] : [];
  });
  #element = $state("");
  /** How many of the last changes are of the chosen element. */
  readonly mine = $derived.by(() => {
    let n = 0;
    while (this.id && n < this.done.length && this.done[this.done.length - 1 - n].element === this.#element) n++;
    return n;
  });
  readonly others = $derived(Math.max(0, ...this.waiting.map((w) => w.others)));

  #project: () => number;
  #page: (frame: string) => string;
  #others: () => string[];
  #refresh: (anyway?: boolean) => void;
  #expect: { property: string; was: string } | null = null; // a page that loads again must not look like this any more
  #turn = 0;
  #choice = 0; // the chosen element keeps it when its page loads again
  #way: number[] = [];
  #on = ""; // the page of the chosen element
  #label = "";
  #lost = 0; // since when the chosen element is missing
  #seen = "";
  #resets = 0;
  #queue: Promise<unknown> = Promise.resolve();
  #kept = new Map<string, { waiting: Shown[]; scope: "all" | "one" }>(); // what waits on elements that were chosen before

  /** The window tells which project is open, which page a frame shows, which frames there are, and how pages load again. */
  constructor(on: { project: () => number; page: (frame: string) => string; frames: () => string[]; refresh: (anyway?: boolean) => void }) {
    this.#project = on.project;
    this.#page = on.page;
    this.#others = on.frames;
    this.#refresh = on.refresh;
  }

  #ask = <T>(what: string, ...args: unknown[]) => shell?.ask(this.frame, what, ...args) as Promise<T | null>;
  #post = <T>(path: string, body: object) => call<T>("POST", `${path}?project=${this.#project()}`, body);

  #misses = 0; // how often a page did not answer, one after the other
  /** Where an element is in the code, such as "src/app/pages.tsx:51". Walks up a few ancestors if the exact inner node is generated. */
  async codeAt(frame: string, at: number[]) {
    if (!this.#project() || !at.length) return "";
    const candidates: number[][] = [];
    for (let len = at.length; len >= 2 && candidates.length < 5; len--) candidates.push(at.slice(0, len));
    const t = await shell?.trace(frame, candidates);
    if (!t) return "";
    const places = await this.#post<Place[]>("/live/source", { page: this.#page(frame), nodes: t.nodes, ask: t.ask, codes: t.codes });
    const hit = places.find((p) => p?.file && p.sure !== "unknown");
    return hit?.file ? `${hit.file}:${hit.line}` : "";
  }

  /** Reads what is on a page, and where in the code each part comes from. */
  async survey(frame: string, again = true, want = this.id) {
    const turn = ++this.#turn;
    const same = frame === this.frame;
    const list = (await shell?.ask(frame, "layers", want)) as Omit<Layer, "from">[] | null;
    if (turn !== this.#turn) return;
    // The page tells of every small change. Only other elements are worth looking for in the code.
    const seen = frame + JSON.stringify(list?.map((l) => [l.id, l.text]));
    if (!again && seen === this.#seen && !this.#lost) return;
    let places: Place[] = [];
    let missed = false;
    if (list?.length && this.#project()) {
      const t = await shell?.trace(frame, list.map((l) => l.place), frame === this.frame ? this.#had() : []);
      if (t) places = await this.#post<Place[]>("/live/source", { page: this.#page(frame), nodes: t.nodes, ask: t.ask, codes: t.codes }).catch(() => []);
      missed = !places.length;
    }
    if (turn !== this.#turn) return;
    // A page that loads again is a new frame. What was chosen on it is looked for there, and shown until it is found.
    const reloaded = this.id && frame !== this.frame && !this.#others().includes(this.frame) && this.#page(frame) === this.#on;
    if (frame !== this.frame && !reloaded) this.none();
    this.frame = frame;
    if (this.id && !list?.length) return this.#missing();
    this.#seen = missed ? "" : seen;
    // A slow page may not answer in time. What was known stays, and it is asked again.
    if (!missed) this.#misses = 0;
    else if (this.#misses++ < 5) setTimeout(() => { if (turn === this.#turn) this.survey(frame).catch(() => {}); }, 1000);
    const before = new Map(missed && same ? this.layers.map((l) => [l.id, l.from]) : []);
    const layers: Layer[] = (list ?? []).map((l, i) => ({ ...l, from: places[i] ?? before.get(l.id) ?? { sure: "unknown" } }));
    if (!this.id) return void (this.layers = layers);
    let found = layers.find((l) => l.id === this.id);
    if (!found) {
      if (this.#page(frame) !== this.#on) { this.layers = layers; return this.none(); }
      const id = await this.#ask<number>("at", this.#way);
      if (turn !== this.#turn || !this.id) return;
      found = layers.find((l) => l.id === id && l.label === this.#label);
      this.layers = layers;
      if (!found) return this.#missing();
      this.id = found.id;
      this.#last = found;
      this.#lost = 0;
      this.#mark();
      await this.#read();
      await this.#again();
      this.#check();
      return;
    }
    this.layers = layers;
    this.#last = found;
    this.#lost = 0;
    this.#mark();
  }

  /** Some apps need a moment until everything is there again. */
  #missing() {
    this.boxes = [];
    this.#lost ||= Date.now();
    if (Date.now() - this.#lost > 5000) this.none();
    else setTimeout(() => { if (this.#lost && this.frame) this.survey(this.frame).catch(() => {}); }, 600);
  }

  /** Whether it is there. label: what it has to be. */
  async choose(frame: string, id: number, label = ""): Promise<boolean> {
    const project = this.#project();
    const on = this.#page(frame); // if it loads again meanwhile, nobody knows this frame any more
    const known = () => frame === this.frame && this.layers.some((l) => l.id === id);
    // Another survey that starts meanwhile takes the place of this one.
    for (let i = 0; i < 5 && !known(); i++) {
      if (project !== this.#project() || !this.#others().includes(frame)) return false; // its page loaded again or project changed
      if (i) await sleep(150);
      if (project !== this.#project()) return false;
      if (!known()) await this.survey(frame, true, id);
    }
    if (project !== this.#project() || !known() || (label && this.layers.find((l) => l.id === id)!.label !== label)) return false;
    const other = id !== this.id;
    if (other) {
      this.#leave();
      this.#choice++;
      this.look = null;
    }
    const choice = this.#choice;
    this.id = id;
    this.#last = this.layer;
    this.#way = this.layer!.place;
    this.#label = this.layer!.label;
    this.#on = on;
    this.#element = `${this.#on} ${this.#way.join(".")} ${this.#label}`;
    this.#lost = 0;
    this.over = null;
    const kept = this.#kept.get(this.#element);
    if (other && kept) {
      this.scope = kept.scope;
      this.waiting = kept.waiting;
    }
    this.#mark();
    this.#ask("show", id);
    await this.#read();
    if (choice !== this.#choice || project !== this.#project()) return false;
    if (other) await this.#again();
    if (choice !== this.#choice || project !== this.#project()) return false;
    const colours = (await this.#ask<Colour[]>("colours")) ?? [];
    if (choice !== this.#choice || project !== this.#project()) return false;
    this.colours = colours;
    return true;
  }

  /** The chosen element is let go. What is only shown goes from the page, and comes back with the element. */
  #leave() {
    if (this.id) {
      for (const w of this.waiting) this.#show(this.same, w.want.property, null);
      if (this.waiting.length) this.#kept.set(this.#element, { waiting: this.waiting, scope: this.scope });
      else this.#kept.delete(this.#element);
    }
    this.scope = "all";
    this.saving = null;
    this.waiting = [];
    this.touched = [];
  }

  none() {
    this.#leave();
    if (this.id) this.#ask("choose", []);
    this.#choice++;
    this.id = 0;
    this.#last = undefined;
    this.#lost = 0;
    this.boxes = [];
    this.look = null;
  }

  /** Another project. */
  forget() {
    this.#turn++;
    this.#seen = "";
    this.#misses = 0;
    this.#expect = null;
    this.none();
    this.frame = "";
    this.layers = [];
    this.colours = [];
    this.over = null;
    this.#kept.clear();
    this.done = [];
    this.undone = [];
  }

  #mark = () => this.#ask("choose", [this.id, ...this.same.filter((n) => n !== this.id), ...this.touched]);

  async #read() {
    const choice = this.#choice;
    const look = await this.#ask<Look>("style", this.id, properties, this.same);
    if (choice !== this.#choice || !look) return;
    look.values.words = look.words.now;
    this.look = look;
  }

  /** Shows what waits, on a page that does not have it yet. */
  async #again() {
    if (!this.waiting.length) return;
    for (const w of this.waiting) this.try(w.want.property, w.want.value, w.want.variable);
    await this.#outline();
    await this.#read();
  }

  /** Outlines what else the changes that wait would change. */
  async #outline() {
    const choice = this.#choice;
    const list = await Promise.all([...new Set(this.waiting.filter((w) => w.others && w.selector).map((w) => w.selector))].map((s) => this.#ask<number[]>("touched", s, this.same)));
    if (choice !== this.#choice) return;
    this.touched = [...new Set(list.flatMap((l) => l ?? []))];
    this.#mark();
  }

  get #meant() {
    return this.scope === "all" ? [this.id, ...this.same.filter((n) => n !== this.id)] : [this.id];
  }

  #show = (list: number[], property: string, value: string | null) => (property === "words" ? this.#ask("say", list, value) : this.#ask("try", list, property, value));

  /** The words that the page has by itself, where others are shown now. */
  #had() {
    const was = this.look?.words.was;
    if (was === undefined || !this.waiting.some((w) => w.want.property === "words") && this.look!.words.now === was) return [];
    return this.layers.filter((l) => this.same.includes(l.id)).map((l) => ({ place: l.place, text: was }));
  }

  /** Shows a value on the page only. */
  try(property: string, value: string, variable = "") {
    this.#show(this.#meant, property, variable ? `var(${variable})` : value);
  }

  /** What was being typed is not meant: the words are again what they were, or what waits. */
  putWords() {
    const w = this.waiting.find((x) => x.want.property === "words");
    this.#show(this.#meant, "words", w ? w.want.value : null);
  }

  /** Shows a value and writes it into the code. */
  save(property: string, value: string, variable = "", wide = false) {
    const choice = this.#choice;
    const want = { property, value, variable };
    this.#queue = this.#queue.then(() => (choice === this.#choice ? this.#save(want, wide) : undefined)).catch((e) => {
      if (choice === this.#choice) this.#wait({ want, was: "", why: e instanceof Error ? e.message : String(e), others: 0, selector: "" });
    });
    return this.#queue;
  }

  #wait(w: Shown) {
    this.waiting = [...this.waiting.filter((x) => x.want.property !== w.want.property), w];
    this.saving = null;
    this.#outline();
  }

  /** A page that loads again right now does not answer yet. */
  async #there() {
    for (let i = 0; i < 50; i++) {
      if (!this.#lost && (await this.#ask<number>("at", this.#way))) return true;
      if (!this.id) return false;
      await sleep(100);
    }
    return false;
  }

  async #save(want: Want, wide: boolean, had?: string) {
    const choice = this.#choice;
    const project = this.#project();
    const { property } = want;
    const words = property === "words";
    const before = this.waiting.find((w) => w.want.property === property);
    if (!(await this.#there()) || choice !== this.#choice || project !== this.#project()) return;
    const at = this.layer!;
    const meant = this.#meant;
    const was = had ?? before?.was ?? (words ? this.look?.words.was : this.look?.values[property]) ?? "";
    if (words && want.value === was) return this.#back([property]);
    const rule = this.look?.rules[property] ?? null;
    this.try(property, want.value, want.variable);
    if (this.look) this.look = { ...this.look, values: { ...this.look.values, [property]: want.value }, tried: [...this.look.tried, property] };
    const asks = (why: string, others = 0) => this.#wait({ want, was, why, others, selector: rule?.selector ?? before?.selector ?? "" });
    if (this.scope === "one" && this.same.length > 1) return asks("One line of code makes all of them. An exception for this one needs the agent.");
    // Where it is only likely, a rule of a style sheet is still found by its selector, and weft changes that.
    const byRule = at.from.sure === "likely" && !words && !!rule && !rule.inline && !!rule.selector;
    if (at.from.sure !== "exact" && !byRule) return asks(at.from.sure === "likely" ? "weft is not sure enough where this is in the code." : "weft can't tell where this is in the code.");
    this.saving = { state: "saving" };
    let pages = 0; // others that change with it
    let others = rule?.others ?? before?.others ?? 0;
    if (rule && !rule.inline && !wide) {
      const kind = await this.#ask<{ tag: string; className: string }>("kind", this.id);
      for (const f of this.#others()) if (f !== this.frame) others += ((await shell?.ask(f, "count", rule.selector, kind?.tag, kind?.className)) as number | null) ?? 0;
    }
    if (rule && !rule.inline) for (const f of this.#others()) if (f !== this.frame && (await shell?.ask(f, "styles", rule.selector))) pages++;
    const texts = this.#had();
    if (words && !texts.length) texts.push({ place: at.place, text: was });
    const t = await shell?.trace(this.frame, [at.place], texts);
    if (!t) return asks("The page does not answer.");
    const r = await this.#post<{ id: number; file: string; line: number; no?: string; others?: number }>("/live/edit", {
      page: this.#page(this.frame), nodes: t.nodes.slice(0, t.ask[0] + 1), codes: t.codes,
      want: { ...want, inline: rule?.inline ?? false, selector: rule?.selector ?? "", media: rule?.media ?? [], declared: rule?.declared ?? "", others, wide, rem: this.look?.rem ?? 0 },
    });
    if (project !== this.#project()) return;
    if (r.id) {
      this.done = [...this.done, { id: r.id, property, on: at.from.name || at.label, element: this.#element, file: r.file, line: r.line }];
      this.undone = [];
    }
    if (choice !== this.#choice) return this.#refresh(); // another one was chosen meanwhile
    if (r.no) return asks(r.no, r.others);
    this.waiting = this.waiting.filter((w) => w.want.property !== property);
    if (this.touched.length) this.#outline();
    this.saving = { state: "saved", file: r.file, line: r.line, pages, was: rule && /[a-z-]+\(|[\d.](%|v[wh]|cq\w+)\b/i.test(rule.declared) && !/^(rgb|hsl|var|url|oklch|oklab|lab|lch|color)/i.test(rule.declared.trim()) ? rule.declared : undefined };
    if (words) {
      this.#expect = { property, was };
      await this.#ask("said", meant);
      if (this.look) this.look = { ...this.look, words: { ...this.look.words, now: want.value, was: want.value } };
      this.#refresh();
    } else this.#settle(property, meant, was).catch(() => {}); // the page went away meanwhile
  }

  /** Takes the tried style away as soon as the page shows the saved one. */
  async #settle(property: string, list: number[], was: string) {
    const choice = this.#choice;
    const resets = this.#resets;
    this.#expect = { property, was };
    this.#refresh();
    for (const wait of [150, 300, 500, 1000, 0, 2000, 3000]) {
      if (!wait) this.#refresh(true); // the app's tools did not bring the change by themselves
      await sleep(wait);
      if (choice !== this.#choice || resets !== this.#resets || this.waiting.some((w) => w.want.property === property)) return;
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
    if (e && this.saving?.state === "saved" && e.was && this.look?.values[e.property] === e.was) this.saving = { ...this.saving, note: "The page still shows it as before. Something else may set it too, or the app has to start again." };
  }

  /** For all, or only for the chosen one: what waits is done again in that way. */
  async rescope(scope: "all" | "one") {
    if (scope === this.scope) return;
    const list = this.waiting;
    for (const w of list) this.#show(this.same, w.want.property, null);
    this.scope = scope;
    this.waiting = [];
    this.#outline();
    const choice = this.#choice;
    for (const w of list) {
      this.#queue = this.#queue.then(() => (choice === this.#choice ? this.#save(w.want, false, w.was) : undefined)).catch((e) => {
        if (choice === this.#choice) this.#wait({ ...w, why: e instanceof Error ? e.message : String(e) });
      });
    }
    await this.#queue;
  }

  /** Changes the others too. */
  async wide() {
    for (const w of this.waiting) if (w.others) this.save(w.want.property, w.want.value, w.want.variable, true);
    await this.#queue;
  }

  /** Forgets changes that were only shown. */
  drop() {
    return this.#back(this.waiting.map((w) => w.want.property));
  }
  async #back(list: string[]) {
    for (const p of list) this.#show(this.same, p, null);
    this.waiting = this.waiting.filter((w) => !list.includes(w.want.property));
    this.#outline();
    await this.#read();
  }

  /** Runs after everything that was asked for before. */
  #then<T>(what: () => Promise<T>): Promise<T> {
    const r = this.#queue.then(what);
    this.#queue = r.catch(() => {});
    return r;
  }

  /** Takes the last change back, or brings the last one back that was taken back. The answer says which. */
  undo = () => this.#then(async () => {
    const shown = this.waiting.at(-1);
    if (shown) {
      await this.#back([shown.want.property]);
      return `Undone: ${names[shown.want.property]} of ${this.layer?.from.name || this.layer?.label}.`;
    }
    const s = this.done.at(-1);
    if (!s) return "";
    await this.#swap(s, false);
    await this.#fresh([s]);
    return `Undone: ${names[s.property]} of ${s.on}.`;
  });
  redo = () => this.#then(async () => {
    const s = this.undone.at(-1);
    if (!s) return "";
    await this.#swap(s, true);
    await this.#fresh([s]);
    return `Done again: ${names[s.property]} of ${s.on}.`;
  });

  /** Takes back everything that was changed on this element, up to the last change of another one. */
  reset = () => this.#then(async () => {
    if (this.waiting.length) await this.#back(this.waiting.map((w) => w.want.property));
    const list: Step[] = [];
    try {
      for (let n = this.mine; n > 0; n--) {
        const s = this.done.at(-1)!;
        await this.#swap(s, false);
        list.push(s);
      }
    } finally {
      if (list.length) await this.#fresh(list);
    }
  });

  /** Moves the last step to the other list. If it did not work, such as when another program holds the file, it stays and can be tried again; if the file is another one now, it never will. */
  async #swap(s: Step, again: boolean) {
    this.#resets++;
    this.#expect = null;
    this.saving = null;
    const leave = () => { if (again) this.undone = this.undone.filter((x) => x !== s); else this.done = this.done.filter((x) => x !== s); };
    let id: number;
    try {
      ({ id } = await this.#post<{ id: number }>("/live/edit/undo", { id: s.id }));
    } catch (e) {
      if ([404, 409, 410].includes((e as { status?: number }).status!) && !(e as { asked?: number }).asked) leave();
      throw e;
    }
    leave();
    if (again) this.done = [...this.done, { ...s, id }];
    else this.undone = [...this.undone, { ...s, id }];
  }

  /** The page shows the code as it is now. */
  async #fresh(steps: Step[]) {
    const choice = this.#choice;
    const list = [...new Set(steps.filter((s) => s.element === this.#element).map((s) => s.property))];
    const before = list.map((p) => this.look?.values[p]);
    for (const p of list) if (p !== "words") this.#ask("try", this.same, p, null);
    this.#refresh();
    for (const wait of [300, 700, 1000]) {
      await sleep(wait);
      if (!list.length || choice !== this.#choice) return;
      await this.#read();
      if (list.every((p, i) => this.look?.values[p] !== before[i])) return;
    }
    this.#refresh(true);
  }
}
