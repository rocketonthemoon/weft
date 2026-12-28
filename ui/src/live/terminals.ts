// One terminal for each process. They live outside of the components, so that output is kept while none is shown.
import type { FitAddon } from "@xterm/addon-fit";
import type { Terminal } from "@xterm/xterm";
import { shell } from "./api.ts";
import { fontName, usual, type Values } from "./settings.ts";

interface Entry { term: Terminal; fit: FitAddon }
type PendingOp = { kind: "write"; data: Uint8Array; read?: () => void } | { kind: "clear" };
interface Pending { ops: PendingOp[]; node?: HTMLElement; resize?: ResizeObserver }
interface XtermMods {
  Terminal: typeof import("@xterm/xterm").Terminal;
  FitAddon: typeof import("@xterm/addon-fit").FitAddon;
  WebLinksAddon: typeof import("@xterm/addon-web-links").WebLinksAddon;
}

const windows = navigator.userAgent.includes("Windows");
const mac = navigator.userAgent.includes("Mac OS");

/** What the terminal leaves to weft and to the system: false. All other keys go to the program in it. */
function keys(e: KeyboardEvent, term: Terminal) {
  if (e.key === "F6") return false; // to the next part of the window
  if (mac ? e.metaKey : e.ctrlKey) {
    if (e.code === "KeyJ" || e.code === "KeyB") return false; // the panes, and to the agent
    if (/^(Equal|Minus|Digit0)$/.test(e.code) && !e.altKey && (!e.shiftKey || e.code === "Equal")) return false; // the size of the text
  }
  if (e.ctrlKey && e.shiftKey && e.code === "Backquote") return false;
  if (mac || !e.ctrlKey || e.altKey) return true;
  if (e.code === "KeyV" && (e.shiftKey || windows)) return false; // pastes
  if (e.code === "KeyC" && (e.shiftKey || (windows && term.hasSelection()))) {
    if (e.type === "keydown" && term.hasSelection()) {
      navigator.clipboard.writeText(term.getSelection()).catch(() => {});
      if (!e.shiftKey) term.clearSelection();
    }
    e.preventDefault();
    return false;
  }
  return true;
}

/** A link opens in the person's own browser, where they are signed in: some sign-in pages refuse to work elsewhere. */
function follow(e: MouseEvent, address: string) {
  if (e.button) return;
  const url = URL.parse(address);
  if (!url || (url.protocol !== "https:" && url.protocol !== "http:")) return;
  if (shell?.openWeb && url.protocol === "https:") shell.openWeb(url.href);
  else window.open(url.href, "_blank", "noopener");
}

const looks = (v: Values) => ({ fontSize: v["terminal.fontSize"], fontFamily: `${fontName(v["terminal.fontFamily"])}"JetBrains Mono Variable", Menlo, Monaco, Consolas, "Courier New", monospace`, cursorBlink: v["terminal.cursorBlink"], scrollback: v["terminal.scrollback"] });

export class Terminals {
  #all = new Map<string, Entry>();
  #pending = new Map<string, Pending>();
  #mods: XtermMods | null = null;
  #loading: Promise<XtermMods> | null = null;
  #gen = 0;
  #looks = looks(usual);
  #last = { cols: 80, rows: 24 }; // a new one starts in the size of the last, or its first line breaks too early
  #input: (id: string, text: string) => void;
  #size: (id: string, cols: number, rows: number) => void;

  constructor(input: (id: string, text: string) => void, size: (id: string, cols: number, rows: number) => void) {
    this.#input = input;
    this.#size = (id, cols, rows) => { this.#last = { cols, rows }; size(id, cols, rows); };
  }

