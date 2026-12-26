/** A row of tabs (a Svelte action): the chosen one is always in sight, and the wheel scrolls sideways. */
export function tabRow(node: HTMLElement, chosen: unknown) {
  void chosen;
  const look = () => requestAnimationFrame(() => {
    node.style.scrollPaddingLeft = `${(node.querySelector<HTMLElement>(".first")?.offsetWidth ?? 0) + 3}px`; // that one stays, and the others go below it
    node.querySelector(".on:not(.first)")?.scrollIntoView({ inline: "nearest", block: "nearest" });
  });
  const wheel = (e: WheelEvent) => {
    if (e.deltaX || !e.deltaY || node.scrollWidth <= node.clientWidth) return;
    node.scrollLeft += e.deltaMode ? e.deltaY * 18 : e.deltaY;
    e.preventDefault();
  };
  node.addEventListener("wheel", wheel, { passive: false });
  const room = new ResizeObserver(look);
  room.observe(node);
  look();
  return { update: look, destroy: () => { room.disconnect(); node.removeEventListener("wheel", wheel); } };
}
