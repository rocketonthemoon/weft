// Talks to weft's core, and to the desktop shell around this page.
import type { Schedule } from "./agentTypes.ts";
import type { Kept } from "./canvas.ts";

export interface Project { id: number; folder: string; name: string; openedAt: number }
export interface Process {
  id: string; name: string; command: string; dir: string; setup?: string; foundIn?: string; means?: string; typed?: boolean; pages: boolean; static?: boolean;
}
export interface Running extends Process { status: "waiting" | "setup" | "running" | "ended"; ready?: boolean; stage?: string; code: number; address: string; problem?: string; quiet?: boolean; own?: boolean; by?: string }
export interface Check { id: string; name: string; command: string; dir: string; foundIn?: string; means?: string; on: boolean; own?: boolean; agent?: boolean }
/** The project's own checks. Nothing runs until the person chose. asks: a script is another one now. */
export interface Checks { set: boolean; asks?: boolean; repair: boolean; list: Check[]; gone?: Check[]; last: Record<string, { status: "running" | "passed" | "failed" | "stopped"; output?: string; ms?: number }> }
export interface State {
  launch: string; mended: string; rev: number; app: string; projects: Project[] | null; project: Project | null; approved: boolean; changedScripts?: string[]; plan: Process[]; processes: Running[]; checks: Checks | null; schedules: Schedule[] | null; routes: string[]; sources: Record<string, string>; canvas?: Partial<Kept>;
}

export type PageMessage =
  | { kind: "moved"; name: string; address: string; title: string; used: boolean; paper?: string }
  | { kind: "press"; name: string; agent?: boolean }
  | { kind: "back"; name: string }
  | { kind: "took"; name: string; key: string }
  | { kind: "file"; name: string }
  | { kind: "alt"; name: string; on: boolean }
  | { kind: "chord"; name: string; key: "v" | "s" | "h" | "c" }
  | { kind: "changed"; name: string; paper?: string }
  | { kind: "health"; name: ""; now: "fine" | "stuck" | "gone" }
  | { kind: "fullscreen"; name: ""; on: boolean }
  | { kind: "hover"; name: string; id: number; label: string; box?: Rect; parentBox?: Rect; place?: number[] }
  | { kind: "boxes"; name: string; boxes: Box[] }
  | { kind: "pins"; name: string; pins: { id: number; x: number; y: number }[] }
  | { kind: "export"; name?: ""; done: number; total: number }
  | { kind: "links"; name: string; links: string[] }
  | { kind: "web"; name: string; address: string; title: string; back: boolean; forward: boolean; loading: boolean; no: string }
  | { kind: "web-press" | "web-gone"; name: string }
  | { kind: "wheel"; name: string; dx: number; dy: number; x: number; y: number; zoom: boolean };

export interface Rect { x: number; y: number; width: number; height: number }

export interface Box extends Rect { id: number; round: string }

export interface ExportJob {
  kind: "png" | "pdf" | "video" | "canvas"; name: string; pages: { address?: string; html?: string; path: string }[]; element?: { place: number[]; tag: string };
  width: number; height: number; scale?: number; whole?: boolean; seconds?: number; fps?: number; data?: string;
}
export interface Exported { saved?: string; count?: number; stopped?: boolean; problem?: string }

