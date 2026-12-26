<script lang="ts" module>
  export type How = "working" | "asks" | "review" | "done" | "failed" | "runs" | "loose";
</script>

<script lang="ts">
  // How a thread ends says how things stand. The shape says it first, the colour second.
  let { is }: { is: How } = $props();
</script>

<svg class={is} aria-hidden="true" width="25" height="12" viewBox="0 0 25 12">
  {#if is === "working" || is === "runs"}<path d="M1 6h11" /><path d="M12 6c2.5-3.4 8-3.4 11 0-3 3.4-8.5 3.4-11 0z" fill="currentColor" />
  {:else if is === "asks"}<path d="M1 6h14M20 0v12" />
  {:else if is === "review"}<path d="M1 6h4M8 6h4M15 6h4M22 6h2" />
  {:else if is === "loose"}<path d="M1 6h6M12 6h6M23 6h2" />
  {:else if is === "done"}<path d="M1 6h23M12.5 0v2.5M12.5 9.5V12" />
  {:else}<path d="M1 3.5h9M15 8.5h9" />{/if}
</svg>

<style>
  svg { display: block; flex: none; fill: none; stroke: currentColor; stroke-width: 2; }
  .working, .review { color: var(--orchil); }
  .asks { color: var(--weld); }
  .done, .runs, .loose { color: var(--ink-hi); }
  .failed { color: var(--madder); }
</style>
