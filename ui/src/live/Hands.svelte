<script lang="ts">
  // Shows on a page that an agent uses it: a thin edge and what the person can do about it.
  import type { Use } from "./hands.svelte.ts";

  // room: how far the view reaches from this page, in its pixels. zoom: how large it is shown.
  let { use, stopping, width, height, room, zoom, onstop, ongoon }: { use: Use; stopping: boolean; width: number; height: number; room: { left: number; top: number; right: number; bottom: number }; zoom: number; onstop: () => void; ongoon: () => void } = $props();
  let wide = $state(0);
  // Anchored below the page so it never slides over the page content as you pan. For a page that is out of view it shows
  // only if the agent waits for the person: with several of them, the labels would lie on each other at the edge.
  const near = $derived(room.right > 0 && room.left < width && room.bottom > 0 && room.top < height);
  const x = $derived(near ? 0 : Math.max(room.left, Math.min(0, room.right - wide / zoom)));
  const y = $derived(near ? height + 8 / zoom : Math.max(room.top, Math.min(height + 8 / zoom, room.bottom - 40 / zoom)));
  const maxW = $derived(near ? width * zoom : (room.right - room.left) * zoom);
</script>

<div class="edge" class:taken={use.taken} style:width="{width}px" style:height="{height}px"></div>
{#if near || use.taken}<div class="bar" bind:offsetWidth={wide} style:left="{x}px" style:top="{y}px" style:max-width="{maxW}px" role="status">
  {#if use.taken}
    <span>{use.by} waits for you</span><button class="go" onclick={ongoon}>Let it go on</button>
  {:else}
    <i aria-hidden="true" class="dot"></i><span>{use.by} uses this page</span><button disabled={stopping} title="Stop {use.by}. To use the page yourself, just click in it." onclick={onstop}>{stopping ? "Stopping" : "Stop"}</button>
  {/if}
</div>{/if}

<style>
  .edge, .bar { position: absolute; left: 0; }
  .edge { top: 0; pointer-events: none; outline: calc(1.5px * var(--u)) solid var(--orchil); }
  .edge.taken { outline-color: var(--ink-3); }
  /* At the size of the interface at every zoom. */
  .bar { z-index: 2; display: flex; align-items: center; gap: 8px; box-sizing: border-box; height: 32px; padding: 0 4px 0 10px; white-space: nowrap; background: var(--over); color: var(--ink-hi); transform: scale(var(--u)); transform-origin: 0 0; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  .bar span { overflow: hidden; text-overflow: ellipsis; }
  .dot { flex: none; width: 14px; height: 6px; border-radius: 2px; background: var(--orchil); }
  .bar button { flex: none; height: 24px; padding: 0 8px; border: 0; border-radius: 2px; background: var(--hover-2); color: var(--ink-hi); font: inherit; cursor: pointer; }
  .bar button:hover:enabled { background: color-mix(in srgb, var(--ink-hi) 18%, transparent); }
  .bar button.go { background: var(--blue); color: var(--on); }
  .bar button.go:hover { background: var(--blue-hover); }
  .bar button:disabled { opacity: 0.6; cursor: default; }
</style>
