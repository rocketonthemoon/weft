/**
 * Follows the mouse from a press until its button is let go. The hold on the mouse (pointer capture) can be lost while
 * the button is still down, which happens now and then. So the window listens too, and the pull ends only once the
 * button is up. el holds the mouse. Returns what ends it earlier.
 */
export function pull(el: HTMLElement, e: PointerEvent, move: (m: PointerEvent) => void, end: () => void): () => void {
  const button = e.button === 1 ? 4 : 1;
  const over = new AbortController();
  const stop = () => {
    if (over.signal.aborted) return;
    over.abort();
    if (el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    end();
  };
  const on = (what: "pointermove" | "pointerup" | "pointercancel", fn: (m: PointerEvent) => void) =>
    addEventListener(what, (m) => { if (m.pointerId === e.pointerId) fn(m); }, { signal: over.signal, capture: true });
  el.setPointerCapture(e.pointerId);
  on("pointermove", (m) => { if (m.buttons & button) move(m); else stop(); });
  on("pointerup", (m) => { move(m); stop(); }); // a quick last movement only comes with it
  on("pointercancel", stop);
  addEventListener("blur", stop, { signal: over.signal });
  return stop;
}
