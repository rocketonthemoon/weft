// One terminal for each process. They live outside of the components, so that output is kept while none is shown.
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";

interface Entry { term: Terminal; fit: FitAddon }

export class Terminals {
  #all = new Map<string, Entry>();
  #input: (id: string, text: string) => void;
  #size: (id: string, cols: number, rows: number) => void;

  constructor(input: (id: string, text: string) => void, size: (id: string, cols: number, rows: number) => void) {
    this.#input = input;
    this.#size = size;
  }

  #get(id: string): Entry {
    let e = this.#all.get(id);
    if (!e) {
      const term = new Terminal({
        convertEol: false, scrollback: 5000, fontSize: 12, lineHeight: 1.3, fontFamily: 'Menlo, Monaco, Consolas, "Courier New", monospace',
        theme: { background: "#181818", foreground: "#cccccc", cursor: "#cccccc", selectionBackground: "#264f78" },
      });
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.onData((d) => this.#input(id, d));
      term.onResize(({ cols, rows }) => this.#size(id, cols, rows));
      e = { term, fit };
      this.#all.set(id, e);
    }
    return e;
  }

  write(id: string, data: Uint8Array) {
    this.#get(id).term.write(data);
  }

  clear(id: string) {
    this.#get(id).term.reset();
  }

  /** Shows the terminal in node (a Svelte action). */
  show = (node: HTMLElement, id: string) => {
    const e = this.#get(id);
    if (e.term.element) node.append(e.term.element);
    else e.term.open(node);
    const watch = new ResizeObserver(() => {
      if (!node.clientHeight) return;
      e.fit.fit();
      this.#size(id, e.term.cols, e.term.rows);
    });
    watch.observe(node);
    return { destroy: () => watch.disconnect() };
  };

  forget() {
    for (const e of this.#all.values()) e.term.dispose();
    this.#all.clear();
  }
}