export interface WeftShell {
  onPage(fn: (m: PageMessage) => void): void;
  endPages(): Promise<void>; // the pages of the app on the canvas, when they hang
  chooseFolder(): Promise<string | null>;
  takeLaunchFolder?(): Promise<string>;
  onOpenFolder?(fn: (folder: string) => void): void;
  cliStatus?(): Promise<{ installed: boolean; path: string; fallbackPath?: string; onPath: boolean; platform: string } | null>;
  installCli?(): Promise<{ installed: boolean; path: string; usedFallback: boolean; onPath: boolean; message: string } | null>;
  uninstallCli?(): Promise<{ removed: boolean; paths: string[]; skipped: string[]; message: string } | null>;
  keepDraft(folder: string, text: string): Promise<void>;
  keepDraftNow(folder: string, text: string | null): boolean; // waits; only for a window that closes
  readDraft(folder: string): Promise<unknown>;
  onExport(fn: () => void): void;
  onComment(fn: () => void): void;
  onCalled(fn: (thread: string) => void): void;
  notify(m: { title: string; body: string; thread: string }): Promise<void>;
  onSearch(fn: () => void): void;
  onMenu(fn: (what: "details" | "woke" | "save" | "save-all" | "close-file" | "settings" | "ending" | "left" | "right" | "bottom" | "open" | "home" | "keys" | "terminal" | "zoom" | "page" | "pages" | "goto" | "part-next" | "part-before" | "larger" | "smaller" | "usual" | "write" | "commands") => void): void;
  export(job: ExportJob): Promise<Exported>;
  stopExport(): Promise<void>;
  showExport(): Promise<void>;
  menus?(): Promise<string[]>; // the names of the app's menus, where weft shows them itself (Windows)
  openMenu?(at: number, x: number, y: number): Promise<void>; // until it is closed
  revealPath(root: string, rel: string): Promise<boolean>;
  newer(): Promise<string>;
  getNewer(): Promise<void>;
  openPage(address: string): Promise<void>;
  clearCache?(): Promise<void>;
  front(): Promise<void>; // brings the window to the front
  openWeb(address: string): Promise<void>;
  textSize(percent: number): Promise<void>;
  /** The tabs with pages of the web, one for each thread of an agent. */
  web(what: "open" | "soon" | "rest" | "read" | "show" | "picture" | "sound" | "close" | "back" | "forward" | "again" | "go" | "end" | "forget", id?: string, m?: unknown): Promise<unknown>;
  /** A picture of an artboard, drawn where nobody sees it. */
  draw(html: string, name: string, scale?: number): Promise<string | null>;
  /** A headless CDP picture of a page (supports viewport, fullPage, selector/rect, scale). */
  capturePage?(opts: { url?: string; name?: string; viewport?: { width: number; height: number }; fullPage?: boolean; selector?: string; rect?: Rect; scale?: number }): Promise<{ is?: string; no?: string } | null>;
  still(on: boolean): Promise<void>; // the window stays as it looks now, whatever weft shows below that
  capture(rect: Rect): Promise<string | null>;
  captureWindow?(): Promise<string | null>;
  describe(name: string, rect: Rect): Promise<{ element: string; component: string; file: string; place: number[] } | null>;
  ask(name: string, what: string, ...args: unknown[]): Promise<unknown>;
  hands(what: "act" | "run" | "motion" | "log" | "errors" | "diff-picture" | "variation" | "returned" | "took" | "came" | "rest", name: string, m?: object | boolean): Promise<unknown>;
  trace(name: string, places: number[][], words?: { place: number[]; text: string }[]): Promise<{ nodes: { up: number }[]; ask: number[]; codes: string[] } | null>;
  platform: string;
  version: string;
}

export const shell = (globalThis as unknown as { weftShell?: WeftShell }).weftShell;

export async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  let r: Response;
  const asked = performance.now();
  try {
    r = await fetch(path, { method, headers: body ? { "Content-Type": "application/json" } : {}, body: body ? JSON.stringify(body) : undefined });
  } catch {
    throw Object.assign(new Error("weft's core does not answer right now. Try again in a moment."), { asked });
  }
  const data = await r.json().catch(() => ({}));
  // A core that was just started says this too, until the window has opened the project there again.
  const elsewhere = data.error === "Another project is open now.";
  if (!r.ok) throw Object.assign(new Error(data.error ?? `weft's core answered ${r.status}.`), { sure: r.status === 428, status: r.status, asked: elsewhere ? asked : undefined });
  return data as T;
}

