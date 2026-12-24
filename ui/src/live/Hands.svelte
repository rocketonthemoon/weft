<script lang="ts">
  // Shows on a page that an agent uses it: a frame, its pointer, and what the person can do about it.
  import type { Use } from "./hands.svelte.ts";

  // room: how far the view reaches from this page, in its pixels. zoom: how large it is shown.
  let { use, stopping, width, height, room, zoom, onstop, ongoon }: { use: Use; stopping: boolean; width: number; height: number; room: { left: number; top: number; right: number; bottom: number }; zoom: number; onstop: () => void; ongoon: () => void } = $props();
  let wide = $state(0);
  // Below the page, but always where the person can see it.
  const x = $derived(Math.max(room.left, Math.min(0, room.right - wide / zoom)));
  const y = $derived(Math.max(room.top, Math.min(height, room.bottom - 30 / zoom)));
</script>

<div class="frame" class:taken={use.taken} style:width="{width}px" style:height="{height}px">
  {#if use.x >= 0 && !use.taken}
    <div class="pointer" style:transform="translate({use.x}px, {use.y}px) scale(var(--u))">
      {#key use.clicks}{#if use.clicks}<span class="ring"></span>{/if}{/key}
      <svg aria-hidden="true" width="18" height="20" viewBox="0 0 18 20"><path d="M2 1.5 16 10l-6.4 1.3L6.3 17z" fill="var(--hand)" stroke="#fff" stroke-width="1.5" stroke-linejoin="round" /></svg>
    </div>
  {/if}
</div>
<div class="bar" class:taken={use.taken} bind:offsetWidth={wide} style:left="{x}px" style:top="{y}px" style:max-width="{(room.right - room.left) * zoom}px" role="status">
  {#if use.taken}
    <span>{use.by} waits for you</span><button onclick={ongoon}>Let it go on</button>
  {:else}
    <i aria-hidden="true" class="codicon codicon-hubot"></i><span>{use.by} uses this page</span><button disabled={stopping} title="Stop {use.by}. To use the page yourself, just click in it." onclick={onstop}>{stopping ? "Stopping" : "Stop"}</button>
  {/if}
</div>

<style>
  .frame, .bar { --hand: #b45cd6; position: absolute; left: 0; }
  .frame { top: 0; box-sizing: border-box; overflow: hidden; pointer-events: none; box-shadow: inset 0 0 0 calc(2px * var(--u)) var(--hand); }
  .frame.taken { box-shadow: inset 0 0 0 calc(2px * var(--u)) var(--ink-3); }
  .pointer { position: absolute; left: 0; top: 0; width: 18px; height: 20px; transform-origin: 2px 1px; transition: transform 0.18s cubic-bezier(0.2, 0, 0, 1); }
  .ring { position: absolute; left: -10px; top: -11px; width: 24px; height: 24px; box-sizing: border-box; border: 2px solid var(--hand); border-radius: 50%; animation: ring 0.45s ease-out both; }
  @keyframes ring { from { transform: scale(0.2); opacity: 1; } to { transform: scale(1.3); opacity: 0; } }
  /* At the size of the interface at every zoom. */
  .bar { z-index: 2; display: flex; align-items: center; gap: 6px; box-sizing: border-box; height: 30px; padding: 0 4px 0 8px; white-space: nowrap; background: var(--panel); border: 1px solid var(--line); border-top: 2px solid var(--hand); color: var(--ink-hi); transform: scale(var(--u)); transform-origin: 0 0; }
  .bar span { overflow: hidden; text-overflow: ellipsis; }
  .bar.taken { border-top-color: var(--ink-3); }
  .bar button { flex: none; height: 24px; padding: 0 8px; border: 0; border-radius: 2px; background: var(--blue); color: #fff; font: inherit; cursor: pointer; }
  .bar button:disabled { opacity: 0.6; cursor: default; }
  .bar button:hover:enabled { filter: brightness(1.12); }
  @media (prefers-reduced-motion: reduce) { .pointer { transition: none; } .ring { display: none; } }
</style>
