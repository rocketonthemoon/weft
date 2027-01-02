// The way back. Everything that opens over the page, and every thread that one goes on to, is a layer. The browser's history
// has as many entries of weft's as there are layers, so that Back closes the last one, and what was closed in another way leaves
// no entry behind that does nothing.

interface Layer {
  close: () => void;
  /** Escape closes it, also if the focus is elsewhere or went away with what had it. */
  anywhere: () => boolean;
  /** What it is in the page. Once that slides away, nobody can use it, and a key is for what lies under it. */
  node?: HTMLElement;
  /** Back or Escape closes it just now. */
  closing?: number;
}

const layers: Layer[] = [];
/** Entries of weft's in the history. */
let depth = 0;
/** weft itself goes back in the history, and waits for it to arrive. */
let going = 0;
let timer = 0;
/** The browser has shown the movement already, as it does when one swipes back. */
let swiped = false;
export const wasSwiped = () => swiped;

const at = (state: unknown) => Number((state as { weft?: number } | null)?.weft) || 0;
const settle = (ms = 0) => { clearTimeout(timer); timer = window.setTimeout(even, ms); };

/** Makes the history as long as there are layers. */
function even() {
  if (going) return;
  const want = layers.filter((l) => !l.closing).length;
  try {
    while (depth < want) history.pushState({ weft: depth + 1 }, ""), depth++;
    if (depth > want) {
      going = window.setTimeout(() => { going = 0; depth = at(history.state); settle(); }, 1000); // it did not arrive
      history.go(want - depth);
    }
  } catch { /* the browser allows no more of it for now */ }
}

/** `close` is what Back does, as long as the layer is there. Gives back what takes it away. */
export function layer(close: () => void, anywhere = () => false, node?: HTMLElement): () => void {
  const me: Layer = { close, anywhere, node };
  layers.push(me);
  settle();
  return () => {
    const i = layers.indexOf(me);
    if (i < 0) return;
    clearTimeout(me.closing);
    layers.splice(i, 1);
    settle();
  };
}

/** For a menu: it is a layer while it is in the page. */
export function closes(_node: HTMLElement, close: () => void) {
  let now = close;
  return { update: (next: () => void) => void (now = next), destroy: layer(() => now()) };
}

function shut(l: Layer) {
  l.closing = window.setTimeout(() => { l.closing = undefined; settle(); }, 1000); // it stays after all
  l.close();
}

function onPop(e: PopStateEvent) {
  const was = depth;
  depth = at(e.state);
  if (going) {
    clearTimeout(going);
    going = 0;
    return settle();
  }
  swiped = !!(e as { hasUAVisualTransition?: boolean }).hasUAVisualTransition;
  // Forward goes nowhere: what was closed is not kept. settle() goes back to where the person is.
  // One step back closes one thing, also if what opened last has no entry yet.
  const open = layers.filter((l) => !l.closing);
  for (const l of open.slice(Math.max(0, open.length - Math.max(0, was - depth))).reverse()) shut(l);
  swiped = false;
  settle(50);
}

function onKey(e: KeyboardEvent) {
  const top = layers.findLast((l) => !l.closing && !l.node?.inert); // a second press closes the next one, also while the first still leaves
  if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || !top?.anywhere()) return;
  e.preventDefault();
  shut(top);
  settle();
}

/** Once, when the app begins. */
export function listen(): () => void {
  depth = at(history.state);
  addEventListener("popstate", onPop);
  addEventListener("keydown", onKey);
  return () => { removeEventListener("popstate", onPop); removeEventListener("keydown", onKey); };
}
