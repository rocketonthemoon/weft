<script lang="ts">
  // The logo of a site, which weft gets on the computer. A globe stands for it until it is there, or if the site has none.
  import { getContext } from "svelte";

  let { site, size = 20 }: { site: string; size?: number } = $props();
  const from = getContext<((site: string) => string) | undefined>("site");
  const src = $derived(from?.(site) ?? "");
  let shown = $state("");
</script>

<span aria-hidden="true" class:has={shown && shown === src} style:--size="{size}px">
  {#if src}{#key src}<img {src} alt="" draggable="false" onload={() => (shown = src)} onerror={() => (shown = "")} />{/key}{/if}
  {#if !shown || shown !== src}<i class="codicon codicon-globe"></i>{/if}
</span>

<style>
  span { position: relative; display: inline-flex; flex: none; align-items: center; justify-content: center; width: var(--size); height: var(--size); border-radius: 50%; }
  /* Many logos are black on nothing, so they lie on white. */
  .has { overflow: hidden; background: #fff; }
  img { position: absolute; width: 68%; height: 68%; object-fit: contain; opacity: 0; }
  .has img { opacity: 1; }
  i { color: var(--ink-3); font-size: calc(var(--size) * .8); }
</style>
