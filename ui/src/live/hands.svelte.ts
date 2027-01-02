// What agents do on the pages of the canvas. The core sends an errand, this does it on the page that the person sees and
// answers. A page belongs to one agent at a time, and to the person as soon as they click or type in it.
import type { WeftShell } from "./api.ts";
import type { Artboard, Canvas, Frame, PageMatch } from "./canvas.ts";
import { MAX_QUERY_VARIANTS, pageKey, pagePath } from "./canvas.ts";

export interface Errand { what: string; thread: string; by: string; in: Input; asks?: (on: boolean) => void /* it waits for the person, or no longer does */ }
type Target = string | { element?: string; selector?: string; role?: string; text?: string };
interface Step { do: string; element?: string; selector?: string; role?: string; text?: string; to?: string; expect?: "visible" | "gone" | "url" | "count" | "noErrors"; count?: number }
interface Input { page?: string; match?: PageMatch; began?: number; since?: number | string; level?: "log" | "warn" | "error" | "info" | "debug" | "network"; kind?: "console" | "network"; limit?: number; clear?: boolean; steps?: Step[]; within?: string; from?: number; mode?: "full" | "compact" | "interactive"; text?: string; gone?: boolean; seconds?: number; code?: string; file?: string; artboard?: string; artboards?: string[]; scale?: number; viewport?: string; fullPage?: boolean; baseline?: "save" | "compare"; compareTo?: string; line?: number; view?: string; add?: string[]; remove?: string[]; resolve?: number; element?: string; as?: "png" | "pdf" | "video"; pages?: string[]; search?: string; hardReload?: boolean; screenshot?: boolean; quiet?: boolean; selector?: string; frames?: number; durationMs?: number; slowMotion?: number; reducedMotion?: boolean }

