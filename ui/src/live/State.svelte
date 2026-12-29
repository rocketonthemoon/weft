<script lang="ts" module>
  export type How = "working" | "asks" | "review" | "done" | "failed" | "runs" | "loose";
</script>

<script lang="ts">
  // How a thread ends says how things stand. The shape says it first, the colour second, and the loom's motion brings it alive.
  let { is }: { is: How } = $props();
</script>

<svg class={is} aria-hidden="true" width="25" height="12" viewBox="0 0 25 12">
  {#if is === "working" || is === "runs"}
    <path class="trail" d="M1 6h11" />
    <path class="shuttle" d="M12 6c2.5-3.4 8-3.4 11 0-3 3.4-8.5 3.4-11 0z" fill="currentColor" />
  {:else if is === "asks"}
    <path class="loom-thread" d="M1 6h14" />
    <path class="post" d="M20 0v12" />
  {:else if is === "review"}
    <path class="dashes" d="M1 6h23" stroke-dasharray="4 3" />
  {:else if is === "loose"}
    <path class="dashes loose-dash" d="M1 6h23" stroke-dasharray="6 4" />
  {:else if is === "done"}
    <path class="warp" d="M12.5 0v2.5M12.5 9.5V12" />
    <path class="over" d="M1 6h23" />
  {:else}
    <path class="torn-l" d="M1 3.5h9" />
    <path class="torn-r" d="M15 8.5h9" />
  {/if}
</svg>

<style>
  svg { display: block; flex: none; fill: none; stroke: currentColor; stroke-width: 2; overflow: visible; }
  .working, .review { color: var(--orchil); }
  .asks { color: var(--weld); }
  .done, .runs, .loose { color: var(--ink-hi); }
  .failed { color: var(--madder); }

  /* Working / Runs: the shuttle glides smoothly along its thread like a loom pass. */
  .working .shuttle { animation: shuttle-glide 1.6s cubic-bezier(0.45, 0.05, 0.55, 0.95) infinite; transform-origin: 17px 6px; }
  .working .trail { animation: trail-stretch 1.6s cubic-bezier(0.45, 0.05, 0.55, 0.95) infinite; transform-origin: 1px 6px; }
  .runs .shuttle { animation: shuttle-glide 2.4s cubic-bezier(0.45, 0.05, 0.55, 0.95) infinite; transform-origin: 17px 6px; }
  .runs .trail { animation: trail-stretch 2.4s cubic-bezier(0.45, 0.05, 0.55, 0.95) infinite; transform-origin: 1px 6px; }

  /* Asks you: the thread gently nudges against the waiting post while the post pulses. */
  .asks .loom-thread { animation: asks-nudge 1.7s ease-in-out infinite; }
  .asks .post { animation: asks-post 1.7s ease-in-out infinite; transform-origin: 20px 6px; }

  /* Review / Loose: an unwoven dashed thread drifting steadily until woven in. */
  .review .dashes { animation: thread-drift 1.2s linear infinite; }
  .loose .loose-dash { animation: thread-drift-slow 2s linear infinite; }

  /* Done: weaves cleanly across the warp post, then breathes with a calm woven pulse. */
  .done .over { stroke-dasharray: 24; stroke-dashoffset: 0; animation: weave-in 0.45s cubic-bezier(0.22, 1, 0.36, 1) both, done-breathe 3.4s ease-in-out 0.5s infinite; }
  .done .warp { animation: warp-lock 0.45s ease-out both, warp-breathe 3.4s ease-in-out 0.5s infinite; transform-origin: 12.5px 6px; }

  /* Failed: the torn halves snap apart and keep a subtle broken-thread tension pulse. */
  .failed .torn-l { animation: tear-left 0.45s cubic-bezier(0.22, 1, 0.36, 1) both, torn-quiver-l 2.6s ease-in-out 0.5s infinite; }
  .failed .torn-r { animation: tear-right 0.45s cubic-bezier(0.22, 1, 0.36, 1) both, torn-quiver-r 2.6s ease-in-out 0.5s infinite; }

  @keyframes shuttle-glide {
    0%, 100% { transform: translateX(-5.5px) scale(0.95); opacity: 0.85; }
    50% { transform: translateX(2px) scale(1.04); opacity: 1; }
  }
  @keyframes trail-stretch {
    0%, 100% { transform: scaleX(0.5); opacity: 0.65; }
    50% { transform: scaleX(1.16); opacity: 1; }
  }
  @keyframes asks-nudge {
    0%, 100% { transform: translateX(0); }
    40% { transform: translateX(2.8px); }
    62% { transform: translateX(0.5px); }
  }
  @keyframes asks-post {
    0%, 100% { opacity: 0.5; transform: scaleY(0.92); }
    40% { opacity: 1; transform: scaleY(1.06); }
  }
  @keyframes thread-drift {
    from { stroke-dashoffset: 0; }
    to { stroke-dashoffset: -14; }
  }
  @keyframes thread-drift-slow {
    from { stroke-dashoffset: 0; }
    to { stroke-dashoffset: -20; }
  }
  @keyframes weave-in {
    from { stroke-dashoffset: 24; opacity: 0.4; }
    to { stroke-dashoffset: 0; opacity: 1; }
  }
  @keyframes warp-lock {
    from { opacity: 0.25; }
    to { opacity: 1; }
  }
  @keyframes done-breathe {
    0%, 100% { opacity: 0.78; }
    50% { opacity: 1; }
  }
  @keyframes warp-breathe {
    0%, 100% { opacity: 0.62; transform: scaleY(0.94); }
    50% { opacity: 1; transform: scaleY(1.04); }
  }
  @keyframes tear-left {
    0% { transform: translate(3px, 2px); opacity: 0.6; }
    45% { transform: translate(-1.5px, -0.8px); opacity: 1; }
    75% { transform: translate(0.4px, 0.2px); }
    100% { transform: translate(0, 0); }
  }
  @keyframes tear-right {
    0% { transform: translate(-3px, -2px); opacity: 0.6; }
    45% { transform: translate(1.5px, 0.8px); opacity: 1; }
    75% { transform: translate(-0.4px, -0.2px); }
    100% { transform: translate(0, 0); }
  }
  @keyframes torn-quiver-l {
    0%, 100% { transform: translate(0, 0); opacity: 0.85; }
    50% { transform: translate(-1.2px, -0.5px); opacity: 1; }
  }
  @keyframes torn-quiver-r {
    0%, 100% { transform: translate(0, 0); opacity: 0.85; }
    50% { transform: translate(1.2px, 0.5px); opacity: 1; }
  }

  @media (prefers-reduced-motion: reduce) {
    path { animation: none !important; }
  }
</style>
