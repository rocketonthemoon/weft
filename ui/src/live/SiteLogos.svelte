<script lang="ts">
  // The logos of the first sites that an answer stands on, one over the other. One globe stands for all until a logo is there.
  import { getContext } from "svelte";
  import { firstSites, type Source } from "./sources.ts";

  let { list }: { list: Source[] } = $props();
  const from = getContext<((site: string) => string) | undefined>("site");
  const all = $derived(from ? firstSites(list).map(from) : []);
  let there = $state<Record<string, boolean>>({});
</script>

<span aria-hidden="true">
  {#each all as src (src)}<b class:there={there[src]}><img {src} alt="" draggable="false" onload={() => (there[src] = true)} onerror={() => (there[src] = false)} /></b>{/each}
  {#if !all.some((x) => there[x])}<i class="codicon codicon-globe"></i>{/if}
</span>

<style>
  span { display: inline-flex; flex: none; align-items: center; }
  b { display: none; align-items: center; justify-content: center; width: 18px; height: 18px; border-radius: 50%; background: #fff; box-shadow: 0 0 0 2px var(--under, var(--bg)); }
  .there { display: inline-flex; }
  .there ~ .there { margin-left: -5px; }
  img { width: 12px; height: 12px; object-fit: contain; }
  i { font-size: 15px; }
</style>