const isScrollDir = (t?: string) => /^(up|down|top|bottom)$/.test(t ?? "");
const isWheelDir = (t?: string) => /^(up|down|left|right)$/i.test((t ?? "").trim()) || /^-?\d+(?:\.\d+)?\s*,\s*-?\d+(?:\.\d+)?$/.test((t ?? "").trim());
const targetOf = (s: { element?: string; selector?: string; role?: string; text?: string }, withText = true): Target => {
  if (s.element) return s.element;
  if (s.selector?.trim()) return { selector: s.selector.trim() };
  if (s.role?.trim()) return withText && s.text !== undefined && s.text !== "" ? { role: s.role.trim(), text: s.text } : { role: s.role.trim() };
  return "";
};
const toTarget = (raw: string): Target => {
  const t = raw.trim();
  if (!t) return "";
  if (/^css:/i.test(t)) return { selector: t.slice(4).trim() };
  if (/^f\d+:/i.test(t) || /^[a-z]{3}\d+$/i.test(t)) return t;
  if (/[.#[: >+~=]/.test(t)) return { selector: t };
  return t;
};
const parseWheel = (text = ""): { deltaX: number; deltaY: number } => {
  const t = text.trim().toLowerCase();
  const pair = /^(-?\d+(?:\.\d+)?)\s*,\s*(-?\d+(?:\.\d+)?)$/.exec(t);
  if (pair) return { deltaX: Number(pair[1]), deltaY: Number(pair[2]) };
  if (t === "up") return { deltaX: 0, deltaY: -400 };
  if (t === "left") return { deltaX: -400, deltaY: 0 };
  if (t === "right") return { deltaX: 400, deltaY: 0 };
  return { deltaX: 0, deltaY: 400 };
};
const stepTargetDesc = (s: Step) => {
  if (s.element) return ` ${s.element}`;
  if (s.selector?.trim()) return ` ${s.selector.trim()}`;
  if (s.role?.trim()) return ` ${s.role.trim()}${s.text ? ` “${s.text}”` : ""}`;
  if (s.do === "expect" && s.expect) return ` ${s.expect}`;
  return "";
};
interface LogEntry { at: number; first: number; last: number; times: number; level: string; kind: "console" | "network"; text: string; source?: string; line?: number; frame?: string; url?: string; origin?: string }
interface LogResult { entries: LogEntry[]; total: number; cleared?: number }
export type { Input, Seen };
interface Seen { text?: string; page?: string; says?: string; png?: string; pngs?: string[]; jpeg?: string; motion?: object; names?: string[]; files?: string[] }
/** An agent on a page. */
export interface Use { thread: string; by: string; taken: boolean }

/** Something that the agent is told in words. */
export class No extends Error {}
/** The person uses the page. done: something was done on it already. */
class Taken extends Error {
  frame: string;
  done: string;
  constructor(frame: string, done = "") {
    super();
    this.frame = frame;
    this.done = done;
  }
}
const sleep = (ms: number) => new Promise((ok) => setTimeout(ok, ms));
const isEditable = (el: Element | null): boolean =>
  el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement || el instanceof HTMLSelectElement || (el instanceof HTMLElement && el.isContentEditable);

interface Weft {
  canvas(): Canvas;
  front(): string; // the page that the person used last
  open(address: string, match?: PageMatch): Artboard;
  reloaded?(): void; // called after a hard reload initiated by an agent
  picture(name: string): Promise<string | null>;
  captureWindow?(): Promise<string | null>;
  capturePage?(name: string, opts: { viewport?: { width: number; height: number }; fullPage?: boolean; selector?: string; rect?: { x: number; y: number; width: number; height: number }; scale?: number }): Promise<string | null>;
  captureDesign?(spec: string, scale?: number): Promise<{ png: string; label: string }>;
  show(a: Artboard): void; // unless the person is busy
  /** Pages of the web, in tabs of their own. */
  web(m: Errand, left: () => boolean): Promise<object>;
  /** All that is not on a page: panes, export. left: nobody waits for it any more. */
  other(m: Errand, spot: (element: string) => Promise<{ frame: string; x: number; y: number }>, left: () => boolean): Promise<Seen>;
}

export class Hands {
  pages = $state<Record<string, Use>>({}); // by frame
  #weft: Weft;
  #shell: WeftShell | undefined;
  #last = new Map<string, { frame: string; artboard: number }>(); // of each thread
  #left = new Set<string>(); // errands that nobody waits for any more
  #turns = new Map<string, Promise<unknown>>();
  #keysTurn: Promise<unknown> = Promise.resolve();
  #lastKey = 0; // timestamp of the most recent trusted human keydown outside iframes
  #wrote: HTMLElement | null = null; // what had the focus last in weft itself
  #writes = false; // the person can write there, and did not go to a page since
  #home: HTMLElement | null = null; // where the person was writing

  constructor(shell: WeftShell | undefined, weft: Weft) {
    this.#shell = shell;
    this.#weft = weft;
    addEventListener("focusin", (e) => {
      if (!(e.target instanceof HTMLElement) || e.target instanceof HTMLIFrameElement) return;
      this.#wrote = e.target;
      this.#writes = e.target.isContentEditable || e.target.matches("textarea, input:not([type=checkbox], [type=radio], [type=button], [type=range])");
    }, true);
    addEventListener("keydown", (e) => { if (e.isTrusted && !(e.target instanceof HTMLIFrameElement)) this.#lastKey = Date.now(); }, true);
    addEventListener("keypress", (e) => {
      // A page just took the focus from under this letter. It is put in its place right here: by any detour the next one could overtake it.
      if (this.#shell && this.#writes && e.isTrusted && e.target instanceof HTMLIFrameElement && [...e.key].length === 1 && !e.metaKey && e.ctrlKey === e.altKey) {
        e.preventDefault();
        this.#put(e.key);
      }
      this.#shell?.hands("came", e.key); // the next letter may have to take another way, and waits for this one
    }, true);
  }

  leave(id: string) { this.#left.add(id); }

  /** Does an errand and gives the answer for the core. */
  async run(id: string, m: Errand): Promise<{ is?: object; no?: string }> {
    try {
      const now = () => {
        if (this.#left.has(id)) throw new No("The person stopped this.");
      };
      if (m.what === "open_pages") return { is: { names: this.#weft.canvas().artboards.map((a) => a.path) } };
      if (!this.#shell) throw new No("There are no pages here.");
      if (m.what === "window_picture") {
        const png = await this.#weft.captureWindow?.();
        if (!png) throw new No("weft's window is hidden or minimized.");
        return { is: { png } };
      }
      if (m.what === "web") return { is: await this.#weft.web(m, () => this.#left.has(id)) };
      if (/^(show|canvas|design|design_list|export|unsaved)$/.test(m.what)) {
        return { is: await this.#weft.other(m, async (element) => {
          const frame = this.#find(m);
          const { x, y } = await this.#ask<{ x: number; y: number }>(frame, "point", element, "mark");
          return { frame, x, y };
        }, () => this.#left.has(id)) };
      }
      if (m.what === "errors") return { is: await this.#errors(m) };
      if (!this.#weft.canvas().origin) throw new No("The app does not run, so it has no pages. Start it with app_run.");
      // Uses of the same page wait for each other; different pages run in parallel.
      if (!/^(open|do|picture|run|motion)$/.test(m.what)) return { is: await this.#do(m, now) };
      const key = this.#lockKey(m);
      for (;;) {
        const before = this.#turns.get(key) ?? Promise.resolve();
        const mine = before.catch(() => {}).then(() => (now(), this.#do(m, now)));
        this.#turns.set(key, mine);
        mine.finally(() => { if (this.#turns.get(key) === mine) this.#turns.delete(key); });
        try {
          return { is: await mine };
        } catch (e) {
          if (!(e instanceof Taken)) throw e;
          // The agent really waits, and others can go on in the meantime.
          while (this.pages[e.frame]?.taken) {
            now();
            await sleep(150);
          }
          now();
          if (e.done) throw new No(e.done);
        }
      }
    } catch (e) {
      return { no: e instanceof No ? e.message : `weft could not do that: ${e instanceof Error ? e.message : e}` };
    } finally {
      this.#left.delete(id);
    }
  }

  /** The person clicked or typed in a page. */
  press(frame: string) {
    this.#writes = false;
    if (this.pages[frame]) this.pages[frame].taken = true;
  }
  goOn(frame: string) {
    if (this.pages[frame]) this.pages[frame].taken = false;
  }
  /** A page took the focus while the person wrote in weft. The key goes where they were, in one go, as the page can try again at once. */
  took(key: string) {
    this.#put(key);
    this.#shell?.hands("took", ""); // the next one can come
  }
  #put(key: string) {
    const el = this.#wrote;
    if (el?.isConnected) {
      el.focus({ preventScroll: true });
      const dispatch = () => {
        const init: KeyboardEventInit = { key, code: key, bubbles: true, cancelable: true };
        const ok = el.dispatchEvent(new KeyboardEvent("keydown", init));
        el.dispatchEvent(new KeyboardEvent("keyup", init));
        return ok;
      };
      if ([...key].length === 1) document.execCommand("insertText", false, key);
      else if (key === "Backspace") document.execCommand("delete");
      else if (key === "Delete") document.execCommand("forwardDelete");
      else if (key === "Enter") {
        if (dispatch()) {
          if (el instanceof HTMLTextAreaElement || el.isContentEditable) document.execCommand("insertLineBreak");
          else if (el instanceof HTMLInputElement && el.form) el.form.requestSubmit();
        }
      } else if (key === "Tab" || key === "Escape") {
        dispatch();
      } else if (/^Arrow(Up|Down|Left|Right)$/.test(key) && dispatch()) {
        if (el instanceof HTMLInputElement || el instanceof HTMLTextAreaElement) {
          try {
            if (typeof el.selectionStart === "number" && typeof el.selectionEnd === "number") {
              const s = el.selectionStart, e = el.selectionEnd;
              const dir = key.slice(5);
              if (dir === "Left") { const p = s === e ? Math.max(0, s - 1) : s; el.setSelectionRange(p, p); }
              else if (dir === "Right") { const p = s === e ? Math.min(el.value.length, e + 1) : e; el.setSelectionRange(p, p); }
              else if (dir === "Up") {
                const ls = el.value.lastIndexOf("\n", Math.max(0, s - 1)) + 1;
                const pe = ls - 1;
                if (pe < 0) el.setSelectionRange(0, 0);
                else { const ps = el.value.lastIndexOf("\n", pe - 1) + 1; const p = Math.min(pe, ps + (s - ls)); el.setSelectionRange(p, p); }
              } else {
                const ls = el.value.lastIndexOf("\n", Math.max(0, s - 1)) + 1;
                const le = el.value.indexOf("\n", e);
                if (le < 0) el.setSelectionRange(el.value.length, el.value.length);
                else { const ne = el.value.indexOf("\n", le + 1); const p = Math.min(ne < 0 ? el.value.length : ne, le + 1 + (s - ls)); el.setSelectionRange(p, p); }
              }
            }
          } catch { /* input type does not support selection ranges */ }
        }
      }
    } else (document.activeElement as HTMLElement | null)?.blur();
  }
  /** The person's next key goes back to where they were writing. */
  async back(from: string) {
    const now = document.activeElement as HTMLElement | null;
    const theirs = now && now !== document.body && (now as HTMLIFrameElement).name !== from; // the page has not taken it yet, or they went somewhere else
    const el = theirs ? now : this.#home; // it stays: the next step can start before this is through
    if (el?.isConnected) el.focus({ preventScroll: true });
    else (document.activeElement as HTMLElement | null)?.blur();
    await this.#shell?.hands("returned", el?.isConnected && el instanceof HTMLIFrameElement ? el.name : "");
  }
  /** Keeps the pages of the threads that work now. */
  only(working: Set<string>) {
    const gone = Object.keys(this.pages).filter((f) => !working.has(this.pages[f].thread) || !this.#weft.canvas().frames.some((x) => x.name === f));
    for (const f of gone) delete this.pages[f];
    if (gone.length && !Object.keys(this.pages).length) this.#shell?.hands("rest", "");
  }

  #address(page: string) {
    const c = this.#weft.canvas();
    const u = URL.parse(page.startsWith("/") || /^https?:/.test(page) ? page : `/${page}`, c.origin);
    if (u?.origin !== c.origin) throw new No("That is not a page of the app that runs in weft.");
    return u;
  }

  #lockKey(m: Errand): string {
    const c = this.#weft.canvas();
    if (m.what === "open") {
      const raw = (m.in.page ?? "/").trim() || "/";
      const u = this.#address(raw);
      const match: PageMatch = m.in.match ?? (u.search ? "exact" : "path");
      return `slot:${pageKey(u.href, c.routes, match)}`;
    }
    try {
      const name = this.#find(m, false);
      const frame = c.frames.find((f) => f.name === name);
      const board = frame ? c.artboards.find((a) => a.id === frame.artboard) : undefined;
      return board ? `slot:${board.path}` : name;
    } catch {
      return m.in.page ? `page:${m.in.page}` : `thread:${m.thread}`;
    }
  }

  /** The frame that an agent means. */
  #find(m: Errand, remember = true) {
    const c = this.#weft.canvas();
    let f;
    if (m.in.page) {
      const u = this.#address(m.in.page);
      const exactKey = pageKey(u.href, c.routes, "exact");
      const basePath = pagePath(u.href, c.routes);
      const hasQuery = u.search.length > 0;
      if (hasQuery) {
        const a = c.artboards.find((x) => x.path === exactKey);
        f = (a && c.frames.find((x) => x.artboard === a.id))
          ?? c.frames.find((x) => pageKey(x.address, c.routes, "exact") === exactKey);
      } else {
        const a = c.artboards.find((x) => x.path === basePath);
        f = (a && c.frames.find((x) => x.artboard === a.id))
          ?? c.frames.find((x) => x.path === basePath);
      }
      if (!f) throw new No(`${hasQuery ? exactKey : basePath} is not on the canvas. Open it with page_open. On the canvas: ${c.artboards.map((x) => x.path).join(", ")}`);
    } else {
      const last = this.#last.get(m.thread);
      f = c.frames.find((x) => x.name === last?.frame) ?? c.frames.find((x) => x.artboard === last?.artboard) ?? c.frames.find((x) => x.name === this.#weft.front());
      if (!f) throw new No("No page is on the canvas. Open one with page_open.");
    }
    if (remember) this.#last.set(m.thread, { frame: f.name, artboard: f.artboard });
    return f.name;
  }
  #frame = (name: string) => this.#weft.canvas().frames.find((f) => f.name === name);
  #shows(name: string) {
    const f = this.#frame(name);
    const u = f && URL.parse(f.address);
    return u ? u.pathname + u.search : "";
  }
  #slotOf(name: string) {
    const f = this.#frame(name);
    const u = f && URL.parse(f.address);
    return u && /^https?:$/.test(u.protocol) ? u.origin + u.pathname + u.search : "";
  }
  #formatLog(e: LogEntry, withTime = true) {
    const prefix = e.kind === "network" ? "failed request" : e.level;
    const where = e.source ? ` (${e.source}${e.line ? `:${e.line}` : ""})` : "";
    const inFrame = e.frame ? ` [frame: ${e.frame}]` : "";
    const meta = e.kind === "network" ? " [network]" : "";
    const times = e.times > 1 ? ` (${e.times} times)` : "";
    const ts = withTime && e.at ? ` [${new Date(e.at).toISOString()}]` : "";
    return `${prefix}: ${e.text}${where}${inFrame}${meta}${times}${ts}`;
  }

  async #ask<T extends object>(name: string, what: string, ...args: unknown[]): Promise<T> {
    const r = (await this.#shell!.ask(name, what, ...args)) as (T & { no?: string }) | null;
    if (!r) throw new No("That page does not answer. It may be loading: try page_wait, or load it again with page_open.");
    if (r.no) throw new No(r.no);
    return r;
  }

  /** The agent takes a page, unless somebody else has it. */
  #take(name: string, m: Errand) {
    const has = this.pages[name];
    if (has && has.thread !== m.thread) throw new No(`${has.by} uses this page now. Wait, or work on another page.`);
    if (has?.taken) throw new Taken(name);
    if (!has) this.pages[name] = { thread: m.thread, by: m.by, taken: false };
    const a = this.#weft.canvas().artboards.find((x) => x.id === this.#frame(name)?.artboard);
    if (a) this.#weft.show(a);
    return this.pages[name];
  }

  /** Waits until a page is there and does not change any more. A page that always changes is not waited for long. */
  async #settle(name: string, now: () => void, most: number, quiet = 200) {
    const start = Date.now();
    let title = "";
    for (let there = 0; Date.now() - start < most; ) {
      now();
      const c = (await this.#shell!.ask(name, "calm")) as { loaded: boolean; whole: boolean; since: number; restless?: boolean; title: string } | null;
      if (!this.#frame(name)) throw new No("The page is not on the canvas any more.");
      if (c?.loaded) {
        there ||= Date.now();
        title = c.title;
        const restlessWindow = quiet === 200 ? 300 : 350;
        if ((c.whole && (c.restless ? Date.now() - there > restlessWindow : c.since > quiet && (quiet === 200 || Date.now() - start > quiet))) || Date.now() - there > 2000) return title;
      }
      await sleep(60);
    }
    if (title) return title;
    throw new No("The page did not load in time. page_log and app_output can say why.");
  }

  async #act(name: string, m: { kind: "click" | "text" | "keys" | "hover" | "rightClick" | "drag" | "wheel"; x?: number; y?: number; count?: number; text?: string; element?: Target; add?: boolean; from?: { x: number; y: number }; to?: { x: number; y: number }; deltaX?: number; deltaY?: number }) {
    const run = async () => {
      if (!this.#frame(name)) throw new No("The page is not on the canvas any more.");
      if (this.pages[name]?.taken) throw new Taken(name);
      // Keys go where the focus is, so the page borrows it. Whoever writes somewhere else gets it back with their next key.
      const el = document.activeElement as HTMLElement | null;
      const outside = (el as HTMLIFrameElement | null)?.name !== name;
      if (outside) this.#home = el && el !== document.body ? el : null;
      const humanTyping = isEditable(el) && Date.now() - this.#lastKey < 500;
      const borrow = outside && (m.kind === "keys" || !humanTyping);
      const r = (await this.#shell!.hands("act", name, { ...m, borrow })) as { no?: string; wanted?: string; inside?: boolean } | null;
      if (!r || r.no) throw new No(r?.no ?? "That page does not answer.");
      return r.wanted ? `It wanted to open ${r.wanted} in another window; weft opens none for an agent.${r.inside ? " Open it with page_open." : ""}` : "";
    };
    const before = this.#keysTurn;
    const mine = before.catch(() => {}).then(run);
    this.#keysTurn = mine;
    return mine;
  }

  async #stablePoint(name: string, target: Target, kind: "click" | "type") {
    // A page that moves, as while something slides in, is clicked when it holds still.
    let p = await this.#ask<{ x: number; y: number; what: string }>(name, "point", target, kind);
    for (let i = 0; i < 20; i++) {
      await sleep(40);
      const q = await this.#ask<typeof p>(name, "point", target, "again");
      const still = Math.abs(q.x - p.x) < 1 && Math.abs(q.y - p.y) < 1;
      p = q;
      if (still) break;
    }
    return p;
  }

  async #step(name: string, s: Step, use: Use) {
    if (s.do === "expect") {
      if (s.expect === "noErrors") {
        const res = (await this.#shell!.hands("log", name, { slot: this.#slotOf(name) })) as LogResult | string[] | null;
        const errs = Array.isArray(res)
          ? res.filter((l) => /^(error|failed request):/.test(l))
          : (res?.entries ?? []).filter((e) => (e.kind === "console" && e.level === "error") || e.kind === "network").map((e) => this.#formatLog(e, false));
        if (errs.length) throw new No(`Expected no errors, found ${errs.length}: ${errs.slice(-3).join("; ")}`);
        return "Assertion passed: no page errors.";
      }
      const tgt = targetOf(s, s.expect !== "url");
      const r = await this.#ask<{ ok?: boolean; message?: string }>(name, "assertStep", {
        expect: s.expect,
        ...(tgt ? { target: tgt } : {}),
        ...(s.selector ? { selector: s.selector } : {}),
        ...(s.role ? { role: s.role } : {}),
        ...(s.text !== undefined ? { text: s.text } : {}),
        ...(s.count !== undefined ? { count: s.count } : {}),
      });
      return r.message ?? `Assertion passed: ${s.expect}.`;
    }
    if (s.do === "scroll") {
      const dir = isScrollDir(s.text) ? s.text! : "";
      const tgt = targetOf(s, !dir);
      return ((await this.#ask<{ note?: string }>(name, "scroll", tgt, dir)).note ?? "");
    }
    if (s.do === "choose") return (await this.#ask<{ is: string }>(name, "pick", targetOf(s, false), s.text)).is;
    if (s.do === "keys") return this.#act(name, { kind: "keys", text: s.text });
    if (s.do === "drag") {
      const d = await this.#ask<{ from: { x: number; y: number; what: string }; to: { x: number; y: number; what: string } }>(name, "dragPoints", targetOf(s, true), toTarget(s.to ?? ""));
      if (use.taken) throw new Taken(name);
      return this.#act(name, { kind: "drag", from: { x: d.from.x, y: d.from.y }, to: { x: d.to.x, y: d.to.y } });
    }
    if (s.do === "wheel") {
      const hasDir = isWheelDir(s.text);
      const tgt = targetOf(s, !hasDir);
      let x = 640, y = 360;
      if (tgt) {
        const p = await this.#stablePoint(name, tgt, "click");
        x = p.x;
        y = p.y;
      }
      if (use.taken) throw new Taken(name);
      const { deltaX, deltaY } = parseWheel(hasDir ? s.text : "down");
      return this.#act(name, { kind: "wheel", x, y, deltaX, deltaY });
    }
    if (s.do !== "click" && s.do !== "double" && s.do !== "hover" && s.do !== "rightClick" && s.do !== "type" && s.do !== "add") {
      throw new No(`Unknown step action “${s.do}”.`);
    }
    const isValueStep = s.do === "type" || s.do === "add";
    const tgt = targetOf(s, !isValueStep);
    const p = await this.#stablePoint(name, tgt, s.do === "click" || s.do === "double" || s.do === "hover" || s.do === "rightClick" ? "click" : "type");
    if (use.taken) throw new Taken(name);
    if (s.do === "hover" || s.do === "rightClick") {
      return this.#act(name, { kind: s.do, x: p.x, y: p.y });
    }
    const note = await this.#act(name, { kind: "click", x: p.x, y: p.y, count: s.do === "double" ? 2 : 1 });
    if (s.do === "click" || s.do === "double") return note;
    if (use.taken) throw new Taken(name);
    const writeNote = await this.#act(name, { kind: "text", element: tgt, add: s.do === "add", text: s.text ?? "" });
    return [note, writeNote].filter(Boolean).join("\n");
  }

  async #do(m: Errand, now: () => void): Promise<Seen> {
    const i = m.in;
    if (m.what === "open") return this.#open(m, now);
    const name = this.#find(m, m.what !== "about");
    const page = this.#shows(name);
    if (m.what === "about") {
      const steps = i.steps ?? [];
      const names = [];
      for (const [idx, s] of steps.entries()) {
        if (s.do === "keys" || (s.do === "expect" && (s.expect === "url" || s.expect === "noErrors"))) {
          names.push("");
          continue;
        }
        const withText = s.do !== "type" && s.do !== "add" && s.do !== "choose" && !(s.do === "scroll" && isScrollDir(s.text)) && !(s.do === "wheel" && isWheelDir(s.text)) && !(s.do === "expect" && s.expect === "url");
        const tgt = targetOf(s, withText);
        if (!tgt) {
          names.push("");
          continue;
        }
        try {
          names.push((await this.#ask<{ is: string }>(name, "name", tgt)).is);
        } catch (e) {
          if (!(e instanceof No)) throw e;
          if (s.do === "expect") {
            names.push("");
            continue;
          }
          throw new No(`Step ${idx + 1}/${steps.length} (${s.do}${stepTargetDesc(s)}): ${e.message}`);
        }
      }
      return { page, names };
    }
    if (m.what === "read") {
      const within = i.within ? toTarget(i.within) : "";
      const r = await this.#ask<{ says: string; next: number; all: number; start: number; end: number; eof: boolean; title: string; scrolled?: boolean; truncated?: boolean; scroll?: unknown }>(name, "read", within, i.from ?? 0, 0, i.mode ?? "full");
      const range = r.eof && r.start > r.all
        ? ` Past end of page (${r.all} lines).`
        : r.next
          ? ` Lines ${r.start}–${r.end} of ${r.all}; go on with from ${r.next}.`
          : ` Lines ${r.start}–${r.end} of ${r.all}.`;
      const cut = r.truncated ? ' Output was truncated; use within or mode: "interactive" to narrow it.' : "";
      return { page, text: `The page ${page} of the app.${range}${cut}`, says: `Title: ${r.title}${r.says ? `\n${r.says}` : ""}` };
    }
    if (m.what === "log") {
      const slot = this.#slotOf(name);
      const res = (await this.#shell!.hands("log", name, {
        slot,
        level: i.level,
        kind: i.kind,
        since: i.since,
        limit: i.limit,
        search: i.search,
        clear: i.clear,
      })) as LogResult | string[] | null;
      const entries: LogEntry[] = Array.isArray(res)
        ? res.map((text) => ({ at: 0, first: 0, last: 0, times: 1, level: "info", kind: "console", text }))
        : (res?.entries ?? []);
      const total = Array.isArray(res) ? res.length : (res?.total ?? entries.length);
      const cleared = !Array.isArray(res) && i.clear ? (res?.cleared ?? 0) : undefined;
      const all = entries.map((e) => (Array.isArray(res) ? e.text : this.#formatLog(e, true)));
      const lines: string[] = []; // the last ones, as many as fit
      let size = 0;
      for (const l of all.toReversed()) if ((size += l.length) < 12000) lines.unshift(l); else break;
      const clearNote = cleared !== undefined ? `Cleared ${cleared} log ${cleared === 1 ? "entry" : "entries"} from ${page}.` : "";
      const countNote = lines.length < total ? `Showing ${lines.length} of ${total} matching messages.` : "";
      const note = [clearNote, countNote].filter(Boolean).join(" ");
      return lines.length ? { page, text: note, says: lines.join("\n") } : { page, text: note || `${page} logged nothing.` };
    }
    if (m.what === "audit") {
      const res = await this.#ask<Record<string, unknown>>(name, "layoutAudit");
      return { page, text: JSON.stringify(res) };
    }
    if (m.what === "motion") {
      const r = (await this.#shell!.hands("motion", name, {
        selector: i.selector,
        frames: i.frames,
        durationMs: i.durationMs,
        slowMotion: i.slowMotion,
        reducedMotion: i.reducedMotion,
      })) as { is?: { jpeg?: string; [k: string]: unknown }; no?: string } | null;
      if (!r || r.no || !r.is) throw new No(r?.no ?? "Could not capture motion.");
      const { jpeg, ...motion } = r.is;
      return { page, ...(jpeg ? { jpeg } : {}), motion };
    }
    if (m.what === "wait") return this.#wait(m, name, now);
    if (m.what === "picture") {
      const parseVp = (raw?: string): { width: number; height: number } | undefined => {
        const v = (raw ?? "").trim();
        if (!v) return undefined;
        const match = /^(\d+)\s*x\s*(\d+)$/i.exec(v);
        if (!match) throw new No("viewport has to be WxH, e.g. 390x844.");
        const width = Number(match[1]);
        const height = Number(match[2]);
        if (width < 200 || width > 4000 || height < 200 || height > 4000) throw new No("viewport has to be WxH with width and height between 200 and 4000.");
        return { width, height };
      };
      const viewport = parseVp(i.viewport);
      const scale = i.scale === 2 ? 2 : i.scale === 1 ? 1 : undefined;
      const fullPage = i.fullPage === true;
      const rawEl = (i.element ?? "").trim();
      const wantsHeadless = Boolean(viewport || fullPage || rawEl || scale);
      let png: string | null = null;
      const details = [
        viewport ? `${viewport.width}x${viewport.height}` : "",
        fullPage ? "full page" : "",
        rawEl ? `element ${rawEl}` : "",
        scale && scale > 1 ? `scale ${scale}x` : "",
      ].filter(Boolean);
      if (wantsHeadless && this.#weft.capturePage) {
        let selector: string | undefined;
        let rect: { x: number; y: number; width: number; height: number } | undefined;
        if (rawEl) {
          if (/^css:/i.test(rawEl)) selector = rawEl.slice(4).trim();
          else if (!/^f\d+:/i.test(rawEl) && /[.#[: >+~=]/.test(rawEl)) selector = rawEl;
          else if (viewport) {
            const selRes = (await this.#shell!.ask(name, "selectorOf", rawEl).catch(() => null)) as { selector?: string; no?: string } | null;
            if (selRes?.selector) selector = selRes.selector;
            else throw new No(selRes?.no ?? "Pass a CSS selector for element when capturing at a custom viewport.");
          } else {
            const b = (await this.#shell!.ask(name, "rect", rawEl).catch(() => null)) as { x?: number; y?: number; width?: number; height?: number; no?: string } | null;
            if (b && !b.no && typeof b.width === "number" && typeof b.height === "number" && b.width > 0 && b.height > 0) {
              rect = { x: b.x ?? 0, y: b.y ?? 0, width: b.width, height: b.height };
            } else if (/^f\d+:/i.test(rawEl)) {
              throw new No(b?.no ?? `Could not find element ${rawEl}.`);
            } else {
              selector = rawEl;
            }
          }
        }
        png = await this.#weft.capturePage(name, { ...(viewport ? { viewport } : {}), ...(fullPage ? { fullPage } : {}), ...(selector ? { selector } : {}), ...(rect ? { rect } : {}), ...(scale ? { scale } : {}) });
        if (!png) throw new No("No picture could be taken.");
      } else {
        png = (await this.#weft.picture(name)) ?? (await this.#weft.capturePage?.(name, {})) ?? null;
        if (!png) throw new No("No picture could be taken. weft's window may be hidden or minimized; page_read works all the same.");
      }
      const rawCompare = (i.compareTo ?? "").trim();
      if (i.baseline === "save") {
        const slot = rawCompare || page;
        const r = (await this.#shell!.hands("diff-picture", name, { action: "save", slot, png })) as { is?: { slot: string; size: [number, number]; slots: number }; no?: string } | null;
        if (!r || r.no || !r.is) throw new No(r?.no ?? "Could not save baseline picture.");
        return { page, png, text: `Saved baseline "${r.is.slot}" (${r.is.size[0]}x${r.is.size[1]}).` };
      }
      if (i.baseline === "compare" || rawCompare) {
        let comparePng: string | undefined;
        let slot = rawCompare || page;
        if (/\.weft(?:#.*)?$/i.test(rawCompare)) {
          if (!this.#weft.captureDesign) throw new No("Cannot compare against a .weft design here.");
          const design = await this.#weft.captureDesign(rawCompare, scale);
          comparePng = design.png;
          slot = design.label;
        }
        const r = (await this.#shell!.hands("diff-picture", name, { action: "compare", slot, png, ...(comparePng ? { comparePng } : {}) })) as { is?: { slot: string; changedPct: number; dirtyRects: { x: number; y: number; w: number; h: number }[]; sizeMismatch?: boolean; scaleMismatch?: boolean; baselineSize?: [number, number]; currentSize?: [number, number]; png?: string }; no?: string } | null;
        if (!r || r.no || !r.is) throw new No(r?.no ?? "Could not compare pictures.");
        const d = r.is;
        if (d.changedPct === 0) {
          return { page, text: `No visual diff vs "${d.slot}" (0%).` };
        }
        const mismatch = d.sizeMismatch && d.baselineSize && d.currentSize
          ? ` (${d.scaleMismatch ? "scale" : "size"} mismatch: ${d.baselineSize[0]}x${d.baselineSize[1]} vs ${d.currentSize[0]}x${d.currentSize[1]})`
          : "";
        return {
          page,
          ...(d.png ? { png: d.png } : {}),
          text: `Diff vs "${d.slot}": ${d.changedPct}% changed${mismatch}, dirtyRects=${JSON.stringify(d.dirtyRects)}`,
        };
      }
      return { page, png, text: details.length ? `${page} (${details.join(", ")}).` : `${page} as it is now.` };
    }
    const use = this.#take(name, m);
    const wrong = await this.#wrongs(name);
    if (m.what === "run") {
      const r = (await this.#shell!.hands("run", name, { code: i.code })) as { is?: string; no?: string } | null;
      if (!r || r.no) {
        const why = r?.no ?? "The page went away in the middle.";
        throw new No(why.length > 16000 ? `${why.slice(0, 16000)}… (${why.length} characters in all)` : why);
      }
      const says = r.is ?? "";
      return { page, text: "It ran.", says: says.length > 16000 ? `${says.slice(0, 16000)}… (${says.length} characters in all)` : says };
    }
    // Several steps: what was done is said, also when one of them does not work.
    const steps = i.steps ?? [];
    const notes: string[] = [];
    await this.#shell!.ask(name, "before");
    let title = "";
    let didAfter = false;
    try {
      for (const [n, s] of steps.entries()) {
        try {
          now();
          if (use.taken) throw new Taken(name);
          const note = await this.#step(name, s, use);
          if (note) notes.push(steps.length > 1 ? `Step ${n + 1}: ${note}` : note);
          // After the last one a little longer: what a server answers often comes later than what a click changes at once.
          if (s.do !== "expect") title = await this.#settle(name, now, 10_000, n === steps.length - 1 ? 500 : 200);
        } catch (e) {
          if (e instanceof Taken) {
            const done = n === 1 ? "Step 1 is done. " : n > 1 ? `Steps 1 to ${n} are done. ` : "";
            throw new Taken(name, n ? `${done}Then the person used this page, and gave it back now. Read it again before you go on.` : "");
          }
          if (!(e instanceof No)) throw e;
          const done = n === 1 ? "Step 1 is done; " : n > 1 ? `Steps 1 to ${n} are done; ` : "";
          const target = stepTargetDesc(s);
          throw new No(`${done}step ${n + 1}/${steps.length} (${s.do}${target}) did not work: ${e.message}${n < steps.length - 1 ? " The steps after it were not done." : ""}`);
        }
      }
      const after = this.#shows(name);
      const png = i.screenshot ? (await this.#weft.picture(name)) ?? undefined : undefined;
      didAfter = !i.quiet;
      const summary = i.quiet ? "" : await this.#changes(name, notes.length > 0);
      return { page: after, png, text: `Done.${after !== page ? ` The page shows ${after} now.` : ""}`, says: [...notes, after !== page ? `Title: ${title}` : "", summary, await this.#wrongs(name, wrong)].filter(Boolean).join("\n") };
    } finally {
      if (!didAfter) await this.#shell!.ask(name, "after").catch(() => {});
    }
  }

  /** What an action changed on the page. So nobody has to read the page again only to see that. */
  async #changes(name: string, hasNotes = false) {
    const r = (await this.#shell!.ask(name, "after")) as { fresh: string[]; gone: string[]; reid?: number } | null;
    if (!r) return this.#start(name);
    const part = (what: string, list: string[], most: number) => {
      const out: string[] = [];
      let size = 0;
      for (const l of list) if ((size += l.length) < most) out.push(`  ${l}`); else break;
      if (out.length < list.length) out.push(`  and ${list.length - out.length} more lines; page_read gives all`);
      return out.length ? `${what}:\n${out.join("\n")}` : "";
    };
    const reid = r.reid ? `${r.reid} unchanged item${r.reid === 1 ? "" : "s"} refreshed IDs` : "";
    return [part("New or changed on the page", r.fresh, 4000), part("Not there any more", r.gone, 1000), reid].filter(Boolean).join("\n")
      || (hasNotes ? "" : "Nothing that can be read changed on the page.");
  }
  /** The first part of a page. */
  async #start(name: string) {
    const r = (await this.#shell!.ask(name, "read", "", 0, 6000)) as { says?: string; next?: number; all?: number } | null;
    return r?.says ? `${r.says}${r.next ? `\n(${r.all} lines in all; page_read goes on with from ${r.next})` : ""}` : "";
  }
  /** The errors in the log of a page; with those from before: only new or repeated ones, plus an explicit clean status. */
  async #wrongs(name: string): Promise<Map<string, number>>;
  async #wrongs(name: string, before: Map<string, number>): Promise<string>;
  async #wrongs(name: string, before?: Map<string, number>) {
    const slot = this.#slotOf(name);
    const res = (await this.#shell!.hands("log", name, { slot })) as LogResult | string[] | null;
    const bases = Array.isArray(res)
      ? res.filter((l) => /^(error|failed request):/.test(l)).map((l) => {
          const m = / \((\d+) times\)$/.exec(l);
          return { base: m ? l.slice(0, m.index) : l, raw: l, count: m ? Number(m[1]) : 1 };
        })
      : (res?.entries ?? [])
          .filter((e) => (e.kind === "console" && e.level === "error") || e.kind === "network")
          .map((e) => {
            const base = this.#formatLog({ ...e, times: 1 }, false);
            const raw = this.#formatLog(e, false);
            return { base, raw, count: e.times || 1 };
          });
    const counts = new Map<string, number>();
    for (const b of bases) counts.set(b.base, b.count);
    if (!before) return counts;
    const fresh = bases.filter((b) => b.count > (before.get(b.base) ?? 0));
    const more = fresh.length > 5 ? `\n  (+${fresh.length - 5} more)` : "";
    return fresh.length ? `Console errors:\n${fresh.slice(-5).map((b) => `  ${b.raw.slice(0, 300)}`).join("\n")}${more}` : "Console errors: none.";
  }

  /** What went wrong on the pages since an agent changed something. A server and a page need a moment until they show that. */
  async #errors(m: Errand) {
    const at = {
      began: m.in.began ?? 0,
      since: m.in.since ?? 0,
      level: m.in.level,
      kind: m.in.kind,
      limit: m.in.limit,
      search: m.in.search,
      clear: m.in.clear,
    };
    const pages = this.#weft.canvas().origin ? this.#weft.canvas().frames : [];
    const sinceMs = typeof at.since === "number" ? at.since : (typeof at.since === "string" && at.since ? Date.parse(at.since) : 0);
    if (pages.length && Number.isFinite(sinceMs) && sinceMs > 0) await sleep(Math.max(0, sinceMs + 2500 - Date.now()));
    const all = await Promise.all(pages.map(async ({ name }) => ({ page: this.#shows(name), lines: ((await this.#shell!.hands("errors", name, { ...at, slot: this.#slotOf(name) })) as string[] | null) ?? [] })));
    return { pages: pages.length, errors: all.filter((p) => p.lines.length) };
  }

  async #open(m: Errand, now: () => void): Promise<Seen> {
    const raw = (m.in.page ?? "/").trim() || "/";
    const u = this.#address(raw);
    const requested = u.pathname + u.search;
    const rawPath = (raw.startsWith("http://") || raw.startsWith("https://")
      ? raw.replace(/^https?:\/\/[^/?#]*/i, "")
      : raw.startsWith("/") ? raw : `/${raw}`).split(/[?#]/)[0];
    let decodedPath = rawPath;
    for (let i = 0; i < 3; i++) {
      try {
        const next = decodeURIComponent(decodedPath);
        if (next === decodedPath) break;
        decodedPath = next;
      } catch {
        break;
      }
    }
    const normalizedTraversal = /(^|\/)\.\.(\/|$)/.test(decodedPath.replace(/\\/g, "/"));
    const traversalNote = normalizedTraversal ? ` Note: path "${raw}" was normalized to "${requested}".` : "";
    const match: PageMatch = m.in.match ?? (u.search ? "exact" : "path");
    const c = this.#weft.canvas();
    const key = pageKey(u.href, c.routes, match);
    const exactBoard = c.artboards.find((a) => a.path === key);
    let preBoard = exactBoard;
    if (!preBoard && match === "exact" && key.includes("?")) {
      const variants = c.artboards.filter((a) => a.path.includes("?"));
      if (variants.length >= MAX_QUERY_VARIANTS) {
        const base = pagePath(u.href, c.routes);
        preBoard = c.artboards.find((a) => a.path === base)
          ?? c.artboards.find((a) => a.path.startsWith(`${base}?`))
          ?? variants[0];
      }
    }
    const there = preBoard ? c.frames.find((f) => f.artboard === preBoard.id) : undefined;
    const tookThere = there ? !this.pages[there.name] : false;
    if (there) this.#take(there.name, m);
    let a: Artboard;
    let f: Frame | undefined;
    try {
      // Flush cached styles, scripts, and external assets when hardReload is requested.
      if (m.in.hardReload) await this.#shell!.clearCache?.();
      now();
      a = this.#weft.open(u.href, match);
      f = this.#weft.canvas().frames.find((x) => x.artboard === a.id);
      if (!f) throw new No("The page could not be put on the canvas.");
    } catch (e) {
      if (there && tookThere) delete this.pages[there.name];
      throw e;
    }
    const wrong = new Map<string, number>();
    this.#last.set(m.thread, { frame: f.name, artboard: a.id });
    if (there && there.name !== f.name) delete this.pages[there.name];
    this.#take(f.name, m);
    const title = await this.#settle(f.name, now, 30_000);
    if (m.in.hardReload) this.#weft.reloaded?.();
    const page = this.#shows(f.name);
    const png = m.in.screenshot ? (await this.#weft.picture(f.name)) ?? undefined : undefined;
    const body = m.in.quiet ? "" : await this.#start(f.name);
    const capNote = a.path !== key ? ` Reused ${a.path} because the canvas is at the ${MAX_QUERY_VARIANTS} query-variant limit.` : "";
    const redirectNote = page !== requested ? ` The app went there from ${requested}.` : "";
    return { page, png, text: `${page} is open.${redirectNote}${capNote}${traversalNote}`, says: [`Title: ${title}`, body, await this.#wrongs(f.name, wrong)].filter(Boolean).join("\n") };
  }

  async #wait(m: Errand, name: string, now: () => void): Promise<Seen> {
    const { text, gone, seconds } = m.in;
    const asked = seconds ?? 10;
    const clamped = Math.min(120, Math.max(1, asked === 0 ? 10 : asked));
    const clampNote = asked < 0 || asked > 120 ? ` (waited ${clamped}s, clamped from ${asked}s)` : "";
    const until = Date.now() + clamped * 1000;
    if (!text) {
      await this.#settle(name, now, until - Date.now());
      return { page: this.#shows(name), text: `${this.#shows(name)} has loaded.` };
    }
    for (;;) {
      now();
      const r = (await this.#shell!.ask(name, "has", text)) as { is: boolean; empty?: boolean } | null;
      if (r && (gone ? !r.is && !r.empty : r.is)) return { page: this.#shows(name), text: gone ? "The text is gone." : "The page shows the text." };
      if (Date.now() > until) throw new No((gone ? "The page still shows that text." : "The page does not show that text. Read the page to see what it shows.") + clampNote);
      if (!this.#frame(name)) throw new No("The page is not on the canvas any more.");
      await sleep(150);
    }
  }
}
