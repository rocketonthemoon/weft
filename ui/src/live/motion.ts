// How weft moves. Everything is one cloth: what opens comes out from behind its neighbour, and the strip over what is
// chosen slides on to the next one. Each movement can be turned round halfway, and none makes the person wait:
// where things stand is final at once, only the picture glides there.
import { cubicOut } from "svelte/easing";

export const TIME = 220;
const EASE = "cubic-bezier(0.2, 0, 0, 1)";
/** Who asked the computer for less motion gets none, and who drags an edge moves it by hand. */
export const still = () => matchMedia("(prefers-reduced-motion: reduce)").matches || document.body.classList.contains("sizing");

/** A pane that comes and goes over an edge of the window. It can turn round on its way. */
export const slide = (_: Element, { from, now = false }: { from: "left" | "right" | "below"; now?: boolean }) => ({
  duration: now || still() ? 0 : TIME,
  easing: cubicOut,
  css: (_t: number, u: number) => `translate: ${from === "below" ? `0 ${u * 100}%` : `${from === "left" ? -u * 100 : u * 100}% 0`}`,
});

/** Lets elements glide from where they were seen last. `before` is taken before the change, the rest after it. */
export function glideAll(before: Map<Element, DOMRect>) {
  if (still()) return;
  for (const [el, was] of before) {
    if (!el.isConnected || !was.width) continue;
    moving.get(el)?.cancel();
    const now = el.getBoundingClientRect();
    const [dx, dy] = [was.right - now.right, was.bottom - now.bottom]; // what is pushed lies at the right or below
    if (now.width && (Math.abs(dx) >= 1 || Math.abs(dy) >= 1)) moving.set(el, el.animate([{ translate: `${dx}px ${dy}px` }, { translate: "0 0" }], { duration: TIME, easing: EASE }));
  }
}

const moving = new WeakMap<Element, Animation>();
/** Lets an element glide from where it was seen last, `dx` to the right of where it is now. */
export function glideFrom(el: Element | null | undefined, left: number, frames: Keyframe = {}) {
  if (!el) return;
  moving.get(el)?.cancel();
  const dx = left - el.getBoundingClientRect().left;
  if (still() || Math.abs(dx) < 1) return;
  moving.set(el, el.animate([{ translate: `${dx}px 0`, ...frames }, { translate: "0 0", ...frames }], { duration: TIME, easing: EASE }));
}

// What is chosen has a strip, its ::before, that lies over the lines and joins what it opens.
const WITH_STRIP = '.weft > nav > button, aside .row, aside .commit, [role="tablist"] > [role="tab"], .files > .tab';
const on = (el: Element) => el.classList.contains("on") || el.getAttribute("aria-pressed") === "true" || el.getAttribute("aria-selected") === "true";
const wasOn = (m: MutationRecord) => (m.attributeName === "class" ? /(^|\s)on(\s|$)/.test(m.oldValue ?? "") : m.oldValue === "true");

/** A Svelte action for the whole window: the strip over what is chosen slides to what is chosen next. */
export function strips(root: HTMLElement) {
  const watch = new MutationObserver((all) => {
    const left = new Set<Element>();
    for (const m of all) if (m.target instanceof Element && wasOn(m) && !on(m.target) && m.target.matches(WITH_STRIP)) left.add(m.target);
    if (!left.size || still()) return;
    for (const old of left) {
      const next = [...(old.parentElement?.children ?? [])].filter((e) => e !== old && on(e) && e.matches(WITH_STRIP));
      if (next.length !== 1) continue; // several are chosen at once, or none
      const [a, b] = [old.getBoundingClientRect(), next[0].getBoundingClientRect()];
      if (!a.width || !b.width) continue;
      const across = Math.abs(a.left - b.left) > 1;
      const inset = across ? `0 ${b.right - a.right}px 0 ${a.left - b.left}px` : `${a.top - b.top}px 0 ${b.top - a.top}px 0`;
      next[0].animate([{ inset }, { inset: "0" }], { duration: TIME, easing: EASE, pseudoElement: "::before" });
    }
  });
  watch.observe(root, { attributes: true, subtree: true, attributeOldValue: true, attributeFilter: ["class", "aria-pressed", "aria-selected"] });
  return { destroy: () => watch.disconnect() };
}
