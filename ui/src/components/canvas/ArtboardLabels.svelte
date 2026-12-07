<script lang="ts">
  // Artboard name + size labels above each screen. Positions are measured by the editor engine (src/editor). Pressing a
  // label selects the artboard (or pans), double-click renames it, and interact.js drags it (src/editor/drag.ts).
  // While an artboard is previewed at another width (Screen section in the inspector), its label says so; the pill
  // ends the preview.
  import { flushSync } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";

  let labels: import("../../editor/render.ts").Overlay["labels"] = $state.raw([]);
  weft.events.addEventListener("overlay", () => { labels = weft.overlay.labels; flushSync(); });
</script>

{#each labels as l (l.id)}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="ab-label" class:sel={l.sel} class:vp-on={Boolean(l.vp)} class:occluded={l.occluded} data-id={l.id} onpointerdown={(e) => weft.labelPointerDown(e, l.id)} ondblclick={() => weft.renameRow(l.id)} style:left="{l.x}px" style:top="{l.y}px" style:max-width={l.sel || l.vp ? "none" : `${l.maxW}px`}>
    <span class="ab-nm">{l.name}</span>
    {#if l.dim}<span class="ab-dim">{l.dim}</span>{/if}
    {#if l.vp}<button type="button" class="ab-vp-on" title="Previewing at {l.vp}px wide. Click to show the actual size" onpointerdown={(e) => e.stopPropagation()} ondblclick={(e) => e.stopPropagation()} onclick={() => weft.setViewportOverride(l.id, null)}>@{l.vp} <span aria-hidden="true">×</span></button>{/if}
  </div>
{/each}
