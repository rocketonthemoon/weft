<script lang="ts">
  // How far a list is scrolled. The browser's own bar would lie where the chosen row goes over to what it opens.
  let { of, fresh }: { of: HTMLElement | undefined; fresh: unknown } = $props();
  let [top, high, all] = $state([0, 0, 0]);
  const look = () => { if (of) [top, high, all] = [of.scrollTop, of.clientHeight, of.scrollHeight]; };
  $effect(() => {
    void fresh;
    if (!of) return;
    let due = 0;
    const soon = () => { due ||= requestAnimationFrame(() => { due = 0; look(); }); };
    look();
    const [sizes, kids] = [new ResizeObserver(soon), new MutationObserver(soon)];
    sizes.observe(of);
    kids.observe(of, { childList: true, subtree: false });
    of.addEventListener("scroll", soon, { passive: true });
    return () => { cancelAnimationFrame(due); sizes.disconnect(); kids.disconnect(); of.removeEventListener("scroll", soon); };
  });
  const size = $derived(Math.max(24, (high * high) / all));
  const at = $derived((top / (all - high)) * (high - size));
  function drag(e: PointerEvent) {
    if (e.button) return;
    e.preventDefault();
    const [node, y, from] = [e.currentTarget as HTMLElement, e.clientY, top];
    node.setPointerCapture(e.pointerId);
    const move = (m: PointerEvent) => { of!.scrollTop = from + ((m.clientY - y) / (high - size)) * (all - high); };
    node.addEventListener("pointermove", move);
    node.addEventListener("lostpointercapture", () => node.removeEventListener("pointermove", move), { once: true });
  }
</script>

{#if of && all > high + 1}<div class="thumb" aria-hidden="true" style:height="{size}px" style:transform="translateY({at}px)" onpointerdown={drag}></div>{/if}

<style>
  .thumb { width: 9px; padding: 0 3px; opacity: 0; transition: opacity 0.15s; }
  .thumb::before { content: ""; display: block; height: 100%; background: var(--edge); }
  :global(:is(aside, .thread):hover + .bar-of) .thumb, .thumb:hover, .thumb:active { opacity: 1; }
</style>
