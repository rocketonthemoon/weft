<script lang="ts">
  // The logos of the first sites that an answer stands on, one over the other. One globe stands for all until a logo is there.
  import { getContext } from "svelte";
  import { askLogo, logoOf } from "./logos.svelte.ts";
  import { firstSites, type Source } from "./sources.ts";

  let { list }: { list: Source[] } = $props();
  const from = getContext<((site: string) => string) | undefined>("site");
  const all = $derived(from ? firstSites(list).map(from) : []);
  const there = $derived(all.filter(logoOf));
  $effect(() => all.forEach(askLogo));
</script>

<span aria-hidden="true">
  {#each there as src (src)}<b class:dark={logoOf(src) === "dark"}><img {src} alt="" draggable="false" /></b>{:else}<i class="codicon codicon-globe"></i>{/each}
</span>

<style>
  span { display: inline-flex; flex: none; align-items: center; }
  b { display: inline-flex; align-items: center; justify-content: center; width: 18px; height: 18px; border-radius: 50%; background: #fff; box-shadow: 0 0 0 2px var(--bg); }
  .dark { background: #3a3a3a; }
  b ~ b { margin-left: -5px; }
  img { width: 12px; height: 12px; object-fit: contain; }
  i { font-size: 15px; }
</style>
