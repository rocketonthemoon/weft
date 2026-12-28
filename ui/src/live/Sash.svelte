<script lang="ts">
  // The edge of a pane. Drag it to make the pane larger or smaller, and far enough to shut it. A double click
  // brings back weft's own size. With the keyboard: arrows, and Enter to shut or open.
  let { side, name, size, min, max, usual, shut = false, onsize, onshut, ondone }: {
    side: "left" | "right" | "bottom"; name: string; size: number; min: number; max: number; usual: number; shut?: boolean;
    onsize: (n: number) => void; onshut: (shut: boolean) => void; ondone: () => void;
  } = $props();

  let held = $state(false);
  const fit = (n: number) => Math.round(Math.max(min, Math.min(max, n)));

  function drag(e: PointerEvent) {
    if (e.button) return;
    const edge = e.currentTarget as HTMLElement;
    edge.setPointerCapture(e.pointerId);
    held = true;
    document.body.classList.add("sizing"); // pages leave the mouse alone meanwhile
    const from = { x: e.clientX, y: e.clientY, size: shut ? 0 : size };
    let want = from.size;
    const move = (m: PointerEvent) => {
      want = from.size + (side === "left" ? m.clientX - from.x : side === "right" ? from.x - m.clientX : from.y - m.clientY);
      const small = want < min / 2;
      // The bottom pane goes away with this edge, so it only shuts once the mouse lets go.
      if (side !== "bottom" && small !== shut) onshut(small);
      if (!small || side === "bottom") onsize(fit(want));
    };
    // The window hears it too if the edge did not get hold of the mouse, which happens now and then.
    const over = new AbortController();
    const on = (what: string, fn: (m: PointerEvent) => void) => addEventListener(what as "pointerup", fn, { signal: over.signal });
    const end = () => {
      if (over.signal.aborted) return;
      over.abort();
      held = false;
      document.body.classList.remove("sizing");
      if (side === "bottom" && want < min / 2) {
        onsize(fit(from.size));
        onshut(true);
      }
      ondone();
    };
    // The hold on the mouse can be lost while its button is still down. The pull goes on then, and ends once a move
    // comes without the button.
    on("pointermove", (m) => { if (m.buttons & 1) move(m); else end(); });
    on("pointerup", (m) => { move(m); end(); }); // a quick last movement only comes with it
    on("pointercancel", end);
    addEventListener("blur", end, { signal: over.signal });
  }

  function key(e: KeyboardEvent) {
    const by = ({ left: { ArrowLeft: -10, ArrowRight: 10 }, right: { ArrowLeft: 10, ArrowRight: -10 }, bottom: { ArrowUp: 10, ArrowDown: -10 } }[side] as Record<string, number>)[e.key];
    if (e.key === "Enter") onshut(!shut);
    else if (by && !shut) onsize(fit(size + by));
    else return;
    e.preventDefault();
    e.stopPropagation();
    ondone();
  }
</script>

<!-- A separator that can be moved is a control. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div class="sash {side}" class:held role="separator" tabindex="0" aria-label="Size of {name}" aria-orientation={side === "bottom" ? "horizontal" : "vertical"} aria-valuenow={shut ? 0 : size} aria-valuemin={0} aria-valuemax={max}
  onpointerdown={drag} onkeydown={key} ondblclick={() => { onshut(false); onsize(fit(usual)); ondone(); }}></div>

<style>
  .sash { position: absolute; z-index: 5; touch-action: none; }
  .sash::after { content: ""; position: absolute; inset: 0; --rib: var(--ink-hi); background: linear-gradient(90deg, transparent 3px, var(--rib) 3px 4px, transparent 4px 6px, var(--rib) 6px 7px, transparent 7px 9px, var(--rib) 9px 10px, transparent 10px); opacity: 0; transition: opacity 0.1s; }
  .bottom::after { background: linear-gradient(transparent 3px, var(--rib) 3px 4px, transparent 4px 6px, var(--rib) 6px 7px, transparent 7px 9px, var(--rib) 9px 10px, transparent 10px); }
  /* Only for who rests here, not for who passes. */
  .sash:hover::after { opacity: 1; transition-delay: 0.25s; }
  .sash.held::after, .sash:focus-visible::after { opacity: 1; transition-delay: 0s; }
  .sash:focus-visible { outline: 0; }
  .left, .right { top: 36px; bottom: 26px; width: 13px; cursor: ew-resize; }
  .bottom { inset: 0 0 auto; height: 13px; cursor: ns-resize; }
</style>