/** Sizes of the panes in pixels; 0 is weft's own size. */
export interface Layout { left: number; right: number; bottom: number; leftShut: boolean; rightShut: boolean; rightSet: boolean; bottomShut: boolean; threads: boolean }
export const getLayout = () => call<Layout>("GET", "/live/layout");
export const keepCanvas = (project: number, c: Kept) => call("POST", `/live/canvas?project=${project}`, c);
let laid: Promise<unknown> = Promise.resolve();
/** One after the other, so that the last one is what stays. */
export const setLayout = (l: Layout) => {
  const now = laid.then(() => call<Layout>("POST", "/live/layout", l));
  laid = now.catch(() => {});
  return now;
};
/** What the home screen says of a project. */
export interface About { id: number; place: string; gone: boolean; branch: string; kinds: string[]; commands: string[]; reads: string[] }
export const home = () => call<About[]>("GET", "/live/home");
export const closeProject = () => call<State>("POST", "/live/projects/close", {});
export const getState = () => call<State>("GET", "/live/state");
/** Opens a folder. For one that is rarely meant as a project, the core answers 428 (e.sure). */
export const openProject = (folder: string, sure = false): Promise<State> => call<State>("POST", "/live/projects", { folder, sure });
/** Which app an address belongs to. It fails if nothing answers there. */
export const lookAt = (address: string) => call<{ app: string }>("POST", "/live/app", { address, look: true });
export const openApp = (address: string) => call<State>("POST", "/live/app", { address });
export const run = (project: number, processes: Process[]) => call<State>("POST", "/live/run", { project, processes });
export const findChecks = (project: number) => call<Checks>("GET", `/live/checks?project=${project}`);
export const setChecks = (project: number, c: { list: Check[]; gone: Check[]; repair: boolean }) => call<Checks>("POST", `/live/checks?project=${project}`, c);
/** What an agent proposes, as the person can choose it: without what is there already, and with what each command stands for. */
export const lookAtRun = (project: number, processes: Process[]) => call<{ processes: Process[] }>("POST", `/live/run/look?project=${project}`, { processes });
export const lookAtChecks = (project: number, list: Omit<Check, "id">[]) => call<{ list: Check[]; left: number }>("POST", `/live/checks/look?project=${project}`, { list });
/** The person writes to an agent: weft looks how the project does before that changes it. */
export const readyChecks = (project: number) => call("POST", `/live/checks/ready?project=${project}`, {});
export const runChecks = (project: number, on: boolean) => call("POST", `/live/checks/${on ? "run" : "stop"}?project=${project}`, {});
export const openShell = (project: number) => call<State>("POST", "/live/shells", { project });
export const closeShell = (id: string) => call<State>("POST", "/live/shells/close", { id });
export const restart = (id = "") => call<State>("POST", "/live/restart", { id });
export const stop = (id = "") => call<State>("POST", "/live/stop", { id });

type FromCore = { type: "state"; state: State } | { type: "clear"; id: string } | { type: "output"; id: string; data?: string }
  | { type: "threads" | "thread" | "entries" | "variations"; value: unknown } | { type: "do"; id: string; value: unknown } | { type: "leave"; id: string };

/** Keeps a socket to the core open. After a break it gets the state and the output again. */
export function listen(on: { state(s: State): void; clear(id: string): void; output(id: string, data: Uint8Array, read?: () => void): void; told(type: "threads" | "thread" | "entries" | "variations", value: unknown): void; errand(id: string, value: unknown, asks: (on: boolean) => void): Promise<object>; leave(id: string): void; again(): void }) {
  let socket: WebSocket;
  let before = false;
  const open = () => {
    socket = new WebSocket(location.origin.replace(/^http/, "ws") + "/live/ws");
    socket.binaryType = "arraybuffer";
    socket.onopen = () => {
      if (before) on.again();
      before = true;
    };
    socket.onmessage = (e) => {
      if (typeof e.data !== "string") {
        const b = new Uint8Array(e.data as ArrayBuffer);
        const id = new TextDecoder().decode(b.subarray(2, 2 + b[1]));
        const from = socket;
        const n = b.length - 2 - b[1];
        return on.output(id, b.subarray(2 + b[1]), () => { if (from.readyState === WebSocket.OPEN) from.send(JSON.stringify({ type: "read", id, cols: n })); });
      }
      const m = JSON.parse(e.data) as FromCore;
      if (m.type === "state") on.state(m.state);
      else if (m.type === "clear") on.clear(m.id);
      else if (m.type === "output" && m.data) on.output(m.id, Uint8Array.from(atob(m.data), (c) => c.charCodeAt(0)));
      else if (m.type === "leave") on.leave(m.id);
      else if (m.type === "do") {
        // The answer goes where the question came from: a new connection knows nothing of it.
        const from = socket;
        const say = (type: string, value?: object | boolean) => { if (from.readyState === WebSocket.OPEN) from.send(JSON.stringify({ type, id: m.id, value })); };
        say("got");
        on.errand(m.id, m.value, (on) => say("asks", on)).then((value) => say("done", value));
      } else if (m.type === "threads" || m.type === "thread" || m.type === "entries" || m.type === "variations") on.told(m.type, m.value);
    };
    socket.onclose = () => setTimeout(open, 1000);
  };
  open();
  const send = (m: object) => socket.readyState === WebSocket.OPEN && socket.send(JSON.stringify(m));
  return {
    input(id: string, text: string) {
      let raw = "";
      for (const b of new TextEncoder().encode(text)) raw += String.fromCharCode(b);
      send({ type: "input", id, data: btoa(raw) });
    },
    size: (id: string, cols: number, rows: number) => send({ type: "size", id, cols, rows }),
  };
}
