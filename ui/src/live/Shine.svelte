<script lang="ts">
  // Light that runs over a page while an agent works on it, as over glass.
  import { fade } from "svelte/transition";
  import { ROUND } from "./shine.ts";

  let { width, height }: { width: number; height: number } = $props();
</script>

<div class="shine" aria-hidden="true" style:width="{width}px" style:height="{height}px" style:--round="{ROUND}ms" transition:fade={{ duration: 250 }}><i></i></div>

<style>
  /* One soft band that glides over the page and then rests. Its light grey brightens a dark page and barely shades a white one. */
  .shine { position: absolute; left: 0; top: 0; overflow: hidden; pointer-events: none; }
  i { position: absolute; inset: -20% auto -20% 0; width: 45%; background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--ink) 17%, transparent), transparent); transform: translateX(-160%) skewX(-18deg); animation: sweep var(--round) infinite; will-change: transform; }
  @keyframes sweep { 0% { animation-timing-function: cubic-bezier(0.645, 0.045, 0.355, 1); } 58%, 100% { transform: translateX(320%) skewX(-18deg); } }
  @media (prefers-reduced-motion: reduce) {
    i { width: 100%; background: color-mix(in srgb, var(--ink) 14%, transparent); transform: none; animation: breathe var(--round) ease-in-out infinite; }
    @keyframes breathe { 0%, 100% { opacity: 0; } 50% { opacity: 1; } }
  }
</style>
