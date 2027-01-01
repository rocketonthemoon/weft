/**
 * Calls `onmove` as soon as an element is somewhere else, whatever moved it: a longer text above it, a smaller message box
 * below it, scrolling. The browser watches the place where it is now, so that nothing runs while it stays there.
 */
export function watchMove(el: Element, onmove: () => void): () => void {
  let io: IntersectionObserver | undefined;
  let timer = 0;
  let was: DOMRect | undefined;
  const moved = () => { const r = el.getBoundingClientRect(); return !was || Math.abs(r.top - was.top) >= 1 || Math.abs(r.left - was.left) >= 1; };
  const look = (threshold = 1) => {
    io?.disconnect();
    clearTimeout(timer);
    onmove();
    const r = (was = el.getBoundingClientRect());
    if (!r.width || !r.height) return;
    const page = document.documentElement;
    const edge = (n: number) => `${-Math.floor(n)}px`;
    let first = true;
    io = new IntersectionObserver(([seen]) => {
      // The first report tells of the frame before. What moved since then is not always reported again.
      if (first && seen.intersectionRatio && moved()) return look();
      const now = seen.intersectionRatio;
      if (now !== threshold) {
        if (!first) return look();
        if (now) return look(now); // a part of it is cut off where it is
        timer = window.setTimeout(() => look(1e-7), 1000);
      }
      first = false;
    }, { rootMargin: `${edge(r.top)} ${edge(page.clientWidth - r.right)} ${edge(page.clientHeight - r.bottom)} ${edge(r.left)}`, threshold: Math.min(1, Math.max(0, threshold)) || 1 });
    io.observe(el);
  };
  const size = new ResizeObserver(() => look());
  size.observe(el);
  const scrolled = () => { if (moved()) look(); };
  document.addEventListener("scroll", scrolled, { capture: true, passive: true });
  return () => {
    document.removeEventListener("scroll", scrolled, { capture: true });
    io?.disconnect();
    size.disconnect();
    clearTimeout(timer);
  };
}
