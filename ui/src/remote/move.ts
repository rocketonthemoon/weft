// How weft remote moves: its screens lie side by side on one cloth, which is pulled along under the glass.
import { flushSync } from "svelte";
import { MediaQuery } from "svelte/reactivity";

/** On a tablet or a computer the threads stay in sight, and what belongs to one opens from the side. */
export const wide = new MediaQuery("min-width: 900px");
/** Here that stands beside the thread, which can be used all the same. */
export const roomy = new MediaQuery("min-width: 1180px");

type Doc = Document & { startViewTransition?: (change: () => void) => { finished: Promise<void>; ready: Promise<void> } };

let pulls = 0;

/** Goes on to the next screen, or back to the one before. `change` is made at once where nothing can or should move. */
export function pull(way: "on" | "back", change: () => void) {
  const doc = document as Doc;
  if (!doc.startViewTransition || doc.hidden || wide.current || matchMedia("(prefers-reduced-motion: reduce)").matches) return change();
  const html = doc.documentElement;
  const mine = ++pulls;
  html.dataset.pull = way;
  const t = doc.startViewTransition(() => flushSync(change));
  t.ready.catch(() => {}); // another one came first, and the change is made all the same
  t.finished.finally(() => { if (mine === pulls) delete html.dataset.pull; });
}

/**
 * For what lies over the screen and has a transition: `enter` runs as it comes, `leave` as soon as it goes, not only after
 * it has slid away. So the focus is back where it belongs at once. It can turn round on its way.
 */
export function overlay(node: HTMLElement, enter: () => () => void) {
  let leave: (() => void) | undefined = enter();
  const go = () => { leave?.(); leave = undefined; node.classList.add("going"); node.inert = true; };
  const come = () => { node.classList.remove("going"); node.inert = false; leave ??= enter(); };
  // They don't bubble, and it may be a part of `node` that slides.
  node.addEventListener("outrostart", go, true);
  node.addEventListener("introstart", come, true);
  return { destroy() { leave?.(); } };
}
