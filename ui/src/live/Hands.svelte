<script lang="ts">
  // Shows on a page that an agent uses it: a thin edge, its pointer with its name, and what the person can do about it.
  import type { Use } from "./hands.svelte.ts";

  // room: how far the view reaches from this page, in its pixels. zoom: how large it is shown.
  let { use, stopping, width, height, room, zoom, onstop, ongoon }: { use: Use; stopping: boolean; width: number; height: number; room: { left: number; top: number; right: number; bottom: number }; zoom: number; onstop: () => void; ongoon: () => void } = $props();
  let wide = $state(0);
  // Below the page, but always where the person can see it.
  const x = $derived(Math.max(room.left, Math.min(0, room.right - wide / zoom)));
  const y = $derived(Math.max(room.top, Math.min(height + 8 / zoom, room.bottom - 40 / zoom)));
  // The name stays on the page.
  let named = $state(0);
  const left = $derived((width - use.x) * zoom < named + 20);
  const up = $derived((height - use.y) * zoom < 44);
</script>

<div class="edge" class:taken={use.taken} style:width="{width}px" style:height="{height}px">
  {#if use.x >= 0 && !use.taken}
    <div class="pointer" style:transform="translate({use.x}px, {use.y}px) scale(var(--u))">
      {#key use.clicks}
        {#if use.clicks}<span class="ring"></span>{/if}
        <svg class:press={use.clicks > 0} aria-hidden="true" width="20" height="22" viewBox="0 0 20 22"><path d="M3.3 2.2 16.9 8.6c1 .5.9 1.9-.1 2.2l-5.2 1.5c-.4.1-.7.4-.9.8l-2.3 4.9c-.5 1-1.9.8-2.2-.2L1.7 3.7c-.3-1 .7-1.9 1.6-1.5z" fill="var(--hand)" stroke="#fff" stroke-width="1.5" stroke-linejoin="round" /></svg>
      {/key}
      <span class="who" class:left class:up aria-hidden="true" bind:offsetWidth={named}>{use.by}</span>
    </div>
  {/if}
</div>
<div class="bar" bind:offsetWidth={wide} style:left="{x}px" style:top="{y}px" style:max-width="{(room.right - room.left) * zoom}px" role="status">
  {#if use.taken}
    <span>{use.by} waits for you</span><button class="go" onclick={ongoon}>Let it go on</button>
  {:else}
    <i aria-hidden="true" class="dot"></i><span>{use.by} uses this page</span><button disabled={stopping} title="Stop {use.by}. To use the page yourself, just click in it." onclick={onstop}>{stopping ? "Stopping" : "Stop"}</button>
  {/if}
</div>

<style>
  .edge, .bar { --hand: #0b7f68; --hand-line: #14b394; position: absolute; left: 0; }
  .edge { top: 0; pointer-events: none; outline: calc(1.5px * var(--u)) solid var(--hand-line); }
  .edge.taken { outline-color: var(--ink-3); }
  .pointer { position: absolute; left: 0; top: 0; width: 0; height: 0; transform-origin: 0 0; transition: transform 0.28s cubic-bezier(0.22, 1, 0.36, 1); animation: come 0.18s ease-out; }
  /* The tip of the arrow is the spot. */
  svg { position: absolute; left: -2px; top: -2px; transform-origin: 2px 2px; filter: drop-shadow(0 1px 2px rgb(0 0 0 / 35%)); }
  svg.press { animation: press 0.24s ease-out; }
  .who { position: absolute; left: 13px; top: 15px; max-width: 160px; height: 20px; box-sizing: border-box; padding: 0 7px; overflow: hidden; border-radius: 4px; background: var(--hand); color: #fff; font-size: 12px; line-height: 20px; text-overflow: ellipsis; white-space: nowrap; box-shadow: 0 1px 3px rgb(0 0 0 / 30%); }
  .who.left { left: auto; right: 2px; }
  .who.up { top: -22px; }
  .ring { position: absolute; left: -14px; top: -14px; width: 28px; height: 28px; border-radius: 50%; background: var(--hand-line); animation: ring 0.45s ease-out both; }
  @keyframes come { from { opacity: 0; } }
  @keyframes press { 40% { transform: scale(0.82); } }
  @keyframes ring { from { transform: scale(0.2); opacity: 0.55; } to { transform: scale(1.2); opacity: 0; } }
  /* At the size of the interface at every zoom. */
  .bar { z-index: 2; display: flex; align-items: center; gap: 8px; box-sizing: border-box; height: 32px; padding: 0 4px 0 10px; white-space: nowrap; background: #202020; border: 1px solid #454545; border-radius: 6px; box-shadow: 0 2px 8px rgb(0 0 0 / 36%); color: var(--ink-hi); transform: scale(var(--u)); transform-origin: 0 0; }
  .bar span { overflow: hidden; text-overflow: ellipsis; }
  .dot { flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--hand-line); }
  .bar button { flex: none; height: 24px; padding: 0 8px; border: 0; border-radius: 4px; background: rgb(255 255 255 / 10%); color: var(--ink-hi); font: inherit; cursor: pointer; }
  .bar button:hover:enabled { background: rgb(255 255 255 / 18%); }
  .bar button.go { background: var(--blue); color: #fff; }
  .bar button.go:hover { background: var(--blue-hover); }
  .bar button:disabled { opacity: 0.6; cursor: default; }
  @media (prefers-reduced-motion: reduce) { .pointer { transition: none; } .pointer, svg.press { animation: none; } .ring { display: none; } }
</style>
