<script lang="ts">
  import type { Hunk } from "./agents.svelte.ts";

  let { hunk, numbers = false }: { hunk: Hunk; numbers?: boolean } = $props();
  const lines = $derived.by(() => {
    let a = hunk.oldLine;
    let b = hunk.newLine;
    return (hunk.lines ?? []).map((l) => ({ ...l, a: l.op === "+" ? "" : a++, b: l.op === "-" ? "" : b++ }));
  });
</script>

<div class="lines">
  <div class="in">
    {#each lines as l, i (i)}
      <div class:add={l.op === "+"} class:del={l.op === "-"}>{#if numbers}<span class="n">{l.a}</span><span class="n">{l.b}</span>{/if}<span class="op">{l.op}</span><span class="t">{l.text || " "}</span></div>
    {/each}
  </div>
</div>

<style>
  .lines { overflow-x: auto; font: 12px/18px var(--mono); user-select: text; }
  .in { min-width: max-content; }
  .in div { display: flex; white-space: pre; }
  .n { flex: none; width: 44px; padding-right: 10px; text-align: right; color: #a8a8a8; user-select: none; }
  .op { flex: none; width: 20px; text-align: center; user-select: none; }
  .t { padding-right: 12px; }
  .add { background: #1d3a24; }
  .del { background: #4b1e1e; }
</style>