  #load(): Promise<XtermMods> {
    return (this.#loading ??= Promise.all([
      import("@xterm/xterm"),
      import("@xterm/addon-fit"),
      import("@xterm/addon-web-links"),
      import("@xterm/xterm/css/xterm.css"),
    ]).then(([x, f, w]) => (this.#mods = { Terminal: x.Terminal, FitAddon: f.FitAddon, WebLinksAddon: w.WebLinksAddon })));
  }

  #wait(id: string): Pending {
    let p = this.#pending.get(id);
    if (!p) {
      p = { ops: [] };
      this.#pending.set(id, p);
      const gen = this.#gen;
      this.#load().then((mods) => {
        if (gen !== this.#gen) return;
        const pend = this.#pending.get(id);
        this.#pending.delete(id);
        const e = this.#create(id, mods);
        if (pend) {
          if (pend.node) this.#mount(id, e, pend.node, pend.resize);
          for (const op of pend.ops) {
            if (op.kind === "clear") e.term.reset();
            else e.term.write(op.data, op.read);
          }
        }
      }).catch(() => {});
    }
    return p;
  }

  #create(id: string, mods: XtermMods): Entry {
    let e = this.#all.get(id);
    if (!e) {
      const term = new mods.Terminal({
        ...this.#last, convertEol: false, lineHeight: 1.25, minimumContrastRatio: 4.5, ...this.#looks,
        theme: {
          background: "#131313", foreground: "#dadad8", cursor: "#f1f0ed", cursorAccent: "#131313", selectionBackground: "#505050",
          black: "#2e2e2e", red: "#f68c74", green: "#9dcb8e", yellow: "#e8c95f", blue: "#a5c6d4", magenta: "#e59bcb", cyan: "#a5c6d4", white: "#dadad8",
          brightBlack: "#a6a6a3", brightRed: "#f9ab99", brightGreen: "#b7dbab", brightYellow: "#efd98b", brightBlue: "#c3dae3", brightMagenta: "#eebadb", brightCyan: "#c3dae3", brightWhite: "#f1f0ed",
        },
      });
      const says = (address = "") => { if (term.element) term.element.title = address; }; // the text of a link can say something else
      const hints = { hover: (_: MouseEvent, address: string) => says(address), leave: () => says() };
      term.options.linkHandler = { activate: follow, ...hints };
      term.loadAddon(new mods.WebLinksAddon(follow, hints));
      const fit = new mods.FitAddon();
      term.loadAddon(fit);
      term.attachCustomKeyEventHandler((e) => keys(e, term));
      term.onData((d) => this.#input(id, d));
      term.onResize(({ cols, rows }) => this.#size(id, cols, rows));
      e = { term, fit };
      this.#all.set(id, e);
    }
    return e;
  }

  #mount(id: string, e: Entry, node: HTMLElement, existing?: ResizeObserver) {
    if (e.term.element) {
      node.append(e.term.element);
      // What was drawn in the moment it was put away was measured without a size: its letters would stand far apart.
      e.term.refresh(0, e.term.rows - 1);
    } else e.term.open(node);
    const watch = existing ?? new ResizeObserver(() => {
      if (!node.clientHeight) return;
      e.fit.fit();
      this.#size(id, e.term.cols, e.term.rows);
    });
    if (!existing) watch.observe(node);
    else if (node.clientHeight) { e.fit.fit(); this.#size(id, e.term.cols, e.term.rows); }
    return watch;
  }

  /** What the person set, also for the terminals that are open. */
  set(v: Values) {
    this.#looks = looks(v);
    for (const [id, e] of this.#all) {
      Object.assign(e.term.options, this.#looks);
      if (!e.term.element?.isConnected || !e.term.element.clientHeight) continue; // it is measured when it is shown
      e.fit.fit();
      this.#size(id, e.term.cols, e.term.rows);
    }
  }

  focus(id: string) {
    this.#all.get(id)?.term.focus();
  }

  write(id: string, data: Uint8Array, read?: () => void) {
    if (this.#mods) this.#create(id, this.#mods).term.write(data, read);
    else this.#wait(id).ops.push({ kind: "write", data, read });
  }

  clear(id: string) {
    if (this.#mods) this.#create(id, this.#mods).term.reset();
    else this.#wait(id).ops.push({ kind: "clear" });
  }

  /** Shows the terminal in node (a Svelte action). */
  show = (node: HTMLElement, id: string) => {
    if (this.#mods) {
      const e = this.#create(id, this.#mods);
      const watch = this.#mount(id, e, node);
      return { destroy: () => watch.disconnect() };
    }
    const p = this.#wait(id);
    p.node = node;
    const watch = new ResizeObserver(() => {
      const e = this.#all.get(id);
      if (!e || !node.clientHeight) return;
      e.fit.fit();
      this.#size(id, e.term.cols, e.term.rows);
    });
    watch.observe(node);
    p.resize = watch;
    return {
      destroy: () => {
        watch.disconnect();
        if (p.node === node) { p.node = undefined; p.resize = undefined; }
      },
    };
  };

  forget() {
    this.#gen++;
    for (const p of this.#pending.values()) p.resize?.disconnect();
    this.#pending.clear();
    for (const e of this.#all.values()) e.term.dispose();
    this.#all.clear();
  }
}
