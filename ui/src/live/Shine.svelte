<script lang="ts">
  // Light that runs over a page while an agent works on it, as over glass.
  import { fade } from "svelte/transition";
  import { ROUND } from "./shine.ts";

  let { width, height }: { width: number; height: number } = $props();
</script>

<div class="shine" aria-hidden="true" style:width="{width}px" style:height="{height}px" style:--round="{ROUND}ms" transition:fade={{ duration: 250 }}><i></i></div>

<style>
  .shine { position: absolute; left: 0; top: 0; overflow: hidden; pointer-events: none; }
  /* The dark edges show it on a light page, the light in the middle on a dark one. */
  i { position: absolute; inset: 0 auto 0 0; width: 55%; background: linear-gradient(90deg, transparent, rgb(0 100 200 / 7%) 25%, rgb(40 150 255 / 20%) 42%, rgb(255 255 255 / 55%) 50%, rgb(40 150 255 / 20%) 58%, rgb(0 100 200 / 7%) 75%, transparent); transform: translateX(-130%) skewX(-16deg); animation: sweep var(--round) cubic-bezier(0.4, 0.1, 0.5, 0.95) infinite; will-change: transform; }
  @keyframes sweep { 92%, 100% { transform: translateX(205%) skewX(-16deg); } }
  @media (prefers-reduced-motion: reduce) {
    i { width: 100%; background: rgb(0 120 212 / 10%); transform: none; animation: breathe var(--round) ease-in-out infinite; }
    @keyframes breathe { 0%, 100% { opacity: 0; } 50% { opacity: 1; } }
  }
</style>
