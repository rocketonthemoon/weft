<script lang="ts">
  // Shows on a page that an agent uses it: a thin edge and what the person can do about it.
  import type { Use } from "./hands.svelte.ts";

  // room: how far the view reaches from this page, in its pixels. zoom: how large it is shown.
  let { use, stopping, width, height, room, zoom, onstop, ongoon }: { use: Use; stopping: boolean; width: number; height: number; room: { left: number; top: number; right: number; bottom: number }; zoom: number; onstop: () => void; ongoon: () => void } = $props();
  let wide = $state(0);
  // Below the page, but always where the person can see it.
  const x = $derived(Math.max(room.left, Math.min(0, room.right - wide / zoom)));
  const y = $derived(Math.max(room.top, Math.min(height + 8 / zoom, room.bottom - 40 / zoom)));
</script>

<div class="edge" class:taken={use.taken} style:width="{width}px" style:height="{height}px"></div>
<div class="bar" bind:offsetWidth={wide} style:left="{x}px" style:top="{y}px" style:max-width="{(room.right - room.left) * zoom}px" role="status">
  {#if use.taken}
    <span>{use.by} waits for you</span><button class="go" onclick={ongoon}>Let it go on</button>
  {:else}
    <i aria-hidden="true" class="dot"></i><span>{use.by} uses this page</span><button disabled={stopping} title="Stop {use.by}. To use the page yourself, just click in it." onclick={onstop}>{stopping ? "Stopping" : "Stop"}</button>
  {/if}
</div>

<style>
  .edge, .bar { position: absolute; left: 0; }
  .edge { top: 0; pointer-events: none; outline: calc(1.5px * var(--u)) solid var(--blue); }
  .edge.taken { outline-color: var(--ink-3); }
  /* At the size of the interface at every zoom. */
  .bar { z-index: 2; display: flex; align-items: center; gap: 8px; box-sizing: border-box; height: 32px; padding: 0 4px 0 10px; white-space: nowrap; background: #202020; border: 1px solid #454545; border-radius: 6px; box-shadow: 0 2px 8px rgb(0 0 0 / 36%); color: var(--ink-hi); transform: scale(var(--u)); transform-origin: 0 0; }
  .bar span { overflow: hidden; text-overflow: ellipsis; }
  .dot { flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--blue); }
  .bar button { flex: none; height: 24px; padding: 0 8px; border: 0; border-radius: 4px; background: rgb(255 255 255 / 10%); color: var(--ink-hi); font: inherit; cursor: pointer; }
  .bar button:hover:enabled { background: rgb(255 255 255 / 18%); }
  .bar button.go { background: var(--blue); color: #fff; }
  .bar button.go:hover { background: var(--blue-hover); }
  .bar button:disabled { opacity: 0.6; cursor: default; }
</style>
