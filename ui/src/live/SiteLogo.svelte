<script lang="ts">
  // The logo of a site, which weft gets on the computer. A globe stands for it until it is there, or if the site has none.
  import { getContext } from "svelte";
  import { askLogo, logoOf } from "./logos.svelte.ts";

  let { site, size = 20 }: { site: string; size?: number } = $props();
  const from = getContext<((site: string) => string) | undefined>("site");
  const src = $derived(from?.(site) ?? "");
  const logo = $derived(logoOf(src));
  $effect(() => askLogo(src));
</script>

<span aria-hidden="true" class:has={logo} class:dark={logo === "dark"} style:--size="{size}px">
  {#if logo}<img {src} alt="" draggable="false" />{:else}<i class="codicon codicon-globe"></i>{/if}
</span>

<style>
  span { display: inline-flex; flex: none; align-items: center; justify-content: center; width: var(--size); height: var(--size); border-radius: 50%; }
  .has { overflow: hidden; background: #fff; }
  .dark { background: #3a3a3a; }
  img { width: 68%; height: 68%; object-fit: contain; }
  i { color: var(--ink-3); font-size: calc(var(--size) * .8); }
</style>
