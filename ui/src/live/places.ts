// Where the person was in a list, so that it is there again when they come back to it.

const places = new Map<string, number>();

/** An action for what scrolls. `key` names what it shows now; "" keeps nothing. */
export function place(node: HTMLElement, key: string) {
  let end = 0; // until then it waits for a list that still grows
  let to = 0;
  const go = () => {
    if (!end) return;
    node.scrollTop = to;
    if (Math.abs(node.scrollTop - to) < 2 || performance.now() > end) end = 0;
  };
  const byHand = () => (end = 0);
  const note = () => { if (end) go(); else if (key) places.set(key, node.scrollTop); };
  const grown = new MutationObserver(go);
  const back = () => { to = places.get(key) ?? 0; end = performance.now() + 1200; go(); };
  grown.observe(node, { childList: true, subtree: true });
  node.addEventListener("scroll", note, { passive: true });
  for (const what of ["wheel", "pointerdown", "keydown"]) node.addEventListener(what, byHand, { passive: true });
  if (places.has(key)) back();
  return {
    update(next: string) { if (next !== key) { key = next; back(); } },
    destroy() { grown.disconnect(); },
  };
}
