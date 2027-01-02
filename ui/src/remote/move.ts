// How weft remote moves: its screens lie side by side on one cloth, which is pulled along under the glass.
import { flushSync } from "svelte";
import { MediaQuery } from "svelte/reactivity";
import { still, TIME } from "../live/motion.ts";

/** On a tablet or a computer the threads stay in sight, and what belongs to one opens from the side. */
export const wide = new MediaQuery("min-width: 800px");
/** Here that stands beside the thread, which can be used all the same. */
export const roomy = new MediaQuery("min-width: 1180px");

/** One types on the glass, without Shift+Enter. It can change: a keyboard with a trackpad comes and goes. */
export const touches = new MediaQuery("(hover: none) and (pointer: coarse)");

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

const EASE = "cubic-bezier(0.2, 0, 0, 1)";
/** For the thread between what stands beside it: as that comes or goes, each part of the thread glides to its new place, and does not
 *  jump. The talk keeps to the middle, the title to the left and the buttons of the bar to the right. */
export function glides(node: HTMLElement, jumps: () => boolean) {
  const title = () => node.querySelector(".head-mid, .proj-btn");
  // Without what moves just now: where each part is at the end.
  const at = () => { const b = node.getBoundingClientRect(); return [title()?.getBoundingClientRect().left ?? b.left, b.right, b.left]; };
  let was = at(), win = innerWidth, begun = 0;
  let from = [0, 0, 0];
  let on: Animation[] = [];
  const size = new ResizeObserver(() => {
    on.forEach((a) => a.cancel());
    const now = at();
    const gone = Math.min(1, (performance.now() - begun) / TIME); // it turns round halfway
    const left = [0, 1, 2].map((i) => was[i] - now[i] + (gone < 1 ? from[i] * (1 - gone) ** 3 : 0));
    on = [];
    const turned = win !== innerWidth;
    was = now;
    win = innerWidth;
    begun = 0;
    if (turned || jumps() || still() || !wide.current || left.every((x) => Math.abs(x) < 1)) return;
    from = left;
    begun = performance.now();
    const go = (e: Element, x: number) => { if (e.tagName !== "DIALOG" && Math.abs(x) >= 1) on.push(e.animate([{ translate: `${x}px 0` }, { translate: "0 0" }], { duration: TIME, easing: EASE })); };
    for (const part of node.firstElementChild?.children ?? []) {
      if (!part.matches("header")) { go(part, (left[2] + left[1]) / 2); continue; }
      let side = 0;
      for (const e of part.children) { go(e, left[side]); if (e.matches(".head-mid, .proj-btn")) side = 1; }
    }
  });
  size.observe(node);
  return { destroy: () => size.disconnect() };
}

/** What slides away beside the thread takes no more room from it. */
export function yields(node: HTMLElement) {
  node.addEventListener("outrostart", () => node.classList.add("yields"));
  node.addEventListener("introstart", () => node.classList.remove("yields"));
}

/** The keyboard of an iPhone or iPad lies over the page and does not make it smaller. So weft does that by itself. */
export function aboveKeyboard() {
  const v = window.visualViewport;
  if (!v) return () => {};
  const fit = () => {
    const over = v.scale === 1 && innerHeight - v.height > 80;
    if (over) document.documentElement.style.setProperty("--app-h", `${Math.round(v.height)}px`);
    else document.documentElement.style.removeProperty("--app-h");
    if (over && (v.offsetTop || scrollY)) scrollTo(0, 0);
  };
  v.addEventListener("resize", fit);
  v.addEventListener("scroll", fit);
  return () => { v.removeEventListener("resize", fit); v.removeEventListener("scroll", fit); };
}
