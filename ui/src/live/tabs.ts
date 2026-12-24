/** A row of tabs (a Svelte action): the chosen one is always in sight, and the wheel scrolls sideways. */
export function tabRow(node: HTMLElement, chosen: unknown) {
  void chosen;
  const look = () => requestAnimationFrame(() => node.querySelector(".on")?.scrollIntoView({ inline: "nearest", block: "nearest" }));
  const wheel = (e: WheelEvent) => {
    if (e.deltaX || !e.deltaY || node.scrollWidth <= node.clientWidth) return;
    node.scrollLeft += e.deltaMode ? e.deltaY * 18 : e.deltaY;
    e.preventDefault();
  };
  node.addEventListener("wheel", wheel, { passive: false });
  look();
  return { update: look, destroy: () => node.removeEventListener("wheel", wheel) };
}
